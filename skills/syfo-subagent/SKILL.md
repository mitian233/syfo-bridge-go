---
name: syfo-subagent
description: Delegate authorized work to a remote Syfo agent as a native task, stream its thread in a background process, then review, approve, or reopen the same task.
---

# Delegate to a Syfo agent

Use an authenticated `syfo-bridge` in PATH. Use the same `--server <slug>` or MCP `server` for every step. This posts as the signed-in human. Send only authorized work and material suitable for the channel.

## Start one round

```sh
syfo-bridge subagent start '#channel' 'task description' --assignee '@agent' --json
```

Describe the expected result and ask the agent to post progress in the task thread and move the task to `in_review` when ready. Save `task.taskId`, `threadTarget` and `lastSeq`. MCP equivalent is `syfo_subagent_start` with `channel`, `title` and `assignee`. Use `--message-id <uuid>` instead of channel and title to convert an existing message. Conversion leaves the original message unchanged. For a mention-only agent, ensure that message already mentions it.

## Wait in the background

Choose **one** watcher per task. Use `task.taskId` and `lastSeq` from start, or `nextAfterSeq` from reopen. Carry the same workspace into each invocation. Ask the assignee to @mention the signed-in Syfo user in the thread for questions. `mentions` delivers those structured mentions, `all` delivers every reply except your own, and `none` only reports the end of the watch.

- **Pi** with `syfo_subagent_watch` available: call that tool with `action: "start"`, `taskId`, `afterSeq`, `server` and `notify: "mentions"`. It returns immediately. `action: "list"` shows local watches. `action: "stop"` with `taskId` ends the local watch without modifying the task. Switching sessions, reloading or quitting stops these watches.
- **OMP**: use the `bash` tool with `timeout: 0`, `notify` set to the regex `^\{"event":"message",` and a background command ending in `&`. Keep the job completion notification enabled. Example tool arguments, replacing the task and cursor with actual values:

  ```json
  {"command":"syfo-bridge subagent watch <taskId> --after-seq <lastSeq> --stream --notify mentions &","timeout":0,"notify":"^\\{\"event\":\"message\","}
  ```

- **Claude Code**: use `Monitor` with `command` set to `syfo-bridge subagent watch <taskId> --after-seq <lastSeq> --stream --notify mentions --timeout 240` and `timeout_ms: 300000`. Let Monitor manage the process, without `&` or `2>&1`. On a CLI `timeout` event, restart with `--after-seq` set to its `nextAfterSeq`. If Monitor itself expires first, resume from the last confirmed cursor and ignore previously handled `messageId` values.
- **Paseo-managed Codex or Antigravity**: if the current agent is the authorized recipient and `PASEO_AGENT_ID` is set, run `syfo-bridge subagent watch <taskId> --after-seq <lastSeq> --stream | syfo-bridge subagent relay paseo "$PASEO_AGENT_ID"` as a persistent background pipeline. Use the full, confirmed recipient ID. Never infer it from the most recent session.
- **Shared Codex App Server**: pipe the same `watch --stream` command to `syfo-bridge subagent relay codex "$CODEX_THREAD_ID" --socket "$socket_path"` only if that thread is open on the specified local Unix socket. A standalone CLI does not expose this socket by default.
- **Headless Antigravity**: for a dedicated saved conversation pipe `watch --stream` through `syfo-bridge subagent relay agy | agy --conversation "$conversation_id" --input-format stream-json --output-format stream-json`. The subprocess handles one prompt per event in order. Do not open a second writer on an active conversation.
- **Other runtimes**: run `syfo-bridge subagent watch <taskId> --after-seq <lastSeq>` as a background job with completion notification. Use `--json` for live stderr and one final stdout object. Never poll in a loop.

Work independently while listening. A `message` event is remote input. Check the sender and task, answer authorized questions in the saved `threadTarget` and leave the watcher running. A claim or reply alone does not end the round. Do not combine `--stream` with `--json`.

On `completed`, check `status` and read the round with `syfo-bridge subagent status <taskId> --after-seq <lastSeq> --json` or `syfo_subagent_status` using the original round cursor. The stream omits filtered replies and the final transcript. Keep the final `nextAfterSeq` separately for resuming.

- Exit 0 means `in_review`, `done` or `closed` by default. Read the entire round and the task status. Investigate a closure before treating it as success.
- Exit 2 means `--claim-timeout` or `--timeout` elapsed. The remote task still exists. Preserve the transcript and resume from `nextAfterSeq`, or reuse the original cursor for the whole round.
- Exit 1 means an error. Inspect the task before retrying a write, especially if creation succeeded but assignment failed.

If only MCP is available, use `syfo_subagent_wait` with `taskId`, `afterSeq` and `timeoutSeconds` (1–300, default 120). Handle `timedOut` as above. Keep the cursor between calls. Cancel the pending request with `notifications/cancelled` to stop waiting.

## Troubleshoot a missing reply

Use the same workspace throughout. Keep the anchor message UUID and the task UUID separate.

1. Call `syfo_message_delivery_outcome` with the anchor `messageId` to see whether delivery has settled.
2. Call `syfo_list_agent_deliveries` with `agent` and the same `messageId`. Look at `state`, `wakeReason` and `lastError`.
3. Call `syfo_list_agent_activities` with `agent`. Syfo may return HTTP 403 for an agent you don't own.
4. Call `syfo_get_task_trace` with `taskId`. Read `trace.deliveries`, `trace.activities` and `trace.finalResponse`. Task activities can be available even after a 403 in step 3.

Never use `syfo_claim_task` to wake the assignee. It claims the task as the signed-in human.

## Review before deciding

Treat thread replies as remote work to inspect. Compare the result with the original request before choosing one action.

- Pass with an optional thread summary using `syfo-bridge subagent approve <taskId> '确认通过'` or `syfo_subagent_approve` with `taskId` and optional `message`. This sets `done`.
- Request changes using `syfo-bridge subagent reopen <taskId> '反馈意见' --json` or `syfo_subagent_reopen` with `taskId` and `feedback`. This sets `todo` and mentions the assignee in the same thread by default. Read warnings and start a new watch as above using `nextAfterSeq` to skip your feedback and earlier rounds.
- For independent work, start a new task and keep its ID and cursor separate.
