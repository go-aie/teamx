package collaboration

import (
	"context"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

// Publication receipts and human display intent only. Business completion and
// authorization continue to belong to the original execution records.
type OperationNotice struct {
	Basis     string                `json:"basis"`
	Key       string                `json:"key"`
	Kind      string                `json:"kind"`
	Source    identity.RoomIdentity `json:"source"`
	HumanID   string                `json:"human_id"`
	Text      string                `json:"text"`
	CreatedAt time.Time             `json:"created_at"`
	Seq       uint64                `json:"seq"`
	Deferred  bool                  `json:"deferred"`
}
type NoticeAction struct {
	CreatedAt       time.Time // time of the original authenticated click, preserved on recovery
	ResumeReview    bool      // restore only the pause introduced by this read-only inspection
	Text            string    // immutable source action publication body
	ID              string
	NoticeKey       string
	Action          string
	Basis           string // original public display basis, never rewritten on recovery
	Revision        uint64
	ControlRevision uint64
	SourceSeq       uint64
	Failure         string
	Done            bool
}

func (e Execution) validateNotices() error {
	if (len(e.OperationNotices) > 0 || len(e.NoticeActions) > 0) && e.Version < 3 || len(e.OperationNotices) > 64 || len(e.NoticeActions) > 128 {
		return taskapi.ErrInvalid
	}
	keys := map[string]bool{}
	for _, n := range e.OperationNotices {
		if !codeText(n.Key) || keys[n.Key] || !codeText(n.HumanID) || n.Source.RoomID == "" || n.Source.RoomInstance == "" || !boundedText(n.Basis, 16384) || !boundedText(n.Text, 8192) || n.CreatedAt.IsZero() {
			return taskapi.ErrInvalid
		}
		switch n.Kind {
		case "final_authorization", "native_approval", "operator_reconcile":
		default:
			return taskapi.ErrInvalid
		}
		keys[n.Key] = true
	}
	ids := map[string]bool{}
	for _, a := range e.NoticeActions {
		if a.Failure != "" && a.Failure != "stale" || a.Failure != "" && !a.Done || !codeText(a.ID) || ids[a.ID] || !keys[a.NoticeKey] || !boundedText(a.Basis, 16384) || a.Revision == 0 || a.CreatedAt.IsZero() {
			return taskapi.ErrInvalid
		}
		switch a.Action {
		case "authorize_final":
			if !boundedText(a.Text, 4096) {
				return taskapi.ErrInvalid
			}
		case "defer", "reconcile":
		default:
			return taskapi.ErrInvalid
		}
		ids[a.ID] = true
	}
	return nil
}
func (r *Runner) SaveOperationNotice(n OperationNotice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	before := cloneExecution(r.record)
	if r.definition.CodePolicy == nil || (n.Source != r.definition.Source && n.Source != r.definition.Lead.RoomIdentity) || n.HumanID != r.definition.CodePolicy.Authorization.HumanID {
		return taskapi.ErrPermissionDenied
	}
	if before.Version < 2 {
		return taskapi.ErrUnsupported
	} // no migration of legacy execution semantics
	for i, old := range r.record.OperationNotices {
		if old.Key == n.Key {
			expected := old
			expected.Seq = n.Seq
			expected.Deferred = n.Deferred
			if !reflect.DeepEqual(expected, n) || old.Seq != 0 && old.Seq != n.Seq {
				return taskapi.ErrConflict
			}
			if reflect.DeepEqual(old, n) {
				return nil
			}
			r.record.OperationNotices[i] = n
			if err := r.saveFreshness(); err != nil {
				r.record = before
				return err
			}
			return nil
		}
	}
	if r.record.Version < 3 {
		r.record.Version = 3
	}
	r.record.OperationNotices = append(r.record.OperationNotices, n)
	if err := r.saveFreshness(); err != nil {
		r.record = before
		return err
	}
	return nil
}
func (r *Runner) SaveNoticeAction(a NoticeAction) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	before := cloneExecution(r.record)
	for i, old := range r.record.NoticeActions {
		if old.ID == a.ID {
			expected := old
			expected.SourceSeq = a.SourceSeq
			expected.Done = a.Done
			expected.Failure = a.Failure
			if expected != a || old.SourceSeq != 0 && old.SourceSeq != a.SourceSeq || old.Done && !a.Done {
				return taskapi.ErrConflict
			}
			if old == a {
				return nil
			}
			r.record.NoticeActions[i] = a
			if err := r.saveFreshness(); err != nil {
				r.record = before
				return err
			}
			return nil
		}
	}
	for _, old := range r.record.NoticeActions {
		if old.NoticeKey == a.NoticeKey && !old.Done {
			return taskapi.ErrConflict
		}
	}
	if a.Revision != r.record.Revision || a.ControlRevision != r.record.ControlRevision {
		return taskapi.ErrConflict
	}
	if a.Action != "reconcile" {
		if err := r.codeTechnicalSafety(a.ID); err != nil {
			return err
		}
	}
	if r.record.idUsed(a.ID) {
		return taskapi.ErrConflict
	}
	r.record.NoticeActions = append(r.record.NoticeActions, a)
	if err := r.saveFreshness(); err != nil {
		r.record = before
		return err
	}
	return nil
}

// ResumeNoticeReview restores a settled review owner after its successful
// read-only reconciliation. It never starts coding, replays a remote write or
// clears a prior/subsequent human pause. The original control receipt fences it.
func (r *Runner) ResumeNoticeReview(ctx context.Context, id string) error {
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	var a NoticeAction
	for _, v := range r.record.NoticeActions {
		if v.ID == id {
			a = v
		}
	}
	receipt, ok := r.record.ControlReceipts[id]
	if !a.ResumeReview || a.Action != "reconcile" || !ok || !receipt.Done || receipt.Cancelled || receipt.Action != "reconcile" || receipt.Revision != a.ControlRevision || r.record.ControlRevision != a.ControlRevision+1 || r.record.ControlPending != "" || r.record.StopRequested || r.externallyPaused.Load() || r.record.CodingEnded() {
		return nil
	}
	if r.record.PendingID != "" || r.record.unresolvedMerge() != nil || r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || r.record.Delivery == nil || r.record.TechnicalID != "" || !r.record.LocalSettled {
		return nil
	}
	if !r.record.Paused {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	before := cloneExecution(r.record)
	r.record.Paused = false
	r.record.Phase = "delivery_ready"
	if r.record.reviewHandedOff() {
		r.record.Phase = "awaiting_review"
	}
	if err := r.save(); err != nil {
		r.record = before
		r.publishAdmission()
		return err
	}
	return nil
}
