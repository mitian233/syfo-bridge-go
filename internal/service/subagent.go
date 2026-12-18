package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/mentions"
	"github.com/mitian233/syfo-bridge-go/internal/realtime"
	"github.com/mitian233/syfo-bridge-go/internal/targets"
)

type SubagentTaskSnapshot struct {
	TaskID            string         `json:"taskId"`
	TaskNumber        int64          `json:"taskNumber,omitempty"`
	ChannelTaskNumber int64          `json:"channelTaskNumber,omitempty"`
	Status            string         `json:"status"`
	Title             string         `json:"title"`
	ChannelID         string         `json:"channelId"`
	AnchorMessageID   string         `json:"anchorMessageId"`
	ThreadTarget      string         `json:"threadTarget"`
	Assignee          map[string]any `json:"assignee,omitempty"`
	Claimed           bool           `json:"claimed"`
	ClaimedAt         string         `json:"claimedAt,omitempty"`
	CompletedAt       string         `json:"completedAt,omitempty"`
	NextAction        string         `json:"nextAction,omitempty"`
	ResumeTrigger     string         `json:"resumeTrigger,omitempty"`
	UpdatedAt         string         `json:"updatedAt,omitempty"`
	LastProgressAt    string         `json:"lastProgressAt,omitempty"`
	RawTask           map[string]any `json:"task,omitempty"`
}

var reviewStatuses = []string{"in_review", "done", "closed"}

func statusIn(status string, statuses []string) bool {
	for _, s := range statuses {
		if status == s {
			return true
		}
	}
	return false
}

func NormalizeSubagentTask(raw map[string]any) *SubagentTaskSnapshot {
	if task := mapVal(raw, "task"); task != nil {
		raw = task
	}
	s := &SubagentTaskSnapshot{TaskID: strVal(raw, "id"), TaskNumber: int64(numVal(raw, "taskNumber")), ChannelTaskNumber: int64(numVal(raw, "channelTaskNumber")), Status: strVal(raw, "status"), Title: strVal(raw, "title"), ChannelID: strVal(raw, "channelId"), AnchorMessageID: strVal(raw, "anchorMessageId"), ClaimedAt: strVal(raw, "claimedAt"), CompletedAt: strVal(raw, "completedAt"), NextAction: strVal(raw, "nextAction"), ResumeTrigger: strVal(raw, "resumeTrigger"), UpdatedAt: strVal(raw, "updatedAt"), LastProgressAt: strVal(raw, "lastProgressAt"), RawTask: raw}
	s.ThreadTarget = s.ChannelID
	if parent := firstNonEmpty(strVal(raw, "anchorParentMessageId"), s.AnchorMessageID); parent != "" {
		s.ThreadTarget = "thread:" + parent
	}
	a := mapVal(raw, "assignee")
	s.Assignee = map[string]any{}
	for k, v := range map[string]string{"type": firstNonEmpty(strVal(a, "type"), strVal(raw, "assigneeType")), "id": firstNonEmpty(strVal(a, "id"), strVal(raw, "assigneeId")), "handle": firstNonEmpty(strVal(a, "handle"), strVal(a, "accountHandle"), strVal(a, "name"), strVal(raw, "assigneeHandle"), strVal(raw, "assigneeAccountHandle"))} {
		if v != "" {
			s.Assignee[k] = v
		}
	}
	s.Claimed = s.Status == "in_progress" || s.ClaimedAt != "" || statusIn(s.Status, reviewStatuses)
	return s
}
func (s *SubagentTaskSnapshot) target() *targets.ResolvedTarget {
	t := &targets.ResolvedTarget{Kind: "channel"}
	if strings.HasPrefix(s.ThreadTarget, "thread:") {
		parent := strings.TrimPrefix(s.ThreadTarget, "thread:")
		t.Kind = "thread"
		t.ParentMessageID = &parent
		if strVal(s.RawTask, "anchorParentMessageId") == "" {
			return t
		}
	}
	if s.ChannelID != "" {
		t.ChannelID = &s.ChannelID
	}
	return t
}
func readSubagent(ctx context.Context, c *client.SyfoClient, slug, id string) (*SubagentTaskSnapshot, error) {
	raw, err := c.GetTask(ctx, slug, id)
	if err != nil {
		return nil, err
	}
	s := NormalizeSubagentTask(raw)
	if s.TaskID == "" || s.ThreadTarget == "" {
		return nil, fmt.Errorf("Task %s is missing its ID or message target", id)
	}
	return s, nil
}
func latestSeq(ctx context.Context, c *client.SyfoClient, slug string, s *SubagentTaskSnapshot) (int64, error) {
	t := s.target()
	limit := 1
	var res map[string]any
	var err error
	if t.ParentMessageID != nil {
		res, err = c.GetThread(ctx, slug, *t.ParentMessageID, client.GetThreadOptions{Limit: &limit})
		if st, _ := client.ErrorStatus(err); st == 404 {
			return 0, nil
		}
	} else {
		res, err = c.ListMessages(ctx, slug, s.ChannelID, client.ListMessagesOptions{Limit: &limit})
	}
	var last int64
	for _, m := range mapSlice(res, "messages") {
		if seq, ok := extractSafeInt(m["seq"]); ok && seq > last && (t.ParentMessageID == nil || strVal(m, "id") != *t.ParentMessageID) {
			last = seq
		}
	}
	return last, err
}
func metadata(next, resume, reviewer string) map[string]any {
	fields := map[string]any{}
	if next != "" {
		fields["nextAction"] = next
	}
	if resume != "" {
		fields["resumeTrigger"] = resume
	}
	if reviewer != "" {
		fields["reviewerPrincipalId"] = reviewer
	}
	return fields
}
func assigneeMention(ctx context.Context, c *client.SyfoClient, slug, name string, a *client.TaskAssignee) (string, error) {
	if name != "" && !targets.IsUUID(name) {
		return name, nil
	}
	id, kind := name, ""
	if a != nil {
		id, kind = a.ID, a.Type
	}
	if id == "" {
		return "", nil
	}
	dir, err := targets.LoadDirectory(ctx, c, slug)
	if err != nil {
		return "", err
	}
	for _, candidate := range mentions.BuildMentionIndex(dir.Agents, dir.Members) {
		m := candidate.Mention
		if m.ID == id && (kind == "" || m.Type == kind) {
			return candidate.Alias, nil
		}
	}
	return "", nil
}
func cleanName(name string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "@"))
}

type StartSubagentOptions struct {
	ServerSlug, Channel, Title, MessageID, AssigneeName string
	Assignee                                            *client.TaskAssignee
	AttachmentIDs, ExplicitMentions                     []string
	ArtifactReferences                                  []any
	NoAutoMention                                       bool
	NextAction, ResumeTrigger, ReviewerPrincipalID      string
}
type StartSubagentResult struct {
	Task         *SubagentTaskSnapshot `json:"task"`
	ThreadTarget string                `json:"threadTarget"`
	LastSeq      int64                 `json:"lastSeq"`
}

func StartSubagentTask(ctx context.Context, c *client.SyfoClient, o StartSubagentOptions) (*StartSubagentResult, error) {
	slug, err := c.GetDefaultServer(o.ServerSlug)
	if err != nil {
		return nil, err
	}
	name := cleanName(o.AssigneeName)
	if (name == "") == (o.Assignee == nil) {
		return nil, fmt.Errorf("Provide exactly one assignee")
	}
	var raw map[string]any
	if o.MessageID != "" {
		if o.Channel != "" || o.Title != "" || len(o.AttachmentIDs)+len(o.ExplicitMentions)+len(o.ArtifactReferences) > 0 {
			return nil, fmt.Errorf("Cannot specify message content when converting a message")
		}
		raw, err = c.ConvertMessageToTask(ctx, slug, o.MessageID)
	} else {
		if strings.TrimSpace(o.Channel) == "" || strings.TrimSpace(o.Title) == "" {
			return nil, fmt.Errorf("Provide a channel and title or a message ID")
		}
		if !o.NoAutoMention {
			alias, e := assigneeMention(ctx, c, slug, name, o.Assignee)
			if e != nil {
				return nil, e
			}
			if alias != "" {
				o.ExplicitMentions = append(o.ExplicitMentions, alias)
			}
		}
		raw, err = CreateTask(ctx, c, slug, o.Channel, o.Title, o.AttachmentIDs, o.ExplicitMentions, o.ArtifactReferences)
	}
	if err != nil {
		return nil, err
	}
	s := NormalizeSubagentTask(raw)
	id := s.TaskID
	if id == "" {
		return nil, fmt.Errorf("Created task response missing task ID")
	}
	assigned, err := AssignTask(ctx, c, slug, id, name, o.Assignee)
	if err != nil {
		return nil, fmt.Errorf("Created task %s but assignment failed: %w", id, err)
	}
	if fields := metadata(o.NextAction, o.ResumeTrigger, o.ReviewerPrincipalID); len(fields) > 0 {
		if _, err = c.UpdateTaskMetadata(ctx, slug, id, fields); err != nil {
			return nil, fmt.Errorf("Assigned task %s but metadata update failed: %w", id, err)
		}
	}
	if fresh, e := readSubagent(ctx, c, slug, id); e == nil {
		s = fresh
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	} else {
		for key, val := range NormalizeSubagentTask(assigned).RawTask {
			s.RawTask[key] = val
		}
		s = NormalizeSubagentTask(s.RawTask)
	}
	out := &StartSubagentResult{Task: s, ThreadTarget: s.ThreadTarget}
	if o.MessageID != "" {
		out.LastSeq, err = latestSeq(ctx, c, slug, s)
		if err != nil {
			return nil, fmt.Errorf("Assigned task %s but failed to read thread: %w", id, err)
		}
	}
	return out, nil
}

type ApproveSubagentOptions struct {
	ServerSlug, TaskID, Message     string
	ExplicitMentions, AttachmentIDs []string
}
type ApproveSubagentResult struct {
	Task     *SubagentTaskSnapshot `json:"task"`
	Sent     map[string]any        `json:"sent,omitempty"`
	Warnings []string              `json:"warnings,omitempty"`
}

func ApproveSubagentTask(ctx context.Context, c *client.SyfoClient, o ApproveSubagentOptions) (*ApproveSubagentResult, error) {
	slug, err := c.GetDefaultServer(o.ServerSlug)
	if err != nil {
		return nil, err
	}
	s, err := readSubagent(ctx, c, slug, o.TaskID)
	if err != nil {
		return nil, err
	}
	out := &ApproveSubagentResult{}
	if o.Message != "" {
		r, e := SendToTarget(ctx, ClientAdapter{c}, SendOptions{ServerSlug: slug, Target: s.ThreadTarget, Text: o.Message, ExplicitMentions: o.ExplicitMentions, AttachmentIDs: o.AttachmentIDs})
		if e != nil {
			return nil, e
		}
		out.Sent = mapVal(r, "sent")
		out.Warnings, _ = r["warnings"].([]string)
	}
	if _, err = c.SetTaskStatus(ctx, slug, o.TaskID, "done"); err != nil {
		return nil, err
	}
	out.Task, err = readSubagent(ctx, c, slug, o.TaskID)
	return out, err
}

type ReopenSubagentOptions struct {
	ServerSlug, TaskID, Feedback, AssigneeName, NextAction, ResumeTrigger string
	Assignee                                                              *client.TaskAssignee
	ExplicitMentions, AttachmentIDs                                       []string
	NoAutoMention                                                         bool
}
type ReopenSubagentResult struct {
	Task         *SubagentTaskSnapshot `json:"task"`
	Sent         map[string]any        `json:"sent"`
	ThreadTarget string                `json:"threadTarget"`
	NextAfterSeq int64                 `json:"nextAfterSeq"`
	Warnings     []string              `json:"warnings"`
}

func ReopenSubagentTask(ctx context.Context, c *client.SyfoClient, o ReopenSubagentOptions) (*ReopenSubagentResult, error) {
	if strings.TrimSpace(o.Feedback) == "" {
		return nil, fmt.Errorf("Provide feedback")
	}
	slug, err := c.GetDefaultServer(o.ServerSlug)
	if err != nil {
		return nil, err
	}
	s, err := readSubagent(ctx, c, slug, o.TaskID)
	if err != nil {
		return nil, err
	}
	name := cleanName(o.AssigneeName)
	a := o.Assignee
	if name != "" || a != nil {
		if _, err = AssignTask(ctx, c, slug, o.TaskID, name, a); err != nil {
			return nil, err
		}
	} else {
		name = cleanName(strVal(s.Assignee, "handle"))
		a = &client.TaskAssignee{Type: strVal(s.Assignee, "type"), ID: strVal(s.Assignee, "id")}
	}
	var warnings []string
	if !o.NoAutoMention {
		alias, e := assigneeMention(ctx, c, slug, name, a)
		if e != nil {
			return nil, e
		}
		if alias != "" {
			o.ExplicitMentions = append(o.ExplicitMentions, alias)
		} else {
			warnings = append(warnings, "Could not resolve the assignee for automatic mention")
		}
	}
	updated, err := UpdateTask(ctx, c, slug, o.TaskID, "todo", metadata(o.NextAction, o.ResumeTrigger, ""))
	if err != nil {
		return nil, err
	}
	if boolVal(updated, "partialSuccess") {
		return nil, fmt.Errorf("Saved task details but failed to reopen task %s: %v", o.TaskID, updated["error"])
	}
	r, err := SendToTarget(ctx, ClientAdapter{c}, SendOptions{ServerSlug: slug, Target: s.ThreadTarget, Text: o.Feedback, ExplicitMentions: o.ExplicitMentions, AttachmentIDs: o.AttachmentIDs})
	if err != nil {
		return nil, fmt.Errorf("Reopened task %s but feedback failed: %w", o.TaskID, err)
	}
	sent := mapVal(r, "sent")
	seq, ok := extractSafeInt(sent["seq"])
	if !ok || seq == 0 {
		seq, err = latestSeq(ctx, c, slug, s)
		if err != nil {
			return nil, err
		}
	}
	fresh, err := readSubagent(ctx, c, slug, o.TaskID)
	if err != nil {
		return nil, err
	}
	w, _ := r["warnings"].([]string)
	return &ReopenSubagentResult{Task: fresh, Sent: sent, ThreadTarget: s.ThreadTarget, NextAfterSeq: seq, Warnings: append(w, warnings...)}, nil
}

type SubagentStatusOptions struct {
	ServerSlug, TaskID string
	AfterSeq           int64
	Limit              int
}
type SubagentStatusResult struct {
	Task           *SubagentTaskSnapshot `json:"task"`
	ThreadTarget   string                `json:"threadTarget"`
	Claimed        bool                  `json:"claimed"`
	ClaimedBy      string                `json:"claimedBy,omitempty"`
	ReadyForReview bool                  `json:"readyForReview"`
	AfterSeq       int64                 `json:"afterSeq"`
	LastSeq        int64                 `json:"lastSeq"`
	MessageCount   int                   `json:"messageCount"`
	Messages       []map[string]any      `json:"messages"`
}
type WatchSubagentOptions struct {
	ServerSlug, TaskID                  string
	AfterSeq                            int64
	PollInterval, Timeout, ClaimTimeout time.Duration
	TriggerStatuses                     []string
	SkipTranscript                      bool // Deliver callbacks and advance the cursor without retaining replies.
	Dial                                realtime.Dialer
	OnWSStatus                          func(string, error)
	OnTaskStatus                        func(prev, next string, snap *SubagentTaskSnapshot)
	OnClaimed                           func(by string, snap *SubagentTaskSnapshot, msg map[string]any)
	OnMessage                           func(map[string]any)
}
type WatchSubagentResult struct {
	SubagentStatusResult
	Triggered     bool   `json:"triggered"`
	TriggerStatus string `json:"triggerStatus,omitempty"`
	TimedOut      bool   `json:"timedOut"`
	TimeoutReason string `json:"timeoutReason,omitempty"`
	NextAfterSeq  int64  `json:"nextAfterSeq"`
}

// The event loop exclusively owns the round, including all user callbacks.
type subagentRound struct {
	WatchSubagentResult
	opts   WatchSubagentOptions
	api    ClientAdapter
	target *targets.ResolvedTarget
	seen   map[string]bool
	// Only HTTP catch-up advances this cursor. A later WS reply can arrive first.
	fetched int64
}

func newRound(ctx context.Context, c *client.SyfoClient, o WatchSubagentOptions) (*subagentRound, error) {
	slug, err := c.GetDefaultServer(o.ServerSlug)
	if err != nil {
		return nil, err
	}
	o.ServerSlug = slug
	if o.AfterSeq < 0 || o.PollInterval < 0 || o.Timeout < 0 || o.ClaimTimeout < 0 {
		return nil, fmt.Errorf("Sequence and durations must be nonnegative")
	}
	if o.PollInterval == 0 {
		o.PollInterval = 4 * time.Second
	}
	if len(o.TriggerStatuses) == 0 {
		o.TriggerStatuses = reviewStatuses
	}
	for _, v := range o.TriggerStatuses {
		if !ValidTaskStatus(v) {
			return nil, fmt.Errorf("Invalid trigger status %q", v)
		}
	}
	r := &subagentRound{opts: o, api: ClientAdapter{c}, seen: make(map[string]bool), fetched: o.AfterSeq}
	r.AfterSeq, r.LastSeq, r.NextAfterSeq = o.AfterSeq, o.AfterSeq, o.AfterSeq
	r.Messages = []map[string]any{}
	if err = r.syncTask(ctx); err != nil {
		return nil, err
	}
	r.target = r.Task.target()
	r.ThreadTarget = r.Task.ThreadTarget
	return r, nil
}
func (r *subagentRound) claim(by string, m map[string]any) {
	if r.Claimed {
		return
	}
	r.Claimed = true
	r.ClaimedBy = by
	r.Task.Claimed = true
	if fn := r.opts.OnClaimed; fn != nil {
		fn(by, r.Task, m)
	}
}
func (r *subagentRound) syncTask(ctx context.Context) error {
	s, err := readSubagent(ctx, r.api.SyfoClient, r.opts.ServerSlug, r.opts.TaskID)
	if err != nil {
		return err
	}
	prev := ""
	if r.Task != nil {
		prev = r.Task.Status
	}
	r.Task = s
	r.ReadyForReview = statusIn(s.Status, reviewStatuses)
	r.Triggered = statusIn(s.Status, r.opts.TriggerStatuses)
	if r.Triggered {
		r.TriggerStatus = s.Status
	}
	s.Claimed = r.Claimed || s.Status == "in_progress" || s.ClaimedAt != "" || r.Triggered
	if fn := r.opts.OnTaskStatus; fn != nil && prev != s.Status {
		fn(prev, s.Status, s)
	}
	if s.Claimed {
		r.claim("status", nil)
	}
	return nil
}
func (r *subagentRound) message(m map[string]any) {
	id := strVal(m, "id")
	seq, ok := extractSafeInt(m["seq"])
	if !ok || seq <= r.AfterSeq || id == "" || r.seen[id] || r.target.ParentMessageID != nil && id == *r.target.ParentMessageID {
		return
	}
	r.seen[id] = true
	msg := FormatMessageSummary(m)
	if !r.opts.SkipTranscript {
		r.Messages = append(r.Messages, msg)
	}
	r.MessageCount++
	if seq > r.LastSeq {
		r.LastSeq = seq
		r.NextAfterSeq = seq
	}
	if fn := r.opts.OnMessage; fn != nil {
		fn(msg)
	}
	a := r.Task.Assignee
	sender := strVal(m, "senderId")
	kind := strVal(a, "type")
	if sender != "" && sender == strVal(a, "id") && (kind == "" || kind == strVal(m, "senderType")) {
		r.claim("reply", msg)
	}
}
func orderMessages(msgs []map[string]any) {
	sort.SliceStable(msgs, func(i, j int) bool { return numVal(msgs[i], "seq") < numVal(msgs[j], "seq") })
}
func (r *subagentRound) syncThread(ctx context.Context, limit int) error {
	msgs, err := realtime.CatchUpTarget(ctx, r.api, r.opts.ServerSlug, r.target, r.fetched)
	if err != nil {
		if code, _ := client.ErrorStatus(err); code == 404 && r.target.ParentMessageID != nil && r.target.ChannelID == nil {
			return nil
		}
		return err
	}
	orderMessages(msgs)
	for _, m := range msgs {
		r.message(m)
		if n, ok := extractSafeInt(m["seq"]); ok && n > r.fetched {
			r.fetched = n
		}
		if limit > 0 && r.MessageCount >= limit {
			break
		}
	}
	return nil
}
func GetSubagentStatus(ctx context.Context, c *client.SyfoClient, o SubagentStatusOptions) (*SubagentStatusResult, error) {
	if o.Limit < 0 {
		return nil, fmt.Errorf("Invalid message limit")
	}
	r, err := newRound(ctx, c, WatchSubagentOptions{ServerSlug: o.ServerSlug, TaskID: o.TaskID, AfterSeq: o.AfterSeq})
	if err != nil {
		return nil, err
	}
	if err = r.syncThread(ctx, o.Limit); err != nil {
		return nil, err
	}
	return &r.SubagentStatusResult, nil
}

type watchEvent struct {
	env    map[string]any
	status string
	err    error
}

func (r *subagentRound) event(env map[string]any) (task, thread bool) {
	p := mapVal(env, "payload")
	subject := mapVal(env, "subject")
	kind := strVal(env, "type")
	id := r.opts.TaskID
	task = strings.HasPrefix(kind, "task.") || strVal(p, "taskId") == id || strVal(mapVal(p, "task"), "id") == id || strVal(subject, "id") == id || strVal(subject, "taskId") == id || strVal(p, "id") == id
	if !realtime.MatchesWatchTarget(env, r.target) {
		return task, false
	}
	if parent := r.target.ParentMessageID; parent != nil && strVal(p, "parentMessageId") == *parent {
		if ch := strVal(p, "threadChannelId"); ch != "" && r.target.ChannelID == nil {
			r.target.ChannelID = &ch
			thread = true
		}
	}
	switch kind {
	case "message.created", "channel.message":
		m := mapVal(p, "message")
		if m == nil {
			m = p
		}
		r.message(m)
		task = true
	case "thread.updated":
		task, thread = true, true
	}
	return task, thread
}

func WatchSubagentTask(ctx context.Context, c *client.SyfoClient, o WatchSubagentOptions) (*WatchSubagentResult, error) {
	var overall, claim <-chan time.Time
	if o.Timeout > 0 {
		timer := time.NewTimer(o.Timeout)
		defer timer.Stop()
		overall = timer.C
	}
	if o.ClaimTimeout > 0 {
		timer := time.NewTimer(o.ClaimTimeout)
		defer timer.Stop()
		claim = timer.C
	}
	r, err := newRound(ctx, c, o)
	if err != nil {
		return nil, err
	}
	if err = r.syncThread(ctx, 0); err != nil {
		return nil, err
	}
	if r.Triggered {
		return &r.WatchSubagentResult, nil
	}
	watchCtx, cancel := context.WithCancel(ctx)
	events := make(chan watchEvent, 64)
	done := make(chan struct{})
	emit := func(e watchEvent) {
		select {
		case events <- e:
		case <-watchCtx.Done():
		}
	}
	go func() {
		defer close(done)
		err := realtime.WatchRealtime(watchCtx, r.api, realtime.WatchOptions{ServerSlug: r.opts.ServerSlug, Dial: o.Dial,
			OnStatus: func(status string, e error) { emit(watchEvent{status: status, err: e}) },
			OnEvent:  func(env, _ map[string]any) { emit(watchEvent{env: env}) },
		})
		if err != nil {
			emit(watchEvent{err: err})
		}
	}()
	defer func() { cancel(); <-done }()
	ticker := time.NewTicker(r.opts.PollInterval)
	defer ticker.Stop()
	for {
		if r.Claimed {
			claim = nil
		}
		task, thread := true, true
		reason := ""
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-overall:
			reason = "timeout"
		case <-claim:
			reason = "claim_timeout"
			claim = nil
		case <-ticker.C:
		case e := <-events:
			if e.status != "" {
				if o.OnWSStatus != nil {
					o.OnWSStatus(e.status, e.err)
				}
				continue
			}
			if e.err != nil {
				return nil, e.err
			}
			task, thread = r.event(e.env)
		}
		if task {
			err = r.syncTask(ctx)
		} else {
			err = nil
		}
		if err == nil && (thread || r.Triggered) {
			err = r.syncThread(ctx, 0)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			code, _ := client.ErrorStatus(err)
			if code == 401 || code == 403 || code == 404 || reason != "" || r.Triggered {
				return nil, err
			}
			if o.OnWSStatus != nil {
				o.OnWSStatus("sync_error", err)
			}
			continue
		}
		if reason == "claim_timeout" && r.Claimed {
			reason = ""
		}
		if r.Triggered || reason != "" {
			if !r.Triggered {
				r.TimedOut = true
				r.TimeoutReason = reason
			}
			orderMessages(r.Messages)
			return &r.WatchSubagentResult, nil
		}
	}
}
