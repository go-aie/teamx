package collaboration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type revisionAuthority struct {
	taskapi.Authority
	next  taskapi.AuthorityObservation
	err   error
	calls int
}

type maintenanceRecoveryAuthority struct {
	taskapi.Authority
	observation       taskapi.AuthorityObservation
	writeErr, readErr error
	writes, reads     int
	request           taskapi.InspectRequest
}

func (a *maintenanceRecoveryAuthority) Maintain(context.Context, taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	a.writes++
	return a.observation, a.writeErr
}
func (a *maintenanceRecoveryAuthority) Observe(_ context.Context, q taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	a.reads++
	a.request = q
	return a.observation, a.readErr
}

func TestCodeMaintenanceLostResponseInspectsOriginalGrant(t *testing.T) {
	now := time.Now().UTC()
	task := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "1"}
	grant := taskapi.AuthorityObservation{Task: task, ClaimRef: "original", Responsibility: taskapi.ResponsibilityHeld, Allowed: []taskapi.AuthorityAction{taskapi.EditCode}, ObservedAt: now, ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: now}}
	a := &maintenanceRecoveryAuthority{observation: grant, writeErr: taskapi.ErrOutcomeUnknown}
	a.observation.ValidUntil = now.Add(5 * time.Minute)
	a.observation.Maintenance.DueAt = now.Add(30 * time.Second)
	r := &Runner{definition: Definition{CodePolicy: &CodePolicy{}}, assignment: Assignment{Task: task}, record: Execution{Version: 1, Phase: "running", Revision: 7, Claim: grant.ClaimRef, Authority: &grant, UpdatedAt: now}, host: ExecutionHost{Code: &CodeServices{Authority: a}, Save: func(Execution) error { return nil }}}
	r.maintenanceReady.Store(true)
	r.maintainCode(t.Context())
	if a.writes != 1 || a.reads != 1 || r.record.Phase != "running" || r.record.PendingID != "" || r.record.Error != "" || r.record.RenewalFailure != nil || !r.record.Authority.ValidUntil.Equal(a.observation.ValidUntil) {
		t.Fatalf("lost heartbeat response wedged original execution: writes=%d reads=%d phase=%s pending=%s error=%s", a.writes, a.reads, r.record.Phase, r.record.PendingID, r.record.Error)
	}
	r.maintainCode(t.Context())
	if a.writes != 1 || a.reads != 1 {
		t.Fatal("original heartbeat replayed after inspection", a.writes, a.reads)
	}
	if a.request.Task != task || a.request.ClaimRef != grant.ClaimRef || a.request.AcquireRequestID != "" {
		t.Fatal("maintenance inspection replaced original responsibility", a.request)
	}
}

func TestCodeMaintenancePendingRecoveryPreservesControls(t *testing.T) {
	for _, mode := range []string{"held", "ended", "lost", "foreign", "expired", "read-failed", "permission", "other-pending", "stop"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now().UTC()
			task := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "1"}
			grant := taskapi.AuthorityObservation{Task: task, ClaimRef: "original", Responsibility: taskapi.ResponsibilityHeld, Allowed: []taskapi.AuthorityAction{taskapi.EditCode}, ObservedAt: now, ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: now}}
			a := &maintenanceRecoveryAuthority{observation: grant}
			a.observation.Maintenance.DueAt = now.Add(30 * time.Second)
			r := &Runner{definition: Definition{CodePolicy: &CodePolicy{}}, assignment: Assignment{Task: task}, record: Execution{Version: 1, Phase: "blocked", Error: "code_authority_requires_reconciliation", LocalSettled: true, Revision: 7, Claim: grant.ClaimRef, Authority: &grant, PendingID: "original-maintain", PendingAction: "maintain"}, host: ExecutionHost{Code: &CodeServices{Authority: a}, Save: func(Execution) error { return nil }}}
			r.maintenanceReady.Store(true)
			switch mode {
			case "ended":
				a.observation.Responsibility = taskapi.ResponsibilityEnded
			case "lost":
				a.observation.Responsibility = taskapi.ResponsibilityLost
			case "foreign":
				a.observation.ClaimRef = "other"
			case "expired":
				a.observation.ValidUntil = now.Add(-time.Second)
			case "read-failed":
				a.readErr = taskapi.ErrUnavailable
			case "permission":
				a.readErr = taskapi.ErrPermissionDenied
			case "other-pending":
				r.record.PendingAction = "release_responsibility"
			case "stop":
				r.record.StopRequested, r.record.Paused, r.record.Phase = true, true, "stopping"
			}
			r.maintainCode(t.Context())
			if a.writes != 0 || !r.record.LocalSettled || r.Admitted() {
				t.Fatal("inspection replayed heartbeat or resumed worker", a.writes, r.record.Phase)
			}
			if mode == "held" && (r.record.PendingID != "" || r.record.Phase != "paused" || !r.record.Paused) || mode == "stop" && (!r.record.StopRequested || !r.record.Paused || r.record.Phase != "stopping") {
				t.Fatal("original controls lost", r.record.Phase, r.record.PendingID)
			}
			if mode == "ended" || mode == "lost" {
				if r.record.PendingID != "" || r.record.Authority.Responsibility != a.observation.Responsibility || r.record.RenewalFailure.Reason != "ownership_lost" {
					t.Fatal("terminal original responsibility not preserved")
				}
			} else if mode != "held" && mode != "stop" && r.record.PendingID != "original-maintain" {
				t.Fatal("unverified pending action cleared")
			}
			before := a.reads
			r.maintainCode(t.Context())
			if a.writes != 0 || a.reads != before {
				t.Fatal("inspection lacked backoff or terminal ownership was retried", a.writes, a.reads)
			}
			if mode == "read-failed" {
				r.codeMaintenanceRetryAt = time.Time{}
				a.readErr = nil
				r.maintainCode(t.Context())
				if a.reads != before+1 || r.record.PendingID != "" || !r.record.Paused || r.record.Phase != "paused" || a.writes != 0 {
					t.Fatal("transient read failure could not recover original owner")
				}
			}
		})
	}
}

func TestCodeMaintenanceFailureRetainsOriginalStage(t *testing.T) {
	now := time.Now().UTC()
	task := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "1"}
	grant := taskapi.AuthorityObservation{Task: task, ClaimRef: "original", Responsibility: taskapi.ResponsibilityHeld, Allowed: []taskapi.AuthorityAction{taskapi.EditCode}, ObservedAt: now, ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: now}}
	a := &maintenanceRecoveryAuthority{observation: grant, writeErr: &codeapi.OperationError{Failure: codeapi.Failure{Stage: "heartbeat", Reason: "timeout"}, Cause: context.DeadlineExceeded}, readErr: taskapi.ErrUnavailable}
	r := &Runner{definition: Definition{CodePolicy: &CodePolicy{}}, assignment: Assignment{Task: task}, record: Execution{Version: 1, Phase: "running", Claim: grant.ClaimRef, Authority: &grant}, host: ExecutionHost{Code: &CodeServices{Authority: a}, Save: func(Execution) error { return nil }}}
	r.maintenanceReady.Store(true)
	r.maintainCode(t.Context())
	f := r.record.RenewalFailure
	if f == nil || f.Stage != "heartbeat" || f.Reason != "timeout" || !f.OutcomeUnknown || r.record.RecoveryFailure == nil || r.record.RecoveryFailure.Stage != "authority_observe" || r.record.PendingID == "" {
		t.Fatal("original maintenance failure or read failure was discarded", f, r.record.RecoveryFailure)
	}
}

func (a *revisionAuthority) Observe(context.Context, taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	a.calls++
	return a.next, a.err
}
func (a *revisionAuthority) Maintain(context.Context, taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	a.calls++
	return a.next, a.err
}

func TestCodeMaintenancePreservesOnlyUnchangedGrantRevision(t *testing.T) {
	for _, kind := range []taskapi.MaintenanceKind{taskapi.ObserveAuthority, taskapi.MaintainAuthority} {
		for _, change := range []string{"timestamps", "action_order", "actions", "facts", "expired", "unknown", "save_failed"} {
			t.Run(string(kind)+"/"+change, func(t *testing.T) {
				now := time.Now().UTC()
				task := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "1"}
				old := taskapi.AuthorityObservation{Task: task, ClaimRef: "private-original", Responsibility: taskapi.ResponsibilityHeld,
					Allowed: []taskapi.AuthorityAction{taskapi.EditCode, taskapi.ReleaseResponsibility}, ObservedAt: now.Add(-time.Second), ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: kind, DueAt: now}}
				a := &revisionAuthority{next: old}
				a.next.ObservedAt = now
				a.next.ValidUntil = now.Add(2 * time.Minute)
				a.next.Maintenance.DueAt = now.Add(time.Minute)
				switch change {
				case "action_order":
					a.next.Allowed = []taskapi.AuthorityAction{taskapi.ReleaseResponsibility, taskapi.EditCode}
				case "actions":
					a.next.Allowed = []taskapi.AuthorityAction{taskapi.ReleaseResponsibility}
				case "facts":
					a.next.Fact = &taskapi.Task{Ref: task, State: taskapi.Open, Title: "Changed requirement"}
				case "expired":
					old.ValidUntil = now.Add(-time.Second)
				case "unknown":
					a.err = taskapi.ErrOutcomeUnknown
				}
				var saved []Execution
				r := &Runner{definition: Definition{CodePolicy: &CodePolicy{}}, assignment: Assignment{ID: "assignment", Task: task},
					record: Execution{Version: 1, Revision: 7, Phase: "running", Claim: old.ClaimRef, Authority: &old, UpdatedAt: now},
					host: ExecutionHost{Code: &CodeServices{Authority: a}, Save: func(e Execution) error {
						saved = append(saved, cloneExecution(e))
						if change == "save_failed" {
							return errors.New("disk unavailable")
						}
						return nil
					}}}
				r.maintenanceReady.Store(true)
				r.maintainCode(t.Context())
				want := uint64(8)
				if change == "timestamps" || change == "action_order" {
					want = 7
				}
				if r.record.Revision != want || len(saved) == 0 {
					t.Fatalf("revision=%d want=%d saves=%d", r.record.Revision, want, len(saved))
				}
				if change == "timestamps" && (!r.record.Authority.ValidUntil.Equal(a.next.ValidUntil) || r.record.PendingID != "") {
					t.Fatal("freshness or original intent not settled")
				}
				if change == "unknown" || change == "save_failed" {
					if r.record.Phase != "blocked" {
						t.Fatal("failure did not block admission")
					}
				}
				if kind == taskapi.MaintainAuthority && change == "unknown" {
					if saved[0].PendingAction != "maintain" || saved[0].PendingID == "" || saved[0].Revision != 7 {
						t.Fatal("pending intent not durable")
					}
					r.maintainCode(t.Context())
					if a.calls != 2 {
						t.Fatal("unknown maintenance replayed")
					}
				}
			})
		}
	}
}

func TestLeaseAndScopeRefreshDoNotInvalidateAcceptance(t *testing.T) {
	s := &executionSource{}
	r := deliveredRunner(t, s, ExecutionHost{})
	before := r.Snapshot()
	o, err := s.ReadScope(t.Context(), taskapi.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	r.RefreshObservation(t.Context(), o, nil)
	r.mu.Lock()
	r.renewLease(t.Context())
	r.mu.Unlock()
	if r.Snapshot().Revision != before.Revision {
		t.Fatal("timestamp refresh invalidated checked delivery")
	}
	if err := r.Accept(t.Context(), "checked-before-refresh", "operator", before.Revision, testAcceptance(before)); err != nil {
		t.Fatal(err)
	}
	accepted := r.Snapshot()
	if accepted.Revision <= before.Revision {
		t.Fatal("business write did not advance revision")
	}
	r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
	if r.Snapshot().Revision <= accepted.Revision || r.Snapshot().Phase != "blocked" {
		t.Fatal("failed scope observation did not invalidate admission")
	}
}

func TestCodeBlockedSettlementAndRepeatedFactsAreIdempotent(t *testing.T) {
	pauses, saves := 0, 0
	r := &Runner{definition: Definition{CodePolicy: &CodePolicy{}}, record: Execution{Version: 1, Phase: "blocked", Revision: 7, Error: "code_review_requires_reconciliation"}, host: ExecutionHost{
		Pause: func(context.Context) error { pauses++; return nil },
		Save:  func(Execution) error { saves++; return nil },
	}}
	r.maintenanceReady.Store(true)
	for range 5 {
		r.pauseBlockedCode(t.Context())
		r.refreshCodeFacts(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
	}
	if pauses != 1 || saves != 1 || r.record.Revision != 8 || !r.record.LocalSettled || r.record.Error != "code_review_requires_reconciliation" {
		t.Fatal(pauses, saves, r.record.Revision, r.record.Error)
	}
}
