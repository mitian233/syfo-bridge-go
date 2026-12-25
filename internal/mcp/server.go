package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/realtime"
	"github.com/mitian233/syfo-bridge-go/internal/service"
	"github.com/mitian233/syfo-bridge-go/internal/session"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
	"github.com/mitian233/syfo-bridge-go/internal/update"
	"github.com/mitian233/syfo-bridge-go/internal/version"
)

const (
	ServerName = "syfo-bridge"
	maxSafeInt = int64(9007199254740991)
)

// ServerVersion returns the active syfo-bridge version string.
func ServerVersion() string {
	return version.Current()
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolHandler func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error)

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
	Handler     toolHandler
}

func okResult(payload any) map[string]any {
	b, _ := json.MarshalIndent(payload, "", "  ")
	return map[string]any{
		"content": []map[string]any{
			{
				"type": "text",
				"text": string(b),
			},
		},
	}
}

func errResult(err error) map[string]any {
	res := okResult(client.FormatError(err))
	res["isError"] = true
	return res
}

// --- Strict argument validators matching the original Zod schemas ---

func optString(args map[string]any, key string) (string, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return "", false, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", false, fmt.Errorf("Invalid argument %q: expected string", key)
	}
	return s, true, nil
}

func reqNonBlank(args map[string]any, key string) (string, error) {
	s, ok, err := optString(args, key)
	if err != nil {
		return "", err
	}
	if !ok || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("Invalid argument %q: Must not be blank", key)
	}
	return s, nil
}

func optNonBlank(args map[string]any, key string) (string, bool, error) {
	s, ok, err := optString(args, key)
	if err != nil || !ok {
		return "", false, err
	}
	if strings.TrimSpace(s) == "" {
		return "", false, fmt.Errorf("Invalid argument %q: Must not be blank", key)
	}
	return s, true, nil
}

func optBool(args map[string]any, key string) (bool, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return false, false, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, false, fmt.Errorf("Invalid argument %q: expected boolean", key)
	}
	return b, true, nil
}

func optIntRange(args map[string]any, key string, minVal, maxVal int64) (int64, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, false, fmt.Errorf("Invalid argument %q: expected integer", key)
	}
	n := int64(f)
	if n < minVal || n > maxVal {
		return 0, false, fmt.Errorf("Invalid argument %q: must be between %d and %d", key, minVal, maxVal)
	}
	return n, true, nil
}

func reqIntRange(args map[string]any, key string, minVal, maxVal int64) (int64, error) {
	n, ok, err := optIntRange(args, key, minVal, maxVal)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, fmt.Errorf("Missing required argument %q", key)
	}
	return n, nil
}

func optStringSlice(args map[string]any, key string) ([]string, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return nil, nil
	}
	raw, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("Invalid argument %q: expected array of strings", key)
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("Invalid argument %q: expected array of strings", key)
		}
		out = append(out, s)
	}
	return out, nil
}

func optUUID(args map[string]any, key string) (string, bool, error) {
	s, ok, err := optString(args, key)
	if err != nil || !ok {
		return "", false, err
	}
	if !targets.IsUUID(s) {
		return "", false, fmt.Errorf("Invalid argument %q: expected UUID", key)
	}
	return s, true, nil
}

func reqUUID(args map[string]any, key string) (string, error) {
	s, ok, err := optUUID(args, key)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("Missing required argument %q", key)
	}
	return s, nil
}

func workspaceSchema(properties map[string]any, required ...string) map[string]any {
	properties["server"] = map[string]any{"type": "string", "description": "Workspace slug"}
	out := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func workspaceSlug(c *client.SyfoClient, args map[string]any) (string, error) {
	server, _, err := optNonBlank(args, "server")
	if err != nil {
		return "", err
	}
	return c.GetDefaultServer(server)
}

// Apply to tools whose schemas allow neither extra keys nor null values.
func strictTools(tools []toolDefinition) []toolDefinition {
	for i := range tools {
		handler := tools[i].Handler
		properties := tools[i].InputSchema["properties"].(map[string]any)
		tools[i].Handler = func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
			for key, value := range args {
				if _, ok := properties[key]; !ok {
					return nil, fmt.Errorf("Unknown argument %q", key)
				}
				if value == nil {
					return nil, fmt.Errorf("Invalid argument %q: null is not allowed", key)
				}
			}
			return handler(ctx, c, args)
		}
	}
	return tools
}

func buildTools() []toolDefinition {
	readOnly := map[string]any{"readOnlyHint": true}
	tools := []toolDefinition{
		{
			Name:        "syfo_auth_status",
			Description: "Check whether syfo-bridge has an authenticated Syfo human session cookie and inspect the active user.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, _ map[string]any) (any, error) {
				return service.GetAuthStatus(ctx, service.ClientAdapter{SyfoClient: c})
			},
		},
		{
			Name:        "syfo_list_servers",
			Description: "List Syfo workspaces (servers/organizations) visible to the logged-in user.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, _ map[string]any) (any, error) {
				return c.ListServers(ctx)
			},
		},
		{
			Name:        "syfo_list_channels",
			Description: "List channels (and optionally threads) in a Syfo workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"server":         map[string]any{"type": "string", "description": "Workspace slug (defaults to SYFO_SERVER, then the saved session default)"},
					"includeThreads": map[string]any{"type": "boolean", "description": "Include thread channels (default false)"},
					"unreadOnly":     map[string]any{"type": "boolean", "description": "Only return channels with unread or mention count > 0"},
					"query":          map[string]any{"type": "string", "description": "Substring filter on channel name"},
				},
			},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				srv, _, err := optString(args, "server")
				if err != nil {
					return nil, err
				}
				incThreads, _, err := optBool(args, "includeThreads")
				if err != nil {
					return nil, err
				}
				unreadOnly, _, err := optBool(args, "unreadOnly")
				if err != nil {
					return nil, err
				}
				q, _, err := optNonBlank(args, "query")
				if err != nil {
					return nil, err
				}
				channels, err := service.ListChannelsNormalized(ctx, service.ClientAdapter{SyfoClient: c}, service.ListChannelsOptions{
					ServerSlug:     srv,
					IncludeThreads: incThreads,
					UnreadOnly:     unreadOnly,
					Query:          q,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"channels": channels}, nil
			},
		},
		{
			Name:        "syfo_list_members",
			Description: "List agents and/or human members in a specific channel (if channel is passed) or across the whole Syfo workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"server":  map[string]any{"type": "string", "description": "Workspace slug (defaults to SYFO_SERVER, then the saved session default)"},
					"channel": map[string]any{"type": "string", "description": "Optional channel name/UUID (or thread ref) to list only members inside that channel"},
					"kind":    map[string]any{"type": "string", "enum": []string{"all", "agents", "humans"}, "description": "Filter member kind"},
					"query":   map[string]any{"type": "string", "description": "Substring filter on name, handle, or email"},
				},
			},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				srv, _, err := optString(args, "server")
				if err != nil {
					return nil, err
				}
				ch, _, err := optNonBlank(args, "channel")
				if err != nil {
					return nil, err
				}
				kind, hasKind, err := optString(args, "kind")
				if err != nil {
					return nil, err
				}
				if hasKind && kind != "all" && kind != "agents" && kind != "humans" {
					return nil, fmt.Errorf("Invalid argument %q: must be all, agents, or humans", "kind")
				}
				if kind == "" {
					kind = "all"
				}
				q, _, err := optNonBlank(args, "query")
				if err != nil {
					return nil, err
				}
				return service.ListMembersNormalized(ctx, service.ClientAdapter{SyfoClient: c}, service.ListMembersOptions{
					ServerSlug: srv,
					Channel:    ch,
					Kind:       kind,
					Query:      q,
				})
			},
		},
		{
			Name:        "syfo_list_channel_threads",
			Description: "List active threads (secondary conversations) inside a Syfo channel.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"channel"},
				"properties": map[string]any{
					"channel": map[string]any{"type": "string", "description": "Channel name or UUID"},
					"server":  map[string]any{"type": "string", "description": "Workspace slug (defaults to SYFO_SERVER, then the saved session default)"},
					"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Max threads to return (default 30)"},
					"cursor":  map[string]any{"type": "string", "description": "Pagination cursor"},
				},
			},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				ch, err := reqNonBlank(args, "channel")
				if err != nil {
					return nil, err
				}
				srv, _, err := optString(args, "server")
				if err != nil {
					return nil, err
				}
				limVal, hasLim, err := optIntRange(args, "limit", 1, 100)
				if err != nil {
					return nil, err
				}
				limit := 30
				if hasLim {
					limit = int(limVal)
				}
				cursor, _, err := optString(args, "cursor")
				if err != nil {
					return nil, err
				}
				return service.ListChannelThreadsNormalized(ctx, service.ClientAdapter{SyfoClient: c}, service.ListChannelThreadsOptions{
					ServerSlug: srv,
					Target:     ch,
					Limit:      limit,
					Cursor:     cursor,
				})
			},
		},
		{
			Name:        "syfo_read_messages",
			Description: "Read recent messages from a Syfo channel, thread, or DM. Target can be '#channel-name', channel UUID, '#channel:parentMessageId', 'thread:parentMessageId', or 'dm:@name'.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"target"},
				"properties": map[string]any{
					"target":    map[string]any{"type": "string", "description": "Channel name/UUID, thread ref, or dm:@name"},
					"server":    map[string]any{"type": "string", "description": "Workspace slug (defaults to SYFO_SERVER, then the saved session default)"},
					"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Max messages to return (default 20)"},
					"beforeSeq": map[string]any{"type": "integer", "minimum": 0, "description": "Fetch messages before this sequence number"},
					"afterSeq":  map[string]any{"type": "integer", "minimum": 0, "description": "Fetch messages after this sequence number"},
				},
			},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				target, err := reqNonBlank(args, "target")
				if err != nil {
					return nil, err
				}
				srv, _, err := optString(args, "server")
				if err != nil {
					return nil, err
				}
				limVal, hasLim, err := optIntRange(args, "limit", 1, 100)
				if err != nil {
					return nil, err
				}
				limit := 20
				if hasLim {
					limit = int(limVal)
				}
				beforeVal, hasBefore, err := optIntRange(args, "beforeSeq", 0, maxSafeInt)
				if err != nil {
					return nil, err
				}
				afterVal, hasAfter, err := optIntRange(args, "afterSeq", 0, maxSafeInt)
				if err != nil {
					return nil, err
				}
				var beforePtr, afterPtr *int64
				if hasBefore {
					beforePtr = &beforeVal
				}
				if hasAfter {
					afterPtr = &afterVal
				}
				return service.ReadTargetMessages(ctx, service.ClientAdapter{SyfoClient: c}, service.ReadMessagesOptions{
					ServerSlug: srv,
					Target:     target,
					Limit:      limit,
					BeforeSeq:  beforePtr,
					AfterSeq:   afterPtr,
				})
			},
		},
		{
			Name:        "syfo_upload_attachment",
			Description: "Upload one local file to a Syfo channel, existing thread or DM without posting. Use attachment.id in attachmentIds on syfo_send_message or syfo_create_task for the same channel.",
			InputSchema: map[string]any{"type": "object", "required": []string{"channel", "path"}, "properties": map[string]any{
				"channel": map[string]any{"type": "string"}, "path": map[string]any{"type": "string", "description": "File path on the MCP host"}, "server": map[string]any{"type": "string"},
			}},
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				channel, err := reqNonBlank(args, "channel")
				if err != nil {
					return nil, err
				}
				path, err := reqNonBlank(args, "path")
				if err != nil {
					return nil, err
				}
				server, _, err := optNonBlank(args, "server")
				if err != nil {
					return nil, err
				}
				return service.UploadAttachment(ctx, c, server, channel, path)
			},
		},
		{
			Name:        "syfo_recall_message",
			Description: "Recall a sent Syfo message by its message UUID. Use the message id from syfo_read_messages or syfo_send_message.",
			Annotations: map[string]any{"destructiveHint": true},
			InputSchema: map[string]any{
				"type": "object", "required": []string{"messageId"},
				"properties": map[string]any{
					"messageId": map[string]any{"type": "string", "format": "uuid"},
					"server":    map[string]any{"type": "string", "description": "Workspace slug"},
				},
			},
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				id, err := reqUUID(args, "messageId")
				if err != nil {
					return nil, err
				}
				server, _, err := optNonBlank(args, "server")
				if err != nil {
					return nil, err
				}
				slug, err := c.GetDefaultServer(server)
				if err != nil {
					return nil, err
				}
				return c.RecallMessage(ctx, slug, strings.TrimSpace(id))
			},
		},
		{
			Name:        "syfo_send_message",
			Description: "Send a message to a Syfo channel, thread, or DM as the logged-in human user. Automatically converts plain '@Name' mentions into Syfo structured mentions so mention-only agents wake reliably.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"target", "text"},
				"properties": map[string]any{
					"target":           map[string]any{"type": "string", "description": "Channel name/UUID, thread ref ('#ch:parentMsgId' or 'thread:parentMsgId'), or 'dm:@name'"},
					"text":             map[string]any{"type": "string", "description": "Message markdown body; plain '@Name' mentions are auto-resolved"},
					"attachmentIds":    map[string]any{"type": "array", "items": map[string]any{"type": "string", "format": "uuid"}, "description": "IDs returned by syfo_upload_attachment for this channel"},
					"server":           map[string]any{"type": "string", "description": "Workspace slug (defaults to SYFO_SERVER, then the saved session default)"},
					"mentions":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional explicit agent/human names to ensure are @mentioned"},
					"replyToMessageId": map[string]any{"type": "string", "format": "uuid", "description": "Optional quoted reply message UUID"},
					"clientSendKey":    map[string]any{"type": "string", "description": "Use the same key when retrying a send to avoid duplicates"},
					"waitReplySeconds": map[string]any{"type": "integer", "minimum": 0, "maximum": 300, "description": "Optionally wait up to N seconds via WebSocket for a reply after sending"},
					"waitSender":       map[string]any{"type": "string", "description": "When waiting for reply, filter by sender name substring"},
				},
			},
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				target, err := reqNonBlank(args, "target")
				if err != nil {
					return nil, err
				}
				text, err := reqNonBlank(args, "text")
				if err != nil {
					return nil, err
				}
				ids, err := attachmentIDsFromArgs(args)
				if err != nil {
					return nil, err
				}
				srv, _, err := optString(args, "server")
				if err != nil {
					return nil, err
				}
				mentionsList, err := optStringSlice(args, "mentions")
				if err != nil {
					return nil, err
				}
				replyTo, _, err := optUUID(args, "replyToMessageId")
				if err != nil {
					return nil, err
				}
				sendKey, _, err := optNonBlank(args, "clientSendKey")
				if err != nil {
					return nil, err
				}
				waitSec, _, err := optIntRange(args, "waitReplySeconds", 0, 300)
				if err != nil {
					return nil, err
				}
				waitSender, _, err := optString(args, "waitSender")
				if err != nil {
					return nil, err
				}
				return service.SendToTarget(ctx, service.ClientAdapter{SyfoClient: c}, service.SendOptions{
					ServerSlug:       srv,
					AttachmentIDs:    ids,
					Target:           target,
					Text:             text,
					ExplicitMentions: mentionsList,
					ReplyToMessageID: replyTo,
					ClientSendKey:    sendKey,
					WaitReplySeconds: int(waitSec),
					WaitSender:       waitSender,
				})
			},
		},
		{
			Name:        "syfo_wait_for_reply",
			Description: "Wait for a new message in a Syfo channel, thread, or DM using the real-time WebSocket gateway with HTTP polling fallback.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"target", "afterSeq"},
				"properties": map[string]any{
					"target":         map[string]any{"type": "string", "description": "Channel name/UUID, thread ref, or dm:@name"},
					"server":         map[string]any{"type": "string", "description": "Workspace slug (defaults to SYFO_SERVER, then the saved session default)"},
					"afterSeq":       map[string]any{"type": "integer", "minimum": 0, "description": "Only match messages with seq > afterSeq"},
					"senderFilter":   map[string]any{"type": "string", "description": "Optional sender name substring filter"},
					"timeoutSeconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300, "description": "Max seconds to wait (default 60)"},
				},
			},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				target, err := reqNonBlank(args, "target")
				if err != nil {
					return nil, err
				}
				srv, _, err := optString(args, "server")
				if err != nil {
					return nil, err
				}
				afterSeq, err := reqIntRange(args, "afterSeq", 0, maxSafeInt)
				if err != nil {
					return nil, err
				}
				senderFilter, _, err := optString(args, "senderFilter")
				if err != nil {
					return nil, err
				}
				timeoutVal, hasTimeout, err := optIntRange(args, "timeoutSeconds", 1, 300)
				if err != nil {
					return nil, err
				}
				timeoutSec := int64(60)
				if hasTimeout {
					timeoutSec = timeoutVal
				}
				slug, err := c.GetDefaultServer(srv)
				if err != nil {
					return nil, err
				}
				api := service.ClientAdapter{SyfoClient: c}
				resolved, err := targets.ResolveTarget(ctx, api, slug, target, targets.ResolveOptions{})
				if err != nil {
					return nil, err
				}
				chID := ""
				if resolved.ChannelID != nil {
					chID = *resolved.ChannelID
				}
				parentID := ""
				if resolved.ParentMessageID != nil {
					parentID = *resolved.ParentMessageID
				}
				waited, err := realtime.WaitForReply(ctx, api, realtime.WaitForReplyOptions{
					ServerSlug:      slug,
					ChannelID:       chID,
					ParentMessageID: parentID,
					AfterSeq:        afterSeq,
					SenderFilter:    senderFilter,
					LookUpSelf:      true,
					Timeout:         time.Duration(timeoutSec) * time.Second,
				})
				if err != nil {
					return nil, err
				}
				return service.FormatReplyResult(waited), nil
			},
		},
		{
			Name:        "syfo_search_messages",
			Description: "Search messages across a Syfo workspace or within a specific channel.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"query"},
				"properties": map[string]any{
					"query":   map[string]any{"type": "string", "description": "Search keywords"},
					"server":  map[string]any{"type": "string", "description": "Workspace slug (defaults to SYFO_SERVER, then the saved session default)"},
					"channel": map[string]any{"type": "string", "description": "Optional channel name or UUID filter"},
					"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Max results (default 20)"},
					"offset":  map[string]any{"type": "integer", "minimum": 0, "description": "Pagination offset"},
				},
			},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				q, err := reqNonBlank(args, "query")
				if err != nil {
					return nil, err
				}
				srv, _, err := optString(args, "server")
				if err != nil {
					return nil, err
				}
				ch, _, err := optNonBlank(args, "channel")
				if err != nil {
					return nil, err
				}
				limVal, hasLim, err := optIntRange(args, "limit", 1, 100)
				if err != nil {
					return nil, err
				}
				limit := 20
				if hasLim {
					limit = int(limVal)
				}
				offset, _, err := optIntRange(args, "offset", 0, maxSafeInt)
				if err != nil {
					return nil, err
				}
				return service.SearchServerMessages(ctx, service.ClientAdapter{SyfoClient: c}, service.SearchOptions{
					ServerSlug: srv,
					Query:      q,
					Target:     ch,
					Limit:      limit,
					Offset:     offset,
				})
			},
		},
		{
			Name:        "syfo_mark_read",
			Description: "Mark messages in a Syfo channel or thread as read up to lastReadSeq.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"target", "lastReadSeq"},
				"properties": map[string]any{
					"target":      map[string]any{"type": "string", "description": "Channel name/UUID, thread ref, or dm:@name"},
					"lastReadSeq": map[string]any{"type": "integer", "minimum": 0, "description": "Sequence number to mark as read"},
					"server":      map[string]any{"type": "string", "description": "Workspace slug (defaults to SYFO_SERVER, then the saved session default)"},
				},
			},
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				target, err := reqNonBlank(args, "target")
				if err != nil {
					return nil, err
				}
				lastReadSeq, err := reqIntRange(args, "lastReadSeq", 0, maxSafeInt)
				if err != nil {
					return nil, err
				}
				srv, _, err := optString(args, "server")
				if err != nil {
					return nil, err
				}
				return service.MarkTargetRead(ctx, service.ClientAdapter{SyfoClient: c}, srv, target, lastReadSeq)
			},
		},
		{
			Name:        "syfo_download_attachment",
			Description: "Download a Syfo message attachment by attachmentId to a local path.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"attachmentId"},
				"properties": map[string]any{
					"attachmentId": map[string]any{"type": "string", "format": "uuid", "description": "Attachment UUID"},
					"outPath":      map[string]any{"type": "string", "description": "Destination file or directory path"},
					"overwrite":    map[string]any{"type": "boolean", "description": "Allow replacement of an existing regular file"},
				},
			},
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				attID, err := reqUUID(args, "attachmentId")
				if err != nil {
					return nil, err
				}
				outPath, _, err := optString(args, "outPath")
				if err != nil {
					return nil, err
				}
				overwrite, _, err := optBool(args, "overwrite")
				if err != nil {
					return nil, err
				}
				return service.SaveAttachmentToFile(ctx, service.ClientAdapter{SyfoClient: c}, service.SaveAttachmentOptions{
					AttachmentID: attID,
					OutPath:      outPath,
					Overwrite:    overwrite,
				})
			},
		},
		{
			Name:        "syfo_check_update",
			Description: "Check whether a newer GitHub release of syfo-bridge is available.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"useCache": map[string]any{"type": "boolean", "description": "Use cached check result if fresh (default false)"},
				},
				"additionalProperties": false,
			},
			Annotations: readOnly,
			Handler: func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
				useCache, _, err := optBool(args, "useCache")
				if err != nil {
					return nil, err
				}
				return update.Check(ctx, update.CheckOptions{
					CachePath: update.CachePathForSession(c.SessionPath),
					UseCache:  useCache,
				})
			},
		},
	}
	tools = append(tools, strictTools(observabilityTools(readOnly))...)
	tools = append(tools, taskTools(readOnly)...)
	return append(tools, subagentTools(readOnly)...)
}

// ServerOptions configures the Syfo MCP server.
type ServerOptions struct {
	ConfigDir   string
	SessionPath string
}

// Server serves the Syfo MCP protocol over newline-delimited JSON-RPC 2.0 stdio.
type Server struct {
	tools       []toolDefinition
	toolMap     map[string]toolDefinition
	sessionPath string
}

// NewServer constructs a Syfo MCP server with the registered tools.
func NewServer() *Server {
	return NewServerWithOptions(ServerOptions{})
}

// NewServerWithOptions constructs a Syfo MCP server with explicit configuration options.
func NewServerWithOptions(opts ServerOptions) *Server {
	tools := buildTools()
	m := make(map[string]toolDefinition, len(tools))
	for _, t := range tools {
		m[t.Name] = t
	}
	sessionPath := strings.TrimSpace(opts.SessionPath)
	if sessionPath == "" && strings.TrimSpace(opts.ConfigDir) != "" {
		sessionPath = session.SessionPathForConfigDir(opts.ConfigDir)
	}
	return &Server{tools: tools, toolMap: m, sessionPath: sessionPath}
}

// ServeStdio reads JSON-RPC 2.0 messages from in and writes responses to out until EOF or ctx cancellation.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	var writeMu sync.Mutex
	send := func(resp rpcResponse) {
		b, err := json.Marshal(resp)
		if err != nil {
			return
		}
		writeMu.Lock()
		_, _ = out.Write(append(b, '\n'))
		writeMu.Unlock()
	}

	var inflightMu sync.Mutex
	inflight := make(map[string]context.CancelFunc)
	var wg sync.WaitGroup

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			send(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "Parse error"},
			})
			continue
		}

		// Handle notifications (no ID)
		if len(req.ID) == 0 || string(req.ID) == "null" {
			if req.Method == "notifications/cancelled" {
				var params struct {
					RequestID json.RawMessage `json:"requestId"`
				}
				if err := json.Unmarshal(req.Params, &params); err == nil && len(params.RequestID) > 0 {
					key := canonicalID(params.RequestID)
					inflightMu.Lock()
					if cancel, ok := inflight[key]; ok {
						cancel()
					}
					inflightMu.Unlock()
				}
			}
			continue
		}

		switch req.Method {
		case "initialize":
			var params struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(req.Params, &params)
			proto := params.ProtocolVersion
			if proto == "" {
				proto = "2024-11-05"
			}
			send(rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"protocolVersion": proto,
					"capabilities": map[string]any{
						"tools": map[string]any{},
					},
					"serverInfo": map[string]any{
						"name":    ServerName,
						"version": ServerVersion(),
					},
				},
			})

		case "ping":
			send(rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result:  map[string]any{},
			})

		case "tools/list":
			list := make([]map[string]any, 0, len(s.tools))
			for _, t := range s.tools {
				entry := map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"inputSchema": t.InputSchema,
				}
				if t.Annotations != nil {
					entry["annotations"] = t.Annotations
				}
				list = append(list, entry)
			}
			send(rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result:  map[string]any{"tools": list},
			})

		case "tools/call":
			reqCopy := req
			idKey := canonicalID(reqCopy.ID)
			reqCtx, cancel := context.WithCancel(ctx)
			inflightMu.Lock()
			inflight[idKey] = cancel
			inflightMu.Unlock()

			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() {
					cancel()
					inflightMu.Lock()
					delete(inflight, idKey)
					inflightMu.Unlock()
				}()

				var params struct {
					Name      string         `json:"name"`
					Arguments map[string]any `json:"arguments"`
				}
				if err := json.Unmarshal(reqCopy.Params, &params); err != nil {
					send(rpcResponse{
						JSONRPC: "2.0",
						ID:      reqCopy.ID,
						Error:   &rpcError{Code: -32602, Message: "Invalid params"},
					})
					return
				}
				tool, ok := s.toolMap[params.Name]
				if !ok {
					send(rpcResponse{
						JSONRPC: "2.0",
						ID:      reqCopy.ID,
						Error:   &rpcError{Code: -32602, Message: "Unknown tool: " + params.Name},
					})
					return
				}
				if params.Arguments == nil {
					params.Arguments = map[string]any{}
				}
				c, err := client.New(client.Options{SessionPath: s.sessionPath})
				if err != nil {
					send(rpcResponse{JSONRPC: "2.0", ID: reqCopy.ID, Result: errResult(err)})
					return
				}
				res, err := tool.Handler(reqCtx, c, params.Arguments)
				if reqCtx.Err() != nil && errors.Is(reqCtx.Err(), context.Canceled) {
					return
				}
				if err != nil {
					send(rpcResponse{JSONRPC: "2.0", ID: reqCopy.ID, Result: errResult(err)})
					return
				}
				send(rpcResponse{JSONRPC: "2.0", ID: reqCopy.ID, Result: okResult(res)})
			}()

		default:
			send(rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32601, Message: "Method not found: " + req.Method},
			})
		}
	}

	inflightMu.Lock()
	for _, cancel := range inflight {
		cancel()
	}
	inflightMu.Unlock()
	wg.Wait()
	return scanner.Err()
}

func canonicalID(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(b)
}

func attachmentIDsFromArgs(args map[string]any) ([]string, error) {
	ids, err := optStringSlice(args, "attachmentIds")
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		ids[i] = strings.TrimSpace(id)
		if !targets.IsUUID(ids[i]) {
			return nil, fmt.Errorf("attachmentIds must contain UUIDs")
		}
	}
	return ids, nil
}
