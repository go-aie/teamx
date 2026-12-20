package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type scopeRecoveryAuthority struct {
	taskapi.Authority
	grant   taskapi.AuthorityObservation
	err     error
	reads   int
	request taskapi.InspectRequest
	onRead  func()
}

func (a *scopeRecoveryAuthority) Observe(_ context.Context, q taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	a.reads++
	a.request = q
	if a.onRead != nil {
		a.onRead()
	}
	return a.grant, a.err
}

func scopeRecoveryFixture() (*Runner, taskapi.Observation, *scopeRecoveryAuthority, *int) {
	now := time.Now().UTC()
	task := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "1"}
	a := &scopeRecoveryAuthority{grant: taskapi.AuthorityObservation{Task: task, ClaimRef: "original-private-owner", Responsibility: taskapi.ResponsibilityHeld, Allowed: []taskapi.AuthorityAction{taskapi.EditCode}, ObservedAt: now, ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.ObserveAuthority, DueAt: now.Add(30 * time.Second)}}}
	starts := 0
	e := Execution{Version: 1, Assignment: Assignment{ID: "original", Task: task}, Phase: "running", Claim: a.grant.ClaimRef, Authority: &a.grant, ControlRevision: 3, Revision: 7, HandoffSeq: 17, WorkID: "original-work", CodePreparation: &CodePreparation{State: "prepared", Receipt: &codeapi.Preparation{}}, ObservedAt: now}
	r := &Runner{assignment: e.Assignment, definition: Definition{Root: task, Tasks: []taskapi.TaskRef{task}, CodePolicy: &CodePolicy{}}, record: e, host: ExecutionHost{Code: &CodeServices{Authority: a}, Save: func(Execution) error { return nil }, Pause: func(context.Context) error { return nil }, Resume: func(context.Context) error { starts++; return nil }}}
	r.maintenanceReady.Store(true)
	r.publishAdmission()
	return r, taskapi.Observation{Root: task, Tasks: []taskapi.Task{{Ref: task, Kind: "code", State: taskapi.Open}}, ObservedAt: now}, a, &starts
}

func TestCodeScopeTransientFailureRecoversOriginalExecution(t *testing.T) {
	r, scope, a, starts := scopeRecoveryFixture()
	r.record.CodePublications = []CodePublication{{State: "published", Receipt: &codeapi.Publication{RequestID: "original-publication"}}}
	r.record.CodeReviews = []CodeReview{{State: "saved", Snapshot: &codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{NativeID: "3"}, Token: "original-review-version"}}}
	before := r.Snapshot()
	r.RefreshObservation(t.Context(), taskapi.Observation{}, errors.Join(taskapi.ErrUnavailable, errors.New("PRIVATE_NATIVE_SECRET")))
	blocked := r.Snapshot()
	if blocked.Phase != "blocked" || r.Admitted() || blocked.ScopeFailure == nil || blocked.ScopeFailure.Failure.Stage != "scope_read" || blocked.ScopeFailure.Failure.Reason != "unavailable" {
		t.Fatal("read failure did not withdraw admission", blocked.View())
	}
	public, _ := json.Marshal(blocked.View())
	if strings.Contains(string(public), "PRIVATE_NATIVE_SECRET") || strings.Contains(string(public), "original-private-owner") {
		t.Fatal("private details exposed", string(public))
	}
	r.pauseBlockedCode(t.Context())
	r.RefreshObservation(t.Context(), scope, nil)
	if r.Admitted() || *starts != 0 || a.reads != 0 {
		t.Fatal("scope predating the failure resumed the worker")
	}
	scope.ObservedAt = time.Now().UTC()
	r.RefreshObservation(t.Context(), scope, nil)
	after := r.Snapshot()
	if !r.Admitted() || after.Phase != before.Phase || after.Error != "" || after.ScopeFailure != nil || after.RecoveryFailure != nil || after.LocalSettled || *starts != 1 || a.reads != 1 {
		t.Fatal("successful read left the original worker stuck", after.View(), *starts, a.reads)
	}
	if after.Assignment != before.Assignment || after.HandoffSeq != before.HandoffSeq || after.WorkID != before.WorkID || a.request.ClaimRef != before.Claim || a.request.Task != before.Assignment.Task || a.request.AcquireRequestID != "" {
		t.Fatal("recovery replaced original responsibility or input")
	}
	if !reflect.DeepEqual(after.CodePublications, before.CodePublications) || !reflect.DeepEqual(after.CodeReviews, before.CodeReviews) {
		t.Fatal("recovery changed confirmed publication/Review receipts")
	}
	r.RefreshObservation(t.Context(), scope, nil)
	if *starts != 1 || a.reads != 1 {
		t.Fatal("recovery repeated", *starts, a.reads)
	}
}

func TestCodeScopeTaskReadRecovery(t *testing.T) {
	for _, reason := range []string{"timeout", "unavailable", "unclassified", "permission_denied", "outcome_unknown", "cancelled"} {
		t.Run(reason, func(t *testing.T) {
			r, scope, a, starts := scopeRecoveryFixture()
			f := codeapi.Failure{Stage: "task_read", Reason: reason}
			fail := func() {
				r.RefreshObservation(t.Context(), taskapi.Observation{}, &codeapi.OperationError{Failure: f})
			}
			fail()
			first := r.Snapshot().ScopeFailure
			r.pauseBlockedCode(t.Context())
			fail()
			blocked := r.Snapshot()
			if first == nil || blocked.ScopeFailure == nil || blocked.ScopeFailure.Failure != f || !blocked.ScopeFailure.ObservedAt.Equal(first.ObservedAt) || r.Admitted() {
				t.Fatal("lost original failure window or admission fence", blocked.View())
			}
			scope.ObservedAt = time.Now().UTC()
			r.RefreshObservation(t.Context(), scope, nil)
			switch reason {
			case "timeout", "unavailable", "unclassified":
				if !blocked.checkingAuthority(scope.ObservedAt) || !r.Admitted() || *starts != 1 || a.reads != 1 || a.request.ClaimRef != blocked.Claim {
					t.Fatal("original owner did not recover", r.Snapshot().View(), *starts, a.reads)
				}
			default:
				if blocked.checkingAuthority(scope.ObservedAt) || r.Admitted() || *starts != 0 || a.reads != 0 {
					t.Fatal("unsafe recovery", r.Snapshot().View())
				}
			}
		})
	}
}

func TestCodeScopeFailureCannotBypassGates(t *testing.T) {
	for _, mode := range []string{"permission", "conflict", "invalid-response", "truncated", "future", "changed-dependency", "human-pause", "human-control", "global-pause", "stop", "pending-control", "pending-write", "pending-publication", "pending-review", "other-error", "other-recovery", "renewal-failure", "missing-preparation", "unsettled", "legacy", "restored", "later-permission", "expired-window"} {
		t.Run(mode, func(t *testing.T) {
			r, scope, a, starts := scopeRecoveryFixture()
			err := error(taskapi.ErrUnavailable)
			switch mode {
			case "permission":
				err = errors.Join(&codeapi.OperationError{Failure: codeapi.Failure{Stage: "task_read", Reason: "timeout"}, Cause: context.DeadlineExceeded}, taskapi.ErrPermissionDenied)
			case "conflict":
				err = taskapi.ErrConflict
			case "invalid-response":
				err = taskapi.ErrInvalidResponse
			}
			r.RefreshObservation(t.Context(), taskapi.Observation{}, err)
			r.pauseBlockedCode(t.Context())
			scope.ObservedAt = time.Now().UTC()
			switch mode {
			case "truncated":
				bad := scope
				bad.Truncated = true
				r.RefreshObservation(t.Context(), bad, nil)
			case "future":
				bad := scope
				bad.ObservedAt = time.Now().Add(time.Minute)
				r.RefreshObservation(t.Context(), bad, nil)
			case "changed-dependency":
				bad := scope
				bad.Tasks = append([]taskapi.Task(nil), scope.Tasks...)
				bad.Tasks[0].Relations = []taskapi.Relation{{Kind: "blocked_by", Target: &scope.Root, State: taskapi.Completed}}
				r.RefreshObservation(t.Context(), bad, nil)
			case "human-pause":
				r.record.Paused = true
			case "human-control":
				r.record.ControlRevision++
			case "global-pause":
				r.Freeze(true)
			case "stop":
				r.record.StopRequested = true
			case "pending-control":
				r.record.ControlPending = "human"
			case "pending-write":
				r.record.PendingID = "original-write"
			case "pending-publication":
				r.record.CodePublications = []CodePublication{{State: "unknown"}}
			case "pending-review":
				r.record.CodeReviews = []CodeReview{{State: "unknown"}}
			case "other-error":
				r.record.Error = "code_review_requires_reconciliation"
			case "other-recovery":
				r.record.RecoveryFailure = &codeapi.Failure{Stage: "recovery", Reason: "outcome_unknown"}
			case "renewal-failure":
				r.record.RenewalFailure = &RenewalFailure{Reason: "outcome_unknown"}
			case "missing-preparation":
				r.record.CodePreparation = nil
			case "unsettled":
				r.record.LocalSettled = false
			case "legacy":
				r.record.ScopeFailure = nil
			case "restored":
				r.record.Paused = true
				r.record.ControlRevision++
			case "expired-window":
				r.record.ScopeFailure.ObservedAt = time.Now().Add(-deliveryRecoveryWindow)
				r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
			case "later-permission":
				r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrPermissionDenied)
				r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
				if r.Snapshot().ScopeFailure.Failure.Reason != "permission_denied" {
					t.Fatal("lost original denial")
				}
			}
			r.RefreshObservation(t.Context(), scope, nil)
			if *starts != 0 || a.reads != 0 || r.Admitted() {
				t.Fatal("unsafe automatic continuation", mode, r.Snapshot().View(), *starts, a.reads)
			}
		})
	}
}

func TestCodeScopeRecoveryChecksOriginalAuthorityAndSession(t *testing.T) {
	for _, mode := range []string{"temporary-read", "lost", "foreign", "expired", "permission", "unknown-session-action", "global-control-during-read", "start-gate", "worker-tool", "save-failed", "resume-failed"} {
		t.Run(mode, func(t *testing.T) {
			r, scope, a, starts := scopeRecoveryFixture()
			r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
			r.pauseBlockedCode(t.Context())
			scope.ObservedAt = time.Now().UTC()
			switch mode {
			case "temporary-read":
				a.err = taskapi.ErrUnavailable
			case "lost":
				a.grant.Responsibility = taskapi.ResponsibilityLost
			case "foreign":
				a.grant.ClaimRef = "other-owner"
			case "expired":
				a.grant.ValidUntil = time.Now().Add(-time.Second)
			case "permission":
				a.err = taskapi.ErrPermissionDenied
			case "unknown-session-action":
				r.host.CheckRecovery = func(context.Context) error { return errors.New("unknown actions require inspection") }
			case "global-control-during-read":
				a.onRead = func() { r.Freeze(true) }
			case "start-gate":
				r.host.CheckStart = func(string) error { return taskapi.ErrPermissionDenied }
			case "worker-tool":
				r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
			case "save-failed":
				r.host.Save = func(e Execution) error {
					if e.ScopeFailure == nil {
						return errors.New("disk failed")
					}
					return nil
				}
			case "resume-failed":
				r.host.Resume = func(context.Context) error { *starts++; return errors.New("start response lost") }
			}
			r.RefreshObservation(t.Context(), scope, nil)
			if r.Admitted() || mode != "resume-failed" && *starts != 0 || mode == "resume-failed" && *starts != 1 {
				t.Fatal("unsafe recovery", mode, r.Snapshot().View(), *starts)
			}
			if mode == "temporary-read" {
				a.err = nil
				r.RefreshObservation(t.Context(), scope, nil)
				if !r.Admitted() || *starts != 1 {
					t.Fatal("temporary original-authority read remained wedged", r.Snapshot().View())
				}
			} else {
				previous := *starts
				r.RefreshObservation(t.Context(), scope, nil)
				if *starts != previous {
					t.Fatal("repeated a rejected/unknown start")
				}
			}
		})
	}
}

func TestCodeScopeFailureRepeatedReadsPreserveRevision(t *testing.T) {
	r, _, _, _ := scopeRecoveryFixture()
	r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
	before := r.Snapshot()
	r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
	if after := r.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatal("repeated read failure rewrote business state")
	}
}

func TestFinalScopeRecovery(t *testing.T) {
	for _, scenario := range []string{"recovered", "authorized", "timeout", "review_changed", "authority_changed", "paused", "denied"} {
		t.Run(scenario, func(t *testing.T) {
			h, reviews, _ := mergeFixture(t)
			r := h.r
			p := r.definition.CodePolicy
			p.Authorization.MergeFinal = false
			if scenario == "authorized" {
				if err := r.AuthorizeFinalMerge(t.Context(), "grant", p.Authorization.HumanID, r.Snapshot().Revision, p.Authorization.Source, 9); err != nil {
					t.Fatal(err)
				}
			}
			before := r.Snapshot()
			// The previous Review observation can already be stale when the
			// next scheduled scope read fails. Recovery needs a fresh read.
			r.mu.Lock()
			r.record.CodeReviewObservation.Snapshot.ObservedAt = time.Now().Add(-3 * time.Minute)
			r.mu.Unlock()
			readErr := error(taskapi.ErrUnavailable)
			if scenario == "authorized" {
				readErr = &codeapi.OperationError{Failure: codeapi.Failure{Stage: "task_read", Reason: "timeout"}, Cause: context.DeadlineExceeded}
			}
			r.RefreshObservation(t.Context(), taskapi.Observation{}, readErr)
			e := r.Snapshot()
			if n := e.CodeReviewNext(r.definition, time.Now()); n == nil || n.Action != "inspect_authority" || n.Owner != "service" || e.codingRecoveryPhase(time.Now()) != "" {
				t.Fatal(n)
			}
			if err := r.AuthorizeFinalMerge(t.Context(), "grant", p.Authorization.HumanID, e.Revision, p.Authorization.Source, 9); err == nil {
				t.Fatal("authorized while checking")
			}
			r.RefreshObservation(t.Context(), taskapi.Observation{}, readErr)
			if again := r.Snapshot(); again.Revision != e.Revision || !again.ScopeFailure.ObservedAt.Equal(e.ScopeFailure.ObservedAt) {
				t.Fatal("read failure reset window")
			}
			switch scenario {
			case "timeout":
				r.mu.Lock()
				r.record.ScopeFailure.ObservedAt = time.Now().Add(-deliveryRecoveryWindow)
				r.mu.Unlock()
			case "review_changed":
				reviews.reviewService.mu.Lock()
				reviews.current.Token = "new-revision"
				reviews.reviewService.mu.Unlock()
			case "authority_changed":
				authority := r.host.Code.Authority.(*codeReviewAuthority)
				authority.mu.Lock()
				authority.review = false
				authority.mu.Unlock()
			case "paused":
				reviews.onRead = func() { r.externallyPaused.Store(true) }
			case "denied":
				r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrPermissionDenied)
			}
			o, err := r.facts.ReadScope(t.Context(), taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
			if err != nil {
				t.Fatal(err)
			}
			r.RefreshObservation(t.Context(), o, nil)
			after := r.Snapshot()
			if !after.LocalSettled || r.Admitted() || !reflect.DeepEqual(after.FinalAuthorization, before.FinalAuthorization) || reviews.writes.Load() != 0 || after.DeliveryID != e.DeliveryID || !reflect.DeepEqual(after.Acceptances, e.Acceptances) {
				t.Fatal("changed settled delivery or authorized a write")
			}
			n := after.CodeReviewNext(r.definition, time.Now())
			if scenario == "recovered" || scenario == "authorized" {
				want := "authorize_final_merge"
				if scenario == "authorized" {
					want = "merge"
				}
				if n == nil || n.Action != want || after.ScopeFailure != nil || after.Phase != "awaiting_review" {
					t.Fatalf("next=%+v failure=%+v phase=%v", n, after.ScopeFailure, after.Phase)
				}
			} else if after.Phase != "blocked" || after.ScopeFailure == nil || scenario != "paused" && (n == nil || n.Action != "reconcile") {
				t.Fatalf("next=%+v failure=%+v phase=%v", n, after.ScopeFailure, after.Phase)
			}
		})
	}
}

func TestDeliveryScopeRecoveryAcrossHandoff(t *testing.T) {
	h, authority, reviews := codeAcceptanceFixture(t)
	r := h.r
	for _, phase := range []string{"delivery_ready", "awaiting_review"} {
		before := r.Snapshot()
		writes, creates := authority.writes.Load(), reviews.creates.Load()
		r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
		blocked := r.Snapshot()
		now := time.Now()
		if n := blocked.CodeReviewNext(r.definition, now); n == nil || n.Owner != "service" || n.Action != "inspect_authority" || blocked.codingRecoveryPhase(now) != "" {
			t.Fatalf("%s: next=%+v failure=%+v", phase, n, blocked.ScopeFailure)
		}
		if blocked.checkingAuthority(blocked.ScopeFailure.ObservedAt.Add(deliveryRecoveryWindow)) {
			t.Fatal("expired recovery still suppresses operator intervention")
		}
		scope, err := h.f.ReadScope(t.Context(), taskapi.Scope{})
		if !blocked.LocalSettled {
			r.RefreshObservation(t.Context(), scope, err)
			if e := r.Snapshot(); e.Phase != "blocked" || !e.checkingAuthority(time.Now()) {
				t.Fatal("scope refresh must wait for local settlement")
			}
			r.pauseBlockedCode(t.Context())
		}
		r.RefreshObservation(t.Context(), scope, err)
		after := r.Snapshot()
		if after.Phase != phase || after.ScopeFailure != nil || after.Error != "" || !after.LocalSettled || r.Admitted() ||
			after.DeliveryID != before.DeliveryID || !reflect.DeepEqual(after.Delivery, before.Delivery) || !reflect.DeepEqual(after.Acceptances, before.Acceptances) ||
			authority.writes.Load() != writes || reviews.creates.Load() != creates || h.started.Load() != 1 {
			t.Fatalf("%s: failed to preserve settled delivery: %+v", phase, after.View())
		}
		if phase == "delivery_ready" {
			acceptCodeFixture(t, h, "ready", "ready_for_review")
			submitCodeFixture(t, h, "handoff", "ready")
		}
	}
	acceptCodeFixture(t, h, "independent-acceptance", "accepted")
}

func TestReviewHeartbeatRecovery(t *testing.T) {
	for _, mode := range []string{"heartbeat", "scope-first", "authorized", "changed"} {
		t.Run(mode, func(t *testing.T) {
			h, reviews, _ := mergeFixture(t)
			r := h.r
			r.definition.CodePolicy.Authorization.MergeFinal = false
			ctx := t.Context()
			want := "authorize_final_merge"
			if mode == "authorized" {
				p := r.definition.CodePolicy
				if err := r.AuthorizeFinalMerge(ctx, "grant", p.Authorization.HumanID, r.Snapshot().Revision, p.Authorization.Source, 9); err != nil {
					t.Fatal(err)
				}
				want = "merge"
			}
			if mode == "scope-first" {
				r.RefreshObservation(ctx, taskapi.Observation{}, taskapi.ErrUnavailable)
			}
			before := r.Snapshot()
			r.mu.Lock()
			r.record.Authority.Maintenance.DueAt = time.Now()
			a := &maintenanceRecoveryAuthority{observation: *r.record.Authority, writeErr: taskapi.ErrOutcomeUnknown, readErr: taskapi.ErrUnavailable}
			r.host.Code.Authority = a
			r.mu.Unlock()
			r.maintainCode(ctx)
			blocked := r.Snapshot()
			if mode == "scope-first" && (blocked.DeliveryRecovery == nil || blocked.DeliveryRecovery.StartedAt != before.ScopeFailure.ObservedAt) {
				t.Fatal("renewal reset the recovery window")
			}
			if n := blocked.CodeReviewNext(r.definition, time.Now()); n == nil || n.Action != "inspect_authority" || n.OperationID == "" {
				t.Fatalf("heartbeat: %+v", n)
			}
			r.mu.Lock()
			a.readErr = nil
			a.observation.ObservedAt = time.Now()
			a.observation.Maintenance.DueAt = time.Now().Add(20 * time.Second)
			r.codeMaintenanceRetryAt = time.Time{}
			r.mu.Unlock()
			r.maintainCode(ctx)
			if e := r.Snapshot(); e.PendingID != "" || e.Phase != "blocked" || e.Paused {
				t.Fatal("grant alone changed review phase", e.Phase)
			}
			if mode == "changed" {
				reviews.reviewService.mu.Lock()
				reviews.current.Token = "changed"
				reviews.reviewService.mu.Unlock()
			}
			o, err := h.f.ReadScope(ctx, taskapi.Scope{})
			r.RefreshObservation(ctx, o, err)
			after := r.Snapshot()
			if a.writes != 1 || a.request.ClaimRef != before.Claim || reviews.writes.Load() != 0 || !after.LocalSettled || r.Admitted() || !reflect.DeepEqual(before.FinalAuthorization, after.FinalAuthorization) || !reflect.DeepEqual(before.Acceptances, after.Acceptances) {
				t.Fatal("replayed work or changed acceptance")
			}
			n := after.CodeReviewNext(r.definition, time.Now())
			if mode == "changed" {
				if after.Phase != "blocked" || n == nil || n.Action != "reconcile" {
					t.Fatal("changed candidate", n)
				}
			} else if after.Phase != "awaiting_review" || after.DeliveryRecovery != nil || after.ScopeFailure != nil || n == nil || n.Action != want {
				t.Fatal(after.Phase, n)
			}
		})
	}
}

func TestPausedScopeRefresh(t *testing.T) {
	h, reviews, _ := mergeFixture(t)
	r := h.r
	ctx := t.Context()
	if err := r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	for _, denied := range []bool{false, true} {
		r.RefreshObservation(ctx, taskapi.Observation{}, taskapi.ErrUnavailable)
		if denied {
			r.RefreshObservation(ctx, taskapi.Observation{}, taskapi.ErrPermissionDenied)
		}
		r.RefreshObservation(ctx, taskapi.Observation{}, taskapi.ErrUnavailable)
		o, err := h.f.ReadScope(ctx, taskapi.Scope{})
		r.RefreshObservation(ctx, o, err)
		e := r.Snapshot()
		if !e.Paused || !e.LocalSettled || r.Admitted() || reviews.writes.Load() != 0 || e.FinalAuthorization != nil {
			t.Fatal("lost pause")
		}
		if denied {
			if e.Phase != "blocked" || e.ScopeFailure == nil {
				t.Fatal("cleared denial")
			}
		} else if e.Phase != "paused" || e.Error != "" || e.ScopeFailure != nil {
			t.Fatal(e.Phase, e.Error)
		}
	}
}

func TestMergedReviewHeartbeatRecovery(t *testing.T) {
	for _, mode := range []string{"heartbeat-first", "scope-first", "changed-result"} {
		t.Run(mode, func(t *testing.T) {
			h, reviews, in := mergeFixture(t)
			r, ctx := h.r, t.Context()
			p := r.definition.CodePolicy
			p.Authorization.MergeFinal = false
			if err := r.AuthorizeFinalMerge(ctx, "grant", p.Authorization.HumanID, r.Snapshot().Revision, p.Authorization.Source, 9); err != nil {
				t.Fatal(err)
			}
			if err := runMerge(t, h, in); err != nil {
				t.Fatal(err)
			}
			before := r.Snapshot()
			readErr := &codeapi.OperationError{Failure: codeapi.Failure{Stage: "task_read", Reason: "unclassified"}, Cause: errors.New("unclassified")}
			if mode == "scope-first" {
				r.RefreshObservation(ctx, taskapi.Observation{}, readErr)
			}
			r.mu.Lock()
			r.record.Authority.Maintenance = taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: time.Now()}
			a := &maintenanceRecoveryAuthority{observation: *r.record.Authority, writeErr: taskapi.ErrOutcomeUnknown, readErr: readErr}
			r.host.Code.Authority = a
			r.mu.Unlock()
			r.maintainCode(ctx)
			r.RefreshObservation(ctx, taskapi.Observation{}, readErr)
			blocked := r.Snapshot()
			if n := blocked.CodeReviewNext(r.definition, time.Now()); n == nil || n.Owner != "service" || n.Action != "inspect_authority" || n.OperationID == "" ||
				blocked.DeliveryRecovery == nil || blocked.RecoveryFailure == nil || *blocked.RecoveryFailure != readErr.Failure {
				t.Fatalf("lost heartbeat inspection: %+v failure=%+v", n, blocked.RecoveryFailure)
			}
			if n := blocked.CodeReviewNext(r.definition, blocked.DeliveryRecovery.StartedAt.Add(deliveryRecoveryWindow)); n == nil || n.Owner != "operator" {
				t.Fatal("unbounded inspection", n)
			}
			denied := blocked
			denied.RecoveryFailure = &codeapi.Failure{Stage: "task_read", Reason: "permission_denied"}
			if n := denied.CodeReviewNext(r.definition, time.Now()); n == nil || n.Owner != "operator" {
				t.Fatal("denial treated as temporary", n)
			}
			r.mu.Lock()
			a.readErr = nil
			a.observation.ObservedAt = time.Now()
			a.observation.Maintenance.DueAt = time.Now().Add(20 * time.Second)
			r.codeMaintenanceRetryAt = time.Time{}
			r.mu.Unlock()
			r.maintainCode(ctx)
			if e := r.Snapshot(); e.PendingID != "" || e.Phase != "blocked" || e.Paused || e.RecoveryFailure != nil {
				t.Fatal("grant alone changed phase or left stale failure", e.Phase, e.RecoveryFailure)
			}
			if mode == "changed-result" {
				reviews.mu.Lock()
				m := reviews.saved["merge-one"]
				m.TargetBefore = m.AuthorHead
				reviews.saved["merge-one"] = m
				reviews.mu.Unlock()
			}
			reads := reviews.reads.Load()
			o, err := h.f.ReadScope(ctx, taskapi.Scope{})
			r.RefreshObservation(ctx, o, err)
			after := r.Snapshot()
			if reviews.reads.Load() <= reads || reviews.writes.Load() != 1 || a.writes != 1 || a.reads < 2 || a.request.ClaimRef != before.Claim ||
				after.CodeCompletion != nil || !after.LocalSettled || !reflect.DeepEqual(before.CodeMerges, after.CodeMerges) ||
				!reflect.DeepEqual(before.Acceptances, after.Acceptances) || !reflect.DeepEqual(before.FinalAuthorization, after.FinalAuthorization) {
				t.Fatal("missing inspection, replayed write or altered evidence")
			}
			n := after.CodeReviewNext(r.definition, time.Now())
			if mode == "changed-result" {
				if after.Phase != "blocked" || n == nil || n.Owner != "operator" {
					t.Fatal("changed merge", n)
				}
			} else if after.Phase != "awaiting_review" || after.DeliveryRecovery != nil || after.ScopeFailure != nil || n == nil || n.Owner != "lead" || n.Action != "verify_merge_result" {
				t.Fatal(after.Phase, n, after.RecoveryFailure)
			}
		})
	}
}
