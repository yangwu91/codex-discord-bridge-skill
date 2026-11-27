package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

const testSession = "91606344-0cad-48fa-aedb-7289420ce898"

func TestDiscordTaskResumesAndRequestsMissingEvidence(t *testing.T) {
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11, MuseID: 12, Workspace: "/workspace"}
	api := &testDiscord{guild: 1, bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
	coder := &scriptedCodex{steps: []string{
		`{"action":"ask_muse","message":"请回报样本口径和收益","constraints":["同一窗口"]}`,
		`{"action":"ask_muse","message":"缺交易成本，请补充","constraints":["同一窗口"]}`,
		`{"action":"finish","message":"成本计入后仍为正","constraints":["同一窗口"]}`,
	}}
	home := t.TempDir()
	s := openTestService(t, home, cfg, api, coder)

	input := discord.Message{ID: 100, ChannelID: 10, GuildID: 1, AuthorID: 11, Content: "<@13> 检查回测", Mentions: []discord.ID{13}}
	s.incoming(context.Background(), input)
	s.incoming(context.Background(), input)
	runTestWork(t, s)
	tasks := s.state.Tasks
	if len(tasks) != 1 || tasks[100].Session != testSession || tasks[100].Waiting == 0 {
		t.Fatalf("task was not persisted while waiting for Muse: %+v", tasks)
	}

	// Load the installation again and keep the same Codex session and Discord request.
	s = openTestService(t, home, cfg, api, coder)
	waiting := s.state.Tasks[100].Waiting
	s.incoming(context.Background(), discord.Message{ID: 205, ChannelID: 10, GuildID: 1, AuthorID: 12, ReplyTo: waiting - 1, Content: "unrelated"})
	s.incoming(context.Background(), discord.Message{ID: 210, ChannelID: 10, GuildID: 1, AuthorID: 99, ReplyTo: waiting, Content: "wrong sender"})
	noTestWork(t, s)
	s.incoming(context.Background(), discord.Message{ID: 215, ChannelID: 10, GuildID: 1, AuthorID: 12, ReplyTo: waiting, Content: "样本 100，收益为正"})
	runTestWork(t, s)
	second := s.state.Tasks[100].Waiting
	s.incoming(context.Background(), discord.Message{ID: 225, ChannelID: 10, GuildID: 1, AuthorID: 12, ReplyTo: second, Content: "计入成本仍为正"})
	runTestWork(t, s)
	if got := s.state.Tasks[100]; !got.Complete || len(got.Exchanges) != 3 {
		t.Fatalf("task did not finish after follow-up: %+v", got)
	}
	if !slices.Equal(coder.sessions, []string{"", testSession, testSession}) || len(api.sent) != 3 {
		t.Fatalf("unexpected sessions or duplicate replies: %v, %d", coder.sessions, len(api.sent))
	}
}

type scriptedCodex struct {
	steps    []string
	sessions []string
	prompts  []string
}

func (c *scriptedCodex) Turn(_ context.Context, _, session, prompt, schema string, record func(string) error) (string, error) {
	if !json.Valid([]byte(schema)) {
		return "", fmt.Errorf("invalid output schema")
	}
	if err := record(testSession); err != nil {
		return "", err
	}
	index := len(c.sessions)
	c.sessions = append(c.sessions, session)
	c.prompts = append(c.prompts, prompt)
	if index >= len(c.steps) {
		return "", fmt.Errorf("unexpected Codex turn")
	}
	return c.steps[index], nil
}

type testDiscord struct {
	guild, bot discord.ID
	ready      bool
	epoch      uint64
	messages   map[discord.ID][]discord.Message
	sent       []discord.Message
	page       func(discord.ID) error
	names      map[discord.ID]string
	parents    map[discord.ID]discord.ID
}

func (d *testDiscord) Open(context.Context) error { return nil }
func (d *testDiscord) Close(context.Context)      {}
func (d *testDiscord) Self() discord.ID           { return d.bot }
func (d *testDiscord) Connection() discord.Connection {
	return discord.Connection{Ready: d.ready, Epoch: d.epoch}
}
func (d *testDiscord) Channel(_ context.Context, guild, id discord.ID) (discord.Channel, error) {
	name := d.names[id]
	if name == "" {
		name = "test"
	}
	return discord.Channel{GuildID: guild, ID: id, Name: name, Parent: d.parents[id]}, nil
}
func (d *testDiscord) CheckHistory(context.Context, discord.Channel) error { return nil }
func (d *testDiscord) History(_ context.Context, ch discord.Channel, before discord.ID, limit int) ([]discord.Message, error) {
	if d.page != nil {
		if err := d.page(before); err != nil {
			return nil, err
		}
	}
	page := make([]discord.Message, 0, limit)
	for _, m := range d.messages[ch.ID] {
		if before == 0 || m.ID < before {
			page = append(page, m)
			if len(page) == limit {
				break
			}
		}
	}
	return page, nil
}
func (d *testDiscord) Message(_ context.Context, ch discord.Channel, id discord.ID) (discord.Message, error) {
	for _, m := range d.messages[ch.ID] {
		if m.ID == id {
			return m, nil
		}
	}
	return discord.Message{}, fmt.Errorf("mock message %s absent", id)
}
func (d *testDiscord) Pins(context.Context, discord.Channel, int) ([]discord.Message, bool, error) {
	return nil, false, nil
}
func (d *testDiscord) Send(_ context.Context, ch discord.Channel, reply, notify discord.ID, body, nonce string) (discord.Message, error) {
	if notify != 0 {
		body = "<@" + notify.String() + "> " + strings.TrimSpace(body)
	}
	m := discord.Message{
		ID: max(reply+1, 200+discord.ID(len(d.sent))), GuildID: ch.GuildID, ChannelID: ch.ID,
		AuthorID: d.bot, Bot: true, ReplyTo: reply, Content: body, Nonce: nonce,
	}
	d.sent = append(d.sent, m)
	d.messages[ch.ID] = append([]discord.Message{m}, d.messages[ch.ID]...)
	return m, nil
}

func openTestService(t *testing.T, home string, cfg Config, api discordAPI, runner turnRunner) *service {
	t.Helper()
	s := newTestService(t, home, cfg, api, runner)
	for _, id := range s.activeChannelsLocked() {
		s.syncChannel(context.Background(), id, api.Connection().Epoch)
	}
	return s
}

func newTestService(t *testing.T, home string, cfg Config, api discordAPI, runner turnRunner) *service {
	t.Helper()
	if err := makePrivateDir(statePath(home, "")); err != nil {
		t.Fatal(err)
	}
	state, err := loadState(home, cfg.GuildID)
	if err != nil {
		t.Fatal(err)
	}
	return &service{
		home: home, cfg: cfg, api: api, runner: runner, state: state,
		log: io.Discard, last: time.Now(), changed: make(chan struct{}),
		history: make(map[discord.ID]historyStatus), syncRequested: make(chan struct{}, 1),
	}
}

func runTestWork(t *testing.T, s *service) {
	t.Helper()
	s.mu.Lock()
	s.prepareWorkLocked()
	task, ok := s.nextTaskLocked()
	s.mu.Unlock()
	if !ok {
		t.Fatalf("no runnable task: %+v", s.status())
	}
	s.runTask(context.Background(), task)
}

func noTestWork(t *testing.T, s *service) {
	t.Helper()
	s.mu.Lock()
	s.prepareWorkLocked()
	task, ok := s.nextTaskLocked()
	s.mu.Unlock()
	if ok {
		t.Fatalf("unexpected task: %+v", task)
	}
}
