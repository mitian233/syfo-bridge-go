package internal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mitian233/syfo-bridge-go/internal/cli"
	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/mcp"
	"github.com/mitian233/syfo-bridge-go/internal/service"
)

const (
	agentUUID = "d54d3130-42fe-4b61-9cd2-99d28a6c7299"
	apiRoot   = "/api/v1/servers/test/"
)

func localSyfo(t *testing.T, handle http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handle)
	t.Cleanup(srv.Close)
	t.Setenv("SYFO_BASE_URL", srv.URL)
	t.Setenv("SYFO_SERVER", "test")
	t.Setenv("SYFO_BRIDGE_COOKIE", "")
	t.Setenv("SYFO_BRIDGE_SESSION", filepath.Join(t.TempDir(), "session.json"))
	t.Setenv("SYFO_BRIDGE_NO_UPDATE_CHECK", "1")
}

func runCLI(t *testing.T, wantCode int, args ...string) string {
	t.Helper()
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), args, cli.IO{Stdout: &out, Stderr: &stderr})
	if code != wantCode {
		t.Fatalf("%v: exit %d, want %d, stdout %s, stderr %s", args, code, wantCode, out.String(), stderr.String())
	}
	if code != 0 {
		return stderr.String()
	}
	return strings.TrimSpace(out.String())
}

// Keep stdin open through the reply: EOF cancels pending tools/call requests.
func runMCP(t *testing.T, method string, params any) map[string]any {
	t.Helper()
	in, send := io.Pipe()
	recv, out := io.Pipe()
	go func() {
		err := mcp.NewServer().ServeStdio(context.Background(), in, out)
		out.CloseWithError(err)
		in.CloseWithError(err)
	}()
	defer send.Close()
	defer recv.Close()
	if err := json.NewEncoder(send).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}); err != nil {
		t.Fatal(err)
	}
	var reply struct {
		Result map[string]any
		Error  any
	}
	if err := json.NewDecoder(recv).Decode(&reply); err != nil || reply.Error != nil {
		t.Fatalf("%s %v: %v, RPC error %v", method, params, err, reply.Error)
	}
	return reply.Result
}

func callTool(t *testing.T, name string, args map[string]any, wantError bool) string {
	t.Helper()
	result := runMCP(t, "tools/call", map[string]any{"name": name, "arguments": args})
	if (result["isError"] == true) != wantError {
		t.Fatalf("%s %v: %v", name, args, result)
	}
	return result["content"].([]any)[0].(map[string]any)["text"].(string)
}

func wantJSON(t *testing.T, got, want string) {
	t.Helper()
	var actual, expected any
	if json.Unmarshal([]byte(got), &actual) != nil || json.Unmarshal([]byte(want), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestObservability(t *testing.T) {
	const deliveries = `{"deliveries":[{"deliveryId":"d1","deliverySeq":2,"messageId":"` + parentUUID + `","channelId":"ch","state":"failed","createdAt":"2026-12-25T12:00:00Z","deliveredAt":null,"ackedAt":null,"failedAt":"2026-12-25T12:01:00Z","lastError":"timeout","isExpired":false,"wakeReason":"mention","wakeReasons":["mention"],"extra":7}],"next":"cursor"}`
	const activities = `{"activities":[{"id":"a1","agentId":"` + agentUUID + `","activity":"running","detail":"reading files","createdAt":"2026-12-25T12:00:00Z"}],"future":true}`
	for _, tc := range []struct {
		name, uri, body string
		cli             []string
		tool            string
		args            map[string]any
		human           []string
	}{
		{"outcome", "/api/v1/servers/other/messages/" + parentUUID + "/delivery-outcome", `{"outcome":"settled","future":12}`, []string{"delivery", parentUUID, "--server", "other"}, "syfo_message_delivery_outcome", map[string]any{"messageId": parentUUID, "server": "other"}, []string{"settled"}},
		{"deliveries", apiRoot + "agents/" + agentUUID + "/deliveries?limit=100&messageId=" + parentUUID, deliveries, []string{"agent", "deliveries", agentUUID, "--message-id", parentUUID, "--limit", "100"}, "syfo_list_agent_deliveries", map[string]any{"agent": agentUUID, "limit": 100, "messageId": parentUUID}, []string{"failed", parentUUID, "timeout"}},
		{"activities", apiRoot + "agents/" + agentUUID + "/activities?before=a%2Bb%2F%3D+z&limit=1", activities, []string{"agent", "activities", agentUUID, "--before", "a+b/= z", "--limit", "1"}, "syfo_list_agent_activities", map[string]any{"agent": agentUUID, "before": "a+b/= z", "limit": 1}, []string{"running", "reading files"}},
		{"empty deliveries", apiRoot + "agents/" + agentUUID + "/deliveries", `{"deliveries":[]}`, []string{"agent", "deliveries", agentUUID}, "syfo_list_agent_deliveries", map[string]any{"agent": agentUUID}, []string{"no deliveries"}},
		{"empty activities", apiRoot + "agents/" + agentUUID + "/activities", `{"activities":[]}`, []string{"agent", "activities", agentUUID}, "syfo_list_agent_activities", map[string]any{"agent": agentUUID}, []string{"no activities"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			localSyfo(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.RequestURI != tc.uri {
					t.Errorf("unexpected request %s %s, want GET %s", r.Method, r.RequestURI, tc.uri)
				}
				fmt.Fprint(w, tc.body)
			})
			got := runCLI(t, 0, tc.cli...)
			for _, part := range tc.human {
				if !strings.Contains(got, part) || json.Valid([]byte(got)) || strings.Contains(got, "<nil>") {
					t.Fatalf("expected summary with %q, got %q", part, got)
				}
			}
			wantJSON(t, runCLI(t, 0, append(tc.cli, "--json")...), tc.body)
			wantJSON(t, callTool(t, tc.tool, tc.args, false), tc.body)
		})
	}
}

func TestAgentResolution(t *testing.T) {
	localSyfo(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.RequestURI {
		case apiRoot + "agents":
			fmt.Fprint(w, `{"agents":[{"id":"bot-1","handle":"Ada","displayName":"Ada Smith","name":"Coder"},{"id":"bot-2","handle":"shared"},{"id":"bot-3","name":"Shared"}]}`)
		case apiRoot + "members":
			fmt.Fprint(w, `{"members":[{"id":"me","handle":"Ada"},{"id":"human","name":"Bob"}]}`)
		case apiRoot + "agents/bot-1/deliveries":
			fmt.Fprint(w, `{"deliveries":[{"state":"acked"}]}`)
		case apiRoot + "agents/bot-1/activities":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":"forbidden"}`)
		default:
			t.Errorf("unexpected request %s", r.RequestURI)
		}
	})
	c, err := client.New(client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	id, entry, err := service.ResolveAgentID(context.Background(), c, "test", "@ada")
	if err != nil || id != "bot-1" || entry["displayName"] != "Ada Smith" {
		t.Fatalf("resolved %s %v, error %v", id, entry, err)
	}
	wantJSON(t, callTool(t, "syfo_list_agent_deliveries", map[string]any{"agent": "@Ada"}, false), `{"deliveries":[{"state":"acked"}]}`)
	for _, agent := range []string{"@aDa", "ada smith", "CODER", "BOT-1"} {
		if got := runCLI(t, 0, "agent", "deliveries", agent); !strings.Contains(got, "acked") || strings.Contains(got, "<nil>") {
			t.Errorf("%s: %s", agent, got)
		}
	}
	for agent, want := range map[string]string{"@shared": "ambiguous", "Bob": "not found", "@Ada": "403"} {
		got := runCLI(t, 1, "agent", "activities", agent)
		rpc := callTool(t, "syfo_list_agent_activities", map[string]any{"agent": agent}, true)
		if !strings.Contains(got, want) || !strings.Contains(rpc, want) {
			t.Errorf("%s: %s / %s", agent, got, rpc)
		}
		if want == "403" && (!strings.Contains(got, "forbidden") || !strings.Contains(rpc, `"status": 403`) || !strings.Contains(rpc, "forbidden")) {
			t.Errorf("lost API error: %s / %s", got, rpc)
		}
	}
}

func TestObservabilityFallback(t *testing.T) {
	for _, tc := range []struct {
		argv       []string
		body, want string
	}{
		{[]string{"delivery", parentUUID}, `{"outcome":{"new":true}}`, `{"outcome":{"new":true}}`},
		{[]string{"agent", "activities", agentUUID}, `{"other": [1, 2]}`, `{"other":[1,2]}`},
		{[]string{"agent", "deliveries", agentUUID}, `{"deliveries":[{"state":"acked"},{"new":1}]}`, `{"new":1}`},
		{[]string{"agent", "activities", agentUUID}, `{"activities":[null,{"activity":"busy","detail":{"stage":2}}]}`, `{"stage":2}`},
	} {
		t.Run(strings.Join(tc.argv, " "), func(t *testing.T) {
			localSyfo(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.body) })
			if got := runCLI(t, 0, tc.argv...); !strings.Contains(got, tc.want) || strings.Contains(got, "<nil>") {
				t.Errorf("unexpected fallback %q", got)
			}
		})
	}
}

func rejectHTTP(t *testing.T) {
	t.Helper()
	localSyfo(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.RequestURI)
		w.WriteHeader(400)
	})
}

func TestObservabilityValidation(t *testing.T) {
	rejectHTTP(t)
	for _, argv := range [][]string{{"delivery"}, {"delivery", "bad"}, {"delivery", parentUUID, "extra"}, {"agent", "activities"}, {"agent", "deliveries", "@"}, {"agent", "deliveries", agentUUID, "--message-id", "bad"}, {"agent", "activities", agentUUID, "--before", " "}, {"agent", "activities", agentUUID, "--limit", "0"}, {"agent", "deliveries", agentUUID, "--limit", "101"}} {
		runCLI(t, 1, argv...)
	}
	callTool(t, "syfo_message_delivery_outcome", map[string]any{"messageId": "bad"}, true)
	for _, args := range []map[string]any{{"agent": " "}, {"agent": agentUUID, "before": " "}, {"agent": agentUUID, "limit": 0}, {"agent": agentUUID, "limit": 101}} {
		callTool(t, "syfo_list_agent_activities", args, true)
	}
	callTool(t, "syfo_list_agent_deliveries", map[string]any{"agent": agentUUID, "messageId": "bad"}, true)
}
