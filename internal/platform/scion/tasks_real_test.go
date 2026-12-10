//go:build e2e

package scion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform/tool"
)

func TestTaskRealHubPreflight(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_PREFLIGHT") != "1" {
		t.Skip("set TEAMX_SCION_TEST_PREFLIGHT=1: read-only preflight opt-in required")
	}
	h := newTaskHubProbe(t)
	h.command(t, "issue", "ls", "--state", "all", "--limit", "1")
	h.note(t, "read_only_preflight", "passed; no Hub writes or native semantic acceptance")
}

func TestTaskRealHubExpiry(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_LEASE_EXPIRY") != "1" {
		t.Skip("set TEAMX_SCION_TEST_LEASE_EXPIRY=1: five-minute real lease expiry probe required")
	}
	h := newTaskHubProbe(t)
	root := h.create(t, "epic", 0)
	n := h.create(t, "expiry", root)
	first, err := h.client.Acquire(t.Context(), n, "Task probe expiry observer; no worker")
	if err != nil {
		t.Fatal("initial expiry claim failed", err)
	}
	h.retainLease(t, first.Lease())
	wait := time.Until(time.UnixMilli(first.Expires)) + 2*time.Second
	if wait < 0 || wait > 6*time.Minute {
		t.Fatal("unexpected native lease duration; inspect receipt")
	}
	h.note(t, "expiry_wait", map[string]any{"until": time.UnixMilli(first.Expires).UTC(), "workers_started": 0})
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-t.Context().Done():
		t.Fatal("expiry probe cancelled; cleanup must reconcile original claim")
	case <-timer.C:
	}
	h.ready(t, root, []int64{n})
	second, err := h.client.Acquire(t.Context(), n, "Task probe takeover observer; no worker")
	if err != nil {
		t.Fatal("claim after native expiry failed", err)
	}
	h.retainLease(t, second.Lease())
	if second.RunID == first.RunID || second.FencingToken <= first.FencingToken {
		t.Fatal("native takeover did not rotate and fence the former lease")
	}
	if _, err := h.client.Renew(t.Context(), first.Lease(), TaskCheckpoint{}); !errors.Is(err, ErrTaskOwnershipLost) {
		t.Fatal("expired predecessor heartbeat was not explicitly rejected", err)
	}
	old, err := h.client.Inspect(t.Context(), n, ptr(first.Lease()))
	if err != nil || old.Ownership != TaskOwnershipLost {
		t.Fatal("old claim inspection did not lose ownership", err)
	}
	current, err := h.client.Inspect(t.Context(), n, ptr(second.Lease()))
	if err != nil || current.Ownership != TaskOwned {
		t.Fatal("new claim inspection did not retain ownership", err)
	}
	unknown, err := h.client.Inspect(t.Context(), n, nil)
	if err != nil || unknown.Ownership != TaskOwnershipUnknown {
		t.Fatal("an observer without a saved handle stole the new ownership", err)
	}
	h.note(t, "expiry_takeover", "observed native expiry and fencing; no worker settlement or application recovery acceptance")
}

func TestTaskRealHubPermission(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_PERMISSION") != "1" {
		t.Skip("set TEAMX_SCION_TEST_PERMISSION=1: temporary read-scoped token permission probe required")
	}
	h := newTaskHubProbe(t)
	root := h.create(t, "epic", 0)
	n := h.create(t, "permission", root)
	data := h.command(t, "token", "create", "--description", "Task probe "+filepath.Base(h.output), "--scope", h.repo, "--action", "read", "--ttl", "10m")
	var token struct{ Schema, ID, Subject, Token string }
	if json.Unmarshal(data, &token) != nil || token.Schema != "scion.cli.token/v1" || token.ID == "" {
		t.Fatal("temporary token response invalid; reconcile private metadata, do not retry")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), TaskQueryTimeout)
		defer cancel()
		if _, err := h.execute(ctx, QueryScope{}, "--json", "token", "revoke", token.ID); err != nil {
			t.Error("temporary read-scoped token revocation failed; it expires after ten minutes")
		}
	})
	if token.Token == "" || token.Subject != os.Getenv("TEAMX_SCION_SUBJECT") {
		t.Fatal("temporary token identity invalid")
	}
	credential := filepath.Join(h.private, "read-only-credentials.json")
	secret, _ := json.Marshal(map[string]string{h.origin: token.Token})
	if err := os.WriteFile(credential, secret, 0600); err != nil {
		t.Fatal("temporary read credential could not be saved")
	}
	readValues := Values(h.origin, credential)
	run := func(ctx context.Context, _ QueryScope, args ...string) ([]byte, error) {
		return h.invoke(ctx, readValues, args...)
	}
	identity, err := run(t.Context(), QueryScope{}, "--json", "whoami", h.origin)
	var who struct{ Schema, Subject string }
	if err != nil || json.Unmarshal(identity, &who) != nil || who.Schema != "scion.cli.whoami/v1" || who.Subject != token.Subject {
		t.Fatal("read-scoped caller was not authenticated; this is not permission evidence")
	}
	reader, _ := NewTaskClient(run, QueryScope{}, h.repo)
	if _, err := reader.Read(t.Context(), n); err != nil {
		t.Fatal("read-scoped caller cannot read the isolated task", err)
	}
	claim, err := reader.Acquire(t.Context(), n, "Task probe read-only permission probe")
	if err == nil {
		h.retainLease(t, claim.Lease())
		t.Fatal("read-only token unexpectedly acquired a write claim")
	}
	if !errors.Is(err, ErrTaskUnknown) {
		t.Fatal("unstructured permission rejection was promoted to a definite mutation outcome", err)
	}
	i, err := h.client.Read(t.Context(), n)
	if err != nil || i.Claim != nil {
		t.Fatal("permission-denied claim changed task occupancy", err)
	}
	h.note(t, "permission_denial", "authenticated same-subject read-scoped token read succeeded; claim rejected with null reason; adapter retains unknown, no retry; temporary token revoked during cleanup")
}

func TestTaskRealHubReviewHandoff(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_REVIEW_HANDOFF") != "1" {
		t.Skip("set TEAMX_SCION_TEST_REVIEW_HANDOFF=1: isolated draft Review handoff probe required")
	}
	head := os.Getenv("TEAMX_SCION_TEST_REVIEW_HEAD")
	h := newTaskHubProbe(t)
	if head == "" && os.Getenv("TEAMX_SCION_TEST_REVIEW_PREPARE") == "1" {
		head = h.prepareReviewVersion(t)
	}
	if !validObjectID(head) {
		t.Fatal("explicit isolated Review changeset or TEAMX_SCION_TEST_REVIEW_PREPARE opt-in required")
	}
	root := h.create(t, "epic", 0)
	n := h.create(t, "review", root)
	claim, err := h.client.Acquire(t.Context(), n, "Isolated Review handoff probe; no worker")
	if err != nil {
		t.Fatal(err)
	}
	h.retainLease(t, claim.Lease())
	var branches struct {
		Schema, Repo string
		Branches     []struct{ Name, Changeset string }
	}
	if json.Unmarshal(h.command(t, "branch", "ls"), &branches) != nil || branches.Schema != "scion.cli.branches/v1" || branches.Repo != h.repo {
		t.Fatal("branch identity invalid")
	}
	defaultHead := ""
	for _, branch := range branches.Branches {
		if branch.Name == h.defaultBranch && validObjectID(branch.Changeset) {
			defaultHead = branch.Changeset
		}
	}
	if defaultHead == "" || head == defaultHead {
		t.Fatal("default branch has no verified exact head; do not create a Review")
	}
	// Review an explicitly supplied existing isolated head. This probe does
	// not create commits, publish branches or update the target branch.
	data := h.command(t, "review", "create", head, "--target", h.defaultBranch, "--draft", "--title", "Task probe "+filepath.Base(h.output), "--description", "Isolated native handoff probe using the existing head. No code changes, approval or merge.", "--request-id", "teamx-task-probe-"+filepath.Base(h.output), "--issue", decimal(n), "--run-id="+claim.RunID, "--fencing-token="+strconv.FormatUint(claim.FencingToken, 10))
	var review struct {
		Schema, Repo, Head string
		Number             int64
	}
	if json.Unmarshal(data, &review) != nil || review.Schema != "scion.cli.review/v1" || review.Repo != h.repo || review.Number <= 0 {
		t.Fatal("new Review identity invalid; reconcile private receipt")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), TaskQueryTimeout)
		defer cancel()
		if _, err := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "review", "close", decimal(review.Number)); err != nil {
			t.Error("isolated Review cleanup failed")
		}
	})
	if review.Head != head {
		t.Fatal("Review head changed from verified input")
	}
	submitted, err := h.client.Transition(t.Context(), claim.Lease(), TaskSubmit, review.Number, "")
	if err != nil || submitted.Submission == nil {
		t.Fatal("native submission unavailable; do not release review completion strategy", err)
	}
	submission := *submitted.Submission
	h.retainLease(t, submission.Lease())
	if submission.Head != head || submission.Issue.State != "open" || submission.Issue.Claim != nil || submission.Issue.Submission == nil {
		t.Fatal("submission lost exact head or became task completion")
	}
	h.ready(t, root, nil)
	if _, err := h.client.Renew(t.Context(), claim.Lease(), TaskCheckpoint{}); !errors.Is(err, ErrTaskOwnershipLost) {
		t.Fatal("former editing lease survived submission", err)
	}
	resumed, err := h.client.Transition(t.Context(), submission.Lease(), TaskResume, 0, "")
	if err != nil || resumed.Claim == nil {
		t.Fatal("resume did not return a new work lease", err)
	}
	h.retainLease(t, resumed.Claim.Lease())
	if resumed.Claim.FencingToken <= claim.FencingToken || resumed.Claim.Issue.Submission != nil {
		t.Fatal("resume did not fence the prior editing lease or end the handoff")
	}
	again, err := h.client.Transition(t.Context(), resumed.Claim.Lease(), TaskSubmit, review.Number, "")
	if err != nil || again.Submission == nil {
		t.Fatal("second handoff failed", err)
	}
	h.retainLease(t, again.Submission.Lease())
	released, err := h.client.Transition(t.Context(), again.Submission.Lease(), TaskReleaseSubmission, 0, "Task probe finished without approval or merge")
	if err != nil || released.Issue == nil || released.Issue.State != "open" || released.Issue.Submission != nil || released.Issue.Claim != nil {
		t.Fatal("release-submission became completion or retained occupancy", err)
	}
	h.note(t, "review_handoff", map[string]any{"review": review.Number, "head": head, "result": "submit/resume/release-submission observed; draft remains unapproved and unmerged; cleanup closes it"})
}

func TestTaskRealHubRecheckBoundaries(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_RECHECK") != "1" {
		t.Skip("set TEAMX_SCION_TEST_RECHECK=1: isolated mutation/recheck boundary probe required")
	}
	h := newTaskHubProbe(t)
	root := h.create(t, "epic", 0)
	pre := h.create(t, "predecessor", root)
	n := h.create(t, "candidate", root)
	h.command(t, "issue", "dep", "add", decimal(n), "--blocked-by", decimal(pre))
	h.command(t, "issue", "close", decimal(pre))
	h.ready(t, root, []int64{n})
	before, err := h.client.Read(t.Context(), n)
	if err != nil {
		t.Fatal(err)
	}
	h.command(t, "issue", "reopen", decimal(pre))
	claim, err := h.client.Acquire(t.Context(), n, "Task probe recheck observer; no worker")
	if err != nil {
		t.Fatal("explicit claim behavior changed; re-audit stale-ready boundary", err)
	}
	h.retainLease(t, claim.Lease())
	after, err := h.client.Read(t.Context(), n)
	if err != nil || after.Claim == nil || after.Claim.RunID != claim.RunID {
		t.Fatal("post-claim identity recheck failed", err)
	}
	if before.Updated != after.Updated {
		t.Fatal("predecessor reopen now changes dependent version; re-audit observed boundary")
	}
	var oldState, newState string
	for _, r := range *before.Relations {
		if r.Kind == "blocked_by" && r.Number == pre {
			oldState = r.State
		}
	}
	for _, r := range *after.Relations {
		if r.Kind == "blocked_by" && r.Number == pre {
			newState = r.State
		}
	}
	if oldState != "closed" || newState != "open" {
		t.Fatal("fresh relation facts did not reveal reopened predecessor")
	}
	// A stable dependent timestamp alone misses upstream status changes.
	// This is evidence for re-reading relations, not a replacement ready solver.
	h.note(t, "recheck_predecessor", map[string]any{"dependent_timestamp_unchanged": true, "fresh_relation_detected_reopen": true, "worker_started": false})
	if _, err := h.client.Transition(t.Context(), claim.Lease(), TaskRelease, 0, ""); err != nil {
		t.Fatal(err)
	}
	// Test the finalization race without any actual writer: complete releases
	// A; B takes a new lease; an unqualified Issue close can still close it.
	first, err := h.client.Acquire(t.Context(), n, "Task probe finish observer A")
	if err != nil {
		t.Fatal(err)
	}
	h.retainLease(t, first.Lease())
	if _, err := h.client.Transition(t.Context(), first.Lease(), TaskComplete, 0, ""); err != nil {
		t.Fatal(err)
	}
	second, err := h.client.Acquire(t.Context(), n, "Task probe finish observer B")
	if err != nil {
		t.Fatal(err)
	}
	h.retainLease(t, second.Lease())
	closed := h.command(t, "issue", "close", decimal(n))
	var result TaskIssue
	if json.Unmarshal(closed, &result) != nil || !result.valid(h.repo) || result.Number != n || result.State != "closed" {
		t.Fatal("close behavior changed; inspect raw race receipt")
	}
	// A closed issue can still contain the new claim; keep its original handle
	// so cleanup releases it rather than assuming close stopped an executor.
	h.note(t, "recheck_finish", map[string]any{"unfenced_close_succeeded_after_new_claim": true, "closed_issue_retained_claim": result.Claim != nil, "workers_started": 0, "automatic_close_safe": false})
}

// Native Hub REST calls are a feasibility probe only. This does not register
// a production HTTP client or change the pinned CLI/account Call assembly.
func TestTaskRealHubRESTSupplement(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_REST") != "1" {
		t.Skip("set TEAMX_SCION_TEST_REST=1: official REST supplement probe required")
	}
	h := newTaskHubProbe(t)
	root := h.create(t, "epic", 0)
	pre := h.create(t, "predecessor", root)
	n := h.create(t, "candidate", root)
	h.command(t, "issue", "dep", "add", decimal(n), "--blocked-by", decimal(pre))
	status, data := h.rest(t, http.MethodGet, "/issues/"+decimal(n), nil)
	var got struct {
		Issue struct {
			Repo, Number string
			Relations    []struct{ Kind, Repo, Number string }
		}
	}
	if status != 200 || json.Unmarshal(data, &got) != nil || got.Issue.Repo != h.repo || got.Issue.Number != decimal(n) || len(got.Issue.Relations) != 1 || got.Issue.Relations[0].Repo != h.repo || got.Issue.Relations[0].Number != decimal(pre) {
		t.Fatal("official REST did not preserve exact dependency identity")
	}
	seen := map[string]bool{}
	pageToken := ""
	for range 3 {
		q := url.Values{"state": {"all"}, "epicNumber": {decimal(root)}, "pageSize": {"1"}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		code, b := h.rest(t, http.MethodGet, "/issues?"+q.Encode(), nil)
		var page struct {
			Issues []struct{ Repo, Number string }
			Next   string `json:"nextPageToken"`
			Total  string `json:"totalCount"`
		}
		if code != 200 || json.Unmarshal(b, &page) != nil || len(page.Issues) != 1 || page.Total != "2" || page.Issues[0].Repo != h.repo || seen[page.Issues[0].Number] {
			t.Fatal("official REST bounded pagination changed")
		}
		seen[page.Issues[0].Number] = true
		pageToken = page.Next
		if pageToken == "" {
			break
		}
	}
	if pageToken != "" || !seen[decimal(pre)] || !seen[decimal(n)] || len(seen) != 2 {
		t.Fatal("official REST scope was incomplete")
	}
	first, err := h.client.Acquire(t.Context(), n, "Task probe REST fence observer A")
	if err != nil {
		t.Fatal(err)
	}
	h.retainLease(t, first.Lease())
	if _, err := h.client.Transition(t.Context(), first.Lease(), TaskRelease, 0, ""); err != nil {
		t.Fatal(err)
	}
	second, err := h.client.Acquire(t.Context(), n, "Task probe REST fence observer B")
	if err != nil {
		t.Fatal(err)
	}
	h.retainLease(t, second.Lease())
	closeBody := func(c TaskClaim) map[string]any {
		return map[string]any{"state": "ISSUE_STATE_CLOSED", "closeReason": "completed", "runId": c.RunID, "fencingToken": strconv.FormatUint(c.FencingToken, 10)}
	}
	status, data = h.rest(t, http.MethodPatch, "/issues/"+decimal(n), closeBody(first))
	var denied struct{ Error struct{ Code, Reason string } }
	if status != 409 || json.Unmarshal(data, &denied) != nil || denied.Error.Reason != "CLAIM_LOST" {
		t.Fatal("official REST stale close was not structurally fenced")
	}
	i, err := h.client.Inspect(t.Context(), n, ptr(second.Lease()))
	if err != nil || i.Ownership != TaskOwned || i.Issue.State != "open" {
		t.Fatal("stale REST close changed the current claim", err)
	}
	status, data = h.rest(t, http.MethodPatch, "/issues/"+decimal(n), closeBody(second))
	if status != 200 {
		t.Fatal("official REST current-owner close failed")
	}
	final, err := h.client.Read(t.Context(), n)
	if err != nil || final.State != "closed" || final.CloseReason != "completed" || final.Claim != nil {
		t.Fatal("official REST did not close and end the current claim atomically", err)
	}
	h.note(t, "rest_supplement", map[string]any{"exact_dependency_identity": true, "two_page_scope_complete": true, "stale_fenced_close_rejected": true, "current_fenced_close_completed": true, "production_adapter_registered": false})
}

func (h *taskHubProbe) rest(t *testing.T, method, resource string, body any) (int, []byte) {
	t.Helper()
	credential, err := os.ReadFile(h.values["credentials_file"])
	var secrets map[string]string
	if err != nil || json.Unmarshal(credential, &secrets) != nil || secrets[h.hubOrigin()] == "" {
		t.Fatal("frozen REST credential unavailable")
	}
	parts := strings.Split(h.repo, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
		if p == "-" {
			parts[i] = "%2D"
		}
	}
	endpoint := h.hubOrigin() + "/api/v1/repos/" + strings.Join(parts, "/") + "/-" + resource
	var input []byte
	if body != nil {
		input, err = json.Marshal(body)
		if err != nil {
			t.Fatal("REST probe input invalid")
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), TaskQueryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(input))
	if err != nil {
		t.Fatal("REST probe request invalid")
	}
	req.Header.Set("Authorization", "Bearer "+secrets[h.hubOrigin()])
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	started := time.Now().UTC()
	response, err := client.Do(req)
	if err != nil {
		t.Fatal("REST probe transport failed; remote mutation outcome unknown")
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxNotificationOutput+1))
	if err != nil || len(data) > MaxNotificationOutput {
		t.Fatal("REST probe response incomplete; remote mutation outcome unknown")
	}
	receipt, _ := json.MarshalIndent(map[string]any{"method": method, "resource": resource, "started_at": started, "finished_at": time.Now().UTC(), "status": response.StatusCode, "request": string(input), "response": string(data)}, "", "  ")
	if err := os.WriteFile(filepath.Join(h.output, fmt.Sprintf("%04d-rest.json", h.sequence.Add(1))), receipt, 0600); err != nil {
		t.Fatal("REST probe receipt could not be retained")
	}
	return response.StatusCode, data
}

type taskProbeBranch struct {
	Name, Changeset string
	Version         uint64
}

func (h *taskHubProbe) branch(t *testing.T, name string) taskProbeBranch {
	t.Helper()
	var page struct {
		Schema, Repo string
		Branches     []taskProbeBranch
	}
	if json.Unmarshal(h.command(t, "branch", "ls"), &page) != nil || page.Schema != "scion.cli.branches/v1" || page.Repo != h.repo {
		t.Fatal("branch readback invalid")
	}
	for _, b := range page.Branches {
		if b.Name == name && validObjectID(b.Changeset) && b.Version > 0 {
			return b
		}
	}
	t.Fatal("probe branch could not be verified")
	return taskProbeBranch{}
}

// Only the explicit native probe may prepare/publish this synthetic version.
// It never updates the default branch and deletes its branch using a CAS.
func (h *taskHubProbe) prepareReviewVersion(t *testing.T) string {
	t.Helper()
	base := h.branch(t, h.defaultBranch)
	name := "teamx/task-probe/" + filepath.Base(h.output)
	h.command(t, "branch", "create", name, base.Changeset)
	knownHead := base.Changeset
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*TaskQueryTimeout)
		defer cancel()
		data, err := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "branch", "ls")
		var page struct{ Branches []taskProbeBranch }
		if err != nil || json.Unmarshal(data, &page) != nil {
			t.Error("cannot reconcile isolated probe branch")
			return
		}
		for _, branch := range page.Branches {
			if branch.Name != name {
				continue
			}
			if branch.Changeset != knownHead || branch.Version == 0 {
				t.Error("isolated branch moved unexpectedly; preserved for reconciliation")
				return
			}
			if _, err := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "branch", "rm", name, "--expected-version", strconv.FormatUint(branch.Version, 10)); err != nil {
				t.Error("isolated branch CAS cleanup failed")
			}
			return
		}
	})
	initial := h.branch(t, name)
	if initial.Changeset != base.Changeset {
		t.Fatal("new probe branch has an unexpected base")
	}
	work := filepath.Join(h.private, "review-workcopy")
	h.command(t, "clone", h.origin+"/"+h.repo, work, "--ref", name)
	marker := "teamx-task-probe-" + filepath.Base(h.output) + ".txt"
	f, err := os.OpenFile(filepath.Join(work, marker), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal("cannot create unique synthetic Review fixture")
	}
	_, writeErr := f.WriteString("Synthetic TeamX Review lifecycle fixture. No product code.\n")
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal("cannot save synthetic Review fixture")
	}
	h.command(t, "-C", work, "commit", "--author", "TeamX Task Probe <task-probe@teamx.local>", "-m", "Isolated Review lifecycle fixture", "--", marker)
	h.command(t, "-C", work, "land", "--fast-forward-only", "--request-id", "teamx-task-probe-"+filepath.Base(h.output))
	published := h.branch(t, name)
	if published.Changeset == base.Changeset || published.Version != initial.Version+1 {
		t.Fatal("probe publication did not produce exactly one isolated branch update")
	}
	knownHead = published.Changeset
	if after := h.branch(t, h.defaultBranch); after.Changeset != base.Changeset || after.Version != base.Version {
		t.Fatal("default branch changed during isolated preparation")
	}
	h.note(t, "review_version", map[string]any{"branch": name, "head": published.Changeset, "base": base.Changeset, "marker": marker, "default_branch_changed": false})
	return published.Changeset
}

// Explicit native-only probe. It creates a NEW Epic, never starts a worker,
// never changes repository policy, and never touches pre-existing issues.
// This cycle alone does not establish native task lifecycle acceptance: review,
// permission, expiry and exact dependency identity need separate real evidence.
func TestTaskRealHubCycle(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_HUB_CYCLE") != "1" {
		t.Skip("set TEAMX_SCION_TEST_HUB_CYCLE=1: isolated Hub write opt-in required")
	}
	h := newTaskHubProbe(t)
	ctx := t.Context()
	root := h.create(t, "epic", 0)
	b := h.create(t, "B", root)
	c := h.create(t, "C", root)
	d := h.create(t, "D", root)
	h.command(t, "issue", "dep", "add", decimal(d), "--blocked-by", decimal(b))
	h.command(t, "issue", "graph", "--epic", decimal(root)) // Retain alternate native identity evidence.
	h.ready(t, root, []int64{b, c})
	for _, limit := range []int{1, 2, 3, 4, MaxTaskLimit} {
		p, err := h.client.Descendants(ctx, root, limit)
		if err != nil || len(p.Issues) != min(limit, 3) || p.Truncated != (limit < 3) {
			t.Fatalf("native descendant boundary %d failed: %v", limit, err)
		}
	}

	// Two clients, one authenticated subject. Neither display labels nor the
	// fact that a candidate disappeared from ready can establish ownership.
	type acquired struct {
		claim TaskClaim
		err   error
	}
	start, results := make(chan struct{}), make(chan acquired, 2)
	for range 2 {
		go func() {
			<-start
			claim, err := h.client.Acquire(ctx, b, "Task probe shared display label")
			results <- acquired{claim, err}
		}()
	}
	close(start)
	var winners []TaskClaim
	var rejections []error
	for range 2 {
		r := <-results
		if r.err == nil {
			winners = append(winners, r.claim)
			h.retainLease(t, r.claim.Lease())
		} else {
			rejections = append(rejections, r.err)
		}
	}
	// Join both physical calls before any failing assertion can start cleanup.
	for _, err := range rejections {
		if !errors.Is(err, ErrTaskConflict) {
			t.Fatal("claim competitor lacked verified conflict classification", err)
		}
	}
	if len(winners) != 1 {
		t.Fatalf("expected one atomic claim winner, observed %d; inspect private receipts", len(winners))
	}
	bc := winners[0]
	if duplicate, err := h.client.Acquire(ctx, b, "Task probe shared display label"); err == nil {
		h.retainLease(t, duplicate.Lease())
		t.Fatal("duplicate acquisition succeeded; inspect native receipts before permitting automation")
	} else if !errors.Is(err, ErrTaskConflict) {
		t.Fatal("duplicate claim lacked verified conflict classification", err)
	}
	cc, err := h.client.Acquire(ctx, c, "Task probe shared display label")
	if err != nil {
		t.Fatal("same-subject independent claim failed", err)
	}
	h.retainLease(t, cc.Lease())
	h.ready(t, root, nil)
	beat, err := h.client.Renew(ctx, bc.Lease(), TaskCheckpoint{Stage: "test", Progress: "Native task semantic probe; no worker"})
	if err != nil || beat.Expires < bc.Expires || beat.Progress == "" {
		t.Fatal("heartbeat did not preserve lease/checkpoint", err)
	}
	stale := bc.Lease()
	stale.RunID = "task-probe-deliberately-invalid-handle"
	if _, err := h.client.Renew(ctx, stale, TaskCheckpoint{}); !errors.Is(err, ErrTaskOwnershipLost) {
		t.Fatal("invalid native handle did not return verified ownership loss", err)
	}
	owned, err := h.client.Inspect(ctx, b, ptr(bc.Lease()))
	if err != nil || owned.Ownership != TaskOwned {
		t.Fatal("failed heartbeat changed valid owner", err)
	}
	completed, err := h.client.Transition(ctx, bc.Lease(), TaskComplete, 0, "")
	if err != nil || completed.Issue == nil || completed.Issue.State != "open" || completed.Issue.Claim != nil {
		t.Fatal("native complete did not end only the editing claim", err)
	}
	h.ready(t, root, []int64{b})               // Complete ends the run; it does not close B or unlock D.
	h.command(t, "issue", "close", decimal(b)) // Separate, explicitly authorized human-level operation.
	h.ready(t, root, []int64{d})               // D waits for B alone, not the still-claimed C.
	h.command(t, "issue", "reopen", decimal(b))
	h.ready(t, root, []int64{b})
	h.command(t, "issue", "close", decimal(b), "--not-planned")
	h.ready(t, root, nil) // not_planned must not satisfy D's dependency.
	h.command(t, "issue", "dep", "rm", decimal(d), "--blocked-by", decimal(b))
	h.ready(t, root, []int64{d})
	h.command(t, "issue", "dep", "add", decimal(d), "--blocked-by", decimal(c))
	h.ready(t, root, nil)
	if _, err := h.client.Transition(ctx, cc.Lease(), TaskRelease, 0, ""); err != nil {
		t.Fatal("release independent claim", err)
	}
	h.ready(t, root, []int64{c}) // release did not complete C or unlock D.

	// Inject an edit BETWEEN ready discovery and explicit claim. Record both
	// outcomes: a Hub may allow explicit claim without rechecking readiness.
	h.command(t, "issue", "dep", "rm", decimal(d), "--blocked-by", decimal(c))
	before, err := h.client.Ready(ctx, root, 10)
	if err != nil {
		t.Fatal(err)
	}
	h.command(t, "issue", "dep", "add", decimal(d), "--blocked-by", decimal(c))
	if claim, err := h.client.Acquire(ctx, d, "Task probe stale candidate probe"); err == nil {
		h.retainLease(t, claim.Lease())
		if _, err := h.client.Transition(ctx, claim.Lease(), TaskRelease, 0, ""); err != nil {
			t.Fatal("release stale-candidate probe", err)
		}
		h.note(t, "explicit_claim_rechecks_ready", false)
	} else {
		h.note(t, "explicit_claim_rechecks_ready", "rejected; inspect structured error, no inferred classification")
	}
	after, err := h.client.Ready(ctx, root, 10)
	if err != nil || len(before.Issues) != 2 || len(after.Issues) != 1 {
		t.Fatal("dependency edit was not visible to native requery", err)
	}

	// A query is an observation. Change the tree between two bounded reads,
	// including a nested descendant, and retain the before/after receipts.
	old, err := h.client.Descendants(ctx, root, 10)
	if err != nil {
		t.Fatal(err)
	}
	nested := h.create(t, "nested", c)
	newer, err := h.client.Descendants(ctx, root, 10)
	if err != nil || len(newer.Issues) != len(old.Issues)+1 || !slices.ContainsFunc(newer.Issues, func(i TaskIssue) bool { return i.Number == nested }) {
		t.Fatal("non-atomic tree requery did not observe nested task", err)
	}
	rootBefore, err := h.client.Read(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	// This is the exact two-query seam used by the application ReadScope.
	// An outside client can change state while that observation is in flight.
	h.command(t, "issue", "close", decimal(root), "--not-planned")
	if _, err := h.client.Descendants(ctx, root, 10); err != nil {
		t.Fatal(err)
	}
	rootAfter, err := h.client.Read(ctx, root)
	if err != nil || rootBefore.State != "open" || rootAfter.State != "closed" {
		t.Fatal("root change across the two-query observation was not visible", err)
	}
	h.command(t, "issue", "reopen", decimal(root))

	// Server succeeds, but the adapter receives no bytes and no usable lease.
	// The observer retains the actual receipt ONLY for diagnosis and cleanup;
	// it is deliberately unavailable to the tested recovery caller.
	lostTask := h.create(t, "lost-response", root)
	var diagnosticLease *TaskLease
	lostClient, _ := NewTaskClient(func(ctx context.Context, q QueryScope, args ...string) ([]byte, error) {
		b, err := h.execute(ctx, q, args...)
		if err == nil {
			var claim TaskClaim
			if json.Unmarshal(b, &claim) == nil && claim.valid(h.repo, lostTask) {
				diagnosticLease = ptr(claim.Lease())
				return nil, errors.New("injected response loss after native success")
			}
		}
		return b, err
	}, QueryScope{}, h.repo)
	_, acquireErr := lostClient.Acquire(ctx, lostTask, "Task probe shared display label")
	if diagnosticLease != nil {
		h.retainLease(t, *diagnosticLease)
	}
	if !errors.Is(acquireErr, ErrTaskUnknown) || diagnosticLease == nil {
		t.Fatal("response-loss injection failed; do not retry acquisition", acquireErr)
	}
	unknown, err := h.client.Inspect(ctx, lostTask, nil)
	if err != nil || unknown.Ownership != TaskOwnershipUnknown || unknown.Issue.Claim == nil {
		t.Fatal("unknown acquisition was incorrectly recovered from shared account/label", err)
	}
	h.note(t, "native_cycle", "observed; this does not establish worker execution or recovery acceptance")
}

func decimal(n int64) string { return strconv.FormatInt(n, 10) }
func ptr[T any](v T) *T      { return &v }

type taskHubProbe struct {
	client                *TaskClient
	program, origin, repo string
	hub                   string // Optional separate loopback Hub in isolated native tests.
	private, output       string
	sequence              atomic.Uint64
	values                map[string]string
	defaultBranch         string
}

func newTaskHubProbe(t *testing.T) *taskHubProbe {
	t.Helper()
	h := &taskHubProbe{program: os.Getenv("TEAMX_SCN_BIN"), origin: os.Getenv("TEAMX_SCION_INSTANCE"), repo: os.Getenv("TEAMX_SCION_REPO"), output: os.Getenv("TEAMX_SCION_TEST_OUTPUT_DIR")}
	subject, source := os.Getenv("TEAMX_SCION_SUBJECT"), os.Getenv("TEAMX_SCION_TEST_CREDENTIALS")
	if !filepath.IsAbs(h.program) || !filepath.IsAbs(source) || !filepath.IsAbs(h.output) || !validInstance(h.origin) || !validRepository(h.repo) || subject == "" {
		t.Fatal("explicit absolute CLI/credential/new output paths, HTTPS instance, repository and expected subject required")
	}
	name := filepath.Base(h.output)
	if len(name) > 64 || strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
		t.Fatal("output basename must contain 1-64 ASCII letters, digits, hyphens or underscores (also used for native create idempotency keys)")
	}
	verifyTaskCLI(t, h.program)
	if err := os.Mkdir(h.output, 0700); err != nil {
		t.Fatal("new private evidence directory required; never replay a failed run", err)
	}
	h.private = t.TempDir()
	// Snapshot the selected origin only; native refreshes cannot modify the
	// supplied profile or change identities partway through this test.
	f, err := os.Open(source)
	if err != nil {
		t.Fatal("selected-origin credential unavailable")
	}
	b, readErr := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	closeErr := f.Close()
	var credentials map[string]string
	if readErr != nil || closeErr != nil || len(b) > 1<<20 || json.Unmarshal(b, &credentials) != nil || credentials[h.origin] == "" {
		t.Fatal("selected-origin credential unavailable")
	}
	b, _ = json.Marshal(map[string]string{h.origin: credentials[h.origin]})
	credential := filepath.Join(h.private, "credentials.json")
	if err := os.WriteFile(credential, b, 0600); err != nil {
		t.Fatal(err)
	}
	h.values = Values(h.origin, credential)
	h.client, _ = NewTaskClient(h.execute, QueryScope{}, h.repo)
	h.note(t, "probe", map[string]any{"cli_version": CLIVersion, "instance": h.origin, "repository": h.repo, "subject": subject, "started_at": time.Now().UTC(), "workers_started": 0})
	h.note(t, "release_gate", "blocked: exact dependency identity, permission, expiry/takeover and Review transitions require real evidence")
	identity := h.command(t, "whoami", h.origin)
	var who struct{ Schema, Endpoint, Subject string }
	if json.Unmarshal(identity, &who) != nil || who.Schema != "scion.cli.whoami/v1" || who.Endpoint != h.origin || who.Subject != subject {
		t.Fatal("authenticated identity differs from the explicitly selected subject; no writes allowed")
	}
	repo := h.command(t, "repo", "info", h.repo)
	var repository struct {
		Schema, Name  string
		DefaultBranch string `json:"default_branch"`
		Archived      bool
		Deleted       *int64 `json:"deleted_at_ms"`
	}
	if json.Unmarshal(repo, &repository) != nil || repository.Schema != "scion.cli.repo/v1" || repository.Name != h.repo || repository.Archived || repository.Deleted != nil {
		t.Fatal("canonical repository differs; no writes allowed")
	}
	h.defaultBranch = repository.DefaultBranch
	return h
}

type taskProbeBuffer struct {
	data   []byte
	limit  int
	cancel context.CancelFunc
}

func (b *taskProbeBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-len(b.data) {
		b.cancel()
		return 0, errors.New("probe output limit")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

func (h *taskHubProbe) execute(ctx context.Context, _ QueryScope, args ...string) ([]byte, error) {
	return h.invoke(ctx, h.values, args...)
}

func (h *taskHubProbe) invoke(ctx context.Context, values map[string]string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, TaskQueryTimeout)
	defer cancel()
	out, diagnostic := &taskProbeBuffer{limit: MaxNotificationOutput, cancel: cancel}, &taskProbeBuffer{limit: 64 << 10, cancel: cancel}
	started := time.Now().UTC()
	code := (tool.Process{Definition: Definition(h.program), Directory: h.private, Values: values, Output: out, Error: diagnostic}).Run(ctx, append([]string{"--endpoint", h.origin, "--hub", h.hubOrigin()}, args...))
	// Contains private native handles. No receipt or argv is printed to test
	// logs or committed as a fixture without a separate redaction step.
	recordedOut, recordedErr := string(out.data), string(diagnostic.data)
	if at := slices.Index(args, "token"); at >= 0 && at+1 < len(args) && args[at+1] == "create" {
		// A token is never retained in evidence, including malformed output.
		recordedOut, recordedErr = "[token creation output withheld]", "[withheld]"
		var public map[string]any
		if json.Unmarshal(out.data, &public) == nil {
			delete(public, "token")
			redacted, _ := json.Marshal(public)
			recordedOut = string(redacted)
		}
	}
	receipt, _ := json.MarshalIndent(map[string]any{"started_at": started, "finished_at": time.Now().UTC(), "args": args, "exit_code": code, "stdout": recordedOut, "stderr": recordedErr}, "", "  ")
	path := filepath.Join(h.output, fmt.Sprintf("%04d-native.json", h.sequence.Add(1)))
	if err := os.WriteFile(path, receipt, 0600); err != nil {
		return nil, errors.New("private receipt could not be retained; reconcile remote state")
	}
	if code != 0 {
		return out.data, errors.New("native probe failed; inspect private receipt")
	}
	return out.data, nil
}

func (h *taskHubProbe) hubOrigin() string {
	if h.hub != "" {
		return h.hub
	}
	return h.origin
}

func (h *taskHubProbe) command(t *testing.T, args ...string) []byte {
	t.Helper()
	b, err := h.execute(t.Context(), QueryScope{}, append([]string{"--json", "--repo", h.repo}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (h *taskHubProbe) note(t *testing.T, key string, value any) {
	t.Helper()
	b, _ := json.MarshalIndent(map[string]any{key: value}, "", "  ")
	if err := os.WriteFile(filepath.Join(h.output, key+".json"), b, 0600); err != nil {
		t.Fatal(err)
	}
}

func (h *taskHubProbe) create(t *testing.T, name string, parent int64) int64 {
	t.Helper()
	kind := "task"
	if name == "epic" {
		kind = "epic"
	}
	args := []string{"issue", "create", "Task probe " + filepath.Base(h.output) + " " + name, "--kind", kind, "--body", "Isolated TeamX native task probe. No model or worker. No repository code writes.", "--idempotency-key", "teamx-task-probe-" + filepath.Base(h.output) + "-" + name}
	if parent != 0 {
		args = append(args, "--parent", decimal(parent))
	}
	b := h.command(t, args...)
	var i TaskIssue
	if json.Unmarshal(b, &i) != nil || !i.valid(h.repo) || i.ParentNumber != parent {
		t.Fatal("created task identity/schema invalid; inspect receipt before any retry")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*TaskQueryTimeout)
		defer cancel()
		current, err := h.client.Read(ctx, i.Number)
		if err != nil || current.Claim != nil || current.Submission != nil {
			t.Error("cleanup left an unverified/occupied probe issue; inspect private receipts")
			return
		}
		if current.State == "open" {
			if _, err := h.execute(ctx, QueryScope{}, "--json", "--repo", h.repo, "issue", "close", decimal(i.Number), "--not-planned"); err != nil {
				t.Error("probe issue cleanup failed; inspect private receipt")
			}
		}
	})
	return i.Number
}

func (h *taskHubProbe) retainLease(t *testing.T, lease TaskLease) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*TaskQueryTimeout)
		defer cancel()
		i, err := h.client.Inspect(ctx, lease.Number, &lease)
		if err != nil {
			t.Error("lease cleanup could not inspect original owner")
			return
		}
		if i.Ownership == TaskOwned && i.Issue.Claim != nil {
			if _, err := h.client.Transition(ctx, lease, TaskRelease, 0, ""); err != nil {
				t.Error("original lease cleanup failed; inspect private receipts")
			}
		}
		if i.Ownership == TaskOwned && i.Issue.Submission != nil {
			if _, err := h.client.Transition(ctx, lease, TaskReleaseSubmission, 0, "Task probe cleanup"); err != nil {
				t.Error("original submission cleanup failed; inspect private receipts")
			}
		}
	})
}

func (h *taskHubProbe) ready(t *testing.T, root int64, want []int64) {
	t.Helper()
	p, err := h.client.Ready(t.Context(), root, 20)
	if err != nil || p.Truncated {
		t.Fatal("ready observation incomplete", err)
	}
	var got []int64
	for _, i := range p.Issues {
		got = append(got, i.Number)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatal("unexpected native ready transition; inspect private receipts")
	}
}
