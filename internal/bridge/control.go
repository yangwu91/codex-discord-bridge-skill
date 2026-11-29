package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

var (
	ErrStopped = errors.New("bridge is stopped")
	errRunning = errors.New("bridge is already running")
)

type Request struct {
	Action        string     `json:"action"`
	Channel       discord.ID `json:"channel_id,omitempty"`
	MessageID     discord.ID `json:"message_id,omitempty"`
	ReplyTo       discord.ID `json:"reply_to,omitempty"`
	After         discord.ID `json:"after_id,omitempty"`
	Before        discord.ID `json:"before_id,omitempty"`
	Author        discord.ID `json:"author_id,omitempty"`
	Timeout       int        `json:"timeout_seconds,omitempty"`
	Limit         int        `json:"limit,omitempty"`
	Notify        bool       `json:"notify_reply_account,omitempty"`
	NotifyAccount discord.ID `json:"notify_account_id,omitempty"`
	Text          string     `json:"text,omitempty"`
	Job           string     `json:"job,omitempty"`
	Workspace     string     `json:"workspace,omitempty"`
	Files         []string   `json:"files,omitempty"`
	Attachment    discord.ID `json:"attachment_id,omitempty"`
	Directory     string     `json:"directory,omitempty"`
	SandboxMode   string     `json:"sandbox_mode,omitempty"`
}

type Response struct {
	Status    *Status            `json:"status,omitempty"`
	Messages  *[]discord.Message `json:"messages,omitempty"`
	Message   *discord.Message   `json:"message,omitempty"`
	Code      string             `json:"code,omitempty"`
	Error     string             `json:"error,omitempty"`
	Mode      string             `json:"launch_mode,omitempty"`
	Warning   string             `json:"warning,omitempty"`
	Note      *noteView          `json:"note,omitempty"`
	NoteJob   *noteJobStatus     `json:"note_job,omitempty"`
	Downloads []DownloadedFile   `json:"downloads,omitempty"`
}

type Status struct {
	Running       bool               `json:"running"`
	PID           int                `json:"pid,omitempty"`
	Guild         discord.ID         `json:"guild_id,omitempty"`
	Channel       discord.ID         `json:"channel_id,omitempty"`
	Workspace     string             `json:"workspace,omitempty"`
	SandboxMode   string             `json:"sandbox_mode,omitempty"`
	Connection    discord.Connection `json:"discord"`
	IdleMinutes   int                `json:"idle_timeout_minutes"`
	LastActive    *time.Time         `json:"last_activity,omitempty"`
	Proxy         bool               `json:"socks5_enabled"`
	CodexActive   bool               `json:"codex_turn_active"`
	ActiveWork    *activeWork        `json:"active_work,omitempty"`
	Stopping      bool               `json:"stopping,omitempty"`
	StateError    string             `json:"state_error,omitempty"`
	Tasks         []taskStatus       `json:"pending_tasks,omitempty"`
	HistorySynced bool               `json:"history_synced"`
	History       []historyStatus    `json:"history,omitempty"`
	Notes         []noteJobStatus    `json:"pending_notes,omitempty"`
}

type controlAddress struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}

func statePath(home, name string) string { return filepath.Join(home, "state", name) }

func acquire(home string) (*os.File, error) {
	return acquireLock(home, "instance.lock")
}

func acquireLock(home, name string) (*os.File, error) {
	if err := makePrivateDir(statePath(home, "")); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(statePath(home, name), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockFile(file); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func serveControl(ctx context.Context, home string, handle func(context.Context, Request) Response) (*http.Server, <-chan error, error) {
	return serveControlFile(ctx, statePath(home, "control.json"), handle)
}

func serveControlFile(ctx context.Context, path string, handle func(context.Context, Request) Response) (*http.Server, <-chan error, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	var key [32]byte
	if _, err = rand.Read(key[:]); err != nil {
		ln.Close()
		return nil, nil, err
	}
	control := controlAddress{Address: ln.Addr().String(), Token: hex.EncodeToString(key[:])}
	if err = writeJSON(path, control); err != nil {
		ln.Close()
		return nil, nil, err
	}

	server := &http.Server{
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		IdleTimeout:       15 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1" {
				http.NotFound(w, r)
				return
			}
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+control.Token)) != 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var req Request
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&req); err != nil {
				_ = json.NewEncoder(w).Encode(failure("invalid_request", errors.New("invalid control request")))
				return
			}
			_ = json.NewEncoder(w).Encode(handle(r.Context(), req))
		}),
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	return server, done, nil
}

func Call(ctx context.Context, home string, req Request) (Response, error) {
	return callControl(ctx, statePath(home, "control.json"), req)
}

func callControl(ctx context.Context, path string, req Request) (Response, error) {
	var address controlAddress
	if err := readJSON(path, &address); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Response{}, ErrStopped
		}
		return Response{}, err
	}
	host, _, err := net.SplitHostPort(address.Address)
	if err != nil || host != "127.0.0.1" || len(address.Token) != 64 {
		return Response{}, errors.New("invalid local bridge address")
	}
	b, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address.Address+"/v1", bytes.NewReader(b))
	if err != nil {
		return Response{}, err
	}
	r.Header.Set("Authorization", "Bearer "+address.Token)
	client := http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 0},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(r)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, io.EOF) {
			return Response{}, ErrStopped
		}
		return Response{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusNotFound {
		return Response{}, ErrStopped
	}
	if resp.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("local bridge returned HTTP %d", resp.StatusCode)
	}
	var result Response
	err = json.NewDecoder(resp.Body).Decode(&result)
	return result, err
}

func failure(code string, err error) Response {
	return Response{Code: code, Error: err.Error()}
}

func ReadStdin(r io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, (64<<10)+1))
	if err != nil {
		return "", err
	}
	if len(raw) > 64<<10 {
		return "", errors.New("input exceeds 64 KiB")
	}
	if !utf8.Valid(raw) {
		return "", errors.New("input must be UTF-8")
	}
	return strings.TrimSpace(string(raw)), nil
}
