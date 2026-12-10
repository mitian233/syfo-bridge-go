package session

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultBaseURL = "https://app.syfo.ai"
	DefaultWSURL   = "wss://gateway.syfo.ai"
)

// Session represents persisted Syfo session configuration and cookies.
type Session struct {
	BaseURL       string            `json:"baseUrl"`
	WSURL         string            `json:"wsUrl"`
	DefaultServer *string           `json:"defaultServer"`
	Cookies       map[string]string `json:"cookies"`
	UpdatedAt     *string           `json:"updatedAt"`
	Version       *string           `json:"version"`
}

var (
	cookieNameRe = regexp.MustCompile(`^[!#$%&'*+.^_` + "`" + `|~0-9A-Za-z-]+$`)
	intRe        = regexp.MustCompile(`^-?\d+$`)
	ctrlCharRe   = regexp.MustCompile(`[\x00-\x1f\x7f]`)
	bareTokenRe  = regexp.MustCompile(`[=:\s;]`)
	cookiePrefix = regexp.MustCompile(`(?i)^(?:Set-Cookie|Cookie):\s*`)
	setCookiePre = regexp.MustCompile(`(?i)^Set-Cookie:`)
	cookiePre    = regexp.MustCompile(`(?i)^Cookie:`)

	cookieAttributes = map[string]bool{
		"path":        true,
		"domain":      true,
		"expires":     true,
		"max-age":     true,
		"samesite":    true,
		"secure":      true,
		"httponly":    true,
		"priority":    true,
		"partitioned": true,
	}

	rotateMu sync.Mutex
)

// NewUUID generates a random RFC 4122 v4 UUID string.
func NewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// GetConfigDir returns the configuration directory for syfo-bridge.
func GetConfigDir() string {
	if v := strings.TrimSpace(os.Getenv("SYFO_BRIDGE_CONFIG_DIR")); v != "" {
		return expandHome(v)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, ".config", "syfo-bridge")
}

// SessionPathForConfigDir returns the session.json path inside configDir.
func SessionPathForConfigDir(configDir string) string {
	return filepath.Join(expandHome(strings.TrimSpace(configDir)), "session.json")
}

// GetSessionPath returns the path to session.json.
func GetSessionPath() string {
	if v := strings.TrimSpace(os.Getenv("SYFO_BRIDGE_SESSION")); v != "" {
		return expandHome(v)
	}
	return filepath.Join(GetConfigDir(), "session.json")
}

func cookiePair(part string) (string, string, bool) {
	eq := strings.IndexByte(part, '=')
	if eq < 0 {
		return strings.TrimSpace(part), "", false
	}
	return strings.TrimSpace(part[:eq]), strings.TrimSpace(part[eq+1:]), true
}

func setCookie(cookies map[string]string, name, value string) bool {
	if !cookieNameRe.MatchString(name) || ctrlCharRe.MatchString(value) {
		return false
	}
	if cur, ok := cookies[name]; ok && cur == value {
		return false
	}
	cookies[name] = value
	return true
}

func parseExpires(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	if t, err := http.ParseTime(raw); err == nil {
		return t, true
	}
	layouts := []string{
		time.RFC1123,
		time.RFC1123Z,
		time.RFC850,
		time.ANSIC,
		"Mon, 02-Jan-2006 15:04:05 MST",
		"Mon, 2-Jan-2006 15:04:05 MST",
		"Mon, 02 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// ParseCookieInput parses a bare Better Auth token, Cookie header, or Set-Cookie header(s).
func ParseCookieInput(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]string{}
	}
	rawLines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	if len(lines) == 1 && !bareTokenRe.MatchString(lines[0]) {
		return map[string]string{
			"__Secure-better-auth.session_token": lines[0],
		}
	}

	cookies := map[string]string{}
	for _, line := range lines {
		stripped := cookiePrefix.ReplaceAllString(line, "")
		parts := strings.Split(stripped, ";")
		hasAttrs := false
		for _, part := range parts[1:] {
			k, _, _ := cookiePair(part)
			if cookieAttributes[strings.ToLower(k)] {
				hasAttrs = true
				break
			}
		}
		if setCookiePre.MatchString(line) || (!cookiePre.MatchString(line) && hasAttrs) {
			ApplySetCookieHeaders(cookies, []string{strings.Join(parts, ";")})
			continue
		}
		for _, part := range parts {
			name, value, hasEq := cookiePair(part)
			if hasEq && value != "" && !cookieAttributes[strings.ToLower(name)] {
				setCookie(cookies, name, value)
			}
		}
	}
	return cookies
}

// ApplySetCookieHeaders updates or deletes cookies from Set-Cookie header strings.
func ApplySetCookieHeaders(cookies map[string]string, setCookieHeaders []string) bool {
	changed := false
	now := time.Now()
	for _, header := range setCookieHeaders {
		stripped := setCookiePre.ReplaceAllString(header, "")
		parts := strings.Split(stripped, ";")
		if len(parts) == 0 {
			continue
		}
		name, value, hasEq := cookiePair(parts[0])
		if !cookieNameRe.MatchString(name) || !hasEq {
			continue
		}
		attrs := make(map[string]string, len(parts)-1)
		for _, attr := range parts[1:] {
			k, v, _ := cookiePair(attr)
			if k != "" {
				attrs[strings.ToLower(k)] = v
			}
		}
		expired := false
		if maxAgeStr, ok := attrs["max-age"]; ok && intRe.MatchString(maxAgeStr) {
			if n, err := strconv.ParseInt(maxAgeStr, 10, 64); err == nil {
				expired = n <= 0
			}
		} else if expStr, ok := attrs["expires"]; ok {
			if expTime, ok := parseExpires(expStr); ok {
				expired = !expTime.After(now)
			}
		}
		if value == "" || expired {
			if _, exists := cookies[name]; exists {
				delete(cookies, name)
				changed = true
			}
		} else if setCookie(cookies, name, value) {
			changed = true
		}
	}
	return changed
}

// FormatCookieHeader serializes cookies into a single Cookie HTTP header value.
func FormatCookieHeader(cookies map[string]string) string {
	if len(cookies) == 0 {
		return ""
	}
	keys := make([]string, 0, len(cookies))
	for k, v := range cookies {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+cookies[k])
	}
	return strings.Join(parts, "; ")
}

func sessionDirectory(file string, create bool) (string, error) {
	dir := filepath.Dir(file)
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	stat, err := os.Lstat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !create {
			return dir, nil
		}
		return "", err
	}
	if !stat.IsDir() {
		return "", errors.New("Session directory must be a directory, without a symbolic link")
	}
	if create && stat.Mode().Perm() != 0o700 {
		return "", errors.New("Session directory must have mode 0700")
	}
	return dir, nil
}

func sessionFileStat(file string) (os.FileInfo, error) {
	stat, err := os.Lstat(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, errors.New("Session path must be a regular file, without a symbolic link")
	}
	return stat, nil
}

func readStoredSession(file string) (*Session, error) {
	if _, err := sessionDirectory(file, false); err != nil {
		return nil, err
	}
	stat, err := sessionFileStat(file)
	if err != nil {
		return nil, err
	}
	if stat == nil {
		return nil, nil
	}
	f, err := openNoFollowReadOnly(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	fstat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fstat.Mode().IsRegular() {
		return nil, errors.New("Session path must be a regular file")
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	// Ensure JSON is an object, not array or primitive.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &syntaxErr) || errors.As(err, &typeErr) {
			return nil, nil
		}
		return nil, err
	}
	if raw == nil {
		return nil, nil
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, nil
	}
	if s.Cookies == nil {
		s.Cookies = map[string]string{}
	}
	if s.Version == nil || *s.Version == "" {
		v := fileVersionTag(fstat)
		s.Version = &v
	}
	return &s, nil
}

// LoadSession loads session.json and merges environment variable overrides.
func LoadSession(sessionPath string) (*Session, error) {
	if sessionPath == "" {
		sessionPath = GetSessionPath()
	}
	stored, err := readStoredSession(sessionPath)
	if err != nil {
		return nil, err
	}
	baseURL := os.Getenv("SYFO_BASE_URL")
	if baseURL == "" && stored != nil && stored.BaseURL != "" {
		baseURL = stored.BaseURL
	}
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}

	wsURL := os.Getenv("SYFO_WS_URL")
	if wsURL == "" && stored != nil && stored.WSURL != "" {
		wsURL = stored.WSURL
	}
	if wsURL == "" {
		wsURL = DefaultWSURL
	}

	var defaultServer *string
	if envSrv := os.Getenv("SYFO_SERVER"); envSrv != "" {
		defaultServer = &envSrv
	} else if stored != nil && stored.DefaultServer != nil && *stored.DefaultServer != "" {
		v := *stored.DefaultServer
		defaultServer = &v
	}

	cookies := map[string]string{}
	if stored != nil {
		for k, v := range stored.Cookies {
			cookies[k] = v
		}
	}
	if envCookie := os.Getenv("SYFO_BRIDGE_COOKIE"); envCookie != "" {
		for k, v := range ParseCookieInput(envCookie) {
			cookies[k] = v
		}
	}

	var updatedAt, version *string
	if stored != nil {
		updatedAt = stored.UpdatedAt
		version = stored.Version
	}

	return &Session{
		BaseURL:       baseURL,
		WSURL:         wsURL,
		DefaultServer: defaultServer,
		Cookies:       cookies,
		UpdatedAt:     updatedAt,
		Version:       version,
	}, nil
}

func writeStoredSession(s *Session, file, version string) (*Session, error) {
	dir, err := sessionDirectory(file, true)
	if err != nil {
		return nil, err
	}
	if _, err := sessionFileStat(file); err != nil {
		return nil, err
	}
	baseURL := s.BaseURL
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	wsURL := s.WSURL
	if wsURL == "" {
		wsURL = DefaultWSURL
	}
	cookies := map[string]string{}
	for k, v := range s.Cookies {
		cookies[k] = v
	}
	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	vCopy := version
	var defSrv *string
	if s.DefaultServer != nil && *s.DefaultServer != "" {
		d := *s.DefaultServer
		defSrv = &d
	}
	payload := &Session{
		BaseURL:       baseURL,
		WSURL:         wsURL,
		DefaultServer: defSrv,
		Cookies:       cookies,
		UpdatedAt:     &nowStr,
		Version:       &vCopy,
	}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, err
	}
	encoded = append(encoded, '\n')

	tempPath := filepath.Join(dir, ".session-"+NewUUID())
	f, err := os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = os.Remove(tempPath)
	}()

	writeErr := func() error {
		defer f.Close()
		if err := f.Chmod(0o600); err != nil {
			return err
		}
		_, err := f.Write(encoded)
		return err
	}()
	if writeErr != nil {
		return nil, writeErr
	}
	if _, err := sessionFileStat(file); err != nil {
		return nil, err
	}
	if err := os.Rename(tempPath, file); err != nil {
		return nil, err
	}
	return payload, nil
}

// SaveSession atomically saves the session with a fresh version UUID and 0600 permissions.
func SaveSession(s *Session, sessionPath string) (*Session, error) {
	if sessionPath == "" {
		sessionPath = GetSessionPath()
	}
	abs, err := filepath.Abs(sessionPath)
	if err != nil {
		return nil, err
	}
	return writeStoredSession(s, abs, NewUUID())
}

// RotateSessionCookies merges rotated Set-Cookie headers into the stored session if version matches.
func RotateSessionCookies(sessionPath, version string, setCookies []string) (*Session, error) {
	if version == "" || len(setCookies) == 0 {
		return nil, nil
	}
	abs, err := filepath.Abs(sessionPath)
	if err != nil {
		return nil, err
	}
	rotateMu.Lock()
	defer rotateMu.Unlock()

	stored, err := readStoredSession(abs)
	if err != nil {
		return nil, err
	}
	if stored == nil || stored.Version == nil || *stored.Version != version {
		return nil, nil
	}
	if stored.Cookies == nil {
		stored.Cookies = map[string]string{}
	}
	if ApplySetCookieHeaders(stored.Cookies, setCookies) {
		return writeStoredSession(stored, abs, version)
	}
	return stored, nil
}

// ClearSession removes the stored session file if it exists (and matches expectedVersion when non-nil).
func ClearSession(sessionPath string, expectedVersion *string) (bool, error) {
	if sessionPath == "" {
		sessionPath = GetSessionPath()
	}
	abs, err := filepath.Abs(sessionPath)
	if err != nil {
		return false, err
	}
	if _, err := sessionDirectory(abs, false); err != nil {
		return false, err
	}
	stat, err := sessionFileStat(abs)
	if err != nil {
		return false, err
	}
	if stat == nil {
		return false, nil
	}
	if expectedVersion != nil {
		stored, err := readStoredSession(abs)
		if err != nil {
			return false, err
		}
		var storedVer string
		if stored != nil && stored.Version != nil {
			storedVer = *stored.Version
		}
		if storedVer != *expectedVersion {
			return false, nil
		}
	}
	if err := os.Remove(abs); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
