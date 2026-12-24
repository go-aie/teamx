package room

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
)

// Rebuild missing inputs from the same saved facts used for human notices.
// Include archived executions: retirement can precede the final summary.
// Room event receipts survive consumption, lost replies and dispatcher restart.
func (s *service) syncReviewedInputs(ctx context.Context, in collaboration.ProgressInput, progress collaboration.Progress) error {
	runs := make(map[string]collaboration.Execution)
	for _, e := range in.Executions {
		if e.ServiceReviewed(in.Definition) {
			runs[e.Assignment.ID] = e
		}
	}
	var result error
	for _, p := range progress.Tasks {
		e, ok := runs[p.AssignmentID]
		if !ok || e.Assignment.Task != p.Task || slices.Contains(in.Stopped, p.Task) || e.Delivery == nil || e.Paused || e.StopRequested || e.ControlPending != "" {
			continue
		}
		n := p.Next
		if p.Stage == "completed" && p.Task == in.Definition.Integration {
			n = collaboration.ProgressNext{Owner: "lead", Action: "report_result", AssignmentID: p.AssignmentID, CodeReferences: collaboration.CodeReferences{DeliveryID: e.DeliveryID, OperationID: e.FinishID}}
		}
		if n.Owner != "lead" || n.AssignmentID != p.AssignmentID || n.DeliveryID != e.DeliveryID {
			continue
		}
		// Initial delivery and its repair must use the identical original receipt.
		if n.Action == "verify_delivery" && e.Phase == "delivery_ready" && n.OperationID == "" {
			result = errors.Join(result, s.collaborationDeliveryReady(ctx, in.Definition, e, in.Scope.Tasks))
			continue
		}
		var input, previous string
		var handoff *collaboration.HandoffEvidence
		if p.Code != nil {
			handoff = p.Code.HandoffEvidence
		}
		switch n.Action {
		case "verify_delivery":
			previous = priorAuthorVerdict(e)
			if handoff != nil && handoff.Reason == "target_input_changed" && e.CodeReviewObservation != nil {
				input = e.CodeReviewObservation.Snapshot.Target.Version.ID
			}
		case "request_changes", "prepare_review", "merge", "verify_merge_result", "report_result":
		default:
			continue
		}
		key := fmt.Sprintf("%q", []string{n.Action, n.DeliveryID, n.AcceptanceID, n.MergeRequestID, n.OperationID, input, previous})
		// An invalidated verdict can require another review of the same PR
		// even if the Lead already consumed a recheck for that verdict.
		// Keep existing receipt IDs for unchanged acceptance rounds.
		if n.Action == "verify_delivery" && len(e.Acceptances) > 0 {
			last := e.Acceptances[len(e.Acceptances)-1]
			if last.DeliveryID == e.DeliveryID && last.Epoch != e.AcceptanceEpoch {
				key += fmt.Sprintf(" epoch=%d", e.AcceptanceEpoch)
			}
		}
		if retry := e.AcceptanceRetryID(); retry != "" && n.Action == "verify_delivery" {
			target := s.target(in.Definition.Lead.MembershipID)
			if target.IsZero() {
				continue
			}
			status, err := target.Call[MemberStatus](ctx, InspectMember{in.Definition.Lead})
			if err != nil || status.Active || status.Stopping || status.Paused {
				continue
			}
			if r := s.collaborationExecution(p.AssignmentID); r != nil && r.Snapshot().AcceptanceRetryID() != retry {
				continue
			}
			key += fmt.Sprintf(" retry=%q", retry)
		}
		id := collaborationDerivedID("review", key, p.AssignmentID)
		event := RoomEvent{ID: id, Kind: "attention_required", OperationID: id, ResultVersion: 1, ResultRef: "assignment:" + p.AssignmentID, Targets: []string{in.Definition.Lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}
		_, err := callRoomWrite[PostReceipt](ctx, s.room, AppendRoomEvent{reuseReviewedSummary: true, RoomIdentity: in.Definition.Lead.RoomIdentity, Event: event, Summary: reviewedInputSummary(e, n, handoff, p.Reasons, in.Scope.Tasks), CreatedAt: e.DeliveryAt})
		result = errors.Join(result, err)
	}
	return result
}

// A target-dependent verdict may expire while all ready checks remain reusable.
func priorAuthorVerdict(e collaboration.Execution) string {
	if count := len(e.Acceptances); count > 0 {
		if a := e.Acceptances[count-1]; a.DeliveryID == e.DeliveryID && a.Decision == "accepted" {
			return a.ID
		}
	}
	return ""
}

// Use public references and the frozen plan shared with the Lead. Author
// evidence and native snapshots stay behind Assignment access checks.
func reviewedInputSummary(e collaboration.Execution, n collaboration.ProgressNext, h *collaboration.HandoffEvidence, reasons []collaboration.ProgressReason, tasks []taskapi.Task) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Assignment %s · %s/%s delivery_id=%q", n.AssignmentID, n.Owner, n.Action, n.DeliveryID)
	if n.OperationID != "" {
		fmt.Fprintf(&b, " operation_id=%q", n.OperationID)
	}
	if n.Action == "report_result" {
		return b.String() + ". Check all selected tasks, dependencies, integration, settlement and unresolved work in overview before reporting. Reuse your accepted independent merge_result checks for the same commit and unchanged verification conditions. Reporting alone requires no rerun."
	}
	fmt.Fprintf(&b, " revision=%d", e.Revision)
	incomplete := e.Revision == 0 || n.DeliveryID == ""
	if n.AcceptanceID != "" {
		fmt.Fprintf(&b, " acceptance_id=%q", n.AcceptanceID)
	}
	switch n.Action {
	case "verify_delivery":
		fmt.Fprintf(&b, " stage=author commit=%q pr_request_id=%q unverified_count=%d.", e.Delivery.Commit, n.ReviewRequestID, len(e.Delivery.Unverified))
		incomplete = incomplete || n.ReviewRequestID == "" || len(e.Delivery.Unverified) > 0 || e.Delivery.Commit == ""
		if h != nil {
			if previous := priorAuthorVerdict(e); previous != "" {
				fmt.Fprintf(&b, " Reverify after prior verdict %q.", previous)
			}
			writeHandoffChecks(&b, e, h)
			if len(h.ReusableChecks) > 0 {
				b.WriteString(" Copy your reusable checks into acceptance.checks without rerunning unchanged tests.")
			}
			b.WriteString(" Complete missing checks, recheck affected inputs and resolve pending items before saving a separate accepted author verdict.")
		} else {
			b.WriteString(" Independently verify this exact author candidate against both the task and applicable Epic requirements in collaboration overview (tasks[].body and acceptance). Request changes for unmet requirements even if self-tests pass.")
			if e.Phase == "delivery_ready" {
				b.WriteString(" If ready for handoff, submit the checks and evidence with collaboration acceptance (decision=ready_for_review). Confirm the saved verdict before ending this turn.")
			}
		}
	case "merge":
		incomplete = incomplete || n.AcceptanceID == ""
		b.WriteString(". Explicitly request managed merge with this accepted author verdict. Authorization and gates are rechecked on write. " + mergeOutputHint)
	case "verify_merge_result":
		fmt.Fprintf(&b, " stage=merge_result merge_request_id=%q", n.MergeRequestID)
		result := ""
		for _, m := range e.CodeMerges {
			if m.Assignment != e.Assignment || m.Request.RequestID != n.MergeRequestID || m.Input.DeliveryID != n.DeliveryID || m.State != codeapi.MergeApplied {
				continue
			}
			if r := m.Receipt; r != nil && r.RequestID == n.MergeRequestID && r.State == codeapi.MergeApplied && r.Result != nil {
				result = r.Result.ID
				break
			}
		}
		incomplete = incomplete || result == "" || n.MergeRequestID == ""
		fmt.Fprintf(&b, " commit=%q. Independently verify the exact applied result.", result)
	case "request_changes", "prepare_review":
		for _, r := range reasons {
			if r.Owner == n.Owner {
				fmt.Fprintf(&b, " reason=%q", r.Code)
				break
			}
		}
		b.WriteString(". Use the original Assignment and PR.")
	}
	if incomplete {
		b.WriteString(" Read missing evidence in collaboration status --assignment " + n.AssignmentID + " before acting.")
	} else {
		b.WriteString(" Snapshot only. If stale, changed or incomplete, read collaboration status --assignment " + n.AssignmentID + ".")
	}
	// The derived task carries the frozen plan criteria. Never quote a prefix
	// that could drop a qualification or a required human decision.
	ref := e.Assignment.Task
	if ref.Provider == "builtin" && ref.NativeID == localtasks.IntegrationID && (n.Action == "verify_delivery" || n.Action == "verify_merge_result") {
		if n.Action == "verify_delivery" {
			b.WriteString(" " + integrationDecisionRule)
		}
		const label = "\nFrozen plan acceptance:\n"
		for _, task := range tasks {
			if task.Ref == ref && task.Acceptance != "" && b.Len()+len(label)+len(task.Acceptance) <= maxTextBytes {
				return b.String() + label + task.Acceptance
			}
		}
		b.WriteString(" Read the full frozen plan with collaboration tasks material before deciding.")
	}
	return b.String()
}

func writeHandoffChecks(b *strings.Builder, e collaboration.Execution, h *collaboration.HandoffEvidence) {
	fmt.Fprintf(b, " ready=%q reusable=%v recheck=%v pending_unverified=%v", h.AcceptanceID, h.ReusableChecks, h.Recheck, h.Pending)
	if h.Reason != "" {
		fmt.Fprintf(b, " reason=%s", h.Reason)
	}
	for _, a := range e.Acceptances {
		if a.ID != h.AcceptanceID || a.DeliveryID != e.DeliveryID {
			continue
		}
		for i, c := range a.Checks {
			if i == 4 {
				b.WriteString(" (more checks in status)")
				break
			}
			fmt.Fprintf(b, " check[%d]=%s", i, c.Source)
			if a.Verifier != nil && c.Executor == "agent:"+a.Verifier.AgentID+"/"+a.Verifier.MembershipID {
				fmt.Fprintf(b, "/%q", c.Executor)
			} else {
				b.WriteString("/executor-in-status")
			}
		}
		break
	}
	b.WriteString(".")
}
