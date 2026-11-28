package bridge

import (
	"context"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func desktopAvailable() bool {
	var session uint32
	return windows.ProcessIdToSessionId(uint32(os.Getpid()), &session) == nil && session != 0
}

func launchTerminal(_ context.Context, exe, title string, args ...string) (bool, error) {
	if !desktopAvailable() {
		return false, nil
	}
	app, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return false, err
	}
	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	if err != nil {
		return false, err
	}
	windowTitle, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return false, err
	}
	start := windows.StartupInfo{Title: windowTitle}
	start.Cb = uint32(unsafe.Sizeof(start))
	var proc windows.ProcessInformation
	if err := windows.CreateProcess(app, command, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, nil, &start, &proc); err != nil {
		return false, err
	}
	windows.CloseHandle(proc.Thread)
	windows.CloseHandle(proc.Process)
	return true, nil
}

// A viewer owns its new console, which closes when the viewer exits.
func closeLogTerminals(context.Context, []string) error { return nil }
