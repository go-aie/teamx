package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gitlabplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestAccountQueryAbsentRoutesAndCLI(t *testing.T) {
	m := testManagerWithCatalog(t, t.TempDir(), nil, emptyPlatformCatalog())
	for _, path := range []string{"/v1/platform/gitlab/projects", "/v1/platforms/projects", "/v1/platforms/member/projects"} {
		if w := managerHTTP(m, path, map[string]any{}); w.Code != http.StatusNotFound {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	var out bytes.Buffer
	offline := func(string) string { t.Fatal("offline help read environment"); return "" }
	if err := runPlatformsCLIWithCatalog(t.Context(), []string{"--help"}, &out, &out, offline, emptyPlatformCatalog()); err != nil || strings.Contains(out.String(), "projects") {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := runPlatformsCLIWithCatalog(t.Context(), []string{"projects", "--help"}, &out, &out, offline, emptyPlatformCatalog()); err == nil {
		t.Fatal("unselected CLI registered")
	}
	selected, err := platforms.NewCatalog(gitlabplatform.Definition)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runPlatformsCLIWithCatalog(t.Context(), []string{"projects", "--help"}, &out, &out, offline, selected); err != nil || !strings.Contains(out.String(), "--page-token") {
		t.Fatal(err, out.String())
	}
}

func TestAccountQueryLateResultsAndPhysicalCompletion(t *testing.T) {
	parallelFixtureTest(t)
	for _, change := range []string{"cancel", "timeout", "busy", "version", "member"} {
		t.Run(change, func(t *testing.T) {
			m, svc, _, member, _ := gitlabProjectSelectionFixture(t)
			if change == "timeout" {
				d := gitlabplatform.Definition()
				d.Queries.Operations[0].Timeout = 2 * time.Second
				c, e := platforms.NewCatalog(func() platforms.Definition { return d })
				if e != nil {
					t.Fatal(e)
				}
				m.platformCatalog = c
			}
			started, release := make(chan struct{}), make(chan struct{})
			canceled := make(chan struct{})
			released := false
			defer func() {
				if !released {
					close(release)
				}
			}()
			m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				stop := context.AfterFunc(r.Context(), func() { close(canceled) })
				defer stop()
				close(started)
				<-release // Deliberately model a transport that has not physically settled.
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`[{"id":7,"name":"Project","path_with_namespace":"team/project"}]`))}, nil
			})
			path := "/v1/platform/gitlab/projects"
			var body any = gitlabProjectsRequest{ServiceEpoch: m.epoch, RoomIdentity: svc.info.RoomIdentity, Caller: humanCaller, PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion}
			if change == "member" {
				path = "/v1/platforms/projects"
				body = platformMemberRequest{ServiceInfo: member.ServiceInfo, Caller: member.Caller, Input: &platformMemberInput{PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion}}
			}
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			req := httptest.NewRequest("POST", path, bytes.NewReader(raw)).WithContext(ctx)
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() { w := httptest.NewRecorder(); m.ServeHTTP(w, req); result <- w }()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("query did not start")
			}
			m.mu.Lock()
			switch change {
			case "busy":
				m.busy = true
			case "version":
				// Read-side version changes use the original registry writer.
				file, e := m.platforms.Load()
				if e != nil {
					m.mu.Unlock()
					t.Fatal(e)
				}
				for i := range file.Platforms {
					if file.Platforms[i].ID == member.Input.PlatformID {
						file.Platforms[i].Version++
					}
				}
				if e := m.store.save(m.platformsPathForTest(), file, 2<<20); e != nil {
					m.mu.Unlock()
					t.Fatal(e)
				}
			case "member":
				if m.platformMemberChanges == nil {
					m.platformMemberChanges = map[MemberIdentity]bool{}
				}
				m.platformMemberChanges[member.member()] = true
				m.cancelPlatformCallsLocked(func(c *platformCall) bool { return c.agentID == member.Caller.ID })
			}
			m.mu.Unlock()
			if change == "cancel" {
				cancel()
			}
			if change == "cancel" || change == "timeout" {
				select {
				case <-canceled:
				case <-time.After(3 * time.Second):
					t.Fatal("native context was not canceled")
				}
			}
			m.mu.Lock()
			pending := m.platformCalls.Len()
			m.mu.Unlock()
			if pending == 0 {
				t.Fatal("cancel or state change discarded unfinished Call")
			}
			select {
			case w := <-result:
				t.Fatal("published before physical completion", w.Code)
			default:
			}
			close(release)
			released = true
			var w *httptest.ResponseRecorder
			select {
			case w = <-result:
			case <-time.After(3 * time.Second):
				t.Fatal("query did not settle")
			}
			m.mu.Lock()
			m.busy = false
			delete(m.platformMemberChanges, member.member())
			m.mu.Unlock()
			if w.Code == 200 || strings.Contains(w.Body.String(), "team/project") {
				t.Fatal("late result disclosed", w.Code, w.Body.String())
			}
			assertActionCallsSettled(t, m)
			m.mu.Lock()
			selections, e := m.platformSelectionsLocked()
			m.mu.Unlock()
			if e != nil || len(selections) != 0 {
				t.Fatal("ordinary query created Selection", e)
			}
		})
	}
}

func TestAccountQueryPreservesAudienceDiagnosticsAndStrictRequests(t *testing.T) {
	m, svc, _, member, _ := gitlabProjectSelectionFixture(t)
	human := gitlabProjectsRequest{ServiceEpoch: m.epoch, RoomIdentity: svc.info.RoomIdentity, Caller: humanCaller, PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion}
	in := platformMemberRequest{ServiceInfo: member.ServiceInfo, Caller: member.Caller, Input: &platformMemberInput{PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion}}
	reads := 0
	for _, tc := range []struct {
		remote, status int
		code           string
	}{{401, 401, "credential"}, {403, 403, "permission_denied"}, {404, 404, "not_found"}, {429, 429, "rate_limited"}, {500, 502, "query_failed"}, {200, 502, "invalid_response"}} {
		m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
			reads++
			return &http.Response{StatusCode: tc.remote, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"private":"never expose"}`))}, nil
		})
		// The original human picker uses the general API error writer. The member
		// endpoint uses native read diagnostics; retain both existing wire contracts.
		w := managerHTTP(m, "/v1/platform/gitlab/projects", human)
		var failure apiError
		if w.Code != 500 || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Code != "failed" {
			t.Fatal("human diagnostic changed", tc.remote, w.Code, w.Body.String())
		}
		for _, path := range []string{"/v1/platforms/projects", "/v1/platforms/member/projects"} {
			w = managerHTTP(m, path, in)
			var code struct {
				Code string `json:"code"`
			}
			if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &code) != nil || code.Code != tc.code || strings.Contains(w.Body.String(), "private") {
				t.Fatal("member diagnostic changed", tc.remote, w.Code, w.Body.String())
			}
		}
		assertActionCallsSettled(t, m)
	}
	before := reads
	raw, _ := json.Marshal(human)
	for _, body := range []string{string(raw) + ` {}`, strings.TrimSuffix(string(raw), "}") + `,"unknown":1}`, strings.TrimSuffix(string(raw), "}") + `,"search":"` + strings.Repeat("x", 16<<10) + `"}`} {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("POST", "/v1/platform/gitlab/projects", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatal("invalid request accepted", w.Code, w.Body.String())
		}
	}
	for _, mutate := range []func(*platformMemberRequest){
		func(r *platformMemberRequest) { r.Caller = humanCaller },
		func(r *platformMemberRequest) { r.Caller.MembershipID = "stale" },
		func(r *platformMemberRequest) { r.ServiceEpoch = "stale" },
		func(r *platformMemberRequest) { r.Input.PlatformVersion++ },
		func(r *platformMemberRequest) { r.Input.Enabled = new(bool) },
		func(r *platformMemberRequest) { r.PageToken = "-1" },
		func(r *platformMemberRequest) { r.Query = "bad\nsearch" },
	} {
		bad := in
		input := *in.Input
		bad.Input = &input
		mutate(&bad)
		if w := managerHTTP(m, "/v1/platforms/projects", bad); w.Code == 200 {
			t.Fatal("invalid member query accepted")
		}
	}
	if reads != before {
		t.Fatal("invalid request reached native reader")
	}
	m.mu.Lock()
	m.busy = true
	m.mu.Unlock()
	for _, q := range []struct {
		path string
		body any
	}{{"/v1/platform/gitlab/projects", human}, {"/v1/platforms/projects", in}} {
		if w := managerHTTP(m, q.path, q.body); w.Code != 409 {
			t.Fatal("busy gate changed", w.Code, w.Body.String())
		}
	}
	m.mu.Lock()
	m.busy = false
	m.mu.Unlock()
	assertActionCallsSettled(t, m)
}

func TestAccountQueryExecutionAudience(t *testing.T) {
	m, svc, _, member, _ := gitlabProjectSelectionFixture(t)
	access, admin, _ := accessFixture(t)
	m.config.access = access
	handler := access.wrap(m)
	token, revoke, err := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: member.Caller})
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	in := platformMemberRequest{ServiceInfo: svc.info, Caller: member.Caller, Input: &platformMemberInput{PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion}}
	raw, _ := json.Marshal(in)
	w := accessRequest(handler, "POST", "/v1/platforms/projects", token, "", string(raw), nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "team/project") {
		t.Fatal("member execution route unavailable", w.Code, w.Body.String())
	}
	for _, path := range []string{"/v1/platform/gitlab/projects", "/v1/platforms/member/projects", "/v1/settings/save"} {
		if w := accessRequest(handler, "POST", path, token, "", string(raw), nil); w.Code != 403 {
			t.Fatal("execution route widened", path, w.Code, w.Body.String())
		}
	}
	human := gitlabProjectsRequest{ServiceEpoch: m.epoch, RoomIdentity: svc.info.RoomIdentity, Caller: humanCaller, PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion}
	human.Caller.ID = access.config.Access.OperatorID
	raw, _ = json.Marshal(human)
	if w := accessRequest(handler, "POST", "/v1/platform/gitlab/projects", admin, "", string(raw), nil); w.Code != 200 {
		t.Fatal("human route unavailable", w.Code, w.Body.String())
	}
	if executionPath("/v1/platforms/projects", emptyPlatformCatalog()) {
		t.Fatal("unselected execution route retained")
	}
}

func TestAccountQueryHostOwnsEnvelope(t *testing.T) {
	m, svc, _, member, _ := gitlabProjectSelectionFixture(t)
	d := gitlabplatform.Definition()
	decode := d.Queries.Operations[0].Decode
	d.Queries.Operations[0].Decode = func(raw json.RawMessage) (platforms.AccountQueryRequest, error) {
		req, err := decode(raw)
		req.Caller = humanCaller
		req.ServiceEpoch = m.epoch
		req.PlatformID = member.Input.PlatformID
		req.PlatformVersion = member.Input.PlatformVersion
		return req, err
	}
	c, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	m.platformCatalog = c
	req := gitlabProjectsRequest{ServiceEpoch: m.epoch, RoomIdentity: svc.info.RoomIdentity, Caller: humanCaller, PlatformID: member.Input.PlatformID, PlatformVersion: member.Input.PlatformVersion}
	if w := managerHTTP(m, "/v1/platform/gitlab/projects", req); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, mutate := range []func(*gitlabProjectsRequest){func(r *gitlabProjectsRequest) { r.Caller.Kind = "agent" }, func(r *gitlabProjectsRequest) { r.ServiceEpoch = "stale" }, func(r *gitlabProjectsRequest) { r.PlatformID = "missing" }, func(r *gitlabProjectsRequest) { r.PlatformVersion++ }} {
		bad := req
		mutate(&bad)
		if w := managerHTTP(m, "/v1/platform/gitlab/projects", bad); w.Code == 200 {
			t.Fatal("adapter rewrote host-owned envelope")
		}
	}
	assertActionCallsSettled(t, m)
}

func TestGitLabMemberProjectVerificationWithoutListContribution(t *testing.T) {
	m, _, _, req, _ := gitlabProjectSelectionFixture(t)
	d := gitlabplatform.Definition()
	d.Queries = nil
	catalog, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	m.platformCatalog = catalog
	selected := m.connectionProviders["gitlab"]
	selected.Queries = nil
	m.connectionProviders["gitlab"] = selected
	if w := managerHTTP(m, "/v1/platforms/projects", map[string]any{}); w.Code != http.StatusNotFound {
		t.Fatal("list contribution still registered", w.Code, w.Body.String())
	}
	req.Input.TodosEnabled = nil
	req.Input.EventsEnabled = boolPointer(true)
	req.Input.ProjectID, req.Input.ProjectPath = 7, "other/project"
	if w := managerHTTP(m, "/v1/platforms/member/notifications", req); w.Code != http.StatusConflict {
		t.Fatal("exact project mismatch accepted", w.Code, w.Body.String())
	}
	if v := gitlabMemberGet(t, m, req); v.NotificationVersion != 0 {
		t.Fatal("mismatch changed configuration", v)
	}
	req.Input.ProjectPath = "team/project"
	op := gitlabMemberApply(t, m, "notifications", req)
	if op.Status != "completed" || op.Project == nil || selectionProject(op.Project).ID != 7 || selectionProject(op.Project).Path != "team/project" {
		t.Fatal("member verification depends on listing", op)
	}
	m.mu.Lock()
	selections, err := m.platformSelectionsLocked()
	m.mu.Unlock()
	if err != nil || len(selections) != 0 {
		t.Fatal("member verification created a Selection", err)
	}
	assertActionCallsSettled(t, m)
}
