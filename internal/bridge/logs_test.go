package bridge

import (
	"bytes"
	"os"
	"strings"
	"testing"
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
	if err := Logs(t.Context(), home, 2, false, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != last {
		t.Fatalf("tail has %d bytes, want %d", len(got), len(last))
	}
}
