package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

type Config struct {
	GuildID      discord.ID   `json:"guild_id"`
	ChannelID    discord.ID   `json:"channel_id"`
	UserID       discord.ID   `json:"user_id"`
	MuseID       discord.ID   `json:"muse_id"`
	TaskChannels []discord.ID `json:"task_channel_ids"`
	NoteChannels []discord.ID `json:"note_channel_ids"`
	Workspace    string       `json:"workspace"`
	CodexCLI     string       `json:"codex_cli"`
	IdleMinutes  int          `json:"idle_timeout_minutes"`
	SOCKS5       string       `json:"socks5_address"`
}

type credentials struct {
	Token    string `json:"bot_token"`
	Username string `json:"socks5_username"`
	Password string `json:"socks5_password"`
}

func LoadConfig(home string) (Config, error) {
	cfg := Config{IdleMinutes: 60}
	if err := readJSON(filepath.Join(home, "config.json"), &cfg); err != nil {
		return cfg, fmt.Errorf("read config.json: %w", err)
	}
	if cfg.GuildID == 0 || cfg.ChannelID == 0 || cfg.UserID == 0 || cfg.MuseID == 0 || cfg.UserID == cfg.MuseID {
		return cfg, errors.New("set valid guild_id, channel_id and distinct user_id and muse_id in config.json")
	}
	if slices.Contains(cfg.TaskChannels, 0) || slices.Contains(cfg.NoteChannels, 0) {
		return cfg, errors.New("channel lists in config.json must contain valid Discord IDs")
	}
	if cfg.NoteChannels == nil {
		cfg.NoteChannels = []discord.ID{cfg.ChannelID}
	}
	if cfg.IdleMinutes < 0 || cfg.IdleMinutes > int((1<<63-1)/time.Minute) {
		return cfg, errors.New("idle_timeout_minutes must be a nonnegative number of minutes")
	}
	if !filepath.IsAbs(cfg.Workspace) {
		return cfg, errors.New("workspace must be an absolute project directory")
	}
	if info, err := os.Stat(cfg.Workspace); err != nil || !info.IsDir() {
		return cfg, errors.New("configured workspace is unavailable")
	}
	if cfg.SOCKS5 != "" {
		host, port, err := net.SplitHostPort(cfg.SOCKS5)
		portNum, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || portErr != nil || portNum == 0 || host == "" || strings.ContainsAny(host, " /@\t\r\n") {
			return cfg, errors.New("socks5_address must be host:port without credentials")
		}
	}
	return cfg, nil
}

func (cfg Config) taskChannel(id discord.ID) bool {
	return id == cfg.ChannelID || slices.Contains(cfg.TaskChannels, id)
}

func (cfg Config) noteChannel(id discord.ID) bool {
	return slices.Contains(cfg.NoteChannels, id)
}

func (cfg Config) channels() []discord.ID {
	ids := append([]discord.ID{cfg.ChannelID}, cfg.TaskChannels...)
	ids = append(ids, cfg.NoteChannels...)
	slices.Sort(ids)
	return slices.Compact(ids)
}

func loadCredentials(home string, cfg Config) (credentials, error) {
	var secret credentials
	private := filepath.Join(home, "private")
	if err := makePrivateDir(private); err != nil {
		return secret, errors.New("cannot secure private/; check ownership and access")
	}
	path := filepath.Join(private, "credentials.json")
	if err := protect(path, false); err != nil {
		return secret, errors.New("cannot open or secure private/credentials.json")
	}
	if err := readJSON(path, &secret); err != nil {
		return secret, errors.New("private/credentials.json is missing or contains invalid JSON")
	}
	if strings.TrimSpace(secret.Token) == "" {
		return secret, errors.New("set bot_token in private/credentials.json")
	}
	if cfg.SOCKS5 != "" && ((secret.Username == "") != (secret.Password == "") ||
		len(secret.Username) > 255 || len(secret.Password) > 255) {
		return secret, errors.New("SOCKS5 authentication requires both fields of at most 255 bytes")
	}
	return secret, nil
}

func readJSON(path string, value any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), value)
}

func makePrivateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return protect(path, true)
}

func protect(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return errors.New("expected a real directory or regular file")
	}
	return protectAccess(path, directory)
}

func writeJSON(path string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return writeFile(path, append(raw, '\n'))
}

func writeFile(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".bridge-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp.Name(), path)
}
