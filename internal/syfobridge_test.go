package internal_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/mentions"
	"github.com/mitian233/syfo-bridge-go/internal/realtime"
	"github.com/mitian233/syfo-bridge-go/internal/service"
	"github.com/mitian233/syfo-bridge-go/internal/session"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
	"github.com/mitian233/syfo-bridge-go/internal/ws"
)

const parentUUID = "2d3ff524-0eee-4491-bd19-acaf37ab1aa7"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

func jsonResp(status int, body any, headers map[string][]string) *http.Response {
	b, _ := json.Marshal(body)
	h := make(http.Header)
	h.Set("Content-Type", "application/json")
	for k, vals := range headers {
		for _, v := range vals {
			h.Add(k, v)
		}
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(bytes.NewReader(b)),
	}
}

func textResp(status int, body string, headers map[string][]string) *http.Response {
	h := make(http.Header)
	for k, vals := range headers {
		for _, v := range vals {
			h.Add(k, v)
		}
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func boolPtr(b bool) *bool    { return &b }
func strPtr(s string) *string { return &s }

func TestParseCookieInputAndRotation(t *testing.T) {
	got := session.ParseCookieInput("rawtoken123")
	want := map[string]string{"__Secure-better-auth.session_token": "rawtoken123"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bare token: got %v, want %v", got, want)
	}

	got = session.ParseCookieInput("Cookie: __Secure-better-auth.session_token=abc.def; Path=/; HttpOnly; foo=bar")
	want = map[string]string{"__Secure-better-auth.session_token": "abc.def", "foo": "bar"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cookie header: got %v, want %v", got, want)
	}

	cookies := map[string]string{"a": "1", "b": "2"}
	changed := session.ApplySetCookieHeaders(cookies, []string{
		"a=new; Path=/; HttpOnly",
		"b=; Max-Age=0; Path=/",
		"c=3; Secure",
	})
	if !changed {
		t.Fatalf("expected changed=true")
	}
	want = map[string]string{"a": "new", "c": "3"}
	if !reflect.DeepEqual(cookies, want) {
		t.Fatalf("applySetCookieHeaders: got %v, want %v", cookies, want)
	}

	got = session.ParseCookieInput(strings.Join([]string{
		"Set-Cookie: expired=old; EXPIRES=Wed, 21 Oct 2015 07:28:00 GMT",
		"set-cookie: live=a=b; MAX-AGE = 20; Expires=Wed, 21 Oct 2015 07:28:00 GMT",
		"Cookie: second=value; third=another",
	}, "\n"))
	want = map[string]string{"live": "a=b", "second": "value", "third": "another"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expiration import: got %v, want %v", got, want)
	}

	cookies2 := map[string]string{"live": "old", "second": "old", "expires": "old"}
	session.ApplySetCookieHeaders(cookies2, []string{
		"live=updated; Domain=max-age=0.example",
		"second=x; Max-Age = -1",
		"expires=x; eXpIrEs=Wed, 21 Oct 2015 07:28:00 GMT",
	})
	want = map[string]string{"live": "updated"}
	if !reflect.DeepEqual(cookies2, want) {
		t.Fatalf("expiration rotation: got %v, want %v", cookies2, want)
	}
}

func TestSessionSaveLoadPermissionsAndSecurity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "priv")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(dir, "session.json")
	if _, err := session.SaveSession(&session.Session{
		Cookies:       map[string]string{"tok": "xyz"},
		DefaultServer: strPtr("test-workspace"),
	}, sessionPath); err != nil {
		t.Fatal(err)
	}
	loaded, err := session.LoadSession(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Cookies["tok"] != "xyz" || loaded.DefaultServer == nil || *loaded.DefaultServer != "test-workspace" {
		t.Fatalf("unexpected loaded session: %+v", loaded)
	}
	info, err := os.Stat(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600, got %o", info.Mode().Perm())
	}

	// Refuse symlink
	symDir := filepath.Join(t.TempDir(), "sym")
	_ = os.MkdirAll(symDir, 0o700)
	existing := filepath.Join(symDir, "existing")
	_ = os.WriteFile(existing, []byte("existing"), 0o600)
	link := filepath.Join(symDir, "session.json")
	_ = os.Symlink(existing, link)
	if _, err := session.SaveSession(&session.Session{Cookies: map[string]string{"s": "1"}}, link); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("expected symlink error, got %v", err)
	}
	if b, _ := os.ReadFile(existing); string(b) != "existing" {
		t.Fatalf("symlink target modified")
	}

	// Refuse 0755 directory
	sharedDir := filepath.Join(t.TempDir(), "shared")
	_ = os.MkdirAll(sharedDir, 0o755)
	_ = os.Chmod(sharedDir, 0o755)
	sharedSession := filepath.Join(sharedDir, "session.json")
	if _, err := session.SaveSession(&session.Session{Cookies: map[string]string{"s": "1"}}, sharedSession); err == nil || !strings.Contains(err.Error(), "0700") {
		t.Fatalf("expected 0700 error, got %v", err)
	}
}

func TestGetDefaultServer(t *testing.T) {
	c, err := client.New(client.Options{
		Session:        &session.Session{Cookies: map[string]string{}},
		PersistCookies: boolPtr(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetDefaultServer(""); err == nil || !strings.Contains(err.Error(), "No Syfo workspace configured") {
		t.Fatalf("expected missing workspace error, got %v", err)
	}
	if got, err := c.GetDefaultServer("acme"); err != nil || got != "acme" {
		t.Fatalf("expected acme, got %q err=%v", got, err)
	}
}

func TestResolveMentions(t *testing.T) {
	agents := []map[string]any{
		{"id": "ag-1", "name": "zhang", "displayName": "张三"},
		{"id": "ag-2", "name": "helper", "displayName": "Helper (Bot)"},
	}
	members := []map[string]any{
		{"userId": "u-1", "name": "Alex.Chen", "handle": "alex"},
		{"userId": "u-2", "name": "Alex", "handle": "al"},
	}
	res := mentions.ResolveMentions(
		"@张三 请看 @Alex.Chen 和 @Helper (Bot) 的反馈，邮箱 foo@example.com 不变，@未知同学 报错",
		mentions.ResolveOptions{Agents: agents, Members: members},
	)
	wantContent := "[@张三](syfo:agent/ag-1) 请看 [@Alex.Chen](syfo:user/u-1) 和 [@Helper \\(Bot\\)](syfo:agent/ag-2) 的反馈，邮箱 foo@example.com 不变，@未知同学 报错"
	if res.Content != wantContent {
		t.Fatalf("content mismatch:\ngot:  %s\nwant: %s", res.Content, wantContent)
	}
	if len(res.Mentions) != 3 || res.Mentions[0].ID != "ag-1" || res.Mentions[1].ID != "u-1" || res.Mentions[2].ID != "ag-2" {
		t.Fatalf("unexpected mentions: %+v", res.Mentions)
	}
	if !reflect.DeepEqual(res.Unresolved, []string{"未知同学"}) {
		t.Fatalf("unexpected unresolved: %+v", res.Unresolved)
	}

	// Code fences, inline code, escapes, explicitNames
	dirAgents := []map[string]any{{"id": "agent", "name": "name", "displayName": "Name"}}
	dirMembers := []map[string]any{{"userId": "human", "name": "NAME"}}
	protected := strings.Join([]string{
		`\@Name`,
		"`@Missing`",
		"  ~~~md\n@Missing\n  ~~~~",
		"```md\n@Missing\n```",
	}, "\n")
	source := protected + "\n@name. @NotKnown? @Name.user [@stale label](syfo:agent/agent)"
	res2 := mentions.ResolveMentions(source, mentions.ResolveOptions{
		Agents:        dirAgents,
		Members:       dirMembers,
		ExplicitNames: []string{"  @NAME  "},
	})
	want2 := "[@NAME](syfo:user/human) " + protected + "\n[@Name](syfo:agent/agent). @NotKnown? @Name.user [@stale label](syfo:agent/agent)"
	if res2.Content != want2 {
		t.Fatalf("protected content mismatch:\ngot:  %s\nwant: %s", res2.Content, want2)
	}
	if !reflect.DeepEqual(res2.Unresolved, []string{"NotKnown", "Name.user"}) {
		t.Fatalf("unexpected unresolved: %+v", res2.Unresolved)
	}

	// Ambiguous aliases stay plain unless scoped to channel members
	ambDir := mentions.ResolveOptions{
		Agents:  []map[string]any{{"id": "shared", "name": "Alex"}},
		Members: []map[string]any{{"userId": "shared", "name": "Alex"}},
	}
	amb := mentions.ResolveMentions("Hi @Alex!", ambDir)
	if amb.Content != "Hi @Alex!" || !reflect.DeepEqual(amb.Ambiguous, []string{"Alex"}) {
		t.Fatalf("expected ambiguous, got %+v", amb)
	}
	ambDir.MemberKeys = map[string]bool{"user:shared": true}
	scoped := mentions.ResolveMentions("Hi @Alex!", ambDir)
	if scoped.Content != "Hi [@Alex](syfo:user/shared)!" {
		t.Fatalf("expected scoped resolution, got %s", scoped.Content)
	}
}

func TestClientCookieRotationConcurrencyAndRedirects(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s")
	_ = os.MkdirAll(dir, 0o700)
	sessionPath := filepath.Join(dir, "session.json")
	if _, err := session.SaveSession(&session.Session{
		Cookies: map[string]string{"session": "initial"},
	}, sessionPath); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(sessionPath, 0o644)

	ch1 := make(chan *http.Response, 1)
	ch2 := make(chan *http.Response, 1)
	var mu sync.Mutex
	callIdx := 0
	channels := []chan *http.Response{ch1, ch2}

	startCall := func() <-chan error {
		done := make(chan error, 1)
		c, err := client.New(client.Options{
			SessionPath: sessionPath,
			HTTPClient: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				mu.Lock()
				ch := channels[callIdx]
				callIdx++
				mu.Unlock()
				return <-ch, nil
			}),
		})
		if err != nil {
			done <- err
			return done
		}
		go func() {
			_, err := c.ListServers(context.Background())
			done <- err
		}()
		return done
	}

	d1 := startCall()
	d2 := startCall()
	time.Sleep(20 * time.Millisecond)
	ch2 <- jsonResp(200, map[string]any{}, map[string][]string{"Set-Cookie": {"b=two"}})
	if err := <-d2; err != nil {
		t.Fatal(err)
	}
	ch1 <- jsonResp(200, map[string]any{}, map[string][]string{"Set-Cookie": {"a=one"}})
	if err := <-d1; err != nil {
		t.Fatal(err)
	}

	loaded, err := session.LoadSession(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"session": "initial", "a": "one", "b": "two"}
	if !reflect.DeepEqual(loaded.Cookies, want) {
		t.Fatalf("concurrent rotation: got %v, want %v", loaded.Cookies, want)
	}
	if info, _ := os.Stat(sessionPath); info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 after rotation, got %o", info.Mode().Perm())
	}

	// Redirects rotate cookies on same origin and omit them cross-origin
	var seenCookies []string
	c, _ := client.New(client.Options{
		BaseURL:        "https://syfo.example.test",
		Session:        &session.Session{Cookies: map[string]string{"session": "original"}},
		PersistCookies: boolPtr(false),
		HTTPClient: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			seenCookies = append(seenCookies, req.Header.Get("Cookie"))
			switch len(seenCookies) {
			case 1:
				return textResp(302, "", map[string][]string{
					"Location":   {"/same-origin"},
					"Set-Cookie": {"session=rotated"},
				}), nil
			case 2:
				return textResp(302, "", map[string][]string{
					"Location": {"https://storage.example.test/file"},
				}), nil
			default:
				return textResp(200, "file", map[string][]string{
					"Set-Cookie": {"session=ignored"},
				}), nil
			}
		}),
	})
	resp, err := c.DownloadAttachment(context.Background(), "attachment")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "file" {
		t.Fatalf("expected file, got %q", string(body))
	}
	if !reflect.DeepEqual(seenCookies, []string{"session=original", "session=rotated", ""}) {
		t.Fatalf("unexpected redirect cookies: %v", seenCookies)
	}
	if c.Session.Cookies["session"] != "rotated" {
		t.Fatalf("expected rotated cookie, got %v", c.Session.Cookies)
	}
}

func TestAPIErrorScrubbing(t *testing.T) {
	c, _ := client.New(client.Options{
		PersistCookies: boolPtr(false),
		Session:        &session.Session{Cookies: map[string]string{"session": "test-cookie-value"}},
		HTTPClient: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return jsonResp(403, map[string]any{
				"code":     "DENIED",
				"error":    "Forbidden",
				"message":  "Denied test-cookie-value https://storage.example.test/file?signature=test-signed-url " + strings.Repeat("long ", 100),
				"response": map[string]any{"token": "test-hidden-field"},
			}, nil), nil
		}),
	})
	_, err := c.ListServers(context.Background())
	if err == nil {
		t.Fatalf("expected error")
	}
	var apiErr *client.SyfoAPIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected SyfoAPIError, got %T", err)
	}
	if apiErr.Status != 403 || apiErr.Code != "DENIED" || apiErr.ErrText != "Forbidden" {
		t.Fatalf("unexpected apiErr: %+v", apiErr)
	}
	if len([]rune(apiErr.Message)) > 330 {
		t.Fatalf("message too long: %d", len(apiErr.Message))
	}
	if strings.Contains(apiErr.Message, "test-cookie-value") ||
		strings.Contains(apiErr.Message, "test-signed-url") ||
		strings.Contains(apiErr.Message, "test-hidden-field") {
		t.Fatalf("secret leaked in error message: %s", apiErr.Message)
	}
}

func TestAttachmentSecurityAndFilenames(t *testing.T) {
	dir := t.TempDir()
	makeClient := func(disp string) service.API {
		c, _ := client.New(client.Options{
			PersistCookies: boolPtr(false),
			Session:        &session.Session{Cookies: map[string]string{}},
			HTTPClient: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				h := map[string][]string{}
				if disp != "" {
					h["Content-Disposition"] = []string{disp}
				}
				return textResp(200, "attachment", h), nil
			}),
		})
		return service.ClientAdapter{SyfoClient: c}
	}

	api := makeClient("attachment; filename=legacy.txt; filename*=UTF-8'en'caf%C3%A9%3Bnotes.txt")
	res, err := service.SaveAttachmentToFile(context.Background(), api, service.SaveAttachmentOptions{
		AttachmentID: "file-id",
		OutPath:      dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(dir, "café;notes.txt")
	if res["path"] != wantPath {
		t.Fatalf("got path %v, want %s", res["path"], wantPath)
	}
	_ = os.WriteFile(wantPath, []byte("existing"), 0o600)
	if _, err := service.SaveAttachmentToFile(context.Background(), api, service.SaveAttachmentOptions{
		AttachmentID: "file-id",
		OutPath:      dir,
	}); err == nil {
		t.Fatalf("expected EEXIST error without overwrite")
	}
	if b, _ := os.ReadFile(wantPath); string(b) != "existing" {
		t.Fatalf("existing file overwritten without flag")
	}
	if _, err := service.SaveAttachmentToFile(context.Background(), api, service.SaveAttachmentOptions{
		AttachmentID: "file-id",
		OutPath:      dir,
		Overwrite:    true,
	}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(wantPath); string(b) != "attachment" {
		t.Fatalf("expected overwritten content, got %q", string(b))
	}

	// Unsafe filenames and symlinks
	for _, bad := range []string{"..", "../file.txt", "/file.txt", `folder\file.txt`, ""} {
		badAPI := makeClient("attachment; filename*=UTF-8''" + bad)
		if _, err := service.SaveAttachmentToFile(context.Background(), badAPI, service.SaveAttachmentOptions{
			AttachmentID: "file",
			OutPath:      dir,
		}); err == nil {
			t.Fatalf("expected unsafe filename error for %q", bad)
		}
	}
	plainAPI := makeClient("")
	protectedPath := filepath.Join(dir, "original")
	linkPath := filepath.Join(dir, "link")
	_ = os.WriteFile(protectedPath, []byte("original"), 0o600)
	_ = os.Symlink(protectedPath, linkPath)
	if _, err := service.SaveAttachmentToFile(context.Background(), plainAPI, service.SaveAttachmentOptions{
		AttachmentID: "file",
		OutPath:      linkPath,
		Overwrite:    true,
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symbolic link") {
		t.Fatalf("expected symlink error, got %v", err)
	}
}

func TestResolveTargetAndSendFlow(t *testing.T) {
	c, _ := client.New(client.Options{
		PersistCookies: boolPtr(false),
		Session:        &session.Session{Cookies: map[string]string{}, DefaultServer: strPtr("test")},
		HTTPClient: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			p := req.URL.Path
			switch {
			case strings.HasSuffix(p, "/channels"):
				return jsonResp(200, map[string]any{
					"channels": []any{
						map[string]any{"id": "f070591a-d83b-408e-bb69-c2c3c05522d7", "name": "team-updates", "type": "public"},
						map[string]any{"id": "dm-ch-1", "type": "dm"},
					},
				}, nil), nil
			case strings.HasSuffix(p, "/thread"):
				return jsonResp(200, map[string]any{
					"channel":       map[string]any{"id": "thread-ch-1", "parentMessageId": parentUUID},
					"parentMessage": map[string]any{"id": parentUUID, "channelId": "f070591a-d83b-408e-bb69-c2c3c05522d7"},
					"messages":      []any{},
				}, nil), nil
			case strings.HasSuffix(p, "/agents"):
				return jsonResp(200, map[string]any{"agents": []any{map[string]any{"id": "ag-1", "name": "张三", "displayName": "张三"}}}, nil), nil
			case strings.HasSuffix(p, "/channels/dm-ch-1/members"):
				return jsonResp(200, map[string]any{"members": []any{map[string]any{"agentId": "ag-1"}}}, nil), nil
			case strings.HasSuffix(p, "/members"):
				return jsonResp(200, map[string]any{"members": []any{}}, nil), nil
			default:
				return textResp(404, "not found", nil), nil
			}
		}),
	})
	api := service.ClientAdapter{SyfoClient: c}

	ch, err := targets.ResolveTarget(context.Background(), api, "test", "#team-updates", targets.ResolveOptions{})
	if err != nil || ch.Kind != "channel" || *ch.ChannelID != "f070591a-d83b-408e-bb69-c2c3c05522d7" {
		t.Fatalf("channel resolve failed: %+v err=%v", ch, err)
	}
	th, err := targets.ResolveTarget(context.Background(), api, "test", "#team-updates:"+parentUUID, targets.ResolveOptions{})
	if err != nil || th.Kind != "thread" || *th.ChannelID != "thread-ch-1" {
		t.Fatalf("thread resolve failed: %+v err=%v", th, err)
	}
	dm, err := targets.ResolveTarget(context.Background(), api, "test", "dm:@张三", targets.ResolveOptions{})
	if err != nil || dm.Kind != "dm" || *dm.ChannelID != "dm-ch-1" {
		t.Fatalf("dm resolve failed: %+v err=%v", dm, err)
	}
}

func TestMatchesWatchTarget(t *testing.T) {
	chID := "ch-1"
	chTarget := &targets.ResolvedTarget{Kind: "channel", ChannelID: &chID}
	if !realtime.MatchesWatchTarget(map[string]any{"type": "message.created", "payload": map[string]any{"message": map[string]any{"channelId": "ch-1"}}}, chTarget) {
		t.Fatalf("expected channel match")
	}
	if !realtime.MatchesWatchTarget(map[string]any{"type": "thread.updated", "payload": map[string]any{"parentChannelId": "ch-1", "threadChannelId": "th-1"}}, chTarget) {
		t.Fatalf("expected parentChannelId match")
	}
	if realtime.MatchesWatchTarget(map[string]any{"type": "message.created", "payload": map[string]any{"message": map[string]any{"channelId": "ch-other"}}}, chTarget) {
		t.Fatalf("expected non-match")
	}

	thID := "th-1"
	pID := "msg-1"
	thTarget := &targets.ResolvedTarget{Kind: "thread", ChannelID: &thID, ParentMessageID: &pID}
	if !realtime.MatchesWatchTarget(map[string]any{"type": "message.created", "payload": map[string]any{"message": map[string]any{"channelId": "th-1"}}}, thTarget) {
		t.Fatalf("expected thread match")
	}
	if !realtime.MatchesWatchTarget(map[string]any{"type": "thread.updated", "payload": map[string]any{"parentMessageId": "msg-1", "threadChannelId": "th-1"}}, thTarget) {
		t.Fatalf("expected thread parentMessageId match")
	}
	if realtime.MatchesWatchTarget(map[string]any{"type": "message.created", "payload": map[string]any{"message": map[string]any{"channelId": "ch-1"}}}, thTarget) {
		t.Fatalf("expected thread non-match")
	}
}

func TestRealWebSocketClientHandshakeAndFrames(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	serverDone := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer conn.Close()
		br := bufio.NewReader(conn)
		req, err := http.ReadRequest(br)
		if err != nil {
			serverDone <- err
			return
		}
		key := req.Header.Get("Sec-WebSocket-Key")
		sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)

		// Send unmasked text frame: {"type":"ping"}
		writeServerFrame := func(opcode byte, payload []byte) {
			hdr := []byte{0x80 | opcode}
			if len(payload) <= 125 {
				hdr = append(hdr, byte(len(payload)))
			} else {
				hdr = append(hdr, 126, byte(len(payload)>>8), byte(len(payload)))
			}
			_, _ = conn.Write(hdr)
			_, _ = conn.Write(payload)
		}
		writeServerFrame(0x1, []byte(`{"type":"hello","msg":"world"}`))

		// Read masked client response frame
		var hdr [2]byte
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			serverDone <- err
			return
		}
		n := int(hdr[1] & 0x7f)
		var mask [4]byte
		_, _ = io.ReadFull(br, mask[:])
		payload := make([]byte, n)
		_, _ = io.ReadFull(br, payload)
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
		if string(payload) != `{"type":"pong"}` {
			serverDone <- fmt.Errorf("unexpected client frame: %q", string(payload))
			return
		}
		var closePayload [2]byte
		binary.BigEndian.PutUint16(closePayload[:], 1000)
		writeServerFrame(0x8, closePayload[:])
		serverDone <- nil
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := ws.Dial(ctx, "ws://"+ln.Addr().String()+"/browser/connect?ticket=abc")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(1000, "done")

	msg, err := c.ReadText()
	if err != nil || msg != `{"type":"hello","msg":"world"}` {
		t.Fatalf("unexpected ReadText: msg=%q err=%v", msg, err)
	}
	if err := c.WriteText(`{"type":"pong"}`); err != nil {
		t.Fatal(err)
	}
	if err := <-serverDone; err != nil {
		t.Fatal(err)
	}
}

func TestWaitForReplyPaginationAndTimeout(t *testing.T) {
	for _, ascending := range []bool{true, false} {
		msgs := make([]map[string]any, 25)
		for i := 0; i < 25; i++ {
			seq := int64(11 + i)
			sender := "Other"
			if (ascending && seq == 35) || (!ascending && seq == 11) {
				sender = "Wanted"
			}
			msgs[i] = map[string]any{"id": fmt.Sprintf("message-%d", seq), "seq": float64(seq), "senderName": sender}
		}
		if !ascending {
			for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
				msgs[i], msgs[j] = msgs[j], msgs[i]
			}
		}
		reads := 0
		c, _ := client.New(client.Options{
			PersistCookies: boolPtr(false),
			Session:        &session.Session{Cookies: map[string]string{}},
			HTTPClient: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				reads++
				q := req.URL.Query()
				var after int64
				var before int64 = 1<<62 - 1
				if s := q.Get("afterSeq"); s != "" {
					fmt.Sscanf(s, "%d", &after)
				}
				if s := q.Get("beforeSeq"); s != "" {
					fmt.Sscanf(s, "%d", &before)
				}
				filtered := make([]any, 0)
				for _, m := range msgs {
					seq := int64(m["seq"].(float64))
					if seq > after && seq < before {
						filtered = append(filtered, m)
						if len(filtered) == 20 {
							break
						}
					}
				}
				return jsonResp(200, map[string]any{"messages": filtered}, nil), nil
			}),
		})
		res, err := realtime.WaitForReply(context.Background(), realtime.ClientAdapter{SyfoClient: c}, realtime.WaitForReplyOptions{
			ServerSlug:   "test",
			ChannelID:    "ch",
			AfterSeq:     10,
			SenderFilter: "wanted",
			Timeout:      time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		wantSeq := float64(11)
		if ascending {
			wantSeq = 35
		}
		if len(res.Messages) == 0 || res.Messages[0]["seq"] != wantSeq || reads < 2 {
			t.Fatalf("ascending=%v: unexpected res=%+v reads=%d", ascending, res, reads)
		}
	}
}

func TestCLIBinaryAndMCPBinaryEndToEnd(t *testing.T) {
	binDir := t.TempDir()
	cliBin := filepath.Join(binDir, "syfo-bridge")
	mcpBin := filepath.Join(binDir, "syfo-bridge-mcp")

	build := func(pkg, out string) {
		cmd := exec.Command("go", "build", "-o", out, pkg)
		cmd.Dir = ".."
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s failed: %v\n%s", pkg, err, string(b))
		}
	}
	build("./cmd/syfo-bridge", cliBin)
	build("./cmd/syfo-bridge-mcp", mcpBin)

	pollingCh := make(chan struct{}, 1)
	disconnectedCh := make(chan struct{}, 1)
	removedTask := make(chan struct{}, 1)
	file := filepath.Join(t.TempDir(), "报告.txt")
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/servers/test/attachments/upload-url" || r.URL.Path == "/api/v1/servers/test/channels/ch/attachments":
			var body map[string]any
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body["fileName"] != "报告.txt" || body["sizeBytes"] != float64(5) {
				t.Errorf("bad upload metadata: %v", body)
			}
			if strings.HasSuffix(r.URL.Path, "/upload-url") {
				if body["mimeType"] != "text/plain" {
					t.Errorf("bad MIME: %v", body)
				}
				fmt.Fprint(w, `{"uploadUrl":"/put?signature=private","storageKey":"key","mimeType":"application/octet-stream"}`)
			} else {
				if body["storageKey"] != "key" || body["mimeType"] != "application/octet-stream" {
					t.Errorf("bad registration: %v", body)
				}
				fmt.Fprintf(w, `{"attachment":{"id":%q}}`, parentUUID)
			}
		case r.URL.Path == "/api/v1/servers/other/messages/"+parentUUID+"/recall":
			var body map[string]any
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body == nil || len(body) != 0 {
				t.Errorf("unexpected recall request: %s %v", r.Method, body)
			}
			fmt.Fprint(w, `{"recalled":true}`)
		case r.URL.Path == "/put":
			data, err := io.ReadAll(r.Body)
			if err != nil || r.Method != "PUT" || string(data) != "hello" || r.ContentLength != 5 || r.Header.Get("Content-Type") != "application/octet-stream" || r.URL.Query().Get("signature") != "private" {
				t.Error("bad upload")
			}
			w.WriteHeader(204)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/messages"):
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body["attachmentIds"], []any{parentUUID}) {
				t.Errorf("bad message: %v", body)
			}
			fmt.Fprint(w, `{"message":{"id":"sent-file","seq":7}}`)
		case r.URL.Path == "/api/v1/servers/test/tasks":
			if r.Method == http.MethodPost {
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil || body["title"] != "Prepare report" || body["channelId"] != "ch" {
					t.Errorf("unexpected task creation body: %v", body)
				}
				if ids, ok := body["attachmentIds"]; ok && reflect.DeepEqual(ids, []any{parentUUID}) {
					fmt.Fprintf(w, `{"task":{"id":%q,"title":"With file"}}`, parentUUID)
					return
				}
				fmt.Fprintf(w, `{"task":{"id":%q}}`, parentUUID)
				return
			}
			q := r.URL.Query()
			if r.Method != http.MethodGet || q.Get("format") != "columnar" || q.Get("channelId") != "ch" || q.Get("scope") != "mine" || !reflect.DeepEqual(q["status"], []string{"todo", "in_progress"}) {
				t.Errorf("unexpected task list request: %s %s", r.Method, r.URL)
			}
			fmt.Fprintf(w, `{"tasks":{"columns":["id","status","assigneeId"],"rows":[[%q,"todo",null]]},"nextCursor":"more","format":"columnar"}`, parentUUID)
		case r.URL.Path == "/api/v1/servers/test/messages/"+parentUUID+"/task":
			var body map[string]any
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body == nil || len(body) != 0 {
				t.Errorf("unexpected task conversion request: %s %v", r.Method, body)
			}
			fmt.Fprintf(w, `{"task":{"id":%q}}`, parentUUID)
		case r.URL.Path == "/api/v1/servers/test/tasks/"+parentUUID:
			if r.Method == http.MethodDelete {
				removedTask <- struct{}{}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method == http.MethodPatch {
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, map[string]any{"nextAction": nil}) {
					t.Errorf("unexpected task metadata body: %v", body)
				}
			}
			fmt.Fprintf(w, `{"task":{"id":%q,"nextAction":null}}`, parentUUID)
		case r.URL.Path == "/api/v1/servers/test/tasks/"+parentUUID+"/status":
			var body map[string]any
			if r.Method != http.MethodPatch || json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Errorf("unexpected task status request: %s %v", r.Method, body)
			}
			if body["status"] == "done" {
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"error":"cannot finish"}`)
				return
			}
			if body["status"] != "in_progress" {
				t.Errorf("unexpected status body: %v", body)
			}
			fmt.Fprintf(w, `{"task":{"id":%q,"status":"in_progress"}}`, parentUUID)
		case r.URL.Path == "/api/v1/servers/test/tasks/"+parentUUID+"/assignee":
			if r.Method == http.MethodGet {
				fmt.Fprint(w, `{"candidates":[{"type":"agent","id":"agent-1"}]}`)
				return
			}
			var body map[string]any
			if r.Method != http.MethodPut || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 {
				t.Errorf("unexpected assignee request: %s %v", r.Method, body)
			}
			assignee, ok := body["assignee"]
			if !ok || assignee != nil && !reflect.DeepEqual(assignee, map[string]any{"type": "agent", "id": "agent-1"}) {
				t.Errorf("unexpected assignee: %v", body)
			}
			fmt.Fprintf(w, `{"task":{"id":%q,"assignee":`, parentUUID)
			_ = json.NewEncoder(w).Encode(assignee)
			fmt.Fprint(w, `}}`)
		case strings.HasSuffix(r.URL.Path, "/channels"):
			_ = json.NewEncoder(w).Encode(map[string]any{"channels": []any{map[string]any{"id": "ch", "name": "general"}}})
		case strings.HasSuffix(r.URL.Path, "/threads"):
			_ = json.NewEncoder(w).Encode(map[string]any{"threads": []any{}, "hasMore": true, "nextCursor": "next cursor"})
		case strings.HasSuffix(r.URL.Path, "/search"):
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"id": "m", "content": r.URL.Query().Get("q")}}, "hasMore": true})
		case strings.HasSuffix(r.URL.Path, "/get-session"):
			_, _ = w.Write([]byte("null"))
		case strings.HasSuffix(r.URL.Path, "/messages"):
			if r.URL.Query().Get("afterSeq") == "99" {
				select {
				case pollingCh <- struct{}{}:
				default:
				}
				<-r.Context().Done()
				select {
				case disconnectedCh <- struct{}{}:
				default:
				}
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages":      []any{map[string]any{"id": "msg", "seq": 6, "content": "hello"}},
				"hasMore":       true,
				"nextBeforeSeq": 6,
			})
		default:
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "unknown route"})
		}
	}))
	defer srv.Close()

	sessDir := filepath.Join(t.TempDir(), "cfg")
	_ = os.MkdirAll(sessDir, 0o700)
	env := append(os.Environ(),
		"SYFO_BASE_URL="+srv.URL,
		"SYFO_SERVER=test",
		"SYFO_BRIDGE_COOKIE=",
		"SYFO_BRIDGE_SESSION="+filepath.Join(sessDir, "session.json"),
	)

	runCLI := func(args ...string) (int, string, string) {
		cmd := exec.Command(cliBin, args...)
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else {
				code = 1
			}
		}
		return code, stdout.String(), stderr.String()
	}

	// CLI flag validation
	code, _, stderr := runCLI("read", "general", "--unknown")
	if code != 1 || !strings.Contains(stderr, "Unknown flag --unknown") {
		t.Fatalf("expected unknown flag error, code=%d stderr=%q", code, stderr)
	}
	code, _, stderr = runCLI("read", "general", "--limit", "101")
	if code != 1 || !strings.Contains(stderr, "requires an integer") {
		t.Fatalf("expected integer range error, code=%d stderr=%q", code, stderr)
	}
	code, stdout, stderr := runCLI("threads", "general", "--cursor", "prior")
	if code != 0 || !strings.Contains(stdout, `--cursor "next cursor"`) {
		t.Fatalf("threads failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("search", "--offset=4", "--", "--literal")
	if code != 0 || !strings.Contains(stdout, "--offset 5") || !strings.Contains(stdout, "--literal") {
		t.Fatalf("search failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	code, stdout, stderr = runCLI("recall", parentUUID, "--server", "other", "--json")
	if code != 0 || !strings.Contains(stdout, `"recalled": true`) {
		t.Fatalf("recall failed: code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, _, stderr = runCLI("recall", "42")
	if code != 1 || !strings.Contains(stderr, "UUID") {
		t.Fatalf("expected invalid message UUID error, got %d %s", code, stderr)
	}
	for _, args := range [][]string{{"upload", "#general", file}, {"send", "#general", "report", "--attachment-ids", parentUUID, "--json"}} {
		code, out, stderr := runCLI(args...)
		if code != 0 || !strings.Contains(out, map[string]string{"upload": parentUUID, "send": "sent-file"}[args[0]]) {
			t.Fatalf("%v: %s %s", args, out, stderr)
		}
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"create", "#general", "Prepare report", "--attachment-ids", parentUUID}, 0, `"title": "With file"`},
		{[]string{"list", "--channel", "#general", "--status", "todo,in_progress", "--scope", "mine"}, 0, `"nextCursor": "more"`},
		{[]string{"get", parentUUID}, 0, `"nextAction": null`},
		{[]string{"create", "#general", "Prepare report"}, 0, parentUUID},
		{[]string{"create", "--message-id", parentUUID}, 0, parentUUID},
		{[]string{"update", parentUUID, "--clear-next-action", "--status", "done"}, 1, `"partialSuccess": true`},
		{[]string{"update", parentUUID, "--status", "in_progress"}, 0, `"status": "in_progress"`},
		{[]string{"assign", parentUUID, "agent-1", "--type", "agent"}, 0, `"id": "agent-1"`},
		{[]string{"assign", parentUUID, "--clear"}, 0, `"assignee": null`},
		{[]string{"remove-marker", parentUUID}, 0, `"removed": true`},
	} {
		code, stdout, stderr := runCLI(append([]string{"task"}, tc.args...)...)
		if code != tc.code || !strings.Contains(stdout, tc.want) {
			t.Fatalf("task %v: code=%d stdout=%s stderr=%s", tc.args, code, stdout, stderr)
		}
	}
	select {
	case <-removedTask:
	default:
		t.Fatal("CLI did not delete the task marker")
	}

	// MCP stdio protocol + cancellation test
	mcpCmd := exec.Command(mcpBin)
	mcpCmd.Env = env
	stdinPipe, _ := mcpCmd.StdinPipe()
	stdoutPipe, _ := mcpCmd.StdoutPipe()
	if err := mcpCmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdinPipe.Close()
		_ = mcpCmd.Process.Kill()
		_ = mcpCmd.Wait()
	}()

	reader := bufio.NewReader(stdoutPipe)
	sendMCP := func(msg map[string]any) {
		msg["jsonrpc"] = "2.0"
		b, _ := json.Marshal(msg)
		_, _ = stdinPipe.Write(append(b, '\n'))
	}
	readMCP := func() map[string]any {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("readMCP failed: %v", err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("invalid MCP JSON: %v (%s)", err, line)
		}
		return out
	}

	sendMCP(map[string]any{
		"id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "0.1.0"}},
	})
	initResp := readMCP()
	srvInfo := initResp["result"].(map[string]any)["serverInfo"].(map[string]any)
	if srvInfo["name"] != "syfo-bridge" {
		t.Fatalf("unexpected serverInfo: %+v", srvInfo)
	}
	sendMCP(map[string]any{"method": "notifications/initialized"})

	sendMCP(map[string]any{"id": 2, "method": "tools/list", "params": map[string]any{}})
	listResp := readMCP()
	toolsList := listResp["result"].(map[string]any)["tools"].([]any)
	for _, name := range []string{"syfo_read_messages", "syfo_list_tasks", "syfo_get_task", "syfo_create_task", "syfo_update_task", "syfo_assign_task"} {
		found := false
		for _, tool := range toolsList {
			found = found || tool.(map[string]any)["name"] == name
		}
		if !found {
			t.Errorf("MCP tool %s is missing", name)
		}
	}

	sendMCP(map[string]any{"id": 3, "method": "tools/call", "params": map[string]any{
		"name": "syfo_read_messages", "arguments": map[string]any{"target": "#general", "beforeSeq": 7},
	}})
	readResp := readMCP()
	text := readResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, `"hello"`) || !strings.Contains(text, `"nextBeforeSeq": 6`) {
		t.Fatalf("unexpected syfo_read_messages output: %s", text)
	}

	callTask := func(name string, args map[string]any, wants ...string) {
		t.Helper()
		sendMCP(map[string]any{"id": 20, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		resp := readMCP()
		result, ok := resp["result"].(map[string]any)
		if !ok || result["isError"] == true {
			t.Fatalf("%s failed: %v", name, resp)
		}
		text := result["content"].([]any)[0].(map[string]any)["text"].(string)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Fatalf("%s returned %s, want %q", name, text, want)
			}
		}
	}
	callTask("syfo_upload_attachment", map[string]any{"channel": "#general", "path": file}, parentUUID)
	callTask("syfo_send_message", map[string]any{"target": "#general", "text": "report", "attachmentIds": []string{parentUUID}}, "sent-file")
	callTask("syfo_recall_message", map[string]any{"messageId": parentUUID, "server": "other"}, `"recalled": true`)
	callTask("syfo_list_tasks", map[string]any{"channel": "#general", "status": []string{"todo", "in_progress"}, "scope": "mine"}, `"nextCursor": "more"`, `"assigneeId": null`, `"status": "todo"`)
	callTask("syfo_get_task", map[string]any{"taskId": parentUUID}, `"nextAction": null`)
	callTask("syfo_create_task", map[string]any{"channel": "#general", "title": "Prepare report"}, parentUUID)
	callTask("syfo_create_task", map[string]any{"channel": "#general", "title": "Prepare report", "attachmentIds": []string{parentUUID}}, `"title": "With file"`)
	callTask("syfo_create_task", map[string]any{"messageId": parentUUID}, parentUUID)
	callTask("syfo_update_task", map[string]any{"taskId": parentUUID, "nextAction": nil}, `"nextAction": null`)
	callTask("syfo_update_task", map[string]any{"taskId": parentUUID, "status": "in_progress"}, `"status": "in_progress"`)
	callTask("syfo_update_task", map[string]any{"taskId": parentUUID, "status": "done", "nextAction": nil}, `"partialSuccess": true`, `"failed": "status"`, `"nextAction": null`)
	callTask("syfo_assign_task", map[string]any{"taskId": parentUUID, "assignee": map[string]any{"type": "agent", "id": "agent-1"}}, `"id": "agent-1"`)
	callTask("syfo_assign_task", map[string]any{"taskId": parentUUID, "assignee": nil}, `"assignee": null`)
	callTask("syfo_remove_task_marker", map[string]any{"taskId": parentUUID}, `"removed": true`, parentUUID)
	select {
	case <-removedTask:
	default:
		t.Fatal("task marker was not deleted")
	}

	// Invalid input rejected
	sendMCP(map[string]any{"id": 4, "method": "tools/call", "params": map[string]any{
		"name": "syfo_download_attachment", "arguments": map[string]any{"attachmentId": "invalid"},
	}})
	invResp := readMCP()
	if invResp["error"] == nil && invResp["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected error for invalid UUID, got %+v", invResp)
	}

	// Cancellation propagates to upstream HTTP request
	sendMCP(map[string]any{"id": 5, "method": "tools/call", "params": map[string]any{
		"name": "syfo_wait_for_reply", "arguments": map[string]any{"target": "general", "afterSeq": 99, "timeoutSeconds": 30},
	}})
	select {
	case <-pollingCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for upstream poll")
	}
	sendMCP(map[string]any{"method": "notifications/cancelled", "params": map[string]any{"requestId": 5, "reason": "test"}})
	select {
	case <-disconnectedCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("upstream request was not cancelled")
	}

	// Custom --config-dir overrides env for both CLI and MCP
	customDir := filepath.Join(t.TempDir(), "custom-cfg")
	if err := os.MkdirAll(customDir, 0o700); err != nil {
		t.Fatal(err)
	}
	wantSessionPath := filepath.Join(customDir, "session.json")

	code, stdout, stderr = runCLI("auth", "status", "--config-dir", customDir, "--json")
	if code != 1 || !strings.Contains(stdout, wantSessionPath) {
		t.Fatalf("cli --config-dir failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	mcpCustomCmd := exec.Command(mcpBin, "--config-dir", customDir)
	mcpCustomCmd.Env = env
	customStdin, _ := mcpCustomCmd.StdinPipe()
	customStdout, _ := mcpCustomCmd.StdoutPipe()
	if err := mcpCustomCmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = customStdin.Close()
		_ = mcpCustomCmd.Process.Kill()
		_ = mcpCustomCmd.Wait()
	}()

	customReader := bufio.NewReader(customStdout)
	callCustom := func(msg map[string]any) map[string]any {
		msg["jsonrpc"] = "2.0"
		b, _ := json.Marshal(msg)
		_, _ = customStdin.Write(append(b, '\n'))
		line, err := customReader.ReadString('\n')
		if err != nil {
			t.Fatalf("read custom MCP failed: %v", err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("invalid custom MCP JSON: %v (%s)", err, line)
		}
		return out
	}
	_ = callCustom(map[string]any{
		"id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "0.1.0"}},
	})
	authResp := callCustom(map[string]any{
		"id": 2, "method": "tools/call",
		"params": map[string]any{"name": "syfo_auth_status", "arguments": map[string]any{}},
	})
	authText := authResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(authText, wantSessionPath) {
		t.Fatalf("mcp --config-dir did not use %s, got: %s", wantSessionPath, authText)
	}
}
