package bridge

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestLogRedactsSecretsBeforeClippingAndQuotesMessageText(t *testing.T) {
	secret := credentials{Token: "fixture-token", Username: "proxy", Password: "proxy\"example"}
	var out bytes.Buffer
	logger := bridgeLogger(&out, secret)
	// The token would be clipped partway through if redaction ran last.
	logger.Info("Discord message received", "body", strings.Repeat("测", 475)+secret.Token,
		"detail", secret.Password+"\n\x1b[2J")
	log := out.String()
	if strings.Contains(log, "fixtu") || strings.Contains(log, "example") || strings.Contains(log, "\x1b") ||
		strings.Count(log, "\n") != 1 || strings.Count(log, "[redacted]") < 1 || !utf8.ValidString(log) ||
		!strings.Contains(log, "…") || !strings.Contains(log, "\\x1b[2J") {
		t.Fatalf("unexpected log output %q", log)
	}
}

func TestLogsPrintRequestedTailAcrossBlocks(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(statePath(home, ""), 0700); err != nil {
		t.Fatal(err)
	}
	last := strings.Repeat("a", 5000) + "\n末行\n"
	if err := os.WriteFile(statePath(home, bridgeLogName), []byte("first\nsecond\n"+last), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Logs(t.Context(), home, 2, false, true, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != last {
		t.Fatalf("tail has %d bytes, want %d", len(got), len(last))
	}
}

func TestTerminalFormatsTimeProjectAndMessage(t *testing.T) {
	record := `time=2026-11-29T15:04:05.123+08:00 level=INFO msg="Discord message received" workspace="/projects/My project" channel=123 channel_name=agents author=456 author_name="测试 人" body="第一行\n第二行\x1b[2J"` + "\n"
	var out bytes.Buffer
	display := terminalLogWriter{out: &out}
	split := strings.Index(record, "第一行") + 1 // Split a UTF-8 character across writes.
	for _, chunk := range []string{record[:split], record[split:]} {
		if count, err := display.Write([]byte(chunk)); count != len(chunk) || err != nil {
			t.Fatalf("wrote %d of %d bytes: %v", count, len(chunk), err)
		}
	}
	view := out.String()
	for _, part := range []string{
		"11-29 15:04:05  INFO   Discord message received  ·  Project My project",
		"Channel #agents · From 测试 人",
		"│ 第一行\n                │ 第二行",
	} {
		if !strings.Contains(view, part) {
			t.Fatalf("missing %q in %q", part, view)
		}
	}
	if strings.ContainsAny(view, "\x1b\r") || strings.Contains(view, "channel_name=") {
		t.Fatalf("unsafe or unformatted terminal output: %q", view)
	}
}

func TestManagedLogWindowStopsWhenItsLeaseIsRevoked(t *testing.T) {
	const id = "e98c57082d6a043449bc702c"
	home := t.TempDir()
	directory := statePath(home, logWindowDir)
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	lease := filepath.Join(directory, id)
	if err := os.WriteFile(lease, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath(home, bridgeLogName), []byte("existing log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	go func() {
		err := LogWindow(ctx, home, id, writer)
		_ = writer.CloseWithError(err)
		done <- err
	}()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil || line != "existing log\n" {
		t.Fatalf("log window failed to open: %q, %v", line, err)
	}
	if err := os.Rename(lease, lease+".closing"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the managed log window did not exit after its lease was revoked")
	}
}
