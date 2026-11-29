package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yangwu91/codex-discord-bridge-skill/internal/discord"
)

const noteSchema = `{"type":"object","additionalProperties":false,"required":["add"],"properties":{"add":{"type":"array","items":{
	"type":"object","additionalProperties":false,"required":["category","text","sources","replaces"],"properties":{
	"category":{"type":"string","enum":["purpose","rule","goal","decision","pending","evidence"]},
	"text":{"type":"string"},"sources":{"type":"array","items":{"type":"string"}},"replaces":{"type":"array","items":{"type":"string"}}
}}}}}`

var noteSections = []struct{ key, title string }{
	{"purpose", "用途"}, {"rule", "已确认规则"}, {"goal", "目标"}, {"decision", "已定事项"},
	{"pending", "在途与待确认"}, {"evidence", "待审核材料"},
}

type noteSource struct {
	ID         discord.ID `json:"id,omitempty"`
	Checked    time.Time  `json:"checked"`
	Written    time.Time  `json:"written"`
	Authorized bool       `json:"authorized,omitempty"`
}

type noteEntry struct {
	Key      string       `json:"key"`
	Category string       `json:"category"`
	Text     string       `json:"text"`
	Sources  []noteSource `json:"sources"`
}

type noteDocument struct {
	Guild    discord.ID      `json:"guild_id"`
	Channel  discord.ID      `json:"channel_id"`
	Name     string          `json:"channel_name"`
	Updated  time.Time       `json:"updated_at"`
	Through  discord.ID      `json:"organized_through,omitempty"`
	Coverage string          `json:"coverage"`
	Entries  []noteEntry     `json:"entries"`
	Applied  map[string]bool `json:"applied_requests"`
}

type noteView struct {
	Guild    discord.ID `json:"guild_id"`
	Channel  discord.ID `json:"channel_id"`
	Updated  time.Time  `json:"updated_at"`
	Through  discord.ID `json:"organized_through,omitempty"`
	Version  string     `json:"version"`
	Markdown string     `json:"markdown"`
}

type noteJob struct {
	ID        string     `json:"id"`
	Mode      string     `json:"mode"`
	Channel   discord.ID `json:"channel_id"`
	Workspace string     `json:"workspace,omitempty"`
	Created   time.Time  `json:"created_at"`
	Requester discord.ID `json:"requester,omitempty"`
	Origin    discord.ID `json:"message_id,omitempty"`
	Quote     discord.ID `json:"quote_id,omitempty"`
	Subject   string     `json:"subject,omitempty"`
	After     discord.ID `json:"after_id,omitempty"`
	Before    discord.ID `json:"before_id,omitempty"`
	Limit     int        `json:"limit,omitempty"`
	Attempted bool       `json:"attempted,omitempty"`
	Applied   bool       `json:"applied,omitempty"`
	Done      bool       `json:"done,omitempty"`
	Error     string     `json:"error,omitempty"`
	Invalid   bool       `json:"invalid,omitempty"`
}

type noteJobStatus struct {
	ID      string     `json:"id"`
	Channel discord.ID `json:"channel_id"`
	Phase   string     `json:"phase"`
	Error   string     `json:"error,omitempty"`
}

func (job noteJob) status() noteJobStatus {
	phase := "queued"
	switch {
	case job.Error != "":
		phase = "needs_attention"
	case job.Done:
		phase = "complete"
	case job.Applied:
		phase = "confirming"
	}
	return noteJobStatus{ID: job.ID, Channel: job.Channel, Phase: phase, Error: job.Error}
}

func (s *service) noteStatusesLocked() []noteJobStatus {
	jobs := make([]noteJobStatus, 0)
	for _, id := range slices.Sorted(maps.Keys(s.state.Notes)) {
		if job := s.state.Notes[id]; !job.Done {
			jobs = append(jobs, job.status())
		}
	}
	return jobs
}

func noteIntent(m discord.Message, me discord.ID) (mode, subject string) {
	if !mentioned(m, me) {
		return "", ""
	}
	text := strings.TrimSpace(m.Content)
	text = strings.TrimSpace(strings.TrimPrefix(text, "请"))
	for _, tag := range []string{"<@" + me.String() + ">", "<@!" + me.String() + ">"} {
		if !strings.HasPrefix(text, tag) {
			continue
		}
		text = strings.TrimLeft(strings.TrimPrefix(text, tag), " ,，:：\t\r\n")
		text = strings.TrimSpace(strings.TrimPrefix(text, "请"))
		if rest, ok := strings.CutPrefix(text, "记住"); ok {
			rest = strings.TrimLeft(rest, " ,，:：\t\r\n")
			if strings.HasPrefix(rest, "了吗") || strings.HasPrefix(rest, "吗") || (rest == "" && m.ReplyTo == 0) {
				return "", ""
			}
			return "remember", rest
		}
		if rest, ok := strings.CutPrefix(text, "整理"); ok {
			rest = strings.TrimLeft(rest, " ,，:：\t\r\n")
			if rest == "" || strings.Contains(rest, "频道") ||
				strings.HasPrefix(rest, "历史") || strings.HasPrefix(rest, "规则") ||
				strings.HasPrefix(rest, "目标") || strings.HasPrefix(rest, "最近") ||
				strings.HasPrefix(rest, "从") || strings.HasPrefix(rest, "上次") || strings.Contains(rest, "以来") {
				return "organize", rest
			}
		}
		break
	}
	return "", ""
}

func notesPath(home string, guild, channel discord.ID) string {
	return filepath.Join(home, "state", "channels", guild.String(), channel.String(), "CONTEXT.md")
}

const noteHeader = "<!-- codex-discord-context "

func loadNote(home string, guild, channel discord.ID) (noteDocument, bool, error) {
	doc := noteDocument{Guild: guild, Channel: channel, Applied: make(map[string]bool)}
	raw, err := os.ReadFile(notesPath(home, guild, channel))
	if errors.Is(err, os.ErrNotExist) {
		return doc, false, nil
	}
	if err != nil {
		return doc, false, errors.New("cannot read CONTEXT.md")
	}
	header, _, ok := bytes.Cut(raw, []byte("\n"))
	if !ok || !bytes.HasPrefix(header, []byte(noteHeader)) || !bytes.HasSuffix(header, []byte(" -->")) {
		return doc, false, errors.New("CONTEXT.md has invalid metadata")
	}
	if err = json.Unmarshal(header[len(noteHeader):len(header)-4], &doc); err != nil || doc.Guild != guild || doc.Channel != channel {
		return doc, false, errors.New("CONTEXT.md has invalid channel metadata")
	}
	initMap(&doc.Applied)
	return doc, true, nil
}

func renderNote(doc noteDocument, changes map[discord.ID]time.Time) string {
	var text strings.Builder
	fmt.Fprintf(&text, "# 频道笔记\n\n频道 %s（%s）\n\n更新 %s（UTC）\n\n覆盖 %s\n",
		oneLine(doc.Name), doc.Channel, doc.Updated.UTC().Format("2006-01-02 15:04:05"), doc.Coverage)
	for _, section := range noteSections {
		heading := false
		for _, entry := range doc.Entries {
			if entry.Category != section.key {
				continue
			}
			if !heading {
				fmt.Fprintf(&text, "\n## %s\n\n", section.title)
				heading = true
			}
			fmt.Fprintf(&text, "- %s", oneLine(entry.Text))
			for _, source := range entry.Sources {
				if source.ID == 0 {
					text.WriteString(" （本机用户明确记录）")
					continue
				}
				fmt.Fprintf(&text, " [原消息](https://discord.com/channels/%s/%s/%s)", doc.Guild, doc.Channel, source.ID)
				if changes[source.ID].After(source.Checked) {
					text.WriteString("（来源已变更，待复核）")
				}
			}
			text.WriteByte('\n')
		}
	}
	return text.String()
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func (s *service) saveNoteLocked(doc noteDocument) error {
	path := notesPath(s.home, doc.Guild, doc.Channel)
	if err := makePrivateDir(filepath.Dir(path)); err != nil {
		return errors.New("cannot secure the channel notes directory")
	}
	meta, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	s.mu.Lock()
	changes := maps.Clone(s.state.NoteChanges)
	s.mu.Unlock()
	raw := noteHeader + string(meta) + " -->\n" + renderNote(doc, changes)
	if err := writeFile(path, []byte(raw)); err != nil {
		return errors.New("cannot save CONTEXT.md; check access and available space")
	}
	return nil
}

func viewNote(doc noteDocument, changes map[discord.ID]time.Time) noteView {
	markdown := renderNote(doc, changes)
	sum := sha256.Sum256([]byte(markdown))
	return noteView{Guild: doc.Guild, Channel: doc.Channel, Updated: doc.Updated, Through: doc.Through,
		Version: hex.EncodeToString(sum[:8]), Markdown: markdown}
}

func ReadNotes(home string, id discord.ID) (Response, error) {
	cfg, err := LoadConfig(home)
	if err != nil {
		return Response{}, err
	}
	if id == 0 {
		id = cfg.ChannelID
	}
	var state runtimeState
	if err := readJSON(statePath(home, "runtime.json"), &state); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Response{}, errors.New("cannot read the saved note source status")
	}
	if !cfg.noteChannel(id) && !cfg.taskChannel(id) {
		parent := state.Threads[id]
		if state.Guild != cfg.GuildID || parent == 0 || !cfg.taskChannel(parent) {
			return Response{}, errChannelScope
		}
		id = parent
	}
	doc, exists, err := loadNote(home, cfg.GuildID, id)
	if err != nil {
		return Response{}, err
	}
	if !exists {
		return Response{Code: "no_notes"}, nil
	}
	view := viewNote(doc, state.NoteChanges)
	return Response{Note: &view}, nil
}

func (s *service) sourceChanged(evt discord.Event) {
	if evt.GuildID != s.cfg.GuildID || !s.cfg.noteChannel(evt.ChannelID) || evt.ChangedID == 0 {
		return
	}
	s.mu.Lock()
	next := s.state.clone()
	next.NoteChanges[evt.ChangedID] = time.Now()
	err := s.commitLocked(next)
	s.mu.Unlock()
	if err != nil {
		return
	}
	s.notesMu.Lock()
	defer s.notesMu.Unlock()
	doc, exists, err := loadNote(s.home, evt.GuildID, evt.ChannelID)
	if err != nil || !exists {
		return
	}
	for _, entry := range doc.Entries {
		for _, source := range entry.Sources {
			if source.ID == evt.ChangedID {
				if err := s.saveNoteLocked(doc); err != nil {
					s.log.Warn("Could not mark changed note source", "channel", evt.ChannelID, "error", err.Error())
				}
				return
			}
		}
	}
}

func (s *service) queueLocalNote(req Request) Response {
	if req.Channel == 0 {
		req.Channel = s.cfg.ChannelID
	}
	if !s.cfg.noteChannel(req.Channel) {
		return failure("forbidden", errChannelScope)
	}
	if req.Action == "remember" && req.MessageID == 0 && strings.TrimSpace(req.Text) == "" {
		return failure("invalid_request", errors.New("remember requires text or a source message"))
	}
	if req.Limit < 0 || req.Limit > 500 || (req.Before != 0 && req.Before <= req.After) {
		return failure("invalid_request", errors.New("invalid note history range or limit"))
	}
	var key [12]byte
	if _, err := rand.Read(key[:]); err != nil {
		return failure("local_error", err)
	}
	job := noteJob{
		ID: hex.EncodeToString(key[:]), Mode: req.Action, Channel: req.Channel, Created: time.Now(),
		Quote: req.MessageID, Subject: strings.TrimSpace(req.Text), After: req.After, Before: req.Before, Limit: req.Limit,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job.Workspace = s.workspace
	next := s.state.clone()
	next.Notes[job.ID] = job
	if err := s.commitLocked(next); err != nil {
		return failure("state_error", err)
	}
	status := job.status()
	return Response{Code: "note_queued", NoteJob: &status}
}

func (s *service) noteJobStatus(id string) Response {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.state.Notes[id]
	if !ok {
		return failure("no_job", errors.New("unknown note request"))
	}
	status := job.status()
	return Response{NoteJob: &status}
}

func (s *service) nextNoteLocked() (noteJob, bool) {
	if s.active != nil || s.stopping || !s.api.Connection().Ready || !s.bindBotLocked(s.api.Self()) {
		return noteJob{}, false
	}
	next := s.pendingNoteLocked()
	if next.ID == "" {
		return next, false
	}
	if next.Workspace == "" {
		next.Workspace = s.workspace
	}
	work := noteWork(next)
	work.Deadline = time.Now().Add(turnLimit)
	s.active, s.turnActive = work, true
	return next, true
}

func (s *service) pendingNoteLocked() noteJob {
	var next noteJob
	for _, job := range s.state.Notes {
		if job.Done || job.Error != "" || !s.cfg.noteChannel(job.Channel) ||
			(job.Requester != 0 && job.Requester != s.cfg.UserID) {
			continue
		}
		if next.ID == "" || job.Created.Before(next.Created) || (job.Created.Equal(next.Created) && job.ID < next.ID) {
			next = job
		}
	}
	return next
}

func (s *service) updateNoteJob(id string, update func(*noteJob)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	job := next.Notes[id]
	update(&job)
	next.Notes[id] = job
	return s.commitLocked(next)
}

func (s *service) runNote(parent context.Context, job noteJob) {
	defer s.finishWork()
	ctx, cancel := s.workContext(parent)
	defer cancel()
	s.log.Info("Processing channel notes", "job", job.ID, "action", job.Mode,
		"channel", job.Channel, "workspace", job.Workspace)
	err := s.performNote(ctx, job)
	if err != nil && parent.Err() == nil {
		_ = s.updateNoteJob(job.ID, func(job *noteJob) { job.Error = err.Error() })
		s.log.Warn("Channel notes need attention", "job", job.ID, "channel", job.Channel,
			"workspace", job.Workspace, "error", err.Error())
	} else if err == nil {
		s.log.Info("Channel notes saved", "job", job.ID, "channel", job.Channel, "workspace", job.Workspace)
	}
}

func (s *service) performNote(ctx context.Context, job noteJob) error {
	ch, err := s.resolveChannel(ctx, job.Channel)
	if err != nil {
		return err
	}
	doc, _, err := loadNote(s.home, ch.GuildID, ch.ID)
	if err != nil {
		return err
	}
	if !doc.Applied[job.ID] {
		if err := s.updateDocument(ctx, job, ch, &doc); err != nil {
			return err
		}
		doc.Name, doc.Updated, doc.Applied[job.ID] = ch.Name, time.Now(), true
		s.notesMu.Lock()
		err = s.saveNoteLocked(doc)
		s.notesMu.Unlock()
		if err != nil {
			return err
		}
	}
	if err := s.updateNoteJob(job.ID, func(job *noteJob) { job.Applied = true }); err != nil {
		return err
	}
	if job.Origin != 0 {
		const body = "频道笔记已保存。可在本机查看此次覆盖范围和原消息链接。"
		nonce := fmt.Sprintf("note-%s", job.Origin)
		// Discord nonces are limited to 25 characters.
		var sent discord.Message
		if job.Attempted {
			sent, err = s.findDelivery(ctx, ch, job.Origin, 0, body, nonce)
			if err != nil {
				return err
			}
		}
		if sent.ID == 0 {
			if err := s.updateNoteJob(job.ID, func(job *noteJob) { job.Attempted = true }); err != nil {
				return err
			}
			if _, err := s.api.Send(ctx, ch, job.Origin, 0, body, nonce); err != nil {
				return err
			}
		}
	}
	return s.updateNoteJob(job.ID, func(job *noteJob) { job.Done = true })
}
