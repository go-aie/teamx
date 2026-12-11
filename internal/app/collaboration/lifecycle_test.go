package collaboration

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCodeReportingDoesNotGrantExecution(t *testing.T) {
	for _, phase := range []string{"running", "waiting", "delivery_ready", "blocked", "awaiting_review", "merged_awaiting_verification", "submitted", "completed", "released", "stopping", "finalizing"} {
		t.Run(phase, func(t *testing.T) {
			// No authority/preparation is present: a progress report must not
			// manufacture coding, platform-write or dependency-release rights.
			r := &Runner{definition: Definition{CodePolicy: &CodePolicy{}}, record: Execution{Phase: phase, HandoffSeq: 1}}
			r.publishAdmission()
			reportable := phase == "running" || phase == "waiting" || phase == "delivery_ready" || phase == "blocked" || phase == "awaiting_review" || phase == "merged_awaiting_verification"
			if r.CanReport() != reportable || r.Admitted() {
				t.Fatal("reporting confused with code execution admission", phase, r.CanReport(), r.Admitted())
			}
			r.Freeze(true)
			if r.CanReport() {
				t.Fatal("report bypassed external pause")
			}
			r.Freeze(false)
			r.record.StopRequested = true
			r.publishAdmission()
			if r.CanReport() {
				t.Fatal("report bypassed stopping")
			}
			r.record.StopRequested, r.record.HandoffSeq = false, 0
			r.publishAdmission()
			if r.CanReport() {
				t.Fatal("report admitted without original handoff")
			}
		})
	}
}

// Freeze the v1 lifecycle's distinct meanings before adding a code policy.
// In particular, a settled pause/delivery must retain authority, a submission
// must retain its slot, and releasing responsibility must not assert success.
func TestExecutionLegacyLifecycleDecisions(t *testing.T) {
	for _, tc := range []struct {
		phase                                  string
		coding, maintain, observe, ended, done bool
		archiveWhenSettled                     bool
	}{
		{"reserved", false, true, false, false, false, false},
		{"claiming", false, true, false, false, false, false},
		{"claim_unknown", false, true, false, false, false, false},
		{"handing_off", false, true, true, false, false, false},
		{"running", true, true, true, false, false, false},
		{"waiting", true, true, true, false, false, false},
		{"needs_attention", true, true, true, false, false, false},
		{"delivery_ready", false, true, true, false, false, false},
		{"paused", false, true, true, false, false, false},
		{"blocked", false, true, true, false, false, false},
		{"stopping", false, true, true, false, false, false},
		{"finalizing", false, true, true, false, false, false},
		{"outcome_unknown", false, true, true, false, false, false},
		{"submitted", false, false, false, true, false, false},
		{"completed", false, false, false, true, true, true},
		{"released", false, false, false, true, false, true},
		{"rejected", false, false, false, true, false, true},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			e := Execution{Version: 1, Phase: tc.phase, Claim: "private-reference"}
			if e.codingPhaseAllowed() != tc.coding || e.CodingEnded() != tc.ended || e.BusinessCompleted() != tc.done || e.Terminal() != tc.ended {
				t.Fatal("coding/completion semantics changed", e)
			}
			if e.needsClaimMaintenance() != tc.maintain || e.needsClaimObservation() != tc.observe {
				t.Fatal("legacy responsibility lifecycle changed", e)
			}
			if e.CanArchive() {
				t.Fatal("unsettled execution can retire", e)
			}
			e.LocalSettled, e.Paused = true, true
			if e.CanArchive() != tc.archiveWhenSettled || e.codingPhaseAllowed() || e.needsClaimMaintenance() != tc.maintain || e.needsClaimObservation() != tc.observe {
				t.Fatal("physical settlement or pause changed responsibility", e)
			}
			e.Claim = ""
			if e.needsClaimMaintenance() {
				t.Fatal("maintenance without private authority", e)
			}
		})
	}
}

func TestExecutionLegacyCodingWindowAndReporting(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name                string
		expires, observed   time.Time
		allowed, renewalDue bool
	}{
		{"live", now.Add(5 * time.Minute), now, true, false},
		{"renewal-boundary", now.Add(2 * time.Minute), now, true, true},
		{"safe-window-boundary", now.Add(30 * time.Second), now, false, true},
		{"above-safe-window", now.Add(30*time.Second + time.Nanosecond), now, true, true},
		{"expired", now.Add(-time.Second), now, false, true},
		{"missing-lease", time.Time{}, now, false, true},
		{"missing-observation", now.Add(5 * time.Minute), time.Time{}, false, false},
		{"stale-observation", now.Add(5 * time.Minute), now.Add(-time.Minute), false, false},
		{"fresh-observation", now.Add(5 * time.Minute), now.Add(-time.Minute + time.Nanosecond), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &executionAdmission{coding: true, expires: tc.expires, observed: tc.observed}
			if a.allowsCoding(now) != tc.allowed || legacyRenewalDue(tc.expires, now) != tc.renewalDue {
				t.Fatal("legacy lease/freshness boundary changed", a)
			}
		})
	}
	var absent *executionAdmission
	if absent.allowsCoding(now) {
		t.Fatal("unreconciled execution admitted")
	}
	for _, phase := range []string{"running", "delivery_ready", "blocked", "submitted", "completed"} {
		r := &Runner{record: Execution{Phase: phase, HandoffSeq: 1, ExpiresAt: now.Add(5 * time.Minute), ObservedAt: now}}
		r.publishAdmission()
		if r.Admitted() != (phase == "running") || r.CanReport() != (phase == "running" || phase == "delivery_ready" || phase == "blocked") {
			t.Fatal("coding and report grants conflated", phase)
		}
		r.Freeze(true)
		if r.Admitted() || r.CanReport() {
			t.Fatal("external pause lost priority", phase)
		}
	}
}

func TestExecutionLegacySubmissionRecoveryKeepsResponsibility(t *testing.T) {
	s := &executionSource{}
	var inspections, starts atomic.Int32
	s.inspect = func(taskapi.InspectRequest) (taskapi.ClaimResult, error) {
		inspections.Add(1)
		v := s.result()
		v.Ownership = taskapi.Submitted
		return v, nil
	}
	r := executionFixture(t, s, ExecutionHost{Start: func(context.Context) error { starts.Add(1); return nil }})
	// Restore a legacy submitted record with its original private responsibility.
	r.mu.Lock()
	r.record.Phase, r.record.Claim = "submitted", "private-reference"
	r.record.HandoffSeq, r.record.LocalSettled = 7, true
	r.publishAdmission()
	r.maintenanceReady.Store(true)
	r.mu.Unlock()
	r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
	if err := r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.Control(t.Context(), "continue", "continue", 0); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("legacy submission resumed editing", err)
	}
	before := r.Snapshot()
	if before.Phase != "submitted" || before.BusinessCompleted() || before.CanArchive() || r.Admitted() || r.CanReport() || inspections.Load() != 0 || starts.Load() != 0 || s.acquired.Load() != 0 || s.transitioned.Load() != 0 {
		t.Fatal("recovery consumed or replaced submission", before.View())
	}
	if err := r.Stop(t.Context(), "release-submission"); err != nil {
		t.Fatal(err)
	}
	after := r.Snapshot()
	if after.Phase != "released" || after.BusinessCompleted() || !after.CanArchive() || after.Claim != before.Claim || after.HandoffSeq != before.HandoffSeq || s.transitioned.Load() != 1 || s.lastAction.Load() != taskapi.ReleaseSubmission {
		t.Fatal("explicit stop did not settle original submission", after.View())
	}
}
