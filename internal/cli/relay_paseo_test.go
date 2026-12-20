//go:build !windows

package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRelayPaseo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("TMPDIR", dir)
	const agent = "fb1f82e5-b966-4cb4-88dc-309ea54740fc"
	t.Setenv("DESTINATION", agent)
	// Simulate an agent that accepts the first prompt and rejects the second.
	const receiver = `#!/bin/sh
set -eu
[ "$1 $2 $3 $4 $5 $6" = "send $DESTINATION --no-wait --behavior steer --prompt-file" ]
[ "$#" = 7 ]
[ ! -e "$TMPDIR/received" ] || exit 3
while IFS= read -r line || [ -n "$line" ]; do printf '%s\n' "$line"; done < "$7" > "$TMPDIR/received"
`
	if err := os.WriteFile(filepath.Join(dir, "paseo"), []byte(receiver), 0700); err != nil {
		t.Fatal(err)
	}
	flags, err := parseArgs([]string{"subagent", "relay", "paseo", agent})
	if err != nil {
		t.Fatal(err)
	}
	code, err := relaySubagent(context.Background(), flags, strings.NewReader(question+"\n"+complete+"\n"), io.Discard)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("missing rejection: %d %v", code, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "received"))
	if err != nil || !strings.Contains(string(got), question) {
		t.Fatalf("missing question: %s %v", got, err)
	}
	if files, err := filepath.Glob(filepath.Join(dir, "syfo-watch-*")); err != nil || len(files) > 0 {
		t.Fatalf("left prompt files: %v %v", files, err)
	}
}
