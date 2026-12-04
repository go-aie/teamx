package gitlab

import (
	"encoding/json"
	"flag"
	"strconv"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/registry"
)

const projectsHelp = "Usage: teamx platforms projects --platform-id ID --platform-version V [--query NAME --page-token PAGE]\nSearch the exact verified GitLab account; reuse the returned numeric page token.\nReturns JSON with native project IDs, exact paths and continuation. Permission errors and partial pages do not prove absence. Project activity uses one verified project per member/account; personal todos need no project or Workspace selection.\nExample: teamx platforms projects --platform-id ID --platform-version V --query NAME\nFlags:\n"

func projectQueries() *platforms.AccountQueries {
	return &platforms.AccountQueries{
		Operations: []platforms.AccountQuery{{OperationID: "projects", Timeout: 40 * time.Second, Decode: decodeProjects, MemberQuery: projectQuery, MemberResult: memberProjectsResult, Bind: platforms.BindAccountQuery}},
		Routes: []platforms.QueryRoute{
			{Method: "POST", Path: "/v1/platform/gitlab/projects", OperationID: "projects", Audience: platforms.QueryHuman},
			{Method: "POST", Path: "/v1/platforms/projects", OperationID: "projects", Audience: platforms.QueryMember},
			{Method: "POST", Path: "/v1/platforms/member/projects", OperationID: "projects", Audience: platforms.QueryMember},
		},
		Commands: []platforms.QueryCommand{{Name: "projects", Path: "/v1/platforms/projects", OperationID: "projects", Help: projectsHelp, Configure: configureProjects}},
	}
}
func decodeProjects(raw json.RawMessage) (platforms.AccountQueryRequest, error) {
	var in struct {
		platforms.QueryIdentity
		PlatformID      string `json:"platform_id"`
		PlatformVersion uint64 `json:"platform_version"`
		Search          string `json:"search,omitempty"`
		Page            int    `json:"page,omitempty"`
	}
	var req platforms.AccountQueryRequest
	if !platforms.DecodeSelectionValue(raw, &in) || !gitlab.ValidProjectSearch(in.Search) || in.Page < 0 || in.Page > 1000 {
		return req, registry.ErrRequest
	}
	page := in.Page
	if page == 0 {
		page = 1
	}
	req.QueryIdentity, req.PlatformID, req.PlatformVersion = in.QueryIdentity, in.PlatformID, in.PlatformVersion
	req.Query = platforms.AccountQueryInput{Query: strings.TrimSpace(in.Search), PageToken: strconv.Itoa(page)}
	return req, nil
}
func projectQuery(query, token string) (platforms.AccountQueryInput, error) {
	if !gitlab.ValidProjectSearch(query) {
		return platforms.AccountQueryInput{}, registry.ErrRequest
	}
	if token != "" {
		n, e := strconv.Atoi(token)
		if e != nil || n < 1 || n > 1000 {
			return platforms.AccountQueryInput{}, registry.ErrRequest
		}
	}
	return platforms.AccountQueryInput{Query: strings.TrimSpace(query), PageToken: token}, nil
}
func memberProjectsResult(a registry.Account, result platforms.AccountQueryResult) any {
	page, ok := result.Candidates.(gitlab.ProjectPage)
	if !ok {
		return nil
	}
	return struct {
		PlatformID      string                   `json:"platform_id"`
		PlatformVersion uint64                   `json:"platform_version"`
		Account         platform.AccountIdentity `json:"account"`
		gitlab.ProjectPage
	}{a.PlatformID, a.PlatformVersion, a.Identity, page}
}
func configureProjects(f *flag.FlagSet) func(platforms.QueryIdentity) any {
	var in struct {
		platforms.QueryIdentity
		Input struct {
			PlatformID          string `json:"platform_id"`
			PlatformVersion     uint64 `json:"platform_version"`
			NotificationVersion uint64 `json:"notification_version"`
		} `json:"input"`
		Query     string `json:"query,omitempty"`
		PageToken string `json:"page_token,omitempty"`
	}
	f.StringVar(&in.Input.PlatformID, "platform-id", "", "exact verified connection ID")
	f.Uint64Var(&in.Input.PlatformVersion, "platform-version", 0, "observed connection version")
	f.StringVar(&in.Query, "query", "", "name search (optional)")
	f.StringVar(&in.PageToken, "page-token", "", "exact continuation token")
	return func(id platforms.QueryIdentity) any { in.QueryIdentity = id; return in }
}
