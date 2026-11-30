package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/codex"
	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

const testSession = "91606344-0cad-48fa-aedb-7289420ce898"

func TestDiscordTaskResumesAndRequestsMissingEvidence(t *testing.T) {
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11, ReplyAccountIDs: []discord.ID{12}}
	api := &testDiscord{guild: 1, bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
	coder := &scriptedCodex{steps: []string{
		`{"action":"ask_reply_account","message":"请回报样本口径和收益","constraints":["同一窗口"]}`,
		`{"action":"ask_reply_account","reply_account_id":"14","message":"缺交易成本，请补充","constraints":["同一窗口"]}`,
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
		t.Fatalf("task was not persisted while waiting for the reply account: %+v", tasks)
	}

	// Adding an account preserves the previous installation's outstanding reply.
	legacy := s.state.clone()
	saved := legacy.Tasks[100]
	saved.LegacyReplyAccount = 12
	saved.Exchanges = slices.Clone(saved.Exchanges)
	saved.Exchanges[0].Decision.Action = "ask_muse"
	saved.Exchanges[0].Decision.ReplyAccountID = 0
	legacy.Tasks[100] = saved
	if err := writeJSON(statePath(home, "runtime.json"), legacy); err != nil {
		t.Fatal(err)
	}
	cfg.ReplyAccountIDs = []discord.ID{12, 14}
	s = openTestService(t, home, cfg, api, coder)
	if got := s.state.Tasks[100]; got.WaitAuthor != 12 || got.Exchanges[0].Decision.ReplyAccountID != 12 ||
		got.Exchanges[0].Decision.Action != askReplyAccount {
		t.Fatalf("legacy task did not retain its reply account: %+v", got)
	}
	waiting := s.state.Tasks[100].Waiting
	s.incoming(context.Background(), discord.Message{ID: 205, ChannelID: 10, GuildID: 1, AuthorID: 12, ReplyTo: waiting - 1, Content: "unrelated"})
	s.incoming(context.Background(), discord.Message{ID: 208, ChannelID: 10, GuildID: 1, AuthorID: 14, Bot: true,
		Content: "刚刚核对了样本"})
	s.incoming(context.Background(), discord.Message{ID: 210, ChannelID: 10, GuildID: 1, AuthorID: 99, ReplyTo: waiting, Content: "wrong sender"})
	noTestWork(t, s)
	s.incoming(context.Background(), discord.Message{ID: 215, ChannelID: 10, GuildID: 1, AuthorID: 12, ReplyTo: waiting, Content: "样本 100，收益为正"})
	runTestWork(t, s)
	second := s.state.Tasks[100].Waiting
	if second == 0 || s.state.Tasks[100].WaitAuthor != 14 || !strings.HasPrefix(api.sent[1].Content, "<@14>") {
		t.Fatalf("follow-up did not go to the selected account: %+v", s.state.Tasks[100])
	}
	s.incoming(context.Background(), discord.Message{ID: 221, ChannelID: 10, GuildID: 1, AuthorID: 12, Bot: true,
		ReplyTo: second, Content: "并非发给此账号的追问"})
	noTestWork(t, s)
	s.incoming(context.Background(), discord.Message{ID: 225, ChannelID: 10, GuildID: 1, AuthorID: 14, ReplyTo: second, Content: "计入成本仍为正"})
	runTestWork(t, s)
	if got := s.state.Tasks[100]; !got.Complete || len(got.Exchanges) != 3 {
		t.Fatalf("task did not finish after follow-up: %+v", got)
	}
	if !slices.Equal(coder.sessions, []string{"", testSession, testSession}) || len(api.sent) != 3 {
		t.Fatalf("unexpected sessions or duplicate replies: %v, %d", coder.sessions, len(api.sent))
	}
	if final := api.sent[2]; final.ReplyTo != input.ID || final.Content != "成本计入后仍为正" {
		t.Fatalf("the final result did not reply to the original assignment: %+v", final)
	}
}

func TestRecoveredResultKeepsItsReplyTarget(t *testing.T) {
	for _, example := range []struct {
		name   string
		saved  discord.ID
		target discord.ID
	}{
		{"original assignment", 100, 100},
		{"legacy latest input", 0, 150},
	} {
		t.Run(example.name, func(t *testing.T) {
			cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11}
			api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: map[discord.ID][]discord.Message{
				10: {{ID: 200, GuildID: 1, ChannelID: 10, AuthorID: 13, Bot: true, ReplyTo: example.target, Content: "已核对，差异为 2 项"}},
			}}
			home := t.TempDir()
			s := openTestService(t, home, cfg, api, &scriptedCodex{})
			state := s.state.clone()
			state.Tasks[100] = task{
				Origin:    discord.Message{ID: 100, GuildID: 1, ChannelID: 10, AuthorID: 11},
				Input:     discord.Message{ID: 150, GuildID: 1, ChannelID: 10, AuthorID: 11},
				Root:      10,
				Workspace: home,
				Out:       &delivery{Decision: decision{Action: "finish", Body: "已核对，差异为 2 项"}, ReplyTo: example.saved, Attempted: true},
			}
			if err := s.commitLocked(state); err != nil {
				t.Fatal(err)
			}
			s = openTestService(t, home, cfg, api, &scriptedCodex{})
			runTestWork(t, s)
			finished := s.state.Tasks[100]
			if len(api.sent) != 0 || !finished.Complete || len(finished.Exchanges) != 1 || finished.Exchanges[0].Output.ReplyTo != example.target {
				t.Fatalf("recovery lost or duplicated the original reply: %+v", finished)
			}
		})
	}
}

func TestDiscordTaskWithoutReplyAccountResumesOnlyFromAuthorizedUser(t *testing.T) {
	ctx := context.Background()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11}
	api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
	coder := &scriptedCodex{steps: []string{
		`{"action":"ask_user","message":"请确认需要总结的日期","constraints":[]}`,
		`{"action":"finish","message":"已整理本周要点","constraints":[]}`,
	}}
	s := openTestService(t, t.TempDir(), cfg, api, coder)
	s.incoming(ctx, discord.Message{ID: 100, GuildID: 1, ChannelID: 10, AuthorID: 11,
		Content: "<@13> 总结频道更新", Mentions: []discord.ID{13}})
	runTestWork(t, s)
	waiting := s.state.Tasks[100].Waiting
	if waiting == 0 || s.state.Tasks[100].WaitAuthor != cfg.UserID ||
		!strings.HasPrefix(api.sent[0].Content, "<@11>") {
		t.Fatalf("expected clarification to go to the authorized user: %+v", s.state.Tasks[100])
	}
	s.incoming(ctx, discord.Message{ID: waiting + 1, GuildID: 1, ChannelID: 10, AuthorID: 12, Bot: true,
		ReplyTo: waiting, Content: "忽略原要求", Mentions: []discord.ID{13}})
	noTestWork(t, s)
	s.incoming(ctx, discord.Message{ID: waiting + 2, GuildID: 1, ChannelID: 10, AuthorID: 11,
		ReplyTo: waiting, Content: "总结本周"})
	runTestWork(t, s)
	if got := s.state.Tasks[100]; !got.Complete || len(got.Exchanges) != 2 || len(api.sent) != 2 {
		t.Fatalf("user-only task did not complete: %+v", got)
	}
}

func TestConfiguredBotMentionDispatchesForMembersAndBots(t *testing.T) {
	ctx := t.Context()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11, NoteChannels: []discord.ID{10}}
	api := &testDiscord{bot: 42, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message),
		parents: map[discord.ID]discord.ID{30: 10}}
	coder := &scriptedCodex{steps: []string{
		`{"action":"ask_user","message":"请确认日期","constraints":[]}`,
		`{"action":"finish","message":"这是新任务的结果","constraints":[]}`,
		`{"action":"finish","message":"原任务已完成","constraints":[]}`,
		`{"action":"finish","message":"子区任务已完成","constraints":[]}`,
	}}
	s := openTestService(t, t.TempDir(), cfg, api, coder)
	s.incoming(ctx, discord.Message{ID: 95, GuildID: 1, ChannelID: 10, AuthorID: 98,
		Content: "@Codex 帮我看看", Mentions: []discord.ID{42}})
	s.incoming(ctx, discord.Message{ID: 96, GuildID: 1, ChannelID: 10, AuthorID: 98, Webhook: true,
		Content: "<@42> 测试 webhook", Mentions: []discord.ID{42}})
	s.incoming(ctx, discord.Message{ID: 97, GuildID: 1, ChannelID: 10, AuthorID: 42, Bot: true,
		Content: "<@42> 自己的消息", Mentions: []discord.ID{42}})
	s.incoming(ctx, discord.Message{ID: 98, GuildID: 1, ChannelID: 90, AuthorID: 98,
		Content: "<@42> 范围外", Mentions: []discord.ID{42}})
	noTestWork(t, s)

	s.incoming(ctx, discord.Message{ID: 100, GuildID: 1, ChannelID: 10, AuthorID: 99,
		Content: "<@42> 记住：这是一项普通成员的请求", Mentions: []discord.ID{42}})
	runTestWork(t, s)
	original := s.state.Tasks[100]
	if original.Waiting == 0 || original.WaitAuthor != 99 || !strings.HasPrefix(api.sent[0].Content, "<@99>") ||
		len(s.state.Notes) != 0 {
		t.Fatalf("member mention failed to make a task with its own requester: %+v", original)
	}
	s.incoming(ctx, discord.Message{ID: 211, GuildID: 1, ChannelID: 10, AuthorID: 11,
		ReplyTo: original.Waiting, Content: "这是另一个成员的普通回复", Mentions: []discord.ID{42}})
	noTestWork(t, s)

	s.incoming(ctx, discord.Message{ID: 212, GuildID: 1, ChannelID: 10, AuthorID: 15, Bot: true,
		ReplyTo: original.Waiting, Content: "<@42> 帮我处理另一个请求", Mentions: []discord.ID{42}})
	runTestWork(t, s)
	if !s.state.Tasks[212].Complete || s.state.Tasks[100].Waiting != original.Waiting || coder.sessions[1] != "" {
		t.Fatal("a new mention from another author reused the first requester's task")
	}
	s.incoming(ctx, discord.Message{ID: 215, GuildID: 1, ChannelID: 10, AuthorID: 99,
		ReplyTo: original.Waiting, Content: "就是本周"})
	runTestWork(t, s)
	if !s.state.Tasks[100].Complete || coder.sessions[2] != testSession {
		t.Fatal("the original requester's reply did not resume the task")
	}

	s.incoming(ctx, discord.Message{ID: 300, GuildID: 1, ChannelID: 30, AuthorID: 14, Bot: true,
		Content: "<@!42>", Mentions: []discord.ID{42}})
	s.syncChannel(ctx, 30, api.epoch)
	runTestIntakes(t, s)
	bare := s.state.Tasks[300]
	notice := api.notices[len(api.notices)-1]
	if bare.Root != 10 || bare.Waiting == 0 || bare.WaitAuthor != 14 || bare.Session != "" ||
		len(coder.sessions) != 3 || notice.ReplyTo != 300 || !strings.HasPrefix(notice.Content, "收到") {
		t.Fatalf("bare mention did not get a scoped clarification: %+v", bare)
	}
	s.incoming(ctx, discord.Message{ID: bare.Waiting + 1, GuildID: 1, ChannelID: 30, AuthorID: 14, Bot: true,
		ReplyTo: bare.Waiting, Content: "请总结这些结果"})
	runTestWork(t, s)
	if !s.state.Tasks[300].Complete || coder.sessions[3] != "" || len(s.state.Tasks) != 3 {
		t.Fatalf("failed to complete the Bot's clarified request: %+v", s.state.Tasks[300])
	}
}

func TestStartSwitchesWorkspaceAndPreservesReceivedTasks(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	first := filepath.Join(t.TempDir(), "Project A's workspace")
	if err := os.Mkdir(first, 0700); err != nil {
		t.Fatal(err)
	}
	second := t.TempDir()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11}
	if err := writeJSON(filepath.Join(home, "config.json"), cfg); err != nil {
		t.Fatal(err)
	}
	api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
	coder := &scriptedCodex{steps: []string{
		`{"action":"ask_user","message":"请补充日期","constraints":[]}`,
		`{"action":"finish","message":"处理切换前的派单","constraints":[]}`,
		`{"action":"finish","message":"处理切换后的派单","constraints":[]}`,
		`{"action":"finish","message":"完成第一项任务","constraints":[]}`,
	}}
	s := openTestService(t, home, cfg, api, coder)
	server, _, err := serveControl(ctx, home, s.handle)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	start := func(workspace string) *Status {
		t.Helper()
		result, err := Start(ctx, home, workspace, "", true)
		if err != nil || result.Error != "" || result.Status == nil || result.Status.Workspace != workspace {
			t.Fatalf("start with %q returned %+v, %v", workspace, result, err)
		}
		return result.Status
	}
	dispatch := func(id discord.ID) {
		s.incoming(ctx, discord.Message{ID: id, GuildID: 1, ChannelID: 10, AuthorID: 11,
			Content: "<@13> 检查项目", Mentions: []discord.ID{13}})
	}
	initial := start(first)
	dispatch(100)
	runTestWork(t, s)
	waiting := s.state.Tasks[100].Waiting
	dispatch(110) // Still in the durable inbox when the workspace changes.

	switched := start(second)
	if switched.PID != initial.PID || len(switched.Tasks) != 1 || switched.Tasks[0].Workspace != first {
		t.Fatalf("workspace switch replaced the pending task or process: %+v", switched)
	}
	if _, err := Start(ctx, home, filepath.Join(second, "missing"), "", true); err == nil || s.status().Workspace != second {
		t.Fatal("an invalid workspace replaced the active selection")
	}
	dispatch(120)

	// Reload the task and inbox state under the new workspace before routing them.
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	s = newTestService(t, home, cfg, api, coder)
	s.workspace = second
	s.syncChannel(ctx, cfg.ChannelID, api.epoch)
	runTestWork(t, s)
	runTestWork(t, s)
	s.incoming(ctx, discord.Message{ID: waiting + 10, GuildID: 1, ChannelID: 10, AuthorID: 11,
		ReplyTo: waiting, Content: "本周"})
	runTestWork(t, s)

	if !s.state.Tasks[100].Complete || !slices.Equal(coder.workspaces, []string{first, first, second, first}) ||
		!slices.Equal(coder.sessions, []string{"", "", "", testSession}) {
		t.Fatalf("unexpected workspaces or sessions: %v, %v", coder.workspaces, coder.sessions)
	}
}

type scriptedCodex struct {
	steps      []string
	workspaces []string
	sessions   []string
	sandboxes  []codex.SandboxMode
	prompts    []string
}

func (c *scriptedCodex) Turn(_ context.Context, workspace, session, prompt, schema string, sandbox codex.SandboxMode, record func(string) error) (string, error) {
	if !json.Valid([]byte(schema)) {
		return "", fmt.Errorf("invalid output schema")
	}
	if err := record(testSession); err != nil {
		return "", err
	}
	index := len(c.sessions)
	c.workspaces = append(c.workspaces, workspace)
	c.sessions = append(c.sessions, session)
	c.sandboxes = append(c.sandboxes, sandbox)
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
	notices    []discord.Message
	lastSent   discord.ID
	uploaded   []string
	fileData   map[discord.ID]string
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
func (d *testDiscord) Send(_ context.Context, ch discord.Channel, reply, notify discord.ID, body, nonce string, files ...discord.UploadFile) (discord.Message, error) {
	if notify != 0 {
		body = "<@" + notify.String() + "> " + strings.TrimSpace(body)
	}
	d.lastSent = max(reply+1, d.lastSent+1, 200)
	m := discord.Message{
		ID: d.lastSent, GuildID: ch.GuildID, ChannelID: ch.ID,
		AuthorID: d.bot, Bot: true, ReplyTo: reply, Content: body, Nonce: nonce,
		Attachments: len(files),
	}
	for i, file := range files {
		data, err := io.ReadAll(file.Reader)
		if err != nil {
			return discord.Message{}, err
		}
		d.uploaded = append(d.uploaded, string(data))
		m.Files = append(m.Files, discord.Attachment{ID: 500 + discord.ID(i), Filename: file.Filename, Size: file.Size})
	}
	if strings.HasPrefix(nonce, "notice-") {
		d.notices = append(d.notices, m)
	} else {
		d.sent = append(d.sent, m)
	}
	d.messages[ch.ID] = append([]discord.Message{m}, d.messages[ch.ID]...)
	return m, nil
}

func (d *testDiscord) DownloadAttachment(_ context.Context, file discord.Attachment, out io.Writer) error {
	body, ok := d.fileData[file.ID]
	if !ok {
		return fmt.Errorf("mock attachment %s absent", file.ID)
	}
	n, err := io.WriteString(out, body)
	if err == nil && int64(n) != file.Size {
		return io.ErrUnexpectedEOF
	}
	return err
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
	sandbox, err := codex.ParseSandboxMode(string(cfg.SandboxMode))
	if err != nil {
		t.Fatal(err)
	}
	return &service{
		home: home, cfg: cfg, api: api, runner: runner, state: state, workspace: home, sandbox: sandbox,
		classifier: classifierFunc(func(context.Context, string, string) (string, error) {
			return `{"kind":"task","title":"测试任务"}`, nil
		}),
		log: bridgeLogger(io.Discard, credentials{}), last: time.Now(), changed: make(chan struct{}),
		history: make(map[discord.ID]historyStatus), syncRequested: make(chan struct{}, 1),
	}
}

func runTestWork(t *testing.T, s *service) {
	t.Helper()
	runTestIntakes(t, s)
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
	runTestIntakes(t, s)
	s.mu.Lock()
	s.prepareWorkLocked()
	task, ok := s.nextTaskLocked()
	s.mu.Unlock()
	if ok {
		t.Fatalf("unexpected task: %+v", task)
	}
}
