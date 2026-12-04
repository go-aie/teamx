package room

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	gitlabplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	scionplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// This producer uses the real Scion collector and strict native codec, with
// local query responses. No CLI, credentials or remote system is involved.
type savedScionHost struct{ state scion.State }

func (h *savedScionHost) Read(context.Context) (notification.State, notification.Scope, error) {
	b, _ := json.Marshal(scion.QueryScope{Binding: h.state.Binding, Owner: h.state.RoomIdentity, SubscriptionID: h.state.SubscriptionID, Target: h.state.Config.Target, Profile: platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), Executable: "/absent/scn", CLIVersion: scion.CLIVersion}})
	return h.state.Clone(), notification.Scope{Data: b}, nil
}
func (h *savedScionHost) Commit(s notification.State) error  { h.state = s.(scion.State); return nil }
func (*savedScionHost) Now() time.Time                       { return time.Unix(1010, 0).UTC() }
func (*savedScionHost) Jitter(d time.Duration) time.Duration { return d }
func (*savedScionHost) Limits() notification.Limits          { return notification.DefaultLimits() }
func (*savedScionHost) ConsumeForce() bool                   { return false }
func savedScionItem(t *testing.T, id MemberIdentity) notification.Item {
	t.Helper()
	binding := scion.Binding{PlatformID: strings.Repeat("a", 32), Generation: strings.Repeat("b", 32), Account: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "scion", Instance: "https://scion.invalid"}, ID: platform.ExternalID{Namespace: "scion:subject", Value: "alice"}}, CredentialVersion: 1, Fingerprint: strings.Repeat("d", 64)}
	config := scion.DefaultConfig(binding.PlatformID)
	config.Repository = "Owner/repo"
	config.Target = inboxTarget(id)
	config.BackfillStart = time.Unix(1000, 0).UTC()
	state, err := scion.Configure(id.RoomIdentity, nil, binding, config, scion.RepositoryEvidence{Name: "Owner/repo", Created: 100}, time.Unix(1010, 0))
	if err != nil {
		t.Fatal(err)
	}
	h := &savedScionHost{state: state}
	source := &scion.Source{Execute: func(_ context.Context, _ scion.QueryScope, args ...string) ([]byte, error) {
		if args[1] == "repo" {
			return []byte(`{"schema":"scion.cli.repos/v1","repos":[{"schema":"scion.cli.repo/v1","name":"Owner/repo","created_at_ms":100}],"truncated":false}`), nil
		}
		return []byte(`{"schema":"scion.cli.issue-list/v1","repo":"Owner/repo","issues":[{"schema":"scion.cli.issue/v1","repo":"Owner/repo","number":1,"title":"Saved issue","author":"alice","state":"open","created_at_ms":1000000,"updated_at_ms":1000000,"body":"saved body"}],"truncated":false}`), nil
	}}
	runner := source.NewRunner(h)
	runner.Step(t.Context())
	runner.Step(t.Context())
	items := h.state.PendingItems()
	if len(items) != 1 {
		t.Fatalf("native producer: %+v", h.state)
	}
	return items[0]
}

func savedInputFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err == nil {
			rel, _ := filepath.Rel(dir, path)
			files[rel] = string(b)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

type offlineSavedSource struct{ notification.Source }

func (offlineSavedSource) NewRunner(notification.StepHost) notification.Runner {
	panic("offline source runner")
}

func savedOfflineCatalog(t *testing.T, factory platforms.Factory, mutate func(*platforms.Definition)) *platforms.Catalog {
	t.Helper()
	c, err := platforms.NewCatalog(func() platforms.Definition {
		d := factory()
		if mutate != nil {
			mutate(&d)
		}
		for i := range d.Sources {
			original := d.Sources[i].New
			d.Sources[i].New = func() notification.Source { return offlineSavedSource{original()} }
			d.Sources[i].Bind = func(notification.Source, notification.RuntimeHost) (notification.Runtime, error) {
				panic("offline runtime binding")
			}
			d.Sources[i].BindExecution = func(notification.Source, notification.RuntimeHost, platforms.NotificationExecution) (notification.Runtime, error) {
				panic("offline execution binding")
			}
		}
		d.Connection.Bind = func() platforms.ConnectionRuntime { panic("offline account binding") }
		return d
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSavedPlatformInputsOfflineAndMissingCodec(t *testing.T) {
	for _, tc := range []struct {
		name    string
		factory platforms.Factory
		item    func(*testing.T, MemberIdentity) notification.Item
	}{
		{"gitlab-events", gitlabplatform.Definition, func(_ *testing.T, id MemberIdentity) notification.Item {
			return storedGitLab(id, "events", "events", "7", "42", "saved events")
		}},
		{"gitlab-todos", gitlabplatform.Definition, func(_ *testing.T, id MemberIdentity) notification.Item {
			return storedGitLab(id, "todos", "todos", "7", "42", "saved todos")
		}},
		{"lark-messages", larkplatform.Definition, func(_ *testing.T, id MemberIdentity) notification.Item {
			item := storedLark(id, "message", "oc_saved", "saved chat", "omt_saved", "saved message")
			item.Content.Conversation.Type = "group"
			return item
		}},
		{"scion-workitems", scionplatform.Definition, savedScionItem},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, session := unifiedReaderFixture(t, 0)
			id := session.storage.id
			item := tc.item(t, id)
			ref := receiveHistoryItem(t, session, item)
			session = nextHistoryTurn(t, h, session)
			_, confirm, err := session.readPage(h.ctx, inputstream.ReadRequest{Turn: session.execution.Turn, Stream: ref, ID: "saved-formal"}, session.renderInputPage)
			if err != nil {
				t.Fatal(err)
			}
			if err := confirm(h.ctx); err != nil {
				t.Fatal(err)
			}
			dir := h.store.dir
			if err := h.rt.Close(h.ctx); err != nil {
				t.Fatal(err)
			}
			h.rt = nil
			if err := h.store.Close(); err != nil {
				t.Fatal(err)
			}
			before := savedInputFiles(t, dir)
			empty, _ := platforms.NewCatalog()
			missing := savedOfflineCatalog(t, tc.factory, func(d *platforms.Definition) {
				d.Notifications.Input = nil
				// Shared input declares use of this same codec. Remove its
				// contribution too, then exercise the saved-data rejection gate.
				for i := range d.Sources {
					d.Sources[i].SharedProjectInput = nil
				}
			})
			future := savedOfflineCatalog(t, tc.factory, func(d *platforms.Definition) {
				d.Notifications.Input.Codec = futureSavedCodec{d.Notifications.Input.Codec}
			})
			for _, c := range []*platforms.Catalog{empty, missing, future} {
				store, err := openStoreWithCatalog(dir, id.RoomID, nil, c)
				if store != nil {
					store.Close()
				}
				if !errors.Is(err, inputstream.ErrVersion) {
					t.Fatalf("missing/incompatible codec: %v", err)
				}
				if !reflect.DeepEqual(before, savedInputFiles(t, dir)) {
					t.Fatal("rejection changed saved evidence")
				}
			}
			selected := savedOfflineCatalog(t, tc.factory, nil)
			store, err := openStoreWithCatalog(dir, id.RoomID, nil, selected)
			if err != nil {
				t.Fatal(err)
			}
			h.store = store
			if !reflect.DeepEqual(before, savedInputFiles(t, dir)) {
				t.Fatal("offline open changed saved evidence")
			}
			p, err := store.openPlatformInputStorage(id, notificationAdaptersFor(nil, selected))
			if err != nil {
				t.Fatal(err)
			}
			snap, err := p.repository.Snapshot(item.Source.Provider)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := store.businessInputLocked(id, 0, &inputstream.Location{Partition: snap.Partition, Seq: 1})
			if err != nil || !reflect.DeepEqual(entry.Item, item) {
				t.Fatalf("saved evidence changed: %+v %v", entry, err)
			}
			svc := &service{store: store, unifiedInputs: true, inputAdapters: notificationAdaptersFor(nil, selected), info: ServiceInfo{RoomIdentity: id.RoomIdentity}}
			restored, err := newInputSession(h.ctx, svc, p, session.execution.Generation, session.execution.Turn, false, func(ctx context.Context) error { return ctx.Err() })
			if err != nil {
				t.Fatal(err)
			}
			historyBefore := savedInputFiles(t, dir)
			page, raw := historyRead(t, restored, "offline-history", ref, 10)
			if len(page.Entries) != 1 || !strings.Contains(string(raw), item.Text[:min(5, len(item.Text))]) {
				t.Fatalf("offline history: %s", raw)
			}
			if !reflect.DeepEqual(historyBefore, savedInputFiles(t, dir)) {
				t.Fatal("offline history changed consumption or receipts")
			}
			view := store.projectInboxEntry(entry, followupSourceSummary{})
			if view.Item.Provider != item.Source.Provider || view.Item.Text != item.Text {
				t.Fatal("native local projection", view)
			}
		})
	}
}

type futureSavedCodec struct{ inputstream.Codec }

func (c futureSavedCodec) Descriptor() inputstream.Descriptor {
	d := c.Codec.Descriptor()
	d.Schema++
	return d
}

func TestSavedInputsMissingCodecPrecedesCleanup(t *testing.T) {
	h, s := unifiedReaderFixture(t, 0)
	receivePlatform(t, s.storage, storedGitLab(s.storage.id, "events", "events", "7", "42", "saved events"))
	receivePlatform(t, s.storage, storedLark(s.storage.id, "message", "oc_saved", "saved chat", "omt_saved", "saved message"))
	dir := h.store.dir
	if err := h.rt.Close(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.rt = nil
	if err := h.store.Close(); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(dir, "inboxes", s.storage.id.MembershipID, "gitlab", "records", "unpublished.jsonl")
	if err := os.WriteFile(orphan, []byte("unpublished evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	before := savedInputFiles(t, dir)
	selected := savedOfflineCatalog(t, gitlabplatform.Definition, nil)
	store, err := openStoreWithCatalog(dir, h.id.RoomID, nil, selected)
	if store != nil {
		store.Close()
	}
	if !errors.Is(err, inputstream.ErrVersion) || !strings.Contains(err.Error(), "lark") {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, savedInputFiles(t, dir)) {
		t.Fatal("missing later codec allowed earlier cleanup")
	}
}

func TestSavedSharedInputsConsumeSelectedCodec(t *testing.T) {
	h, a, b, _ := sharedReaders(t)
	receiveSharedFixture(t, a, "one", "42")
	_, confirm, err := a.readPage(h.ctx, inputstream.ReadRequest{Turn: 1, Stream: sharedRef(t, a), ID: "saved-shared"}, a.renderInputPage)
	if err != nil {
		t.Fatal(err)
	}
	if err := confirm(h.ctx); err != nil {
		t.Fatal(err)
	}
	dir, id := h.store.dir, a.storage.id
	if err := h.rt.Close(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.rt = nil
	if err := h.store.Close(); err != nil {
		t.Fatal(err)
	}
	before := savedInputFiles(t, dir)
	empty, _ := platforms.NewCatalog()
	if store, err := openStoreWithCatalog(dir, id.RoomID, nil, empty); !errors.Is(err, inputstream.ErrVersion) {
		if store != nil {
			store.Close()
		}
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, savedInputFiles(t, dir)) {
		t.Fatal("shared missing codec changed evidence")
	}
	decoded, encoded := 0, 0
	selected := savedOfflineCatalog(t, gitlabplatform.Definition, func(d *platforms.Definition) {
		original := *d.Notifications.Input
		d.Notifications.Input.Codec = savedLabelCodec{original.Codec}
		d.Notifications.Input.DecodeStoredInput = func(r inputstream.StoredRecord) (notification.Item, error) {
			decoded++
			return original.DecodeStoredInput(r)
		}
		d.Notifications.Input.EncodeStoredInput = func(i notification.Item) (inputstream.AppendRequest, error) {
			encoded++
			return original.EncodeStoredInput(i)
		}
	})
	store, err := openStoreWithCatalog(dir, id.RoomID, nil, selected)
	if err != nil {
		t.Fatal(err)
	}
	h.store = store
	p, err := store.sharedInputs(false)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := p.view.Load().entry(id, inputstream.Location{Partition: p.view.Load().snapshot.Partition, Seq: 1})
	if err != nil || decoded != 1 || entry.Item.Text != "共享项目记录 one" {
		t.Fatal(entry, decoded, err)
	}
	svc := &service{store: store, unifiedInputs: true, info: ServiceInfo{RoomIdentity: id.RoomIdentity}}
	if err := svc.receiveSharedInbox(t.Context(), entry.Item); err != nil || encoded != 1 {
		t.Fatal(encoded, err)
	}
	if len(p.view.Load().records) != 1 {
		t.Fatal("replay duplicated shared body")
	}

	member, err := store.openPlatformInputStorage(b.storage.id, notificationAdaptersFor(nil, selected))
	if err != nil {
		t.Fatal(err)
	}
	restored, err := newInputSession(h.ctx, svc, member, b.execution.Generation, b.execution.Turn, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := restored.catalog(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	directory, err := catalog.ReadableList(inputstream.ListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	sharedRef := ""
	for _, stream := range directory.Streams {
		if stream.Kind == "shared" {
			sharedRef = stream.Ref
			if !strings.Contains(stream.Label, "selected local label") {
				t.Fatal("shared directory bypassed selected projection", stream)
			}
		}
	}
	if sharedRef == "" {
		t.Fatal("shared stream missing")
	}
	body, settle, err := restored.readPage(h.ctx, inputstream.ReadRequest{Turn: b.execution.Turn, Stream: sharedRef, ID: "selected-shared"}, restored.renderInputPage)
	if err != nil {
		t.Fatal(err)
	}
	rawBody, err := json.Marshal(body)
	if err != nil || !strings.Contains(string(rawBody), "selected local label") {
		t.Fatalf("shared body bypassed selected projection: %s %v", rawBody, err)
	}
	if err := settle(h.ctx); err != nil {
		t.Fatal(err)
	}
	// A never-configured shared Inbox needs no GitLab capability until creation.
	blank, err := openStoreWithCatalog(t.TempDir(), "blank", nil, empty)
	if err != nil {
		t.Fatal(err)
	}
	defer blank.Close()
	if p, err := blank.sharedInputs(false); err != nil || p != nil {
		t.Fatal(p, err)
	}
	if _, err := blank.sharedInputs(true); !errors.Is(err, inputstream.ErrVersion) {
		t.Fatal("shared creation bypassed selection", err)
	}
}

func TestSavedUnknownActionRequiresSelectedCapability(t *testing.T) {
	f := referenceExecuteTest(t, "object")
	f.result = func(int) platform.TargetActionResult { return f.outcome("unknown", "never") }
	if _, err := f.run(); err != nil {
		t.Fatal(err)
	}
	dir, id := f.h.store.dir, f.h.id
	if err := f.h.rt.Close(f.h.ctx); err != nil {
		t.Fatal(err)
	}
	f.h.rt = nil
	if err := f.h.store.Close(); err != nil {
		t.Fatal(err)
	}
	before := savedInputFiles(t, dir)
	empty, _ := platforms.NewCatalog()
	missing := savedOfflineCatalog(t, gitlabplatform.Definition, func(d *platforms.Definition) { delete(d.References.Actions, platform.OperationObjectComment) })
	for _, c := range []*platforms.Catalog{empty, missing} {
		store, err := openStoreWithCatalog(dir, id.RoomID, nil, c)
		if store != nil {
			store.Close()
		}
		if !errors.Is(err, ErrVersion) || !strings.Contains(err.Error(), "unresolved action") {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, savedInputFiles(t, dir)) {
			t.Fatal("missing action capability changed receipt")
		}
	}
	store, err := openStoreWithCatalog(dir, id.RoomID, nil, savedOfflineCatalog(t, gitlabplatform.Definition, nil))
	if err != nil {
		t.Fatal(err)
	}
	f.h.store = store
	if !reflect.DeepEqual(before, savedInputFiles(t, dir)) || f.calls.Load() != 1 {
		t.Fatal("offline action open changed/replayed action")
	}
}

func TestSavedCompletedActionReadableWithoutProvider(t *testing.T) {
	f := referenceExecuteTest(t, "object")
	if _, err := f.run(); err != nil {
		t.Fatal(err)
	}
	dir, id := f.h.store.dir, f.h.id
	original, err := f.h.store.loadActionsLocked(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.h.rt.Close(f.h.ctx); err != nil {
		t.Fatal(err)
	}
	f.h.rt = nil
	if err := f.h.store.Close(); err != nil {
		t.Fatal(err)
	}
	before := savedInputFiles(t, dir)
	empty, _ := platforms.NewCatalog()
	store, err := openStoreWithCatalog(dir, id.RoomID, nil, empty)
	if err != nil {
		t.Fatal(err)
	}
	f.h.store = store
	actions, err := store.loadActionsLocked(id)
	if err != nil || !reflect.DeepEqual(actions, original) {
		t.Fatal("completed receipt changed", err)
	}
	if _, err := store.loadTargetLocked(id, f.q.ObjectRef, f.q.TargetRef); err != nil {
		t.Fatal("saved target unreadable", err)
	}
	if !reflect.DeepEqual(before, savedInputFiles(t, dir)) || f.calls.Load() != 1 {
		t.Fatal("offline receipt read changed or resent action")
	}
}

type savedLabelCodec struct{ inputstream.Codec }

func (c savedLabelCodec) Decode(schema int, raw json.RawMessage) (inputstream.Projection, error) {
	p, err := c.Codec.Decode(schema, raw)
	p.Label = "selected local label / " + p.Label
	return p, err
}
func (c savedLabelCodec) ValidateStoredRecord(r inputstream.StoredRecord) error {
	if validator, ok := c.Codec.(inputstream.StoredRecordValidator); ok {
		return validator.ValidateStoredRecord(r)
	}
	return nil
}
