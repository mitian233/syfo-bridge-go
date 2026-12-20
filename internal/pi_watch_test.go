package internal_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise Pi's actual turn scheduling with a local model and Syfo endpoint.
func TestPiWatch(t *testing.T) {
	pi, err := exec.LookPath("pi")
	if err != nil {
		t.Skip("Pi CLI not installed")
	}
	dir := t.TempDir()
	build := exec.Command("go", "build", "-o", dir+string(os.PathSeparator), "./cmd/syfo-bridge")
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %s (%v)", out, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	idle := make(chan struct{})
	var received atomic.Bool
	var turns atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/chat/completions":
			var request struct{ Messages json.RawMessage }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			delta := map[string]any{"role": "assistant", "content": "OK"}
			finish := "stop"
			switch turns.Add(1) {
			case 1:
				args := fmt.Sprintf(`{"action":"start","taskId":%q,"server":"test","afterSeq":7}`, parentUUID)
				delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
					"index": 0, "id": "call_watch", "type": "function",
					"function": map[string]any{"name": "syfo_subagent_watch", "arguments": args},
				}}}
				finish = "tool_calls"
			case 2:
				// End the initial run before the remote reply becomes available.
			case 3:
				if !bytes.Contains(request.Messages, []byte("Which environment?")) {
					t.Error("missing remote question")
				}
				received.Store(true)
			case 4:
				if !bytes.Contains(request.Messages, []byte("in_review")) || !bytes.Contains(request.Messages, []byte("nextAfterSeq")) {
					t.Error("missing completion")
				}
			}
			data, err := json.Marshal(delta)
			if err != nil {
				t.Error(err)
				return
			}
			fmt.Fprintf(w, `data: {"choices":[{"index":0,"delta":%s,"finish_reason":null}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":%q}]}

data: [DONE]

`, data, finish)
		case "/api/auth/get-session":
			fmt.Fprint(w, `{"user":{"id":"me"}}`)
		case "/api/v1/servers/test/tasks/" + parentUUID:
			status := "in_progress"
			if received.Load() {
				status = "in_review"
			}
			fmt.Fprintf(w, `{"task":{"id":%q,"status":%q,"channelId":"ch","anchorMessageId":%q}}`, parentUUID, status, parentUUID)
		case "/api/v1/servers/test/messages/" + parentUUID + "/thread":
			select {
			case <-idle:
			case <-r.Context().Done():
				return
			case <-ctx.Done():
				return
			}
			fmt.Fprint(w, `{"messages":[{"id":"question","seq":8,"senderType":"agent","senderId":"bot","senderName":"Ada","content":"Which environment?","mentions":[{"type":"user","id":"me"}]}]}`)
		case "/api/v1/servers/test":
			fmt.Fprint(w, `{"id":"workspace"}`)
		case "/api/v1/realtime/ws-ticket":
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":"offline"}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	models := fmt.Sprintf(`{"providers":{"localtest":{"baseUrl":"%s/v1","api":"openai-completions","apiKey":"local","models":[{"id":"localtest"}]}}}`, server.URL)
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(models), 0600); err != nil {
		t.Fatal(err)
	}
	ext, err := filepath.Abs("../skills/syfo-subagent/pi.ts")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, pi, "--mode", "rpc", "--no-session", "--agent-dir", dir,
		"--no-extensions", "-e", ext, "--no-builtin-tools", "--provider", "localtest", "--model", "localtest")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"SYFO_BASE_URL="+server.URL, "SYFO_WS_URL=ws://127.0.0.1:1", "SYFO_BRIDGE_COOKIE=",
		"SYFO_BRIDGE_SESSION="+filepath.Join(dir, "session.json"))
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		cancel()
		_ = cmd.Wait()
		if t.Failed() {
			t.Log(stderr.String())
		}
	}()
	fmt.Fprintln(in, `{"type":"prompt","message":"Watch the task"}`)
	scanner := bufio.NewScanner(out)
	scanner.Buffer(nil, 1024*1024)
	for scanner.Scan() {
		var event struct {
			Type    string
			IsError bool
			Result  json.RawMessage
		}
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event.Type == "tool_execution_end" && event.IsError {
			t.Fatalf("tool failed: %s", event.Result)
		}
		if event.Type == "agent_end" {
			switch turns.Load() {
			case 2:
				close(idle)
			case 3:
				continue
			case 4:
				return
			default:
				t.Fatalf("unexpected end: %s", scanner.Text())
			}
		}
	}
	t.Fatalf("Pi stopped after %d model requests: %v %v", turns.Load(), scanner.Err(), ctx.Err())
}
