package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

// Execution is one Assignment's durable responsibility, separate from its
// member transaction and from the original member/input execution records.
type Execution struct {
	ManagedCommit         bool `json:",omitempty"`
	liveAuthority         bool
	liveReviewID          string
	liveCommitID          string
	liveFinishID          string // display only, never present on durable snapshots
	DeliverySubmissions   []DeliverySubmission
	OperationNotices      []OperationNotice
	NoticeActions         []NoticeAction
	ScopeFailure          *ScopeFailure
	DeliveryRecovery      *DeliveryRecovery `json:",omitempty"`
	CodeCompletion        *CodeCompletion
	FinalAuthorization    *FinalMergeAuthorization
	MergePreflight        *MergeCheck `json:",omitempty"`
	CodeMerges            []CodeMerge
	CodeReviewObservation *codeapi.ReviewObservation
	CodeTransitions       []CodeTransition
	CodeReviews           []CodeReview
	CodePublications      []CodePublication
	CodePreparation       *CodePreparation
	Authority             *taskapi.AuthorityObservation
	DeliveryVersions      []DeliveryVersion
	Acceptances           []Acceptance
	TechnicalRequests     []TechnicalRequest
	TechnicalID           string
	TechnicalPending      string
	TechnicalAttempts     int              `json:",omitempty"`
	TechnicalBaseline     *uint64          `json:",omitempty"`
	AcceptanceRetry       *AcceptanceRetry `json:",omitempty"`
	AcceptanceEpoch       uint64
	FinishReceipts        map[string]FinishReceipt
	StopRequested         bool // durable stop intent, including host shutdown without a public operation ID
	LastProgressAt        time.Time
	ProgressEpoch         uint64
	ProgressAlerted       bool
	ProgressAlertPending  bool
	Constraints           string
	ConstraintRevision    uint64
	ControlRevision       uint64
	Initiator             string
	Paused                bool
	LocalSettled          bool
	ControlReceipts       map[string]ExecutionControlReceipt
	ControlPending        string
	Version               int
	Assignment            Assignment
	Baseline              string
	Dependencies          []taskapi.DependencyVersion
	StartID               string
	JournalRevision       uint64
	Revision              uint64
	Phase                 string
	Claim                 taskapi.ClaimRef
	ExpiresAt             time.Time
	UpdatedAt             time.Time
	ObservedAt            time.Time
	Checkpoint            taskapi.Checkpoint
	ProgressReceipts      map[string]ProgressReceipt
	PendingID             string
	PendingAction         string
	DeliveryID            string
	DeliveryAt            time.Time
	Delivery              *taskapi.Delivery
	Verification          *taskapi.DeliveryVerification
	AcceptedBy            string
	FinishID              string
	FinishAction          taskapi.Action
	StopID                string
	Error                 string
	RenewalFailure        *RenewalFailure
	AcquireFailure        *codeapi.Failure
	RecoveryFailure       *codeapi.Failure
	HandoffText           string
	HandoffSeq            uint64
	Turn                  uint64
	WorkID                string
	Waiting               string
}
type ExecutionControlReceipt struct {
	Cancelled bool `json:"cancelled,omitempty"`
	Action    string
	Revision  uint64
	Done      bool
}
type ProgressReceipt struct {
	Checkpoint taskapi.Checkpoint
	Waiting    string
}

// Only bounded classifications are saved; native diagnostics can contain
// credentials and private claim handles and must never enter this projection.
type RenewalFailure struct {
	Stage          string    `json:"stage,omitempty"`
	Reason         string    `json:"reason"`
	ObservedAt     time.Time `json:"observed_at"`
	OutcomeUnknown bool      `json:"outcome_unknown"`
}

type ExecutionView struct {
	ManagedCommit         bool                          `json:"managed_commit,omitempty"`
	WorkspaceChanges      *codeapi.Changes              `json:"workspace_changes,omitempty"`
	HandoffEvidence       *HandoffEvidence              `json:"handoff_evidence,omitempty"`
	DeliverySubmissions   []DeliverySubmissionView      `json:"delivery_submissions,omitempty"`
	OperationNotices      []OperationNotice             `json:"operation_notices,omitempty"`
	ScopeFailure          *codeapi.Failure              `json:"scope_failure,omitempty"`
	Guidance              *ExecutionGuidance            `json:"guidance,omitempty"`
	AcquireFailure        *codeapi.Failure              `json:"acquire_failure,omitempty"`
	RecoveryFailure       *codeapi.Failure              `json:"recovery_failure,omitempty"`
	CodeCompletion        *CompletionView               `json:"code_completion,omitempty"`
	FinalAuthorization    *FinalMergeAuthorization      `json:"final_authorization,omitempty"`
	MergeCheck            *MergeCheck                   `json:"merge_check,omitempty"`
	CodeMerges            []MergeView                   `json:"code_merges,omitempty"`
	CodeReviewObservation *codeapi.ReviewObservation    `json:"code_review_observation,omitempty"`
	CodeTransitions       []CodeTransitionView          `json:"code_transitions,omitempty"`
	CodeReviews           []ReviewView                  `json:"code_reviews,omitempty"`
	Publications          []PublicationView             `json:"publications,omitempty"`
	CodePreparation       *PreparationView              `json:"code_preparation,omitempty"`
	DeliveryAccepted      bool                          `json:"delivery_accepted"`
	CurrentAcceptanceID   string                        `json:"current_acceptance_id,omitempty"`
	DeliveryID            string                        `json:"delivery_id,omitempty"`
	DeliveryDigest        string                        `json:"delivery_digest,omitempty"`
	DeliveryVersions      []DeliveryVersion             `json:"delivery_versions,omitempty"`
	Acceptances           []Acceptance                  `json:"acceptances,omitempty"`
	TechnicalRequests     []TechnicalRequest            `json:"technical_requests,omitempty"`
	TechnicalID           string                        `json:"technical_id,omitempty"`
	FinishReceipts        map[string]FinishReceipt      `json:"finish_receipts,omitempty"`
	RenewalFailure        *RenewalFailure               `json:"renewal_failure,omitempty"`
	LastProgressAt        time.Time                     `json:"last_progress_at"`
	ProgressEpoch         uint64                        `json:"progress_epoch"`
	ConstraintRevision    uint64                        `json:"constraint_revision"`
	ControlRevision       uint64                        `json:"control_revision"`
	Paused                bool                          `json:"paused"`
	LocalSettled          bool                          `json:"local_settled"`
	Baseline              string                        `json:"baseline"`
	Dependencies          []taskapi.DependencyVersion   `json:"dependencies,omitempty"`
	Assignment            Assignment                    `json:"assignment"`
	Revision              uint64                        `json:"revision"`
	Phase                 string                        `json:"phase"`
	ExpiresAt             time.Time                     `json:"expires_at,omitempty"`
	ObservedAt            time.Time                     `json:"observed_at,omitempty"`
	Checkpoint            taskapi.Checkpoint            `json:"checkpoint"`
	Delivery              *taskapi.Delivery             `json:"delivery,omitempty"`
	Verification          *taskapi.DeliveryVerification `json:"verification,omitempty"`
	AcceptedBy            string                        `json:"accepted_by,omitempty"`
	Error                 string                        `json:"error,omitempty"`
	HandoffSeq            uint64                        `json:"handoff_seq,omitempty"`
	Turn                  uint64                        `json:"turn,omitempty"`
	WorkID                string                        `json:"work_id,omitempty"`
	Waiting               string                        `json:"waiting,omitempty"`
}

// ExecutionGuidance is an optional host-authored explanation of local facts.
// It is never persisted and grants no execution or mutation permission.
type ExecutionGuidance struct {
	CodeReferences
	AssignmentID string   `json:"assignment_id,omitempty"`
	Owner        string   `json:"owner"`
	Action       string   `json:"action,omitempty"`
	Reasons      []string `json:"reasons,omitempty"`
	Hint         string   `json:"hint"`
}
type ExecutionHost struct {
	CheckDeliverySubmission func(context.Context, Execution) error
	Code                    *CodeServices
	CheckTechnical          func() error
	CheckStart              func(continueID string) error
	SharedFacts             bool // Room owner refreshes the fixed scope once for all assignments.
	Coordinate              func(context.Context) error
	Save                    func(Execution) error
	Handoff                 func(context.Context, Execution) (uint64, error)
	Start                   func(context.Context) error
	Continue                func(context.Context) error // explicit code continuation after reconciliation
	Pause                   func(context.Context) error
	Resume                  func(context.Context) error // only the host-owned, physically settled system pause
	CheckRecovery           func(context.Context) error
	CloseWork               func(ctx context.Context, stopping bool) error
	Settle                  func(context.Context) error // joins original Session/tools; cancellation alone is insufficient
	Attention               func(context.Context, Execution) error
	DeliveryReady           func(context.Context, Execution) error
	WorkerExecution         func(context.Context) (uint64, error)
	TechnicalReady          func(context.Context, Execution, TechnicalRequest) (uint64, error)
}
type Runner struct {
	assignment        Assignment // immutable; host identity lookups never acquire mu
	closed            atomic.Bool
	controlMu         sync.Mutex
	submissionMu      sync.Mutex
	maintenanceReady  atomic.Bool
	maintenanceDone   chan struct{} // protected by mu
	externallyPaused  atomic.Bool
	admission         atomic.Pointer[executionAdmission]
	activeFinish      atomic.Pointer[nativeWriteCall]
	activeReview      atomic.Pointer[nativeWriteCall]
	activeCommit      atomic.Pointer[nativeWriteCall]
	activeAuthority   atomic.Pointer[authorityCall]
	mu                sync.Mutex
	record            Execution
	definition        Definition
	facts             taskapi.TaskFacts
	claims            taskapi.TaskClaims
	deliveries        taskapi.TaskDeliveries
	host              ExecutionHost
	ctx               context.Context
	cancel            context.CancelFunc
	done              chan struct{}
	refresh           chan struct{}
	refreshDone       chan struct{}
	preparationCancel context.CancelFunc
	refreshingReview  bool
	reviewWaiters     int
	technicalMu       sync.Mutex
	preparationDone   chan struct{}

	// Diagnostics only. Never authorizes a retry or extends a deadline.
	idleCodeStep    idleCodeStep
	idleCodeTurns   uint8
	deferredMergeID string // A completed background refresh yielded to the next merge window.
	handoffRetryID  string
	handoffRetryAt  time.Time
	// Only the immediately following turn can reuse a fresh source inspection.
	// Restored runners and retries always revalidate the original lifecycle.
	inspectedCompletionRevision uint64
	codeReadFailures            int       // Consecutive failed observations in the retained dispatcher.
	codeMaintenanceRetryAt      time.Time // Original-owner inspection backoff; never a write retry.
}

func (r *Runner) Lead() identity.MemberIdentity { return r.definition.Lead }

func (r *Runner) Worker() identity.MemberIdentity { return r.assignment.Worker }
func (r *Runner) publishAdmission() {
	if r.definition.CodePolicy != nil {
		r.publishCodeAdmission()
		return
	}
	r.admission.Store(&executionAdmission{coding: r.record.codingPhaseAllowed(), expires: r.record.ExpiresAt, observed: r.record.ObservedAt,
		reportable: r.record.canReport()})
}

func NewRunner(d Definition, e Execution, f taskapi.TaskFacts, c taskapi.TaskClaims, v taskapi.TaskDeliveries, h ExecutionHost) (*Runner, error) {
	if d.CodePolicy != nil {
		if h.Code == nil {
			return nil, codeapi.ErrUnsupported
		}
		if d.ManagedCommit {
			if _, ok := h.Code.Repository.(codeapi.Committer); !ok {
				return nil, codeapi.ErrUnsupported
			}
		}
		if err := d.CodePreflight(h.Code.Capabilities()).Check(); err != nil {
			return nil, err
		}
	}

	return newRunner(d, e, f, c, v, h)
}

// Construction after the public complete-workflow gate. Isolated step tests
// exercise the same Runner without registering a partial production workflow.
func newRunner(d Definition, e Execution, f taskapi.TaskFacts, c taskapi.TaskClaims, v taskapi.TaskDeliveries, h ExecutionHost) (*Runner, error) {
	code := d.CodePolicy != nil
	if d.Validate() != nil || e.ValidateFormat() != nil || e.validateCodePolicyFormat(d) != nil || e.StartID == "" || e.Assignment.Phase != "prepared" || e.Assignment.Worker.RoomIdentity != d.Lead.RoomIdentity || !slices.Contains(d.Tasks, e.Assignment.Task) || f == nil || (!code && (c == nil || v == nil || len(e.DeliverySubmissions) != 0 || e.CodePreparation != nil || len(e.CodePublications) != 0 || len(e.CodeReviews) != 0 || len(e.CodeMerges) != 0 || len(e.CodeTransitions) != 0 || e.CodeReviewObservation != nil || e.Authority != nil || e.CodeCompletion != nil || e.FinalAuthorization != nil)) || (code && (h.Code == nil || h.Code.Bindings != d.CodePolicy.Bindings || h.Code.Authority == nil || h.Code.Repository == nil)) || h.Save == nil || h.Handoff == nil || h.Start == nil || h.Settle == nil {
		return nil, taskapi.ErrInvalid
	}
	for _, s := range e.DeliverySubmissions {
		if s.Managed != nil && s.Managed.State == "prepared" && (!h.Code.PreparedIntegration || e.Assignment.Task != d.Integration) {
			return nil, codeapi.ErrConflict
		}
	}
	if e.ControlRevision == 0 {
		e.ControlRevision = 1
	}
	if e.LastProgressAt.IsZero() {
		e.LastProgressAt = e.UpdatedAt
		if e.LastProgressAt.IsZero() {
			e.LastProgressAt = time.Now().UTC()
		}
	}
	// A restored unresolved merge reserves the shared target before any runner
	// can admit a new write. Application restore must precede write admission.
	var retainedMerge *CodeMerge
	for i := range e.CodeMerges {
		m := e.CodeMerges[i]
		if !code || h.Code.Reviews == nil || h.Code.Merges == nil || m.Assignment != e.Assignment || m.Bindings != h.Code.Bindings || m.BindingID != h.Code.BindingID || !codeText(m.Request.RequestID) || m.Request.Strategy != codeapi.MergeCommit {
			return nil, codeapi.ErrConflict
		}
		if m.unresolved() {
			if retainedMerge != nil {
				return nil, codeapi.ErrConflict
			}
			retainedMerge = &e.CodeMerges[i]
		}
	}
	if retainedMerge != nil && !h.Code.Merges.reserve(*retainedMerge) {
		return nil, codeapi.ErrConflict
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{assignment: e.Assignment, definition: d, record: e, facts: f, claims: c, deliveries: v, host: h, ctx: ctx, cancel: cancel, done: make(chan struct{}), refresh: make(chan struct{}, 1), refreshDone: make(chan struct{})}
	if e.CodeCompletion != nil && !r.completionMatches(e.CodeCompletion) {
		cancel()
		return nil, codeapi.ErrConflict
	}
	// Restored records never open admission before reconciliation.
	r.admission.Store(&executionAdmission{})
	go r.maintain()
	if h.SharedFacts {
		close(r.refreshDone)
	} else {
		go r.refreshFacts()
	}
	return r, nil
}
func (r *Runner) save() error {
	return r.saveVersion(true)
}

// Only successful refreshes of unchanged business facts, or the locked pending
// renewal intent, may preserve the revision. They remain durable and update live
// admission. Failures, controls and business writes still use save.
func (r *Runner) saveFreshness() error {
	return r.saveVersion(false)
}

func (r *Runner) saveVersion(advance bool) error {
	if err := r.record.ValidateFormat(); err != nil {
		r.publishAdmission()
		return err
	}
	if advance {
		r.record.Revision++
	}
	r.record.UpdatedAt = time.Now().UTC()
	if e := r.host.Save(r.record); e != nil {
		if !advance {
			r.record.Revision++
		}
		r.record.Phase = "blocked"
		r.record.Error = "execution_persistence_unavailable"
		r.publishAdmission()
		return e
	}
	r.publishAdmission()
	return nil
}
func (r *Runner) Snapshot() Execution {
	r.mu.Lock()
	defer r.mu.Unlock()
	return cloneExecution(r.record)
}

// codeInspection serializes native calls. Room progress may read a persisted
// snapshot under the manager lock, so it must not take Runner.mu here.
type nativeWriteCall struct {
	id       string
	revision uint64
	ctx      context.Context
}

type authorityCall struct {
	nativeWriteCall
	action string
}

// PendingActionUnresolved is for status and progress only. A live heartbeat
// does not replace the underlying business step or change write admission.
func (e Execution) PendingActionUnresolved() bool {
	return e.PendingID != "" && !e.liveAuthority
}

// ForDisplay annotates only matching live writes. Snapshots used
// for admission, restart and reconciliation retain conservative pending semantics.
func (r *Runner) ForDisplay(e Execution) Execution {
	e.liveFinishID, e.liveReviewID, e.liveCommitID, e.liveAuthority = "", "", "", false
	if e.Assignment != r.assignment || r.closed.Load() || r.externallyPaused.Load() || e.Paused || e.StopRequested || e.ControlPending != "" {
		return e
	}
	if call := r.activeAuthority.Load(); call != nil && call.id == e.PendingID && call.action == e.PendingAction &&
		call.revision == e.Revision && call.ctx.Err() == nil && e.RenewalFailure == nil && e.Error == "" {
		e.liveAuthority = true
	}
	if call := r.activeCommit.Load(); call != nil && call.revision == e.Revision && call.ctx.Err() == nil && e.pendingCommit() && e.activeDeliverySubmission().Managed.ID == call.id {
		e.liveCommitID = call.id
	}
	if call := r.activeReview.Load(); call != nil && call.revision == e.Revision && call.ctx.Err() == nil && len(e.CodeReviews) > 0 {
		v := e.CodeReviews[len(e.CodeReviews)-1]
		if v.State == "pending" && v.Request.Existing == nil && v.Request.RequestID == call.id && v.Assignment == e.Assignment && v.Failure == nil {
			e.liveReviewID = call.id
		}
	}
	call := r.activeFinish.Load()
	if call == nil || call.id != e.FinishID || call.revision != e.Revision || call.ctx.Err() != nil {
		return e
	}
	f := e.FinishReceipts[call.id]
	hostWrite := f.Basis.Actor == "service" || (f.Basis.Kind == "automatic" && f.Basis.Actor == "policy")
	if hostWrite && f.NativeStarted && !f.Done && !f.Superseded {
		e.liveFinishID = call.id
	}
	return e
}

func cloneExecution(e Execution) Execution {
	b, _ := json.Marshal(e)
	var c Execution
	_ = json.Unmarshal(b, &c)
	if c.Authority != nil && e.Authority != nil {
		c.Authority.ClaimRef = e.Authority.ClaimRef
	}
	return c
}
func (e Execution) View() ExecutionView {
	e = cloneExecution(e)
	revision := e.ControlRevision
	if revision == 0 {
		revision = 1
	}
	acceptanceID := ""
	if a := e.currentAcceptance(); a != nil {
		acceptanceID = a.ID
	}
	accepted := e.acceptanceAllows(acceptanceID, taskapi.CloseCompleted)
	if e.CodePreparation == nil && len(e.Acceptances) == 0 && e.BusinessCompleted() && e.AcceptedBy != "" && e.Delivery != nil && len(e.Delivery.Unverified) == 0 {
		accepted = true
	}
	return ExecutionView{ManagedCommit: e.ManagedCommit, HandoffEvidence: e.handoffEvidence(time.Now()), DeliverySubmissions: e.submissionViews(), OperationNotices: e.OperationNotices, ScopeFailure: e.scopeFailureView(), AcquireFailure: e.AcquireFailure, RecoveryFailure: e.RecoveryFailure, CodeCompletion: e.completionView(), FinalAuthorization: e.FinalAuthorization, MergeCheck: e.currentMergeCheck(), CodeMerges: e.mergeViews(), CodeReviewObservation: e.CodeReviewObservation, CodeTransitions: e.transitionViews(), CodeReviews: e.reviewViews(), Publications: e.publicationViews(), CodePreparation: e.preparationView(), DeliveryAccepted: accepted, CurrentAcceptanceID: acceptanceID, DeliveryID: e.DeliveryID, DeliveryDigest: DeliveryDigest(e.Assignment.Task, e.Delivery), DeliveryVersions: e.deliveryVersions(), Acceptances: e.Acceptances, TechnicalRequests: e.TechnicalRequests, TechnicalID: e.TechnicalID, FinishReceipts: e.FinishReceipts, RenewalFailure: e.RenewalFailure, LastProgressAt: e.LastProgressAt, ProgressEpoch: e.ProgressEpoch, ConstraintRevision: e.ConstraintRevision, ControlRevision: revision, Paused: e.Paused, LocalSettled: e.LocalSettled, Baseline: e.Baseline, Dependencies: e.Dependencies, Assignment: e.Assignment, Revision: e.Revision, Phase: e.Phase, ExpiresAt: e.ExpiresAt, ObservedAt: e.ObservedAt, Checkpoint: e.Checkpoint, Delivery: e.Delivery, Verification: e.Verification, AcceptedBy: e.AcceptedBy, Error: e.Error, HandoffSeq: e.HandoffSeq, Turn: e.Turn, WorkID: e.WorkID, Waiting: e.Waiting}
}
func (r *Runner) LeadAdmitted() bool { return !r.externallyPaused.Load() }

// Reporting a saved delivery or a blocked execution grants no model execution
// or native mutation permission. The host still checks exact member/target IDs.
func (r *Runner) CanReport() bool {
	a := r.admission.Load()
	return !r.externallyPaused.Load() && a != nil && a.reportable
}
func (r *Runner) Freeze(v bool) { r.externallyPaused.Store(v) }

// CheckWorkerAdmission waits only for live heartbeats. Another heartbeat
// may have started before the waiter runs. A completed intent still present
// after its handler returned is unresolved and must never grant execution.
func (r *Runner) CheckWorkerAdmission(ctx context.Context) error {
	var waited <-chan struct{}
	for {
		a := r.admission.Load()
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.externallyPaused.Load() {
			return errors.New("collaboration paused")
		}
		if a != nil && a.maintenanceDone != nil && a.maintenanceDone != waited {
			waited = a.maintenanceDone
			select {
			case <-waited:
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		now := time.Now()
		if a.allowsCoding(now) {
			return nil
		}
		switch {
		case a != nil && a.maintenanceDone != nil:
			return errors.New("heartbeat unresolved")
		case a != nil && a.code && !a.grantUntil.IsZero() && !now.Before(a.grantUntil):
			return errors.New("execution grant expired")
		default:
			return errors.New("execution authorization unavailable")
		}
	}
}

func (r *Runner) Admitted() bool {
	if r.externallyPaused.Load() {
		return false
	}
	return r.admission.Load().allowsCoding(time.Now())
}

// ScopeCheck uses native ready before acquisition and fresh dependency facts
// after acquisition/at delivery. It does not invent a local readiness graph.
func ScopeCheck(d Definition, task taskapi.TaskRef, o taskapi.Observation) (taskapi.Task, error) {
	if o.Root != d.Root || o.Truncated || o.ObservedAt.IsZero() || time.Since(o.ObservedAt) > 60*time.Second || len(o.Tasks) != len(d.Tasks) {
		return taskapi.Task{}, taskapi.ErrUnavailable
	}
	seen := map[taskapi.TaskRef]bool{}
	var selected taskapi.Task
	for _, t := range o.Tasks {
		if !slices.Contains(d.Tasks, t.Ref) || seen[t.Ref] {
			return selected, taskapi.ErrConflict
		}
		seen[t.Ref] = true
		if t.Ref == task {
			selected = t
		}
	}
	if selected.Ref != task || selected.State != taskapi.Open || selected.Kind == "epic" || selected.Handoff != nil {
		return selected, taskapi.ErrConflict
	}
	for _, t := range o.Tasks {
		if t.Parent != nil && *t.Parent == task {
			return selected, taskapi.ErrConflict
		}
	}
	for _, rel := range selected.Relations {
		if rel.Target == nil || rel.UnresolvedTargetID != "" {
			return selected, taskapi.ErrUnavailable
		}
		switch rel.Kind {
		case "blocked_by":
			if rel.State != taskapi.Completed {
				return selected, taskapi.ErrConflict
			}
		case "blocks", "related":
		default:
			return selected, taskapi.ErrUnsupported
		}
	}
	return selected, nil
}

func dependencySetMatches(t taskapi.Task, versions []taskapi.DependencyVersion) bool {
	if len(versions) > 32 {
		return false
	}
	seen := map[taskapi.TaskRef]bool{}
	for _, v := range versions {
		if seen[v.Task] || v.Commit == "" || v.Commit == "HEAD" {
			return false
		}
		seen[v.Task] = true
	}
	count := 0
	for _, rel := range t.Relations {
		if rel.Kind == "blocked_by" {
			if rel.Target == nil || !seen[*rel.Target] || rel.State != taskapi.Completed {
				return false
			}
			count++
		}
	}
	return count == len(versions)
}
func (r *Runner) checkDependencies(ctx context.Context, t taskapi.Task, versions []taskapi.DependencyVersion) error {
	if !dependencySetMatches(t, versions) {
		return taskapi.ErrInvalid
	}
	for _, v := range versions {
		if e := r.deliveries.VerifyVersion(ctx, v.Task, v.Commit); e != nil {
			return e
		}
	}
	return nil
}
func (r *Runner) Begin(ctx context.Context) error {
	if r.definition.CodePolicy != nil {
		return r.beginCode(ctx)
	}
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.record.Phase != "reserved" {
		return taskapi.ErrConflict
	}
	o, e := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if e != nil {
		return e
	}
	task, e := ScopeCheck(r.definition, r.assignment.Task, o)
	if e != nil {
		return e
	}
	if e = r.checkDependencies(ctx, task, r.record.Dependencies); e != nil {
		return e
	}
	if e = r.deliveries.VerifyVersion(ctx, task.Ref, r.record.Baseline); e != nil {
		return e
	}
	ready, e := r.facts.Ready(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if e != nil {
		return e
	}
	if ready.Root != r.definition.Root || ready.Truncated || ready.ObservedAt.IsZero() || !slices.ContainsFunc(ready.Tasks, func(t taskapi.Task) bool {
		return t.Ref == r.assignment.Task && t.State == taskapi.Open && !t.Claimed && t.Handoff == nil
	}) {
		return taskapi.ErrConflict
	}
	if r.host.CheckStart != nil {
		if e = r.host.CheckStart(""); e != nil {
			return e
		}
	}
	r.record.ObservedAt = o.ObservedAt
	r.record.Phase = "claiming"
	r.record.PendingID = r.record.StartID
	r.record.PendingAction = "acquire"
	if e = r.save(); e != nil {
		return e
	}
	c, e := r.claims.Acquire(ctx, taskapi.AcquireRequest{Task: r.assignment.Task, RequestID: taskapi.RequestID(r.record.StartID), AgentLabel: "TeamX assignment " + r.assignment.ID})
	if e != nil {
		r.record.Phase = "claim_unknown"
		if errors.Is(e, taskapi.ErrConflict) || errors.Is(e, taskapi.ErrPermissionDenied) {
			r.record.Phase = "rejected"
		}
		r.record.Error = e.Error()
		_ = r.save()
		return e
	}
	if c.Task != r.assignment.Task || c.Ownership != taskapi.Owned || c.ClaimRef == "" || !legacyClaimUsable(c.ExpiresAt, time.Now()) {
		r.record.Phase = "claim_unknown"
		_ = r.save()
		return taskapi.ErrOutcomeUnknown
	}
	r.record.Claim, r.record.ExpiresAt = c.ClaimRef, c.ExpiresAt
	r.maintenanceReady.Store(true)
	r.record.Phase = "handing_off"
	r.record.PendingID, r.record.PendingAction = "", ""
	if e = r.save(); e != nil {
		return e
	}
	// Start maintenance as soon as a durable private handle exists, independently
	// of scope reads, handoff publication, and the model's turn lifetime.
	o, e = r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if e == nil {
		task, e = ScopeCheck(r.definition, r.assignment.Task, o)
		if e == nil && !dependencySetMatches(task, r.record.Dependencies) {
			e = taskapi.ErrConflict
		}
	}
	if e != nil {
		r.record.Phase = "blocked"
		r.record.Error = "handoff_scope_changed"
		_ = r.save()
		return e
	}
	owned, e := r.claims.Inspect(ctx, taskapi.InspectRequest{Task: task.Ref, ClaimRef: r.record.Claim})
	if e != nil || owned.Task != r.assignment.Task || owned.ObservedAt.IsZero() || time.Since(owned.ObservedAt) > time.Minute || owned.Ownership != taskapi.Owned || !legacyClaimUsable(owned.ExpiresAt, time.Now()) {
		r.record.Phase = "blocked"
		_ = r.save()
		return taskapi.ErrOwnershipLost
	}
	if r.host.CheckStart != nil {
		if e = r.host.CheckStart(""); e != nil {
			return e
		}
	}
	r.record.ExpiresAt = owned.ExpiresAt
	r.record.ObservedAt = o.ObservedAt
	r.record.HandoffText = r.handoffText(task)
	if r.record.ConstraintRevision > 0 {
		r.record.HandoffText += fmt.Sprintf("\nSupplemental constraints revision %d (does not grant permissions):\n%s", r.record.ConstraintRevision, r.record.Constraints)
	}
	if e = r.save(); e != nil {
		return e
	}
	seq, e := r.host.Handoff(ctx, r.record)
	if e != nil {
		return e
	}
	r.record.HandoffSeq = seq
	r.record.Phase = "running"
	if e = r.save(); e != nil {
		return e
	}
	r.mu.Unlock()
	e = r.host.Start(ctx)
	r.mu.Lock()
	return e
}

// The lease ticker never waits for the scope-refresh worker. Both are owned
// by one Runner, are bounded and joined before its private Store is released.
func (r *Runner) maintain() {
	defer close(r.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			if r.definition.CodePolicy != nil {
				r.maintainCode(r.ctx)
				r.pauseBlockedCode(r.ctx)
				continue
			}
			r.mu.Lock()
			if !r.maintenanceReady.Load() || !r.record.needsClaimMaintenance() {
				r.mu.Unlock()
				continue
			}
			var attention *Execution
			if legacyRenewalDue(r.record.ExpiresAt, time.Now()) && r.record.PendingID == "" {
				if r.renewLease(r.ctx) {
					v := cloneExecution(r.record)
					attention = &v
				}
			}
			blocked := r.record.Phase == "blocked" || !legacyClaimUsable(r.record.ExpiresAt, time.Now())
			if !legacyClaimUsable(r.record.ExpiresAt, time.Now()) && r.record.Phase != "blocked" {
				r.record.Phase = "blocked"
				r.record.Error = "lease_expired_or_unverified"
				_ = r.save()
			}
			r.mu.Unlock()
			if attention != nil && r.host.Attention != nil {
				_ = r.host.Attention(r.ctx, *attention)
			}
			if !blocked {
				use, cancel := context.WithTimeout(r.ctx, 15*time.Second)
				_ = r.resumeTechnical(use)
				cancel()
			}
			if blocked {
				// A completed operator continue must not be followed by a stale
				// maintenance pause computed before its read-only reconciliation.
				if !r.controlMu.TryLock() {
					continue
				}
				r.mu.Lock()
				stillBlocked := r.record.legacyClaimActive() && (r.record.Phase == "blocked" || !legacyClaimUsable(r.record.ExpiresAt, time.Now()))
				r.mu.Unlock()
				if !stillBlocked {
					r.controlMu.Unlock()
					continue
				}
				ctx, cancel := context.WithTimeout(r.ctx, 15*time.Second)
				if r.host.Pause != nil {
					_ = r.host.Pause(ctx)
				} else {
					_ = r.host.Settle(ctx)
				}
				cancel()
				r.controlMu.Unlock()
			}
		}
	}
}

// Called with mu held. A pending renewal is never replayed: reconciliation
// must inspect the original private claim before another mutation is admitted.
func (r *Runner) renewLease(ctx context.Context) bool {
	previouslyUsable := legacyClaimUsable(r.record.ExpiresAt, time.Now()) && r.record.RenewalFailure == nil
	r.record.PendingID = "renew-" + r.record.UpdatedAt.Format("20060102T150405.000000000")
	r.record.PendingAction = "renew"
	if r.saveFreshness() != nil {
		return false
	}
	c, err := r.claims.Renew(ctx, taskapi.RenewRequest{Task: r.assignment.Task, RequestID: taskapi.RequestID(r.record.PendingID), ClaimRef: r.record.Claim, Checkpoint: r.record.Checkpoint})
	if err == nil && c.Ownership == taskapi.Owned && c.Task == r.assignment.Task && c.ClaimRef == r.record.Claim && !c.ObservedAt.IsZero() && time.Since(c.ObservedAt) < time.Minute && legacyClaimUsable(c.ExpiresAt, time.Now()) {
		r.record.ExpiresAt = c.ExpiresAt
		r.record.PendingID, r.record.PendingAction = "", ""
		r.record.RenewalFailure = nil
		if previouslyUsable {
			_ = r.saveFreshness()
		} else {
			_ = r.save()
		}
		return false
	}
	reason := "invalid_response"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		reason = "timeout"
	case errors.Is(err, context.Canceled):
		reason = "cancelled"
	case errors.Is(err, taskapi.ErrPermissionDenied):
		reason = "permission_denied"
	case errors.Is(err, taskapi.ErrOwnershipLost), err == nil && c.Task == r.assignment.Task && (c.Ownership == taskapi.Lost || c.Ownership == taskapi.Released):
		reason = "ownership_lost"
	case errors.Is(err, taskapi.ErrInvalidResponse):
		reason = "invalid_response"
	case errors.Is(err, taskapi.ErrInvalid):
		reason = "invalid_request"
	case errors.Is(err, taskapi.ErrConflict):
		reason = "conflict"
	case errors.Is(err, taskapi.ErrOutcomeUnknown):
		reason = "outcome_unknown"
	case err != nil:
		reason = "unavailable"
	}
	r.record.Phase = "blocked"
	r.record.Error = "lease_renewal_requires_reconciliation"
	r.record.RenewalFailure = &RenewalFailure{Reason: reason, ObservedAt: time.Now().UTC(), OutcomeUnknown: errors.Is(err, taskapi.ErrOutcomeUnknown) || reason == "invalid_response" || reason == "unavailable" || reason == "timeout" || reason == "cancelled"}
	return r.save() == nil
}
func (r *Runner) refreshFacts() {
	defer close(r.refreshDone)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
		case <-r.refresh:
		}
		o, e := r.facts.ReadScope(r.ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
		r.RefreshObservation(r.ctx, o, e)
	}
}

// RefreshObservation consumes one Room-owned scope observation. Lease renewal
// remains independent, and each private claim is inspected through its owner.
func (r *Runner) RefreshObservation(ctx context.Context, o taskapi.Observation, e error) {
	if r.definition.CodePolicy != nil {
		r.refreshCodeFacts(ctx, o, e)
		return
	}
	r.mu.Lock()
	ref := r.record.Claim
	skip := !r.maintenanceReady.Load() || !r.record.needsClaimObservation()
	r.mu.Unlock()
	if skip {
		return
	}
	_ = r.CheckProgress(ctx, time.Now().UTC())
	if r.host.Coordinate != nil {
		_ = r.host.Coordinate(ctx)
	}
	var owned taskapi.ClaimResult
	if e == nil {
		owned, e = r.claims.Inspect(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: ref})
		if e == nil && (owned.Ownership != taskapi.Owned || !legacyClaimUsable(owned.ExpiresAt, time.Now())) {
			e = taskapi.ErrOwnershipLost
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.record.canRefreshTaskFacts() {
		if e == nil {
			task, check := ScopeCheck(r.definition, r.assignment.Task, o)
			e = check
			if e == nil && !dependencySetMatches(task, r.record.Dependencies) {
				e = taskapi.ErrConflict
			}
		}
		if e == nil {
			r.record.ObservedAt = o.ObservedAt
			r.record.ExpiresAt = owned.ExpiresAt
			_ = r.saveFreshness()
		} else {
			r.record.Phase = "blocked"
			r.record.Error = "task_facts_require_reconciliation"
			_ = r.save()
		}
	}
}

// TurnIsolated runs only after the original callbacks have joined and the
// device has quarantined its workspace. Keep all business receipts pending.
func (r *Runner) TurnIsolated(turn uint64, workID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if turn < r.record.Turn || r.record.CodingEnded() {
		return
	}
	r.record.Turn, r.record.WorkID = turn, workID
	if !r.record.Paused {
		r.record.ControlRevision++
	}
	r.record.Paused, r.record.LocalSettled = true, true
	if r.record.Phase == "running" && !r.record.submissionOwnsCoding() {
		r.record.Phase = "needs_attention"
	}
	if r.save() == nil && r.record.Phase == "needs_attention" && r.host.Attention != nil {
		_ = r.host.Attention(r.ctx, r.record)
	}
}

func (r *Runner) TurnFinished(turn uint64, workID string, retryPending bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if turn < r.record.Turn || r.record.CodingEnded() {
		return
	}
	r.record.Turn, r.record.WorkID = turn, workID
	// The input scheduler still owns the next attempt. Preserve its WorkID
	// without asking the Lead to intervene during bounded backoff.
	if retryPending || r.record.submissionOwnsCoding() || r.record.Phase != "running" && r.record.Phase != "waiting" {
		_ = r.save()
		return
	}
	if r.record.Waiting == "" {
		r.record.Phase = "needs_attention"
	} else {
		r.record.Phase = "waiting"
	}
	if r.save() == nil && r.record.Phase == "needs_attention" && r.host.Attention != nil {
		_ = r.host.Attention(r.ctx, r.record)
	}
}
func (r *Runner) Progress(ctx context.Context, id string, p taskapi.Checkpoint, waiting string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.record.ProgressReceipts[id]; ok {
		if old.Checkpoint == p && old.Waiting == waiting {
			return nil
		}
		return taskapi.ErrConflict
	}
	if !r.active() || id == "" {
		return taskapi.ErrInvalid
	}
	invalid := func(field, hint string) error {
		return rejected(taskapi.ErrInvalid, "checkpoint_invalid", field, hint, id)
	}
	switch {
	case len(p.Progress) > 8192:
		return invalid("checkpoint.progress", "Limit progress to 8192 bytes and remove any NUL characters.")
	case len(waiting) > 4096 || strings.ContainsRune(waiting, 0):
		return invalid("waiting", "Limit the waiting reason to 4096 bytes and remove any NUL characters.")
	case len(p.Branch) > 1024 || strings.ContainsRune(p.Branch, 0):
		return invalid("checkpoint.branch", "Use a branch of at most 1024 bytes without NUL characters, or omit both branch and commit.")
	case len(p.Commit) > 256 || strings.ContainsRune(p.Commit, 0):
		return invalid("checkpoint.commit", "Use an exact commit of at most 256 bytes without NUL characters, or omit both branch and commit.")
	}
	if r.record.idUsed(id) {
		return taskapi.ErrConflict
	}
	if len(r.record.ProgressReceipts) >= 256 {
		return taskapi.ErrUnavailable
	}
	switch {
	case p.Stage != "" && !slices.Contains([]string{"plan", "impl", "test", "review", "blocked"}, p.Stage):
		return invalid("checkpoint.stage", "Use plan, impl, test, review or blocked, or omit stage.")
	case p.Commit == "HEAD":
		return invalid("checkpoint.commit", "Replace HEAD with an exact commit and include its branch, or omit both branch and commit.")
	case p.Branch != "" && p.Commit == "":
		return invalid("checkpoint.commit", "Supply the exact commit for this branch (never HEAD), or omit both branch and commit.")
	case p.Branch == "" && p.Commit != "":
		return invalid("checkpoint.branch", "Supply the branch for this exact commit, or omit both branch and commit.")
	case strings.ContainsRune(p.Progress, 0):
		return invalid("checkpoint.progress", "Remove NUL characters from progress.")
	}
	// Checkpoints are local facts; the next heartbeat carries only their latest
	// content. An unchanged heartbeat never manufactures business progress.
	if r.record.Checkpoint != p || r.record.Waiting != waiting {
		r.record.LastProgressAt = time.Now().UTC()
		r.record.ProgressEpoch++
		r.record.ProgressAlerted = false
		r.record.ProgressAlertPending = false
	}
	r.record.Checkpoint = p
	r.record.Waiting = waiting
	if r.record.ProgressReceipts == nil {
		r.record.ProgressReceipts = map[string]ProgressReceipt{}
	}
	r.record.ProgressReceipts[id] = ProgressReceipt{p, waiting}
	if waiting != "" && !r.record.ProgressAlerted {
		r.record.ProgressAlertPending = true
	}
	if err := r.save(); err != nil {
		return err
	}
	if r.record.ProgressAlertPending && r.host.Attention != nil {
		if err := r.host.Attention(ctx, r.record); err != nil {
			return err
		}
		r.record.ProgressAlertPending = false
		r.record.ProgressAlerted = true
		return r.save()
	}
	return nil
}
func (r *Runner) active() bool {
	return !r.externallyPaused.Load() && r.record.acceptsBusinessUpdates()
}

// Optional empty arrays have the same contract as omitted arrays, including
// after omitempty persistence and replay of an original delivery request.
func canonicalDelivery(d taskapi.Delivery) taskapi.Delivery {
	if len(d.AuthorChecks) == 0 {
		d.AuthorChecks = nil
	}
	if len(d.Notes) == 0 {
		d.Notes = nil
	}
	if len(d.Dependencies) == 0 {
		d.Dependencies = nil
	}
	if len(d.Unverified) == 0 {
		d.Unverified = nil
	}
	return d
}

func (r *Runner) Deliver(ctx context.Context, id string, d taskapi.Delivery) error {
	return r.DeliverRevision(ctx, id, "", 0, "", d)
}

// Finish applies the current saved technical conclusion through the original
// native transition and physical settlement owner. The authenticated host binds
// the reviewer; neither the conclusion nor completion grants tool permissions.
func (r *Runner) Finish(ctx context.Context, id, by string, action taskapi.Action, refs ...string) (err error) {
	if r.definition.CodePolicy != nil {
		// A caller identity cannot stand in for the reviewed service executor.
		if r.definition.serviceReviewedTask(r.assignment.Task) {
			return rejected(taskapi.ErrConflict, ReasonOperationConflict, "action", "The service owns handoff and completion for this Assignment. Check the original finish_receipts and code_completion in status. Do not submit another finish.", id)
		}
		if action == taskapi.CloseCompleted {
			return r.finishCode(ctx, id, by, refs...)
		}
		return r.submitCode(ctx, id, by, action, refs...)
	}
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()

	deliveryID, acceptanceID := "", ""
	if len(refs) == 2 {
		deliveryID, acceptanceID = refs[0], refs[1]
	}
	old, exists := r.record.FinishReceipts[id]
	sameReceipt := exists && old.By == by && old.Action == action && old.DeliveryID == deliveryID && old.AcceptanceID == acceptanceID
	if sameReceipt && old.Superseded {
		r.mu.Unlock()
		return ErrSuperseded
	}
	if sameReceipt && old.Done {
		r.mu.Unlock()
		return nil
	}
	if r.record.PendingID != "" || r.record.Phase == "outcome_unknown" {
		err := r.technicalSafety(id)
		// Preserve the original sentinel: only the same saved finish's
		// pending-native continuation returned ErrOutcomeUnknown. New intents
		// remain conflicts, with the same precise unknown outcome diagnostic.
		if sameReceipt && r.record.FinishID == id && r.record.AcceptedBy == by && r.record.FinishAction == action && !r.record.CodingEnded() && r.record.PendingID != "" {
			err.(*Diagnostic).Cause = taskapi.ErrOutcomeUnknown
		}
		r.mu.Unlock()
		return err
	}
	if exists && !sameReceipt {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	if e := r.technicalSafety(id); e != nil {
		r.mu.Unlock()
		return e
	}
	retry := r.record.FinishID != ""
	if retry {
		if r.record.FinishID != id || r.record.AcceptedBy != by || r.record.FinishAction != action {
			err := &Diagnostic{Cause: taskapi.ErrConflict, Reason: ReasonOperationConflict, Field: "operation_id", OperationID: r.record.FinishID, Outcome: "attempt_saved", Hint: "A finish intent is already saved. Read its original receipt and preserve that ID/body; do not create another close attempt."}
			r.mu.Unlock()
			return err
		}
		if r.record.CodingEnded() {
			r.mu.Unlock()
			return nil
		}
		if r.record.PendingID != "" {
			r.mu.Unlock()
			return taskapi.ErrOutcomeUnknown
		}
	}
	if (r.record.Phase != "delivery_ready" && !(retry && r.record.Phase == "finalizing")) || id == "" || by == "" ||
		(action != taskapi.CloseCompleted && action != taskapi.Submit) {
		r.mu.Unlock()
		return rejected(taskapi.ErrConflict, ReasonExecutionUnavailable, "assignment_id", "Read exact Assignment status and original receipts; this phase/action cannot finish. Do not infer an ownership conflict or request reconcile without an unknown write.", id)
	}
	if r.record.Delivery == nil || deliveryID != r.record.DeliveryID {
		r.mu.Unlock()
		return rejected(taskapi.ErrConflict, ReasonDeliveryMismatch, "delivery_id", acceptanceNext, id)
	}
	if e := r.record.requireAcceptance(acceptanceID, action, id); e != nil {
		r.mu.Unlock()
		return e
	}
	d := *r.record.Delivery
	if action == taskapi.CloseCompleted && d.ReviewID != "" || action == taskapi.Submit && d.ReviewID == "" {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	before := cloneExecution(r.record)
	if !retry {
		if r.record.idUsed(id) {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		if len(r.record.FinishReceipts) >= 64 {
			r.mu.Unlock()
			return ErrCapacity
		}
		if r.record.FinishReceipts == nil {
			r.record.FinishReceipts = map[string]FinishReceipt{}
		}
		r.record.FinishReceipts[id] = FinishReceipt{By: by, Action: action, DeliveryID: deliveryID, AcceptanceID: acceptanceID}
	}
	attempt := r.record.FinishReceipts[id]
	attempt.FailureStage = ""
	r.record.FinishReceipts[id] = attempt
	r.record.FinishID = id
	r.record.FinishAction = action
	r.record.AcceptedBy = by
	r.record.Phase = "finalizing"
	r.record.LocalSettled = false
	if err := executionCapacity(r.record); err != nil {
		r.record = before
		r.mu.Unlock()
		return err
	}
	e := r.save()
	r.mu.Unlock()
	if e != nil {
		return e
	}
	stage := "settlement"
	defer func() {
		if err != nil {
			r.mu.Lock()
			attempt := r.record.FinishReceipts[id]
			attempt.FailureStage = stage
			r.record.FinishReceipts[id] = attempt
			_ = r.save()
			outcome, reason, hint := "attempt_saved", "finish_prewrite_failed", "The original local finish attempt is saved; native writing has not started. Read status.finish_receipts failure_stage/native_started and preserve the original ID/body. Retry that intent, or explicitly request technical work after physical settlement. Do not label the whole request not_applied."
			if attempt.NativeStarted {
				outcome, reason, hint = "unknown", ReasonNativeUnknown, "A native write may have started. Read the original finish receipt; only the operator may reconcile this intent. Never replay close or change IDs to probe."
			}
			err = &Diagnostic{Cause: err, Reason: reason, Outcome: outcome, OperationID: id, Field: "operation_id", Hint: hint}
			r.mu.Unlock()
		}
	}()
	// Do not hold the state lock while joining the member: its turn-finished
	// callback and original input owner may still need to save their evidence.
	if e = r.host.Settle(ctx); e != nil {
		return e
	}
	r.mu.Lock()
	r.record.LocalSettled = true
	e = r.save()
	r.mu.Unlock()
	if e != nil {
		return e
	}
	stage = "scope"
	o, e := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if e != nil {
		return e
	}
	task, e := ScopeCheck(r.definition, r.assignment.Task, o)
	if e != nil {
		return e
	}
	if task.AwaitingIndependentReview && action == taskapi.CloseCompleted {
		return taskapi.ErrConflict
	}
	if e = r.checkDependencies(ctx, task, d.Dependencies); e != nil {
		return e
	}
	for _, rel := range task.Relations {
		if rel.Kind == "blocked_by" && !slices.ContainsFunc(d.Dependencies, func(v taskapi.DependencyVersion) bool {
			return v.Task == *rel.Target && v.Commit != "" && v.Commit != "HEAD"
		}) {
			return taskapi.ErrInvalid
		}
	}
	stage = "version_verification"
	verification, e := r.deliveries.VerifyDelivery(ctx, task.Ref, d)
	if e != nil {
		return e
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if verification.Base != d.Base || verification.Commit != d.Commit || verification.ObservedAt.IsZero() ||
		(action == taskapi.Submit && (verification.Review == nil || verification.Review.ReviewID != d.ReviewID || verification.Review.Revision <= 0 || verification.Review.Head != d.Commit)) {
		return taskapi.ErrInvalidResponse
	}
	r.record.LocalSettled = true
	r.record.Verification = &verification
	stage = "claim_inspection"
	owned, e := r.claims.Inspect(ctx, taskapi.InspectRequest{Task: task.Ref, ClaimRef: r.record.Claim})
	if e != nil || owned.Task != task.Ref || owned.ObservedAt.IsZero() || time.Since(owned.ObservedAt) > time.Minute || owned.Ownership != taskapi.Owned || !legacyClaimUsable(owned.ExpiresAt, time.Now()) {
		return taskapi.ErrOwnershipLost
	}
	if r.externallyPaused.Load() || r.record.Paused || r.record.StopRequested {
		return taskapi.ErrConflict
	}
	stage = "native_transition"
	attempt = r.record.FinishReceipts[id]
	attempt.NativeStarted = true
	r.record.FinishReceipts[id] = attempt
	r.record.PendingID = id
	r.record.PendingAction = string(action)
	if e = r.save(); e != nil {
		return e
	}
	result, e := r.claims.Transition(ctx, taskapi.TransitionRequest{Task: task.Ref, RequestID: taskapi.RequestID(id), ClaimRef: r.record.Claim, Action: action, ReviewID: d.ReviewID})
	if e != nil {
		r.record.Phase = "outcome_unknown"
		r.record.Error = e.Error()
		_ = r.save()
		return e
	}
	if action == taskapi.CloseCompleted && result.Task == task.Ref && result.Ownership == taskapi.Released && result.Fact != nil && result.Fact.Ref == task.Ref && result.Fact.State == taskapi.Completed && !result.Fact.Claimed && result.Fact.Handoff == nil {
		r.record.Phase = "completed"
	} else if action == taskapi.Submit && result.Task == task.Ref && result.Ownership == taskapi.Submitted && result.Fact != nil && result.Fact.Ref == task.Ref && result.Fact.Handoff != nil && result.Fact.Handoff.ReviewID == d.ReviewID && verification.Review != nil && result.Fact.Handoff.Head == verification.Commit && result.Fact.Handoff.Revision == verification.Review.Revision {
		r.record.Phase = "submitted"
	} else {
		r.record.Phase = "outcome_unknown"
		_ = r.save()
		return taskapi.ErrOutcomeUnknown
	}
	r.record.PendingID, r.record.PendingAction = "", ""
	r.record.Error = ""
	attempt = r.record.FinishReceipts[id]
	attempt.Done = true
	r.record.FinishReceipts[id] = attempt
	return r.save()
}
func (r *Runner) Stop(ctx context.Context, ids ...string) error {
	if r.definition.CodePolicy != nil {
		return r.stopCode(ctx, false, ids...)
	}
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()
	if len(ids) > 0 {
		if r.record.StopID != "" && r.record.StopID != ids[0] {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		r.record.StopID = ids[0]
	}
	r.record.StopRequested = true
	submission := r.record.Phase == "submitted" && len(ids) > 0
	if !r.record.legacyClaimActive() && !submission {
		r.mu.Unlock()
		if e := r.host.Settle(ctx); e != nil {
			return e
		}
		if e := r.closeWork(ctx, true); e != nil {
			return e
		}
		r.mu.Lock()
		r.record.LocalSettled = true
		e := r.save()
		r.mu.Unlock()
		return e
	}
	if r.record.Claim == "" && r.record.PendingID == "" {
		r.record.Phase = "released"
		r.record.LocalSettled = true
		e := r.save()
		r.mu.Unlock()
		return e
	}
	r.record.Paused = true
	r.record.Phase = "stopping"
	e := r.save()
	r.mu.Unlock()
	settleErr := r.host.Settle(ctx)
	if e != nil || settleErr != nil {
		return errors.Join(e, settleErr)
	}
	if e = r.closeWork(ctx, true); e != nil {
		return e
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.LocalSettled = true
	if !r.record.legacyClaimActive() {
		return r.save()
	}
	if r.record.Claim == "" {
		return taskapi.ErrOutcomeUnknown
	}
	if r.record.PendingID != "" && r.record.PendingAction != "renew" {
		return taskapi.ErrOutcomeUnknown
	}
	own, e := r.claims.Inspect(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.record.Claim})
	if e != nil {
		return e
	}
	if own.Task != r.assignment.Task || own.ObservedAt.IsZero() {
		return taskapi.ErrUnavailable
	}
	if own.Ownership == taskapi.Released {
		r.record.Phase = "released"
		r.record.PendingID, r.record.PendingAction = "", ""
		return r.save()
	}
	if own.Ownership != taskapi.Owned && !(submission && own.Ownership == taskapi.Submitted) {
		return taskapi.ErrOwnershipLost
	}
	if r.record.PendingAction == "renew" {
		r.record.PendingID, r.record.PendingAction = "", ""
		if e = r.save(); e != nil {
			return e
		}
	}
	r.record.PendingID = "release-" + r.record.StartID
	action := taskapi.Release
	if submission {
		action = taskapi.ReleaseSubmission
	}
	r.record.PendingAction = string(action)
	if e = r.save(); e != nil {
		return e
	}
	result, e := r.claims.Transition(ctx, taskapi.TransitionRequest{Task: r.assignment.Task, ClaimRef: r.record.Claim, RequestID: taskapi.RequestID(r.record.PendingID), Action: action})
	if e != nil {
		r.record.Phase = "outcome_unknown"
		r.record.Error = e.Error()
		_ = r.save()
		return e
	}
	if result.Ownership != taskapi.Released {
		return taskapi.ErrOutcomeUnknown
	}
	r.record.Phase = "released"
	r.record.PendingID, r.record.PendingAction = "", ""
	return r.save()
}
func (r *Runner) Close(ctx context.Context) error {
	if r.closed.Load() {
		return nil
	}
	// Stop joins the actual worker before release; renewal remains alive during
	// that join. Repeated Close never replays an uncertain native transition.
	var e error
	r.mu.Lock()
	settled := r.record.CanArchive()
	retain := r.record.Paused && r.record.StopID == "" && !r.record.StopRequested && r.record.Phase != "stopping" && r.record.PendingAction != string(taskapi.Release) && r.record.PendingAction != string(taskapi.ReleaseSubmission) && r.record.legacyClaimActive()
	r.mu.Unlock()
	if settled {
		// A durable terminal settlement may be restored after its member has
		// retired. Do not settle that absent actor again or rewrite the
		// business receipt. The original continuation owner still closes work.
		e = r.closeWork(ctx, false)
	} else if retain {
		r.controlMu.Lock()
		e = r.joinPreparation(ctx)
		if e == nil {
			e = r.host.Settle(ctx)
		}
		if e == nil {
			r.mu.Lock()
			r.record.LocalSettled = true
			e = r.save()
			r.mu.Unlock()
		}
		r.controlMu.Unlock()
	} else if r.definition.CodePolicy != nil {
		e = r.stopCode(ctx, true)
	} else {
		e = r.Stop(ctx)
	}
	// An unfinished close retains the original owner and lease maintenance.
	// Reconciliation must not resume a Runner whose renewer was already stopped.
	if e != nil {
		return e
	}
	r.cancel()
	for _, done := range []chan struct{}{r.done, r.refreshDone} {
		select {
		case <-done:
		case <-ctx.Done():
			return errors.Join(e, ctx.Err())
		}
	}
	if e == nil {
		r.closed.Store(true)
	}
	return e
}

func (r *Runner) handoffText(task taskapi.Task) string {
	data, _ := json.Marshal(struct {
		Assignment           Assignment
		Task                 taskapi.Task
		Baseline             string
		Dependencies         []taskapi.DependencyVersion
		Branches, Operations []string
	}{r.assignment, task, r.record.Baseline, r.record.Dependencies, r.definition.BranchScope, r.definition.OperationScope})
	return string(data)
}
