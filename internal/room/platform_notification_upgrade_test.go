//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	gitlabplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func TestSelectedLarkNotificationUpgradeOfflineAndRecovery(t *testing.T) {
	h := newLarkHarnessWithMembers(t, 1)
	h.start()
	want := h.state()
	path, err := h.m.notifications.StatePathLocked(want.Metadata().Key)
	if err != nil {
		t.Fatal(err)
	}
	root, index := h.m.store.dir, h.m.index
	if err := h.m.close(); err != nil {
		t.Fatal(err)
	}
	want = seedLarkSchemaThree(t, root, path, want)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	conversions := 0
	selected := savedOfflineCatalog(t, larkplatform.Definition, func(d *platforms.Definition) {
		convert := d.Sources[0].Upgrade.Convert
		d.Sources[0].Upgrade.Convert = func(raw json.RawMessage, from, to int, owner RoomIdentity) (json.RawMessage, notification.State, error) {
			conversions++
			return convert(raw, from, to, owner)
		}
	})
	missing := savedOfflineCatalog(t, larkplatform.Definition, func(d *platforms.Definition) { d.Sources[0].Upgrade = nil })
	args := []string{"upgrade", "--rooms-dir", root}
	var output bytes.Buffer
	files := savedInputFiles(t, root)
	if err := runNotificationsUpgradeWithCatalog(args, &output, &output, missing); !errors.Is(err, ErrVersion) {
		t.Fatal("missing historical codec accepted", err)
	}
	if !reflect.DeepEqual(files, savedInputFiles(t, root)) {
		t.Fatal("missing codec changed upgrade evidence")
	}
	lock, err := lockDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{catalog: selected, dir: root, lock: lock, snapshotWriter: snapshotWriter{ops: defaultSnapshotOps()}}
	t.Cleanup(func() { _ = store.Close() })
	offline := &roomManager{store: store, index: index}
	offline.initOfflinePlatform()
	rename := store.ops.rename
	store.ops.rename = func(from, to string) error {
		if err := rename(from, to); err != nil {
			return err
		}
		if to == path {
			return errors.New("injected post-rename failure")
		}
		return nil
	}
	if _, err := offline.upgradeMemberNotificationsLocked(); !errors.Is(err, ErrCommitUnknown) {
		t.Fatal("fault not latched", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	files = savedInputFiles(t, root)
	// The candidate is already published, but journal recovery still needs the
	// selected predecessor codec to revalidate the frozen conversion evidence.
	if err := runNotificationsUpgradeWithCatalog(args, &output, &output, missing); !errors.Is(err, ErrVersion) {
		t.Fatal("missing recovery codec accepted", err)
	}
	if !reflect.DeepEqual(files, savedInputFiles(t, root)) {
		t.Fatal("failed recovery changed evidence")
	}
	if err := runNotificationsUpgradeWithCatalog(args, &output, &output, selected); err != nil {
		t.Fatal("resume", err)
	}
	if conversions == 0 {
		t.Fatal("selected converter was not consumed")
	}
	backup, err := os.ReadFile(path + ".v3.bak")
	if err != nil || !equalPlatformJSON(before, backup) {
		t.Fatal("preimage changed", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var env notificationEnvelope
	if err := decodeNotificationJSON(after, &env); err != nil || env.Schema != lark.SearchSchema {
		t.Fatal("destination schema", err)
	}
	decoded, err := (&lark.SearchSource{}).Decode(env.State, want.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	got := decoded.(lark.State)
	if got.SubscriptionID != want.SubscriptionID || got.SubscriptionVersion != want.SubscriptionVersion || got.Binding != want.Binding || got.Baseline != want.Baseline || !reflect.DeepEqual(got.Inbox, want.Inbox) || !reflect.DeepEqual(got.Observed, want.Observed) || !reflect.DeepEqual(got.Accepted, want.Accepted) {
		t.Fatal("saved subscription evidence changed")
	}
	files = savedInputFiles(t, root)
	if err := runNotificationsUpgradeWithCatalog(args, &output, &output, selected); err != nil {
		t.Fatal("repeat", err)
	}
	if !reflect.DeepEqual(files, savedInputFiles(t, root)) {
		t.Fatal("repeat rewrote upgrade evidence")
	}
}

func TestSelectedGitLabNotificationUpgradeOffline(t *testing.T) {
	h, _ := newIndependentEventHarness(t)
	original := writeLegacyGitLabSettings(t, h.m, h.room.RoomIdentity, unifiedGitLabConfig(t, h))
	path := h.m.gitlabNotificationPath(h.room.RoomIdentity)
	root := h.m.store.dir
	sources := notificationSourceBytes(t, h.m, h.room.RoomIdentity)
	if err := h.m.close(); err != nil {
		t.Fatal(err)
	}
	inspections := 0
	selected := savedOfflineCatalog(t, gitlabplatform.Definition, func(d *platforms.Definition) {
		for i := range d.Sources {
			inspect := d.Sources[i].Application.Inspect
			d.Sources[i].Application.Inspect = func(state notification.State) (any, bool) { inspections++; return inspect(state) }
		}
	})
	missing := savedOfflineCatalog(t, gitlabplatform.Definition, func(d *platforms.Definition) {
		for i := range d.Sources {
			d.Sources[i].Application = nil
		}
	})
	args := []string{"upgrade", "--rooms-dir", root}
	var output bytes.Buffer
	files := savedInputFiles(t, root)
	if err := runNotificationsUpgradeWithCatalog(args, &output, &output, missing); err == nil {
		t.Fatal("missing native inspection accepted")
	}
	if !reflect.DeepEqual(files, savedInputFiles(t, root)) {
		t.Fatal("missing capability changed evidence")
	}
	if err := runNotificationsUpgradeWithCatalog(args, &output, &output, selected); err != nil {
		t.Fatal(err)
	}
	if inspections == 0 {
		t.Fatal("selected subscription inspection was not consumed")
	}
	backup, err := os.ReadFile(path + ".v2.bak")
	if err != nil || !equalPlatformJSON(original, backup) {
		t.Fatal("preimage changed", err)
	}
	assertNotificationSourceBytes(t, sources)
	files = savedInputFiles(t, root)
	if err := runNotificationsUpgradeWithCatalog(args, &output, &output, selected); err != nil {
		t.Fatal("repeat", err)
	}
	if !reflect.DeepEqual(files, savedInputFiles(t, root)) {
		t.Fatal("repeat rewrote evidence")
	}
	if _, err := os.Stat(filepath.Join(root, memberNotificationsJournal)); err != nil {
		t.Fatal("GitLab-only upgrade journal", err)
	}
}
