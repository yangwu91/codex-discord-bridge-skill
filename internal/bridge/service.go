package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/codex"
	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

var errChannelScope = errors.New("channel is outside the configured scope")

type discordAPI interface {
	Open(context.Context) error
	Close(context.Context)
	Self() discord.ID
	Connection() discord.Connection
	Channel(context.Context, discord.ID, discord.ID) (discord.Channel, error)
	CheckHistory(context.Context, discord.Channel) error
	History(context.Context, discord.Channel, discord.ID, int) ([]discord.Message, error)
	Message(context.Context, discord.Channel, discord.ID) (discord.Message, error)
	Pins(context.Context, discord.Channel, int) ([]discord.Message, bool, error)
	Send(context.Context, discord.Channel, discord.ID, discord.ID, string, string) (discord.Message, error)
}

type service struct {
	cfg           Config
	home          string
	api           discordAPI
	cancel        context.CancelFunc
	mu            sync.Mutex
	last          time.Time
	changed       chan struct{}
	log           io.Writer
	state         runtimeState
	stateError    string
	runner        turnRunner
	turnActive    bool
	stopping      bool
	startedAt     time.Time
	history       map[discord.ID]historyStatus
	syncRequested chan struct{}
	notesMu       sync.Mutex
}

func Run(parent context.Context, home string) (runErr error) {
	lock, err := acquire(home)
	if errors.Is(err, errRunning) {
		fmt.Println(err)
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	logFile, err := os.OpenFile(statePath(home, "bridge.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	defer func() {
		if runErr != nil {
			fmt.Fprintln(logFile, runErr)
		}
	}()
	cfg, err := LoadConfig(home)
	if err != nil {
		return err
	}
	state, err := loadState(home, cfg.GuildID)
	if err != nil {
		return err
	}
	secret, err := loadCredentials(home, cfg)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(parent, closeSignals()...)
	defer stop()
	events := make(chan discord.Event, 256)
	api, err := discord.New(ctx, secret.Token, discord.Proxy{
		Address: cfg.SOCKS5, Username: secret.Username, Password: secret.Password,
	}, events)
	if err != nil {
		return err
	}
	s := &service{
		cfg: cfg, home: home, api: api, cancel: stop, last: time.Now(),
		changed: make(chan struct{}), state: state, log: io.MultiWriter(logFile, os.Stdout),
		runner:    codex.Runner{Executable: cfg.CodexCLI},
		startedAt: time.Now(), history: make(map[discord.ID]historyStatus), syncRequested: make(chan struct{}, 1),
	}
	return s.run(ctx, events)
}

func (s *service) run(ctx context.Context, events <-chan discord.Event) error {
	server, stopped, err := serveControl(ctx, s.home, s.handle)
	if err != nil {
		return err
	}
	defer os.Remove(statePath(s.home, "control.json"))
	opened := make(chan error, 1)
	go func() { opened <- s.api.Open(ctx) }()
	workerDone := make(chan struct{})
	syncDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		s.worker(ctx)
	}()
	go func() {
		defer close(syncDone)
		s.syncLoop(ctx)
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()

	fmt.Fprintf(s.log, "Discord bridge running for channel %s. Close this window or press Ctrl+C to stop.\n", s.cfg.ChannelID)
	var previous discord.Connection
	defer func() {
		s.cancel()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		select {
		case <-workerDone:
		case <-shutdown.Done():
		}
		select {
		case <-syncDone:
		case <-shutdown.Done():
		}
		_ = server.Shutdown(shutdown)
		s.api.Close(shutdown)
		fmt.Fprintln(s.log, "Discord bridge stopped.")
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case err = <-stopped:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		case err = <-opened:
			if err != nil && ctx.Err() == nil {
				fmt.Fprintln(s.log, err)
			}
		case event := <-events:
			if event.ChangedID != 0 {
				s.sourceChanged(event)
			} else {
				s.incoming(ctx, event.Message)
			}
		case now := <-tick.C:
			if s.idleExpired(now) {
				fmt.Fprintln(s.log, "Idle timeout reached.")
				return nil
			}
			current := s.api.Connection()
			if current != previous {
				fmt.Fprintf(s.log, "Discord connected=%t", current.Ready)
				if current.Error != "" {
					fmt.Fprintf(s.log, " (%s)", current.Error)
				}
				fmt.Fprintln(s.log)
				previous = current
			}
		}
	}
}

func (s *service) incoming(ctx context.Context, m discord.Message) {
	me := s.api.Self()
	if m.ID == 0 || m.AuthorID == 0 || m.GuildID != s.cfg.GuildID || m.AuthorID == me || m.Webhook {
		return
	}
	parent := discord.ID(0)
	if !s.cfg.taskChannel(m.ChannelID) && !s.cfg.noteChannel(m.ChannelID) {
		s.mu.Lock()
		parent = s.state.Threads[m.ChannelID]
		s.mu.Unlock()
		if parent == 0 && m.ID > s.firstID() && m.AuthorID == s.cfg.UserID && !m.Bot && mentioned(m, me) {
			if mode, _ := noteIntent(m, me); mode != "" || removeMention(m.Content, me) == "" {
				return
			}
			ch, err := s.api.Channel(ctx, s.cfg.GuildID, m.ChannelID)
			if err == nil && s.cfg.taskChannel(ch.Parent) {
				parent = ch.Parent
			}
		}
		if !s.cfg.taskChannel(parent) {
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, duplicate := s.state.Seen[m.ID]; duplicate || !s.bindBotLocked(me) {
		return
	}
	next := s.state.clone()
	if parent != 0 && next.Threads[m.ChannelID] == 0 {
		next.Threads[m.ChannelID] = parent
		next.Cursors[m.ChannelID] = historyCursor{First: m.ID - 1, Through: m.ID - 1}
	}
	if _, exists := next.Cursors[m.ChannelID]; !exists {
		first := s.firstID()
		next.Cursors[m.ChannelID] = historyCursor{First: first, Through: first}
	}
	if s.recordMessage(&next, m) && s.commitLocked(next) == nil {
		s.last = time.Now()
	}
}

func (s *service) idleExpired(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.IdleMinutes == 0 || s.turnActive || now.Sub(s.last) < time.Duration(s.cfg.IdleMinutes)*time.Minute {
		return false
	}
	s.stopping = true
	return true
}

func (s *service) status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	last := s.last
	synced, history := s.historyStatusesLocked()
	return Status{
		Running: true, PID: os.Getpid(), Guild: s.cfg.GuildID, Channel: s.cfg.ChannelID,
		Connection: s.api.Connection(), IdleMinutes: s.cfg.IdleMinutes, LastActive: &last, Proxy: s.cfg.SOCKS5 != "",
		CodexActive: s.turnActive, Stopping: s.stopping, Tasks: s.taskStatusesLocked(), StateError: s.stateError,
		HistorySynced: synced, History: history,
		Notes: s.noteStatusesLocked(),
	}
}

func (s *service) handle(ctx context.Context, req Request) Response {
	switch req.Action {
	case "status":
		status := s.status()
		return Response{Status: &status}
	case "stop":
		s.mu.Lock()
		s.stopping = true
		s.mu.Unlock()
		status := s.status()
		s.cancel()
		return Response{Status: &status, Code: "stopping"}
	case "sync":
		return s.requestSync()
	case "remember", "organize":
		return s.queueLocalNote(req)
	case "note-status":
		return s.noteJobStatus(req.Job)
	case "read", "send", "wait":
	default:
		return failure("invalid_request", errors.New("unknown control command"))
	}
	if !s.api.Connection().Ready {
		return failure("discord_unavailable", errors.New("Discord Gateway is not connected"))
	}
	s.mu.Lock()
	bound := s.bindBotLocked(s.api.Self())
	s.mu.Unlock()
	if !bound {
		return failure("state_error", errors.New("cannot bind this Bot to the saved bridge state; check status"))
	}

	if req.Channel == 0 {
		req.Channel = s.cfg.ChannelID
	}
	ch, err := s.resolveChannel(ctx, req.Channel)
	if err != nil {
		if errors.Is(err, errChannelScope) {
			return failure("forbidden", err)
		}
		return failure("discord_error", err)
	}
	if req.Action == "send" {
		notify := discord.ID(0)
		if req.Notify {
			notify = s.cfg.MuseID
		}
		m, err := s.api.Send(ctx, ch, req.ReplyTo, notify, req.Text, "")
		if err != nil {
			return failure("discord_error", err)
		}
		return Response{Message: &m}
	}

	if err := s.api.CheckHistory(ctx, ch); err != nil {
		return failure("discord_error", err)
	}
	if req.Action == "wait" {
		return s.wait(ctx, ch, req)
	}
	if req.MessageID != 0 {
		m, err := s.api.Message(ctx, ch, req.MessageID)
		if err != nil {
			return failure("discord_error", err)
		}
		return Response{Message: &m}
	}
	if req.Limit < 1 || req.Limit > 100 {
		return failure("invalid_request", errors.New("history limit must be between 1 and 100"))
	}
	messages, err := s.api.History(ctx, ch, req.Before, req.Limit)
	if err != nil {
		return failure("discord_error", err)
	}
	return Response{Messages: &messages}
}

func (s *service) resolveChannel(ctx context.Context, id discord.ID) (discord.Channel, error) {
	direct := s.cfg.taskChannel(id) || s.cfg.noteChannel(id)
	s.mu.Lock()
	parent := s.state.Threads[id]
	s.mu.Unlock()
	if !direct && (parent == 0 || !s.cfg.taskChannel(parent)) {
		return discord.Channel{}, errChannelScope
	}
	ch, err := s.api.Channel(ctx, s.cfg.GuildID, id)
	if err == nil && !direct && ch.Parent != parent {
		return discord.Channel{}, errChannelScope
	}
	return ch, err
}

func (s *service) wait(parent context.Context, ch discord.Channel, req Request) Response {
	if req.Timeout < 1 || req.Timeout > 3600 || (req.ReplyTo == 0 && req.After == 0) {
		return failure("invalid_request", errors.New("wait requires a reply or after ID and a timeout of 1–3600 seconds"))
	}
	if req.Author == 0 {
		req.Author = s.cfg.MuseID
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(req.Timeout)*time.Second)
	defer cancel()
	after := max(req.After, req.ReplyTo)
	poll := time.NewTicker(5 * time.Second)
	defer poll.Stop()
	for {
		s.mu.Lock()
		changed := s.changed
		s.mu.Unlock()
		var match *discord.Message
		err := scanAfter(ctx, s.api, ch, after, func(m discord.Message) {
			if !m.Webhook && m.AuthorID == req.Author && (req.ReplyTo == 0 || m.ReplyTo == req.ReplyTo) {
				msg := m
				match = &msg
			}
		})
		if match != nil && err == nil {
			return Response{Message: match}
		}
		if ctx.Err() != nil {
			return waitEnded(ctx.Err())
		}
		if err != nil && s.api.Connection().Ready {
			return failure("discord_error", err)
		}
		select {
		case <-ctx.Done():
			return waitEnded(ctx.Err())
		case <-changed:
		case <-poll.C:
		}
	}
}

func waitEnded(err error) Response {
	if errors.Is(err, context.DeadlineExceeded) {
		return failure("timeout", errors.New("wait timed out"))
	}
	return failure("cancelled", errors.New("wait was cancelled"))
}

// Discord returns newest first. Walking backward avoids skipping older messages in a large gap.
func scanAfter(ctx context.Context, api discordAPI, ch discord.Channel, after discord.ID, visit func(discord.Message)) error {
	return scanRange(ctx, api, ch, 0, after, visit)
}

func scanRange(ctx context.Context, api discordAPI, ch discord.Channel, before, after discord.ID, visit func(discord.Message)) error {
	return scanHistory(ctx, api, ch, before, after, 0, visit)
}

func scanHistory(ctx context.Context, api discordAPI, ch discord.Channel, before, after discord.ID, limit int, visit func(discord.Message)) error {
	count := 0
	for {
		page, err := api.History(ctx, ch, before, 100)
		if err != nil {
			return err
		}
		for _, m := range page {
			if m.ID <= after {
				return nil
			}
			if before != 0 && m.ID >= before {
				return errors.New("Discord history pagination did not advance")
			}
			visit(m)
			count++
			if limit > 0 && count >= limit {
				return nil
			}
		}
		if len(page) < 100 {
			return nil
		}
		before = page[len(page)-1].ID
	}
}
