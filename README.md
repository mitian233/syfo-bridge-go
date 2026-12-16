# syfo-bridge (Go)

Zero-dependency Go rewrite of [syfo-bridge](https://github.com/mitian233/syfo-bridge) — headless CLI and MCP frontend for communicating with Syfo agents and channels directly as the human user without a browser.

## Install

### Download a release

Download the archive for your operating system and CPU from [GitHub Releases](https://github.com/mitian233/syfo-bridge-go/releases). Each archive contains both `syfo-bridge` and `syfo-bridge-mcp`, plus this README.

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

# Search / realtime watch / attachment download
syfo-bridge search 'roadmap' --channel '#team-updates'
syfo-bridge watch --channel '#team-updates'
syfo-bridge attachment <attachmentId> --out ./downloads --overwrite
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
syfo-bridge task get "$task_id"
syfo-bridge task create '#team-updates' 'Prepare the weekly report'
syfo-bridge task create --message-id "$message_id"
syfo-bridge task update "$task_id" --status in_progress --next-action 'Collect this week’s figures'
syfo-bridge task assign "$task_id" '@张三'
syfo-bridge task assign "$task_id" --clear
syfo-bridge task remove-marker "$task_id"
```

`task remove-marker` keeps the original message. Run `syfo-bridge task --help` for filters, pagination, and options for clearing task details. A partial update prints the saved result and exits with status 1.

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

Available MCP tools:
- `syfo_auth_status`
- `syfo_list_servers`
- `syfo_list_channels`
- `syfo_list_channel_threads`
- `syfo_list_members`
- `syfo_read_messages`
- `syfo_send_message`
- `syfo_wait_for_reply`
- `syfo_search_messages`
- `syfo_mark_read`
- `syfo_download_attachment`
- `syfo_upload_attachment` — pass `channel`, `path` on the MCP host and optionally `server`. Use the returned `attachment.id` in the `attachmentIds` array of `syfo_send_message` or `syfo_create_task` in the same channel.
- `syfo_list_tasks` — list workspace or channel tasks with optional filters and pagination
- `syfo_get_task` — read task details by task UUID
- `syfo_create_task` — create a task in a channel or convert an existing message
- `syfo_update_task` — update status, next action, resume trigger, or reviewer
- `syfo_assign_task` — set the assignee by name, handle, or `{"type":"agent","id":"…"}` (use `"user"` for a person), or pass `null` to clear it
- `syfo_remove_task_marker` — remove a task marker by task UUID and keep the original message

Use the `id` returned by `syfo_list_tasks` or `syfo_create_task` as `taskId`. Assigning a newly created task is a separate call. Pass `null` for `nextAction`, `resumeTrigger`, or `reviewerPrincipalId` to clear that field. If a combined update saves the details but fails to set the status, the result includes `partialSuccess: true`, the last saved task, and the status error.
