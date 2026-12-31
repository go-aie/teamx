package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type shareStoreFixture struct {
	*conversationShareStore
	dir    string
	scope  conversationShareScope
	clock  time.Time
	rooms  roomsCatalogSnapshot
	source conversationShareSource
	create conversationShareChange
}

func newShareStoreFixture(t *testing.T) *shareStoreFixture {
	t.Helper()
	id := RoomIdentity{RoomID: "room", RoomInstance: "instance"}
	now := time.Date(2026, 12, 30, 6, 2, 0, 0, time.UTC)
	f := &shareStoreFixture{
		dir: t.TempDir(), clock: now,
		scope: conversationShareScope{conversationShareRoot{
			InstallationID: "installation", SpaceID: strings.Repeat("a", 32), OwnerUserID: "owner_" + strings.Repeat("b", 32),
		}, 1},
		source: conversationShareSource{RoomIdentity: id, ClearedThrough: 1, LatestSeq: 5},
		create: conversationShareChange{
			RoomIdentity: id, RequestID: "first", Action: "create",
			conversationShareOptions: conversationShareOptions{Audience: "authenticated_link", Mode: "snapshot", ValidDays: 7},
			Preview: &conversationSharePreview{ClearedThrough: 1, ThroughSeq: 4, AsOf: now.Add(-2 * time.Minute), Title: "架构讨论",
				MemberNames: []conversationShareMember{{"agent", "current", "设计师"}, {"agent", "", "成员 1"}}},
		},
	}
	f.rooms.rooms = []roomRuntimeSummary{{roomSummary: roomSummary{RoomIdentity: id, Status: "ready"}}}
	f.reopen()
	return f
}

func (f *shareStoreFixture) reopen() {
	f.conversationShareStore = newConversationShareStore(f.dir, f.scope.conversationShareRoot, func() *roomsCatalogSnapshot { return &f.rooms })
	f.now = func() time.Time { return f.clock }
}

func (f *shareStoreFixture) issue(t *testing.T) (conversationShareState, string) {
	t.Helper()
	state, token, err := f.apply(f.scope, f.create, f.source)
	if err != nil || !validAccessToken(token) || state.Revision != 1 || state.Grant == nil {
		t.Fatal("issue", state.Revision, err)
	}
	return state, token
}

func stopShareRequest(state conversationShareState) conversationShareChange {
	return conversationShareChange{RoomIdentity: state.RoomIdentity, RequestID: "stop", ExpectedRevision: state.Revision, Action: "stop", ShareID: state.Grant.ShareID}
}

func TestConversationShareIssuanceAndReceipts(t *testing.T) {
	f := newShareStoreFixture(t)
	id := f.source.RoomIdentity
	if state, err := f.state(f.scope, id); err != nil || state.Revision != 0 || state.Grant != nil {
		t.Fatal(state, err)
	}
	if _, err := os.Stat(f.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read initialized storage", err)
	}
	state, token := f.issue(t)
	info, err := os.Stat(f.path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	data, err := os.ReadFile(f.path)
	if err != nil || bytes.Contains(data, []byte(token)) || !bytes.Contains(data, []byte(shareTokenDigest(token))) {
		t.Fatal("unexpected credential storage", err)
	}
	if !state.Grant.ExpiresAt.Equal(f.clock.Add(7*24*time.Hour)) || state.Grant.SharerName != "分享者" {
		t.Fatal("issuance defaults")
	}
	state.Grant.MemberNames[0].Name = "edited result"
	slices.Reverse(f.create.Preview.MemberNames)
	f.create.Preview.AsOf = f.create.Preview.AsOf.In(time.FixedZone("local", 8*3600))
	f.source.LatestSeq++
	f.clock = f.clock.Add(time.Hour)
	for range 2 {
		got, secret, err := f.apply(f.scope, f.create, f.source)
		if err != nil || secret != "" || got.Revision != 1 || got.Grant.ShareID != state.Grant.ShareID ||
			got.Grant.ThroughSeq != 4 || got.Grant.MemberNames[0].Name != "成员 1" || !got.Grant.ExpiresAt.Equal(state.Grant.ExpiresAt) {
			t.Fatal("replayed issuance changed the grant", err)
		}
		f.reopen()
	}
	if f.ownerToken(f.scope, state) != token {
		t.Fatal("owner could not retrieve the same link after restart")
	}
	other := f.scope
	other.AuthVersion++
	if f.ownerToken(other, state) != "" {
		t.Fatal("token returned after identity change")
	}
	if err := os.Remove(filepath.Join(f.dir, conversationShareKeyFilename)); err != nil {
		t.Fatal(err)
	}
	if f.ownerToken(f.scope, state) != "" {
		t.Fatal("missing key yielded a new link")
	}
	if _, err := f.lookup(f.scope, token); err != nil {
		t.Fatal("loss of copy capability revoked existing link", err)
	}
	f.create.Preview.MemberNames[0].Name = "edited input"
	if _, _, err := f.apply(f.scope, f.create, f.source); !errors.Is(err, ErrConflict) {
		t.Fatal("same request ID with changed preview", err)
	}
	access, err := f.lookup(f.scope, token)
	if err != nil || access.MemberNames[0].Name != "成员 1" || access.ThroughSeq != 4 || f.recheck(f.scope, access, f.source) != nil {
		t.Fatal("lost fixed preview after restart", err)
	}
	stop := stopShareRequest(state)
	wrong := stop
	wrong.ShareID = strings.Repeat("c", 32)
	if _, _, err := f.apply(f.scope, wrong, conversationShareSource{}); !errors.Is(err, ErrConflict) {
		t.Fatal("stopped a different grant", err)
	}
	for range 2 {
		got, secret, err := f.apply(f.scope, stop, conversationShareSource{})
		if err != nil || got.Revision != 2 || got.Action != "stop" || got.Grant != nil || secret != "" {
			t.Fatal("stop without history", got, err)
		}
		f.reopen()
	}
	if _, err := f.lookup(f.scope, token); !errors.Is(err, errShareUnavailable) || f.recheck(f.scope, access, f.source) == nil {
		t.Fatal("stopped grant still readable", err)
	}
	data, err = os.ReadFile(f.path)
	if err != nil || bytes.Contains(data, []byte(shareTokenDigest(token))) || bytes.Contains(data, []byte("架构讨论")) {
		t.Fatal("stop retained private data", err)
	}
	if _, _, err := f.apply(f.scope, f.create, f.source); !errors.Is(err, ErrConflict) {
		t.Fatal("stale create reopened the grant", err)
	}
	f.create.RequestID, f.create.ExpectedRevision = "new", 2
	if got, secret, err := f.apply(f.scope, f.create, f.source); err != nil || got.Revision != 3 || secret == token || secret == "" {
		t.Fatal("fresh issuance after stop", err)
	}
}

func TestConversationShareConcurrentReplacement(t *testing.T) {
	f := newShareStoreFixture(t)
	state, old := f.issue(t)
	access, err := f.lookup(f.scope, old)
	if err != nil {
		t.Fatal(err)
	}
	change := f.create
	change.Action, change.ExpectedRevision, change.ShareID = "replace", 1, state.Grant.ShareID
	var wg sync.WaitGroup
	var issued, replayed, conflicts int
	var winner string
	var mu sync.Mutex
	for _, id := range []string{"a", "b", "a", "b"} {
		wg.Go(func() {
			req := change
			req.RequestID = id
			got, secret, err := f.apply(f.scope, req, f.source)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, ErrConflict) && secret == "":
				conflicts++
			case err != nil || got.Revision != 2 || got.Grant.ShareID == state.Grant.ShareID:
				t.Errorf("replace: revision %d, error %v", got.Revision, err)
			case secret == "":
				replayed++
			default:
				issued++
				winner = secret
			}
		})
	}
	wg.Wait()
	if issued != 1 || replayed != 1 || conflicts != 2 || f.recheck(f.scope, access, f.source) == nil {
		t.Fatal("replacement results or in-flight read", issued, replayed, conflicts)
	}
	f.reopen()
	if _, err := f.lookup(f.scope, old); !errors.Is(err, errShareUnavailable) {
		t.Fatal("replaced token", err)
	}
	if got, err := f.lookup(f.scope, winner); err != nil || got.Revision != 2 {
		t.Fatal("winning token", err)
	}
}

func TestConversationShareAuthorizationBoundaries(t *testing.T) {
	f := newShareStoreFixture(t)
	state, token := f.issue(t)
	access, err := f.lookup(f.scope, token)
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"", state.Grant.ShareID, shareTokenDigest(token), strings.Repeat("A", 43)} {
		if _, err := f.lookup(f.scope, wrong); !errors.Is(err, errShareUnavailable) {
			t.Fatal("invalid credential", err)
		}
	}
	for _, field := range []string{"installation", "space", "owner", "reset", "auth"} {
		scope := f.scope
		switch field {
		case "installation":
			scope.InstallationID = "another"
		case "space":
			scope.SpaceID = strings.Repeat("c", 32)
		case "owner":
			scope.OwnerUserID = "owner_" + strings.Repeat("c", 32)
		case "reset":
			scope.ResetID = strings.Repeat("c", 32)
		case "auth":
			scope.AuthVersion++
		}
		if _, err := f.lookup(scope, token); !errors.Is(err, errShareUnavailable) || f.recheck(scope, access, f.source) == nil {
			t.Fatal(field, err)
		}
		if field == "auth" {
			if got, err := f.state(scope, state.RoomIdentity); err != nil || !got.AuthChanged {
				t.Fatal(field, err)
			}
			continue
		}
		if _, _, err := f.apply(scope, stopShareRequest(state), conversationShareSource{}); !errors.Is(err, ErrIdentity) {
			t.Fatal(field, err)
		}
		other := newConversationShareStore(f.dir, scope.conversationShareRoot, f.catalog)
		if _, err := other.state(scope, state.RoomIdentity); !errors.Is(err, ErrIdentity) {
			t.Fatal("loaded foreign root", field, err)
		}
	}
	for _, field := range []string{"instance", "clear", "restart", "running", "cutoff"} {
		src := f.source
		switch field {
		case "instance":
			src.RoomInstance = "new"
		case "clear":
			src.ClearedThrough++
		case "restart":
			src.RestartID = strings.Repeat("d", 32)
		case "running":
			src.Restarting = true
		case "cutoff":
			src.LatestSeq = 3
		}
		change := f.create
		change.Action, change.ExpectedRevision, change.ShareID, change.RequestID = "replace", 1, access.ShareID, "next"
		if _, _, err := f.apply(f.scope, change, src); !errors.Is(err, ErrConflict) || f.recheck(f.scope, access, src) == nil {
			t.Fatal(field, err)
		}
	}
	f.clock = access.ExpiresAt
	if _, err := f.lookup(f.scope, token); !errors.Is(err, errShareUnavailable) || f.recheck(f.scope, access, f.source) == nil {
		t.Fatal("expiration", err)
	}
	if got, err := f.state(f.scope, state.RoomIdentity); err != nil || !got.Expired || got.Revision != 1 {
		t.Fatal("expired receipt", err)
	}
}

func TestConversationShareCommitRecovery(t *testing.T) {
	for _, fault := range []string{"before-rename", "after-rename", "directory-sync", "damaged"} {
		t.Run(fault, func(t *testing.T) {
			f := newShareStoreFixture(t)
			f.prepareDelivery(t, &f.create, "first")
			state, token := f.issue(t)
			access, err := f.lookup(f.scope, token)
			if err != nil {
				t.Fatal(err)
			}
			replace := f.create
			replace.RequestID, replace.Action, replace.ShareID, replace.ExpectedRevision = "next", "replace", state.Grant.ShareID, 1
			f.prepareDelivery(t, &replace, "updated")
			ops := f.ops
			if fault == "directory-sync" {
				f.ops.syncDir = func(string) error { return io.ErrClosedPipe }
			} else {
				f.ops.rename = func(from, to string) error {
					if fault != "before-rename" {
						if err := ops.rename(from, to); err != nil {
							return err
						}
					}
					return io.ErrClosedPipe
				}
			}
			if _, secret, err := f.apply(f.scope, replace, f.source); !errors.Is(err, ErrCommitUnknown) || secret != "" {
				t.Fatal("ambiguous replacement", err)
			}
			f.ops = ops
			f.collectCopies()
			if dirs, err := os.ReadDir(f.copiesPath()); err != nil || len(dirs) != 2 {
				t.Fatal("lost a possible commit", err)
			}
			if _, err := f.lookup(f.scope, token); !errors.Is(err, errShareUnavailable) || f.recheck(f.scope, access, f.source) == nil {
				t.Fatal("visitor admitted during unknown commit", err)
			}
			if fault == "damaged" {
				if err := os.WriteFile(f.path, []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
				if _, _, err := f.apply(f.scope, replace, f.source); !errors.Is(err, ErrCommitUnknown) || !errors.Is(err, ErrInvalid) {
					t.Fatal("damaged recovery overwritten", err)
				}
				return
			}
			f.ops.syncDir = func(string) error { return io.ErrClosedPipe }
			if _, err := f.state(f.scope, state.RoomIdentity); !errors.Is(err, ErrCommitUnknown) || f.recheck(f.scope, access, f.source) == nil {
				t.Fatal("resumed without a durable directory", err)
			}
			f.ops = ops
			got, err := f.state(f.scope, state.RoomIdentity)
			old := fault == "before-rename"
			if err != nil || (got.Revision == 1) != old || (f.recheck(f.scope, access, f.source) == nil) != old {
				t.Fatal("recovered wrong snapshot", got.Revision, err)
			}
			f.collectCopies()
			if dirs, err := os.ReadDir(f.copiesPath()); err != nil || len(dirs) != 1 || dirs[0].Name() != got.Grant.ShareID {
				t.Fatal("wrong version collected", err)
			}
			if old {
				f.prepareDelivery(t, &replace, "updated")
			}
			got, secret, err := f.apply(f.scope, replace, f.source)
			if err != nil || got.Revision != 2 || (secret != "") != old {
				t.Fatal("retry issued a duplicate or lost the request", got.Revision, err)
			}
		})
	}
}

func TestConversationShareFirstWriteAndStopFailures(t *testing.T) {
	f := newShareStoreFixture(t)
	ops := f.ops
	f.ops.rename = func(string, string) error { return io.ErrClosedPipe }
	if _, _, err := f.apply(f.scope, f.create, f.source); !errors.Is(err, ErrCommitUnknown) {
		t.Fatal(err)
	}
	f.ops = ops
	state, token := f.issue(t)
	stop := stopShareRequest(state)
	f.ops.createTemp = func(string, string) (snapshotFile, error) { return nil, io.ErrClosedPipe }
	if _, secret, err := f.apply(f.scope, stop, conversationShareSource{}); !errors.Is(err, io.ErrClosedPipe) || secret != "" {
		t.Fatal("failure before replacement", err)
	}
	if _, err := f.lookup(f.scope, token); err != nil {
		t.Fatal("definite failure disrupted previous grant", err)
	}
	f.ops = ops
	f.ops.syncDir = func(string) error { return io.ErrClosedPipe }
	if _, _, err := f.apply(f.scope, stop, conversationShareSource{}); !errors.Is(err, ErrCommitUnknown) {
		t.Fatal(err)
	}
	f.reopen()
	if got, err := f.state(f.scope, f.source.RoomIdentity); err != nil || got.Revision != 2 || got.Action != "stop" || got.Grant != nil {
		t.Fatal("restart lost stop receipt", got, err)
	}
	if _, err := f.lookup(f.scope, token); err != errShareUnavailable {
		t.Fatal("restart restored revoked token", err)
	}
}

func TestConversationShareDamagedSnapshot(t *testing.T) {
	f := newShareStoreFixture(t)
	_, token := f.issue(t)
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"version", bytes.Replace(data, []byte(`"version":1`), []byte(`"version":2`), 1), ErrVersion},
		{"unknown", bytes.Replace(data, []byte("{"), []byte(`{"extra":0,`), 1), ErrInvalid},
		{"title", bytes.Replace(data, []byte("架构讨论"), []byte("其他讨论"), 1), ErrInvalid},
		{"trailing", append(slices.Clone(data), []byte("{}")...), ErrInvalid},
	} {
		if err := os.WriteFile(f.path, tc.data, 0600); err != nil {
			t.Fatal(err)
		}
		f.reopen()
		if _, err := f.lookup(f.scope, token); err != errShareUnavailable {
			t.Fatal(tc.name, "visitor error", err)
		}
		if _, _, err := f.apply(f.scope, f.create, f.source); !errors.Is(err, tc.want) {
			t.Fatal(tc.name, err)
		}
		if got, err := os.ReadFile(f.path); err != nil || !bytes.Equal(got, tc.data) {
			t.Fatal(tc.name, "overwritten", err)
		}
	}
	if err := os.WriteFile(f.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f.path, 0644); err != nil {
		t.Fatal(err)
	}
	f.reopen()
	if _, err := f.state(f.scope, f.source.RoomIdentity); !errors.Is(err, ErrInvalid) {
		t.Fatal("non-private file", err)
	}
}

func TestConversationShareLiveRoomOnly(t *testing.T) {
	f := newShareStoreFixture(t)
	f.create.Mode = "live"
	f.rooms.rooms[0].IsDirect = true
	if _, secret, err := f.apply(f.scope, f.create, f.source); !errors.Is(err, ErrRequest) || secret != "" {
		t.Fatal("live direct conversation", err)
	}
	f.rooms.rooms[0].IsDirect = false
	_, token := f.issue(t)
	f.reopen()
	if access, err := f.lookup(f.scope, token); err != nil || access.Mode != "live" {
		t.Fatal("lost live grant", err)
	}
	f.rooms.rooms[0].IsDirect = true
	if _, err := f.lookup(f.scope, token); !errors.Is(err, errShareUnavailable) {
		t.Fatal("accepted live grant for direct conversation", err)
	}
}

func TestConversationShareScopeAndCapacity(t *testing.T) {
	f := newShareStoreFixture(t)
	for _, opts := range []conversationShareOptions{
		{"public", "snapshot", false, 7}, {"authenticated_link", "unknown", false, 7},
		{"authenticated_link", "snapshot", true, 7}, {"authenticated_link", "snapshot", false, 2},
	} {
		req := f.create
		req.conversationShareOptions = opts
		if _, secret, err := f.apply(f.scope, req, f.source); !errors.Is(err, ErrRequest) || secret != "" {
			t.Fatal(opts, err)
		}
	}
	p := *f.create.Preview
	p.MemberNames = nil
	for i := range maxMembers {
		p.MemberNames = append(p.MemberNames, conversationShareMember{fmt.Sprintf("agent-%d", i), strings.Repeat("a", 128), strings.Repeat("名", 85)})
	}
	f.create.Preview = &p
	state, _ := f.issue(t)
	encoded, err := json.Marshal(f.file.Records[0])
	if err != nil || len(encoded)*maxRooms > maxShareFileBytes {
		t.Fatal("roster budget", err)
	}
	p.MemberNames[0].AgentID = strings.Repeat("a", maxSharePreviewBytes)
	req := f.create
	req.Action, req.RequestID, req.ExpectedRevision, req.ShareID = "replace", "bigger", 1, state.Grant.ShareID
	if _, _, err := f.apply(f.scope, req, f.source); !errors.Is(err, ErrCapacity) {
		t.Fatal("oversize preview", err)
	}
}

func TestConversationSharePrunesOnlyDeletedInstances(t *testing.T) {
	f := newShareStoreFixture(t)
	_, old := f.issue(t)
	access, err := f.lookup(f.scope, old)
	if err != nil {
		t.Fatal(err)
	}
	f.rooms.rooms[0].Status = "deleting"
	if _, err := f.lookup(f.scope, old); err != errShareUnavailable || f.recheck(f.scope, access, f.source) == nil {
		t.Fatal("admitted during deletion", err)
	}
	other := RoomIdentity{RoomID: "another", RoomInstance: "another-instance"}
	f.rooms.rooms = append(f.rooms.rooms, roomRuntimeSummary{roomSummary: roomSummary{RoomIdentity: other, Status: "ready"}})
	f.create.RoomIdentity, f.source.RoomIdentity = other, other
	_, kept := f.issue(t)
	f.source.RoomIdentity = RoomIdentity{RoomID: "room", RoomInstance: "replacement"}
	f.create.RoomIdentity = f.source.RoomIdentity
	f.rooms.rooms[0].roomSummary = roomSummary{RoomIdentity: f.source.RoomIdentity, Status: "ready"}
	_, fresh := f.issue(t)
	f.reopen()
	if _, err := f.lookup(f.scope, old); err != errShareUnavailable || len(f.file.Records) != 2 {
		t.Fatal("deleted instance retained", err)
	}
	for secret, want := range map[string]RoomIdentity{kept: other, fresh: f.source.RoomIdentity} {
		if got, err := f.lookup(f.scope, secret); err != nil || got.RoomIdentity != want {
			t.Fatal("wrong instance", want, err)
		}
	}
}

func TestConversationShareTaskGrantRecovery(t *testing.T) {
	for _, mode := range []string{"snapshot", "live"} {
		t.Run(mode, func(t *testing.T) {
			f := newShareStoreFixture(t)
			f.rooms.rooms[0].selection.Collaboration = true
			preview, err := sharedTaskFixture().preview(mode)
			if err != nil {
				t.Fatal(err)
			}
			f.create.Mode, f.create.IncludeTasks = mode, true
			if _, _, err := f.apply(f.scope, f.create, f.source); !errors.Is(err, ErrRequest) {
				t.Fatal("accepted missing task content", err)
			}
			f.create.Tasks = preview.grant()
			_, token := f.issue(t)
			f.reopen()
			got, err := f.lookup(f.scope, token)
			if err != nil || got.Tasks.digest(got.RoomIdentity, mode) != f.create.Tasks.digest(got.RoomIdentity, mode) {
				t.Fatal("lost confirmation", err)
			}
			data, err := os.ReadFile(f.path)
			if err != nil || bytes.Contains(data, []byte("private-space")) != (mode == "live") || bytes.Contains(data, []byte("awaiting_acceptance")) != (mode == "snapshot") {
				t.Fatal("incorrect persisted scope", err)
			}
			f.rooms.rooms[0].selection.Collaboration = false
			if _, err := f.lookup(f.scope, token); err != errShareUnavailable {
				t.Fatal("incorrect room kind admitted", err)
			}
			f.rooms.rooms[0].selection.Collaboration = true
			f.clock = got.ExpiresAt
			other := RoomIdentity{RoomID: "another", RoomInstance: "another-instance"}
			f.rooms.rooms = append(f.rooms.rooms, roomRuntimeSummary{roomSummary: roomSummary{RoomIdentity: other, Status: "ready"}})
			f.source.RoomIdentity, f.create.RoomIdentity = other, other
			f.create.IncludeTasks, f.create.Tasks = false, nil
			f.issue(t)
			f.reopen()
			expired, err := f.state(f.scope, got.RoomIdentity)
			if err != nil || !expired.Expired || expired.Revision != got.Revision || expired.Grant != nil {
				t.Fatal("expired receipt", err)
			}
			data, err = os.ReadFile(f.path)
			if err != nil || bytes.Contains(data, []byte("生成报表")) || bytes.Contains(data, []byte(shareTokenDigest(token))) {
				t.Fatal("retained expired task data", err)
			}
		})
	}
}

func (f *shareStoreFixture) prepareDelivery(t *testing.T, change *conversationShareChange, body string) {
	t.Helper()
	data := []byte(body)
	digest := sharedFileDigest(data)
	file := sharedFile{shareFileInfo: shareFileInfo{shareFileView: shareFileView{Name: "summary.txt", Kind: "text", Mtime: f.clock, Size: int64(len(data))}, Candidate: digest, Source: digest, Path: "summary.txt", Version: digest}, Refs: []shareFileRef{{Seq: 2, Number: 1, Link: 1}}, Digest: digest}
	checked := checkedShareFiles{files: []sharedFile{file}, data: [][]byte{data}}
	id, err := f.prepareCopies(t.Context(), checked)
	if err != nil {
		t.Fatal(err)
	}
	change.files, change.preparedID, change.FileIDs, change.FilesDigest = checked.files, id, []string{digest}, digest
}

func TestConversationShareCopyLifecycle(t *testing.T) {
	f := newShareStoreFixture(t)
	f.prepareDelivery(t, &f.create, "immutable")
	state, token := f.issue(t)
	dir := f.copiesPath()
	id := state.Grant.Files[0].ID
	tmp, err := os.MkdirTemp(dir, ".prepare-")
	if err != nil {
		t.Fatal(err)
	}
	f.reopen()
	f.collectCopies()
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("orphan retained", err)
	}
	access, err := f.lookup(f.scope, token)
	if err != nil {
		t.Fatal(err)
	}
	_, data, err := f.readCopy(t.Context(), access.conversationShareGrant, id)
	if err != nil || string(data) != "immutable" {
		t.Fatal("lost copy on recovery", err)
	}
	other := filepath.Join(dir, "reserved")
	if err := os.WriteFile(other, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(other, maxSpaceShareBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := f.prepareCopies(t.Context(), checkedShareFiles{files: f.create.files}); !errors.Is(err, errShareFilesLimit) {
		t.Fatal("space limit", err)
	}
	f.clock = access.ExpiresAt
	f.collectCopies()
	if _, err := os.Stat(filepath.Join(dir, access.ShareID)); !os.IsNotExist(err) {
		t.Fatal("expired copy retained")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("unexpected removal", err)
	}
}

func TestShareFileTypes(t *testing.T) {
	for name, want := range map[string]string{"a.docx": "download", "a.xlsx": "download", "a.pptx": "download", "a.pdf": "download", "a.txt": "text", "a.MD": "markdown", "a.jpg": "image", "a.webp": "image", "a.html": "", "a.svg": "", "a.zip": ""} {
		if got := sharedFileKind(name); got != want {
			t.Error(name, got)
		}
	}
	f := shareFileCandidate{}
	for _, data := range [][]byte{[]byte("<html>"), {0, 1}, bytes.Repeat([]byte("a"), workspaceFileTextBytes+1)} {
		f.Kind = "text"
		if err := f.checkContent(t.Context(), data); err != nil || f.Kind != "download" {
			t.Fatal(f.Kind, err)
		}
	}
	f.Name, f.Kind = "image.png", "image"
	png := attachmentTestPNG(t, false)
	if err := f.checkContent(t.Context(), png); err != nil {
		t.Fatal(err)
	}
	f.Name = "image.jpg"
	if f.checkContent(t.Context(), png) == nil {
		t.Fatal("mislabeled image")
	}
}
