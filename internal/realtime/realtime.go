package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
	"github.com/mitian233/syfo-bridge-go/internal/ws"
)

// Dialer connects to a WebSocket URL. Defaults to ws.Dial; overridable in tests.
type Dialer func(ctx context.Context, rawURL string) (ws.Conn, error)

// DefaultDialer is used when Options.Dial is nil.
var DefaultDialer Dialer = ws.Dial

// API defines the SyfoClient methods required by realtime operations.
type API interface {
	GetWSURL() string
	GetSession(ctx context.Context) (map[string]any, error)
	GetServer(ctx context.Context, slug string) (map[string]any, error)
	GetWSTicket(ctx context.Context, serverID string) (map[string]any, error)
	ListMessages(ctx context.Context, slug, channelID string, opts client.ListMessagesOptions) (map[string]any, error)
	GetThread(ctx context.Context, slug, messageID string, opts client.GetThreadOptions) (map[string]any, error)
}

// ClientAdapter wraps *client.SyfoClient to implement realtime.API.
type ClientAdapter struct {
	*client.SyfoClient
}

func (a ClientAdapter) GetWSURL() string {
	return a.SyfoClient.WSURL
}

// ConnectOptions configures ConnectSyfoRealtime.
type ConnectOptions struct {
	ServerSlug  string
	ServerID    string
	LastEventID string
	OnEvent     func(env map[string]any, frame map[string]any)
	OnStatus    func(status string, err error)
	Dial        Dialer
}

// Connection represents an active realtime WebSocket connection.
type Connection struct {
	Conn     ws.Conn
	ServerID string
	Closed   <-chan error
	closeFn  func()
}

// Close closes the realtime connection.
func (c *Connection) Close() {
	if c != nil && c.closeFn != nil {
		c.closeFn()
	}
}

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func mapVal(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[key].(map[string]any)
	return v
}

func mapSlice(m map[string]any, key string) []map[string]any {
	if m == nil {
		return nil
	}
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

// ConnectSyfoRealtime obtains a ws-ticket and connects to the Syfo WebSocket gateway.
func ConnectSyfoRealtime(ctx context.Context, api API, opts ConnectOptions) (*Connection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	serverID := opts.ServerID
	if serverID == "" {
		srv, err := api.GetServer(ctx, opts.ServerSlug)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		serverID = strVal(mapVal(srv, "server"), "id")
		if serverID == "" {
			serverID = strVal(srv, "id")
		}
		if serverID == "" {
			return nil, fmt.Errorf(`Unable to resolve serverId for "%s"`, opts.ServerSlug)
		}
	}

	ticketRes, err := api.GetWSTicket(ctx, serverID)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ticket := strVal(ticketRes, "ticket")
	if ticket == "" {
		return nil, errors.New("Failed to obtain realtime ws-ticket")
	}

	baseWS := api.GetWSURL()
	if !strings.HasSuffix(baseWS, "/") {
		baseWS += "/"
	}
	parsedBase, err := url.Parse(baseWS)
	if err != nil {
		return nil, err
	}
	wsURL := parsedBase.ResolveReference(&url.URL{Path: "browser/connect"})
	q := wsURL.Query()
	q.Set("ticket", ticket)
	if opts.LastEventID != "" {
		q.Set("lastEventId", opts.LastEventID)
	}
	wsURL.RawQuery = q.Encode()

	dial := opts.Dial
	if dial == nil {
		dial = DefaultDialer
	}
	conn, err := dial(ctx, wsURL.String())
	if err != nil {
		if opts.OnStatus != nil {
			opts.OnStatus("error", err)
		}
		return nil, err
	}
	if opts.OnStatus != nil {
		opts.OnStatus("connected", nil)
	}

	closedCh := make(chan error, 1)
	var closeOnce sync.Once
	closeConn := func(code uint16, reason string) {
		closeOnce.Do(func() {
			_ = conn.Close(code, reason)
		})
	}

	stopAbort := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			closeConn(1000, "client aborted")
		case <-stopAbort:
		}
	}()

	go func() {
		defer close(stopAbort)
		seenIDs := make(map[string]struct{})
		seenQueue := make([]string, 0, 512)

		var readErr error
		for {
			text, err := conn.ReadText()
			if err != nil {
				readErr = err
				break
			}
			var frame map[string]any
			if err := json.Unmarshal([]byte(text), &frame); err != nil {
				continue
			}
			fType := strVal(frame, "type")
			if fType == "" {
				continue
			}
			if fType == "ping" {
				_ = conn.WriteText(`{"type":"pong"}`)
				continue
			}
			if fType == "pong" {
				continue
			}
			data := mapVal(frame, "data")
			eventID := strVal(data, "eventId")
			if data != nil && eventID != "" && data["subject"] != nil {
				if _, dup := seenIDs[eventID]; dup {
					continue
				}
				seenIDs[eventID] = struct{}{}
				seenQueue = append(seenQueue, eventID)
				if len(seenQueue) > 512 {
					old := seenQueue[0]
					seenQueue = seenQueue[1:]
					delete(seenIDs, old)
				}
				if opts.OnEvent != nil {
					opts.OnEvent(data, frame)
				}
			}
		}

		if opts.OnStatus != nil {
			opts.OnStatus("closed", readErr)
		}
		closedCh <- readErr
		close(closedCh)
	}()

	return &Connection{
		Conn:     conn,
		ServerID: serverID,
		Closed:   closedCh,
		closeFn: func() {
			closeConn(1000, "done")
		},
	}, nil
}

// MatchesWatchTarget determines whether a realtime envelope belongs to target.
func MatchesWatchTarget(env map[string]any, target *targets.ResolvedTarget) bool {
	if target == nil {
		return true
	}
	payload := mapVal(env, "payload")
	msgChannelID := strVal(mapVal(payload, "message"), "channelId")
	if msgChannelID == "" {
		msgChannelID = strVal(payload, "channelId")
	}
	if msgChannelID == "" {
		msgChannelID = strVal(mapVal(env, "subject"), "id")
	}

	targetChID := ""
	if target.ChannelID != nil {
		targetChID = *target.ChannelID
	}
	targetParentID := ""
	if target.ParentMessageID != nil {
		targetParentID = *target.ParentMessageID
	}

	if target.Kind == "thread" {
		if targetChID != "" && msgChannelID == targetChID {
			return true
		}
		if targetChID != "" && strVal(payload, "threadChannelId") == targetChID {
			return true
		}
		if targetParentID != "" && strVal(payload, "parentMessageId") == targetParentID {
			return true
		}
		return false
	}

	if targetChID != "" && msgChannelID == targetChID {
		return true
	}
	if targetChID != "" && strVal(payload, "parentChannelId") == targetChID {
		return true
	}
	return false
}

const maxSafeInt = int64(9007199254740991)

func parseSequence(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return 0, false
		}
		i := int64(n)
		if i < 0 || i > maxSafeInt {
			return 0, false
		}
		return i, true
	case int:
		if n < 0 {
			return 0, false
		}
		return int64(n), true
	case int64:
		if n < 0 || n > maxSafeInt {
			return 0, false
		}
		return n, true
	case json.Number:
		i, err := n.Int64()
		if err != nil || i < 0 || i > maxSafeInt {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func isTerminalHTTPError(err error) bool {
	st, ok := client.ErrorStatus(err)
	return ok && (st == 401 || st == 403 || st == 404)
}

type fetchBounds struct {
	afterSeq  *int64
	beforeSeq *int64
}

func fetchMessages(
	ctx context.Context,
	api API,
	serverSlug, channelID, parentMessageID string,
	afterSeq *int64,
	all bool,
	accept func(map[string]any) bool,
) ([]map[string]any, error) {
	return fetchPages(ctx, api, serverSlug, channelID, parentMessageID, afterSeq, all, accept, nil)
}

// CatchUpTarget reads both sides of a paginated window and learns the thread
// channel on the first successful read. The caller owns target exclusively.
func CatchUpTarget(ctx context.Context, api API, slug string, target *targets.ResolvedTarget, after int64) ([]map[string]any, error) {
	var channel, parent string
	if target.ChannelID != nil {
		channel = *target.ChannelID
	}
	if target.ParentMessageID != nil {
		parent = *target.ParentMessageID
	}
	return fetchPages(ctx, api, slug, channel, parent, &after, true, func(m map[string]any) bool {
		seq, ok := parseSequence(m["seq"])
		return ok && seq > after && strVal(m, "id") != parent
	}, target)
}

func fetchPages(ctx context.Context, api API, serverSlug, channelID, parentMessageID string, afterSeq *int64, all bool, accept func(map[string]any) bool, target *targets.ResolvedTarget) ([]map[string]any, error) {
	pages := []fetchBounds{{afterSeq: afterSeq, beforeSeq: nil}}
	var found []map[string]any
	limit := 20

	for len(pages) > 0 {
		bounds := pages[len(pages)-1]
		pages = pages[:len(pages)-1]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var (
			res map[string]any
			err error
		)
		if parentMessageID != "" {
			res, err = api.GetThread(ctx, serverSlug, parentMessageID, client.GetThreadOptions{
				Limit:     &limit,
				AfterSeq:  bounds.afterSeq,
				BeforeSeq: bounds.beforeSeq,
			})
		} else {
			res, err = api.ListMessages(ctx, serverSlug, channelID, client.ListMessagesOptions{
				Limit:         &limit,
				AfterSeq:      bounds.afterSeq,
				BeforeSeq:     bounds.beforeSeq,
				ThreadReplies: false,
			})
		}
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if target != nil && parentMessageID != "" && target.ChannelID == nil {
			if id := strVal(mapVal(res, "channel"), "id"); id != "" {
				target.ChannelID = &id
			}
		}
		messages := mapSlice(res, "messages")
		var matches []map[string]any
		for _, m := range messages {
			if accept(m) {
				matches = append(matches, m)
			}
		}
		if len(matches) > 0 && !all {
			return matches, nil
		}
		if all {
			found = append(found, matches...)
		}
		if len(messages) < limit {
			continue
		}

		var oldest, newest *int64
		for _, m := range messages {
			seq, ok := parseSequence(m["seq"])
			if !ok {
				continue
			}
			if oldest == nil || seq < *oldest {
				v := seq
				oldest = &v
			}
			if newest == nil || seq > *newest {
				v := seq
				newest = &v
			}
		}
		if oldest == nil {
			continue
		}
		lower := bounds.afterSeq
		upper := bounds.beforeSeq
		if (lower == nil || *newest > *lower) && (upper == nil || *newest < *upper-1) {
			n := *newest
			pages = append(pages, fetchBounds{afterSeq: &n, beforeSeq: upper})
		}
		if (upper == nil || *oldest < *upper) && (lower == nil || *oldest > *lower+1) {
			o := *oldest
			pages = append(pages, fetchBounds{afterSeq: lower, beforeSeq: &o})
		}
	}

	if len(found) > 0 {
		return found, nil
	}
	return nil, nil
}

// WatchOptions configures WatchRealtime.
type WatchOptions struct {
	ServerSlug string
	Target     *targets.ResolvedTarget
	OnEvent    func(env map[string]any, frame map[string]any)
	OnStatus   func(status string, err error)
	Dial       Dialer
}

// WatchRealtime streams realtime events with automatic exponential backoff reconnect.
func WatchRealtime(ctx context.Context, api API, opts WatchOptions) error {
	attempt := 0
	var (
		mu           sync.Mutex
		lastEventID  string
		discovery    map[string]any
		caughtUp     bool
		seenMessages = make(map[string]struct{})
		seenQueue    = make([]string, 0, 512)
	)

	emit := func(env, frame map[string]any) {
		mu.Lock()
		isNew := strVal(env, "type") == "message.created" || strVal(env, "type") == "channel.message"
		var id string
		if opts.Target != nil && opts.Target.Kind == "thread" && isNew {
			id = strVal(mapVal(mapVal(env, "payload"), "message"), "id")
		}
		if id != "" {
			if _, dup := seenMessages[id]; dup {
				mu.Unlock()
				return
			}
			seenMessages[id] = struct{}{}
			seenQueue = append(seenQueue, id)
			if len(seenQueue) > 512 {
				old := seenQueue[0]
				seenQueue = seenQueue[1:]
				delete(seenMessages, old)
			}
		}
		mu.Unlock()
		if opts.OnEvent != nil {
			opts.OnEvent(env, frame)
		}
	}

	for ctx.Err() == nil {
		connCtx, cancelConn := context.WithCancel(ctx)
		var (
			catchingUpMu sync.Mutex
			catchingUp   bool
			catchupErrCh = make(chan error, 1)
		)

		catchUp := func() {
			catchingUpMu.Lock()
			mu.Lock()
			disc := discovery
			already := caughtUp
			mu.Unlock()
			if disc == nil || already || catchingUp || connCtx.Err() != nil {
				catchingUpMu.Unlock()
				return
			}
			catchingUp = true
			catchingUpMu.Unlock()

			go func() {
				parentID := ""
				if opts.Target != nil && opts.Target.ParentMessageID != nil {
					parentID = *opts.Target.ParentMessageID
				}
				msgs, err := fetchMessages(connCtx, api, opts.ServerSlug, "", parentID, nil, true, func(m map[string]any) bool {
					id := strVal(m, "id")
					if id == "" || id == parentID {
						return false
					}
					mu.Lock()
					_, dup := seenMessages[id]
					mu.Unlock()
					return !dup
				})
				if err != nil {
					if connCtx.Err() == nil {
						select {
						case catchupErrCh <- err:
						default:
						}
					}
					return
				}
				if connCtx.Err() != nil {
					return
				}
				mu.Lock()
				caughtUp = true
				chID := ""
				if opts.Target != nil && opts.Target.ChannelID != nil {
					chID = *opts.Target.ChannelID
				}
				mu.Unlock()
				for _, m := range msgs {
					if connCtx.Err() != nil {
						break
					}
					emit(map[string]any{
						"type":    "message.created",
						"eventId": "http:" + strVal(m, "id"),
						"subject": disc["subject"],
						"payload": map[string]any{
							"channelId": chID,
							"message":   m,
						},
					}, nil)
				}
			}()
		}

		mu.Lock()
		curLastEventID := lastEventID
		mu.Unlock()

		conn, err := ConnectSyfoRealtime(connCtx, api, ConnectOptions{
			ServerSlug:  opts.ServerSlug,
			LastEventID: curLastEventID,
			OnStatus:    opts.OnStatus,
			Dial:        opts.Dial,
			OnEvent: func(env, frame map[string]any) {
				if connCtx.Err() != nil {
					return
				}
				mu.Lock()
				if eid := strVal(env, "eventId"); eid != "" {
					lastEventID = eid
				}
				mu.Unlock()

				if !MatchesWatchTarget(env, opts.Target) {
					return
				}
				if opts.Target != nil && opts.Target.Kind == "thread" &&
					(opts.Target.ChannelID == nil || *opts.Target.ChannelID == "") &&
					opts.Target.ParentMessageID != nil {
					payload := mapVal(env, "payload")
					if strVal(payload, "parentMessageId") == *opts.Target.ParentMessageID {
						if thChID := strVal(payload, "threadChannelId"); thChID != "" {
							mu.Lock()
							opts.Target.ChannelID = &thChID
							discovery = env
							mu.Unlock()
							catchUp()
						}
					}
				}
				emit(env, frame)
			},
		})
		if err != nil {
			cancelConn()
			if ctx.Err() != nil {
				break
			}
			if isTerminalHTTPError(err) {
				return err
			}
			if opts.OnStatus != nil {
				opts.OnStatus("reconnecting", err)
			}
		} else {
			attempt = 0
			catchUp()
			select {
			case <-conn.Closed:
			case cerr := <-catchupErrCh:
				cancelConn()
				conn.Close()
				if ctx.Err() != nil {
					break
				}
				if isTerminalHTTPError(cerr) {
					return cerr
				}
				if opts.OnStatus != nil {
					opts.OnStatus("reconnecting", cerr)
				}
			case <-ctx.Done():
			}
			cancelConn()
			conn.Close()
		}

		if ctx.Err() != nil {
			break
		}
		shift := attempt
		if shift > 6 {
			shift = 6
		}
		delay := time.Duration(500*(1<<shift)) * time.Millisecond
		if delay > 30*time.Second {
			delay = 30 * time.Second
		}
		attempt++

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

// WaitForReplyOptions configures WaitForReply.
type WaitForReplyOptions struct {
	ServerSlug       string
	ChannelID        string
	ParentMessageID  string
	AfterSeq         int64
	SenderFilter     string
	IgnoreSelfUserID string
	LookUpSelf       bool
	Timeout          time.Duration
	PollInterval     time.Duration
	Dial             Dialer
}

// WaitResult holds the outcome of WaitForReply.
type WaitResult struct {
	Messages []map[string]any `json:"messages"`
	TimedOut bool             `json:"timedOut"`
	Source   string           `json:"source"`
}

// WaitForReply waits for a new matching message via WebSocket with non-overlapping HTTP polling fallback.
func WaitForReply(ctx context.Context, api API, opts WaitForReplyOptions) (*WaitResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 60 * time.Second
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = 4 * time.Second
	}

	waitCtx, cancelWait := context.WithCancel(ctx)
	defer cancelWait()

	var target *targets.ResolvedTarget
	if opts.ParentMessageID != "" {
		chID := opts.ChannelID
		pID := opts.ParentMessageID
		target = &targets.ResolvedTarget{Kind: "thread", ParentMessageID: &pID}
		if chID != "" {
			target.ChannelID = &chID
		}
	} else {
		chID := opts.ChannelID
		target = &targets.ResolvedTarget{Kind: "channel", ChannelID: &chID}
	}

	var (
		mu         sync.Mutex
		selfUserID = opts.IgnoreSelfUserID
		done       bool
		running    bool
		pending    bool
		initial    = true
		polling    bool
		wsConn     *Connection
		pollTimer  *time.Timer
	)

	type outcome struct {
		res *WaitResult
		err error
	}
	resultCh := make(chan outcome, 1)

	finish := func(res *WaitResult, err error) {
		mu.Lock()
		if done {
			mu.Unlock()
			return
		}
		done = true
		if pollTimer != nil {
			pollTimer.Stop()
		}
		connToClose := wsConn
		mu.Unlock()

		cancelWait()
		if connToClose != nil {
			connToClose.Close()
		}
		resultCh <- outcome{res: res, err: err}
	}

	matchesFilter := func(msg map[string]any) bool {
		if msg == nil {
			return false
		}
		if opts.ParentMessageID != "" && strVal(msg, "id") == opts.ParentMessageID {
			return false
		}
		seq, ok := parseSequence(msg["seq"])
		if !ok || seq <= opts.AfterSeq {
			return false
		}
		mu.Lock()
		selfID := selfUserID
		mu.Unlock()
		if selfID != "" && strVal(msg, "senderId") == selfID {
			return false
		}
		if opts.SenderFilter != "" {
			if !strings.Contains(strings.ToLower(strVal(msg, "senderName")), strings.ToLower(opts.SenderFilter)) {
				return false
			}
		}
		return true
	}

	deadlineTimer := time.AfterFunc(opts.Timeout, func() {
		finish(&WaitResult{Messages: []map[string]any{}, TimedOut: true, Source: "timeout"}, nil)
	})
	defer deadlineTimer.Stop()

	go func() {
		select {
		case <-ctx.Done():
			finish(nil, ctx.Err())
		case <-waitCtx.Done():
		}
	}()

	var checkHTTP func()
	checkHTTP = func() {
		mu.Lock()
		if pollTimer != nil {
			pollTimer.Stop()
		}
		if done {
			mu.Unlock()
			return
		}
		if running {
			pending = true
			mu.Unlock()
			return
		}
		running = true
		mu.Unlock()

		for {
			mu.Lock()
			pending = false
			first := initial
			mu.Unlock()

			afterSeq := opts.AfterSeq
			msgs, err := fetchMessages(waitCtx, api, opts.ServerSlug, opts.ChannelID, opts.ParentMessageID, &afterSeq, false, matchesFilter)
			if err != nil {
				mu.Lock()
				isDone := done
				mu.Unlock()
				if !isDone && (first || isTerminalHTTPError(err)) {
					finish(nil, err)
					return
				}
			} else if len(msgs) > 0 {
				src := "poll"
				if first {
					src = "http"
				}
				finish(&WaitResult{Messages: msgs, Source: src}, nil)
				return
			}

			mu.Lock()
			initial = false
			shouldRepeat := pending && !done
			if !shouldRepeat {
				running = false
				if polling && !done {
					pollTimer = time.AfterFunc(opts.PollInterval, checkHTTP)
				}
				mu.Unlock()
				return
			}
			mu.Unlock()
		}
	}

	go func() {
		if opts.LookUpSelf {
			mu.Lock()
			needLookup := selfUserID == ""
			mu.Unlock()
			if needLookup {
				if sess, err := api.GetSession(waitCtx); err == nil && sess != nil {
					if uid := strVal(mapVal(sess, "user"), "id"); uid != "" {
						mu.Lock()
						selfUserID = uid
						mu.Unlock()
					}
				}
			}
		}
		mu.Lock()
		isDone := done
		mu.Unlock()
		if !isDone {
			checkHTTP()
		}

		mu.Lock()
		if done {
			mu.Unlock()
			return
		}
		polling = true
		pollTimer = time.AfterFunc(opts.PollInterval, checkHTTP)
		mu.Unlock()

		conn, err := ConnectSyfoRealtime(waitCtx, api, ConnectOptions{
			ServerSlug: opts.ServerSlug,
			Dial:       opts.Dial,
			OnEvent: func(env, _ map[string]any) {
				t := strVal(env, "type")
				if t != "message.created" && t != "channel.message" && t != "thread.updated" {
					return
				}
				if !MatchesWatchTarget(env, target) {
					return
				}
				payload := mapVal(env, "payload")
				if opts.ParentMessageID != "" && strVal(payload, "parentMessageId") == opts.ParentMessageID {
					if thChID := strVal(payload, "threadChannelId"); thChID != "" {
						mu.Lock()
						target.ChannelID = &thChID
						mu.Unlock()
					}
				}
				if msg := mapVal(payload, "message"); msg != nil && matchesFilter(msg) {
					finish(&WaitResult{Messages: []map[string]any{msg}, Source: "ws"}, nil)
				} else {
					go checkHTTP()
				}
			},
		})
		if err != nil {
			mu.Lock()
			isDone := done
			mu.Unlock()
			if isDone {
				return
			}
			if isTerminalHTTPError(err) {
				finish(nil, err)
			} else {
				go checkHTTP()
			}
			return
		}

		mu.Lock()
		if done {
			mu.Unlock()
			conn.Close()
			return
		}
		wsConn = conn
		mu.Unlock()

		go checkHTTP()
		go func() {
			<-conn.Closed
			mu.Lock()
			isDone := done
			mu.Unlock()
			if !isDone {
				checkHTTP()
			}
		}()
	}()

	out := <-resultCh
	return out.res, out.err
}
