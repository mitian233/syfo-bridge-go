package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/service"
)

func taskTools(readOnly map[string]any) []toolDefinition {
	taskStatuses := service.TaskStatuses()
	text := map[string]any{"type": "string"}
	uuid := map[string]any{"type": "string", "format": "uuid"}
	nullableText := map[string]any{"type": []string{"string", "null"}}
	status := map[string]any{"type": "string", "enum": taskStatuses}
	scope := map[string]any{"type": "string", "enum": []string{"mine", "all"}}
	filters := func() map[string]any {
		return map[string]any{
			"channel": text, "sourceChannel": text, "scope": scope, "assignee": text, "assigneeId": text,
			"reviewer": text, "blocked": map[string]any{"type": "string", "enum": []string{"blocked", "clear"}}, "q": text,
		}
	}
	assignees := filters()
	assignees["status"] = map[string]any{"type": "array", "items": status}
	list := filters()
	list["status"] = assignees["status"]
	list["sort"] = map[string]any{"type": "string", "enum": []string{"updated", "created", "number"}}
	list["dir"] = map[string]any{"type": "string", "enum": []string{"asc", "desc"}}
	list["cursor"] = text
	list["limit"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 100}
	byID := workspaceSchema(map[string]any{"taskId": uuid}, "taskId")
	createSchema := workspaceSchema(map[string]any{
		"channel": text, "title": text, "messageId": uuid,
		"mentions":           map[string]any{"type": "array", "items": text},
		"attachmentIds":      map[string]any{"type": "array", "items": uuid},
		"artifactReferences": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
	})
	createSchema["oneOf"] = []map[string]any{
		{"required": []string{"channel", "title"}, "not": map[string]any{"required": []string{"messageId"}}},
		{"required": []string{"messageId"}, "not": map[string]any{"anyOf": []map[string]any{
			{"required": []string{"channel"}}, {"required": []string{"title"}}, {"required": []string{"mentions"}},
			{"required": []string{"attachmentIds"}}, {"required": []string{"artifactReferences"}},
		}}},
	}
	tools := strictTools([]toolDefinition{
		{Name: "syfo_list_tasks", Description: "List native Syfo tasks in a workspace or channel. Returns task UUIDs and a cursor when more results are available.", Annotations: readOnly,
			InputSchema: workspaceSchema(list), Handler: taskQueryHandler(service.ListTasks)},
		{Name: "syfo_get_task_counts", Description: "Count matching tasks by status.", Annotations: readOnly,
			InputSchema: workspaceSchema(filters()), Handler: taskQueryHandler(service.GetTaskCounts)},
		{Name: "syfo_list_task_assignees", Description: "List assignees and their matching task counts.", Annotations: readOnly,
			InputSchema: workspaceSchema(assignees), Handler: taskQueryHandler(service.ListTaskAssignees)},
		{Name: "syfo_get_task_workflow_signals", Description: "Read task workflow signals, their severity and recommended actions.", Annotations: readOnly,
			InputSchema: workspaceSchema(map[string]any{"channel": text, "scope": scope}), Handler: taskQueryHandler(service.GetTaskWorkflowSignals)},
		{Name: "syfo_claim_task", Description: "Claim a task as the signed-in human user.", InputSchema: byID, Handler: taskIDHandler(service.ClaimTask)},
		{Name: "syfo_unclaim_task", Description: "Release the signed-in user's claim on a task.", InputSchema: byID, Handler: taskIDHandler(service.UnclaimTask)},
		{Name: "syfo_get_task_trace", Description: "Read the task, anchor, thread, deliveries, activities and final response.", Annotations: readOnly,
			InputSchema: byID, Handler: taskIDHandler(service.GetTaskTrace)},
	})
	return append(tools, []toolDefinition{
		{Name: "syfo_get_task", Description: "Read a native Syfo task by task UUID, not by anchor message ID or task number.", Annotations: readOnly,
			InputSchema: byID, Handler: getTask},
		{Name: "syfo_create_task", Description: "Create a native Syfo task with channel and title, or convert an existing message using messageId. Use syfo_assign_task to set the assignee.",
			InputSchema: createSchema, Handler: createTask},
		{Name: "syfo_update_task", Description: "Update a task's status or details. Pass null to clear a detail. If metadata is saved but status fails, returns partialSuccess and the saved task.",
			InputSchema: workspaceSchema(map[string]any{"taskId": uuid, "status": status, "nextAction": nullableText, "resumeTrigger": nullableText, "reviewerPrincipalId": nullableText}, "taskId"), Handler: updateTask},
		{Name: "syfo_assign_task", Description: "Set or replace a task's assignee by name, handle, or {type, id}. Pass null to clear the assignee.",
			InputSchema: workspaceSchema(map[string]any{"taskId": uuid, "assignee": map[string]any{"oneOf": []map[string]any{
				text, {"type": "null"}, {"type": "object", "required": []string{"type", "id"}, "additionalProperties": false, "properties": map[string]any{"type": map[string]any{"type": "string", "enum": []string{"user", "agent"}}, "id": text}},
			}}}, "taskId", "assignee"), Handler: assignTask},
		{Name: "syfo_remove_task_marker", Description: "Remove a task marker by task UUID, keeping the original message.",
			InputSchema: byID, Annotations: map[string]any{"destructiveHint": true}, Handler: removeTaskMarker},
	}...)
}

func taskQueryHandler(run func(context.Context, *client.SyfoClient, string, service.TaskFilters) (map[string]any, error)) toolHandler {
	return func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
		var f service.TaskFilters
		for _, field := range []struct {
			key string
			dst *string
		}{
			{"channel", &f.Channel}, {"sourceChannel", &f.SourceChannel}, {"scope", &f.Scope},
			{"assignee", &f.Assignee}, {"assigneeId", &f.AssigneeID}, {"reviewer", &f.Reviewer},
			{"blocked", &f.Blocked}, {"q", &f.Query}, {"sort", &f.Sort}, {"dir", &f.Dir}, {"cursor", &f.Cursor},
		} {
			value, _, err := optNonBlank(args, field.key)
			if err != nil {
				return nil, err
			}
			*field.dst = value
		}
		var err error
		f.Status, err = optStringSlice(args, "status")
		if err != nil {
			return nil, err
		}
		f.Limit, _, err = optIntRange(args, "limit", 1, 100)
		if err != nil {
			return nil, err
		}
		slug, err := workspaceSlug(c, args)
		if err != nil {
			return nil, err
		}
		return run(ctx, c, slug, f)
	}
}

func taskIDHandler(run func(context.Context, *client.SyfoClient, string, string) (map[string]any, error)) toolHandler {
	return func(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
		id, err := reqUUID(args, "taskId")
		if err != nil {
			return nil, err
		}
		slug, err := workspaceSlug(c, args)
		if err != nil {
			return nil, err
		}
		return run(ctx, c, slug, strings.TrimSpace(id))
	}
}

func getTask(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "taskId")
	if err != nil {
		return nil, err
	}
	slug, err := workspaceSlug(c, args)
	if err != nil {
		return nil, err
	}
	return c.GetTask(ctx, slug, strings.TrimSpace(id))
}

func removeTaskMarker(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "taskId")
	if err != nil {
		return nil, err
	}
	slug, err := workspaceSlug(c, args)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if err := c.RemoveTaskMarker(ctx, slug, id); err != nil {
		return nil, err
	}
	return map[string]any{"taskId": id, "removed": true}, nil
}

func createTask(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	messageID, convert, err := optUUID(args, "messageId")
	if err != nil {
		return nil, err
	}
	slug, err := workspaceSlug(c, args)
	if err != nil {
		return nil, err
	}
	if convert {
		for _, key := range []string{"channel", "title", "mentions", "attachmentIds", "artifactReferences"} {
			if _, ok := args[key]; ok {
				return nil, fmt.Errorf("Cannot combine messageId with %s", key)
			}
		}
		return c.ConvertMessageToTask(ctx, slug, strings.TrimSpace(messageID))
	}
	channel, err := reqNonBlank(args, "channel")
	if err != nil {
		return nil, err
	}
	title, err := reqNonBlank(args, "title")
	if err != nil {
		return nil, err
	}
	mentions, err := optStringSlice(args, "mentions")
	if err != nil {
		return nil, err
	}
	attachmentIDs, err := attachmentIDsFromArgs(args)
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
	return service.CreateTask(ctx, c, slug, channel, title, attachmentIDs, mentions, artifacts)
}

func updateTask(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "taskId")
	if err != nil {
		return nil, err
	}
	status, _, err := optString(args, "status")
	if err != nil {
		return nil, err
	}
	if _, present := args["status"]; present && !service.ValidTaskStatus(status) {
		return nil, fmt.Errorf("Invalid task status %q", status)
	}
	fields := make(map[string]any, 3)
	for _, key := range []string{"nextAction", "resumeTrigger", "reviewerPrincipalId"} {
		value, present := args[key]
		if !present {
			continue
		}
		if value != nil {
			if _, ok := value.(string); !ok {
				return nil, fmt.Errorf("%s must be a string or null", key)
			}
		}
		fields[key] = value
	}
	if status == "" && len(fields) == 0 {
		return nil, fmt.Errorf("Provide a status or at least one task detail to update")
	}
	slug, err := workspaceSlug(c, args)
	if err != nil {
		return nil, err
	}
	return service.UpdateTask(ctx, c, slug, strings.TrimSpace(id), status, fields)
}

func assignTask(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "taskId")
	if err != nil {
		return nil, err
	}
	raw, present := args["assignee"]
	if !present {
		return nil, fmt.Errorf("Provide assignee, or null to clear it")
	}
	var name string
	var assignee *client.TaskAssignee
	switch value := raw.(type) {
	case nil:
	case string:
		name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "@"))
		if name == "" {
			return nil, fmt.Errorf("Assignee name must not be blank")
		}
	case map[string]any:
		kind, err := reqNonBlank(value, "type")
		if err != nil {
			return nil, err
		}
		if kind != "user" && kind != "agent" {
			return nil, fmt.Errorf("Assignee type must be user or agent")
		}
		principalID, err := reqNonBlank(value, "id")
		if err != nil {
			return nil, err
		}
		assignee = &client.TaskAssignee{Type: kind, ID: strings.TrimSpace(principalID)}
	default:
		return nil, fmt.Errorf("Assignee must be a name, a type/id object, or null")
	}
	slug, err := workspaceSlug(c, args)
	if err != nil {
		return nil, err
	}
	return service.AssignTask(ctx, c, slug, strings.TrimSpace(id), name, assignee)
}
