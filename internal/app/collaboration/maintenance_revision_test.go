package collaboration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type revisionAuthority struct {
	taskapi.Authority
	next  taskapi.AuthorityObservation
	err   error
	calls int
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
					if a.calls != 1 {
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
