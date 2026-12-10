package mentions

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Mention represents a resolved Syfo agent or user mention.
type Mention struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// Candidate maps a searchable alias to a Mention.
type Candidate struct {
	Alias   string
	Mention Mention
}

// ResolveOptions provides workspace principals and channel scoping for mention resolution.
type ResolveOptions struct {
	Agents        []map[string]any
	Members       []map[string]any
	ExplicitNames []string
	MemberKeys    map[string]bool
}

// ResolveResult contains rewritten Markdown content and mention metadata.
type ResolveResult struct {
	Content    string    `json:"content"`
	Mentions   []Mention `json:"mentions"`
	Unresolved []string  `json:"unresolved"`
	Ambiguous  []string  `json:"ambiguous"`
}

var (
	existingMentionRe = regexp.MustCompile(`^\[@((?:\\.|[^\]])+)\]\(syfo:(agent|user)/([A-Za-z0-9_-]+)\)`)
	mentionTokenRe    = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_-]+(?:\.[\p{L}\p{M}\p{N}_-]+)*`)
	fenceStartRe      = regexp.MustCompile(`^ {0,3}(` + "`" + `{3,}|~{3,})([^\r\n]*)(?:\r?\n|$)`)
)

func isIdentifierRune(r rune) bool {
	if r == 0 {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r) || r == '_' || r == '-'
}

func fencedCodeEnd(source string, start int) int {
	if start != 0 && source[start-1] != '\n' {
		return start
	}
	sub := source[start:]
	m := fenceStartRe.FindStringSubmatchIndex(sub)
	if m == nil {
		return start
	}
	fence := sub[m[2]:m[3]]
	info := sub[m[4]:m[5]]
	if fence[0] == '`' && strings.ContainsRune(info, '`') {
		return start
	}
	afterOpen := start + m[1]
	closerPattern := fmt.Sprintf(`(?m)^ {0,3}%c{%d,}[ \t]*\r?$`, fence[0], len(fence))
	closerRe := regexp.MustCompile(closerPattern)
	if loc := closerRe.FindStringIndex(source[afterOpen:]); loc != nil {
		return afterOpen + loc[1]
	}
	return len(source)
}

func inlineCodeEnd(source string, start int) int {
	end := start + 1
	for end < len(source) && source[end] == '`' {
		end++
	}
	delimiter := source[start:end]
	searchFrom := end
	for searchFrom < len(source) {
		idx := strings.Index(source[searchFrom:], delimiter)
		if idx < 0 {
			break
		}
		closeIdx := searchFrom + idx
		prevTick := closeIdx > 0 && source[closeIdx-1] == '`'
		afterIdx := closeIdx + len(delimiter)
		nextTick := afterIdx < len(source) && source[afterIdx] == '`'
		if !prevTick && !nextTick {
			return afterIdx
		}
		searchFrom = closeIdx + 1
	}
	return end
}

func mentionContinues(source string, byteIndex int) bool {
	if byteIndex >= len(source) {
		return false
	}
	r, size := utf8.DecodeRuneInString(source[byteIndex:])
	if isIdentifierRune(r) {
		return true
	}
	if r == '.' && byteIndex+size < len(source) {
		nextR, _ := utf8.DecodeRuneInString(source[byteIndex+size:])
		return isIdentifierRune(nextR)
	}
	return false
}

// EscapeMentionLabel escapes Markdown link label special characters.
func EscapeMentionLabel(label string) string {
	var b strings.Builder
	for _, r := range label {
		switch r {
		case '[', ']', '(', ')', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// UnescapeMentionLabel reverses EscapeMentionLabel.
func UnescapeMentionLabel(label string) string {
	var b strings.Builder
	for i := 0; i < len(label); i++ {
		if label[i] == '\\' && i+1 < len(label) {
			switch label[i+1] {
			case '[', ']', '(', ')', '\\':
				b.WriteByte(label[i+1])
				i++
				continue
			}
		}
		b.WriteByte(label[i])
	}
	return b.String()
}

// FormatMentionMarkdown formats a Mention as a Syfo structured Markdown link.
func FormatMentionMarkdown(m Mention) string {
	return fmt.Sprintf("[@%s](syfo:%s/%s)", EscapeMentionLabel(m.Name), m.Type, m.ID)
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

// BuildMentionIndex builds alias candidates sorted longest-first.
func BuildMentionIndex(agents, members []map[string]any) []Candidate {
	var candidates []Candidate
	seenKey := make(map[string]bool)

	addAlias := func(alias string, mention Mention) {
		clean := strings.TrimSpace(alias)
		if clean == "" {
			return
		}
		key := clean + "::" + mention.Type + "::" + mention.ID
		if seenKey[key] {
			return
		}
		seenKey[key] = true
		candidates = append(candidates, Candidate{Alias: clean, Mention: mention})
	}

	for _, agent := range agents {
		id := strField(agent, "id")
		if id == "" {
			continue
		}
		canonical := strField(agent, "displayName")
		if canonical == "" {
			canonical = strField(agent, "name")
		}
		if canonical == "" {
			canonical = id
		}
		mention := Mention{ID: id, Name: canonical, Type: "agent"}
		addAlias(strField(agent, "displayName"), mention)
		addAlias(strField(agent, "name"), mention)
	}

	for _, member := range members {
		id := strField(member, "userId")
		if id == "" {
			id = strField(member, "id")
		}
		if id == "" {
			continue
		}
		canonical := strField(member, "name")
		if canonical == "" {
			canonical = strField(member, "accountName")
		}
		if canonical == "" {
			canonical = strField(member, "handle")
		}
		if canonical == "" {
			canonical = id
		}
		mention := Mention{ID: id, Name: canonical, Type: "user"}
		addAlias(strField(member, "name"), mention)
		addAlias(strField(member, "handle"), mention)
		addAlias(strField(member, "accountName"), mention)
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		return utf8.RuneCountInString(candidates[i].Alias) > utf8.RuneCountInString(candidates[j].Alias)
	})
	return candidates
}

func selectMention(candidates []Candidate, name string, memberKeys map[string]bool) *Mention {
	var exact []Candidate
	for _, c := range candidates {
		if c.Alias == name {
			exact = append(exact, c)
		}
	}
	matches := candidates
	if len(exact) > 0 {
		matches = exact
	}
	if memberKeys != nil {
		var scoped []Candidate
		for _, c := range matches {
			if memberKeys[c.Mention.Type+":"+c.Mention.ID] {
				scoped = append(scoped, c)
			}
		}
		if len(scoped) > 0 {
			matches = scoped
		}
	}
	unique := make(map[string]Mention)
	var last Mention
	for _, c := range matches {
		k := c.Mention.Type + ":" + c.Mention.ID
		unique[k] = c.Mention
		last = c.Mention
	}
	if len(unique) == 1 {
		return &last
	}
	return nil
}

// ResolveMentions rewrites @mentions outside Markdown code and escapes without guessing ambiguous recipients.
func ResolveMentions(text string, opts ResolveOptions) ResolveResult {
	index := BuildMentionIndex(opts.Agents, opts.Members)
	principals := make(map[string]Mention)
	for _, agent := range opts.Agents {
		if id := strField(agent, "id"); id != "" {
			name := strField(agent, "displayName")
			if name == "" {
				name = strField(agent, "name")
			}
			if name == "" {
				name = id
			}
			principals["agent:"+id] = Mention{ID: id, Type: "agent", Name: name}
		}
	}
	for _, member := range opts.Members {
		id := strField(member, "userId")
		if id == "" {
			id = strField(member, "id")
		}
		if id != "" {
			name := strField(member, "name")
			if name == "" {
				name = strField(member, "accountName")
			}
			if name == "" {
				name = strField(member, "handle")
			}
			if name == "" {
				name = id
			}
			principals["user:"+id] = Mention{ID: id, Type: "user", Name: name}
		}
	}

	mentionOrder := make([]string, 0)
	mentionMap := make(map[string]Mention)
	unresolved := make([]string, 0)
	ambiguous := make([]string, 0)

	addUnique := func(list *[]string, value string) {
		for _, existing := range *list {
			if existing == value {
				return
			}
		}
		*list = append(*list, value)
	}
	recordMention := func(m Mention) {
		key := m.Type + ":" + m.ID
		if _, exists := mentionMap[key]; !exists {
			mentionOrder = append(mentionOrder, key)
		}
		mentionMap[key] = m
	}

	var out strings.Builder
	pos := 0
	for pos < len(text) {
		if fEnd := fencedCodeEnd(text, pos); fEnd > pos {
			out.WriteString(text[pos:fEnd])
			pos = fEnd
			continue
		}
		if text[pos] == '\\' && pos+1 < len(text) {
			_, nextSize := utf8.DecodeRuneInString(text[pos+1:])
			out.WriteString(text[pos : pos+1+nextSize])
			pos += 1 + nextSize
			continue
		}
		if text[pos] == '`' {
			end := inlineCodeEnd(text, pos)
			out.WriteString(text[pos:end])
			pos = end
			continue
		}
		if strings.HasPrefix(text[pos:], "[@") {
			if match := existingMentionRe.FindStringSubmatch(text[pos:]); match != nil {
				key := match[2] + ":" + match[3]
				if p, ok := principals[key]; ok {
					recordMention(p)
				} else {
					recordMention(Mention{
						Name: UnescapeMentionLabel(match[1]),
						Type: match[2],
						ID:   match[3],
					})
				}
				out.WriteString(match[0])
				pos += len(match[0])
				continue
			}
		}

		var prevRune rune
		if pos > 0 {
			prevRune, _ = utf8.DecodeLastRuneInString(text[:pos])
		}
		if text[pos] == '@' && !isIdentifierRune(prevRune) && prevRune != '.' && prevRune != '[' {
			var candidates []Candidate
			bestRuneLen := 0
			bestByteLen := 0
			afterAt := text[pos+1:]
			for _, cand := range index {
				candRuneLen := utf8.RuneCountInString(cand.Alias)
				if candRuneLen < bestRuneLen {
					break
				}
				// Extract candRuneLen runes from afterAt
				sliceByteLen := 0
				runesTaken := 0
				for runesTaken < candRuneLen && sliceByteLen < len(afterAt) {
					_, sz := utf8.DecodeRuneInString(afterAt[sliceByteLen:])
					sliceByteLen += sz
					runesTaken++
				}
				if runesTaken < candRuneLen {
					continue
				}
				name := afterAt[:sliceByteLen]
				if !strings.EqualFold(name, cand.Alias) {
					continue
				}
				if mentionContinues(text, pos+1+sliceByteLen) {
					continue
				}
				bestRuneLen = candRuneLen
				bestByteLen = sliceByteLen
				candidates = append(candidates, cand)
			}
			if len(candidates) > 0 {
				name := afterAt[:bestByteLen]
				mention := selectMention(candidates, name, opts.MemberKeys)
				if mention != nil {
					out.WriteString(FormatMentionMarkdown(*mention))
					recordMention(*mention)
				} else {
					out.WriteString(text[pos : pos+1+bestByteLen])
					addUnique(&ambiguous, name)
				}
				pos += 1 + bestByteLen
				continue
			}
			if tok := mentionTokenRe.FindString(afterAt); tok != "" {
				addUnique(&unresolved, tok)
			}
		}

		r, sz := utf8.DecodeRuneInString(text[pos:])
		out.WriteRune(r)
		pos += sz
	}

	content := out.String()
	for _, rawName := range opts.ExplicitNames {
		clean := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rawName), "@"))
		if clean == "" {
			continue
		}
		var candidates []Candidate
		for _, c := range index {
			if strings.EqualFold(c.Alias, clean) {
				candidates = append(candidates, c)
			}
		}
		if len(candidates) == 0 {
			addUnique(&unresolved, clean)
			continue
		}
		mention := selectMention(candidates, clean, opts.MemberKeys)
		if mention == nil {
			addUnique(&ambiguous, clean)
			continue
		}
		key := mention.Type + ":" + mention.ID
		if _, exists := mentionMap[key]; !exists {
			recordMention(*mention)
			content = strings.TrimSpace(FormatMentionMarkdown(*mention) + " " + content)
		}
	}

	resolved := make([]Mention, 0, len(mentionOrder))
	for _, key := range mentionOrder {
		resolved = append(resolved, mentionMap[key])
	}
	return ResolveResult{
		Content:    content,
		Mentions:   resolved,
		Unresolved: unresolved,
		Ambiguous:  ambiguous,
	}
}
