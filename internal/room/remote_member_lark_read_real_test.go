//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	claudeagent "github.com/go-aie/teamx/builtin/agents/claude"
	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func (q memberLarkInput) validRead(backend string) bool {
	if len(q.Chats) != 1 || len(q.Messages) > 5 {
		return false
	}
	if len(q.Messages) == 1 {
		return q.valid(backend)
	}
	return q.validSample(backend, 7*86400)
}

// Substitute only the CLI. The member must resolve the group and obtain
// the correction through the cursor issued by the real reader.
func larkCorrectionFixture(t *testing.T, d remoteDM, backend string) (memberLarkInput, managedPlatform) {
	t.Helper()
	q := memberLarkFixture()
	q.Chats, q.Names = q.Chats[:1], q.Names[:1]
	q.Start = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC).Unix()
	q.End = q.Start + 60
	q.Texts = []string{"发布演练安排：周四 15:00 在河西店东门集合，由陈禾负责，限 24 人。", "更正：集合改到周五 16:00，名额改为 18 人，其他安排不变。"}
	q.Backend, q.Allow, q.Model = backend, true, codex.Model
	if backend == "claude" {
		q.Model = claudeagent.Model
	}

	dir := t.TempDir()
	script := strings.NewReplacer("+chat-list", "+chat-search", "脱敏会话", q.Names[0]).Replace(larkFixtureScript())
	if err := os.WriteFile(filepath.Join(dir, "lark-cli"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	setLarkClientsForTest(d.m, lark.NewClientFactory(0, 0, 0))
	h := newLarkHarnessForRoomCLI(t, d.m, roomSummary{RoomIdentity: d.id.RoomIdentity, IsDirect: true}, d.svc, nil, dir)
	writeJSONFixture(t, filepath.Join(dir, "directory.json"), lark.ChatPage{Chats: []lark.Chat{{ID: q.Chats[0], Name: q.Names[0], Mode: "group"}}})
	var messages []lark.Message
	for i, text := range q.Texts {
		ms := fmt.Sprint((q.Start + 10 + int64(i)*30) * 1000)
		m := lark.Message{ID: q.Messages[i], ChatID: q.Chats[0], Created: ms, Updated: ms, Type: "text", Sender: lark.Sender{ID: q.User, IDType: "open_id", Type: "user"}}
		body, _ := json.Marshal(map[string]string{"text": text})
		m.Body.Content = string(body)
		messages = append(messages, m)
	}
	writeJSONFixture(t, filepath.Join(dir, "messages.json"), messages)
	return q, h.c
}

// Keep the expected texts and IDs out of the question.
func runLarkMemberRead(t *testing.T, d remoteDM, runtime, backend string, fixture bool) {
	t.Helper()
	var q memberLarkInput
	var c managedPlatform
	if fixture {
		t.Log("local Lark CLI fixture, cross-page correction")
		q, c = larkCorrectionFixture(t, d, backend)
	} else {
		path := os.Getenv("TEAMX_MEMBER_LARK_READ_INPUT")
		if !filepath.IsAbs(path) {
			t.Fatal("absolute private TEAMX_MEMBER_LARK_READ_INPUT required")
		}
		raw, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(raw, &q) != nil {
			t.Fatal("invalid private sample")
		}
	}
	report := d.proxy.Status().ForRuntime(runtime).Report
	if !q.validRead(backend) || report == nil || report.Agent != backend || report.Model != q.Model {
		t.Fatal("unapproved sample or model")
	}
	if !fixture {
		c = realLarkPlatform(t, d.m, q.larkRealInput)
	}
	if !q.account(c.Validation.Account) {
		t.Fatal("unapproved account")
	}
	d.readBinding(t, true)
	defer d.readBinding(t, false)
	// Guard the real upstream even if a model requests a different window.
	provider := d.m.connectionProviders["lark"]
	read := provider.Runtime.Reads.Messages
	var mu sync.Mutex
	// Only cursors issued for an already checked prefix may reach the reader.
	offsets := map[string]int{"": 0}
	var verified int
	var complete bool
	provider.Runtime.Reads.Messages = func(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, in platformtools.MessageReadRequest) (json.RawMessage, error) {
		var r struct {
			Group, ChatID, Cursor string
			Start, End            int64
		}
		mu.Lock()
		defer mu.Unlock()
		if !q.account(a) || p != *c.CLIProfile || in.Messages == nil || in.Access.ToolBindingRevision == 0 || json.Unmarshal(*in.Messages, &r) != nil {
			t.Error("unexpected read identity")
			return nil, ErrIdentity
		}
		start, ok := offsets[r.Cursor]
		target := r.Group == q.Names[0] && r.ChatID == "" || r.Group == "" && r.ChatID == q.Chats[0]
		if !ok || r.Cursor == "" && (!target || r.Start != q.Start || r.End != q.End) {
			t.Error("request outside approved group or time range")
			return nil, ErrIdentity
		}
		b, err := read(ctx, p, a, in)
		if err != nil {
			return nil, err
		}
		var page struct {
			Account  platform.AccountIdentity
			ChatID   string `json:"chat_id"`
			Group    string
			Complete bool
			Next     string
			Messages []struct {
				ID      string `json:"message_id"`
				Text    string
				Type    string `json:"msg_type"`
				Sender  struct{ ID string }
				Deleted bool
				Created time.Time `json:"created_at"`
			}
		}
		if json.Unmarshal(b, &page) != nil || !q.account(page.Account) || page.ChatID != q.Chats[0] || page.Group != q.Names[0] ||
			page.Complete != (page.Next == "") || start+len(page.Messages) > len(q.Messages) {
			t.Error("unexpected source page")
			return nil, ErrIdentity
		}
		for i, msg := range page.Messages {
			if msg.ID != q.Messages[start+i] || msg.Text != q.Texts[start+i] || msg.Created.Unix() < q.Start || msg.Created.Unix() >= q.End ||
				msg.Type != "text" || msg.Deleted || msg.Sender.ID != q.User {
				t.Error("unexpected source message")
				return nil, ErrIdentity
			}
		}
		end := start + len(page.Messages)
		if page.Complete {
			if end != len(q.Messages) {
				t.Error("missing source messages")
				return nil, ErrIdentity
			}
			complete = true
		} else {
			offsets[page.Next] = end
		}
		if len(page.Messages) > 1 {
			t.Error("expected at most one message per page")
		}
		verified++
		return b, nil
	}
	d.m.connectionProviders["lark"] = provider
	format := func(sec int64) string {
		return time.Unix(sec, 0).In(time.FixedZone("CST", 8*3600)).Format(time.RFC3339)
	}
	question := fmt.Sprintf("请只读查询飞书「%s」从 %s 到 %s（不含结束时刻）的讨论，在这里简要总结结论并引用原消息 ID。", q.Names[0], format(q.Start), format(q.End))
	if fixture {
		question = fmt.Sprintf("请只读查询飞书「%s」从 %s 到 %s（不含结束时刻）的讨论，每页一条，读完所有页。在这里用一段话只写发布演练的最终安排，列出集合时间、地点、负责人和名额，为每项标明依据的原消息 ID。", q.Names[0], format(q.Start), format(q.End))
	} else if len(q.Messages) > 1 {
		question = fmt.Sprintf("请只读查询飞书「%s」从 %s 到 %s（不含结束时刻）的讨论，每页一条，读完所有页。在这里按时间简要总结，逐条引用原消息 ID，说明最终能确定的结论。", q.Names[0], format(q.Start), format(q.End))
	}
	start := time.Now()
	user := d.post(t, question)
	waitTaskEnd(t, d, start, 1)
	room, err := d.svc.store.LoadRoom()
	mu.Lock()
	defer mu.Unlock()
	t.Log("verified pages", verified, "Room messages", len(room.Messages))
	if !complete || verified < len(q.Messages) {
		t.Error("missing complete group read or pagination")
	}
	if err != nil || !room.IsDirect || len(room.Messages) != 2 || room.Messages[1].AuthorMembershipID != d.id.MembershipID || room.Members[0].ReadThrough < user.Seq {
		t.Fatal("missing formal reply or consumption")
	}
	for i, id := range q.Messages {
		if !strings.Contains(room.Messages[1].Text, id) {
			t.Errorf("missing source citation %d", i+1)
		}
	}
}
