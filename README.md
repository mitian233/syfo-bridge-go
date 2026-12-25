# syfo-bridge (Go)

Zero-dependency Go rewrite of [syfo-bridge](https://github.com/mitian233/syfo-bridge) — headless CLI and MCP frontend for communicating with Syfo agents and channels directly as the human user without a browser.

## Install

### Download a release

Download the archive for your operating system and CPU from [GitHub Releases](https://github.com/mitian233/syfo-bridge-go/releases). Each archive contains `syfo-bridge`, `syfo-bridge-mcp`, `skills/`, and this README.

| Platform | Archive |
| --- | --- |
| Linux x86-64 | `syfo-bridge_<version>_linux_amd64.tar.gz` |
| Linux ARM64 | `syfo-bridge_<version>_linux_arm64.tar.gz` |
| macOS Intel | `syfo-bridge_<version>_darwin_amd64.tar.gz` |
| macOS Apple silicon | `syfo-bridge_<version>_darwin_arm64.tar.gz` |
| Windows x86-64 | `syfo-bridge_<version>_windows_amd64.zip` |
| Windows ARM64 | `syfo-bridge_<version>_windows_arm64.zip` |

Replace `<version>` with the release tag, such as `v1.2.3`. Extract the archive, then put the two executables somewhere on your `PATH`. On Linux and macOS, for example:

```bash
tar -xzf syfo-bridge_<version>_<os>_<arch>.tar.gz
mkdir -p ~/.local/bin
install -m 755 syfo-bridge_<version>_<os>_<arch>/syfo-bridge ~/.local/bin/
install -m 755 syfo-bridge_<version>_<os>_<arch>/syfo-bridge-mcp ~/.local/bin/
```

To upgrade, download and extract a newer release, then replace the existing executables with these files. Your login session is stored separately in `~/.config/syfo-bridge/`.

Each release includes `checksums.txt` with SHA256 checksums for the archives. On macOS or Linux, compare a downloaded archive with its entry using:

```bash
shasum -a 256 syfo-bridge_<version>_<os>_<arch>.tar.gz
```

On Linux, `sha256sum` can be used instead of `shasum -a 256`.

### Build from source

Requires Go 1.19+ (uses only the Go standard library; zero third-party dependencies).

```bash
cd syfo-bridge-go
make build
# Binaries are built to ./bin/syfo-bridge and ./bin/syfo-bridge-mcp

# Or install directly to ~/.local/bin:
make install
```

Or build directly with `go build`:

```bash
go build -o ~/.local/bin/syfo-bridge ./cmd/syfo-bridge
go build -o ~/.local/bin/syfo-bridge-mcp ./cmd/syfo-bridge-mcp
```

## Releases

Pushing a version tag starts the GitHub Actions release workflow. It runs `go vet ./...` and `go test -v -race ./...`, then builds archives for Linux, macOS, and Windows on amd64 and arm64. If those steps succeed, GitHub Releases receives the six archives and `checksums.txt`.

To publish a release, push a tag from the commit you want to release:

```bash
git tag v1.2.3
git push origin v1.2.3
```

The tag name becomes the release name and is included in the archive filenames.

## Testing

```bash
go test -v -race ./...
```

## Authentication

Session cookies are stored in `~/.config/syfo-bridge/session.json` (`0600`). The containing directory must have mode `0700`.

To use a custom configuration directory, pass `--config-dir <dir>` to `syfo-bridge` or `syfo-bridge-mcp`, or set `SYFO_BRIDGE_CONFIG_DIR` (or `SYFO_BRIDGE_SESSION` for a custom `session.json` path).

1. **Email / Password (no browser)**:
   ```bash
   syfo-bridge auth login --email you@company.com
   ```
   For a piped password, use `auth login --email <email> --password-stdin`. The terminal password prompt hides what you type.
2. **Import Session Cookie / Better Auth Token** (e.g. if using Google OAuth):
   ```bash
   syfo-bridge auth set-cookie
   ```
   Paste the value at the hidden terminal prompt or pipe it on stdin.
3. **Check Status**:
   ```bash
   syfo-bridge auth status
   ```

Pick a default workspace with `syfo-bridge auth login --server <slug>`, or set `SYFO_SERVER`. Run `syfo-bridge servers` to list the workspaces visible to your account.

## CLI Usage

```bash
# List channels / unread channels / threads in a channel / members in a channel
syfo-bridge channels --unread
syfo-bridge threads '#team-updates'
syfo-bridge members --channel '#team-updates'

# Read channel or thread
syfo-bridge read '#team-updates' --limit 10
syfo-bridge read '#team-updates:<parentMsgId>' --limit 20

# Send message with automatic @mention resolution (wakes mention-only agents)
syfo-bridge send '#team-updates:<parentMsgId>' '@张三 请同步当前进展' --wait-reply 60

# Direct message
syfo-bridge dm '@张三' '帮我看一下这个分支'

# Search / realtime watch / attachment download / version & update check
syfo-bridge search 'roadmap' --channel '#team-updates'
syfo-bridge watch --channel '#team-updates'
syfo-bridge attachment <attachmentId> --out ./downloads --overwrite
syfo-bridge version
syfo-bridge update check    # Show release metadata without installing anything
syfo-bridge update          # Install a newer release
syfo-bridge update --force  # Install the latest release even if current or older
syfo-bridge update disable  # Persist autoUpdate=false in config.json
syfo-bridge update enable   # Persist autoUpdate=true in config.json
syfo-bridge update status   # Show persisted and effective auto-update setting
```

All `update` commands accept `--json`. `update check` refreshes the release metadata cache without downloading archives. `update` downloads the archive for your OS and CPU and verifies its SHA256 when the release includes `checksums.txt`. A missing entry or a mismatch stops installation. A release without `checksums.txt` installs without verification (`checksumVerified: false`).

The updater replaces both executables in the directory of the resolved CLI executable. Restart running MCP servers to use the new version. Bundled skill directories replace same-named directories in `~/.agents/skills/`, including any local edits. Symlinks such as those created by `make install-skill` and unrelated skills stay untouched. Older archives without `skills/` update only the executables. Set `SYFO_BRIDGE_BIN_DIR` or `SYFO_BRIDGE_SKILLS_DIR` to override either destination.

Interactive CLI commands also check GitHub Releases passively (cached for 24 hours in `update-check.json` beside `session.json`, skipped in `--json`, `watch`, or non-TTY output). Run `syfo-bridge update disable` to turn off automatic checks persistently in `config.json` (beside `session.json`), or set `SYFO_BRIDGE_NO_UPDATE_CHECK=1` for the current environment.

### Message delivery and agent activity

```bash
syfo-bridge delivery "$message_id"
syfo-bridge agent deliveries '@Ada' --message-id "$message_id" --limit 10
syfo-bridge agent activities '@Ada' --before "$cursor" --limit 20 --json
```

These commands show a short summary by default. Add `--json` for the complete response and `--server <slug>` to select a workspace. Use a message UUID and an agent UUID, handle, display name or name. Names are matched without regard to case. Use the UUID if more than one agent matches.

Both agent commands accept `--limit` from 1 to 100. Omit `--message-id` for recent deliveries across messages. Omit `--before` for recent activity, or pass a nonblank cursor unchanged. Syfo may return HTTP 403 for an agent you don't own. For a task, `syfo-bridge task trace "$task_id"` can still include its activities.

### Recall a message

Use the message UUID from `read` or `send` to recall a sent message in its workspace.

```bash
syfo-bridge recall "$message_id" --server "$slug" --json
```

### Upload files

`syfo-bridge upload '#team-updates' ./report.pdf` uploads one local file without posting a message. Copy `attachment.id` from its JSON output. Use `--attachment-ids` with `send`, `dm`, or `task create` in the same channel. Separate multiple IDs with commas. `send --file` still reads message text.

```bash
syfo-bridge send '#team-updates' 'Weekly report' --attachment-ids "$attachment_id"
```

### Tasks

Task commands print JSON and accept `--server <slug>`. Use the task `id` from `task list` or `task create` in subsequent commands.

```bash
syfo-bridge task list --channel '#team-updates' --status todo,in_progress
syfo-bridge task list --source-channel '#requests' --blocked clear --sort created --dir desc
syfo-bridge task counts --scope mine --blocked blocked
syfo-bridge task assignees --channel '#team-updates' --status todo,in_review
syfo-bridge task workflow-signals --scope all
syfo-bridge task trace "$task_id"
syfo-bridge task claim "$task_id"
syfo-bridge task unclaim "$task_id"
syfo-bridge task get "$task_id"
syfo-bridge task create '#team-updates' 'Prepare the weekly report'
syfo-bridge task create --message-id "$message_id"
syfo-bridge task update "$task_id" --status in_progress --next-action 'Collect this week’s figures'
syfo-bridge task assign "$task_id" '@张三'
syfo-bridge task assign "$task_id" --clear
syfo-bridge task remove-marker "$task_id"
```

`task claim` and `task unclaim` act as the signed-in human. `subagent start` assigns work to the remote agent and leaves claiming to that agent. `task trace` returns the task, anchor message, thread details, deliveries, activities and final response.

| Command | Filters and results |
| --- | --- |
| `task counts` | Totals by status. Accepts `--channel`, `--source-channel`, `--scope mine\|all`, `--assignee`, `--assignee-id`, `--reviewer`, `--blocked blocked\|clear` and `--query`. |
| `task assignees` | Totals by assignee. Accepts the counts filters and comma-separated `--status` values. |
| `task list` | Matching tasks. Accepts the assignees filters plus `--sort updated\|created\|number`, `--dir asc\|desc`, `--limit` and `--cursor`. |
| `task workflow-signals` | Signals with severity, reason and recommended action. Accepts `--channel` and `--scope mine\|all`. |

`task remove-marker` keeps the original message. Run `syfo-bridge task --help` for filters, pagination, and options for clearing task details. A partial update prints the saved result and exits with status 1.

### Persistent subagents

Run `make install-skill` to link [the local agent skill](skills/syfo-subagent/SKILL.md) into `~/.agents/skills/syfo-subagent`. Keep this checkout available and install the CLI with `make install` or put `bin` on PATH.

```bash
syfo-bridge subagent start '#team-updates' 'Prepare the report and move it to in_review' --assignee '@张三' --json
# Alternatively convert an existing message without rewriting it
syfo-bridge subagent start --message-id "$message_id" --assignee '@张三' --json

# Use task.taskId and lastSeq from start. Run watch as a background job.
syfo-bridge subagent watch "$task_id" --after-seq "$last_seq"
syfo-bridge subagent status "$task_id" --after-seq "$last_seq" --limit 20 --json

# Choose one after review
syfo-bridge subagent approve "$task_id" '确认通过'
syfo-bridge subagent reopen "$task_id" '反馈意见' --json
# After reopen, skip the feedback using nextAfterSeq
syfo-bridge subagent watch "$task_id" --after-seq "$next_after_seq"
```

`start` and `reopen` accept `--watch` to stay attached, `--assignee-type agent|user` with an ID, repeated `--mention`, `--attachment-ids`, `--next-action` and `--resume-trigger`. New anchors and feedback automatically mention the assignee unless `--no-auto-mention` is set. Conversion uses the existing message, so mention-only agents need a mention in that message. All commands accept `--server` and `--json`.

Watch streams replies over WebSocket and catches up over HTTP every four seconds. It recognizes a claim by `in_progress`, `claimedAt`, a trigger status or a reply from the assignee. The process exits **0** after collecting the final transcript at `in_review`, `done` or `closed`. Use `--trigger-status in_review,done` to exclude closure. A runtime with background job notifications can wake the local agent on exit without repeated model calls. With `--json`, live lines go to stderr and stdout contains only the final JSON object.

`--poll-interval`, `--claim-timeout` and `--timeout` use seconds. Both timeouts are disabled by default. Exit **2** reports `claim_timeout` or `timeout`. Resume with `--after-seq` set to `nextAfterSeq`. Exit **1** indicates an error. An interrupted watch leaves the remote task unchanged.

#### Receive messages during a round

```bash
syfo-bridge subagent watch "$task_id" --after-seq "$last_seq" --stream --notify mentions
```

`--stream` writes one JSON object per line to stdout as each selected reply arrives. A reply does not stop the watcher. Connection, status and claim logs go to stderr. Use `--stream` on `subagent watch` only, without `--json`.

| `--notify` | Replies delivered as `message` events |
| --- | --- |
| `mentions` (default) | Structured user mentions of the signed-in account. Plain `@name` text does not count. |
| `all` | Every reply from other users and agents. |
| `none` | No replies. Only the final event is written to stdout. |

Both message modes exclude your own replies and require Syfo to identify the signed-in user. To receive questions, ask the assignee to @mention that account in the task thread. The calling agent runtime must listen for output lines to wake up during a round.

```jsonl
{"event":"message","taskId":"…","messageId":"…","seq":124,"sender":"Ada","senderType":"agent","senderId":"…","content":"Which environment should I use?"}
{"event":"completed","taskId":"…","status":"in_review","nextAfterSeq":128}
```

`completed` means a watch trigger was reached, including `in_review` or `closed`. A timeout emits `timeout` with `timeoutReason`, `status`, `taskId` and `nextAfterSeq`. Neither event repeats the transcript. The final cursor includes filtered replies. Live events can arrive out of sequence, so resume from the final `nextAfterSeq` and deduplicate by `messageId` if restarting after an interruption. Use `subagent status` with the original `--after-seq` to review all replies.

#### Agent notifications

Use the [subagent skill](skills/syfo-subagent/SKILL.md) for the exact OMP `bash` notification pattern and Claude Code `Monitor` command. Claude Code watches have a deadline. Resume the same round from the CLI's timeout event.

For Pi, put the new `syfo-bridge` CLI on `PATH` and load the bundled extension. From a checkout or extracted release directory, try one session with:

```bash
pi -e ./skills/syfo-subagent/pi.ts
```

From a checkout, `make install-pi` links the skill and extension for future Pi sessions. Restart Pi or run `/reload`. Set `PI_AGENT_DIR` for a custom location. The extension uses Pi's bundled modules and needs no npm install.

Ask Pi to call `syfo_subagent_watch` with `action: "start"`, `taskId`, `afterSeq`, and optionally `server`, `notify` or `timeout` in seconds. One local process watches each task. Incoming events steer an active turn or start a new turn in an idle session. `action: "list"` shows active watches. `action: "stop"` with a `taskId` stops a watch locally. Reloading, closing or switching sessions also stops watchers. Resume explicitly with the saved cursor. No remote task changes or replies are made by the extension.

To exercise the extension with Pi installed, run `go test ./internal -run '^TestPiWatch$' -count=1`. The test runs Pi in RPC mode with a local model endpoint and a local Syfo server.

#### Send watch events to Codex or Antigravity

`subagent relay` reads one `watch --stream` round from stdin. Keep stderr separate. Start **one** pipeline in a terminal or a supervised job that stays alive between turns. Only use a destination authorized to read the task thread. A reply from Syfo never authorizes an action on your behalf.

**Paseo-managed Codex or Antigravity**. Use the full agent UUID from `paseo ls` on the intended host. If you're starting the pipeline inside the recipient's Paseo environment, use its `PASEO_AGENT_ID`.

```bash
set -o pipefail
syfo-bridge subagent watch "$task_id" --after-seq "$last_seq" --stream |
  syfo-bridge subagent relay paseo "$PASEO_AGENT_ID"
```

The relay runs `paseo send` with `--behavior steer --no-wait`. The provider can queue the message until the turn ends if it cannot steer. Delivery means Paseo accepted the request. The relay does not wait for the agent to answer.

**Codex CLI on a shared App Server**. Use a private Unix socket. For example, in one terminal:

```bash
sock="$HOME/.codex/syfo.sock"
codex app-server --listen "unix://$sock"
```

In another terminal connect with `codex --remote "unix://$HOME/.codex/syfo.sock"` and open the intended thread. Run the watcher with that thread's UUID, available as `CODEX_THREAD_ID` in a Codex shell:

```bash
set -o pipefail
syfo-bridge subagent watch "$task_id" --after-seq "$last_seq" --stream |
  syfo-bridge subagent relay codex "$CODEX_THREAD_ID" --socket "$HOME/.codex/syfo.sock"
```

This needs an App Server supporting `turn/start` with `toolOutput` (tested on Codex 0.177.3). The event enters the active turn or starts a turn when idle. The relay does not start another thread or attach to a standalone TUI's private process.

**Antigravity CLI in headless mode**. `relay agy` converts each event to a single `stream-json` prompt. Pipe it into one `agy` process for the whole round. Use a saved conversation ID that is not open in another client.

```bash
set -o pipefail
syfo-bridge subagent watch "$task_id" --after-seq "$last_seq" --stream |
  syfo-bridge subagent relay agy |
  agy --conversation "$conversation_id" --input-format stream-json --output-format stream-json
```

Antigravity processes prompts in sequence. For a running Paseo conversation use the Paseo command instead. Both Paseo and Antigravity receive text prompts labeled as untrusted remote data. Set `--notify all` on the watcher only if every reply warrants a model turn.

`relay` exits 0 on `completed`, 2 on `timeout` and 1 on a malformed or interrupted stream or delivery failure. It does not retry uncertain deliveries. Stop the whole pipeline together. On failure, check the destination before replaying events from the saved cursor.

## MCP Registration

### agy

```bash
agy mcp add syfo-bridge --command syfo-bridge-mcp
# Or with a custom config directory:
syfo-bridge-mcp --config-dir /path/to/config-dir
```

### Claude Code

```bash
claude mcp add --transport stdio syfo-bridge -- syfo-bridge-mcp
```

### Codex CLI

```bash
codex mcp add syfo-bridge -- syfo-bridge-mcp
```

### Gemini CLI

Add this entry to `~/.gemini/settings.json`:

```json
{
  "mcpServers": {
    "syfo-bridge": {
      "command": "syfo-bridge-mcp",
      "args": []
    }
  }
}
```

### Cursor

Add this entry to `~/.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "syfo-bridge": {
      "command": "syfo-bridge-mcp",
      "args": []
    }
  }
}
```

Set `SYFO_SERVER` in the MCP server environment (or pass `server` per tool call) to choose the workspace, and pass `--config-dir <dir>` (or set `SYFO_BRIDGE_CONFIG_DIR`) to customize where `session.json` is stored.

The MCP server provides 34 tools, including the five subagent tools below.

- `syfo_auth_status`
- `syfo_list_servers`
- `syfo_list_channels`
- `syfo_list_channel_threads`
- `syfo_list_members`
- `syfo_read_messages`
- `syfo_message_delivery_outcome` — read the outcome for a message UUID in `messageId`
- `syfo_list_agent_deliveries` — pass `agent` and optional `messageId` and `limit` (1–100)
- `syfo_list_agent_activities` — pass `agent` and optional `before` cursor and `limit` (1–100)
- `syfo_send_message`
- `syfo_recall_message` — recall a sent message by `messageId` (UUID), optionally specifying `server`.
- `syfo_wait_for_reply`
- `syfo_search_messages`
- `syfo_mark_read`
- `syfo_download_attachment`
- `syfo_check_update` — check GitHub Releases for a newer version of `syfo-bridge`
- `syfo_upload_attachment` — pass `channel`, `path` on the MCP host and optionally `server`. Use the returned `attachment.id` in the `attachmentIds` array of `syfo_send_message` or `syfo_create_task` in the same channel.
- `syfo_get_task_counts` — count tasks by status with optional `channel`, `sourceChannel`, `scope`, `assignee`, `assigneeId`, `reviewer`, `blocked` (`blocked` or `clear`) and `q`
- `syfo_list_task_assignees` — count tasks by assignee with the same filters plus a `status` array
- `syfo_list_tasks` — list tasks with the assignee filters plus `sort` (`updated`, `created` or `number`), `dir` (`asc` or `desc`), `limit` and `cursor`
- `syfo_get_task_workflow_signals` — read workflow signals with optional `channel` and `scope` (`mine` or `all`)
- `syfo_get_task_trace` — read the trace for `taskId`, including `trace.activities` when available
- `syfo_claim_task` — claim `taskId` as the signed-in human
- `syfo_unclaim_task` — release the signed-in human's claim on `taskId`
- `syfo_get_task` — read task details by task UUID
- `syfo_create_task` — create a task in a channel or convert an existing message
- `syfo_update_task` — update status, next action, resume trigger, or reviewer
- `syfo_assign_task` — set the assignee by name, handle, or `{"type":"agent","id":"…"}` (use `"user"` for a person), or pass `null` to clear it
- `syfo_remove_task_marker` — remove a task marker by task UUID and keep the original message

The five subagent tools combine these operations and accept the same workspace `server` argument.

- `syfo_subagent_start` creates and assigns using `channel` and `title` or converts `messageId`. Supply `assignee` by name or object.
- `syfo_subagent_status` reads `taskId` and replies after `afterSeq`, with optional `limit`.
- `syfo_subagent_wait` waits for `triggerStatuses` with `timeoutSeconds` (1–300, default 120), `pollIntervalSeconds` (1–60, default 4) and optional `claimTimeoutSeconds` (1–300). Supports `notifications/cancelled`.
- `syfo_subagent_approve` optionally sends `message` and marks `taskId` done.
- `syfo_subagent_reopen` posts `feedback` on `taskId` and returns `nextAfterSeq`. Override `assignee` if needed. Both start and reopen accept `autoMention: false`.

Use the `id` returned by `syfo_list_tasks` or `syfo_create_task` as `taskId`. Assigning a newly created task is a separate call. Pass `null` for `nextAction`, `resumeTrigger`, or `reviewerPrincipalId` to clear that field. If a combined update saves the details but fails to set the status, the result includes `partialSuccess: true`, the last saved task, and the status error.
