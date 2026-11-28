package bridge

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

type historyCursor struct {
	First   discord.ID `json:"first_connection"`
	Through discord.ID `json:"through"`
}

type historyStatus struct {
	Channel discord.ID `json:"channel_id"`
	Parent  discord.ID `json:"parent_channel_id,omitempty"`
	Name    string     `json:"name,omitempty"`
	Through discord.ID `json:"through,omitempty"`
	State   string     `json:"state"`
	Error   string     `json:"error,omitempty"`
	epoch   uint64
	tried   time.Time
}

func (s *service) syncLoop(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		force := false
		select {
		case <-ctx.Done():
			return
		case <-s.syncRequested:
			force = true
		case <-tick.C:
		}
		connection := s.api.Connection()
		if !connection.Ready {
			continue
		}
		s.mu.Lock()
		channels := s.activeChannelsLocked()
		s.mu.Unlock()
		for _, id := range channels {
			if ctx.Err() != nil || s.api.Connection().Epoch != connection.Epoch || !s.api.Connection().Ready {
				break
			}
			s.mu.Lock()
			progress := s.history[id]
			s.mu.Unlock()
			if force || progress.epoch != connection.Epoch || (progress.State == "incomplete" && time.Since(progress.tried) >= 30*time.Second) {
				s.syncChannel(ctx, id, connection.Epoch)
			}
		}
	}
}

func (s *service) activeChannelsLocked() []discord.ID {
	ids := s.cfg.channels()
	for channel, parent := range s.state.Threads {
		if s.cfg.taskChannel(parent) {
			ids = append(ids, channel)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (s *service) syncChannel(parent context.Context, id discord.ID, epoch uint64) {
	s.mu.Lock()
	if !s.bindBotLocked(s.api.Self()) {
		s.mu.Unlock()
		return
	}
	cursor, saved := s.state.Cursors[id]
	if !saved {
		first := s.firstID()
		cursor = historyCursor{First: first, Through: first}
		next := s.state.clone()
		next.Cursors[id] = cursor
		if s.commitLocked(next) != nil {
			s.mu.Unlock()
			return
		}
	}
	s.history[id] = historyStatus{Channel: id, Name: s.history[id].Name,
		State: "syncing", Through: cursor.Through, epoch: epoch, tried: time.Now()}
	s.log.Info("Discord history sync started", "channel", id, "after", cursor.Through)
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	ch, err := s.resolveChannel(ctx, id)
	if err == nil {
		err = s.api.CheckHistory(ctx, ch)
	}
	var history []discord.Message
	through := cursor.Through
	if err == nil {
		err = scanAfter(ctx, s.api, ch, cursor.Through, func(m discord.Message) {
			through = max(through, m.ID)
			history = append(history, m)
		})
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if parent.Err() != nil {
		return
	}
	progress := s.history[id]
	if ch.Name != "" {
		progress.Name = ch.Name
	}
	connection := s.api.Connection()
	if err == nil && (!connection.Ready || connection.Epoch != epoch) {
		err = errors.New("Gateway changed during history recovery")
	}
	if err == nil {
		next := s.state.clone()
		var received []discord.Message
		for i := len(history) - 1; i >= 0; i-- {
			if s.recordMessage(&next, history[i]) {
				received = append(received, history[i])
			}
		}
		next.Cursors[id] = historyCursor{First: cursor.First, Through: through}
		if err = s.commitLocked(next); err == nil {
			if len(received) > 0 {
				s.last = time.Now()
			}
			for _, m := range received {
				s.logMessage("Discord message received", "history", ch.Name, m)
			}
			s.log.Info("Discord history sync finished", "channel", id, "channel_name", ch.Name,
				"received", len(received), "through", through)
		}
	}
	if err == nil {
		progress.State, progress.Through = "complete", through
	} else {
		progress.State, progress.Error = "incomplete", err.Error()
		s.log.Warn("Discord history sync needs attention", "channel", id, "channel_name", progress.Name, "error", err.Error())
	}
	s.history[id] = progress
	s.notifyLocked()
}

func (s *service) firstID() discord.ID {
	if s.startedAt.IsZero() {
		return 0
	}
	return snowflake.New(s.startedAt)
}

// recordMessage is called for both live and fetched messages, within the same state transaction.
func (s *service) recordMessage(state *runtimeState, m discord.Message) bool {
	if m.ID == 0 || m.GuildID != s.cfg.GuildID || m.AuthorID == 0 || m.AuthorID == state.Bot || m.ID <= state.Cursors[m.ChannelID].First {
		return false
	}
	if _, duplicate := state.Seen[m.ID]; duplicate {
		return false
	}
	state.Seen[m.ID] = m.ChannelID
	if !m.Webhook && (m.AuthorID == s.cfg.UserID || slices.Contains(s.cfg.ReplyAccountIDs, m.AuthorID)) {
		state.Inbox[m.ID] = inboxMessage{Message: m, Workspace: s.workspace}
	}
	return !m.Webhook
}

func (s *service) historyReadyLocked(id discord.ID) bool {
	progress := s.history[id]
	connection := s.api.Connection()
	return connection.Ready && progress.epoch == connection.Epoch && progress.State == "complete"
}

func (s *service) historyStatusesLocked() (bool, []historyStatus) {
	conn := s.api.Connection()
	complete := conn.Ready
	ids := s.activeChannelsLocked()
	statuses := make([]historyStatus, 0, len(ids))
	for _, id := range ids {
		progress := s.history[id]
		if !conn.Ready || progress.epoch != conn.Epoch || progress.State == "" {
			progress = historyStatus{Channel: id, Through: s.state.Cursors[id].Through, State: "pending"}
		}
		progress.Parent = s.state.Threads[id]
		complete = complete && progress.State == "complete"
		statuses = append(statuses, progress)
	}
	return complete, statuses
}

func (s *service) requestSync() Response {
	s.mu.Lock()
	next := s.state.clone()
	changed := false
	for id, t := range next.Tasks {
		if t.Error != "" && s.taskAllowed(t) {
			t.Error = ""
			next.Tasks[id] = t
			changed = true
		}
	}
	for id, job := range next.Notes {
		if job.Error != "" && !job.Invalid && s.cfg.noteChannel(job.Channel) {
			job.Error = ""
			next.Notes[id] = job
			changed = true
		}
	}
	if changed || s.stateError != "" {
		if err := s.commitLocked(next); err != nil {
			s.mu.Unlock()
			return failure("state_error", err)
		}
	}
	for id, progress := range s.history {
		progress.State, progress.Error = "pending", ""
		s.history[id] = progress
	}
	s.mu.Unlock()
	select {
	case s.syncRequested <- struct{}{}:
	default:
	}
	status := s.status()
	return Response{Code: "sync_requested", Status: &status}
}
