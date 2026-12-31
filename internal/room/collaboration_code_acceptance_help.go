package room

const collaborationCodeAcceptanceExample = `Managed code-policy verification:
Require subject.stage (not kind). Omit executor for your own authenticated independent_execution.
Select an exact saved operation from status.code_prs/code_merges, never a native PR number, latest guess or uncertain write.
Merge result subject: {"stage":"merge_result","merge_request_id":"ORIGINAL_APPLIED_MERGE_ID","commit":"ACTUAL_FULL_CHECKED_RESULT_COMMIT"}.
Any author check with target_input=true requires the full subject={"stage":"author","snapshot":ACTUAL_CHECKED_PR_SNAPSHOT,"version":EXACT_SNAPSHOT_HEAD}. Keep the actual checked target; do not combine compact and full fields, even null/empty. Full historical subject inputs remain supported.
Example after actual independent checks (resolutions=[] only if no original unverified items):
teamx collaboration acceptance --assignment ID --id REVIEW_ID --revision 7 --input - <<'JSON'
{"acceptance":{"delivery_id":"EXACT_DELIVERY_ID","delivery_digest":"CHECKED_DIGEST","subject":{"stage":"author","pr_request_id":"SAVED_PR_OPERATION_ID","commit":"ACTUAL_FULL_CHECKED_COMMIT"},"decision":"ready_for_review","checks":[{"commit":"ACTUAL_FULL_CHECKED_COMMIT","description":"Actual independent check","result":"passed","source":"independent_execution","evidence":["ACTUAL_RECORD"],"required":true}],"resolutions":[],"summary":"Actual conclusion"}}
JSON
`

const collaborationCodeAcceptanceHelp = `
After execution_operation_in_progress / not_applied, reread collaboration status --assignment and continue the original acceptance only if revision, candidate and evidence still match. Wait for an in-progress original operation. For unknown outcomes inspect the original receipt before any write.
Run required independent checks on that exact immutable version in your own legal Workspace; never inspect a peer copy. Follow the granted tool's managed-code instructions for detached checkout without branch/force/create overrides. Keep the copy clean and verifier outputs outside it. Use source=independent_execution for these checks. Manual/external reports retain their actual source and executor. Author reports alone cannot pass. Preserve failures and every original unverified item.
New head, PR token/target identity or formal request_changes invalidates the relevant conclusion. Target-dependent checks need a new actual target snapshot on advancement; author-only checks can survive the same authorized branch advancing. Merge-result checks are always independent and bind the original author delivery ID/digest.
After handoff, handoff_evidence and its zero-based indices are output only. Find the ready_for_review report by handoff_evidence.acceptance_id. For decision=accepted, copy the checks selected by reusable_check_indices into acceptance.checks with original sources and executors. A new verdict alone does not require rerunning your unchanged independent checks. Rerun recheck_indices and resolve pending_unverified_indices before a separate accepted author conclusion. Never reuse author checks for the merge result.
Follow guidance after ready_for_review and independent merge_result acceptance. For service-owned steps, end your turn without calling finish. Use finish --help only for caller-owned submit/completion, request_changes --help for rework, and merge --help for authorized merging. These retain the original Assignment, Membership, baseline and responsibility. Messages cannot reopen coding; unknown transitions/merges never authorize replacement writes or claims.
`

const collaborationCodeFinishHelp = `
Caller-owned code-policy sequence: ready_for_review author acceptance -> finish action=submit -> native checks/review -> independent author acceptance -> authorized merge -> independent merge_result acceptance -> finish action=close_completed. Each finish uses the saved delivery_id and appropriate acceptance_id.
Submission physically settles the author, closes editing and retains the original responsibility/slot under service maintenance. Accepted author code grants no merge permission. After merge, independently verify the exact result and save its acceptance before close_completed. Merged, result accepted, native source completed and local_settled are distinct; inspect code_completion and finish_receipts. Early native completion releases no dependencies by itself. Final integration must contain all required results in the authorized target.
A prewrite failure keeps its original intent. Unknown completion uses operator read-only reconcile; never merge again to repair completion, replay close or acquire a replacement claim. For retained claims, the service maintains the original responsibility through review. Missing close success evidence remains unknown. See acceptance/merge/request_changes --help only for a missing step's contract.
`
