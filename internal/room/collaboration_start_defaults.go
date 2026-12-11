package room

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Defaults describe new intent only. Never upgrade a saved launch or infer
// ordinary task-branch intent from an omitted policy/old operation_scope.
func (m *roomManager) resolveCollaborationDefaults(ctx context.Context, in collaborationSelection, human Caller, epoch string) (collaborationSelection, error) {
	if in.CodePolicy != nil {
		if in.DeliveryMode != "" && in.DeliveryMode != "code" {
			return in, ErrRequest
		}
		if in.TargetBranch != "" && in.TargetBranch != in.CodePolicy.Target.Name {
			return in, invalidField("target_branch", "目标分支必须与已明确的代码策略一致。")
		}
		return in, nil
	}
	switch in.DeliveryMode {
	case "task_branch", "non_code":
		if in.TargetBranch != "" {
			return in, invalidField("target_branch", "此交付范围不合入目标分支。")
		}
		return in, nil
	case "", "code":
	default:
		return in, invalidField("delivery_mode", "选择代码开发、仅发布任务分支或非代码任务。")
	}
	source, ok := m.platformCatalog.TaskSource(in.Root.Provider)
	if !ok || source.DefaultCodeBindings == nil {
		if in.DeliveryMode == "code" {
			return in, codeapi.ErrUnsupported
		}
		return in, nil
	}
	in.DeliveryMode = "code"
	if !validCollaborationTarget(in.TargetBranch) {
		return in, ErrRequest
	}
	m.mu.Lock()
	err := m.checkCollaborationHuman(epoch, human)
	if err == nil {
		err = m.checkCollaborationSource(collaborationCreateRequest{Caller: human, collaborationSelection: in})
	}
	space := m.collaborationSpaceID()
	m.mu.Unlock()
	if err != nil {
		return in, err
	}
	bindings, err := source.DefaultCodeBindings(in.Root, codeapi.AccessRef{SpaceID: space, PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion})
	if err != nil {
		return in, err
	}
	repository, ok := m.platformCatalog.CodeRepository(bindings.Repository.Repository.Provider)
	if !ok || repository.Workspace == nil {
		return in, codeapi.ErrUnsupported
	}
	ws, binding, err := repository.Workspace(bindings.Repository)
	if err != nil {
		return in, err
	}
	readiness, _, err := m.collaborationWorkspacePreflight(ctx, in.Source, workspaceConfig{Root: "workspaces", Repository: &workspaceRepository{Kind: bindings.Repository.Kind, URL: ws.URL, Branch: in.TargetBranch}, Binding: binding}, bindings.Repository.Access.PlatformVersion)
	if err != nil {
		return in, err
	}
	if readiness.Status != "ready" || readiness.Branch == "" {
		return in, codeapi.ErrUnsupported
	}
	if in.TargetBranch != "" && readiness.Branch != in.TargetBranch {
		return in, ErrIdentity
	}
	suffix := collaborationDerivedID("scope", in.Source.RoomInstance, fmt.Sprintf("%q:%d:%q:%q:%q:%q", in.Source.RoomID, in.SourceSeq, in.Root.Provider, in.Root.Instance, in.Root.Scope, in.Root.NativeID))
	repo := bindings.Repository.Repository
	in.CodePolicy = &collaboration.CodePolicy{Version: collaboration.CodePolicyVersion, Bindings: bindings,
		Target: codeapi.BranchRef{Repository: repo, Name: readiness.Branch}, Epic: codeapi.BranchRef{Repository: repo, Name: "epics/" + suffix},
		TaskBranchPrefix: "tasks/" + suffix + "/", Strategy: codeapi.MergeCommit,
		Authorization: collaboration.CodeAuthorization{Source: in.Source, SourceSeq: in.SourceSeq, HumanID: human.ID, CreateEpic: true, MergeEpic: true},
	}
	in.DeliveryMode = "code"
	// A stale client's legacy defaults cannot turn a code launch into branch-only
	// work. Custom scopes must agree with the generated fixed workflow.
	if len(in.BranchScope) == 1 && in.BranchScope[0] == "task/*" {
		in.BranchScope = nil
	}
	if len(in.OperationScope) == 1 && in.OperationScope[0] == "publish-task-branch" {
		in.OperationScope = nil
	}
	if len(in.BranchScope) > 0 && (len(in.BranchScope) != 1 || in.BranchScope[0] != in.CodePolicy.TaskBranchPrefix+"*") {
		return in, invalidField("branch_scope", "代码协作使用本次专属任务分支，请在启动摘要中核对。")
	}
	return in, nil
}

func defaultCollaborationIntegration(tasks []collaborationTaskView) taskapi.TaskRef {
	depended := map[taskapi.TaskRef]bool{}
	for _, t := range tasks {
		for _, r := range t.Relations {
			if r.Kind == "blocked_by" && r.Target != nil {
				depended[*r.Target] = true
			}
		}
	}
	var result taskapi.TaskRef
	for _, t := range tasks {
		if t.Kind == "epic" || depended[t.Ref] {
			continue
		}
		if result != (taskapi.TaskRef{}) {
			return taskapi.TaskRef{}
		}
		result = t.Ref
	}
	return result
}

func validCollaborationTarget(target string) bool {
	return target == "" || validText(target) && strings.TrimSpace(target) == target && len(target) <= 256 && !strings.ContainsAny(target, "\r\n\x00")
}
