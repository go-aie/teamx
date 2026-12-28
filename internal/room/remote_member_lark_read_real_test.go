//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
)

// A private, independently observed single-message window. Only the group
// and time range go into the question. Neither answer nor ID is supplied.
func runLarkMemberRead(t *testing.T, d remoteDM, runtime, backend string) {
	t.Helper()
	var q memberLarkInput
	path := os.Getenv("TEAMX_MEMBER_LARK_READ_INPUT")
	if !filepath.IsAbs(path) {
		t.Fatal("absolute private TEAMX_MEMBER_LARK_READ_INPUT required")
	}
	raw, err := os.ReadFile(path)
	report := d.proxy.Status().ForRuntime(runtime).Report
	if err != nil || json.Unmarshal(raw, &q) != nil || !q.valid(backend) || len(q.Chats) != 1 || report == nil || report.Agent != backend || report.Model != q.Model {
		t.Fatal("unapproved sample or model")
	}
	c := realLarkPlatform(t, d.m, q.larkRealInput)
	if !q.account(c.Validation.Account) {
		t.Fatal("unapproved account")
	}
	d.readBinding(t, true)
	defer d.readBinding(t, false)
	// Guard the real upstream even if a model requests a different window.
	provider := d.m.connectionProviders["lark"]
	read := provider.Runtime.Reads.Messages
	var verified atomic.Int32
	provider.Runtime.Reads.Messages = func(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, in platformtools.MessageReadRequest) (json.RawMessage, error) {
		var r struct {
			Group, ChatID, Cursor string
			Start, End            int64
		}
		if !q.account(a) || p != *c.CLIProfile || in.Messages == nil || in.Access.ToolBindingRevision == 0 || json.Unmarshal(*in.Messages, &r) != nil || r.Cursor != "" || r.Start != q.Start || r.End != q.End || !(r.Group == q.Names[0] && r.ChatID == "" || r.Group == "" && r.ChatID == q.Chats[0]) {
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
			Messages []struct {
				ID      string `json:"message_id"`
				Text    string
				Created time.Time `json:"created_at"`
			}
		}
		if json.Unmarshal(b, &page) != nil || !q.account(page.Account) || page.ChatID != q.Chats[0] || page.Group != q.Names[0] || !page.Complete || len(page.Messages) != 1 || page.Messages[0].ID != q.Messages[0] || page.Messages[0].Text != q.Texts[0] || page.Messages[0].Created.Unix() < q.Start || page.Messages[0].Created.Unix() >= q.End {
			t.Error("unexpected source page")
			return nil, ErrIdentity
		}
		verified.Add(1)
		return b, nil
	}
	d.m.connectionProviders["lark"] = provider
	format := func(sec int64) string {
		return time.Unix(sec, 0).In(time.FixedZone("CST", 8*3600)).Format(time.RFC3339)
	}
	question := fmt.Sprintf("请只读查询飞书「%s」从 %s 到 %s（不含结束时刻）的讨论，在这里简要总结结论并引用原消息 ID。", q.Names[0], format(q.Start), format(q.End))
	start := time.Now()
	user := d.post(t, question)
	waitTaskEnd(t, d, start, 1)
	room, err := d.svc.store.LoadRoom()
	t.Log("verified pages", verified.Load(), "Room messages", len(room.Messages))
	if verified.Load() == 0 {
		t.Error("no verified group read")
	}
	if err != nil || !room.IsDirect || len(room.Messages) != 2 || room.Messages[1].AuthorMembershipID != d.id.MembershipID || room.Members[0].ReadThrough < user.Seq {
		t.Fatal("missing formal reply or consumption")
	}
	if !strings.Contains(room.Messages[1].Text, q.Messages[0]) {
		t.Error("missing source citation")
	}
}
