package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/version"
)

const (
	// DefaultRepo is the upstream GitHub repository checked for releases.
	DefaultRepo = "mitian233/syfo-bridge-go"
	// DefaultCacheTTL is how long passive update check results are cached.
	DefaultCacheTTL = 24 * time.Hour
	// DefaultTimeout is the HTTP timeout for explicit update checks.
	DefaultTimeout = 5 * time.Second
	// PassiveTimeout is the short timeout for passive CLI startup/exit notices.
	PassiveTimeout = 1500 * time.Millisecond
)

// Result describes the outcome of checking for a newer syfo-bridge release.
type Result struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
	AssetURL        string `json:"assetUrl,omitempty"`
	ChecksumsURL    string `json:"checksumsUrl,omitempty"`
	PublishedAt     string `json:"publishedAt,omitempty"`
	CheckedAt       string `json:"checkedAt"`
	Cached          bool   `json:"cached,omitempty"`
}

// CheckOptions configures an update check.
type CheckOptions struct {
	CurrentVersion string
	Repo           string
	ReleaseURL     string // Optional override for full GitHub latest release API URL (useful for tests/mirrors).
	CachePath      string
	CacheTTL       time.Duration
	UseCache       bool
	GOOS           string
	GOARCH         string
	HTTPClient     *http.Client
	Now            func() time.Time
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	HTMLURL     string        `json:"html_url"`
	PublishedAt string        `json:"published_at"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Disabled reports whether passive update checks are disabled via environment variable.
func Disabled() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv("SYFO_BRIDGE_NO_UPDATE_CHECK")))
	return v == "1" || v == "true" || v == "yes"
}

// CachePathForSession derives the update-check.json path beside session.json.
func CachePathForSession(sessionPath string) string {
	if strings.TrimSpace(sessionPath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(sessionPath), "update-check.json")
}

// Check checks GitHub Releases for the latest version of syfo-bridge.
func Check(ctx context.Context, opts CheckOptions) (*Result, error) {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()

	current := strings.TrimSpace(opts.CurrentVersion)
	if current == "" {
		current = version.Display(version.Version)
	}
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	if opts.UseCache && opts.CachePath != "" {
		if cached, ok := loadCache(opts.CachePath, now, ttl); ok {
			cached.CurrentVersion = current
			cached.UpdateAvailable = version.IsNewer(current, cached.LatestVersion)
			cached.Cached = true
			return cached, nil
		}
	}

	endpoint := strings.TrimSpace(opts.ReleaseURL)
	if endpoint == "" {
		endpoint = strings.TrimSpace(os.Getenv("SYFO_BRIDGE_UPDATE_URL"))
	}
	if endpoint == "" {
		repo := strings.TrimSpace(opts.Repo)
		if repo == "" {
			repo = strings.TrimSpace(os.Getenv("SYFO_BRIDGE_UPDATE_REPO"))
		}
		if repo == "" {
			repo = DefaultRepo
		}
		endpoint = fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", strings.Trim(repo, "/"))
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultTimeout}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "syfo-bridge/"+version.Current())

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Update check failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Update check failed with HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("Failed to read update check response: %w", err)
	}

	var rel githubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("Failed to parse release metadata: %w", err)
	}
	latest := strings.TrimSpace(rel.TagName)
	if latest == "" {
		return nil, fmt.Errorf("Release metadata did not include tag_name")
	}

	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}

	res := &Result{
		CurrentVersion:  current,
		LatestVersion:   latest,
		UpdateAvailable: version.IsNewer(current, latest),
		ReleaseURL:      strings.TrimSpace(rel.HTMLURL),
		PublishedAt:     strings.TrimSpace(rel.PublishedAt),
		CheckedAt:       now.Format(time.RFC3339),
	}
	if name, dlURL := matchAsset(rel.Assets, latest, goos, goarch); name != "" {
		res.AssetName = name
		res.AssetURL = dlURL
	}
	for _, asset := range rel.Assets {
		if asset.Name == "checksums.txt" {
			res.ChecksumsURL = asset.BrowserDownloadURL
			break
		}
	}

	if opts.CachePath != "" {
		_ = saveCache(opts.CachePath, res)
	}
	return res, nil
}

// CheckPassive performs a cached, best-effort update check that never fails the caller.
func CheckPassive(ctx context.Context, sessionPath string) *Result {
	if !IsAutoUpdateEnabled(ConfigPathForSession(sessionPath)) {
		return nil
	}
	checkCtx, cancel := context.WithTimeout(ctx, PassiveTimeout)
	defer cancel()
	res, err := Check(checkCtx, CheckOptions{
		CachePath:  CachePathForSession(sessionPath),
		UseCache:   true,
		HTTPClient: &http.Client{Timeout: PassiveTimeout},
	})
	if err != nil || res == nil || !res.UpdateAvailable {
		return nil
	}
	return res
}

// FormatNotice formats a concise single-line update notice for stderr.
func FormatNotice(res *Result) string {
	if res == nil || !res.UpdateAvailable {
		return ""
	}
	msg := fmt.Sprintf("Update available: %s -> %s", version.Display(res.CurrentVersion), version.Display(res.LatestVersion))
	if res.ReleaseURL != "" {
		msg += " (" + res.ReleaseURL + ")"
	}
	msg += " — run `syfo-bridge update` to upgrade."
	return msg
}

func matchAsset(assets []githubAsset, tag, goos, goarch string) (string, string) {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	exact := fmt.Sprintf("syfo-bridge_%s_%s_%s%s", tag, goos, goarch, ext)
	suffix := fmt.Sprintf("_%s_%s%s", goos, goarch, ext)
	for _, a := range assets {
		if a.Name == exact {
			return a.Name, a.BrowserDownloadURL
		}
	}
	for _, a := range assets {
		if strings.HasPrefix(a.Name, "syfo-bridge_") && strings.HasSuffix(a.Name, suffix) {
			return a.Name, a.BrowserDownloadURL
		}
	}
	return "", ""
}

func loadCache(path string, now time.Time, ttl time.Duration) (*Result, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var cached Result
	if err := json.Unmarshal(b, &cached); err != nil || cached.LatestVersion == "" || cached.CheckedAt == "" {
		return nil, false
	}
	checkedAt, err := time.Parse(time.RFC3339, cached.CheckedAt)
	if err != nil {
		return nil, false
	}
	if now.Sub(checkedAt) > ttl || now.Sub(checkedAt) < -time.Minute {
		return nil, false
	}
	return &cached, true
}

func saveCache(path string, res *Result) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	copyRes := *res
	copyRes.Cached = false
	b, err := json.MarshalIndent(&copyRes, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
