package service

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/mentions"
	"github.com/mitian233/syfo-bridge-go/internal/realtime"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
)

// API is the subset of SyfoClient methods used by the service layer.
type API interface {
	targets.API
	realtime.API
	GetDefaultServer(override string) (string, error)
	HasCookies() bool
	GetBaseURL() string
	GetSessionPath() string
	ListChannelThreads(ctx context.Context, slug, channelID string, opts client.ListChannelThreadsOptions) (map[string]any, error)
	SendMessage(ctx context.Context, slug, channelID string, opts client.SendMessageOptions) (map[string]any, error)
	MarkRead(ctx context.Context, slug, channelID string, lastReadSeq int64) (map[string]any, error)
	SearchMessages(ctx context.Context, slug string, opts client.SearchMessagesOptions) (map[string]any, error)
	DownloadAttachment(ctx context.Context, attachmentID string) (*http.Response, error)
}

// ClientAdapter wraps *client.SyfoClient to implement service.API.
type ClientAdapter struct {
	*client.SyfoClient
}

func (a ClientAdapter) GetBaseURL() string     { return a.SyfoClient.BaseURL }
func (a ClientAdapter) GetSessionPath() string { return a.SyfoClient.SessionPath }
func (a ClientAdapter) GetWSURL() string       { return a.SyfoClient.WSURL }

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

func strPtrOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func mapVal(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[key].(map[string]any)
	return v
}

func mapSlice(m map[string]any, key string) []map[string]any {
	if m == nil {
		return nil
	}
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

func numVal(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	default:
		return 0
	}
}

func boolVal(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func rootChannelID(resolved *targets.ResolvedTarget) string {
	if id := strVal(resolved.Channel, "parentChannelId"); id != "" {
		return id
	}
	if id := strVal(resolved.ParentMessage, "channelId"); id != "" {
		return id
	}
	if resolved.ChannelID != nil {
		return *resolved.ChannelID
	}
	return ""
}

func stringFields(source map[string]any, keys []string) map[string]any {
	out := make(map[string]any)
	if source == nil {
		return out
	}
	for _, k := range keys {
		if s, ok := source[k].(string); ok {
			out[k] = s
		}
	}
	return out
}

// GetAuthStatus inspects the current session cookie against /api/auth/get-session.
func GetAuthStatus(ctx context.Context, api API) (map[string]any, error) {
	if !api.HasCookies() {
		return map[string]any{
			"authenticated": false,
			"baseUrl":       api.GetBaseURL(),
			"sessionPath":   api.GetSessionPath(),
			"user":          nil,
			"session":       nil,
		}, nil
	}
	data, err := api.GetSession(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return map[string]any{
			"authenticated": false,
			"baseUrl":       api.GetBaseURL(),
			"sessionPath":   api.GetSessionPath(),
			"error":         client.FormatError(err).Message,
			"user":          nil,
			"session":       nil,
		}, nil
	}
	rawUser := mapVal(data, "user")
	user := stringFields(rawUser, []string{"id", "name", "email"})
	if rawUser != nil {
		if ev, ok := rawUser["emailVerified"].(bool); ok {
			user["emailVerified"] = ev
		}
	}
	rawSession := mapVal(data, "session")
	sess := stringFields(rawSession, []string{"id", "expiresAt", "updatedAt"})
	hasUser := strVal(user, "id") != ""
	hasSess := strVal(sess, "id") != ""
	var userOut, sessOut any
	if hasUser {
		userOut = user
	}
	if hasSess {
		sessOut = sess
	}
	return map[string]any{
		"authenticated": hasUser && hasSess,
		"baseUrl":       api.GetBaseURL(),
		"sessionPath":   api.GetSessionPath(),
		"user":          userOut,
		"session":       sessOut,
	}, nil
}

// ListChannelsOptions configures ListChannelsNormalized.
type ListChannelsOptions struct {
	ServerSlug     string
	IncludeThreads bool
	UnreadOnly     bool
	Query          string
}

// ListChannelsNormalized returns normalized, filtered active channels.
func ListChannelsNormalized(ctx context.Context, api API, opts ListChannelsOptions) ([]map[string]any, error) {
	slug, err := api.GetDefaultServer(opts.ServerSlug)
	if err != nil {
		return nil, err
	}
	res, err := api.ListChannels(ctx, slug, client.ListChannelsOptions{IncludeThreads: opts.IncludeThreads})
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(opts.Query))
	out := make([]map[string]any, 0)
	for _, c := range mapSlice(res, "channels") {
		if c["archivedAt"] != nil && c["archivedAt"] != "" {
			continue
		}
		unread := numVal(c, "unreadCount")
		mention := numVal(c, "mentionCount")
		if opts.UnreadOnly && unread <= 0 && mention <= 0 {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(strVal(c, "name")), q) {
			continue
		}
		var lastSeq any
		if v, ok := c["lastMessageSeq"]; ok && v != nil {
			lastSeq = v
		}
		out = append(out, map[string]any{
			"id":              c["id"],
			"name":            c["name"],
			"type":            c["type"],
			"visibility":      c["visibility"],
			"wakePolicy":      c["wakePolicy"],
			"parentChannelId": strPtrOrNil(strVal(c, "parentChannelId")),
			"parentMessageId": strPtrOrNil(strVal(c, "parentMessageId")),
			"lastMessageSeq":  lastSeq,
			"unreadCount":     int64(unread),
			"mentionCount":    int64(mention),
			"isMember":        boolVal(c, "isMember"),
		})
	}
	return out, nil
}

// ListMembersOptions configures ListMembersNormalized.
type ListMembersOptions struct {
	ServerSlug string
	Channel    string
	Kind       string
	Query      string
}

// ListMembersNormalized returns agents and humans for either a channel or the entire workspace.
func ListMembersNormalized(ctx context.Context, api API, opts ListMembersOptions) (map[string]any, error) {
	slug, err := api.GetDefaultServer(opts.ServerSlug)
	if err != nil {
		return nil, err
	}
	kind := opts.Kind
	if kind == "" {
		kind = "all"
	}
	needAgents := kind == "all" || kind == "agents"
	needHumans := kind == "all" || kind == "humans"
	q := strings.ToLower(strings.TrimSpace(opts.Query))

	if opts.Channel != "" {
		resolved, err := targets.ResolveTarget(ctx, api, slug, opts.Channel, targets.ResolveOptions{})
		if err != nil {
			return nil, err
		}
		memberChID := rootChannelID(resolved)
		if memberChID == "" {
			return nil, fmt.Errorf(`Could not resolve channel for "%s"`, opts.Channel)
		}
		res, err := api.ListChannelMembers(ctx, slug, memberChID)
		if err != nil {
			return nil, err
		}
		agents := make([]map[string]any, 0)
		humans := make([]map[string]any, 0)
		for _, m := range mapSlice(res, "members") {
			isAgent := strVal(m, "kind") == "agent" || strVal(m, "agentId") != ""
			if isAgent {
				if !needAgents {
					continue
				}
				name := firstNonEmpty(strVal(m, "displayName"), strVal(m, "name"), strVal(m, "handle"), strVal(m, "agentId"))
				if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains(strings.ToLower(strVal(m, "handle")), q) {
					continue
				}
				agents = append(agents, map[string]any{
					"type":        "agent",
					"id":          firstNonEmpty(strVal(m, "agentId"), strVal(m, "id")),
					"name":        name,
					"handle":      strPtrOrNil(strVal(m, "handle")),
					"status":      strPtrOrNil(strVal(m, "status")),
					"description": strPtrOrNil(strVal(m, "description")),
					"ownerName":   strPtrOrNil(strVal(m, "agentOwnerName")),
				})
			} else {
				if !needHumans {
					continue
				}
				name := firstNonEmpty(strVal(m, "name"), strVal(m, "displayName"), strVal(m, "handle"), strVal(m, "userId"))
				if q != "" && !strings.Contains(strings.ToLower(name), q) &&
					!strings.Contains(strings.ToLower(strVal(m, "handle")), q) &&
					!strings.Contains(strings.ToLower(strVal(m, "email")), q) {
					continue
				}
				humans = append(humans, map[string]any{
					"type":   "user",
					"id":     firstNonEmpty(strVal(m, "userId"), strVal(m, "id")),
					"name":   name,
					"handle": strPtrOrNil(strVal(m, "handle")),
					"role":   strPtrOrNil(strVal(m, "role")),
					"email":  strPtrOrNil(strVal(m, "email")),
				})
			}
		}
		return map[string]any{
			"scope":       "channel",
			"channelId":   memberChID,
			"channelName": strPtrOrNil(strVal(resolved.Channel, "name")),
			"agents":      agents,
			"humans":      humans,
		}, nil
	}

	var (
		agentsRes  map[string]any
		membersRes map[string]any
		agentsErr  error
		membersErr error
		wg         sync.WaitGroup
	)
	if needAgents {
		wg.Add(1)
		go func() {
			defer wg.Done()
			agentsRes, agentsErr = api.ListAgents(ctx, slug)
		}()
	}
	if needHumans {
		wg.Add(1)
		go func() {
			defer wg.Done()
			membersRes, membersErr = api.ListMembers(ctx, slug)
		}()
	}
	wg.Wait()
	if agentsErr != nil {
		return nil, agentsErr
	}
	if membersErr != nil {
		return nil, membersErr
	}

	agents := make([]map[string]any, 0)
	for _, a := range mapSlice(agentsRes, "agents") {
		if q != "" && !strings.Contains(strings.ToLower(strVal(a, "name")), q) &&
			!strings.Contains(strings.ToLower(strVal(a, "displayName")), q) {
			continue
		}
		agents = append(agents, map[string]any{
			"type":        "agent",
			"id":          a["id"],
			"name":        firstNonEmpty(strVal(a, "displayName"), strVal(a, "name")),
			"handle":      a["name"],
			"status":      strPtrOrNil(strVal(a, "status")),
			"description": strPtrOrNil(strVal(a, "description")),
		})
	}

	humans := make([]map[string]any, 0)
	for _, m := range mapSlice(membersRes, "members") {
		if q != "" && !strings.Contains(strings.ToLower(strVal(m, "name")), q) &&
			!strings.Contains(strings.ToLower(strVal(m, "handle")), q) &&
			!strings.Contains(strings.ToLower(strVal(m, "email")), q) {
			continue
		}
		humans = append(humans, map[string]any{
			"type":   "user",
			"id":     m["userId"],
			"name":   firstNonEmpty(strVal(m, "name"), strVal(m, "accountName"), strVal(m, "handle")),
			"handle": strPtrOrNil(strVal(m, "handle")),
			"role":   strPtrOrNil(strVal(m, "role")),
			"email":  strPtrOrNil(strVal(m, "email")),
		})
	}

	return map[string]any{
		"scope":  "workspace",
		"agents": agents,
		"humans": humans,
	}, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// ListChannelThreadsOptions configures ListChannelThreadsNormalized.
type ListChannelThreadsOptions struct {
	ServerSlug string
	Target     string
	Limit      int
	Cursor     string
}

// ListChannelThreadsNormalized resolves the root channel and lists its threads.
func ListChannelThreadsNormalized(ctx context.Context, api API, opts ListChannelThreadsOptions) (map[string]any, error) {
	slug, err := api.GetDefaultServer(opts.ServerSlug)
	if err != nil {
		return nil, err
	}
	resolved, err := targets.ResolveTarget(ctx, api, slug, opts.Target, targets.ResolveOptions{})
	if err != nil {
		return nil, err
	}
	parentChID := rootChannelID(resolved)
	if parentChID == "" {
		return nil, fmt.Errorf(`Could not resolve channel for "%s"`, opts.Target)
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 30
	}
	return api.ListChannelThreads(ctx, slug, parentChID, client.ListChannelThreadsOptions{
		Limit:  &limit,
		Cursor: opts.Cursor,
	})
}

// FormatMessageSummary normalizes a Syfo message object.
func FormatMessageSummary(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	mentionsVal := m["mentions"]
	if mentionsVal == nil {
		mentionsVal = []any{}
	}
	var replyTo any
	if rt := mapVal(m, "replyTo"); rt != nil {
		replyTo = map[string]any{
			"messageId":  rt["messageId"],
			"senderName": rt["senderName"],
			"snippet":    rt["snippet"],
		}
	}
	attachments := make([]map[string]any, 0)
	for _, a := range mapSlice(m, "attachments") {
		attachments = append(attachments, map[string]any{
			"id":        firstNonEmpty(strVal(a, "id"), strVal(a, "attachmentId")),
			"filename":  a["filename"],
			"mimeType":  a["mimeType"],
			"sizeBytes": a["sizeBytes"],
		})
	}
	artifacts := make([]map[string]any, 0)
	for _, a := range mapSlice(m, "artifacts") {
		artifacts = append(artifacts, map[string]any{
			"id":    firstNonEmpty(strVal(a, "artifactId"), strVal(a, "id")),
			"title": a["title"],
			"kind":  a["kind"],
			"url":   strPtrOrNil(strVal(a, "url")),
		})
	}
	var replyCount any = 0
	if rc, ok := m["replyCount"]; ok && rc != nil {
		replyCount = rc
	}
	return map[string]any{
		"id":          m["id"],
		"seq":         m["seq"],
		"createdAt":   m["createdAt"],
		"senderType":  m["senderType"],
		"senderId":    m["senderId"],
		"senderName":  m["senderName"],
		"content":     m["content"],
		"mentions":    mentionsVal,
		"replyCount":  replyCount,
		"threadId":    strPtrOrNil(strVal(m, "threadId")),
		"replyTo":     replyTo,
		"attachments": attachments,
		"artifacts":   artifacts,
	}
}

var paginationKeys = []string{
	"hasMore", "hasMoreBefore", "hasMoreAfter",
	"cursor", "nextCursor", "nextBeforeSeq", "nextAfterSeq",
	"nextOffset", "pagination",
}

func copyPaginationFields(dst, src map[string]any) {
	if src == nil {
		return
	}
	for _, k := range paginationKeys {
		if v, ok := src[k]; ok {
			dst[k] = v
		}
	}
}

// ReadMessagesOptions configures ReadTargetMessages.
type ReadMessagesOptions struct {
	ServerSlug    string
	Target        string
	Limit         int
	BeforeSeq     *int64
	AfterSeq      *int64
	ThreadReplies *bool
}

// ReadTargetMessages reads messages from a channel, thread, or DM.
func ReadTargetMessages(ctx context.Context, api API, opts ReadMessagesOptions) (map[string]any, error) {
	slug, err := api.GetDefaultServer(opts.ServerSlug)
	if err != nil {
		return nil, err
	}
	resolved, err := targets.ResolveTarget(ctx, api, slug, opts.Target, targets.ResolveOptions{})
	if err != nil {
		return nil, err
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 20
	}
	threadReplies := true
	if opts.ThreadReplies != nil {
		threadReplies = *opts.ThreadReplies
	}

	if resolved.Kind == "thread" && resolved.ParentMessageID != nil {
		res, err := api.GetThread(ctx, slug, *resolved.ParentMessageID, client.GetThreadOptions{
			Limit:     &limit,
			BeforeSeq: opts.BeforeSeq,
			AfterSeq:  opts.AfterSeq,
		})
		if err != nil {
			return nil, err
		}
		msgs := make([]map[string]any, 0)
		for _, m := range mapSlice(res, "messages") {
			msgs = append(msgs, FormatMessageSummary(m))
		}
		var parentMsg any
		if pm := mapVal(res, "parentMessage"); pm != nil {
			parentMsg = FormatMessageSummary(pm)
		}
		var following any
		if f, ok := res["following"]; ok {
			following = f
		}
		out := map[string]any{
			"target":        resolved,
			"parentMessage": parentMsg,
			"messages":      msgs,
			"following":     following,
		}
		copyPaginationFields(out, res)
		return out, nil
	}

	chID := ""
	if resolved.ChannelID != nil {
		chID = *resolved.ChannelID
	}
	res, err := api.ListMessages(ctx, slug, chID, client.ListMessagesOptions{
		Limit:         &limit,
		BeforeSeq:     opts.BeforeSeq,
		AfterSeq:      opts.AfterSeq,
		ThreadReplies: threadReplies,
	})
	if err != nil {
		return nil, err
	}
	msgs := make([]map[string]any, 0)
	for _, m := range mapSlice(res, "messages") {
		msgs = append(msgs, FormatMessageSummary(m))
	}
	out := map[string]any{
		"target":        resolved,
		"parentMessage": nil,
		"messages":      msgs,
	}
	copyPaginationFields(out, res)
	return out, nil
}

func channelMemberKeys(ctx context.Context, api API, slug, channelID string) (map[string]bool, error) {
	if channelID == "" {
		return nil, nil
	}
	res, err := api.ListChannelMembers(ctx, slug, channelID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, nil
	}
	keys := make(map[string]bool)
	for _, m := range mapSlice(res, "members") {
		if strVal(m, "kind") == "agent" || strVal(m, "agentId") != "" {
			keys["agent:"+firstNonEmpty(strVal(m, "agentId"), strVal(m, "id"))] = true
		} else {
			keys["user:"+firstNonEmpty(strVal(m, "userId"), strVal(m, "id"))] = true
		}
	}
	return keys, nil
}

// SendOptions configures SendToTarget.
type SendOptions struct {
	ServerSlug            string
	Target                string
	Text                  string
	ExplicitMentions      []string
	ReplyToMessageID      string
	AttachmentIDs         []string
	ClientSendKey         string
	CreateThreadIfMissing *bool
	CheckMembership       *bool
	WaitReplySeconds      int
	WaitSender            string
	Dial                  realtime.Dialer
}

// FormatReplyResult formats a realtime.WaitResult for CLI and MCP responses.
func FormatReplyResult(waited *realtime.WaitResult) map[string]any {
	msgs := make([]map[string]any, 0, len(waited.Messages))
	for _, m := range waited.Messages {
		msgs = append(msgs, FormatMessageSummary(m))
	}
	return map[string]any{
		"timedOut": waited.TimedOut,
		"error":    nil,
		"source":   waited.Source,
		"messages": msgs,
	}
}

// SendToTarget resolves mentions, ensures thread/DM exists, sends the message, and optionally waits for a reply.
func SendToTarget(ctx context.Context, api API, opts SendOptions) (map[string]any, error) {
	if strings.TrimSpace(opts.Text) == "" {
		return nil, errors.New("Message body is empty")
	}
	slug, err := api.GetDefaultServer(opts.ServerSlug)
	if err != nil {
		return nil, err
	}
	createThread := true
	if opts.CreateThreadIfMissing != nil {
		createThread = *opts.CreateThreadIfMissing
	}
	checkMembership := true
	if opts.CheckMembership != nil {
		checkMembership = *opts.CheckMembership
	}

	isDM := strings.HasPrefix(strings.ToLower(strings.TrimSpace(opts.Target)), "dm:")
	hasMentions := strings.Contains(opts.Text, "@") || len(opts.ExplicitMentions) > 0

	var dir *targets.Directory
	if hasMentions || isDM {
		dir, err = targets.LoadDirectory(ctx, api, slug)
		if err != nil {
			return nil, err
		}
	}

	var resolved *targets.ResolvedTarget
	if !isDM {
		resolved, err = targets.ResolveTarget(ctx, api, slug, opts.Target, targets.ResolveOptions{})
		if err != nil {
			return nil, err
		}
	}

	rootID := ""
	if resolved != nil {
		rootID = rootChannelID(resolved)
	}
	var memberKeys map[string]bool
	if checkMembership && hasMentions && resolved != nil && resolved.Kind != "dm" {
		memberKeys, err = channelMemberKeys(ctx, api, slug, rootID)
		if err != nil {
			return nil, err
		}
	}

	var agents, members []map[string]any
	if dir != nil {
		agents = dir.Agents
		members = dir.Members
	}
	mentionRes := mentions.ResolveMentions(opts.Text, mentions.ResolveOptions{
		Agents:        agents,
		Members:       members,
		ExplicitNames: opts.ExplicitMentions,
		MemberKeys:    memberKeys,
	})

	warnings := make([]string, 0)
	if len(mentionRes.Unresolved) > 0 {
		parts := make([]string, len(mentionRes.Unresolved))
		for i, name := range mentionRes.Unresolved {
			parts[i] = "@" + name
		}
		warnings = append(warnings, "Unresolved @mentions: "+strings.Join(parts, ", "))
	}
	if len(mentionRes.Ambiguous) > 0 {
		parts := make([]string, len(mentionRes.Ambiguous))
		for i, name := range mentionRes.Ambiguous {
			parts[i] = "@" + name
		}
		warnings = append(warnings, "Ambiguous @mentions: "+strings.Join(parts, ", "))
	}
	for _, m := range mentionRes.Mentions {
		if memberKeys != nil && !memberKeys[m.Type+":"+m.ID] {
			warnings = append(warnings, fmt.Sprintf(`Mentioned %s "%s" is not a member of this channel.`, m.Type, m.Name))
		}
	}

	if isDM {
		resolved, err = targets.ResolveTarget(ctx, api, slug, opts.Target, targets.ResolveOptions{
			CreateIfMissing: true,
			Directory:       dir,
		})
		if err != nil {
			return nil, err
		}
	} else if resolved.Kind == "thread" && resolved.ChannelID == nil {
		if !createThread {
			return nil, errors.New("Thread does not exist yet")
		}
		resolved, err = targets.CreateResolvedThread(ctx, api, slug, resolved)
		if err != nil {
			return nil, err
		}
	}

	if resolved.Kind != "dm" && strVal(resolved.Channel, "wakePolicy") == "mention_only" && len(mentionRes.Mentions) == 0 {
		chName := firstNonEmpty(strVal(resolved.Channel, "name"), rootID)
		warnings = append(warnings, fmt.Sprintf(`Channel "%s" only wakes agents when they are @mentioned.`, chName))
	}

	chID := ""
	if resolved.ChannelID != nil {
		chID = *resolved.ChannelID
	}
	sendRes, err := api.SendMessage(ctx, slug, chID, client.SendMessageOptions{
		Content:          mentionRes.Content,
		Mentions:         mentionRes.Mentions,
		ReplyToMessageID: opts.ReplyToMessageID,
		AttachmentIDs:    opts.AttachmentIDs,
		ClientSendKey:    opts.ClientSendKey,
		OnSessionError: func(e error) {
			warnings = append(warnings, "Could not save session cookies: "+client.FormatError(e).Message)
		},
	})
	if err != nil {
		return nil, err
	}

	var sent map[string]any
	if msg := mapVal(sendRes, "message"); msg != nil {
		sent = FormatMessageSummary(msg)
	} else {
		sent = sendRes
	}

	var reply any
	if opts.WaitReplySeconds > 0 {
		seq, ok := extractSafeInt(sent["seq"])
		if !ok {
			reply = map[string]any{
				"timedOut": false,
				"error":    "The sent message did not include a usable sequence number",
				"source":   "error",
				"messages": []any{},
			}
		} else {
			ignoreSelf := ""
			if strVal(sent, "senderType") == "user" {
				ignoreSelf = strVal(sent, "senderId")
			}
			lookUpSelf := strVal(sent, "senderId") == "" || strVal(sent, "senderType") != "user"
			parentID := ""
			if resolved.ParentMessageID != nil {
				parentID = *resolved.ParentMessageID
			}
			waited, waitErr := realtime.WaitForReply(ctx, api, realtime.WaitForReplyOptions{
				ServerSlug:       slug,
				ChannelID:        chID,
				ParentMessageID:  parentID,
				AfterSeq:         seq,
				SenderFilter:     opts.WaitSender,
				IgnoreSelfUserID: ignoreSelf,
				LookUpSelf:       lookUpSelf,
				Timeout:          time.Duration(opts.WaitReplySeconds) * time.Second,
				Dial:             opts.Dial,
			})
			if waitErr != nil {
				src := "error"
				if ctx.Err() != nil {
					src = "aborted"
				}
				reply = map[string]any{
					"timedOut": false,
					"error":    client.FormatError(waitErr).Message,
					"source":   src,
					"messages": []any{},
				}
			} else {
				reply = FormatReplyResult(waited)
			}
		}
	}

	return map[string]any{
		"target": map[string]any{
			"kind":            resolved.Kind,
			"channelId":       resolved.ChannelID,
			"parentMessageId": resolved.ParentMessageID,
			"name":            strPtrOrNil(strVal(resolved.Channel, "name")),
		},
		"sent":             sent,
		"resolvedMentions": mentionRes.Mentions,
		"warnings":         warnings,
		"reply":            reply,
	}, nil
}

func extractSafeInt(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return 0, false
		}
		i := int64(n)
		return i, i >= 0 && i <= 9007199254740991
	case int:
		return int64(n), n >= 0
	case int64:
		return n, n >= 0 && n <= 9007199254740991
	default:
		return 0, false
	}
}

// MarkTargetRead marks a channel or thread as read up to lastReadSeq.
func MarkTargetRead(ctx context.Context, api API, serverSlug, target string, lastReadSeq int64) (map[string]any, error) {
	slug, err := api.GetDefaultServer(serverSlug)
	if err != nil {
		return nil, err
	}
	resolved, err := targets.ResolveTarget(ctx, api, slug, target, targets.ResolveOptions{})
	if err != nil {
		return nil, err
	}
	if resolved.Kind == "thread" && resolved.ChannelID == nil {
		return map[string]any{"ok": false, "reason": "no_thread"}, nil
	}
	return api.MarkRead(ctx, slug, *resolved.ChannelID, lastReadSeq)
}

// SearchOptions configures SearchServerMessages.
type SearchOptions struct {
	ServerSlug string
	Query      string
	Target     string
	Limit      int
	Offset     int64
}

// SearchServerMessages searches messages across a workspace or within a target channel/thread.
func SearchServerMessages(ctx context.Context, api API, opts SearchOptions) (map[string]any, error) {
	slug, err := api.GetDefaultServer(opts.ServerSlug)
	if err != nil {
		return nil, err
	}
	channelID := ""
	if opts.Target != "" {
		resolved, err := targets.ResolveTarget(ctx, api, slug, opts.Target, targets.ResolveOptions{})
		if err != nil {
			return nil, err
		}
		if resolved.Kind == "thread" && resolved.ChannelID == nil {
			return map[string]any{"results": []any{}, "hasMore": false}, nil
		}
		if resolved.ChannelID != nil {
			channelID = *resolved.ChannelID
		}
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 20
	}
	offset := opts.Offset
	res, err := api.SearchMessages(ctx, slug, client.SearchMessagesOptions{
		Q:         opts.Query,
		Type:      "all",
		ChannelID: channelID,
		Limit:     &limit,
		Offset:    &offset,
	})
	if err != nil {
		return nil, err
	}
	results := res["results"]
	if results == nil {
		results = []any{}
	}
	out := map[string]any{
		"results": results,
		"hasMore": boolVal(res, "hasMore"),
	}
	copyPaginationFields(out, res)
	return out, nil
}

// --- Attachment Download & Filename Security ---

var (
	extFilenameRe     = regexp.MustCompile(`^([^']+)'[^']*'([^']*)$`)
	unsafeFilenameRe  = regexp.MustCompile(`[\\/:\x00-\x1f\x7f]`)
	trailingDotSpace  = regexp.MustCompile(`[. ]$`)
	dispositionParam  = regexp.MustCompile(`;\s*([^=;\s]+)\s*=\s*(?:"((?:\\.|[^"\\])*)"|([^;]*))`)
	quotedEscapes     = regexp.MustCompile(`\\(["\\])`)
	percentHexRe      = regexp.MustCompile(`(?i)%([0-9a-f]{2})`)
)

func decodeExtendedFilename(value string) (string, error) {
	parts := extFilenameRe.FindStringSubmatch(value)
	if parts == nil {
		return "", errors.New("Invalid attachment filename encoding")
	}
	charset := strings.ToLower(parts[1])
	encoded := parts[2]
	if charset == "utf-8" {
		decoded, err := url.PathUnescape(encoded)
		if err != nil {
			return "", errors.New("Invalid attachment filename encoding")
		}
		return decoded, nil
	}
	if charset == "iso-8859-1" {
		// Reject stray '%' not followed by two hex digits
		for i := 0; i < len(encoded); i++ {
			if encoded[i] == '%' {
				if i+2 >= len(encoded) {
					return "", errors.New("Invalid attachment filename encoding")
				}
				if _, err := hex.DecodeString(encoded[i+1 : i+3]); err != nil {
					return "", errors.New("Invalid attachment filename encoding")
				}
				i += 2
			}
		}
		var b strings.Builder
		for i := 0; i < len(encoded); i++ {
			if encoded[i] == '%' {
				v, _ := strconv.ParseUint(encoded[i+1:i+3], 16, 8)
				b.WriteRune(rune(v))
				i += 2
			} else {
				b.WriteByte(encoded[i])
			}
		}
		return b.String(), nil
	}
	return "", errors.New("Invalid attachment filename encoding")
}

func safeFilename(value string) (string, error) {
	if value == "" || unsafeFilenameRe.MatchString(value) || trailingDotSpace.MatchString(value) || strings.TrimSpace(value) == "" {
		return "", errors.New("Unsafe attachment filename")
	}
	return value, nil
}

func inferAttachmentFilename(disposition, attachmentID string) (string, error) {
	params := make(map[string]string)
	matches := dispositionParam.FindAllStringSubmatch(disposition, -1)
	for _, m := range matches {
		key := strings.ToLower(m[1])
		if key != "filename*" && key != "filename" {
			continue
		}
		if _, dup := params[key]; dup {
			return "", errors.New("Duplicate attachment filename parameter")
		}
		if m[2] != "" || strings.Contains(m[0], `""`) {
			params[key] = quotedEscapes.ReplaceAllString(m[2], "$1")
		} else {
			params[key] = strings.TrimSpace(m[3])
		}
	}
	if extVal, ok := params["filename*"]; ok {
		decoded, err := decodeExtendedFilename(extVal)
		if err != nil {
			if _, hasFallback := params["filename"]; !hasFallback {
				return "", errors.New("Invalid attachment filename encoding")
			}
		} else {
			return safeFilename(decoded)
		}
	}
	if fn, ok := params["filename"]; ok {
		return safeFilename(fn)
	}
	safe, err := safeFilename(attachmentID)
	if err != nil {
		return "", err
	}
	return safe + ".bin", nil
}

func rejectAttachmentLinks(destination string) error {
	clean := filepath.Clean(destination)
	for {
		info, err := os.Lstat(clean)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return errors.New("Attachment destination must not pass through a symbolic link")
		}
		parent := filepath.Dir(clean)
		if parent == clean {
			break
		}
		clean = parent
	}
	return nil
}

// SaveAttachmentOptions configures SaveAttachmentToFile.
type SaveAttachmentOptions struct {
	AttachmentID string
	OutPath      string
	Overwrite    bool
}

// SaveAttachmentToFile downloads an attachment and writes it safely to disk.
func SaveAttachmentToFile(ctx context.Context, api API, opts SaveAttachmentOptions) (map[string]any, error) {
	var output string
	var err error
	if opts.OutPath != "" {
		output, err = filepath.Abs(opts.OutPath)
	} else {
		output, err = os.Getwd()
	}
	if err != nil {
		return nil, err
	}
	if err := rejectAttachmentLinks(output); err != nil {
		return nil, err
	}
	intoDirectory := opts.OutPath == ""
	if !intoDirectory {
		if info, statErr := os.Lstat(output); statErr == nil && info.IsDir() {
			intoDirectory = true
		}
	}

	resp, err := api.DownloadAttachment(ctx, opts.AttachmentID)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	destination := output
	if intoDirectory {
		fn, err := inferAttachmentFilename(resp.Header.Get("Content-Disposition"), opts.AttachmentID)
		if err != nil {
			return nil, err
		}
		destination = filepath.Join(output, fn)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := writeAttachmentFile(destination, data, opts.Overwrite); err != nil {
		return nil, err
	}
	var contentType any
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		contentType = ct
	}
	return map[string]any{
		"attachmentId": opts.AttachmentID,
		"path":         destination,
		"bytes":        len(data),
		"contentType":  contentType,
	}, nil
}
