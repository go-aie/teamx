package room

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform"
)

type taskLinkAccount struct {
	ID       string `json:"id"`
	Version  uint64 `json:"version"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Instance string `json:"instance"`
	Username string `json:"username,omitempty"`
}

type taskLinkOptions struct {
	Enabled  bool              `json:"enabled"`
	Accounts []taskLinkAccount `json:"accounts"`
}

type taskScopePreview struct {
	Root       taskapi.TaskRef         `json:"root"`
	TaskURL    string                  `json:"task_url,omitempty"`
	ObservedAt time.Time               `json:"observed_at"`
	Tasks      []collaborationTaskView `json:"tasks"`
}

func (m *roomManager) taskLink(r *http.Request, req collaborationUIRequest) (any, error) {
	if req.Caller.Kind != "human" || req.Caller.ID != requestOperator(r) {
		return nil, ErrIdentity
	}
	if req.TaskSource != nil || req.CodePolicy != nil || req.Integration != (taskapi.TaskRef{}) || req.SubtaskMergeMode != "" {
		return nil, invalidField("task_url", "预览只接受当前会话的任务链接和所选账号。")
	}
	source := taskSetRequest{ServiceInfo: ServiceInfo{RoomIdentity: req.RoomIdentity, ServiceEpoch: req.ServiceEpoch}, Caller: req.Caller}
	_, err := m.taskSetOwner(r.Context(), source)
	if err != nil {
		return nil, err
	}
	if r.URL.Path == "/v1/collaboration/task-link-options" {
		return m.taskLinkOptions()
	}
	if req.TaskURL == "" || req.PlatformID == "" || req.PlatformVersion == 0 {
		return nil, invalidField("task_url", "请选择账号并填写任务链接。")
	}
	// The dialog is bound to the source runtime. Platform queries use the manager epoch.
	req.ServiceEpoch = m.epoch
	v, err := m.previewTaskScope(r.Context(), req)
	if _, checkErr := m.taskSetOwner(r.Context(), source); checkErr != nil {
		return nil, checkErr
	}
	switch {
	case errors.Is(err, taskapi.ErrPermissionDenied), errors.Is(err, platform.ErrCredential):
		return nil, &requestDiagnostic{cause: taskapi.ErrPermissionDenied, Message: "所选账号无权读取任务或授权已失效，请检查连接和任务权限。"}
	case errors.Is(err, ErrConflict):
		return nil, conflictReason("platform_version", "连接已变化，请返回目录刷新后重新选择账号。", "")
	case errors.Is(err, taskapi.ErrInvalidResponse), errors.Is(err, ErrCapacity):
		return nil, &requestDiagnostic{cause: ErrCapacity, Message: fmt.Sprintf("任务范围不完整或超过 %d 项（含根任务），请核对来源或选择更小的根任务。", collaboration.MaxTasks)}
	case errors.Is(err, taskapi.ErrUnavailable):
		return nil, invalidField("task_url", "任务暂不可读，请核对链接与账号权限后重试。")
	}
	return v, err
}

// Opening the directory only inspects local account metadata. Reading tasks
// requires neither a repository binding nor an execution runtime.
func (m *roomManager) taskLinkOptions() (taskLinkOptions, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := taskLinkOptions{Accounts: []taskLinkAccount{}}
	for _, d := range m.platformCatalog.Definitions() {
		if s := d.Collaboration; s != nil && s.ResolveTaskURL != nil && s.Facts != nil {
			v.Enabled = true
			break
		}
	}
	if !v.Enabled {
		return v, nil
	}
	file, err := m.readPlatforms()
	if err != nil {
		return v, err
	}
	for _, p := range file.Platforms {
		s, ok := m.platformCatalog.TaskSource(p.Provider)
		if !ok || s.ResolveTaskURL == nil || s.Facts == nil {
			continue
		}
		a, _, err := m.sourceAccount(file, p)
		if err != nil {
			continue
		}
		v.Accounts = append(v.Accounts, taskLinkAccount{p.ID, p.Version, p.Provider, p.Name, a.Identity.Instance, p.Validation.Username})
	}
	return v, nil
}

// Resolve against the selected account before any platform read. readQueryAccount
// checks the same version again on admission and after the remote call.
func (m *roomManager) previewTaskScope(ctx context.Context, req collaborationUIRequest) (taskScopePreview, error) {
	var v taskScopePreview
	if req.TaskURL != "" {
		root, err := m.collaborationLaunchTaskURL(req.TaskURL, req.Root)
		if err != nil {
			return v, err
		}
		m.mu.Lock()
		a, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, req.PlatformID, root.Provider)
		m.mu.Unlock()
		if errors.Is(err, ErrRequest) || err == nil && a.Identity.Instance != root.Instance {
			return v, invalidField("task_url", "任务链接与所选连接不匹配。")
		}
		if err != nil {
			return v, err
		}
		if a.PlatformVersion != req.PlatformVersion {
			return v, ErrConflict
		}
		req.Root = root
	}
	o, err := m.previewTasks(ctx, collaborationSelection{Source: req.RoomIdentity, Root: req.Root, PlatformID: req.PlatformID, PlatformVersion: req.PlatformVersion}, req.Caller, req.ServiceEpoch)
	if err != nil {
		return v, err
	}
	tasks, err := m.projectTaskScope(req.Root, o)
	if err != nil {
		return v, err
	}
	return taskScopePreview{req.Root, req.TaskURL, o.ObservedAt, tasks}, nil
}

func (m *roomManager) projectTaskScope(root taskapi.TaskRef, o taskapi.Observation) ([]collaborationTaskView, error) {
	if !collaboration.CompleteTaskScope(root, o) {
		return nil, ErrCapacity
	}
	tasks := make([]collaborationTaskView, 0, len(o.Tasks))
	for _, t := range o.Tasks {
		tasks = append(tasks, m.collaborationTaskProjection(t))
	}
	return tasks, nil
}
