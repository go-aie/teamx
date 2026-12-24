package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Facades retain frozen host identities, never an admitted SelectionAccess.
// Every method rejoins the existing account/process/HTTP Call owner.
type collaborationCodeAuthority struct{ tasks *collaborationTaskBinding }

func collaborationAuthorityCall[T any](ctx context.Context, b *collaborationTaskBinding, fn func(context.Context, taskapi.Authority) (T, error)) (value T, err error) {
	err = b.call(ctx, func(ctx context.Context, access platforms.SelectionAccess) error {
		if b.source.Authority == nil {
			return taskapi.ErrUnsupported
		}
		a, e := b.source.Authority(access, b.definition.Root, b.private)
		if e != nil {
			return e
		}
		value, e = fn(ctx, a)
		return e
	})
	return
}

type collaborationCodeReviews struct {
	tasks      *collaborationTaskBinding
	account    registry.Account
	bindings   codeapi.Bindings
	assignment string
	source     platforms.CodeReviewSource
}

func collaborationReviewCall[T any](ctx context.Context, b *collaborationCodeReviews, fn func(context.Context, codeapi.Reviews) (T, error)) (value T, err error) {
	err = b.tasks.m.collaborationAccountCall(ctx, b.tasks.definition.Lead.RoomIdentity, b.account, 45*time.Second, func(ctx context.Context, access platforms.SelectionAccess) error {
		if b.tasks.local != nil {
			r, e := b.source.Independent.Bind(access, b.bindings.Repository, b.bindings.Review, collaborationCodeOperations{b.tasks.m, b.tasks.definition.Lead.RoomIdentity, b.assignment})
			if e != nil {
				return e
			}
			value, e = fn(ctx, r)
			return e
		}
		e, err := b.tasks.m.loadCollaborationExecution(b.tasks.definition.Lead.RoomIdentity, b.assignment)
		if err != nil || e.Claim == "" {
			return errors.Join(taskapi.ErrOutcomeUnknown, err)
		}
		r, err := b.source.Bind(access, b.bindings, e.Assignment.Task, e.Claim, b.tasks.private)
		if err != nil {
			return err
		}
		value, err = fn(ctx, r)
		return err
	})
	return
}

type collaborationCodeRepository struct {
	tasks    *collaborationTaskBinding
	resolved projectPlatformResolution
	binding  codeapi.RepositoryBinding
	source   platforms.CodeRepositorySource
}

func collaborationRepositoryCall[T any](ctx context.Context, b *collaborationCodeRepository, fn func(context.Context, codeapi.Repository) (T, error)) (value T, err error) {
	m := b.tasks.m
	err = m.collaborationAccountCall(ctx, b.tasks.definition.Lead.RoomIdentity, b.resolved.account, 5*time.Minute, func(ctx context.Context, _ platforms.SelectionAccess) error {
		app, ok := m.platformCatalog.WorkspaceApplication(b.binding.Repository.Provider)
		if !ok {
			return codeapi.ErrUnsupported
		}
		run := runPreparation
		if app.Isolated {
			run = runIsolatedPreparation
		}
		if m.workspaceRun != nil {
			run = m.workspaceRun
		}
		// The enclosing Call owns the whole operation, including every program
		// verification and native subprocess in the original Workspace bridge.
		r, err := b.source.Bind(m.workspaceHost(b.resolved, run), b.binding)
		if err != nil {
			return err
		}
		value, err = fn(ctx, r)
		return err
	})
	return
}

// Called under manager.mu before its first managed code execution. Restore
// every persisted Room's unresolved targets, including unassembled runners.
func (m *roomManager) restoreCodeMergesLocked() error {
	if m.codeMergesRestored {
		return nil
	}
	var all []collaboration.Execution
	for _, room := range m.index.Rooms {
		paths, err := filepath.Glob(filepath.Join(m.roomDir(room.RoomID), "collaboration", "executions", "*.json"))
		if err != nil {
			return err
		}
		for _, path := range paths {
			assignment := filepath.Base(path)
			assignment = assignment[:len(assignment)-len(".json")]
			e, err := m.loadCollaborationExecution(room.RoomIdentity, assignment)
			if err != nil {
				return err
			}
			all = append(all, e)
		}
	}
	if err := m.codeMerges.Restore(all); err != nil {
		return err
	}
	m.codeMergesRestored = true
	return nil
}

// The original execution host resolves all three frozen bindings and supplies
// the complete workflow; startup admission separately verifies the same gates.
func (m *roomManager) assembleCollaborationCode(ctx context.Context, c managedRoomConfig, selected collaborationMemberRecord, e collaboration.Execution, tasks *collaborationTaskBinding) (*collaboration.CodeServices, error) {
	p := tasks.definition.CodePolicy
	if p == nil || c.Workspace == nil || c.Workspace.Binding == nil {
		return nil, codeapi.ErrUnsupported
	}
	b := p.Bindings
	reviews, ok := m.platformCatalog.CodeReviews(b.Review.Provider)
	if !ok {
		return nil, codeapi.ErrUnsupported
	}
	m.mu.Lock()
	checkSpace := func(a codeapi.AccessRef) bool {
		return m.config.access != nil && a.SpaceID == m.config.access.space.SpaceID && a.PlatformID != "" && a.PlatformVersion > 0
	}
	if tasks.local == nil && !checkSpace(b.Task.Access) || !checkSpace(b.Repository.Access) || !checkSpace(b.Review.Access) {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	reviewAccount, _, err := m.resolvePlatformAccountLocked(c.RoomIdentity, b.Review.Access.PlatformID, b.Review.Provider, true)
	var repository *collaborationCodeRepository
	if err == nil {
		repository, err = m.resolveCodeRepositoryLocked(c, tasks)
	}
	if err == nil {
		err = m.restoreCodeMergesLocked()
	}
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	resolved := repository.resolved
	if reviewAccount.PlatformVersion != b.Review.Access.PlatformVersion || tasks.definition.ManagedCommit && !repository.source.ManagedCommit {
		return nil, ErrConflict
	}
	var authority taskapi.Authority = &collaborationCodeAuthority{tasks}
	if tasks.local != nil {
		v, e := builtinVersion(tasks.definition.Root, p)
		if e != nil || v.Owner.Space != b.Repository.Access.SpaceID || selected.Worker.RoomIdentity != c.RoomIdentity {
			return nil, ErrIdentity
		}
		target := p.Epic
		if selected.Task == tasks.definition.Integration {
			target = p.Target
		}
		authority = tasks.local.Authority(selected.Task, localtasks.Holder{Assignment: selected.ID, Worker: selected.Worker}, b.Review, target)
	} else if tasks.account.PlatformID != b.Task.Access.PlatformID || tasks.account.PlatformVersion != b.Task.Access.PlatformVersion || tasks.account.Identity.Provider != b.Task.Provider || tasks.account.Identity.Instance != b.Task.Instance {
		return nil, ErrConflict
	}
	var closure codeapi.ClosureGates
	err = m.collaborationAccountCall(ctx, c.RoomIdentity, reviewAccount, 45*time.Second, func(ctx context.Context, access platforms.SelectionAccess) error {
		if err := reviews.Validate(b.Review, access.Account); err != nil {
			return err
		}
		var err error
		closure, err = reviewClosure(ctx, access, p, reviews, tasks.source, tasks.local != nil)
		if err != nil {
			return err
		}
		return closure.Check()
	})
	if err != nil {
		return nil, err
	}
	// Resolve code dependencies from the same current source scope and original
	// local success/settlement receipts. Native completed alone never unlocks.
	scope, err := tasks.ReadScope(ctx, taskapi.Scope{Root: tasks.definition.Root, Limit: collaboration.MaxTasks})
	if err != nil {
		return nil, err
	}
	var task *taskapi.Task
	for i := range scope.Tasks {
		if scope.Tasks[i].Ref == selected.Task {
			task = &scope.Tasks[i]
		}
	}
	if task == nil {
		return nil, taskapi.ErrInvalidResponse
	}
	readExecutions := func(ctx context.Context) ([]collaboration.Execution, error) {
		return m.readCodeExecutions(ctx, c.RoomIdentity)
	}
	executions, err := readExecutions(ctx)
	if err != nil {
		return nil, err
	}
	dependencies, err := collaboration.CompletedCodeDependencies(tasks.definition, *task, scope, executions)
	if err != nil {
		return nil, err
	}
	var encoded []byte
	if tasks.local != nil {
		encoded, _ = json.Marshal(struct {
			Protocol           int
			Publication        *collaboration.TaskPublication
			Bindings           codeapi.Bindings
			Repository, Review registry.Account
		}{p.Version, p.Publication, b, resolved.account, reviewAccount})
	} else {
		// Existing Scion receipts depend on this exact field order.
		encoded, _ = json.Marshal(struct {
			Bindings                 codeapi.Bindings
			Task, Repository, Review registry.Account
		}{b, tasks.account, resolved.account, reviewAccount})
	}
	sum := sha256.Sum256(encoded)
	bindingID := hex.EncodeToString(sum[:])
	if e.CodePreparation != nil && (e.CodePreparation.BindingID != bindingID || !reflect.DeepEqual(e.CodePreparation.Bindings, b)) {
		return nil, ErrConflict
	}
	return &collaboration.CodeServices{Directory: resolveMemberWorkspace(m.roomDir(c.RoomID), *c.Workspace, selected.Member).Directory, BindingID: bindingID,
		PreparedIntegration: tasks.local != nil && selected.Task == tasks.definition.Integration && selected.Task.NativeID == localtasks.IntegrationID,
		ReadExecutions:      readExecutions, Dependencies: dependencies, Bindings: b, Facts: tasks, Authority: authority,
		Repository: repository, Reviews: &collaborationCodeReviews{tasks: tasks, account: reviewAccount, bindings: b, assignment: selected.ID, source: reviews},
		Closure: closure, MergeCommit: reviews.MergeCommit, Merges: &m.codeMerges, ManagedWrites: true}, nil
}

func (b *collaborationCodeAuthority) Acquire(ctx context.Context, q taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	return collaborationAuthorityCall(ctx, b.tasks, func(ctx context.Context, a taskapi.Authority) (taskapi.AuthorityObservation, error) {
		return a.Acquire(ctx, q)
	})
}

func (b *collaborationCodeAuthority) Observe(ctx context.Context, q taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	return collaborationAuthorityCall(ctx, b.tasks, func(ctx context.Context, a taskapi.Authority) (taskapi.AuthorityObservation, error) {
		return a.Observe(ctx, q)
	})
}

func (b *collaborationCodeAuthority) Maintain(ctx context.Context, q taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	return collaborationAuthorityCall(ctx, b.tasks, func(ctx context.Context, a taskapi.Authority) (taskapi.AuthorityObservation, error) {
		return a.Maintain(ctx, q)
	})
}

func (b *collaborationCodeAuthority) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	return collaborationAuthorityCall(ctx, b.tasks, func(ctx context.Context, a taskapi.Authority) (taskapi.AuthorityObservation, error) {
		return a.Transition(ctx, q)
	})
}

func (b *collaborationCodeAuthority) InspectTransition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	return collaborationAuthorityCall(ctx, b.tasks, func(ctx context.Context, a taskapi.Authority) (taskapi.AuthorityObservation, error) {
		return a.InspectTransition(ctx, q)
	})
}

func (b *collaborationCodeAuthority) BeginCompletion(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionStart, error) {
	return collaborationAuthorityCall(ctx, b.tasks, func(ctx context.Context, a taskapi.Authority) (taskapi.CompletionStart, error) {
		return taskapi.BeginCompletion(ctx, a, q)
	})
}

func (b *collaborationCodeAuthority) Complete(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	return collaborationAuthorityCall(ctx, b.tasks, func(ctx context.Context, a taskapi.Authority) (taskapi.CompletionObservation, error) {
		return a.Complete(ctx, q)
	})
}

func (b *collaborationCodeAuthority) InspectCompletion(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	return collaborationAuthorityCall(ctx, b.tasks, func(ctx context.Context, a taskapi.Authority) (taskapi.CompletionObservation, error) {
		return a.InspectCompletion(ctx, q)
	})
}

func (b *collaborationCodeReviews) Create(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	return collaborationReviewCall(ctx, b, func(ctx context.Context, a codeapi.Reviews) (codeapi.ReviewSnapshot, error) { return a.Create(ctx, q) })
}

func (b *collaborationCodeReviews) Update(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	return collaborationReviewCall(ctx, b, func(ctx context.Context, a codeapi.Reviews) (codeapi.ReviewSnapshot, error) { return a.Update(ctx, q) })
}

func (b *collaborationCodeReviews) InspectWrite(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	return collaborationReviewCall(ctx, b, func(ctx context.Context, a codeapi.Reviews) (codeapi.ReviewSnapshot, error) {
		return a.InspectWrite(ctx, q)
	})
}

func (b *collaborationCodeReviews) Read(ctx context.Context, q codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	return collaborationReviewCall(ctx, b, func(ctx context.Context, a codeapi.Reviews) (codeapi.ReviewObservation, error) { return a.Read(ctx, q) })
}

func (b *collaborationCodeReviews) ReadCandidate(ctx context.Context, ref codeapi.ReviewRef, source codeapi.BranchRef) (codeapi.ReviewCandidate, error) {
	return collaborationReviewCall(ctx, b, func(ctx context.Context, a codeapi.Reviews) (codeapi.ReviewCandidate, error) {
		reader, ok := a.(codeapi.CandidateReader)
		if !ok {
			return codeapi.ReviewCandidate{}, codeapi.ErrUnsupported
		}
		return reader.ReadCandidate(ctx, ref, source)
	})
}

func (b *collaborationCodeReviews) Merge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	return collaborationReviewCall(ctx, b, func(ctx context.Context, a codeapi.Reviews) (codeapi.MergeResult, error) { return a.Merge(ctx, q) })
}

func (b *collaborationCodeReviews) InspectMerge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	return collaborationReviewCall(ctx, b, func(ctx context.Context, a codeapi.Reviews) (codeapi.MergeResult, error) {
		return a.InspectMerge(ctx, q)
	})
}

func (b *collaborationCodeRepository) Prepare(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.Preparation, error) { return a.Prepare(ctx, q) })
}

func (b *collaborationCodeRepository) InspectPreparation(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.Preparation, error) {
		return a.InspectPreparation(ctx, q)
	})
}

func (b *collaborationCodeRepository) Publish(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.Publication, error) { return a.Publish(ctx, q) })
}

func (b *collaborationCodeRepository) InspectPublication(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.Publication, error) {
		return a.InspectPublication(ctx, q)
	})
}

func (b *collaborationCodeRepository) ReadBranch(ctx context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.BranchObservation, error) {
		return a.ReadBranch(ctx, q)
	})
}

func (b *collaborationCodeRepository) InspectVersion(ctx context.Context, q codeapi.VersionRef) (codeapi.VersionObservation, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.VersionObservation, error) {
		return a.InspectVersion(ctx, q)
	})
}

func (b *collaborationCodeRepository) Contains(ctx context.Context, q codeapi.ContainmentRequest) (codeapi.Containment, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.Containment, error) {
		return a.Contains(ctx, q)
	})
}

func (b *collaborationCodeRepository) InspectWorkspace(ctx context.Context, q codeapi.PrepareRequest) (codeapi.VersionObservation, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.VersionObservation, error) {
		i, ok := a.(codeapi.WorkspaceInspector)
		if !ok {
			return codeapi.VersionObservation{}, codeapi.ErrUnsupported
		}
		return i.InspectWorkspace(ctx, q)
	})
}

var _ taskapi.Authority = (*collaborationCodeAuthority)(nil)
var _ codeapi.Repository = (*collaborationCodeRepository)(nil)
var _ codeapi.Reviews = (*collaborationCodeReviews)(nil)

func (m *roomManager) readCodeExecutions(ctx context.Context, id RoomIdentity) ([]collaboration.Execution, error) {
	journal, err := m.loadCollaborationJournal(id)
	if err != nil {
		return nil, err
	}
	var executions []collaboration.Execution
	for _, assignment := range journal.Assignments {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		v, err := m.loadCollaborationExecution(id, assignment.ID)
		if errors.Is(err, os.ErrNotExist) {
			// A later reservation must shadow earlier successful executions.
			executions = append(executions, collaboration.Execution{Assignment: assignment.Assignment})
			continue
		}
		if err != nil {
			return nil, err
		}
		if v.Assignment.Task != assignment.Task || v.Assignment.Worker != assignment.Worker {
			return nil, ErrIdentity
		}
		executions = append(executions, v)
	}
	return executions, nil
}

func (b *collaborationCodeRepository) Changes(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Changes, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (codeapi.Changes, error) {
		repo, ok := a.(codeapi.Committer)
		if !ok {
			return codeapi.Changes{}, codeapi.ErrUnsupported
		}
		return repo.Changes(ctx, q)
	})
}
func (b *collaborationCodeRepository) Commit(ctx context.Context, q codeapi.CommitRequest) (string, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (string, error) {
		repo, ok := a.(codeapi.Committer)
		if !ok {
			return "", codeapi.ErrUnsupported
		}
		return repo.Commit(ctx, q)
	})
}
func (b *collaborationCodeRepository) InspectCommit(ctx context.Context, q codeapi.CommitRequest) (string, error) {
	return collaborationRepositoryCall(ctx, b, func(ctx context.Context, a codeapi.Repository) (string, error) {
		repo, ok := a.(codeapi.Committer)
		if !ok {
			return "", codeapi.ErrUnsupported
		}
		return repo.InspectCommit(ctx, q)
	})
}

func (m *roomManager) resolveCodeRepositoryLocked(c managedRoomConfig, tasks *collaborationTaskBinding) (*collaborationCodeRepository, error) {
	d := tasks.definition
	b := d.CodePolicy.Bindings.Repository
	source, ok := m.platformCatalog.CodeRepository(b.Repository.Provider)
	if !ok || source.Bind == nil || !m.collaborationProviderAvailable(b.Repository.Provider) {
		return nil, codeapi.ErrUnsupported
	}
	if c.RoomIdentity != d.Lead.RoomIdentity || c.Workspace == nil || b.Access.SpaceID != m.collaborationSpaceID() || !m.matchesCollaborationWorkspace(d, *c.Workspace) {
		return nil, ErrConflict
	}
	r, err := m.resolveWorkspacePlatformLocked(c.RoomIdentity, *c.Workspace)
	if err != nil {
		return nil, err
	}
	if r.account.PlatformID != b.Access.PlatformID || r.account.PlatformVersion != b.Access.PlatformVersion || r.account.Identity.Instance != b.Repository.Instance {
		return nil, ErrConflict
	}
	return &collaborationCodeRepository{tasks: tasks, resolved: r, binding: b, source: source}, nil
}

func (b *collaborationTaskBinding) verifyDependency(ctx context.Context, c managedRoomConfig, t taskapi.TaskRef, commit string) error {
	if b.definition.CodePolicy == nil {
		return b.VerifyVersion(ctx, t, commit)
	}
	b.m.mu.Lock()
	r, err := b.m.resolveCodeRepositoryLocked(c, b)
	b.m.mu.Unlock()
	if err != nil {
		return err
	}
	q := codeapi.VersionRef{Repository: r.binding.Repository, ID: commit}
	o, err := r.InspectVersion(ctx, q)
	if err != nil {
		return err
	}
	if o.Version != q || commit == "" || !collaborationCodeFresh(o.ObservedAt) {
		return codeapi.ErrConflict
	}
	return nil
}

func reviewClosure(ctx context.Context, a platforms.SelectionAccess, p *collaboration.CodePolicy, r platforms.CodeReviewSource, native platforms.TaskSource, local bool) (codeapi.ClosureGates, error) {
	b := p.Bindings
	if p.Version == collaboration.IndependentPolicyVersion {
		if !local || r.Independent == nil || !r.TargetProtection {
			return codeapi.ClosureGates{}, codeapi.ErrUnsupported
		}
		for _, branch := range []codeapi.BranchRef{p.Target, p.Epic} {
			if err := r.Independent.Protect(ctx, a, b.Repository, b.Review, branch); err != nil {
				return codeapi.ClosureGates{SafeTaskCompletion: true}, err
			}
		}
		return codeapi.ClosureGates{SafeTaskCompletion: true, TargetProtection: true}, nil
	}
	if r.Bind == nil || r.Combination == nil || native.Authority == nil || !native.SafeCodeCompletion {
		return codeapi.ClosureGates{}, codeapi.ErrUnsupported
	}
	return r.Combination(ctx, a, b)
}

type collaborationCodeOperations struct {
	m          *roomManager
	owner      RoomIdentity
	assignment string
}

func (s collaborationCodeOperations) path(key string) string {
	digest := sha256.Sum256([]byte(key))
	return filepath.Join(s.m.roomDir(s.owner.RoomID), "collaboration", "code-operations", s.assignment, hex.EncodeToString(digest[:])+".json")
}
func (s collaborationCodeOperations) Load(key string) ([]byte, error) {
	var f collaborationPrivateRecord
	if err := readSnapshot(s.path(key), &f, 64<<10); err != nil {
		return nil, err
	}
	if f.RoomIdentity != s.owner || f.Assignment != s.assignment || f.Ref != key {
		return nil, ErrIdentity
	}
	return f.Data, nil
}
func (s collaborationCodeOperations) Save(key string, data []byte) error {
	return s.m.store.save(s.path(key), collaborationPrivateRecord{s.owner, s.assignment, key, data}, 64<<10)
}
