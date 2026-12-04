package gitlab

import (
	"fmt"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
	"github.com/go-aie/teamx/internal/workspace"
	workspacegit "github.com/go-aie/teamx/internal/workspace/git"
	"net/url"
	"strings"
	"unicode"
)

func normalizeWorkspace(source workspace.Source, binding *platform.ProjectBinding, suggestion bool) (workspace.Source, *platform.ProjectBinding, error) {
	var err error
	source, err = workspacegit.Normalize(source)
	if err != nil {
		return source, nil, notification.ErrRequest
	}
	if binding != nil {
		b := *binding
		if b.Provider != "gitlab" || source.URL == "" || !settings.ValidEventsProjectPath(b.Project) || !strings.Contains(b.Project, "/") {
			return workspace.Source{}, nil, fmt.Errorf("%w: GitLab binding requires a repository and project path", notification.ErrRequest)
		}
		u, err := nativeWorkspaceHTTPSURL(b.URL)
		if err != nil || (u.Path != "" && u.Path != "/") {
			return workspace.Source{}, nil, fmt.Errorf("%w: GitLab URL must be an HTTPS origin", notification.ErrRequest)
		}
		u.Path = ""
		b.URL = u.String()
		repo, _ := url.Parse(source.URL)
		if repo.Host != u.Host || strings.TrimSuffix(strings.TrimPrefix(repo.Path, "/"), ".git") != b.Project {
			return workspace.Source{}, nil, fmt.Errorf("%w: repository and GitLab project do not match", notification.ErrRequest)
		}
		if b.PlatformID != "" {
			if !tool.OpaqueID(b.PlatformID) ||
				(b.PlatformGeneration != "" && !tool.OpaqueID(b.PlatformGeneration)) || b.ProjectID < 0 ||
				(!suggestion && (b.PlatformGeneration == "" || b.ProjectID <= 0)) {
				return workspace.Source{}, nil, fmt.Errorf("%w: invalid workspace connection reference", notification.ErrRequest)
			}
		} else if !suggestion || b.PlatformGeneration != "" || b.ProjectID != 0 {
			return workspace.Source{}, nil, fmt.Errorf("%w: GitLab requires a platform connection", notification.ErrRequest)
		}
		binding = &b
	}
	return source, binding, nil
}
func nativeWorkspaceHTTPSURL(value string) (*url.URL, error) {
	u, e := url.Parse(value)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || len(value) > 4096 || strings.IndexFunc(value, unicode.IsSpace) >= 0 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return nil, notification.ErrRequest
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u, nil
}
