package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/bridge"
	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	top := flag.NewFlagSet("codex-discord-bridge", flag.ContinueOnError)
	home := top.String("home", "", "override the Skill directory")
	top.Usage = usage
	if err := top.Parse(args); err != nil {
		return flagExit(err)
	}
	args = top.Args()
	if len(args) == 0 || args[0] == "help" {
		usage()
		return 0
	}
	if slices.Equal(args, []string{"version"}) {
		fmt.Println(bridge.Version)
		return 0
	}
	if *home == "" {
		exe, err := os.Executable()
		if err != nil {
			return emitError(err)
		}
		*home = filepath.Dir(filepath.Dir(exe))
	}
	dir, err := filepath.Abs(*home)
	if err != nil {
		return emitError(err)
	}

	ctx := context.Background()
	switch args[0] {
	case "start", "run":
		flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
		project := flags.String("workspace", "", "workspace for new Discord tasks (defaults to the current directory)")
		sandbox := flags.String("sandbox", "", "Codex permissions for authorized Discord turns: read-only, workspace-write, or full-access")
		var background bool
		if args[0] == "start" {
			flags.BoolVar(&background, "background", false, "run without opening a window")
		}
		if err := parse(flags, args[1:]); err != nil {
			return flagExit(err)
		}
		workspace, err := filepath.Abs(*project)
		if err != nil {
			return emitError(fmt.Errorf("resolve workspace: %w", err))
		}
		if args[0] == "run" {
			if err := bridge.Run(ctx, dir, workspace, *sandbox); err != nil {
				return emitError(err)
			}
			return 0
		}
		res, err := bridge.Start(ctx, dir, workspace, *sandbox, background)
		if err != nil {
			return emitError(err)
		}
		return emit(res)
	case "tray", "terminal":
		flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
		if err := parse(flags, args[1:]); err != nil {
			return flagExit(err)
		}
		if args[0] == "tray" {
			if err := bridge.RunTray(ctx, dir); err != nil {
				return emitError(err)
			}
			return 0
		}
		if err := bridge.OpenTerminal(ctx, dir); err != nil {
			return emitError(err)
		}
		return emit(bridge.Response{Mode: "log_window"})
	case "logs":
		flags := flag.NewFlagSet("logs", flag.ContinueOnError)
		lines := flags.Int("lines", 100, "number of recent lines to print")
		follow := flags.Bool("follow", false, "continue printing new log entries")
		raw := flags.Bool("raw", false, "print the original structured log records")
		if err := parse(flags, args[1:]); err != nil {
			return flagExit(err)
		}
		if *lines < 0 {
			return emitError(errors.New("lines must be nonnegative"))
		}
		if err := bridge.Logs(ctx, dir, *lines, *follow, *raw, os.Stdout); err != nil {
			return emitError(err)
		}
		return 0
	case "log-window":
		if len(args) != 2 {
			return emitError(errors.New("expected a log window ID"))
		}
		if err := bridge.LogWindow(ctx, dir, args[1], os.Stdout); err != nil {
			return emitError(err)
		}
		return 0
	}
	req, err := request(args)
	if err != nil {
		return flagExit(err)
	}
	if req.Action == "stop" {
		res, err := bridge.Stop(ctx, dir)
		if err != nil {
			return emitError(err)
		}
		return emit(res)
	}
	if req.Action == "quit" {
		res, err := bridge.Quit(ctx, dir)
		if err != nil {
			return emitError(err)
		}
		return emit(res)
	}
	if req.Action == "notes" {
		res, err := bridge.ReadNotes(dir, req.Channel)
		if err != nil {
			return emitError(err)
		}
		return emit(res)
	}
	timeout := 30 * time.Second
	if req.Action == "wait" {
		timeout += time.Duration(req.Timeout) * time.Second
	}
	if req.Action == "download" || len(req.Files) > 0 {
		timeout += discord.AttachmentTransferTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := bridge.Call(ctx, dir, req)
	if errors.Is(err, bridge.ErrStopped) && req.Action == "status" {
		res.Status = &bridge.Status{}
		err = nil
	}
	if err != nil {
		return emitError(err)
	}
	return emit(res)
}

func request(args []string) (bridge.Request, error) {
	req := bridge.Request{Action: args[0]}
	flags := flag.NewFlagSet(req.Action, flag.ContinueOnError)
	switch req.Action {
	case "status", "stop", "quit", "sync":
	case "notes":
		idFlag(flags, &req.Channel, "channel", "Discord channel ID")
	case "remember":
		idFlag(flags, &req.Channel, "channel", "Discord channel ID")
		idFlag(flags, &req.MessageID, "message", "remember a message from this channel instead of stdin")
	case "organize":
		idFlag(flags, &req.Channel, "channel", "Discord channel ID")
		idFlag(flags, &req.After, "after", "include messages newer than this ID")
		idFlag(flags, &req.Before, "before", "include messages older than this ID")
		flags.IntVar(&req.Limit, "limit", 0, "explicit recent message count (1–500)")
	case "note-status":
		flags.StringVar(&req.Job, "job", "", "note request ID returned by the bridge")
	case "read":
		idFlag(flags, &req.Channel, "channel", "Discord channel ID")
		idFlag(flags, &req.MessageID, "message", "read one message by ID")
		idFlag(flags, &req.Before, "before", "read messages older than this ID")
		flags.IntVar(&req.Limit, "limit", 20, "history limit (1–100)")
	case "send":
		idFlag(flags, &req.Channel, "channel", "Discord channel ID")
		idFlag(flags, &req.ReplyTo, "reply-to", "reply to this message ID")
		idFlag(flags, &req.NotifyAccount, "notify-account", "mention this configured reply account ID")
		flags.BoolVar(&req.Notify, "notify-reply-account", false, "mention the reply account when exactly one is configured")
		flags.Func("file", "add a local attachment (repeatable)", func(name string) error {
			if name == "" {
				return errors.New("expected a file path")
			}
			if len(req.Files) >= discord.MaxMessageAttachments {
				return fmt.Errorf("Discord allows up to %d files per message", discord.MaxMessageAttachments)
			}
			absolute, err := filepath.Abs(name)
			if err != nil {
				return err
			}
			req.Files = append(req.Files, absolute)
			return nil
		})
		// Keep the previous spelling working for existing command lines.
		args = slices.Clone(args)
		for i, arg := range args[1:] {
			name, _, _ := strings.Cut(arg, "=")
			if name == "--notify-muse" || name == "-notify-muse" {
				args[i+1] = strings.Replace(arg, "notify-muse", "notify-reply-account", 1)
			}
		}
	case "download":
		idFlag(flags, &req.Channel, "channel", "Discord channel ID")
		idFlag(flags, &req.MessageID, "message", "message containing the attachments")
		idFlag(flags, &req.Attachment, "attachment", "download only this attachment ID")
		flags.StringVar(&req.Directory, "dir", "", "destination directory (defaults to the current directory)")
	case "wait":
		idFlag(flags, &req.Channel, "channel", "Discord channel ID")
		idFlag(flags, &req.ReplyTo, "reply-to", "require a direct Discord reply to this ID")
		idFlag(flags, &req.After, "after", "require a message after this ID")
		idFlag(flags, &req.Author, "author", "author ID (defaults to the configured reply accounts or the authorized user)")
		flags.IntVar(&req.Timeout, "timeout", 120, "wait in seconds (1–3600)")
	default:
		return req, fmt.Errorf("unknown command %q; run help", req.Action)
	}
	if err := parse(flags, args[1:]); err != nil {
		return req, err
	}
	if req.Action == "wait" && (req.Timeout < 1 || req.Timeout > 3600) {
		return req, errors.New("wait timeout must be between 1 and 3600 seconds")
	}
	if req.Action == "download" {
		if req.MessageID == 0 {
			return req, errors.New("download requires --message")
		}
		directory, err := filepath.Abs(req.Directory)
		if err != nil {
			return req, err
		}
		req.Directory = directory
	}
	readText := req.Action == "send" || (req.Action == "remember" && req.MessageID == 0)
	if len(req.Files) > 0 {
		input, err := os.Stdin.Stat()
		if err != nil {
			return req, err
		}
		readText = input.Mode()&os.ModeCharDevice == 0
	}
	if readText {
		var err error
		req.Text, err = bridge.ReadStdin(os.Stdin)
		if err != nil {
			return req, err
		}
	}
	return req, nil
}

func idFlag(flags *flag.FlagSet, value *discord.ID, name, help string) {
	flags.Func(name, help, func(text string) error {
		n, err := strconv.ParseUint(text, 10, 64)
		if err != nil || n == 0 {
			return errors.New("expected a Discord ID")
		}
		*value = discord.ID(n)
		return nil
	})
}

func parse(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected arguments; message text is read from stdin")
	}
	return nil
}

func flagExit(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return emitError(err)
}

func emitError(err error) int { return emit(bridge.Response{Error: err.Error()}) }

func emit(res bridge.Response) int {
	if err := json.NewEncoder(os.Stdout).Encode(res); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if res.Code == "timeout" {
		return 2
	}
	if res.Error != "" {
		return 1
	}
	return 0
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: codex-discord-bridge [--home DIR] <start|status|stop|quit|terminal|logs|version|read|send|download|wait|sync|notes|remember|organize|note-status|run> [options]")
	fmt.Fprintln(os.Stderr, "Run a command with --help to see its options.")
}
