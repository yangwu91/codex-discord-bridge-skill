package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

type DownloadedFile struct {
	AttachmentID discord.ID `json:"attachment_id"`
	Filename     string     `json:"filename"`
	Path         string     `json:"path"`
	Size         int64      `json:"size"`
	SHA256       string     `json:"sha256"`
}

func (s *service) sendLocalMessage(ctx context.Context, ch discord.Channel, req Request) Response {
	notify := discord.ID(0)
	if req.Notify || req.NotifyAccount != 0 {
		account, err := s.cfg.selectReplyAccount(req.NotifyAccount)
		if err != nil {
			return failure("invalid_request", err)
		}
		notify = account
	}

	if len(req.Files) > discord.MaxMessageAttachments {
		return failure("invalid_request", fmt.Errorf("Discord allows up to %d files per message", discord.MaxMessageAttachments))
	}
	var handles []*os.File
	defer func() {
		for _, file := range handles {
			_ = file.Close()
		}
	}()
	var files []discord.UploadFile
	remaining := int64(discord.MaxAttachmentRequestBytes)
	for _, name := range req.Files {
		if !filepath.IsAbs(name) {
			return failure("invalid_request", errors.New("upload paths must be absolute"))
		}
		info, err := os.Stat(name)
		if err != nil {
			return failure("file_error", err)
		}
		if !info.Mode().IsRegular() {
			return failure("file_error", fmt.Errorf("upload requires a regular file: %q", name))
		}
		if info.Size() > remaining {
			return failure("invalid_request", errors.New("Discord message request exceeds 25 MiB"))
		}
		file, err := os.Open(name)
		if err != nil {
			return failure("file_error", err)
		}
		handles = append(handles, file)
		opened, err := file.Stat()
		if err != nil {
			return failure("file_error", err)
		}
		if !os.SameFile(info, opened) || opened.Size() != info.Size() {
			return failure("file_error", fmt.Errorf("upload file changed while opening: %q", name))
		}
		if s.isBridgeCredential(opened) {
			return failure("forbidden", errors.New("bridge credential files are private"))
		}
		files = append(files, discord.UploadFile{Filename: attachmentName(filepath.Base(name)), Size: opened.Size(), Reader: file})
		remaining -= opened.Size()
	}

	m, err := s.api.Send(ctx, ch, req.ReplyTo, notify, req.Text, "", files...)
	if err != nil {
		s.log.Warn("Discord send failed", "channel", ch.ID, "reply_to", req.ReplyTo, "error", err.Error())
		return failure("discord_error", err)
	}
	s.logMessage("Discord message sent", "local", ch.Name, m)
	return Response{Message: &m}
}

func (s *service) isBridgeCredential(info os.FileInfo) bool {
	for _, name := range []string{
		filepath.Join(s.home, "private", "credentials.json"),
		statePath(s.home, "control.json"),
		statePath(s.home, trayControlName),
	} {
		if saved, err := os.Stat(name); err == nil && os.SameFile(info, saved) {
			return true
		}
	}
	return false
}

func (s *service) downloadFiles(ctx context.Context, ch discord.Channel, req Request) Response {
	if req.MessageID == 0 || !filepath.IsAbs(req.Directory) {
		return failure("invalid_request", errors.New("download requires a message ID and an absolute destination directory"))
	}
	// Fetch the message again so its signed CDN URLs are current.
	m, err := s.api.Message(ctx, ch, req.MessageID)
	if err != nil {
		return failure("discord_error", err)
	}
	if m.ID != req.MessageID || m.ChannelID != ch.ID {
		return failure("discord_error", errors.New("Discord returned a different message"))
	}
	var files []discord.Attachment
	for _, file := range m.Files {
		if req.Attachment == 0 || req.Attachment == file.ID {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return failure("no_attachment", errors.New("the message has no matching attachment"))
	}
	if err := os.MkdirAll(req.Directory, 0700); err != nil {
		return failure("file_error", err)
	}
	root, err := os.OpenRoot(req.Directory)
	if err != nil {
		return failure("file_error", err)
	}
	defer root.Close()

	var result Response
	for _, file := range files {
		saved, err := s.saveAttachment(ctx, root, file)
		if err != nil {
			result.Code, result.Error = "download_failed", fmt.Sprintf("attachment %s: %s", file.ID, err)
			return result
		}
		result.Downloads = append(result.Downloads, saved)
		s.log.Info("Discord attachment downloaded", "channel", ch.ID, "channel_name", ch.Name,
			"message", m.ID, "attachment", file.ID, "bytes", file.Size, "detail", saved.Path)
	}
	return result
}

func (s *service) saveAttachment(ctx context.Context, root *os.Root, attachment discord.Attachment) (DownloadedFile, error) {
	name := attachmentName(attachment.Filename)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	var file *os.File
	for suffix := 2; ; suffix++ {
		if err := ctx.Err(); err != nil {
			return DownloadedFile{}, err
		}
		opened, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			file = opened
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return DownloadedFile{}, err
		}
		name = fmt.Sprintf("%s-%d%s", base, suffix, ext)
	}
	hash := sha256.New()
	downloadErr := s.api.DownloadAttachment(ctx, attachment, io.MultiWriter(file, hash))
	if err := errors.Join(downloadErr, file.Close()); err != nil {
		return DownloadedFile{}, errors.Join(err, root.Remove(name))
	}
	return DownloadedFile{
		AttachmentID: attachment.ID, Filename: attachment.Filename, Path: filepath.Join(root.Name(), name),
		Size: attachment.Size, SHA256: hex.EncodeToString(hash.Sum(nil)),
	}, nil
}

func attachmentName(filename string) string {
	name := path.Base(strings.ReplaceAll(filename, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(name, " .")
	if name == "" {
		return "attachment"
	}
	if !filepath.IsLocal(name) {
		return "_" + name
	}
	return name
}
