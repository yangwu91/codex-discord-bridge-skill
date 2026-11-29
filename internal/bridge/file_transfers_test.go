package bridge

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

func TestAttachmentTransferUsesChannelScopeAndPreservesLocalFiles(t *testing.T) {
	ctx := t.Context()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11}
	api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message),
		fileData: map[discord.ID]string{30: "abc", 31: "partial"}}
	home, project := t.TempDir(), t.TempDir()
	s := openTestService(t, home, cfg, api, nil)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(project, "结果 表.csv")
	write(source, "sample,data")
	sent := s.handle(ctx, Request{Action: "send", Files: []string{source}, ReplyTo: 100})
	if sent.Message == nil || sent.Message.ReplyTo != 100 || len(sent.Message.Files) != 1 ||
		sent.Message.Files[0].Filename != "结果 表.csv" || !slices.Equal(api.uploaded, []string{"sample,data"}) {
		t.Fatalf("bad attachment-only reply: %+v", sent)
	}

	private := filepath.Join(home, "private")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	credentials := filepath.Join(private, "credentials.json")
	write(credentials, "test credentials")
	rejected := s.handle(ctx, Request{Action: "send", Files: []string{credentials}})
	if rejected.Code != "forbidden" || len(api.sent) != 1 {
		t.Fatalf("bridge credentials were not rejected: %+v", rejected)
	}

	api.messages[10] = []discord.Message{{ID: 120, ChannelID: 10, GuildID: 1, AuthorID: 11,
		Files: []discord.Attachment{
			{ID: 30, Filename: `..\..\report.csv`, Size: 3},
			{ID: 31, Filename: "incomplete.csv", Size: 20},
		}}}
	dir := filepath.Join(project, "incoming")
	denied := s.handle(ctx, Request{Action: "download", Channel: 99, MessageID: 120, Directory: dir})
	if denied.Code != "forbidden" {
		t.Fatalf("unexpected result for out-of-scope download: %+v", denied)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("out-of-scope download wrote to disk: %v", err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(dir, "report.csv")
	write(existing, "keep")

	result := s.handle(ctx, Request{Action: "download", MessageID: 120, Directory: dir})
	if result.Code != "download_failed" || len(result.Downloads) != 1 {
		t.Fatalf("lost successful attachment when a later download failed: %+v", result)
	}
	saved := result.Downloads[0]
	if saved.AttachmentID != 30 || saved.Path != filepath.Join(dir, "report-2.csv") || saved.Size != 3 ||
		saved.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("abc"))) {
		t.Fatalf("unexpected downloaded file metadata: %+v", saved)
	}
	for file, want := range map[string]string{existing: "keep", saved.Path: "abc"} {
		content, err := os.ReadFile(file)
		if err != nil || string(content) != want {
			t.Fatalf("file %q: %q, %v", file, content, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "incomplete.csv")); !os.IsNotExist(err) {
		t.Fatalf("failed download left a partial file: %v", err)
	}

	selected := s.handle(ctx, Request{Action: "download", MessageID: 120, Attachment: 30, Directory: filepath.Join(project, "selected")})
	if selected.Error != "" || len(selected.Downloads) != 1 || selected.Downloads[0].AttachmentID != 30 {
		t.Fatalf("could not download one attachment: %+v", selected)
	}
}
