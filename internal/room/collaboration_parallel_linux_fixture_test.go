//go:build linux && e2e

package room

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/app/platforms"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Only the identity provider is controlled. These fixtures use registered
// owners/Spaces and the production multi-user runtime, SRT, CLI and model.
type restrictedCollaborationReal struct {
	t               *testing.T
	output, release string
	startup         startupConfig
	config          serviceConfig
	factories       spaceFactories
	s               *spaceServer
	active          atomic.Pointer[spaceServer]
	server          *httptest.Server
}
type restrictedCollaborationOwner struct {
	f           *restrictedCollaborationReal
	name, space string
	cookie      *http.Cookie
	caller      Caller
	m           *roomManager
	source      roomSummary
	sourceSeq   uint64
	account     managedPlatform
}

func newRestrictedCollaborationReal(t *testing.T) *restrictedCollaborationReal {
	t.Helper()
	origin, _, _ := scionRealInputs(t)
	output := imageRealOutput(t)
	source, err := readStartupConfig(os.Getenv("TEAMX_SCION_CONFIG"), true, false)
	if err != nil || source.Runtime == nil || source.Models == nil {
		t.Fatal("copied model source required", err)
	}
	model, err := source.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	release := os.Getenv("TEAMX_HOSTED_RELEASE")
	helper := filepath.Join(release, "bin", "teamx")
	home := filepath.Join(output, "home")
	if err := makeDurableDir(home); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	_ = server.Listener.Close()
	server.Listener, err = net.Listen("tcp4", os.Getenv("TEAMX_R42_LISTEN"))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://" + server.Listener.Addr().String()
	modelURL, _ := url.Parse(model.BaseURL)
	descriptor, err := srt.InstalledConfig(release, []string{output}, []string{origin, modelURL.Scheme + "://" + modelURL.Host, endpoint})
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(output, "execution", filepath.Base(release)+".json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
		t.Fatal(err)
	}
	writeR22JSON(t, manifest, descriptor)
	launcher := *source.Runtime
	launcher.DSH.BinaryPath, launcher.DSH.BinaryArgs = filepath.Join(release, "bin/dsh"), nil
	startup := freshAccessConfig(t, home)
	startup.Runtime = &launcher
	startup.Deployment.Mode = "multi-user"
	startup.Deployment.Authentication = externalAuthConfig{Provider: "fixture", AllowedSubjects: []string{"alice", "bob"}}
	if err := startup.resolveLogin(hostedTestApplication().Deployment); err != nil {
		t.Fatal(err)
	}
	startup.Deployment.Execution.Kind, startup.Deployment.Execution.Manifest = "srt", manifest
	startup.Server.AccessMode, startup.Server.PublicBaseURL = accessLocal, ""
	startup.Server.RemoteEnabled = new(false)
	// A deployed installation already owns these physical private roots.
	// Create the probe's equivalents before the SRT startup inspection.
	if startup.Server.DataDir != nil {
		if err := makeDurableDir(*startup.Server.DataDir); err != nil {
			t.Fatal(err)
		}
	}
	if err := selectAgentExecution(t.Context(), &startup, endpoint); err != nil {
		t.Fatal("production multi-user selection", err)
	}
	if err := prepareFirstAccess(startup); err != nil {
		t.Fatal(err)
	}
	access, err := newServerAccess(startup, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	factories := personalDeployment(nil).factories
	if err := startup.bindLogin(&factories); err != nil {
		t.Fatal(err)
	}
	config := serviceConfig{access: access, settings: newSystemSettings(startup), platformCatalog: defaultPlatformCatalog(),
		execution: startup.execution, hostTools: hostToolPolicy{restricted: true},
		platformBinDir: filepath.Join(release, "bin"), teamsSource: filepath.Join(release, "share/teamx/teams"),
		environment: []string{"PATH=/usr/bin:/bin"}, maxTurns: 32, dshTurnTimeout: 6 * time.Minute,
		unifiedInputs: true, inboxMode: source.Server.InboxMode, endpoint: endpoint, cliPath: helper}
	hosted, err := newHostedSpaceServer(t.Context(), startup, config, factories, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	s := hosted

	f := &restrictedCollaborationReal{t: t, output: output, release: release, startup: startup, config: config, factories: factories, s: s, server: server}
	f.active.Store(s)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.active.Load().ServeHTTP(w, r) })
	server.Start()
	t.Cleanup(func() {
		if err := f.s.closeWithTimeout(); err != nil {
			t.Error("candidate settlement", err)
		}
		server.Close()
	})

	return f
}

func (f *restrictedCollaborationReal) owner(name string, configure bool) *restrictedCollaborationOwner {
	t := f.t
	t.Helper()
	cookie, user, space := hostedLogin(t, f.s, name)
	f.s.start(spaceRecordForTest(t, f.s, space), nil, spaceAddress(f.server.Listener.Addr().String()))
	if configure {
		runtime := waitR3SpaceSetup(t, f.s, space)
		source, err := readStartupConfig(os.Getenv("TEAMX_SCION_CONFIG"), true, false)
		if err != nil {
			t.Fatal(err)
		}
		model, err := source.Models.resolve(modelSelection{Mode: "default"})
		if err != nil {
			t.Fatal(err)
		}
		key, err := (&modelCredentials{dir: filepath.Join(filepath.Dir(source.path), "model-credentials")}).get(model.CredentialRef)
		if err != nil {
			t.Fatal("copied model credential unavailable")
		}
		input := setupModelInput{RuntimeEpoch: runtime.RuntimeEpoch, RequestID: "r42-model-" + name, ExpectedVersion: 1, ModelParameters: model.ModelParameters.clone(), APIKey: key.Value}
		if w := hostedRequest(f.s, spaceRoute(space)+"/v1/setup/model", input, cookie, ""); w.Code != 202 {
			t.Fatal("model setup", w.Code, w.Body.String())
		}
	}
	runtime, validation := waitResetLinuxModel(t, f.s, space)
	if validation != "validated" {
		t.Fatal(validation)
	}
	if runtime.OwnerUserID != user.UserID || runtime.SpaceID != space || !runtime.manager.collaborationProviderAvailable("scion") {
		t.Fatal("formal candidate binding missing")
	}
	return &restrictedCollaborationOwner{f: f, name: name, space: space, cookie: cookie, caller: Caller{Author: Author{Kind: "human", ID: user.UserID}}, m: runtime.manager}
}
func (o *restrictedCollaborationOwner) request(path string, body, result any) {
	t := o.f.t
	t.Helper()
	waitR3ManagerIdle(t, o.m)
	w := hostedRequest(o.f.s, spaceRoute(o.space)+path, body, o.cookie, "")
	if w.Code < 200 || w.Code >= 300 || result != nil && json.Unmarshal(w.Body.Bytes(), result) != nil {
		t.Fatal(path, w.Code, w.Body.String())
	}
}
func (o *restrictedCollaborationOwner) open(room roomSummary, id string) *service {
	t := o.f.t
	t.Helper()
	var op roomOpen
	o.request("/v1/rooms/open", roomOpenRequest{ServiceEpoch: o.m.epoch, Caller: o.caller, RoomIdentity: room.RoomIdentity, OpenID: id}, &op)

	until := time.Now().Add(90 * time.Second)
	for {
		query := url.Values{"service_epoch": {o.m.epoch}, "caller_id": {o.caller.ID}, "open_id": {id}}
		o.request("/v1/rooms/open?"+query.Encode(), nil, &op)
		if op.Status == "failed" {
			t.Fatal("Room open operation failed", op.Error)
		}
		if op.Status == "completed" {
			o.m.mu.Lock()
			svc, _ := o.m.runtimeServiceLocked(room.RoomIdentity)
			o.m.mu.Unlock()
			if svc == nil {
				t.Fatal("completed Room open has no service")
			}
			return svc
		}
		if time.Now().After(until) {
			t.Fatal("Room open operation did not settle", op.Status)
		}
		time.Sleep(100 * time.Millisecond)
	}

}
func (o *restrictedCollaborationOwner) initialize() {
	t := o.f.t
	t.Helper()
	o.request("/v1/rooms/create", roomCreateRequest{ServiceEpoch: o.m.epoch, Caller: o.caller, roomSelection: roomSelection{CreateID: "r42-source-" + o.name, TeamID: "software-development"}}, &o.source)
	svc := o.open(o.source, "source-open")
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range state.Members {
		if _, err := svc.control(t.Context(), apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
			t.Fatal(err)
		}
	}
	post, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: o.source.RoomIdentity, Caller: o.caller, ClientMessageID: "r42-authority", Text: "Run the isolated R4.2 parallel collaboration acceptance in the demo repository and task branches; preserve main."})
	if err != nil {
		t.Fatal(err)
	}
	o.sourceSeq = post.Seq
	origin, _, subject := scionRealInputs(t)
	profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), Executable: filepath.Join(o.f.release, "bin/scn"), CLIVersion: scion.CLIVersion}
	private := filepath.Join(o.m.store.dir, "scion-profiles", profile.Profile)
	credentials, err := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_CREDENTIALS"))
	if err != nil || os.MkdirAll(private, 0700) != nil || os.WriteFile(filepath.Join(private, "credentials.json"), credentials, 0600) != nil {
		t.Fatal("copied profile unavailable")
	}
	o.request("/v1/platforms/save", managedPlatformRequest{ServiceEpoch: o.m.epoch, Caller: o.caller, ID: strings.Repeat("d", 32), Name: "R4.2 isolated demo", Provider: "scion", URL: origin, CLIProfile: profile}, &o.account)
	o.account = verifyScion(t, o.m, o.account)
	if o.account.Validation.Account.ID.Value != subject {
		t.Fatal("wrong account")
	}
}
func (o *restrictedCollaborationOwner) execute(args ...string) []byte {
	t := o.f.t
	t.Helper()
	var data []byte
	_, err := o.m.readQueryAccount(t.Context(), "scion", platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: o.source.RoomIdentity, ServiceEpoch: o.m.epoch}, Caller: o.caller}, PlatformID: o.account.ID, PlatformVersion: o.account.Version}, false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
		var e error
		data, e = a.Execute(ctx, args...)
		return e
	})
	if err != nil {
		t.Fatal("isolated native operation", err)
	}
	return data
}
func (o *restrictedCollaborationOwner) apply(room roomSummary, branch string) {
	t := o.f.t
	t.Helper()
	origin, repo, _ := scionRealInputs(t)
	id, err := newOpaqueID()
	if err != nil {
		t.Fatal(err)
	}
	o.request("/v1/workspace/apply", workspaceApplyRequest{ServiceEpoch: o.m.epoch, Caller: o.caller, RoomIdentity: room.RoomIdentity, OperationID: id, ExpectedVersion: 1, PlatformVersion: o.account.Version, Target: workspaceConfig{Repository: &workspaceRepository{Kind: "scion", URL: origin + "/" + repo, Branch: branch}, Binding: &workspaceBinding{Provider: "scion", URL: origin, Project: repo, PlatformID: o.account.ID}}}, nil)
	waitR3ManagerIdle(t, o.m)
	o.m.mu.Lock()
	defer o.m.mu.Unlock()
	for _, op := range o.m.index.WorkspaceOperations {
		if op.OperationID == id {
			if op.Status != "completed" {
				t.Fatal("workspace", op.Status, op.ErrorCode)
			}
			return
		}
	}
	t.Fatal("missing workspace operation")
}
func (f *restrictedCollaborationReal) restart() {
	t := f.t
	t.Helper()
	if err := f.s.closeWithTimeout(); err != nil {
		t.Fatal("hosted shutdown", err)
	}
	access, err := newServerAccess(f.startup, f.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	f.config.access, f.config.settings = access, newSystemSettings(f.startup)
	f.s, err = newHostedSpaceServer(t.Context(), f.startup, f.config, f.factories, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	f.active.Store(f.s)
}
