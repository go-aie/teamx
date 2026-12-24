package collaboration

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// CodeActionBasis extends original action receipts, not technical Acceptance.
// Only core entry points construct it; it is not an HTTP/CLI input contract.
type CodeActionBasis struct {
	Kind           string             `json:"kind,omitempty"`  // reviewed, automatic
	Actor          string             `json:"actor,omitempty"` // verifier, policy, service
	DeliveryID     string             `json:"delivery_id,omitempty"`
	DeliveryDigest string             `json:"delivery_digest,omitempty"`
	Epoch          uint64             `json:"epoch,omitempty"`
	AcceptanceID   string             `json:"acceptance_id,omitempty"`
	MergeRequestID string             `json:"merge_request_id,omitempty"`
	Result         codeapi.VersionRef `json:"result,omitzero"`
}

func automaticTask(d Definition, e Execution) bool {
	mode, err := d.EffectiveCodeMergeMode(e.Assignment.Task)
	return err == nil && mode == SubtaskMergeAuto
}

// AutomaticUnverifiedHint also describes the current next step in Room status.
const AutomaticUnverifiedHint = "Every delivery.unverified entry blocks automatic handoff, even after Lead resolution. For request_changes kind=verification, ask the author to put verified evidence in author_checks and only out-of-scope reminders in notes. Keep unresolved task requirements in unverified. Ask the user for missing decisions before repeating verification. Use kind=rework for code changes."

func validateAuthorChecks(d taskapi.Delivery, requirePassed bool) error {
	if len(d.AuthorChecks) > 64 {
		return taskapi.ErrInvalid
	}
	passed := false
	for i, c := range d.AuthorChecks {
		if d.Commit == "" && c.Commit != "" {
			return rejected(taskapi.ErrInvalid, "author_checks_invalid", fmt.Sprintf("author_checks[%d].commit", i), "Omit commit from managed author checks, including supplemental verification. TeamX binds checks to the exact version using checked_digest.", "")
		}
		if c.Commit != d.Commit || !boundedText(c.Description, 4096) || !slices.Contains([]string{"passed", "failed", "pending"}, c.Result) {
			return rejected(taskapi.ErrInvalid, "author_checks_invalid", "delivery.author_checks", "Report actual checks and evidence on the exact delivered commit; author identity comes from the worker.", "")
		}
		if !boundedList(c.Evidence, 16, true) {
			return rejected(taskapi.ErrInvalid, "author_checks_invalid", fmt.Sprintf("delivery.author_checks[%d].evidence", i), "Provide 1 to 16 nonblank evidence strings of at most 4096 bytes each. Skip blank output lines and keep verification_refs.", "")
		}
		passed = passed || c.Required && c.Result == "passed"
		if requirePassed && (c.Result == "failed" || c.Required && c.Result != "passed") {
			return rejected(codeapi.ErrConflict, "author_checks_incomplete", fmt.Sprintf("delivery.author_checks[%d].result", i), "Required author checks must pass and no failed check may be ignored. Use request_changes for supplemental verification or rework.", "")
		}
	}
	if requirePassed && !passed {
		return rejected(codeapi.ErrConflict, "author_checks_incomplete", "delivery.author_checks", "Automatic handoff needs at least one required passed author check with evidence. Use request_changes to supplement the report.", "")
	}
	if requirePassed && len(d.Unverified) != 0 {
		return rejected(codeapi.ErrConflict, "author_checks_incomplete", "delivery.unverified", AutomaticUnverifiedHint, "")
	}
	return nil
}

func (e Execution) actionBasis(acceptance string, automatic bool, action taskapi.Action) CodeActionBasis {
	if !automatic && e.Version == 1 {
		return CodeActionBasis{} // Preserve old strict receipts and their format.
	}
	b := CodeActionBasis{Kind: "reviewed", Actor: "verifier", AcceptanceID: acceptance, DeliveryID: e.DeliveryID, DeliveryDigest: DeliveryDigest(e.Assignment.Task, e.Delivery), Epoch: e.AcceptanceEpoch}
	if automatic {
		b.Kind, b.Actor, b.AcceptanceID = "automatic", "policy", ""
		if action == taskapi.CloseCompleted {
			if m := e.appliedMerge(); m != nil && m.Receipt.Result != nil {
				b.MergeRequestID, b.Result = m.Request.RequestID, *m.Receipt.Result
			}
		}
	}
	return b
}

// All admission, completion and dependency consumers use this same predicate.
// MergeReview is an author accepted conclusion; Submit and CloseCompleted keep
// their existing independent handoff/result acceptance contracts.
func (e Execution) requireCodeBasis(d Definition, b CodeActionBasis, acceptance string, action taskapi.Action, id string) error {
	if b.Actor == "service" {
		expected, err := e.reviewedServiceBasis(d, action)
		if err != nil || expected != b || acceptance != b.AcceptanceID {
			return codeapi.ErrConflict
		}
		return nil
	}
	if b.Kind == "automatic" {
		if !automaticTask(d, e) || e.Version < 2 || b.Actor != "policy" || acceptance != "" || b.AcceptanceID != "" || b.DeliveryID != e.DeliveryID || b.DeliveryDigest != DeliveryDigest(e.Assignment.Task, e.Delivery) || b.Epoch != e.AcceptanceEpoch || e.TechnicalID != "" || e.Delivery == nil || e.Delivery.ReviewSnapshot == nil {
			return codeapi.ErrConflict
		}
		s := e.currentCodeReview()
		if s == nil || !s.SameCandidate(*e.Delivery.ReviewSnapshot) || s.Target.Branch != d.CodePolicy.Epic {
			return codeapi.ErrConflict
		}
		if err := validateAuthorChecks(*e.Delivery, true); err != nil {
			return err
		}
		if a := e.currentAcceptance(); a != nil && (a.Decision == "needs_verification" || a.Decision == "changes_requested") {
			return rejected(codeapi.ErrConflict, "automatic_technical_blocker", "acceptance_id", "Preserve the recorded technical blocker and request formal supplemental verification or rework on this Assignment.", id)
		}
		if action == taskapi.CloseCompleted {
			m := e.appliedMerge()
			if m == nil || m.Receipt.Result == nil || b.MergeRequestID != m.Request.RequestID || b.Result != *m.Receipt.Result || m.Input.DeliveryID != b.DeliveryID || m.Basis.Kind != "automatic" || m.Basis.DeliveryDigest != b.DeliveryDigest || m.Basis.Epoch != b.Epoch || !m.Request.Expected.SameCandidate(*s) {
				return codeapi.ErrConflict
			}
		} else if b.MergeRequestID != "" || b.Result != (codeapi.VersionRef{}) {
			return codeapi.ErrConflict
		}
		return nil
	}
	if b != (CodeActionBasis{}) {
		if e.Version < 2 || b.Kind != "reviewed" || b.Actor != "verifier" || b.AcceptanceID != acceptance || b.DeliveryID != e.DeliveryID || b.DeliveryDigest != DeliveryDigest(e.Assignment.Task, e.Delivery) || b.Epoch != e.AcceptanceEpoch || b.MergeRequestID != "" || b.Result != (codeapi.VersionRef{}) {
			return codeapi.ErrConflict
		}
	}
	if action == taskapi.Action(taskapi.MergeReview) {
		a := e.currentAcceptance()
		if a == nil || a.Decision != "accepted" || a.Subject == nil || a.Subject.Stage != codeapi.VerifyAuthor {
			return rejected(codeapi.ErrConflict, ReasonAcceptanceStale, "acceptance_id", "After handoff, independently verify the exact author candidate and save an accepted author conclusion through the existing acceptance path. ready_for_review only authorizes handoff. Then follow next; the final authorization card appears only after this conclusion and author settlement. Do not wait for authorization before saving the required conclusion.", id)
		}
		if a.ID != acceptance {
			return rejected(codeapi.ErrConflict, ReasonAcceptanceStale, "acceptance_id", "An accepted conclusion for this author candidate is already saved. ready_for_review only authorizes handoff. Follow current guidance without repeating acceptance. Only for Lead-owned merge use its delivery_id and acceptance_id together.", id)
		}
		return nil
	}
	return e.requireAcceptance(acceptance, action, id)
}

func (e Execution) completedCodeBasis(d Definition) bool {
	c := e.CodeCompletion
	m := e.appliedMerge()
	if !e.BusinessCompleted() || !e.LocalSettled || c == nil || c.State != "applied" || c.Receipt == nil || m == nil || m.Receipt.Result == nil || e.Delivery == nil || c.Assignment != e.Assignment || m.Assignment != e.Assignment || c.Claim != e.Claim || c.Bindings != m.Bindings || c.BindingID != m.BindingID || !reflect.DeepEqual(c.Request.Merge, *m.Receipt) || c.Request.Task != e.Assignment.Task || c.Receipt.Task != e.Assignment.Task || c.Receipt.Fact.Ref != e.Assignment.Task || c.Receipt.Fact.State != taskapi.Completed || c.Receipt.Fact.Claimed || c.Receipt.Fact.Handoff != nil || c.Receipt.RequestID != c.Request.RequestID || c.Receipt.MergeRequestID != m.Request.RequestID || m.Receipt.AuthorHead.ID != e.Delivery.Commit {
		return false
	}
	f, ok := e.FinishReceipts[string(c.Request.RequestID)]
	if e.ServiceReviewed(d) && (f.Basis.Actor != "service" || f.By != "" || !f.NativeStarted || !f.ResultVerified || f.Action != taskapi.CloseCompleted || !e.validServiceReceipt(string(c.Request.RequestID), f)) {
		return false
	}
	return ok && f.Done && !f.Superseded && (f.Basis.Kind != "automatic" || f.By == "" && f.ResultVerified) && e.requireCodeBasis(d, f.Basis, f.AcceptanceID, taskapi.CloseCompleted, string(c.Request.RequestID)) == nil
}

// These Go-only host entry points construct policy identity and basis inside
// the Runner. Public worker/Lead actions never accept an automatic flag/basis.
// AdvanceCode owns scheduling and stable IDs; public preflight stays closed.
func (r *Runner) SubmitAutomatic(ctx context.Context, id string) error {
	r.mu.Lock()
	e := cloneExecution(r.record)
	r.mu.Unlock()
	return r.submitCodeWithBasis(ctx, id, "", taskapi.Submit, true, e.DeliveryID, "")
}

func (r *Runner) MergeAutomatic(ctx context.Context, id string) error {
	r.mu.Lock()
	e := cloneExecution(r.record)
	revision := e.Revision
	for _, m := range e.CodeMerges {
		if m.Request.RequestID == id {
			revision = m.Revision
		}
	}
	r.mu.Unlock()
	return r.mergeCode(ctx, id, "", revision, MergeInput{DeliveryID: e.DeliveryID}, automaticMerge)
}

func (r *Runner) FinishAutomatic(ctx context.Context, id string) error {
	r.mu.Lock()
	e := cloneExecution(r.record)
	r.mu.Unlock()
	return r.finishCodeWithBasis(ctx, id, "", true, e.DeliveryID, "")
}
