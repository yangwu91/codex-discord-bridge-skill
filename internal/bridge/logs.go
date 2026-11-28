package bridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

const bridgeLogName = "bridge.log"

func bridgeLogger(out io.Writer, secret credentials) *slog.Logger {
	var replacements []string
	values := []string{secret.Token, secret.Username, secret.Password}
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	for _, value := range values {
		if value != "" {
			replacements = append(replacements, value, "[redacted]")
		}
	}
	redact := strings.NewReplacer(replacements...).Replace
	return slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
			if attr.Value.Kind() == slog.KindString {
				value := redact(attr.Value.String())
				if attr.Key == "body" || attr.Key == "detail" {
					value = logPreview(value)
				}
				attr.Value = slog.StringValue(value)
			}
			return attr
		},
	}))
}

func logPreview(value string) string {
	const maxRunes = 480
	runes := 0
	for end := range value {
		if runes == maxRunes {
			return value[:end] + "…"
		}
		runes++
	}
	return value
}

func (s *service) logMessage(event, source, channel string, m discord.Message) {
	s.log.Info(event, "source", source, "guild", m.GuildID, "channel", m.ChannelID,
		"channel_name", channel, "message", m.ID, "author", m.AuthorID, "author_name", m.AuthorName, "reply_to", m.ReplyTo,
		"attachments", m.Attachments, "body", m.Content)
}

// Logs prints the recent log and optionally follows new entries.
func Logs(parent context.Context, home string, lines int, follow, raw bool, out io.Writer) error {
	return streamLogs(parent, home, lines, follow, raw, "", out)
}

func streamLogs(parent context.Context, home string, lines int, follow, raw bool, lease string, out io.Writer) (logErr error) {
	if !raw {
		display := &terminalLogWriter{out: out}
		out = display
		defer func() { logErr = errors.Join(logErr, display.flush()) }()
	}
	f, err := os.Open(statePath(home, bridgeLogName))
	if err != nil {
		return fmt.Errorf("open bridge log: %w", err)
	}
	defer f.Close()
	offset, err := logTailOffset(f, lines)
	if err != nil {
		return err
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.Copy(out, f); err != nil || !follow {
		return err
	}
	ctx, cancel := signal.NotifyContext(parent, closeSignals()...)
	defer cancel()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			if _, err := io.Copy(out, f); err != nil {
				return err
			}
			if lease != "" {
				if _, err := os.Stat(lease); errors.Is(err, os.ErrNotExist) {
					return nil
				} else if err != nil {
					return err
				}
			}
		}
	}
}

func logTailOffset(file *os.File, lines int) (int64, error) {
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	if lines <= 0 {
		return info.Size(), nil
	}
	var block [4096]byte
	for end := info.Size(); end > 0; {
		start := max(0, end-int64(len(block)))
		data := block[:int(end-start)]
		if _, err := file.ReadAt(data, start); err != nil {
			return 0, err
		}
		if end == info.Size() && data[len(data)-1] == '\n' {
			data = data[:len(data)-1]
		}
		for len(data) > 0 {
			i := bytes.LastIndexByte(data, '\n')
			if i < 0 {
				break
			}
			lines--
			if lines == 0 {
				return start + int64(i) + 1, nil
			}
			data = data[:i]
		}
		end = start
	}
	return 0, nil
}
