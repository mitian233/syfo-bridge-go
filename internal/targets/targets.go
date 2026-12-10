package targets

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/mitian233/syfo-bridge-go/internal/client"
)

var uuidRe = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsUUID reports whether value is a canonical UUID string.
func IsUUID(value string) bool {
	return uuidRe.MatchString(strings.TrimSpace(value))
}

// Directory holds workspace agents and human members.
type Directory struct {
	Agents  []map[string]any
	Members []map[string]any
}

// API defines the subset of SyfoClient methods needed for target resolution.
type API interface {
	ListAgents(ctx context.Context, slug string) (map[string]any, error)
	ListMembers(ctx context.Context, slug string) (map[string]any, error)
	ListChannels(ctx context.Context, slug string, opts client.ListChannelsOptions) (map[string]any, error)
	GetChannel(ctx context.Context, slug, channelID string) (map[string]any, error)
	ListChannelMembers(ctx context.Context, slug, channelID string) (map[string]any, error)
	OpenDM(ctx context.Context, slug string, target map[string]any) (map[string]any, error)
	GetThread(ctx context.Context, slug, messageID string, opts client.GetThreadOptions) (map[string]any, error)
	CreateThread(ctx context.Context, slug, messageID string) (map[string]any, error)
}

// ResolvedTarget describes a resolved channel, thread, or DM target.
type ResolvedTarget struct {
	Kind            string         `json:"kind"`
	ChannelID       *string        `json:"channelId"`
	ParentMessageID *string        `json:"parentMessageId,omitempty"`
	Channel         map[string]any `json:"channel,omitempty"`
	ParentMessage   map[string]any `json:"parentMessage,omitempty"`
	Peer            map[string]any `json:"peer,omitempty"`
}

// ResolveOptions configures target resolution behavior.
type ResolveOptions struct {
	CreateThreadIfMissing bool
	CreateIfMissing       bool
	Directory             *Directory
}

func mapSlice(m map[string]any, key string) []map[string]any {
	if m == nil {
		return nil
	}
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// LoadDirectory fetches agents and members concurrently for a workspace.
func LoadDirectory(ctx context.Context, api API, slug string) (*Directory, error) {
	var (
		agentsRes  map[string]any
		membersRes map[string]any
		agentsErr  error
		membersErr error
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		agentsRes, agentsErr = api.ListAgents(ctx, slug)
	}()
	go func() {
		defer wg.Done()
		membersRes, membersErr = api.ListMembers(ctx, slug)
	}()
	wg.Wait()
	if agentsErr != nil {
		return nil, agentsErr
	}
	if membersErr != nil {
		return nil, membersErr
	}
	return &Directory{
		Agents:  mapSlice(agentsRes, "agents"),
		Members: mapSlice(membersRes, "members"),
	}, nil
}

type dmChoice struct {
	principalType string
	id            string
	peer          map[string]any
	aliases       []string
}

func resolveDMPeer(who string, dir *Directory, slug string) (*dmChoice, error) {
	var choices []dmChoice
	for _, agent := range dir.Agents {
		if id := strVal(agent, "id"); id != "" {
			choices = append(choices, dmChoice{
				principalType: "agent",
				id:            id,
				peer:          agent,
				aliases:       []string{id, strVal(agent, "name"), strVal(agent, "displayName")},
			})
		}
	}
	for _, member := range dir.Members {
		id := strVal(member, "userId")
		if id == "" {
			id = strVal(member, "id")
		}
		if id != "" {
			choices = append(choices, dmChoice{
				principalType: "user",
				id:            id,
				peer:          member,
				aliases:       []string{id, strVal(member, "name"), strVal(member, "handle"), strVal(member, "accountName")},
			})
		}
	}

	var matches []dmChoice
	for _, entry := range choices {
		for _, alias := range entry.aliases {
			if alias != "" && strings.EqualFold(alias, who) {
				matches = append(matches, entry)
				break
			}
		}
	}
	var exact []dmChoice
	for _, entry := range matches {
		for _, alias := range entry.aliases {
			if alias == who {
				exact = append(exact, entry)
				break
			}
		}
	}
	selected := matches
	if len(exact) > 0 {
		selected = exact
	}
	unique := make(map[string]dmChoice)
	var last dmChoice
	for _, entry := range selected {
		key := entry.principalType + ":" + entry.id
		unique[key] = entry
		last = entry
	}
	if len(unique) > 1 {
		return nil, fmt.Errorf(`DM target "%s" is ambiguous in workspace "%s"`, who, slug)
	}
	if len(unique) == 0 {
		return nil, fmt.Errorf(`Could not find agent or user "%s" in workspace "%s"`, who, slug)
	}
	return &last, nil
}

// ResolveTarget resolves a channel, thread, or DM target string.
func ResolveTarget(ctx context.Context, api API, slug, rawTarget string, opts ResolveOptions) (*ResolvedTarget, error) {
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return nil, errors.New("Target cannot be empty")
	}

	// 1. DM target: dm:@name or dm:<id>
	if strings.HasPrefix(strings.ToLower(target), "dm:") {
		who := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(target[3:]), "@"))
		if who == "" {
			return nil, errors.New("DM target missing agent/user identifier")
		}
		dir := opts.Directory
		if dir == nil {
			var err error
			dir, err = LoadDirectory(ctx, api, slug)
			if err != nil {
				return nil, err
			}
		}
		choice, err := resolveDMPeer(who, dir, slug)
		if err != nil {
			return nil, err
		}
		if opts.CreateIfMissing {
			reqBody := map[string]any{"userId": choice.id}
			if choice.principalType == "agent" {
				reqBody = map[string]any{"agentId": choice.id}
			}
			res, err := api.OpenDM(ctx, slug, reqBody)
			if err != nil {
				return nil, err
			}
			ch, _ := res["channel"].(map[string]any)
			return &ResolvedTarget{
				Kind:      "dm",
				ChannelID: strPtr(strVal(ch, "id")),
				Channel:   ch,
				Peer:      choice.peer,
			}, nil
		}
		chRes, err := api.ListChannels(ctx, slug, client.ListChannelsOptions{IncludeThreads: false})
		if err != nil {
			return nil, err
		}
		var dmChannels []map[string]any
		for _, ch := range mapSlice(chRes, "channels") {
			if strVal(ch, "type") == "dm" {
				dmChannels = append(dmChannels, ch)
			}
		}
		memberships := make([]map[string]any, len(dmChannels))
		errs := make([]error, len(dmChannels))
		var wg sync.WaitGroup
		for i, ch := range dmChannels {
			wg.Add(1)
			go func(idx int, chID string) {
				defer wg.Done()
				memberships[idx], errs[idx] = api.ListChannelMembers(ctx, slug, chID)
			}(i, strVal(ch, "id"))
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
		var matches []map[string]any
		for i, ch := range dmChannels {
			for _, m := range mapSlice(memberships[i], "members") {
				if (choice.principalType == "agent" && strVal(m, "agentId") == choice.id) ||
					(choice.principalType == "user" && strVal(m, "userId") == choice.id) {
					matches = append(matches, ch)
					break
				}
			}
		}
		if len(matches) > 1 {
			return nil, fmt.Errorf(`Multiple DMs found for "%s" in workspace "%s"`, who, slug)
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf(`DM for "%s" not found in workspace "%s"`, who, slug)
		}
		return &ResolvedTarget{
			Kind:      "dm",
			ChannelID: strPtr(strVal(matches[0], "id")),
			Channel:   matches[0],
			Peer:      choice.peer,
		}, nil
	}

	// 2. Thread target: thread:<msgId> or <channel>:<msgId>
	var parentMessageID, channelPrefix string
	if strings.HasPrefix(strings.ToLower(target), "thread:") {
		parentMessageID = strings.TrimSpace(target[len("thread:"):])
	} else if lastColon := strings.LastIndexByte(target, ':'); lastColon > 0 {
		maybeMsgID := strings.TrimSpace(target[lastColon+1:])
		if IsUUID(maybeMsgID) {
			parentMessageID = maybeMsgID
			channelPrefix = strings.TrimSpace(target[:lastColon])
		}
	}

	if parentMessageID != "" {
		if !IsUUID(parentMessageID) {
			return nil, fmt.Errorf(`Thread parent message ID must be a UUID, got "%s"`, parentMessageID)
		}
		var prefix *ResolvedTarget
		if channelPrefix != "" {
			var err error
			prefix, err = ResolveTarget(ctx, api, slug, channelPrefix, ResolveOptions{})
			if err != nil {
				return nil, err
			}
			if prefix.Kind != "channel" {
				return nil, fmt.Errorf(`Thread prefix "%s" is not a channel`, channelPrefix)
			}
		}
		limitOne := 1
		threadRes, err := api.GetThread(ctx, slug, parentMessageID, client.GetThreadOptions{Limit: &limitOne})
		if err != nil {
			return nil, err
		}
		parentMsg, _ := threadRes["parentMessage"].(map[string]any)
		if prefix != nil {
			prefixID := ""
			if prefix.ChannelID != nil {
				prefixID = *prefix.ChannelID
			}
			if strVal(parentMsg, "channelId") != prefixID {
				return nil, fmt.Errorf(`Thread parent "%s" does not belong to channel "%s"`, parentMessageID, channelPrefix)
			}
		}
		ch, _ := threadRes["channel"].(map[string]any)
		resolved := &ResolvedTarget{
			Kind:            "thread",
			ChannelID:       strPtr(strVal(ch, "id")),
			ParentMessageID: strPtr(parentMessageID),
			Channel:         ch,
			ParentMessage:   parentMsg,
		}
		if opts.CreateThreadIfMissing && resolved.ChannelID == nil {
			return CreateResolvedThread(ctx, api, slug, resolved)
		}
		return resolved, nil
	}

	// 3. Direct UUID
	if IsUUID(target) {
		chRes, err := api.GetChannel(ctx, slug, target)
		if err != nil {
			return nil, err
		}
		ch, ok := chRes["channel"].(map[string]any)
		if !ok {
			ch = chRes
		}
		kind := "channel"
		if strVal(ch, "parentMessageId") != "" {
			kind = "thread"
		} else if strVal(ch, "type") == "dm" {
			kind = "dm"
		}
		return &ResolvedTarget{
			Kind:            kind,
			ChannelID:       strPtr(strVal(ch, "id")),
			ParentMessageID: strPtr(strVal(ch, "parentMessageId")),
			Channel:         ch,
		}, nil
	}

	// 4. Channel name (#name or name)
	cleanName := strings.TrimSpace(strings.TrimPrefix(target, "#"))
	chRes, err := api.ListChannels(ctx, slug, client.ListChannelsOptions{IncludeThreads: false})
	if err != nil {
		return nil, err
	}
	channels := mapSlice(chRes, "channels")
	var matched map[string]any
	for _, ch := range channels {
		if strVal(ch, "name") == cleanName {
			matched = ch
			break
		}
	}
	if matched == nil {
		for _, ch := range channels {
			if strings.EqualFold(strings.TrimSpace(strVal(ch, "name")), cleanName) {
				matched = ch
				break
			}
		}
	}
	if matched == nil {
		return nil, fmt.Errorf(`Channel "%s" not found in workspace "%s"`, target, slug)
	}
	kind := "channel"
	if strVal(matched, "type") == "dm" {
		kind = "dm"
	}
	return &ResolvedTarget{
		Kind:      kind,
		ChannelID: strPtr(strVal(matched, "id")),
		Channel:   matched,
	}, nil
}

// CreateResolvedThread creates a thread channel for resolved, handling 409 races by re-reading GetThread.
func CreateResolvedThread(ctx context.Context, api API, slug string, resolved *ResolvedTarget) (*ResolvedTarget, error) {
	parentID := ""
	if resolved.ParentMessageID != nil {
		parentID = *resolved.ParentMessageID
	}
	result, err := api.CreateThread(ctx, slug, parentID)
	if err != nil {
		st, ok := client.ErrorStatus(err)
		if !ok || st != 409 {
			return nil, err
		}
		limitOne := 1
		result, err = api.GetThread(ctx, slug, parentID, client.GetThreadOptions{Limit: &limitOne})
		if err != nil {
			return nil, err
		}
		if _, ok := result["channel"].(map[string]any); !ok {
			return nil, err
		}
	}
	ch, _ := result["channel"].(map[string]any)
	cp := *resolved
	cp.ChannelID = strPtr(strVal(ch, "id"))
	cp.Channel = ch
	return &cp, nil
}
