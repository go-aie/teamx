package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	accountplatform "github.com/go-aie/teamx/testdata/account-platform"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/platform/account"
)

type observedAccountEndpoint struct {
	accountplatform.Endpoint
	verify             func(context.Context, string, platform.CLIProfile) platform.Validation
	read               func(context.Context, platform.CLIProfile, platform.AccountIdentity, platformtools.MessageReadRequest) (json.RawMessage, error)
	reads, verifies    atomic.Int32
	collect            func(context.Context, platform.CLIProfile, platform.AccountIdentity) error
	comment            func(context.Context, platform.CLIProfile, platform.AccountIdentity, platform.TargetActionRequest) (platform.TargetActionResult, error)
	collects, comments atomic.Int32
}

func (n *observedAccountEndpoint) Verify(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
	n.verifies.Add(1)
	if n.verify != nil {
		return n.verify(ctx, origin, p)
	}
	return n.Endpoint.Verify(ctx, origin, p)
}
func (n *observedAccountEndpoint) Messages(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, q platformtools.MessageReadRequest) (json.RawMessage, error) {
	n.reads.Add(1)
	if n.read != nil {
		return n.read(ctx, p, a, q)
	}
	return n.Endpoint.Messages(ctx, p, a, q)
}

func (n *observedAccountEndpoint) Collect(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity) error {
	n.collects.Add(1)
	if n.collect != nil {
		return n.collect(ctx, p, a)
	}
	return n.Endpoint.Collect(ctx, p, a)
}
func (n *observedAccountEndpoint) Comment(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, q platform.TargetActionRequest) (platform.TargetActionResult, error) {
	n.comments.Add(1)
	if n.comment != nil {
		return n.comment(ctx, p, a, q)
	}
	return n.Endpoint.Comment(ctx, p, a, q)
}

type accountExtensionFixture struct {
	m        *roomManager
	svc      *service
	room     roomSummary
	members  []MemberState
	provider string
	native   *observedAccountEndpoint
}

func newAccountExtensionFixture(t *testing.T, provider string, native *observedAccountEndpoint) *accountExtensionFixture {
	t.Helper()
	if native == nil {
		native = &observedAccountEndpoint{Endpoint: accountplatform.Endpoint{Provider: provider}}
	}
	selected, err := extension.Compose(extension.Extension{Name: provider, Accounts: []account.Declaration{accountplatform.Declaration(provider, native)}})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := extensions.Catalog(selected)
	if err != nil {
		t.Fatal(err)
	}
	if native.verifies.Load() != 0 || native.reads.Load() != 0 {
		t.Fatal("static factory performed native work")
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	room := managerCreateWithMembers(t, m, "account-extension", 2)
	_, snap := readManagedRoom(t, m, room)
	svc := eventLiveService(t, &eventHarness{m: m, room: room})
	return &accountExtensionFixture{m, svc, room, snap.Members, provider, native}
}
func (f *accountExtensionFixture) connection(t *testing.T, account string) managedPlatform {
	t.Helper()
	id, _ := newOpaqueID()
	p := accountplatform.Profile(f.provider, account)
	req := managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: id, Name: account, Provider: f.provider, URL: "https://accounts.invalid", CLIProfile: &p}
	w := managerHTTP(f.m, "/v1/platforms/save", req)
	var c managedPlatform
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	w = managerHTTP(f.m, "/v1/platforms/verify", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: c.ID, Version: c.Version})
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || c.Validation.Status != "valid" {
		t.Fatal(w.Code, w.Body.String())
	}
	return c
}
func (f *accountExtensionFixture) request(t *testing.T, member int, c managedPlatform, enabled bool) platformMemberRequest {
	t.Helper()
	id, _ := newOpaqueID()
	source, err := f.svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: f.room.RoomIdentity, Caller: humanCaller, ClientMessageID: id, Text: "Enable the exact controlled account tool"})
	if err != nil {
		t.Fatal(err)
	}
	return platformMemberRequest{ServiceInfo: f.svc.info, Caller: agentCaller(f.members[member].AgentID, f.members[member].MembershipID), OperationID: id, SourceSeq: source.Seq, Input: &platformMemberInput{PlatformID: c.ID, PlatformVersion: c.Version, Enabled: &enabled, ExpectedBindingRevision: new(uint64(0))}}
}
func (f *accountExtensionFixture) enable(t *testing.T, member int, c managedPlatform) platformMemberRequest {
	t.Helper()
	req := f.request(t, member, c, true)
	w := managerHTTP(f.m, "/v1/platforms/member/tool", req)
	var op platformMemberOperation
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &op) != nil || op.Status != "completed" {
		t.Fatal(w.Code, w.Body.String())
	}
	return req
}
func (f *accountExtensionFixture) run(t *testing.T, member int, entry string, args ...string) (string, error) {
	t.Helper()
	client, endpoint := toolPipeServer(t, f.m)
	var out, stderr bytes.Buffer
	err := runToolsWithClient(t.Context(), append([]string{"run", entry}, args...), strings.NewReader(""), &out, &stderr, cliToolEnv(endpoint, f.svc, f.members[member]), client)
	return out.String(), err
}

func TestAccountExtensionNormalEntrypointsAndIsolation(t *testing.T) {
	for _, provider := range []string{"controlled", "another-platform"} {
		t.Run(provider, func(t *testing.T) {
			f := newAccountExtensionFixture(t, provider, nil)
			a, b := f.connection(t, "alice"), f.connection(t, "bob")
			req := f.enable(t, 0, a)
			f.enable(t, 1, b)
			before, _ := os.ReadFile(f.m.toolBindingsPath(f.room.RoomIdentity))
			w := managerHTTP(f.m, "/v1/platforms/member/tool", req)
			var op platformMemberOperation
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &op) != nil || op.Status != "completed" {
				t.Fatal(w.Code, w.Body.String())
			}
			after, _ := os.ReadFile(f.m.toolBindingsPath(f.room.RoomIdentity))
			if !bytes.Equal(before, after) {
				t.Fatal("retry rewrote bindings")
			}
			view := gitlabMemberGet(t, f.m, req)
			if !view.ToolEnabled || view.Tool == nil || view.Tool.ToolType != provider+"-reader" || view.BindingRevision == 0 {
				t.Fatal(view)
			}
			client, endpoint := toolPipeServer(t, f.m)
			for _, command := range [][]string{{"list"}, {"skill", a.ToolEntryID}} {
				var output bytes.Buffer
				if err := runToolsWithClient(t.Context(), command, strings.NewReader(""), &output, io.Discard, cliToolEnv(endpoint, f.svc, f.members[0]), client); err != nil || !strings.Contains(output.String(), a.ToolEntryID) {
					t.Fatal(command, err, output.String())
				}
			}
			var listing bytes.Buffer
			if err := runPlatformConnectWithClient(t.Context(), []string{"list"}, &listing, io.Discard, cliToolEnv(endpoint, f.svc, f.members[0]), client); err != nil || !strings.Contains(listing.String(), a.ID) || !strings.Contains(listing.String(), b.ID) {
				t.Fatal("selected connection discovery", err, listing.String())
			}
			if out, err := f.run(t, 0, a.ToolEntryID, "--help"); err != nil || !strings.Contains(out, a.ToolEntryID) || f.native.reads.Load() != 0 {
				t.Fatal(out, err)
			}
			for i, c := range []managedPlatform{a, b} {
				out, err := f.run(t, i, c.ToolEntryID, "read", "--limit", "2")
				if err != nil || !strings.Contains(out, c.Name+"/one") || strings.Contains(out, []string{"bob/", "alice/"}[i]) || !strings.Contains(out, `"next":"page-2"`) {
					t.Fatal(out, err)
				}
				out, err = f.run(t, i, c.ToolEntryID, "read", "--cursor", "page-2")
				if err != nil || !strings.Contains(out, c.Name+"/three") || !strings.Contains(out, `"complete":true`) {
					t.Fatal(out, err)
				}
			}
			if out, err := f.run(t, 0, b.ToolEntryID, "read"); err == nil {
				t.Fatal("cross-member account executed", out)
			}
			if out, err := f.run(t, 0, provider, "read"); err == nil {
				t.Fatal("provider alias executed", out)
			}
			if out, err := f.run(t, 0, a.ToolEntryID, "read", "--limit", "4"); err == nil {
				t.Fatal("unbounded query accepted", out)
			}
			if f.m.platformCalls.Len() != 0 {
				t.Fatal("call leaked")
			}
			// Plain HTTP member input rejects foreign native fields before saving.
			bad := f.request(t, 0, a, true)
			bad.Input.AddChatIDs = []string{"native-field"}
			if w := managerHTTP(f.m, "/v1/platforms/member/tool", bad); w.Code != 400 {
				t.Fatal(w.Code, w.Body.String())
			}
			bad = f.request(t, 0, a, true)
			bad.Input.PlatformVersion++
			if w := managerHTTP(f.m, "/v1/platforms/member/tool", bad); w.Code != 409 {
				t.Fatal(w.Code, w.Body.String())
			}
			// Account changes use the normal connection writer and its impact evidence.
			p := accountplatform.Profile(provider, "bob")
			w = managerHTTP(f.m, "/v1/platforms/save", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: a.ID, Version: a.Version, Name: a.Name, Provider: provider, URL: a.URL, CLIProfile: &p, ReferencedRooms: []RoomIdentity{f.room.RoomIdentity}})
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			if out, err := f.run(t, 0, a.ToolEntryID, "read"); err == nil {
				t.Fatal("rotated credentials reused old validation", out)
			}
			if _, err := os.Stat(filepath.Join(f.m.store.dir, "platform-cli", "lark")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("unselected credential root acquired", err)
			}
		})
	}
}

func TestAccountExtensionCLIInitialEnableAndReopen(t *testing.T) {
	f := newAccountExtensionFixture(t, "controlled", nil)
	c := f.connection(t, "alice")
	req := f.request(t, 0, c, true)
	client, endpoint := toolPipeServer(t, f.m)
	var out bytes.Buffer
	args := []string{"member", "tool", "--platform-id", c.ID, "--platform-version", strconv.FormatUint(c.Version, 10), "--binding-revision", "0", "--enabled", "true", "--operation-id", req.OperationID, "--source-seq", strconv.FormatUint(req.SourceSeq, 10)}
	if err := runPlatformConnectWithClient(t.Context(), args, &out, &out, cliToolEnv(endpoint, f.svc, f.members[0]), client); err != nil {
		t.Fatal(err, out.String())
	}
	var receipt platformMemberOperation
	if json.Unmarshal(out.Bytes(), &receipt) != nil || receipt.Status != "completed" {
		t.Fatal(out.String())
	}
	dir, catalog := f.m.store.dir, f.m.platformCatalog
	if err := f.m.close(); err != nil {
		t.Fatal(err)
	}
	reopened := testManagerWithCatalog(t, dir, managerTestProfiles(t), catalog)
	svc := eventLiveService(t, &eventHarness{m: reopened, room: f.room})
	f.m, f.svc = reopened, svc
	req.ServiceInfo = svc.info
	w := managerHTTP(reopened, "/v1/platforms/member/status", platformMemberRequest{ServiceInfo: svc.info, Caller: req.Caller, OperationID: req.OperationID})
	if w.Code != 200 || !strings.Contains(w.Body.String(), receipt.ID) {
		t.Fatal(w.Code, w.Body.String())
	}
	if text, err := f.run(t, 0, c.ToolEntryID, "read"); err != nil || !strings.Contains(text, "alice/one") {
		t.Fatal(text, err)
	}
}

func TestAccountExtensionRevocationRejectsLateRead(t *testing.T) {
	started, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	n := &observedAccountEndpoint{Endpoint: accountplatform.Endpoint{Provider: "controlled"}}
	n.read = func(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, q platformtools.MessageReadRequest) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		<-release
		return n.Endpoint.Messages(context.Background(), p, a, q)
	}
	f := newAccountExtensionFixture(t, "controlled", n)
	c := f.connection(t, "alice")
	req := f.enable(t, 0, c)
	client, endpoint := toolPipeServer(t, f.m)
	env := cliToolEnv(endpoint, f.svc, f.members[0])
	done := make(chan error, 1)
	var out bytes.Buffer
	go func() {
		done <- runToolsWithClient(context.Background(), []string{"run", c.ToolEntryID, "read"}, strings.NewReader(""), &out, io.Discard, env, client)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("read did not start")
	}
	v := gitlabMemberGet(t, f.m, req)
	disable := f.request(t, 0, c, false)
	disable.Input.ExpectedBindingRevision = &v.BindingRevision
	result := make(chan int, 1)
	go func() { result <- managerHTTP(f.m, "/v1/platforms/member/tool", disable).Code }()
	// Cancellation is observable, but binding change still joins native/output.
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("read was not cancelled")
	}
	select {
	case code := <-result:
		t.Fatal("revocation returned before native settlement", code)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-done:
		if err == nil || out.Len() != 0 {
			t.Fatal("late read escaped", err, out.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("read did not settle")
	}
	select {
	case code := <-result:
		if code != http.StatusOK {
			t.Fatal(code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("revocation did not settle")
	}
	if f.m.platformCalls.Len() != 0 {
		t.Fatal("calls remain")
	}
}

func TestAccountExtensionMissingReaderAndInvalidResults(t *testing.T) {
	for _, kind := range []string{"missing", "invalid", "oversize", "credential"} {
		t.Run(kind, func(t *testing.T) {
			n := &observedAccountEndpoint{Endpoint: accountplatform.Endpoint{Provider: "controlled"}}
			n.read = func(context.Context, platform.CLIProfile, platform.AccountIdentity, platformtools.MessageReadRequest) (json.RawMessage, error) {
				switch kind {
				case "invalid":
					return json.RawMessage(`invalid`), nil
				case "oversize":
					return json.RawMessage(`"` + strings.Repeat("x", 4<<20) + `"`), nil
				case "credential":
					return nil, platform.ErrCredential
				}
				return nil, nil
			}
			f := newAccountExtensionFixture(t, "controlled", n)
			c := f.connection(t, "alice")
			f.enable(t, 0, c)
			if kind == "missing" {
				selected := f.m.connectionProviders["controlled"]
				selected.Runtime.Reads.Messages = nil
				f.m.connectionProviders["controlled"] = selected
			}
			if text, err := f.run(t, 0, c.ToolEntryID, "read"); err == nil || text != "" {
				t.Fatal(text, err)
			}
			if kind == "credential" {
				file, err := f.m.platforms.Load()
				if err != nil || file.Platforms[0].Validation.Status != "failed" {
					t.Fatal(file, err)
				}
			}
		})
	}
}

func TestAccountExtensionSavedToolSwitchUsesDeclaredType(t *testing.T) {
	f := newAccountExtensionFixture(t, "controlled", nil)
	c := f.connection(t, "alice")
	f.enable(t, 0, c)
	for _, enabled := range []bool{false, true} {
		req := currentMemberRequest(f.request(t, 0, c, enabled))
		w := managerHTTP(f.m, "/v1/platforms/member/tool", currentMemberWire(t, req))
		var op platformMemberOperation
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &op) != nil || op.Status != "completed" {
			t.Fatal(w.Code, w.Body.String())
		}
		v := gitlabMemberGet(t, f.m, platformMemberRequest{ServiceInfo: f.svc.info, Caller: req.Caller, Input: &platformMemberInput{PlatformID: c.ID, PlatformVersion: c.Version}})
		if v.ToolEnabled != enabled {
			t.Fatal(v)
		}
	}
}

func TestAccountExtensionVerificationRejectsCancelledOrStaleResults(t *testing.T) {
	for _, kind := range []string{"cancelled", "stale"} {
		t.Run(kind, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			n := &observedAccountEndpoint{Endpoint: accountplatform.Endpoint{Provider: "controlled"}}
			f := newAccountExtensionFixture(t, "controlled", n)
			c := f.connection(t, "alice")
			n.verify = func(_ context.Context, origin string, p platform.CLIProfile) platform.Validation {
				close(started)
				<-release
				return n.Endpoint.Verify(context.Background(), origin, p)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := f.m.verifyPlatform(ctx, managedPlatformRequest{ID: c.ID, Version: c.Version})
				done <- err
			}()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("verification did not start")
			}
			if kind == "cancelled" {
				cancel()
			} else {
				w := managerHTTP(f.m, "/v1/platforms/save", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: c.ID, Version: c.Version, Name: "renamed", Provider: c.Provider, URL: c.URL})
				if w.Code != 200 {
					t.Fatal(w.Code, w.Body.String())
				}
			}
			close(release)
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("late verification committed")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("verification did not settle")
			}
			if f.m.platformCalls.Len() != 0 {
				t.Fatal("verification call leaked")
			}
		})
	}
}

func TestAccountExtensionSubjectChangeInvalidatesSavedAccess(t *testing.T) {
	n := &observedAccountEndpoint{Endpoint: accountplatform.Endpoint{Provider: "controlled"}}
	f := newAccountExtensionFixture(t, "controlled", n)
	c := f.connection(t, "alice")
	f.enable(t, 0, c)
	n.verify = func(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
		v := n.Endpoint.Verify(ctx, origin, p)
		v.Account.ID.Value = "replacement-subject"
		return v
	}
	w := managerHTTP(f.m, "/v1/platforms/verify", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: c.ID, Version: c.Version})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if text, err := f.run(t, 0, c.ToolEntryID, "read"); err == nil || text != "" {
		t.Fatal("subject replacement read old account", err, text)
	}
}

func TestAccountExtensionPermissionDeniedDoesNotSwitchAccount(t *testing.T) {
	n := &observedAccountEndpoint{Endpoint: accountplatform.Endpoint{Provider: "controlled"}}
	var profiles []string
	n.read = func(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, q platformtools.MessageReadRequest) (json.RawMessage, error) {
		profiles = append(profiles, p.Profile)
		if p.Profile == "alice" {
			return nil, &platformtools.ReadError{Status: http.StatusForbidden, Body: json.RawMessage(`{"code":"permission_denied"}`)}
		}
		return n.Endpoint.Messages(ctx, p, a, q)
	}
	f := newAccountExtensionFixture(t, "controlled", n)
	a, b := f.connection(t, "alice"), f.connection(t, "bob")
	f.enable(t, 0, a)
	f.enable(t, 0, b)
	if out, err := f.run(t, 0, a.ToolEntryID, "read"); err == nil || out != "" {
		t.Fatal("denied account read", out, err)
	}
	if out, err := f.run(t, 0, b.ToolEntryID, "read"); err != nil || !strings.Contains(out, "bob/one") {
		t.Fatal(out, err)
	}
	if strings.Join(profiles, ",") != "alice,bob" || n.reads.Load() != 2 || n.verifies.Load() != 2 {
		t.Fatal("implicit account fallback", profiles, n.reads.Load(), n.verifies.Load())
	}
}
