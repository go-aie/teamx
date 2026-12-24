package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func builtinVersion(root taskapi.TaskRef, p *collaboration.CodePolicy) (localtasks.Version, error) {
	if p == nil || p.Version != collaboration.IndependentPolicyVersion || p.Publication == nil {
		return localtasks.Version{}, ErrIdentity
	}
	v := localtasks.Version{Owner: localtasks.Owner{RoomIdentity: p.Authorization.Source, Human: p.Authorization.HumanID, Space: p.Bindings.Task.Access.SpaceID}, ID: root.Scope, Version: p.Publication.Version, Digest: p.Publication.Digest}
	if v.Root() != root || v.Owner.Space == "" || p.Bindings.Task.Access.PlatformID != "" || p.Bindings.Task.Access.PlatformVersion != 0 {
		return v, ErrIdentity
	}
	return v, nil
}

// Preview always uses the source author. It never grants responsibility.
func (m *roomManager) previewTasks(ctx context.Context, in collaborationSelection, human Caller, epoch string, policies ...accountQueryPolicy) (o taskapi.Observation, err error) {
	q := taskapi.Scope{Root: in.Root, Limit: collaboration.MaxTasks}
	if in.Root.Provider == "builtin" {
		v, e := builtinVersion(in.Root, in.CodePolicy)
		if e != nil || v.Owner.RoomIdentity != in.Source || v.Owner.Human != human.ID || in.PlatformID != "" || in.PlatformVersion != 0 {
			return o, ErrIdentity
		}
		m.mu.Lock()
		e = m.checkCollaborationHuman(epoch, human)
		if e == nil {
			e = m.checkCollaborationSource(collaborationCreateRequest{Caller: human, collaborationSelection: in})
		}
		space := m.collaborationSpaceID()
		m.mu.Unlock()
		if e != nil || space != v.Owner.Space || m.taskSets == nil {
			return o, ErrIdentity
		}
		return m.taskSets.Facts(v, RoomIdentity{}).ReadScope(ctx, q)
	}
	source, ok := m.platformCatalog.TaskSource(in.Root.Provider)
	if !ok {
		return o, taskapi.ErrUnsupported
	}
	_, err = m.readQueryAccount(ctx, in.Root.Provider, platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: epoch}, Caller: human}, PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion}, false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
		if a.Account.Identity.Instance != in.Root.Instance {
			return ErrIdentity
		}
		f, e := source.Facts(a, in.Root)
		if e != nil {
			return e
		}
		o, e = f.ReadScope(ctx, q)
		return e
	}, policies...)
	return
}

func (m *roomManager) builtinRoomVersion(id RoomIdentity, d collaboration.Definition) (localtasks.Version, error) {
	v, err := builtinVersion(d.Root, d.CodePolicy)
	if err != nil || id != d.Lead.RoomIdentity || id.RoomInstance == "" || v.Owner.Space != m.collaborationSpaceID() || m.taskSets == nil || d.Source != v.Owner.RoomIdentity {
		return v, ErrIdentity
	}
	return v, nil
}

func (m *roomManager) collaborationTasksLocked(id RoomIdentity, d collaboration.Definition) (*collaborationTaskBinding, error) {
	if id != d.Lead.RoomIdentity || id.RoomInstance == "" {
		return nil, ErrIdentity
	}
	if !m.collaborationProviderAvailable(collaborationRepositoryBinding(d).Repository.Provider) {
		return nil, hostToolUnavailable("managed_repository")
	}
	b := &collaborationTaskBinding{m: m, definition: d, catalog: m.platformCatalog}
	if d.Root.Provider == "builtin" {
		v, err := m.builtinRoomVersion(id, d)
		if err != nil {
			return nil, err
		}
		local := m.taskSets.Facts(v, id).WithIntegration(d.Integration, collaboration.MaxTasks)
		b.local = &local
		return b, nil
	}
	source, ok := m.platformCatalog.TaskSource(d.Root.Provider)
	if !ok || d.CodePolicy == nil && (source.Claims == nil || source.Deliveries == nil || source.WorkspaceVersion == nil) {
		return nil, taskapi.ErrUnsupported
	}
	access := collaborationTaskAccess(d)
	account, _, err := m.resolvePlatformAccountLocked(id, access.PlatformID, d.Root.Provider)
	if err != nil {
		return nil, err
	}
	if account.PlatformVersion != access.PlatformVersion || account.Identity.Instance != d.Root.Instance {
		return nil, ErrConflict
	}
	b.account, b.source = account, source
	return b, nil
}

// A lost card response is replayed before resolving a mutable draft or account.
// Keep only a checksum of the short request alongside the resolved policy.
func (m *roomManager) resolveTaskRequest(ctx context.Context, req *collaborationConversationRequest, human Caller, epoch string) (any, error) {
	if req.Input.TaskSet != "" && req.OperationID != "" {
		encoded, err := json.Marshal([]any{req.Input, req.IntegrationID, req.Caller, req.Message})
		if err != nil {
			return nil, err
		}
		req.taskInput = fmt.Sprintf("%x", sha256.Sum256(encoded))
		m.mu.Lock()
		old, err := m.readCollaborationStartupLocked(req.OperationID)
		m.mu.Unlock()
		if err == nil {
			if old.TaskInput != req.taskInput || old.SourceAuthor != human.Author || old.RoomIdentity != req.RoomIdentity {
				return nil, ErrConflict
			}
			return old, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	var err error
	req.Input, err = m.resolveTaskSet(ctx, req.Input, human, epoch)
	return nil, err
}

const missingPlanRepository = "本次请求未启动或生成卡片。缺少 repository_url。仓库或目标分支不明时请用 send 询问用户，收到回复后再申请启动。"

// Resolve a short request only for a new card or read-only plan. Confirmation
// and recovery must use the exact saved policy, never the current defaults.
func (m *roomManager) resolveTaskSet(ctx context.Context, in collaborationSelection, human Caller, epoch string) (collaborationSelection, error) {
	if in.TaskSet == "" {
		if in.RepositoryURL != "" || in.TaskVersion != 0 {
			return in, invalidField("repository_url", "请指定内置任务集，平台任务的独立仓库组合尚未开放。")
		}
		return in, nil
	}
	if in.Root != (taskapi.TaskRef{}) || in.CodePolicy != nil || in.PlatformID != "" || in.PlatformVersion != 0 || in.DeliveryMode != "" && in.DeliveryMode != "code" {
		return in, ErrRequest
	}
	m.mu.Lock()
	err := m.checkCollaborationHuman(epoch, human)
	if err == nil {
		err = m.checkCollaborationSource(collaborationCreateRequest{Caller: human, collaborationSelection: in})
	}
	owner := localtasks.Owner{RoomIdentity: in.Source, Human: human.ID, Space: m.collaborationSpaceID()}
	m.mu.Unlock()
	if err != nil {
		return in, err
	}
	view, err := m.taskSets.Get(owner, in.TaskSet)
	if err != nil {
		return in, err
	}
	if in.TaskVersion != 0 && view.Version != in.TaskVersion {
		return in, conflictReason("task_set", "任务版本已更新。", "请重新查看任务集并确认新版本。")
	}
	if view.Archived || view.Done+view.Cancelled != 0 || view.Reserved {
		return in, conflictReason("task_set", "任务集已归档、执行或占用。", "请复制为新草稿后启动。")
	}
	if in.RepositoryURL == "" {
		return in, invalidField("repository_url", missingPlanRepository)
	}
	bindings, err := m.taskRepository(owner.Space, in.RepositoryURL)
	if err != nil {
		return in, err
	}
	in.Root = (localtasks.Version{Owner: owner, ID: in.TaskSet}).Root()
	bindings.Task = codeapi.TaskBinding{Provider: in.Root.Provider, Instance: owner.Space, Scope: view.ID, Access: codeapi.AccessRef{SpaceID: owner.Space}}
	mode, err := collaborationMergeModeInput(in)
	if err != nil {
		return in, err
	}
	in, err = m.resolveCodeDestination(ctx, in, human, mode, bindings)
	if err != nil {
		return in, err
	}
	in.CodePolicy.Version = collaboration.IndependentPolicyVersion
	in.CodePolicy.Publication = &collaboration.TaskPublication{Version: view.Version, Digest: view.Digest}
	in.TaskSet, in.RepositoryURL, in.TaskVersion = "", "", 0
	return in, nil
}

// Local URL resolution only. Check connections before posting to the Room,
// then recheck when resolving the actual collaboration destination.
func (m *roomManager) taskRepository(space, link string) (codeapi.Bindings, error) {
	var bindings codeapi.Bindings
	m.mu.Lock()
	connections, err := m.readPlatforms()
	m.mu.Unlock()
	if err != nil {
		return bindings, err
	}
	for _, c := range connections.Platforms {
		r, ok := m.platformCatalog.CodeRepository(c.Provider)
		if !ok || r.ResolveURL == nil {
			continue
		}
		access := codeapi.AccessRef{SpaceID: space, PlatformID: c.ID, PlatformVersion: c.Version}
		repo, review, e := r.ResolveURL(c.URL, link, access)
		if e != nil {
			continue
		}
		if repo.Access != access || repo.Repository.Provider != c.Provider || repo.Repository.Instance != c.URL || review.Access != access {
			return bindings, ErrIdentity
		}
		if bindings.Repository.Kind != "" {
			return bindings, invalidField("repository_url", "多个连接匹配该仓库，请明确账号。")
		}
		bindings.Repository, bindings.Review = repo, review
	}
	if bindings.Repository.Kind == "" {
		return bindings, invalidField("repository_url", "当前连接不支持该仓库的独立代码协作。任务集仍可单独管理。")
	}
	return bindings, nil
}

// Resolve only after the source author and immutable publication have been
// checked. Platform tasks keep their native graph and selection rules.
func (m *roomManager) previewCodeTasks(ctx context.Context, in collaborationSelection, human Caller, epoch string) (taskapi.Observation, taskapi.TaskRef, error) {
	o, err := m.previewTasks(ctx, in, human, epoch)
	if err != nil || in.Root.Provider != "builtin" {
		return o, in.Integration, err
	}
	o, final, err := localtasks.CodeScope(o, in.Integration, collaboration.MaxTasks)
	if err != nil {
		return o, final, invalidField("task_set", err.Error()+"。未启动，请核对计划规模和依赖后重新准备。")
	}
	if in.Integration != (taskapi.TaskRef{}) && final != in.Integration {
		return o, final, ErrConflict
	}
	return o, final, nil
}

// The publication owns the edges. The saved definition must still name
// exactly its execution scope, even when reopening a Room after a restart.
func frozenBuiltinScope(ctx context.Context, f taskapi.TaskFacts, d collaboration.Definition, q taskapi.Scope) (taskapi.Observation, error) {
	if q.Root != d.Root || q.Limit < 0 {
		return taskapi.Observation{}, taskapi.ErrInvalid
	}
	o, err := f.ReadScope(ctx, taskapi.Scope{Root: q.Root, Limit: collaboration.MaxTasks})
	if err != nil {
		return taskapi.Observation{}, err
	}
	if o.Truncated || len(o.Tasks) != len(d.Tasks) {
		return taskapi.Observation{}, taskapi.ErrConflict
	}
	for i, t := range o.Tasks {
		if t.Ref != d.Tasks[i] {
			return taskapi.Observation{}, taskapi.ErrConflict
		}
	}
	if q.Limit > 0 && len(o.Tasks) > q.Limit {
		o.Tasks = o.Tasks[:q.Limit]
		o.Truncated = true
	}
	return o, nil
}
