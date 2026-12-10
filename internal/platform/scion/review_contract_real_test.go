//go:build e2e

package scion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// This is a native protocol probe, not a production review implementation.
// Every write targets a newly created branch, Issue or Review. Receipts (which
// contain private fencing handles) stay in the explicit private output folder.
func TestNativeReviewContractRealHub(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_REVIEW_CONTRACT") != "1" {
		t.Skip("set TEAMX_SCION_TEST_REVIEW_CONTRACT=1: isolated branch/Issue/Review write opt-in required")
	}
	h := newTaskHubProbe(t)
	// The old helper's release_gate belongs to its earlier task-only probe.
	h.note(t, "release_gate", "native review contract observation only; no product, model, UI or deployment acceptance")
	base := h.branch(t, h.defaultBranch)
	prefix := "teamx/review-probe/" + filepath.Base(h.output)
	t.Cleanup(func() {
		if after, ok := h.contractCleanupBranch(t, h.defaultBranch); !ok || after != base {
			t.Error("default branch changed; compare private receipts before attributing it")
		}
		ctx, cancel := context.WithTimeout(context.Background(), TaskQueryTimeout)
		defer cancel()
		b, e := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "branch", "ls")
		var page struct {
			Schema, Repo string
			Branches     []taskProbeBranch
		}
		if e != nil || json.Unmarshal(b, &page) != nil || page.Schema != "scion.cli.branches/v1" || page.Repo != h.repo {
			t.Error("cannot verify branch cleanup")
			return
		}
		for _, branch := range page.Branches {
			if strings.HasPrefix(branch.Name, prefix+"/") {
				t.Error("isolated branch retained for reconciliation")
				return
			}
		}
		h.note(t, "cleanup", map[string]any{"isolated_branches_absent": true, "default_branch": base, "test_failed": t.Failed(), "reviews": "landed or closed; retained as native history", "issues": "unoccupied; completed only if proved, otherwise not_planned cleanup"})
	})
	target, targetHead := h.contractBranch(t, prefix+"/epic", base.Changeset)
	other, _ := h.contractBranch(t, prefix+"/other", base.Changeset)
	work := filepath.Join(h.private, "author")
	h.command(t, "clone", h.origin+"/"+h.repo, work, "--ref", target)
	source := prefix + "/task"
	h.command(t, "-C", work, "switch", "-c", source, "--base", base.Changeset)
	sourceHead := h.trackContractBranch(t, source, base.Changeset)
	h.contractClean(t, work, base.Changeset)
	h.contractContains(t, base.Changeset, base.Changeset, true)
	head := h.contractCommit(t, work, "author-one.txt", "author version one\n")
	*sourceHead = head
	h.contractContains(t, head, base.Changeset, true)
	h.contractContains(t, base.Changeset, head, false)
	// Prove --base is honored even when the existing clone is on a newer tip.
	prepared := prefix + "/prepared"
	h.command(t, "-C", work, "switch", "-c", prepared, "--base", base.Changeset)
	h.trackContractBranch(t, prepared, base.Changeset)
	h.contractClean(t, work, base.Changeset)
	if _, e := os.Stat(filepath.Join(work, "author-one.txt")); !os.IsNotExist(e) {
		t.Fatal("explicit baseline retained a file introduced only by the newer tip")
	}
	h.command(t, "-C", work, "switch", source)
	h.contractClean(t, work, head)
	h.note(t, "preparation", map[string]any{"base": base.Changeset, "head": head, "branch": source, "exact_checkout": true, "explicit_base_differs_from_existing_clone_tip": true, "clean": true, "positive_and_negative_ancestry": true})

	root := h.create(t, "epic", 0)
	n := h.create(t, "code", root)
	claim, err := h.client.Acquire(t.Context(), n, "Isolated native review contract; no model or worker")
	if err != nil {
		t.Fatal(err)
	}
	h.retainLease(t, claim.Lease())
	createID := filepath.Base(h.output) + "-create"
	create := append([]string{"review", "create", head, "--target", target, "--title", "Isolated native review contract " + filepath.Base(h.output), "--description", "Synthetic files, isolated target. Protocol probe, not an independent code approval.", "--request-id", createID}, contractFence(claim.Lease())...)
	// Execute exactly once, then discard the response before the consumer sees it.
	// Recovery below can use only the durable request ID and read-only queries.
	h.contractLostResponse(t, create...)
	created := h.contractStatus(t, createID, "create_review")
	if created.ReviewNumber <= 0 {
		t.Fatal("lost create response not recoverable by request ID")
	}
	r := h.contractReview(t, created.ReviewNumber)
	h.trackContractReview(t, r.Number)
	if r.Head != head || r.Target != target || r.Revision != 1 || r.State != "open" {
		t.Fatal("created review differs from frozen input")
	}
	h.note(t, "create_recovery", created)
	var absent contractStatus
	contractDecode(t, h.command(t, "review", "op-status", filepath.Base(h.output)+"-absent"), &absent)
	if absent.Schema != "scion.cli.review-write-status/v1" || absent.State != "unknown" || absent.ReviewNumber != 0 {
		t.Fatal("absent request status contract changed")
	}
	h.note(t, "absent_operation", map[string]any{"status": absent, "consumer_rule": "unknown is not proof of no write; preserve original intent, never retry with a new key"})
	approval, approvalErr := h.execute(t.Context(), QueryScope{}, "--json", "--repo", h.repo, "review", "approve", decimal(r.Number))
	var selfApproval struct {
		Schema string
		Reason *string
	}
	contractDecode(t, approval, &selfApproval)
	if approvalErr == nil || selfApproval.Schema != "scion.cli.error/v1" {
		t.Fatal("author unexpectedly approved own Review")
	}
	h.note(t, "self_approval", map[string]any{"rejected": true, "reason": selfApproval.Reason, "independent_account_approval": "not tested; this probe does not invent one"})

	// A target edit is distinct from a code revision; observe whether the
	// external revision token changes rather than assuming it covers metadata.
	h.command(t, "review", "edit", decimal(r.Number), "--target", other)
	retargeted := h.contractReview(t, r.Number)
	if retargeted.Target != other {
		t.Fatal("target edit did not persist")
	}
	h.command(t, "review", "edit", decimal(r.Number), "--target", target)
	r = h.contractReview(t, r.Number)
	h.note(t, "target_drift", map[string]any{"edited": retargeted, "restored": r, "requires_explicit_target_comparison": true})

	submitted, err := h.client.Transition(t.Context(), claim.Lease(), TaskSubmit, r.Number, "")
	if err != nil || submitted.Submission == nil {
		t.Fatal("submit failed", err)
	}
	h.retainLease(t, submitted.Submission.Lease())
	if submitted.Submission.Head != head || submitted.Submission.Issue.State != "open" || submitted.Submission.Issue.Claim != nil {
		t.Fatal("submit did not freeze open review responsibility")
	}
	resumed, err := h.client.Transition(t.Context(), submitted.Submission.Lease(), TaskResume, 0, "")
	if err != nil || resumed.Claim == nil {
		t.Fatal("resume failed", err)
	}
	h.retainLease(t, resumed.Claim.Lease())
	if resumed.Claim.FencingToken <= claim.FencingToken {
		t.Fatal("resume failed to fence old editor")
	}
	h.contractRejectLand(t, r, submitted.Submission.Lease(), "stale-submission", "CLAIM_LOST")

	newHead := h.contractCommit(t, work, "author-two.txt", "author version two\n")
	*sourceHead = newHead
	pushID := filepath.Base(h.output) + "-push"
	push := append([]string{"review", "push", decimal(r.Number), newHead, "--expected-revision", decimal(r.Revision), "--expected-head", r.Head, "--request-id", pushID}, contractFence(resumed.Claim.Lease())...)
	h.contractLostResponse(t, push...)
	pushStatus := h.contractStatus(t, pushID, "push_revision")
	next := h.contractReview(t, r.Number)
	if next.Head != newHead || next.Revision != r.Revision+1 || pushStatus.Head != newHead {
		t.Fatal("push did not produce the expected revision")
	}
	again, err := h.client.Transition(t.Context(), resumed.Claim.Lease(), TaskSubmit, r.Number, "")
	if err != nil || again.Submission == nil {
		t.Fatal("resubmission failed", err)
	}
	h.retainLease(t, again.Submission.Lease())
	h.contractRejectLand(t, r, again.Submission.Lease(), "stale-revision", "REVIEW_REVISION_MISMATCH")
	wrongHead := next
	wrongHead.Head = r.Head
	h.contractRejectLand(t, wrongHead, again.Submission.Lease(), "stale-head", "REVIEW_HEAD_MISMATCH")
	h.note(t, "rework", map[string]any{"before": r, "after": next, "same_issue": n, "old_submission_rejected": true, "old_revision_and_head_rejected": true, "push_recovered_without_replay": pushStatus})

	// Advance only the private target. expected-head/revision describe the
	// Review, not this target tip; record this distinction for consumer design.
	targetWork := filepath.Join(h.private, "target")
	h.command(t, "clone", h.origin+"/"+h.repo, targetWork, "--ref", target)
	targetInput := h.contractCommit(t, targetWork, "target-only.txt", "concurrent isolated target advancement\n")
	*targetHead = targetInput
	afterTarget := h.contractReview(t, r.Number)
	if afterTarget.Head != next.Head || afterTarget.Revision != next.Revision {
		t.Fatal("unexpected review mutation on target advancement; inspect changed contract")
	}
	h.contractContains(t, newHead, targetInput, false)
	h.note(t, "target_advance", map[string]any{"review_before": next, "review_after": afterTarget, "target_before": base.Changeset, "target_after": targetInput, "review_token_does_not_pin_target": true})

	// Native branch rules remain in force. This probe does not weaken them,
	// forge an independent verdict, enable auto-merge or change policy.
	landID := filepath.Base(h.output) + "-land"
	land := contractLand(afterTarget, again.Submission.Lease(), landID)
	h.contractLostResponse(t, land...)
	landStatus := h.contractStatus(t, landID, "land_review")
	landed := h.contractReview(t, r.Number)
	if landStatus.Queued || landed.State != "landed" || !validObjectID(landed.Landed) || landStatus.LandedTip != landed.Landed {
		t.Fatal("land is queued/unproved; do not infer target completion")
	}
	*targetHead = landed.Landed
	if b := h.branch(t, target); b.Changeset != landed.Landed {
		t.Fatal("review result differs from actual target")
	}
	if b := h.branch(t, source); b.Changeset != newHead {
		t.Fatal("land deleted or rewrote source branch")
	}
	h.contractContains(t, landed.Landed, newHead, true)
	h.contractContains(t, landed.Landed, targetInput, true)
	var history struct {
		Entries []struct {
			ID      string
			Parents []string
		}
	}
	contractDecode(t, h.command(t, "log", landed.Landed, "-n", "1"), &history)
	if len(history.Entries) != 1 || len(history.Entries[0].Parents) != 2 {
		t.Fatal("merge_commit did not preserve two parents")
	}
	issue, err := h.client.Read(t.Context(), n)
	if err != nil {
		t.Fatal(err)
	}
	completed := issue.State == "closed" && issue.CloseReason == "completed" && issue.Claim == nil && issue.Submission == nil
	h.note(t, "land_recovery", map[string]any{"status": landStatus, "review": landed, "issue": n, "issue_state": issue.State, "issue_completed": completed, "claim_present": issue.Claim != nil, "submission_present": issue.Submission != nil, "target_input": targetInput, "merge_parents": history.Entries[0].Parents, "no_write_replay": true})
	if !completed {
		// Observe the real failure instead of treating land as task completion.
		// Never reacquire, release then close, or fall back to an unfenced close.
		var resumeFailure struct{ Schema, Reason string }
		observer, _ := NewTaskClient(func(ctx context.Context, scope QueryScope, args ...string) ([]byte, error) {
			b, e := h.execute(ctx, scope, args...)
			if e != nil {
				_ = json.Unmarshal(b, &resumeFailure)
			}
			return b, e
		}, QueryScope{}, h.repo)
		if _, err := observer.Transition(t.Context(), again.Submission.Lease(), TaskResume, 0, ""); !errors.Is(err, ErrTaskOwnershipLost) || resumeFailure.Schema != "scion.cli.error/v1" || resumeFailure.Reason != "SUBMISSION_LOST" {
			t.Fatal("post-land original submission outcome changed; inspect completion contract", err)
		}
		status, b := h.rest(t, http.MethodPatch, "/issues/"+decimal(n), map[string]any{"state": "ISSUE_STATE_CLOSED", "closeReason": "completed", "runId": again.Submission.RunID, "fencingToken": strconv.FormatUint(again.Submission.FencingToken, 10)})
		var refusal struct{ Error struct{ Reason string } }
		contractDecode(t, b, &refusal)
		if status != http.StatusConflict || refusal.Error.Reason != "CLAIM_LOST" {
			t.Fatal("post-land fenced close outcome changed; inspect completion contract")
		}
		h.note(t, "completion_blocker", map[string]any{"land_does_not_complete_issue": true, "original_resume": "SUBMISSION_LOST", "current_task_adapter_mapping": "ownership_lost; no reacquire or completion inferred", "original_fenced_close": "CLAIM_LOST", "production_completion": "unsupported until an official safe completion contract is proved", "cleanup": "close unoccupied synthetic issue as not_planned; not business completion"})
	}

	independent := filepath.Join(h.private, "independent")
	h.command(t, "clone", h.origin+"/"+h.repo, independent, "--ref", target)
	h.contractClean(t, independent, landed.Landed)
	for name, want := range map[string]string{"author-one.txt": "author version one\n", "author-two.txt": "author version two\n", "target-only.txt": "concurrent isolated target advancement\n"} {
		got, e := os.ReadFile(filepath.Join(independent, name))
		if e != nil || string(got) != want {
			t.Fatal("independent clone did not reproduce merged fixture")
		}
	}
	h.note(t, "independent_result", map[string]any{"version": landed.Landed, "clean_full_clone": true, "synthetic_files_verified": 3, "strict_prevalidated_auto_merge": "unsupported: no tested atomic candidate/target validation contract"})

	// Reproduce a retarget between consumer preflight and the guarded write.
	// Both targets are disposable. Never test this race against a real target.
	redirect, redirectHead := h.contractBranch(t, prefix+"/redirect", base.Changeset)
	var original contractReview
	contractDecode(t, h.command(t, "review", "create", newHead, "--target", other, "--title", "Isolated retarget contract "+filepath.Base(h.output), "--request-id", filepath.Base(h.output)+"-retarget-create"), &original)
	if original.Number <= 0 || original.Repo != h.repo || original.Target != other || original.Head != newHead {
		t.Fatal("invalid retarget probe Review")
	}
	h.trackContractReview(t, original.Number)
	h.command(t, "review", "edit", decimal(original.Number), "--target", redirect)
	changed := h.contractReview(t, original.Number)
	if changed.Revision != original.Revision || changed.Head != original.Head || changed.Target != redirect {
		t.Fatal("retarget token contract changed; reassess target guard")
	}
	h.command(t, "review", "land", decimal(original.Number), "--strategy", "merge_commit", "--no-delete-branch", "--expected-revision", decimal(original.Revision), "--expected-head", original.Head, "--request-id", filepath.Base(h.output)+"-retarget-land")
	redirected := h.contractReview(t, original.Number)
	if redirected.State != "landed" || !validObjectID(redirected.Landed) {
		t.Fatal("retarget land is unproved")
	}
	*redirectHead = redirected.Landed
	if b := h.branch(t, redirect); b.Changeset != redirected.Landed {
		t.Fatal("retarget result not on actual target")
	}
	if b := h.branch(t, other); b.Changeset != base.Changeset {
		t.Fatal("retarget probe moved the original target")
	}
	h.note(t, "target_guard_blocker", map[string]any{"original": original, "after_retarget": changed, "landed": redirected, "stale_snapshot_land_accepted": true, "production_merge": "unsupported without atomic target identity guard or proven native target immutability; manual approval alone does not close race"})
}

type contractReview struct {
	Schema, Repo, Head, Target, State, Landed string
	Number, Revision                          int64
	UpdateState                               string `json:"update_state"`
}
type contractStatus struct {
	Schema, Repo, Operation, State, Head string
	RequestID                            string `json:"request_id"`
	ReviewNumber                         int64  `json:"review_number"`
	LandedTip                            string `json:"landed_tip"`
	Queued                               bool
}

func contractDecode(t *testing.T, b []byte, out any) {
	t.Helper()
	if json.Unmarshal(b, out) != nil {
		t.Fatal("invalid native contract JSON; inspect private receipt")
	}
}
func (h *taskHubProbe) contractReview(t *testing.T, n int64) contractReview {
	t.Helper()
	var r contractReview
	contractDecode(t, h.command(t, "review", "show", decimal(n)), &r)
	if r.Schema != "scion.cli.review/v1" || r.Repo != h.repo || r.Number != n || r.Revision <= 0 || !validObjectID(r.Head) {
		t.Fatal("invalid review identity/snapshot")
	}
	return r
}
func (h *taskHubProbe) contractStatus(t *testing.T, id, operation string) contractStatus {
	t.Helper()
	var s contractStatus
	contractDecode(t, h.command(t, "review", "op-status", id), &s)
	if s.Schema != "scion.cli.review-write-status/v1" || s.Repo != h.repo || s.RequestID != id || s.Operation != operation || s.State != "succeeded" {
		t.Fatal("write status cannot prove the original operation; inspect private receipt, never replay")
	}
	return s
}
func contractFence(l TaskLease) []string {
	return []string{"--issue", decimal(l.Number), "--run-id=" + l.RunID, "--fencing-token=" + strconv.FormatUint(l.FencingToken, 10)}
}
func contractLand(r contractReview, l TaskLease, id string) []string {
	return append([]string{"review", "land", decimal(r.Number), "--strategy", "merge_commit", "--no-delete-branch", "--expected-revision", decimal(r.Revision), "--expected-head", r.Head, "--request-id", id}, contractFence(l)...)
}
func (h *taskHubProbe) contractLostResponse(t *testing.T, args ...string) {
	t.Helper()
	// The observer has durable private receipts for diagnosis/cleanup, but this
	// consumer sees only an unknown outcome, as when a successful reply is lost.
	writeOnce := func() ([]byte, error) {
		if _, err := h.execute(t.Context(), QueryScope{}, append([]string{"--json", "--repo", h.repo}, args...)...); err != nil {
			t.Fatal("native write failed; inspect original private receipt, do not replay")
		}
		return nil, ErrTaskUnknown
	}
	b, consumerErr := writeOnce()
	if len(b) != 0 || !errors.Is(consumerErr, ErrTaskUnknown) {
		t.Fatal("lost response incorrectly classified")
	}
}
func (h *taskHubProbe) contractRejectLand(t *testing.T, r contractReview, l TaskLease, suffix, reason string) {
	t.Helper()
	before := h.branch(t, r.Target)
	b, err := h.execute(t.Context(), QueryScope{}, append([]string{"--json", "--repo", h.repo}, contractLand(r, l, filepath.Base(h.output)+"-"+suffix)...)...)
	var failure struct {
		Schema string
		Reason string
	}
	contractDecode(t, b, &failure)
	if err == nil || failure.Schema != "scion.cli.error/v1" || failure.Reason != reason {
		t.Fatal("expected structured native fencing/drift rejection missing; inspect receipt")
	}
	if after := h.branch(t, r.Target); after != before {
		t.Fatal("rejected land moved target")
	}
}
func (h *taskHubProbe) contractBranch(t *testing.T, name, base string) (string, *string) {
	t.Helper()
	h.command(t, "branch", "create", name, base)
	return name, h.trackContractBranch(t, name, base)
}
func (h *taskHubProbe) trackContractBranch(t *testing.T, name, base string) *string {
	t.Helper()
	known := base
	if b := h.branch(t, name); b.Changeset != base {
		t.Fatal("new isolated branch differs from requested base")
	}
	t.Cleanup(func() {
		b, ok := h.contractCleanupBranch(t, name)
		if !ok {
			return
		}
		if b.Changeset != known {
			t.Error("isolated branch changed without a reconciled receipt; preserved")
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), TaskQueryTimeout)
		defer cancel()
		if _, e := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "branch", "rm", name, "--expected-version", strconv.FormatUint(b.Version, 10)); e != nil {
			t.Error("isolated branch CAS cleanup failed")
		}
	})
	return &known
}
func (h *taskHubProbe) trackContractReview(t *testing.T, n int64) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), TaskQueryTimeout)
		defer cancel()
		b, e := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "review", "show", decimal(n))
		var r contractReview
		if e != nil || json.Unmarshal(b, &r) != nil || r.Repo != h.repo || r.Number != n {
			t.Error("cannot reconcile isolated Review for cleanup")
			return
		}
		if r.State != "open" {
			return
		}
		if _, e := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "review", "close", decimal(n)); e != nil {
			t.Error("isolated review cleanup failed")
		}
	})
}

func (h *taskHubProbe) contractCleanupBranch(t *testing.T, name string) (taskProbeBranch, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), TaskQueryTimeout)
	defer cancel()
	b, e := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "branch", "ls")
	var page struct {
		Schema, Repo string
		Branches     []taskProbeBranch
	}
	if e == nil && json.Unmarshal(b, &page) == nil && page.Schema == "scion.cli.branches/v1" && page.Repo == h.repo {
		for _, branch := range page.Branches {
			if branch.Name == name && validObjectID(branch.Changeset) && branch.Version > 0 {
				return branch, true
			}
		}
	}
	t.Error("cannot reconcile original branch for cleanup; preserved")
	return taskProbeBranch{}, false
}
func (h *taskHubProbe) contractCommit(t *testing.T, work, name, body string) string {
	t.Helper()
	f, e := os.OpenFile(filepath.Join(work, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.WriteString(body)
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		t.Fatal("cannot save synthetic file")
	}
	h.command(t, "-C", work, "commit", "--author", "TeamX Contract Probe <contract-probe@teamx.local>", "-m", "Synthetic native review contract", "--", name)
	h.command(t, "-C", work, "land", "--fast-forward-only", "--request-id", filepath.Base(h.output)+"-"+filepath.Base(work)+"-"+name)
	var rev struct{ Schema, ID string }
	contractDecode(t, h.command(t, "-C", work, "rev-parse", "HEAD"), &rev)
	if rev.Schema != "scion.cli.rev-parse/v1" || !validObjectID(rev.ID) {
		t.Fatal("invalid published version")
	}
	return rev.ID
}
func (h *taskHubProbe) contractClean(t *testing.T, work, head string) {
	t.Helper()
	var remote struct{ Schema, Name, Endpoint, Repo string }
	contractDecode(t, h.command(t, "-C", work, "remote", "-v"), &remote)
	if remote.Schema != "scion.cli.remote/v1" || remote.Name != "origin" || remote.Endpoint != h.origin || remote.Repo != h.repo {
		t.Fatal("working copy origin differs from selected repository")
	}
	var rev struct{ ID string }
	contractDecode(t, h.command(t, "-C", work, "rev-parse", "HEAD"), &rev)
	if rev.ID != head {
		t.Fatal("checkout is not exact requested version")
	}
	var status struct {
		Schema                               string
		Base, Pending                        *string
		Ahead                                int
		Added, Modified, Deleted, Conflicted []string
	}
	contractDecode(t, h.command(t, "-C", work, "status"), &status)
	if status.Schema != "scion.cli.status/v1" || status.Base == nil || *status.Base != head || status.Pending != nil || status.Ahead != 0 || len(status.Added)+len(status.Modified)+len(status.Deleted)+len(status.Conflicted) != 0 {
		t.Fatal("checkout is not clean")
	}
	// Native working-copy format is inspected only in this pinned CLI probe,
	// never exposed as a consumer contract or modified to force acceptance.
	b, e := os.ReadFile(filepath.Join(work, ".scion", "state.json"))
	var state struct {
		Format         int
		Endpoint, Repo string
		Sparse         *[]string
		Conflict       json.RawMessage
		Stack          []string
		Head           *string
	}
	if e != nil {
		t.Fatal("working copy state unavailable")
	}
	contractDecode(t, b, &state)
	if state.Format <= 0 || state.Endpoint != h.origin || state.Repo != h.repo || state.Sparse != nil || state.Head != nil || len(state.Stack) != 0 || len(state.Conflict) > 0 && string(state.Conflict) != "null" {
		t.Fatal("working copy is sparse, pending, conflicted or has a different origin")
	}
}
func (h *taskHubProbe) contractContains(t *testing.T, descendant, ancestor string, want bool) {
	t.Helper()
	var result struct {
		Schema string
		Bases  []string
	}
	contractDecode(t, h.command(t, "merge-base", descendant, ancestor), &result)
	if result.Schema != "scion.cli.merge-base/v1" || slices.Contains(result.Bases, ancestor) != want {
		t.Fatal("native ancestry does not prove expected containment")
	}
}
