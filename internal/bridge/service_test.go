package bridge

import (
	"context"
	"os"
	"path/filepath"
	"slices"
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
		body := `{"guild_id":"1","channel_id":"2","user_id":"3"` + scenario.field + `}`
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

func TestReplyAccountListReadsLegacyConfig(t *testing.T) {
	home := t.TempDir()
	for _, scenario := range []struct {
		field string
		want  []discord.ID
	}{
		{`,"muse_id":"4"`, []discord.ID{4}},
		{`,"muse_id":"4","reply_account_id":""`, nil},
		{`,"muse_id":"4","reply_account_id":"5"`, []discord.ID{5}},
		{`,"muse_id":"4","reply_account_id":"5","reply_account_ids":[]`, nil},
		{`,"muse_id":"4","reply_account_ids":["6","5","6"]`, []discord.ID{5, 6}},
	} {
		body := `{"guild_id":"1","channel_id":"2","user_id":"3","workspace":"old workspace"` + scenario.field + `}`
		if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(home)
		if err != nil || !slices.Equal(cfg.ReplyAccountIDs, scenario.want) {
			t.Fatalf("reply accounts with %s = %v, %v", scenario.field, cfg.ReplyAccountIDs, err)
		}
	}
}

func TestLocalControlReadsSendsAndWaitsForTheMatchingReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11}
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
	unconfigured := call(Request{Action: "send", ReplyTo: 100, Notify: true, Text: "请补充信息"})
	if unconfigured.Code != "invalid_request" || len(api.sent) != 0 {
		t.Fatalf("send unexpectedly mentioned an unconfigured account: %+v", unconfigured)
	}
	sent := call(Request{Action: "send", ReplyTo: 100, Text: "请补充信息"})
	if sent.Message == nil || sent.Message.ReplyTo != 100 || sent.Message.Content != "请补充信息" {
		t.Fatalf("unexpected sent message: %+v", sent)
	}
	anchor := sent.Message.ID
	botReply := discord.Message{ID: 230, ChannelID: 10, GuildID: 1, AuthorID: 99, Bot: true, ReplyTo: anchor, Content: "another sender"}
	userReply := discord.Message{ID: 220, ChannelID: 10, GuildID: 1, AuthorID: 11, ReplyTo: anchor, Content: "已补充"}
	api.messages[10] = []discord.Message{botReply, userReply, *sent.Message}
	read := call(Request{Action: "read", Limit: 2})
	waited := call(Request{Action: "wait", ReplyTo: anchor, Timeout: 1})
	explicit := call(Request{Action: "wait", ReplyTo: anchor, Author: botReply.AuthorID, Timeout: 1})
	timeout := call(Request{Action: "wait", ReplyTo: anchor + 1, Timeout: 1})
	if read.Messages == nil || len(*read.Messages) != 2 || waited.Message == nil || waited.Message.ID != userReply.ID ||
		explicit.Message == nil || explicit.Message.ID != botReply.ID || timeout.Code != "timeout" {
		t.Fatalf("unexpected read, matching wait or timeout: %+v %+v %+v %+v", read, waited, explicit, timeout)
	}

	cfg.ReplyAccountIDs = []discord.ID{12, botReply.AuthorID}
	withAccounts := openTestService(t, t.TempDir(), cfg, api, nil)
	waited = withAccounts.handle(ctx, Request{Action: "wait", ReplyTo: anchor, Timeout: 1})
	if waited.Message == nil || waited.Message.ID != botReply.ID {
		t.Fatalf("wait did not match a listed account: %+v", waited)
	}
	ambiguous := withAccounts.handle(ctx, Request{Action: "send", Notify: true, Text: "请补充信息"})
	selected := withAccounts.handle(ctx, Request{Action: "send", NotifyAccount: botReply.AuthorID, Text: "请补充信息"})
	if ambiguous.Code != "invalid_request" || selected.Message == nil || selected.Message.Content != "<@99> 请补充信息" {
		t.Fatalf("unexpected notification target: %+v %+v", ambiguous, selected)
	}
}
