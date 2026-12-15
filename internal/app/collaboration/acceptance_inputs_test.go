package collaboration

import (
	"errors"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func authorReference(a AcceptanceInput) (AcceptanceInput, AcceptanceReference) {
	ref := AcceptanceReference{Stage: codeapi.VerifyAuthor, ReviewRequestID: "review-one", Commit: a.Subject.Version.ID}
	a.Subject = nil
	a.Checks = append([]AcceptanceCheck(nil), a.Checks...)
	a.Checks[0].Executor = ""
	return a, ref
}

func TestCodeAcceptanceReferencesOriginalReceiptAndRestart(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "compact-first", true: "complete-first"}[legacy], func(t *testing.T) {
			h, _, _ := codeAcceptanceFixture(t)
			h.r.host.Code.Closure.SafeTaskCompletion = true
			h.r.host.Code.Closure.TargetProtection = true
			h.r.host.Code.MergeCommit = true
			h.r.host.Code.ManagedWrites = true
			h.r.host.Code.Merges = &MergeCoordinator{}
			full := codeAcceptance(h, "ready_for_review")
			a, ref := authorReference(full)
			revision := h.r.Snapshot().Revision
			if legacy {
				if err := h.r.Accept(t.Context(), "ready", codeReviewer(h), revision, full); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.r.AcceptReport(t.Context(), "ready", codeReviewer(h), revision, a, &ref); err != nil {
				t.Fatal(err)
			}
			if err := h.r.Accept(t.Context(), "ready", codeReviewer(h), revision, full); err != nil {
				t.Fatal("complete retry", err)
			}
			before := h.r.Snapshot().Acceptances[0]
			if !reflect.DeepEqual(before.AcceptanceInput, full) || before.Verifier == nil || *before.Verifier != h.r.Lead() {
				t.Fatal("lost exact subject or verifier", before)
			}
			// Formal rework changes phase/epoch. Old responses must still recover
			// before current revision, grants, delivery or remote observation.
			if err := h.r.RequestChanges(t.Context(), "rework", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: full.DeliveryID, AcceptanceID: "ready", Kind: "verification", Summary: "Inspect an additional property"}); err != nil {
				t.Fatal(err)
			}
			completionRestart(t, h)
			if err := h.r.AcceptReport(t.Context(), "ready", codeReviewer(h), revision, a, &ref); err != nil {
				t.Fatal("original receipt after rework/restart", err)
			}
			h.r.mu.Lock()
			h.r.record.CodeReviews[0].Snapshot.Target.Version.ID = "later-target"
			h.r.record.DeliveryID = "later-delivery"
			h.r.record.Paused = true
			h.r.mu.Unlock()
			if err := h.r.AcceptReport(t.Context(), "ready", codeReviewer(h), revision, a, &ref); err != nil {
				t.Fatal("receipt depends on current state", err)
			}
			for _, mode := range []string{"review", "commit", "body", "revision", "reviewer", "stage", "target-input"} {
				q, selected, rev, by := a, ref, revision, codeReviewer(h)
				q.Checks = append([]AcceptanceCheck(nil), a.Checks...)
				switch mode {
				case "review":
					selected.ReviewRequestID = "other"
				case "commit":
					selected.Commit = "other"
				case "body":
					q.Summary = "other"
				case "revision":
					rev++
				case "reviewer":
					by = "another-operator"
				case "stage":
					selected.Stage = codeapi.VerifyResult
				case "target-input":
					q.Checks[0].TargetInput = true
				}
				if err := h.r.AcceptReport(t.Context(), "ready", by, rev, q, &selected); err == nil {
					t.Fatal("changed original input accepted", mode)
				}
			}
			if got := h.r.Snapshot().Acceptances; len(got) != 1 || !reflect.DeepEqual(got[0], before) {
				t.Fatal("historical conclusion changed")
			}
		})
	}
}

func TestCodeAcceptanceReferencesLocalGates(t *testing.T) {
	// Resolve against a real publication and delivery. Each rejection owns its
	// record and must precede candidate inspection, even for a pending write.
	h, _, _ := codeAcceptanceFixture(t)
	for _, tc := range []struct {
		mode, reason, field string
	}{
		{"target-input", "acceptance_reference_invalid", "acceptance.checks.target_input"},
		{"foreign-review", "acceptance_reference_invalid", "acceptance.subject"},
		{"unknown-review", "acceptance_reference_invalid", "acceptance.subject"},
		{"wrong-commit", "acceptance_reference_invalid", "acceptance.subject"},
		{"executor", ReasonAcceptanceChecks, "acceptance.checks.executor"},
		{"revision", ReasonRevisionConflict, "expected_revision"},
		{"unknown-transition", "code_transition_unknown", "operation_id"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			r := Runner{
				ctx:        t.Context(),
				definition: h.r.definition,
				assignment: h.r.assignment,
				record:     h.r.Snapshot(),
				host: ExecutionHost{Code: h.r.host.Code, CheckTechnical: func() error {
					return errors.New("invalid input reached candidate inspection")
				}},
			}
			a, ref := authorReference(codeAcceptance(h, "ready_for_review"))
			revision := r.record.Revision
			id, outcome := "reject", "not_applied"
			switch tc.mode {
			case "target-input":
				a.Checks[0].TargetInput = true
			case "foreign-review":
				ref.ReviewRequestID = "native-review"
			case "unknown-review":
				r.record.CodeReviews[0].State = "pending"
			case "wrong-commit":
				ref.Commit = h.g.base
			case "executor":
				a.Checks[0].Executor = "another-member"
			case "revision":
				revision++
			case "unknown-transition":
				id, outcome = "original-unknown", "unknown"
				r.record.CodeTransitions = append(r.record.CodeTransitions, CodeTransition{State: "pending", Request: taskapi.AuthorityTransition{RequestID: "original-unknown"}})
			}
			err := r.AcceptReport(t.Context(), "reject", codeReviewer(h), revision, a, &ref)
			var d *Diagnostic
			if !errors.As(err, &d) || d.Reason != tc.reason || d.Field != tc.field || d.OperationID != id || d.Outcome != outcome {
				t.Fatalf("unexpected rejection: %#v", err)
			}
			if len(r.Snapshot().Acceptances) != 0 {
				t.Fatal("rejected conclusion persisted")
			}
		})
	}
}

func TestCodeAcceptanceReferencesKeepVerificationGates(t *testing.T) {
	for _, mode := range []string{"pause", "revoked", "takeover", "head"} {
		t.Run(mode, func(t *testing.T) {
			h, authority, _ := codeAcceptanceFixture(t)
			a, ref := authorReference(codeAcceptance(h, "ready_for_review"))
			switch mode {
			case "pause":
				if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
			case "revoked":
				h.r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
			case "takeover":
				authority.ended.Store(true)
			case "head":
				h.g.git("push", "--force", "origin", h.g.base+":refs/heads/"+h.r.Snapshot().CodePreparation.Request.Branch.Name)
			}
			err := h.r.AcceptReport(t.Context(), "reject", codeReviewer(h), h.r.Snapshot().Revision, a, &ref)
			switch mode {
			case "pause":
				var d *Diagnostic
				if !errors.As(err, &d) || d.Reason != ReasonExecutionPaused {
					t.Fatal("expected paused execution", err)
				}
			case "revoked":
				if !errors.Is(err, taskapi.ErrPermissionDenied) {
					t.Fatal("expected permission denied", err)
				}
			case "takeover":
				if !errors.Is(err, taskapi.ErrOwnershipLost) {
					t.Fatal("expected ownership lost", err)
				}
			case "head":
				var op *codeapi.OperationError
				if !errors.As(err, &op) || op.Failure.Reason != "candidate_changed" {
					t.Fatal("expected changed candidate", err)
				}
			}
			if len(h.r.Snapshot().Acceptances) != 0 {
				t.Fatal("rejected conclusion persisted")
			}
		})
	}
}

func TestCodeAcceptanceReferencesTargetAdvance(t *testing.T) {
	h, _, reviews := codeAcceptanceFixture(t)
	reviews.mu.Lock()
	reviews.current.Target.Version.ID = "actual-new-target"
	observed := reviews.current
	reviews.mu.Unlock()
	full := codeAcceptance(h, "ready_for_review")
	a, ref := authorReference(full)
	// Ordinary checks bind SameCandidate, regardless of the observed target tip.
	if err := h.r.AcceptReport(t.Context(), "ordinary", codeReviewer(h), h.r.Snapshot().Revision, a, &ref); err != nil {
		t.Fatal(err)
	}
	full.Checks[0].TargetInput = true
	if err := h.r.AcceptReport(t.Context(), "stale", codeReviewer(h), h.r.Snapshot().Revision, full, nil); err == nil {
		t.Fatal("old target input admitted")
	}
	// Complete subject on the actual newly checked target keeps SameVersion.
	full.Subject.Snapshot = observed
	if err := h.r.AcceptReport(t.Context(), "fresh", codeReviewer(h), h.r.Snapshot().Revision, full, nil); err != nil {
		t.Fatal("complete current target rejected", err)
	}
}

func TestCodeAcceptanceReferencesMergeResultAndCompletion(t *testing.T) {
	h, v, authority := completionFixture(t)
	full := resultAcceptance(t, h) // Actually checks an independent Git clone.
	a := full
	a.Subject = nil
	a.Checks = append([]AcceptanceCheck(nil), full.Checks...)
	a.Checks[0].Executor = ""
	ref := AcceptanceReference{Stage: codeapi.VerifyResult, MergeRequestID: full.Subject.MergeRequestID, Commit: full.Subject.Version.ID}
	for _, mode := range []string{"missing", "unknown", "commit", "stage"} {
		q := ref
		oldState := h.r.Snapshot().CodeMerges[0].State
		switch mode {
		case "missing":
			q.MergeRequestID = "foreign"
		case "unknown":
			h.r.mu.Lock()
			h.r.record.CodeMerges[0].State = codeapi.MergePending
			h.r.mu.Unlock()
		case "commit":
			q.Commit = h.g.base
		case "stage":
			q.Stage = codeapi.VerifyAuthor
		}
		if err := h.r.AcceptReport(t.Context(), "invalid-result", codeReviewer(h), h.r.Snapshot().Revision, a, &q); err == nil {
			t.Fatal(mode)
		}
		h.r.mu.Lock()
		h.r.record.CodeMerges[0].State = oldState
		h.r.mu.Unlock()
	}
	revision := h.r.Snapshot().Revision
	if err := h.r.AcceptReport(t.Context(), "result-accepted", codeReviewer(h), revision, a, &ref); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Accept(t.Context(), "result-accepted", codeReviewer(h), revision, full); err != nil {
		t.Fatal("complete retry", err)
	}
	if err := finishResult(h); err != nil {
		t.Fatal(err)
	}
	completionRestart(t, h)
	if err := h.r.AcceptReport(t.Context(), "result-accepted", codeReviewer(h), revision, a, &ref); err != nil {
		t.Fatal("completed original receipt", err)
	}
	if !h.r.Snapshot().BusinessCompleted() || v.writes.Load() != 1 || authority.writes.Load() != 1 {
		t.Fatal("merge/completion replayed")
	}
}

func TestCodeAcceptanceReportPreservesExternalExecutor(t *testing.T) {
	h, _, _ := codeAcceptanceFixture(t)
	a := codeAcceptance(h, "needs_verification")
	a.Checks[0].Source, a.Checks[0].Executor = "manual", "actual-external-reviewer"
	if err := h.r.AcceptReport(t.Context(), "external-report", codeReviewer(h), h.r.Snapshot().Revision, a, nil); err != nil {
		t.Fatal(err)
	}
	if h.r.Snapshot().Acceptances[0].Checks[0].Executor != "actual-external-reviewer" {
		t.Fatal("external report rebound")
	}
	a.Checks[0].Source, a.Checks[0].Executor = "independent_execution", ""
	if err := h.r.AcceptReport(t.Context(), "human-report", "actual-operator", h.r.Snapshot().Revision, a, nil); err == nil || errors.Is(err, codeapi.ErrUnsupported) {
		t.Fatal("human executor silently fabricated", err)
	}
}
