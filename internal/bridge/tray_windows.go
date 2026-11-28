package bridge

import (
	"context"
	"fmt"

	"golang.org/x/sys/windows"
)

func trayUpdates(_ context.Context, update func()) (func(), error) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	setTimer := user32.NewProc("SetTimer")
	killTimer := user32.NewProc("KillTimer")
	callback := windows.NewCallback(func(_, _, _, _ uintptr) uintptr {
		update()
		return 0
	})
	// A timer with no window dispatches its callback on this message loop's thread.
	id, _, err := setTimer.Call(0, 0, 250, callback)
	if id == 0 {
		return nil, fmt.Errorf("start desktop timer: %w", err)
	}
	return func() { _, _, _ = killTimer.Call(0, id) }, nil
}

func openProjectURL(_ context.Context, url string) error {
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL)
}
