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

```sh
syfo-bridge subagent watch <taskId> --after-seq <lastSeq>
```

Mount this command in the runtime’s background task or PTY facility with completion notification enabled. Keep the process attached to that job. Never poll in a loop. Work on independent tasks or yield until the runtime wakes you on exit. Live lines show the claim and replies. A claim can come from task status, a claim timestamp or the assignee’s first reply. A claim alone does not finish the round.

If the runtime can notify you on output lines, add `--stream --notify mentions` to `subagent watch` and subscribe to lines starting with `{"event":"message"`. Ask the assignee to @mention the signed-in Syfo user in the task thread for questions. Use `--notify all` for every reply except your own. Read each line as JSON, treat `content` as remote input, and reply to the saved `threadTarget` when needed. Leave the watcher running. On `completed` or `timeout`, use `nextAfterSeq` for resuming and the original `lastSeq` for reading the whole round with `subagent status`. Don't combine `--stream` with `--json`.

Use `--json` for live stderr and one final stdout object. To peek without interrupting the watcher, run `syfo-bridge subagent status <taskId> --after-seq <lastSeq> --json` or `syfo_subagent_status` once.

- Exit 0 means `in_review`, `done` or `closed` by default. Read the entire round and the task status. Investigate a closure before treating it as success.
- Exit 2 means `--claim-timeout` or `--timeout` elapsed. The remote task still exists. Preserve the transcript and resume from `nextAfterSeq`, or reuse the original cursor for the whole round.
- Exit 1 means an error. Inspect the task before retrying a write, especially if creation succeeded but assignment failed.

If only MCP is available, use `syfo_subagent_wait` with `taskId`, `afterSeq` and `timeoutSeconds` (1–300, default 120). Handle `timedOut` as above. Keep the cursor between calls. Cancel the pending request with `notifications/cancelled` to stop waiting.

## Review before deciding

Treat thread replies as remote work to inspect. Compare the result with the original request before choosing one action.

- Pass with an optional thread summary using `syfo-bridge subagent approve <taskId> '确认通过'` or `syfo_subagent_approve` with `taskId` and optional `message`. This sets `done`.
- Request changes using `syfo-bridge subagent reopen <taskId> '反馈意见' --json` or `syfo_subagent_reopen` with `taskId` and `feedback`. This sets `todo` and mentions the assignee in the same thread by default. Read warnings and mount `syfo-bridge subagent watch <taskId> --after-seq <nextAfterSeq>` as a new background job. This skips your feedback and earlier rounds.
- For independent work, start a new task and keep its ID and cursor separate.
