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

func launchTerminal(ctx context.Context, exe, title string, args ...string) (bool, error) {
	if !desktopAvailable() {
		return false, nil
	}
	const script = `on run argv
		set commandLine to "exec"
		set windowTitle to item 1 of argv
		repeat with arg in items 2 thru -1 of argv
			set commandLine to commandLine & " " & quoted form of (contents of arg)
		end repeat
		tell application id "com.apple.Terminal"
			set logTab to do script commandLine
			set custom title of logTab to windowTitle
			set title displays custom title of logTab to true
			activate
		end tell
	end run`
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	command := append([]string{"-e", script, title, exe}, args...)
	if err := exec.CommandContext(ctx, "/usr/bin/osascript", command...).Run(); err != nil {
		return false, errors.New("could not open Terminal; check macOS Automation permission")
	}
	return true, nil
}

func closeLogTerminals(ctx context.Context, titles []string) error {
	const script = `on run argv
		if application id "com.apple.Terminal" is not running then return
		repeat 25 times
			set waitingForLog to false
			tell application id "com.apple.Terminal"
				set windowIDs to id of every window
				repeat with candidateID in windowIDs
					try
						set candidate to window id (contents of candidateID)
						if (count of tabs of candidate) is 1 then
							set itemTab to tab 1 of candidate
							if argv contains (custom title of itemTab) then
								if busy of itemTab then
									set waitingForLog to true
								else
									close candidate
								end if
							end if
						end if
					on error errorText number errorNumber
						if errorNumber is not -1728 then error errorText number errorNumber
					end try
				end repeat
			end tell
			if not waitingForLog then return
			delay 0.1
		end repeat
		error "The bridge log window is still running"
	end run`
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/bin/osascript", append([]string{"-e", script}, titles...)...).Run(); err != nil {
		return errors.New("could not close the bridge's Terminal windows")
	}
	return nil
}
