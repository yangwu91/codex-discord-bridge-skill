package bridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func launchWindow(ctx context.Context, exe, home string) (bool, error) {
	console, err := os.Stat("/dev/console")
	if err != nil || console.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) || os.Getenv("SSH_CONNECTION") != "" {
		return false, nil
	}
	const script = `on run argv
		set bridge to quoted form of (item 1 of argv)
		set skillHome to quoted form of (item 2 of argv)
		tell application "Terminal"
			do script ("exec " & bridge & " --home " & skillHome & " run")
			activate
		end tell
	end run`
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script, exe, home).Run(); err != nil {
		return false, errors.New("could not open Terminal; check macOS Automation permission")
	}
	return true, nil
}
