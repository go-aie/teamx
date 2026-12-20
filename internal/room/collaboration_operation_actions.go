package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

const collaborationMergeObservationGrace = collaboration.MergeObservationGrace
const collaborationAttentionGrace = 2 * time.Minute

type collaborationOperationRequest struct {
	ServiceInfo
	Caller        Caller                      `json:"caller"`
	Collaboration RoomIdentity                `json:"collaboration"`
	AssignmentID  string                      `json:"assignment_id"`
	OperationID   string                      `json:"operation_id"`
	NoticeKey     string                      `json:"notice_key"`
	NoticeSeq     uint64                      `json:"notice_seq"`
	ActionID      string                      `json:"action_id"`
	Action        string                      `json:"action"`
	Basis         collaborationOperationBasis `json:"basis"`
}

// The original Execution save is the final control fence for a new grant.
// Holding the manager lock through this commit serializes it with pause/end;
// existing grants remain historical facts and can still be settled/recovered.
func (m *roomManager) saveCollaborationRunnerExecution(id RoomIdentity, e collaboration.Execution) error {
	if e.FinalAuthorization == nil {
		return m.saveCollaborationExecution(id, e)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old, err := m.loadCollaborationExecution(id, e.Assignment.ID)
	if err != nil {
		return err
	}
	if old.FinalAuthorization == nil {
		control, er := m.loadCollaborationControl(id)
		if er != nil {
			return er
		}
		if m.closing || control.Paused || control.Ended || control.Pending != "" || slices.Contains(control.Stopped, e.Assignment.Task) {
			return ErrBusy
		}
	}
	return m.saveCollaborationExecution(id, e)
}

func (m *roomManager) notifyCollaborationFinalAuthorization(ctx context.Context, svc *service, d collaboration.Definition, e collaboration.Execution) error {
	// Reviewed grants wake the Lead through the same actionable step as gate
	// release. A grant alone cannot make stale or blocked work actionable.
	if e.ServiceReviewed(d) {
		return nil
	}
	a := e.FinalAuthorization
	if a == nil || a.CreatedAt.IsZero() {
		return nil
	} // historical grants predate the new notification receipt
	_, err := callRoomWrite[PostReceipt](ctx, svc.room, AppendRoomEvent{RoomIdentity: d.Lead.RoomIdentity, Event: RoomEvent{ID: a.ID + "-authorized", Kind: "human_update", OperationID: a.ID, ResultVersion: 1, ResultRef: "assignment:" + e.Assignment.ID, Targets: []string{d.Lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: "原用户已授权本次协作合入指定最终目标；请继续当前有效核验及受管合入。", CreatedAt: a.CreatedAt})
	return err
}

func operationStale() error {
	return &requestDiagnostic{cause: ErrConflict, Reason: "collaboration_operation_stale", Outcome: "not_applied", Message: "事项或展示版本已变化，请刷新后重新核对。"}
}

// Observation timestamps describe freshness, not a changed user-visible object.
// Status is re-projected separately; revisions and exact object identity fence writes.
func sameCollaborationOperationBasis(a, b collaborationOperationBasis) bool {
	if a.Progress.Room != b.Progress.Room || a.Progress.ExecutionRevision != b.Progress.ExecutionRevision || a.Progress.JournalRevision != b.Progress.JournalRevision || a.Progress.ControlRevision != b.Progress.ControlRevision || a.DeliveryID != b.DeliveryID || a.DeliveryDigest != b.DeliveryDigest || a.OriginalOperationID != b.OriginalOperationID {
		return false
	}
	if a.Review == nil || b.Review == nil {
		return a.Review == nil && b.Review == nil
	}
	return a.Review.SameVersion(*b.Review) && a.Review.State == b.Review.State
}

// Start with the existing two-second probe. An actual timeout can use
// the full shared five-second observation window on the next rotation.
func (d *collaborationDispatcher) observeCollaborationMerges(ctx context.Context, runners []*collaboration.Runner) {
	if d == nil {
		d = &collaborationDispatcher{}
	}
	slices.SortFunc(runners, func(a, b *collaboration.Runner) int { return strings.Compare(a.AssignmentID(), b.AssignmentID()) })
	start := 0
	for i, r := range runners {
		if r.AssignmentID() <= d.mergeAfter {
			start = i + 1
		}
	}
	use, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for i := range runners {
		if use.Err() != nil {
			return
		}
		r := runners[(start+i)%len(runners)]
		id := r.AssignmentID()
		limit := 2 * time.Second
		if d.slowMerges[id] {
			limit = 5 * time.Second
		}
		step, stop := context.WithTimeout(use, limit)
		started := time.Now()
		err := r.ObservePendingMerge(step)
		timedOut := errors.Is(step.Err(), context.DeadlineExceeded)
		stop()
		d.mergeAfter = id
		if timedOut && err != nil {
			if d.slowMerges == nil {
				d.slowMerges = make(map[string]bool)
			}
			d.slowMerges[id] = true
		} else {
			delete(d.slowMerges, id)
		}
		if err != nil {
			outcome := "unresolved"
			if timedOut {
				outcome = "step_timeout"
			}
			if use.Err() != nil {
				outcome = "parent_timeout"
			}
			if errors.Is(use.Err(), context.Canceled) {
				outcome = "cancelled"
			}
			slog.DebugContext(ctx, "collaboration merge observation", "assignment", id, "elapsed", time.Since(started), "budget", limit, "outcome", outcome)
		}
	}
}

// Called by the original bounded dispatch owner. Queries never enter here.
func (m *roomManager) syncCollaborationOperations(ctx context.Context, id RoomIdentity) error {
	// Observe original merge results before projecting human work. This is a
	// service-owned read, never an Agent control or a replay of the native write.
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(id)
	loop := m.collaborationDispatchers[id]
	m.mu.Unlock()
	if svc != nil {
		loop.observeCollaborationMerges(ctx, svc.collaborationExecutions())
	}
	m.mu.Lock()
	svc, _ = m.runtimeServiceLocked(id)
	facts, in, _, err := m.collaborationProgressInputLocked(id)
	control, ce := m.loadCollaborationControl(id)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if svc == nil || facts.Scope == nil || facts.Scope.CodePolicy == nil {
		return nil
	}
	in.Now = time.Now().UTC()
	progress := collaboration.ProjectProgress(in)
	views := m.collaborationOperationViews(facts.collaborationView, progress, control)
	var failures []error
	if !control.Paused && !control.Ended && control.Pending == "" {
		if er := svc.syncReviewedInputs(ctx, in, progress); er != nil {
			failures = append(failures, er)
		}
	}
	for _, r := range svc.collaborationExecutions() {
		if er := m.syncCollaborationExecutionOperations(ctx, id, svc, *facts.Scope, views, r, in.Now); er != nil {
			failures = append(failures, er)
		}
	}
	if er := m.syncCollaborationAttention(ctx, id); er != nil {
		failures = append(failures, er)
	}
	return errors.Join(failures...)
}

func (m *roomManager) syncCollaborationExecutionOperations(ctx context.Context, id RoomIdentity, svc *service, d collaboration.Definition, views []collaborationOperationView, r *collaboration.Runner, now time.Time) error {
	var err error

	e := r.Snapshot()
	if e.Version < 2 {
		return nil
	}
	for _, v := range views {
		if v.AssignmentID != e.Assignment.ID || v.Status != "pending" {
			continue
		}
		found := false
		for _, n := range e.OperationNotices {
			found = found || n.Key == v.ID
		}
		if found {
			continue
		}
		reason := map[string]string{"final_authorization": "等待原用户授权合入 " + v.Target.Name, "native_approval": "等待平台有权账号批准", "operator_reconcile": "原操作结果待核对，未重新执行写入"}[v.Kind]
		for _, block := range v.Progress.Reasons {
			if v.Kind == "operator_reconcile" {
				switch block.Code {
				case "platform_access_denied":
					reason = "平台身份或权限校验未通过。请先恢复原账号和所需权限，再打开任务核对执行权。请勿重复写入。"
				case "delivery_workspace":
					reason = "发布和 Review 回执已保存，工作区与原交付不符。请保留现场，确认并恢复原提交和干净工作区，再点击「核对原交付」。"
				case "delivery_candidate", "delivery_dependencies", "delivery_scope", "delivery_read_failed", "delivery_authority":
					reason = "发布和 Review 回执已保存，正式交付检查未通过。请查看任务原因，处理后点击「核对原交付」。"
				case "execution_authority_unavailable":
					if v.Basis.OriginalOperationID != "" && v.Basis.OriginalOperationID == v.Progress.Next.OperationID && e.Error == "code_execution_requires_reconciliation" {
						reason = "交付步骤的回执已保存，请核对原执行权和工作区，不要重复发布或写入 Review。"
					}
				case "authority_renewal_unconfirmed":
					if v.Basis.OriginalOperationID == "" {
						reason = "执行权续约未确认，请打开任务并点击「核对执行权」。"
					}
				case "task_facts_require_reconciliation":
					if v.Basis.OriginalOperationID == "" {
						reason = "任务状态未能确认，请打开任务并点击「核对执行权」。"
					}
				case "execution_authority_ended":
					reason = "原任务租约已结束，已有工作已保留。请查看任务，确认是否归档原执行。"
				case "execution_authority_lost":
					reason = "原执行者已失去任务执行权，请核对当前归属和交接状态。"
				case "completion_preflight_failed":
					reason = "代码已合入，关单前检查失败，尚未发出关单请求。请核对收尾条件。"
				case "completion_inspection_failed":
					reason = "已收到关单确认，仍需核对原关单回执。请勿重复关单。"
				case "local_cleanup_failed":
					reason = "平台已确认关单，原 Worker 尚未结清。请核对原执行，暂不释放名额。"
				case "post_merge_verification_failed":
					reason = "平台曾确认关单，请核对关闭状态和合入结果。"
				case "merge_check_failed":
					reason = "合入前检查失败，尚未发出合入请求。请核对原操作的检查记录。"
				case "code_merge_rejected":
					reason = "合入被平台拒绝，请核对原操作回执。"
				case "merge_permission_denied", "merge_ownership_lost":
					reason = "合入权限或执行权异常，请核对原操作使用的账号与授权。"
				case "merge_candidate_changed":
					reason = "合入版本已变化，请核对原操作的交付版本与目标版本。"
				}
			}
			if v.Kind == "operator_reconcile" && block.Code == "handoff_check_failed" {
				reason = "自动交接检查多次失败，交付已保存，尚未执行交接写入。请打开任务并点击「核对执行权」。"
			}
		}
		n := collaboration.OperationNotice{Key: v.ID, Kind: v.Kind, Source: id, HumanID: v.HumanID, Text: fmt.Sprintf("任务 #%s：%s", v.Task.NativeID, reason), CreatedAt: now.UTC()}
		b, _ := json.Marshal(v.Basis)
		n.Basis = string(b)
		if err = r.SaveOperationNotice(n); err != nil {
			return err
		}
	}
	e = r.Snapshot()
	if err := m.notifyCollaborationFinalAuthorization(ctx, svc, d, e); err != nil {
		return err
	}

	for _, n := range e.OperationNotices {
		if n.Source != id {
			continue
		}
		if n.Seq == 0 {
			// Recover a committed publication even if its business fact resolved
			// before the cross-file receipt was saved. Never republish stale work.
			state, er := svc.store.LoadRoom()
			if er != nil {
				return er
			}
			if _, ok := state.EventReceipts[roomEventKey(RoomEvent{ID: n.Key, ResultVersion: 1})]; ok {
				receipt, er := appendCollaborationOperationNotice(ctx, svc, e.Assignment.ID, n)
				if er != nil {
					return er
				}
				n.Seq = receipt.Seq
				if er = r.SaveOperationNotice(n); er != nil {
					return er
				}
			}
		}
		pending := false
		for _, v := range views {
			pending = pending || v.ID == n.Key && v.Status == "pending"
		}
		if !pending {
			continue // A recovered or superseded unpublished item must stay silent.
		}
		if n.Seq == 0 && collaborationNoticeObservingMerge(e, n, now) {
			continue
		}
		source, er := m.collaborationOperationService(id, n.HumanID)
		if er != nil {
			continue
		} // unavailable Room remains visible in collaboration details
		if n.Seq == 0 {
			receipt, er := appendCollaborationOperationNotice(ctx, source, e.Assignment.ID, n)
			if er != nil {
				return er
			}
			n.Seq = receipt.Seq
			if er = r.SaveOperationNotice(n); er != nil {
				return er
			}
		}
	}
	for _, v := range views {
		if e.ServiceReviewed(d) || v.AssignmentID != e.Assignment.ID || v.Status != "resolved" || v.Kind == "final_authorization" || v.Progress.Next.Owner != "lead" {
			continue
		}
		mode, er := d.EffectiveCodeMergeMode(e.Assignment.Task)
		if er != nil {
			return er
		}
		if mode == collaboration.SubtaskMergeAuto {
			continue
		}
		for _, n := range e.OperationNotices {
			if n.Key != v.ID {
				continue
			}
			_, er = callRoomWrite[PostReceipt](ctx, svc.room, AppendRoomEvent{RoomIdentity: id, Event: RoomEvent{ID: n.Key + "-resolved", Kind: "human_update", OperationID: n.Key, ResultVersion: 1, ResultRef: "assignment:" + e.Assignment.ID, Targets: []string{d.Lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: "原人工阻塞已有处理结果，请检查当前事实并继续原任务。", CreatedAt: n.CreatedAt})
			if er != nil {
				return er
			}
		}
	}
	for _, a := range r.Snapshot().NoticeActions {
		if !a.Done {
			if er := m.resumeCollaborationNoticeAction(ctx, id, r, a); er != nil {
				return er
			}
		}
	}
	return nil
}

func appendCollaborationOperationNotice(ctx context.Context, svc *service, assignment string, n collaboration.OperationNotice) (PostReceipt, error) {
	// Saved old notifications retain their exact body, audience and digest.
	var mentions []MessageMention
	kind := "collaboration_operation_pending"
	prefix := "@" + n.HumanID
	if strings.HasPrefix(n.Text, prefix+" ") {
		kind = "collaboration_action_required"
		mentions = []MessageMention{{Start: 0, End: len(utf16.Encode([]rune(prefix))), Kind: "human", ID: n.HumanID}}
	}
	return callRoomWrite[PostReceipt](ctx, svc.room, AppendRoomEvent{RoomIdentity: n.Source, Event: RoomEvent{ID: n.Key, Kind: kind, OperationID: n.Key, ResultVersion: 1, ResultRef: "assignment:" + assignment, Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: n.Text, CreatedAt: n.CreatedAt, Mentions: mentions})
}

func collaborationNoticeObservingMerge(e collaboration.Execution, n collaboration.OperationNotice, now time.Time) bool {
	if n.Kind != "operator_reconcile" || !now.Before(n.CreatedAt.Add(collaborationMergeObservationGrace)) {
		return false
	}
	var basis collaborationOperationBasis
	if json.Unmarshal([]byte(n.Basis), &basis) != nil {
		return false
	}
	for _, merge := range e.CodeMerges {
		if merge.Request.RequestID == basis.OriginalOperationID && merge.State == codeapi.MergeUnknown && merge.UnknownSince.IsZero() {
			return true
		}
	}
	return false
}

// The exact collaboration instance and frozen original human own all notices
// after launch. Availability of the launch conversation is no longer required.
func (m *roomManager) collaborationOperationService(id RoomIdentity, human string) (*service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, err := m.workspaceRoom(id)
	if err != nil {
		return nil, err
	}
	c, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return nil, err
	}
	if c.Collaboration == nil || c.Collaboration.Definition.Lead.RoomIdentity != id || c.Collaboration.Definition.CodePolicy == nil || c.Collaboration.Definition.CodePolicy.Authorization.HumanID != human {
		return nil, ErrIdentity
	}
	svc, rt := m.runtimeServiceLocked(id)
	if svc == nil || rt.busy {
		return nil, ErrBusy
	}
	return svc, nil
}

func (m *roomManager) handleCollaborationOperation(ctx context.Context, q collaborationOperationRequest) (any, error) {
	m.mu.Lock()
	err := m.checkCollaborationHuman(q.ServiceEpoch, q.Caller)
	entry, ee := m.workspaceRoom(q.Collaboration)
	var c managedRoomConfig
	if ee == nil {
		c, ee = m.readWorkspaceRoomConfig(entry)
	}
	svc, _ := m.runtimeServiceLocked(q.Collaboration)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if ee != nil || c.Collaboration == nil || c.Collaboration.Definition.CodePolicy == nil || svc == nil {
		return nil, ErrIdentity
	}
	d := c.Collaboration.Definition
	if q.RoomIdentity != q.Collaboration || q.Caller.ID != d.CodePolicy.Authorization.HumanID || !safeMembershipID(q.ActionID) || q.NoticeKey != q.OperationID {
		return nil, ErrIdentity
	}
	r := svc.collaborationExecution(q.AssignmentID)
	if r == nil {
		if err = m.restoreCollaborationExecution(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: q.Collaboration, ServiceEpoch: q.ServiceEpoch}, Caller: q.Caller, AssignmentID: q.AssignmentID}); err != nil {
			return nil, err
		}
		m.mu.Lock()
		svc, _ = m.runtimeServiceLocked(q.Collaboration)
		m.mu.Unlock()
		if svc != nil {
			r = svc.collaborationExecution(q.AssignmentID)
		}
		if r == nil {
			return nil, ErrBusy
		}
	}
	if _, err = m.collaborationOperationService(q.Collaboration, q.Caller.ID); err != nil {
		return nil, err
	}
	e := r.Snapshot()
	var notice *collaboration.OperationNotice
	for i := range e.OperationNotices {
		if e.OperationNotices[i].Key == q.NoticeKey {
			notice = &e.OperationNotices[i]
		}
	}
	if notice == nil || notice.Seq == 0 || notice.Seq != q.NoticeSeq || notice.Source != q.Collaboration || notice.HumanID != q.Caller.ID {
		return nil, ErrIdentity
	}
	if q.Action != "authorize_final" && q.Action != "defer" && q.Action != "reconcile" {
		return nil, ErrRequest
	}
	if (notice.Kind == "final_authorization") != (q.Action != "reconcile") || notice.Kind == "native_approval" {
		return nil, ErrRequest
	}
	b, _ := json.Marshal(q.Basis)
	a := collaboration.NoticeAction{CreatedAt: time.Now().UTC(), ID: q.ActionID, NoticeKey: q.NoticeKey, Action: q.Action, Basis: string(b), Revision: q.Basis.Progress.ExecutionRevision, ControlRevision: e.ControlRevision}
	if a.Action == "authorize_final" {
		a.Text = fmt.Sprintf("我授权本次协作的最终集成任务 #%s 合入 %s。", e.Assignment.Task.NativeID, d.CodePolicy.Target.Name)
	}
	a.ResumeReview = a.Action == "reconcile" && e.Delivery != nil && e.TechnicalID == "" && !e.Paused && e.LocalSettled
	retry := false
	for _, old := range e.NoticeActions {
		if old.ID == a.ID {
			if old.NoticeKey != a.NoticeKey || old.Action != a.Action || old.Basis != a.Basis || old.Text != a.Text {
				return nil, ErrConflict
			}
			a = old
			retry = true
		}
	}
	if !retry {
		view, er := m.collaborationProjection(collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: q.Collaboration, ServiceEpoch: m.epoch, Caller: q.Caller}})
		if er != nil {
			return nil, er
		}
		matched := false
		for _, v := range view.Operations {
			if v.ID == q.OperationID && v.Status == "pending" && v.WriteAvailable && sameCollaborationOperationBasis(v.Basis, q.Basis) {
				matched = true
			}
		}
		if !matched {
			return nil, operationStale()
		}
		if er = r.SaveNoticeAction(a); er != nil {
			return nil, er
		}
	}
	// Continue with a service-owned budget even when the browser disconnects.
	use, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
	defer cancel()
	if err = m.resumeCollaborationNoticeAction(use, q.Collaboration, r, a); err != nil {
		return nil, err
	}
	return m.collaborationProjection(collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: q.Collaboration, ServiceEpoch: m.epoch, Caller: q.Caller}})
}

func (m *roomManager) resumeCollaborationNoticeAction(ctx context.Context, id RoomIdentity, r *collaboration.Runner, a collaboration.NoticeAction) error {
	for _, saved := range r.Snapshot().NoticeActions {
		if saved.ID == a.ID {
			if saved.NoticeKey != a.NoticeKey || saved.Action != a.Action || saved.Basis != a.Basis || saved.Revision != a.Revision || saved.ControlRevision != a.ControlRevision || saved.Text != a.Text || saved.ResumeReview != a.ResumeReview || !saved.CreatedAt.Equal(a.CreatedAt) {
				return ErrConflict
			}
			a = saved
		}
	}
	if a.Done {
		if a.Failure != "" {
			return operationStale()
		}
		return nil
	}
	e := r.Snapshot()
	var n collaboration.OperationNotice
	for _, v := range e.OperationNotices {
		if v.Key == a.NoticeKey {
			n = v
		}
	}
	m.mu.Lock()
	entry, err := m.workspaceRoom(id)
	var c managedRoomConfig
	if err == nil {
		c, err = m.readWorkspaceRoomConfig(entry)
	}
	targetSvc, _ := m.runtimeServiceLocked(id)
	m.mu.Unlock()
	if err != nil || c.Collaboration == nil || targetSvc == nil {
		return ErrIdentity
	}
	d := c.Collaboration.Definition
	switch a.Action {
	case "defer":
		n.Deferred = true
		if err = r.SaveOperationNotice(n); err != nil {
			return err
		}
	case "authorize_final":
		if grant := e.FinalAuthorization; grant != nil {
			if grant.ID == a.ID {
				if a.SourceSeq != 0 && a.SourceSeq != grant.SourceSeq {
					return ErrConflict
				}
				a.SourceSeq = grant.SourceSeq
				if err = m.notifyCollaborationFinalAuthorization(ctx, targetSvc, d, e); err != nil {
					return err
				}
			}
			a.Done = true
			return r.SaveNoticeAction(a)
		}
		if e.FinalAuthorization == nil && e.Revision != a.Revision {
			a.Done = true
			a.Failure = "stale"
			if err = r.SaveNoticeAction(a); err != nil {
				return err
			}
			return operationStale()
		}
		grantRoom, seq, er := m.publishCollaborationAuthorization(ctx, id, n, a, e.Assignment.ID)
		if er != nil {
			return er
		}
		if a.SourceSeq != 0 && a.SourceSeq != seq {
			return ErrConflict
		}
		a.SourceSeq = seq
		if er = r.SaveNoticeAction(a); er != nil {
			return er
		}
		if er = r.AuthorizeFinalMerge(ctx, a.ID, n.HumanID, a.Revision, grantRoom, a.SourceSeq); er != nil {
			return er
		}
		if er = m.notifyCollaborationFinalAuthorization(ctx, targetSvc, d, r.Snapshot()); er != nil {
			return er
		}

	case "reconcile":
		if _, saved := e.ControlReceipts[a.ID]; !saved && e.Revision != a.Revision {
			a.Done = true
			a.Failure = "stale"
			if err = r.SaveNoticeAction(a); err != nil {
				return err
			}
			return operationStale()
		}
		if err = r.Control(ctx, a.ID, "reconcile", a.ControlRevision); err != nil {
			return err
		}
		if err = r.ResumeNoticeReview(ctx, a.ID); err != nil {
			return err
		}
		// The original loop observes the resulting facts; only a resolved original
		// operation can restore the next owner. No write replay or invented success.
	default:
		return ErrRequest
	}
	a.Done = true
	if err = r.SaveNoticeAction(a); err != nil {
		return err
	}
	m.mu.Lock()
	m.startCollaborationDispatchLocked(id)
	m.mu.Unlock()
	return nil
}

// Recover a legacy published confirmation read-only. Never append to the launch
// conversation, even when a pre-upgrade intent is resumed after a crash.
func (m *roomManager) publishCollaborationAuthorization(ctx context.Context, id RoomIdentity, n collaboration.OperationNotice, a collaboration.NoticeAction, assignment string) (RoomIdentity, uint64, error) {
	for _, room := range []RoomIdentity{id, n.Source} {
		state, err := readPublishedRoom(m.roomDir(room.RoomID), room)
		if err != nil {
			continue
		}
		for _, msg := range state.Messages {
			if msg.Event == nil || msg.Event.ID != a.ID {
				continue
			}
			if msg.Event.Kind != "collaboration_final_authorization" || msg.Event.OperationID != a.ID || msg.Event.ResultRef != "assignment:"+assignment || msg.Author != (Author{Kind: "human", ID: n.HumanID}) || msg.Text != a.Text || !msg.CreatedAt.Equal(a.CreatedAt) {
				return RoomIdentity{}, 0, ErrConflict
			}
			return room, msg.Seq, nil
		}
	}
	// A saved sequence with no exact published event cannot be redirected.
	if a.SourceSeq != 0 {
		return RoomIdentity{}, 0, ErrIdentity
	}
	svc, err := m.collaborationOperationService(id, n.HumanID)
	if err != nil {
		return RoomIdentity{}, 0, err
	}
	noticeSeq := n.Seq
	if n.Source != id {
		noticeSeq = 0
	}
	receipt, err := callRoomWrite[PostReceipt](ctx, svc.room, AppendRoomEvent{RoomIdentity: id, Event: RoomEvent{ID: a.ID, Kind: "collaboration_final_authorization", OperationID: a.ID, ResultVersion: 1, ResultRef: "assignment:" + assignment, SourceSeq: noticeSeq, Actor: Author{Kind: "human", ID: n.HumanID}}, Summary: a.Text, CreatedAt: a.CreatedAt})
	return id, receipt.Seq, err
}
