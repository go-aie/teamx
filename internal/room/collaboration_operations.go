package room

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

// A query-only projection of original facts. There is no card state, notice
// receipt or authority here. M3b must recheck this display basis at its write
// boundary; supplying this structure never authorizes an action.
type collaborationOperationBasis struct {
	Progress            collaboration.ProgressBasis `json:"progress"`
	DeliveryID          string                      `json:"delivery_id,omitempty"`
	DeliveryDigest      string                      `json:"delivery_digest,omitempty"`
	Review              *codeapi.ReviewSnapshot     `json:"review,omitempty"`
	OriginalOperationID string                      `json:"original_operation_id,omitempty"`
}
type collaborationOperationView struct {
	RoomIdentity
	SourceRoom      RoomIdentity                `json:"source"`
	ID              string                      `json:"operation_id"`
	Kind            string                      `json:"kind"`
	Status          string                      `json:"status"` // pending, stale, resolved, stopped, paused
	SourceAuthor    Author                      `json:"source_author"`
	SourceSeq       uint64                      `json:"source_seq"`
	CreatedAt       time.Time                   `json:"created_at"`
	SourceMember    *MemberIdentity             `json:"source_member,omitempty"`
	AssignmentID    string                      `json:"assignment_id"`
	Task            taskapi.TaskRef             `json:"task_ref"`
	HumanID         string                      `json:"human_id"`
	Handler         string                      `json:"handler"` // original_user, platform_account, operator
	NeedsHuman      bool                        `json:"needs_human"`
	NoticeKey       string                      `json:"notice_key,omitempty"`
	NoticeSeq       uint64                      `json:"notice_seq,omitempty"`
	ReplyToSeq      uint64                      `json:"reply_to_seq,omitempty"`  // presentation only; actions retain NoticeSeq
	CompanionSeq    uint64                      `json:"companion_seq,omitempty"` // optional public Lead message for a fallback
	DisplaySeq      uint64                      `json:"display_seq,omitempty"`
	Deferred        bool                        `json:"deferred,omitempty"`
	WriteAvailable  bool                        `json:"write_available"` // M3b owns the action binding
	Unavailable     string                      `json:"unavailable"`
	Target          codeapi.BranchRef           `json:"target"`
	Progress        collaboration.TaskProgress  `json:"progress"`
	Basis           collaborationOperationBasis `json:"basis"`
	ReviewRequestID string                      `json:"review_request_id,omitempty"`
	AcceptanceID    string                      `json:"acceptance_id,omitempty"`
	ReviewLinks     []platforms.ReviewLink      `json:"review_links,omitempty"`
	AuthorChecks    []taskapi.AuthorCheck       `json:"author_checks,omitempty"`
	Unverified      []string                    `json:"unverified,omitempty"`
}

func (m *roomManager) collaborationOperationViews(base collaborationView, progress collaboration.Progress, control collaborationControl) []collaborationOperationView {
	out := []collaborationOperationView{}
	if base.Scope == nil || base.Scope.CodePolicy == nil {
		return out
	}
	d, policy := base.Scope, base.Scope.CodePolicy
	for _, p := range progress.Tasks {
		if p.AssignmentID == "" || p.Code == nil {
			continue
		}
		var e *collaboration.ExecutionView
		for i := range base.Executions {
			if base.Executions[i].Assignment.ID == p.AssignmentID {
				e = &base.Executions[i]
				break
			}
		}
		if e == nil {
			continue
		}
		kind, handler, status := "", "operator", "pending"
		switch {
		// A prior human grant cannot hide a new platform or operator action.
		case p.Next.Action == "authorize_final_merge" || p.Task == d.Integration && e.FinalAuthorization != nil && p.Next.Action != "reconcile" && p.Next.Action != "await_native_approval":
			kind, handler = "final_authorization", "original_user"
			if p.Next.Action != "authorize_final_merge" && e.FinalAuthorization != nil {
				// Match the saved receipt's identity for display only. This is
				// not merge admission; next and every write retain core checks.
				a := e.FinalAuthorization
				status = "stale"
				if a.Matches(*d, p.AssignmentID) {
					status = "resolved"
				}
			}
		case p.Next.Action == "reconcile" && p.Stage != "merge_pending":
			kind = "operator_reconcile"
		default:
			// Keep an observed approval visible when its observation becomes stale;
			// a successful refresh removes it rather than recording card completion.
			if o := p.Code.Observation; o != nil {
				approval := o.BlockReason == codeapi.NativeApprovalRequired
				for _, g := range o.Gates {
					approval = approval || g.Code == codeapi.NativeApprovalRequired
				}
				if approval {
					kind, handler = "native_approval", "platform_account"
				}
			}
		}
		if kind == "" {
			continue
		}
		v := collaborationOperationView{SourceRoom: d.Lead.RoomIdentity, RoomIdentity: base.RoomIdentity, Kind: kind, Status: status, AssignmentID: p.AssignmentID, Task: p.Task, SourceAuthor: Author{Kind: "human", ID: policy.Authorization.HumanID}, HumanID: policy.Authorization.HumanID, Handler: handler, Target: policy.Target, Progress: p, Unavailable: "当前事项正在同步，请稍后查看任务进度。", Basis: collaborationOperationBasis{Progress: p.Basis, DeliveryID: e.DeliveryID, DeliveryDigest: e.DeliveryDigest}, AcceptanceID: e.CurrentAcceptanceID}
		if kind == "native_approval" {
			v.Unavailable = "请由平台有权账号在原平台批准；点击查看不会改变批准状态。"
			snapshot := p.Code.Observation.Snapshot
			v.Basis.Review = &snapshot
			v.Target = p.Code.Observation.Snapshot.Target.Branch
			v.HumanID = policy.Authorization.HumanID // coordination only, no platform identity mapping
			if p.Next.Action != "await_native_approval" {
				v.Status = "stale"
			}
		}
		if kind == "operator_reconcile" {
			v.Basis.OriginalOperationID = p.Next.MergeRequestID
			for _, s := range e.DeliverySubmissions {
				if s.ID == p.Next.OperationID && s.State == "blocked" {
					v.Basis.OriginalOperationID = s.ID
				}
			}
			if r := e.CodePreparation; r != nil && (r.State == "pending" || r.State == "unknown") {
				v.Basis.OriginalOperationID = r.RequestID
			}
			for _, r := range e.Publications {
				if r.State == "pending" || r.State == "unknown" || r.State == "published" && r.Receipt != nil && r.RequestID == p.Next.OperationID && r.Failure != nil {
					v.Basis.OriginalOperationID = r.RequestID
				}
			}
			for _, r := range e.CodeReviews {
				if r.State == "pending" || r.State == "unknown" || r.State == "saved" && r.Snapshot != nil && r.RequestID == p.Next.OperationID && r.Failure != nil {
					v.Basis.OriginalOperationID = r.RequestID
				}
			}
			for _, r := range e.CodeMerges {
				if r.State == codeapi.MergeUnknown || r.State == codeapi.MergePending {
					v.Basis.OriginalOperationID = r.RequestID
				}
			}
			for _, r := range e.CodeTransitions {
				if r.State == "unknown" || r.State == "pending" {
					v.Basis.OriginalOperationID = r.RequestID
				}
			}
			// The saved finish owns verification and cleanup too. Bind only
			// to an actual receipt, never an arbitrary progress reference.
			if _, ok := e.FinishReceipts[p.Next.OperationID]; ok && p.Next.OperationID != "" {
				v.Basis.OriginalOperationID = p.Next.OperationID
			}
			if e.CodeCompletion != nil && e.CodeCompletion.State == "pending" {
				v.Basis.OriginalOperationID = e.CodeCompletion.RequestID
			}
		}
		if e.Delivery != nil {
			v.AuthorChecks = e.Delivery.AuthorChecks
			v.Unverified = e.Delivery.Unverified
		}
		for _, r := range e.CodeReviews {
			expected := v.Basis.Review
			if expected == nil && e.Delivery != nil {
				expected = e.Delivery.ReviewSnapshot
			}
			if r.Snapshot != nil && expected != nil && r.Snapshot.SameCandidate(*expected) {
				v.ReviewRequestID = r.RequestID
				if v.Basis.Review == nil {
					s := *r.Snapshot
					v.Basis.Review = &s
				}
			}
		}
		if v.Basis.Review != nil {
			v.ReviewLinks = []platforms.ReviewLink{m.platformCatalog.ReviewLink(policy.Bindings.Review, v.Basis.Review.Review)}
		}
		if status != "resolved" {
			// A failed scope read is itself the reason for this read-only
			// reminder. Stale facts must still fence every actionable notice.
			scopeReminder := kind == "operator_reconcile" && (e.Error == "task_facts_require_reconciliation" && v.Basis.OriginalOperationID == "" ||
				slices.ContainsFunc(p.Reasons, func(r collaboration.ProgressReason) bool { return r.Code == "platform_access_denied" }))
			if p.Freshness.Stale && !scopeReminder || p.Next.Action == "refresh_source" {
				v.Status = "stale"
			}
			if control.Paused || e.Paused {
				v.Status = "paused"
			}
			if control.Ended || slices.Contains(control.Stopped, p.Task) || p.Stage == "stopped" || p.Stage == "stopping" {
				v.Status = "stopped"
			}
		}
		v.NeedsHuman = v.Status == "pending"
		v.SourceMember = &d.Lead
		identity := v.Basis.OriginalOperationID
		if kind == "native_approval" && v.Basis.Review != nil {
			identity = v.Basis.Review.Token
		}
		v.ID = referenceDigest("room_operation_", base.RoomIdentity, p.AssignmentID, kind, identity)
		for _, n := range e.OperationNotices {
			if n.Key == v.ID && n.Source == d.Lead.RoomIdentity {
				v.NoticeKey, v.NoticeSeq, v.Deferred = n.Key, n.Seq, n.Deferred
				v.SourceSeq, v.CreatedAt = n.Seq, n.CreatedAt
				if n.Seq > 0 && kind != "native_approval" {
					v.Unavailable = ""
				}
				if n.Seq == 0 && kind == "operator_reconcile" && time.Now().Before(n.CreatedAt.Add(collaborationMergeObservationGrace)) {
					for _, merge := range e.CodeMerges {
						if merge.RequestID == v.Basis.OriginalOperationID && merge.State == codeapi.MergeUnknown && merge.UnknownSince.IsZero() {
							v.NeedsHuman = false
						}
					}
				}
				if v.Status == "pending" && !p.Freshness.Stale && n.Seq > 0 && (kind == "final_authorization" || kind == "operator_reconcile" && v.Basis.OriginalOperationID != "") {
					v.WriteAvailable = true
					v.Unavailable = ""
				}
			}
		}
		out = append(out, v)
	}
	// Keep published historical references visible; their status is recomputed
	// from current original facts, never from notification read receipts.
	for _, e := range base.Executions {
		for _, n := range e.OperationNotices {
			if n.Source != d.Lead.RoomIdentity {
				continue
			}
			found := false
			for _, v := range out {
				found = found || v.ID == n.Key
			}
			if found {
				continue
			}
			var b collaborationOperationBasis
			if json.Unmarshal([]byte(n.Basis), &b) != nil {
				continue
			}
			var p collaboration.TaskProgress
			for _, v := range progress.Tasks {
				if v.AssignmentID == e.Assignment.ID {
					p = v
				}
			}
			status := "stale"
			if n.Kind == "final_authorization" && e.FinalAuthorization != nil && e.FinalAuthorization.Matches(*d, e.Assignment.ID) {
				status = "resolved"
			}
			if n.Kind == "native_approval" && p.Code != nil && p.Code.Observation != nil && b.Review != nil && p.Code.Observation.Snapshot.SameCandidate(*b.Review) && !p.Freshness.Stale {
				approval := p.Code.Observation.BlockReason == codeapi.NativeApprovalRequired
				for _, g := range p.Code.Observation.Gates {
					approval = approval || g.Code == codeapi.NativeApprovalRequired
				}
				if !approval {
					status = "resolved"
				}
			}
			if n.Kind == "operator_reconcile" && collaborationOriginalOperationResolved(e, b.OriginalOperationID) {
				status = "resolved"
			}
			if control.Ended || slices.Contains(control.Stopped, e.Assignment.Task) {
				status = "stopped"
			}
			v := collaborationOperationView{RoomIdentity: base.RoomIdentity, SourceRoom: d.Lead.RoomIdentity, ID: n.Key, Kind: n.Kind, Status: status, SourceMember: &d.Lead, SourceAuthor: Author{Kind: "human", ID: n.HumanID}, SourceSeq: n.Seq, CreatedAt: n.CreatedAt, AssignmentID: e.Assignment.ID, Task: e.Assignment.Task, HumanID: n.HumanID, Handler: "operator", Target: policy.Target, Progress: p, Basis: b, NoticeKey: n.Key, NoticeSeq: n.Seq, Deferred: n.Deferred, Unavailable: "请核对当前任务事实。"}
			if n.Kind == "native_approval" {
				v.Handler = "platform_account"
			}
			if n.Kind == "final_authorization" {
				v.Handler = "original_user"
			}
			if b.Review != nil {
				v.Target = b.Review.Target.Branch
				v.ReviewLinks = []platforms.ReviewLink{m.platformCatalog.ReviewLink(policy.Bindings.Review, b.Review.Review)}
				for _, r := range e.CodeReviews {
					if r.Snapshot != nil && r.Snapshot.SameCandidate(*b.Review) {
						v.ReviewRequestID = r.RequestID
					}
				}
			}
			out = append(out, v)
		}
	}
	return out
}

// Called with the manager lock under the existing authenticated interaction
// list endpoint. Uses local saved facts and the original dispatch cache only.
func (m *roomManager) collaborationRoomOperationsLocked(id RoomIdentity, human string) ([]collaborationOperationView, error) {
	out := []collaborationOperationView{}
	entry, err := m.workspaceRoom(id)
	if err != nil {
		return nil, err
	}
	if !entry.Selection.Collaboration || entry.Status != "ready" {
		return out, nil
	}
	c, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return nil, err
	}
	if c.Collaboration == nil || c.Collaboration.Definition.CodePolicy == nil || c.Collaboration.Definition.CodePolicy.Authorization.HumanID != human {
		return out, nil
	}
	facts, in, _, err := m.collaborationProgressInputLocked(id)
	if err != nil {
		return nil, err
	}
	in.Now = time.Now().UTC()
	control, err := m.loadCollaborationControl(id)
	if err != nil {
		return nil, err
	}
	for _, v := range m.collaborationOperationViews(facts.collaborationView, collaboration.ProjectProgress(in), control) {
		// Timeline cards attach only to an actual notice in this Room. The launch
		// conversation keeps its success receipt and never aggregates later work.
		if v.SourceRoom == id && v.NoticeSeq > 0 {
			out = append(out, v)
		}
	}
	if len(out) > 0 {
		state, err := readPublishedRoom(m.roomDir(id.RoomID), id)
		if err != nil {
			return nil, err
		}
		visible := out[:0]
		for _, v := range out {
			v.ReplyToSeq = collaborationNoticeAnchor(state, c.Collaboration.Definition, v.NoticeSeq)
			v.DisplaySeq = collaborationNoticeDisplaySeq(state, c.Collaboration.Definition, v.NoticeSeq)
			if v.Kind == "final_authorization" && v.DisplaySeq > v.NoticeSeq {
				v.CompanionSeq = finalAuthorizationCompanion(state, c.Collaboration.Definition, v)
			}
			if v.DisplaySeq > 0 {
				visible = append(visible, v)
			}
		}
		out = visible
	}
	return out, nil
}

// Business changes invalidate the collaboration timeline and detail together.
// Definition.Source remains the immutable launch/authorization origin.
func (m *roomManager) markCollaborationViewsChanged(id RoomIdentity) {
	m.updates.markRoomIdentity("collaboration", id)
	var c managedRoomConfig
	if readSnapshot(filepath.Join(m.roomDir(id.RoomID), "room-config.json"), &c, maxPrivateFileBytes) == nil && c.Collaboration != nil && c.Collaboration.Definition.Lead.RoomIdentity == id && c.Collaboration.Definition.CodePolicy != nil {
		m.updates.markRoomIdentity("interactions", id)
	}
}

// Historical notices close only on a confirmed original receipt, never because
// the UI happens to show a different next step or a different unresolved write.
func collaborationOriginalOperationResolved(e collaboration.ExecutionView, id string) bool {
	if id == "" {
		return false
	}
	for _, s := range e.DeliverySubmissions {
		if s.ID == id {
			return s.State == "delivered" || s.Proof == nil
		}
	}
	for _, r := range e.CodeMerges {
		if r.RequestID == id {
			return r.State == codeapi.MergeApplied && r.Receipt != nil || r.State == codeapi.MergeRejected || r.State == codeapi.MergeNotApplied
		}
	}
	for _, r := range e.CodeTransitions {
		if r.RequestID == id {
			return r.State == "applied" || r.State == "not_applied"
		}
	}
	for _, r := range e.CodeReviews {
		if r.RequestID == id {
			return r.State == "saved" || r.State == "not_applied"
		}
	}
	for _, r := range e.Publications {
		if r.RequestID == id {
			return r.State == "published" || r.State == "not_applied"
		}
	}
	if r, ok := e.FinishReceipts[id]; ok {
		return r.Done
	}
	return false
}
