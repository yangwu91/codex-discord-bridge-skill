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
test "$7" = "--sandbox"
input=$(cat)
case "$input" in
  first) test "$8" = "read-only"; test "$9" = "--output-schema"; test -f "${10}" ;;
  next) test "$8" = "danger-full-access"; test "$9" = "resume"; test "${10}" = "` + id + `" ;;
  *) exit 1 ;;
esac
printf '%s\n' '{"type":"thread.started","thread_id":"` + id + `"}' \
  '{"type":"item.started","item":{"type":"command_execution","command":"pwd","status":"in_progress"}}' \
  '{"type":"item.completed","item":{"type":"command_execution","command":"pwd","status":"completed","exit_code":0,"aggregated_output":"command output"}}' \
  '{"type":"item.completed","item":{"type":"agent_message","text":"mock decision"}}' \
  '{"type":"turn.completed"}'
`
	root := t.TempDir()
	cli := filepath.Join(root, "codex-fixture")
	if err := os.WriteFile(cli, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	var activities []Activity
	runner := Runner{Executable: cli, OnActivity: func(activity Activity) { activities = append(activities, activity) }}
	var saved string
	for _, turn := range []struct {
		prompt  string
		sandbox SandboxMode
	}{{"first", ReadOnly}, {"next", FullAccess}} {
		result, err := runner.Turn(context.Background(), root, saved, turn.prompt, `{"type":"object"}`, turn.sandbox, func(session string) error {
			saved = session
			return nil
		})
		if err != nil || result != "mock decision" || saved != id {
			t.Fatalf("turn %s got %q, %q, %v", turn.prompt, result, saved, err)
		}
	}
	if len(activities) != 4 || activities[0].Workspace != root || activities[0].Session != id ||
		activities[0].Phase != "started" || activities[1].Phase != "completed" ||
		activities[1].Detail != "pwd" || activities[1].ExitCode == nil || *activities[1].ExitCode != 0 {
		t.Fatalf("wrong activity events: %+v", activities)
	}
}
