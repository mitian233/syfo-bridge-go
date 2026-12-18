package internal_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestSubagentBinaries exercises the public CLI and MCP protocols against a
// local Syfo server. In particular, no request can reach a live Syfo server.
func TestSubagentBinaries(t *testing.T) {
	const anchor = "2d3ff524-0eee-4491-bd19-acaf37ab1aa8"
	var mu sync.Mutex
	status := "in_review"
	var streamRound bool
	var sent []string
	blockTask := false
	blocked := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 1)
	task := func() map[string]any {
		return map[string]any{"id": parentUUID, "status": status, "title": "Delegate work", "channelId": "ch", "anchorMessageId": anchor, "assigneeType": "agent", "assigneeId": "agent-1", "assigneeHandle": "agent-1"}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		if path == "/api/v1/servers/test/tasks/"+parentUUID && r.Method == http.MethodGet {
			mu.Lock()
			block := blockTask
			v := task()
			mu.Unlock()
			if block {
				select {
				case blocked <- struct{}{}:
				default:
				}
				<-r.Context().Done()
				select {
				case cancelled <- struct{}{}:
				default:
				}
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"task": v})
			return
		}
		switch {
		case path == "/api/v1/servers/test":
			fmt.Fprint(w, `{"id":"workspace"}`)
		case strings.HasSuffix(path, "/get-session"):
			mu.Lock()
			stream := streamRound
			mu.Unlock()
			if stream {
				fmt.Fprint(w, `{"user":{"id":"me","name":"Ada"}}`)
			} else {
				fmt.Fprint(w, `null`)
			}
		case path == "/api/v1/servers/test/channels":
			fmt.Fprint(w, `{"channels":[{"id":"ch","name":"general"}]}`)
		case path == "/api/v1/servers/test/agents":
			fmt.Fprint(w, `{"agents":[{"id":"agent-1","name":"agent-1","displayName":"agent-1"}]}`)
		case path == "/api/v1/servers/test/members":
			fmt.Fprint(w, `{"members":[]}`)
		case strings.HasSuffix(path, "/members"):
			fmt.Fprint(w, `{"members":[{"kind":"agent","agentId":"agent-1"}]}`)
		case path == "/api/v1/servers/test/tasks" && r.Method == http.MethodPost:
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["channelId"] != "ch" || !strings.Contains(fmt.Sprint(body["title"]), "Delegate work") {
				t.Errorf("invalid create request: %v", body)
			}
			if mentions, ok := body["mentions"].([]any); !ok || len(mentions) != 1 {
				t.Errorf("create did not mention assignee: %v", body)
			}
			mu.Lock()
			v := task()
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"task": v})
		case path == "/api/v1/servers/test/tasks/"+parentUUID+"/assignee":
			if r.Method == http.MethodGet {
				fmt.Fprint(w, `{"candidates":[{"type":"agent","id":"agent-1"}]}`)
			} else {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if a, ok := body["assignee"].(map[string]any); !ok || a["id"] != "agent-1" {
					t.Errorf("invalid assignee: %v", body)
				}
				mu.Lock()
				v := task()
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"task": v})
			}
		case path == "/api/v1/servers/test/tasks/"+parentUUID+"/status":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			status, _ = body["status"].(string)
			v := task()
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"task": v})
		case path == "/api/v1/servers/test/messages/"+anchor+"/thread":
			mu.Lock()
			stream := streamRound
			mu.Unlock()
			if stream {
				fmt.Fprint(w, `{"messages":[
					{"id":"old","seq":11,"senderType":"agent","senderId":"agent-1","mentions":[{"type":"user","id":"me"}]},
					{"id":"ask","seq":12,"senderType":"agent","senderId":"agent-1","senderName":"蓝凤凰","content":"选哪个？\nA 或 B","mentions":[{"type":"user","id":"other"},{"type":"user","id":"me"}]},
					{"id":"plain","seq":13,"senderType":"user","senderId":"other","content":"@Ada","mentions":[{"type":"agent","id":"me"}]},
					{"id":"self","seq":14,"senderType":"user","senderId":"me","mentions":[{"type":"user","id":"me"}]}
				]}`)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"channel": map[string]any{"id": "thread-ch", "parentChannelId": "ch"}, "parentMessage": map[string]any{"id": anchor, "channelId": "ch"}, "messages": []any{map[string]any{"id": "reply", "seq": 12, "senderType": "agent", "senderId": "agent-1", "content": "finished"}}})
		case path == "/api/v1/servers/test/channels/thread-ch/messages" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			sent = append(sent, fmt.Sprint(body["content"]))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"id": "sent", "seq": 13, "content": body["content"]}})
		case path == "/api/v1/realtime/ws-ticket":
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":"offline"}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":"unknown route"}`)
		}
	}))
	defer srv.Close()

	binDir := t.TempDir()
	build := func(pkg, name string) string {
		t.Helper()
		path := filepath.Join(binDir, name)
		cmd := exec.Command("go", "build", "-o", path, pkg)
		cmd.Dir = ".."
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", pkg, err, out)
		}
		return path
	}
	cli := build("./cmd/syfo-bridge", "cli")
	mcp := build("./cmd/syfo-bridge-mcp", "mcp")
	env := append(os.Environ(), "SYFO_BASE_URL="+srv.URL, "SYFO_WS_URL=ws://127.0.0.1:1", "SYFO_SERVER=test", "SYFO_BRIDGE_COOKIE=", "SYFO_BRIDGE_SESSION="+filepath.Join(t.TempDir(), "session.json"))
	run := func(wantCode int, args ...string) map[string]any {
		t.Helper()
		cmd := exec.Command(cli, append([]string{"subagent"}, args...)...)
		cmd.Env = env
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else {
				t.Fatal(err)
			}
		}
		if code != wantCode {
			t.Fatalf("CLI %v: exit %d, want %d; stdout=%s stderr=%s", args, code, wantCode, out.String(), stderr.String())
		}
		var result map[string]any
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatalf("CLI %v returned invalid JSON: %s (%v)", args, out.String(), err)
		}
		return result
	}
	assertTask := func(result map[string]any) {
		t.Helper()
		obj, ok := result["task"].(map[string]any)
		if !ok || obj["taskId"] != parentUUID {
			t.Fatalf("missing normalized task: %v", result)
		}
	}
	started := run(0, "start", "#general", "Delegate work", "--assignee", "agent-1", "--json")
	assertTask(started)
	if started["lastSeq"] != float64(0) {
		t.Fatalf("start lastSeq: %v", started)
	}
	watched := run(0, "watch", parentUUID, "--after-seq", "11", "--timeout", "1", "--json")
	assertTask(watched)
	if watched["triggered"] != true || watched["nextAfterSeq"] != float64(12) {
		t.Fatalf("watch result: %v", watched)
	}
	t.Run("stream", func(t *testing.T) {
		mu.Lock()
		streamRound, status = true, "in_progress"
		mu.Unlock()
		defer func() {
			mu.Lock()
			streamRound, status = false, "in_review"
			mu.Unlock()
		}()

		// Only allow the task to finish once the first line has reached the reader.
		cmd := exec.Command(cli, "subagent", "watch", parentUUID, "--stream", "--after-seq", "11", "--poll-interval", "1", "--timeout", "4")
		cmd.Env = env
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cmd.ProcessState == nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		}()
		lines := bufio.NewReader(pipe)
		readEvent := func() map[string]any {
			t.Helper()
			line, err := lines.ReadBytes('\n')
			if err != nil {
				_ = cmd.Wait()
				t.Fatalf("missing stream event: %v (%s)", err, stderr.String())
			}
			var event map[string]any
			if err := json.Unmarshal(line, &event); err != nil {
				t.Fatalf("invalid NDJSON line %q: %v", line, err)
			}
			return event
		}
		msg := readEvent()
		if msg["event"] != "message" || msg["taskId"] != parentUUID || msg["seq"] != float64(12) || msg["sender"] != "蓝凤凰" || msg["content"] != "选哪个？\nA 或 B" {
			t.Fatalf("unexpected message: %v", msg)
		}
		mu.Lock()
		status = "in_review"
		mu.Unlock()
		end := readEvent()
		if end["event"] != "completed" || end["status"] != "in_review" || end["nextAfterSeq"] != float64(14) || end["messages"] != nil {
			t.Fatalf("unexpected final event: %v", end)
		}
		if _, err := lines.ReadByte(); err != io.EOF {
			t.Fatal("unexpected output after completion")
		}
		if err := cmd.Wait(); err != nil || !strings.Contains(stderr.String(), "in_progress") {
			t.Fatalf("watch: %v %s", err, stderr.String())
		}

		for _, tc := range []struct {
			mode string
			ids  string
		}{{"all", "ask,plain"}, {"mentions", "ask"}, {"none", ""}} {
			cmd := exec.Command(cli, "subagent", "watch", parentUUID, "--stream", "--after-seq", "11", "--notify", tc.mode)
			cmd.Env = env
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, line := range bytes.Split(bytes.TrimSpace(out), []byte{'\n'}) {
				var event map[string]any
				if err := json.Unmarshal(line, &event); err != nil {
					t.Fatal(err)
				}
				if event["event"] == "message" {
					ids = append(ids, fmt.Sprint(event["messageId"]))
				} else if event["event"] != "completed" || event["nextAfterSeq"] != float64(14) {
					t.Fatalf("unexpected event: %v", event)
				}
			}
			if strings.Join(ids, ",") != tc.ids {
				t.Errorf("%s got %v, want %s", tc.mode, ids, tc.ids)
			}
		}
	})
	assertTask(run(0, "status", parentUUID, "--json"))
	assertTask(run(0, "approve", parentUUID, "approved", "--json"))
	reopened := run(0, "reopen", parentUUID, "please revise", "--json")
	assertTask(reopened)
	if reopened["nextAfterSeq"] != float64(13) {
		t.Fatalf("reopen result: %v", reopened)
	}
	timed := run(2, "watch", parentUUID, "--after-seq", "13", "--timeout", "1", "--json")
	if timed["timedOut"] != true || timed["timeoutReason"] != "timeout" {
		t.Fatalf("timeout result: %v", timed)
	}
	streamTimeout := run(2, "watch", parentUUID, "--stream", "--notify", "none", "--timeout", "1", "--after-seq", "11")
	if streamTimeout["event"] != "timeout" || streamTimeout["timeoutReason"] != "timeout" || streamTimeout["nextAfterSeq"] != float64(12) {
		t.Fatalf("stream timeout: %v", streamTimeout)
	}
	missingUser := exec.Command(cli, "subagent", "watch", parentUUID, "--stream", "--notify", "all", "--timeout", "1")
	missingUser.Env = env
	if out, err := missingUser.Output(); err == nil || len(out) != 0 {
		t.Fatalf("stream without user identity: %v, stdout=%s", err, out)
	}
	for _, args := range [][]string{
		{"start", "#general", "Delegate work", "--json"}, {"watch", parentUUID, "--after-seq", "-1", "--json"}, {"reopen", parentUUID, "--json"},
		{"watch", parentUUID, "--stream", "--json"}, {"watch", parentUUID, "--stream", "--notify", "invalid"}, {"watch", parentUUID, "--notify", "all"},
	} {
		if args[0] == "watch" {
			args = append(args, "--timeout", "1")
		}
		cmd := exec.Command(cli, append([]string{"subagent"}, args...)...)
		cmd.Env = env
		if err := cmd.Run(); err == nil || cmd.ProcessState.ExitCode() != 1 {
			t.Errorf("CLI accepted invalid arguments: %v", args)
		}
	}

	cmd := exec.Command(mcp)
	cmd.Env = env
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	reader := bufio.NewReader(out)
	send := func(msg map[string]any) {
		t.Helper()
		msg["jsonrpc"] = "2.0"
		b, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := in.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	read := func() map[string]any {
		t.Helper()
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var response map[string]any
		if err := json.Unmarshal(line, &response); err != nil {
			t.Fatalf("invalid MCP response %q: %v", line, err)
		}
		return response
	}
	send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}}})
	_ = read()
	send(map[string]any{"method": "notifications/initialized"})
	call := func(id int, name string, args map[string]any, wantError bool) map[string]any {
		t.Helper()
		send(map[string]any{"id": id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		response := read()
		if response["id"] != float64(id) {
			t.Fatalf("unexpected MCP response: %v", response)
		}
		result, ok := response["result"].(map[string]any)
		if wantError {
			if response["error"] == nil && (!ok || result["isError"] != true) {
				t.Fatalf("expected MCP error: %v", response)
			}
			return nil
		}
		if !ok || result["isError"] == true {
			t.Fatalf("MCP %s failed: %v", name, response)
		}
		content, ok := result["content"].([]any)
		if !ok || len(content) == 0 {
			t.Fatalf("MCP content: %v", response)
		}
		item, ok := content[0].(map[string]any)
		if !ok {
			t.Fatalf("MCP content: %v", response)
		}
		var value map[string]any
		if err := json.Unmarshal([]byte(fmt.Sprint(item["text"])), &value); err != nil {
			t.Fatalf("MCP %s invalid JSON: %v", name, response)
		}
		return value
	}
	mu.Lock()
	status = "in_review"
	mu.Unlock()
	assertTask(call(2, "syfo_subagent_start", map[string]any{"channel": "#general", "title": "Delegate work", "assignee": "agent-1"}, false))
	result := call(3, "syfo_subagent_wait", map[string]any{"taskId": parentUUID, "afterSeq": 11, "timeoutSeconds": 1}, false)
	assertTask(result)
	if result["triggered"] != true || result["nextAfterSeq"] != float64(12) {
		t.Fatalf("MCP wait: %v", result)
	}
	assertTask(call(4, "syfo_subagent_status", map[string]any{"taskId": parentUUID}, false))
	assertTask(call(5, "syfo_subagent_approve", map[string]any{"taskId": parentUUID, "message": "approved"}, false))
	result = call(6, "syfo_subagent_reopen", map[string]any{"taskId": parentUUID, "feedback": "please revise"}, false)
	assertTask(result)
	if result["nextAfterSeq"] != float64(13) {
		t.Fatalf("MCP reopen: %v", result)
	}
	call(7, "syfo_subagent_start", map[string]any{"channel": "#general", "title": "Delegate work"}, true)
	call(8, "syfo_subagent_wait", map[string]any{"taskId": parentUUID, "timeoutSeconds": 0}, true)
	call(9, "syfo_subagent_reopen", map[string]any{"taskId": parentUUID, "feedback": ""}, true)
	mu.Lock()
	blockTask = true
	mu.Unlock()
	send(map[string]any{"id": 10, "method": "tools/call", "params": map[string]any{"name": "syfo_subagent_wait", "arguments": map[string]any{"taskId": parentUUID, "timeoutSeconds": 30}}})
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not reach Syfo")
	}
	send(map[string]any{"method": "notifications/cancelled", "params": map[string]any{"requestId": 10, "reason": "test"}})
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation did not reach Syfo")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 4 || !strings.Contains(sent[0], "approved") || !strings.Contains(sent[1], "please revise") || !strings.Contains(sent[2], "approved") || !strings.Contains(sent[3], "please revise") {
		t.Fatalf("sent messages: %v", sent)
	}
}
