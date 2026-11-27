package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

func Start(ctx context.Context, home string, background bool) (Response, error) {
	status, err := probe(ctx, home)
	if err == nil {
		return status, nil
	}
	if !errors.Is(err, ErrStopped) {
		return Response{}, err
	}
	cfg, err := LoadConfig(home)
	if err != nil {
		return Response{}, err
	}
	if _, err = loadCredentials(home, cfg); err != nil {
		return Response{}, err
	}
	if err = makePrivateDir(statePath(home, "")); err != nil {
		return Response{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return Response{}, err
	}
	mode, warning := "background", ""
	if !background {
		window, windowErr := launchWindow(ctx, exe, home)
		if windowErr != nil {
			warning = windowErr.Error()
		}
		if window {
			mode = "window"
		}
	}
	if mode == "background" {
		if err := launchBackground(exe, home); err != nil {
			return Response{}, err
		}
	}

	deadline, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		status, err = probe(deadline, home)
		if err == nil {
			status.Mode, status.Warning = mode, warning
			return status, nil
		}
		if !errors.Is(err, ErrStopped) && deadline.Err() == nil {
			return status, err
		}
		select {
		case <-deadline.Done():
			return Response{}, fmt.Errorf("bridge did not start; check %s", statePath(home, "bridge.log"))
		case <-tick.C:
		}
	}
}

func probe(ctx context.Context, home string) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return Call(ctx, home, Request{Action: "status"})
}

func launchBackground(exe, home string) error {
	cmd := exec.Command(exe, "--home", home, "run")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func Stop(ctx context.Context, home string) (Response, error) {
	callCtx, cancelCall := context.WithTimeout(ctx, 3*time.Second)
	result, err := Call(callCtx, home, Request{Action: "stop"})
	cancelCall()
	if err != nil && !errors.Is(err, ErrStopped) {
		return Response{}, err
	}
	if result.Error != "" {
		return result, nil
	}
	stopped := Response{Status: &Status{}}
	if _, err := os.Stat(statePath(home, "instance.lock")); errors.Is(err, os.ErrNotExist) {
		return stopped, nil
	}

	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		lock, err := acquire(home)
		if err == nil {
			lock.Close()
			return stopped, nil
		}
		if !errors.Is(err, errRunning) {
			return Response{}, err
		}
		select {
		case <-ctx.Done():
			return Response{}, errors.New("bridge is still shutting down; check status")
		case <-tick.C:
		}
	}
}
