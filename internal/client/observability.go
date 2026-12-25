package client

import (
	"context"
	"net/url"
	"strconv"
)

func (c *SyfoClient) getWithQuery(ctx context.Context, path string, query url.Values) (map[string]any, error) {
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return c.RequestMap(ctx, path, RequestOptions{})
}

func (c *SyfoClient) GetMessageDeliveryOutcome(ctx context.Context, slug, messageID string) (map[string]any, error) {
	path := "/api/v1/servers/" + url.PathEscape(slug) + "/messages/" + url.PathEscape(messageID) + "/delivery-outcome"
	return c.RequestMap(ctx, path, RequestOptions{})
}

func (c *SyfoClient) ListAgentDeliveries(ctx context.Context, slug, agentID, messageID string, limit int64) (map[string]any, error) {
	return c.agentHistory(ctx, slug, agentID, "deliveries", "messageId", messageID, limit)
}

func (c *SyfoClient) ListAgentActivities(ctx context.Context, slug, agentID, before string, limit int64) (map[string]any, error) {
	return c.agentHistory(ctx, slug, agentID, "activities", "before", before, limit)
}

func (c *SyfoClient) agentHistory(ctx context.Context, slug, agentID, resource, key, value string, limit int64) (map[string]any, error) {
	path := "/api/v1/servers/" + url.PathEscape(slug) + "/agents/" + url.PathEscape(agentID) + "/" + resource
	query := make(url.Values)
	if value != "" {
		query.Set(key, value)
	}
	if limit > 0 {
		query.Set("limit", strconv.FormatInt(limit, 10))
	}
	return c.getWithQuery(ctx, path, query)
}
