package lark

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/platform"
)

const SendDisabledReason = "lark_send_acceptance_pending: 向其他用户主动私信的完整 Agent 链路尚未完成验收，暂未开放。"

var ErrSendNotSent = errors.New("lark send request was not dispatched")

type SendInput struct {
	Body string `json:"body"`
}

// The verified target determines receive_id_type. The writer never accepts
// agent-supplied CLI arguments or an alternate destination on failure.
type SendWriter func(context.Context, platform.TargetIdentity, string, string) (string, error)

func sendInput(raw json.RawMessage) (SendInput, error) {
	var input SendInput
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if !utf8.Valid(raw) || d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !utf8.ValidString(input.Body) || strings.TrimSpace(input.Body) == "" || len(input.Body) > 4096 || strings.ContainsRune(input.Body, 0) {
		return input, failure("invalid_send_input")
	}
	return input, nil
}
func SendActions(reader SendReader, write SendWriter, disabled string) map[platform.Operation]platform.ActionCapability {
	spec := platform.ActionSpec{Operation: platform.OperationMessageSend, TargetKind: "object", ObjectTypes: []string{"user", "chat"}, RequiresAuthorization: true, DirectRoomInstructionOnly: true, DisabledReason: disabled, InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["body"],"properties":{"body":{"type":"string","minLength":1,"maxLength":4096,"description":"非空 UTF-8 纯文本，最多 4096 字节；一次发送一个准确用户或单群"}}}`), Retry: platform.RetryPolicy{MaxAttempts: 1, RetryUnknown: false}}
	inspect := func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionInspection, error) {
		if disabled != "" {
			return platform.TargetActionInspection{}, failure("send_acceptance_pending")
		}
		if q.Operation != platform.OperationMessageSend {
			return platform.TargetActionInspection{}, failure("operation_mismatch")
		}
		if _, err := sendInput(q.Input); err != nil {
			return platform.TargetActionInspection{}, err
		}
		_, name, err := verifySendTarget(ctx, q.Target, a, reader)
		if err != nil {
			return platform.TargetActionInspection{}, err
		}
		if q.Target.Object.Type == "user" && len(q.Target.Containers) != 1 {
			return platform.TargetActionInspection{}, failure("peer_unverified")
		}
		return platform.TargetActionInspection{Target: q.Target, Account: a.Account, ContainerLabel: name}, nil
	}
	return map[platform.Operation]platform.ActionCapability{platform.OperationMessageSend: {Spec: spec, Inspect: inspect, Execute: func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionResult, error) {
		r := platform.TargetActionResult{Target: q.Target, Account: a.Account, Status: "not_applied", RetryClass: "never"}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if _, err := inspect(ctx, q, a); err != nil {
			r.ReasonCode = ErrorCode(err)
			return r, nil
		}
		if write == nil || len(q.IdempotencyKey) != 32 || strings.Trim(q.IdempotencyKey, "0123456789abcdef") != "" {
			r.ReasonCode = "invalid_send_dispatch"
			return r, nil
		}
		input, _ := sendInput(q.Input)
		id, err := write(ctx, q.Target, input.Body, q.IdempotencyKey)
		if errors.Is(err, ErrSendNotSent) {
			r.ReasonCode = "send_not_sent"
			return r, nil
		}
		r.Status = "unknown"
		if nativeID(id, "om_") {
			r.ResultID = platform.ExternalID{Namespace: nativeNamespace(a.Account, "message_id"), Value: id}
		}
		if err != nil || !r.ResultID.Valid() {
			r.ReasonCode = "send_result_unknown"
			return r, nil
		}
		message, e := reader.Message(ctx, a.Account, id)
		chatID := q.Target.Object.ID.Value
		if q.Target.Object.Type == "user" {
			chatID = q.Target.Containers[0].ID.Value
		}
		if e != nil || message.ID != id || !matchesSentText(message, a.Account, chatID, input.Body) {
			r.ReasonCode = "send_verification_failed"
			return r, nil
		}
		r.Status = "succeeded"
		return r, nil
	}}}
}

// AcceptedActionCapabilities provides accepted text adapters: ordinary replies,
// single-group sends and exact self delivery, all with real Agent acceptance.
// Other user sends remain absent from the public schema and are rejected before
// any adapter read/write.
// The application catalog composes WithImageActions for self/group content.
func AcceptedActionCapabilities(reader SendReader, reply ReplyWriter, send SendWriter) platform.ReferenceCapabilities {
	caps := ActionCapabilities(reader, reply, send, "", "")
	cap := caps.Actions[platform.OperationMessageSend]
	cap.Spec.ObjectTypes = []string{"chat"}
	inspect, execute := cap.Inspect, cap.Execute
	cap.Inspect = func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionInspection, error) {
		if q.Target.Object.Type != "chat" {
			return platform.TargetActionInspection{}, failure("user_send_acceptance_pending")
		}
		return inspect(ctx, q, a)
	}
	cap.Execute = func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionResult, error) {
		if q.Target.Object.Type != "chat" {
			return platform.TargetActionResult{Target: q.Target, Account: a.Account, Status: "not_applied", ReasonCode: "user_send_acceptance_pending", RetryClass: "never"}, nil
		}
		return execute(ctx, q, a)
	}
	caps.Actions[platform.OperationMessageSend] = cap
	caps.Actions[platform.OperationMessageSendSelf] = SelfSendAction(reader, send)
	return caps
}

func ActionCapabilities(reader SendReader, reply ReplyWriter, send SendWriter, replyDisabled, sendDisabled string) platform.ReferenceCapabilities {
	caps := ReplyCapabilities(reader, reply, replyDisabled)
	resolve := caps.Resolve
	caps.Resolve = func(ctx context.Context, l platform.TargetLocator, a platform.AccessContext) (platform.TargetResolution, error) {
		if l.Self || l.Query != nil || l.Candidate != nil && (l.Candidate.Object.Type == "user" || l.Candidate.Object.Type == "chat") {
			return ResolveSendTarget(ctx, l, a, reader)
		}
		return resolve(ctx, l, a)
	}
	for op, cap := range SendActions(reader, send, sendDisabled) {
		caps.Actions[op] = cap
	}
	return caps
}

func (p *Pinned) SendText(ctx context.Context, target platform.TargetIdentity, body, key string, guard func(context.Context) error) (string, error) {
	if p == nil || p.client == nil || guard == nil {
		return "", ErrSendNotSent
	}

	input, _ := json.Marshal(SendInput{Body: body})
	if _, err := sendInput(input); err != nil || !utf8.ValidString(body) || !validSendIdentity(target, p.Account) || len(key) != 32 || strings.Trim(key, "0123456789abcdef") != "" || target.Object.Type == "user" && len(target.Containers) != 1 {
		return "", ErrSendNotSent
	}
	if target.Object.Type == "user" && target.Object.ID == p.Account.ID {
		ctx = context.WithValue(ctx, accountContextKey{}, p.Account.Instance+"|"+p.Account.ID.Namespace+"|"+p.Account.ID.Value)
		release, err := p.client.selfSend.acquire(ctx)
		if err != nil {
			return "", ErrSendNotSent
		}
		defer release()
	}
	permission, err := p.SendPermission(ctx)
	if err != nil || target.Object.Type == "chat" && !permission.GroupSendEnabled || target.Object.Type == "user" && !permission.SelfSendEnabled {
		return "", ErrSendNotSent
	}
	c := p.client
	unlock, err := c.lock(ctx)
	if err != nil {
		return "", ErrSendNotSent
	}
	defer unlock()
	validation, err := c.verify(ctx)
	if err != nil || validation.Account != p.Account {
		return "", ErrSendNotSent
	}
	ctx = context.WithValue(ctx, accountContextKey{}, p.Account.Instance+"|"+p.Account.ID.Namespace+"|"+p.Account.ID.Value)
	release, err := c.requests.acquire(ctx)
	if err != nil {
		return "", ErrSendNotSent
	}
	defer release()
	kind := "chat_id"
	if target.Object.Type == "user" {
		kind = "open_id"
	}
	params, _ := json.Marshal(map[string]string{"receive_id_type": kind})
	content, _ := json.Marshal(map[string]string{"text": body})
	payload, _ := json.Marshal(map[string]string{"receive_id": target.Object.ID.Value, "msg_type": "text", "content": string(content), "uuid": key})
	if ctx.Err() != nil || guard(ctx) != nil {
		return "", ErrSendNotSent
	}
	data, err := c.run(ctx, "api", "POST", "/open-apis/im/v1/messages", "--params", string(params), "--data", string(payload), "--as", "user", "--format", "json")
	if err != nil {
		return "", err
	}
	var wire struct {
		OK       bool   `json:"ok"`
		Identity string `json:"identity"`
		Data     struct {
			ID string `json:"message_id"`
		} `json:"data"`
	}
	if decode(data, &wire) != nil || !wire.OK || wire.Identity != "user" || !nativeID(wire.Data.ID, "om_") {
		return "", failure("invalid_response")
	}
	return wire.Data.ID, nil
}

// CheckGroupSource reuses the search revision, including the native
// update time and mentions. A matching excerpt cannot prove freshness.
func CheckGroupSource(ctx context.Context, reader MessageReader, account platform.AccountIdentity, target platform.TargetIdentity, src platform.SourceRef) error {
	ref := src.Reference
	if reader == nil || !validSendIdentity(target, account) || target.Object.Type != "chat" || target.Object.ID != ref.ChatID ||
		src.Provider != account.Provider || src.Instance != account.Instance || src.Tenant != target.Tenant || !ref.Valid() ||
		ref.AccountTenant != account.Tenant || ref.RecipientID != account.ID || ref.Target.ID.Namespace != nativeNamespace(account, "message_id") {
		return platform.ErrReference
	}
	msg, err := reader.Message(ctx, account, ref.Target.ID.Value)
	if err != nil {
		return err
	}
	binding := Binding{Account: account}
	if !msg.valid() || msg.Type != "text" || msg.Deleted ||
		sourceRef(State{Binding: binding, SubscriptionID: src.SubscriptionID}, msg, RevisionKey(binding, msg), Chat{TenantKey: target.Tenant.Value}) != src {
		return platform.ErrReference
	}
	return nil
}

func matchesSentText(m Message, account platform.AccountIdentity, chatID, body string) bool {
	var text struct {
		Text string `json:"text"`
	}
	return m.valid() && !m.Deleted && m.ChatID == chatID && m.Type == "text" && m.ParentID == "" && m.RootID == "" && m.ThreadID == "" && m.Sender.Type == "user" && m.Sender.IDType == "open_id" && m.Sender.ID == account.ID.Value && m.Sender.TenantKey == account.Tenant.Value && decode([]byte(m.Body.Content), &text) == nil && text.Text == body
}

// A complete observation is evidence, never a substitute for a missing send
// receipt. Even one identical message could have been posted independently.
func (p *Pinned) GroupSendMatches(ctx context.Context, target platform.TargetIdentity, body string, at time.Time) ([]string, error) {
	if !validSendIdentity(target, p.Account) || target.Object.Type != "chat" || at.IsZero() {
		return nil, failure("invalid_group")
	}
	q := MessagesRequest{ChatID: target.Object.ID.Value, Start: at.Add(-3 * time.Minute).Unix(), End: min(time.Now().Unix()+1, at.Add(3*time.Minute).Unix()), PageSize: 50}
	ids := []string{}
	seen := map[string]bool{}
	for range 10 {
		page, err := p.client.messagePage(ctx, p.Account, q, false)
		if err != nil {
			return nil, err
		}
		for _, m := range page.Items {
			if seen[m.ID] {
				return nil, failure("invalid_response")
			}
			seen[m.ID] = true
			if matchesSentText(m, p.Account, q.ChatID, body) {
				ids = append(ids, m.ID)
			}
		}
		if !page.HasMore {
			return ids, nil
		}
		q.PageToken = page.PageToken
	}
	return nil, failure("incomplete_group_history")
}
