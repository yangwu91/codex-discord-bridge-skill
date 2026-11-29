//go:build darwin || windows

package bridge

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/gogpu/systray"
	"github.com/yangwu91/codex-discord-bridge-skill/assets/icons"
)

const (
	trayTitle  = "Codex Discord Bridge"
	projectURL = "https://github.com/yangwu91/codex-discord-bridge-skill"
)

func init() {
	// Cocoa and Win32 create and pump the tray on the same startup thread.
	runtime.LockOSThread()
}

type trayView struct {
	icon, label, workspace string
	canConnect, canStop    bool
}

func getTrayView(ctx context.Context, home, notice string) trayView {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	status, err := Call(ctx, home, Request{Action: "status"})
	view := trayView{icon: "stopped", label: "Stopped"}
	if status.Status != nil && status.Status.Running {
		s := status.Status
		view.workspace, view.canStop = s.Workspace, !s.Stopping
		switch {
		case s.Stopping:
			view.label = "Stopping"
		case s.Connection.Ready && s.HistorySynced:
			view.icon, view.label = "connected", "Connected"
		case s.Connection.Ready:
			view.icon, view.label = "catching-up", "Catching up"
		case s.Connection.Epoch > 0:
			view.icon, view.label = "reconnecting", "Reconnecting"
		case s.Connection.Error != "":
			view.icon, view.label = "reconnecting", "Connection needs attention"
		default:
			view.icon, view.label = "connecting", "Connecting"
		}
	} else if err == nil || errors.Is(err, ErrStopped) {
		_ = readJSON(statePath(home, workspaceName), &view.workspace)
		view.canConnect = view.workspace != ""
	} else {
		view.label = "Bridge status unavailable"
	}
	if notice != "" {
		view.label += " · " + notice
	}
	return view
}

type trayIcon struct{ light, dark []byte }

func loadTrayIcons() (map[string]trayIcon, error) {
	result := make(map[string]trayIcon)
	for _, name := range []string{"connecting", "connected", "reconnecting", "catching-up", "stopped"} {
		source := name
		if name == "stopped" {
			source = "connecting"
		}
		suffix := "@2x.png"
		if runtime.GOOS == "windows" {
			suffix = "-16.png"
		}
		data, err := icons.Status.ReadFile("status/" + source + suffix)
		if err != nil {
			return nil, err
		}
		light, dark := data, []byte(nil)
		if name == "stopped" {
			light, err = tintIcon(data, 0, 120)
			if err != nil {
				return nil, err
			}
		}
		if runtime.GOOS == "windows" {
			dark, err = tintIcon(light, 255, 255)
			if err != nil {
				return nil, err
			}
		}
		result[name] = trayIcon{light: light, dark: dark}
	}
	return result, nil
}

func tintIcon(data []byte, shade, opacity uint8) ([]byte, error) {
	original, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := original.Bounds()
	tinted := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			_, _, _, alpha := original.At(x, y).RGBA()
			a := uint8((alpha >> 8) * uint32(opacity) / 255)
			tinted.SetNRGBA(x, y, color.NRGBA{R: shade, G: shade, B: shade, A: a})
		}
	}
	var out bytes.Buffer
	err = png.Encode(&out, tinted)
	return out.Bytes(), err
}

func RunTray(parent context.Context, home string) (runErr error) {
	if !desktopAvailable() {
		return errors.New("no desktop is available for the status icon")
	}
	lock, err := acquireLock(home, trayLockName)
	if errors.Is(err, errRunning) {
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	f, err := os.OpenFile(statePath(home, bridgeLogName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	logger := bridgeLogger(f, credentials{})
	defer func() {
		if runErr != nil {
			logger.Error("Desktop tray failed", "error", runErr.Error())
		}
	}()

	art, err := loadTrayIcons()
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(parent, closeSignals()...)
	defer cancel()
	tray := systray.New()
	actions := make(chan string, 1)
	action := func(name string) func() {
		return func() {
			select {
			case actions <- name:
			default:
			}
		}
	}
	menu := systray.NewMenu()
	statusItem := menu.Add("", nil)
	statusItem.SetDisabled(true)
	projectItem := menu.Add("", nil)
	projectItem.SetDisabled(true)
	menu.AddSeparator()
	connect := menu.Add("Connect", action("connect"))
	stop := menu.Add("Stop", action("stop"))
	menu.Add("Show Terminal", action("terminal"))
	menu.AddSeparator()
	about := systray.NewMenu()
	about.Add(trayTitle+" "+Version, nil).SetDisabled(true)
	about.Add("Project on GitHub", action("project"))
	menu.AddSubmenu("About", about)
	menu.Add("Check for Updates…", action("updates"))
	menu.Add("Quit", action("quit"))

	var displayed trayView
	render := func(view trayView) {
		if view == displayed {
			return
		}
		if view.icon != displayed.icon {
			icon := art[view.icon]
			if runtime.GOOS == "darwin" {
				tray.SetTemplateIcon(icon.light)
			} else {
				tray.SetIcon(icon.light).SetDarkModeIcon(icon.dark)
			}
		}
		statusItem.SetLabel(view.label)
		tray.SetTooltip(trayTitle + " · " + view.label)
		if view.workspace == "" {
			projectItem.SetLabel("Start the skill in a workspace")
		} else {
			projectItem.SetLabel("Workspace: " + filepath.Base(view.workspace))
		}
		connect.SetDisabled(!view.canConnect)
		stop.SetDisabled(!view.canStop)
		displayed = view
	}
	render(getTrayView(ctx, home, ""))
	tray.SetMenu(menu).Show()

	var pending atomic.Pointer[trayView]
	removed := false
	stopUpdates, err := trayUpdates(ctx, func() {
		if ctx.Err() != nil {
			if !removed {
				tray.Remove()
				removed = true
			}
			return
		}
		if view := pending.Swap(nil); view != nil {
			render(*view)
		}
	})
	if err != nil {
		return err
	}
	defer stopUpdates()

	control := statePath(home, trayControlName)
	server, _, err := serveControlFile(ctx, control, func(_ context.Context, req Request) Response {
		switch req.Action {
		case "status":
			return Response{Status: &Status{Running: true, PID: os.Getpid()}}
		case "quit":
			cancel()
			return Response{Code: "quitting"}
		default:
			return failure("invalid_request", errors.New("unknown desktop tray command"))
		}
	})
	if err != nil {
		return err
	}
	defer os.Remove(control)
	defer func() {
		shutdown, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		_ = server.Shutdown(shutdown)
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		pollTray(ctx, home, actions, &pending, cancel, logger)
	}()
	logger.Info("Desktop status icon opened")
	err = tray.Run()
	cancel()
	<-done
	logger.Info("Desktop status icon closed")
	return err
}

func pollTray(ctx context.Context, home string, actions <-chan string, pending *atomic.Pointer[trayView],
	quit context.CancelFunc, logger *slog.Logger,
) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	notice := ""
	for {
		select {
		case <-ctx.Done():
			return
		case name := <-actions:
			notice = ""
			if err := performTrayAction(ctx, home, name); err != nil {
				logger.Warn("Desktop action failed", "action", name, "error", err.Error())
				notice = "See Terminal"
			} else if name == "quit" {
				quit()
				return
			}
		case <-ticker.C:
		}
		if ctx.Err() != nil {
			return
		}
		view := getTrayView(ctx, home, notice)
		pending.Store(&view)
	}
}

func performTrayAction(ctx context.Context, home, action string) error {
	var result Response
	var err error
	switch action {
	case "connect":
		var workspace string
		if err := readJSON(statePath(home, workspaceName), &workspace); err != nil {
			return errors.New("start the bridge from a Codex workspace first")
		}
		result, err = startConnection(ctx, home, workspace, "", true)
	case "stop":
		result, err = Stop(ctx, home)
	case "quit":
		result, err = stopWithLogWindows(ctx, home)
	case "terminal":
		return OpenTerminal(ctx, home)
	case "project":
		return openProjectURL(ctx, projectURL)
	case "updates":
		return openProjectURL(ctx, projectURL+"/releases/latest")
	}
	if err != nil {
		return err
	}
	if result.Error != "" {
		return errors.New(result.Error)
	}
	return nil
}
