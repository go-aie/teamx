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
	Binding  string `json:"binding"`
	Version  uint64 `json:"version"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Instance string `json:"instance"`
	Username string `json:"username,omitempty"`
}

type taskLinkOptions struct {
	Executions          map[string][]RoomIdentity `json:"executions,omitempty"`
	AccountsUnavailable bool                      `json:"accounts_unavailable,omitempty"`
	Links               []taskLinkSummary         `json:"links,omitempty"`
	Enabled             bool                      `json:"enabled"`
	Accounts            []taskLinkAccount         `json:"accounts"`
}

type taskScopePreview struct {
	Root       taskapi.TaskRef         `json:"root"`
	TaskURL    string                  `json:"task_url,omitempty"`
	ObservedAt time.Time               `json:"observed_at"`
	Tasks      []collaborationTaskView `json:"tasks"`
}

const (
	taskLinkOptionsPath = "/v1/collaboration/task-link-options"
	taskLinkPreviewPath = "/v1/collaboration/task-link-preview"
	taskLinkSavePath    = "/v1/collaboration/task-link-save"
	taskLinkStartupPath = "/v1/collaboration/task-link-startup"
	taskLinkReadPath    = "/v1/collaboration/task-link-read"
	taskLinkRemovePath  = "/v1/collaboration/task-link-remove"
)

type taskLinkRequest struct {
	SourceSeq uint64 `json:"source_seq,omitempty"`
	collaborationUIRequest
	Binding string `json:"binding,omitempty"`
	LinkID  string `json:"link_id,omitempty"`
}

// The version alone can repeat after deleting and recreating a connection.
// Bind a selection to the verified subject and generation, without credentials.
func taskLinkBinding(a platform.AccountSnapshot) string {
	return taskLinkDigest([]any{a.PlatformID, a.Generation, a.Identity})
}

func (m *roomManager) taskLink(r *http.Request, q taskLinkRequest) (any, error) {
	if q.Caller.Kind != "human" || q.Caller.ID != requestOperator(r) {
		return nil, ErrIdentity
	}
	if q.TaskSource != nil || q.CodePolicy != nil || q.Integration != (taskapi.TaskRef{}) || q.SubtaskMergeMode != "" {
		return nil, ErrRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.taskLinkLocked(r, r.URL.Path, q, nil)
}

func (m *roomManager) taskLinkLocked(r *http.Request, path string, q taskLinkRequest, member *sourceTaskLinkRequest) (any, error) {
	source := taskSetRequest{ServiceInfo: ServiceInfo{RoomIdentity: q.RoomIdentity, ServiceEpoch: q.ServiceEpoch}, Caller: q.Caller}
	load := func() (taskLinkFile, error) {
		o, err := m.taskSetOwnerLocked(r.Context(), &source)
		if err != nil {
			return taskLinkFile{}, err
		}
		if o.Space == "" || o.Space != requestSpaceID(r) {
			return taskLinkFile{}, ErrIdentity
		}
		return m.loadTaskLinks(o)
	}
	f, err := load()
	if err != nil {
		return nil, err
	}

	var link taskLinkRecord
	switch path {
	case taskLinkOptionsPath:
		return m.taskLinkOptionsLocked(f), nil
	case taskLinkRemovePath:
		return m.removeTaskLink(f, q)
	case taskLinkReadPath, taskLinkStartupPath:
		i := f.find(q.LinkID)
		if i < 0 {
			return nil, ErrIdentity
		}
		link = f.Links[i]
		q.PlatformID, q.Root, q.TaskURL = link.PlatformID, link.Root, ""
		a, _, e := m.resolvePlatformAccountLocked(q.RoomIdentity, q.PlatformID, q.Root.Provider)
		if e != nil || a.Identity != link.Account {
			return nil, conflictReason("platform_id", "原账号已不可用或身份已变化，请恢复原连接后刷新，或解除关联。", "")
		}
		if path == taskLinkStartupPath {
			if !m.collaborationProviderAvailable(link.Root.Provider) || q.ExpectedRevision != link.Revision || q.SourceSeq == 0 || !safeMembershipID(q.OperationID) {
				return nil, ErrRequest
			}
			if q.Binding != taskLinkBinding(a) || q.PlatformVersion != a.PlatformVersion {
				return nil, conflictReason("platform_id", "连接已变化，请刷新来源并重新核对账号。", "")
			}
			in := collaborationSelection{Source: q.RoomIdentity, SourceSeq: q.SourceSeq, PlatformID: link.PlatformID, PlatformVersion: a.PlatformVersion, Root: link.Root}
			launch := collaborationConversationRequest{ServiceInfo: source.ServiceInfo, Caller: q.Caller, Input: in, OperationID: q.OperationID, linkedTask: &q}
			m.mu.Unlock()
			result, err := m.prepareCollaborationStartup(r.Context(), launch, q.Caller)
			m.mu.Lock()
			return result, err
		}
		q.PlatformVersion, q.Binding = a.PlatformVersion, taskLinkBinding(a)
	case taskLinkSavePath:
		if q.Binding == "" || !safeMembershipID(q.OperationID) || q.Root == (taskapi.TaskRef{}) {
			return nil, ErrRequest
		}
		if prior, e := f.replay(q); e != nil || prior != nil {
			return prior, e
		}
	}
	if path != taskLinkReadPath && (q.TaskURL == "" || q.PlatformID == "" || q.PlatformVersion == 0) {
		return nil, invalidField("task_url", "请选择账号并填写任务链接。")
	}
	// Keep network calls outside the publication lock. Recheck the source,
	// account and exact link after the observation, before exposing any body.
	q.ServiceEpoch = m.epoch
	m.mu.Unlock()
	policy := accountQueryPolicy{ValidAccount: func(a platform.AccountSnapshot) bool { return q.Binding == taskLinkBinding(a) }}
	v, err := m.previewTaskScope(r.Context(), q.collaborationUIRequest, policy)
	m.mu.Lock()
	if member != nil {
		// A member may have left while the platform read was in flight.
		if err := m.checkToolMemberLocked(r.Context(), toolsRequest{ServiceInfo: member.ServiceInfo, Caller: member.Caller}); err != nil {
			return nil, err
		}
	}
	latest, checkErr := load()
	if checkErr != nil {
		return nil, checkErr
	}
	if err != nil {
		return nil, taskLinkError(err)
	}
	if path == taskLinkPreviewPath {
		return v, nil
	}
	a, _, err := m.resolvePlatformAccountLocked(q.RoomIdentity, q.PlatformID, q.Root.Provider)
	if err != nil || q.Binding != taskLinkBinding(a) || !a.Identity.Valid() || a.PlatformVersion != q.PlatformVersion || a.Identity.Instance != q.Root.Instance {
		return nil, taskLinkError(ErrConflict)
	}
	if path == taskLinkSavePath {
		return m.saveTaskLink(latest, q, a.Identity, f.Revision)
	}
	i := latest.find(link.ID)
	if i < 0 || latest.Links[i] != link || a.Identity != link.Account {
		return nil, ErrIdentity
	}
	return struct {
		taskScopePreview
		CanStart        bool   `json:"can_start"`
		Binding         string `json:"binding"`
		PlatformVersion uint64 `json:"platform_version"`
	}{v, m.collaborationProviderAvailable(link.Root.Provider), q.Binding, q.PlatformVersion}, nil
}

func taskLinkError(err error) error {
	switch {
	case errors.Is(err, taskapi.ErrPermissionDenied), errors.Is(err, platform.ErrCredential):
		return &requestDiagnostic{cause: taskapi.ErrPermissionDenied, Message: "所选账号无权读取任务或授权已失效，请检查连接和任务权限。"}
	case errors.Is(err, ErrConflict):
		return conflictReason("platform_version", "连接已变化，请返回目录刷新后重新选择账号。", "")
	case errors.Is(err, taskapi.ErrInvalidResponse), errors.Is(err, ErrCapacity):
		return &requestDiagnostic{cause: ErrCapacity, Message: fmt.Sprintf("任务范围不完整或超过 %d 项（含根任务），请核对来源或选择更小的根任务。", collaboration.MaxTasks)}
	case errors.Is(err, taskapi.ErrUnavailable):
		return invalidField("task_url", "任务暂不可读，请核对链接与账号权限后重试。")
	}
	return err
}

// Opening the directory only inspects local account metadata. Reading tasks
// requires neither a repository binding nor an execution runtime.
func (m *roomManager) taskLinkOptionsLocked(f taskLinkFile) taskLinkOptions {
	v := taskLinkOptions{Accounts: []taskLinkAccount{}}
	// Intersect with the visible catalog in the client. Older Rooms without
	// durable subject evidence stay independent even if a connection ID matches.
	if len(f.Links) > 0 {
		type key struct {
			root    taskapi.TaskRef
			account string
		}
		links := make(map[key]string, len(f.Links))
		for _, l := range f.Links {
			links[key{l.Root, taskLinkDigest(l.Account)}] = l.ID
		}
		v.Executions = map[string][]RoomIdentity{}
		for _, e := range m.index.Rooms {
			if !e.Selection.Collaboration {
				continue
			}
			config, err := m.readWorkspaceRoomConfig(e)
			x := config.Collaboration
			if err != nil || x == nil || x.Definition.Source != f.Owner.RoomIdentity || x.TaskAccount == "" {
				continue
			}
			if id := links[key{x.Definition.Root, x.TaskAccount}]; id != "" {
				v.Executions[id] = append(v.Executions[id], e.RoomIdentity)
			}
		}
	}
	for _, l := range f.Links {
		summary := l.taskLinkSummary
		summary.PlatformID = "" // Only label a saved link with a matching current account.
		v.Links = append(v.Links, summary)
	}
	for _, d := range m.platformCatalog.Definitions() {
		if s := d.Collaboration; s != nil && s.ResolveTaskURL != nil && s.Facts != nil {
			v.Enabled = true
			break
		}
	}
	if !v.Enabled {
		return v
	}
	file, err := m.readPlatforms()
	if err != nil {
		v.AccountsUnavailable = true
		return v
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
		for i, l := range f.Links {
			if l.PlatformID == p.ID && l.Account == a.Identity {
				v.Links[i].PlatformID = p.ID
			}
		}
		v.Accounts = append(v.Accounts, taskLinkAccount{ID: p.ID, Binding: taskLinkBinding(a), Version: p.Version, Provider: p.Provider, Name: p.Name, Instance: a.Identity.Instance, Username: p.Validation.Username})
	}
	return v
}

// Resolve against the selected account before any platform read. readQueryAccount
// checks the same version again on admission and after the remote call.
func (m *roomManager) previewTaskScope(ctx context.Context, req collaborationUIRequest, policies ...accountQueryPolicy) (taskScopePreview, error) {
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
	o, err := m.previewTasks(ctx, collaborationSelection{Source: req.RoomIdentity, Root: req.Root, PlatformID: req.PlatformID, PlatformVersion: req.PlatformVersion}, req.Caller, req.ServiceEpoch, policies...)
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
