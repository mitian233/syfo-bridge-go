package internal_test

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

func releaseArchive(t *testing.T, windows bool, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if windows {
		z := zip.NewWriter(&buf)
		for name, data := range files {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(w, data); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		for name, data := range files {
			if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data))}); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(tw, data); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func serveRelease(t *testing.T, name string, archive []byte, sums string) (string, *atomic.Int32) {
	t.Helper()
	var downloads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			base := "http://" + r.Host
			assets := []map[string]string{{"name": name, "browser_download_url": base + "/archive"}}
			if sums != "" {
				assets = append(assets, map[string]string{"name": "checksums.txt", "browser_download_url": base + "/sums"})
			}
			json.NewEncoder(w).Encode(map[string]any{"tag_name": "v9.9.9", "assets": assets})
		case "/archive":
			downloads.Add(1)
			w.Write(archive)
		case "/sums":
			downloads.Add(1)
			io.WriteString(w, sums)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &downloads
}

func expectUpdateFile(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil || string(b) != want {
		t.Fatalf("%s: got %q, %v, want %q", path, b, err, want)
	}
}

func TestApplyRelease(t *testing.T) {
	for _, tc := range []struct{ platform, prefix, suffix, ext, sep string }{
		{"linux", "package/", "", ".tar.gz", "  "}, {"windows", "", ".exe", ".zip", " *"},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			bin, home := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			skills := filepath.Join(home, ".agents", "skills")
			old := filepath.Join(skills, "old")
			if err := os.MkdirAll(old, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(old, "obsolete"), nil, 0644); err != nil {
				t.Fatal(err)
			}
			local := t.TempDir()
			link := filepath.Join(skills, "linked")
			if err := os.Symlink(local, link); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"skills/old/SKILL.md": "updated", "skills/new/sub/file": "installed", "skills/linked/SKILL.md": "ignored"}
			for _, b := range []string{"syfo-bridge", "syfo-bridge-mcp"} {
				files[b+tc.suffix] = b
				if err := os.WriteFile(filepath.Join(bin, b+tc.suffix), []byte("old"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			entries := map[string]string{}
			for name, data := range files {
				entries[tc.prefix+name] = data
			}
			name := "syfo-bridge_v9.9.9_" + tc.platform + "_amd64" + tc.ext
			data := releaseArchive(t, tc.platform == "windows", entries)
			url, hits := serveRelease(t, name, data, fmt.Sprintf("%x%s%s\n", sha256.Sum256(data), tc.sep, name))
			cache := filepath.Join(t.TempDir(), "update-check.json")
			opts := update.ApplyOptions{CheckOptions: update.CheckOptions{CurrentVersion: "v9.9.9", ReleaseURL: url, CachePath: cache, GOOS: tc.platform, GOARCH: "amd64"}, BinDir: bin}
			res, err := update.Apply(context.Background(), opts)
			if err != nil || res.Updated || hits.Load() != 0 {
				t.Fatalf("skip: %+v %v downloads=%d", res, err, hits.Load())
			}
			opts.Force = true
			res, err = update.Apply(context.Background(), opts)
			if err != nil || !res.Updated || !res.Forced || !res.ChecksumVerified || len(res.Skills) != 3 {
				t.Fatalf("apply: %+v %v", res, err)
			}
			for _, b := range []string{"syfo-bridge", "syfo-bridge-mcp"} {
				expectUpdateFile(t, filepath.Join(bin, b+tc.suffix), b)
			}
			expectUpdateFile(t, filepath.Join(old, "SKILL.md"), "updated")
			expectUpdateFile(t, filepath.Join(skills, "new", "sub", "file"), "installed")
			if _, err := os.Stat(filepath.Join(old, "obsolete")); !os.IsNotExist(err) {
				t.Fatal("obsolete file remains")
			}
			if target, err := os.Readlink(link); err != nil || target != local {
				t.Fatalf("link changed: %q %v", target, err)
			}
			if _, err := os.Stat(filepath.Join(local, "SKILL.md")); !os.IsNotExist(err) {
				t.Fatal("wrote through link")
			}
			if res.Skills[0].Status != "skipped_symlink" || res.Skills[0].Target != local || res.Skills[1].Status != "installed" || res.Skills[2].Status != "updated" {
				t.Fatal(res.Skills)
			}
		})
	}
}

func TestApplyFailureLeavesInstallIntact(t *testing.T) {
	for _, reason := range []string{"checksum mismatch", "missing checksum", "no asset", "../escape", "/absolute", `..\escape`, "second binary"} {
		t.Run(reason, func(t *testing.T) {
			bin, skills := t.TempDir(), t.TempDir()
			files := map[string]string{"syfo-bridge": "cli", "syfo-bridge-mcp": "mcp", "skills/test/SKILL.md": "skill"}
			for path := range files {
				dest := filepath.Join(bin, path)
				if strings.HasPrefix(path, "skills/") {
					dest = filepath.Join(skills, "test", "SKILL.md")
				}
				if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
					t.Fatal(err)
				}
				if reason == "second binary" && path == "syfo-bridge-mcp" {
					if err := os.Mkdir(dest, 0755); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := os.WriteFile(dest, []byte("original"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			name := "syfo-bridge_v9.9.9_linux_amd64.tar.gz"
			sums := ""
			switch reason {
			case "checksum mismatch":
				sums = strings.Repeat("0", 64) + "  " + name
			case "missing checksum":
				sums = strings.Repeat("0", 64) + "  other"
			case "no asset":
				name = "other.tar.gz"
			case "second binary":
			default:
				files[reason] = "bad"
			}
			url, _ := serveRelease(t, name, releaseArchive(t, false, files), sums)
			_, err := update.Apply(context.Background(), update.ApplyOptions{CheckOptions: update.CheckOptions{CurrentVersion: "v1.0.0", GOOS: "linux", GOARCH: "amd64", ReleaseURL: url}, BinDir: bin, SkillsDir: skills})
			if err == nil {
				t.Fatal("accepted invalid update")
			}
			expectUpdateFile(t, filepath.Join(bin, "syfo-bridge"), "original")
			if reason != "second binary" {
				expectUpdateFile(t, filepath.Join(bin, "syfo-bridge-mcp"), "original")
			}
			expectUpdateFile(t, filepath.Join(skills, "test", "SKILL.md"), "original")
		})
	}
}

func TestCLIApply(t *testing.T) {
	bin, skills, cfg := t.TempDir(), t.TempDir(), t.TempDir()
	suffix, ext := "", ".tar.gz"
	if runtime.GOOS == "windows" {
		suffix, ext = ".exe", ".zip"
	}
	name := "syfo-bridge_v9.9.9_" + runtime.GOOS + "_" + runtime.GOARCH + ext
	data := releaseArchive(t, runtime.GOOS == "windows", map[string]string{"syfo-bridge" + suffix: "cli", "syfo-bridge-mcp" + suffix: "mcp"})
	url, hits := serveRelease(t, name, data, "")
	t.Setenv("SYFO_BRIDGE_UPDATE_URL", url)
	t.Setenv("SYFO_BRIDGE_BIN_DIR", bin)
	t.Setenv("SYFO_BRIDGE_SKILLS_DIR", skills)
	run := func(code int, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		if got := cli.Run(context.Background(), append(args, "--config-dir", cfg), cli.IO{Stdout: &out, Stderr: &stderr}); got != code {
			t.Fatalf("%v: code=%d %s %s", args, got, out.String(), stderr.String())
		}
		return out.Bytes()
	}
	run(0, "update", "check", "--json")
	run(1, "update", "check", "--force")
	if hits.Load() != 0 {
		t.Fatal("check downloaded files")
	}
	var result update.ApplyResult
	if err := json.Unmarshal(run(0, "update", "--json"), &result); err != nil || !result.Updated || result.ChecksumVerified || hits.Load() != 1 {
		t.Fatalf("%+v %v", result, err)
	}
	expectUpdateFile(t, filepath.Join(bin, "syfo-bridge"+suffix), "cli")
	expectUpdateFile(t, filepath.Join(bin, "syfo-bridge-mcp"+suffix), "mcp")
	b, err := os.ReadFile(filepath.Join(cfg, "update-check.json"))
	var cached update.Result
	if err != nil || json.Unmarshal(b, &cached) != nil || cached.CurrentVersion != "v9.9.9" || cached.UpdateAvailable {
		t.Fatalf("cache: %s %v", b, err)
	}
	if err := json.Unmarshal(run(0, "update", "--force", "--json"), &result); err != nil || !result.Forced || hits.Load() != 2 {
		t.Fatalf("forced: %+v %v", result, err)
	}
}

func TestAutoUpdateConfigAndCLI(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v9.9.9",
			"html_url": "https://github.com/mitian233/syfo-bridge-go/releases/tag/v9.9.9",
		})
	}))
	defer srv.Close()

	cfgDir := t.TempDir()
	sessionPath := filepath.Join(cfgDir, "session.json")
	configPath := update.ConfigPathForSession(sessionPath)
	t.Setenv("SYFO_BRIDGE_UPDATE_URL", srv.URL)
	t.Setenv("SYFO_BRIDGE_NO_UPDATE_CHECK", "")

	run := func(code int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if got := cli.Run(context.Background(), append(args, "--config-dir", cfgDir), cli.IO{Stdout: &out, Stderr: &stderr}); got != code {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", args, got, out.String(), stderr.String())
		}
		return out.String()
	}

	// Default: enabled before config.json exists.
	var st update.AutoUpdateStatus
	if err := json.Unmarshal([]byte(run(0, "update", "status", "--json")), &st); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	if !st.AutoUpdate || !st.Effective || st.EnvDisabled || st.ConfigPath != configPath {
		t.Fatalf("unexpected default status: %+v", st)
	}

	// Disable persists config.json and blocks CheckPassive without making HTTP calls.
	if err := json.Unmarshal([]byte(run(0, "update", "disable", "--json")), &st); err != nil {
		t.Fatalf("unmarshal disable: %v", err)
	}
	if st.AutoUpdate || st.Effective {
		t.Fatalf("expected disabled status: %+v", st)
	}
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("expected config.json to be written: %v", err)
	}
	if res := update.CheckPassive(context.Background(), sessionPath); res != nil {
		t.Fatalf("expected nil CheckPassive when disabled, got %+v", res)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP hits when auto-update disabled, got %d", hits.Load())
	}

	// Re-enable restores passive checks.
	if err := json.Unmarshal([]byte(run(0, "update", "enable", "--json")), &st); err != nil {
		t.Fatalf("unmarshal enable: %v", err)
	}
	if !st.AutoUpdate || !st.Effective {
		t.Fatalf("expected enabled status: %+v", st)
	}
	if res := update.CheckPassive(context.Background(), sessionPath); res == nil || res.LatestVersion != "v9.9.9" {
		t.Fatalf("expected passive check result after re-enable, got %+v", res)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit after re-enable, got %d", hits.Load())
	}

	// Env override disables effective state even when config says enabled.
	t.Setenv("SYFO_BRIDGE_NO_UPDATE_CHECK", "1")
	if err := json.Unmarshal([]byte(run(0, "update", "status", "--json")), &st); err != nil {
		t.Fatalf("unmarshal env status: %v", err)
	}
	if !st.AutoUpdate || st.Effective || !st.EnvDisabled {
		t.Fatalf("expected env override status: %+v", st)
	}
	if plain := run(0, "update", "status"); !strings.Contains(plain, "Auto-update (effective): disabled") {
		t.Fatalf("unexpected plain status output: %q", plain)
	}
}
