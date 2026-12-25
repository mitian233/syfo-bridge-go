package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
)

// ResolveAgentID returns the directory entry only when a lookup was needed.
func ResolveAgentID(ctx context.Context, c *client.SyfoClient, slug, agent string) (string, map[string]any, error) {
	agent = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(agent), "@"))
	if targets.IsUUID(agent) {
		return agent, nil, nil
	}
	if agent == "" {
		return "", nil, fmt.Errorf("Provide an agent UUID, handle or name")
	}
	dir, err := targets.LoadDirectory(ctx, c, slug)
	if err != nil {
		return "", nil, err
	}
	var id string
	var match map[string]any
	for _, candidate := range dir.Agents {
		candidateID := strVal(candidate, "id")
		if candidateID == "" {
			continue
		}
		for _, field := range []string{"id", "handle", "displayName", "name"} {
			if !strings.EqualFold(strings.TrimPrefix(strVal(candidate, field), "@"), agent) {
				continue
			}
			if id != "" && id != candidateID {
				return "", nil, fmt.Errorf("Agent %q is ambiguous in workspace %q. Use the agent UUID", agent, slug)
			}
			id, match = candidateID, candidate
			break
		}
	}
	if match == nil {
		return "", nil, fmt.Errorf("Agent %q not found in workspace %q", agent, slug)
	}
	return id, match, nil
}

func GetMessageDeliveryOutcome(ctx context.Context, c *client.SyfoClient, slug, messageID string) (map[string]any, error) {
	if !targets.IsUUID(messageID) {
		return nil, fmt.Errorf("Message ID must be a UUID")
	}
	return c.GetMessageDeliveryOutcome(ctx, slug, strings.TrimSpace(messageID))
}

func ListAgentDeliveries(ctx context.Context, c *client.SyfoClient, slug, agent, messageID string, limit int64) (map[string]any, error) {
	if messageID != "" && !targets.IsUUID(messageID) {
		return nil, fmt.Errorf("Message ID must be a UUID")
	}
	id, _, err := ResolveAgentID(ctx, c, slug, agent)
	if err != nil {
		return nil, err
	}
	return c.ListAgentDeliveries(ctx, slug, id, strings.TrimSpace(messageID), limit)
}

func ListAgentActivities(ctx context.Context, c *client.SyfoClient, slug, agent, before string, limit int64) (map[string]any, error) {
	id, _, err := ResolveAgentID(ctx, c, slug, agent)
	if err != nil {
		return nil, err
	}
	return c.ListAgentActivities(ctx, slug, id, before, limit)
}
