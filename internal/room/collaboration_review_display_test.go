package room

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Seed saved facts only. Viewing uses the real manager, disk records, public
// view and embedded application, without a model or live platform mutation.
func collaborationReviewDisplayFixture(t *testing.T) (*roomManager, roomSummary, collaborationUIRequest, string) {
	t.Helper()
	m, room, req, dir := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	eventLiveService(t, &eventHarness{m: m, room: room})
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	c, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		t.Fatal(err)
	}
	in := collaborationCreateRequest{Caller: humanCaller, collaborationSelection: c.Collaboration.Request}
	p := roomCodePolicy(in)
	repo := codeapi.RepositoryRef{Provider: "scion", Instance: in.Root.Instance, RepositoryID: in.Root.Scope}
	access := p.Bindings.Task.Access
	p.Bindings.Repository = codeapi.RepositoryBinding{Repository: repo, Kind: "scion", Access: access}
	p.Bindings.Review = codeapi.ReviewBinding{Provider: "scion", Instance: repo.Instance, Scope: repo.RepositoryID, Repository: repo, Access: access}
	p.Target.Repository, p.Epic.Repository = repo, repo
	c.Version = codeCollaborationConfigVersion
	c.Collaboration.Request.DeliveryMode = "code"
	c.Collaboration.Request.CodePolicy = p
	c.Collaboration.Definition.CodePolicy = p
	c.Collaboration.Definition.Version = collaboration.CodeDefinitionVersion
	c.Collaboration.Definition.PlatformID, c.Collaboration.Definition.PlatformVersion = "", 0
	if err = validateCollaborationConfig(entry, c); err != nil {
		t.Fatal("fixture config", err, "definition", c.Collaboration.Definition.Validate(), "policy", p.Validate(c.Collaboration.Definition.Root, c.Collaboration.Definition.Source, c.Collaboration.Definition.SourceSeq))
	}
	if err = m.store.save(filepath.Join(m.roomDir(room.RoomID), "room-config.json"), c, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	base, err := m.readCollaboration(collaborationMemberTestRequest(m, room, ""))
	if err != nil {
		t.Fatal(err)
	}
	a := base.Assignments[0]
	snap := func(head, token string) codeapi.ReviewSnapshot {
		return codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: "scion", Instance: repo.Instance, Scope: repo.RepositoryID, Repository: repo, NativeID: "23"}, Head: codeapi.VersionRef{Repository: repo, ID: head}, Target: codeapi.BranchHead{Branch: p.Epic, Version: codeapi.VersionRef{Repository: repo, ID: "target-input"}}, Token: token, State: codeapi.ReviewOpen}
	}
	old, current := snap("old-author-version", "original-review-version"), snap("new-author-version", "current-review-version")
	delivery := func(s codeapi.ReviewSnapshot) taskapi.Delivery {
		return taskapi.Delivery{Commit: s.Head.ID, Base: "original-base", Branch: "tasks/original", Changes: []string{"only-" + s.Head.ID + ".go"}, VerificationRefs: []string{"author-test.log"}, Unverified: []string{"browser not checked"}, ReviewSnapshot: &s}
	}
	d := delivery(current)
	acceptance := func(id, delivery string, s codeapi.ReviewSnapshot) collaboration.Acceptance {
		return collaboration.Acceptance{ID: id, Reviewer: "original-lead", CreatedAt: time.Now().UTC(), AcceptanceInput: collaboration.AcceptanceInput{DeliveryID: delivery, Decision: "changes_requested", Summary: "original independent report", Subject: &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: s, Version: s.Head}, Checks: []collaboration.AcceptanceCheck{{Commit: s.Head.ID, Description: "Independent regression", Result: "failed", Source: "independent_execution", Executor: "original-lead", Evidence: []string{"original-check.log"}, Required: true}}}}
	}
	e := collaboration.Execution{Version: 1, StartID: "viewer-original-start", Revision: 1, Assignment: a, Phase: "delivery_ready", DeliveryID: "delivery-current", Delivery: &d, DeliveryVersions: []collaboration.DeliveryVersion{}}
	// DeliveryVersions is derived from the original delivery history owner.
	e.DeliveryVersions = []collaboration.DeliveryVersion{{ID: "delivery-old", Delivery: delivery(old)}, {ID: "delivery-current", Delivery: d}}
	e.Acceptances = []collaboration.Acceptance{acceptance("acceptance-old", "delivery-old", old), acceptance("acceptance-current", "delivery-current", current)}
	e.CodeReviews = []collaboration.CodeReview{{Request: codeapi.ReviewWrite{RequestID: "review-old"}, State: "saved", Snapshot: &old}, {Request: codeapi.ReviewWrite{RequestID: "review-current"}, State: "saved", Snapshot: &current}}
	if err = m.saveCollaborationExecution(room.RoomIdentity, e); err != nil {
		t.Fatal(err)
	}
	q := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller, AssignmentID: req.AssignmentID}}
	return m, room, q, dir
}

func TestCollaborationReviewDisplayReadOnlyAndAccess(t *testing.T) {
	m, room, q, dir := collaborationReviewDisplayFixture(t)
	paths := []string{m.collaborationExecutionPath(room.RoomIdentity, q.AssignmentID), m.collaborationJournalPath(room.RoomIdentity), filepath.Join(m.roomDir(room.RoomID), "room-config.json"), filepath.Join(dir, "queries")}
	before := map[string][]byte{}
	for _, p := range paths {
		before[p], _ = os.ReadFile(p)
	}
	for i := 0; i < 2; i++ {
		w := managerHTTP(m, "/v1/collaboration/view", q)
		var view collaborationUIView
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if len(view.ReviewLinks) != 1 || view.ReviewLinks[0].URL != "https://scion.invalid/src/fixture/repo/reviews/23" {
			t.Fatal(view.ReviewLinks)
		}
		if len(view.Executions) != 1 || len(view.Executions[0].DeliveryVersions) != 2 || view.Executions[0].CodeReviews[0].Snapshot.Head.ID != "old-author-version" {
			t.Fatal("lost historical identity", view.Executions)
		}
		if strings.Contains(w.Body.String(), "claim_ref") || strings.Contains(w.Body.String(), "fencing_token") {
			t.Fatal("private material leaked")
		}
	}
	if w := managerHTTP(m, "/v1/collaboration/view", nil); w.Code != http.StatusMethodNotAllowed {
		t.Fatal("existing read protocol must remain explicit", w.Code)
	}
	for _, p := range paths {
		after, _ := os.ReadFile(p)
		if !bytes.Equal(before[p], after) {
			t.Fatal("view mutated", p)
		}
	}
	for _, mutate := range []func(*collaborationUIRequest){func(q *collaborationUIRequest) { q.Caller = agentCaller("other", "member-other") }, func(q *collaborationUIRequest) { q.RoomInstance = "deleted-original" }, func(q *collaborationUIRequest) { q.AssignmentID = "removed-assignment" }} {
		bad := q
		mutate(&bad)
		if w := managerHTTP(m, "/v1/collaboration/view", bad); w.Code == http.StatusOK {
			t.Fatal("foreign access accepted", bad)
		}
	}
}

func TestCollaborationReviewDisplayBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_REVIEW_BROWSER") != "1" {
		t.Skip("opt-in browser against real saved Room views")
	}
	m, room, q, _ := collaborationReviewDisplayFixture(t)
	server := browserTestServer(t, m)
	input, _ := json.Marshal(map[string]any{"room_id": room.RoomID, "room_instance": room.RoomInstance, "assignment_id": q.AssignmentID, "task_native_id": "2"})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_review_display_browser.cjs", server.URL, string(input))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}
