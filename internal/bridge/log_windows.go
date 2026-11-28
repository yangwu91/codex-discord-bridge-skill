package bridge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const logWindowDir = "log-windows"

func logWindowTitle(id string) string { return "Codex Discord Bridge Logs · " + id }

func validLogWindowID(id string) bool {
	if len(id) != 24 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// OpenTerminal opens a live view that the bridge can close when it quits.
func OpenTerminal(ctx context.Context, home string) error {
	if _, err := os.Stat(statePath(home, bridgeLogName)); err != nil {
		return fmt.Errorf("open bridge log: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	directory := statePath(home, logWindowDir)
	if err := makePrivateDir(directory); err != nil {
		return err
	}
	var key [12]byte
	if _, err := rand.Read(key[:]); err != nil {
		return err
	}
	id := hex.EncodeToString(key[:])
	lease := filepath.Join(directory, id)
	if err := os.WriteFile(lease, nil, 0600); err != nil {
		return err
	}
	title := logWindowTitle(id)
	shown, err := launchTerminal(ctx, exe, title, "--home", home, "log-window", id)
	if err != nil {
		// Preserve the title for a later Quit if the launcher already opened the window.
		_ = os.Rename(lease, lease+".closing")
		return err
	}
	if !shown {
		_ = os.Remove(lease)
		return errors.New("no desktop terminal is available; run logs --follow in your current terminal")
	}
	if _, err := os.Stat(lease); errors.Is(err, os.ErrNotExist) {
		// Quit may have collected its windows while this one was being opened.
		return closeLogTerminals(ctx, []string{title})
	} else {
		return err
	}
}

// LogWindow follows the log for a window created through OpenTerminal.
func LogWindow(ctx context.Context, home, id string, out io.Writer) error {
	if !validLogWindowID(id) {
		return errors.New("invalid log window ID")
	}
	lease := statePath(home, filepath.Join(logWindowDir, id))
	if _, err := os.Stat(lease); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return streamLogs(ctx, home, 100, true, false, lease, out)
}

func stopLogWindows(ctx context.Context, home string) error {
	directory := statePath(home, logWindowDir)
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var titles, closing []string
	for _, entry := range entries {
		id, alreadyClosing := strings.CutSuffix(entry.Name(), ".closing")
		if !entry.Type().IsRegular() || !validLogWindowID(id) {
			continue
		}
		lease := filepath.Join(directory, id)
		closed := lease + ".closing"
		if !alreadyClosing {
			if err := os.Rename(lease, closed); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return fmt.Errorf("stop log window: %w", err)
			}
		}
		titles = append(titles, logWindowTitle(id))
		closing = append(closing, closed)
	}
	if len(titles) == 0 {
		return nil
	}
	if err := closeLogTerminals(ctx, titles); err != nil {
		return err
	}
	for _, path := range closing {
		_ = os.Remove(path)
	}
	return nil
}
