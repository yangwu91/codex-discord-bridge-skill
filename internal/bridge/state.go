package bridge

import (
	"errors"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

type inboxMessage struct {
	// Keep the original message fields at the top level for existing inbox entries.
	discord.Message
	Workspace string         `json:"workspace,omitempty"`
	Intent    *mentionIntent `json:"intent,omitempty"`
}

type runtimeState struct {
	Version     int                          `json:"version"`
	Guild       discord.ID                   `json:"guild_id"`
	Bot         discord.ID                   `json:"bot_id,omitempty"`
	Threads     map[discord.ID]discord.ID    `json:"threads"`
	Cursors     map[discord.ID]historyCursor `json:"cursors"`
	Seen        map[discord.ID]discord.ID    `json:"seen"`
	Inbox       map[discord.ID]inboxMessage  `json:"inbox"`
	Tasks       map[discord.ID]task          `json:"tasks"`
	Notes       map[string]noteJob           `json:"note_jobs"`
	NoteChanges map[discord.ID]time.Time     `json:"note_source_changes"`
}

func loadState(home string, guild discord.ID) (runtimeState, error) {
	state := runtimeState{Version: 1, Guild: guild}
	if err := readJSON(statePath(home, "runtime.json"), &state); err != nil && !errors.Is(err, os.ErrNotExist) {
		return state, errors.New("cannot read state/runtime.json; preserve it while checking local state")
	}
	if state.Version != 1 || state.Guild != guild {
		return state, errors.New("saved bridge state belongs to a different server or uses an unsupported version")
	}
	initMap(&state.Threads)
	initMap(&state.Cursors)
	initMap(&state.Seen)
	initMap(&state.Inbox)
	initMap(&state.Tasks)
	initMap(&state.Notes)
	initMap(&state.NoteChanges)
	// A restarted instance retries preserved turns and deliveries.
	for id, task := range state.Tasks {
		previous := task.PreviousReplyAccount
		if previous == 0 {
			previous = task.LegacyReplyAccount
		}
		task.PreviousReplyAccount, task.LegacyReplyAccount = 0, 0
		if task.Out != nil {
			task.Out.Decision.normalizeAction(previous)
		}
		for i := range task.Exchanges {
			task.Exchanges[i].Decision.normalizeAction(previous)
		}
		task.Error = ""
		state.Tasks[id] = task
	}
	for id, job := range state.Notes {
		if !job.Invalid {
			job.Error = ""
			state.Notes[id] = job
		}
	}
	return state, nil
}

func initMap[K comparable, V any](m *map[K]V) {
	if *m == nil {
		*m = make(map[K]V)
	}
}

// The values in these maps are immutable until replaced in a transaction.
func (state runtimeState) clone() runtimeState {
	copy := state
	copy.Threads = maps.Clone(state.Threads)
	copy.Cursors = maps.Clone(state.Cursors)
	copy.Seen = maps.Clone(state.Seen)
	copy.Inbox = maps.Clone(state.Inbox)
	copy.Tasks = maps.Clone(state.Tasks)
	copy.Notes = maps.Clone(state.Notes)
	copy.NoteChanges = maps.Clone(state.NoteChanges)
	return copy
}

func (s *service) commitLocked(next runtimeState) error {
	if err := writeJSON(statePath(s.home, "runtime.json"), next); err != nil {
		s.stateError = "cannot save bridge state; check access and available space"
		return errors.New(s.stateError)
	}
	s.state, s.stateError = next, ""
	s.notifyLocked()
	return nil
}

func (s *service) notifyLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *service) bindBotLocked(me discord.ID) bool {
	if me == 0 || me == s.cfg.UserID || slices.Contains(s.cfg.ReplyAccountIDs, me) || (s.state.Bot != 0 && s.state.Bot != me) {
		s.stateError = "connected Bot does not match this installation or the configured participants"
		return false
	}
	if s.state.Bot == 0 {
		next := s.state.clone()
		next.Bot = me
		return s.commitLocked(next) == nil
	}
	return true
}
