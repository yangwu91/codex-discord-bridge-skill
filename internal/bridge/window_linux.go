package bridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

func desktopAvailable() bool {
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

func launchTerminal(_ context.Context, exe, title string, args ...string) (bool, error) {
	if !desktopAvailable() {
		return false, nil
	}
	for _, terminal := range []struct {
		name string
		args []string
	}{
		{"gnome-terminal", []string{"--title=" + title, "--"}},
		{"konsole", []string{"-e"}},
		{"xfce4-terminal", []string{"--disable-server", "-x"}},
		{"xterm", []string{"-T", title, "-e"}},
	} {
		path, err := exec.LookPath(terminal.name)
		if err != nil {
			continue
		}
		command := append(terminal.args, exe)
		cmd := exec.Command(path, append(command, args...)...)
		detach(cmd)
		if err := cmd.Start(); err == nil {
			return true, cmd.Process.Release()
		}
	}
	return false, errors.New("no supported Linux terminal could open a bridge window")
}

func closeLogTerminals(context.Context, []string) error { return nil }
