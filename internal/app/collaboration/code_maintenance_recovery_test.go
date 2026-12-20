package collaboration

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Reproduce the two different owners in round 20, including interrupted scope
// reads. Only advance the inspection clock, never replay the original heartbeat.
func TestCodeMaintenanceBeforeDelivery(t *testing.T) {
	for _, mode := range []string{"worker", "saved", "published", "reviewed", "worker-scope-first", "saved-scope-first"} {
		t.Run(mode, func(t *testing.T) {
			h, v, g, in := submissionFixture(t)
			r := h.r
			saved := mode != "worker" && mode != "worker-scope-first"
			before := r.Snapshot()
			if saved {
				submitFixture(t, h, "original", in)
				if mode == "published" || mode == "reviewed" {
					advanceSubmission(t, h)
				}
				if mode == "reviewed" {
					advanceSubmission(t, h)
				}
			}
			if mode == "worker-scope-first" || mode == "saved-scope-first" {
				r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
				r.pauseBlockedCode(t.Context())
			}
			resumes := 0
			r.mu.Lock()
			r.host.Resume = func(context.Context) error { resumes++; return nil }
			r.record.Authority.Maintenance.DueAt = time.Now()
			original := r.host.Code.Authority
			a := &maintenanceRecoveryAuthority{observation: *r.record.Authority, writeErr: taskapi.ErrOutcomeUnknown, readErr: taskapi.ErrUnavailable}
			r.host.Code.Authority = a
			r.mu.Unlock()
			r.maintainCode(t.Context())
			r.pauseBlockedCode(t.Context())
			if !saved {
				if err := r.SubmitDelivery(t.Context(), "stale", r.Worker(), before.Revision, in); err == nil || r.Snapshot().HasActiveDeliverySubmission() {
					t.Fatal("stale input saved")
				}
			}
			for range 4 {
				r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
			}
			blocked := r.Snapshot()
			next := blocked.CodeReviewNext(r.definition, time.Now())
			if next == nil || next.Owner != "service" || next.Action != "inspect_authority" || next.OperationID != blocked.PendingID || blocked.PendingID == "" || !blocked.LocalSettled || r.Admitted() {
				t.Errorf("premature intervention: phase=%s next=%+v", blocked.Phase, next)
			}
			if budget := r.CodeStepBudget(blocked); budget.Limit != 0 {
				t.Fatal("scheduled a write while waiting for original responsibility", budget)
			}
			r.mu.Lock()
			a.readErr = nil
			a.observation.ObservedAt = time.Now().UTC()
			a.observation.Maintenance.DueAt = time.Now().Add(20 * time.Second)
			r.codeMaintenanceRetryAt = time.Time{}
			r.mu.Unlock()
			r.maintainCode(t.Context())
			if r.Admitted() || resumes != 0 || r.CodeStepBudget(r.Snapshot()).Limit != 0 {
				t.Fatal("grant alone restarted worker or scheduled publication")
			}
			r.mu.Lock()
			r.host.Code.Authority = original
			r.mu.Unlock()
			scope, err := h.f.ReadScope(t.Context(), taskapi.Scope{})
			for range 2 {
				r.RefreshObservation(t.Context(), scope, err)
			}
			got := r.Snapshot()
			if got.Assignment != before.Assignment || got.Claim != before.Claim || got.HandoffSeq != before.HandoffSeq ||
				a.writes != 1 || a.request.ClaimRef != before.Claim || a.request.AcquireRequestID != "" {
				t.Fatal("replaced the original worker, grant or input")
			}
			if got.Phase != "running" || got.Paused || got.LocalSettled || got.Error != "" || got.PendingID != "" ||
				got.RenewalFailure != nil || got.RecoveryFailure != nil || got.ScopeFailure != nil || got.DeliveryRecovery != nil {
				t.Fatalf("original execution not recovered: phase=%s paused=%v err=%s", got.Phase, got.Paused, got.Error)
			}
			if saved {
				if resumes != 0 || r.Admitted() || !reflect.DeepEqual(got.DeliverySubmissions, blocked.DeliverySubmissions) {
					t.Fatal("restarted author or replaced saved intent")
				}
			} else {
				if resumes != 1 || !r.Admitted() || len(got.DeliverySubmissions) != 0 {
					t.Fatal("lost worker or replayed rejected input")
				}
				submitFixture(t, h, "original", in)
			}
			for range 4 {
				advanceSubmission(t, h)
			}
			if after := r.Snapshot(); after.DeliveryID != "original" || after.Delivery == nil || after.Delivery.Commit != in.Commit || g.published.Load() != 1 || v.creates.Load() != 1 || len(after.Acceptances) != 0 {
				t.Fatal("unexpected publication, review or delivery", after.Phase, g.published.Load(), v.creates.Load())
			}
		})
	}
}

func TestCodeMaintenanceWorkerRecoveryGuards(t *testing.T) {
	for _, mode := range []string{"paused", "stop", "control", "unknown-publication", "unknown-review", "expired", "scope-invalid", "session", "tool", "freeze", "save", "resume", "ownership", "permission", "missing-handoff", "unsettled", "waiting", "stale-grant", "changed-submission", "pause-after-inspection"} {
		t.Run(mode, func(t *testing.T) {
			r, scope, _, starts := scopeRecoveryFixture()
			e := &r.record
			e.Authority.Maintenance = taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: time.Now()}
			a := &maintenanceRecoveryAuthority{observation: *e.Authority, writeErr: taskapi.ErrOutcomeUnknown, readErr: taskapi.ErrUnavailable}
			r.host.Code.Authority = a
			if mode == "waiting" {
				e.Phase = "waiting"
			}
			r.maintainCode(t.Context())
			r.pauseBlockedCode(t.Context())
			switch mode {
			case "paused":
				e.Paused = true
			case "stop":
				e.StopRequested = true
			case "control":
				e.ControlRevision++
			case "unknown-publication":
				e.CodePublications = []CodePublication{{State: "unknown"}}
			case "unknown-review":
				e.CodeReviews = []CodeReview{{State: "pending"}}
			case "expired":
				if e.DeliveryRecovery != nil {
					e.DeliveryRecovery.StartedAt = time.Now().Add(-2 * time.Minute)
				}
			case "scope-invalid":
				bad := scope
				bad.Truncated = true
				r.RefreshObservation(t.Context(), bad, nil)
			case "session":
				r.host.CheckRecovery = func(context.Context) error { return errors.New("unsettled session") }
			case "tool":
				r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
			case "freeze":
				r.host.CheckRecovery = func(context.Context) error { r.Freeze(true); return nil }
			case "save":
				r.host.Save = func(e Execution) error {
					if e.Phase == "running" {
						return errors.New("save failed")
					}
					return nil
				}
			case "resume":
				r.host.Resume = func(context.Context) error { *starts++; return errors.New("resume result unknown") }
			case "ownership":
				a.observation.Responsibility = taskapi.ResponsibilityLost
			case "permission":
				a.observation.Allowed = []taskapi.AuthorityAction{taskapi.ReleaseResponsibility}
			case "missing-handoff":
				e.HandoffSeq = 0
			case "unsettled":
				e.LocalSettled = false
			case "changed-submission":
				e.DeliveryRecovery.SubmissionID = "other"
			}
			a.readErr = nil
			a.observation.ObservedAt = time.Now().UTC()
			if mode == "stale-grant" {
				a.observation.ObservedAt = e.DeliveryRecovery.StartedAt.Add(-time.Second)
			}
			a.observation.Maintenance.DueAt = time.Now().Add(30 * time.Second)
			r.codeMaintenanceRetryAt = time.Time{}
			r.maintainCode(t.Context())
			if mode == "pause-after-inspection" {
				e.Paused = true
				e.ControlRevision++
			}
			scope.ObservedAt = time.Now().UTC()
			for range 2 {
				r.RefreshObservation(t.Context(), scope, nil)
			}
			if r.Admitted() || a.writes != 1 || mode == "resume" && *starts != 1 || mode != "resume" && *starts != 0 {
				t.Fatal("unsafe recovery", e.Phase, *starts)
			}
		})
	}
}

// Drive the production ticker across the original 30s backoff. A successful
// scope observation at 49s (as in round 20) is not proof of responsibility.
func TestCodeMaintenanceRecoveryClock(t *testing.T) {
	for _, tc := range []struct {
		reason      string
		recoverable bool
	}{
		{"", true}, {"", false},
		{"unclassified", true}, {"unclassified", false},
		{"timeout", true}, {"unavailable", true}, {"permission_denied", false},
	} {
		recoverable := tc.recoverable
		synctest.Test(t, func(t *testing.T) {
			r, scope, _, starts := scopeRecoveryFixture()
			r.ctx, r.cancel = context.WithCancel(t.Context())
			r.done = make(chan struct{})
			r.record.Authority.Maintenance = taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: time.Now()}
			a := &maintenanceRecoveryAuthority{observation: *r.record.Authority, writeErr: taskapi.ErrOutcomeUnknown, readErr: taskapi.ErrUnavailable}
			r.host.Code.Authority = a
			if tc.reason != "" {
				a.readErr = &codeapi.OperationError{Failure: codeapi.Failure{Stage: "task_read", Reason: tc.reason}, Cause: errors.New(tc.reason)}
				if tc.reason == "unclassified" {
					r.RefreshObservation(t.Context(), taskapi.Observation{}, a.readErr)
					time.Sleep(5 * time.Second)
				}
			}
			a.onRead = func() {
				if recoverable && a.reads == 3 {
					a.readErr = nil
					a.observation.ObservedAt = time.Now()
					a.observation.ValidUntil = time.Now().Add(time.Minute)
					a.observation.Maintenance.DueAt = time.Now().Add(30 * time.Second)
				}
			}
			go r.maintain()
			defer func() { r.cancel(); <-r.done }()
			synctest.Wait()
			time.Sleep(15 * time.Second)
			synctest.Wait()
			first := r.Snapshot()
			if tc.reason == "permission_denied" {
				time.Sleep(40 * time.Second)
				synctest.Wait()
				if first.checkingAuthority(time.Now()) || a.reads != 1 || a.writes != 1 || *starts != 0 {
					t.Fatal("retried denied observation", a.reads)
				}
				return
			}
			if tc.reason == "unclassified" {
				r.RefreshObservation(t.Context(), taskapi.Observation{}, a.readErr)
			}
			time.Sleep(35 * time.Second)
			synctest.Wait()
			scope.ObservedAt = time.Now()
			r.RefreshObservation(t.Context(), scope, nil)
			blocked := r.Snapshot()
			r.mu.Lock()
			writes, reads := a.writes, a.reads
			r.mu.Unlock()
			if tc.reason == "unclassified" && (first.ScopeFailure == nil || blocked.DeliveryRecovery == nil || blocked.DeliveryRecovery.StartedAt != first.ScopeFailure.ObservedAt) {
				t.Fatal("lost original scope window")
			}
			if blocked.PendingID == "" || blocked.PendingID != first.PendingID || writes != 1 || reads != 2 || *starts != 0 || !blocked.checkingDeliveryAuthority(time.Now()) {
				t.Fatal("wrong owner before second retry", writes, reads, blocked.Phase)
			}
			time.Sleep(12 * time.Second)
			synctest.Wait()
			scope.ObservedAt = time.Now()
			r.RefreshObservation(t.Context(), scope, nil)
			if recoverable {
				if *starts != 1 || !r.Admitted() || r.Snapshot().WorkID != blocked.WorkID || a.writes != 1 || a.reads != 3 || a.request.ClaimRef != first.Claim || a.request.AcquireRequestID != "" {
					t.Fatal("did not recover once", *starts, a.reads, a.writes)
				}
				return
			}
			time.Sleep(30 * time.Second)
			synctest.Wait()
			e := r.Snapshot()
			next := e.CodeReviewNext(r.definition, time.Now())
			if next == nil || next.Owner != "operator" || next.Action != "reconcile" || next.OperationID != blocked.PendingID || *starts != 0 || r.Admitted() || a.writes != 1 {
				t.Fatal("original uncertainty not escalated", next)
			}
			if a.reads != 3 {
				t.Fatal("inspection continued past deadline", a.reads)
			}
		})
	}
}

func TestWorkerAdmissionDuringHeartbeat(t *testing.T) {
	for _, mode := range []string{"renew", "inspected", "unresolved", "revoke", "cancel", "pause", "expired", "save-failed"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, _, a, _ := scopeRecoveryFixture()
				a.grant.Maintenance = taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: time.Now()}
				next := &revisionAuthority{next: a.grant}
				next.next.Maintenance.DueAt = time.Now().Add(30 * time.Second)
				if mode == "revoke" {
					next.next.Allowed = []taskapi.AuthorityAction{taskapi.ReleaseResponsibility}
				}
				r.host.Code.Authority = next
				if mode == "inspected" {
					r.host.Code.Authority = &maintenanceRecoveryAuthority{observation: next.next, writeErr: taskapi.ErrOutcomeUnknown}
				}
				if mode == "unresolved" {
					next.err = taskapi.ErrOutcomeUnknown
				}
				release := make(chan struct{})
				r.host.Save = func(e Execution) error {
					if e.PendingID == "" || e.RenewalFailure != nil {
						<-release
						if mode == "save-failed" {
							return errors.New("storage unavailable")
						}
					}
					return nil
				}
				go r.maintainCode(t.Context())
				synctest.Wait()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				result := make(chan error, 1)
				go func() { result <- r.CheckWorkerAdmission(ctx) }()
				synctest.Wait()
				if r.Admitted() || len(result) != 0 {
					t.Fatal("worker decided before heartbeat persisted")
				}
				switch mode {
				case "cancel":
					cancel()
					synctest.Wait()
					if len(result) == 0 {
						t.Fatal("canceled request still waiting")
					}
				case "pause":
					r.Freeze(true)
				case "expired":
					time.Sleep(time.Until(next.next.ValidUntil))
				}
				close(release)
				err := <-result
				if (err == nil) != (mode == "renew" || mode == "inspected") || mode == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal("worker admission", err)
				}
			})
		})
	}
}

// The next heartbeat can publish its intent before the waiting tool is
// scheduled again. Only the last persisted grant may admit the operation.
func TestWorkerAdmissionSuccessiveHeartbeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, _, _ := scopeRecoveryFixture()
		grant := r.admission.Load()
		first, second := make(chan struct{}), make(chan struct{})
		r.admission.Store(&executionAdmission{maintenanceDone: first})
		result := make(chan error, 1)
		go func() { result <- r.CheckWorkerAdmission(t.Context()) }()
		synctest.Wait()
		r.admission.Store(&executionAdmission{maintenanceDone: second})
		close(first)
		synctest.Wait()
		if len(result) != 0 {
			t.Fatal("decided while next heartbeat still pending")
		}
		r.admission.Store(grant)
		close(second)
		if err := <-result; err != nil {
			t.Fatal("missed renewed grant", err)
		}
	})
}
