package bridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func desktopAvailable() bool {
	console, err := os.Stat("/dev/console")
	return err == nil && console.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid()) && os.Getenv("SSH_CONNECTION") == ""
}

func launchTerminal(ctx context.Context, exe string, args ...string) (bool, error) {
	if !desktopAvailable() {
		return false, nil
	}
	const script = `on run argv
		set commandLine to "exec"
		repeat with arg in argv
			set commandLine to commandLine & " " & quoted form of (contents of arg)
		end repeat
		tell application "Terminal"
			do script commandLine
			activate
		end tell
	end run`
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	command := append([]string{"-e", script, exe}, args...)
	if err := exec.CommandContext(ctx, "/usr/bin/osascript", command...).Run(); err != nil {
		return false, errors.New("could not open Terminal; check macOS Automation permission")
	}
	return true, nil
}
