//go:build darwin || linux

package codex

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRunnerStartsAndResumesTheRecordedCodexSession(t *testing.T) {
	const id = "91606344-0cad-48fa-aedb-7289420ce898"
	const script = `#!/bin/sh
set -eu
test "$1" = "exec"
test "$2" = "--json"
input=$(cat)
case "$input" in
  first) test "$9" = "--output-schema"; test -f "${10}" ;;
  next) test "$9" = "resume"; test "${10}" = "` + id + `" ;;
  *) exit 1 ;;
esac
printf '%s\n' '{"type":"thread.started","thread_id":"` + id + `"}' \
  '{"type":"item.completed","item":{"type":"agent_message","text":"mock decision"}}' \
  '{"type":"turn.completed"}'
`
	root := t.TempDir()
	cli := filepath.Join(root, "codex-fixture")
	if err := os.WriteFile(cli, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	runner := Runner{Executable: cli}
	var saved string
	for _, prompt := range []string{"first", "next"} {
		result, err := runner.Turn(context.Background(), root, saved, prompt, `{"type":"object"}`, func(session string) error {
			saved = session
			return nil
		})
		if err != nil || result != "mock decision" || saved != id {
			t.Fatalf("turn %s got %q, %q, %v", prompt, result, saved, err)
		}
	}
}
