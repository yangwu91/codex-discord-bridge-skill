package bridge

import (
	"context"
	"encoding/json"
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
		var entry inboxMessage
		var job task
		if s.prepareWorkLocked() {
			job = s.nextIntakeLocked()
			if job.Origin.ID == 0 {
				entry = s.nextMentionLocked()
			}
		}
		s.mu.Unlock()
		if entry.ID != 0 {
			s.runMention(t.Context(), entry)
			continue
		}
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
		`{"action":"finish","message":"分组统计结果：A 组 12 条，B 组 8 条。","constraints":[]}`,
		`{"action":"finish","message":"另一频道完成","constraints":[]}`,
	}}
	s := openTestService(t, t.TempDir(), cfg, api, coder)
	s.classifier = classifierFunc(func(_ context.Context, prompt, _ string) (string, error) {
		var input struct {
			Text        string `json:"text"`
			Attachments int    `json:"attachment_count"`
		}
		if err := json.Unmarshal([]byte(prompt[strings.LastIndexByte(prompt, '\n')+1:]), &input); err != nil {
			return "", err
		}
		switch {
		case strings.Contains(input.Text, "核对私有报告"):
			return `{"kind":"task","title":"核对私有报告","deliverable":"报告差异及依据"}`, nil
		case strings.Contains(input.Text, "收到，请统计"):
			return `{"kind":"task","title":"统计数据","deliverable":"分组统计结果"}`, nil
		case strings.Contains(input.Text, "收到，结果已同步"):
			return `{"kind":"info","title":""}`, nil
		case input.Attachments == 1:
			return `{"kind":"info","title":""}`, nil
		case strings.Contains(input.Text, "谢谢你，我已经收悉"):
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
		{ID: 110, GuildID: 1, ChannelID: 10, AuthorID: 19, Content: "@everyone 收到，请统计数据并给出分组统计结果", MentionEveryone: true},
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
	if queued.ReplyTo != 110 || !strings.Contains(queued.Content, "「统计数据」已排队，尚未开始") ||
		!strings.Contains(queued.Content, "「核对私有报告」") || !strings.Contains(queued.Content, "分组统计结果") ||
		!strings.Contains(queued.Content, fmt.Sprintf("<t:%d:T>", deadline)) {
		t.Fatalf("queue reply lacks the real blocker or deadline: %+v", queued)
	}
	if info.ReplyTo != 111 || info.Content != "收到" || !s.state.Tasks[111].Complete {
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
	if _, exists := s.state.Tasks[113]; exists {
		t.Fatal("a semantic acknowledgement started a task")
	}
	if _, exists := s.state.Tasks[114]; exists {
		t.Fatal("literal text was accepted as an actual everyone mention")
	}
	s.runTask(ctx, first)
	runTestWork(t, s)
	runTestWork(t, s)
	if len(api.notices) != 7 || api.notices[4].ReplyTo != 100 || api.notices[5].ReplyTo != 110 ||
		!strings.Contains(api.notices[5].Content, "已开始处理「统计数据」") ||
		!strings.Contains(api.notices[5].Content, "分组统计结果") || len(coder.sessions) != 3 || s.status().ActiveWork != nil {
		t.Fatalf("task work or start notices did not follow the queue: %+v", api.notices)
	}
	if len(api.sent) != 3 || api.sent[1].ReplyTo != 110 || !strings.Contains(api.sent[1].Content, "A 组 12 条，B 组 8 条") {
		t.Fatalf("the actual result was not posted in the original discussion: %+v", api.sent)
	}
}

func TestWaitingTaskRequiresASubstantiveReply(t *testing.T) {
	ctx := t.Context()
	cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11}
	api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
	coder := &scriptedCodex{steps: []string{
		`{"action":"ask_user","message":"目前交付是周五，有更新请回复","constraints":[]}`,
		`{"action":"finish","message":"已按新的交付日期核对","constraints":[]}`,
	}}
	s := openTestService(t, t.TempDir(), cfg, api, coder)
	s.incoming(ctx, discord.Message{ID: 100, GuildID: 1, ChannelID: 10, AuthorID: 11,
		Content: "<@13> 核对交付安排", Mentions: []discord.ID{13}})
	runTestWork(t, s)
	waiting := s.state.Tasks[100].Waiting
	if waiting == 0 {
		t.Fatal("task never requested a reply")
	}
	s.classifier = classifierFunc(func(_ context.Context, prompt, _ string) (string, error) {
		var data struct {
			Text      string          `json:"text"`
			RepliedTo discord.ID      `json:"replied_to"`
			Prior     []mentionSource `json:"prior_messages"`
		}
		if err := json.Unmarshal([]byte(prompt[strings.LastIndexByte(prompt, '\n')+1:]), &data); err != nil {
			return "", err
		}
		for _, prior := range data.Prior {
			if prior.ID == waiting && prior.ID == data.RepliedTo && strings.Contains(prior.Text, "目前交付是周五") {
				if strings.Contains(data.Text, "正在核对") {
					return `{"kind":"progress","title":"","deliverable":""}`, nil
				}
				if strings.Contains(data.Text, "周五") {
					return `{"kind":"ack","title":""}`, nil
				}
				return `{"kind":"info","title":""}`, nil
			}
		}
		return "", fmt.Errorf("the task's question was missing from classification context")
	})

	for i, message := range []string{
		"收到，交付改到周五",
		"收到，我正在核对，稍后回报结果",
		"我正在核对，完成后会贴新日期",
	} {
		s.incoming(ctx, discord.Message{ID: waiting + 10 + discord.ID(i), GuildID: 1, ChannelID: 10, AuthorID: 11,
			ReplyTo: waiting, Content: message})
		noTestWork(t, s)
		if s.state.Tasks[100].Waiting != waiting || len(coder.sessions) != 1 || len(api.notices) != 1 {
			t.Fatalf("a confirmation or progress update consumed the task's reply: %s", message)
		}
	}
	s.incoming(ctx, discord.Message{ID: waiting + 13, GuildID: 1, ChannelID: 10, AuthorID: 11,
		ReplyTo: waiting, Content: "收到，交付改到周六"})
	runTestWork(t, s)
	if !s.state.Tasks[100].Complete || len(coder.sessions) != 2 || coder.sessions[1] != testSession {
		t.Fatal("the updated deadline did not resume the original task")
	}
}
func TestReceiptComparesRepeatedInformationWithTheRepliedMessage(t *testing.T) {
	for _, example := range []struct {
		name, original string
		wantReceipts   int
	}{
		{"same deadline", "交付改到周五", 0},
		{"changed deadline", "交付安排在周三", 1},
	} {
		t.Run(example.name, func(t *testing.T) {
			cfg := Config{GuildID: 1, ChannelID: 10, UserID: 11}
			api := &testDiscord{bot: 13, ready: true, epoch: 1, messages: make(map[discord.ID][]discord.Message)}
			s := openTestService(t, t.TempDir(), cfg, api, &scriptedCodex{})
			for id := discord.ID(100); id > 90; id-- {
				api.messages[10] = append(api.messages[10], discord.Message{ID: id, GuildID: 1, ChannelID: 10, AuthorID: 23, Content: "无关对话"})
			}
			api.messages[10] = append(api.messages[10], discord.Message{
				ID: 50, GuildID: 1, ChannelID: 10, AuthorID: 12, Content: example.original,
			})
			s.classifier = classifierFunc(func(_ context.Context, prompt, _ string) (string, error) {
				var data struct {
					Text      string          `json:"text"`
					RepliedTo discord.ID      `json:"replied_to"`
					Prior     []mentionSource `json:"prior_messages"`
				}
				if err := json.Unmarshal([]byte(prompt[strings.LastIndexByte(prompt, '\n')+1:]), &data); err != nil {
					return "", err
				}
				if data.Text != "收到，交付改到周五" || data.RepliedTo != 50 {
					return "", fmt.Errorf("unexpected message supplied for classification: %+v", data)
				}
				for _, prior := range data.Prior {
					if prior.ID == 50 && prior.Text == "交付改到周五" {
						return `{"kind":"ack","title":""}`, nil
					}
					if prior.ID == 50 && prior.Text == "交付安排在周三" {
						return `{"kind":"info","title":""}`, nil
					}
				}
				return "", fmt.Errorf("the replied message was absent from the context")
			})
			s.incoming(t.Context(), discord.Message{ID: 120, GuildID: 1, ChannelID: 10, AuthorID: 15,
				ReplyTo: 50, Content: "<@13> 收到，交付改到周五", Mentions: []discord.ID{13}})
			noTestWork(t, s)
			if len(api.notices) != example.wantReceipts || (len(api.notices) > 0 && api.notices[0].Content != "收到") {
				t.Fatalf("unexpected response to a deadline acknowledgement: %+v", api.notices)
			}
		})
	}
}
