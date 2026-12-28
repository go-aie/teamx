package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func validMemberActions(a *tool.ActionAuthorization, sends bool) bool {
	return a == nil || sends && a.Valid() && len(a.Grants) == 1 && a.Grants[0] == (tool.ActionGrant{Operation: string(platform.OperationMessageSend), TargetKind: "object", ObjectType: "chat"})
}

func (m *roomManager) memberSendProvider(provider string) bool {
	app, ok := m.platformCatalog.ReferenceApplication(provider)
	return ok && app.MemberGroupTarget != nil && m.platformCatalog.MemberRead(provider) != nil
}

func (m *roomManager) memberGroupTarget(account platform.AccountIdentity, chatID string) (platform.TargetIdentity, error) {
	app, ok := m.platformCatalog.ReferenceApplication(account.Provider)
	if !ok || app.MemberGroupTarget == nil {
		return platform.TargetIdentity{}, ErrIdentity
	}
	return app.MemberGroupTarget(account, chatID)
}

func (m *roomManager) memberSendsAvailable() bool {
	if environmentValue(m.config.environment, "TEAMX_REMOTE_MEMBER_SENDS") != "1" || !m.memberReadsAvailable() {
		return false
	}
	for _, d := range m.toolDefinitions() {
		if m.memberSendProvider(d.Provider) {
			return true
		}
	}
	return false
}

// Only a confirmed Worker call constructs this scope. Neither HTTP Actions
// nor a read-only tools_run can manufacture one. Nested calls retain the
// original entry and binding revision through the last native check.
type memberSendKey struct{}
type memberSendScope struct {
	member MemberIdentity
	device string
	grant  *memberReadGrant
	check  func(context.Context) error
	source *platform.SourceRef
	target platform.TargetIdentity
}

func (m *roomManager) sendEntry(id, generation string, account platform.AccountIdentity) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	file, err := m.platforms.Load()
	if err == nil {
		for _, p := range file.Platforms {
			if p.ID == id && p.Generation == generation && p.Validation.Account == account {
				return p.ToolEntryID
			}
		}
	}
	return ""
}

func (t *remoteTurn) sendContext(ctx context.Context, entry string) (context.Context, toolsRequest, error) {
	s := t.input()
	scope := &memberSendScope{member: t.member, device: t.device, grant: &memberReadGrant{sends: true}, check: t.memberAuthorized}
	req := toolsRequest{ServiceInfo: s.service.info, Caller: agentCallerIdentity(t.member), Tool: entry, memberRead: scope.grant}
	if !t.memberSends || !s.service.isDirect || t.memberAuthorized(ctx) != nil || entry == "" {
		return ctx, req, ErrIdentity
	}
	ctx = context.WithValue(ctx, memberSendKey{}, scope)
	ctx, err := t.manager.withToolEntry(ctx, req)
	if err != nil || scope.grant.action == 0 {
		return ctx, req, ErrIdentity
	}
	return ctx, req, nil
}

type groupDraft struct {
	Entry                string `json:"entry"`
	ChatID               string `json:"chat_id"`
	Body                 string `json:"body"`
	sourceRef, messageID string
}

// Keep the draft in the ordinary durable Room publication. Its server-only
// client ID commits to the exact rendering, preceding input, account grant
// and policy. A lookalike from send(text) has a different ID.
func (q groupDraft) render(r platform.TargetResolution) string {
	var source string
	if q.sourceRef != "" {
		source = fmt.Sprintf("原消息 %s %s\n", q.messageID, q.sourceRef)
	}
	return fmt.Sprintf("请核对以下群消息。要以此账号发送一次，请单独输入「确认发送」。\n\n```text\n%s %s\n%s账号 %q (%s)\n群名 %q\n正文\n%s\n```", q.Entry, q.ChatID, source, r.AccountLabel, r.Account.ID.Value, r.TargetLabel, q.Body)
}
func parseGroupDraft(text string) (groupDraft, bool) {
	var q groupDraft
	_, block, ok := strings.Cut(text, "\n```text\n")
	first, rest, line := strings.Cut(block, "\n")
	q.Entry, q.ChatID, _ = strings.Cut(first, " ")
	if text, notice := strings.CutPrefix(rest, "原消息 "); notice {
		line, _, _ := strings.Cut(text, "\n")
		q.messageID, q.sourceRef, _ = strings.Cut(line, " ")
		if !validOpaqueRef(q.sourceRef, "src_") || !validText(q.messageID) {
			return groupDraft{}, false
		}
	}
	_, body, found := strings.Cut(rest, "\n正文\n")
	var okEnd bool
	q.Body, okEnd = strings.CutSuffix(body, "\n```")
	return q, ok && line && found && okEnd && q.valid()
}
func (q groupDraft) valid() bool {
	return q.Entry != "" && q.ChatID != "" && handlingText(q.Body) && !strings.Contains(q.Body, "```") && !strings.ContainsAny(q.Body, "\r\x00")
}
func draftID(id MemberIdentity, seq uint64, text, token string, g *memberReadGrant) string {
	return referenceDigest("", "group-send", id, seq, text, token, g.id, g.generation, g.revision, g.action, g.version, g.credential, g.account)
}
func (t *remoteTurn) proposeSend(ctx context.Context, args []byte) (string, string, error) {
	var q groupDraft
	s := t.input()
	var src *platform.SourceRef
	if t.state.jobTools() == link.NotificationSendTools {
		var proposal struct {
			Source string `json:"source_ref"`
			Body   string `json:"body"`
		}
		if inputstream.ValidateRequest(args) != nil || inputstream.StrictDecode(args, &proposal) != nil || !validOpaqueRef(proposal.Source, "src_") {
			return "", "", errors.New("No proposal posted. Supply source_ref from one selected notification and body only.")
		}
		src = s.groupSendSource(proposal.Source, true)
		if src == nil {
			return "", "", errGroupSourceChanged
		}
		b := s.private.binding
		q = groupDraft{Entry: t.manager.sendEntry(b.PlatformID, b.Generation, b.Account), ChatID: src.Reference.ChatID.Value, Body: proposal.Body, sourceRef: proposal.Source, messageID: src.Reference.Target.ID.Value}
		if !q.valid() {
			return "", "", errors.New("No proposal posted. Check the original account grant and supply plain text up to 4096 bytes without code fences.")
		}
	} else if inputstream.ValidateRequest(args) != nil || inputstream.StrictDecode(args, &q) != nil || !q.valid() {
		return "", "", errors.New("No proposal posted. Supply entry, chat_id and plain text up to 4096 bytes without code fences.")
	}
	ctx, req, err := t.sendContext(ctx, q.Entry)
	if err != nil {
		if src != nil {
			return "", "", errGroupSourceChanged
		}
		return "", "", errors.New("No proposal posted. Select the exact group_send entry from tools_list.")
	}
	g := req.memberRead
	target, err := t.manager.memberGroupTarget(g.account, q.ChatID)
	if err != nil {
		return "", "", errors.New("No proposal posted. Check the exact group chat_id.")
	}
	if src != nil {
		if !s.bindGroupSource(ctx, target, src) {
			return "", "", errGroupSourceChanged
		}
		id := notificationSendID(g.account, *src)
		actions, err := s.storage.store.queryActions(t.member, id, "", "")
		if err != nil {
			return "", "", err
		}
		if len(actions) != 0 {
			return "", "", fmt.Errorf("No proposal posted. This message already has an action. Use check_send with id %s. Do not resend.", id)
		}
	}
	room, err := s.storage.store.LoadRoom()
	if err != nil || src == nil && (len(room.Messages) == 0 || !validHumanEvidence(room.Messages[len(room.Messages)-1])) {
		return "", "", errors.New("No proposal posted. Wait for a new human request.")
	}
	view, err := t.manager.resolveActionTarget(ctx, apiRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, actionResolveRequest{TurnNumber: s.execution.Turn, Locator: platform.TargetLocator{Candidate: &target}})
	if errors.Is(err, errGroupSourceChanged) {
		return "", "", err
	}
	r := view.Resolution
	if err != nil || r.Target == nil || !sameNativeTarget(*r.Target, target) || r.Account != g.account || view.TargetRef != targetReference(t.member, target) || !validText(r.TargetLabel) || strings.Contains(r.TargetLabel+r.AccountLabel, "```") {
		return "", "", errors.New("No proposal posted. Cannot verify the original group and account. Do not switch targets.")
	}
	for _, cap := range view.Actions {
		if cap.Operation == platform.OperationMessageSend && cap.Executable && cap.DirectRoomInstructionOnly && cap.RequiresAuthorization {
			policy, err := s.storage.store.readAgentPolicy(t.member)
			if err != nil {
				return "", "", err
			}
			text := q.render(r)
			return text, draftID(t.member, room.LatestSeq, text, policy.PolicyToken, g), nil
		}
	}
	return "", "", errors.New("No proposal posted. Group sending is unavailable on this entry.")
}

func approvedDraft(room RoomSnapshot, id MemberIdentity) (RoomMessage, groupDraft, bool) {
	n := len(room.Messages)
	if !room.IsDirect || room.RoomIdentity != id.RoomIdentity || n < 2 {
		return RoomMessage{}, groupDraft{}, false
	}
	draft, human := room.Messages[n-2], room.Messages[n-1]
	if !validHumanEvidence(human) || human.Text != "确认发送" || human.ReplyTo != 0 || len(human.Attachments) != 0 || human.Seq != room.LatestSeq ||
		!draft.ordinary() || draft.Author != agentCallerIdentity(id).Author || draft.AuthorMembershipID != id.MembershipID || draft.Seq+1 != human.Seq {
		return RoomMessage{}, groupDraft{}, false
	}
	if !memberEligible(room.Members, id.AgentID, id.MembershipID, func(v MemberState) bool {
		return v.Runner.MemberSends && v.ReadThrough >= human.Seq
	}) {
		return RoomMessage{}, groupDraft{}, false
	}
	q, ok := parseGroupDraft(draft.Text)
	return draft, q, ok && (q.sourceRef != "" || n >= 3 && validHumanEvidence(room.Messages[n-3]))
}

func (t *remoteTurn) memberSend(ctx context.Context, name string, args []byte) link.Reply {
	bad := link.Reply{Failure: "Invalid arguments. Do not resubmit. Use check_send to inspect an existing send."}
	if inputstream.ValidateRequest(args) != nil {
		return bad
	}
	if name == membertools.CheckSend {
		var q struct {
			ID string `json:"id"`
		}
		if inputstream.StrictDecode(args, &q) != nil || q.ID != "" && !safeMembershipID(q.ID) {
			return bad
		}
		return t.checkSend(ctx, q.ID)
	}
	if inputstream.StrictDecode(args, &struct{}{}) != nil {
		return bad
	}
	s := t.input()
	store := s.storage.store
	room, err := store.LoadRoom()
	draft, q, ok := approvedDraft(room, t.member)
	if err != nil || !ok {
		return link.Reply{Failure: "No current confirmation. Only the next standalone human 确认发送 after a verified proposal authorizes it. Respect denials. For earlier results use check_send."}
	}
	changed := link.Reply{Failure: "Proposal, account, policy or access changed. No new send. Use check_send for previous results. Never replace a pending action."}
	ctx, req, err := t.sendContext(ctx, q.Entry)
	if err != nil {
		return changed
	}
	g := req.memberRead
	policy, err := store.readAgentPolicy(t.member)
	if err != nil || draft.ClientMessageID != draftID(t.member, draft.Seq-1, draft.Text, policy.PolicyToken, g) {
		return changed
	}
	target, err := t.manager.memberGroupTarget(g.account, q.ChatID)
	if err != nil {
		return changed
	}
	actionID := fmt.Sprintf("group-send-%d", draft.Seq)
	reason := "用户确认单群发送草稿 " + draft.ClientMessageID
	if q.sourceRef != "" {
		src := s.groupSendSource(q.sourceRef, false)
		if src == nil || src.Reference.Target.ID.Value != q.messageID || !s.bindGroupSource(ctx, target, src) {
			return link.Reply{Failure: errGroupSourceChanged.Error()}
		}
		actionID = notificationSendID(g.account, *src)
		reason += " 原消息 " + q.messageID + " " + q.sourceRef
	}
	ref := targetReference(t.member, target)
	store.mu.Lock()
	saved, err := store.loadActionTargetLocked(t.member, ref)
	store.mu.Unlock()
	if err != nil || saved.Access.Account != g.account || saved.Access.PlatformID != g.id || saved.Access.Generation != g.generation || saved.Access.ActionAuthorizationVersion != g.action || q.render(saved.Resolution) != draft.Text {
		return changed
	}
	scope := ctx.Value(memberSendKey{}).(*memberSendScope)
	scope.check = func(ctx context.Context) error {
		if err := t.memberAuthorized(ctx); err != nil {
			return err
		}
		latest, err := store.readAgentPolicy(t.member)
		if err != nil || latest.PolicyToken != policy.PolicyToken {
			return ErrConflict
		}
		current, err := store.LoadRoom()
		if err != nil || current.LatestSeq != room.LatestSeq || current.ClearedThrough >= draft.Seq {
			return ErrConflict
		}
		return nil
	}
	action := referenceActionRequest{
		followupCommand: followupCommand{TurnNumber: s.execution.Turn},
		ID:              actionID, TargetRef: ref,
		Operation: platform.OperationMessageSend, Input: ActionInput{Body: q.Body},
		PolicyToken: policy.PolicyToken,
		Authority:   referenceActionAuthority{RoomSeq: room.LatestSeq, Reason: reason},
	}
	receipt, err := t.manager.executeReferenceAction(ctx, apiRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, action)
	if errors.Is(err, errGroupSourceChanged) {
		return link.Reply{Failure: err.Error()}
	}
	if err != nil {
		return link.Reply{Failure: "Send not confirmed for " + action.ID + ". Stop. Use check_send to inspect the latest saved action. Never resubmit."}
	}
	if receipt.Status == "policy_changed" {
		return changed
	}
	data, _ := json.Marshal(receipt)
	return link.Reply{Output: string(data), Delivery: t.manager.readDelivery(req, false)}
}

// Reopen the original pinned account. A missing receipt or an incomplete
// observation never permits a second dispatch or changes the Actions ledger.
func (t *remoteTurn) checkSend(ctx context.Context, id string) link.Reply {
	denied := link.Reply{Failure: "Cannot verify this send. Check the original entry and permissions. Do not resend."}
	store := t.input().storage.store
	actions, err := store.queryActions(t.member, id, "", "")
	if err != nil || len(actions) == 0 {
		return link.Reply{Failure: "No readable send receipt. Do not infer non-delivery or resend."}
	}
	a := actions[0]
	for _, v := range actions[1:] {
		if v.Request.Authority.RoomSeq > a.Request.Authority.RoomSeq {
			a = v
		}
	}
	if a.Request.Operation != platform.OperationMessageSend || a.Target.Object.Type != "chat" || a.Request.Input.raw != "" || !strings.HasPrefix(a.Request.ID, "group-send-") {
		return denied
	}
	m := t.manager
	entry := m.sendEntry(a.Access.PlatformID, a.Access.Generation, a.Access.Account)
	ctx, req, err := t.sendContext(ctx, entry)
	if err != nil {
		return denied
	}
	session, err := m.prepareReferenceAction(ctx, t.member, a.Access, a.Access.Account.Provider, false)
	if err != nil {
		return denied
	}
	defer session.Close()
	if session.GroupSendMatches == nil || session.Check(ctx) != nil {
		return denied
	}
	ids, err := session.GroupSendMatches(ctx, a.Target, a.Request.Input.Body, a.UpdatedAt)
	if session.Check(ctx) != nil {
		return denied
	}
	out := struct {
		ID        string   `json:"id"`
		Status    string   `json:"saved_status"`
		Attempts  int      `json:"attempts"`
		MessageID string   `json:"receipt_message_id,omitempty"`
		Group     string   `json:"chat_id"`
		Sender    string   `json:"sender_id"`
		Body      string   `json:"body"`
		Matches   []string `json:"matching_message_ids"`
		Verified  bool     `json:"verified_once"`
		Notice    string   `json:"notice,omitempty"`
	}{ID: a.Request.ID, Status: a.Status, Attempts: a.Attempts, Group: a.Target.Object.ID.Value, Sender: a.Access.Account.ID.Value, Body: a.Request.Input.Body, Matches: ids}
	if a.Result != nil {
		out.MessageID = a.Result.ResultID.Value
	}
	out.Verified = err == nil && len(ids) == 1 && ids[0] == out.MessageID
	if err != nil {
		out.Notice = "History incomplete. Do not resend."
	} else if !out.Verified || a.Status == "unknown" {
		out.Notice = "Only observed matches are shown. Keep uncertain sends paused. Never resend."
	}
	data, _ := json.Marshal(out)
	return link.Reply{Output: string(data), Delivery: m.readDelivery(req, false)}
}
