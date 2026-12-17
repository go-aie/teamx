//go:build integration || e2e

package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationManagedWorkerGlobalContinue(t *testing.T) {
	task := taskapi.TaskRef{NativeID: "beta"}
	v := collaborationControl{Pending: "resume", Receipts: map[string]collaborationControlReceipt{"resume": {Action: "continue", ResumeWorkers: true}}}
	id := collaborationDerivedID("continue", v.Pending, "original")
	if !v.allowsStart(task, "original", id) || v.allowsStart(task, "", "") || v.allowsStart(task, "other", id) || v.allowsStart(task, "original", "stale") {
		t.Fatal("only the original continuation may pass its pending parent")
	}
	run := collaboration.Execution{ControlReceipts: map[string]collaboration.ExecutionControlReceipt{id: {Action: "continue"}}}
	if !v.resumesWorker(task, "original", run) || v.resumesWorker(task, "other", run) {
		t.Fatal("workspace access must follow the original worker's continuation")
	}
	run.ControlReceipts[id] = collaboration.ExecutionControlReceipt{Action: "continue", Done: true}
	if !v.resumesWorker(task, "original", run) {
		t.Fatal("a resumed worker must not wait for sibling receipts")
	}
	run.ControlReceipts[id] = collaboration.ExecutionControlReceipt{Action: "continue", Cancelled: true}
	if v.resumesWorker(task, "original", run) {
		t.Fatal("cancelled worker resumed")
	}
	v.Stopped = []taskapi.TaskRef{task}
	if v.allowsStart(task, "original", id) {
		t.Fatal("global continue overrode task stop")
	}
}

func TestCollaborationManagedWorkerTechnicalPage(t *testing.T) {
	var received atomic.Bool
	technicalRequestJourney(t, func(ctx context.Context, s *service, id MemberIdentity) error {
		body, err := consumeWorkerPage(ctx, s, id)
		if err == nil && strings.Contains(body, "supplement-tests") && strings.Contains(body, "original-delivery") && strings.Contains(body, "Supplement exact-version tests") {
			received.Store(true)
		}
		return err
	})
	if !received.Load() {
		t.Fatal("technical request missing from the original worker's formal page")
	}
}

func TestCollaborationManagedWorkerModes(t *testing.T) {
	for _, mode := range []collaboration.SubtaskMergeMode{collaboration.SubtaskMergeLeadReview, collaboration.SubtaskMergeAuto} {
		t.Run(string(mode), func(t *testing.T) {
			m, svc, req, r, d, b := codeRoomWorkflow(t, mode, true, true)
			by := "agent:" + d.Lead.AgentID + "/" + d.Lead.MembershipID
			deadline := time.Now().Add(15 * time.Second)
			advance := func() {
				t.Helper()
				m.mu.Lock()
				m.wakeCollaborationDispatchLocked(req.RoomIdentity)
				problem := m.collaborationDispatchers[req.RoomIdentity].Error
				m.mu.Unlock()
				if time.Now().After(deadline) {
					e := r.Snapshot()
					t.Fatal("dispatcher stalled", problem, e.Phase, e.CodeReviewNext(d, time.Now()))
				}
				time.Sleep(20 * time.Millisecond)
			}
			submit := managedWorkerSubmitter(t, m, svc, req, r, b.workspace, advance)
			first := submit("original", "one")
			if mode == collaboration.SubtaskMergeLeadReview {
				prev := first
				for _, kind := range []string{"verification", "rework"} {
					s := *prev.Delivery.ReviewSnapshot
					reviewID := "review-" + kind
					if err := independentReport(t, r, prev, by, reviewID, "changes_requested", &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: s, Version: s.Head}); err != nil {
						t.Fatal(err)
					}
					if err := r.RequestChanges(t.Context(), "request-"+kind, by, r.Snapshot().Revision, collaboration.TechnicalInput{DeliveryID: prev.DeliveryID, AcceptanceID: reviewID, Kind: kind, Summary: "Check one again"}); err != nil {
						t.Fatal(kind, err)
					}
					content := ""
					if kind == "rework" {
						content = "two"
					}
					next := submit("revised-"+kind, content)
					if next.Assignment != first.Assignment || next.HandoffSeq != first.HandoffSeq || next.DeliveryVersions[len(next.DeliveryVersions)-1].Supersedes != prev.DeliveryID || (next.Delivery.Commit == prev.Delivery.Commit) != (kind == "verification") || next.View().CurrentAcceptanceID != "" || next.Delivery.ReviewSnapshot.Review != s.Review {
						t.Fatal("wrong replacement", kind)
					}
					err := r.RequestChanges(t.Context(), "stale-"+kind, by, next.Revision, collaboration.TechnicalInput{DeliveryID: next.DeliveryID, AcceptanceID: reviewID, Kind: kind, Summary: "Stale review"})
					var diag *collaboration.Diagnostic
					if !errors.As(err, &diag) || diag.Reason != collaboration.ReasonAcceptanceStale || diag.Outcome != "not_applied" || r.Admitted() {
						t.Fatal("old acceptance was not rejected as stale", err)
					}
					prev = next
				}
			}
			for !r.Snapshot().BusinessCompleted() {
				e := r.Snapshot()
				n := e.CodeReviewNext(d, time.Now())
				if n == nil || n.Owner != "lead" {
					advance()
					continue
				}
				if mode == collaboration.SubtaskMergeAuto {
					t.Fatal("unexpected manual step", n)
				}
				if n.Action == "merge" {
					err := r.Merge(t.Context(), "stale-merge", by, e.Revision, collaboration.MergeInput{DeliveryID: e.DeliveryID, AcceptanceID: "review-rework"})
					if err == nil || b.merges.Load() != 0 || len(r.Snapshot().CodeMerges) != 0 {
						t.Fatal("old acceptance authorized a merge", err)
					}
				}
				if err := controlledLeadStep(t, r, d, e, n); err != nil {
					t.Fatal(n, err)
				}
			}
			e, err := m.loadCollaborationExecution(req.RoomIdentity, req.AssignmentID)
			if err != nil || e.Assignment != first.Assignment || e.StartID != first.StartID || e.DeliveryID != r.Snapshot().DeliveryID {
				t.Fatal("lost execution or delivery on reload", err)
			}
			want := 1
			if mode == collaboration.SubtaskMergeLeadReview {
				want = 2
				if len(e.CodeMerges) != 1 || len(e.Acceptances) != 5 || e.Acceptances[3].Subject.Version.ID != e.Delivery.Commit || e.Acceptances[4].Subject.Version != *e.CodeMerges[0].Receipt.Result {
					t.Fatal("missing independent checks")
				}
			} else if len(e.Acceptances) != 0 {
				t.Fatal("automatic task forged Lead checks")
			}
			if !e.BusinessCompleted() || !e.LocalSettled || b.published != want || b.created != 1 || b.updates != len(e.DeliveryVersions)-1 || b.transitions.Load() != 1 || b.merges.Load() != 1 || b.completions.Load() != 1 {
				t.Fatal("unexpected writes or incomplete", e.Phase, b.published, b.created, b.updates, e.CodeReviewNext(d, time.Now()))
			}
		})
	}
}

// Use the bound Codex tool over the real CLI and HTTP handler. Only the
// sandbox command and platform responses are controlled.
func managedWorkerSubmitter(t *testing.T, m *roomManager, svc *service, req collaborationExecutionRequest, r *collaboration.Runner, workspace string, advance func()) func(string, string) collaboration.Execution {
	t.Helper()
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	env["TEAMX_ASSIGNMENT_ID"] = req.AssignmentID
	cli := workerCLI(agent.Launch{Workspace: workspace, ToolEnv: env, ExecutionToken: env["TEAMX_EXECUTION_TOKEN"]})
	return func(id, content string) collaboration.Execution {
		t.Helper()
		path := filepath.Join(workspace, "one.txt")
		if content != "" {
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		check := func(args []string) (string, int, error) {
			data, err := os.ReadFile(path)
			want := content
			if want == "" {
				want = "one"
			}
			if err != nil || string(data) != want || strings.Join(args, " ") != "./verify" {
				t.Fatal("wrong check", args, err)
			}
			return "PASS", 0, nil
		}
		out, err := cli(t.Context(), []string{"status", "--check", "--", "./verify"}, "", check)
		_, line, ok := strings.Cut(out, "Test exit=0 revision=")
		rev, digest, found := strings.Cut(line, " checked_digest=")
		if err != nil || !ok || !found || !strings.Contains(out, "PASS") {
			t.Fatal(out, err)
		}
		in := collaboration.DeliverySubmissionInput{CheckedDigest: strings.TrimSpace(digest), VerificationRefs: []string{"./verify"}, AuthorChecks: []taskapi.AuthorCheck{{Description: "./verify", Required: true, Result: "passed", Evidence: []string{"PASS"}}}}
		if content != "" {
			in.Message = "Update one"
			in.Paths = []string{"one.txt"}
			in.Changes = []string{"Update one"}
		}
		in.Review.Title, in.Review.Body = "Update one", "Checked one"
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		send := func() {
			t.Helper()
			out, err := cli(t.Context(), []string{"submit_delivery", "--id", id, "--revision", rev}, string(body), check)
			if err != nil {
				t.Fatal(id, err, out)
			}
		}
		send()
		for r.Snapshot().DeliveryID != id {
			advance()
		}
		send()
		e := r.Snapshot()
		if e.DeliveryID != id || r.Admitted() || len(e.Delivery.AuthorChecks) != 1 || e.Delivery.AuthorChecks[0].Commit != e.Delivery.Commit {
			t.Fatal("wrong delivery", id, e.Phase, e.DeliveryID, e.View().DeliverySubmissions)
		}
		return e
	}
}
