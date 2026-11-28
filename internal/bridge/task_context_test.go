package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

func TestTaskUsesItsChannelNotesAndKeepsPastConstraints(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11, ReplyAccountIDs: []discord.ID{12},
		TaskChannels: []discord.ID{20, 40}, NoteChannels: []discord.ID{10, 20, 40}}
	config, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"), config, 0600); err != nil {
		t.Fatal(err)
	}
	api := &testDiscord{bot: 13, ready: true, epoch: 1, parents: map[discord.ID]discord.ID{30: 10},
		messages: make(map[discord.ID][]discord.Message)}
	coder := &scriptedCodex{steps: []string{
		`{"action":"ask_reply_account","message":"本次请按12小时计算","constraints":["本次12小时"]}`,
		`{"action":"finish","message":"按月度口径汇总","constraints":["最近30日"]}`,
		`{"action":"finish","message":"按任务原文","constraints":[]}`,
		`{"action":"finish","message":"原证据按12小时核对","constraints":["原结果12小时"]}`,
	}}
	s := openTestService(t, home, cfg, api, coder)
	save := func(channel discord.ID, rule string) {
		t.Helper()
		doc := noteDocument{
			Guild: 1, Channel: channel, Name: "策略", Updated: time.Now(),
			Entries: []noteEntry{{Key: "rule", Category: "rule", Text: rule}},
		}
		if err := s.saveNoteLocked(doc); err != nil {
			t.Fatal(err)
		}
	}
	save(10, "默认最近24小时")
	save(20, "默认最近30日")
	if local, err := ReadNotes(home, 20); err != nil || local.Note == nil ||
		!strings.Contains(local.Note.Markdown, "最近30日") || strings.Contains(local.Note.Markdown, "24小时") {
		t.Fatalf("fresh local context was scoped incorrectly: %+v, %v", local, err)
	}

	user := func(id, channel discord.ID, text string) discord.Message {
		return discord.Message{ID: id, ChannelID: channel, GuildID: 1, AuthorID: 11, Content: "<@13> " + text, Mentions: []discord.ID{13}}
	}
	s.incoming(ctx, user(100, 30, "本次例外，只算12小时"))
	s.syncChannel(ctx, 30, api.epoch)
	s.incoming(ctx, user(110, 20, "按本频道规则核对"))
	s.incoming(ctx, user(120, 40, "核对这两组结果"))
	for range 3 {
		runTestWork(t, s)
	}
	first := s.state.Tasks[100]
	if !strings.Contains(coder.prompts[0], "默认最近24小时") || !strings.Contains(coder.prompts[0], "本次例外，只算12小时") ||
		strings.Contains(coder.prompts[0], "默认最近30日") || first.Exchanges[0].Notes.Channel != 10 ||
		!strings.Contains(coder.prompts[1], "默认最近30日") || s.state.Tasks[120].Exchanges[0].Notes != nil {
		t.Fatal("task mixed channel notes, lost the exception, or could not start with missing notes")
	}

	save(10, "默认最近48小时")
	s.incoming(ctx, discord.Message{ID: 300, GuildID: 1, ChannelID: 30, AuthorID: 12, ReplyTo: first.Waiting, Content: "12小时的结果是正收益"})
	runTestWork(t, s)
	rounds := s.state.Tasks[100].Exchanges
	if len(rounds) != 2 || rounds[0].Notes.Version == rounds[1].Notes.Version ||
		rounds[0].Decision.Constraints[0] != "本次12小时" ||
		!strings.Contains(coder.prompts[3], "默认最近48小时") || !strings.Contains(coder.prompts[3], "本次12小时") {
		t.Fatal("resuming did not preserve the old evidence scope alongside the revised channel notes")
	}
}
