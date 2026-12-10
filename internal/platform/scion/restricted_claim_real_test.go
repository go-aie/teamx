//go:build e2e

package scion

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

// A bounded feasibility probe, not a production adapter or a capability flag.
// A refusal stops this candidate; it must never retry with a broader credential.
func TestNativeRestrictedTargetRetainedClaimRealHub(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_RESTRICTED_CLAIM") != "1" {
		t.Skip("set TEAMX_SCION_TEST_RESTRICTED_CLAIM=1: isolated exact-target token/branch/Issue/Review write opt-in required")
	}
	h := newTaskHubProbe(t)
	h.note(t, "release_gate", "feasibility only; queue/restart/control and production assembly remain unproved even if this probe passes")
	base := h.branch(t, h.defaultBranch)
	t.Cleanup(func() {
		if after, ok := h.contractCleanupBranch(t, h.defaultBranch); !ok || after != base {
			t.Error("default branch changed; reconcile private receipts")
		}
	})
	prefix := "teamx/restricted-probe/" + filepath.Base(h.output)
	target, targetHead := h.contractBranch(t, prefix+"/epic", base.Changeset)
	other, _ := h.contractBranch(t, prefix+"/other", base.Changeset)
	values := h.restrictedTargetToken(t, target)
	call := func(args ...string) ([]byte, error) {
		return h.invoke(t.Context(), values, append([]string{"--json", "--repo", h.repo}, args...)...)
	}
	work := filepath.Join(h.private, "author")
	h.command(t, "clone", h.origin+"/"+h.repo, work, "--ref", target)
	source := prefix + "/task"
	h.command(t, "-C", work, "switch", "-c", source, "--base", base.Changeset)
	sourceHead := h.trackContractBranch(t, source, base.Changeset)
	head := h.contractCommit(t, work, "restricted-probe.txt", "isolated retained-claim candidate\n")
	*sourceHead = head
	root := h.create(t, "epic", 0)
	n := h.create(t, "code", root)
	claim, err := h.client.Acquire(t.Context(), n, "Task probe retained original claim")
	if err != nil {
		t.Fatal("original claim unavailable", err)
	}
	lease := claim.Lease()
	h.retainLease(t, lease)
	var r contractReview
	create := append([]string{"review", "create", head, "--target", target, "--title", "Isolated retained-claim candidate", "--request-id", filepath.Base(h.output) + "-create"}, contractFence(lease)...)
	contractDecode(t, h.command(t, create...), &r)
	if r.Repo != h.repo || r.Number <= 0 || r.Head != head || r.Target != target {
		t.Fatal("Review creation differs from original task candidate")
	}
	h.trackContractReview(t, r.Number)
	// Deliberately no submit/resume/acquire. The native editing claim is retained.
	if _, err := h.client.Renew(t.Context(), lease, TaskCheckpoint{Stage: "review"}); err != nil {
		t.Fatal("original claim cannot be maintained during review", err)
	}
	h.command(t, "review", "edit", decimal(r.Number), "--target", other)
	changed := h.contractReview(t, r.Number)
	if changed.Target != other || changed.Revision != r.Revision || changed.Head != r.Head {
		t.Fatal("retarget protocol changed; reassess candidate")
	}
	b, landErr := call(contractLand(r, lease, filepath.Base(h.output)+"-retarget-land")...)
	var rejection struct{ Schema, Reason string }
	_ = json.Unmarshal(b, &rejection)
	if landErr == nil || rejection.Schema != "scion.cli.error/v1" {
		h.note(t, "candidate_blocker", "restricted token did not definitely refuse retarget; no broad retry")
		t.Fatal("restricted retarget refusal missing; reconcile targets before cleanup")
	}
	if h.branch(t, target).Changeset != base.Changeset || h.branch(t, other).Changeset != base.Changeset {
		t.Fatal("retarget refusal moved a target")
	}
	h.note(t, "direct_retarget", map[string]any{"original": r, "changed": changed, "native_rejection": rejection, "both_targets_unchanged": true})
	h.command(t, "review", "edit", decimal(r.Number), "--target", target)
	r = h.contractReview(t, r.Number)
	landID := filepath.Base(h.output) + "-land"
	b, landErr = call(contractLand(r, lease, landID)...)
	if landErr != nil {
		h.note(t, "candidate_blocker", map[string]any{"stage": "exact_target_land", "original_request": landID, "no_broad_retry": true, "both_targets_unchanged": h.branch(t, target).Changeset == base.Changeset && h.branch(t, other).Changeset == base.Changeset})
		t.Fatal("restricted exact-target land failed; inspect original receipt, no broader retry")
	}
	// Drop the write response at the consumer boundary. A fresh invocation may
	// only inspect the original request, never replay land or change identity.
	b, err = call("review", "op-status", landID)
	var status contractStatus
	contractDecode(t, b, &status)
	landed := h.contractReview(t, r.Number)
	if err != nil || status.Schema != "scion.cli.review-write-status/v1" || status.RequestID != landID || status.Operation != "land_review" || status.Queued || status.State != "succeeded" || landed.State != "landed" || status.LandedTip != landed.Landed || !validObjectID(landed.Landed) {
		t.Fatal("original restricted land not proved; queue requires separate evidence")
	}
	*targetHead = landed.Landed
	if h.branch(t, target).Changeset != landed.Landed || h.branch(t, source).Changeset != head || h.branch(t, other).Changeset != base.Changeset {
		t.Fatal("restricted land result/source/other target mismatch")
	}
	var history struct {
		Entries []struct {
			ID      string
			Parents []string
		}
	}
	contractDecode(t, h.command(t, "log", landed.Landed, "-n", "1"), &history)
	if len(history.Entries) != 1 || history.Entries[0].ID != landed.Landed || len(history.Entries[0].Parents) != 2 || !slices.Contains(history.Entries[0].Parents, base.Changeset) || !slices.Contains(history.Entries[0].Parents, head) {
		t.Fatal("actual target input and merge parents not proved")
	}
	inspection, err := h.client.Inspect(t.Context(), n, &lease)
	if err != nil || inspection.Ownership != TaskOwned || inspection.Issue.Claim == nil || inspection.Issue.Submission != nil || inspection.Issue.State != "open" {
		t.Fatal("land did not preserve the original claim")
	}
	if _, err := h.client.Renew(t.Context(), lease, TaskCheckpoint{Stage: "test"}); err != nil {
		t.Fatal("post-land original claim cannot be renewed", err)
	}
	independent := filepath.Join(h.private, "independent")
	h.command(t, "clone", h.origin+"/"+h.repo, independent, "--ref", target)
	h.contractClean(t, independent, landed.Landed)
	contents, err := os.ReadFile(filepath.Join(independent, "restricted-probe.txt"))
	if err != nil || string(contents) != "isolated retained-claim candidate\n" {
		t.Fatal("independent exact result verification failed")
	}
	h.note(t, "retained_claim_land", map[string]any{"review": landed, "original_request": status, "target_input": base.Changeset, "original_claim_owned_and_renewed": true, "independent_result_verified": true, "submit_calls": 0})
	closeStatus, _ := h.rest(t, http.MethodPatch, "/issues/"+decimal(n), map[string]any{"state": "ISSUE_STATE_CLOSED", "closeReason": "completed", "runId": lease.RunID, "fencingToken": strconv.FormatUint(lease.FencingToken, 10)})
	issue, err := h.client.Read(t.Context(), n)
	if closeStatus != http.StatusOK || err != nil || issue.State != "closed" || issue.CloseReason != "completed" || issue.Claim != nil || issue.Submission != nil {
		t.Fatal("original fenced close did not complete the exact Issue")
	}
	h.note(t, "fenced_close", map[string]any{"issue": n, "state": issue.State, "close_reason": issue.CloseReason, "request_recovery": "not proved: current Issue state alone is not an original close receipt", "remaining_gates": "formal rework, identity/expiry/takeover/reopen, queued/restart scope, pause/stop, token expiry, close response loss and local dependency settlement"})
	// The consumer loses the close response (the private observer above keeps
	// bytes only for diagnosis). Compare read-only evidence with an external
	// close under the same subject, without issuing that task's pending fenced
	// close. Shared subject/current completed must not prove our original write.
	ours := h.restrictedCloseObservation(t, n)
	externalNumber := h.create(t, "external-close", root)
	externalClaim, err := h.client.Acquire(t.Context(), externalNumber, "Task probe external close control")
	if err != nil {
		t.Fatal("external-close control claim unavailable", err)
	}
	h.retainLease(t, externalClaim.Lease())
	h.command(t, "issue", "close", decimal(externalNumber))
	external := h.restrictedCloseObservation(t, externalNumber)
	if ours != external {
		t.Fatal("native close observation changed; inspect whether it now proves the original request")
	}
	h.note(t, "completion_recovery_blocker", map[string]any{
		"original_fenced_close":                           map[string]any{"issue": n, "write_calls": 1, "consumer_received_response": false, "read_observation": ours},
		"external_same_subject_close":                     map[string]any{"issue": externalNumber, "original_fenced_close_calls": 0, "read_observation": external},
		"current_completed_is_not_original_request_proof": true,
		"candidate_eligible":                              false,
		"production_assembly":                             "not attempted; stop candidate at missing exact completion recovery",
		"remaining_probes":                                "not run after decisive missing completion proof; direct success does not prove queue/restart/control/expiry or full combination",
	})
	// An external reopen must fence the old run, even when the subject is shared.
	h.command(t, "issue", "reopen", decimal(n))
	statusCode, failureBytes := h.rest(t, http.MethodPatch, "/issues/"+decimal(n), map[string]any{"state": "ISSUE_STATE_CLOSED", "closeReason": "completed", "runId": lease.RunID, "fencingToken": strconv.FormatUint(lease.FencingToken, 10)})
	var failure struct{ Error struct{ Reason string } }
	contractDecode(t, failureBytes, &failure)
	reopened, err := h.client.Read(t.Context(), n)
	if statusCode != http.StatusConflict || failure.Error.Reason != "CLAIM_LOST" || err != nil || reopened.State != "open" || reopened.Claim != nil {
		t.Fatal("old close crossed an external reopen")
	}
	h.note(t, "reopen_fence", map[string]any{"old_close_rejected": true, "reason": failure.Error.Reason, "issue_remains_open": true, "reacquire_calls": 0})
}

// Only compare outcome evidence after validating each exact Issue identity.
// Native timeline IDs/timestamps distinguish events, but do not identify the
// caller's completion request or bind that event to its run/Review/result.
func (h *taskHubProbe) restrictedCloseObservation(t *testing.T, number int64) (closed struct{ State, Reason, Actor, Detail string }) {
	t.Helper()
	var issue struct {
		Schema, Repo, State string
		Number              int64
		CloseReason         string `json:"close_reason"`
		Claim, Submission   json.RawMessage
		Timeline            []struct{ Kind, Actor, Detail string }
	}
	contractDecode(t, h.command(t, "issue", "show", decimal(number)), &issue)
	if issue.Schema != "scion.cli.issue/v1" || issue.Repo != h.repo || issue.Number != number || issue.State != "closed" || issue.CloseReason != "completed" || len(issue.Claim) != 0 && string(issue.Claim) != "null" || len(issue.Submission) != 0 && string(issue.Submission) != "null" {
		t.Fatal("close observation identity/completed state mismatch")
	}
	for _, event := range issue.Timeline {
		if event.Kind == "closed" {
			closed.State, closed.Reason, closed.Actor, closed.Detail = issue.State, issue.CloseReason, event.Actor, event.Detail
		}
	}
	if closed.Actor != os.Getenv("TEAMX_SCION_SUBJECT") || closed.Detail != "completed" {
		t.Fatal("native close event differs; reassess original request evidence")
	}
	return closed
}

func (h *taskHubProbe) restrictedTargetToken(t *testing.T, target string) map[string]string {
	return h.restrictedTargetTokenTTL(t, target, 10*time.Minute)
}

func (h *taskHubProbe) restrictedTargetTokenTTL(t *testing.T, target string, ttl time.Duration) map[string]string {
	t.Helper()
	data := h.command(t, "token", "create", "--description", "Task probe exact target "+filepath.Base(h.output), "--scope", h.repo, "--action", "land", "--ref", target, "--ttl", strconv.FormatInt(int64(ttl/time.Second), 10)+"s")
	var token struct {
		Schema, ID, Subject, Token, Kind string
		Scope                            []string
		Expires                          int64 `json:"expires_at_ms"`
	}
	contractDecode(t, data, &token)
	if token.ID == "" {
		t.Fatal("token mint outcome unknown; reconcile before any retry")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), TaskQueryTimeout)
		defer cancel()
		if _, err := h.execute(ctx, QueryScope{}, "--json", "token", "revoke", token.ID); err != nil {
			t.Error("temporary exact-target token revocation failed; reconcile private receipt")
		}
	})
	if token.Schema != "scion.cli.token/v1" || token.Subject != os.Getenv("TEAMX_SCION_SUBJECT") || token.Token == "" || token.Kind != "pat" || !slices.Equal(token.Scope, []string{"land " + h.repo + " refs=" + target}) || token.Expires <= time.Now().UnixMilli() || token.Expires > time.Now().Add(11*time.Minute).UnixMilli() {
		t.Fatal("minted credential identity/exact scope/lifetime unproved")
	}
	path := filepath.Join(h.private, "exact-target-"+strconv.FormatInt(int64(ttl), 10)+"-credentials.json")
	secret, _ := json.Marshal(map[string]string{h.origin: token.Token})
	if os.WriteFile(path, secret, 0600) != nil {
		t.Fatal("cannot store temporary exact-target credential")
	}
	values := Values(h.origin, path)
	data, err := h.invoke(t.Context(), values, "--json", "whoami", h.origin)
	var who struct{ Schema, Endpoint, Subject string }
	contractDecode(t, data, &who)
	if err != nil || who.Schema != "scion.cli.whoami/v1" || who.Endpoint != h.origin || who.Subject != token.Subject {
		t.Fatal("restricted credential does not authenticate as original subject")
	}
	h.note(t, "restricted_token", map[string]any{"subject": token.Subject, "scope": token.Scope, "expires_at_ms": token.Expires, "same_subject_authenticated": true})
	return values
}
