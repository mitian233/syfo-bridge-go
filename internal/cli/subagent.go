package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/service"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
)

func subagentAssignee(flags *parsedArgs) (string, *client.TaskAssignee, error) {
	name := strings.TrimSpace(flags.strings["assignee"])
	kind := flags.strings["assignee-type"]
	if kind != "" {
		if kind != "agent" && kind != "user" {
			return "", nil, fmt.Errorf("--assignee-type must be agent or user")
		}
		if !targets.IsUUID(name) {
			return "", nil, fmt.Errorf("--assignee must be a UUID when --assignee-type is specified")
		}
		return "", &client.TaskAssignee{Type: kind, ID: name}, nil
	}
	name = strings.TrimSpace(strings.TrimPrefix(name, "@"))
	if flags.strings["assignee"] != "" && name == "" {
		return "", nil, fmt.Errorf("--assignee must not be blank")
	}
	return name, nil, nil
}

func subagentArtifacts(flags *parsedArgs) ([]any, error) {
	raw := flags.strings["artifact-references"]
	if raw == "" {
		return nil, nil
	}
	var artifacts []any
	if err := json.Unmarshal([]byte(raw), &artifacts); err != nil || artifacts == nil {
		return nil, fmt.Errorf("--artifact-references must be a JSON array of objects")
	}
	for _, item := range artifacts {
		if _, ok := item.(map[string]any); !ok {
			return nil, fmt.Errorf("--artifact-references must be a JSON array of objects")
		}
	}
	return artifacts, nil
}

func subagentTriggers(flags *parsedArgs) ([]string, error) {
	raw := flags.strings["trigger-status"]
	if raw == "" {
		return nil, nil
	}
	statuses := strings.Split(raw, ",")
	for i, status := range statuses {
		statuses[i] = strings.TrimSpace(status)
		if !service.ValidTaskStatus(statuses[i]) {
			return nil, fmt.Errorf("Invalid trigger status %q", statuses[i])
		}
	}
	return statuses, nil
}

// Validate all input before any task can be created or changed.
func validateSubagentArgs(flags *parsedArgs) error {
	if len(flags.positionals) < 2 {
		return fmt.Errorf("Usage: syfo-bridge subagent start|watch|status|approve|reopen")
	}
	action, args := flags.positionals[1], flags.positionals[2:]
	name, assignee, err := subagentAssignee(flags)
	if err != nil {
		return err
	}
	if _, err := parseAttachmentIDs(flags.strings["attachment-ids"]); err != nil {
		return err
	}
	if _, err := subagentArtifacts(flags); err != nil {
		return err
	}
	if _, err := subagentTriggers(flags); err != nil {
		return err
	}
	if flags.bools["stream"] && flags.bools["json"] {
		return fmt.Errorf("Use either --stream or --json")
	}
	if mode := flags.strings["notify"]; mode != "" {
		if !flags.bools["stream"] {
			return fmt.Errorf("--notify requires --stream")
		}
		if mode != "mentions" && mode != "all" && mode != "none" {
			return fmt.Errorf("--notify must be mentions, all or none")
		}
	}
	switch action {
	case "start":
		if name == "" && assignee == nil {
			return fmt.Errorf("--assignee is required")
		}
		if id := flags.strings["message-id"]; id != "" {
			if !targets.IsUUID(id) {
				return fmt.Errorf("--message-id must be a UUID")
			}
			if len(args) != 0 || len(flags.mentions) != 0 || flags.strings["attachment-ids"] != "" || flags.strings["artifact-references"] != "" {
				return fmt.Errorf("Use --message-id without channel, title, mentions, attachments, or artifacts")
			}
		} else if len(args) != 2 || strings.TrimSpace(args[0]) == "" || strings.TrimSpace(args[1]) == "" {
			return fmt.Errorf("Usage: syfo-bridge subagent start <channel> <title> --assignee <nameOrId>")
		}
	case "watch", "status", "approve", "reopen":
		min, max := 1, 1
		if action == "approve" {
			max = 2
		}
		if action == "reopen" {
			min, max = 2, 2
		}
		if len(args) < min || len(args) > max || !targets.IsUUID(args[0]) {
			return fmt.Errorf("Invalid arguments for subagent %s: expected task UUID%s", action, map[bool]string{true: " and feedback", false: ""}[action == "reopen"])
		}
		if len(args) == 2 && strings.TrimSpace(args[1]) == "" {
			return fmt.Errorf("Message must not be blank")
		}
		if action == "approve" && len(args) == 1 && (len(flags.mentions) > 0 || flags.strings["attachment-ids"] != "") {
			return fmt.Errorf("Attachments and mentions require a message")
		}
	default:
		return fmt.Errorf("Unknown subagent command: %s", action)
	}
	return nil
}

func handleSubagent(ctx context.Context, c *client.SyfoClient, flags *parsedArgs, streams IO) (int, error) {
	action, args := flags.positionals[1], flags.positionals[2:]
	slug := flags.strings["server"]
	name, assignee, _ := subagentAssignee(flags)
	attachments, _ := parseAttachmentIDs(flags.strings["attachment-ids"])
	artifacts, _ := subagentArtifacts(flags)
	switch action {
	case "start":
		opts := service.StartSubagentOptions{ServerSlug: slug, AssigneeName: name, Assignee: assignee,
			MessageID: flags.strings["message-id"], AttachmentIDs: attachments, ExplicitMentions: flags.mentions,
			ArtifactReferences: artifacts, NextAction: flags.strings["next-action"], ResumeTrigger: flags.strings["resume-trigger"],
			ReviewerPrincipalID: flags.strings["reviewer-principal-id"], NoAutoMention: flags.bools["no-auto-mention"]}
		if len(args) == 2 {
			opts.Channel, opts.Title = args[0], args[1]
		}
		result, err := service.StartSubagentTask(ctx, c, opts)
		if err != nil {
			return 1, err
		}
		if flags.bools["watch"] {
			return watchSubagent(ctx, c, flags, streams, result.Task.TaskID, result.LastSeq)
		}
		return 0, emitJSON(streams.Stdout, result)
	case "reopen":
		result, err := service.ReopenSubagentTask(ctx, c, service.ReopenSubagentOptions{
			ServerSlug: slug, TaskID: args[0], Feedback: args[1], AssigneeName: name, Assignee: assignee,
			AttachmentIDs: attachments, ExplicitMentions: flags.mentions, NextAction: flags.strings["next-action"],
			ResumeTrigger: flags.strings["resume-trigger"], NoAutoMention: flags.bools["no-auto-mention"],
		})
		if err != nil {
			return 1, err
		}
		if flags.bools["watch"] {
			return watchSubagent(ctx, c, flags, streams, args[0], result.NextAfterSeq)
		}
		return 0, emitJSON(streams.Stdout, result)
	case "approve":
		message := ""
		if len(args) == 2 {
			message = args[1]
		}
		result, err := service.ApproveSubagentTask(ctx, c, service.ApproveSubagentOptions{
			ServerSlug: slug, TaskID: args[0], Message: message, AttachmentIDs: attachments, ExplicitMentions: flags.mentions,
		})
		if err != nil {
			return 1, err
		}
		return 0, emitJSON(streams.Stdout, result)
	case "status":
		result, err := service.GetSubagentStatus(ctx, c, service.SubagentStatusOptions{
			ServerSlug: slug, TaskID: args[0], AfterSeq: flags.ints["after-seq"], Limit: int(flags.ints["limit"]),
		})
		if err != nil {
			return 1, err
		}
		return 0, emitJSON(streams.Stdout, result)
	case "watch":
		return watchSubagent(ctx, c, flags, streams, args[0], flags.ints["after-seq"])
	}
	return 1, fmt.Errorf("Unknown subagent command: %s", action)
}

func printSubagentMessage(w io.Writer, msg map[string]any) {
	fmt.Fprintf(w, "[seq=%s] %s (%s): %s\n", anyStr(msg["seq"], "?"), anyStr(msg["senderName"], "unknown"), anyStr(msg["senderType"], "unknown"), anyStr(msg["content"], ""))
}

type subagentMessageEvent struct {
	Event      string `json:"event"`
	TaskID     string `json:"taskId"`
	MessageID  string `json:"messageId"`
	Seq        any    `json:"seq"`
	Sender     string `json:"sender"`
	SenderType string `json:"senderType"`
	SenderID   string `json:"senderId"`
	Content    string `json:"content"`
}

type subagentEndEvent struct {
	Event         string `json:"event"`
	TaskID        string `json:"taskId"`
	Status        string `json:"status"`
	NextAfterSeq  int64  `json:"nextAfterSeq"`
	TimeoutReason string `json:"timeoutReason,omitempty"`
}

func notifySubagentMessage(msg map[string]any, mode, selfID string) bool {
	if mode == "none" || (msg["senderType"] == "user" && msg["senderId"] == selfID) {
		return false
	}
	if mode == "all" {
		return true
	}
	mentions, _ := msg["mentions"].([]any)
	for _, raw := range mentions {
		mention, _ := raw.(map[string]any)
		if mention["type"] == "user" && mention["id"] == selfID {
			return true
		}
	}
	return false
}

func watchSubagent(ctx context.Context, c *client.SyfoClient, flags *parsedArgs, streams IO, taskID string, afterSeq int64) (int, error) {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	stream, mode := flags.bools["stream"], flags.strings["notify"]
	var encoder *json.Encoder
	var writeErr error
	var selfID string
	if stream {
		encoder = json.NewEncoder(streams.Stdout)
		if mode != "none" {
			session, err := c.GetSession(ctx)
			if err != nil {
				return 1, err
			}
			user, _ := session["user"].(map[string]any)
			selfID = strField(user, "id")
			if selfID == "" {
				return 1, fmt.Errorf("Cannot filter notifications without the signed-in Syfo user ID")
			}
		}
	}
	progress := streams.Stdout
	if flags.bools["json"] || stream {
		progress = streams.Stderr
	}
	var progressMu sync.Mutex
	statuses, _ := subagentTriggers(flags)
	result, err := service.WatchSubagentTask(ctx, c, service.WatchSubagentOptions{
		ServerSlug: flags.strings["server"], TaskID: taskID, AfterSeq: afterSeq, TriggerStatuses: statuses,
		PollInterval:   time.Duration(flags.ints["poll-interval"]) * time.Second,
		ClaimTimeout:   time.Duration(flags.ints["claim-timeout"]) * time.Second,
		Timeout:        time.Duration(flags.ints["timeout"]) * time.Second,
		SkipTranscript: stream,
		OnWSStatus: func(status string, err error) {
			progressMu.Lock()
			defer progressMu.Unlock()
			if err != nil {
				fmt.Fprintf(progress, "[subagent] connection %s: %v\n", status, err)
			} else {
				fmt.Fprintf(progress, "[subagent] connection %s\n", status)
			}
		},
		OnTaskStatus: func(prev, next string, _ *service.SubagentTaskSnapshot) {
			progressMu.Lock()
			defer progressMu.Unlock()
			fmt.Fprintf(progress, "[subagent] status %s -> %s\n", prev, next)
		},
		OnClaimed: func(by string, _ *service.SubagentTaskSnapshot, _ map[string]any) {
			progressMu.Lock()
			defer progressMu.Unlock()
			fmt.Fprintf(progress, "[subagent] claimed by %s\n", by)
		},
		OnMessage: func(msg map[string]any) {
			progressMu.Lock()
			defer progressMu.Unlock()
			if !stream {
				printSubagentMessage(progress, msg)
				return
			}
			if writeErr != nil || !notifySubagentMessage(msg, mode, selfID) {
				return
			}
			writeErr = encoder.Encode(subagentMessageEvent{
				Event: "message", TaskID: taskID, MessageID: strField(msg, "id"), Seq: msg["seq"],
				Sender: strField(msg, "senderName"), SenderType: strField(msg, "senderType"),
				SenderID: strField(msg, "senderId"), Content: strField(msg, "content"),
			})
			if writeErr != nil {
				stop()
			}
		},
	})
	if writeErr != nil {
		return 1, writeErr
	}
	if err != nil {
		return 1, err
	}
	if stream {
		event := "completed"
		if result.TimedOut {
			event = "timeout"
		}
		if err := encoder.Encode(subagentEndEvent{
			Event: event, TaskID: taskID, Status: result.Task.Status,
			NextAfterSeq: result.NextAfterSeq, TimeoutReason: result.TimeoutReason,
		}); err != nil {
			return 1, err
		}
	} else if flags.bools["json"] {
		if err := emitJSON(streams.Stdout, result); err != nil {
			return 1, err
		}
	} else {
		if result.Triggered {
			fmt.Fprintf(streams.Stdout, "=== SUBAGENT TRIGGERED (status=%s) ===\n", result.TriggerStatus)
		} else {
			fmt.Fprintf(streams.Stdout, "=== SUBAGENT TIMED OUT (%s) ===\n", result.TimeoutReason)
		}
		status := ""
		if result.Task != nil {
			status = result.Task.Status
		}
		fmt.Fprintf(streams.Stdout, "Task ID: %s\nStatus: %s\nnextAfterSeq: %d\nMessages:\n", taskID, status, result.NextAfterSeq)
		if len(result.Messages) == 0 {
			fmt.Fprintln(streams.Stdout, "(no messages)")
		}
		for _, msg := range result.Messages {
			printSubagentMessage(streams.Stdout, msg)
		}
		fmt.Fprintf(streams.Stdout, "Approve: syfo-bridge subagent approve %s\nReopen: syfo-bridge subagent reopen %s '<feedback>'\n", taskID, taskID)
	}
	if result.TimedOut {
		return 2, nil
	}
	return 0, nil
}
