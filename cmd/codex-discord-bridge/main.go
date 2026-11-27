package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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
	case "run":
		if len(args) != 1 {
			return emitError(errors.New("run does not take arguments"))
		}
		if err := bridge.Run(ctx, dir); err != nil {
			return emitError(err)
		}
		return 0
	case "start":
		flags := flag.NewFlagSet("start", flag.ContinueOnError)
		background := flags.Bool("background", false, "run without opening a window")
		if err := parse(flags, args[1:]); err != nil {
			return flagExit(err)
		}
		res, err := bridge.Start(ctx, dir, *background)
		if err != nil {
			return emitError(err)
		}
		return emit(res)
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
	case "status", "stop", "sync":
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
		flags.BoolVar(&req.Notify, "notify-muse", false, "mention the configured Muse account")
	case "wait":
		idFlag(flags, &req.Channel, "channel", "Discord channel ID")
		idFlag(flags, &req.ReplyTo, "reply-to", "require a direct Discord reply to this ID")
		idFlag(flags, &req.After, "after", "require a message after this ID")
		idFlag(flags, &req.Author, "author", "author ID (defaults to the configured Muse account)")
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
	if req.Action == "send" || (req.Action == "remember" && req.MessageID == 0) {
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
	fmt.Fprintln(os.Stderr, "Usage: codex-discord-bridge [--home DIR] <start|status|stop|read|send|wait|sync|notes|remember|organize|note-status|run> [options]")
	fmt.Fprintln(os.Stderr, "Run a command with --help to see its options.")
}
