package room

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// These explicit offline commands convert local notification settings/scopes.
// They never start collectors, query a provider, or change progress and receipts.
func runNotificationsUpgradeWithCatalog(args []string, stdout, stderr io.Writer, catalog *platforms.Catalog) error {
	_, legacy, selected := catalog.LegacyNotificationUpgrade()
	if len(args) == 0 || (args[0] != "upgrade" && (!selected || args[0] != legacy.Command)) {
		return fmt.Errorf("usage: teamx notifications upgrade --rooms-dir ROOT (service must be stopped)")
	}
	flags := flag.NewFlagSet("notifications upgrade", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("rooms-dir", "", "existing service root")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *root == "" || flags.NArg() != 0 {
		return ErrRequest
	}
	abs, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrInvalid
	}
	lock, err := lockDirectory(abs)
	if err != nil {
		return err
	}
	store := &Store{catalog: catalog, dir: abs, lock: lock, snapshotWriter: snapshotWriter{ops: defaultSnapshotOps()}}
	defer store.Close()
	m := &roomManager{store: store, platformCatalog: catalog}
	m.initOfflinePlatform()
	if err := readSnapshot(m.indexPath(), &m.index, maxRoomsFileBytes); err != nil {
		return err
	}
	if err := m.validateIndex(); err != nil {
		return err
	}
	if _, err := m.platforms.Load(); err != nil {
		return err
	}
	count, err := m.upgradeMemberNotificationsLocked()
	if err != nil {
		return err
	}
	formats := []string{}
	for id, adapter := range m.notificationAdapters {
		formats = append(formats, fmt.Sprintf("%s/%s schema %d", id.Provider, id.Channel, adapter.Source.Schema()))
	}
	sort.Strings(formats)
	journals := []string{m.notificationUpgradeJournal()}
	for name := range m.sourceUpgradeTransactions() {
		journals = append(journals, name)
	}
	sort.Strings(journals)
	_, err = fmt.Fprintf(stdout, "Notification formats: %s; upgraded %d files. Subscription IDs, progress, frozen routes and receipts are preserved. Private .vN.bak backups and %s support recovery. After new deliveries, recover the latest complete state with a compatible binary; do not replace it with a pre-upgrade backup.\n", strings.Join(formats, ", "), count, strings.Join(journals, ", "))
	return err
}

func readPrivateNotificationJSON(path string) (json.RawMessage, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > maxGroupConfigBytes {
		return nil, ErrInvalid
	}
	var data json.RawMessage
	if err := readSnapshot(path, &data, maxGroupConfigBytes); err != nil {
		return nil, err
	}
	return data, nil
}

func decodeNotificationJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		return ErrInvalid
	}
	return nil
}
