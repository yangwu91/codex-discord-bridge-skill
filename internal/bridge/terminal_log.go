package bridge

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// terminalLogWriter also renders existing structured log files, one complete record at a time.
type terminalLogWriter struct {
	out     io.Writer
	partial []byte
}

func (w *terminalLogWriter) Write(data []byte) (int, error) {
	written := 0
	for len(data) > 0 {
		line, rest, complete := bytes.Cut(data, []byte{'\n'})
		w.partial = append(w.partial, line...)
		if !complete {
			return written + len(data), nil
		}
		if err := w.flush(); err != nil {
			return written, err
		}
		written += len(line) + 1
		data = rest
	}
	return written, nil
}

func (w *terminalLogWriter) flush() error {
	if len(w.partial) == 0 {
		return nil
	}
	_, err := io.WriteString(w.out, formatTerminalLog(string(w.partial))+"\n")
	w.partial = w.partial[:0]
	return err
}

func logFields(line string) (map[string]string, bool) {
	if !strings.HasPrefix(line, "time=") {
		return nil, false
	}
	fields := make(map[string]string)
	for line != "" {
		key, rest, found := strings.Cut(line, "=")
		if !found || key == "" || strings.ContainsAny(key, " \t") {
			return nil, false
		}
		if strings.HasPrefix(rest, `"`) {
			quoted, err := strconv.QuotedPrefix(rest)
			if err != nil {
				return nil, false
			}
			value, err := strconv.Unquote(quoted)
			if err != nil {
				return nil, false
			}
			fields[key], line = value, rest[len(quoted):]
		} else {
			fields[key], line, _ = strings.Cut(rest, " ")
		}
		line = strings.TrimLeft(line, " ")
	}
	return fields, fields["msg"] != "" && fields["level"] != ""
}

func formatTerminalLog(line string) string {
	fields, ok := logFields(line)
	stamp, err := time.Parse(time.RFC3339Nano, fields["time"])
	if !ok || err != nil {
		return terminalText(line)
	}

	event := fields["msg"]
	switch event {
	case "Discord Gateway state changed":
		if fields["ready"] == "true" {
			event = "Discord connected"
		} else {
			event = "Discord disconnected"
		}
	case "Discord history sync finished":
		event = fmt.Sprintf("Discord history synced · %s new", fields["received"])
	case "Processing Discord task":
		if fields["pending_delivery"] == "true" {
			event = "Retrying Discord reply"
		} else if fields["session"] != "" {
			event = "Resuming Discord task"
		}
	case "Codex activity":
		item := strings.ReplaceAll(fields["item"], "_", " ")
		if item == "command execution" {
			item = "command"
		}
		event = "Codex · " + item + " " + fields["phase"]
		if code := fields["exit_code"]; code != "" {
			event += " · exit " + code
		} else if fields["status"] == "failed" {
			event += " · failed"
		}
	case "Discord task reply recorded":
		if fields["complete"] == "true" {
			event = "Discord task completed · reply sent"
		} else {
			event = "Discord follow-up sent · awaiting reply"
		}
	}

	var out strings.Builder
	fmt.Fprintf(&out, "%s  %-5s  %s", stamp.Format("01-02 15:04:05"),
		oneLine(terminalText(fields["level"])), oneLine(terminalText(event)))
	if workspace := fields["workspace"]; workspace != "" {
		out.WriteString("  ·  Project " + oneLine(terminalText(filepath.Base(workspace))))
	}

	var metadata []string
	channel := fields["channel"]
	if name := fields["channel_name"]; name != "" {
		channel = "#" + name
	}
	author := fields["author"]
	if name := fields["author_name"]; name != "" {
		author = name
	}
	for _, item := range []struct{ label, value string }{
		{"Channel", channel}, {"From", author}, {"Task", fields["task"]},
		{"Attachments", fields["attachments"]}, {"Access", fields["sandbox_mode"]},
	} {
		if value := oneLine(terminalText(item.value)); value != "" && value != "0" {
			metadata = append(metadata, item.label+" "+value)
		}
	}
	if len(metadata) > 0 {
		out.WriteString("\n                " + strings.Join(metadata, " · "))
	}
	for _, key := range []string{"body", "detail", "error"} {
		if detail := strings.TrimSpace(terminalText(fields[key])); detail != "" {
			for _, line := range strings.Split(detail, "\n") {
				out.WriteString("\n                │ " + line)
			}
		}
	}
	return out.String()
}

func terminalText(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), r >= '\u202a' && r <= '\u202e', r >= '\u2066' && r <= '\u2069':
			return -1
		default:
			return r
		}
	}, strings.ReplaceAll(value, "\r\n", "\n"))
}
