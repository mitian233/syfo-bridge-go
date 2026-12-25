package internal_test

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestTaskWorkflow(t *testing.T) {
	const base = apiRoot + "tasks/" + parentUUID
	for _, tc := range []struct{ action, tool, method, uri, body string }{
		{"claim", "syfo_claim_task", "POST", base + "/claim", `{"task":{"claimedAt":"now"},"extra":true}`},
		{"unclaim", "syfo_unclaim_task", "DELETE", base + "/claim", `{"task":{"claimedAt":null},"extra":true}`},
		{"trace", "syfo_get_task_trace", "GET", base + "/trace", `{"trace":{"task":{"id":"` + parentUUID + `"},"anchorMessage":{},"thread":{"channelId":"ch","parentMessageId":"m","replyCount":1,"lastReplyAt":"now"},"deliveries":[{"state":"delivered"}],"activities":[{"id":"1","activity":"writing","detail":"report"}],"finalResponse":null,"extra":true}}`},
	} {
		t.Run(tc.action, func(t *testing.T) {
			localSyfo(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if r.Method != tc.method || r.RequestURI != tc.uri || err != nil || len(body) != 0 {
					t.Errorf("got %s %s body %q err %v", r.Method, r.RequestURI, body, err)
				}
				fmt.Fprint(w, tc.body)
			})
			wantJSON(t, runCLI(t, 0, "task", tc.action, parentUUID), tc.body)
			wantJSON(t, callTool(t, tc.tool, map[string]any{"taskId": parentUUID}, false), tc.body)
			runCLI(t, 1, "task", tc.action, "invalid")
			callTool(t, tc.tool, map[string]any{"taskId": "invalid"}, true)
		})
	}
}

func TestTaskFilters(t *testing.T) {
	const common = "assignee=agent&assigneeId=a1&blocked=blocked&channelId=dst&q=a%2Bb&reviewer=me&scope=mine&sourceChannelId=src"
	const counts = `{"counts":{"todo":3,"in_progress":0,"in_review":1,"done":4,"closed":2},"future":42}`
	const assignees = `{"assignees":[{"type":"agent","id":"a1","handle":"Ada","avatarUrl":null,"count":3,"future":1}]}`
	const signals = `{"signals":[{"taskId":"job","taskNumber":2,"channelId":"dst","title":"report","status":"todo","createdAt":"now","updatedAt":"now","owner":null,"reviewer":null,"blockers":[],"linkedMr":null,"lastProgressAt":null,"signalType":"late","severity":"high","reason":"waiting","recommendedAction":"review","future":true}]}`
	const rows = `{"format":"columnar","tasks":{"columns":["id","extra"],"rows":[["job",null]]},"nextCursor":"more","future":true}`
	const decoded = `{"tasks":[{"id":"job","extra":null}],"nextCursor":"more","future":true}`
	for _, tc := range []struct {
		action, tool, path, body string
		filters                  bool
		flags                    []string
		args                     map[string]any
	}{
		{"counts", "syfo_get_task_counts", "/counts?" + common, counts, true, nil, nil},
		{"assignees", "syfo_list_task_assignees", "/assignees?" + common + "&status=todo&status=in_review", assignees, true, []string{"--status", "todo, in_review"}, map[string]any{"status": []string{"todo", "in_review"}}},
		{"workflow-signals", "syfo_get_task_workflow_signals", "/workflow-signals?channelId=dst&scope=all", signals, false, []string{"--channel", "#team", "--scope", "all"}, map[string]any{"channel": "#team", "scope": "all"}},
		{"list", "syfo_list_tasks", "?assignee=agent&assigneeId=a1&blocked=blocked&channelId=dst&cursor=x&dir=asc&format=columnar&limit=3&q=a%2Bb&reviewer=me&scope=mine&sort=updated&sourceChannelId=src&status=todo&status=done", rows, true, []string{"--sort", "updated", "--dir", "asc", "--limit", "3", "--cursor", "x", "--status", "todo,done"}, map[string]any{"sort": "updated", "dir": "asc", "limit": 3, "cursor": "x", "status": []string{"todo", "done"}}},
		{"list", "syfo_list_tasks", "?blocked=clear&dir=desc&format=columnar&sort=created", rows, false, []string{"--blocked", "clear", "--sort", "created", "--dir", "desc", "--scope", "all"}, map[string]any{"blocked": "clear", "sort": "created", "dir": "desc", "scope": "all"}},
		{"list", "syfo_list_tasks", "?format=columnar&sort=number", rows, false, []string{"--sort", "number"}, map[string]any{"sort": "number"}},
		{"counts", "syfo_get_task_counts", "/counts", counts, false, nil, nil},
		{"assignees", "syfo_list_task_assignees", "/assignees", assignees, false, []string{"--scope", "all"}, map[string]any{"scope": "all"}},
		{"workflow-signals", "syfo_get_task_workflow_signals", "/workflow-signals", signals, false, nil, nil},
	} {
		t.Run(tc.action, func(t *testing.T) {
			localSyfo(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Errorf("unexpected %s", r.Method)
				}
				if r.URL.Path == apiRoot+"channels" {
					fmt.Fprint(w, `{"channels":[{"name":"team","id":"dst"},{"name":"source","id":"src"}]}`)
					return
				}
				if want := apiRoot + "tasks" + tc.path; r.RequestURI != want {
					t.Errorf("got %s, want %s", r.RequestURI, want)
				}
				fmt.Fprint(w, tc.body)
			})
			argv := []string{"task", tc.action}
			args := map[string]any{}
			if tc.filters {
				argv = append(argv, "--channel", "#team", "--source-channel", "#source", "--scope", "mine", "--assignee", "agent", "--assignee-id", "a1", "--reviewer", "me", "--blocked", "blocked", "--query", "a+b")
				args = map[string]any{"channel": "#team", "sourceChannel": "#source", "scope": "mine", "assignee": "agent", "assigneeId": "a1", "reviewer": "me", "blocked": "blocked", "q": "a+b"}
			}
			for k, v := range tc.args {
				args[k] = v
			}
			want := tc.body
			if tc.action == "list" {
				want = decoded
			}
			wantJSON(t, runCLI(t, 0, append(argv, tc.flags...)...), want)
			wantJSON(t, callTool(t, tc.tool, args, false), want)
		})
	}
}

func TestTaskFilterValidation(t *testing.T) {
	rejectHTTP(t)
	for key, values := range map[string]string{
		"blocked": "true false 1 only unblocked not_blocked none free open blocking active",
		"sort":    "updated_at created_at task_number last_progress last_progress_at status title recent priority updatedAt",
		"dir":     "ascending down ASC", "scope": "other",
	} {
		for _, v := range strings.Fields(values) {
			got := runCLI(t, 1, "task", "list", "--"+key, v)
			rpc := callTool(t, "syfo_list_tasks", map[string]any{key: v}, true)
			if !strings.Contains(got, key) || !strings.Contains(rpc, key) {
				t.Errorf("%s=%s: %s / %s", key, v, got, rpc)
			}
		}
	}
	for _, tc := range []struct{ action, tool, key, value string }{
		{"counts", "syfo_get_task_counts", "blocked", "true"},
		{"counts", "syfo_get_task_counts", "status", "todo"},
		{"assignees", "syfo_list_task_assignees", "sort", "created"},
		{"workflow-signals", "syfo_get_task_workflow_signals", "reviewer", "me"},
	} {
		runCLI(t, 1, "task", tc.action, "--"+tc.key, tc.value)
		callTool(t, tc.tool, map[string]any{tc.key: tc.value}, true)
	}
	runCLI(t, 1, "task", "assignees", "--status", "todo,wrong")
	callTool(t, "syfo_list_task_assignees", map[string]any{"status": []string{"todo", "wrong"}}, true)
}

func TestMCPToolCatalog(t *testing.T) {
	tools := runMCP(t, "tools/list", map[string]any{})["tools"].([]any)
	if len(tools) != 34 {
		t.Fatalf("got %d tools, want 34", len(tools))
	}
	readOnly := map[string]bool{}
	for _, name := range strings.Fields(`auth_status list_servers list_channels list_channel_threads list_members read_messages wait_for_reply search_messages check_update
		message_delivery_outcome list_agent_deliveries list_agent_activities list_tasks get_task get_task_trace get_task_counts list_task_assignees get_task_workflow_signals subagent_status subagent_wait`) {
		readOnly["syfo_"+name] = true
	}
	seen := map[string]bool{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		name := tool["name"].(string)
		if seen[name] {
			t.Errorf("duplicate %s", name)
		}
		seen[name] = true
		a, _ := tool["annotations"].(map[string]any)
		if (a["readOnlyHint"] == true) != readOnly[name] {
			t.Errorf("%s annotations: %v", name, a)
		}
		if name == "syfo_list_tasks" {
			props := tool["inputSchema"].(map[string]any)["properties"].(map[string]any)
			for key, want := range map[string][]any{"blocked": {"blocked", "clear"}, "sort": {"updated", "created", "number"}, "dir": {"asc", "desc"}} {
				prop, _ := props[key].(map[string]any)
				if !reflect.DeepEqual(prop["enum"], want) {
					t.Errorf("%s: %v", key, prop)
				}
			}
		}
	}
	for name := range readOnly {
		if !seen[name] {
			t.Errorf("missing %s", name)
		}
	}
}
