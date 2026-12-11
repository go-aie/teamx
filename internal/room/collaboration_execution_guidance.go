package room

import (
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// Called only after the original caller/Assignment access checks. Read only
// local controls, never ProgressInput, peer materials, tools or remote facts.
func (m *roomManager) collaborationExecutionView(e collaboration.Execution) collaboration.ExecutionView {
	v := e.View()
	m.mu.Lock()
	c, err := m.loadCollaborationControl(e.Assignment.Worker.RoomIdentity)
	m.mu.Unlock()
	if err == nil {
		v.Guidance = localCollaborationExecutionGuidance(e, v, c)
	}
	return v
}

func localCollaborationExecutionGuidance(e collaboration.Execution, v collaboration.ExecutionView, c collaborationControl) *collaboration.ExecutionGuidance {
	guide := func(owner, id, hint string) *collaboration.ExecutionGuidance {
		return &collaboration.ExecutionGuidance{Owner: owner, OperationID: id, Hint: hint}
	}
	// An uncertain receipt survives controls and terminal phases. Do not infer
	// a write outcome from Error, Failure.Reason, a timeout or a paused runner.
	uncertain := func(id string) *collaboration.ExecutionGuidance {
		hint := "The original operation is unresolved. Do not call finish or start any new write, replace its ID, or resume the worker. Only the operator may inspect the original receipt through the existing read-only reconcile path. Preserve the original ID, body and revision; report this blocker instead of submitting another request."
		if e.StopRequested || e.Phase == "stopping" {
			hint = "The original operation is unresolved while stopping. The operator must use the original stop path to inspect pending authority operations read-only; preserve the original stop and operation IDs, bodies and revisions. Do not replay writes or reopen the worker."
		}
		return guide("operator", id, hint)
	}
	for _, t := range v.CodeTransitions {
		if t.State == "pending" {
			return uncertain(t.RequestID)
		}
	}
	if v.CodeCompletion != nil && v.CodeCompletion.State == "pending" {
		return uncertain(v.CodeCompletion.RequestID)
	}
	for _, p := range v.Publications {
		if p.State != "not_applied" && (p.State != "published" || p.Receipt == nil) {
			return uncertain(p.RequestID)
		}
	}
	for _, r := range v.CodeReviews {
		if r.State != "not_applied" && (r.State != "saved" || r.Snapshot == nil) {
			return uncertain(r.RequestID)
		}
	}
	for _, merge := range v.CodeMerges {
		if merge.State != codeapi.MergeRejected && (merge.State != codeapi.MergeApplied || merge.Receipt == nil) {
			return uncertain(merge.RequestID)
		}
	}
	if e.PendingID != "" && e.Phase != "finalizing" && e.Phase != "stopping" && !e.CodingEnded() {
		return uncertain(e.PendingID)
	}
	if c.Ended || slices.Contains(c.Stopped, e.Assignment.Task) || e.StopRequested || e.Phase == "stopping" {
		return guide("operator", e.StopID, "This Assignment is stopped or ending. Stop worker work and new worker notifications. The operator retains the original control/stop and settlement path; saved results and unresolved receipts remain authoritative. Do not reopen or replace the worker.")
	}
	if e.CodingEnded() || e.Assignment.Phase == "archived" {
		hint := "This worker attempt has ended. Do not submit another finish, resume worker work or send new worker notifications. Use the saved results already returned here; this local state does not prove the whole collaboration is complete."
		owner := "operator"
		if e.CanArchive() {
			owner = "none"
		}
		if f, ok := e.FinishReceipts[e.FinishID]; ok && f.Done && !f.Superseded {
			hint = "The original finish receipt is already done. Do not submit another finish or repeat it merely to inspect it; use the receipt already returned here. Stop worker work and new worker notifications. This local result does not prove the whole collaboration is complete."
		}
		if !e.LocalSettled {
			hint += " Physical settlement is still pending with the original owner."
		}
		return guide(owner, e.FinishID, hint)
	}
	if c.Paused || c.Pending != "" || e.Paused || e.ControlPending != "" {
		return guide("operator", e.ControlPending, "Original controls block continuation. Stop this attempt's work and preserve saved receipts. The operator must inspect the original pause/control and responsibility through existing controls; technical acceptance or messages cannot lift controls or restore revoked tools.")
	}
	if e.Phase != "finalizing" && (e.RecoveryFailure != nil || e.RenewalFailure != nil || e.Phase == "blocked" || e.Phase == "claim_unknown" || e.Phase == "outcome_unknown") {
		return guide("operator", "", "The original execution needs inspection. Preserve confirmed results and all unresolved receipts; the operator must inspect original responsibility and controls before continuation. Do not infer a write outcome or replay a write from this blocked state.")
	}
	if v.CodeCompletion != nil && v.CodeCompletion.SourceCompleted {
		return guide("lead", v.CodeCompletion.RequestID, "Native task completion is confirmed; final finish/settlement remains separate. Use the original finish ID and body through the existing finish path, subject to original admission. Do not repeat the native write or resume the worker.")
	}
	if v.CodeCompletion != nil && (v.CodeCompletion.State == "planned" || v.CodeCompletion.State == "not_applied") {
		return guide("lead", v.CodeCompletion.RequestID, "The original finish intent is saved. Inspect its receipt and use that same finish ID/body through the existing finish path under original admission. Do not create a replacement intent or infer completion from the saved technical acceptance.")
	}
	for _, t := range v.CodeTransitions {
		if t.State == "planned" {
			return guide("none", t.RequestID, "The original responsibility transition is saved and awaiting its original owner. Preserve its ID/body and receipt; do not start another transition or notify the worker to resume.")
		}
	}
	if e.Phase == "finalizing" {
		if f, ok := e.FinishReceipts[e.FinishID]; ok && !f.NativeStarted && f.FailureStage != "" {
			return guide("lead", e.FinishID, "The original finish receipt records a failure before the native write. Inspect that receipt and use the existing original finish or request_changes path according to actual evidence. Preserve the original finish ID/body; do not automatically change revision or fabricate acceptance.")
		}
		return guide("none", e.FinishID, "The original finish is awaiting completion or physical settlement. Preserve its ID, body and revision and its saved receipt; do not start a replacement finish or notify the worker to resume.")
	}
	if v.DeliveryAccepted && v.CurrentAcceptanceID != "" {
		return guide("lead", v.CurrentAcceptanceID, "The current technical acceptance is saved. Task completion and physical settlement still require the existing finish path under its original admission; reuse an already saved finish ID/body if present. Do not redo acceptance or ask the worker to resume merely to finish.")
	}
	return nil
}
