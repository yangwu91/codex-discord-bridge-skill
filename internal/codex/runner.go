package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type Runner struct{ Executable string }

var sessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (r Runner) Turn(ctx context.Context, workspace, session, prompt, schema string, record func(string) error) (string, error) {
	exe, err := resolve(r.Executable)
	if err != nil {
		return "", err
	}
	args := []string{
		"exec", "--json", "--skip-git-repo-check", "--ignore-user-config",
		"-c", `approval_policy="never"`, "-c", `sandbox_mode="read-only"`,
	}
	if session != "" {
		if !sessionIDPattern.MatchString(session) {
			return "", errors.New("saved Codex session ID is invalid")
		}
		args = append(args, "resume", session, "-")
	} else {
		file, err := os.CreateTemp("", "codex-discord-schema-*.json")
		if err != nil {
			return "", err
		}
		defer os.Remove(file.Name())
		_, writeErr := io.WriteString(file, schema)
		closeErr := file.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			return "", err
		}
		args = append(args, "--output-schema", file.Name(), "-")
	}

	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = workspace
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	cleanup, err := startManaged(cmd)
	if err != nil {
		return "", errors.New("cannot start Codex CLI; check codex_cli and executable permissions")
	}
	defer cleanup()

	result, eventErr := readTurn(stdout, session, record)
	if eventErr != nil {
		_ = cmd.Cancel()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if eventErr != nil {
		return "", eventErr
	}
	if waitErr != nil {
		return "", errors.New("Codex CLI exited unsuccessfully; check local Codex sign-in and quota")
	}
	return result, nil
}

func resolve(configured string) (string, error) {
	if configured != "" {
		if exe, err := exec.LookPath(configured); err == nil {
			return exe, nil
		}
		return "", errors.New("configured Codex CLI executable is unavailable")
	}
	if exe, err := exec.LookPath("codex"); err == nil {
		return exe, nil
	}
	if runtime.GOOS == "darwin" {
		const desktop = "/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"
		if exe, err := exec.LookPath(desktop); err == nil {
			return exe, nil
		}
	}
	return "", errors.New("Codex CLI was not found; set codex_cli in config.json")
}

func readTurn(stdout io.Reader, session string, record func(string) error) (string, error) {
	var result string
	var completed, started bool
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		var event struct {
			Type   string `json:"type"`
			Thread string `json:"thread_id"`
			Item   struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			return "", errors.New("Codex CLI returned invalid JSON events")
		}
		switch event.Type {
		case "thread.started":
			if !sessionIDPattern.MatchString(event.Thread) || (session != "" && session != event.Thread) {
				return "", errors.New("Codex CLI reported an unexpected session ID")
			}
			if err := record(event.Thread); err != nil {
				return "", err
			}
			session, started = event.Thread, true
		case "item.completed":
			if event.Item.Type == "agent_message" {
				result = event.Item.Text
			}
		case "turn.completed":
			completed = true
		case "turn.failed":
			return "", errors.New("Codex turn failed; check local Codex sign-in and quota")
		}
	}
	if scanner.Err() != nil {
		return "", errors.New("cannot read Codex CLI output")
	}
	if !started || !completed || strings.TrimSpace(result) == "" {
		return "", errors.New("Codex CLI did not complete a session turn with a response")
	}
	return result, nil
}
