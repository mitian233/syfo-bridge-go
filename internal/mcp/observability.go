package mcp

import (
	"context"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/service"
)

func observabilityTools(readOnly map[string]any) []toolDefinition {
	uuid := map[string]any{"type": "string", "format": "uuid"}
	agent := map[string]any{"type": "string", "description": "Agent UUID, @handle, display name or name"}
	limit := map[string]any{"type": "integer", "minimum": 1, "maximum": 100}
	return []toolDefinition{
		{Name: "syfo_message_delivery_outcome", Description: "Read the delivery outcome of a message by UUID.", Annotations: readOnly,
			InputSchema: workspaceSchema(map[string]any{"messageId": uuid}, "messageId"), Handler: messageDeliveryOutcome},
		{Name: "syfo_list_agent_deliveries", Description: "List deliveries to an agent, optionally filtered by message UUID.", Annotations: readOnly,
			InputSchema: workspaceSchema(map[string]any{"agent": agent, "messageId": uuid, "limit": limit}, "agent"), Handler: listAgentDeliveries},
		{Name: "syfo_list_agent_activities", Description: "List agent activities before an optional cursor. For a 403, try syfo_get_task_trace with the task UUID.", Annotations: readOnly,
			InputSchema: workspaceSchema(map[string]any{"agent": agent, "before": map[string]any{"type": "string"}, "limit": limit}, "agent"), Handler: listAgentActivities},
	}
}

func messageDeliveryOutcome(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, err := reqUUID(args, "messageId")
	if err != nil {
		return nil, err
	}
	slug, err := workspaceSlug(c, args)
	if err != nil {
		return nil, err
	}
	return service.GetMessageDeliveryOutcome(ctx, c, slug, id)
}

func agentArgs(c *client.SyfoClient, args map[string]any) (string, string, int64, error) {
	agent, err := reqNonBlank(args, "agent")
	if err != nil {
		return "", "", 0, err
	}
	limit, _, err := optIntRange(args, "limit", 1, 100)
	if err != nil {
		return "", "", 0, err
	}
	slug, err := workspaceSlug(c, args)
	return slug, agent, limit, err
}

func listAgentDeliveries(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	id, _, err := optUUID(args, "messageId")
	if err != nil {
		return nil, err
	}
	slug, agent, limit, err := agentArgs(c, args)
	if err != nil {
		return nil, err
	}
	return service.ListAgentDeliveries(ctx, c, slug, agent, id, limit)
}

func listAgentActivities(ctx context.Context, c *client.SyfoClient, args map[string]any) (any, error) {
	before, _, err := optNonBlank(args, "before")
	if err != nil {
		return nil, err
	}
	slug, agent, limit, err := agentArgs(c, args)
	if err != nil {
		return nil, err
	}
	return service.ListAgentActivities(ctx, c, slug, agent, before, limit)
}
