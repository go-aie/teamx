package room

import (
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func TestMemberGroupSendGrant(t *testing.T) {
	group := tool.ActionGrant{Operation: "message.send", TargetKind: "object", ObjectType: "chat"}
	other := group
	other.ObjectType = "user"
	a := &tool.ActionAuthorization{Version: 1, Revision: 1, Grants: []tool.ActionGrant{group}}
	if !validMemberActions(a, true) || validMemberActions(a, false) {
		t.Fatal("group grant requires explicit opt-in")
	}
	for _, grants := range [][]tool.ActionGrant{{other}, {group, other}, nil} {
		a.Grants = grants
		if validMemberActions(a, true) {
			t.Fatal("unexpected member grant", grants)
		}
	}
}

func TestGroupDraftConfirmation(t *testing.T) {
	id := MemberIdentity{AgentID: "assistant", MembershipID: "active"}
	q := groupDraft{Entry: "account", ChatID: "oc_group", Body: "第一行\n正文\n第二行"}
	text := q.render(platform.TargetResolution{AccountLabel: "user", TargetLabel: "group"})
	request := RoomMessage{Author: humanCaller.Author, Seq: 1, CreatedAt: time.Now(), Text: "发给群"}
	draft := RoomMessage{Author: agentCallerIdentity(id).Author, AuthorMembershipID: id.MembershipID, Seq: 2, Text: text}
	confirm := RoomMessage{Author: humanCaller.Author, Seq: 3, CreatedAt: time.Now(), Text: "确认发送"}
	base := RoomSnapshot{IsDirect: true, LatestSeq: 3, Members: []MemberState{{AgentID: id.AgentID, MembershipID: id.MembershipID, ReadThrough: 3, Runner: RunnerConfig{MemberSends: true}}}}
	for _, change := range []string{"exact", "correction", "quoted", "attachment", "old member", "third party", "unread", "new input", "not direct"} {
		room := base
		room.Members = []MemberState{base.Members[0]}
		room.Messages = []RoomMessage{request, draft, confirm}
		switch change {
		case "correction":
			room.Messages[2].Text += "，但请改一下"
		case "quoted":
			room.Messages[2].ReplyTo = 2
		case "attachment":
			room.Messages[2].Attachments = []RoomAttachment{{}}
		case "old member":
			room.Messages[1].AuthorMembershipID = "former"
		case "third party":
			room.Messages[2].Source = &IntegrationSource{}
		case "unread":
			room.Members[0].ReadThrough = 2
		case "new input":
			room.LatestSeq++
		case "not direct":
			room.IsDirect = false
		}
		_, got, ok := approvedDraft(room, id)
		if ok != (change == "exact") || ok && got != q {
			t.Fatal(change, got, ok)
		}
	}
	// A notice can wake the member before the first human message.
	base.Messages = []RoomMessage{draft, confirm}
	base.Messages[0].Seq, base.Messages[1].Seq, base.LatestSeq = 1, 2, 2
	base.Members[0].ReadThrough = 2
	if _, _, ok := approvedDraft(base, id); ok {
		t.Fatal("manual draft without a human request")
	}
	notice := q
	notice.messageID, notice.sourceRef = "om_task", referenceDigest("src_", "selected")
	base.Messages[0].Text = notice.render(platform.TargetResolution{AccountLabel: "user", TargetLabel: "group"})
	if _, got, ok := approvedDraft(base, id); !ok || got != notice {
		t.Fatal("notification draft without preceding Room input", got)
	}
	g := memberReadGrant{id: "account", revision: 1, action: 1}
	key := draftID(id, 1, text, "policy", &g)
	if key == draftID(id, 1, text+"!", "policy", &g) || key == draftID(id, 1, text, "new policy", &g) || key == draftID(id, 3, text, "policy", &g) {
		t.Fatal("proposal survived a changed request, policy or body")
	}
	g.revision++
	if key == draftID(id, 1, text, "policy", &g) {
		t.Fatal("proposal survived reauthorization")
	}
}

func TestNotificationSendIdentity(t *testing.T) {
	a := platform.AccountIdentity{ID: platform.ExternalID{Value: "ou_actor"}}
	src := platform.SourceRef{SubscriptionID: "first", ItemKey: "revision1", Reference: platform.NotificationReference{ChatID: platform.ExternalID{Value: "oc_chat"}, Target: platform.ObjectReference{ID: platform.ExternalID{Value: "om_task"}}}}
	id := notificationSendID(a, src)
	src.SubscriptionID, src.ItemKey = "next", "revision2"
	if !safeMembershipID(id) || notificationSendID(a, src) != id {
		t.Fatal("same native message did not retain its action")
	}
	src.Reference.Target.ID.Value = "om_other"
	if notificationSendID(a, src) == id {
		t.Fatal("distinct message suppressed")
	}
}
