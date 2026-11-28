package room

import (
	"context"
	"strconv"
	"strings"

	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func validGitLabSelectionInput(in platformSelectionInput) bool {
	if !gitlab.ValidProjectSearch(in.Query) {
		return false
	}
	if in.Kind == "account" {
		_, origin, err := registry.Normalize("GitLab", in.Origin)
		return err == nil && origin == in.Origin && in.PlatformID == "" && in.PlatformVersion == 0 && in.Query == ""
	}
	return in.Kind == "projects" && in.Origin == "" && tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0
}
func validGitLabSelectionDraft(in platformSelectionInput, d platformSelectionDraft) bool {
	if d.Repository != nil || d.Workspace != nil || len(d.ChatIDs) != 0 || d.GroupMessageMode != "" {
		return false
	}
	if in.Kind == "account" {
		if d.ProjectID != 0 || d.ProjectPath != "" || d.EventsFilter != nil {
			return false
		}
		if d.Name != "" {
			name, _, err := registry.Normalize(d.Name, in.Origin)
			if err != nil || name != d.Name {
				return false
			}
		}
		return d.PlatformID == "" && d.PlatformVersion == 0 || tool.OpaqueID(d.PlatformID) && d.PlatformVersion > 0
	}
	if d.PlatformID != "" || d.PlatformVersion != 0 || d.Name != "" || d.ProjectID < 0 || (d.ProjectID == 0) != (d.ProjectPath == "") || d.ProjectPath != "" && (!workspaceProjectPath(d.ProjectPath) || !strings.Contains(d.ProjectPath, "/")) {
		return false
	}
	if d.EventsFilter != nil {
		_, err := gitlab.NormalizeEventsFilter(*d.EventsFilter)
		return err == nil
	}
	return true
}
func selectionProjectPage(token string) (int, error) {
	n, e := strconv.Atoi(token)
	if e != nil || n < 1 || n > 1000 {
		return 0, ErrRequest
	}
	return n, nil
}

func (m *roomManager) submitGitLabProjectSelection(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (platformSelection, error) {
	if s.Draft.ProjectID <= 0 {
		return s, ErrRequest
	}
	q := member.projectsRequest()
	q.verifyID, q.verifyPath = s.Draft.ProjectID, s.Draft.ProjectPath
	page, err := m.listGitLabProjects(ctx, q)
	if err != nil {
		return s, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, err := m.selectionAfterReadLocked(ctx, req, s, member)
	if err != nil || current.Status == "completed" {
		return current, err
	}
	current.Project = &page.Projects[0]
	return m.finishSelectionLocked(current, "completed", req.Caller.Author)
}
func validGitLabSelectionResult(s platformSelection) bool {
	if len(s.Chats) != 0 || s.Input.Kind != "projects" && s.Project != nil {
		return false
	}
	if s.Status != "completed" {
		return true
	}
	if !s.Account.Valid() || s.Account.Provider != "gitlab" {
		return false
	}
	if s.Input.Kind == "account" {
		return s.Draft.PlatformID != "" && s.Account.Instance == s.Input.Origin && validText(s.Draft.Name)
	}
	return s.Project != nil && s.Project.ID == s.Draft.ProjectID && s.Project.Path == s.Draft.ProjectPath && s.Project.Name != ""
}
func (m *roomManager) gitlabSelectionCandidatesLocked(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (any, error) {
	q := member.projectsRequest()
	q.Search = req.Query
	if req.PageToken != "" {
		n, err := selectionProjectPage(req.PageToken)
		if err != nil {
			return nil, err
		}
		q.Page = n
	}
	m.mu.Unlock()
	page, err := m.listGitLabProjects(ctx, q)
	m.mu.Lock()
	if err == nil {
		err = m.checkSelectionCurrentLocked(ctx, req, s, member)
	}
	return page, err
}

func gitlabSelectionResultSummary(s platformSelection) string {
	object := map[string]string{"account": "账号", "projects": "项目"}[s.Input.Kind]
	return selectionOutcomeSummary(s, "GitLab ", object)
}
