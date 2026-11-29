package bridge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/codex"
	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

func TestNotesRecoverByChannelAndPreserveProgressOnReadFailure(t *testing.T) {
	ctx := context.Background()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11, NoteChannels: []discord.ID{10, 20}, SandboxMode: codex.FullAccess}
	api := &testDiscord{
		bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message), names: map[discord.ID]string{10: "minutes", 20: "hours"},
	}
	coder := &scriptedCodex{}
	originalWorkspace := t.TempDir()
	s := newTestService(t, originalWorkspace, cfg, api, coder)
	s.startedAt = time.Now().Add(-time.Minute)
	base := s.firstID()
	user := func(id, ch discord.ID, text string) discord.Message {
		return discord.Message{ID: id, ChannelID: ch, GuildID: 1, AuthorID: 11, Content: text, Mentions: []discord.ID{13}}
	}
	oldTask := user(base-2, 20, "<@13> 历史旧派单")
	rule := user(base-1, 20, "正式规则：使用小时数据")
	a := user(base+5, 10, "请 <@13> 记住：使用分钟数据")
	b := user(base+6, 20, "<@13> 整理本频道的规则和目标")
	api.messages[20] = []discord.Message{b, rule, oldTask}
	coder.steps = append(coder.steps, noteResult(a.ID, "使用分钟数据", ""), noteResult(rule.ID, "使用小时数据", ""))
	s.incoming(ctx, a)
	s.incoming(ctx, a)
	s.incoming(ctx, user(base+7, 10, "刚才只是提到了记住或整理"))
	s.syncChannel(ctx, 10, api.epoch)
	s.syncChannel(ctx, 20, api.epoch)
	if changed := s.setWorkspace(t.TempDir(), ""); changed.Error != "" {
		t.Fatal(changed.Error)
	}
	runTestNote(t, s)
	runTestNote(t, s)
	if !slices.Equal(coder.workspaces, []string{originalWorkspace, originalWorkspace}) {
		t.Fatalf("queued note requests switched workspaces: %v", coder.workspaces)
	}
	if !slices.Equal(coder.sandboxes, []codex.SandboxMode{codex.ReadOnly, codex.ReadOnly}) {
		t.Fatalf("unexpected sandbox for channel note requests: %v", coder.sandboxes)
	}
	noTestWork(t, s)
	if len(s.state.Notes) != 2 || len(api.sent) != 2 || len(s.state.Tasks) != 0 {
		t.Fatalf("notes were misrouted or replayed: %+v", s.status())
	}
	minutes := requireNote(t, s, 10)
	hours := requireNote(t, s, 20)
	if minutes.Entries[0].Text != "使用分钟数据" || hours.Entries[0].Text != "使用小时数据" || hours.Through != rule.ID {
		t.Fatalf("channel notes shared the wrong rules or cursor: %v %v", minutes, hours)
	}

	s.sourceChanged(discord.Event{ChangedID: a.ID, GuildID: 1, ChannelID: 10})
	if got := viewNote(minutes, s.state.NoteChanges).Markdown; !strings.Contains(got, a.Link()) || !strings.Contains(got, "待复核") {
		t.Fatalf("known source edit was not marked: %s", got)
	}
	api.names[10] = "minutes-renamed"
	c := user(base+8, 10, "<@13> 记住：规则更新为五分钟数据")
	coder.steps = append(coder.steps, noteResult(c.ID, "使用五分钟数据", minutes.Entries[0].Key))
	s.incoming(ctx, c)
	runTestNote(t, s)
	updated := requireNote(t, s, 10)
	if updated.Name != "minutes-renamed" || len(updated.Entries) != 1 || updated.Entries[0].Text != "使用五分钟数据" {
		t.Fatalf("rename or confirmed rule replacement was lost: %+v", updated)
	}

	fresh := user(base+9, 20, "正式规则：固定样本区间")
	d := user(base+10, 20, "<@13> 整理上次之后的历史")
	api.messages[20] = []discord.Message{d, fresh, b, rule, oldTask}
	s.incoming(ctx, d)
	api.page = func(discord.ID) error { return errors.New("mock Discord history failure") }
	runTestNote(t, s)
	failed := requireNote(t, s, 20)
	if failed.Through != hours.Through || len(failed.Entries) != len(hours.Entries) || s.state.Notes[d.ID.String()].Error == "" || len(api.sent) != 3 {
		t.Fatalf("a failed read changed notes or sent a confirmation: %+v", s.status())
	}
	coder.steps = append(coder.steps, noteResult(fresh.ID, "固定样本区间", ""))
	api.page = nil
	s.requestSync()
	runTestNote(t, s)
	if got := requireNote(t, s, 20); got.Through != fresh.ID || len(got.Entries) != 2 || len(api.sent) != 4 {
		t.Fatalf("incremental organization did not recover: %+v", got)
	}
}

func noteResult(source discord.ID, body, replacement string) string {
	replaces := ""
	if replacement != "" {
		replaces = fmt.Sprintf("%q", replacement)
	}
	return fmt.Sprintf(`{"add":[{"category":"rule","text":%q,"sources":[%q],"replaces":[%s]}]}`,
		body, source.String(), replaces)
}

func requireNote(t *testing.T, s *service, channel discord.ID) noteDocument {
	t.Helper()
	doc, found, err := loadNote(s.home, s.cfg.GuildID, channel)
	if err != nil || !found || len(doc.Entries) == 0 {
		t.Fatalf("missing note for %s: %v, %+v", channel, err, s.status())
	}
	return doc
}

func runTestNote(t *testing.T, s *service) {
	t.Helper()
	s.mu.Lock()
	s.prepareWorkLocked()
	job, ok := s.nextNoteLocked()
	s.mu.Unlock()
	if !ok {
		t.Fatalf("no runnable note: %+v", s.status())
	}
	s.runNote(context.Background(), job)
}
