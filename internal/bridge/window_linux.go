package bridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

func launchWindow(_ context.Context, exe, home string) (bool, error) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false, nil
	}
	for _, terminal := range []struct {
		name string
		args []string
	}{
		{"gnome-terminal", []string{"--title=Codex Discord Bridge", "--"}},
		{"konsole", []string{"-e"}},
		{"xfce4-terminal", []string{"--disable-server", "-x"}},
		{"xterm", []string{"-T", "Codex Discord Bridge", "-e"}},
	} {
		path, err := exec.LookPath(terminal.name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, append(terminal.args, exe, "--home", home, "run")...)
		detach(cmd)
		if err := cmd.Start(); err == nil {
			return true, cmd.Process.Release()
		}
	}
	return false, errors.New("no supported Linux terminal could open a bridge window")
}
