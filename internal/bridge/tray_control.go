package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"
)

const (
	desktopTray     = runtime.GOOS == "darwin" || runtime.GOOS == "windows"
	trayControlName = "tray-control.json"
	trayLockName    = "tray.lock"
	workspaceName   = "last-workspace.json"
)

func rememberWorkspace(home, workspace string) error {
	if err := writeJSON(statePath(home, workspaceName), workspace); err != nil {
		return fmt.Errorf("save the selected workspace: %w", err)
	}
	return nil
}

func trayCall(ctx context.Context, home, action string) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return callControl(ctx, statePath(home, trayControlName), Request{Action: action})
}

func ensureTray(ctx context.Context, home string) (bool, error) {
	if !desktopAvailable() {
		return false, nil
	}
	if _, err := trayCall(ctx, home, "status"); err == nil {
		return true, nil
	} else if !errors.Is(err, ErrStopped) {
		return false, err
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	if err := launchDetached(exe, "--home", home, "tray"); err != nil {
		return false, err
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := trayCall(ctx, home, "status"); err == nil {
			return true, nil
		} else if !errors.Is(err, ErrStopped) && ctx.Err() == nil {
			return false, err
		}
		select {
		case <-ctx.Done():
			return false, fmt.Errorf("desktop icon did not start; check %s", statePath(home, bridgeLogName))
		case <-tick.C:
		}
	}
}

// Quit stops the connection, the log windows, and the desktop tray.
func Quit(ctx context.Context, home string) (Response, error) {
	if desktopTray {
		response, err := trayCall(ctx, home, "quit")
		if err != nil && !errors.Is(err, ErrStopped) {
			return Response{}, err
		}
		if response.Error != "" {
			return response, nil
		}
		if err := waitForRelease(ctx, home, trayLockName, "desktop tray"); err != nil {
			return Response{}, err
		}
	}
	return stopWithLogWindows(ctx, home)
}

func stopWithLogWindows(ctx context.Context, home string) (Response, error) {
	result, err := Stop(ctx, home)
	if err != nil || result.Error != "" {
		return result, err
	}
	return result, stopLogWindows(ctx, home)
}
