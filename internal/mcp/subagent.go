package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/service"
)

func subagentTools(readOnly map[string]any) []toolDefinition {
	text := map[string]any{"type": "string"}
	uuid := map[string]any{"type": "string", "format": "uuid"}
	stringsArray := map[string]any{"type": "array", "items": text}
	attachments := map[string]any{"type": "array", "items": uuid}
	assignee := map[string]any{"oneOf": []map[string]any{
		text,
		{"type": "object", "required": []string{"type", "id"}, "additionalProperties": false, "properties": map[string]any{"type": map[string]any{"type": "string", "enum": []string{"user", "agent"}}, "id": text}},
	}}
	schema := func(properties map[string]any, required ...string) map[string]any {
		properties["server"] = text
		result := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			result["required"] = required
		}
		return result
	}
	start := schema(map[string]any{
		"channel": text, "title": text, "messageId": uuid, "assignee": assignee,
		"mentions": stringsArray, "attachmentIds": attachments,
		"artifactReferences": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		"autoMention":        map[string]any{"type": "boolean"}, "nextAction": text, "resumeTrigger": text, "reviewerPrincipalId": text,
	}, "assignee")
	start["oneOf"] = []map[string]any{
		{"required": []string{"channel", "title"}, "not": map[string]any{"required": []string{"messageId"}}},
		{"required": []string{"messageId"}, "not": map[string]any{"anyOf": []map[string]any{{"required": []string{"channel"}}, {"required": []string{"title"}}, {"required": []string{"mentions"}}, {"required": []string{"attachmentIds"}}, {"required": []string{"artifactReferences"}}}}},
	}
	tools := []toolDefinition{
		{Name: "syfo_subagent_start", Description: "Create or convert a task and assign it to a Syfo agent.", InputSchema: start, Handler: subagentStart},
		{Name: "syfo_subagent_status", Description: "Read the task and recent thread messages without waiting.", Annotations: readOnly, InputSchema: schema(map[string]any{
			"taskId": uuid, "afterSeq": map[string]any{"type": "integer", "minimum": 0, "maximum": maxSafeInt}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
		}, "taskId"), Handler: subagentStatus},
		{Name: "syfo_subagent_wait", Description: "Wait for a task status and collect thread messages. Supports cancellation.", Annotations: readOnly, InputSchema: schema(map[string]any{
			"taskId": uuid, "afterSeq": map[string]any{"type": "integer", "minimum": 0, "maximum": maxSafeInt},
			"triggerStatuses":     map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": service.TaskStatuses()}},
			"timeoutSeconds":      map[string]any{"type": "integer", "minimum": 1, "maximum": 300, "default": 120},
			"pollIntervalSeconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 60, "default": 4},
			"claimTimeoutSeconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 300},
		}, "taskId"), Handler: subagentWait},
		{Name: "syfo_subagent_approve", Description: "Optionally send a message and mark the task done.", InputSchema: schema(map[string]any{
			"taskId": uuid, "message": text, "mentions": stringsArray, "attachmentIds": attachments,
		}, "taskId"), Handler: subagentApprove},
		{Name: "syfo_subagent_reopen", Description: "Reopen a task and send feedback to its thread.", InputSchema: schema(map[string]any{
			"taskId": uuid, "feedback": text, "assignee": assignee, "mentions": stringsArray, "attachmentIds": attachments,
			"autoMention": map[string]any{"type": "boolean"}, "nextAction": text, "resumeTrigger": text,
		}, "taskId", "feedback"), Handler: subagentReopen},
	}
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

func subagentAssignee(args map[string]any, required bool) (string, *client.TaskAssignee, error) {
	raw, present := args["assignee"]
	if !present && !required {
		return "", nil, nil
	}
	switch value := raw.(type) {
	case string:
		name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "@"))
		if name == "" {
			return "", nil, fmt.Errorf("Assignee name must not be blank")
		}
		return name, nil, nil
	case map[string]any:
		if len(value) != 2 {
			return "", nil, fmt.Errorf("Assignee must contain only type and id")
		}
		kind, err := reqNonBlank(value, "type")
		if err != nil {
			return "", nil, err
		}
		if kind != "user" && kind != "agent" {
			return "", nil, fmt.Errorf("Assignee type must be user or agent")
		}
		id, err := reqNonBlank(value, "id")
		if err != nil {
			return "", nil, err
		}
		return "", &client.TaskAssignee{Type: kind, ID: strings.TrimSpace(id)}, nil
	default:
		return "", nil, fmt.Errorf("Assignee must be a name or a type/id object")
	}
}

func subagentCommon(args map[string]any) (string, []string, []string, bool, error) {
	server, _, err := optNonBlank(args, "server")
	if err != nil {
		return "", nil, nil, false, err
	}
	mentions, err := optStringSlice(args, "mentions")
	if err != nil {
		return "", nil, nil, false, err
	}
	attachments, err := attachmentIDsFromArgs(args)
	if err != nil {
		return "", nil, nil, false, err
	}
	auto, present, err := optBool(args, "autoMention")
	if err != nil {
		return "", nil, nil, false, err
	}
	return server, mentions, attachments, present && !auto, nil
}

func subagentStart(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	messageID, convert, err := optUUID(args, "messageId")
	if err != nil {
		return nil, err
	}
	var channel, title string
	if convert {
		for _, key := range []string{"channel", "title", "mentions", "attachmentIds", "artifactReferences"} {
			if _, present := args[key]; present {
				return nil, fmt.Errorf("Cannot combine messageId with %s", key)
			}
		}
	} else {
		channel, err = reqNonBlank(args, "channel")
		if err != nil {
			return nil, err
		}
		title, err = reqNonBlank(args, "title")
		if err != nil {
			return nil, err
		}
	}
	name, assignee, err := subagentAssignee(args, true)
	if err != nil {
		return nil, err
	}
	server, mentions, attachments, noAuto, err := subagentCommon(args)
	if err != nil {
		return nil, err
	}
	var artifacts []any
	if raw := args["artifactReferences"]; raw != nil {
		var ok bool
		artifacts, ok = raw.([]any)
		if !ok {
			return nil, fmt.Errorf("artifactReferences must be an array of objects")
		}
		for _, item := range artifacts {
			if _, ok := item.(map[string]any); !ok {
				return nil, fmt.Errorf("artifactReferences must be an array of objects")
			}
		}
	}
	next, _, err := optString(args, "nextAction")
	if err != nil {
		return nil, err
	}
	trigger, _, err := optString(args, "resumeTrigger")
	if err != nil {
		return nil, err
	}
	reviewer, _, err := optString(args, "reviewerPrincipalId")
	if err != nil {
		return nil, err
	}
	return service.StartSubagentTask(ctx, c, service.StartSubagentOptions{ServerSlug: server, Channel: channel, Title: title, MessageID: messageID, AssigneeName: name, Assignee: assignee, ExplicitMentions: mentions, AttachmentIDs: attachments, ArtifactReferences: artifacts, NoAutoMention: noAuto, NextAction: next, ResumeTrigger: trigger, ReviewerPrincipalID: reviewer})
}

func subagentStatus(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "taskId")
	if err != nil {
		return nil, err
	}
	server, _, err := optNonBlank(args, "server")
	if err != nil {
		return nil, err
	}
	after, _, err := optIntRange(args, "afterSeq", 0, maxSafeInt)
	if err != nil {
		return nil, err
	}
	limit, _, err := optIntRange(args, "limit", 1, 100)
	if err != nil {
		return nil, err
	}
	return service.GetSubagentStatus(ctx, c, service.SubagentStatusOptions{ServerSlug: server, TaskID: id, AfterSeq: after, Limit: int(limit)})
}

func subagentWait(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "taskId")
	if err != nil {
		return nil, err
	}
	server, _, err := optNonBlank(args, "server")
	if err != nil {
		return nil, err
	}
	after, _, err := optIntRange(args, "afterSeq", 0, maxSafeInt)
	if err != nil {
		return nil, err
	}
	statuses, err := optStringSlice(args, "triggerStatuses")
	if err != nil {
		return nil, err
	}
	for _, status := range statuses {
		if !service.ValidTaskStatus(status) {
			return nil, fmt.Errorf("Invalid task status %q", status)
		}
	}
	timeout, present, err := optIntRange(args, "timeoutSeconds", 1, 300)
	if err != nil {
		return nil, err
	}
	if !present {
		timeout = 120
	}
	poll, present, err := optIntRange(args, "pollIntervalSeconds", 1, 60)
	if err != nil {
		return nil, err
	}
	if !present {
		poll = 4
	}
	claim, _, err := optIntRange(args, "claimTimeoutSeconds", 1, 300)
	if err != nil {
		return nil, err
	}
	return service.WatchSubagentTask(ctx, c, service.WatchSubagentOptions{ServerSlug: server, TaskID: id, AfterSeq: after, TriggerStatuses: statuses, Timeout: time.Duration(timeout) * time.Second, PollInterval: time.Duration(poll) * time.Second, ClaimTimeout: time.Duration(claim) * time.Second})
}

func subagentApprove(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "taskId")
	if err != nil {
		return nil, err
	}
	message, _, err := optString(args, "message")
	if err != nil {
		return nil, err
	}
	server, mentions, attachments, _, err := subagentCommon(args)
	if err != nil {
		return nil, err
	}
	return service.ApproveSubagentTask(ctx, c, service.ApproveSubagentOptions{ServerSlug: server, TaskID: id, Message: message, ExplicitMentions: mentions, AttachmentIDs: attachments})
}

func subagentReopen(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "taskId")
	if err != nil {
		return nil, err
	}
	feedback, err := reqNonBlank(args, "feedback")
	if err != nil {
		return nil, err
	}
	name, assignee, err := subagentAssignee(args, false)
	if err != nil {
		return nil, err
	}
	server, mentions, attachments, noAuto, err := subagentCommon(args)
	if err != nil {
		return nil, err
	}
	next, _, err := optString(args, "nextAction")
	if err != nil {
		return nil, err
	}
	trigger, _, err := optString(args, "resumeTrigger")
	if err != nil {
		return nil, err
	}
	return service.ReopenSubagentTask(ctx, c, service.ReopenSubagentOptions{ServerSlug: server, TaskID: id, Feedback: feedback, AssigneeName: name, Assignee: assignee, ExplicitMentions: mentions, AttachmentIDs: attachments, NoAutoMention: noAuto, NextAction: next, ResumeTrigger: trigger})
}
