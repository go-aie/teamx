//go:build e2e

package scion

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// This fixture only accepts explicitly supplied, disposable loopback services.
// It never restarts or changes settings on the operator's actual Hub.
func TestNativeRestrictedQueueRestartRealHub(t *testing.T) {
	path := os.Getenv("TEAMX_SCION_TEST_ISOLATED_CONFIG")
	if path == "" {
		t.Skip("supply an isolated Core/Hub fixture with private restart control")
	}
	var config struct{ Core, Hub, Credentials, CLI, Subject, Root, Proto string }
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &config) != nil {
		t.Fatal("isolated fixture configuration unavailable")
	}
	for _, address := range []string{config.Core, config.Hub} {
		u, e := url.Parse(address)
		if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
			t.Fatal("fixture must use explicit loopback-only services")
		}
	}
	if !filepath.IsAbs(config.Root) || !filepath.IsAbs(config.Credentials) || !filepath.IsAbs(config.CLI) || !filepath.IsAbs(config.Proto) || config.Subject != "probe-author" {
		t.Fatal("explicit isolated fixture paths and subject required")
	}
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	h := &taskHubProbe{program: config.CLI, origin: config.Core, hub: config.Hub, repo: "probe/restricted-" + stamp, private: t.TempDir(), output: filepath.Join(config.Root, "evidence-"+stamp), defaultBranch: "main"}
	verifyTaskCLI(t, h.program)
	if os.Mkdir(h.output, 0700) != nil {
		t.Fatal("fresh isolated evidence directory required")
	}
	h.values = Values(h.origin, config.Credentials)
	h.client, _ = NewTaskClient(h.execute, QueryScope{}, h.repo)
	h.command(t, "whoami", h.origin)
	h.command(t, "repo", "create", h.repo)
	base := h.branch(t, "main")
	target, targetHead := h.contractBranch(t, "epic", base.Changeset)
	other, _ := h.contractBranch(t, "other", base.Changeset)
	values := h.restrictedTargetToken(t, target)
	// The same subject's wider credential only prepares synthetic objects and
	// edits metadata. Every land of this Review uses the one exact-target token.
	work := filepath.Join(h.private, "author")
	h.command(t, "clone", h.origin+"/"+h.repo, work, "--ref", target)
	h.command(t, "-C", work, "switch", "-c", "task", "--base", base.Changeset)
	sourceHead := h.trackContractBranch(t, "task", base.Changeset)
	head := h.contractCommit(t, work, "queue-proof.txt", "isolated queued merge\n")
	*sourceHead = head
	n := h.create(t, "queue-code", 0)
	claim, err := h.client.Acquire(t.Context(), n, "Task probe original retained claim")
	if err != nil {
		t.Fatal(err)
	}
	h.retainLease(t, claim.Lease())
	var review contractReview
	contractDecode(t, h.command(t, append([]string{"review", "create", head, "--target", target, "--title", "Isolated queue scope proof", "--request-id", "queue-create"}, contractFence(claim.Lease())...)...), &review)
	h.trackContractReview(t, review.Number)
	// Expired credentials cannot start a new write, even for their allowed
	// target. No broader credential or replacement token is used for this intent.
	expiring := h.restrictedTargetTokenTTL(t, target, 2*time.Second)
	time.Sleep(2100 * time.Millisecond)
	expiredResponse, expiredErr := h.invoke(t.Context(), expiring, append([]string{"--json", "--repo", h.repo}, contractLand(review, claim.Lease(), "expired-land")...)...)
	if expiredErr == nil || h.branch(t, target).Changeset != base.Changeset || h.branch(t, other).Changeset != base.Changeset {
		t.Fatal("expired token advanced a target")
	}
	h.note(t, "expired_token", map[string]any{"write_refused": true, "response": string(expiredResponse), "targets_unchanged": true})
	// This rule belongs only to this newly created disposable repository.
	h.command(t, "repo", "protect", h.repo, target, "--gate", "--gate-timeout", "300")
	request := "queue-restricted-land"
	_, err = h.invoke(t.Context(), values, append([]string{"--json", "--repo", h.repo}, contractLand(review, claim.Lease(), request)...)...)
	if err != nil {
		t.Fatal("restricted queue admission failed; inspect original receipts, no broad retry")
	}
	if h.branch(t, target).Changeset != base.Changeset || h.branch(t, other).Changeset != base.Changeset {
		t.Fatal("queue moved a target before its verdict")
	}
	queued := h.contractReview(t, review.Number)
	var queueInfo struct {
		CandidateVerification *struct {
			State     string
			RequestID string `json:"request_id"`
		} `json:"candidate_verification"`
	}
	contractDecode(t, h.command(t, "review", "show", decimal(review.Number)), &queueInfo)
	if queued.State != "open" || queued.Landed != "" || queueInfo.CandidateVerification == nil || (queueInfo.CandidateVerification.State != "queued" && queueInfo.CandidateVerification.State != "verifying") {
		t.Fatal("Review did not enter a durable queue")
	}
	// Exercise retarget under another admitted caller while the original queue
	// owns the operation. Either a native refusal or frozen original target is
	// required; never accept movement of the unauthorized target.
	_, retargetErr := h.execute(t.Context(), QueryScope{}, "--json", "--repo", h.repo, "review", "edit", decimal(review.Number), "--target", other)
	h.note(t, "queued_retarget", map[string]any{"refused": retargetErr != nil, "review": h.contractReview(t, review.Number), "unauthorized_target_unchanged": h.branch(t, other).Changeset == base.Changeset})
	if h.branch(t, other).Changeset != base.Changeset {
		t.Fatal("queued retarget moved unauthorized target")
	}
	generation := 0
	if b, err := os.ReadFile(filepath.Join(config.Root, "generation")); err == nil {
		generation, err = strconv.Atoi(string(b))
		if err != nil {
			t.Fatal("invalid fixture generation")
		}
	}
	if os.WriteFile(filepath.Join(config.Root, "restart"), []byte("both"), 0600) != nil {
		t.Fatal("cannot request isolated fixture restart")
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		b, err := os.ReadFile(filepath.Join(config.Root, "generation"))
		if err == nil && string(b) == strconv.Itoa(generation+1) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("isolated Core/Hub restart did not settle")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Only read operations after restart: no second land, even with the same ID.
	var candidate struct {
		CandidateVerification *struct {
			State     string
			Candidate *struct{ ID, Target string }
		} `json:"candidate_verification"`
	}
	for {
		b, e := h.execute(t.Context(), QueryScope{}, "--json", "--repo", h.repo, "review", "show", decimal(review.Number))
		if e == nil && json.Unmarshal(b, &candidate) == nil && candidate.CandidateVerification != nil && candidate.CandidateVerification.Candidate != nil && candidate.CandidateVerification.Candidate.ID != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("original queue candidate unavailable after restart")
		}
		time.Sleep(200 * time.Millisecond)
	}
	c := candidate.CandidateVerification.Candidate
	if c.Target != target || h.branch(t, target).Changeset != base.Changeset || h.branch(t, other).Changeset != base.Changeset {
		t.Fatal("recovered candidate lost its exact target")
	}
	_, postRestartRetargetErr := h.execute(t.Context(), QueryScope{}, "--json", "--repo", h.repo, "review", "edit", decimal(review.Number), "--target", other)
	if postRestartRetargetErr == nil || h.contractReview(t, review.Number).Target != target {
		t.Fatal("restarted original queue allowed its Review to retarget")
	}
	// Use the public native verifier RPC, with the secret expanded from the
	// child's environment. No secret is present in process arguments or logs.
	credential, _ := os.ReadFile(config.Credentials)
	var secrets map[string]string
	contractDecode(t, credential, &secrets)
	u, _ := url.Parse(config.Core)
	rpc := exec.CommandContext(t.Context(), "grpcurl", "-plaintext", "-import-path", config.Proto, "-proto", "scion/v1/land.proto", "-expand-headers", "-H", "Authorization: Bearer ${TEAMX_SCION_GATE_TOKEN}", "-d", string(mustProbeJSON(map[string]any{"repo": h.repo, "candidate": c.ID, "pass": true, "message": "Synthetic fixture verification"})), u.Host, "scion.v1.LandService/ReportGate")
	rpc.Env = append(os.Environ(), "TEAMX_SCION_GATE_TOKEN="+secrets[config.Core])
	if _, err := rpc.Output(); err != nil {
		t.Fatal("native isolated gate verdict failed; inspect fixture state")
	}
	for {
		landed := h.contractReview(t, review.Number)
		if landed.State == "landed" {
			*targetHead = landed.Landed
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("original queued land did not settle")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !validObjectID(*targetHead) || h.branch(t, target).Changeset != *targetHead || h.branch(t, other).Changeset != base.Changeset || h.branch(t, "task").Changeset != head || h.branch(t, "main") != base {
		t.Fatal("queued/restarted land changed the wrong branch or lost its source")
	}
	// Recover the external original request read-only under its original scope.
	b, err = h.invoke(t.Context(), values, "--json", "--repo", h.repo, "review", "op-status", request)
	var status contractStatus
	contractDecode(t, b, &status)
	if err != nil || status.RequestID != request || status.ReviewNumber != review.Number || status.Head != head || status.State != "succeeded" || (!status.Queued && status.LandedTip != *targetHead) || queueInfo.CandidateVerification.RequestID == "" {
		t.Fatal("original restricted queued request outcome not proved")
	}
	coreStatus := h.command(t, "land", "--status", queueInfo.CandidateVerification.RequestID)
	var coreReceipt struct {
		Schema, Repo, State, Tip string
		RequestID                string `json:"request_id"`
	}
	contractDecode(t, coreStatus, &coreReceipt)
	if coreReceipt.Schema != "scion.cli.land-status/v1" || coreReceipt.Repo != h.repo || coreReceipt.RequestID != queueInfo.CandidateVerification.RequestID || coreReceipt.State != "landed" || coreReceipt.Tip != *targetHead {
		t.Fatal("original Core queue binding does not prove the exact landed result")
	}
	h.note(t, "original_core_status", json.RawMessage(coreStatus))
	h.note(t, "queue_restart", map[string]any{"core_and_hub_restarted": true, "candidate_target": c.Target, "request": status, "unauthorized_target_unchanged": true, "review_land_calls": 1, "retarget_refused": retargetErr != nil, "claim": "original; no submit, resume or reacquire"})
	// Unprotect only the fixture's own branch so ordinary CAS cleanup can run.
	h.command(t, "repo", "unprotect", h.repo, target)
}

func mustProbeJSON(v any) []byte { b, _ := json.Marshal(v); return b }
