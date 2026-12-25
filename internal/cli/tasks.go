package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/service"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
)

func handleTask(ctx context.Context, c *client.SyfoClient, flags *parsedArgs, streams IO) (int, error) {
	slug, err := c.GetDefaultServer(flags.strings["server"])
	if err != nil {
		return 1, err
	}
	action := flags.positionals[1]
	args := flags.positionals[2:]
	var result map[string]any
	switch action {
	case "list", "counts", "assignees", "workflow-signals":
		if len(args) != 0 {
			return 1, fmt.Errorf("Use --channel to specify a channel")
		}
		filters := taskFilters(flags)
		switch action {
		case "list":
			result, err = service.ListTasks(ctx, c, slug, filters)
		case "counts":
			result, err = service.GetTaskCounts(ctx, c, slug, filters)
		case "assignees":
			result, err = service.ListTaskAssignees(ctx, c, slug, filters)
		case "workflow-signals":
			result, err = service.GetTaskWorkflowSignals(ctx, c, slug, filters)
		}
	case "create":
		result, err = createTask(ctx, c, slug, args, flags)
	default:
		if len(args) == 0 || !targets.IsUUID(args[0]) {
			return 1, fmt.Errorf("Provide a task UUID")
		}
		if len(args) > 1 && action != "assign" {
			return 1, fmt.Errorf("Too many arguments for task %s", action)
		}
		id := strings.TrimSpace(args[0])
		switch action {
		case "get":
			result, err = c.GetTask(ctx, slug, id)
		case "claim":
			result, err = service.ClaimTask(ctx, c, slug, id)
		case "unclaim":
			result, err = service.UnclaimTask(ctx, c, slug, id)
		case "trace":
			result, err = service.GetTaskTrace(ctx, c, slug, id)
		case "update":
			result, err = updateTask(ctx, c, slug, id, flags)
		case "assign":
			result, err = assignTask(ctx, c, slug, id, args[1:], flags)
		case "remove-marker":
			err = c.RemoveTaskMarker(ctx, slug, id)
			result = map[string]any{"taskId": id, "removed": true}
		}
	}
	if err != nil {
		return 1, err
	}
	if err := emitJSON(streams.Stdout, result); err != nil {
		return 1, err
	}
	if result["partialSuccess"] == true {
		return 1, nil
	}
	return 0, nil
}

func taskFilters(flags *parsedArgs) service.TaskFilters {
	f := flags.strings
	filters := service.TaskFilters{
		Channel: f["channel"], SourceChannel: f["source-channel"], Scope: f["scope"],
		Assignee: f["assignee"], AssigneeID: f["assignee-id"], Reviewer: f["reviewer"],
		Blocked: f["blocked"], Query: f["query"], Sort: f["sort"], Dir: f["dir"],
		Cursor: f["cursor"], Limit: flags.ints["limit"],
	}
	if f["status"] != "" {
		filters.Status = strings.Split(f["status"], ",")
		for i, status := range filters.Status {
			filters.Status[i] = strings.TrimSpace(status)
		}
	}
	return filters
}

func createTask(ctx context.Context, c *client.SyfoClient, slug string, args []string, flags *parsedArgs) (map[string]any, error) {
	if id := flags.strings["message-id"]; id != "" {
		if len(args) != 0 || len(flags.mentions) != 0 || flags.strings["attachment-ids"] != "" || flags.strings["artifact-references"] != "" {
			return nil, fmt.Errorf("Use --message-id without channel, title, mentions, attachments, or artifacts")
		}
		if !targets.IsUUID(id) {
			return nil, fmt.Errorf("--message-id must be a UUID")
		}
		return c.ConvertMessageToTask(ctx, slug, strings.TrimSpace(id))
	}
	if len(args) != 2 || strings.TrimSpace(args[0]) == "" || strings.TrimSpace(args[1]) == "" {
		return nil, fmt.Errorf("Usage: syfo-bridge task create <channel> <title>")
	}
	attachments, err := parseAttachmentIDs(flags.strings["attachment-ids"])
	if err != nil {
		return nil, err
	}
	var artifacts []any
	if raw := flags.strings["artifact-references"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &artifacts); err != nil || artifacts == nil {
			return nil, fmt.Errorf("--artifact-references must be a JSON array of objects")
		}
		for _, item := range artifacts {
			if _, ok := item.(map[string]any); !ok {
				return nil, fmt.Errorf("--artifact-references must be a JSON array of objects")
			}
		}
	}
	return service.CreateTask(ctx, c, slug, args[0], args[1], attachments, flags.mentions, artifacts)
}

func updateTask(ctx context.Context, c *client.SyfoClient, slug, id string, flags *parsedArgs) (map[string]any, error) {
	status := flags.strings["status"]
	if status != "" && !service.ValidTaskStatus(status) {
		return nil, fmt.Errorf("Invalid task status %q", status)
	}
	fields := make(map[string]any, 3)
	for _, field := range []struct{ flag, key string }{
		{"next-action", "nextAction"}, {"resume-trigger", "resumeTrigger"}, {"reviewer-principal-id", "reviewerPrincipalId"},
	} {
		value, set := flags.strings[field.flag]
		clear := flags.bools["clear-"+field.flag]
		if set && clear {
			return nil, fmt.Errorf("Choose --%s or --clear-%s", field.flag, field.flag)
		}
		if clear {
			fields[field.key] = nil
		} else if set {
			fields[field.key] = value
		}
	}
	if status == "" && len(fields) == 0 {
		return nil, fmt.Errorf("Provide --status or a task detail to update")
	}
	return service.UpdateTask(ctx, c, slug, id, status, fields)
}

func assignTask(ctx context.Context, c *client.SyfoClient, slug, id string, args []string, flags *parsedArgs) (map[string]any, error) {
	kind := flags.strings["type"]
	if flags.bools["clear"] {
		if len(args) != 0 || kind != "" {
			return nil, fmt.Errorf("Use --clear without an assignee or --type")
		}
		return service.AssignTask(ctx, c, slug, id, "", nil)
	}
	if len(args) != 1 {
		return nil, fmt.Errorf("Provide an assignee or --clear")
	}
	name := strings.TrimSpace(args[0])
	if kind != "" {
		if kind != "user" && kind != "agent" {
			return nil, fmt.Errorf("--type must be user or agent")
		}
		if name == "" {
			return nil, fmt.Errorf("Assignee ID must not be blank")
		}
		return service.AssignTask(ctx, c, slug, id, "", &client.TaskAssignee{Type: kind, ID: name})
	}
	name = strings.TrimSpace(strings.TrimPrefix(name, "@"))
	if name == "" {
		return nil, fmt.Errorf("Assignee name must not be blank")
	}
	return service.AssignTask(ctx, c, slug, id, name, nil)
}

func parseAttachmentIDs(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	ids := strings.Split(raw, ",")
	for i, id := range ids {
		ids[i] = strings.TrimSpace(id)
		if !targets.IsUUID(ids[i]) {
			return nil, fmt.Errorf("--attachment-ids must contain UUIDs")
		}
	}
	return ids, nil
}
