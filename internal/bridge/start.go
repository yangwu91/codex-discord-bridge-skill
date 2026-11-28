package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func Start(ctx context.Context, home, workspace string, background bool) (Response, error) {
	result, err := startConnection(ctx, home, workspace, background || desktopTray)
	if err != nil || result.Error != "" || background || !desktopTray {
		return result, err
	}
	shown, err := ensureTray(ctx, home)
	if err != nil {
		result.Warning = err.Error()
	}
	if shown {
		result.Mode = "tray"
	}
	return result, nil
}

func startConnection(ctx context.Context, home, workspace string, background bool) (Response, error) {
	if err := validateWorkspace(workspace); err != nil {
		return Response{}, err
	}
	status, err := activateWorkspace(ctx, home, workspace)
	if err == nil {
		return status, nil
	}
	if !errors.Is(err, ErrStopped) {
		return Response{}, err
	}
	cfg, err := LoadConfig(home)
	if err != nil {
		return Response{}, err
	}
	if _, err = loadCredentials(home, cfg); err != nil {
		return Response{}, err
	}
	if err = makePrivateDir(statePath(home, "")); err != nil {
		return Response{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return Response{}, err
	}
	mode, warning := "background", ""
	if !background {
		window, windowErr := launchTerminal(ctx, exe, runArgs(home, workspace)...)
		if windowErr != nil {
			warning = windowErr.Error()
		}
		if window {
			mode = "window"
		}
	}
	if mode == "background" {
		if err := launchDetached(exe, runArgs(home, workspace)...); err != nil {
			return Response{}, err
		}
	}

	deadline, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		status, err = activateWorkspace(deadline, home, workspace)
		if err == nil {
			status.Mode, status.Warning = mode, warning
			return status, nil
		}
		if !errors.Is(err, ErrStopped) && deadline.Err() == nil {
			return status, err
		}
		select {
		case <-deadline.Done():
			return Response{}, fmt.Errorf("bridge did not start; check %s", statePath(home, bridgeLogName))
		case <-tick.C:
		}
	}
}

func validateWorkspace(workspace string) error {
	if !filepath.IsAbs(workspace) {
		return errors.New("workspace must be an absolute directory path")
	}
	if info, err := os.Stat(workspace); err != nil || !info.IsDir() {
		return fmt.Errorf("workspace directory %q is unavailable", workspace)
	}
	return nil
}

func activateWorkspace(ctx context.Context, home, workspace string) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return Call(ctx, home, Request{Action: "set-workspace", Workspace: workspace})
}

func runArgs(home, workspace string) []string {
	return []string{"--home", home, "run", "--workspace", workspace}
}

func launchDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// OpenTerminal opens a live view of the existing bridge log.
func OpenTerminal(ctx context.Context, home string) error {
	if _, err := os.Stat(statePath(home, bridgeLogName)); err != nil {
		return fmt.Errorf("open bridge log: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	shown, err := launchTerminal(ctx, exe, "--home", home, "logs", "--follow")
	if err != nil {
		return err
	}
	if !shown {
		return errors.New("no desktop terminal is available; run logs --follow in your current terminal")
	}
	return nil
}

func Stop(ctx context.Context, home string) (Response, error) {
	callCtx, cancelCall := context.WithTimeout(ctx, 3*time.Second)
	result, err := Call(callCtx, home, Request{Action: "stop"})
	cancelCall()
	if err != nil && !errors.Is(err, ErrStopped) {
		return Response{}, err
	}
	if result.Error != "" {
		return result, nil
	}
	return Response{Status: &Status{}}, waitForRelease(ctx, home, "instance.lock", "bridge")
}

func waitForRelease(ctx context.Context, home, name, label string) error {
	if _, err := os.Stat(statePath(home, name)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		lock, err := acquireLock(home, name)
		if err == nil {
			lock.Close()
			return nil
		}
		if !errors.Is(err, errRunning) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s is still shutting down; check status", label)
		case <-tick.C:
		}
	}
}
