package internal_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/service"
	"github.com/mitian233/syfo-bridge-go/internal/session"
	"github.com/mitian233/syfo-bridge-go/internal/ws"
)

type subMap = map[string]any

func subClient(t *testing.T, handle func(*http.Request) (int, subMap)) *client.SyfoClient {
	t.Helper()
	c, err := client.New(client.Options{PersistCookies: boolPtr(false), Session: &session.Session{Cookies: map[string]string{}, DefaultServer: strPtr("test")}, HTTPClient: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/servers/test"):
			return jsonResp(200, subMap{"id": "workspace"}, nil), nil
		case strings.HasSuffix(r.URL.Path, "/ws-ticket"):
			return jsonResp(200, subMap{"ticket": "test"}, nil), nil
		}
		status, data := handle(r)
		return jsonResp(status, data, nil), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func subTask(status string) subMap {
	return subMap{"id": "job", "channelId": "root", "anchorMessageId": parentUUID, "assigneeId": "bot", "assigneeType": "agent", "status": status}
}
func subReply(n int) subMap {
	return subMap{"id": fmt.Sprint(n), "seq": n, "senderType": "agent", "senderId": "bot", "content": "work", "channelId": "thread"}
}
func TestSubagentRounds(t *testing.T) {
	var actions []string
	status := "todo"
	c := subClient(t, func(r *http.Request) (int, subMap) {
		p := r.URL.Path
		var body subMap
		if r.Body != nil {
			json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case strings.HasSuffix(p, "/channels"):
			return 200, subMap{"channels": []any{subMap{"name": "general", "id": "root"}}}
		case strings.HasSuffix(p, "/agents"):
			return 200, subMap{"agents": []any{subMap{"id": "bot", "name": "Ada"}}}
		case strings.HasSuffix(p, "/members"):
			return 200, subMap{"members": []any{subMap{"agentId": "bot"}}}
		case strings.HasSuffix(p, "/tasks"), strings.HasSuffix(p, "/messages"):
			if body["content"] != "approved" && !reflect.DeepEqual(body["mentions"], []any{subMap{"id": "bot", "type": "agent", "name": "Ada"}}) {
				t.Errorf("missing wakeup %v", body)
			}
			if body["title"] != nil {
				actions = append(actions, "create")
				break
			}
			actions = append(actions, "send")
			return 200, subMap{"message": subReply(8)}
		case strings.HasSuffix(p, "/assignee"):
			a := subMap{"id": "bot", "type": "agent"}
			if r.Method == "GET" {
				return 200, subMap{"candidates": []any{a}}
			}
			if !reflect.DeepEqual(body["assignee"], a) {
				t.Errorf("wrong assignment %v", body)
			}
			actions = append(actions, "assign")
			return 200, subMap{"task": subMap{"id": "job", "assignee": a}}
		case strings.HasSuffix(p, "/task"):
			actions = append(actions, "convert")
		case strings.HasSuffix(p, "/status"):
			status = body["status"].(string)
			actions = append(actions, status)
		case strings.HasSuffix(p, "/thread"):
			return 200, subMap{"channel": subMap{"id": "thread"}, "parentMessage": subMap{"channelId": "root"}, "messages": []any{subReply(7)}}
		case strings.HasSuffix(p, "/job"):
			if r.Method == "PATCH" {
				actions = append(actions, body["nextAction"].(string))
			}
		default:
			t.Errorf("unexpected %s", p)
		}
		return 200, subMap{"task": subTask(status)}
	})
	ctx := context.Background()
	s, e := service.StartSubagentTask(ctx, c, service.StartSubagentOptions{Channel: "#general", Title: "fix", AssigneeName: "@Ada", NextAction: "begin"})
	if e != nil || s.LastSeq != 0 || s.Task.TaskID != "job" {
		t.Fatalf("start %+v %v", s, e)
	}
	s, e = service.StartSubagentTask(ctx, c, service.StartSubagentOptions{MessageID: parentUUID, Assignee: &client.TaskAssignee{Type: "agent", ID: "bot"}})
	if e != nil || s.LastSeq != 7 {
		t.Fatalf("convert %+v %v", s, e)
	}
	a, e := service.ApproveSubagentTask(ctx, c, service.ApproveSubagentOptions{TaskID: "job", Message: "approved"})
	if e != nil || a.Task.Status != "done" {
		t.Fatalf("approve %+v %v", a, e)
	}
	r, e := service.ReopenSubagentTask(ctx, c, service.ReopenSubagentOptions{TaskID: "job", Feedback: "redo"})
	if e != nil || r.Task.Status != "todo" || r.NextAfterSeq != 8 {
		t.Fatalf("reopen %+v %v", r, e)
	}
	if strings.Join(actions, ",") != "create,assign,begin,convert,assign,send,done,todo,send" {
		t.Fatal(actions)
	}
}
func TestSubagentStatusPages(t *testing.T) {
	c := subClient(t, func(r *http.Request) (int, subMap) {
		if !strings.HasSuffix(r.URL.Path, "/thread") {
			return 200, subTask("todo")
		}
		var lo, hi int
		hi = 47
		fmt.Sscan(r.URL.Query().Get("afterSeq"), &lo)
		fmt.Sscan(r.URL.Query().Get("beforeSeq"), &hi)
		var msgs []any
		for i := hi - 1; i > lo && len(msgs) < 20; i-- {
			msgs = append(msgs, subReply(i))
		}
		return 200, subMap{"messages": msgs}
	})
	s, e := service.GetSubagentStatus(context.Background(), c, service.SubagentStatusOptions{TaskID: "job", AfterSeq: 4})
	if e != nil || s.MessageCount != 42 || !s.Claimed || s.ReadyForReview || s.LastSeq != 46 || s.Messages[0]["id"] != "5" {
		t.Fatalf("status %+v %v", s, e)
	}
}

type subSocket struct {
	frames chan string
	closed chan struct{}
}

func (s *subSocket) ReadText() (string, error) {
	select {
	case f := <-s.frames:
		return f, nil
	case <-s.closed:
		return "", io.EOF
	}
}
func (s *subSocket) WriteText(string) error     { return nil }
func (s *subSocket) Close(uint16, string) error { close(s.closed); return nil }
func (s *subSocket) push(kind string, p subMap) {
	b, _ := json.Marshal(subMap{"type": "event", "data": subMap{"type": kind, "eventId": kind, "subject": subMap{"id": "job"}, "payload": p}})
	s.frames <- string(b)
}
func TestSubagentLive(t *testing.T) {
	socket := &subSocket{make(chan string, 3), make(chan struct{})}
	var tasks, reads int
	c := subClient(t, func(r *http.Request) (int, subMap) {
		if strings.HasSuffix(r.URL.Path, "/thread") {
			reads++
			if reads == 1 {
				return 404, nil
			}
			var msgs []any
			if tasks >= 4 {
				msgs = []any{subReply(9), subReply(8), subReply(7), subReply(6), subMap{"id": parentUUID, "seq": 100}}
			}
			return 200, subMap{"messages": msgs}
		}
		tasks++
		if tasks >= 4 {
			return 200, subTask("in_review")
		}
		return 200, subTask("todo")
	})
	var ids, claims []string
	socket.push("thread.updated", subMap{"parentMessageId": parentUUID, "threadChannelId": "thread"})
	socket.push("message.created", subMap{"message": subReply(8)})
	res, err := service.WatchSubagentTask(context.Background(), c, service.WatchSubagentOptions{TaskID: "job", AfterSeq: 6, Timeout: time.Second, PollInterval: time.Hour, Dial: func(context.Context, string) (ws.Conn, error) { return socket, nil }, OnClaimed: func(by string, _ *service.SubagentTaskSnapshot, _ subMap) { claims = append(claims, by) }, OnMessage: func(m subMap) {
		ids = append(ids, m["id"].(string))
		if len(ids) == 1 {
			socket.push("task.updated", subMap{})
		}
	}})
	if err != nil || !res.Triggered || res.LastSeq != 9 || res.MessageCount != 3 || res.Messages[0]["id"] != "7" || strings.Join(ids, ",") != "8,7,9" || strings.Join(claims, ",") != "reply" {
		t.Fatalf("watch %+v %v %v %v", res, err, ids, claims)
	}
}
func TestSubagentTriggers(t *testing.T) {
	for _, tc := range []struct {
		initial, reason string
		claimed         bool
	}{{"in_review", "", true}, {"in_progress", "", true}, {"timestamp", "", true}, {"todo", "claim_timeout", false}, {"todo", "timeout", false}} {
		t.Run(tc.initial+tc.reason, func(t *testing.T) {
			calls := 0
			c := subClient(t, func(r *http.Request) (int, subMap) {
				if strings.HasSuffix(r.URL.Path, "/thread") {
					return 404, nil
				}
				calls++
				if calls > 1 && tc.reason == "" {
					return 200, subTask("done")
				}
				if tc.initial == "timestamp" {
					m := subTask("todo")
					m["claimedAt"] = "now"
					return 200, m
				}
				return 200, subTask(tc.initial)
			})
			opts := service.WatchSubagentOptions{TaskID: "job", Timeout: time.Second, PollInterval: time.Millisecond, Dial: func(ctx context.Context, _ string) (ws.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }}
			if tc.reason == "claim_timeout" {
				opts.ClaimTimeout = 5 * time.Millisecond
			}
			if tc.reason == "timeout" {
				opts.Timeout = 5 * time.Millisecond
			}
			res, err := service.WatchSubagentTask(context.Background(), c, opts)
			if err != nil || res.Claimed != tc.claimed || res.TimedOut != (tc.reason != "") || res.TimeoutReason != tc.reason || res.Triggered != (tc.reason == "") || tc.initial == "in_review" && calls != 1 || tc.claimed && res.ClaimedBy != "status" {
				t.Fatalf("%+v %v calls=%d", res, err, calls)
			}
		})
	}
}
