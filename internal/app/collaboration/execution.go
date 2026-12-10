package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

// Execution is one Assignment's durable responsibility, separate from its
// member transaction and from the original member/input execution records.
type Execution struct {
	StopRequested        bool // durable stop intent, including host shutdown without a public operation ID
	LastProgressAt       time.Time
	ProgressEpoch        uint64
	ProgressAlerted      bool
	ProgressAlertPending bool
	Constraints          string
	ConstraintRevision   uint64
	ControlRevision      uint64
	Initiator            string
	Paused               bool
	LocalSettled         bool
	ControlReceipts      map[string]ExecutionControlReceipt
	ControlPending       string
	Version              int
	Assignment           Assignment
	Baseline             string
	Dependencies         []taskapi.DependencyVersion
	StartID              string
	JournalRevision      uint64
	Revision             uint64
	Phase                string
	Claim                taskapi.ClaimRef
	ExpiresAt            time.Time
	UpdatedAt            time.Time
	ObservedAt           time.Time
	Checkpoint           taskapi.Checkpoint
	ProgressReceipts     map[string]ProgressReceipt
	PendingID            string
	PendingAction        string
	DeliveryID           string
	DeliveryAt           time.Time
	Delivery             *taskapi.Delivery
	Verification         *taskapi.DeliveryVerification
	AcceptedBy           string
	FinishID             string
	FinishAction         taskapi.Action
	StopID               string
	Error                string
	RenewalFailure       *RenewalFailure
	HandoffText          string
	HandoffSeq           uint64
	Turn                 uint64
	WorkID               string
	Waiting              string
}
type ExecutionControlReceipt struct {
	Action   string
	Revision uint64
	Done     bool
}
type ProgressReceipt struct {
	Checkpoint taskapi.Checkpoint
	Waiting    string
}

// Only bounded classifications are saved; native diagnostics can contain
// credentials and private claim handles and must never enter this projection.
type RenewalFailure struct {
	Reason         string    `json:"reason"`
	ObservedAt     time.Time `json:"observed_at"`
	OutcomeUnknown bool      `json:"outcome_unknown"`
}

type ExecutionView struct {
	RenewalFailure     *RenewalFailure               `json:"renewal_failure,omitempty"`
	LastProgressAt     time.Time                     `json:"last_progress_at"`
	ProgressEpoch      uint64                        `json:"progress_epoch"`
	ConstraintRevision uint64                        `json:"constraint_revision"`
	ControlRevision    uint64                        `json:"control_revision"`
	Paused             bool                          `json:"paused"`
	LocalSettled       bool                          `json:"local_settled"`
	Baseline           string                        `json:"baseline"`
	Dependencies       []taskapi.DependencyVersion   `json:"dependencies,omitempty"`
	Assignment         Assignment                    `json:"assignment"`
	Revision           uint64                        `json:"revision"`
	Phase              string                        `json:"phase"`
	ExpiresAt          time.Time                     `json:"expires_at,omitempty"`
	ObservedAt         time.Time                     `json:"observed_at,omitempty"`
	Checkpoint         taskapi.Checkpoint            `json:"checkpoint"`
	Delivery           *taskapi.Delivery             `json:"delivery,omitempty"`
	Verification       *taskapi.DeliveryVerification `json:"verification,omitempty"`
	AcceptedBy         string                        `json:"accepted_by,omitempty"`
	Error              string                        `json:"error,omitempty"`
	HandoffSeq         uint64                        `json:"handoff_seq,omitempty"`
	Turn               uint64                        `json:"turn,omitempty"`
	WorkID             string                        `json:"work_id,omitempty"`
	Waiting            string                        `json:"waiting,omitempty"`
}
type ExecutionHost struct {
	CheckStart    func() error
	SharedFacts   bool // Room owner refreshes the fixed scope once for all assignments.
	Coordinate    func(context.Context) error
	Save          func(Execution) error
	Handoff       func(context.Context, Execution) (uint64, error)
	Start         func(context.Context) error
	Pause         func(context.Context) error
	CheckRecovery func(context.Context) error
	CloseWork     func(context.Context) error
	Settle        func(context.Context) error // joins original Session/tools; cancellation alone is insufficient
	Attention     func(context.Context, Execution) error
	DeliveryReady func(context.Context, Execution) error
}
type Runner struct {
	closed           atomic.Bool
	controlMu        sync.Mutex
	maintenanceReady atomic.Bool
	externallyPaused atomic.Bool
	admission        atomic.Pointer[executionAdmission]
	mu               sync.Mutex
	record           Execution
	definition       Definition
	facts            taskapi.TaskFacts
	claims           taskapi.TaskClaims
	deliveries       taskapi.TaskDeliveries
	host             ExecutionHost
	ctx              context.Context
	cancel           context.CancelFunc
	done             chan struct{}
	refresh          chan struct{}
	refreshDone      chan struct{}
}
type executionAdmission struct {
	phase             string
	expires, observed time.Time
	reportable        bool
}

func (r *Runner) Lead() identity.MemberIdentity { return r.definition.Lead }

func (r *Runner) Worker() identity.MemberIdentity { return r.record.Assignment.Worker }
func (r *Runner) publishAdmission() {
	phase := r.record.Phase
	if r.record.Paused {
		phase = "paused"
	}
	r.admission.Store(&executionAdmission{phase: phase, expires: r.record.ExpiresAt, observed: r.record.ObservedAt,
		reportable: r.record.HandoffSeq != 0 && !r.record.Terminal() && !r.record.StopRequested && r.record.Phase != "stopping" && r.record.Phase != "finalizing"})
}

func NewRunner(d Definition, e Execution, f taskapi.TaskFacts, c taskapi.TaskClaims, v taskapi.TaskDeliveries, h ExecutionHost) (*Runner, error) {
	if d.Validate() != nil || e.Version != 1 || e.StartID == "" || e.Assignment.Phase != "prepared" || e.Assignment.Worker.RoomIdentity != d.Lead.RoomIdentity || !slices.Contains(d.Tasks, e.Assignment.Task) || f == nil || c == nil || v == nil || h.Save == nil || h.Handoff == nil || h.Start == nil || h.Settle == nil {
		return nil, taskapi.ErrInvalid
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
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{definition: d, record: e, facts: f, claims: c, deliveries: v, host: h, ctx: ctx, cancel: cancel, done: make(chan struct{}), refresh: make(chan struct{}, 1), refreshDone: make(chan struct{})}
	// Restored records never open admission before reconciliation.
	r.admission.Store(&executionAdmission{phase: "recovering"})
	go r.maintain()
	if h.SharedFacts {
		close(r.refreshDone)
	} else {
		go r.refreshFacts()
	}
	return r, nil
}
func (r *Runner) save() error {
	r.record.Revision++
	r.record.UpdatedAt = time.Now().UTC()
	if e := r.host.Save(r.record); e != nil {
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
func cloneExecution(e Execution) Execution {
	b, _ := json.Marshal(e)
	var c Execution
	_ = json.Unmarshal(b, &c)
	return c
}
func (e Execution) View() ExecutionView {
	e = cloneExecution(e)
	revision := e.ControlRevision
	if revision == 0 {
		revision = 1
	}
	return ExecutionView{RenewalFailure: e.RenewalFailure, LastProgressAt: e.LastProgressAt, ProgressEpoch: e.ProgressEpoch, ConstraintRevision: e.ConstraintRevision, ControlRevision: revision, Paused: e.Paused, LocalSettled: e.LocalSettled, Baseline: e.Baseline, Dependencies: e.Dependencies, Assignment: e.Assignment, Revision: e.Revision, Phase: e.Phase, ExpiresAt: e.ExpiresAt, ObservedAt: e.ObservedAt, Checkpoint: e.Checkpoint, Delivery: e.Delivery, Verification: e.Verification, AcceptedBy: e.AcceptedBy, Error: e.Error, HandoffSeq: e.HandoffSeq, Turn: e.Turn, WorkID: e.WorkID, Waiting: e.Waiting}
}
func (e Execution) Terminal() bool {
	return e.Phase == "completed" || e.Phase == "submitted" || e.Phase == "released" || e.Phase == "rejected"
}
func (r *Runner) LeadAdmitted() bool { return !r.externallyPaused.Load() }

// Reporting a saved delivery or a blocked execution grants no model execution
// or native mutation permission. The host still checks exact member/target IDs.
func (r *Runner) CanReport() bool {
	a := r.admission.Load()
	return !r.externallyPaused.Load() && a != nil && a.reportable
}
func (r *Runner) Freeze(v bool) { r.externallyPaused.Store(v) }
func (r *Runner) Admitted() bool {
	if r.externallyPaused.Load() {
		return false
	}
	a := r.admission.Load()
	return a != nil && (a.phase == "running" || a.phase == "waiting" || a.phase == "needs_attention") && time.Until(a.expires) > 30*time.Second && !a.observed.IsZero() && time.Since(a.observed) < 60*time.Second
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
	task, e := ScopeCheck(r.definition, r.record.Assignment.Task, o)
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
		return t.Ref == r.record.Assignment.Task && t.State == taskapi.Open && !t.Claimed && t.Handoff == nil
	}) {
		return taskapi.ErrConflict
	}
	if r.host.CheckStart != nil {
		if e = r.host.CheckStart(); e != nil {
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
	c, e := r.claims.Acquire(ctx, taskapi.AcquireRequest{Task: r.record.Assignment.Task, RequestID: taskapi.RequestID(r.record.StartID), AgentLabel: "TeamX assignment " + r.record.Assignment.ID})
	if e != nil {
		r.record.Phase = "claim_unknown"
		if errors.Is(e, taskapi.ErrConflict) || errors.Is(e, taskapi.ErrPermissionDenied) {
			r.record.Phase = "rejected"
		}
		r.record.Error = e.Error()
		_ = r.save()
		return e
	}
	if c.Task != r.record.Assignment.Task || c.Ownership != taskapi.Owned || c.ClaimRef == "" || time.Until(c.ExpiresAt) <= 30*time.Second {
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
		task, e = ScopeCheck(r.definition, r.record.Assignment.Task, o)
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
	if e != nil || owned.Ownership != taskapi.Owned || time.Until(owned.ExpiresAt) <= 30*time.Second {
		r.record.Phase = "blocked"
		_ = r.save()
		return taskapi.ErrOwnershipLost
	}
	if r.host.CheckStart != nil {
		if e = r.host.CheckStart(); e != nil {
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
			r.mu.Lock()
			if !r.maintenanceReady.Load() || r.record.Terminal() || r.record.Claim == "" {
				r.mu.Unlock()
				continue
			}
			var attention *Execution
			if time.Until(r.record.ExpiresAt) <= 2*time.Minute && r.record.PendingID == "" {
				if r.renewLease(r.ctx) {
					v := cloneExecution(r.record)
					attention = &v
				}
			}
			blocked := r.record.Phase == "blocked" || time.Until(r.record.ExpiresAt) <= 30*time.Second
			if time.Until(r.record.ExpiresAt) <= 30*time.Second && r.record.Phase != "blocked" {
				r.record.Phase = "blocked"
				r.record.Error = "lease_expired_or_unverified"
				_ = r.save()
			}
			r.mu.Unlock()
			if attention != nil && r.host.Attention != nil {
				_ = r.host.Attention(r.ctx, *attention)
			}
			if blocked {
				// A completed operator continue must not be followed by a stale
				// maintenance pause computed before its read-only reconciliation.
				if !r.controlMu.TryLock() {
					continue
				}
				r.mu.Lock()
				stillBlocked := !r.record.Terminal() && (r.record.Phase == "blocked" || time.Until(r.record.ExpiresAt) <= 30*time.Second)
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
	r.record.PendingID = "renew-" + r.record.UpdatedAt.Format("20060102T150405.000000000")
	r.record.PendingAction = "renew"
	if r.save() != nil {
		return false
	}
	c, err := r.claims.Renew(ctx, taskapi.RenewRequest{Task: r.record.Assignment.Task, RequestID: taskapi.RequestID(r.record.PendingID), ClaimRef: r.record.Claim, Checkpoint: r.record.Checkpoint})
	if err == nil && c.Ownership == taskapi.Owned && c.Task == r.record.Assignment.Task && c.ClaimRef == r.record.Claim && !c.ObservedAt.IsZero() && time.Since(c.ObservedAt) < time.Minute && time.Until(c.ExpiresAt) > 30*time.Second {
		r.record.ExpiresAt = c.ExpiresAt
		r.record.PendingID, r.record.PendingAction = "", ""
		r.record.RenewalFailure = nil
		_ = r.save()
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
	case errors.Is(err, taskapi.ErrOwnershipLost), err == nil && c.Task == r.record.Assignment.Task && (c.Ownership == taskapi.Lost || c.Ownership == taskapi.Released):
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
	r.mu.Lock()
	ref := r.record.Claim
	skip := !r.maintenanceReady.Load() || r.record.Terminal() || r.record.Phase == "reserved" || r.record.Phase == "claiming" || r.record.Phase == "claim_unknown"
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
		owned, e = r.claims.Inspect(ctx, taskapi.InspectRequest{Task: r.record.Assignment.Task, ClaimRef: ref})
		if e == nil && (owned.Ownership != taskapi.Owned || time.Until(owned.ExpiresAt) <= 30*time.Second) {
			e = taskapi.ErrOwnershipLost
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.record.Terminal() && r.record.Phase != "stopping" && r.record.Phase != "finalizing" && r.record.PendingID == "" {
		if e == nil {
			task, check := ScopeCheck(r.definition, r.record.Assignment.Task, o)
			e = check
			if e == nil && !dependencySetMatches(task, r.record.Dependencies) {
				e = taskapi.ErrConflict
			}
		}
		if e == nil {
			r.record.ObservedAt = o.ObservedAt
			r.record.ExpiresAt = owned.ExpiresAt
		} else {
			r.record.Phase = "blocked"
			r.record.Error = "task_facts_require_reconciliation"
		}
		_ = r.save()
	}
}

func (r *Runner) TurnFinished(turn uint64, workID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if turn < r.record.Turn || r.record.Terminal() {
		return
	}
	r.record.Turn, r.record.WorkID = turn, workID
	if r.record.Phase != "running" && r.record.Phase != "waiting" {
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
	if !r.active() || id == "" || len(p.Progress) > 8192 || len(waiting) > 4096 || len(p.Branch) > 1024 || len(p.Commit) > 256 || strings.ContainsRune(p.Branch+p.Commit+waiting, 0) {
		return taskapi.ErrInvalid
	}
	if id == r.record.StartID || id == r.record.DeliveryID || id == r.record.FinishID {
		return taskapi.ErrConflict
	}
	if len(r.record.ProgressReceipts) >= 256 {
		return taskapi.ErrUnavailable
	}
	if p.Stage != "" && !slices.Contains([]string{"plan", "impl", "test", "review", "blocked"}, p.Stage) {
		return taskapi.ErrInvalid
	}
	if (p.Branch == "") != (p.Commit == "") || p.Commit == "HEAD" || strings.ContainsRune(p.Progress, 0) {
		return taskapi.ErrInvalid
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
	return !r.record.Paused && !r.record.Terminal() && r.record.Claim != "" && r.record.PendingID == "" && r.record.Phase != "blocked" && r.record.Phase != "stopping" && r.record.Phase != "finalizing"
}

// Optional empty arrays have the same contract as omitted arrays, including
// after omitempty persistence and replay of an original delivery request.
func canonicalDelivery(d taskapi.Delivery) taskapi.Delivery {
	if len(d.Dependencies) == 0 {
		d.Dependencies = nil
	}
	if len(d.Unverified) == 0 {
		d.Unverified = nil
	}
	return d
}

func (r *Runner) Deliver(ctx context.Context, id string, d taskapi.Delivery) error {
	d = canonicalDelivery(d)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.record.DeliveryID != "" {
		if r.record.DeliveryID == id && r.record.Delivery != nil && reflect.DeepEqual(canonicalDelivery(*r.record.Delivery), d) {
			if r.host.DeliveryReady != nil {
				return r.host.DeliveryReady(ctx, r.record)
			}
			return nil
		}
		return taskapi.ErrConflict
	}
	if !r.active() || id == "" || d.Base == "" || d.Commit == "" || d.Commit == "HEAD" || len(d.Changes) == 0 || len(d.VerificationRefs) == 0 || len(d.Changes) > 256 || len(d.VerificationRefs) > 64 || len(d.Unverified) > 64 {
		return taskapi.ErrInvalid
	}
	if _, ok := r.record.ProgressReceipts[id]; ok || id == r.record.StartID || id == r.record.FinishID {
		return taskapi.ErrConflict
	}
	if d.Base != r.record.Baseline || !slices.Equal(d.Dependencies, r.record.Dependencies) {
		return taskapi.ErrInvalid
	}
	allowed := false
	for _, pattern := range r.definition.BranchScope {
		ok, _ := path.Match(pattern, d.Branch)
		allowed = allowed || ok
	}
	if !allowed {
		return taskapi.ErrPermissionDenied
	}
	if !slices.Contains(r.definition.OperationScope, "publish-task-branch") {
		return taskapi.ErrPermissionDenied
	}
	r.record.DeliveryID = id
	r.record.DeliveryAt = time.Now().UTC()
	r.record.Delivery = &d
	r.record.Phase = "delivery_ready"
	if e := r.save(); e != nil {
		return e
	}
	if r.host.DeliveryReady != nil {
		return r.host.DeliveryReady(ctx, r.record)
	}
	return nil
}

// Finish is explicit technical acceptance of a saved delivery, never a model
// assertion that tests passed. The authenticated host supplies the operator or
// lead identity; this technical acceptance grants no new tool permissions.
func (r *Runner) Finish(ctx context.Context, id, by string, action taskapi.Action) error {
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()

	retry := r.record.FinishID != ""
	if retry {
		if r.record.FinishID != id || r.record.AcceptedBy != by || r.record.FinishAction != action {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		if r.record.Terminal() {
			r.mu.Unlock()
			return nil
		}
		if r.record.PendingID != "" {
			r.mu.Unlock()
			return taskapi.ErrOutcomeUnknown
		}
	}
	if (r.record.Phase != "delivery_ready" && !(retry && r.record.Phase == "finalizing")) || by == "" || id == "" || (action != taskapi.CloseCompleted && action != taskapi.Submit) || r.record.Delivery == nil {
		r.mu.Unlock()
		return taskapi.ErrInvalid
	}

	d := *r.record.Delivery
	if action == taskapi.CloseCompleted && (d.ReviewID != "" || len(d.Unverified) != 0) || action == taskapi.Submit && d.ReviewID == "" {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	r.record.FinishID = id
	r.record.FinishAction = action
	r.record.AcceptedBy = by
	r.record.Phase = "finalizing"
	e := r.save()
	r.mu.Unlock()
	if e != nil {
		return e
	}
	// Do not hold the state lock while joining the member: its turn-finished
	// callback and original input owner may still need to save their evidence.
	if e = r.host.Settle(ctx); e != nil {
		return e
	}
	o, e := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if e != nil {
		return e
	}
	task, e := ScopeCheck(r.definition, r.record.Assignment.Task, o)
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
	verification, e := r.deliveries.VerifyDelivery(ctx, task.Ref, d)
	if e != nil {
		return e
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.LocalSettled = true
	r.record.Verification = &verification
	owned, e := r.claims.Inspect(ctx, taskapi.InspectRequest{Task: task.Ref, ClaimRef: r.record.Claim})
	if e != nil || owned.Ownership != taskapi.Owned || time.Until(owned.ExpiresAt) <= 30*time.Second {
		return taskapi.ErrOwnershipLost
	}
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
	if action == taskapi.CloseCompleted && result.Ownership == taskapi.Released && result.Fact != nil && result.Fact.State == taskapi.Completed && !result.Fact.Claimed && result.Fact.Handoff == nil {
		r.record.Phase = "completed"
	} else if action == taskapi.Submit && result.Ownership == taskapi.Submitted && result.Fact != nil && result.Fact.Handoff != nil && verification.Review != nil && result.Fact.Handoff.Head == verification.Commit && result.Fact.Handoff.Revision == verification.Review.Revision {
		r.record.Phase = "submitted"
	} else {
		r.record.Phase = "outcome_unknown"
		_ = r.save()
		return taskapi.ErrOutcomeUnknown
	}
	r.record.PendingID, r.record.PendingAction = "", ""
	r.record.Error = ""
	return r.save()
}
func (r *Runner) Stop(ctx context.Context, ids ...string) error {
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
	if r.record.Terminal() && !submission {
		r.mu.Unlock()
		if e := r.host.Settle(ctx); e != nil {
			return e
		}
		if e := r.closeWork(ctx); e != nil {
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
	if e = r.closeWork(ctx); e != nil {
		return e
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.LocalSettled = true
	if r.record.Terminal() {
		return r.save()
	}
	if r.record.Claim == "" {
		return taskapi.ErrOutcomeUnknown
	}
	if r.record.PendingID != "" && r.record.PendingAction != "renew" {
		return taskapi.ErrOutcomeUnknown
	}
	own, e := r.claims.Inspect(ctx, taskapi.InspectRequest{Task: r.record.Assignment.Task, ClaimRef: r.record.Claim})
	if e != nil {
		return e
	}
	if own.Task != r.record.Assignment.Task || own.ObservedAt.IsZero() {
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
	result, e := r.claims.Transition(ctx, taskapi.TransitionRequest{Task: r.record.Assignment.Task, ClaimRef: r.record.Claim, RequestID: taskapi.RequestID(r.record.PendingID), Action: action})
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
	retain := r.record.Paused && r.record.StopID == "" && !r.record.StopRequested && r.record.Phase != "stopping" && r.record.PendingAction != string(taskapi.Release) && r.record.PendingAction != string(taskapi.ReleaseSubmission) && !r.record.Terminal()
	r.mu.Unlock()
	if retain {
		r.controlMu.Lock()
		e = r.host.Settle(ctx)
		if e == nil {
			r.mu.Lock()
			r.record.LocalSettled = true
			e = r.save()
			r.mu.Unlock()
		}
		r.controlMu.Unlock()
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
	}{r.record.Assignment, task, r.record.Baseline, r.record.Dependencies, r.definition.BranchScope, r.definition.OperationScope})
	return string(data)
}
