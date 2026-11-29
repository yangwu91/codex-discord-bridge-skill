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

	"github.com/yangwu91/codex-discord-bridge-skill/internal/codex"
	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

type Config struct {
	GuildID         discord.ID        `json:"guild_id"`
	ChannelID       discord.ID        `json:"channel_id"`
	UserID          discord.ID        `json:"user_id"`
	ReplyAccountIDs []discord.ID      `json:"reply_account_ids,omitempty"`
	TaskChannels    []discord.ID      `json:"task_channel_ids"`
	NoteChannels    []discord.ID      `json:"note_channel_ids"`
	CodexCLI        string            `json:"codex_cli"`
	SandboxMode     codex.SandboxMode `json:"sandbox_mode"`
	IdleMinutes     int               `json:"idle_timeout_minutes"`
	SOCKS5          string            `json:"socks5_address"`
}

type credentials struct {
	Token    string `json:"bot_token"`
	Username string `json:"socks5_username"`
	Password string `json:"socks5_password"`
}

func LoadConfig(home string) (Config, error) {
	// An explicitly empty list overrides older single-account settings.
	file := struct {
		Config
		ReplyAccounts      json.RawMessage `json:"reply_account_ids"`
		ReplyAccount       json.RawMessage `json:"reply_account_id"`
		LegacyReplyAccount json.RawMessage `json:"muse_id"`
	}{Config: Config{IdleMinutes: 60}}
	if err := readJSON(filepath.Join(home, "config.json"), &file); err != nil {
		return file.Config, fmt.Errorf("read config.json: %w", err)
	}
	cfg := file.Config
	if file.ReplyAccounts != nil {
		if err := json.Unmarshal(file.ReplyAccounts, &cfg.ReplyAccountIDs); err != nil {
			return cfg, errors.New("reply_account_ids must be an array of valid Discord IDs")
		}
	} else {
		account := file.ReplyAccount
		if account == nil {
			account = file.LegacyReplyAccount
		}
		if account != nil && string(account) != `""` {
			var id discord.ID
			if err := json.Unmarshal(account, &id); err != nil {
				return cfg, errors.New("invalid reply account ID in the previous configuration")
			}
			if id != 0 {
				cfg.ReplyAccountIDs = []discord.ID{id}
			}
		}
	}
	if cfg.GuildID == 0 || cfg.ChannelID == 0 || cfg.UserID == 0 {
		return cfg, errors.New("set valid guild_id, channel_id and user_id in config.json")
	}
	if slices.Contains(cfg.ReplyAccountIDs, 0) || slices.Contains(cfg.ReplyAccountIDs, cfg.UserID) {
		return cfg, errors.New("reply_account_ids must contain valid Discord IDs distinct from user_id")
	}
	slices.Sort(cfg.ReplyAccountIDs)
	cfg.ReplyAccountIDs = slices.Compact(cfg.ReplyAccountIDs)
	if slices.Contains(cfg.TaskChannels, 0) || slices.Contains(cfg.NoteChannels, 0) {
		return cfg, errors.New("channel lists in config.json must contain valid Discord IDs")
	}
	if cfg.NoteChannels == nil {
		cfg.NoteChannels = []discord.ID{cfg.ChannelID}
	}
	if cfg.IdleMinutes < 0 || cfg.IdleMinutes > int((1<<63-1)/time.Minute) {
		return cfg, errors.New("idle_timeout_minutes must be a nonnegative number of minutes")
	}
	mode, err := codex.ParseSandboxMode(string(cfg.SandboxMode))
	if err != nil {
		return cfg, fmt.Errorf("sandbox_mode in config.json: %w", err)
	}
	cfg.SandboxMode = mode
	if cfg.SOCKS5 != "" {
		host, port, err := net.SplitHostPort(cfg.SOCKS5)
		portNum, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || portErr != nil || portNum == 0 || host == "" || strings.ContainsAny(host, " /@\t\r\n") {
			return cfg, errors.New("socks5_address must be host:port without credentials")
		}
	}
	return cfg, nil
}

func (cfg Config) selectSandbox(override string) (codex.SandboxMode, error) {
	if strings.TrimSpace(override) == "" {
		return cfg.SandboxMode, nil
	}
	return codex.ParseSandboxMode(override)
}

func (cfg Config) selectReplyAccount(preferred discord.ID) (discord.ID, error) {
	switch {
	case len(cfg.ReplyAccountIDs) == 0:
		return 0, errors.New("reply_account_ids is empty")
	case preferred == 0 && len(cfg.ReplyAccountIDs) == 1:
		return cfg.ReplyAccountIDs[0], nil
	case slices.Contains(cfg.ReplyAccountIDs, preferred):
		return preferred, nil
	default:
		return 0, errors.New("select a specific account from reply_account_ids")
	}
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
