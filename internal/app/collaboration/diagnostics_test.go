package collaboration

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestAcceptanceMissingIndicesCanBeCorrectedWithoutSavingRejectedIntent(t *testing.T) {
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{}, "same original", "same original", "third requirement")
	e := r.Snapshot()
	a := testAcceptance(e)
	a.Resolutions = []AcceptanceResolution{{Index: 1, Original: e.Delivery.Unverified[1], Outcome: "verified", Reason: "Actual fixture check", Evidence: []string{"fixture://check-1"}}}
	before, _ := json.Marshal(e)
	err := r.Accept(t.Context(), "correctable", "lead", e.Revision, a)
	var d *Diagnostic
	if !errors.Is(err, taskapi.ErrConflict) || !errors.As(err, &d) || d.Reason != ReasonAcceptanceChecks || d.Field != "acceptance.resolutions" || d.OperationID != "correctable" || d.Outcome != "not_applied" || !reflect.DeepEqual(d.MissingIndices, []int{0, 2}) || !strings.Contains(d.Hint, "Do not repeat the unchanged request") {
		t.Fatal(err, d)
	}
	after, _ := json.Marshal(r.Snapshot())
	if string(after) != string(before) {
		t.Fatal("missing resolutions saved an intent or changed execution")
	}
	// The reviewer supplies actual evidence; the diagnostic supplies positions only.
	for _, index := range d.MissingIndices {
		a.Resolutions = append(a.Resolutions, AcceptanceResolution{Index: index, Original: e.Delivery.Unverified[index], Outcome: "verified", Reason: "Actual fixture verification", Evidence: []string{"fixture://supplemental-check"}})
	}
	if err := r.Accept(t.Context(), "correctable", "lead", e.Revision, a); err != nil {
		t.Fatal("corrected not_applied request", err)
	}
	if got := r.Snapshot(); len(got.Acceptances) != 1 || len(got.Acceptances[0].Resolutions) != 3 || got.FinishID != "" {
		t.Fatal("acceptance must save full evidence without finishing", got)
	}
}

func TestAcceptanceResolutionDiagnosticPositions(t *testing.T) {
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{}, "first", "second")
	e := r.Snapshot()
	for _, tc := range []struct {
		name, field, hint string
		indices           []int
		wrongOriginal     bool
	}{
		{"negative", "acceptance.resolutions[0].index", "valid zero-based indices are 0 through 1", []int{-1}, false},
		{"past-end", "acceptance.resolutions[0].index", "valid zero-based indices are 0 through 1", []int{2}, false},
		{"duplicate", "acceptance.resolutions[1].index", "delivery.unverified[1] is already resolved", []int{1, 1}, false},
		{"wrong-original", "acceptance.resolutions[0].original", "exactly match delivery.unverified[1]", []int{1}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testAcceptance(e)
			for _, index := range tc.indices {
				original := "wrong original"
				if index >= 0 && index < len(e.Delivery.Unverified) && !tc.wrongOriginal {
					original = e.Delivery.Unverified[index]
				}
				a.Resolutions = append(a.Resolutions, AcceptanceResolution{Index: index, Original: original, Outcome: "verified", Reason: "Fixture evidence", Evidence: []string{"fixture://check"}})
			}
			err := r.Accept(t.Context(), "bad-resolution", "lead", e.Revision, a)
			var d *Diagnostic
			if !errors.Is(err, taskapi.ErrInvalid) || !errors.As(err, &d) || d.Field != tc.field || !strings.Contains(d.Hint, tc.hint) || len(d.MissingIndices) != 0 || d.Outcome != "not_applied" || d.OperationID != "bad-resolution" {
				t.Fatal(err, d)
			}
		})
	}
	if len(r.Snapshot().Acceptances) != 0 {
		t.Fatal("invalid resolutions saved")
	}
}

func TestAcceptanceMissingIndicesBudget(t *testing.T) {
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{})
	for _, count := range []int{0, 64, 65} {
		e := r.Snapshot()
		e.Delivery.Unverified = make([]string, count)
		a := testAcceptance(e)
		err := validateAcceptance(a, e)
		if count == 0 {
			if err != nil {
				t.Fatal("no unverified items require no resolutions", err)
			}
			continue
		}
		var d *Diagnostic
		if !errors.As(err, &d) || len(d.MissingIndices) != 64 || strings.Contains(d.Hint, "incomplete (first 64 only)") != (count > 64) {
			t.Fatal(count, err)
		}
		for index, missing := range d.MissingIndices {
			if index != missing {
				t.Fatal("not original zero-based positions", d)
			}
		}
	}
}

func TestFinishPreconditionDiagnosticsPreserveExecution(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		change       func(*Runner, *string, *string)
	}{
		{"missing", ReasonAcceptanceMissing, func(_ *Runner, _, id *string) { *id = "" }},
		{"invented", ReasonAcceptanceNotFound, func(_ *Runner, _, id *string) { *id = "invented" }},
		{"stale", ReasonAcceptanceStale, func(r *Runner, _, _ *string) { r.record.AcceptanceEpoch++ }},
		{"decision", ReasonAcceptanceDecision, func(r *Runner, _, _ *string) { r.record.Acceptances[0].Decision = "needs_verification" }},
		{"delivery", ReasonDeliveryMismatch, func(_ *Runner, delivery, _ *string) { *delivery = "old-version" }},
		{"pause-before-missing", ReasonExecutionPaused, func(r *Runner, _, id *string) { r.record.Paused = true; *id = "" }},
		{"stop-before-missing", ReasonExecutionStopped, func(r *Runner, _, id *string) { r.record.StopRequested = true; *id = "" }},
		{"unknown-before-invalid-ref", ReasonNativeUnknown, func(r *Runner, delivery, id *string) {
			r.record.PendingID = "original-native-write"
			r.record.Phase = "outcome_unknown"
			*id = "invented"
			*delivery = "old"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &executionSource{}
			r := deliveredRunner(t, s, ExecutionHost{})
			id := saveExecutionAcceptance(t, r, "lead")
			delivery := r.Snapshot().DeliveryID
			tc.change(r, &delivery, &id)
			before, _ := json.Marshal(r.Snapshot())
			err := r.Finish(t.Context(), "finish", "lead", taskapi.CloseCompleted, delivery, id)
			var d *Diagnostic
			if !errors.As(err, &d) || d.Reason != tc.reason || d.Hint == "" {
				t.Fatal(err)
			}
			if tc.reason == ReasonNativeUnknown {
				if !errors.Is(err, taskapi.ErrConflict) || d.Outcome != "unknown" || d.OperationID != "original-native-write" {
					t.Fatal(d)
				}
			} else if !errors.Is(err, taskapi.ErrConflict) || d.Outcome != "not_applied" || d.OperationID != "finish" {
				t.Fatal(d)
			}
			after, _ := json.Marshal(r.Snapshot())
			if string(before) != string(after) || s.transitioned.Load() != 0 {
				t.Fatal("precondition changed execution or issued native write")
			}
		})
	}
}

func TestAcceptanceDiagnosticIdentifiesActualEvidenceField(t *testing.T) {
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{}, "required integration check")
	e := r.Snapshot()
	a := testAcceptance(e)
	for _, tc := range []struct {
		field  string
		change func(*AcceptanceInput)
	}{
		{"acceptance.resolutions", func(*AcceptanceInput) {}},
		{"acceptance.checks[0].result", func(a *AcceptanceInput) { a.Checks[0].Result = "failed" }},
		{"acceptance.checks[0].commit", func(a *AcceptanceInput) { a.Checks[0].Commit = "old" }},
	} {
		a = testAcceptance(e)
		tc.change(&a)
		err := r.Accept(t.Context(), "review", "lead", e.Revision, a)
		var d *Diagnostic
		if !errors.As(err, &d) || d.Field != tc.field || d.OperationID != "review" || d.Outcome != "not_applied" {
			t.Fatal(err)
		}
	}
	if err := r.Accept(t.Context(), "review", "lead", e.Revision+1, a); err == nil {
		t.Fatal("stale revision accepted")
	} else {
		var d *Diagnostic
		if !errors.As(err, &d) || d.Reason != ReasonRevisionConflict || *d.ExpectedVersion != e.Revision+1 || *d.ActualVersion != e.Revision {
			t.Fatal(err)
		}
	}
}

func TestFinishDiagnosticDistinguishesSavedAttemptAndUnknownNativeWrite(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "prewrite", true: "native"}[native], func(t *testing.T) {
			s := &executionSource{}
			r := deliveredRunner(t, s, ExecutionHost{})
			id := saveExecutionAcceptance(t, r, "lead")
			if native {
				s.transitionErr = taskapi.ErrOutcomeUnknown
			} else {
				s.scope = func(int) error { return errors.New("private-native-path-and-secret") }
			}
			err := r.Finish(t.Context(), "finish-original", "lead", taskapi.CloseCompleted, "delivery", id)
			var d *Diagnostic
			if !errors.As(err, &d) || d.OperationID != "finish-original" || d.Outcome == "not_applied" || strings.Contains(err.Error(), "private-native-path") {
				t.Fatal(err)
			}
			e := r.Snapshot()
			f := e.FinishReceipts["finish-original"]
			if f.NativeStarted != native || f.FailureStage == "" {
				t.Fatal(f)
			}
			if native && (d.Outcome != "unknown" || d.Reason != ReasonNativeUnknown) || !native && (d.Outcome != "attempt_saved" || d.Reason != "finish_prewrite_failed") {
				t.Fatal(d)
			}
		})
	}
}

func TestTechnicalDiagnosticsSafetyPrecedesChangedArguments(t *testing.T) {
	for _, action := range []string{"acceptance", "delivery", "request_changes"} {
		for _, unknown := range []bool{false, true} {
			t.Run(action+map[bool]string{false: "/paused", true: "/unknown"}[unknown], func(t *testing.T) {
				r := deliveredRunner(t, &executionSource{}, ExecutionHost{})
				if unknown {
					r.record.PendingID = "original-native"
					r.record.Phase = "outcome_unknown"
				} else {
					r.record.Paused = true
				}
				before, _ := json.Marshal(r.Snapshot())
				var err error
				switch action {
				case "acceptance":
					err = r.Accept(t.Context(), "new-review", "lead", 999, AcceptanceInput{})
				case "delivery":
					err = r.DeliverRevision(t.Context(), "new-delivery", "worker", 999, "wrong", taskapi.Delivery{})
				case "request_changes":
					err = r.RequestChanges(t.Context(), "new-request", "lead", 999, TechnicalInput{DeliveryID: "wrong", AcceptanceID: "invented", Kind: "verification", Summary: "check"})
				}
				var d *Diagnostic
				want := ReasonExecutionPaused
				if unknown {
					want = ReasonNativeUnknown
				}
				if !errors.As(err, &d) || d.Reason != want {
					t.Fatal(err)
				}
				after, _ := json.Marshal(r.Snapshot())
				if string(before) != string(after) {
					t.Fatal("rejection changed execution")
				}
			})
		}
	}
}

func TestAcceptanceDiagnosticDoesNotInventUnverifiedItems(t *testing.T) {
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{})
	e := r.Snapshot()
	a := testAcceptance(e)
	a.Resolutions = []AcceptanceResolution{{Index: 0, Original: e.Delivery.VerificationRefs[0], Outcome: "verified", Reason: "author reference is not an unresolved requirement", Evidence: []string{"fixture://check"}}}
	err := r.Accept(t.Context(), "review", "lead", e.Revision, a)
	var d *Diagnostic
	if !errors.As(err, &d) || d.Reason != ReasonAcceptanceChecks || d.Field != "acceptance.resolutions[0].index" || !strings.Contains(d.Hint, "resolutions must be empty") {
		t.Fatal(err)
	}
	if len(r.Snapshot().Acceptances) != 0 {
		t.Fatal("invented requirement saved")
	}
}

func TestFinishUnknownDiagnosticPreservesOriginalSentinelsAndIntent(t *testing.T) {
	s := &executionSource{}
	r := deliveredRunner(t, s, ExecutionHost{})
	aid := saveExecutionAcceptance(t, r, "lead")
	s.transitionErr = taskapi.ErrOutcomeUnknown
	if err := r.Finish(t.Context(), "original", "lead", taskapi.CloseCompleted, "delivery", aid); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	before, _ := json.Marshal(r.Snapshot())
	for _, tc := range []struct {
		id    string
		cause error
	}{{"original", taskapi.ErrOutcomeUnknown}, {"new-probe", taskapi.ErrConflict}} {
		err := r.Finish(t.Context(), tc.id, "lead", taskapi.CloseCompleted, "delivery", aid)
		var d *Diagnostic
		if !errors.Is(err, tc.cause) || !errors.As(err, &d) || d.Reason != ReasonNativeUnknown || d.Outcome != "unknown" || d.OperationID != "original" {
			t.Fatal(err)
		}
	}
	after, _ := json.Marshal(r.Snapshot())
	if string(before) != string(after) || s.transitioned.Load() != 1 {
		t.Fatal("unknown native close replayed")
	}
}

func TestTechnicalContentionHasSpecificDiagnostic(t *testing.T) {
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{})
	e := r.Snapshot()
	r.controlMu.Lock()
	err := r.Accept(t.Context(), "review", "lead", e.Revision, testAcceptance(e))
	r.controlMu.Unlock()
	var d *Diagnostic
	if !errors.Is(err, taskapi.ErrConflict) || !errors.As(err, &d) || d.Reason != ReasonOperationPending || d.Outcome != "not_applied" {
		t.Fatal(err)
	}
	if len(r.Snapshot().Acceptances) != 0 {
		t.Fatal("contention saved acceptance")
	}
}
