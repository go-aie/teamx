package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"reflect"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Resolve human-facing input before entering the original launch owner. This
// creates no execution resources; account choices use the existing selection
// cards and integration choices use the existing startup card.
func (m *roomManager) resolveCollaborationLaunchInput(ctx context.Context, req collaborationConversationRequest, human Caller, epoch string, plan taskPlanRequest) (collaborationConversationRequest, any, error) {
	in := &req.Input
	if in.TeamID != "" || in.LeadRole != "" || len(in.WorkerRoles) != 0 {
		return req, nil, ErrRequest
	}
	if req.TaskURL != "" {
		root, err := m.collaborationLaunchTaskURL(req.TaskURL, in.Root)
		if err != nil {
			return req, nil, err
		}
		in.Root = root
		req.TaskURL = ""
	}
	if in.Root == (taskapi.TaskRef{}) {
		// A missing source grants no permission to create tasks. Preserve
		// explicit platform and delivery choices on incomplete requests.
		platformTask := in.PlatformID != "" || in.PlatformVersion != 0 || in.CodePolicy != nil ||
			req.IntegrationID != "" || in.Integration != (taskapi.TaskRef{})
		if !platformTask && (in.DeliveryMode == "" || in.DeliveryMode == "code") {
			// A send-time binding can explain the missing input. It never
			// supplies a repository or authorizes a launch.
			if plan.ID != "" && plan.Space == m.collaborationSpaceID() && plan.AgentID == req.Caller.ID && plan.MembershipID == req.Caller.MembershipID {
				return req, collaborationLaunchNeedsInput(req, "repository_url", missingPlanRepository), nil
			}
			return req, collaborationLaunchNeedsInput(req, "task_set", "用户指定平台任务时请传原链接 task_url。新建任务默认用 collaboration tasks create 保存内置草稿，已有草稿请复用。原私信中已有草稿请用已确认的 repository_url。本机 DSH 可自动关联本轮唯一启动请求。其他情况见 collaboration launch --help。"), nil
		}
		return req, collaborationLaunchNeedsInput(req, "task_url", "请提供要协作的 Epic 或任务链接。"), nil
	}
	if !validText(in.Root.Provider) || !validText(in.Root.Instance) || !validText(in.Root.Scope) || !validText(in.Root.NativeID) {
		return req, nil, invalidField("root", "provide the original task_url or a complete TaskRef")
	}
	if err := req.resolveIntegrationID(); err != nil {
		return req, nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}); err != nil {
		return req, nil, err
	}
	if err := m.checkCollaborationHuman(epoch, human); err != nil {
		return req, nil, err
	}
	// An existing intent fixes its account even if the available connections or
	// defaults have changed since a lost response. Never infer a new recovery owner.
	entry, saved, found, err := m.readCollaborationCreate(req.OperationID)
	if err != nil {
		return req, nil, err
	}
	if startup, e := m.readCollaborationStartupLocked(req.OperationID); e == nil {
		if startup.RoomIdentity != req.RoomIdentity || startup.SourceAuthor != human.Author || startup.SourceSeq != in.SourceSeq || startup.Initial.Root != in.Root {
			return req, nil, ErrIdentity
		}
		if in.PlatformID == "" {
			in.PlatformID = startup.Initial.PlatformID
		}
		if in.PlatformVersion == 0 {
			in.PlatformVersion = startup.Initial.PlatformVersion
		}
		if !reflect.DeepEqual(startup.Initial, *in) || startup.Message != req.Message {
			return req, nil, ErrConflict
		}
		if found {
			// Replaying the original card request after confirmation reads the
			// current receipt, including later pause/end, without resuming work.
			view, err := m.collaborationLaunchViewLocked(entry, saved)
			return req, view, err
		}
		return req, startup, nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return req, nil, e
	}
	if found {
		original := saved.Collaboration.Request
		if original.Source != req.RoomIdentity || original.SourceSeq != in.SourceSeq || original.Root != in.Root {
			return req, nil, ErrIdentity
		}
		if in.PlatformID == "" {
			in.PlatformID = original.PlatformID
		}
		if in.PlatformVersion == 0 {
			in.PlatformVersion = original.PlatformVersion
		}
		if in.Integration == (taskapi.TaskRef{}) {
			in.Integration = original.Integration
		}
		return req, nil, nil
	}
	if !m.collaborationProviderAvailable(in.repositoryProvider()) {
		return req, nil, hostToolUnavailable("managed_repository")
	}
	if in.Root.Provider == "builtin" {
		_, err := builtinVersion(in.Root, in.CodePolicy)
		return req, nil, err
	}
	if _, ok := m.platformCatalog.TaskSource(in.Root.Provider); !ok {
		return req, nil, taskapi.ErrUnsupported
	}
	file, err := m.readPlatforms()
	if err != nil {
		return req, nil, err
	}
	// A pending/cancelled card always takes precedence over automatic resolution.
	selectionID := collaborationLaunchAccountID(req.OperationID, in.Root.Instance)
	choice, choiceErr := m.readPlatformSelectionLocked(selectionID)
	if choiceErr == nil {
		if choice.MemberIdentity != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) || choice.Source.Seq != in.SourceSeq || choice.Source.Author != human.Author || choice.Input.Provider != in.Root.Provider || choice.Input.Origin != in.Root.Instance {
			return req, nil, ErrIdentity
		}
		if choice.Status == "completed" {
			if in.PlatformID != "" && in.PlatformID != choice.Draft.PlatformID || in.PlatformVersion != 0 && in.PlatformVersion != choice.Draft.PlatformVersion {
				return req, nil, ErrConflict
			}
			in.PlatformID, in.PlatformVersion = choice.Draft.PlatformID, choice.Draft.PlatformVersion
			if in.PlatformID == "" || in.PlatformVersion == 0 {
				return req, nil, ErrIdentity
			}
			return req, nil, nil
		}
		return req, collaborationLaunchAccountChoice(req, choice), nil
	}
	if !errors.Is(choiceErr, os.ErrNotExist) {
		return req, nil, choiceErr
	}
	if in.PlatformID != "" {
		for _, p := range file.Platforms {
			if p.ID != in.PlatformID {
				continue
			}
			if p.Provider != in.Root.Provider || p.URL != in.Root.Instance {
				return req, nil, invalidField("platform_id", "任务链接与所选连接不匹配。")
			}
			if in.PlatformVersion == 0 {
				in.PlatformVersion = p.Version
			}
			return req, nil, nil
		}
		return req, nil, ErrIdentity
	}
	if in.PlatformVersion != 0 {
		return req, nil, invalidField("platform_version", "platform_version requires platform_id")
	}
	var candidates []managedPlatformRecord
	for _, p := range file.Platforms {
		if p.Provider == in.Root.Provider && p.URL == in.Root.Instance && m.collaborationProviderAvailable(p.Provider) {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) > 1 {
		entry, e := m.workspaceRoom(req.RoomIdentity)
		if e != nil {
			return req, nil, e
		}
		config, e := m.readWorkspaceRoomConfig(entry)
		if e != nil {
			return req, nil, e
		}
		if config.Workspace != nil && config.Workspace.Binding != nil {
			binding := config.Workspace.Binding
			if binding.Provider == in.Root.Provider && binding.URL == in.Root.Instance && binding.Project == in.Root.Scope {
				for _, p := range candidates {
					if p.ID == binding.PlatformID {
						in.PlatformID, in.PlatformVersion = p.ID, p.Version
						return req, nil, nil
					}
				}
			}
		}
	}
	if len(candidates) == 1 {
		in.PlatformID, in.PlatformVersion = candidates[0].ID, candidates[0].Version
		return req, nil, nil
	}
	choice, err = m.startPlatformSelectionLocked(ctx, platformSelectionRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: selectionID, SourceSeq: in.SourceSeq,
		Message: "请选择本次协作使用的账号；选择后继续原协作启动。",
		Input:   &platformSelectionInput{Kind: "account", Provider: in.Root.Provider, Origin: in.Root.Instance}})
	if err != nil {
		return req, nil, err
	}
	notification, err := m.readSelectionNotificationLocked(choice)
	if err == nil {
		notification.Mode = "inbox"
		err = m.saveSelectionNotificationLocked(notification)
		m.startConnectNotificationsLocked()
		m.wakeConnectNotificationsLocked()
	}
	return req, collaborationLaunchAccountChoice(req, choice), err
}

func collaborationLaunchAccountID(launchID, instance string) string {
	sum := sha256.Sum256([]byte("collaboration-launch-account\x00" + launchID + "\x00" + instance))
	return hex.EncodeToString(sum[:16])
}

func (m *roomManager) collaborationLaunchTaskURL(link string, expected taskapi.TaskRef) (taskapi.TaskRef, error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return taskapi.TaskRef{}, invalidField("task_url", "请提供有效的 Epic 或任务链接。")
	}
	instance := u.Scheme + "://" + u.Host
	var root taskapi.TaskRef
	for _, d := range m.platformCatalog.Definitions() {
		source := d.Collaboration
		if source == nil || source.ResolveTaskURL == nil {
			continue
		}
		candidate, e := source.ResolveTaskURL(instance, link)
		if e != nil || candidate == (taskapi.TaskRef{}) || expected != (taskapi.TaskRef{}) && expected != candidate {
			continue
		}
		if root != (taskapi.TaskRef{}) && root != candidate {
			return root, invalidField("task_url", "任务链接无法唯一确定，请明确所用平台。")
		}
		root = candidate
	}
	if root == (taskapi.TaskRef{}) {
		return root, invalidField("task_url", "任务链接无效、不受支持，或与指定任务不匹配。")
	}
	return root, nil
}

func collaborationLaunchNeedsInput(req collaborationConversationRequest, field, next string) collaborationLaunchView {
	return collaborationLaunchView{LaunchID: req.OperationID, SourceSeq: req.Input.SourceSeq, Status: "needs_input", Missing: []string{field},
		Effects: collaborationLaunchEffects{Lead: "not_started", Room: "not_started", Workspace: "not_started", Dispatch: "not_started"}, NextAction: next}
}

func collaborationLaunchAccountChoice(req collaborationConversationRequest, s platformSelection) collaborationLaunchView {
	v := collaborationLaunchNeedsInput(req, "account", "账号选择引导和卡片已显示；结束本轮，不要另发消息或轮询。收到选择结果后，用原启动 ID 和输入继续 launch。")
	v.Selection = &collaborationLaunchSelection{OperationID: s.ID, Status: s.Status}
	v.Query = collaborationLaunchStatusQuery{OperationID: req.OperationID}
	if s.Status == "completed" {
		v.Status, v.Missing, v.NextAction = "account_selected", nil, "账号已选择；继续原启动 ID 和输入的 launch，由后端核对并启动。"
	} else if s.Status == "cancelled" || s.Status == "expired" {
		v.Status, v.NextAction = "startup_"+s.Status, "原账号选择已取消或过期；保留原记录，新的协作启动需要用户新的明确请求。"
	}
	return v
}

// A unique final task is a default derived from authoritative scope facts. An
// ambiguous scope still uses the original human startup card. No repository
// preflight is needed merely to derive this task; launch checks it before writes.
func (m *roomManager) resolveCollaborationLaunchIntegration(ctx context.Context, req collaborationConversationRequest, human Caller, epoch string) (collaborationConversationRequest, error) {
	if !req.StartImmediately || req.Input.ConfirmStart || req.Input.Integration != (taskapi.TaskRef{}) {
		return req, nil
	}
	observation, err := m.previewTasks(ctx, req.Input, human, epoch)
	if err != nil {
		return req, err
	}
	tasks, err := m.projectTaskScope(req.Input.Root, observation)
	if err != nil {
		return req, err
	}
	req.Input.Integration = defaultCollaborationIntegration(tasks)
	return req, err
}

func (req *collaborationConversationRequest) resolveIntegrationID() error {
	in := &req.Input
	if req.IntegrationID != "" {
		task := in.Root
		task.NativeID = req.IntegrationID
		if in.Integration != (taskapi.TaskRef{}) && in.Integration != task {
			return invalidField("integration_id", "集成任务编号与指定任务不匹配。")
		}
		in.Integration = task
	}
	return nil
}
