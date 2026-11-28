package room

import (
	"context"

	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func validScionSelectionInput(in platformSelectionInput) bool {
	if in.Kind == "repositories" {
		return in.Origin == "" && tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0 && scion.ValidRepositorySearch(in.Query)
	}
	if in.Kind != "account" || in.PlatformID != "" || in.PlatformVersion != 0 || in.Query != "" {
		return false
	}
	if in.Origin == "" {
		return true
	}
	_, normalized, err := registry.Normalize("Scion", in.Origin)
	return err == nil && normalized == in.Origin
}

func validScionSelectionDraft(in platformSelectionInput, d platformSelectionDraft) bool {
	if d.Workspace != nil && (in.Kind != "repositories" || d.Workspace.Version == 0) {
		return false
	}
	if len(d.ChatIDs) != 0 || d.GroupMessageMode != "" || d.ProjectID != 0 || d.ProjectPath != "" || d.EventsFilter != nil {
		return false
	}
	if in.Kind == "repositories" {
		return d.PlatformID == "" && d.PlatformVersion == 0 && d.Name == "" && (d.Repository == nil || d.Repository.Valid())
	}
	return d.Repository == nil && len(d.Name) <= 128 && (d.Name == "" || validText(d.Name)) && (d.PlatformID == "" && d.PlatformVersion == 0 || tool.OpaqueID(d.PlatformID) && d.PlatformVersion > 0)
}

func (m *roomManager) submitScionRepositorySelection(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (platformSelection, error) {
	if s.Draft.Repository == nil {
		return s, ErrRequest
	}
	m.mu.Lock()
	a, err := m.checkScionRepositoriesLocked(ctx, member.repositoriesRequest())
	m.mu.Unlock()
	if err != nil {
		return s, notificationRoomError(err)
	}
	q := scion.QueryScope{Owner: s.RoomIdentity, Target: platformMemberTarget(s.MemberIdentity), Binding: scionBinding(a), Profile: *a.CLIProfile, PlatformVersion: a.PlatformVersion}
	repo, err := scion.ReadRepository(ctx, m.executeScionNotification, q, s.Draft.Repository.Name)
	if err != nil {
		return s, notificationRoomError(err)
	}
	if repo != *s.Draft.Repository {
		return s, ErrConflict
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, err := m.selectionAfterReadLocked(ctx, req, s, member)
	if err != nil || current.Status == "completed" {
		return current, err
	}
	if s.Draft.Workspace != nil && s.Draft.Workspace.Enabled {
		cfg := scion.DefaultConfig(s.Input.PlatformID)
		cfg.Repository, cfg.Target = s.Draft.Repository.Name, platformMemberTarget(s.MemberIdentity)
		if err := m.reserveScionWorkspaceLocked(ctx, s.ID, s.ID, s.RoomIdentity, req.Caller.Author, cfg, *s.Draft.Workspace); err != nil {
			return s, err
		}
	}
	return m.finishSelectionLocked(current, "completed", req.Caller.Author)
}
func validScionSelectionResult(s platformSelection) bool {
	if s.Project != nil || len(s.Chats) != 0 {
		return false
	}
	if s.Status != "completed" {
		return true
	}
	if !s.Account.Valid() || s.Account.Provider != "scion" {
		return false
	}
	if s.Input.Kind == "account" {
		return s.Draft.PlatformID != "" && (s.Input.Origin == "" || s.Account.Instance == s.Input.Origin) && validText(s.Draft.Name)
	}
	return s.Draft.Repository != nil
}
func (m *roomManager) scionSelectionCandidatesLocked(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (any, error) {
	q := member.repositoriesRequest()
	q.Query, q.PageToken = req.Query, req.PageToken
	m.mu.Unlock()
	page, err := m.listScionRepositories(ctx, q)
	m.mu.Lock()
	if err == nil {
		err = m.checkSelectionCurrentLocked(ctx, req, s, member)
	}
	return page, err
}

func scionSelectionResultSummary(s platformSelection) string {
	object := map[string]string{"account": "账号", "repositories": "仓库"}[s.Input.Kind]
	return selectionOutcomeSummary(s, "Scion ", object)
}
