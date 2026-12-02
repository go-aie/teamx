//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gitlabapp "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkapp "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	scionapp "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

var platformMatrixSets = []string{"gitlab-lark-scion", "none", "gitlab", "lark", "scion", "gitlab-lark", "gitlab-scion", "lark-scion"}

type matrixSource struct {
	notification.Source
	runners *atomic.Int32
}

func (s matrixSource) NewRunner(h notification.StepHost) notification.Runner {
	s.runners.Add(1)
	return s.Source.NewRunner(h)
}

type matrixObservation struct {
	binds, starts map[string]int
	programs      map[string]*atomic.Int32
	sources       map[notification.SourceID]notification.Source
	runners       map[notification.SourceID]*atomic.Int32
	native        map[string]any
}

// Observe the actual selected factories, startup callbacks, program callbacks
// and source runners. No fake connection/source lifecycle replaces production.
func platformMatrixCatalog(t *testing.T, set string) (*platforms.Catalog, *matrixObservation) {
	t.Helper()
	o := &matrixObservation{
		binds: map[string]int{}, starts: map[string]int{}, programs: map[string]*atomic.Int32{},
		sources: map[notification.SourceID]notification.Source{}, runners: map[notification.SourceID]*atomic.Int32{}, native: map[string]any{},
	}
	var factories []platforms.Factory
	for _, factory := range []platforms.Factory{gitlabapp.Definition, larkapp.Definition, scionapp.Definition} {
		d := factory()
		provider := d.Type.Provider
		if !slices.Contains(strings.Split(set, "-"), provider) {
			continue
		}
		bind := d.Connection.Bind
		o.programs[provider] = &atomic.Int32{}
		if provider == "lark" {
			bind = func() platforms.ConnectionRuntime {
				return larkapp.BindAccounts(larkapp.NewConnectionRuntime(lark.NewClientFactory(0, 0, 0)))
			}
		}
		d.Connection.Bind = func() platforms.ConnectionRuntime {
			o.binds[provider]++
			r := bind()
			o.native[provider] = r.Native
			if start := r.Start; start != nil {
				r.Start = func(e platforms.ConnectionEnvironment) error { o.starts[provider]++; return start(e) }
			}
			if program := r.Program; program != nil {
				r.Program = func(e platforms.ConnectionEnvironment, p *platform.CLIProfile) (tool.Definition, error) {
					o.programs[provider].Add(1)
					return program(e, p)
				}
			}
			return r
		}
		for i := range d.Sources {
			s := &d.Sources[i]
			id, bind := s.ID, s.BindExecution
			o.runners[id] = &atomic.Int32{}
			s.BindExecution = func(source notification.Source, h notification.RuntimeHost, e platforms.NotificationExecution) (notification.Runtime, error) {
				r, err := bind(source, h, e)
				if err == nil {
					if e.Runtime.Native == nil || e.Runtime.Native != o.native[provider] || o.sources[id] != nil {
						t.Error("missing or duplicate selected runtime binding", id)
					}
					o.sources[id] = r.Source
					r.Source = matrixSource{r.Source, o.runners[id]}
				}
				return r, err
			}
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	c, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.binds) != 0 || len(o.sources) != 0 {
		t.Fatal("static catalog acquired runtime")
	}
	return c, o
}

func TestPlatformMatrixStartupResourceIsolation(t *testing.T) {
	for _, set := range platformMatrixSets {
		t.Run(set, func(t *testing.T) {
			catalog, observed := platformMatrixCatalog(t, set)
			m, err := openRoomManagerWithCatalog(t.TempDir(), 7, nil, catalog)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := m.close(); err != nil {
					t.Error(err)
				}
			})
			m.config.hostTools.restricted = true
			m.config.environment = []string{"PATH=/must-not-search"}
			for provider, variable := range map[string]string{"gitlab": "TEAMX_GITLAB_BIN", "lark": "TEAMX_LARK_BIN", "scion": "TEAMX_SCION_BIN"} {
				value := "invalid-relative-program"
				if _, selected := m.connectionProviders[provider]; selected {
					value = filepath.Join(t.TempDir(), "unused-program")
				}
				m.config.environment = append(m.config.environment, variable+"="+value)
			}
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := m.startPlatformConnections(home); err != nil {
				t.Fatal("startup inspected an excluded program", err)
			}
			if err := m.notifications.Start(); err != nil {
				t.Fatal(err)
			}
			for _, provider := range []string{"gitlab", "lark", "scion"} {
				_, selected := m.connectionProviders[provider]
				want := 0
				if selected {
					want = 1
				}
				programCalls := int32(0)
				if count := observed.programs[provider]; count != nil {
					programCalls = count.Load()
				}
				if observed.binds[provider] != want || programCalls != 0 {
					t.Fatal("unexpected factory/program acquisition", provider, observed)
				}
				starts := 0
				if selected && provider == "lark" {
					starts = 1
				}
				if observed.starts[provider] != starts {
					t.Fatal("unexpected native startup", provider)
				}
				if !selected {
					if _, err := m.platformProgram(provider, nil); err == nil {
						t.Fatal("excluded program accepted", provider)
					}
					for _, root := range []string{home, m.store.dir} {
						for _, relative := range []string{"platform-cli/" + provider, provider + "-profiles"} {
							if _, err := os.Stat(filepath.Join(root, relative)); !errors.Is(err, os.ErrNotExist) {
								t.Fatal("excluded private resource", provider, err)
							}
						}
					}
				}
			}
			for id, count := range observed.runners {
				if count.Load() != 0 {
					t.Fatal("empty account set started worker", id)
				}
			}
			if m.platformCalls.Len() != 0 {
				t.Fatal("startup acquired execution Call")
			}
		})
	}
}

// Exercise populated combinations through their original account/notification
// owners, close them, then recover actual workers on the same selected catalog.
// These small chains complement, rather than repeat, the detailed provider tests.
func TestPlatformMatrixPopulatedRecovery(t *testing.T) {
	for _, set := range platformMatrixSets {
		if set == "none" {
			continue
		} // Fresh empty startup is covered above and by the public executable.
		t.Run(set, func(t *testing.T) {
			catalog, observed := platformMatrixCatalog(t, set)
			profiles := managerTestProfiles(t)
			m := testManagerWithCatalog(t, t.TempDir(), profiles, catalog)
			m.config.unifiedInputs = true
			room := managerCreateWithMembers(t, m, "matrix", 1)
			_, snapshot := readManagedRoom(t, m, room)
			member := snapshot.Members[0]
			id := notificationMemberIdentity(room.RoomIdentity, member)
			svc := eventLiveService(t, &eventHarness{m: m, room: room})
			if svc.store.catalog != catalog {
				t.Fatal("service substituted complete catalog")
			}
			clock := &eventTestClock{now: time.Now().UTC().Truncate(time.Second)}
			m.notifications.Clock = clock.get
			var keys []notification.Key
			var tools []managedPlatform
			var overrides []tool.Definition
			if _, selected := m.connectionProviders["gitlab"]; selected {
				c := platformTestSave(t, m, platformTestRequest(m))
				bin := filepath.Join(t.TempDir(), "gitlab-tool")
				if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf 'matrix tool output\\n'\n"), 0700); err != nil {
					t.Fatal(err)
				}
				overrides = append(overrides, tool.Definition{Name: "gitlab", Provider: "gitlab", Version: "fixture", Executable: bin})
				tools = append(tools, c)
				m.platformProject = func(context.Context, string, string, workspaceSecret) (int64, error) { return 7, nil }
				s, err := m.configureEventsSubscription(t.Context(), notification.Key{Owner: room.RoomIdentity, Source: gitlab.EventsSourceID}, 0, gitlab.EventsConfig{Enabled: true, PlatformID: c.ID, Project: "remote/project", Target: inboxTarget(id)})
				if err != nil {
					t.Fatal(err)
				}
				keys = append(keys, s.Metadata().Key)
				s2, err := m.configureTodosSubscription(t.Context(), notification.Key{Owner: room.RoomIdentity, Source: gitlab.TodosSourceID}, 0, gitlab.TodosConfig{Enabled: true, PlatformID: c.ID, Target: inboxTarget(id)})
				if err != nil {
					t.Fatal(err)
				}
				keys = append(keys, s2.Metadata().Key)
			}
			if _, selected := m.connectionProviders["lark"]; selected {
				h := newLarkHarnessForRoom(t, m, room, svc, snapshot.Members)
				m.notifications.Clock = clock.get
				stamp := strconv.FormatInt(clock.get().UnixMilli(), 10)
				message := lark.Message{ID: "om_matrix", ChatID: "oc_chat", Type: "text", Created: stamp, Updated: stamp, Sender: lark.Sender{ID: "ou_sender", IDType: "open_id", Type: "user"}}
				message.Body.Content = `{"text":"matrix saved message"}`
				writeJSONFixture(t, filepath.Join(h.dir, "messages.json"), []lark.Message{message})
				s, err := m.configureLarkSubscription(t.Context(), notification.Key{Owner: room.RoomIdentity, Source: lark.MessagesSourceID}, 0, lark.Config{Enabled: true, PlatformID: h.c.ID, Private: lark.PrivateConfig{Enabled: true, Scope: "specified", ChatIDs: []string{"oc_chat"}}, Target: inboxTarget(id)})
				if err != nil {
					t.Fatal(err)
				}
				keys = append(keys, s.Metadata().Key)
				tools = append(tools, h.c)
			}
			if _, selected := m.connectionProviders["scion"]; selected {
				dir := t.TempDir()
				fixture := strings.Replace(scionNotificationFixture, "assert 'SCION_TOKEN' not in os.environ", "if '--help' in args:\n print('matrix scion help');sys.exit()\nassert 'SCION_TOKEN' not in os.environ", 1)
				for name, body := range map[string]string{"scn": fixture, "mode": "ok"} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
						t.Fatal(err)
					}
				}
				p := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), CLIVersion: scion.CLIVersion, Executable: filepath.Join(dir, "scn")}
				scionWriteCredential(t, m, p.Profile, "alice")
				c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("d", 32), Name: "Scion", Provider: "scion", URL: "https://scion.invalid", CLIProfile: p})
				c = verifyScion(t, m, c)
				m.toolCatalog = append(m.toolCatalog, scion.Definition(p.Executable))
				cfg := scion.DefaultConfig(c.ID)
				cfg.Repository, cfg.Target, cfg.BackfillSeconds = "Owner/repo", inboxTarget(id), 86400
				s, err := m.configureScionSubscription(t.Context(), notification.Key{Owner: room.RoomIdentity, Source: scion.WorkitemsSourceID}, 0, cfg)
				if err != nil {
					t.Fatal(err)
				}
				keys = append(keys, s.Metadata().Key)
				tools = append(tools, c)
			}
			m.toolCatalog = append(m.toolCatalog, overrides...)
			overrides = slices.Clone(m.toolCatalog)
			for _, c := range tools {
				bindCLITool(t, m, room.RoomIdentity, member, c, c.Provider, 0)
			}
			// Freeze all fixture query times before background workers begin.
			clock.add(3 * time.Second)
			before := map[notification.Key]notification.Metadata{}
			for _, key := range keys {
				s, ok := m.notifications.StateLocked(key)
				if !ok {
					t.Fatal("configured state missing", key)
				}
				before[key] = s.Metadata()
			}
			connections, err := os.ReadFile(m.platformsPathForTest())
			if err != nil {
				t.Fatal(err)
			}
			root := m.store.dir
			if err := m.close(); err != nil {
				t.Fatal(err)
			}
			// A new binding/source/manager, never Start on the stopped instance.
			catalog, observed = platformMatrixCatalog(t, set)
			m = testManagerWithCatalog(t, root, profiles, catalog)
			m.config.unifiedInputs, m.toolCatalog = true, overrides
			m.notifications.Clock = clock.get
			for key, meta := range before {
				s, ok := m.notifications.StateLocked(key)
				if !ok || s.Metadata() != meta {
					t.Fatal("reopen changed subscription identity/progress", key)
				}
			}
			after, err := os.ReadFile(m.platformsPathForTest())
			if err != nil || !bytes.Equal(connections, after) {
				t.Fatal("reopen rewrote account evidence", err)
			}
			svc = eventLiveService(t, &eventHarness{m: m, room: room})
			if svc.store.catalog != catalog {
				t.Fatal("reopened service substituted catalog")
			}
			for key, source := range observed.sources {
				s, _ := m.notifications.StateLocked(notification.Key{Owner: room.RoomIdentity, Source: key, SubscriptionID: findMatrixSubscription(keys, key)})
				switch native := source.(type) {
				case *gitlab.EventsSource:
					state := s.(gitlab.EventsState)
					pages := &eventPages{events: []gitlab.Event{{ID: 1, ProjectID: 7, Kind: "push", Action: "pushed to", CreatedAt: state.Baseline, Branch: "main", Author: gitlab.EventAuthor{Username: "alice"}, SHA: strings.Repeat("a", 40)}}}
					native.Prepare = func(context.Context, string, gitlab.Binding) (gitlab.EventFetcher, int64, error) {
						return pages, 7, nil
					}
				case *gitlab.TodosSource:
					h := &todoHarness{baseline: s.(gitlab.TodosState).Baseline}
					pages := &todoTestPages{pending: []gitlab.Todo{h.todo(1, 0, "pending")}}
					native.Prepare = func(context.Context, string, RoomIdentity, gitlab.TodosQueryScope) (gitlab.TodoFetcher, error) {
						return pages, nil
					}
				}
			}
			client, endpoint := toolPipeServer(t, m)
			for _, c := range tools {
				var out, stderr bytes.Buffer
				if err := runToolsWithClient(t.Context(), []string{"run", c.ToolEntryID, "--help"}, bytes.NewReader(nil), &out, &stderr, cliToolEnv(endpoint, svc, member), client); err != nil || out.Len() == 0 {
					t.Fatal("reopened selected tool", c.Provider, err, stderr.String())
				}
			}
			if err := m.notifications.Start(); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(15 * time.Second)
			for {
				page := inboxRoutingPreview(t, svc, id)
				if len(page.Entries) == len(keys) {
					break
				}
				if time.Now().After(deadline) {
					for _, key := range keys {
						s, _ := m.notifications.StateLocked(key)
						t.Logf("%+v: %+v", key.Source, s)
					}
					t.Fatalf("restored workers delivered %d of %d inputs", len(page.Entries), len(keys))
				}
				time.Sleep(10 * time.Millisecond)
			}
			// Stop joins real queries and deliveries before checking their durable
			// output and the exact set of recovered workers.
			if err := m.notifications.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			page := inboxRoutingPreview(t, svc, id)
			providers := map[string]bool{}
			channels := map[notification.SourceID]int{}
			for _, entry := range page.Entries {
				providers[entry.Item.Provider] = true
				channels[notification.SourceID{Provider: entry.Item.Provider, Channel: entry.Item.Channel}]++
			}
			for _, c := range tools {
				if !providers[c.Provider] {
					t.Fatal("missing selected source input", c.Provider)
				}
			}
			for _, key := range keys {
				if observed.runners[key.Source].Load() != 1 || channels[key.Source] != 1 {
					t.Fatal("worker/input not recovered exactly once", key.Source)
				}
			}
			bindings := map[string]int{}
			for p := range providers {
				bindings[p] = 1
			}
			if m.platformCalls.Len() != 0 || !reflect.DeepEqual(observed.binds, bindings) {
				t.Fatal("shared binding or execution settlement changed")
			}
		})
	}
}

func findMatrixSubscription(keys []notification.Key, source notification.SourceID) string {
	for _, key := range keys {
		if key.Source == source {
			return key.SubscriptionID
		}
	}
	return ""
}

func TestSavedLarkUnknownActionRequiresSelectedCapability(t *testing.T) {
	f := newLarkReplyContract(t)
	f.grant(t)
	v := f.resolve(t, f.page.Entries[0].Source.TargetRef)
	f.unknown = true
	q := f.request(t, v.TargetRef)
	r, err := f.run(q)
	if err != nil || r.Status != "unknown" || f.calls.Load() != 1 {
		t.Fatal("fixture did not persist ambiguous action", r, err)
	}
	dir := f.h.svc.store.dir
	if err := f.h.m.close(); err != nil {
		t.Fatal(err)
	}
	before := savedInputFiles(t, dir)
	empty, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	missing := savedOfflineCatalog(t, larkapp.Definition, func(d *platforms.Definition) {
		delete(d.References.Actions, platform.OperationMessageReply)
	})
	for _, catalog := range []*platforms.Catalog{empty, missing} {
		store, err := openStoreWithCatalog(dir, f.id.RoomID, nil, catalog)
		if store != nil {
			store.Close()
		}
		if !errors.Is(err, ErrVersion) || !strings.Contains(err.Error(), "unresolved action") {
			t.Fatal("unknown action accepted without capability", err)
		}
		if !reflect.DeepEqual(before, savedInputFiles(t, dir)) {
			t.Fatal("rejected open changed business evidence")
		}
	}
	store, err := openStoreWithCatalog(dir, f.id.RoomID, nil, savedOfflineCatalog(t, larkapp.Definition, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.loadActionTargetLocked(f.id, q.TargetRef); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, savedInputFiles(t, dir)) || f.calls.Load() != 1 {
		t.Fatal("offline reopen changed or replayed ambiguous action")
	}
}
