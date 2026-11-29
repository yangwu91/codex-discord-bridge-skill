package bridge

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

func TestRecoveryMergesLiveEventsAndKeepsCursorOnFailure(t *testing.T) {
	ctx := context.Background()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11, ReplyAccountIDs: []discord.ID{12}}
	api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
	coder := &scriptedCodex{steps: []string{
		`{"action":"ask_reply_account","message":"请提供结果","constraints":[]}`,
		`{"action":"finish","message":"已核对","constraints":[]}`,
		`{"action":"finish","message":"处理离线派单","constraints":[]}`,
		`{"action":"finish","message":"处理在线派单","constraints":[]}`,
	}}
	home := t.TempDir()
	s := newTestService(t, home, cfg, api, coder)
	s.startedAt = time.Now().Add(-time.Minute)
	base := s.firstID()
	user := func(id discord.ID) discord.Message {
		return discord.Message{ID: id, ChannelID: 10, GuildID: 1, AuthorID: 11, Mentions: []discord.ID{13}, Content: "<@13> 检查"}
	}

	api.messages[10] = []discord.Message{user(base - 1)}
	s.syncChannel(ctx, 10, api.epoch)
	noTestWork(t, s)
	s.incoming(ctx, user(base+1))
	runTestWork(t, s)
	waiting := s.state.Tasks[base+1].Waiting
	cursor := s.state.Cursors[10]

	api.epoch++
	s = newTestService(t, home, cfg, api, coder)
	live := user(base + 400)
	offline := user(base + 30)
	offline.AuthorID = 29
	offline.Bot = true
	reply := discord.Message{ID: base + 25, GuildID: 1, ChannelID: 10, AuthorID: 12, ReplyTo: waiting, Content: "结果已回报"}
	api.messages[10] = []discord.Message{live}
	for id := base + 150; id >= base+40; id-- {
		api.messages[10] = append(api.messages[10], discord.Message{ID: id, GuildID: 1, ChannelID: 10, AuthorID: 29, Content: "普通离线消息"})
	}
	api.messages[10] = append(api.messages[10], offline, reply, user(base-1))

	api.page = func(before discord.ID) error {
		if before == 0 {
			s.incoming(ctx, live)
			return nil
		}
		return errors.New("mock history page unavailable")
	}
	s.syncChannel(ctx, 10, api.epoch)
	if got := s.state.Cursors[10]; got != cursor || s.status().HistorySynced {
		t.Fatalf("advanced cursor or accepted partial backfill: %+v", got)
	}
	noTestWork(t, s)

	api.page = nil
	s.syncChannel(ctx, 10, api.epoch)
	for range 3 {
		runTestWork(t, s)
	}
	noTestWork(t, s)
	if len(s.state.Tasks) != 3 || len(api.sent) != 4 || !s.status().HistorySynced || s.state.Cursors[10].Through != live.ID {
		t.Fatalf("recovery lost or duplicated a task: %+v", s.status())
	}
	if s.state.Seen[base+100] != 10 || coder.sessions[1] != testSession {
		t.Fatalf("ordinary offline message or original session was lost")
	}
}
