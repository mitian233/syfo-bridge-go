package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

func (c *SyfoClient) UploadAttachment(ctx context.Context, slug, channelID, name, mimeType string, file *io.SectionReader) (map[string]any, error) {
	base := "/api/v1/servers/" + url.PathEscape(slug)
	meta := map[string]any{"fileName": name, "mimeType": mimeType, "sizeBytes": file.Size()}
	post := func(path string) (map[string]any, error) {
		body, err := json.Marshal(meta)
		if err != nil {
			return nil, err
		}
		return c.RequestMap(ctx, base+path, RequestOptions{Method: http.MethodPost, Body: body})
	}
	ticket, err := post("/attachments/upload-url")
	if err != nil {
		return nil, err
	}
	key, _ := ticket["storageKey"].(string)
	raw, _ := ticket["uploadUrl"].(string)
	endpoint, err := url.Parse(raw)
	if err != nil || key == "" || endpoint.User != nil || !(strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") || endpoint.Scheme == "https" && endpoint.Host != "" || strings.HasPrefix(raw, c.BaseURL+"/")) {
		return nil, errors.New("Invalid Syfo upload ticket")
	}
	if override, _ := ticket["mimeType"].(string); override != "" {
		mimeType = override
	}
	resp, err := c.RequestRaw(ctx, raw, RequestOptions{Method: http.MethodPut, Headers: http.Header{"Content-Type": {mimeType}}, upload: file})
	if err != nil {
		// Transport errors can contain the signed URL.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var apiErr *SyfoAPIError
		if errors.As(err, &apiErr) {
			return nil, fmt.Errorf("Attachment upload failed (HTTP %d)", apiErr.Status)
		}
		return nil, errors.New("Attachment upload failed")
	}
	resp.Body.Close()
	meta["storageKey"] = key
	meta["mimeType"] = mimeType
	return post("/channels/" + url.PathEscape(channelID) + "/attachments")
}
