package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func selection() *platforms.Selection {
	return &platforms.Selection{ValidInput: validSelectionInput, ValidDraft: validSelectionDraft, ValidResult: validSelectionResult,
		Summary: func(s platforms.SelectionEvidence) string {
			return platforms.SelectionOutcome(s, "GitLab ", map[string]string{"account": "账号", "projects": "项目"}[s.Input.Kind])
		},
		Bind: platforms.BindSelectionQuery, Timeout: 40 * time.Second}
}
func validText(s string) bool { return strings.TrimSpace(s) != "" && utf8.ValidString(s) }
func validSelectionInput(in platforms.SelectionInput) bool {
	if in.Context != nil {
		return false
	}
	if in.Provider != "gitlab" || !gitlab.ValidProjectSearch(in.Query) {
		return false
	}
	if in.Kind == "account" {
		_, origin, err := registry.Normalize("GitLab", in.Origin)
		return err == nil && origin == in.Origin && in.PlatformID == "" && in.PlatformVersion == 0 && in.Query == ""
	}
	return in.Kind == "projects" && in.Origin == "" && tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0
}
func validSelectionDraft(in platforms.SelectionInput, d platforms.SelectionDraft) bool {
	if d.Native != nil {
		return false
	}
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
	if d.PlatformID != "" || d.PlatformVersion != 0 || d.Name != "" || d.ProjectID < 0 || (d.ProjectID == 0) != (d.ProjectPath == "") || d.ProjectPath != "" && (!validProjectPath(d.ProjectPath) || !strings.Contains(d.ProjectPath, "/")) {
		return false
	}
	if d.EventsFilter != nil {
		var filter gitlab.EventsFilter
		if !platforms.DecodeSelectionValue(*d.EventsFilter, &filter) {
			return false
		}
		_, err := gitlab.NormalizeEventsFilter(filter)
		return err == nil
	}
	return true
}
func validSelectionResult(s platforms.SelectionEvidence) bool {
	if len(s.Chats) != 0 || s.Input.Kind != "projects" && s.Project != nil {
		return false
	}
	var project gitlab.Project
	if s.Project != nil && !platforms.DecodeSelectionValue(*s.Project, &project) {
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
	return s.Project != nil && project.ID == s.Draft.ProjectID && project.Path == s.Draft.ProjectPath && project.Name != ""
}
func validProjectPath(value string) bool {
	if value == "" || len(value) > 2048 {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return false
			}
		}
	}
	return true
}

func (a Accounts) SelectionQuery(ctx context.Context, access platforms.SelectionAccess, q platforms.SelectionQuery) (platforms.SelectionQueryResult, error) {
	var result platforms.SelectionQueryResult
	if access.Read == nil || !gitlab.ValidProjectSearch(q.Query) {
		return result, registry.ErrRequest
	}
	read := gitlab.ReadAPI(func(ctx context.Context, path string, values url.Values, headers http.Header, limit int64) (gitlab.APIResponse, error) {
		r, err := access.Read(ctx, path, values, headers, limit)
		return gitlab.APIResponse{Data: r.Data, Header: r.Header, Status: r.Status, Bytes: r.Bytes}, err
	})
	if q.Submit {
		if q.Draft.ProjectID <= 0 {
			return result, registry.ErrRequest
		}
		p, err := a.GetProject(ctx, read, q.Draft.ProjectID)
		if err != nil {
			return result, err
		}
		if p.Path != q.Draft.ProjectPath {
			return result, registry.ErrConflict
		}
		result.Project = platforms.SelectionValue(p)
	} else {
		page := 1
		if q.PageToken != "" {
			n, err := strconv.Atoi(q.PageToken)
			if err != nil || n < 1 || n > 1000 {
				return result, registry.ErrRequest
			}
			page = n
		}
		p, err := a.ListProjects(ctx, read, strings.TrimSpace(q.Query), page)
		if err != nil {
			return result, err
		}
		result.Candidates = p
	}
	return result, nil
}

func validMemberAccount(a registry.Account) bool {
	return a.Identity.Provider == "gitlab" && a.Identity.Valid()
}

// projectSelectionPatch keeps an omitted filter distinct from an explicitly
// empty filter (all activity). Selecting a project never enables either source.
func projectSelectionPatch(s platforms.SelectionEvidence) (json.RawMessage, error) {
	if s.Status != "completed" || s.Input.Kind != "projects" || !validSelectionInput(s.Input) || !validSelectionDraft(s.Input, s.Draft) || !validSelectionResult(s) || s.Draft.ProjectID <= 0 {
		return nil, notification.ErrRequest
	}
	p := memberPatchWire{ProjectID: s.Draft.ProjectID, ProjectPath: s.Draft.ProjectPath}
	if s.Draft.EventsFilter != nil {
		if !platforms.DecodeSelectionValue(*s.Draft.EventsFilter, &p.EventsFilter) {
			return nil, notification.ErrRequest
		}
	}
	return json.Marshal(p)
}
