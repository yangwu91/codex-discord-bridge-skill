package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
	"unicode/utf8"

	api "github.com/disgoorg/disgo/discord"
)

const (
	MaxMessageAttachments     = 10
	MaxAttachmentRequestBytes = 25 << 20
	AttachmentTransferTimeout = 5 * time.Minute
)

// Attachment exposes the files on a Discord message without exposing the signed URL.
type Attachment struct {
	ID          ID     `json:"id"`
	Filename    string `json:"filename"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type,omitempty"`
	url         string
}

type UploadFile struct {
	Filename string
	Size     int64
	Reader   io.Reader
}

func attachmentPayload(ctx context.Context, create api.MessageCreate, files []UploadFile) (*api.MultipartBuffer, error) {
	if len(files) < 1 || len(files) > MaxMessageAttachments {
		return nil, fmt.Errorf("Discord allows one to %d files per message", MaxMessageAttachments)
	}
	var size int64
	for _, file := range files {
		if file.Reader == nil || file.Filename == "" || !utf8.ValidString(file.Filename) || strings.ContainsAny(file.Filename, "\r\n\x00") {
			return nil, errors.New("invalid upload attachment")
		}
		if file.Size < 0 || file.Size > MaxAttachmentRequestBytes-size {
			return nil, errors.New("Discord message request exceeds 25 MiB")
		}
		size += file.Size
	}

	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	payload, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="payload_json"`},
		"Content-Type":        {"application/json"},
	})
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(payload).Encode(create); err != nil {
		return nil, err
	}
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part, err := writer.CreateFormFile(fmt.Sprintf("files[%d]", i), file.Filename)
		if err != nil {
			return nil, err
		}
		if _, err := io.CopyN(part, file.Reader, file.Size); err != nil {
			return nil, fmt.Errorf("could not read attachment %q: %w", file.Filename, err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	if buffer.Len() > MaxAttachmentRequestBytes {
		return nil, errors.New("Discord message request exceeds 25 MiB including multipart metadata")
	}
	return &api.MultipartBuffer{Buffer: &buffer, ContentType: writer.FormDataContentType()}, nil
}

// DownloadAttachment uses the URL supplied by a fresh Discord message response.
func (c *Client) DownloadAttachment(ctx context.Context, attachment Attachment, out io.Writer) error {
	if attachment.ID == 0 || attachment.Size < 0 || attachment.Size == math.MaxInt64 {
		return errors.New("Discord returned invalid attachment metadata")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, attachment.url, nil)
	if err != nil {
		return errors.New("Discord returned an invalid attachment URL")
	}
	if req.URL.Scheme != "https" || req.URL.User != nil ||
		(req.URL.Host != "cdn.discordapp.com" && req.URL.Host != "media.discordapp.net") {
		return errors.New("Discord attachment URL is outside the approved CDN")
	}
	req.Header.Set("Accept-Encoding", "identity")
	client := http.Client{Transport: c.http, Timeout: AttachmentTransferTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return safeError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Discord attachment download returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != attachment.Size {
		return errors.New("Discord attachment size differs from the message")
	}
	written, err := io.Copy(out, io.LimitReader(resp.Body, attachment.Size+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("could not save Discord attachment: %w", err)
	}
	if written != attachment.Size {
		return errors.New("Discord attachment size differs from the message")
	}
	return nil
}
