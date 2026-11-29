package discord

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
)

func TestSendMultipartAttachmentOnlyReply(t *testing.T) {
	const filename = `结果 "样本".csv`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/channels/10/messages" || r.Header.Get("Authorization") != "Bot fixture" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		parts, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			http.Error(w, "invalid multipart request", http.StatusBadRequest)
			return
		}
		payload, err := parts.NextPart()
		if err != nil {
			t.Error(err)
			http.Error(w, "missing payload", http.StatusBadRequest)
			return
		}
		var message api.MessageCreate
		err = json.NewDecoder(payload).Decode(&message)
		if payload.FormName() != "payload_json" || err != nil || message.Content != "" ||
			message.MessageReference == nil || message.MessageReference.MessageID == nil || *message.MessageReference.MessageID != 100 ||
			message.AllowedMentions == nil || len(message.AllowedMentions.Parse) != 0 || !message.EnforceNonce {
			t.Errorf("unexpected reply payload: %+v, %v", message, err)
		}
		file, err := parts.NextPart()
		if err != nil {
			t.Error(err)
			http.Error(w, "missing upload file", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(file)
		if err != nil || file.FormName() != "files[0]" || file.FileName() != filename || string(body) != "a,b" {
			t.Errorf("wrong upload part: %s %q %q, %v", file.FormName(), file.FileName(), body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"101","channel_id":"10","author":{"id":"13","username":"fixture"},"attachments":[{"id":"40","filename":"report.csv","size":3,"content_type":"text/csv","url":"https://cdn.discordapp.com/attachments/10/40/report.csv?hm=fixture-signature"}]}`)
	}))
	defer server.Close()

	restClient := rest.NewClient("fixture", rest.WithURL(server.URL), rest.WithHTTPClient(server.Client()),
		rest.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	defer restClient.Close(t.Context())
	c := &Client{uploads: restClient}
	m, err := c.Send(t.Context(), Channel{GuildID: 1, ID: 10}, 100, 0, "", "",
		UploadFile{Filename: filename, Size: 3, Reader: strings.NewReader("a,b")})
	if err != nil || len(m.Files) != 1 || m.Attachments != 1 || m.Files[0].ID != 40 ||
		m.Files[0].Size != 3 || m.Files[0].ContentType != "text/csv" {
		t.Fatalf("attachment response = %+v, %v", m, err)
	}
	raw, err := json.Marshal(m)
	if err != nil || bytes.Contains(raw, []byte("fixture-signature")) {
		t.Fatalf("signed CDN URL was exposed: %s, %v", raw, err)
	}
}

func TestDownloadAttachmentVerifiesResponseAndNeverFollowsRedirects(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.Query().Get("hm") != "fixture-signature" {
			t.Error("CDN request did not use the original signed link without bot authentication")
		}
		switch r.URL.Path {
		case "/attachments/10/20/ok.txt":
			_, _ = io.WriteString(w, "attachment")
		case "/attachments/10/20/redirect.txt":
			http.Redirect(w, r, "https://example.invalid/unexpected", http.StatusFound)
		default:
			t.Errorf("unexpected CDN request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	tr := http.DefaultTransport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	tr.TLSClientConfig = &tls.Config{RootCAs: roots, ServerName: "127.0.0.1"}
	c := &Client{http: tr}
	const cdn = "https://cdn.discordapp.com/attachments/10/20/"
	const signature = "?hm=fixture-signature"
	var out bytes.Buffer
	file := Attachment{ID: 20, Size: 10, url: cdn + "ok.txt" + signature}
	if err := c.DownloadAttachment(t.Context(), file, &out); err != nil || out.String() != "attachment" {
		t.Fatalf("download = %q, %v", out.String(), err)
	}
	file.Size--
	if err := c.DownloadAttachment(t.Context(), file, io.Discard); err == nil {
		t.Fatal("accepted a download with a different size")
	}
	file.url = cdn + "redirect.txt" + signature
	if err := c.DownloadAttachment(t.Context(), file, io.Discard); err == nil {
		t.Fatal("accepted a CDN redirect")
	}
	file.url = "https://example.invalid/attachments/10/20/ok.txt" + signature
	if err := c.DownloadAttachment(t.Context(), file, io.Discard); err == nil {
		t.Fatal("accepted an attachment from outside Discord's CDN")
	}
}
