package bridge

import (
	"context"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func launchWindow(_ context.Context, exe, home string) (bool, error) {
	var session uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); err != nil || session == 0 {
		return false, err
	}
	app, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return false, err
	}
	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{exe, "--home", home, "run"}))
	if err != nil {
		return false, err
	}
	title, err := windows.UTF16PtrFromString("Codex Discord Bridge")
	if err != nil {
		return false, err
	}
	start := windows.StartupInfo{Title: title}
	start.Cb = uint32(unsafe.Sizeof(start))
	var proc windows.ProcessInformation
	if err := windows.CreateProcess(app, command, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, nil, &start, &proc); err != nil {
		return false, err
	}
	windows.CloseHandle(proc.Thread)
	windows.CloseHandle(proc.Process)
	return true, nil
}
