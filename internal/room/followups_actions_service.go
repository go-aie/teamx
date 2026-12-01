package room

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
)

type actionDispatchCheckKey = platformtools.DispatchCheckKey
type actionDispatchCheck = platformtools.DispatchCheck
type referenceActionSession = platformtools.ActionSession
type referenceActionPreparer func(context.Context, MemberIdentity, platform.AccessContext) (referenceActionSession, error)

func actionInputJSON(input ActionInput) json.RawMessage { b, _ := json.Marshal(input); return b }

func actionAuthorityMatchesSpec(q referenceActionRequest, spec platform.ActionSpec) bool {
	if spec.BindingEvidence != "" {
		return spec.RequiresAuthorization && !spec.DirectRoomInstructionOnly && q.capabilityAuthorityShape()
	}
	if q.capabilityAuthorityShape() {
		return false
	}
	return !spec.DirectRoomInstructionOnly || (q.Authority.RoomSeq != 0 && q.Authority.RuleID == "" && q.Authority.InstructionRef == "" && q.Authority.QuestionRef == "" && len(q.Authority.MessageRefs) == 0)
}

// Managed execution shares member binding admission and platform call ownership.
func (m *roomManager) executeReferenceAction(ctx context.Context, req apiRequest, q referenceActionRequest) (referenceActionReceipt, error) {
	if req.Tool != "" {
		var err error
		ctx, err = m.withToolEntry(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Tool: req.Tool})
		if err != nil {
			return referenceActionReceipt{}, err
		}
	}
	tr := toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}
	m.mu.Lock()
	err := m.checkToolMemberLocked(ctx, tr)
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		return referenceActionReceipt{}, err
	}
	if req.AgentID != "" || req.MembershipID != "" {
		return referenceActionReceipt{}, ErrIdentity
	}
	id := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	if entry, ok := ctx.Value(toolEntryContextKey{}).(toolEntryContext); ok {
		_, access, err := svc.store.referenceActionEvidence(id, q)
		if err != nil {
			return referenceActionReceipt{}, err
		}
		if access.PlatformID != entry.platformID || access.Account.Provider != entry.provider {
			return referenceActionReceipt{}, ErrIdentity
		}
	}
	return svc.executeReferenceAction(ctx, id, q, func(ctx context.Context, id MemberIdentity, old platform.AccessContext) (referenceActionSession, error) {
		m.mu.Lock()
		current, _ := m.runtimeServiceLocked(req.RoomIdentity)
		err := m.checkToolMemberLocked(ctx, tr)
		prepare := m.referenceExecutors[old.Account.Provider]
		m.mu.Unlock()
		if err != nil {
			return referenceActionSession{}, err
		}
		if current != svc {
			return referenceActionSession{}, ErrIdentity
		}
		if prepare == nil {
			return referenceActionSession{}, platform.ErrReference
		}
		session, err := prepare(ctx, id, old)
		if err != nil {
			return session, err
		}
		cap, ok := session.Capabilities.Actions[q.Operation]
		if ok && cap.Spec.RequiresAuthorization {
			request, _, err := svc.store.referenceActionEvidence(id, q)
			if err != nil {
				session.Close()
				return referenceActionSession{}, err
			}
			m.mu.Lock()
			bindings, bindingErr := m.readToolBindingsLocked(id.RoomIdentity)
			if bindingErr == nil {
				for _, b := range bindings.Bindings {
					if b.AgentID == id.AgentID && b.MembershipID == id.MembershipID && b.PlatformID == session.Access.PlatformID && b.PlatformGeneration == session.Access.Generation && b.ActionAuthorization != nil {
						session.Access.ActionAuthorizationVersion = b.ActionAuthorization.Revision
						session.CapabilityBasis = b.Evidence(cap.Spec.BindingEvidence)
					}
				}
			}
			m.mu.Unlock()
			if bindingErr != nil {
				session.Close()
				return referenceActionSession{}, bindingErr
			}
			grantedAccess := session.Access
			check := session.Check
			session.Check = func(ctx context.Context) error {
				if err := check(ctx); err != nil {
					return err
				}
				m.mu.Lock()
				defer m.mu.Unlock()
				return m.checkActionAuthorizationLocked(tr, grantedAccess, cap.Spec, request.Target)
			}
		}
		return session, nil
	})
}

func referenceActionTargetKind(op platform.Operation, t platform.TargetIdentity) string {
	kind := "object"
	if t.Discussion.Valid() {
		kind = "discussion"
	}
	// A discussion reply may retain a specific comment as its focus.
	if t.Message.Valid() && op != platform.OperationDiscussionReply {
		kind = "message"
	}
	return kind
}

func validReferenceSpec(spec platform.ActionSpec, q referenceActionRequest, t platform.TargetIdentity) bool {
	if spec.BindingEvidence != "" && (!spec.RequiresAuthorization || spec.DirectRoomInstructionOnly || len(spec.BindingEvidence) > 128) {
		return false
	}
	kind := referenceActionTargetKind(q.Operation, t)
	if (len(spec.ObjectTypes) > 0 && !slices.Contains(spec.ObjectTypes, t.Object.Type)) || spec.Operation != q.Operation || spec.TargetKind != kind || !json.Valid(spec.InputSchema) || spec.Retry.MaxAttempts < 1 || spec.Retry.MaxAttempts > 2 {
		return false
	}
	if q.Operation == platform.OperationDiscussionReply {
		return kind == "discussion" && spec.Retry.MaxAttempts == 1 && !spec.Retry.RetryUnknown
	}
	return kind == "object" || kind == "message"
}

func (s *service) executeReferenceAction(ctx context.Context, id MemberIdentity, q referenceActionRequest, prepare referenceActionPreparer) (referenceActionReceipt, error) {
	// Manager action HTTP bypasses service.ServeHTTP's mutation gate. Keep the
	// Store owned through response processing, durable settlement and session.Close.
	s.changes.RLock()
	defer s.changes.RUnlock()
	if s.closing.Load() {
		return referenceActionReceipt{}, ErrClosing
	}
	if s.restarting.Load() {
		return referenceActionReceipt{}, ErrBusy
	}
	if prior, err := s.store.existingReferenceAction(id, q); err != nil || prior != nil {
		if prior != nil {
			return *prior, nil
		}
		return referenceActionReceipt{}, err
	}
	if err := referenceActionRequestError(q); err != nil {
		return referenceActionReceipt{}, err
	}
	request, old, err := s.store.referenceActionEvidence(id, q)
	if err != nil {
		return referenceActionReceipt{}, err
	}
	ctx = context.WithValue(ctx, roomActionContextKey{}, roomActionContext{ServiceInfo: s.info, MemberIdentity: id, Turn: q.TurnNumber, ID: q.ID, Input: string(actionInputJSON(q.Input))})
	session, err := prepare(ctx, id, old)
	if err != nil {
		return referenceActionReceipt{}, err
	}
	if session.Close == nil || session.Check == nil {
		return referenceActionReceipt{}, platform.ErrReference
	}
	defer session.Close()
	access := session.Access
	// Preserve the existing receiving/executing account equality contract. Credential
	// rotations require fresh inspection, and never rename the stored target.
	if !access.Valid() || access.RoomIdentity != id.RoomIdentity || access.AgentID != id.AgentID || access.MembershipID != id.MembershipID || access.Account != old.Account || access.PlatformID != old.PlatformID || access.Generation != old.Generation {
		return referenceActionReceipt{}, ErrIdentity
	}
	cap, ok := session.Capabilities.Actions[q.Operation]
	if ok && !actionAuthorityMatchesSpec(q, cap.Spec) {
		return referenceActionReceipt{}, invalidField("authority", "request authority does not match the registered action's business or member-capability basis")
	}
	if ok && cap.Spec.DisabledReason != "" {
		return referenceActionReceipt{}, conflictReason("operation", cap.Spec.DisabledReason, "Read actions resolve for current provider readiness.")
	}
	if !ok || cap.Inspect == nil || cap.Execute == nil {
		return referenceActionReceipt{}, platform.ErrReference
	}
	if cap.Spec.TargetKind != referenceActionTargetKind(q.Operation, request.Target) {
		return referenceActionReceipt{}, &requestDiagnostic{
			cause:   ErrRequest,
			Field:   "target_ref",
			Message: "operation does not match target_ref; not sent",
			Hint:    "Check the exact target_ref and operation returned by actions resolve for the intended object/thread.",
			Outcome: "not_applied",
		}
	}
	if !validReferenceSpec(cap.Spec, q, request.Target) || (cap.AppliesTo != nil && !cap.AppliesTo(request.Target, access.Account)) {
		return referenceActionReceipt{}, platform.ErrReference
	}
	if cap.Spec.BindingEvidence == "" {
		view, err := s.store.readAgentPolicy(id)
		if err != nil {
			return referenceActionReceipt{}, err
		}
		if view.PolicyToken != q.PolicyToken {
			return referenceActionReceipt{ID: q.ID, Status: "policy_changed", Policy: &view}, nil
		}
	}
	inspect := func() (platform.TargetActionInspection, error) {
		if err := ctx.Err(); err != nil {
			return platform.TargetActionInspection{}, err
		}
		if err := session.Check(ctx); err != nil {
			return platform.TargetActionInspection{}, err
		}
		i, err := cap.Inspect(ctx, request, access)
		if err != nil {
			return i, err
		}
		if !sameNativeTarget(i.Target, request.Target) || i.Account != access.Account || len(i.AccountLabel) > 4096 || len(i.ContainerLabel) > 4096 || len(i.URL) > 4096 || !validContentDigest(i.ContentDigest) {
			return i, ErrConflict
		}
		return i, session.Check(ctx)
	}
	request.IdempotencyKey = referenceDigest("", id, q.ID)[:32]
	inspected, err := inspect()
	if err != nil {
		return referenceActionReceipt{}, err
	}
	receipt, started, err := s.store.beginReferenceActionWithBasis(id, q, request, access, inspected, cap.Spec, session.CapabilityBasis)
	if err != nil || !started {
		return receipt, err
	}
	result := platform.TargetActionResult{Target: request.Target, Account: access.Account, Status: "not_applied", Message: "执行前停止，未发送。", RetryClass: "never"}
	uncertain := false
	for attempt := 1; attempt <= cap.Spec.Retry.MaxAttempts; attempt++ {
		if attempt > 1 {
			again, err := inspect()
			if err != nil || again.AccountLabel != inspected.AccountLabel || again.ContainerLabel != inspected.ContainerLabel {
				result.Message = "当前目标或账号核验失败；核实已有尝试结果。"
				break
			}
		}
		if ctx.Err() != nil || session.Check(ctx) != nil {
			result.Message = "取消或绑定变化；核实已有尝试结果。"
			break
		}
		latest, attemptErr := s.store.referenceActionAttempt(id, q, attempt > 1 && uncertain)
		if attemptErr != nil || latest != nil {
			result.Message = "规则、指令或回合已变化；核实已有尝试结果。"
			receipt.Policy = latest
			break
		}
		dispatchCtx := context.WithValue(ctx, actionDispatchCheckKey{}, actionDispatchCheck(func(ctx context.Context, actual platform.TargetActionRequest, digest string) error {
			if err := session.Check(ctx); err != nil {
				return err
			}
			return s.store.checkActionDispatch(id, q, actual, access, digest)
		}))
		response, err := cap.Execute(dispatchCtx, request, access)
		if err != nil || !sameNativeTarget(response.Target, request.Target) || response.Account != access.Account || (response.Status != "succeeded" && response.Status != "not_applied" && response.Status != "unknown") || len(response.Message) > 4096 || len(response.URL) > 4096 || (response.Status == "succeeded" && !response.ResultID.Valid()) {
			response = platform.TargetActionResult{Target: request.Target, Account: access.Account, Status: "unknown", Message: "动作结果无法核实目标、账号或业务结果；不得自动重发。", RetryClass: "never"}
		}
		result = response
		if response.Status == "succeeded" {
			break
		}
		if response.Status == "unknown" {
			uncertain = true
		}
		if response.RetryClass != "transient" || (uncertain && !cap.Spec.Retry.RetryUnknown) {
			break
		}
	}
	if uncertain && result.Status != "succeeded" {
		result.Status = "unknown"
	}
	if result.Status == "unknown" {
		result.Message = "结果不确定，可能已发送；查询核实，不得自动重发。"
	}
	// Completion is independent of the cancelled request, but still obeys Store's
	// commit-unknown freeze. No next-turn/restart replay exists.
	final, err := s.store.finishReferenceAction(id, q, result)
	if err != nil {
		return referenceActionReceipt{}, fmt.Errorf("%w: action outcome may exist; reload/query before any resend", err)
	}
	final.Policy = receipt.Policy
	return final, nil
}
