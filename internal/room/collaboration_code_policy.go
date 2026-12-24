package room

import (
	"context"
	"errors"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

// Admission still requires each selected binding and its closure contract.
const collaborationManagedCodeWrites = true

type collaborationCodeWorkflowOption struct {
	DefaultDeliveryMode string   `json:"default_delivery_mode"`
	PlatformID          string   `json:"platform_id"`
	Missing             []string `json:"missing"`
}

// Connection-level capability preview only. Exact independent bindings,
// authorization and remote facts remain the responsibility of plan/preflight.
func (m *roomManager) collaborationCodeWorkflowOption(platformID, taskProvider, reviewProvider string) collaborationCodeWorkflowOption {
	caps := collaboration.CodeCapabilities{}
	// Connection options have no exact three-source combination or issuer
	// observation. These closure gates remain unresolved until preflight.
	mode := "task_branch"
	if source, ok := m.platformCatalog.TaskSource(taskProvider); ok && source.DefaultCodeBindings != nil {
		mode = "code"
	}
	return collaborationCodeWorkflowOption{DefaultDeliveryMode: mode, PlatformID: platformID, Missing: caps.CompletionBlockers()}
}

// Validate frozen input before resolving any source. The pure value check never
// supplies execution access; native closure gates still require proven adapters.
// Planning exposes all blockers; launch uses the same report before any write.
func collaborationCodePreflight(input collaborationSelection, humanID string) (collaboration.CodePreflight, error) {
	if _, err := collaborationMergeModeInput(input); err != nil {
		return collaboration.CodePreflight{}, err
	}
	p := input.CodePolicy
	if p == nil || (input.Root.Provider == "builtin") != (p.Version == collaboration.IndependentPolicyVersion) || input.TargetBranch != "" && input.TargetBranch != p.Target.Name || input.TaskSet != "" || input.TaskVersion != 0 || input.RepositoryURL != "" || p.Validate(input.Root, input.Source, input.SourceSeq) != nil {
		return collaboration.CodePreflight{}, ErrRequest
	}
	if p.Authorization.HumanID != humanID || input.PlatformID != p.Bindings.Task.Access.PlatformID || input.PlatformVersion != p.Bindings.Task.Access.PlatformVersion {
		return collaboration.CodePreflight{}, ErrIdentity
	}
	return p.Preflight(collaboration.CodeCapabilities{}), nil
}

func (m *roomManager) inspectCollaborationCode(ctx context.Context, input collaborationSelection, human Caller, epoch string) (collaboration.CodePreflight, error) {
	report, _, err := m.inspectCollaborationCodeScope(ctx, input, human, epoch)
	return report, err
}

// Every provider is selected independently through the normal application
// Catalog. Each read uses the existing account Call and completion fences.
// Never retain SelectionAccess or a native object after its Call has settled.
func (m *roomManager) inspectCollaborationCodeScope(ctx context.Context, input collaborationSelection, human Caller, epoch string) (collaboration.CodePreflight, taskapi.Observation, error) {
	var o taskapi.Observation
	initial, err := collaborationCodePreflight(input, human.ID)
	if err != nil {
		return initial, o, err
	}
	p := input.CodePolicy
	caps := collaboration.CodeCapabilities{ManagedWrites: collaborationManagedCodeWrites}
	sources := []collaboration.CodeSourceStatus{}
	checkAccess := func(a codeapi.AccessRef) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.config.access != nil && a.SpaceID == m.config.access.space.SpaceID && a.PlatformID != "" && a.PlatformVersion > 0
	}
	query := func(a codeapi.AccessRef) platforms.AccountQueryRequest {
		return platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: input.Source, ServiceEpoch: epoch}, Caller: human}, PlatformID: a.PlatformID, PlatformVersion: a.PlatformVersion}
	}
	record := func(role string, err error) {
		v := collaboration.CodeSourceStatus{Role: role, Status: "resolved"}
		if err != nil {
			v.Status = "blocked"
			v.Reason = "source_unavailable"
			if errors.Is(err, codeapi.ErrUnsupported) || errors.Is(err, taskapi.ErrUnsupported) {
				v.Reason = "source_unsupported"
			}
			if errors.Is(err, ErrIdentity) || errors.Is(err, ErrConflict) {
				v.Reason = "source_identity_changed"
			}
		}
		sources = append(sources, v)
	}
	var taskObserved time.Time
	var graphErr error
	task := p.Bindings.Task
	taskSource, ok := m.platformCatalog.TaskSource(task.Provider)
	err = codeapi.ErrUnsupported
	local := task.Provider == "builtin" && p.Version == collaboration.IndependentPolicyVersion
	if m.collaborationProviderAvailable(p.Bindings.Repository.Repository.Provider) && (local || ok && checkAccess(task.Access)) {
		o, input.Integration, err = m.previewCodeTasks(ctx, input, human, epoch)
		var diagnostic *requestDiagnostic
		if local && errors.As(err, &diagnostic) {
			return initial, o, err
		}
		if err == nil && (o.Root != input.Root || o.Truncated || o.ObservedAt.IsZero() || len(o.Tasks) == 0 || len(o.Tasks) > collaboration.MaxTasks) {
			err = taskapi.ErrInvalidResponse
		}
		if err == nil {
			taskObserved = o.ObservedAt
			graphErr = collaboration.CheckCodeIntegration(input.Root, input.Integration, o)
			if errors.Is(graphErr, taskapi.ErrUnavailable) {
				err = graphErr
			}
		}
		if err == nil {
			caps.Bindings.Task = task
			caps.TaskAuthority = local || taskSource.Authority != nil
		}
	}
	if err != nil {
		o = taskapi.Observation{}
	}
	record("task", err)
	taskUnavailable := err != nil && input.Integration != (taskapi.TaskRef{})
	if err == nil {
		sources[len(sources)-1].ObservedAt = taskObserved
	}
	var repoObserved collaborationRepositoryReadiness
	repo := p.Bindings.Repository
	repository, ok := m.platformCatalog.CodeRepository(repo.Repository.Provider)
	err = codeapi.ErrUnsupported
	if ok && checkAccess(repo.Access) && m.collaborationProviderAvailable(repo.Repository.Provider) {
		source, binding, e := repository.Workspace(repo)
		err = e
		if err == nil {
			w := workspaceConfig{Root: "workspaces", Repository: &workspaceRepository{Kind: repo.Kind, URL: source.URL, Branch: p.Target.Name}, Binding: binding}
			repoObserved, _, err = m.collaborationWorkspacePreflight(ctx, input.Source, w, repo.Access.PlatformVersion)
		}
		if err == nil && (repoObserved.Branch != p.Target.Name || repoObserved.Changeset == "" || !collaborationCodeFresh(repoObserved.ObservedAt)) {
			err = ErrConflict
		}
		if err == nil {
			caps.Bindings.Repository = repo
			caps.Repository = repository.Bind != nil && repository.ManagedCommit
		}
	}
	record("repository", err)
	if err == nil {
		v := &sources[len(sources)-1]
		v.ObservedAt = repoObserved.ObservedAt
		v.Head = &codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: repo.Repository, Name: repoObserved.Branch}, Version: codeapi.VersionRef{Repository: repo.Repository, ID: repoObserved.Changeset}}
	}
	var protectionErr error
	review := p.Bindings.Review
	reviews, ok := m.platformCatalog.CodeReviews(review.Provider)
	err = codeapi.ErrUnsupported
	if ok && checkAccess(review.Access) && m.collaborationRuntimeAvailable() {
		_, err = m.readQueryAccount(ctx, review.Provider, query(review.Access), false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
			if err := reviews.Validate(review, a.Account); err != nil {
				return err
			}
			if caps.TaskAuthority {
				closure, e := reviewClosure(ctx, a, p, reviews, taskSource, local)
				if e == nil {
					caps.Closure = closure
				} else if local {
					protectionErr = e
					caps.Closure.SafeTaskCompletion = closure.SafeTaskCompletion
				}
			}
			return nil
		})
		if err == nil {
			caps.Bindings.Review = review
			caps.Reviews = local && reviews.Independent != nil || !local && reviews.Bind != nil
			caps.MergeCommit = caps.Reviews && reviews.MergeCommit
		}
	}
	if err == nil {
		err = protectionErr
	}
	record("review", err)
	if err := ctx.Err(); err != nil {
		return initial, o, err
	}
	// No static factory or connection preview substitutes for this exact combination.
	result := p.Preflight(caps)
	result.Sources = sources
	var failure *codeapi.OperationError
	if errors.As(protectionErr, &failure) && failure.Reason == "review_may_close_issues" {
		result.Missing = append(result.Missing, failure.Reason)
	} else if errors.Is(protectionErr, taskapi.ErrPermissionDenied) {
		sources[len(sources)-1].Reason = "permission_denied"
		result.Missing = append(result.Missing, "review_permission_denied")
	}
	if taskUnavailable && sources[0].Reason == "source_unavailable" {
		result.Missing = append(result.Missing, "任务来源暂不可读或范围不完整，请刷新后重试")
	} else if graphErr != nil && !errors.Is(graphErr, taskapi.ErrUnavailable) {
		result.Missing = append(result.Missing, graphErr.Error())
	}
	return result, o, nil
}

// Legacy records keep their original account. New definitions leave those
// fields empty so older builds reject them before execution.
func collaborationTaskAccess(d collaboration.Definition) codeapi.AccessRef {
	if d.CodePolicy != nil {
		return d.CodePolicy.Bindings.Task.Access
	}
	return codeapi.AccessRef{PlatformID: d.PlatformID, PlatformVersion: d.PlatformVersion}
}

// Legacy launches used the task project for their Workspace.
func collaborationRepositoryBinding(d collaboration.Definition) codeapi.RepositoryBinding {
	if d.CodePolicy != nil {
		return d.CodePolicy.Bindings.Repository
	}
	return codeapi.RepositoryBinding{Kind: d.Root.Provider, Repository: codeapi.RepositoryRef{Provider: d.Root.Provider, Instance: d.Root.Instance, RepositoryID: d.Root.Scope}, Access: collaborationTaskAccess(d)}
}

func (m *roomManager) matchesCollaborationWorkspace(d collaboration.Definition, w workspaceConfig) bool {
	expected, _, err := m.collaborationPolicyWorkspace(collaborationSelection{Root: d.Root, PlatformID: d.PlatformID, CodePolicy: d.CodePolicy})
	if err != nil || expected.Binding == nil || expected.Repository == nil || w.Binding == nil || w.Repository == nil {
		return false
	}
	a, b := expected.Binding, w.Binding
	return a.Provider == b.Provider && a.URL == b.URL && a.Project == b.Project && a.PlatformID == b.PlatformID &&
		expected.Repository.Kind == w.Repository.Kind && expected.Repository.URL == w.Repository.URL
}

func (m *roomManager) collaborationPolicyWorkspace(input collaborationSelection) (workspaceConfig, uint64, error) {
	if input.CodePolicy == nil {
		return collaborationWorkspace(input.Root, input.PlatformID), input.PlatformVersion, nil
	}
	b := input.CodePolicy.Bindings.Repository
	r, ok := m.platformCatalog.CodeRepository(b.Repository.Provider)
	if !ok || r.Workspace == nil {
		return workspaceConfig{}, 0, codeapi.ErrUnsupported
	}
	source, binding, err := r.Workspace(b)
	return workspaceConfig{Root: "workspaces", Repository: &workspaceRepository{Kind: b.Kind, URL: source.URL, Branch: input.CodePolicy.Target.Name}, Binding: binding}, b.Access.PlatformVersion, err
}
