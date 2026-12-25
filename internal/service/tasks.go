package service

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/mentions"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
)

var taskStatuses = [...]string{"todo", "in_progress", "in_review", "done", "closed"}

func TaskStatuses() []string {
	statuses := taskStatuses
	return statuses[:]
}

func ValidTaskStatus(status string) bool {
	for _, allowed := range taskStatuses {
		if status == allowed {
			return true
		}
	}
	return false
}

func taskChannelID(ctx context.Context, c *client.SyfoClient, slug, channel string) (string, error) {
	resolved, err := targets.ResolveTarget(ctx, c, slug, channel, targets.ResolveOptions{})
	if err != nil {
		return "", err
	}
	if resolved.Kind == "thread" || resolved.ChannelID == nil {
		return "", fmt.Errorf("Expected a channel or DM for tasks")
	}
	return *resolved.ChannelID, nil
}

func ClaimTask(ctx context.Context, c *client.SyfoClient, slug, id string) (map[string]any, error) {
	return c.ClaimTask(ctx, slug, id)
}

func UnclaimTask(ctx context.Context, c *client.SyfoClient, slug, id string) (map[string]any, error) {
	return c.UnclaimTask(ctx, slug, id)
}

func GetTaskTrace(ctx context.Context, c *client.SyfoClient, slug, id string) (map[string]any, error) {
	return c.GetTaskTrace(ctx, slug, id)
}

type TaskFilters struct {
	Channel, SourceChannel, Scope                  string
	Assignee, AssigneeID, Reviewer, Blocked, Query string
	Status                                         []string
	Sort, Dir, Cursor                              string
	Limit                                          int64
}

func applyTaskChannelFilters(ctx context.Context, c *client.SyfoClient, slug string, filters TaskFilters, query url.Values) error {
	for _, field := range []struct{ key, target string }{
		{"channelId", filters.Channel}, {"sourceChannelId", filters.SourceChannel},
	} {
		if field.target == "" {
			continue
		}
		id, err := taskChannelID(ctx, c, slug, field.target)
		if err != nil {
			return err
		}
		query.Set(field.key, id)
	}
	return nil
}

func buildTaskFilterQuery(ctx context.Context, c *client.SyfoClient, slug string, filters TaskFilters) (url.Values, error) {
	query := make(url.Values)
	switch filters.Scope {
	case "", "all":
	case "mine":
		query.Set("scope", "mine")
	default:
		return nil, fmt.Errorf("Invalid scope: expected mine or all")
	}
	switch filters.Blocked {
	case "", "blocked", "clear":
	default:
		return nil, fmt.Errorf("Invalid blocked filter: expected blocked or clear")
	}
	switch filters.Sort {
	case "", "updated", "created", "number":
	default:
		return nil, fmt.Errorf("Invalid sort: expected updated, created or number")
	}
	switch filters.Dir {
	case "", "asc", "desc":
	default:
		return nil, fmt.Errorf("Invalid dir: expected asc or desc")
	}
	for _, field := range []struct{ key, value string }{
		{"assignee", filters.Assignee}, {"assigneeId", filters.AssigneeID}, {"reviewer", filters.Reviewer},
		{"blocked", filters.Blocked}, {"q", filters.Query}, {"sort", filters.Sort}, {"dir", filters.Dir}, {"cursor", filters.Cursor},
	} {
		if field.value != "" {
			query.Set(field.key, field.value)
		}
	}
	for _, status := range filters.Status {
		if !ValidTaskStatus(status) {
			return nil, fmt.Errorf("Invalid task status %q", status)
		}
		query.Add("status", status)
	}
	if filters.Limit > 0 {
		query.Set("limit", strconv.FormatInt(filters.Limit, 10))
	}
	if err := applyTaskChannelFilters(ctx, c, slug, filters, query); err != nil {
		return nil, err
	}
	return query, nil
}

func GetTaskCounts(ctx context.Context, c *client.SyfoClient, slug string, filters TaskFilters) (map[string]any, error) {
	query, err := buildTaskFilterQuery(ctx, c, slug, filters)
	if err != nil {
		return nil, err
	}
	return c.GetTaskCounts(ctx, slug, query)
}

func ListTaskAssignees(ctx context.Context, c *client.SyfoClient, slug string, filters TaskFilters) (map[string]any, error) {
	query, err := buildTaskFilterQuery(ctx, c, slug, filters)
	if err != nil {
		return nil, err
	}
	return c.ListTaskAssignees(ctx, slug, query)
}

func GetTaskWorkflowSignals(ctx context.Context, c *client.SyfoClient, slug string, filters TaskFilters) (map[string]any, error) {
	query, err := buildTaskFilterQuery(ctx, c, slug, filters)
	if err != nil {
		return nil, err
	}
	// Unlike the other task queries, workflow signals send an explicit all scope.
	if filters.Scope == "all" {
		query.Set("scope", "all")
	}
	return c.GetTaskWorkflowSignals(ctx, slug, query)
}

func ListTasks(ctx context.Context, c *client.SyfoClient, slug string, filters TaskFilters) (map[string]any, error) {
	query, err := buildTaskFilterQuery(ctx, c, slug, filters)
	if err != nil {
		return nil, err
	}
	query.Set("format", "columnar")
	result, err := c.ListTasks(ctx, slug, query)
	if err != nil {
		return nil, err
	}
	switch tasks := result["tasks"].(type) {
	case []any:
		return result, nil
	case map[string]any:
		columns, ok := tasks["columns"].([]any)
		rows, rowsOK := tasks["rows"].([]any)
		if !ok || !rowsOK {
			break
		}
		keys := make([]string, len(columns))
		seen := make(map[string]bool, len(columns))
		for i, column := range columns {
			key, ok := column.(string)
			if !ok || key == "" || seen[key] {
				return nil, fmt.Errorf("Invalid task list column at index %d", i)
			}
			seen[key] = true
			keys[i] = key
		}
		decoded := make([]map[string]any, len(rows))
		for i, raw := range rows {
			row, ok := raw.([]any)
			if !ok || len(row) != len(keys) {
				return nil, fmt.Errorf("Invalid task list row at index %d", i)
			}
			task := make(map[string]any, len(keys))
			for j, key := range keys {
				task[key] = row[j]
			}
			decoded[i] = task
		}
		result["tasks"] = decoded
		delete(result, "format")
		return result, nil
	}
	return nil, fmt.Errorf("Invalid task list response from Syfo")
}

func CreateTask(ctx context.Context, c *client.SyfoClient, slug, channel, title string, attachmentIDs, explicitMentions []string, artifacts []any) (map[string]any, error) {
	id, err := taskChannelID(ctx, c, slug, channel)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"channelId": id, "title": title}
	if len(attachmentIDs) > 0 {
		payload["attachmentIds"] = attachmentIDs
	}
	if len(artifacts) > 0 {
		payload["artifactReferences"] = artifacts
	}
	if strings.Contains(title, "@") || len(explicitMentions) > 0 {
		dir, err := targets.LoadDirectory(ctx, c, slug)
		if err != nil {
			return nil, err
		}
		memberKeys, err := channelMemberKeys(ctx, ClientAdapter{SyfoClient: c}, slug, id)
		if err != nil {
			return nil, err
		}
		resolved := mentions.ResolveMentions(title, mentions.ResolveOptions{Agents: dir.Agents, Members: dir.Members, ExplicitNames: explicitMentions, MemberKeys: memberKeys})
		if len(resolved.Ambiguous) > 0 || len(resolved.Unresolved) > 0 {
			return nil, fmt.Errorf("Task mentions could not be resolved (ambiguous: %v, unknown: %v)", resolved.Ambiguous, resolved.Unresolved)
		}
		payload["title"] = resolved.Content
		if len(resolved.Mentions) > 0 {
			payload["mentions"] = resolved.Mentions
		}
	}
	return c.CreateTask(ctx, slug, payload)
}

func UpdateTask(ctx context.Context, c *client.SyfoClient, slug, id, status string, fields map[string]any) (map[string]any, error) {
	if len(fields) == 0 {
		return c.SetTaskStatus(ctx, slug, id, status)
	}
	result, err := c.UpdateTaskMetadata(ctx, slug, id, fields)
	if err != nil || status == "" {
		return result, err
	}
	updated, err := c.SetTaskStatus(ctx, slug, id, status)
	if err != nil {
		result["ok"] = false
		result["partialSuccess"] = true
		result["completed"] = []string{"metadata"}
		result["failed"] = "status"
		result["error"] = client.FormatError(err)
		return result, nil
	}
	return updated, nil
}

func AssignTask(ctx context.Context, c *client.SyfoClient, slug, id, name string, assignee *client.TaskAssignee) (map[string]any, error) {
	if name == "" && assignee == nil {
		return c.AssignTask(ctx, slug, id, nil)
	}
	response, err := c.GetTaskAssigneeCandidates(ctx, slug, id)
	if err != nil {
		return nil, err
	}
	eligible := make(map[client.TaskAssignee]bool)
	for _, candidate := range mapSlice(response, "candidates") {
		principal := client.TaskAssignee{Type: strVal(candidate, "type"), ID: strVal(candidate, "id")}
		if principal.ID != "" && (principal.Type == "user" || principal.Type == "agent") {
			eligible[principal] = true
		}
	}
	if name != "" {
		matches := make(map[client.TaskAssignee]bool)
		for principal := range eligible {
			if principal.ID == name {
				matches[principal] = true
			}
		}
		if len(matches) == 0 && len(eligible) > 0 {
			dir, err := targets.LoadDirectory(ctx, c, slug)
			if err != nil {
				return nil, err
			}
			for _, candidate := range mentions.BuildMentionIndex(dir.Agents, dir.Members) {
				principal := client.TaskAssignee{Type: candidate.Mention.Type, ID: candidate.Mention.ID}
				if eligible[principal] && strings.EqualFold(candidate.Alias, name) {
					matches[principal] = true
				}
			}
		}
		if len(matches) > 1 {
			return nil, fmt.Errorf("Assignee %q is ambiguous; provide its type and ID", name)
		}
		for principal := range matches {
			assignee = &principal
		}
	}
	if assignee == nil || !eligible[*assignee] {
		return nil, fmt.Errorf("Assignee is not an eligible candidate for this task")
	}
	return c.AssignTask(ctx, slug, id, assignee)
}
