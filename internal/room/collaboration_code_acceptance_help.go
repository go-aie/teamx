package room

const collaborationCodeAcceptanceHelp = `
Managed code-policy verification:
Select an exact saved operation from status.code_reviews/code_merges, never a native Review number, latest guess or uncertain write.
Author-only subject: {"stage":"author","review_request_id":"SAVED_REVIEW_OPERATION_ID","commit":"ACTUAL_FULL_CHECKED_COMMIT"}.
Merge result subject: {"stage":"merge_result","merge_request_id":"ORIGINAL_APPLIED_MERGE_ID","commit":"ACTUAL_FULL_CHECKED_RESULT_COMMIT"}.
Any author check with target_input=true requires the full subject={"stage":"author","snapshot":ACTUAL_CHECKED_REVIEW_SNAPSHOT,"version":EXACT_SNAPSHOT_HEAD}. Keep the actual checked target; do not combine compact and full fields, even null/empty. Full historical subject inputs remain supported.
Run required independent checks on that exact immutable version in your own legal Workspace; never inspect a peer copy. Scion uses the granted tool's switch --detach FULL_OBJECT_ID, without branch/force/create overrides. Keep the copy clean and verifier outputs outside it. checks use source=independent_execution; omit executor only for your own authenticated member execution. Manual/external reports retain their actual source and executor. Author reports alone cannot pass. Preserve failures and every original unverified item.
Example after actual independent checks (resolutions=[] only if no original unverified items):
{"acceptance":{"delivery_id":"EXACT_DELIVERY_ID","delivery_digest":"CHECKED_DIGEST","subject":{"stage":"author","review_request_id":"SAVED_REVIEW_OPERATION_ID","commit":"ACTUAL_FULL_CHECKED_COMMIT"},"decision":"ready_for_review","checks":[{"commit":"ACTUAL_FULL_CHECKED_COMMIT","description":"Actual independent check","result":"passed","source":"independent_execution","evidence":["ACTUAL_RECORD"],"required":true}],"resolutions":[],"summary":"Actual conclusion"}}
New head, Review token/target identity or formal request_changes invalidates the relevant conclusion. Target-dependent checks need a new actual target snapshot on advancement; author-only checks can survive the same authorized branch advancing. Merge-result checks are always independent and bind the original author delivery ID/digest.
Use finish --help for submit/completion, request_changes --help for rework, and merge --help for authorized merging. These retain the original Assignment, Membership, baseline and responsibility. Messages cannot reopen coding; unknown transitions/merges never authorize replacement writes or claims.
`

const collaborationCodeFinishHelp = `
Code-policy sequence: ready_for_review author acceptance -> finish action=submit -> native checks/review -> independent author acceptance -> authorized merge -> independent merge_result acceptance -> finish action=close_completed. Each finish uses the saved delivery_id and appropriate acceptance_id.
Submission physically settles the author, closes editing and retains the original responsibility/slot under service maintenance. Accepted author code grants no merge permission. After merge, independently verify the exact result and save its acceptance before close_completed. Merged, result accepted, native source completed and local_settled are distinct; inspect code_completion and finish_receipts. Early native completion releases no dependencies by itself. Final integration must contain all required results in the authorized target.
A prewrite failure keeps its original intent. Unknown completion uses operator read-only reconcile; never merge again to repair completion, replay close or acquire a replacement claim. Scion maintains the original responsibility through review; missing close success evidence remains unknown. See acceptance/merge/request_changes --help only for a missing step's contract.
`
