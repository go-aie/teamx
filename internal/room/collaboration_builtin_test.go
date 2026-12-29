package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/app/platforms"
)

// The controlled code contribution deliberately has no TaskSource.
type builtinTestCode struct {
	*automaticRoomBackend
	codeapi.Committer
	inspections atomic.Int32
	env         func(string) string
	unprotected atomic.Bool
	finalTarget codeapi.BranchRef
}

func (b *builtinTestCode) InspectVersion(_ context.Context, q codeapi.VersionRef) (codeapi.VersionObservation, error) {
	b.inspections.Add(1)
	return codeapi.VersionObservation{Version: q, ObservedAt: time.Now().UTC()}, nil
}

// Keep the original target separate from the evolving collaboration branch.
func (b *builtinTestCode) ReadBranch(ctx context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	o, err := b.automaticRoomBackend.ReadBranch(ctx, q)
	b.mu.Lock()
	defer b.mu.Unlock()
	if q == b.finalTarget && (b.merge == nil || b.merge.Snapshot.Target.Branch != q) {
		o.Head.Version.ID = "c1" + strings.Repeat("a", 64)
	}
	return o, err
}

func (b *builtinTestCode) Merge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	m, err := b.automaticRoomBackend.Merge(ctx, q)
	b.mu.Lock()
	defer b.mu.Unlock()
	m.Result.ID = fmt.Sprintf("c1%064x", b.merges.Load())
	return m, err
}

func (b *builtinTestCode) Create(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	target, err := b.ReadBranch(ctx, q.Target)
	if err != nil || target.Head.Version == q.Publication.Head.Version {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	s, err := b.automaticRoomBackend.Create(ctx, q)
	s.Target = target.Head
	b.mu.Lock()
	defer b.mu.Unlock()
	r := q.Target.Repository
	s.Review.Provider, s.Review.Instance, s.Review.Scope = r.Provider, r.Instance, r.RepositoryID
	s.Review.NativeID = q.RequestID
	b.review = s
	return s, err
}

func builtinRoomFixture(t *testing.T) (*roomManager, collaborationCreateRequest, string, *builtinTestCode) {
	t.Helper()
	m, in, dir, env := collaborationSourceCLIFixture(t)
	base := &codeInputBackend{base: "c1" + strings.Repeat("a", 64), commit: "c1" + strings.Repeat("b", 64)}
	code := &builtinTestCode{env: env, automaticRoomBackend: &automaticRoomBackend{codeInputBackend: base}, Committer: &submissionRepository{codeInputBackend: base}}
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider == "scion" {
			d.Collaboration = nil
			repo, review := *d.CodeRepository, *d.CodeReviews
			repo.Bind = func(platforms.WorkspaceHost, codeapi.RepositoryBinding) (codeapi.Repository, error) { return code, nil }
			review.Bind, review.Combination = nil, nil
			review.Independent = &platforms.IndependentReviews{
				Bind: func(platforms.SelectionAccess, codeapi.RepositoryBinding, codeapi.ReviewBinding, platforms.PrivateCodeOperations) (codeapi.Reviews, error) {
					return code, nil
				},
				Protect: func(_ context.Context, a platforms.SelectionAccess, r codeapi.RepositoryBinding, v codeapi.ReviewBinding, target codeapi.BranchRef) error {
					if code.unprotected.Load() {
						return codeapi.ErrUnsupported
					}
					if a.Account.PlatformID != in.PlatformID || target.Repository != r.Repository || v.Repository != r.Repository {
						return ErrIdentity
					}
					return nil
				}}
			d.CodeRepository, d.CodeReviews = &repo, &review
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	catalog, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.platformCatalog = catalog
	m.mu.Unlock()
	return m, in, dir, code
}

func restartBuiltinManager(t *testing.T, m *roomManager) *roomManager {
	t.Helper()
	if err := m.close(); err != nil && !errors.Is(err, ErrCommitUnknown) {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.defaultRuntime = m.defaultRuntime
	return restored
}

// The handoff starts with JSON followed by preparation details. Compare
// decoded fields so escaped text and repeated shared requirements are unambiguous.
func codeHandoffTask(t *testing.T, e collaboration.Execution) taskapi.Task {
	t.Helper()
	var input struct {
		Assignment collaboration.Assignment
		Task       taskapi.Task
	}
	if err := json.NewDecoder(strings.NewReader(e.HandoffText)).Decode(&input); err != nil {
		t.Fatal("decode assignment handoff", err)
	}
	if input.Assignment != e.Assignment || input.Task.Ref != e.Assignment.Task {
		t.Fatal("handoff changed assignment or task", e.Assignment.ID)
	}
	return input.Task
}

func TestBuiltinCollaborationRoom(t *testing.T) {
	const firstBody = "First body\nKeep \"A\" & \"B\"."
	m, in, dir, code := builtinRoomFixture(t)
	owner := localtasks.Owner{RoomIdentity: in.Source, Human: in.Caller.ID, Space: m.collaborationSpaceID()}
	p, err := (localtasks.Plan{Document: localtasks.Document{Title: "Frozen project", Body: "shared instructions"}, Tasks: []localtasks.PlanTask{
		{Key: "first", Document: localtasks.Document{Title: "First", Body: firstBody}},
		{Key: "final", DependsOn: []string{"first"}, Document: localtasks.Document{Title: "Final", Body: "Final body"}},
	}}).Package()
	if err != nil {
		t.Fatal(err)
	}
	p.Files["assets/source.png"] = []byte("original image")
	origin := localtasks.DraftOrigin{SourceSeq: in.SourceSeq, AgentID: code.env("TEAMX_AGENT_ID"), MembershipID: code.env("TEAMX_MEMBERSHIP_ID")}
	draft, err := m.taskSets.CreateDraft(owner, origin, "draft", p)
	if err != nil {
		t.Fatal(err)
	}
	view, err := m.taskSets.Get(owner, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	input := collaborationSelection{TaskSet: view.ID, SourceSeq: in.SourceSeq, RepositoryURL: in.Root.Instance + "/" + in.Root.Scope, SubtaskMergeMode: collaboration.SubtaskMergeLeadReview}
	req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &input}
	draftCard := func() taskSetInteraction {
		t.Helper()
		m.mu.Lock()
		source, _ := m.runtimeServiceLocked(in.Source)
		m.mu.Unlock()
		w := managerHTTP(m, "/v1/platforms/interactions/list", platformConnectInteractionRequest{ServiceInfo: source.info, Caller: req.Caller})
		var response struct {
			Cards []taskSetInteraction `json:"task_sets"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Cards) != 1 {
			t.Fatal(w.Code, w.Body.String())
		}
		return response.Cards[0]
	}
	if d := draftCard(); !d.CanStartCode {
		t.Fatal(d)
	}
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	// Independent task ownership cannot substitute for an admitted repository runtime.
	m.config.hostTools.restricted = true
	before, _ := os.ReadFile(filepath.Join(dir, "queries"))
	var out bytes.Buffer
	err = runCollaborationCLI(t.Context(), []string{"launch", "--id", "restricted-draft"}, bytes.NewReader(body), &out, io.Discard, code.env)
	m.config.hostTools.restricted = false
	after, _ := os.ReadFile(filepath.Join(dir, "queries"))
	if err == nil || !strings.Contains(err.Error(), "managed_repository") || !bytes.Equal(before, after) {
		t.Fatal("restricted draft reached repository", err, out.String())
	}
	out.Reset()
	if err = runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(body), &out, io.Discard, code.env); err != nil || !strings.Contains(out.String(), view.Digest) {
		t.Fatal("plan", err, out.String())
	}
	out.Reset()
	if err = runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID}, bytes.NewReader(body), &out, io.Discard, code.env); err != nil {
		t.Fatal("launch", err, out.String())
	}
	var receipt struct {
		Status   string `json:"status"`
		LaunchID string `json:"launch_id"`
	}
	if err = json.Unmarshal(out.Bytes(), &receipt); err != nil || receipt.Status != "awaiting_confirmation" || receipt.LaunchID != in.CreateID {
		t.Fatal("launch receipt", err, out.String())
	}
	m.mu.Lock()
	card, err := m.readCollaborationStartupLocked(in.CreateID)
	m.mu.Unlock()
	if err != nil || card.Status != "waiting" {
		t.Fatal("card", err, card.Status)
	}
	if d := draftCard(); d.CanStartCode || len(d.StartupIDs) != 1 || d.StartupIDs[0] != card.ID {
		t.Fatal(d)
	}
	// Another explicit request may refer to the same published plan.
	m.mu.Lock()
	source, _ := m.runtimeServiceLocked(in.Source)
	m.mu.Unlock()
	managedPost(t, m, source, "another-launch-request")
	state, err := source.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	second, next := req, input
	next.SourceSeq = state.LatestSeq
	second.OperationID, second.Input = "another-startup", &next
	result, err := m.controlCollaborationStartup(t.Context(), second, "startup")
	if err != nil {
		t.Fatal(err)
	}
	other := result.(collaborationStartup)
	if d := draftCard(); len(d.StartupIDs) != 2 || !slices.Contains(d.StartupIDs, card.ID) || !slices.Contains(d.StartupIDs, other.ID) {
		t.Fatal(d)
	}
	second.Input, second.Version = nil, other.Version
	if _, err := m.controlCollaborationStartup(t.Context(), second, "startup-cancel"); err != nil {
		t.Fatal(err)
	}
	second.Input, second.Version, second.OperationID = &next, 0, "reuse-cancelled"
	if _, err := m.controlCollaborationStartup(t.Context(), second, "startup"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if d := draftCard(); len(d.StartupIDs) != 1 || d.StartupIDs[0] != card.ID {
		t.Fatal(d)
	}
	if card.Preflight == nil || card.Preflight.Check() != nil {
		t.Fatal(card.Preflight)
	}
	req.Input = nil
	req.Version = card.Version
	req.TargetBranch = card.Selection.TargetBranch
	p.Files["assets/source.png"] = []byte("new image")
	view, err = m.taskSets.Apply(owner, "update", localtasks.Change{ID: view.ID, Expected: view.Revision}, p)
	if err != nil {
		t.Fatal(err)
	}
	if d := draftCard(); d.CanStartCode || len(d.StartupIDs) != 0 || d.Version != 2 {
		t.Fatal(d)
	}
	if _, err = m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); err == nil {
		t.Fatal("superseded card accepted")
	}
	req.OperationID = "new-version"
	req.Input = &input
	req.Version = 0
	value, err := m.controlCollaborationStartup(t.Context(), req, "startup")
	if err != nil {
		t.Fatal("new card", err)
	}
	card = value.(collaborationStartup)
	req.Version = card.Version
	req.Input = nil
	grant := true
	req.MergeFinal = &grant
	if card.Selection.CodePolicy.Publication.Digest != view.Digest {
		t.Fatal("wrong publication")
	}
	code.unprotected.Store(true)
	if _, err = m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); err == nil {
		t.Fatal("unprotected target accepted")
	}
	code.unprotected.Store(false)
	current, err := m.taskSets.Get(owner, view.ID)
	if err != nil || current.Reserved || current.Revision != view.Revision {
		t.Fatal("failed protection check changed task state", err)
	}
	m.mu.Lock()
	_, _, created, err := m.readCollaborationCreate(req.OperationID)
	m.mu.Unlock()
	if err != nil || created {
		t.Fatal("failed protection check created room", err)
	}
	// Lose the creation write after Reserve, then the binding write after the
	// original Room receipt. Each retry must use the same accepted intent.
	setPath := filepath.Join(m.store.dir, "tasksets", view.ID, "state.json")
	for step := 1; step <= 2; step++ {
		failPath := m.indexPath()
		if step == 2 {
			failPath = setPath
		}
		rename := m.store.ops.rename
		var fault atomic.Bool
		m.store.ops.rename = func(from, to string) error {
			if to == failPath && fault.CompareAndSwap(false, true) {
				return os.ErrPermission
			}
			return rename(from, to)
		}
		if _, err = m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); !errors.Is(err, ErrCommitUnknown) || !fault.Load() {
			t.Fatal("missed interruption", step, err)
		}
		m = restartBuiltinManager(t, m)
		openRoomOK(t, m, roomSummary{RoomIdentity: in.Source}, fmt.Sprintf("restore-source-%d", step))
		req.ServiceEpoch = m.epoch
		if d := draftCard(); !d.Reserved || d.Room != nil || d.CanStartCode {
			t.Fatal(d)
		}
		pending, err := m.taskSets.Get(owner, view.ID)
		if err != nil || !pending.Reserved || pending.Room != nil {
			t.Fatal("lost reservation", step, err)
		}
		m.mu.Lock()
		saved, err := m.readCollaborationStartupLocked(req.OperationID)
		_, _, found, lookupErr := m.readCollaborationCreate(req.OperationID)
		m.mu.Unlock()
		if err != nil || lookupErr != nil || found != (step == 2) || saved.Status != "accepted" {
			t.Fatal("wrong recovery owner", step, err, lookupErr, saved.Status)
		}
		req.Version = saved.Version
	}
	value, err = m.controlCollaborationStartup(t.Context(), req, "startup-confirm")
	if err != nil {
		t.Fatal("confirm", err)
	}
	card = value.(collaborationStartup)
	if card.Status != "completed" {
		t.Fatal(card.Status, card.Launch)
	}
	if _, err = m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); err != nil {
		t.Fatal(err)
	}
	retry := collaborationStartupRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.OperationID, Input: &input}
	if seen, e := m.controlCollaborationStartup(t.Context(), retry, "startup"); e != nil || seen.(collaborationStartup).Status != "completed" {
		t.Fatal("card replay", e)
	}
	view, err = m.taskSets.Get(owner, view.ID)
	if err != nil || view.Room == nil {
		t.Fatal(err, view)
	}
	id := *view.Room
	if d := draftCard(); d.Room == nil || *d.Room != id || d.CanStartCode {
		t.Fatal(d)
	}
	q := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: id, ServiceEpoch: m.epoch}, Caller: in.Caller}
	svc, r, d := pauseFirstBuiltinWorker(t, m, q)
	e := r.Snapshot()
	if !strings.Contains(e.HandoffText, "shared instructions") || codeHandoffTask(t, e).Body != firstBody {
		t.Fatal(e.HandoffText)
	}
	material := taskSetRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(r.Worker()), Action: "material"}
	// Runner admission can precede the end of member startup. Normal tool
	// access is still fenced until that Room operation settles.
	readMaterial := func() (file taskSetFile, err error) {
		waitDispatch(t, m, q, func(collaborationJournal) bool {
			file, err = m.taskMaterial(t.Context(), material, owner.Space)
			return !errors.Is(err, ErrBusy)
		})
		return
	}
	file, err := readMaterial()
	if err != nil || !strings.Contains(string(file.Data), firstBody) || strings.Contains(string(file.Data), "Final body") {
		t.Fatal("worker material", err)
	}
	finishBuiltinTask(t, m, id, d, r)
	waitDispatch(t, m, q, func(j collaborationJournal) bool {
		return len(j.Assignments) == 1 && j.Assignments[0].Phase == "archived"
	})
	m = restartBuiltinManager(t, m)
	readTasks := func() *collaboration.TaskPublication {
		t.Helper()
		result, err := m.conversationTasks(t.Context(), collaborationUIRequest{TaskSource: &in.Source, collaborationMemberRequest: collaborationMemberRequest{Caller: in.Caller, ServiceEpoch: m.epoch, RoomIdentity: id}})
		if err != nil || !result.Freshness.Stale {
			t.Fatal("expected saved progress before source recovery", err, result.Freshness)
		}
		return result.Publication
	}
	if publication := readTasks(); publication == nil || publication.Digest != view.Digest || publication.Version != view.Version {
		t.Fatal("lost frozen definition", publication)
	}
	// The successor works from the applied Epic head in its own clean checkout.
	base := &codeInputBackend{base: code.merge.Result.ID, commit: "c1" + strings.Repeat("c", 64)}
	code.codeInputBackend = base
	code.Committer = &submissionRepository{codeInputBackend: base}
	p.Files["assets/source.png"] = []byte("unpublished edit")
	q.ServiceEpoch = m.epoch
	versionPath := filepath.Join(m.store.dir, "tasksets", view.ID, "versions", view.Digest)
	if err = os.Rename(versionPath, versionPath+".offline"); err != nil {
		t.Fatal(err)
	}
	if readTasks() != nil {
		t.Fatal("verified missing frozen version")
	}
	beginManagedOpen(t, m, roomSummary{RoomIdentity: id}, "missing-version")
	if op := awaitLatestOpen(t, m); op.Status != "failed" {
		t.Fatal("missing package recovered", op)
	}
	if err = os.Rename(versionPath+".offline", versionPath); err != nil {
		t.Fatal(err)
	}
	svc = openRoomOK(t, m, roomSummary{RoomIdentity: id}, "reopen")
	material.ServiceInfo, material.Caller = svc.info, agentCallerIdentity(d.Lead)
	material.Path = "assets/source.png"
	file, err = readMaterial()
	if err != nil || string(file.Data) != "new image" {
		t.Fatal("restored attachment", err)
	}
	detail, err := m.taskSets.Get(owner, view.ID)
	if err != nil || detail.Digest != view.Digest || detail.Done != 1 || detail.Version != view.Version {
		t.Fatal("restored task detail", err)
	}
	original, err := runTaskSet(t.Context(), m.taskSets, owner, taskSetRequest{Action: "file", Version: view.Version, Change: localtasks.Change{ID: view.ID}, Path: material.Path})
	if err != nil || !bytes.Equal(original.(taskSetFile).Data, file.Data) {
		t.Fatal("restored original", err)
	}
	dispatchControl(t, m, q, "continue_dispatch", "resume-after-restart", 0)
	j := waitDispatch(t, m, q, func(j collaborationJournal) bool {
		return len(j.Assignments) == 2 && j.Assignments[1].Phase == "prepared"
	})
	if j.Assignments[1].Task != d.Integration || code.inspections.Load() == 0 {
		t.Fatal(j.Assignments)
	}
	waitDispatch(t, m, q, func(j collaborationJournal) bool {
		r = svc.collaborationExecution(j.Assignments[1].ID)
		return builtinWorkerReadyForDelivery(r)
	})
	material.Caller = agentCallerIdentity(r.Worker())
	file, err = readMaterial()
	if err != nil || string(file.Data) != "new image" {
		t.Fatal("restored worker attachment", err)
	}
	finishBuiltinTask(t, m, id, d, r)
	view, err = m.taskSets.Get(owner, view.ID)
	if err != nil || view.Done != 2 || code.merges.Load() != 2 {
		t.Fatal(view, err, code.merges.Load())
	}
	if calls, _ := os.ReadFile(filepath.Join(dir, "queries")); len(calls) > 0 {
		t.Fatal("task platform called")
	}
}

// The controlled Worker ends its first turn without submitting. That advances
// the execution revision, so take over delivery only after the turn is recorded.
func builtinWorkerReadyForDelivery(r *collaboration.Runner) bool {
	return r != nil && r.Admitted() && r.Snapshot().Turn > 0
}

func finishBuiltinTask(t *testing.T, m *roomManager, id RoomIdentity, d collaboration.Definition, r *collaboration.Runner) {
	t.Helper()
	deliverBuiltinTask(t, m, id, d, r, false)
}
func deliverBuiltinTask(t *testing.T, m *roomManager, id RoomIdentity, d collaboration.Definition, r *collaboration.Runner, clean bool) {
	t.Helper()
	e := r.Snapshot()
	if !clean {
		if err := os.WriteFile(filepath.Join(e.CodePreparation.Request.Directory, "one.txt"), []byte("one"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	delta, err := r.WorkspaceChanges(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	submission := collaboration.DeliverySubmissionInput{Message: "One", Paths: []string{"one.txt"}, Changes: []string{"Add one"}, CheckedDigest: delta.Digest, VerificationRefs: []string{"author check"}, AuthorChecks: []taskapi.AuthorCheck{{Description: "check one", Required: true, Result: "passed", Evidence: []string{"ok"}}}}
	if clean {
		submission.Message = ""
		submission.Paths = nil
		submission.Changes = nil
	}
	submission.Review.Title, submission.Review.Body = "One", "Checked one"
	if err = r.SubmitDelivery(t.Context(), "delivery", r.Worker(), e.Revision, submission); err != nil {
		t.Fatal("delivery", err)
	}
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		e = r.Snapshot()
		if e.BusinessCompleted() && e.LocalSettled {
			break
		}
		n := e.CodeReviewNext(d, time.Now())
		if n != nil && n.Action == "authorize_final_merge" {
			if e.Assignment.Task.NativeID != localtasks.IntegrationID || len(e.CodeMerges) != 0 || len(e.Acceptances) == 0 {
				t.Fatal("unexpected authorization", n)
			}
			if err := r.AuthorizeFinalMerge(t.Context(), "grant", d.CodePolicy.Authorization.HumanID, e.Revision, d.Source, d.SourceSeq+1); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if n != nil && n.Owner == "lead" {
			if err = controlledLeadStep(t, r, d, e, n); err != nil {
				t.Fatal(n.Action, err)
			}
		}
		m.mu.Lock()
		m.wakeCollaborationDispatchLocked(id)
		m.mu.Unlock()
		time.Sleep(30 * time.Millisecond)
	}
	if !e.BusinessCompleted() || !e.LocalSettled {
		t.Fatal(e.Phase, e.CodeReviewNext(d, time.Now()), e.View())
	}
}

func TestBuiltinDerivedIntegration(t *testing.T) {
	for _, mode := range []collaboration.SubtaskMergeMode{collaboration.SubtaskMergeAuto, collaboration.SubtaskMergeLeadReview} {
		t.Run(string(mode), func(t *testing.T) { builtinDerivedIntegration(t, mode) })
	}
}
func builtinDerivedIntegration(t *testing.T, mode collaboration.SubtaskMergeMode) {
	m, in, _, code := builtinRoomFixture(t)
	ctx := t.Context()
	owner := localtasks.Owner{RoomIdentity: in.Source, Human: in.Caller.ID, Space: m.collaborationSpaceID()}
	plan := localtasks.Plan{Document: localtasks.Document{Title: "Parallel work", Acceptance: "Verify both API and web against the approved release label."}}
	for _, key := range []string{"web", "api", "base"} {
		plan.Tasks = append(plan.Tasks, localtasks.PlanTask{Key: key, Document: localtasks.Document{Title: key, Body: "implement " + key}})
	}
	plan.Tasks[1].DependsOn = []string{"base"}
	p, err := plan.Package()
	if err != nil {
		t.Fatal(err)
	}
	first, err := m.taskSets.Apply(owner, "create", localtasks.Change{Operation: "parallel"}, p)
	if err != nil {
		t.Fatal(err)
	}
	p.Files["assets/info.txt"] = []byte("version two")
	view, err := m.taskSets.Apply(owner, "update", localtasks.Change{ID: first.ID, Expected: first.Revision}, p)
	if err != nil {
		t.Fatal(err)
	}
	archive := func(version uint64) []byte {
		t.Helper()
		p, err := m.taskSets.Read(owner, view.ID, version)
		if err != nil {
			t.Fatal(err)
		}
		data, err := p.ZIP()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	v1, v2 := archive(1), archive(2)
	root := (localtasks.Version{Owner: owner, ID: view.ID}).Root()
	api := root
	api.NativeID = "api"
	input := collaborationSelection{TaskSet: view.ID, SourceSeq: in.SourceSeq, RepositoryURL: in.Root.Instance + "/" + in.Root.Scope, Integration: api, MaxParallelWorkers: 1, SubtaskMergeMode: mode}
	req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &input}
	if _, err = m.controlCollaborationStartup(ctx, req, "startup"); err == nil || !strings.Contains(err.Error(), "#web") {
		t.Fatal("uncovered explicit task", err)
	}
	input.Integration.NativeID = localtasks.IntegrationID
	if _, err = m.controlCollaborationStartup(ctx, req, "startup"); err == nil {
		t.Fatal("accepted private ID")
	}
	input.Integration = taskapi.TaskRef{}
	result, err := m.controlCollaborationStartup(ctx, req, "startup")
	if err != nil {
		t.Fatal(err)
	}
	card := result.(collaborationStartup)
	final := root
	final.NativeID = localtasks.IntegrationID
	if card.Selection.Integration != final || len(card.Tasks) != 5 || card.Tasks[4].Ref != final || card.Preflight == nil || card.Preflight.Check() != nil {
		t.Fatal(card)
	}
	code.finalTarget = card.Selection.CodePolicy.Target
	deps := card.Tasks[4].Relations
	if len(deps) != 2 || *deps[0].Target != api || deps[1].Target.NativeID != "web" {
		t.Fatal(deps)
	}
	req.Input = nil
	req.Version = card.Version
	req.TargetBranch = card.Selection.TargetBranch
	req.Integration = api
	if _, err = m.controlCollaborationStartup(ctx, req, "startup-confirm"); !errors.Is(err, ErrConflict) {
		t.Fatal("replaced integration", err)
	}
	req.Integration = taskapi.TaskRef{}
	// Simulate a waiting card written before derived nodes were supported.
	save := func(c collaborationStartup) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if err := m.saveCollaborationStartupLocked(c); err != nil {
			t.Fatal(err)
		}
	}
	old := card
	old.Tasks = old.Tasks[:4]
	old.Selection.Integration = taskapi.TaskRef{}
	save(old)
	if _, err = m.controlCollaborationStartup(ctx, req, "startup-confirm"); !errors.Is(err, ErrConflict) {
		t.Fatal("reinterpreted old card", err)
	}
	save(card)
	if cur, err := m.taskSets.Get(owner, view.ID); err != nil || cur.Reserved || cur.Revision != view.Revision {
		t.Fatal(cur, err)
	}
	for range 2 {
		result, err = m.controlCollaborationStartup(ctx, req, "startup-confirm")
		if err != nil || result.(collaborationStartup).Status != "completed" {
			t.Fatal(result, err)
		}
	}
	cur, err := m.taskSets.Get(owner, view.ID)
	if err != nil || cur.Room == nil || cur.Count != 3 || cur.Version != 2 || cur.Digest != view.Digest || !bytes.Equal(v1, archive(1)) || !bytes.Equal(v2, archive(2)) {
		t.Fatal(cur, err)
	}
	qExec := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: *cur.Room, ServiceEpoch: m.epoch}, Caller: in.Caller}
	_, runner, d := pauseFirstBuiltinWorker(t, m, qExec)
	if d.ID != req.OperationID || d.Integration != final || len(d.Tasks) != 5 || d.Tasks[4] != final {
		t.Fatal(d)
	}
	// Reopen at a settled boundary, with the other terminal still outstanding.
	finishBuiltinTask(t, m, *cur.Room, d, runner)
	waitDispatch(t, m, qExec, func(j collaborationJournal) bool {
		return len(j.Assignments) == 1 && j.Assignments[0].Phase == "archived"
	})
	m = restartBuiltinManager(t, m)
	svc := openRoomOK(t, m, roomSummary{RoomIdentity: *cur.Room}, "reopen-parallel")
	v, err := m.builtinRoomVersion(*cur.Room, d)
	if err != nil {
		t.Fatal(err)
	}
	facts := m.taskSets.Facts(v, *cur.Room).WithIntegration(d.Integration, collaboration.MaxTasks)
	q := taskapi.Scope{Root: root}
	scope, err := frozenBuiltinScope(ctx, facts, d, q)
	if err != nil || len(scope.Tasks) != 5 || scope.Tasks[4].Ref != final || len(scope.Tasks[4].Relations) != 2 || *scope.Tasks[4].Relations[0].Target != api || scope.Tasks[4].Relations[1].Target.NativeID != "web" {
		t.Fatal(scope, err)
	}
	qExec.ServiceEpoch = m.epoch
	for index := 1; index <= 3; index++ {
		clean := index == 3 && mode == collaboration.SubtaskMergeAuto
		base := &codeInputBackend{base: code.merge.Result.ID, commit: fmt.Sprintf("c1%064x", 100+index)}
		if clean {
			base.commit = base.base
		}
		code.codeInputBackend = base
		code.Committer = &submissionRepository{codeInputBackend: base}
		dispatchControl(t, m, qExec, "continue_dispatch", fmt.Sprintf("resume-%d", index), 0)
		waitDispatch(t, m, qExec, func(j collaborationJournal) bool {
			if len(j.Assignments) != index+1 || j.Assignments[index].Phase != "prepared" {
				return false
			}
			runner = svc.collaborationExecution(j.Assignments[index].ID)
			return builtinWorkerReadyForDelivery(runner)
		})
		dispatchControl(t, m, qExec, "pause_dispatch", fmt.Sprintf("hold-%d", index), 0)
		if (runner.Snapshot().Assignment.Task == final) != (index == 3) {
			t.Fatal("wrong final order")
		}
		deliverBuiltinTask(t, m, *cur.Room, d, runner, clean)
		waitDispatch(t, m, qExec, func(j collaborationJournal) bool { return j.Assignments[index].Phase == "archived" })
		e := runner.Snapshot()
		target := d.CodePolicy.Epic
		if index == 3 {
			target = d.CodePolicy.Target
		}
		if index == 3 && (len(e.CodePreparation.Dependencies) != 2 || e.FinalAuthorization == nil || len(e.Acceptances) != 3 || e.Acceptances[2].Subject.Version != *code.merge.Result || e.Acceptances[2].Subject.Version == code.merge.AuthorHead) {
			t.Fatal("missing integration evidence", e.View())
		}
		if code.merge.Snapshot.Target.Branch != target || e.ValidateFormat() != nil || len(e.CodePublications) != 1 || (e.CodePublications[0].Receipt.PreparedFrom != "") != clean || (base.published == 0) != clean {
			t.Fatal("wrong delivery", e.View())
		}
	}
	finalRef := "assignment:" + runner.Snapshot().Assignment.ID
	state, err := svc.store.LoadRoom()
	if err != nil || !slices.ContainsFunc(state.Messages, func(msg RoomMessage) bool {
		return msg.Event != nil && msg.Event.Kind == "delivery_ready" && msg.Event.ResultRef == finalRef && strings.Contains(msg.Text, plan.Acceptance)
	}) {
		t.Fatal("missing frozen plan acceptance in the final Lead input", err)
	}
	scope, err = frozenBuiltinScope(ctx, facts, d, q)
	if err != nil || scope.Tasks[4].State != taskapi.Completed || scope.Tasks[4].Claimed || code.merges.Load() != 4 {
		t.Fatal("final settlement", scope, err)
	}
	cur, err = m.taskSets.Get(owner, view.ID)
	if err != nil || cur.Done != 3 || len(cur.Results) != 3 || !bytes.Equal(v2, archive(2)) {
		t.Fatal(cur, err)
	}
	ui := collaborationUIRequest{TaskSource: &in.Source, collaborationMemberRequest: collaborationMemberRequest{Caller: in.Caller, ServiceEpoch: m.epoch, RoomIdentity: *cur.Room}}
	roomView, err := m.refreshCollaborationProjection(t.Context(), ui)
	if err != nil || roomView.Progress == nil || roomView.Progress.Total != 3 || roomView.Progress.Counts["completed"] != 3 || roomView.Progress.Tasks[4].AssignmentID == "" || roomView.Progress.Tasks[4].Stage != "completed" {
		t.Fatal("Room progress", roomView.Progress, err)
	}
	picker, err := m.collaborationAttentionSummary(ui)
	if err != nil || picker.Total != 3 || picker.Completed != 3 || picker.Integration == nil || picker.Integration.Stage != "completed" {
		t.Fatal("picker", picker, picker.Integration, err)
	}
	source, err := m.conversationTasks(t.Context(), ui)
	if err != nil || source.Total != 3 || source.Counts["completed"] != 3 || len(source.Progress) != 5 || source.Progress[4].Task != final {
		t.Fatal("source", source.Total, source.Counts, err)
	}
	d.Tasks = d.Tasks[:4]
	if _, err := frozenBuiltinScope(ctx, facts, d, q); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("missing frozen node", err)
	}
}

func pauseFirstBuiltinWorker(t *testing.T, m *roomManager, q collaborationExecutionRequest) (*service, *collaboration.Runner, collaboration.Definition) {
	t.Helper()
	var svc *service
	var runner *collaboration.Runner
	waitDispatch(t, m, q, func(j collaborationJournal) bool {
		if len(j.Assignments) != 1 || j.Assignments[0].Phase != "prepared" {
			return false
		}
		m.mu.Lock()
		svc, _ = m.runtimeServiceLocked(q.RoomIdentity)
		m.mu.Unlock()
		if svc == nil {
			return false
		}
		runner = svc.collaborationExecution(j.Assignments[0].ID)
		return builtinWorkerReadyForDelivery(runner)
	})
	dispatchControl(t, m, q, "pause_dispatch", "hold-before-restart", 0)
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, _ := m.workspaceRoom(q.RoomIdentity)
	cfg, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		t.Fatal(err)
	}
	return svc, runner, cfg.Collaboration.Definition
}
