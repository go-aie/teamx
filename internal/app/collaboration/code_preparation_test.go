package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

// This task source has no lease/submission protocol. Authority is exclusive in
// the fixture and returns bounded observations; no synthetic ExpiresAt is used.
type preparationAuthority struct {
	taskapi.Authority
	task       taskapi.TaskRef
	maintained atomic.Int32
	acquired   atomic.Int32
	ended      atomic.Bool
	lost       atomic.Bool
}

func (a *preparationAuthority) observation() taskapi.AuthorityObservation {
	now := time.Now().UTC()
	responsibility := taskapi.ResponsibilityHeld
	if a.ended.Load() {
		responsibility = taskapi.ResponsibilityEnded
	}
	if a.lost.Load() {
		responsibility = taskapi.ResponsibilityLost
	}
	due := now.Add(20 * time.Second)
	if a.maintained.Load() == 0 {
		due = now
	}
	return taskapi.AuthorityObservation{Task: a.task, ClaimRef: "private-original-owner", Responsibility: responsibility, Allowed: []taskapi.AuthorityAction{taskapi.EditCode, taskapi.ReleaseResponsibility}, ObservedAt: now, ValidUntil: now.Add(50 * time.Second), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: due}}
}
func (a *preparationAuthority) Acquire(context.Context, taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	a.acquired.Add(1)
	return a.observation(), nil
}
func (a *preparationAuthority) Observe(context.Context, taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	return a.observation(), nil
}
func (a *preparationAuthority) Maintain(context.Context, taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	a.maintained.Add(1)
	return a.observation(), nil
}
func (a *preparationAuthority) Transition(_ context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	if q.Action != taskapi.ReleaseResponsibility {
		return taskapi.AuthorityObservation{}, taskapi.ErrUnsupported
	}
	a.ended.Store(true)
	return a.observation(), nil
}

type preparationFacts struct {
	d         Definition
	relations []taskapi.Relation
}

func (f *preparationFacts) ReadScope(context.Context, taskapi.Scope) (taskapi.Observation, error) {
	tasks := []taskapi.Task{{Ref: f.d.Root, Kind: "code", State: taskapi.Open, Relations: f.relations}}
	for _, ref := range f.d.Tasks[1:] {
		tasks = append(tasks, taskapi.Task{Ref: ref, Kind: "code", State: taskapi.Completed})
	}
	return taskapi.Observation{Root: f.d.Root, Tasks: tasks, ObservedAt: time.Now().UTC()}, nil
}
func (f *preparationFacts) Ready(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	return f.ReadScope(ctx, q)
}

// A real bare remote and full Git clone exercise checkout and ancestry. This
// fixture is never registered as a production provider or review service.
type preparationGit struct {
	codeapi.Repository
	t              *testing.T
	ref            codeapi.RepositoryRef
	dir, base, tip string
	writes         atomic.Int32
	inspections    atomic.Int32
	entered        chan struct{}
	release        chan struct{}
	late           bool
	badReceipt     bool
	readEntered    chan struct{}
	inspectEntered chan struct{}
	requestMu      sync.Mutex
	request        *codeapi.PrepareRequest
}

func (g *preparationGit) git(args ...string) string {
	g.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", g.dir}, args...)...)
	b, e := cmd.CombinedOutput()
	if e != nil {
		g.t.Fatalf("git %v: %s: %v", args, b, e)
	}
	return strings.TrimSpace(string(b))
}
func newPreparationGit(t *testing.T, ref codeapi.RepositoryRef) *preparationGit {
	t.Helper()
	seed, err := preparationGitSeed()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	// Copy both repositories, including objects, rather than sharing a writable
	// remote or hard-linked files. Only these copies are ever used by a test.
	if err := os.CopyFS(root, os.DirFS(preparationGitSeedRoot)); err != nil {
		t.Fatal(err)
	}
	g := &preparationGit{t: t, ref: ref, dir: filepath.Join(root, "worker"), base: seed.base, tip: seed.tip}
	g.git("remote", "set-url", "origin", filepath.Join(root, "remote.git"))
	return g
}
func (g *preparationGit) ReadBranch(ctx context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	if g.readEntered != nil {
		close(g.readEntered)
		<-ctx.Done()
		return codeapi.BranchObservation{}, ctx.Err()
	}
	return codeapi.BranchObservation{Head: codeapi.BranchHead{Branch: q, Version: codeapi.VersionRef{Repository: g.ref, ID: g.git("rev-parse", q.Name)}}, ObservedAt: time.Now().UTC()}, nil
}
func (g *preparationGit) Prepare(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	g.writes.Add(1)
	if g.git("status", "--porcelain") != "" {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	for _, v := range q.Required {
		if g.git("merge-base", q.Base.ID, v.ID) != v.ID {
			return codeapi.Preparation{}, codeapi.ErrConflict
		}
	}
	g.requestMu.Lock()
	copy := q
	g.request = &copy
	g.requestMu.Unlock()
	g.git("switch", "-c", q.Branch.Name, q.Base.ID)
	g.git("push", "origin", q.Branch.Name)
	if g.entered != nil {
		close(g.entered)
		select {
		case <-g.release:
		case <-ctx.Done():
			if !g.late {
				return codeapi.Preparation{}, ctx.Err()
			}
		}
	}
	return g.receipt(q), nil
}
func (g *preparationGit) receipt(q codeapi.PrepareRequest) codeapi.Preparation {
	base := q.Base
	if g.badReceipt {
		base.ID = "wrong"
	}
	return codeapi.Preparation{RequestID: q.RequestID, Branch: q.Branch, Base: base, Required: q.Required, ObservedAt: time.Now().UTC()}
}
func (g *preparationGit) InspectPreparation(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	g.inspections.Add(1)
	if g.inspectEntered != nil {
		close(g.inspectEntered)
		<-ctx.Done()
		return g.receipt(q), nil
	}
	g.requestMu.Lock()
	saved := g.request
	g.requestMu.Unlock()
	if saved == nil || !reflect.DeepEqual(*saved, q) || g.git("status", "--porcelain") != "" || g.git("branch", "--show-current") != q.Branch.Name || g.git("rev-parse", "HEAD") != q.Base.ID || g.git("ls-remote", "origin", "refs/heads/"+q.Branch.Name) != q.Base.ID+"\trefs/heads/"+q.Branch.Name {
		return codeapi.Preparation{}, codeapi.ErrConflict
	}
	return g.receipt(q), nil
}

type preparationHarness struct {
	r       *Runner
	g       *preparationGit
	a       *preparationAuthority
	f       *preparationFacts
	started atomic.Int32
	saves   atomic.Int32
	journal string
	fail    func(Execution) bool
}

func preparationFixture(t *testing.T) *preparationHarness {
	t.Helper()
	d, _ := codePolicyFixture()
	g := newPreparationGit(t, d.CodePolicy.Bindings.Repository.Repository)
	assignment := Assignment{ID: "assignment", Task: d.Root, Worker: identity.MemberIdentity{RoomIdentity: d.Lead.RoomIdentity, AgentID: "worker", MembershipID: "original-membership"}, PrepareID: "prepare-member", Phase: "prepared"}
	return preparationRunner(t, d, g, filepath.Join(t.TempDir(), "execution.json"), Execution{Version: 1, Assignment: assignment, StartID: "original-start", Phase: "reserved"})
}

func preparationRunner(t *testing.T, d Definition, g *preparationGit, journal string, e Execution) *preparationHarness {
	t.Helper()
	h := &preparationHarness{g: g, a: &preparationAuthority{task: d.Root}, f: &preparationFacts{d: d}, journal: journal}
	host := ExecutionHost{SharedFacts: true, Code: &CodeServices{Bindings: d.CodePolicy.Bindings, Authority: h.a, Repository: g, Directory: g.dir, BindingID: "account-generation-and-program-fingerprint"}, Save: h.save, Handoff: func(_ context.Context, e Execution) (uint64, error) {
		if e.CodePreparation == nil || e.CodePreparation.Receipt == nil || e.Baseline != g.base {
			t.Error("inaccurate handoff")
		}
		return 17, nil
	}, Start: func(context.Context) error {
		h.started.Add(1)
		if !h.r.Admitted() {
			t.Error("model start before admission")
		}
		return nil
	}, Settle: func(context.Context) error { return nil }}
	var err error
	h.r, err = newRunner(d, e, h.f, nil, nil, host)
	if err != nil {
		t.Fatal(err)
	}
	h.cleanup(t)
	return h
}

func (h *preparationHarness) save(e Execution) error {
	h.saves.Add(1)
	if h.fail != nil && h.fail(e) {
		return errors.New("injected save failure")
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return os.WriteFile(h.journal, b, 0600)
}

func (h *preparationHarness) cleanup(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = h.r.Control(ctx, "cleanup-pause", "pause", 0)
		if err := h.r.Close(ctx); err != nil {
			t.Error(err)
		}
	})
}
func awaitPreparation(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("preparation did not reach checkpoint")
	}
}
func TestCodePreparationAccurateGitAndBaseline(t *testing.T) {
	h := preparationFixture(t)
	if err := h.r.Begin(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if e.Baseline != h.g.base || e.Baseline == h.g.tip || e.HandoffSeq != 17 || h.started.Load() != 1 || !h.r.Admitted() || !e.ExpiresAt.IsZero() {
		t.Fatalf("inaccurate preparation: %+v", e.View())
	}
	if _, err := os.Stat(filepath.Join(h.g.dir, "tip-only.txt")); !os.IsNotExist(err) {
		t.Fatal("newer clone file retained", err)
	}
	b, _ := json.Marshal(e.View())
	for _, private := range []string{h.g.dir, "private-original-owner", "account-generation-and-program-fingerprint"} {
		if strings.Contains(string(b), private) {
			t.Fatal("private preparation evidence leaked")
		}
	}
	if err := h.r.Control(context.Background(), "pause", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Control(context.Background(), "continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	if h.r.Snapshot().Baseline != h.g.base || h.g.writes.Load() != 1 || h.g.inspections.Load() != 1 || h.started.Load() != 2 || h.a.acquired.Load() != 1 {
		t.Fatal("resume rewrote baseline or repeated a write")
	}
}
func TestCodeIsolatedTurnRequiresContinuation(t *testing.T) {
	h := preparationFixture(t)
	ctx := t.Context()
	continued := 0
	h.r.host.Continue = func(context.Context) error {
		continued++
		if !h.r.Admitted() {
			t.Error("manual continuation before admission")
		}
		return nil
	}
	if err := h.r.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	h.r.TurnIsolated(1, "original-work")
	if v := h.r.Snapshot(); !v.SettledPause() || v.CanArchive() || v.WorkID != "original-work" || h.r.Admitted() || continued != 0 {
		t.Fatal(v.View())
	}
	if err := h.r.Control(ctx, "manual", "continue", 0); err != nil {
		t.Fatal(err)
	}
	if v := h.r.Snapshot(); v.Paused || v.LocalSettled || v.WorkID != "original-work" || continued != 1 || h.started.Load() != 1 || h.g.writes.Load() != 1 || h.a.acquired.Load() != 1 {
		t.Fatal(v.View())
	}
}

func TestCodePreparationMaintainsAuthorityWithoutHoldingLocks(t *testing.T) {
	h := preparationFixture(t)
	h.g.entered = make(chan struct{})
	h.g.release = make(chan struct{})
	result := make(chan error, 1)
	go func() { result <- h.r.Begin(context.Background()) }()
	awaitPreparation(t, h.g.entered)
	before := h.r.Snapshot()
	deadline := time.After(4 * time.Second)
	for h.a.maintained.Load() == 0 {
		select {
		case <-deadline:
			t.Fatal("maintenance blocked by preparation")
		case <-time.After(10 * time.Millisecond):
		}
	}
	after := h.r.Snapshot()
	// Maintenance refreshes the same grant without invalidating business input.
	// Its actual evidence, durable intent and closed preparation admission matter.
	if after.Revision != before.Revision || !after.Authority.ObservedAt.After(before.Authority.ObservedAt) ||
		!after.Authority.Maintenance.DueAt.After(before.Authority.Maintenance.DueAt) || after.Authority.ClaimRef != before.Authority.ClaimRef ||
		after.PendingID != "" || h.r.Admitted() {
		t.Fatal("preparation overwrote maintenance or opened admission")
	}
	close(h.g.release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	final := h.r.Snapshot()
	if final.Authority.Maintenance.DueAt.Before(after.Authority.Maintenance.DueAt) || final.CodePreparation.Receipt == nil || h.started.Load() != 1 {
		t.Fatal("lost concurrent authority update")
	}
}
func TestCodePreparationPauseAndStopRejectLateSuccess(t *testing.T) {
	for _, action := range []string{"pause", "stop"} {
		t.Run(action, func(t *testing.T) {
			h := preparationFixture(t)
			h.g.entered = make(chan struct{})
			h.g.late = true
			result := make(chan error, 1)
			go func() { result <- h.r.Begin(context.Background()) }()
			awaitPreparation(t, h.g.entered)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var err error
			if action == "pause" {
				err = h.r.Control(ctx, "pause-during-prepare", "pause", 0)
			} else {
				err = h.r.Stop(ctx, "stop-during-prepare")
			}
			if err != nil {
				t.Fatal("control could not cancel and join preparation", err)
			}
			if err = <-result; err == nil {
				t.Fatal("late success admitted")
			}
			e := h.r.Snapshot()
			if h.started.Load() != 0 || h.r.Admitted() || !e.LocalSettled || h.g.writes.Load() != 1 {
				t.Fatal("cancelled preparation started or lost ownership")
			}
			if action == "pause" {
				if err = h.r.Control(ctx, "resume", "continue", 0); err != nil {
					t.Fatal(err)
				}
				if h.g.writes.Load() != 1 || h.started.Load() != 1 {
					t.Fatal("recovery replayed preparation")
				}
			}
		})
	}
}
func TestCodePreparationPersistenceFailureRecoversOriginalIntent(t *testing.T) {
	h := preparationFixture(t)
	var fail atomic.Bool
	fail.Store(true)
	h.fail = func(e Execution) bool {
		return e.CodePreparation != nil && e.CodePreparation.Receipt != nil && fail.CompareAndSwap(true, false)
	}
	if err := h.r.Begin(context.Background()); err == nil {
		t.Fatal("receipt persistence failure admitted")
	}
	if h.started.Load() != 0 {
		t.Fatal("model started")
	}
	b, err := os.ReadFile(h.journal)
	if err != nil {
		t.Fatal(err)
	}
	var saved Execution
	if err = json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.CodePreparation == nil {
		t.Fatal("intent was not durable")
	}
	old := h.r
	old.cancel()
	<-old.done
	<-old.refreshDone
	h.r, err = newRunner(old.definition, saved, h.f, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.r.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.r.Admitted() || h.started.Load() != 0 || h.g.inspections.Load() != 1 || h.g.writes.Load() != 1 {
		t.Fatal("recovery replayed write or model")
	}
	if err = h.r.Control(context.Background(), "continue-restored", "continue", 0); err != nil {
		t.Fatal(err)
	}
	if h.started.Load() != 1 || h.a.acquired.Load() != 1 || h.r.Snapshot().Baseline != h.g.base {
		t.Fatal("recovery substituted responsibility or base")
	}
}
func TestCodePreparationFailuresDoNotStartModel(t *testing.T) {
	for _, mode := range []string{"dirty", "receipt", "binding", "save-intent", "authority-lost", "scope-changed"} {
		t.Run(mode, func(t *testing.T) {
			h := preparationFixture(t)
			switch mode {
			case "dirty":
				if err := os.WriteFile(filepath.Join(h.g.dir, "keep.txt"), []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			case "receipt":
				h.g.badReceipt = true
			case "binding":
				h.r.host.Code.BindingID = ""
			case "save-intent":
				h.fail = func(e Execution) bool { return e.CodePreparation != nil }
			case "authority-lost", "scope-changed":
				h.g.entered = make(chan struct{})
				h.g.release = make(chan struct{})
			}
			result := make(chan error, 1)
			go func() { result <- h.r.Begin(context.Background()) }()
			if mode == "authority-lost" || mode == "scope-changed" {
				awaitPreparation(t, h.g.entered)
				if mode == "authority-lost" {
					h.a.lost.Store(true)
				} else {
					h.r.RefreshObservation(context.Background(), taskapi.Observation{}, taskapi.ErrUnavailable)
				}
				close(h.g.release)
			}
			if err := <-result; err == nil {
				t.Fatal("invalid preparation admitted")
			}
			if h.started.Load() != 0 || h.r.Admitted() || h.r.Snapshot().Baseline != "" {
				t.Fatal("failure froze baseline or admitted model")
			}
			if mode == "save-intent" && h.g.writes.Load() != 0 {
				t.Fatal("write without durable intent")
			}
			if mode == "dirty" {
				if b, _ := os.ReadFile(filepath.Join(h.g.dir, "keep.txt")); string(b) != "keep" {
					t.Fatal("dirty data destroyed")
				}
			}
			// Retain failed responsibility on cleanup; no release protocol is invented.
			h.a.lost.Store(false)
			h.fail = nil
		})
	}
}

// These fixtures exercise the direct dependency contract of an ordinary
// worker. Final dispatch additionally requires the full execution journal.
func (h *preparationHarness) ordinaryDependency(id string) taskapi.TaskRef {
	dep := h.r.definition.Root
	dep.NativeID = id
	h.r.definition.Integration.NativeID = "final"
	h.r.definition.Tasks = append(h.r.definition.Tasks, dep, h.r.definition.Integration)
	h.f.d = h.r.definition
	h.f.relations = []taskapi.Relation{{Kind: "blocked_by", Target: &dep, State: taskapi.Completed}}
	return dep
}

func TestCodePreparationRequiresActualMergedDependency(t *testing.T) {
	for _, integrated := range []bool{false, true} {
		t.Run(map[bool]string{false: "object-exists-only", true: "merged-result-integrated"}[integrated], func(t *testing.T) {
			h := preparationFixture(t)
			dep := h.ordinaryDependency("dependency")
			delivery := taskapi.DependencyVersion{Task: dep, Commit: h.g.base}
			h.r.record.Dependencies = []taskapi.DependencyVersion{delivery}
			review := h.r.definition.CodePolicy.Bindings.Review
			h.r.host.Code.Dependencies = []CodeDependency{{Delivery: delivery, Result: codeapi.VersionRef{Repository: h.g.ref, ID: h.g.tip}, Review: codeapi.ReviewRef{Provider: review.Provider, Instance: review.Instance, Scope: review.Scope, Repository: review.Repository, NativeID: "dependency-review"}}}
			if integrated {
				h.g.git("branch", "-f", "epics/unique", h.g.tip)
				h.g.base = h.g.tip
			}
			err := h.r.Begin(context.Background())
			if integrated {
				if err != nil || h.started.Load() != 1 || h.r.Snapshot().CodePreparation.Request.Required[0].ID != h.g.tip {
					t.Fatal("merged dependency not prepared", err)
				}
			} else if err == nil || h.started.Load() != 0 || h.r.Snapshot().Baseline != "" {
				t.Fatal("existing unintegrated object admitted", err)
			}
		})
	}
}

func TestCodePreparationReadCannotOverwriteNewerAuthority(t *testing.T) {
	h := preparationFixture(t)
	newer := h.a.observation()
	older := newer
	older.ObservedAt = older.ObservedAt.Add(-time.Second)
	older.ValidUntil = older.ValidUntil.Add(-time.Second)
	h.r.mu.Lock()
	h.r.record.Authority = &newer
	h.r.record.Claim = newer.ClaimRef
	err := h.r.acceptAuthority(older)
	actual := h.r.record.Authority
	h.r.mu.Unlock()
	if err != nil || !actual.ObservedAt.Equal(newer.ObservedAt) || !actual.ValidUntil.Equal(newer.ValidUntil) {
		t.Fatal("late read discarded maintenance grant", err)
	}
}

func TestCodePreparationCancelledBeforeIntentCanContinueSameOwner(t *testing.T) {
	h := preparationFixture(t)
	h.g.readEntered = make(chan struct{})
	result := make(chan error, 1)
	go func() { result <- h.r.Begin(context.Background()) }()
	awaitPreparation(t, h.g.readEntered)
	if err := h.r.Control(context.Background(), "pause-before-intent", "pause", 0); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil {
		t.Fatal("cancelled branch read succeeded")
	}
	if h.r.Snapshot().CodePreparation != nil || h.g.writes.Load() != 0 {
		t.Fatal("cancelled read created a preparation")
	}
	h.g.readEntered = nil
	h.r.host.CheckStart = func(id string) error {
		if id != "continue-original-owner" {
			t.Fatalf("resume lost control operation %q", id)
		}
		return nil
	}
	if err := h.r.Control(context.Background(), "continue-original-owner", "continue", 0); err != nil {
		t.Fatal(err)
	}
	if h.a.acquired.Load() != 1 || h.g.writes.Load() != 1 || h.started.Load() != 1 {
		t.Fatal("continue reacquired responsibility or failed to prepare")
	}
}
func TestCodePreparationPauseCancelsRecoveryInspection(t *testing.T) {
	h := preparationFixture(t)
	if err := h.r.Begin(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Control(context.Background(), "pause-before-inspection", "pause", 0); err != nil {
		t.Fatal(err)
	}
	h.g.inspectEntered = make(chan struct{})
	result := make(chan error, 1)
	go func() { result <- h.r.Control(context.Background(), "continue-inspection", "continue", 0) }()
	awaitPreparation(t, h.g.inspectEntered)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.r.Control(ctx, "superseding-pause", "pause", 0); err != nil {
		t.Fatal("pause blocked by recovery I/O", err)
	}
	if err := <-result; err == nil {
		t.Fatal("superseded continue succeeded")
	}
	h.g.inspectEntered = nil
	if h.started.Load() != 1 || h.r.Admitted() || !h.r.Snapshot().Paused {
		t.Fatal("recovery bypassed later pause")
	}
	if err := h.r.Control(ctx, "continue-inspection", "continue", 0); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("cancelled control ID resumed work", err)
	}
	if err := h.r.Control(ctx, "new-continue", "continue", 0); err != nil {
		t.Fatal(err)
	}
	if h.started.Load() != 2 || h.g.writes.Load() != 1 {
		t.Fatal("inspection recovery repeated preparation")
	}
}

func TestCodePreparationRecoveryRejectsChangedHostEvidence(t *testing.T) {
	for _, change := range []string{"program-binding", "directory", "membership", "repository"} {
		t.Run(change, func(t *testing.T) {
			h := preparationFixture(t)
			if err := h.r.Begin(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := h.r.Control(context.Background(), "pause-for-recovery", "pause", 0); err != nil {
				t.Fatal(err)
			}
			switch change {
			case "program-binding":
				h.r.host.Code.BindingID = "replaced-program-or-account"
			case "directory":
				h.r.host.Code.Directory = t.TempDir()
			case "membership":
				h.r.mu.Lock()
				h.r.record.CodePreparation.Assignment.Worker.MembershipID = "other-membership"
				h.r.mu.Unlock()
			case "repository":
				h.r.mu.Lock()
				h.r.record.CodePreparation.Request.Base.Repository.RepositoryID = "other-repository"
				h.r.mu.Unlock()
			}
			if err := h.r.Recover(context.Background()); err == nil {
				t.Fatal("changed original evidence recovered")
			}
			if h.g.writes.Load() != 1 || h.started.Load() != 1 || h.r.Admitted() {
				t.Fatal("changed evidence replayed work")
			}
		})
	}
}

type observingAuthority struct {
	taskapi.Authority
	check func(string)
}

func (a observingAuthority) Acquire(ctx context.Context, q taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	a.check("acquire")
	return a.Authority.Acquire(ctx, q)
}

func (a observingAuthority) Maintain(ctx context.Context, q taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	a.check("maintain")
	return a.Authority.Maintain(ctx, q)
}

func TestLiveCodeAuthorityProgress(t *testing.T) {
	h := preparationFixture(t)
	r := h.r
	r.host.Code.Authority = observingAuthority{h.a, func(action string) {
		// Maintenance holds Runner.mu. Read the same durable record as Room progress.
		raw, err := os.ReadFile(h.journal)
		var e Execution
		if err != nil || json.Unmarshal(raw, &e) != nil || e.PendingAction != action || e.PendingID == "" {
			t.Errorf("missing %s intent: %v", action, err)
			return
		}
		scope, _ := h.f.ReadScope(t.Context(), taskapi.Scope{})
		check := func(s Execution, unknown bool) {
			t.Helper()
			n := s.CodeReviewNext(r.definition, time.Now())
			if (n != nil && n.Action == "reconcile") != unknown {
				t.Errorf("%s unknown=%v next=%+v", action, unknown, n)
			}
			in := ProgressInput{Now: time.Now(), Definition: r.definition, Scope: scope, ReadyAt: scope.ObservedAt, Assignments: []Assignment{e.Assignment}, Executions: []Execution{s}}
			for _, p := range ProjectProgress(in).Tasks {
				if p.Task == e.Assignment.Task {
					renewal := s.PendingAction == "maintain"
					if hasProgressReason(p, "write_outcome_unknown") != (unknown && !renewal) || hasProgressReason(p, "authority_renewal_unconfirmed") != (unknown && renewal) {
						t.Errorf("%s unknown=%v progress=%+v", action, unknown, p.Next)
					}
					return
				}
			}
			t.Error("missing task")
		}
		live := r.ForDisplay(e)
		check(live, false)
		check(cloneExecution(live), true)
		for _, change := range []func(*Execution){
			func(s *Execution) { s.Revision++ },
			func(s *Execution) { s.PendingID += "-other" },
			func(s *Execution) { s.PendingAction = "release" },
			func(s *Execution) { s.Paused = true },
		} {
			stale := e
			change(&stale)
			check(r.ForDisplay(stale), true)
		}
	}}
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.maintainCode(t.Context())
	if h.a.acquired.Load() != 1 || h.a.maintained.Load() != 1 || r.Snapshot().PendingID != "" {
		t.Fatal("expected one acquisition and one settled maintenance")
	}
}

type unavailablePreparation struct {
	codeapi.Repository
	always bool
}

func (p unavailablePreparation) Prepare(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	if _, err := p.Repository.Prepare(ctx, q); err != nil {
		return codeapi.Preparation{}, err
	}
	return codeapi.Preparation{}, codeapi.ErrUnavailable
}

func (p unavailablePreparation) InspectPreparation(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	v, err := p.Repository.InspectPreparation(ctx, q)
	if p.always {
		return codeapi.Preparation{}, codeapi.ErrUnavailable
	}
	return v, err
}

func TestCodePreparationLostReadAfterWrite(t *testing.T) {
	for _, always := range []bool{false, true} {
		h := preparationFixture(t)
		h.r.host.Code.Repository = unavailablePreparation{h.g, always}
		err := h.r.Begin(context.Background())
		e := h.r.Snapshot()
		if h.g.writes.Load() != 1 || h.g.inspections.Load() != 1 {
			t.Fatalf("writes=%d inspections=%d err=%v", h.g.writes.Load(), h.g.inspections.Load(), err)
		}
		if always {
			if !errors.Is(err, codeapi.ErrUnavailable) || e.RecoveryFailure == nil || e.RecoveryFailure.Stage != "preparation" || e.CodePreparation.State != "unknown" || !e.PreparationBlocked() || h.started.Load() != 0 {
				t.Fatalf("unresolved: %v %+v", err, e.View())
			}
			h.r.host.Code.Repository = h.g
			if err := h.r.Control(t.Context(), "verify-original", "continue", 0); err != nil {
				t.Fatal(err)
			}
			if h.a.acquired.Load() != 1 || h.started.Load() != 1 || h.g.writes.Load() != 1 || h.r.Snapshot().RecoveryFailure != nil {
				t.Fatal("continue did not reuse original preparation and responsibility")
			}
		} else if err != nil || h.started.Load() != 1 || e.HandoffSeq != 17 || e.RecoveryFailure != nil {
			t.Fatalf("recovered: %v %+v", err, e.View())
		}
	}
}
