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

func TestCodeAcceptanceReferencesKeepVerificationGates(t *testing.T) {
	for _, mode := range []string{"target-input", "foreign-review", "unknown-review", "wrong-commit", "worker", "executor", "external", "failed", "resolution", "decision", "revision", "pause", "revoked", "takeover", "head", "target-identity", "unknown-transition"} {
		t.Run(mode, func(t *testing.T) {
			h, authority, reviews := codeAcceptanceFixture(t)
			a, ref := authorReference(codeAcceptance(h, "ready_for_review"))
			by, revision := codeReviewer(h), h.r.Snapshot().Revision
			switch mode {
			case "target-input":
				a.Checks[0].TargetInput = true
			case "foreign-review":
				ref.ReviewRequestID = "native-review"
			case "unknown-review":
				h.r.mu.Lock()
				h.r.record.CodeReviews[0].State = "pending"
				h.r.mu.Unlock()
			case "wrong-commit":
				ref.Commit = h.g.base
			case "worker":
				by = "agent:" + h.r.Worker().AgentID + "/" + h.r.Worker().MembershipID
			case "executor":
				a.Checks[0].Executor = "another-member"
			case "external":
				a.Checks[0].Source, a.Checks[0].Executor = "manual", "actual-human"
			case "failed":
				a.Checks[0].Result = "failed"
			case "resolution":
				h.r.mu.Lock()
				h.r.record.Delivery.Unverified = []string{"missing check"}
				a.DeliveryDigest = DeliveryDigest(h.r.assignment.Task, h.r.record.Delivery)
				h.r.mu.Unlock()
			case "decision":
				a.Decision = "accepted"
			case "revision":
				revision++
			case "pause":
				if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
				revision = h.r.Snapshot().Revision
			case "revoked":
				h.r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
			case "takeover":
				authority.ended.Store(true)
			case "head":
				h.g.git("push", "--force", "origin", h.g.base+":refs/heads/"+h.r.Snapshot().CodePreparation.Request.Branch.Name)
			case "target-identity":
				reviews.mu.Lock()
				reviews.current.Target.Branch.Name = "foreign-target"
				reviews.mu.Unlock()
			case "unknown-transition":
				h.r.mu.Lock()
				h.r.record.CodeTransitions = append(h.r.record.CodeTransitions, CodeTransition{State: "pending", Request: taskapi.AuthorityTransition{RequestID: "original-unknown"}})
				h.r.mu.Unlock()
			}
			if err := h.r.AcceptReport(t.Context(), "reject", by, revision, a, &ref); err == nil {
				t.Fatal("invalid verification admitted")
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
