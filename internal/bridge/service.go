package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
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
	Send(context.Context, discord.Channel, discord.ID, discord.ID, string, string, ...discord.UploadFile) (discord.Message, error)
	DownloadAttachment(context.Context, discord.Attachment, io.Writer) error
}

type service struct {
	cfg           Config
	home          string
	api           discordAPI
	cancel        context.CancelFunc
	mu            sync.Mutex
	workspace     string
	sandbox       codex.SandboxMode
	last          time.Time
	changed       chan struct{}
	log           *slog.Logger
	state         runtimeState
	stateError    string
	runner        turnRunner
	classifier    mentionClassifier
	turnActive    bool
	active        *activeWork
	admitting     bool
	transfers     int
	stopping      bool
	startedAt     time.Time
	history       map[discord.ID]historyStatus
	syncRequested chan struct{}
	notesMu       sync.Mutex
}

func Run(parent context.Context, home, workspace, sandboxOverride string) (runErr error) {
	lock, err := acquire(home)
	if errors.Is(err, errRunning) {
		fmt.Println(err)
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	logFile, err := os.OpenFile(statePath(home, bridgeLogName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	output := io.MultiWriter(logFile, &terminalLogWriter{out: os.Stdout})
	logger := bridgeLogger(output, credentials{})
	defer func() {
		if runErr != nil {
			logger.Error("Bridge startup or service failed", "error", runErr.Error())
		}
	}()
	cfg, err := LoadConfig(home)
	if err != nil {
		return err
	}
	sandbox, err := cfg.selectSandbox(sandboxOverride)
	if err != nil {
		return err
	}
	if err := validateWorkspace(workspace); err != nil {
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
	logger = bridgeLogger(output, secret)
	ctx, stop := signal.NotifyContext(parent, closeSignals()...)
	defer stop()
	events := make(chan discord.Event, 256)
	api, err := discord.New(ctx, secret.Token, discord.Proxy{
		Address: cfg.SOCKS5, Username: secret.Username, Password: secret.Password,
	}, events)
	if err != nil {
		return err
	}
	if desktopTray {
		if err := rememberWorkspace(home, workspace); err != nil {
			return err
		}
	}
	s := &service{
		cfg: cfg, home: home, api: api, cancel: stop, workspace: workspace, sandbox: sandbox, last: time.Now(),
		changed: make(chan struct{}), state: state, log: logger,
		classifier: codex.Runner{Executable: cfg.CodexCLI},
		runner: codex.Runner{Executable: cfg.CodexCLI, OnActivity: func(activity codex.Activity) {
			attrs := []any{"workspace", activity.Workspace, "session", activity.Session,
				"phase", activity.Phase, "item", activity.Kind, "status", activity.Status, "detail", activity.Detail}
			if activity.ExitCode != nil {
				attrs = append(attrs, "exit_code", *activity.ExitCode)
			}
			logger.Info("Codex activity", attrs...)
		}},
		startedAt: time.Now(), history: make(map[discord.ID]historyStatus), syncRequested: make(chan struct{}, 1),
	}
	return s.run(ctx, events)
}

func (s *service) run(ctx context.Context, events <-chan discord.Event) error {
	s.log.Info("Bridge started", "version", Version, "guild", s.cfg.GuildID,
		"channel", s.cfg.ChannelID, "workspace", s.workspace, "socks5", s.cfg.SOCKS5 != "",
		"idle_minutes", s.cfg.IdleMinutes, "sandbox_mode", string(s.sandbox))
	server, stopped, err := serveControl(ctx, s.home, s.handle)
	if err != nil {
		return err
	}
	defer os.Remove(statePath(s.home, "control.json"))
	opened := make(chan error, 1)
	go func() { opened <- s.api.Open(ctx) }()
	workerDone := make(chan struct{})
	syncDone := make(chan struct{})
	intakeDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		s.worker(ctx)
	}()
	go func() {
		defer close(syncDone)
		s.syncLoop(ctx)
	}()
	go func() {
		defer close(intakeDone)
		s.intakeLoop(ctx)
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()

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
		select {
		case <-intakeDone:
		case <-shutdown.Done():
		}
		_ = server.Shutdown(shutdown)
		s.api.Close(shutdown)
		s.log.Info("Bridge stopped")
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
				s.log.Warn("Discord Gateway connection failed", "error", err.Error())
			}
		case event := <-events:
			if event.ChangedID != 0 {
				s.sourceChanged(event)
			} else {
				s.incoming(ctx, event.Message)
			}
		case now := <-tick.C:
			if s.idleExpired(now) {
				s.log.Info("Idle timeout reached")
				return nil
			}
			current := s.api.Connection()
			if current != previous {
				s.log.Info("Discord Gateway state changed", "ready", current.Ready,
					"connection", current.Epoch, "error", current.Error)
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
		if parent == 0 && m.ID > s.firstID() && taskMentioned(m, me) {
			if m.AuthorID == s.cfg.UserID && !m.Bot {
				if mode, _ := noteIntent(m, me); mode != "" {
					return
				}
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
		s.logMessage("Discord message received", "gateway", s.history[m.ChannelID].Name, m)
	}
}

func (s *service) idleExpired(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.IdleMinutes == 0 || s.turnActive || s.active != nil || s.admitting || s.transfers > 0 ||
		now.Sub(s.last) < time.Duration(s.cfg.IdleMinutes)*time.Minute {
		return false
	}
	s.stopping = true
	return true
}

func (s *service) status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *service) statusLocked() Status {
	last := s.last
	synced, history := s.historyStatusesLocked()
	return Status{
		Running: true, PID: os.Getpid(), Guild: s.cfg.GuildID, Channel: s.cfg.ChannelID,
		Workspace: s.workspace, SandboxMode: string(s.sandbox),
		Connection: s.api.Connection(), IdleMinutes: s.cfg.IdleMinutes, LastActive: &last, Proxy: s.cfg.SOCKS5 != "",
		CodexActive: s.turnActive, Stopping: s.stopping, Tasks: s.taskStatusesLocked(), StateError: s.stateError,
		HistorySynced: synced, History: history,
		Notes: s.noteStatusesLocked(), ActiveWork: s.active,
	}
}

func (s *service) setWorkspace(workspace, sandboxOverride string) Response {
	if err := validateWorkspace(workspace); err != nil {
		return failure("invalid_request", err)
	}
	var sandbox codex.SandboxMode
	if sandboxOverride != "" {
		mode, err := codex.ParseSandboxMode(sandboxOverride)
		if err != nil {
			return failure("invalid_request", err)
		}
		sandbox = mode
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		return failure("stopping", errors.New("bridge is shutting down; start it again after it stops"))
	}
	if s.workspace != workspace {
		if desktopTray {
			if err := rememberWorkspace(s.home, workspace); err != nil {
				return failure("state_error", err)
			}
		}
		previous := s.workspace
		s.workspace, s.last = workspace, time.Now()
		s.log.Info("Workspace selected for new Discord tasks", "workspace", workspace, "previous", previous)
	}
	if sandbox != "" && s.sandbox != sandbox {
		s.sandbox, s.last = sandbox, time.Now()
		s.log.Info("Codex sandbox selected", "workspace", workspace, "sandbox_mode", string(sandbox))
	}
	status := s.statusLocked()
	return Response{Status: &status}
}

func (s *service) handle(ctx context.Context, req Request) Response {
	switch req.Action {
	case "status":
		status := s.status()
		return Response{Status: &status}
	case "set-workspace":
		return s.setWorkspace(req.Workspace, req.SandboxMode)
	case "stop":
		s.mu.Lock()
		s.stopping = true
		s.mu.Unlock()
		status := s.status()
		s.log.Info("Bridge stop requested")
		s.cancel()
		return Response{Status: &status, Code: "stopping"}
	case "sync":
		return s.requestSync()
	case "remember", "organize":
		return s.queueLocalNote(req)
	case "note-status":
		return s.noteJobStatus(req.Job)
	case "read", "send", "wait", "download":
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
	if req.Action == "download" || (req.Action == "send" && len(req.Files) > 0) {
		s.mu.Lock()
		if s.stopping {
			s.mu.Unlock()
			return failure("stopping", errors.New("bridge is shutting down"))
		}
		s.transfers++
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			s.transfers--
			s.last = time.Now()
			s.mu.Unlock()
		}()
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, discord.AttachmentTransferTimeout)
		defer cancel()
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
		return s.sendLocalMessage(ctx, ch, req)
	}

	if err := s.api.CheckHistory(ctx, ch); err != nil {
		return failure("discord_error", err)
	}
	if req.Action == "wait" {
		return s.wait(ctx, ch, req)
	}
	if req.Action == "download" {
		return s.downloadFiles(ctx, ch, req)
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
	authors := s.cfg.ReplyAccountIDs
	if req.Author != 0 {
		authors = []discord.ID{req.Author}
	} else if len(authors) == 0 {
		authors = []discord.ID{s.cfg.UserID}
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
			if !m.Webhook && slices.Contains(authors, m.AuthorID) && (req.ReplyTo == 0 || m.ReplyTo == req.ReplyTo) {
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
