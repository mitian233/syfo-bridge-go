package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/mitian233/syfo-bridge-go/internal/session"
)

var (
	urlRedactRe   = regexp.MustCompile(`(?i)(?:https?://|wss?://|//)[^\s<>'"` + "`" + `]+`)
	authRedactRe  = regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+\S+`)
	credRedactRe  = regexp.MustCompile(`(?i)\b(?:set-cookie|cookie|authorization|[\w.-]*(?:token|password|secret|signature|credential|api[-_]?key|session[-_]?data)[\w.-]*)["']?\s*[:=].*`)
	jwtRedactRe   = regexp.MustCompile(`\beyJ[\w-]+\.[\w-]+\.[\w-]+\b`)
	ctrlSpacesRe  = regexp.MustCompile(`[\x00-\x1f\x7f]+`)
	apiCodeValid  = regexp.MustCompile(`(?i)^[a-z][a-z0-9_-]{0,63}$`)
	redirectCodes = map[int]bool{301: true, 302: true, 303: true, 307: true, 308: true}
)

const maxRedirects = 5

// ScrubErrorText removes secrets, URLs, tokens, credentials, and control characters,
// bounding the result to 300 characters.
func ScrubErrorText(value string, secrets []string) string {
	if value == "" {
		return ""
	}
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		forms := map[string]struct{}{
			secret:                  {},
			url.QueryEscape(secret): {},
		}
		if b, err := json.Marshal(secret); err == nil && len(b) >= 2 {
			forms[string(b[1:len(b)-1])] = struct{}{}
		}
		for form := range forms {
			if form != "" {
				value = strings.ReplaceAll(value, form, "[redacted]")
			}
		}
	}
	value = urlRedactRe.ReplaceAllString(value, "[redacted URL]")
	value = authRedactRe.ReplaceAllString(value, "[redacted authorization]")
	value = credRedactRe.ReplaceAllString(value, "[redacted credentials]")
	value = jwtRedactRe.ReplaceAllString(value, "[redacted token]")
	value = ctrlSpacesRe.ReplaceAllString(value, " ")
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > 300 {
		value = string(runes[:300])
	}
	return value
}

// SyfoAPIError represents a scrubbed HTTP error returned by the Syfo API.
type SyfoAPIError struct {
	Status  int    `json:"status"`
	Code    string `json:"code,omitempty"`
	ErrText string `json:"error,omitempty"`
	Message string `json:"message"`
}

func (e *SyfoAPIError) Error() string {
	return e.Message
}

// NewSyfoAPIError constructs a scrubbed SyfoAPIError from an API JSON detail map.
func NewSyfoAPIError(status int, method string, detail map[string]any, secrets []string) *SyfoAPIError {
	var rawCode, rawErr, rawMsg string
	if detail != nil {
		if v, ok := detail["code"].(string); ok {
			rawCode = v
		}
		if v, ok := detail["error"].(string); ok {
			rawErr = v
		}
		if v, ok := detail["message"].(string); ok {
			rawMsg = v
		}
	}
	code := ScrubErrorText(rawCode, secrets)
	errText := ScrubErrorText(rawErr, secrets)
	msg := ScrubErrorText(rawMsg, secrets)
	if msg == "" {
		msg = errText
	}
	prefix := fmt.Sprintf("Syfo API %d %s", status, method)
	fullMsg := prefix
	if msg != "" {
		fullMsg = prefix + ": " + msg
	}
	apiErr := &SyfoAPIError{
		Status:  status,
		Message: fullMsg,
	}
	if code != "" && apiCodeValid.MatchString(code) {
		apiErr.Code = code
	}
	if errText != "" {
		apiErr.ErrText = errText
	}
	return apiErr
}

// FormattedError is the scrubbed JSON representation of an error.
type FormattedError struct {
	Message string `json:"message"`
	Status  *int   `json:"status,omitempty"`
	Code    string `json:"code,omitempty"`
	Error   string `json:"error,omitempty"`
}

// StatusError is an optional interface for errors carrying an HTTP status code.
type StatusError interface {
	HTTPStatus() int
}

// HTTPStatus implements StatusError on SyfoAPIError.
func (e *SyfoAPIError) HTTPStatus() int {
	return e.Status
}

// ErrorStatus extracts an HTTP status code from err if present.
func ErrorStatus(err error) (int, bool) {
	if err == nil {
		return 0, false
	}
	var apiErr *SyfoAPIError
	if errors.As(err, &apiErr) {
		return apiErr.Status, true
	}
	var se StatusError
	if errors.As(err, &se) {
		return se.HTTPStatus(), true
	}
	return 0, false
}

// FormatError formats and scrubs any error for CLI or MCP output.
func FormatError(err error) FormattedError {
	if err == nil {
		return FormattedError{Message: "Unexpected error"}
	}
	msg := ScrubErrorText(err.Error(), nil)
	if msg == "" {
		msg = "Unexpected error"
	}
	out := FormattedError{Message: msg}
	var apiErr *SyfoAPIError
	if errors.As(err, &apiErr) {
		st := apiErr.Status
		out.Status = &st
		out.Code = apiErr.Code
		out.Error = apiErr.ErrText
		return out
	}
	if st, ok := ErrorStatus(err); ok {
		out.Status = &st
	}
	return out
}

// HTTPDoer abstracts *http.Client for test injection.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Options configures a SyfoClient.
type Options struct {
	SessionPath    string
	Session        *session.Session
	BaseURL        string
	WSURL          string
	HTTPClient     HTTPDoer
	PersistCookies *bool
}

// SyfoClient communicates with the Syfo HTTP API using human session cookies.
type SyfoClient struct {
	SessionPath    string
	Session        *session.Session
	BaseURL        string
	WSURL          string
	HTTPClient     HTTPDoer
	PersistCookies bool

	mu sync.Mutex
}

// New creates a SyfoClient with session loading and defaults.
func New(opts Options) (*SyfoClient, error) {
	sessionPath := opts.SessionPath
	if sessionPath == "" {
		sessionPath = session.GetSessionPath()
	}
	sess := opts.Session
	if sess == nil {
		var err error
		sess, err = session.LoadSession(sessionPath)
		if err != nil {
			return nil, err
		}
	}
	if sess.Cookies == nil {
		sess.Cookies = map[string]string{}
	}
	baseURL := opts.BaseURL
	if baseURL == "" {
		baseURL = sess.BaseURL
	}
	if baseURL == "" {
		baseURL = session.DefaultBaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")

	wsURL := opts.WSURL
	if wsURL == "" {
		wsURL = sess.WSURL
	}
	if wsURL == "" {
		wsURL = session.DefaultWSURL
	}
	wsURL = strings.TrimRight(wsURL, "/")

	doer := opts.HTTPClient
	if doer == nil {
		doer = &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}

	persist := os.Getenv("SYFO_BRIDGE_COOKIE") == ""
	if opts.PersistCookies != nil {
		persist = *opts.PersistCookies && os.Getenv("SYFO_BRIDGE_COOKIE") == ""
	}

	return &SyfoClient{
		SessionPath:    sessionPath,
		Session:        sess,
		BaseURL:        baseURL,
		WSURL:          wsURL,
		HTTPClient:     doer,
		PersistCookies: persist,
	}, nil
}

// GetDefaultServer returns the override slug or configured default workspace slug.
func (c *SyfoClient) GetDefaultServer(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if c.Session != nil && c.Session.DefaultServer != nil && *c.Session.DefaultServer != "" {
		return *c.Session.DefaultServer, nil
	}
	return "", errors.New("No Syfo workspace configured. Set SYFO_SERVER, pass --server <slug>, or re-login with `syfo-bridge auth login --server <slug>`.")
}

// HasCookies reports whether the client currently holds any session cookies.
func (c *SyfoClient) HasCookies() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Session != nil && len(c.Session.Cookies) > 0
}

// RequestOptions configures an individual API request.
type RequestOptions struct {
	Method         string
	Headers        http.Header
	Body           []byte
	upload         *io.SectionReader
	RawResponse    bool
	Secrets        []string
	OnSessionError func(error)
}

func urlOrigin(u *url.URL) string {
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

// RequestRaw performs an HTTP request with manual redirect handling and cookie rotation,
// returning the raw *http.Response on 2xx status. Caller must close resp.Body.
func (c *SyfoClient) RequestRaw(ctx context.Context, endpoint string, opts RequestOptions) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rawURL := endpoint
	if strings.HasPrefix(endpoint, "/") {
		rawURL = c.BaseURL + endpoint
	}
	curURL, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	baseParsed, err := url.Parse(c.BaseURL)
	if err != nil {
		return nil, err
	}
	origin := urlOrigin(baseParsed)

	method := strings.ToUpper(opts.Method)
	if method == "" {
		method = http.MethodGet
	}
	headers := make(http.Header)
	for k, vals := range opts.Headers {
		for _, v := range vals {
			headers.Add(k, v)
		}
	}
	body := opts.Body
	if len(body) > 0 && headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", "application/json")
	}
	explicitCookie := headers.Get("Cookie")
	headers.Del("Cookie")

	sensitiveSet := make(map[string]struct{}, len(opts.Secrets))
	for _, s := range opts.Secrets {
		if s != "" {
			sensitiveSet[s] = struct{}{}
		}
	}
	collectSecrets := func() []string {
		out := make([]string, 0, len(sensitiveSet))
		for s := range sensitiveSet {
			out = append(out, s)
		}
		return out
	}

	var resp *http.Response
	for hop := 0; ; hop++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sameOrigin := urlOrigin(curURL) == origin
		reqHeaders := headers.Clone()
		if sameOrigin {
			c.mu.Lock()
			for _, v := range c.Session.Cookies {
				if v != "" {
					sensitiveSet[v] = struct{}{}
				}
			}
			cookieHeader := ""
			if hop == 0 && explicitCookie != "" {
				cookieHeader = explicitCookie
			} else {
				cookieHeader = session.FormatCookieHeader(c.Session.Cookies)
			}
			c.mu.Unlock()
			if cookieHeader != "" {
				reqHeaders.Set("Cookie", cookieHeader)
			}
		} else {
			reqHeaders.Del("Authorization")
			reqHeaders.Del("Proxy-Authorization")
		}

		var bodyReader io.Reader
		if opts.upload != nil {
			bodyReader = opts.upload
		} else if body != nil {
			bodyReader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, curURL.String(), bodyReader)
		if err != nil {
			return nil, err
		}
		req.Header = reqHeaders
		if opts.upload != nil {
			req.ContentLength = opts.upload.Size()
			if req.ContentLength == 0 {
				req.Body = http.NoBody
			}
		}

		resp, err = c.HTTPClient.Do(req)
		if err != nil {
			return nil, err
		}

		if sameOrigin && ctx.Err() == nil {
			setCookies := resp.Header.Values("Set-Cookie")
			for _, sc := range setCookies {
				pair := strings.SplitN(sc, ";", 2)[0]
				if eq := strings.IndexByte(pair, '='); eq >= 0 {
					v := strings.TrimSpace(pair[eq+1:])
					if v != "" {
						sensitiveSet[v] = struct{}{}
					}
				}
			}
			if err := c.ApplyCookies(setCookies); err != nil {
				okStatus := resp.StatusCode >= 200 && resp.StatusCode < 300
				if opts.OnSessionError == nil || !okStatus {
					_ = resp.Body.Close()
					return nil, err
				}
				opts.OnSessionError(err)
			}
		}

		loc := resp.Header.Get("Location")
		if !redirectCodes[resp.StatusCode] || loc == "" {
			break
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if opts.upload != nil {
			return nil, errors.New("Unexpected upload redirect")
		}

		if hop == maxRedirects {
			return nil, errors.New("Too many Syfo API redirects")
		}
		nextRel, err := url.Parse(loc)
		if err != nil {
			return nil, err
		}
		nextURL := curURL.ResolveReference(nextRel)
		scheme := strings.ToLower(nextURL.Scheme)
		if scheme != "http" && scheme != "https" {
			return nil, errors.New("Unsupported Syfo API redirect protocol")
		}
		if (resp.StatusCode == 303 && method != http.MethodHead) ||
			((resp.StatusCode == 301 || resp.StatusCode == 302) && method == http.MethodPost) {
			method = http.MethodGet
			body = nil
			headers.Del("Content-Type")
			headers.Del("Content-Length")
		}
		if urlOrigin(nextURL) != urlOrigin(curURL) && (body != nil || (method != http.MethodGet && method != http.MethodHead)) {
			return nil, errors.New("Refusing to redirect a Syfo API write to a different origin")
		}
		curURL = nextURL
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		rawBody, _ := io.ReadAll(resp.Body)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var detail map[string]any
		_ = json.Unmarshal(rawBody, &detail)
		return nil, NewSyfoAPIError(resp.StatusCode, method, detail, collectSecrets())
	}

	return resp, nil
}

// RequestJSON performs an HTTP request and unmarshals the JSON response body into any.
func (c *SyfoClient) RequestJSON(ctx context.Context, endpoint string, opts RequestOptions) (any, error) {
	resp, err := c.RequestRaw(ctx, endpoint, opts)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return string(data), nil
	}
	return out, nil
}

// RequestMap performs an HTTP request and returns a JSON object map (or nil).
func (c *SyfoClient) RequestMap(ctx context.Context, endpoint string, opts RequestOptions) (map[string]any, error) {
	val, err := c.RequestJSON(ctx, endpoint, opts)
	if err != nil {
		return nil, err
	}
	if val == nil {
		return nil, nil
	}
	if m, ok := val.(map[string]any); ok {
		return m, nil
	}
	return map[string]any{"value": val}, nil
}

// ApplyCookies applies Set-Cookie headers to memory and persists rotation when enabled.
func (c *SyfoClient) ApplyCookies(cookies []string) error {
	if len(cookies) == 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.PersistCookies && c.Session.Version != nil && *c.Session.Version != "" {
		updated, err := session.RotateSessionCookies(c.SessionPath, *c.Session.Version, cookies)
		if err != nil {
			return err
		}
		if updated != nil {
			c.Session.Cookies = updated.Cookies
			c.Session.UpdatedAt = updated.UpdatedAt
		} else {
			c.Session.Cookies = map[string]string{}
		}
	} else {
		session.ApplySetCookieHeaders(c.Session.Cookies, cookies)
	}
	return nil
}

// --- Auth (Better Auth) ---

func (c *SyfoClient) GetSession(ctx context.Context) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/auth/get-session", RequestOptions{})
}

func (c *SyfoClient) SignInEmail(ctx context.Context, email, password string) (map[string]any, error) {
	b, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		return nil, err
	}
	return c.RequestMap(ctx, "/api/auth/sign-in/email", RequestOptions{
		Method:  http.MethodPost,
		Body:    b,
		Secrets: []string{password},
	})
}

func (c *SyfoClient) SignOut(ctx context.Context) (any, error) {
	return c.RequestJSON(ctx, "/api/auth/sign-out", RequestOptions{
		Method: http.MethodPost,
		Body:   []byte("{}"),
	})
}

// --- Servers / Workspaces ---

func (c *SyfoClient) ListServers(ctx context.Context) (any, error) {
	return c.RequestJSON(ctx, "/api/v1/servers", RequestOptions{})
}

func (c *SyfoClient) GetServer(ctx context.Context, slug string) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug), RequestOptions{})
}

func (c *SyfoClient) GetInboxSummary(ctx context.Context, slug string) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/inbox?projection=summary&reason=sidebar", RequestOptions{})
}

// --- Channels, Threads, DMs, Members ---

type ListChannelsOptions struct {
	IncludeThreads bool
	ArchivedOnly   bool
}

func (c *SyfoClient) ListChannels(ctx context.Context, slug string, opts ListChannelsOptions) (map[string]any, error) {
	params := url.Values{}
	params.Set("includeThreads", strconv.FormatBool(opts.IncludeThreads))
	if opts.ArchivedOnly {
		params.Set("archived", "only")
	}
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/channels?"+params.Encode(), RequestOptions{})
}

func (c *SyfoClient) GetChannel(ctx context.Context, slug, channelID string) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/channels/"+url.PathEscape(channelID), RequestOptions{})
}

func (c *SyfoClient) ListChannelMembers(ctx context.Context, slug, channelID string) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/channels/"+url.PathEscape(channelID)+"/members", RequestOptions{})
}

type ListChannelThreadsOptions struct {
	Limit  *int
	Cursor string
}

func (c *SyfoClient) ListChannelThreads(ctx context.Context, slug, channelID string, opts ListChannelThreadsOptions) (map[string]any, error) {
	params := url.Values{}
	if opts.Limit != nil {
		params.Set("limit", strconv.Itoa(*opts.Limit))
	}
	if opts.Cursor != "" {
		params.Set("cursor", opts.Cursor)
	}
	qs := params.Encode()
	endpoint := "/api/v1/servers/" + url.PathEscape(slug) + "/channels/" + url.PathEscape(channelID) + "/threads"
	if qs != "" {
		endpoint += "?" + qs
	}
	return c.RequestMap(ctx, endpoint, RequestOptions{})
}

func (c *SyfoClient) ListMembers(ctx context.Context, slug string) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/members", RequestOptions{})
}

func (c *SyfoClient) ListAgents(ctx context.Context, slug string) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/agents", RequestOptions{})
}

func (c *SyfoClient) OpenDM(ctx context.Context, slug string, target map[string]any) (map[string]any, error) {
	b, err := json.Marshal(target)
	if err != nil {
		return nil, err
	}
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/dms", RequestOptions{
		Method: http.MethodPost,
		Body:   b,
	})
}

// --- Messages & Threads ---

type ListMessagesOptions struct {
	Limit         *int
	BeforeSeq     *int64
	AfterSeq      *int64
	ThreadReplies bool
}

func (c *SyfoClient) ListMessages(ctx context.Context, slug, channelID string, opts ListMessagesOptions) (map[string]any, error) {
	params := url.Values{}
	if opts.Limit != nil {
		params.Set("limit", strconv.Itoa(*opts.Limit))
	}
	if opts.BeforeSeq != nil {
		params.Set("beforeSeq", strconv.FormatInt(*opts.BeforeSeq, 10))
	}
	if opts.AfterSeq != nil {
		params.Set("afterSeq", strconv.FormatInt(*opts.AfterSeq, 10))
	}
	if opts.ThreadReplies {
		params.Set("threadReplies", "1")
	}
	qs := params.Encode()
	endpoint := "/api/v1/servers/" + url.PathEscape(slug) + "/channels/" + url.PathEscape(channelID) + "/messages"
	if qs != "" {
		endpoint += "?" + qs
	}
	return c.RequestMap(ctx, endpoint, RequestOptions{})
}

type GetThreadOptions struct {
	Limit     *int
	BeforeSeq *int64
	AfterSeq  *int64
}

func (c *SyfoClient) GetThread(ctx context.Context, slug, messageID string, opts GetThreadOptions) (map[string]any, error) {
	params := url.Values{}
	if opts.Limit != nil {
		params.Set("limit", strconv.Itoa(*opts.Limit))
	}
	if opts.BeforeSeq != nil {
		params.Set("beforeSeq", strconv.FormatInt(*opts.BeforeSeq, 10))
	}
	if opts.AfterSeq != nil {
		params.Set("afterSeq", strconv.FormatInt(*opts.AfterSeq, 10))
	}
	qs := params.Encode()
	endpoint := "/api/v1/servers/" + url.PathEscape(slug) + "/messages/" + url.PathEscape(messageID) + "/thread"
	if qs != "" {
		endpoint += "?" + qs
	}
	return c.RequestMap(ctx, endpoint, RequestOptions{})
}

func (c *SyfoClient) CreateThread(ctx context.Context, slug, messageID string) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/messages/"+url.PathEscape(messageID)+"/thread", RequestOptions{
		Method: http.MethodPost,
	})
}

type SendMessageOptions struct {
	Content          string
	Mentions         any
	ReplyToMessageID string
	AttachmentIDs    []string
	ClientSendKey    string
	OnSessionError   func(error)
}

func (c *SyfoClient) SendMessage(ctx context.Context, slug, channelID string, opts SendMessageOptions) (map[string]any, error) {
	sendKey := opts.ClientSendKey
	if sendKey == "" {
		sendKey = session.NewUUID()
	}
	payload := map[string]any{
		"content":       opts.Content,
		"clientSendKey": sendKey,
	}
	if opts.Mentions != nil {
		// Only include non-empty slice
		if b, err := json.Marshal(opts.Mentions); err == nil && string(b) != "[]" && string(b) != "null" {
			payload["mentions"] = opts.Mentions
		}
	}
	if opts.ReplyToMessageID != "" {
		payload["replyToMessageId"] = opts.ReplyToMessageID
	}
	if len(opts.AttachmentIDs) > 0 {
		payload["attachmentIds"] = opts.AttachmentIDs
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/channels/"+url.PathEscape(channelID)+"/messages", RequestOptions{
		Method:         http.MethodPost,
		Body:           b,
		OnSessionError: opts.OnSessionError,
	})
}

type EditMessageOptions struct {
	Content       string
	Mentions      any
	AttachmentIDs []string
}

func (c *SyfoClient) EditMessage(ctx context.Context, slug, messageID string, opts EditMessageOptions) (map[string]any, error) {
	payload := map[string]any{"content": opts.Content}
	if opts.Mentions != nil {
		payload["mentions"] = opts.Mentions
	}
	if opts.AttachmentIDs != nil {
		payload["attachmentIds"] = opts.AttachmentIDs
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/messages/"+url.PathEscape(messageID), RequestOptions{
		Method: http.MethodPatch,
		Body:   b,
	})
}

func (c *SyfoClient) RecallMessage(ctx context.Context, slug, messageID string) (map[string]any, error) {
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/messages/"+url.PathEscape(messageID)+"/recall", RequestOptions{
		Method: http.MethodPost,
		Body:   []byte("{}"),
	})
}

func (c *SyfoClient) MarkRead(ctx context.Context, slug, channelID string, lastReadSeq int64) (map[string]any, error) {
	b, err := json.Marshal(map[string]int64{"lastReadSeq": lastReadSeq})
	if err != nil {
		return nil, err
	}
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/channels/"+url.PathEscape(channelID)+"/read", RequestOptions{
		Method: http.MethodPost,
		Body:   b,
	})
}

type SearchMessagesOptions struct {
	Q            string
	Type         string
	ChannelID    string
	Limit        *int
	Offset       *int64
	TopLevelOnly bool
}

func (c *SyfoClient) SearchMessages(ctx context.Context, slug string, opts SearchMessagesOptions) (map[string]any, error) {
	params := url.Values{}
	params.Set("q", opts.Q)
	t := opts.Type
	if t == "" {
		t = "all"
	}
	params.Set("type", t)
	if opts.ChannelID != "" {
		params.Set("channelId", opts.ChannelID)
	}
	if opts.TopLevelOnly {
		params.Set("topLevelOnly", "1")
	}
	if opts.Limit != nil {
		params.Set("limit", strconv.Itoa(*opts.Limit))
	}
	if opts.Offset != nil {
		params.Set("offset", strconv.FormatInt(*opts.Offset, 10))
	}
	return c.RequestMap(ctx, "/api/v1/servers/"+url.PathEscape(slug)+"/search?"+params.Encode(), RequestOptions{})
}

func (c *SyfoClient) DownloadAttachment(ctx context.Context, attachmentID string) (*http.Response, error) {
	return c.RequestRaw(ctx, "/api/v1/internal/attachments/download/"+url.PathEscape(attachmentID), RequestOptions{
		RawResponse: true,
	})
}

func (c *SyfoClient) GetWSTicket(ctx context.Context, serverID string) (map[string]any, error) {
	b, err := json.Marshal(map[string]string{"serverId": serverID})
	if err != nil {
		return nil, err
	}
	return c.RequestMap(ctx, "/api/v1/realtime/ws-ticket", RequestOptions{
		Method: http.MethodPost,
		Body:   b,
	})
}
