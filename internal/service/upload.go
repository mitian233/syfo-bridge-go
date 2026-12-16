package service

import (
	"context"
	"errors"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
)

func UploadAttachment(ctx context.Context, c *client.SyfoClient, server, channel, path string) (map[string]any, error) {
	slug, err := c.GetDefaultServer(server)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Upload requires a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("Upload requires a regular file")
	}
	resolved, err := targets.ResolveTarget(ctx, c, slug, channel, targets.ResolveOptions{})
	if err != nil {
		return nil, err
	}
	if resolved.ChannelID == nil || *resolved.ChannelID == "" {
		return nil, errors.New("Upload requires an existing channel, thread or DM")
	}
	ext := strings.ToLower(filepath.Ext(path))
	mimeType, _, _ := strings.Cut(mime.TypeByExtension(ext), ";")
	switch ext {
	case ".ts", ".tsx":
		mimeType = "text/typescript"
	case ".go":
		mimeType = "text/x-go"
	case ".rs":
		mimeType = "text/x-rust"
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	result, err := c.UploadAttachment(ctx, slug, *resolved.ChannelID, filepath.Base(path), mimeType, io.NewSectionReader(f, 0, info.Size()))
	if err != nil {
		return nil, err
	}
	attachment, _ := result["attachment"].(map[string]any)
	id, _ := attachment["id"].(string)
	if !targets.IsUUID(id) {
		return nil, errors.New("Missing or invalid Syfo attachment ID")
	}
	return result, nil
}
