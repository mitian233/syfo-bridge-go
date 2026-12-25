package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

func workspaceTaskPath(slug string) string {
	return "/api/v1/servers/" + url.PathEscape(slug) + "/tasks"
}

func taskPath(slug, id string) string {
	return workspaceTaskPath(slug) + "/" + url.PathEscape(id)
}

func (c *SyfoClient) ListTasks(ctx context.Context, slug string, query url.Values) (map[string]any, error) {
	return c.getWithQuery(ctx, workspaceTaskPath(slug), query)
}

func (c *SyfoClient) GetTaskCounts(ctx context.Context, slug string, query url.Values) (map[string]any, error) {
	return c.getWithQuery(ctx, workspaceTaskPath(slug)+"/counts", query)
}

func (c *SyfoClient) ListTaskAssignees(ctx context.Context, slug string, query url.Values) (map[string]any, error) {
	return c.getWithQuery(ctx, workspaceTaskPath(slug)+"/assignees", query)
}

func (c *SyfoClient) GetTaskWorkflowSignals(ctx context.Context, slug string, query url.Values) (map[string]any, error) {
	return c.getWithQuery(ctx, workspaceTaskPath(slug)+"/workflow-signals", query)
}

func (c *SyfoClient) GetTaskTrace(ctx context.Context, slug, id string) (map[string]any, error) {
	return c.RequestMap(ctx, taskPath(slug, id)+"/trace", RequestOptions{})
}

func (c *SyfoClient) ClaimTask(ctx context.Context, slug, id string) (map[string]any, error) {
	return c.RequestMap(ctx, taskPath(slug, id)+"/claim", RequestOptions{Method: http.MethodPost})
}

func (c *SyfoClient) UnclaimTask(ctx context.Context, slug, id string) (map[string]any, error) {
	return c.RequestMap(ctx, taskPath(slug, id)+"/claim", RequestOptions{Method: http.MethodDelete})
}

func (c *SyfoClient) GetTask(ctx context.Context, slug, id string) (map[string]any, error) {
	return c.RequestMap(ctx, taskPath(slug, id), RequestOptions{})
}

func (c *SyfoClient) RemoveTaskMarker(ctx context.Context, slug, id string) error {
	resp, err := c.RequestRaw(ctx, taskPath(slug, id), RequestOptions{Method: http.MethodDelete})
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (c *SyfoClient) GetTaskAssigneeCandidates(ctx context.Context, slug, id string) (map[string]any, error) {
	return c.RequestMap(ctx, taskPath(slug, id)+"/assignee", RequestOptions{})
}

func (c *SyfoClient) CreateTask(ctx context.Context, slug string, payload map[string]any) (map[string]any, error) {
	return c.writeTask(ctx, http.MethodPost, workspaceTaskPath(slug), payload)
}

func (c *SyfoClient) ConvertMessageToTask(ctx context.Context, slug, id string) (map[string]any, error) {
	path := "/api/v1/servers/" + url.PathEscape(slug) + "/messages/" + url.PathEscape(id) + "/task"
	return c.RequestMap(ctx, path, RequestOptions{Method: http.MethodPost, Body: []byte("{}")})
}

func (c *SyfoClient) SetTaskStatus(ctx context.Context, slug, id, status string) (map[string]any, error) {
	return c.writeTask(ctx, http.MethodPatch, taskPath(slug, id)+"/status", map[string]any{"status": status})
}

func (c *SyfoClient) UpdateTaskMetadata(ctx context.Context, slug, id string, fields map[string]any) (map[string]any, error) {
	return c.writeTask(ctx, http.MethodPatch, taskPath(slug, id), fields)
}

type TaskAssignee struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

func (c *SyfoClient) AssignTask(ctx context.Context, slug, id string, assignee *TaskAssignee) (map[string]any, error) {
	return c.writeTask(ctx, http.MethodPut, taskPath(slug, id)+"/assignee", map[string]any{"assignee": assignee})
}

func (c *SyfoClient) writeTask(ctx context.Context, method, path string, payload map[string]any) (map[string]any, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return c.RequestMap(ctx, path, RequestOptions{Method: method, Body: body})
}
