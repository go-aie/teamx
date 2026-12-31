package room

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationSubmissionAuthenticatedCLIAndBackground(t *testing.T) {
	parallelFixtureTest(t)
	t.Run("lead-finish", func(t *testing.T) { testSubmissionBackground(t, 4) })
	t.Run("service-finish", func(t *testing.T) { testSubmissionBackground(t, 5) })
}
func testSubmissionBackground(t *testing.T, version int) {
	t.Helper()
	m, svc, req, backend := collaborationCodeInputFixtureVersion(t, version)
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	r := svc.collaborationExecution(req.AssignmentID)
	input := collaboration.DeliverySubmissionInput{Commit: backend.commit, Changes: []string{"one.txt"}, VerificationRefs: []string{"actual fixture author report"}, Unverified: []string{"actual unresolved item"}}
	input.Review.Title, input.Review.Body = "Actual change", "Actual evidence"
	body, _ := json.Marshal(input)
	priorBody := body
	body = bytes.Replace(body, []byte(`"review":`), []byte(`"pr":`), 1)
	revision := r.Snapshot().Revision
	args := []string{"submit_delivery", "--assignment", req.AssignmentID, "--id", "submission", "--revision", strconv.FormatUint(revision, 10), "--input", "-"}
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, func(k string) string { return env[k] }); err != nil {
		t.Fatal("submit initial delivery", err, out.String())
	}
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result["state"] != "processing" || result["submission_id"] != "submission" || result["assignment"] != req.AssignmentID || result["owner"] != "service" {
		t.Fatal(err, out.String())
	}
	for _, key := range []string{"publications", "code_reviews", "input", "delivery"} {
		if _, present := result[key]; present {
			t.Fatal("copied intermediate records", out.String())
		}
	}
	backend.mu.Lock()
	writes := backend.published
	backend.mu.Unlock()
	if writes != 0 || r.Admitted() || r.CodeStepBudget(r.Snapshot()).Limit != 20*time.Second {
		t.Fatal("expected a queued submission with its full platform I/O budget")
	}
	// An old command cannot bypass the accepted business intent, even with the
	// exact reserved child ID. Status itself never advances it.
	q := req
	q.OperationID = "legacy"
	q.ExpectedRevision = r.Snapshot().Revision
	q.PublishCommit = &backend.commit
	w := managerHTTP(m, "/v1/collaboration/publish", q)
	if w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	for range 2 {
		q := req
		w = managerHTTP(m, "/v1/collaboration/status", q)
		if w.Code != http.StatusOK {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if len(r.Snapshot().CodePublications) != 0 {
		t.Fatal("read advanced submission")
	}
	short, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// Start at the candidate explicitly; a short turn must retain its cursor
	// without starting publication. No discarded fixture Runner participates.
	previous := r.AssignmentID()
	loop := &collaborationDispatcher{codeAfter: previous}
	if err := m.advanceCollaborationCode(short, req.RoomIdentity, loop); err != nil || loop.codeAfter != previous || len(r.Snapshot().CodePublications) != 0 {
		t.Fatal("short iteration attempted submission or skipped its turn", err)
	}
	before := r.Snapshot()
	for range 8 {
		if err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, loop); err != nil || r.Snapshot().Revision != before.Revision {
			t.Fatal("waiting for original worker failed or changed the submission", err)
		}
	}
	backend.mu.Lock()
	backend.submissionReady = true
	backend.mu.Unlock()
	for i := 0; i < 100 && r.Snapshot().DeliveryID == ""; i++ {
		if err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, &collaborationDispatcher{}); err != nil {
			t.Fatal("advance delivery", err, r.Snapshot().View())
		}
		time.Sleep(10 * time.Millisecond)
	}
	e := r.Snapshot()
	if r.CodeStepBudget(e).Limit != 5*time.Second || e.DeliveryID != "submission" || e.Delivery.Commit != backend.commit || e.Delivery.Base != backend.base || len(e.Delivery.Unverified) != 1 {
		t.Fatal(e.View())
	}
	out.Reset()
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(priorBody), &out, io.Discard, func(k string) string { return env[k] }); err != nil {
		t.Fatal("retry original delivery", err, r.Snapshot().View())
	}
	if json.Unmarshal(out.Bytes(), &result) != nil || result["state"] != "delivered" || result["delivery_id"] != "submission" {
		t.Fatal(out.String())
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if backend.published != 1 || backend.created != 1 {
		t.Fatal("retry wrote", backend.published, backend.created)
	}
}
func TestCollaborationSubmissionWireAndOfflineHelp(t *testing.T) {
	raw := `{"submission":{"commit":"exact","changes":["one"],"verification_refs":["actual"],"review":{"title":"One","body":"Actual"}}}`
	var req, back collaborationExecutionRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(req)
	if err != nil || json.Unmarshal(wire, &back) != nil || back.Submission == nil || back.Submission.Commit != "exact" {
		t.Fatal(err, string(wire))
	}
	help, ok := collaborationHelpText("submit_delivery")
	_, example, _ := strings.Cut(help, "--input - <<'JSON'\n")
	body, _, closed := strings.Cut(example, "\nJSON\n")
	managed, err := normalizePRField([]byte(body), "pr", "review")
	if !closed || err != nil {
		t.Fatal("missing executable stdin example", err)
	}
	var report collaboration.DeliverySubmissionInput
	if err := decodeCodeInput(managed, &report); err != nil || report.Unverified == nil || report.Notes == nil {
		t.Fatal("managed example must distinguish unresolved requirements from out-of-scope notes", err)
	}
	for _, text := range []string{"outside the working copy", "--revision", "End the worker turn", "supersedes_delivery_id", "unknown", `"pr":{"title"`, "state=processing"} {
		if !ok || !strings.Contains(strings.ToLower(help), strings.ToLower(text)) {
			t.Fatal("missing guidance", text)
		}
	}
	if !strings.Contains(collaborationWorkerInstructions, "submit_delivery --help") || !strings.Contains(withStreamInput(collaborationAgentGuide), "submit_delivery --help") {
		t.Fatal("new normal entry missing")
	}
	for _, bad := range []string{
		`{"commit":"exact","publication_id":"forbidden","review":{"title":"One","body":"Actual"}}`,
		`{"commit":"exact","review":{"title":"One","body":"Actual","publication_id":"forbidden"}}`,
	} {
		// Invalid CLI shape is rejected before identity/network discovery.
		err := runCollaborationCLI(t.Context(), []string{"submit_delivery", "--assignment", "assignment", "--id", "submission", "--revision", "1", "--input", "-"}, strings.NewReader(bad), io.Discard, io.Discard, func(string) string { return "" })
		if err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatal("accepted mechanical refs", err)
		}
	}
}

func TestManagedPRPresentation(t *testing.T) {
	var out bytes.Buffer
	raw := json.RawMessage(`{"guidance":{"pr_text":"review","review_request_id":"review"},"revision":9007199254740993,"phase":"awaiting_review","code_reviews":[{"snapshot":{"review":{"native_id":"13"}}}],"finish_receipts":{"review":{"done":true}},"code_transitions":[{"action":"enter_review"}]}`)
	if err := writeManagedCodeJSON(&out, raw); err != nil {
		t.Fatal(err)
	}
	want := `{"guidance":{"pr_text":"review","pr_request_id":"review"},"revision":9007199254740993,"phase":"pr_handed_off","code_prs":[{"snapshot":{"pr":{"native_id":"13"}}}],"finish_receipts":{"review":{"done":true}},"code_transitions":[{"action":"handoff"}]}`
	if strings.TrimSpace(out.String()) != want {
		t.Fatal(out.String())
	}
}

// Single-file working copy for the authenticated CLI and opt-in DSH journey.
// Native parent, mode and operation recovery are covered by the adapter tests.
type submissionRepository struct {
	*codeInputBackend
	last string
}

func (b *submissionRepository) Changes(_ context.Context, q codeapi.PrepareRequest) (codeapi.Changes, error) {
	data, err := os.ReadFile(filepath.Join(q.Directory, "one.txt"))
	// The clean initial fixture predates the first added file.
	if os.IsNotExist(err) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.last == "" {
			return codeapi.Changes{Parent: b.base, Digest: fmt.Sprintf("%x", sha256.Sum256(nil))}, nil
		}
	}
	if err != nil {
		return codeapi.Changes{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	d := codeapi.Changes{Parent: b.base, Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	if b.last != "" {
		d.Parent = b.commit
	}
	if b.last != d.Digest {
		d.Files = []codeapi.FileChange{{Path: "one.txt", Kind: "M"}}
	}
	return d, nil
}
func (b *submissionRepository) Commit(ctx context.Context, q codeapi.CommitRequest) (string, error) {
	actual, err := b.Changes(ctx, q.Preparation)
	if err != nil || actual.Digest != q.Changes.Digest {
		return "", codeapi.ErrNotApplied
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.last != "" {
		b.commit = "c1" + strings.Repeat("c", 64)
	}
	b.last = actual.Digest
	return b.commit, nil
}
func (b *submissionRepository) InspectCommit(context.Context, codeapi.CommitRequest) (string, error) {
	return "", codeapi.ErrOutcomeUnknown
}

func (b *submissionRepository) Update(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	if q.Existing == nil {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	return b.Create(ctx, q)
}

func TestCollaborationSubmissionManagedWorker(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "one.txt"), []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	m, svc, req, _ := submissionRoomFixture(t, 5, dir)
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	env["TEAMX_ASSIGNMENT_ID"] = req.AssignmentID
	worker := toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Tool: "workspace-git"}
	if _, err := m.withToolEntry(t.Context(), worker); !errors.Is(err, ErrIdentity) {
		t.Fatal("platform execution admitted", err)
	}
	for _, args := range [][]string{{"list"}, {"skill", "scion"}, {"run", "scion", "status"}} {
		var output bytes.Buffer
		err := runToolsCLI(t.Context(), args, strings.NewReader(""), &output, io.Discard, func(k string) string { return env[k] })
		if err == nil || !strings.Contains(err.Error(), "managed_worker") || !strings.Contains(err.Error(), "collaboration status") || strings.Contains(err.Error(), "snapshot identity mismatch") || output.Len() != 0 {
			t.Fatalf("managed worker %v: %v", args, err)
		}
	}
	lead := worker
	lead.Caller = agentCallerIdentity(svc.collaborationRun.Lead())
	m.mu.Lock()
	blocked := m.managedWorkerLocked(lead)
	m.mu.Unlock()
	if blocked {
		t.Fatal("lead lost platform access")
	}
	var out bytes.Buffer
	run := func(command string) error {
		out.Reset()
		return runCollaborationCLI(t.Context(), []string{"status", "--check", "--", "sh", "-c", command}, nil, &out, io.Discard, func(k string) string { return env[k] })
	}
	if err := run("echo outside"); err == nil || out.Len() != 0 {
		t.Fatal("check ran outside workspace", err)
	}
	t.Chdir(dir)
	if err := run("echo changed > one.txt"); err == nil || strings.Contains(out.String(), "checked_digest=") {
		t.Fatal("test changed its own content", out.String())
	}
	if err := run("cat one.txt"); err != nil || !strings.Contains(out.String(), "changed") || !strings.Contains(out.String(), "checked_digest=") {
		t.Fatal(err, out.String())
	}
	if svc.collaborationRun.Snapshot().HasActiveDeliverySubmission() {
		t.Fatal("check submitted work")
	}
}

func TestCollaborationSubmissionConfirmedNotice(t *testing.T) {
	parallelFixtureTest(t)
	for _, scenario := range []string{"publication", "review", "delivery", "scope-denied"} {
		t.Run(scenario, func(t *testing.T) {
			step := scenario
			denied := scenario == "scope-denied"
			if denied {
				step = "review"
			}
			m, svc, q, b := collaborationCodeInputFixtureVersion(t, 5)
			r := svc.collaborationExecution(q.AssignmentID)
			m.mu.Lock()
			base, err := m.readCollaborationLocked(q.RoomIdentity)
			if err == nil {
				seedOperationScope(m, q.RoomIdentity, *base.Scope)
			}
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			b.mu.Lock()
			b.submissionReady, b.failAfter = true, step
			b.mu.Unlock()
			defer func() { b.mu.Lock(); b.failAfter = ""; b.mu.Unlock() }()
			in := collaboration.DeliverySubmissionInput{Commit: b.commit, Changes: []string{"one.txt"}, VerificationRefs: []string{"original evidence"}}
			in.Review.Title, in.Review.Body = "Review", "Evidence"
			if err := r.SubmitDelivery(t.Context(), "original", r.Worker(), r.Snapshot().Revision, in); err != nil {
				t.Fatal(err)
			}
			s := r.Snapshot().DeliverySubmissions[0]
			id, action := s.PublicationID, "inspect_publication"
			if step != "publication" {
				if err := r.AdvanceCode(t.Context()); err != nil {
					t.Fatal(err)
				}
				id, action = s.ReviewRequestID, "inspect_authority"
			}
			if step == "delivery" {
				if err := r.AdvanceCode(t.Context()); err != nil {
					t.Fatal(err)
				}
				id = s.ID
			}
			var denialAt time.Time
			for i := range 4 {
				if denied && i == 1 {
					denialAt = time.Now()
					m.mu.Lock()
					m.collaborationDispatchers[q.RoomIdentity].scopeError = "scope_observation_failed"
					m.mu.Unlock()
					r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrPermissionDenied)
				}
				if err := m.advanceCollaborationCode(t.Context(), q.RoomIdentity, nil); (err == nil) != ((step == "delivery" || denied) && i > 0) {
					t.Fatal("unexpected dispatch result", i, err)
				}
				if err := m.syncCollaborationOperations(t.Context(), q.RoomIdentity); err != nil {
					t.Fatal(err)
				}
				e := r.Snapshot()
				g := m.collaborationExecutionView(e).Guidance
				if g == nil || g.OperationID != id {
					t.Fatal(i, g, id)
				}
				if step == "delivery" && (g.Action != "reconcile" || !strings.Contains(g.Hint, "delivery_workspace") || len(e.OperationNotices) != 1 || !strings.Contains(e.OperationNotices[0].Text, "工作区")) {
					t.Fatal(g, e.OperationNotices)
				}
				if denied && i > 0 {
					if g.Owner != "operator" || g.Action != "reconcile" || !strings.Contains(g.Hint, "original account") || len(e.OperationNotices) != 1 {
						t.Fatal("missing access denial notice", g, len(e.OperationNotices))
					}
					if i == 1 {
						if e.OperationNotices[0].Seq == 0 {
							t.Fatal("notice not published")
						}
						t.Logf("scope denial to published notice=%s", time.Since(denialAt))
					}
					continue
				}
				if step != "delivery" && i < 3 && (len(e.OperationNotices) != 0 || g.Owner != "service" || g.Action != action) {
					t.Fatal("premature escalation", i, g, e.OperationNotices)
				}
			}
			if err := m.syncCollaborationOperations(t.Context(), q.RoomIdentity); err != nil {
				t.Fatal(err)
			}
			e := r.Snapshot()
			g := m.collaborationExecutionView(e).Guidance
			if len(e.OperationNotices) != 1 || e.OperationNotices[0].Seq == 0 || g.Owner != "operator" || g.Action != "reconcile" {
				t.Fatal(g, e.OperationNotices)
			}
			var basis collaborationOperationBasis
			n := e.OperationNotices[0]
			want := "回执已保存"
			if denied {
				want = "恢复原账号"
				ui := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: q.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller}}
				view, err := m.collaborationProjection(ui)
				if err != nil || len(view.Operations) != 1 || view.Operations[0].WriteAvailable || !view.Operations[0].NeedsHuman {
					t.Fatal("stale account evidence must only allow a reminder", err, view.Operations)
				}
				m.mu.Lock()
				m.collaborationDispatchers[q.RoomIdentity].scopeError = ""
				m.mu.Unlock()
				view, err = m.collaborationProjection(ui)
				if err != nil || len(view.Operations) != 1 || !view.Operations[0].WriteAvailable || view.Operations[0].Basis.OriginalOperationID != id || view.Operations[0].NoticeSeq != n.Seq {
					t.Fatal("lost original reconciliation after refresh", err, view.Operations)
				}
			}
			if json.Unmarshal([]byte(n.Basis), &basis) != nil || basis.OriginalOperationID != id || !strings.Contains(n.Text, want) {
				t.Fatal(n)
			}
			state, err := svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, msg := range state.Messages {
				if msg.Event != nil && msg.Event.ID == n.Key {
					count++
				}
			}
			if count != 1 {
				t.Fatal("published reminders", count)
			}
			if step == "delivery" || denied {
				ui := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: q.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller}}
				req := operationRequest(t, m, ui, "reconcile")
				b.mu.Lock()
				b.failAfter = ""
				b.mu.Unlock()
				if w := managerHTTP(m, "/v1/collaboration/operation", req); w.Code != 200 {
					t.Fatal(w.Code, w.Body.String())
				}
				view, err := m.collaborationProjection(ui)
				if err != nil || len(view.Operations) != 1 || view.Operations[0].Status != "resolved" || !r.Snapshot().Paused {
					t.Fatal("inspection did not resolve original notice", err, view.Operations)
				}
				if err := r.Control(t.Context(), "resume", "continue", 0); err != nil {
					t.Fatal(err)
				}
				if err := m.advanceCollaborationCode(t.Context(), q.RoomIdentity, nil); err != nil {
					t.Fatal(err)
				}
				if after := r.Snapshot(); after.DeliveryID != s.ID || len(after.OperationNotices) != 1 {
					t.Fatal(after.Phase)
				}
				b.mu.Lock()
				defer b.mu.Unlock()
				if b.published != 1 || b.created != 1 {
					t.Fatal("replayed native writes")
				}
			}
		})
	}
}
