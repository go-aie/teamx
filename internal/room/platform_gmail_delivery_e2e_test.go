//go:build e2e && (darwin || linux)

package room

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Uses real development archives, without OS service registration or user data.
func TestGmailDeliveryRealArchives(t *testing.T) {
	first, next, other := os.Getenv("TEAMX_GMAIL_DELIVERY_ARCHIVE"), os.Getenv("TEAMX_GMAIL_DELIVERY_NEXT"), os.Getenv("TEAMX_GMAIL_DELIVERY_OTHER")
	if first == "" || next == "" || other == "" {
		t.Skip("explicit Gmail standard, second-version and different-composition archives required")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	publish := func(archive string) (string, error) {
		t.Helper()
		f, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		sum, err := serviceHash(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		return publishServiceArchive(root, archive, sum)
	}
	previous := ""
	for _, archive := range []string{first, first, next} {
		release, err := publish(archive)
		if err != nil {
			t.Fatal(err)
		}
		if archive == next && release == previous {
			t.Fatal("upgrade did not use an actual second release")
		}
		if err = selectServiceRelease(root, release); err != nil {
			t.Fatal(err)
		}
		program, err := installedServiceProgram(root, filepath.Base(release))
		if err != nil || program.Composition == nil || !reflect.DeepEqual(program.Composition.Platforms, []string{"gmail"}) {
			t.Fatal("incorrect installed composition", err)
		}
		previous = release
	}
	before, err := serviceInventory(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = publish(other); err == nil || !strings.Contains(err.Error(), "cross-composition") {
		t.Fatal("cross-composition archive accepted", err)
	}
	after, err := serviceInventory(root)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("rejected archive changed installation tree", err)
	}
}
