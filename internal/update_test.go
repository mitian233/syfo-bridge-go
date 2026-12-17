package internal_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/cli"
	"github.com/mitian233/syfo-bridge-go/internal/mcp"
	"github.com/mitian233/syfo-bridge-go/internal/update"
	"github.com/mitian233/syfo-bridge-go/internal/version"
)

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		a, b   string
		want   int
		wantOK bool
	}{
		{"0.2.1", "v0.2.1", 0, true},
		{"v0.2.1", "v0.2.2", -1, true},
		{"v0.2.1", "v0.3.0", -1, true},
		{"v0.10.0", "v0.2.9", 1, true},
		{"v0.2.1-rc.1", "v0.2.1", -1, true},
		{"v0.2.1-3-gabcdef-dirty", "v0.2.1", 0, true},
		{"v0.2.1-3-gabcdef", "v0.2.2", -1, true},
		{"v0.2.1-dirty", "v0.2.1", 0, true},
		{"dev", "v0.2.1", 0, false},
	}
	for _, tc := range cases {
		got, ok := version.Compare(tc.a, tc.b)
		if ok != tc.wantOK || got != tc.want {
			t.Fatalf("Compare(%q, %q) = (%d, %v), want (%d, %v)", tc.a, tc.b, got, ok, tc.want, tc.wantOK)
		}
	}
	if !version.IsNewer("v0.2.1", "v0.2.2") {
		t.Fatalf("expected v0.2.2 newer than v0.2.1")
	}
	if version.IsNewer("v0.2.1-2-g1234abcd", "v0.2.1") {
		t.Fatalf("expected git-describe commit after v0.2.1 not older than v0.2.1")
	}
}

func TestUpdateCheckAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v0.3.0",
			"html_url":     "https://github.com/mitian233/syfo-bridge-go/releases/tag/v0.3.0",
			"published_at": "2026-12-17T08:00:00Z",
			"assets": []map[string]any{
				{
					"name":                 "syfo-bridge_v0.3.0_linux_amd64.tar.gz",
					"browser_download_url": "https://example.com/syfo-bridge_v0.3.0_linux_amd64.tar.gz",
				},
			},
		})
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), "update-check.json")
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

	res, err := update.Check(context.Background(), update.CheckOptions{
		CurrentVersion: "v0.2.1",
		ReleaseURL:     srv.URL,
		CachePath:      cachePath,
		UseCache:       false,
		GOOS:           "linux",
		GOARCH:         "amd64",
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !res.UpdateAvailable || res.LatestVersion != "v0.3.0" || res.AssetName != "syfo-bridge_v0.3.0_linux_amd64.tar.gz" || res.Cached {
		t.Fatalf("unexpected update result: %+v", res)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit, got %d", hits.Load())
	}

	// Second call with UseCache=true inside TTL should reuse cache without HTTP call.
	cached, err := update.Check(context.Background(), update.CheckOptions{
		CurrentVersion: "v0.2.1",
		ReleaseURL:     srv.URL,
		CachePath:      cachePath,
		UseCache:       true,
		Now:            func() time.Time { return now.Add(time.Hour) },
	})
	if err != nil {
		t.Fatalf("cached Check failed: %v", err)
	}
	if !cached.Cached || !cached.UpdateAvailable || hits.Load() != 1 {
		t.Fatalf("expected cached result with 1 hit, got %+v hits=%d", cached, hits.Load())
	}

	// If current version already matches latest, cached result recomputes UpdateAvailable=false.
	same, err := update.Check(context.Background(), update.CheckOptions{
		CurrentVersion: "v0.3.0",
		ReleaseURL:     srv.URL,
		CachePath:      cachePath,
		UseCache:       true,
		Now:            func() time.Time { return now.Add(time.Hour) },
	})
	if err != nil {
		t.Fatalf("cached same-version Check failed: %v", err)
	}
	if same.UpdateAvailable {
		t.Fatalf("expected UpdateAvailable=false for v0.3.0, got %+v", same)
	}

	// Notice formatting
	notice := update.FormatNotice(res)
	if !strings.Contains(notice, "v0.2.1 -> v0.3.0") || !strings.Contains(notice, res.ReleaseURL) {
		t.Fatalf("unexpected notice: %q", notice)
	}
}

func TestCLIAndMCPVersionAndUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v9.9.9",
			"html_url": "https://github.com/mitian233/syfo-bridge-go/releases/tag/v9.9.9",
		})
	}))
	defer srv.Close()

	cfgDir := t.TempDir()
	t.Setenv("SYFO_BRIDGE_UPDATE_URL", srv.URL)
	t.Setenv("SYFO_BRIDGE_CONFIG_DIR", cfgDir)

	// CLI version & --version
	for _, argv := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		var out, errBuf bytes.Buffer
		code := cli.Run(context.Background(), argv, cli.IO{Stdout: &out, Stderr: &errBuf})
		if code != 0 || !strings.Contains(out.String(), "syfo-bridge ") {
			t.Fatalf("cli %v failed: code=%d stdout=%q stderr=%q", argv, code, out.String(), errBuf.String())
		}
	}

	// CLI update check --json
	var out, errBuf bytes.Buffer
	code := cli.Run(context.Background(), []string{"update", "check", "--json", "--config-dir", cfgDir}, cli.IO{Stdout: &out, Stderr: &errBuf})
	if code != 0 {
		t.Fatalf("cli update check failed: code=%d stderr=%q", code, errBuf.String())
	}
	var got update.Result
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid update JSON: %v (%s)", err, out.String())
	}
	if !got.UpdateAvailable || got.LatestVersion != "v9.9.9" {
		t.Fatalf("unexpected CLI update result: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "update-check.json")); err != nil {
		t.Fatalf("expected cache file to be written: %v", err)
	}

	// MCP syfo_check_update
	mcpSrv := mcp.NewServerWithOptions(mcp.ServerOptions{ConfigDir: cfgDir})
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- mcpSrv.ServeStdio(context.Background(), inR, outW)
		_ = outW.Close()
	}()
	reader := bufio.NewReader(outR)
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`+"\n")
	line1, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read MCP initialize failed: %v", err)
	}
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"syfo_check_update","arguments":{"useCache":true}}}`+"\n")
	line2, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read MCP syfo_check_update failed: %v", err)
	}
	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}
	if !strings.Contains(line1, version.Current()) {
		t.Fatalf("expected initialize version %q in %s", version.Current(), line1)
	}
	var rpcResp struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(line2), &rpcResp); err != nil || len(rpcResp.Result.Content) == 0 {
		t.Fatalf("unexpected syfo_check_update envelope: %s", line2)
	}
	var mcpUpdate update.Result
	if err := json.Unmarshal([]byte(rpcResp.Result.Content[0].Text), &mcpUpdate); err != nil {
		t.Fatalf("invalid syfo_check_update payload: %v (%s)", err, rpcResp.Result.Content[0].Text)
	}
	if mcpUpdate.LatestVersion != "v9.9.9" || !mcpUpdate.Cached || !mcpUpdate.UpdateAvailable {
		t.Fatalf("unexpected syfo_check_update result: %+v", mcpUpdate)
	}
}
