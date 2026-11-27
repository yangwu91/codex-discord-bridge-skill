package bridge

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

type noteUse struct {
	Channel discord.ID `json:"channel_id"`
	Version string     `json:"version"`
	Updated time.Time  `json:"updated_at"`
}

type taskNotes struct {
	Used    *noteUse          `json:"used,omitempty"`
	Text    string            `json:"notes,omitempty"`
	Sources []discord.Message `json:"original_messages,omitempty"`
	Recent  []discord.Message `json:"recent_channel_messages,omitempty"`
	Issues  []string          `json:"read_issues,omitempty"`
}

func (s *service) taskNotes(parent context.Context, t task) taskNotes {
	var result taskNotes
	if !s.cfg.noteChannel(t.Root) {
		return result
	}
	doc, exists, err := loadNote(s.home, s.cfg.GuildID, t.Root)
	if err != nil {
		result.Issues = append(result.Issues, err.Error())
		return result
	}
	if !exists {
		return result
	}
	s.mu.Lock()
	changes := maps.Clone(s.state.NoteChanges)
	s.mu.Unlock()
	view := viewNote(doc, changes)
	result.Used = &noteUse{Channel: view.Channel, Version: view.Version, Updated: view.Updated}
	result.Text = view.Markdown

	n := len(t.Exchanges)
	if n > 0 && t.Exchanges[n-1].Notes != nil && t.Exchanges[n-1].Notes.Version == view.Version {
		return result
	}
	s.checkNoteSources(parent, doc, changes, &result)
	return result
}

func (s *service) checkNoteSources(parent context.Context, doc noteDocument, changes map[discord.ID]time.Time, result *taskNotes) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	ch, err := s.resolveChannel(ctx, doc.Channel)
	if err == nil {
		err = s.api.CheckHistory(ctx, ch)
	}
	if err != nil {
		result.Issues = append(result.Issues, "无法核对笔记原消息："+err.Error())
		return
	}

	candidates := make(map[discord.ID]bool)
	for _, entry := range doc.Entries {
		for _, source := range entry.Sources {
			if source.ID != 0 && (source.Authorized || changes[source.ID].After(source.Checked)) {
				candidates[source.ID] = candidates[source.ID] || changes[source.ID].After(source.Checked)
			}
		}
	}
	ids := slices.Collect(maps.Keys(candidates))
	slices.SortFunc(ids, func(a, b discord.ID) int {
		if candidates[a] != candidates[b] {
			if candidates[a] {
				return -1
			}
			return 1
		}
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	})
	for _, id := range ids[:min(8, len(ids))] {
		if ctx.Err() != nil {
			result.Issues = append(result.Issues, "核对笔记原消息超时")
			return
		}
		m, err := s.api.Message(ctx, ch, id)
		if err != nil {
			result.Issues = append(result.Issues, fmt.Sprintf("原消息 %s 无法读取", id))
			continue
		}
		result.Sources = append(result.Sources, m)
	}
	recent, err := s.api.History(ctx, ch, 0, 8)
	if err != nil {
		result.Issues = append(result.Issues, "无法读取频道近期消息："+err.Error())
		return
	}
	result.Recent = recent
}
