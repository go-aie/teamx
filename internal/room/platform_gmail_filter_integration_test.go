//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	larkbuiltin "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gmail"
)

func configureGmailFilterHTTP(t *testing.T, m *roomManager, owner RoomIdentity, current *gmail.State, cfg gmail.Config) int {
	t.Helper()
	var id string
	var version uint64
	if current != nil {
		id, version = current.SubscriptionID, current.SubscriptionVersion
	}
	w := managerHTTP(m, "/v1/platform/notifications/configure", map[string]any{"service_epoch": m.epoch, "caller": humanCaller, "room_id": owner.RoomID, "room_instance": owner.RoomInstance, "provider": "gmail", "channel": "messages", "subscription_id": id, "subscription_version": version, "config": cfg})
	return w.Code
}

func TestGmailLabelFilterHTTPAndMemberCLILifecycle(t *testing.T) {
	m, svc, req, _ := gmailLabelsFixture(t)
	cfg := gmail.DefaultConfig(req.Input.PlatformID)
	cfg.Target = platformMemberTarget(req.member())
	cfg.Enabled = true
	cfg.LabelFilter = gmail.LabelFilter{IncludeAny: []string{"work", "IMPORTANT"}, ExcludeAny: []string{"CATEGORY_SOCIAL"}}
	// Configuration must not remotely validate label existence or fetch mail.
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
		t.Error("configuration contacted provider")
		return nil, errors.New("offline")
	})
	if code := configureGmailFilterHTTP(t, m, req.RoomIdentity, nil, cfg); code != 200 {
		t.Fatal(code)
	}
	initial := gmailSourceState(t, m, req.RoomIdentity)
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, MemberState{AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID})
	apply := func(cfg gmail.Config, wantStatus string) platformMemberOperation {
		t.Helper()
		current := gmailSourceState(t, m, req.RoomIdentity)
		req = nextMemberNotificationToggle(t, svc, req, current.SubscriptionVersion, cfg.Enabled)
		raw, _ := json.Marshal(cfg)
		args := []string{"member", "notifications", "--platform-id", req.Input.PlatformID, "--platform-version", strconv.FormatUint(req.Input.PlatformVersion, 10), "--notification-version", strconv.FormatUint(current.SubscriptionVersion, 10), "--operation-id", req.OperationID, "--source-seq", strconv.FormatUint(req.SourceSeq, 10), "--notification-channel", "messages", "--notification-config", string(raw)}
		var out bytes.Buffer
		if err := runPlatformMemberCLI(t.Context(), args, &out, &out, env, client); err != nil {
			t.Fatal(err, out.String())
		}
		var op platformMemberOperation
		if json.Unmarshal(out.Bytes(), &op) != nil || op.Status != "completed" || op.Result.Status != wantStatus {
			t.Fatal(out.String())
		}
		var replay bytes.Buffer
		if err := runPlatformMemberCLI(t.Context(), args, &replay, &replay, env, client); err != nil {
			t.Fatal("replay", err)
		}
		var repeated platformMemberOperation
		_ = json.Unmarshal(replay.Bytes(), &repeated)
		if !reflect.DeepEqual(op, repeated) {
			t.Fatal("receipt changed")
		}
		return op
	}
	cfg = initial.Config
	cfg.LabelFilter.IncludeAny = []string{"work", "IMPORTANT", "work"}
	historical := apply(cfg, "preserved")
	oldConfig := initial.Config
	oldConfig.Version = 1
	oldConfig.LabelFilter = gmail.LabelFilter{}
	oldRaw, _ := json.Marshal(oldConfig)
	if strings.Contains(string(oldRaw), "label_filter") {
		t.Fatal("historical config gained a v2 field")
	}
	historical.Notification.Config = oldRaw
	historical.Input.Notification.Config = oldRaw
	m.mu.Lock()
	err := m.savePlatformMemberLocked(historical)
	decodedOld, decodeErr := m.readPlatformMemberLocked(historical.ID)
	m.mu.Unlock()
	if err != nil || decodeErr != nil || !reflect.DeepEqual(decodedOld, historical) || !equalOnboardingSettings(oldConfig, oldRaw) {
		t.Fatal("historical v1 result was reinterpreted", err, decodeErr)
	}

	if gmailSourceState(t, m, req.RoomIdentity).SubscriptionVersion != initial.SubscriptionVersion {
		t.Fatal("normalization reconfigured")
	}
	cfg.IntervalSeconds = 75
	apply(cfg, "applied")
	current := gmailSourceState(t, m, req.RoomIdentity)
	if !reflect.DeepEqual(current.Config.LabelFilter, initial.Config.LabelFilter) || current.SubscriptionID != initial.SubscriptionID || !current.Baseline.Equal(initial.Baseline) {
		t.Fatal("interval reset")
	}
	req = nextMemberNotificationToggle(t, svc, req, current.SubscriptionVersion, false)
	pausedOp := applyCurrentMember(t, m, currentMemberRequest(req))
	paused := gmailSourceState(t, m, req.RoomIdentity)
	if pausedOp.Result.Status != "applied" || paused.Config.Enabled || !reflect.DeepEqual(paused.Config.LabelFilter, initial.Config.LabelFilter) {
		t.Fatal("toggle lost filter")
	}
	v1 := paused.Config
	v1.Version = 1
	v1.LabelFilter = gmail.LabelFilter{}
	if code := configureGmailFilterHTTP(t, m, req.RoomIdentity, &paused, v1); code != 400 {
		t.Fatal("v1 overwrite", code)
	}
	req = nextMemberNotificationToggle(t, svc, req, paused.SubscriptionVersion, false)
	rawV1, _ := json.Marshal(v1)
	req.Input.Enabled = nil
	req.Input.Notification = &memberNotificationSettings{Channel: "messages", Config: rawV1}
	if w := managerHTTP(m, "/v1/platforms/member/notifications", req); w.Code != 400 {
		t.Fatal("member v1 overwrite", w.Code, w.Body.String())
	}

	if code := configureGmailFilterHTTP(t, m, req.RoomIdentity, &initial, initial.Config); code != 409 {
		t.Fatal("stale version", code)
	}
	// Explicit same-account recovery keeps the filter and all progress.
	m.mu.Lock()
	account, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, req.Input.PlatformID, "gmail")
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	app, _ := m.platformCatalog.NotificationApplication(gmail.MessagesSourceID)
	enabled := paused.Clone()
	enabled.Config.Enabled = true
	recovered, err := app.Recover(enabled, account, m.notifications.Now(), true, 2)
	if err != nil || recovered == nil || !reflect.DeepEqual(recovered.(gmail.State).Config.LabelFilter, initial.Config.LabelFilter) {
		t.Fatal("recovery lost filter", err)
	}
	root, catalog := m.store.dir, m.platformCatalog
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m = testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
	loaded := gmailSourceState(t, m, req.RoomIdentity)
	m.mu.Lock()
	reopenedOld, err := m.readPlatformMemberLocked(historical.ID)
	m.mu.Unlock()
	if err != nil || !reflect.DeepEqual(reopenedOld, historical) {
		t.Fatal("reopen changed v1 receipt", err)
	}

	if !reflect.DeepEqual(loaded, paused) {
		t.Fatal("reopen changed subscription")
	}
	clear := loaded.Config
	clear.LabelFilter = gmail.LabelFilter{}
	if code := configureGmailFilterHTTP(t, m, req.RoomIdentity, &loaded, clear); code != 200 {
		t.Fatal("clear", code)
	}
	if !gmailSourceState(t, m, req.RoomIdentity).Config.LabelFilter.Empty() {
		t.Fatal("clear not saved")
	}
}

// Seed the predecessor from a real configured source and durable runner page,
// including a pending item whose original route/delivery ID must survive.
func seedGmailFilterUpgrade(t *testing.T, history bool) (string, string, gmail.State, *platforms.Catalog, roomsIndex) {
	t.Helper()
	m, _, req, _ := gmailLabelsFixture(t)
	cfg := gmail.DefaultConfig(req.Input.PlatformID)
	cfg.Target = platformMemberTarget(req.member())
	cfg.Enabled = true
	if code := configureGmailFilterHTTP(t, m, req.RoomIdentity, nil, cfg); code != 200 {
		t.Fatal(code)
	}
	s := gmailSourceState(t, m, req.RoomIdentity)
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		body := `{"emailAddress":"person@example.com","historyId":"100"}`
		switch r.URL.Path {
		case "/gmail/v1/users/me/profile":
		case "/gmail/v1/users/me/messages":
			body = `{"messages":[{"id":"a1"},{"id":"a2"},{"id":"a3"}],"nextPageToken":"scan-next"}`
		case "/gmail/v1/users/me/messages/a1", "/gmail/v1/users/me/messages/a2":
			id := filepath.Base(r.URL.Path)
			labels := `["INBOX"]`
			if id == "a2" {
				labels = `[]`
			}
			body = fmt.Sprintf(`{"id":%q,"threadId":"ff","labelIds":%s,"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[],"body":{"size":0}}}`, id, labels, fmt.Sprint(s.Baseline.UnixMilli()))
		default:
			t.Error("unexpected request", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	m.mu.Lock()
	runner := m.notifications.NewRunnerLocked(s.Metadata().Key)
	m.mu.Unlock()
	for range 4 {
		_, _ = runner.Step(t.Context())
	}
	s = gmailSourceState(t, m, req.RoomIdentity)
	if s.Page == nil || s.Page.Done != 2 || len(s.Inbox) != 1 || s.Skipped["outside_inbox"] != 1 {
		t.Fatal("incomplete seed", s.Page, s.Skipped)
	}
	path, err := m.notifications.StatePathLocked(s.Metadata().Key)
	if err != nil {
		t.Fatal(err)
	}
	// Persist target acceptance while deliberately losing source acknowledgment.
	if err := m.commitPlatformNotification(t.Context(), s.Metadata(), s.PendingItems()[0]); err != nil {
		t.Fatal(err)
	}
	root, catalog, index := m.store.dir, m.platformCatalog, m.index
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	if history {
		s.Scan = nil
		s.HistoryID = "100"
		s.HistoryToken = "history-next"
		s.HistoryTokens = []string{"history-next"}
		s.Page.EndHistory = "103"
	}
	if err := s.Validate(s.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(s)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	var config map[string]json.RawMessage
	_ = json.Unmarshal(fields["config"], &config)
	delete(config, "label_filter")
	config["version"] = json.RawMessage(`1`)
	fields["config"], _ = json.Marshal(config)
	fields["schema"] = json.RawMessage(`1`)
	raw, _ = json.Marshal(fields)
	wire, _ := json.Marshal(notificationEnvelope{SourceID: gmail.MessagesSourceID, Schema: 1, State: raw})
	if err := os.WriteFile(path, wire, 0600); err != nil {
		t.Fatal(err)
	}
	return root, path, s, catalog, index
}

func TestGmailNotificationUpgradeTransactionsAndRecovery(t *testing.T) {
	for _, boundary := range []string{"none", "journal", "backup", "source", "complete"} {
		t.Run(boundary, func(t *testing.T) {
			root, path, want, catalog, index := seedGmailFilterUpgrade(t, boundary == "source")
			before, _ := os.ReadFile(path)
			lock, err := lockDirectory(root)
			if err != nil {
				t.Fatal(err)
			}
			store := &Store{catalog: catalog, dir: root, lock: lock, snapshotWriter: snapshotWriter{ops: defaultSnapshotOps()}}
			t.Cleanup(func() { _ = store.Close() })
			offline := &roomManager{store: store, index: index}
			offline.initOfflinePlatform()
			const journal = "gmail.notifications-upgrade.json"
			rename := store.ops.rename
			injected := false
			store.ops.rename = func(from, to string) error {
				if err := rename(from, to); err != nil {
					return err
				}
				fail := boundary == "backup" && to == path+".v1.bak" || boundary == "source" && to == path
				if to == filepath.Join(root, journal) {
					var j platformUpgrade
					if readLarkUpgradeJournal(to, &j) == nil {
						fail = fail || boundary == "complete" && j.Complete || boundary == "journal" && !j.Complete
					}
				}
				if fail {
					injected = true
					return errors.New("post-rename crash")
				}
				return nil
			}
			_, err = offline.upgradeMemberNotificationsLocked()
			if boundary != "none" && (!injected || !errors.Is(err, ErrCommitUnknown)) {
				t.Fatal("fault", err)
			}
			if boundary == "none" && err != nil {
				t.Fatal(err)
			}
			if boundary != "none" && boundary != "complete" && checkMemberNotificationsUpgrade(root) == nil {
				t.Fatal("startup not fenced")
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			args := []string{"upgrade", "--rooms-dir", root}
			missing := savedOfflineCatalog(t, builtin.Definition, func(d *platforms.Definition) { d.Sources[0].Upgrade = nil })
			if boundary != "none" && boundary != "complete" {
				files := savedInputFiles(t, root)
				if err := runNotificationsUpgradeWithCatalog(args, &out, &out, missing); !errors.Is(err, ErrVersion) {
					t.Fatal("missing recovery capability", err)
				}
				if !reflect.DeepEqual(files, savedInputFiles(t, root)) {
					t.Fatal("failed recovery wrote files")
				}
			}
			if err := runNotificationsUpgradeWithCatalog(args, &out, &out, catalog); err != nil {
				t.Fatal("resume", err)
			}
			after, _ := os.ReadFile(path)
			var wire notificationEnvelope
			if decodeNotificationJSON(after, &wire) != nil || wire.Schema != 2 {
				t.Fatal("wrong format")
			}
			got, err := (&gmail.Source{}).Decode(wire.State, want.RoomIdentity)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal("upgrade changed progress/pending", err)
			}
			backup, err := os.ReadFile(path + ".v1.bak")
			if err != nil || !equalPlatformJSON(before, backup) {
				t.Fatal("backup", err)
			}
			if info, err := os.Stat(path + ".v1.bak"); err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("backup mode")
			}
			var j platformUpgrade
			if readLarkUpgradeJournal(filepath.Join(root, journal), &j) != nil || !j.Complete || len(j.Files) != 1 {
				t.Fatal("source transaction")
			}
			if _, err := os.Stat(filepath.Join(root, memberNotificationsJournal)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("replaced legacy journal")
			}
			files := savedInputFiles(t, root)
			if err := runNotificationsUpgradeWithCatalog(args, &out, &out, catalog); err != nil {
				t.Fatal("repeat", err)
			}
			if !reflect.DeepEqual(files, savedInputFiles(t, root)) {
				t.Fatal("repeat rewrote evidence")
			}
			reopened := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
			loaded := gmailSourceState(t, reopened, want.RoomIdentity)
			if !reflect.DeepEqual(loaded, want) {
				t.Fatal("reopened subscription differs")
			}
			svc := eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: want.RoomIdentity}})
			for range 2 {
				if err := reopened.notifications.Deliver(t.Context(), want.Metadata().Key, want.SubscriptionVersion); err != nil {
					t.Fatal("post-upgrade delivery", err)
				}
			}
			preview := inboxRoutingPreview(t, svc, MemberIdentity{RoomIdentity: want.RoomIdentity, AgentID: want.Config.Target.AgentID, MembershipID: want.Config.Target.MembershipID})
			if preview.SnapshotSeq != 1 || len(gmailSourceState(t, reopened, want.RoomIdentity).Inbox) != 0 {
				t.Fatal("upgrade duplicated accepted pending")
			}

		})
	}
}

func TestGmailNotificationUpgradeMixedTreeAndPreflight(t *testing.T) {
	for _, scenario := range []string{"valid", "invalid-state", "completed-journal"} {
		t.Run(scenario, func(t *testing.T) {
			root, path, _, _, index := seedGmailFilterUpgrade(t, false)
			before, _ := os.ReadFile(path)
			h := newLarkHarness(t)
			h.start()
			s := h.state()
			larkPath, err := h.m.notifications.StatePathLocked(s.Metadata().Key)
			if err != nil {
				t.Fatal(err)
			}
			larkRoom := h.m.roomDir(s.RoomID)
			larkIndex := h.m.index
			if err := h.m.close(); err != nil {
				t.Fatal(err)
			}
			copyLarkRollbackStore(t, larkRoom, filepath.Join(root, "rooms", s.RoomID))
			index.Rooms = append(index.Rooms, larkIndex.Rooms...)
			raw, _ := json.Marshal(index)
			if err := os.WriteFile(filepath.Join(root, "rooms.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			larkPath = filepath.Join(root, "rooms", s.RoomID, "notifications", filepath.Base(larkPath))
			larkBefore, _ := os.ReadFile(larkPath)
			const oldJournal = `{"version":1,"complete":true,"files":[]}`
			if scenario == "completed-journal" {
				seedLarkSchemaThree(t, root, larkPath, s)
				if err := os.WriteFile(filepath.Join(root, "gmail.notifications-upgrade.json"), []byte(oldJournal), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(filepath.Join(root, larkSearchUpgradeJournal), []byte(oldJournal), 0600); err != nil {
				t.Fatal(err)
			}
			if scenario == "invalid-state" {
				if err := os.WriteFile(larkPath, []byte(`{"invalid":true}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			catalog, err := platforms.NewCatalog(builtin.Definition, larkbuiltin.Definition)
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"upgrade", "--rooms-dir", root}
			var out bytes.Buffer
			files := savedInputFiles(t, root)
			if err := runNotificationsUpgradeWithCatalog(args, &out, &out, savedOfflineCatalog(t, builtin.Definition, nil)); err == nil {
				t.Fatal("missing Lark capability accepted")
			}
			if !reflect.DeepEqual(files, savedInputFiles(t, root)) {
				t.Fatal("missing capability changed tree")
			}
			err = runNotificationsUpgradeWithCatalog(args, &out, &out, catalog)
			if scenario != "valid" {
				if err == nil || !reflect.DeepEqual(files, savedInputFiles(t, root)) {
					t.Fatal("failed preflight changed tree", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			unchanged, _ := os.ReadFile(larkPath)
			journal, _ := os.ReadFile(filepath.Join(root, larkSearchUpgradeJournal))
			if !bytes.Equal(larkBefore, unchanged) || string(journal) != oldJournal {
				t.Fatal("other platform or journal rewritten")
			}
			after, _ := os.ReadFile(path)
			if bytes.Equal(before, after) {
				t.Fatal("Gmail not converted")
			}
			var transaction platformUpgrade
			if readLarkUpgradeJournal(filepath.Join(root, "gmail.notifications-upgrade.json"), &transaction) != nil || len(transaction.Files) != 1 || !strings.Contains(transaction.Files[0].Path, "gmail.messages.") {
				t.Fatal("transaction escaped Gmail source")
			}
		})
	}
}

func TestGmailLabelFilterChangeFencesInflightDetails(t *testing.T) {
	root, _, want, catalog, _ := seedGmailFilterUpgrade(t, false)
	var out bytes.Buffer
	if err := runNotificationsUpgradeWithCatalog([]string{"upgrade", "--rooms-dir", root}, &out, &out, catalog); err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
	_ = eventLiveService(t, &eventHarness{m: m, room: roomSummary{RoomIdentity: want.RoomIdentity}})
	started, release, readDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/gmail/v1/users/me/messages/a3" {
			t.Error("unexpected candidate", r.URL.Path)
		}
		close(started)
		<-release // Deliberately settle physically after cancellation/version change.
		body := fmt.Sprintf(`{"id":"a3","threadId":"ff","labelIds":["INBOX"],"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[],"body":{"size":0}}}`, fmt.Sprint(want.Baseline.UnixMilli()))
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	m.mu.Lock()
	runner := m.notifications.NewRunnerLocked(want.Metadata().Key)
	m.mu.Unlock()
	go func() { defer close(readDone); _, _ = runner.Step(context.Background()) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("detail did not start")
	}
	cfg := want.Config
	cfg.LabelFilter = gmail.LabelFilter{IncludeAny: []string{"work"}}
	saveDone := make(chan int, 1)
	go func() { saveDone <- configureGmailFilterHTTP(t, m, want.RoomIdentity, &want, cfg) }()
	deadline := time.Now().Add(3 * time.Second)
	for gmailSourceState(t, m, want.RoomIdentity).SubscriptionVersion == want.SubscriptionVersion {
		if time.Now().After(deadline) {
			t.Fatal("new configuration not persisted")
		}
		time.Sleep(time.Millisecond)
	}
	once.Do(func() { close(release) })
	select {
	case <-readDone:
	case <-time.After(3 * time.Second):
		t.Fatal("old read not settled")
	}
	select {
	case code := <-saveDone:
		if code != 200 {
			t.Fatal(code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("save not settled")
	}
	changed := gmailSourceState(t, m, want.RoomIdentity)
	if changed.Page.Done != want.Page.Done || !reflect.DeepEqual(changed.Observed, want.Observed) || !reflect.DeepEqual(changed.Inbox, want.Inbox) {
		t.Fatal("stale result committed")
	}
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
		body := fmt.Sprintf(`{"id":"a3","threadId":"ff","labelIds":["INBOX"],"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[],"body":{"size":0}}}`, fmt.Sprint(want.Baseline.UnixMilli()))
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	m.mu.Lock()
	runner = m.notifications.NewRunnerLocked(changed.Metadata().Key)
	m.mu.Unlock()
	_, _ = runner.Step(t.Context())
	final := gmailSourceState(t, m, want.RoomIdentity)
	if final.Page.Done != want.Page.Done+1 || final.Skipped["label_filtered"] != 1 || len(final.Inbox) != len(want.Inbox) {
		t.Fatal("new rule not used for outstanding candidate")
	}
}
