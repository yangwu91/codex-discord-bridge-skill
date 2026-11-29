package bridge

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

type classifierFunc func(context.Context, string, string) (string, error)

func (f classifierFunc) Classify(ctx context.Context, prompt, schema string) (string, error) {
	return f(ctx, prompt, schema)
}

func runTestIntakes(t *testing.T, s *service) {
	t.Helper()
	for {
		s.mu.Lock()
		var job task
		if s.prepareWorkLocked() {
			job = s.nextIntakeLocked()
		}
		s.mu.Unlock()
		if job.Origin.ID == 0 {
			return
		}
		s.runIntake(t.Context(), job)
	}
}

func TestMentionReceiptsDescribeTheActualBlockerAndIgnorePureAcknowledgements(t *testing.T) {
	ctx := t.Context()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11, TaskChannels: []discord.ID{20}}
	api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
	coder := &scriptedCodex{steps: []string{
		`{"action":"finish","message":"核对完成","constraints":[]}`,
		`{"action":"finish","message":"统计完成","constraints":[]}`,
		`{"action":"finish","message":"另一频道完成","constraints":[]}`,
	}}
	s := openTestService(t, t.TempDir(), cfg, api, coder)
	s.classifier = classifierFunc(func(_ context.Context, prompt, _ string) (string, error) {
		input := prompt[strings.LastIndexByte(prompt, '\n')+1:]
		switch {
		case strings.Contains(input, "核对私有报告"):
			return `{"kind":"task","title":"核对私有报告"}`, nil
		case strings.Contains(input, "收到，请统计"):
			return `{"kind":"task","title":"统计数据"}`, nil
		case strings.Contains(input, "收到，结果已同步"):
			return `{"kind":"info","title":""}`, nil
		case strings.Contains(input, `"attachment_count":1`):
			return `{"kind":"info","title":""}`, nil
		case strings.Contains(input, "谢谢你，我已经收悉"):
			return `{"kind":"ack","title":""}`, nil
		default:
			return `{"kind":"task","title":"整理公开报告"}`, nil
		}
	})
	s.incoming(ctx, discord.Message{ID: 100, GuildID: 1, ChannelID: 10, AuthorID: 11,
		Content: "<@13> 请核对私有报告", Mentions: []discord.ID{13}})
	runTestIntakes(t, s)
	if len(api.notices) != 0 {
		t.Fatal("an idle worker sent a queue notice")
	}
	s.mu.Lock()
	first, ok := s.nextTaskLocked()
	s.mu.Unlock()
	if !ok || first.Origin.ID != 100 || s.active == nil {
		t.Fatal("the first task was not selected and recorded as active")
	}
	status := s.status()
	if status.ActiveWork == nil || status.ActiveWork.Task != 100 || status.Tasks[0].Phase != "running" {
		t.Fatalf("running task was not reported: %+v", status)
	}
	deadline := s.active.Deadline.Unix()

	for _, message := range []discord.Message{
		{ID: 110, GuildID: 1, ChannelID: 10, AuthorID: 19, Content: "@everyone 收到，请统计数据", MentionEveryone: true},
		{ID: 111, GuildID: 1, ChannelID: 10, AuthorID: 20, Content: "<@13> 收到，结果已同步", Mentions: []discord.ID{13}},
		{ID: 112, GuildID: 1, ChannelID: 10, AuthorID: 20, Content: "<@13> 收到 ✅", Mentions: []discord.ID{13}},
		{ID: 113, GuildID: 1, ChannelID: 10, AuthorID: 20, Content: "<@13> 谢谢你，我已经收悉", Mentions: []discord.ID{13}},
		{ID: 114, GuildID: 1, ChannelID: 10, AuthorID: 20, Content: "@everyone 只是引用的文字"},
		{ID: 115, GuildID: 1, ChannelID: 10, AuthorID: 20, Content: "<@13> 收到", Attachments: 1, Mentions: []discord.ID{13}},
		{ID: 120, GuildID: 1, ChannelID: 20, AuthorID: 21, Content: "<@13> 请整理公开报告", Mentions: []discord.ID{13}},
	} {
		s.incoming(ctx, message)
	}
	runTestIntakes(t, s)
	if len(api.notices) != 4 {
		t.Fatalf("unexpected intake notices: %+v", api.notices)
	}
	queued, info, attachment, other := api.notices[0], api.notices[1], api.notices[2], api.notices[3]
	if queued.ReplyTo != 110 || !strings.Contains(queued.Content, "「统计数据」已排队") ||
		!strings.Contains(queued.Content, "「核对私有报告」") ||
		!strings.Contains(queued.Content, fmt.Sprintf("<t:%d:T>", deadline)) {
		t.Fatalf("queue reply lacks the real blocker or deadline: %+v", queued)
	}
	if info.ReplyTo != 111 || info.Content != "收到" || !s.state.Tasks[111].Complete || !s.state.Tasks[113].Complete {
		t.Fatalf("information or acknowledgement was treated as a work request: %+v", api.notices)
	}
	if attachment.ReplyTo != 115 || attachment.Content != "收到" || !s.state.Tasks[115].Complete {
		t.Fatal("the attachment accompanying an acknowledgement was ignored")
	}
	if other.ReplyTo != 120 || !strings.Contains(other.Content, "另一频道的任务") ||
		strings.Contains(other.Content, "私有") || strings.Contains(other.Content, "discord.com") {
		t.Fatalf("cross-channel receipt exposed the active task: %+v", other)
	}
	if _, exists := s.state.Tasks[112]; exists {
		t.Fatal("pure acknowledgement started a task")
	}
	if _, exists := s.state.Tasks[114]; exists {
		t.Fatal("literal text was accepted as an actual everyone mention")
	}
	s.runTask(ctx, first)
	runTestWork(t, s)
	runTestWork(t, s)
	if len(api.notices) != 7 || api.notices[4].ReplyTo != 100 || api.notices[5].ReplyTo != 110 ||
		api.notices[5].Content != "收到，「统计数据」开始。" || len(coder.sessions) != 3 || s.status().ActiveWork != nil {
		t.Fatalf("task work or start notices did not follow the queue: %+v", api.notices)
	}
}
