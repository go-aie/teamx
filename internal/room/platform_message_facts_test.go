//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// A bounded native API fixture. The production search runner builds Content,
// source identities and the saved text; the test never assembles a UI DTO.
type messageFactsLarkHost struct {
	state lark.State
	now   time.Time
}

func (h *messageFactsLarkHost) Read(context.Context) (notification.State, notification.Scope, error) {
	data, err := json.Marshal(lark.QueryScope{Binding: h.state.Binding, PlatformVersion: 1, Profile: platform.CLIProfile{Version: 1, Executable: "/fixture/lark-cli", Profile: "fixture", Brand: "feishu", CLIVersion: lark.CLIVersion}})
	return h.state.Clone(), notification.Scope{Data: data, Revision: "facts"}, err
}
func (h *messageFactsLarkHost) Commit(s notification.State) error {
	// Exercise the actual codec at every committed boundary, rather than retaining
	// a partly assembled message in the runner's private memory.
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	decoded, err := (&lark.SearchSource{}).Decode(data, h.state.RoomIdentity)
	if err != nil {
		return err
	}
	h.state = decoded.(lark.State)
	return nil
}
func (h *messageFactsLarkHost) Now() time.Time                     { return h.now }
func (*messageFactsLarkHost) Jitter(d time.Duration) time.Duration { return d }
func (*messageFactsLarkHost) Limits() notification.Limits          { return notification.DefaultLimits() }
func (*messageFactsLarkHost) ConsumeForce() bool                   { return false }

type messageFactsLarkReader struct{ message lark.Message }

func (f *messageFactsLarkReader) Messages(context.Context, platform.AccountIdentity, lark.MessagesRequest) (lark.MessagePage, error) {
	return lark.MessagePage{}, fmt.Errorf("unexpected legacy history query")
}
func (f *messageFactsLarkReader) Message(context.Context, platform.AccountIdentity, string) (lark.Message, error) {
	return f.message, nil
}
func (*messageFactsLarkReader) Chat(context.Context, platform.AccountIdentity, string) (lark.Chat, error) {
	return lark.Chat{ID: "oc_facts", Name: "发布核对群", Mode: "group", TenantKey: "tenant"}, nil
}
func (*messageFactsLarkReader) GroupMembership(context.Context, platform.AccountIdentity, string, string) (lark.MembershipPage, error) {
	return lark.MembershipPage{Joined: true}, nil
}
func (f *messageFactsLarkReader) BatchMessages(context.Context, platform.AccountIdentity, []string) (lark.MessageBatch, error) {
	return lark.MessageBatch{Items: []lark.Message{f.message}}, nil
}
func (f *messageFactsLarkReader) SearchMessages(_ context.Context, _ platform.AccountIdentity, q lark.MessageSearchRequest) (lark.MessageSearchPage, error) {
	m := f.message
	var hit lark.MessageSearchItem
	private := false
	hit.ID, hit.MetaData.MessageID, hit.MetaData.ChatID, hit.MetaData.FromID = m.ID, m.ID, m.ChatID, m.Sender.ID
	hit.MetaData.Created = time.Unix(1001, 0).UTC().Format(time.RFC3339Nano)
	hit.MetaData.IsP2PChat = &private
	return lark.MessageSearchPage{Items: []lark.MessageSearchItem{hit}}, nil
}
func messageFactsLarkItem(t *testing.T, id MemberIdentity, large bool) notification.Item {
	t.Helper()
	binding := lark.Binding{PlatformID: "facts-lark", Generation: "facts-generation", CredentialVersion: 1, Fingerprint: strings.Repeat("a", 64), Account: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "lark", Instance: lark.Origin("feishu"), Tenant: platform.ExternalID{Namespace: "lark:tenant_key", Value: "tenant"}}, ID: platform.ExternalID{Namespace: "lark:open_id:cli_fixture", Value: "ou_reader"}}}
	cfg := lark.Config{Enabled: true, PlatformID: binding.PlatformID, Groups: lark.GroupConfig{Enabled: true, Scope: "specified", ChatIDs: []string{"oc_facts"}, MessageMode: "all"}, IntervalSeconds: 60, Target: notification.Target{Mode: "inbox", AgentID: id.AgentID, MembershipID: id.MembershipID}}
	state, err := lark.ConfigureSearch(id.RoomIdentity, nil, binding, cfg, time.Unix(1000, 0))
	if err != nil {
		t.Fatal(err)
	}
	m := lark.Message{ID: "om_facts", ChatID: "oc_facts", Type: "post", Created: "1001000", Updated: "1001000", ParentID: "om_parent", RootID: "om_root", ThreadID: "omt_facts", Sender: lark.Sender{ID: "ou_sender", IDType: "open_id", Type: "user", Name: "张三", TenantKey: "tenant"}, Mentions: []lark.Mention{{Key: "@_user_1", ID: "ou_reader", IDType: "open_id", Name: "收件人"}}}
	text := "NEEDLE_FACTS 请核对发布，尚未完成；不要发送消息。🙂"
	if large {
		text += strings.Repeat("正文材料", 3000)
		for i := 0; i < 33; i++ {
			m.Mentions = append(m.Mentions, lark.Mention{ID: fmt.Sprintf("ou_extra%d", i), IDType: "open_id", Name: "同名用户"})
		}
	}
	body, _ := json.Marshal(map[string]any{"zh_cn": map[string]any{"title": "保存的发布消息", "content": [][]any{{map[string]string{"tag": "at", "user_id": "ou_reader", "user_name": "收件人"}, map[string]string{"tag": "text", "text": text}}, {map[string]string{"tag": "img", "image_key": "img_facts"}}}}})
	m.Body.Content = string(body)
	host := &messageFactsLarkHost{state: state, now: time.Unix(1010, 0)}
	source := &lark.SearchSource{Source: lark.Source{Reader: func(lark.QueryScope) (lark.MessageReader, error) { return &messageFactsLarkReader{message: m}, nil }}}
	for i := 0; i < 15; i++ {
		source.NewRunner(host).Step(t.Context())
		items := host.state.PendingItems()
		if len(items) == 1 {
			return items[0]
		}
	}
	t.Fatalf("native source did not produce notification: %+v", host.state)
	return notification.Item{}
}
func messageFactsGitLabItem(id MemberIdentity, large bool) notification.Item {
	body := "NEEDLE_FACTS **检查** 🙂\n![发布截图](/uploads/524bb5cf042cd0bb3ef9a7a117a744b7/facts.png){width=32 height=16}\n尚未完成；不要评论或合并。"
	if large {
		body += strings.Repeat("补充证据", 1000)
	}
	state := gitlab.EventsState{Binding: platform.ProjectBinding{URL: "https://gitlab.example.com", Project: "group/project"}, ProjectID: 312, UserID: 9, SubscriptionID: strings.Repeat("a", 32)}
	event := gitlab.Event{ID: 17, ProjectID: 312, Kind: "note", NoteID: 99, NoteableIID: 42, NoteableType: "MergeRequest", NoteBody: body, Title: "发布核对", URL: "https://gitlab.example.com/group/project/-/merge_requests/42#note_99", CreatedAt: time.Unix(1001, 0).UTC(), Author: gitlab.EventAuthor{ID: 7, Username: "alice"}}
	return gitlab.EventsMessage(state, gitlab.EventsInboxEntry{Event: event, DeliveryID: "facts-delivery", Route: notification.Route{Version: 1, Target: notification.Target{Mode: "inbox", AgentID: id.AgentID, MembershipID: id.MembershipID}}})
}

type messageFactsSample struct {
	Name       string                `json:"name"`
	Info       ServiceInfo           `json:"info"`
	Member     MemberIdentity        `json:"member"`
	Saved      notification.Item     `json:"saved"`
	Chat       ReadPage              `json:"chat"`
	Inbox      inboxPreviewPage      `json:"inbox"`
	Formal     inputBody             `json:"formal"`
	RoomFormal inputBody             `json:"room_formal"`
	Directory  inputstream.Directory `json:"directory"`
	Stream     string                `json:"stream_ref"`
}

func TestPlatformMessageSavedFactsAcrossHumanAndAgentViews(t *testing.T) {
	var samples []messageFactsSample
	for _, name := range []string{"gitlab-comment", "gitlab-truncated", "lark-rich", "lark-truncated", "lark-legacy"} {
		t.Run(name, func(t *testing.T) {
			room := historyRoom(1, "只读检查")
			id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: "A", MembershipID: "generation-A"}
			var item notification.Item
			if strings.HasPrefix(name, "gitlab") {
				item = messageFactsGitLabItem(id, strings.HasSuffix(name, "truncated"))
			} else {
				item = messageFactsLarkItem(t, id, name == "lark-truncated")
			}
			if name == "lark-legacy" {
				item.Content = nil
			}
			before, _ := json.Marshal(item)
			// Platform messages in the chat are historical saved transcripts. Use their
			// real immutable schema and receipt; live notification routing stays Inbox-only.
			room.Messages = append(room.Messages, RoomMessage{Seq: 2, ClientMessageID: "saved-notice", Author: Author{Kind: "integration", ID: item.Source.Provider}, Text: item.Text, Source: &item.Source, CreatedAt: item.CreatedAt})
			room.LatestSeq = 2
			room.Revision++
			room.IntegrationReceipts = map[string]IntegrationReceipt{"saved-notice": {Seq: 2, Source: item.Source}}
			h, s := newUnifiedReaderFixture(t, room, 10*time.Second)
			id = s.storage.id
			receipt, err := s.storage.Receive(item, time.Unix(1011, 0))
			if err != nil {
				t.Fatal(err)
			}
			if name == "lark-legacy" {
				unverified, e := s.storage.previewHistory("")
				if e != nil || len(unverified.Entries) != 1 || unverified.Entries[0].AutomaticAdmission == nil || unverified.Entries[0].AutomaticAdmission.Verified {
					t.Fatal("history unexpectedly bypassed admission", e)
				}
				// Missing native content cannot prove a joined group. Keep the
				// normal admission gate and supply separate, scoped reader evidence.
				s.service.resolveInboxAdmission = func(_ context.Context, source platform.SourceRef) (json.RawMessage, error) {
					return json.Marshal(lark.ConversationRelation{Account: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: source.Provider, Instance: source.Instance, Tenant: source.Reference.AccountTenant}, ID: source.Reference.RecipientID}, ChatID: source.Reference.ChatID.Value, Kind: "group"})
				}
				if err = s.service.reconcileMemberInputAdmission(h.ctx, s.storage); err != nil {
					t.Fatal(err)
				}
			}
			// The first execution predates receipt. A new turn freezes the newly
			// committed notification range through the normal Session boundary.
			agent, err := h.store.LoadAgent(id)
			if err != nil {
				t.Fatal(err)
			}
			agent.TurnNumber, agent.Turn.Number = 2, 2
			if err = h.store.SaveAgent(agent); err != nil {
				t.Fatal(err)
			}
			s, err = newInputSession(h.ctx, s.service, s.storage, "fixture-session", 2, false, func(ctx context.Context) error { return ctx.Err() })
			if err != nil {
				t.Fatal(err)
			}
			// Native read APIs reconstruct values from the committed stores.
			chat := roomCall[ReadPage](t, h, ReadMessages{RoomIdentity: h.id, Caller: humanCaller, Mode: ReadLatest, Latest: 10})
			prior, err := s.storage.repository.State(s.execution)
			if err != nil {
				t.Fatal(err)
			}
			preview, err := s.storage.previewHistory("")
			if err != nil {
				t.Fatal(err)
			}
			after, err := s.storage.repository.State(s.execution)
			if err != nil || !reflect.DeepEqual(prior, after) {
				t.Fatal("human preview changed formal consumption", err)
			}
			if len(preview.Entries) != 1 || len(chat.Messages) != 2 || preview.Entries[0].Seq != receipt.Seq || chat.Messages[1].Seq == preview.Entries[0].Seq {
				t.Fatal("independent positions lost", chat, preview)
			}
			v := preview.Entries[0].Item
			if chat.Messages[1].Text != item.Text || *chat.Messages[1].Source != item.Source {
				t.Fatal("chat changed saved body or native identity")
			}
			if v.Sender == nil || v.Sender.ID.Value == "" || v.Conversation == nil && v.Context == nil {
				t.Fatal("producer or history projection lost identity/context", v)
			}
			if strings.HasSuffix(name, "truncated") && !v.Truncated {
				t.Fatal("producer did not mark bounded content")
			}
			if v.Truncated && strings.Count(v.Text, notification.TruncatedBodyNotice) != 1 {
				t.Fatal("preview and formal-read body must contain one explicit notice", v.Text)
			}
			if name == "lark-truncated" && !v.MetadataTruncated {
				t.Fatal("producer did not mark bounded metadata")
			}
			s.service.referenceResolver = func(ctx context.Context, id MemberIdentity, source platform.SourceRef) (platform.TargetResolution, platform.AccessContext, error) {
				if source.Provider == "lark" {
					return lark.ResolveNotification(source, time.Now().UTC()), platform.AccessContext{}, nil
				}
				return referenceTestResolver(ctx, id, source)
			}
			// Use the current public directory + formal read contract, including its
			// output acknowledgement. No formatter is called in place of formal reading.
			directory, err := s.listInputStreams(t.Context(), []byte(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(directory)
			var list inputstream.Directory
			if err = json.Unmarshal(data, &list); err != nil {
				t.Fatal(err)
			}
			var stream string
			for _, entry := range list.Streams {
				if entry.Ref != roomStreamRef(id) {
					stream = entry.Ref
				}
			}

			if stream == "" {
				t.Fatalf("platform stream missing: %s", data)
			}
			formal := readInputStream(t, s, "facts-read", stream, 25, true)
			if len(formal.Entries) != 1 {
				t.Fatal(formal)
			}
			encoded, _ := json.Marshal(formal.Entries[0])
			var fact inputNotificationBody
			if err = json.Unmarshal(encoded, &fact); err != nil {
				t.Fatal(err)
			}
			if fact.Text != v.Text || fact.Author == nil || fact.Author.ID != v.Sender.ID.Value || fact.Author.Name != v.Sender.Name || fact.Author.Receiver != v.Sender.IsReceiver || fact.Truncated != v.Truncated || fact.MetadataTruncated != v.MetadataTruncated || fact.Reply != v.ReplyTo.Value || fact.Root != v.RootID.Value || fact.Thread != v.ThreadID.Value || !reflect.DeepEqual(fact.Attachments, v.Attachments) {
				t.Fatalf("formal read lost saved facts: %s vs %+v", encoded, v)
			}
			if len(fact.Mentions) != len(v.Mentions) {
				t.Fatal("mention count changed")
			}
			for i, at := range v.Mentions {
				if fact.Mentions[i] != inputPerson(at) {
					t.Fatal("mention identity or receiver changed", fact.Mentions[i], at)
				}
			}
			if name == "lark-truncated" {
				// The native image follows the bounded text. Metadata still says
				// not_read, but no image reference survives in the saved body.
				if strings.Contains(item.Text, "lark-image:") || len(formal.Images) != 0 || !fact.Truncated || len(fact.Attachments) == 0 || fact.Attachments[0].Status != "not_read" {
					t.Fatal("uncovered attachment became read material", formal)
				}
			} else if len(v.Attachments) > 0 && len(formal.Images) == 0 {
				t.Fatal("formal read omitted image coverage status")
			}
			if name == "lark-legacy" && (v.Structured || len(v.Mentions) > 0 || len(v.Attachments) > 0) {
				t.Fatal("history projection invented absent metadata")
			}
			roomFormal := readInputStream(t, s, "facts-room-read", roomStreamRef(id), 10, true)
			if len(roomFormal.Entries) != 2 {
				t.Fatal("formal Room read lost the saved chat", roomFormal)
			}
			roomBytes, err := json.Marshal(roomFormal.Entries[1])
			var roomFact inputRoomBody
			if err != nil || json.Unmarshal(roomBytes, &roomFact) != nil || roomFact.Text != item.Text || roomFact.Seq != chat.Messages[1].Seq || roomFact.Author != chat.Messages[1].Author || roomFact.Source == nil || roomFact.Source.Provider != item.Source.Provider {
				t.Fatalf("formal Room read lost saved facts: %s", roomBytes)
			}
			_, stored, err := h.store.readFollowupSourceContent(id, 0, fact.Source)
			if err != nil || stored == nil {
				t.Fatal("formal source cannot reopen saved content", err)
			}
			storedBytes, err := json.Marshal(stored.Item)
			if err != nil || !bytes.Equal(before, storedBytes) {
				t.Fatal("formal read rewrote the persisted notification", err)
			}
			afterBytes, _ := json.Marshal(item)
			if !bytes.Equal(before, afterBytes) {
				t.Fatal("display/read mutated original notification")
			}
			if persisted, err := s.storage.previewHistory(""); err != nil || persisted.Entries[0].Item.Text != v.Text {
				t.Fatal("formal read rewrote saved body", err)
			}
			samples = append(samples, messageFactsSample{Name: name, Info: s.service.info, Member: id, Saved: item, Chat: chat, Inbox: preview, Formal: formal, RoomFormal: roomFormal, Directory: list, Stream: stream})
		})
	}
	t.Run("frontend", func(t *testing.T) {
		if len(samples) != 5 {
			t.Fatal("backend samples failed; frontend acceptance requires all five")
		}
		node, err := exec.LookPath("node")
		if err != nil {
			t.Skip("Node required for production UI entry acceptance")
		}
		data, err := json.Marshal(samples)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), node, "../web/tests/platform_message_facts.mjs")
		cmd.Stdin = bytes.NewReader(data)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("saved facts across frontend/backend: %v\n%s", err, output)
		}
		t.Log(string(output))
	})
}
