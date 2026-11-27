package bridge

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

func TestIdleUsesConfigAndDefersForCodexTurn(t *testing.T) {
	home := t.TempDir()
	last := time.Now()
	for _, scenario := range []struct {
		field string
		want  int
	}{
		{"", 60},
		{`,"idle_timeout_minutes":0`, 0},
		{`,"idle_timeout_minutes":5`, 5},
	} {
		body := fmt.Sprintf(`{"guild_id":"1","channel_id":"2","user_id":"3","muse_id":"4","workspace":%q%s}`, filepath.ToSlash(home), scenario.field)
		if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(home)
		if err != nil || cfg.IdleMinutes != scenario.want {
			t.Fatalf("idle timeout = %d, %v", cfg.IdleMinutes, err)
		}
		s := service{cfg: cfg, last: last, turnActive: true}
		threshold := time.Duration(cfg.IdleMinutes) * time.Minute
		if s.idleExpired(last.Add(threshold + time.Second)) {
			t.Fatal("idle shutdown during an active Codex turn")
		}
		s.turnActive = false
		if s.idleExpired(last.Add(threshold-time.Second)) || s.idleExpired(last.Add(threshold)) != (scenario.want > 0) {
			t.Fatal("idle timeout did not respect the configured threshold")
		}
	}
}

func TestLocalControlReadsSendsAndWaitsForTheMatchingReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11, MuseID: 12}
	api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
	home := t.TempDir()
	s := openTestService(t, home, cfg, api, nil)
	server, _, err := serveControl(ctx, home, s.handle)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	call := func(req Request) Response {
		t.Helper()
		result, err := Call(ctx, home, req)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	sent := call(Request{Action: "send", ReplyTo: 100, Notify: true, Text: "请提供交易成本"})
	if sent.Message == nil || sent.Message.ReplyTo != 100 || sent.Message.Content != "<@12> 请提供交易成本" {
		t.Fatalf("unexpected sent message: %+v", sent)
	}
	anchor := sent.Message.ID
	fakeReply := discord.Message{ID: 230, ChannelID: 10, GuildID: 1, AuthorID: 99, ReplyTo: anchor, Content: "wrong sender"}
	museReply := discord.Message{ID: 220, ChannelID: 10, GuildID: 1, AuthorID: 12, ReplyTo: anchor, Content: "成本为 6 bp"}
	api.messages[10] = []discord.Message{fakeReply, museReply, *sent.Message}
	read := call(Request{Action: "read", Limit: 2})
	waited := call(Request{Action: "wait", ReplyTo: anchor, Timeout: 1})
	timeout := call(Request{Action: "wait", ReplyTo: anchor + 1, Timeout: 1})
	if read.Messages == nil || len(*read.Messages) != 2 || waited.Message == nil || waited.Message.ID != museReply.ID || timeout.Code != "timeout" {
		t.Fatalf("unexpected read, matching wait or timeout: %+v %+v %+v", read, waited, timeout)
	}
}
