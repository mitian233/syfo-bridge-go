package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/mentions"
	"github.com/mitian233/syfo-bridge-go/internal/realtime"
	"github.com/mitian233/syfo-bridge-go/internal/service"
	"github.com/mitian233/syfo-bridge-go/internal/session"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
)

const helpText = `syfo-bridge - Headless CLI for Syfo (human session, no browser required)

Usage:
  syfo-bridge auth status [--json]
  syfo-bridge auth login [--email <email>] [--password-stdin] [--server <slug>] [--json]
  syfo-bridge auth set-cookie [--cookie <value>] [--server <slug>] [--json]
  syfo-bridge auth logout [--json]

  syfo-bridge servers [--json]
  syfo-bridge channels [--server <slug>] [--threads] [--unread] [--query <q>] [--json]
  syfo-bridge threads <channelTarget> [--limit 30] [--cursor <cursor>] [--server <slug>] [--json]
  syfo-bridge members [--channel <target>] [--server <slug>] [--agents | --humans] [--query <q>] [--json]

  syfo-bridge read <target> [--limit 20] [--before-seq N] [--after-seq N] [--server <slug>] [--json]
  syfo-bridge send <target> [text] [--attachment-ids <id,...>] [--file <path|->] [--mention <name>...] [--reply-to <msgId>] [--send-key <key>] [--wait-reply <sec>] [--wait-sender <name>] [--server <slug>] [--json]
  syfo-bridge dm <agentOrUser> [text] [--attachment-ids <id,...>] [--limit 20] [--send-key <key>] [--wait-sender <name>] [--wait-reply <sec>] [--server <slug>] [--json]
  syfo-bridge search <query> [--channel <target>] [--limit 20] [--offset N] [--server <slug>] [--json]
  syfo-bridge watch [--target <target> | --channel <target>] [--server <slug>] [--json]
  syfo-bridge attachment <attachmentId> [--out <path>] [--overwrite] [--json]
  syfo-bridge recall <messageId> [--server <slug>] [--json]
  syfo-bridge delivery <messageId> [--server <slug>] [--json]
  syfo-bridge agent deliveries <agent> [--message-id <uuid>] [--limit N] [--server <slug>] [--json]
  syfo-bridge agent activities <agent> [--before <cursor>] [--limit N] [--server <slug>] [--json]
  syfo-bridge upload <channel> <path> [--server <slug>] [--json]
  syfo-bridge version [--json]
  syfo-bridge update [--force] [--json]
  syfo-bridge update check [--json]
  syfo-bridge update enable|disable|status [--json]

  syfo-bridge task list [filters] [--status <status,...>] [--sort updated|created|number] [--dir asc|desc] [--limit N] [--cursor <cursor>]
  syfo-bridge task counts [filters]
  syfo-bridge task assignees [filters] [--status <status,...>]
  Filters for list, counts and assignees: [--channel <target>] [--source-channel <target>] [--scope mine|all]
    [--assignee <filter>] [--assignee-id <id>] [--reviewer <filter>] [--blocked blocked|clear] [--query <q>]
  syfo-bridge task workflow-signals [--channel <target>] [--scope mine|all]
  syfo-bridge task claim <taskId>
  syfo-bridge task unclaim <taskId>
  syfo-bridge task trace <taskId>
  syfo-bridge task get <taskId>
  syfo-bridge task create <channel> <title> [--mention <name>...] [--attachment-ids <id,...>] [--artifact-references <json>]
  syfo-bridge task create --message-id <id>
  syfo-bridge task update <taskId> [--status <status>] [--next-action <text> | --clear-next-action] [--resume-trigger <text> | --clear-resume-trigger] [--reviewer-principal-id <id> | --clear-reviewer-principal-id]
  syfo-bridge task assign <taskId> <nameOrId> [--type user|agent]
  syfo-bridge task assign <taskId> --clear
  syfo-bridge task remove-marker <taskId>
  Task commands print JSON and accept --server <slug>.

  syfo-bridge subagent start <channel> <title> --assignee <nameOrId> [options]
  syfo-bridge subagent start --message-id <uuid> --assignee <nameOrId> [options]
  syfo-bridge subagent watch <taskId> [--after-seq N] [--stream [--notify mentions|all|none]] [watch options]
  syfo-bridge subagent relay codex <threadId> --socket <path>
  syfo-bridge subagent relay paseo <agentId>
  syfo-bridge subagent relay agy
  syfo-bridge subagent status <taskId> [--after-seq N] [--limit N]
  syfo-bridge subagent approve <taskId> [message] [--mention <name>...] [--attachment-ids <id,...>]
  syfo-bridge subagent reopen <taskId> <feedback> [options]
  Start and reopen options: --assignee-type agent|user --mention <name>... --attachment-ids <id,...>
    --next-action <text> --resume-trigger <text> --no-auto-mention --watch
  Start also accepts --artifact-references <json> and --reviewer-principal-id <id>.
  Watch options: --trigger-status <status,...> --poll-interval <sec> --claim-timeout <sec> --timeout <sec>
  Watch --stream emits one JSON event per line instead of --json. Default: notify on mentions of you.
  Relay reads watch --stream from stdin. The agy formatter writes stream-json prompts to stdout.
  Other subagent commands accept --server <slug> and --json. Watch exits 0 on trigger, 2 on timeout.

Global options:
  --config-dir <dir>                  Configuration directory containing session.json
  --version, -v                       Print syfo-bridge version and exit

Use -- to end options. --password-stdin requires --email.

Targets:
  #channel-name                       Channel by name
  <channelUuid>                       Channel by UUID
  #channel-name:<parentMsgId>         Thread replies for a parent message
  thread:<parentMsgId>                Thread shorthand
  dm:@name                            Direct message with agent or human

Environment:
  SYFO_BASE_URL                Default https://app.syfo.ai
  SYFO_WS_URL                  Default wss://gateway.syfo.ai
  SYFO_SERVER                  Override the default workspace slug
  SYFO_BRIDGE_CONFIG_DIR       Custom configuration directory (default ~/.config/syfo-bridge)
  SYFO_BRIDGE_SESSION          Custom path to session.json
  SYFO_BRIDGE_COOKIE           Override session Cookie header directly
  SYFO_BRIDGE_NO_UPDATE_CHECK  Set to 1/true to disable passive update notices
  SYFO_BRIDGE_UPDATE_REPO      Override GitHub owner/repo for updates (default mitian233/syfo-bridge-go)
  SYFO_BRIDGE_BIN_DIR          Install updates here (default: directory of the resolved executable)
  SYFO_BRIDGE_SKILLS_DIR       Install bundled skills here (default: ~/.agents/skills)
`

const maxSafeInt = int64(9007199254740991)

var (
	commandFlags = map[string][]string{
		"auth status":      {},
		"auth login":       {"email", "password", "password-stdin", "server"},
		"auth set-cookie":  {"cookie", "server"},
		"auth logout":      {},
		"servers":          {},
		"channels":         {"server", "threads", "unread", "query"},
		"threads":          {"server", "limit", "cursor"},
		"members":          {"server", "channel", "agents", "humans", "query"},
		"read":             {"server", "limit", "before-seq", "after-seq"},
		"send":             {"server", "file", "mention", "reply-to", "send-key", "wait-reply", "wait-sender", "attachment-ids"},
		"dm":               {"server", "limit", "send-key", "wait-reply", "wait-sender", "attachment-ids"},
		"search":           {"server", "channel", "limit", "offset"},
		"watch":            {"server", "target", "channel"},
		"attachment":       {"out", "overwrite"},
		"recall":           {"server"},
		"delivery":         {"server"},
		"agent deliveries": {"server", "message-id", "limit"},
		"agent activities": {"server", "before", "limit"},
		"upload":           {"server"},
		"version":          {},
		"update":           {"force"},
		"update check":     {},
		"update enable":    {},
		"update disable":   {},
		"update status":    {},
		"task list":        {"server", "channel", "source-channel", "status", "scope", "assignee", "assignee-id", "reviewer", "blocked", "query", "sort", "dir", "limit", "cursor"},
		"task counts":      {"server", "channel", "source-channel", "scope", "assignee", "assignee-id", "reviewer", "blocked", "query"},
		"task assignees":   {"server", "channel", "source-channel", "status", "scope", "assignee", "assignee-id", "reviewer", "blocked", "query"},

		"task workflow-signals": {"server", "channel", "scope"},
		"task claim":            {"server"},
		"task unclaim":          {"server"},
		"task trace":            {"server"},

		"task get":           {"server"},
		"task create":        {"server", "message-id", "mention", "attachment-ids", "artifact-references"},
		"task update":        {"server", "status", "next-action", "resume-trigger", "reviewer-principal-id", "clear-next-action", "clear-resume-trigger", "clear-reviewer-principal-id"},
		"task assign":        {"server", "type", "clear"},
		"task remove-marker": {"server"},
		"subagent start":     {"server", "message-id", "assignee", "assignee-type", "mention", "attachment-ids", "artifact-references", "next-action", "resume-trigger", "reviewer-principal-id", "no-auto-mention", "watch", "trigger-status", "poll-interval", "claim-timeout", "timeout"},
		"subagent reopen":    {"server", "assignee", "assignee-type", "mention", "attachment-ids", "next-action", "resume-trigger", "no-auto-mention", "watch", "trigger-status", "poll-interval", "claim-timeout", "timeout"},
		"subagent approve":   {"server", "mention", "attachment-ids"},
		"subagent status":    {"server", "after-seq", "limit"},
		"subagent watch":     {"server", "after-seq", "trigger-status", "poll-interval", "claim-timeout", "timeout", "stream", "notify"},
		"subagent relay":     {"socket"},
	}

	boolFlags = map[string]bool{
		"force":                       true,
		"json":                        true,
		"help":                        true,
		"version":                     true,
		"threads":                     true,
		"unread":                      true,
		"agents":                      true,
		"humans":                      true,
		"password-stdin":              true,
		"overwrite":                   true,
		"clear":                       true,
		"clear-next-action":           true,
		"clear-resume-trigger":        true,
		"clear-reviewer-principal-id": true,
		"no-auto-mention":             true,
		"watch":                       true,
		"stream":                      true,
	}

	numericFlags = map[string][2]int64{
		"limit":         {1, 100},
		"wait-reply":    {0, 300},
		"before-seq":    {0, maxSafeInt},
		"after-seq":     {0, maxSafeInt},
		"offset":        {0, maxSafeInt},
		"poll-interval": {1, 9223372036},
		"claim-timeout": {0, 9223372036},
		"timeout":       {0, 9223372036},
	}

	shortOptRe = regexp.MustCompile(`^-[A-Za-z]`)
	flagLikeRe = regexp.MustCompile(`^(?:--|-[A-Za-z])`)
	intStrRe   = regexp.MustCompile(`^-?\d+$`)
	wsCollapse = regexp.MustCompile(`\s+`)
)

func knownFlags() map[string]bool {
	m := map[string]bool{
		"config-dir": true,
	}
	for k := range boolFlags {
		m[k] = true
	}
	for _, list := range commandFlags {
		for _, k := range list {
			m[k] = true
		}
	}
	return m
}

type parsedArgs struct {
	positionals []string
	bools       map[string]bool
	strings     map[string]string
	ints        map[string]int64
	mentions    []string
}

func parseArgs(argv []string) (*parsedArgs, error) {
	known := knownFlags()
	out := &parsedArgs{
		bools:   make(map[string]bool),
		strings: make(map[string]string),
		ints:    make(map[string]int64),
	}

	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			out.positionals = append(out.positionals, argv[i+1:]...)
			break
		}
		if arg == "-h" {
			out.bools["help"] = true
			continue
		}
		if arg == "-v" {
			out.bools["version"] = true
			continue
		}
		if !strings.HasPrefix(arg, "--") {
			if shortOptRe.MatchString(arg) {
				return nil, fmt.Errorf("Unknown option %s", arg)
			}
			out.positionals = append(out.positionals, arg)
			continue
		}

		eq := strings.IndexByte(arg, '=')
		var key string
		var hasEqVal bool
		var rawVal string
		if eq < 0 {
			key = arg[2:]
		} else {
			key = arg[2:eq]
			rawVal = arg[eq+1:]
			hasEqVal = true
		}
		if !known[key] {
			return nil, fmt.Errorf("Unknown flag --%s", key)
		}
		if boolFlags[key] {
			if hasEqVal && rawVal != "true" && rawVal != "false" {
				return nil, fmt.Errorf("Flag --%s expects true or false", key)
			}
			out.bools[key] = !hasEqVal || rawVal != "false"
			continue
		}
		if !hasEqVal {
			if i+1 >= len(argv) || flagLikeRe.MatchString(argv[i+1]) {
				return nil, fmt.Errorf("Flag --%s requires a value", key)
			}
			rawVal = argv[i+1]
			i++
		}
		if bounds, isNum := numericFlags[key]; isNum {
			if !intStrRe.MatchString(rawVal) {
				return nil, fmt.Errorf("Flag --%s requires an integer from %d to %d", key, bounds[0], bounds[1])
			}
			n, err := strconv.ParseInt(rawVal, 10, 64)
			if err != nil || n < bounds[0] || n > bounds[1] {
				return nil, fmt.Errorf("Flag --%s requires an integer from %d to %d", key, bounds[0], bounds[1])
			}
			out.ints[key] = n
			continue
		}
		if strings.TrimSpace(rawVal) == "" {
			return nil, fmt.Errorf("Flag --%s requires a nonempty value", key)
		}
		if key == "mention" {
			out.mentions = append(out.mentions, rawVal)
		} else {
			out.strings[key] = rawVal
		}
	}

	var cmd, sub string
	if len(out.positionals) > 0 {
		cmd = out.positionals[0]
	}
	if len(out.positionals) > 1 {
		sub = out.positionals[1]
	}
	command := cmd
	if (cmd == "auth" || cmd == "agent" || cmd == "task" || cmd == "subagent" || cmd == "update") && sub != "" {
		command = cmd + " " + sub
	}
	allowed, knownCmd := commandFlags[command]
	if !out.bools["help"] && !out.bools["version"] && command != "" && !knownCmd {
		return nil, fmt.Errorf("Unknown command: %s. Run syfo-bridge --help.", command)
	}
	allowedSet := make(map[string]bool, len(allowed))
	for _, f := range allowed {
		allowedSet[f] = true
	}
	checkFlagAllowed := func(k string) error {
		if k == "help" || k == "version" || k == "json" || k == "config-dir" {
			return nil
		}
		if !allowedSet[k] {
			name := command
			if name == "" {
				name = "this command"
			}
			return fmt.Errorf("Flag --%s is not accepted by %s", k, name)
		}
		return nil
	}
	for k := range out.bools {
		if err := checkFlagAllowed(k); err != nil {
			return nil, err
		}
	}
	for k := range out.strings {
		if err := checkFlagAllowed(k); err != nil {
			return nil, err
		}
	}
	for k := range out.ints {
		if err := checkFlagAllowed(k); err != nil {
			return nil, err
		}
	}
	if len(out.mentions) > 0 {
		if err := checkFlagAllowed("mention"); err != nil {
			return nil, err
		}
	}

	maxArgs := -1 // unlimited
	switch cmd {
	case "auth", "update":
		maxArgs = 2
	case "servers", "channels", "members", "version":
		maxArgs = 1
	case "read", "threads", "watch", "attachment":
		maxArgs = 2
	}
	if !out.bools["help"] && !out.bools["version"] && maxArgs >= 0 && len(out.positionals) > maxArgs {
		return nil, fmt.Errorf("Too many arguments for %s", command)
	}
	if out.bools["agents"] && out.bools["humans"] {
		return nil, errors.New("Choose either --agents or --humans")
	}
	if cmd == "watch" {
		count := 0
		if out.strings["target"] != "" {
			count++
		}
		if out.strings["channel"] != "" {
			count++
		}
		if sub != "" {
			count++
		}
		if count > 1 {
			return nil, errors.New("Specify one watch target")
		}
	}
	return out, nil
}

// IO holds streams for CLI execution.
type IO struct {
	Stdin  *os.File
	Stdout io.Writer
	Stderr io.Writer
}

func readAllStdin(stdin io.Reader) (string, error) {
	b, err := io.ReadAll(stdin)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func promptLine(ioStreams IO, promptText string, mask bool) (string, error) {
	if !isTerminal(ioStreams.Stdin) {
		s, err := readAllStdin(ioStreams.Stdin)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(s), nil
	}
	if mask {
		return readPasswordLine(ioStreams.Stdin, ioStreams.Stderr, promptText)
	}
	_, _ = fmt.Fprint(ioStreams.Stderr, promptText)
	reader := bufio.NewReader(ioStreams.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if errors.Is(err, io.EOF) && line == "" {
		return "", errors.New("Input closed before an answer was entered")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func emitJSON(w io.Writer, obj any) error {
	b, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(b))
	return err
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

func anyStr(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	switch x := v.(type) {
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case string:
		if x == "" {
			return fallback
		}
		return x
	default:
		return fmt.Sprint(x)
	}
}

func formatMessagesHuman(w io.Writer, result map[string]any) {
	if p, ok := result["parentMessage"].(map[string]any); ok && p != nil {
		fmt.Fprintf(w, "=== THREAD ROOT [seq=%s id=%s] %s (%s) ===\n",
			anyStr(p["seq"], "?"), anyStr(p["id"], ""), strField(p, "senderName"), strField(p, "senderType"))
		content := strField(p, "content")
		if content == "" {
			content = "(empty)"
		}
		fmt.Fprintln(w, content)
		fmt.Fprintln(w, strings.Repeat("=", 60))
	}
	rawMsgs, _ := result["messages"].([]map[string]any)
	if len(rawMsgs) == 0 {
		if anySlice, ok := result["messages"].([]any); ok {
			for _, item := range anySlice {
				if m, ok := item.(map[string]any); ok {
					rawMsgs = append(rawMsgs, m)
				}
			}
		}
	}
	if len(rawMsgs) == 0 {
		fmt.Fprintln(w, "(no messages)")
		return
	}
	for _, m := range rawMsgs {
		timeStr := ""
		if created := strField(m, "createdAt"); created != "" {
			t := strings.Replace(created, "T", " ", 1)
			if len(t) > 19 {
				t = t[:19]
			}
			timeStr = t + "Z"
		}
		threadTag := ""
		if rc, ok := m["replyCount"]; ok && anyStr(rc, "0") != "0" {
			threadTag = fmt.Sprintf(" [replies=%s]", anyStr(rc, "0"))
		}
		fmt.Fprintf(w, "[seq=%s id=%s] %s %s (%s)%s\n",
			anyStr(m["seq"], "?"), anyStr(m["id"], ""), timeStr, strField(m, "senderName"), strField(m, "senderType"), threadTag)
		if rt, ok := m["replyTo"].(map[string]any); ok && rt != nil {
			snippet := strField(rt, "snippet")
			if snippet == "" {
				snippet = strField(rt, "messageId")
			}
			fmt.Fprintf(w, "  > replyTo %s: %s\n", strField(rt, "senderName"), snippet)
		}
		fmt.Fprintln(w, strField(m, "content"))
		if atts, ok := m["attachments"].([]map[string]any); ok {
			for _, a := range atts {
				mime := strField(a, "mimeType")
				if mime == "" {
					mime = "file"
				}
				fmt.Fprintf(w, "  [attachment %s] %s (%s, %sB)\n",
					anyStr(a["id"], ""), strField(a, "filename"), mime, anyStr(a["sizeBytes"], "?"))
			}
		}
		if arts, ok := m["artifacts"].([]map[string]any); ok {
			for _, art := range arts {
				urlPart := ""
				if u := strField(art, "url"); u != "" {
					urlPart = " -> " + u
				}
				fmt.Fprintf(w, "  [artifact %s] %s%s\n", anyStr(art["id"], ""), strField(art, "title"), urlPart)
			}
		}
		fmt.Fprintln(w)
	}
}

func confirmSession(ctx context.Context, c *client.SyfoClient, action string) (map[string]any, error) {
	status, err := service.GetAuthStatus(ctx, service.ClientAdapter{SyfoClient: c})
	if err != nil {
		return nil, err
	}
	if auth, _ := status["authenticated"].(bool); !auth {
		errMsg := strField(status, "error")
		if errMsg == "" {
			errMsg = "invalid or expired session"
		}
		return nil, fmt.Errorf("%s failed: %s", action, errMsg)
	}
	if _, err := session.SaveSession(c.Session, c.SessionPath); err != nil {
		return nil, err
	}
	return map[string]any{
		"authenticated": status["authenticated"],
		"user":          status["user"],
		"session":       status["session"],
		"sessionPath":   status["sessionPath"],
	}, nil
}

func resolveSessionPath(flags *parsedArgs) string {
	if dir := flags.strings["config-dir"]; dir != "" {
		return session.SessionPathForConfigDir(dir)
	}
	return session.GetSessionPath()
}

func handleAuth(ctx context.Context, sub string, flags *parsedArgs, ioStreams IO) (int, error) {
	sessionPath := resolveSessionPath(flags)
	noPersist := false

	switch sub {
	case "status":
		c, err := client.New(client.Options{SessionPath: sessionPath})
		if err != nil {
			return 1, err
		}
		status, err := service.GetAuthStatus(ctx, service.ClientAdapter{SyfoClient: c})
		if err != nil {
			return 1, err
		}
		auth, _ := status["authenticated"].(bool)
		code := 0
		if !auth {
			code = 1
		}
		if flags.bools["json"] {
			return code, emitJSON(ioStreams.Stdout, status)
		}
		if !auth {
			fmt.Fprintf(ioStreams.Stdout, "Not authenticated (session file: %s)\n", strField(status, "sessionPath"))
			if errStr := strField(status, "error"); errStr != "" {
				fmt.Fprintf(ioStreams.Stdout, "Error: %s\n", errStr)
			}
			return code, nil
		}
		user, _ := status["user"].(map[string]any)
		sess, _ := status["session"].(map[string]any)
		exp := strField(sess, "expiresAt")
		if exp == "" {
			exp = "unknown"
		}
		fmt.Fprintf(ioStreams.Stdout, "Authenticated: %s <%s>\n", strField(user, "name"), strField(user, "email"))
		fmt.Fprintf(ioStreams.Stdout, "User ID:       %s\n", strField(user, "id"))
		fmt.Fprintf(ioStreams.Stdout, "Expires at:    %s\n", exp)
		fmt.Fprintf(ioStreams.Stdout, "Session file:  %s\n", strField(status, "sessionPath"))
		return 0, nil

	case "login":
		if flags.bools["password-stdin"] && flags.strings["email"] == "" {
			return 1, errors.New("--password-stdin requires --email")
		}
		if flags.strings["password"] != "" && flags.bools["password-stdin"] {
			return 1, errors.New("Choose either --password or --password-stdin")
		}
		if flags.strings["email"] == "" && !isTerminal(ioStreams.Stdin) {
			return 1, errors.New("--email is required when stdin is not a terminal")
		}
		email := flags.strings["email"]
		if email == "" {
			var err error
			email, err = promptLine(ioStreams, "Email: ", false)
			if err != nil {
				return 1, err
			}
		}
		email = strings.TrimSpace(email)
		password := flags.strings["password"]
		if password == "" {
			if flags.bools["password-stdin"] {
				raw, err := readAllStdin(ioStreams.Stdin)
				if err != nil {
					return 1, err
				}
				password = strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
			} else {
				var err error
				password, err = promptLine(ioStreams, "Password: ", true)
				if err != nil {
					return 1, err
				}
			}
		}
		if email == "" || password == "" {
			return 1, errors.New("Email and password are required")
		}
		sess, err := session.LoadSession(sessionPath)
		if err != nil {
			return 1, err
		}
		if srv := flags.strings["server"]; srv != "" {
			sess.DefaultServer = &srv
		}
		sess.Cookies = map[string]string{}
		c, err := client.New(client.Options{
			Session:        sess,
			SessionPath:    sessionPath,
			PersistCookies: &noPersist,
		})
		if err != nil {
			return 1, err
		}
		if _, err := c.SignInEmail(ctx, email, password); err != nil {
			return 1, err
		}
		status, err := confirmSession(ctx, c, "Login")
		if err != nil {
			return 1, err
		}
		if flags.bools["json"] {
			return 0, emitJSON(ioStreams.Stdout, status)
		}
		user, _ := status["user"].(map[string]any)
		name := strField(user, "name")
		if name == "" {
			name = email
		}
		fmt.Fprintf(ioStreams.Stdout, "Logged in as %s (saved to %s)\n", name, sessionPath)
		return 0, nil

	case "set-cookie":
		rawCookie := flags.strings["cookie"]
		if rawCookie == "" {
			var err error
			rawCookie, err = promptLine(ioStreams, "Session cookie: ", true)
			if err != nil {
				return 1, err
			}
		}
		cookies := session.ParseCookieInput(rawCookie)
		if len(cookies) == 0 {
			return 1, errors.New("No valid cookie pairs found")
		}
		sess, err := session.LoadSession(sessionPath)
		if err != nil {
			return 1, err
		}
		if srv := flags.strings["server"]; srv != "" {
			sess.DefaultServer = &srv
		}
		sess.Cookies = cookies
		c, err := client.New(client.Options{
			Session:        sess,
			SessionPath:    sessionPath,
			PersistCookies: &noPersist,
		})
		if err != nil {
			return 1, err
		}
		status, err := confirmSession(ctx, c, "Cookie validation")
		if err != nil {
			return 1, err
		}
		if flags.bools["json"] {
			return 0, emitJSON(ioStreams.Stdout, status)
		}
		user, _ := status["user"].(map[string]any)
		fmt.Fprintf(ioStreams.Stdout, "Session saved for %s <%s> (%s)\n", strField(user, "name"), strField(user, "email"), sessionPath)
		return 0, nil

	case "logout":
		c, err := client.New(client.Options{
			SessionPath:    sessionPath,
			PersistCookies: &noPersist,
		})
		if err != nil {
			return 1, err
		}
		remote := map[string]any{
			"attempted": c.HasCookies(),
			"ok":        nil,
		}
		if c.HasCookies() {
			res, err := c.SignOut(ctx)
			if err != nil {
				remote["ok"] = false
				remote["error"] = client.FormatError(err).Message
			} else {
				ok := true
				if b, isBool := res.(bool); isBool && !b {
					ok = false
				} else if m, isMap := res.(map[string]any); isMap {
					if s, has := m["success"].(bool); has && !s {
						ok = false
					}
					if o, has := m["ok"].(bool); has && !o {
						ok = false
					}
				}
				remote["ok"] = ok
				if !ok {
					remote["error"] = "Syfo did not confirm sign-out"
				}
			}
		}
		local := map[string]any{"removed": false}
		removed, clearErr := session.ClearSession(sessionPath, c.Session.Version)
		if clearErr != nil {
			local["error"] = client.FormatError(clearErr).Message
		} else {
			local["removed"] = removed
		}
		remoteFailed, _ := remote["ok"].(bool)
		remoteIsFalse := remote["ok"] != nil && !remoteFailed
		loggedOut := !remoteIsFalse && local["error"] == nil
		code := 0
		if !loggedOut {
			code = 1
		}
		if flags.bools["json"] {
			return code, emitJSON(ioStreams.Stdout, map[string]any{
				"loggedOut": loggedOut,
				"removed":   local["removed"],
				"remote":    remote,
				"local":     local,
			})
		}
		if errStr := strField(remote, "error"); errStr != "" {
			fmt.Fprintf(ioStreams.Stderr, "Remote sign-out failed: %s\n", errStr)
		} else if ok, _ := remote["ok"].(bool); ok {
			fmt.Fprintln(ioStreams.Stdout, "Signed out from Syfo.")
		} else {
			fmt.Fprintln(ioStreams.Stdout, "Remote sign-out skipped because there were no cookies.")
		}
		if errStr := strField(local, "error"); errStr != "" {
			fmt.Fprintf(ioStreams.Stderr, "Could not remove the local session: %s\n", errStr)
		} else if rem, _ := local["removed"].(bool); rem {
			fmt.Fprintf(ioStreams.Stdout, "Removed %s\n", sessionPath)
		} else {
			fmt.Fprintln(ioStreams.Stdout, "No matching local session to remove.")
		}
		return code, nil

	default:
		if sub == "" {
			sub = "(missing)"
		}
		return 1, fmt.Errorf("Unknown auth subcommand: %s", sub)
	}
}

func printSendResult(ioStreams IO, result map[string]any, asJSON bool) error {
	if asJSON {
		return emitJSON(ioStreams.Stdout, result)
	}
	if warnings, ok := result["warnings"].([]string); ok {
		for _, w := range warnings {
			fmt.Fprintf(ioStreams.Stderr, "[Warning] %s\n", w)
		}
	}
	target, _ := result["target"].(map[string]any)
	sent, _ := result["sent"].(map[string]any)
	dest := strField(target, "name")
	if dest == "" {
		if chID, ok := target["channelId"].(*string); ok && chID != nil {
			dest = *chID
		} else {
			dest = strField(target, "channelId")
		}
	}
	fmt.Fprintf(ioStreams.Stdout, "Sent message id=%s seq=%s -> %s\n",
		anyStr(sent["id"], "?"), anyStr(sent["seq"], "?"), dest)
	if mentionsList, ok := result["resolvedMentions"].([]mentions.Mention); ok && len(mentionsList) > 0 {
		parts := make([]string, 0, len(mentionsList))
		for _, m := range mentionsList {
			parts = append(parts, fmt.Sprintf("@%s (%s:%s)", m.Name, m.Type, m.ID))
		}
		fmt.Fprintf(ioStreams.Stdout, "Mentions: %s\n", strings.Join(parts, ", "))
	}
	if reply, ok := result["reply"].(map[string]any); ok && reply != nil {
		if errStr := strField(reply, "error"); errStr != "" {
			fmt.Fprintf(ioStreams.Stderr, "Message sent, but reply wait failed: %s\n", errStr)
		} else if timedOut, _ := reply["timedOut"].(bool); timedOut {
			fmt.Fprintln(ioStreams.Stdout, "--- No reply before timeout ---")
		} else {
			fmt.Fprintf(ioStreams.Stdout, "--- Reply (%s) ---\n", strField(reply, "source"))
			formatMessagesHuman(ioStreams.Stdout, map[string]any{"messages": reply["messages"]})
		}
	}
	return nil
}

// Run executes the CLI with argv and returns the process exit code.
func Run(ctx context.Context, argv []string, ioStreams IO) int {
	code, err := runInner(ctx, argv, ioStreams)
	if err != nil {
		fmt.Fprintf(ioStreams.Stderr, "Error: %s\n", client.FormatError(err).Message)
		return 1
	}
	return code
}

func runInner(ctx context.Context, argv []string, ioStreams IO) (int, error) {
	flags, err := parseArgs(argv)
	if err != nil {
		return 1, err
	}
	if flags.bools["version"] {
		return handleVersion(flags, ioStreams)
	}
	if len(flags.positionals) == 0 || flags.bools["help"] {
		fmt.Fprint(ioStreams.Stdout, helpText)
		return 0, nil
	}
	cmd := flags.positionals[0]
	sub := ""
	if len(flags.positionals) > 1 {
		sub = flags.positionals[1]
	}
	if cmd == "version" {
		return handleVersion(flags, ioStreams)
	}
	if cmd == "update" {
		return handleUpdate(ctx, flags, ioStreams)
	}
	if cmd == "subagent" && sub == "relay" {
		return relaySubagent(ctx, flags, ioStreams.Stdin, ioStreams.Stdout)
	}

	finishUpdateNotice := startPassiveUpdateCheck(ctx, cmd, sub, flags, ioStreams)
	defer finishUpdateNotice()

	if cmd == "auth" {
		return handleAuth(ctx, sub, flags, ioStreams)
	}

	if cmd == "subagent" {
		if err := validateSubagentArgs(flags); err != nil {
			return 1, err
		}
	}
	c, err := client.New(client.Options{SessionPath: resolveSessionPath(flags)})
	if err != nil {
		return 1, err
	}
	api := service.ClientAdapter{SyfoClient: c}
	serverSlug := flags.strings["server"]
	asJSON := flags.bools["json"]

	var attachments []string
	if cmd == "send" || cmd == "dm" {
		attachments, err = parseAttachmentIDs(flags.strings["attachment-ids"])
		if err != nil {
			return 1, err
		}
	}
	switch cmd {
	case "recall":
		if len(flags.positionals) != 2 {
			return 1, errors.New("Usage: syfo-bridge recall <messageId>")
		}
		id := strings.TrimSpace(flags.positionals[1])
		if !targets.IsUUID(id) {
			return 1, errors.New("Message ID must be a UUID")
		}
		slug, err := c.GetDefaultServer(serverSlug)
		if err != nil {
			return 1, err
		}
		result, err := c.RecallMessage(ctx, slug, id)
		if err != nil {
			return 1, err
		}
		if asJSON {
			return 0, emitJSON(ioStreams.Stdout, result)
		}
		fmt.Fprintf(ioStreams.Stdout, "Recalled message %s\n", id)
		return 0, nil
	case "upload":
		if len(flags.positionals) != 3 {
			return 1, errors.New("Usage: syfo-bridge upload <channel> <path>")
		}
		result, err := service.UploadAttachment(ctx, c, serverSlug, flags.positionals[1], flags.positionals[2])
		if err != nil {
			return 1, err
		}
		return 0, emitJSON(ioStreams.Stdout, result)
	case "delivery", "agent":
		return handleObservability(ctx, c, flags, ioStreams)
	case "task":
		return handleTask(ctx, c, flags, ioStreams)
	case "subagent":
		return handleSubagent(ctx, c, flags, ioStreams)
	case "servers":
		data, err := c.ListServers(ctx)
		if err != nil {
			return 1, err
		}
		if asJSON {
			return 0, emitJSON(ioStreams.Stdout, data)
		}
		var list []any
		if m, ok := data.(map[string]any); ok {
			list, _ = m["servers"].([]any)
		} else if arr, ok := data.([]any); ok {
			list = arr
		}
		for _, item := range list {
			if s, ok := item.(map[string]any); ok {
				fmt.Fprintf(ioStreams.Stdout, "%s\t%s\t(%s)\n", strField(s, "slug"), strField(s, "name"), strField(s, "id"))
			}
		}
		return 0, nil

	case "channels":
		rows, err := service.ListChannelsNormalized(ctx, api, service.ListChannelsOptions{
			ServerSlug:     serverSlug,
			IncludeThreads: flags.bools["threads"],
			UnreadOnly:     flags.bools["unread"],
			Query:          flags.strings["query"],
		})
		if err != nil {
			return 1, err
		}
		if asJSON {
			return 0, emitJSON(ioStreams.Stdout, map[string]any{"channels": rows})
		}
		for _, ch := range rows {
			unread := ""
			if u, _ := ch["unreadCount"].(int64); u > 0 {
				unread = fmt.Sprintf(" unread=%d", u)
			}
			mention := ""
			if m, _ := ch["mentionCount"].(int64); m > 0 {
				mention = fmt.Sprintf(" mention=%d", m)
			}
			thread := ""
			if pm := strField(ch, "parentMessageId"); pm != "" {
				thread = " threadOf=" + pm
			}
			wake := strField(ch, "wakePolicy")
			if wake == "" {
				wake = "-"
			}
			fmt.Fprintf(ioStreams.Stdout, "%s\t#%s\t[%s/%s]%s%s%s\n",
				anyStr(ch["id"], ""), strField(ch, "name"), strField(ch, "type"), wake, unread, mention, thread)
		}
		return 0, nil

	case "threads":
		if len(flags.positionals) < 2 {
			return 1, errors.New("Usage: syfo-bridge threads <channelTarget>")
		}
		limit := 30
		if v, ok := flags.ints["limit"]; ok {
			limit = int(v)
		}
		res, err := service.ListChannelThreadsNormalized(ctx, api, service.ListChannelThreadsOptions{
			ServerSlug: serverSlug,
			Target:     flags.positionals[1],
			Limit:      limit,
			Cursor:     flags.strings["cursor"],
		})
		if err != nil {
			return 1, err
		}
		if asJSON {
			return 0, emitJSON(ioStreams.Stdout, res)
		}
		list, _ := res["threads"].([]any)
		if len(list) == 0 {
			list, _ = res["channels"].([]any)
		}
		for _, item := range list {
			th, ok := item.(map[string]any)
			if !ok {
				continue
			}
			pm, _ := th["parentMessage"].(map[string]any)
			parentID := strField(th, "parentMessageId")
			if parentID == "" {
				parentID = strField(pm, "id")
			}
			if parentID == "" {
				parentID = "-"
			}
			replies := anyStr(th["replyCount"], "")
			if replies == "" {
				if tObj, ok := th["thread"].(map[string]any); ok {
					replies = anyStr(tObj["replyCount"], "?")
				} else {
					replies = "?"
				}
			}
			rawSnippet := strField(pm, "content")
			if rawSnippet == "" {
				rawSnippet = strField(th, "name")
			}
			snippet := wsCollapse.ReplaceAllString(rawSnippet, " ")
			if r := []rune(snippet); len(r) > 100 {
				snippet = string(r[:100])
			}
			fmt.Fprintf(ioStreams.Stdout, "%s\tparent=%s\treplies=%s\t%s\n",
				anyStr(th["id"], ""), parentID, replies, snippet)
		}
		if nc, ok := res["nextCursor"]; ok && nc != nil {
			b, _ := json.Marshal(nc)
			fmt.Fprintf(ioStreams.Stdout, "More threads: use --cursor %s\n", string(b))
		} else if hm, _ := res["hasMore"].(bool); hm {
			fmt.Fprintln(ioStreams.Stdout, "More threads available.")
		}
		return 0, nil

	case "members":
		kind := "all"
		if flags.bools["agents"] {
			kind = "agents"
		} else if flags.bools["humans"] {
			kind = "humans"
		}
		data, err := service.ListMembersNormalized(ctx, api, service.ListMembersOptions{
			ServerSlug: serverSlug,
			Channel:    flags.strings["channel"],
			Kind:       kind,
			Query:      flags.strings["query"],
		})
		if err != nil {
			return 1, err
		}
		if asJSON {
			return 0, emitJSON(ioStreams.Stdout, data)
		}
		if agents, ok := data["agents"].([]map[string]any); ok {
			for _, a := range agents {
				fmt.Fprintf(ioStreams.Stdout, "[agent] %s\t%s\t(@%s)\tstatus=%s\n",
					anyStr(a["id"], ""), strField(a, "name"), anyStr(a["handle"], "-"), anyStr(a["status"], "-"))
			}
		}
		if humans, ok := data["humans"].([]map[string]any); ok {
			for _, h := range humans {
				fmt.Fprintf(ioStreams.Stdout, "[human] %s\t%s\t(@%s)\trole=%s\n",
					anyStr(h["id"], ""), strField(h, "name"), anyStr(h["handle"], "-"), anyStr(h["role"], "-"))
			}
		}
		return 0, nil

	case "read":
		if len(flags.positionals) < 2 {
			return 1, errors.New("Usage: syfo-bridge read <target>")
		}
		limit := 20
		if v, ok := flags.ints["limit"]; ok {
			limit = int(v)
		}
		var beforeSeq, afterSeq *int64
		if v, ok := flags.ints["before-seq"]; ok {
			beforeSeq = &v
		}
		if v, ok := flags.ints["after-seq"]; ok {
			afterSeq = &v
		}
		res, err := service.ReadTargetMessages(ctx, api, service.ReadMessagesOptions{
			ServerSlug: serverSlug,
			Target:     flags.positionals[1],
			Limit:      limit,
			BeforeSeq:  beforeSeq,
			AfterSeq:   afterSeq,
		})
		if err != nil {
			return 1, err
		}
		if asJSON {
			return 0, emitJSON(ioStreams.Stdout, res)
		}
		formatMessagesHuman(ioStreams.Stdout, res)
		if nb, ok := res["nextBeforeSeq"]; ok && nb != nil {
			fmt.Fprintf(ioStreams.Stdout, "More messages: use --before-seq %s\n", anyStr(nb, ""))
		}
		if na, ok := res["nextAfterSeq"]; ok && na != nil {
			fmt.Fprintf(ioStreams.Stdout, "More messages: use --after-seq %s\n", anyStr(na, ""))
		}
		return 0, nil

	case "send":
		if len(flags.positionals) < 2 {
			return 1, errors.New("Usage: syfo-bridge send <target> [text] [--file path]")
		}
		text := strings.Join(flags.positionals[2:], " ")
		if filePath := flags.strings["file"]; filePath != "" {
			if filePath == "-" {
				text, err = readAllStdin(ioStreams.Stdin)
			} else {
				var b []byte
				b, err = os.ReadFile(filePath)
				text = string(b)
			}
			if err != nil {
				return 1, err
			}
		} else if text == "" && !isTerminal(ioStreams.Stdin) {
			text, err = readAllStdin(ioStreams.Stdin)
			if err != nil {
				return 1, err
			}
		}
		text = strings.TrimRight(text, " \t\r\n")
		if strings.TrimSpace(text) == "" {
			return 1, errors.New("Message body is empty")
		}
		waitReply := 0
		if v, ok := flags.ints["wait-reply"]; ok {
			waitReply = int(v)
		}
		res, err := service.SendToTarget(ctx, api, service.SendOptions{
			AttachmentIDs:    attachments,
			ServerSlug:       serverSlug,
			Target:           flags.positionals[1],
			Text:             text,
			ExplicitMentions: flags.mentions,
			ReplyToMessageID: flags.strings["reply-to"],
			ClientSendKey:    flags.strings["send-key"],
			WaitReplySeconds: waitReply,
			WaitSender:       flags.strings["wait-sender"],
		})
		if err != nil {
			return 1, err
		}
		return 0, printSendResult(ioStreams, res, asJSON)

	case "dm":
		if len(flags.positionals) < 2 {
			return 1, errors.New("Usage: syfo-bridge dm <agentOrUser> [text]")
		}
		who := flags.positionals[1]
		dmTarget := who
		if !strings.HasPrefix(strings.ToLower(who), "dm:") {
			dmTarget = "dm:" + who
		}
		text := strings.Join(flags.positionals[2:], " ")
		if text == "" && !isTerminal(ioStreams.Stdin) {
			text, err = readAllStdin(ioStreams.Stdin)
			if err != nil {
				return 1, err
			}
		}
		text = strings.TrimRight(text, " \t\r\n")
		if text == "" {
			if len(attachments) > 0 {
				return 1, errors.New("Message body is empty")
			}
			limit := 20
			if v, ok := flags.ints["limit"]; ok {
				limit = int(v)
			}
			res, err := service.ReadTargetMessages(ctx, api, service.ReadMessagesOptions{
				ServerSlug: serverSlug,
				Target:     dmTarget,
				Limit:      limit,
			})
			if err != nil {
				return 1, err
			}
			if asJSON {
				return 0, emitJSON(ioStreams.Stdout, res)
			}
			formatMessagesHuman(ioStreams.Stdout, res)
			return 0, nil
		}
		waitReply := 0
		if v, ok := flags.ints["wait-reply"]; ok {
			waitReply = int(v)
		}
		res, err := service.SendToTarget(ctx, api, service.SendOptions{
			AttachmentIDs:    attachments,
			ServerSlug:       serverSlug,
			Target:           dmTarget,
			Text:             text,
			ClientSendKey:    flags.strings["send-key"],
			WaitReplySeconds: waitReply,
			WaitSender:       flags.strings["wait-sender"],
		})
		if err != nil {
			return 1, err
		}
		return 0, printSendResult(ioStreams, res, asJSON)

	case "search":
		query := strings.Join(flags.positionals[1:], " ")
		if strings.TrimSpace(query) == "" {
			return 1, errors.New("Usage: syfo-bridge search <query>")
		}
		limit := 20
		if v, ok := flags.ints["limit"]; ok {
			limit = int(v)
		}
		offset := flags.ints["offset"]
		res, err := service.SearchServerMessages(ctx, api, service.SearchOptions{
			ServerSlug: serverSlug,
			Query:      query,
			Target:     flags.strings["channel"],
			Limit:      limit,
			Offset:     offset,
		})
		if err != nil {
			return 1, err
		}
		if asJSON {
			return 0, emitJSON(ioStreams.Stdout, res)
		}
		results, _ := res["results"].([]any)
		for _, item := range results {
			r, ok := item.(map[string]any)
			if !ok {
				continue
			}
			m, ok := r["message"].(map[string]any)
			if !ok {
				m = r
			}
			ch := strField(m, "channelName")
			if ch == "" {
				ch = strField(m, "channelId")
			}
			if ch == "" {
				ch = "?"
			}
			content := wsCollapse.ReplaceAllString(strField(m, "content"), " ")
			if runes := []rune(content); len(runes) > 160 {
				content = string(runes[:160])
			}
			fmt.Fprintf(ioStreams.Stdout, "[seq=%s msg=%s ch=%s] %s: %s\n",
				anyStr(m["seq"], "?"), anyStr(m["id"], ""), ch, strField(m, "senderName"), content)
		}
		hasMore, _ := res["hasMore"].(bool)
		if hasMore || res["nextOffset"] != nil {
			next := offset + int64(len(results))
			if res["nextOffset"] != nil {
				fmt.Fprintf(ioStreams.Stdout, "More results: use --offset %s\n", anyStr(res["nextOffset"], strconv.FormatInt(next, 10)))
			} else {
				fmt.Fprintf(ioStreams.Stdout, "More results: use --offset %d\n", next)
			}
		}
		return 0, nil

	case "watch":
		slug, err := c.GetDefaultServer(serverSlug)
		if err != nil {
			return 1, err
		}
		rawTarget := flags.strings["target"]
		if rawTarget == "" {
			rawTarget = flags.strings["channel"]
		}
		if rawTarget == "" && len(flags.positionals) > 1 {
			rawTarget = flags.positionals[1]
		}
		watchCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()

		var resolved *targets.ResolvedTarget
		if rawTarget != "" {
			resolved, err = targets.ResolveTarget(watchCtx, api, slug, rawTarget, targets.ResolveOptions{})
			if err != nil {
				if watchCtx.Err() != nil {
					return 0, nil
				}
				return 1, err
			}
		}
		err = realtime.WatchRealtime(watchCtx, api, realtime.WatchOptions{
			ServerSlug: slug,
			Target:     resolved,
			OnStatus: func(st string, e error) {
				if !asJSON {
					msg := ""
					if e != nil {
						msg = " " + client.FormatError(e).Message
					}
					fmt.Fprintf(ioStreams.Stderr, "[ws] %s%s\n", st, msg)
				}
			},
			OnEvent: func(env, _ map[string]any) {
				if asJSON {
					b, _ := json.Marshal(env)
					fmt.Fprintln(ioStreams.Stdout, string(b))
					return
				}
				payload, _ := env["payload"].(map[string]any)
				if strField(env, "type") == "message.created" {
					if m, ok := payload["message"].(map[string]any); ok {
						ch := strField(m, "channelId")
						if ch == "" {
							ch = strField(payload, "channelId")
						}
						fmt.Fprintf(ioStreams.Stdout, "[seq=%s ch=%s] %s: %s\n",
							anyStr(m["seq"], "?"), ch, strField(m, "senderName"), strField(m, "content"))
						return
					}
				}
				b, _ := json.Marshal(payload)
				if payload == nil {
					b = []byte("{}")
				}
				fmt.Fprintf(ioStreams.Stdout, "[%s] %s\n", strField(env, "type"), string(b))
			},
		})
		if err != nil && watchCtx.Err() == nil {
			return 1, err
		}
		return 0, nil

	case "attachment":
		if len(flags.positionals) < 2 {
			return 1, errors.New("Usage: syfo-bridge attachment <attachmentId> [--out path]")
		}
		res, err := service.SaveAttachmentToFile(ctx, api, service.SaveAttachmentOptions{
			AttachmentID: flags.positionals[1],
			OutPath:      flags.strings["out"],
			Overwrite:    flags.bools["overwrite"],
		})
		if err != nil {
			return 1, err
		}
		if asJSON {
			return 0, emitJSON(ioStreams.Stdout, res)
		}
		fmt.Fprintf(ioStreams.Stdout, "Saved %s bytes -> %s\n", anyStr(res["bytes"], "0"), strField(res, "path"))
		return 0, nil

	default:
		return 1, fmt.Errorf("Unknown command: %s. Run syfo-bridge --help.", cmd)
	}
}
