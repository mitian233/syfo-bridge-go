package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func download(ctx context.Context, client *http.Client, url string, dst io.Writer, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: %s", resp.Status)
	}
	n, err := io.Copy(dst, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("download exceeds %d bytes", limit)
	}
	return nil
}

func fetchArchive(ctx context.Context, opts ApplyOptions, res *Result, filename string) error {
	client := opts.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	timeout := opts.DownloadTimeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	f, err := os.Create(filename)
	if err != nil {
		return err
	}
	digest := sha256.New()
	err = download(ctx, client, res.AssetURL, io.MultiWriter(f, digest), 256<<20)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if res.ChecksumsURL == "" {
		return nil
	}
	var sums bytes.Buffer
	if err := download(ctx, client, res.ChecksumsURL, &sums, 1<<20); err != nil {
		return fmt.Errorf("checksums.txt: %w", err)
	}
	for _, line := range strings.Split(sums.String(), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != res.AssetName {
			continue
		}
		expected, err := hex.DecodeString(fields[0])
		if err != nil || !bytes.Equal(expected, digest.Sum(nil)) {
			return fmt.Errorf("SHA256 checksum mismatch for %s", res.AssetName)
		}
		return nil
	}
	return fmt.Errorf("missing SHA256 checksum for %s", res.AssetName)
}

// Extract only regular files and directories into a new private directory.
func extractArchive(filename, dir string, zipped bool) error {
	remaining := int64(512 << 20)
	entries := 0
	extract := func(name string, info os.FileInfo, r io.Reader) error {
		entries++
		if entries > 10000 {
			return fmt.Errorf("too many archive entries")
		}
		if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, `\:`) {
			return fmt.Errorf("unsafe archive path %q", name)
		}
		for _, part := range strings.Split(name, "/") {
			if part == ".." || (part != "." && strings.TrimRight(part, ". ") != part) {
				return fmt.Errorf("unsafe archive path %q", name)
			}
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if info.IsDir() {
			return os.MkdirAll(dst, 0755)
		}
		size := info.Size()
		if !info.Mode().IsRegular() || size < 0 || size > 128<<20 || size > remaining {
			return fmt.Errorf("invalid archive entry %q", name)
		}
		remaining -= size
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		mode := os.FileMode(0644) | info.Mode().Perm()&0111
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, io.LimitReader(r, size+1))
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if n != size {
			return fmt.Errorf("incorrect size for %q", name)
		}
		return closeErr
	}
	if zipped {
		z, err := zip.OpenReader(filename)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, entry := range z.File {
			r, err := entry.Open()
			if err != nil {
				return err
			}
			err = extract(entry.Name, entry.FileInfo(), r)
			r.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	f, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			// Read through the gzip trailer to check its CRC even for older releases.
			n, err := io.Copy(io.Discard, io.LimitReader(gz, 1<<20))
			if n == 1<<20 {
				return fmt.Errorf("excess trailing archive data")
			}
			return err
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			return fmt.Errorf("unsupported archive entry %q", h.Name)
		}
		if err := extract(h.Name, h.FileInfo(), tr); err != nil {
			return err
		}
	}
}
