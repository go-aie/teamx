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
	if err == nil && (len(e.CodeReviews) != 0 || len(e.CodePublications) != 0 || e.DeliveryRecovery != nil) {
		var config managedRoomConfig
		err = readSnapshot(filepath.Join(m.roomDir(e.Assignment.Worker.RoomID), "room-config.json"), &config, maxPrivateFileBytes)
		if err == nil && config.Collaboration != nil {
			d = config.Collaboration.Definition
		}
	}
	m.mu.Unlock()
	if err == nil {
		v.Guidance = localCollaborationExecutionGuidance(e, v, c, d)
		// A replay can observe a delivered auto subtask. Its next owner is
		// determined by the frozen policy and gates, not always the Lead.
		for i, submission := range v.DeliverySubmissions {
			if submission.State == "delivered" && submission.ID == e.DeliveryID && v.Guidance != nil {
				v.DeliverySubmissions[i].Owner = v.Guidance.Owner
			}
		}
	}
	return v
}

func localCollaborationExecutionGuidance(e collaboration.Execution, v collaboration.ExecutionView, c collaborationControl, d collaboration.Definition) *collaboration.ExecutionGuidance {
	next := e.CodeReviewNext(d, time.Now())
	guide := func(owner, id, hint string) *collaboration.ExecutionGuidance {
		g := &collaboration.ExecutionGuidance{AssignmentID: e.Assignment.ID, Owner: owner, Hint: hint}
		g.OperationID = id
		if next != nil && next.Owner == owner && next.OperationID == id && !c.Ended && !c.Paused && c.Pending == "" && !slices.Contains(c.Stopped, e.Assignment.Task) {
			g.Action, g.Reasons, g.CodeReferences = next.Action, next.Reasons, next.References()
		}
		return g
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
	if next != nil && next.Owner == "service" && !c.Ended && !c.Paused && c.Pending == "" && !slices.Contains(c.Stopped, e.Assignment.Task) {
		switch next.Action {
		case "await_transition", "await_completion", "await_review_create":
			return guide("service", next.OperationID, "The service is executing the original request. End the turn without polling, calling finish or starting another write.")
		case "submit_delivery":
			return guide("service", next.OperationID, "TeamX is processing delivery. End the turn and leave the original submission with the service.")
		case "inspect_authority":
			return guide("service", next.OperationID, "The service is checking the original responsibility and task scope. Wait for the result. Do not retry writes or restart the worker.")
		case "inspect_publication":
			return guide("service", next.OperationID, "The service is checking the original publication read-only. Do not republish or restart work.")
		case "deliver_rework":
			return guide("service", next.OperationID, "Rework delivery is pending. Preserve the original request and worker. Wait for confirmed delivery and startup.")
		}
	}
	for _, s := range v.DeliverySubmissions {
		if s.Managed != nil && (s.Managed.State == "pending" || s.Managed.State == "unknown") {
			return uncertain(s.Managed.ID)
		}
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
		if merge.State != codeapi.MergeNotApplied && merge.State != codeapi.MergeRejected && (merge.State != codeapi.MergeApplied || merge.Receipt == nil) {
			if next != nil && next.Owner == "service" && next.OperationID == merge.RequestID && !c.Ended && !slices.Contains(c.Stopped, e.Assignment.Task) {
				return guide("service", merge.RequestID, "The service is checking this original merge read-only. Do not repeat it, resume the worker or request rework.")
			}
			return uncertain(merge.RequestID)
		}
	}
	if e.PendingActionUnresolved() && e.Phase != "finalizing" && e.Phase != "stopping" && !e.CodingEnded() {
		if e.PendingAction == "maintain" && !e.StopRequested {
			return guide("operator", e.PendingID, "Task lease renewal is unconfirmed. Ask the operator to check the original execution authority read-only. Preserve the operation ID. Do not retry writes, resume the worker or infer a merge result.")
		}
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
	if next != nil && slices.Contains(next.Reasons, "execution_authority_ended") {
		return guide("operator", "", "The original responsibility ended. Preserve the delivery, Review and acceptance evidence. Only the operator can stop and archive this attempt before separately arranging new work. Do not reacquire, republish or merge.")
	}
	if next != nil && slices.Contains(next.Reasons, "execution_authority_lost") {
		return guide("operator", "", "The original responsibility is no longer held. Inspect the native owner and handoff before any further action. Do not resume, reacquire or repeat writes.")
	}
	if next != nil && next.Action == "reconcile" && len(next.Reasons) == 1 {
		for _, s := range v.DeliverySubmissions {
			if s.ID == next.OperationID && s.State == "blocked" {
				return guide("operator", s.ID, "Publication and Review are saved. Check the failed delivery prerequisite ("+next.Reasons[0]+"). Preserve local changes and verify the original clean workspace and exact candidate before reconciling the original delivery. Do not resubmit or repeat writes.")
			}
		}
	}
	if c.Paused || c.Pending != "" || e.Paused || e.ControlPending != "" {
		return guide("operator", e.ControlPending, "Original controls block continuation. Stop this attempt's work and preserve saved receipts. The operator must inspect the original pause/control and responsibility through existing controls; technical acceptance or messages cannot lift controls or restore revoked tools.")
	}
	if next != nil && slices.Contains(next.Reasons, "platform_access_denied") {
		return guide("operator", next.OperationID, "Platform identity or permission verification failed. Stop work. Ask the operator to restore the original account and permissions, then reconcile the original execution. Preserve receipts and do not repeat writes.")
	}
	if next != nil && slices.Contains(next.Reasons, "handoff_check_failed") {
		return guide("operator", e.FinishID, "Automatic PR handoff checks failed before the write. The delivery is saved. Ask the operator to check execution authority on this task. Do not request Lead review or resubmit.")
	}
	if next != nil && next.Action == "reconcile" && e.CodeCompletion != nil && next.OperationID == e.FinishID {
		switch {
		case slices.Contains(next.Reasons, "local_cleanup_failed"):
			return guide("operator", next.OperationID, "The original close was confirmed. The operator must check settlement on the original Worker. Keep the slot reserved and do not repeat the close.")
		case slices.Contains(next.Reasons, "completion_preflight_failed"):
			return guide("operator", next.OperationID, "Pre-close verification failed before the close request. Preserve the original finish for operator inspection. Do not resubmit.")
		case slices.Contains(next.Reasons, "completion_inspection_failed"):
			return guide("operator", next.OperationID, "Close was acknowledged. The operator must inspect the original receipt before settlement. Do not repeat the close.")
		case slices.Contains(next.Reasons, "post_merge_verification_failed"):
			return guide("operator", next.OperationID, "The original close was confirmed. The operator must recheck its lifecycle and the merged result. Do not repeat merge or close.")
		}
	}
	if e.Phase != "finalizing" && (e.RecoveryFailure != nil || e.RenewalFailure != nil || e.Phase == "blocked" || e.Phase == "claim_unknown" || e.Phase == "outcome_unknown") {
		if e.Error == "code_execution_requires_reconciliation" && next != nil && next.Action == "reconcile" && next.OperationID != "" && slices.Contains(next.Reasons, "execution_authority_unavailable") {
			return guide("operator", next.OperationID, "The original delivery step is confirmed. Check execution authority and controls before continuing. Do not repeat publication or Review writes.")
		}
		return guide("operator", e.FinishID, "The original execution needs inspection. Preserve confirmed results and all unresolved receipts; the operator must inspect original responsibility and controls before continuation. Do not infer a write outcome or replay a write from this blocked state.")
	}
	if n := len(v.DeliverySubmissions); n > 0 {
		s := v.DeliverySubmissions[n-1]
		if s.State == "processing" {
			return guide("service", s.ID, "Delivery submission is saved, not yet delivered. End the worker turn; the original service waits for Session/tools and advances its saved publication, PR and delivery. Do not poll, send a delivery message or call those steps separately.")
		}
		if s.State == "not_applied" && e.HasActiveDeliverySubmission() == false && e.DeliveryID != s.ID && s.TechnicalID == e.TechnicalID {
			if s.Managed != nil && s.Managed.State == "committed" && s.OperationID == s.PublicationID {
				return guide("worker", s.ID, "The local commit is saved. Publication was not applied. After resolving the prerequisite, rerun status --check. If unchanged, use submit_delivery with a new ID, paths:[], no message, the original change summary and fresh evidence. Do not edit files just to retry.")
			}
			return guide("worker", s.ID, "The original sub-operation was definitively not applied. Preserve confirmed partial results and the rejected receipt. After correcting the prerequisite, a new explicit submit_delivery ID with actual evidence is required; do not replay the rejected child operation.")
		}
	}
	if n := e.SavedCodeNext(); n != nil {
		if n.Owner == "service" && n.Action == "automatic_submit" {
			return guide(n.Owner, n.OperationID, "TeamX owns automatic PR handoff and retries safe checks. End the turn without polling, requesting Lead review or resubmitting.")
		}
		if n.Owner == "lead" && n.Action == "await_transition" {
			return guide(n.Owner, n.OperationID, "Wait while the original handoff is in flight. After interruption and operator continuation, the original Lead may resume finish with action=submit using exactly this operation ID, delivery_id and acceptance_id from the saved receipt. Do not create a replacement.")
		}
		if n.Action == "request_changes" {
			return guide(n.Owner, n.OperationID, "Fresh source facts show a changed candidate. Compare the current branch and PR with the saved delivery. Preserve the old evidence and use formal request_changes for rework when applicable. Do not reuse the old verdict.")
		}
		if n.Action == "verify_delivery" {
			return guide(n.Owner, n.OperationID, "The target input changed before handoff. Recheck affected checks against the current target and report a new ready_for_review conclusion on the same author candidate. Do not replay the original finish.")
		}
		if n.Owner == "service" && v.CodeCompletion != nil && v.CodeCompletion.State == "acknowledged" {
			return guide(n.Owner, n.OperationID, "The service has the original close acknowledgement and will verify the task read-only. End the turn without polling or repeating the close.")
		}
		if n.Owner == "service" && v.CodeCompletion != nil && v.CodeCompletion.SourceCompleted {
			return guide(n.Owner, n.OperationID, "Native completion is confirmed. The service must recheck the result and settle the original Session before archival. Do not repeat the close.")
		}
		if n.Owner == "service" && n.Action == "automatic_finish" {
			return guide(n.Owner, n.OperationID, "TeamX owns the saved finish and checks the merged result before closing. End the turn without polling or resubmitting.")
		}
		if n.Owner == "service" && (n.Action == "reviewed_submit" || n.Action == "reviewed_finish") {
			return guide(n.Owner, n.OperationID, "The service owns this original reviewed operation. Preserve its receipt and wait for settlement. Do not call finish or repeat the native write.")
		}
		if v.CodeCompletion == nil && n.Action == "reconcile" {
			return guide(n.Owner, n.OperationID, "The original transition was not applied. Inspect code_transitions[].failure and the original responsibility and PR through operator controls. Correct the prerequisite before using the original path. Do not replay the rejected write.")
		}
		if v.CodeCompletion == nil {
			return guide(n.Owner, n.OperationID, "The original responsibility transition is saved and awaiting its original owner. Preserve its ID/body and receipt; do not start another transition or notify the worker to resume.")
		}
		if v.CodeCompletion.State == "not_applied" {
			return guide(n.Owner, n.OperationID, "The original completion was definitively rejected. Inspect code_completion.failure and the original task ownership and merge receipt through operator controls. Do not replay the write or infer completion.")
		}
		if v.CodeCompletion.SourceCompleted {
			return guide(n.Owner, n.OperationID, "Native task completion is confirmed; final finish/settlement remains separate. Use the original finish ID and body through the existing finish path, subject to original admission. Do not repeat the native write or resume the worker.")
		}
		return guide(n.Owner, n.OperationID, "The original finish intent is saved. Inspect its receipt and use that same finish ID/body through the existing finish path under original admission. Do not create a replacement intent or infer completion from the saved action basis.")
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
	if n := next; n != nil {
		hints := map[string]string{
			"reviewed_submit":             "The service owns handoff and author settlement using the saved independent conclusion. Do not call finish or merge.",
			"reviewed_finish":             "The service owns completion and settlement using the verified merge result. Do not call finish or repeat the merge.",
			"verify_merge_result":         "The original merge is confirmed. Independently verify its exact result and save a merge_result acceptance bound to this original merge request. Follow the returned owner. Author-version acceptance does not verify the merged result; do not repeat merge or resume the worker.",
			"finish":                      "The current technical acceptance is saved. Task completion and physical settlement still require the existing finish path under its original admission; reuse an already saved finish ID/body if present. Do not redo acceptance or ask the worker to resume merely to finish.",
			"automatic_submit":            "The backend owns this automatic subtask handoff using the saved author report. It must settle the original worker and retain responsibility through the existing transition. No Lead technical acceptance is required; do not call worker finish or native submit.",
			"automatic_merge":             "The backend owns this automatic subtask merge. The original managed merge must recheck authorization, native gates and responsibility. Author checks remain author reports; do not invent independent acceptance or issue a native merge.",
			"automatic_finish":            "The backend must verify the exact original merge result and current target containment, then complete and settle the original responsibility. No independent technical verdict is claimed. Preserve original receipts; do not merge again or resume the worker.",
			"submit_review":               "The ready_for_review author conclusion is saved, but handoff has not happened. Use the existing finish entry with action=submit, this acceptance_id and delivery_id to hand off and settle the author. This step does not require final-target authorization. After handoff save the actual accepted author conclusion, then follow next; do not wait for the final authorization card before handoff.",
			"merge":                       "The current independent author-version acceptance is saved, the author is settled and classified native gates permit managed merge. Continue through the existing managed merge entry with this delivery and acceptance ID; it rechecks current authorization, native requirements and responsibility. Raw approved=false or a pending/failed optional check is not a required approval deficit. Follow the classified code_pr_observation.gates and next instead of inventing another approval requirement. Do not finish before independently verifying the exact merged result. " + mergeOutputHint,
			"verify_delivery":             "After execution_operation_in_progress / not_applied, reread collaboration status --assignment and continue the original acceptance only if revision, candidate and evidence still match. Wait for an in-progress original operation. For unknown outcomes inspect the original receipt before any write. After handoff, independently verify the current exact author version and save an accepted author conclusion through the existing acceptance path. ready_for_review authorizes handoff only. Author self-tests do not replace Lead verification. The final authorization card requires this accepted conclusion and author settlement; do not wait for that card before saving the conclusion, or merge/finish without it.",
			"refresh_source":              "Current native PR gate facts are missing, stale or insufficient. End the turn while the service refreshes source facts. Do not poll. Unknown readiness is not a request for human approval and grants no write permission.",
			"await_native_checks":         "Native checks are queued or running. End the turn while the service observes the gates. Do not poll; do not issue another merge, ask for human approval or resume the worker to probe.",
			"await_native_approval":       "The PR requires an eligible platform account. The approver is unknown unless identified by the platform. The initiator or Lead is not automatically eligible. The service observes approval. " + collaborationApprovalReminder,
			"prepare_review":              "The native PR is a draft. Preserve the current Assignment and PR and inspect the existing managed path; do not bypass refusal with a native land command or treat this as human approval.",
			"request_changes":             "The current delivery has an incomplete author report or a technical/platform check blocker. Inspect its evidence and use the existing formal request_changes path on the original Assignment. Do not bypass checks, create a replacement worker or finish the task.",
			"await_settlement":            "The author version is accepted but physical author settlement is pending with the original owner. Wait for that settlement before managed merge; do not resume or replace the worker.",
			"authorize_final_merge":       "Only the original human can grant permission via the collaboration Room final authorization card or authorize_final with evidence from this Room. Reuse a matching grant. The service wakes the Lead without a separate continue message. " + collaborationApprovalReminder,
			"inspect_merge_authorization": "The frozen authorization does not permit this subtask target. Preserve the frozen policy and report the missing permission; do not change delivery mode or bypass the existing merge entry.",
			"await_managed_merge":         "The selected source explicitly lacks native target protection required by managed merge. Preserve the strict workflow and report this capability blocker; technical acceptance grants no bypass.",
		}
		if n.Action == "reconcile" && n.MergeRequestID != "" {
			return guide(n.Owner, n.OperationID, "Inspect the original merge receipt and failure stage through operator controls. Do not retry the write, change IDs or infer a code defect.")
		}
		if n.Action == "request_changes" && slices.Contains(n.Reasons, codeapi.MergeConflict) {
			hints[n.Action] = "The platform confirmed a merge conflict. Use the native conflict evidence for formal rework on this delivery. Do not invent failed tests."
		}
		if n.Action == "request_changes" && slices.Contains(n.Reasons, "candidate_changed") {
			hints[n.Action] = "Fresh source facts show a changed author candidate. Inspect the difference from the saved delivery and use formal request_changes when applicable. Do not merge or reuse the old verdict."
		}
		if n.Action == "request_changes" && slices.Contains(n.Reasons, "automatic_basis_invalid") && e.Delivery != nil && len(e.Delivery.Unverified) > 0 {
			hints[n.Action] = collaboration.AutomaticUnverifiedHint
		}
		if n.Action == "verify_delivery" && e.Phase == "delivery_ready" {
			hints[n.Action] = "Independently verify the exact author candidate against the task and applicable Epic requirements in collaboration overview and resolve every original unverified item before saving a ready_for_review conclusion. Request changes when needed."
		}
		if n.Action == "verify_delivery" && v.HandoffEvidence != nil {
			hints[n.Action] = "Find the ready_for_review report by handoff_evidence.acceptance_id. Copy your reusable checks into acceptance.checks with original sources and executors without rerunning unchanged tests. Zero-based indices are output only. Recheck affected inputs, resolve pending unverified items and supply missing independent evidence. Save a separate accepted author report only when justified. Do not wait for final merge authorization."
		}
		if hint := hints[n.Action]; hint != "" {
			return guide(n.Owner, n.OperationID, hint)
		}
	}
	if d.CodePolicy == nil && v.DeliveryAccepted && v.CurrentAcceptanceID != "" {
		g := guide("lead", "", "The current technical acceptance is saved. Task completion and physical settlement still require the existing finish path under its original admission; reuse an already saved finish ID/body if present. Do not redo acceptance or ask the worker to resume merely to finish.")
		g.Action, g.DeliveryID, g.AcceptanceID = "finish", v.DeliveryID, v.CurrentAcceptanceID
		return g
	}
	return nil
}
