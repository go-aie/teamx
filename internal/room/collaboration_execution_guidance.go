package room

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// Called only after the original caller/Assignment access checks. Read only
// local controls/policy, never ProgressInput, peer materials, tools or remote facts.
func (m *roomManager) collaborationExecutionView(e collaboration.Execution) collaboration.ExecutionView {
	v := e.View()
	m.mu.Lock()
	c, err := m.loadCollaborationControl(e.Assignment.Worker.RoomIdentity)
	var d collaboration.Definition
	if err == nil && len(e.CodeReviews) != 0 {
		var config managedRoomConfig
		err = readSnapshot(filepath.Join(m.roomDir(e.Assignment.Worker.RoomID), "room-config.json"), &config, maxPrivateFileBytes)
		if err == nil && config.Collaboration != nil {
			d = config.Collaboration.Definition
		}
	}
	m.mu.Unlock()
	if err == nil {
		v.Guidance = localCollaborationExecutionGuidance(e, v, c, d)
	}
	return v
}

func localCollaborationExecutionGuidance(e collaboration.Execution, v collaboration.ExecutionView, c collaborationControl, d collaboration.Definition) *collaboration.ExecutionGuidance {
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
	for _, s := range v.DeliverySubmissions {
		if s.State == "processing" {
			return guide("service", s.ID, "Delivery submission is saved, not yet delivered. End the worker turn; the original service waits for Session/tools and advances its saved publication, Review and delivery. Do not poll, send a delivery message or call those steps separately.")
		}
		if s.State == "not_applied" && e.HasActiveDeliverySubmission() == false && e.DeliveryID != s.ID && s.TechnicalID == e.TechnicalID {
			return guide("worker", s.ID, "The original sub-operation was definitively not applied. Preserve confirmed partial results and the rejected receipt. After correcting the prerequisite, a new explicit submit_delivery ID with actual evidence is required; do not replay the rejected child operation.")
		}
	}
	if v.CodeCompletion != nil && v.CodeCompletion.SourceCompleted {
		owner := "lead"
		if v.CodeCompletion.Basis.Kind == "automatic" {
			owner = "service"
		}
		return guide(owner, v.CodeCompletion.RequestID, "Native task completion is confirmed; final finish/settlement remains separate. Use the original finish ID and body through the existing finish path, subject to original admission. Do not repeat the native write or resume the worker.")
	}
	if v.CodeCompletion != nil && (v.CodeCompletion.State == "planned" || v.CodeCompletion.State == "not_applied") {
		owner := "lead"
		if v.CodeCompletion.Basis.Kind == "automatic" {
			owner = "service"
		}
		return guide(owner, v.CodeCompletion.RequestID, "The original finish intent is saved. Inspect its receipt and use that same finish ID/body through the existing finish path under original admission. Do not create a replacement intent or infer completion from the saved action basis.")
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
	if d.CodePolicy != nil && d.CodePolicy.SubtaskMergeMode == collaboration.SubtaskMergeAuto && e.Assignment.Task == d.Integration && e.Delivery == nil && e.Phase == "running" {
		return guide("worker", "", "Wait for the integration worker's formal final delivery. Ordinary automatic subtasks already have backend completion facts. Do not independently test, inspect for acceptance, merge or finish leaf heads, leaf merge results or the Epic baseline, even as a combined baseline check. After final delivery, independently verify only the exact final author candidate and its actual merge result.")
	}
	if n := e.CodeReviewNext(d, time.Now()); n != nil {
		hints := map[string]string{
			"automatic_submit":            "The backend owns this automatic subtask handoff using the saved author report. It must settle the original worker and retain responsibility through the existing transition. No Lead technical acceptance is required; do not call worker finish or native submit.",
			"automatic_merge":             "The backend owns this automatic subtask merge. The original managed merge must recheck authorization, native gates and responsibility. Author checks remain author reports; do not invent independent acceptance or issue a native merge.",
			"automatic_finish":            "The backend must verify the exact original merge result and current target containment, then complete and settle the original responsibility. No independent technical verdict is claimed. Preserve original receipts; do not merge again or resume the worker.",
			"submit_review":               "The ready_for_review author conclusion is saved, but handoff has not happened. Use the existing finish entry with action=submit, this acceptance_id and delivery_id to hand off and settle the author. This step does not require final-target authorization. After handoff save the actual accepted author conclusion, then follow next; do not wait for the final authorization card before handoff.",
			"merge":                       "The current independent author-version acceptance is saved, the author is settled and classified native gates permit managed merge. Continue through the existing managed merge entry with this delivery and acceptance ID; it rechecks current authorization, native requirements and responsibility. Raw approved=false or a pending/failed optional check is not a required approval deficit. Follow the classified code_review_observation.gates and next instead of inventing another approval requirement. Do not finish before independently verifying the exact merged result.",
			"verify_delivery":             "After handoff, independently verify the current exact author version and save an accepted author conclusion through the existing acceptance path. ready_for_review authorizes handoff only. Author self-tests do not replace Lead verification. The final authorization card requires this accepted conclusion and author settlement; do not wait for that card before saving the conclusion, or merge/finish without it.",
			"refresh_source":              "Current native Review gate facts are missing, stale or insufficient. Obtain fresh read-only source facts through the existing inspection path. Unknown readiness is not a request for human approval and grants no write permission.",
			"await_native_checks":         "Native checks are queued or running. Wait for fresh platform facts through bounded read-only observation; do not issue another merge, ask for human approval or resume the worker to probe.",
			"await_native_approval":       "The native Review requires approval by an eligible platform account. The approver is unknown unless the platform explicitly supplies it; the initiator or Lead is not automatically eligible. Observe the actual native gate after approval; a message or technical conclusion cannot replace it.",
			"prepare_review":              "The native Review is a draft. Preserve the current Assignment and Review and inspect the existing managed path; do not bypass refusal with a native land command or treat this as human approval.",
			"request_changes":             "The current delivery has an incomplete author report or a technical/platform check blocker. Inspect its evidence and use the existing formal request_changes path on the original Assignment. Do not bypass checks, create a replacement worker or finish the task.",
			"await_settlement":            "The author version is accepted but physical author settlement is pending with the original owner. Wait for that settlement before managed merge; do not resume or replace the worker.",
			"authorize_final_merge":       "The final target still lacks the original human's bounded authorization. The original human can use the collaboration Room's final authorization card, or the existing authorize_final path with human message evidence from this collaboration Room; Lead acceptance cannot grant permission. The service saves the grant and wakes the Lead; do not ask for a separate continue message. A matching saved target grant must be reused.",
			"inspect_merge_authorization": "The frozen authorization does not permit this subtask target. Preserve the frozen policy and report the missing permission; do not change delivery mode or bypass the existing merge entry.",
			"await_managed_merge":         "The selected source explicitly lacks native target protection required by managed merge. Preserve the strict workflow and report this capability blocker; technical acceptance grants no bypass.",
		}
		return guide(n.Owner, n.OperationID, hints[n.Action])
	}
	if v.DeliveryAccepted && v.CurrentAcceptanceID != "" {
		return guide("lead", v.CurrentAcceptanceID, "The current technical acceptance is saved. Task completion and physical settlement still require the existing finish path under its original admission; reuse an already saved finish ID/body if present. Do not redo acceptance or ask the worker to resume merely to finish.")
	}
	for _, merge := range v.CodeMerges {
		if merge.State == codeapi.MergeApplied && merge.Receipt != nil {
			return guide("lead", merge.RequestID, "The original merge is confirmed. Independently verify its exact result through the existing merge-result acceptance path before finish. Author-version acceptance does not verify the merged result; do not repeat merge or resume the worker.")
		}
	}
	return nil
}
