package discord

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/gorilla/websocket"
	"golang.org/x/net/proxy"
)

type ID = snowflake.ID

type Message struct {
	ID              ID           `json:"id"`
	GuildID         ID           `json:"guild_id"`
	ChannelID       ID           `json:"channel_id"`
	AuthorID        ID           `json:"author_id"`
	AuthorName      string       `json:"author_name,omitempty"`
	Bot             bool         `json:"bot,omitempty"`
	Webhook         bool         `json:"webhook,omitempty"`
	Content         string       `json:"content"`
	Mentions        []ID         `json:"mentions,omitempty"`
	MentionEveryone bool         `json:"mention_everyone,omitempty"`
	ReplyTo         ID           `json:"reply_to,omitempty"`
	Time            time.Time    `json:"time"`
	Edited          *time.Time   `json:"edited,omitempty"`
	Pinned          bool         `json:"pinned,omitempty"`
	Nonce           string       `json:"-"`
	Attachments     int          `json:"attachment_count,omitempty"`
	Files           []Attachment `json:"attachments,omitempty"`
}

func (m Message) Link() string {
	return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", m.GuildID, m.ChannelID, m.ID)
}

type Channel struct {
	ID      ID     `json:"id"`
	GuildID ID     `json:"guild_id"`
	Parent  ID     `json:"parent_id,omitempty"`
	Name    string `json:"name"`
}

type Event struct {
	Message   Message
	ChangedID ID
	ChannelID ID
	GuildID   ID
}

type Connection struct {
	Ready bool   `json:"ready"`
	Epoch uint64 `json:"connection_epoch,omitempty"`
	Error string `json:"error,omitempty"`
}

type Proxy struct {
	Address  string
	Username string
	Password string
}

type Client struct {
	bot     *bot.Client
	uploads rest.Client
	http    *http.Transport
	events  chan<- Event
	ctx     context.Context
	epoch   uint64
	mu      sync.Mutex
	problem string
}

func New(ctx context.Context, token string, settings Proxy, observed chan<- Event) (*Client, error) {
	c := &Client{ctx: ctx, events: observed}
	transport, websocketDialer, err := transports(settings, c.setProblem)
	if err != nil {
		return nil, err
	}
	c.http = transport
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	c.bot, err = disgo.New(token,
		bot.WithLogger(logger),
		bot.WithRestClientConfigOpts(rest.WithHTTPClient(&http.Client{Transport: transport, Timeout: 20 * time.Second})),
		bot.WithEventListenerFunc(func(_ *events.Ready) { c.connected() }),
		bot.WithEventListenerFunc(func(_ *events.Resumed) { c.connected() }),
		bot.WithEventListenerFunc(func(e *events.MessageCreate) {
			if e.GuildID != nil {
				c.publish(Event{Message: convert(e.Message, *e.GuildID)})
			}
		}),
		bot.WithEventListenerFunc(func(e *events.MessageUpdate) { c.changed(e.GenericMessage) }),
		bot.WithEventListenerFunc(func(e *events.MessageDelete) { c.changed(e.GenericMessage) }),
	)
	if err != nil {
		return nil, errors.New("Discord Bot token format is invalid")
	}
	// File uploads share the same rate limits and transport, with time for larger bodies.
	c.uploads = rest.NewClient(token, rest.WithLogger(logger), rest.WithRateLimiter(c.bot.Rest.RateLimiter()),
		rest.WithHTTPClient(&http.Client{Transport: transport, Timeout: AttachmentTransferTimeout}))
	// Construct the Gateway without an eager REST call so local status works during an outage.
	c.bot.Gateway = gateway.New(token, c.bot.EventManager.HandleGatewayEvent,
		gateway.WithLogger(logger),
		gateway.WithDialer(websocketDialer),
		gateway.WithIntents(gateway.IntentGuilds, gateway.IntentGuildMessages, gateway.IntentMessageContent),
		gateway.WithCloseHandler(func(_ gateway.Gateway, err error, _ bool) { c.setProblem(safeError(err).Error()) }),
	)
	return c, nil
}

func (c *Client) Open(ctx context.Context) error {
	err := c.bot.OpenGateway(ctx)
	if err != nil && c.Connection().Error == "" {
		c.setProblem(safeError(err).Error())
	}
	return safeError(err)
}

func (c *Client) Close(ctx context.Context) {
	c.bot.Close(ctx)
	c.http.CloseIdleConnections()
}

func (c *Client) Self() ID { return c.bot.ID() }

func (c *Client) Connection() Connection {
	ready := c.bot.Gateway.Status() == gateway.StatusReady
	c.mu.Lock()
	defer c.mu.Unlock()
	return Connection{Ready: ready && c.epoch != 0, Epoch: c.epoch, Error: c.problem}
}

func (c *Client) connected() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.problem = ""
	c.epoch++
}

func (c *Client) setProblem(problem string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.problem = problem
}

func (c *Client) publish(event Event) {
	select {
	case c.events <- event:
	case <-c.ctx.Done():
	}
}

func (c *Client) changed(e *events.GenericMessage) {
	if e.GuildID != nil {
		c.publish(Event{ChangedID: e.MessageID, ChannelID: e.ChannelID, GuildID: *e.GuildID})
	}
}

func (c *Client) Channel(ctx context.Context, guild, id ID) (Channel, error) {
	ch, err := c.guildChannel(ctx, guild, id)
	if err != nil {
		return Channel{}, err
	}
	info := Channel{ID: id, GuildID: guild, Name: ch.Name()}
	if _, thread := ch.(api.GuildThread); thread && ch.ParentID() != nil {
		info.Parent = *ch.ParentID()
	}
	return info, nil
}

func (c *Client) guildChannel(ctx context.Context, guild, id ID) (api.GuildChannel, error) {
	ch, err := c.bot.Rest.GetChannel(id, rest.WithCtx(ctx))
	if err != nil {
		return nil, safeError(err)
	}
	guildChannel, ok := ch.(api.GuildChannel)
	if !ok || guildChannel.GuildID() != guild {
		return nil, errors.New("channel is outside the configured Discord server")
	}
	return guildChannel, nil
}

func (c *Client) History(ctx context.Context, ch Channel, before ID, limit int) ([]Message, error) {
	page, err := c.bot.Rest.GetMessages(ch.ID, 0, before, 0, limit, rest.WithCtx(ctx))
	if err != nil {
		return nil, safeError(err)
	}
	messages := make([]Message, 0, len(page))
	for _, m := range page {
		messages = append(messages, convert(m, ch.GuildID))
	}
	sort.Slice(messages, func(i, j int) bool { return messages[i].ID > messages[j].ID })
	return messages, nil
}

func (c *Client) Message(ctx context.Context, ch Channel, id ID) (Message, error) {
	m, err := c.bot.Rest.GetMessage(ch.ID, id, rest.WithCtx(ctx))
	if err != nil {
		return Message{}, safeError(err)
	}
	return convert(*m, ch.GuildID), nil
}

func (c *Client) Pins(ctx context.Context, ch Channel, limit int) ([]Message, bool, error) {
	page, err := c.bot.Rest.GetChannelPins(ch.ID, time.Time{}, limit, rest.WithCtx(ctx))
	if err != nil {
		return nil, false, safeError(err)
	}
	messages := make([]Message, 0, len(page.Items))
	for _, pin := range page.Items {
		messages = append(messages, convert(pin.Message, ch.GuildID))
	}
	return messages, page.HasMore, nil
}

func (c *Client) Send(ctx context.Context, ch Channel, reply, notify ID, body, nonce string, files ...UploadFile) (Message, error) {
	mentions := &api.AllowedMentions{Parse: []api.AllowedMentionType{}, Roles: []ID{}, Users: []ID{}}
	body = strings.TrimSpace(body)
	if body != "" || len(files) == 0 {
		if err := ValidateMessage(body, notify); err != nil {
			return Message{}, err
		}
	}
	if len(files) != 0 && nonce == "" {
		var key [12]byte
		if _, err := rand.Read(key[:]); err != nil {
			return Message{}, err
		}
		nonce = hex.EncodeToString(key[:])
	}
	if notify != 0 {
		mentions.Users = append(mentions.Users, notify)
		body = "<@" + notify.String() + "> " + body
	}
	create := api.MessageCreate{Content: body, AllowedMentions: mentions, Nonce: nonce, EnforceNonce: nonce != ""}
	if reply != 0 {
		create.MessageReference = &api.MessageReference{MessageID: &reply, ChannelID: &ch.ID, FailIfNotExists: true}
	}
	var m *api.Message
	var err error
	if len(files) == 0 {
		m, err = c.bot.Rest.CreateMessage(ch.ID, create, rest.WithCtx(ctx))
	} else {
		payload, err := attachmentPayload(ctx, create, files)
		if err != nil {
			return Message{}, err
		}
		if err = c.uploads.Do(rest.CreateMessage.Compile(nil, ch.ID), payload, &m, rest.WithCtx(ctx)); err != nil {
			err = safeError(err)
			var response *HTTPError
			if errors.As(err, &response) && response.Status == http.StatusForbidden && response.Code == 50013 {
				return Message{}, fmt.Errorf("Discord Bot needs Attach Files and permission to send in this channel: %w", err)
			}
			return Message{}, err
		}
	}
	if err != nil {
		return Message{}, safeError(err)
	}
	if m == nil {
		return Message{}, errors.New("Discord returned no sent message")
	}
	return convert(*m, ch.GuildID), nil
}

func ValidateMessage(body string, notify ID) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return errors.New("message body is empty")
	}
	if notify != 0 {
		body = "<@" + notify.String() + "> " + body
	}
	if !utf8.ValidString(body) || len(utf16.Encode([]rune(body))) > 2000 {
		return errors.New("message body must be valid UTF-8 and fit Discord's 2000-character limit")
	}
	return nil
}

func convert(m api.Message, guild ID) Message {
	msg := Message{
		ID: m.ID, GuildID: guild, ChannelID: m.ChannelID, AuthorID: m.Author.ID,
		AuthorName: m.Author.EffectiveName(),
		Bot:        m.Author.Bot, Webhook: m.WebhookID != nil, Content: m.Content,
		Time: m.CreatedAt, Edited: m.EditedTimestamp, Pinned: m.Pinned, Nonce: string(m.Nonce),
		Attachments: len(m.Attachments), MentionEveryone: m.MentionEveryone,
	}
	for _, user := range m.Mentions {
		msg.Mentions = append(msg.Mentions, user.ID)
	}
	for _, file := range m.Attachments {
		attachment := Attachment{ID: file.ID, Filename: file.Filename, Size: int64(file.Size), url: file.URL}
		if file.ContentType != nil {
			attachment.ContentType = *file.ContentType
		}
		msg.Files = append(msg.Files, attachment)
	}
	ref := m.MessageReference
	if m.Type == api.MessageTypeReply && ref != nil && ref.Type == api.MessageReferenceTypeDefault &&
		ref.MessageID != nil && (ref.ChannelID == nil || *ref.ChannelID == m.ChannelID) {
		msg.ReplyTo = *ref.MessageID
	}
	return msg
}

type proxyFailure struct{ reason string }

func (err *proxyFailure) Error() string { return "SOCKS5 proxy: " + err.reason }

func transports(settings Proxy, problem func(string)) (*http.Transport, *websocket.Dialer, error) {
	direct := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	dial := direct.DialContext
	if settings.Address != "" {
		var auth *proxy.Auth
		if settings.Username != "" {
			auth = &proxy.Auth{User: settings.Username, Password: settings.Password}
		}
		proxied, err := proxy.SOCKS5("tcp", settings.Address, auth, direct)
		if err != nil {
			return nil, nil, errors.New("invalid SOCKS5 proxy configuration")
		}
		dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			handshake, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			conn, err := proxied.(proxy.ContextDialer).DialContext(handshake, network, addr)
			if err == nil {
				return conn, nil
			}
			reason := "connection or handshake failed"
			switch {
			case errors.Is(err, context.DeadlineExceeded):
				reason = "connection timed out"
			case errors.Is(err, syscall.ECONNREFUSED):
				reason = "connection refused"
			case strings.Contains(strings.ToLower(err.Error()), "auth"):
				reason = "authentication failed"
			}
			return nil, &proxyFailure{reason: reason}
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = dial
	ws := &websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
		NetDialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dial(ctx, network, addr)
			if err != nil {
				problem(safeError(err).Error())
			}
			return conn, err
		},
	}
	return tr, ws, nil
}

type HTTPError struct {
	Status int
	Code   int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("Discord REST HTTP %d (code %d)", e.Status, e.Code)
}

func safeError(err error) error {
	if err == nil {
		return nil
	}
	var failure *proxyFailure
	var response *rest.Error
	var socket *websocket.CloseError
	switch {
	case errors.As(err, &failure):
		return failure
	case errors.As(err, &response):
		return &HTTPError{Status: response.Response.StatusCode, Code: int(response.Code)}
	case errors.As(err, &socket):
		if socket.Code == 4014 {
			return errors.New("Discord Gateway rejected privileged intents (4014). Enable Message Content Intent")
		}
		return fmt.Errorf("Discord Gateway closed (%d)", socket.Code)
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errors.New("Discord connection or request failed")
	}
}
