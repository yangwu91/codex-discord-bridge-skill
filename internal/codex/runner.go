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

type Runner struct {
	Executable string
	OnActivity func(Activity)
}

type Activity struct {
	Workspace string
	Session   string
	Phase     string
	Kind      string
	Status    string
	Detail    string
	ExitCode  *int
}

var sessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (r Runner) Turn(ctx context.Context, workspace, session, prompt, schema string, sandbox SandboxMode, record func(string) error) (string, error) {
	return r.turn(ctx, workspace, session, prompt, schema, sandbox, record, nil)
}

// Classify runs a short stateless request with no project context or shell tool.
func (r Runner) Classify(ctx context.Context, prompt, schema string) (string, error) {
	dir, err := os.MkdirTemp("", "codex-discord-mention-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(dir)
	r.OnActivity = nil
	options := []string{"--ephemeral", "--disable", "shell_tool", "-c", `web_search="disabled"`}
	return r.turn(ctx, dir, "", prompt, schema, ReadOnly, func(string) error { return nil }, options)
}

func (r Runner) turn(ctx context.Context, workspace, session, prompt, schema string, sandbox SandboxMode, record func(string) error, options []string) (string, error) {
	mode, err := ParseSandboxMode(string(sandbox))
	if err != nil {
		return "", err
	}
	exe, err := resolve(r.Executable)
	if err != nil {
		return "", err
	}
	args := []string{
		"exec", "--json", "--skip-git-repo-check", "--ignore-user-config",
		"-c", `approval_policy="never"`, "--sandbox", mode.cliValue(),
	}
	args = append(args, options...)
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

	result, eventErr := readTurn(stdout, workspace, session, record, r.OnActivity)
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

type turnItem struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Command  string `json:"command"`
	Status   string `json:"status"`
	Server   string `json:"server"`
	Tool     string `json:"tool"`
	ExitCode *int   `json:"exit_code"`
}

func (item turnItem) report(observe func(Activity), workspace, session, phase string) {
	if observe == nil {
		return
	}
	event := Activity{Workspace: workspace, Session: session, Phase: phase, Kind: item.Type, Status: item.Status}
	switch item.Type {
	case "command_execution":
		event.Detail = item.Command
		event.ExitCode = item.ExitCode
	case "mcp_tool_call", "dynamic_tool_call":
		event.Detail = strings.Trim(item.Server+"/"+item.Tool, "/")
	case "file_change", "web_search":
	default:
		return
	}
	observe(event)
}

func readTurn(stdout io.Reader, workspace, session string, record func(string) error, observe func(Activity)) (string, error) {
	var result string
	var completed, started bool
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		var event struct {
			Type   string   `json:"type"`
			Thread string   `json:"thread_id"`
			Item   turnItem `json:"item"`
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
		case "item.started", "item.completed":
			if event.Type == "item.completed" && event.Item.Type == "agent_message" {
				result = event.Item.Text
			}
			event.Item.report(observe, workspace, session, strings.TrimPrefix(event.Type, "item."))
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
