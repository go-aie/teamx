//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/go-aie/teamx/guidance"
	builtingitlab "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func replaceToolContribution(t *testing.T, m *roomManager, provider string, change func(*platforms.Tool)) {
	t.Helper()
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider == provider {
			change(d.Tool)
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	c, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	m.platformCatalog = c
}

func TestSelectedOrdinaryProcessAdapters(t *testing.T) {
	for _, provider := range []string{"gitlab", "scion"} {
		t.Run(provider, func(t *testing.T) {
			var m *roomManager
			var room roomSummary
			var svc *service
			var c managedPlatform
			var members []MemberState
			if provider == "scion" {
				m, room, svc, c, members, _ = scionRoomFixture(t)
				c = verifyScion(t, m, c)
			} else {
				m, room, svc, c, members = cliToolFixture(t, "printf selected")
			}
			bindCLITool(t, m, room.RoomIdentity, members[0], c, provider, 0)
			m.mu.Lock()
			expected, _, err := m.resolvePlatformAccountLocked(room.RoomIdentity, c.ID, provider)
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			arguments, prepares, helps := 0, 0, 0
			replaceToolContribution(t, m, provider, func(d *platforms.Tool) {
				args, prepare := d.Process.Arguments, d.Process.Prepare
				d.Process.Arguments = func(argv []string, restricted bool) (bool, error) { arguments++; return args(argv, restricted) }
				d.Process.Prepare = func(q platforms.ProcessRequest) (tool.Process, error) {
					prepares++
					if q.Environment.DataRoot != m.store.dir || q.Restricted != m.config.hostTools.restricted {
						t.Error("wrong Space/environment")
					}
					if q.Help {
						helps++
						if q.Account.PlatformID != "" || len(q.Process.Values) != 0 {
							t.Error("help acquired credentials")
						}
					} else if q.Account.PlatformID != c.ID || q.Account.Identity != expected.Identity || q.Account.PlatformVersion != expected.PlatformVersion {
						t.Error("wrong admitted account")
					}
					return prepare(q)
				}
			})
			client, endpoint := toolPipeServer(t, m)
			env := cliToolEnv(endpoint, svc, members[0])
			for _, args := range [][]string{{"--help"}, {"review", "ls"}} {
				var out, stderr bytes.Buffer
				err := runToolsWithClient(t.Context(), append([]string{"run", c.ToolEntryID}, args...), bytes.NewReader(nil), &out, &stderr, env, client)
				var exit *ExitError
				if err != nil && !(provider == "scion" && errors.As(err, &exit) && exit.Code == 23) {
					t.Fatal(err, stderr.String())
				}
				if out.Len() == 0 {
					t.Fatal("lost process output")
				}
			}
			assertActionCallsSettled(t, m)
			if arguments != 2 || prepares != 2 || helps != 1 {
				t.Fatal("selected process/settlement bypassed", arguments, prepares, helps)
			}
			replaceToolContribution(t, m, provider, func(d *platforms.Tool) { d.Process = nil })
			var out, stderr bytes.Buffer
			if err := runToolsWithClient(t.Context(), []string{"run", c.ToolEntryID, "--help"}, bytes.NewReader(nil), &out, &stderr, env, client); err == nil || prepares != 2 || m.platformCalls.Len() != 0 {
				t.Fatal("missing selected adapter fell back or leaked a call")
			}
		})
	}
}

func TestSelectedDocumentReaderAndMissingCapability(t *testing.T) {
	h := documentToolHarness(t)
	selected := h.m.connectionProviders["lark"]
	read := selected.Runtime.Reads.Document
	calls := 0
	selected.Runtime.Reads.Document = func(ctx context.Context, p platform.CLIProfile, account platform.AccountIdentity, url string) (json.RawMessage, error) {
		calls++
		if !h.m.mu.TryLock() {
			t.Error("native read holds core lock")
		} else {
			h.m.mu.Unlock()
		}
		if p != *h.c.CLIProfile || account != h.c.Validation.Account || url != "https://example.feishu.cn/wiki/Node" {
			t.Error("wrong exact reader scope")
		}
		return read(ctx, p, account, url)
	}
	h.m.connectionProviders["lark"] = selected
	client, endpoint := toolPipeServer(t, h.m)
	env := cliToolEnv(endpoint, h.svc, h.members[0])
	var out, stderr bytes.Buffer
	args := []string{"run", h.c.ToolEntryID, "docs", "fetch", "--url", "https://example.feishu.cn/wiki/Node"}
	if err := runToolsWithClient(t.Context(), args, bytes.NewReader(nil), &out, &stderr, env, client); err != nil || calls != 1 || h.m.platformCalls.Len() != 0 {
		t.Fatal(err, calls, stderr.String())
	}
	selected.Runtime.Reads.Document = nil
	h.m.connectionProviders["lark"] = selected
	if err := runToolsWithClient(t.Context(), args, bytes.NewReader(nil), &out, &stderr, env, client); err == nil || calls != 1 || h.m.platformCalls.Len() != 0 {
		t.Fatal("missing reader fell back or leaked a call")
	}
}

type observedGitLabReads struct {
	builtingitlab.Accounts
	read     func(context.Context, string, platform.AccessCredential, http.RoundTripper, string, url.Values, http.Header, int64) (gitlab.APIResponse, error)
	projects *int
}

func (r observedGitLabReads) ReadAPI(ctx context.Context, origin string, credential platform.AccessCredential, transport http.RoundTripper, path string, q url.Values, h http.Header, limit int64) (gitlab.APIResponse, error) {
	return r.read(ctx, origin, credential, transport, path, q, h, limit)
}
func (r observedGitLabReads) SelectionQuery(ctx context.Context, access platforms.SelectionAccess, q platforms.SelectionQuery) (platforms.SelectionQueryResult, error) {
	*r.projects++
	return r.Accounts.SelectionQuery(ctx, access, q)
}

func TestSelectedGitLabReadRuntimeUsesOriginalLease(t *testing.T) {
	m, room, _, c, _ := cliToolFixture(t, "exit 0")
	reads, projects := 0, 0
	selected := m.connectionProviders["gitlab"]
	selected.Runtime.Native = observedGitLabReads{projects: &projects, read: func(_ context.Context, origin string, credential platform.AccessCredential, _ http.RoundTripper, path string, _ url.Values, _ http.Header, _ int64) (gitlab.APIResponse, error) {
		reads++
		if !m.mu.TryLock() {
			t.Error("native read holds core lock")
		} else {
			m.mu.Unlock()
		}
		if origin != c.URL || credential.Token.Reveal() != "test-platform-secret" || path != "/projects" {
			t.Error("wrong exact OAuth lease")
		}
		return gitlab.APIResponse{Status: 200, Header: http.Header{}, Data: []byte(`[{"id":7,"name":"Project","path_with_namespace":"remote/project"}]`)}, nil
	}}
	reader := selected.Runtime.Native.(observedGitLabReads)
	selected.Runtime.AccountHTTP = func(ctx context.Context, origin string, credential platform.AccessCredential, transport http.RoundTripper, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
		r, err := reader.ReadAPI(ctx, origin, credential, transport, path, q, h, limit)
		return platforms.SelectionHTTPResponse{Data: r.Data, Header: r.Header, Status: r.Status, Bytes: r.Bytes}, err
	}
	selected.Queries["projects"] = platforms.BindAccountQuery(selected.Runtime)
	m.connectionProviders["gitlab"] = selected
	req := gitlabProjectsRequest{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, PlatformID: c.ID, PlatformVersion: c.Version}
	if w := managerHTTP(m, "/v1/platform/gitlab/projects", req); w.Code != 200 || reads != 1 || projects != 1 {
		t.Fatal(w.Code, w.Body.String(), reads, projects)
	}
	assertActionCallsSettled(t, m)
	selected.Runtime.AccountHTTP = nil
	m.connectionProviders["gitlab"] = selected
	if w := managerHTTP(m, "/v1/platform/gitlab/projects", req); w.Code == 200 || reads != 1 {
		t.Fatal("missing HTTP capability fell back")
	}
	assertActionCallsSettled(t, m)
	selected.Runtime.Native = struct{}{}
	selected.Queries["projects"] = nil
	m.connectionProviders["gitlab"] = selected
	if w := managerHTTP(m, "/v1/platform/gitlab/projects", req); w.Code == 200 || reads != 1 {
		t.Fatal("missing runtime fell back")
	}
	assertActionCallsSettled(t, m)
}

type observedScionReads struct {
	calls *int
	check func(scion.QueryScope)
}

func (r observedScionReads) ListRepositories(ctx context.Context, _ scion.NativeExecute, q scion.QueryScope, _, _ string) (scion.RepositoryPage, error) {
	*r.calls++
	if r.check != nil {
		r.check(q)
	}
	return scion.RepositoryPage{Repositories: []scion.Repository{}}, ctx.Err()
}
func (r observedScionReads) SelectionQuery(ctx context.Context, a platforms.SelectionAccess, q platforms.SelectionQuery) (platforms.SelectionQueryResult, error) {
	account := a.Account
	scope := scion.QueryScope{Owner: a.Owner, Target: a.Target, Binding: scionBinding(account), Profile: *account.CLIProfile, PlatformVersion: account.PlatformVersion}
	page, err := r.ListRepositories(ctx, nil, scope, q.Query, q.PageToken)
	return platforms.SelectionQueryResult{Candidates: page}, err
}
func TestSelectedScionRepositoryReader(t *testing.T) {
	m, room, _, c, members, _ := scionRoomFixture(t)
	c = verifyScion(t, m, c)
	calls := 0
	selected := m.connectionProviders["scion"]
	selected.Runtime.Native = observedScionReads{calls: &calls, check: func(q scion.QueryScope) {
		if !m.mu.TryLock() {
			t.Error("repository read holds core lock")
		} else {
			m.mu.Unlock()
		}
		if q.Owner != room.RoomIdentity || q.Profile != *c.CLIProfile || q.Binding.PlatformID != c.ID || q.Binding.Account != c.Validation.Account || q.PlatformVersion != c.Version {
			t.Error("wrong repository scope")
		}
	}}
	selected.Queries["repositories"] = platforms.BindAccountQuery(selected.Runtime)
	m.connectionProviders["scion"] = selected
	req := scionRepositoriesRequest{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, PlatformID: c.ID, PlatformVersion: c.Version, Target: inboxTarget(MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: members[0].AgentID, MembershipID: members[0].MembershipID})}
	if w := managerHTTP(m, "/v1/platform/scion/repositories", req); w.Code != 200 || calls != 1 {
		t.Fatal(w.Code, w.Body.String(), calls)
	}
	selected.Runtime.Native = struct{}{}
	selected.Queries["repositories"] = platforms.BindAccountQuery(selected.Runtime)
	m.connectionProviders["scion"] = selected
	if w := managerHTTP(m, "/v1/platform/scion/repositories", req); w.Code == 200 || calls != 1 {
		t.Fatal("missing runtime fell back")
	}
	assertActionCallsSettled(t, m)
}

func TestSelectedSavedTargetReaderAndMissingCapability(t *testing.T) {
	h := newLarkHarness(t)
	h.start()
	if err := h.deliver(); err != nil {
		t.Fatal(err)
	}
	member := h.members[0]
	id := MemberIdentity{RoomIdentity: h.room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
	if err := h.svc.store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: id, TurnNumber: 1, LastOfferedInboxSeq: 1, Turn: &TurnRecord{Number: 1, Status: "running", InboxSnapshotSeq: 1}}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h.m)
	defer server.Close()
	cli := contractCLI(t, server.URL, h.svc, id)
	var inbox agentReferenceInboxPage
	if err := cli([]string{"inbox", "read"}, &inbox); err != nil || len(inbox.Followups) != 1 {
		t.Fatal(err)
	}
	bindCLITool(t, h.m, h.room.RoomIdentity, member, h.c, "lark", 0)
	selected := h.m.connectionProviders["lark"]
	read := selected.Runtime.Reads.Target
	calls := 0
	selected.Runtime.Reads.Target = func(ctx context.Context, profile platform.CLIProfile, q platform.ReadTargetRequest, access platform.AccessContext) (json.RawMessage, error) {
		calls++
		if !h.m.mu.TryLock() {
			t.Error("native target read holds core lock")
		} else {
			h.m.mu.Unlock()
		}
		if profile != *h.c.CLIProfile || access.Account != h.c.Validation.Account || access.PlatformID != h.c.ID || q.Limits.Items != 25 {
			t.Error("wrong saved target account or limits")
		}
		return read(ctx, profile, q, access)
	}
	h.m.connectionProviders["lark"] = selected
	object := inbox.Followups[0].ObjectRef
	args := []string{"tools", "run", h.c.ToolEntryID, "read", "--object", object, "--target", object}
	var page larkTargetPage
	if err := cli(args, &page); err != nil || calls != 1 || len(page.Contents) == 0 {
		t.Fatal(err, calls)
	}
	assertActionCallsSettled(t, h.m)
	selected.Runtime.Reads.Target = nil
	h.m.connectionProviders["lark"] = selected
	if err := cli(args, &page); err == nil || calls != 1 {
		t.Fatal("missing saved-target reader fell back")
	}
	assertActionCallsSettled(t, h.m)
}

func TestScionAccountQueryWithoutSelectionOrNotifications(t *testing.T) {
	m, room, _, c, member, _ := scionNotificationHarness(t)
	var definition platforms.Definition
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider == "scion" {
			definition = d
		}
	}
	definition.Selection = nil
	definition.Sources = nil
	definition.Type.NotificationChannels = nil
	definition.Notifications = notification.Capabilities{}
	definition.RecoverNotificationsOnStart = false
	delete(definition.Guidance.Setup, "notifications")
	delete(definition.Guidance.Setup, "selection")
	definition.Guidance.MemberExamples = slices.DeleteFunc(definition.Guidance.MemberExamples, func(e guidance.MemberExample) bool {
		return e.Action == "notifications"
	})
	factories := []platforms.Factory{func() platforms.Definition { return definition }}
	// Retain unrelated selected schemas because this populated fixture already
	// contains their durable accounts. Only Scion loses the unrelated capabilities.
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider != "scion" {
			factories = append(factories, func() platforms.Definition { return d })
		}
	}
	catalog, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	dir := m.store.dir
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	m = testManagerWithCatalog(t, dir, managerTestProfiles(t), catalog)
	_ = eventLiveService(t, &eventHarness{m: m, room: room})
	if m.notifications.Source(scion.WorkitemsSourceID) != nil {
		t.Fatal("source still selected")
	}
	req := scionRepositoriesRequest{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, PlatformID: c.ID, PlatformVersion: c.Version, Target: inboxTarget(member)}
	w := managerHTTP(m, "/v1/platform/scion/repositories", req)
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("Owner/repo")) {
		t.Fatal("query borrowed Selection/notification", w.Code, w.Body.String())
	}
	assertActionCallsSettled(t, m)
}
