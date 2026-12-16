package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/persistence"
)

// SessionReference validates the existing on-disk generation naming scheme.
func SessionReference(host Checkpoints, id MemberIdentity, statePath string) (Reference, bool, error) {
	ref, err := host.LoadReference()
	base := filepath.Base(statePath) + ".dsh"
	if err == nil {
		generation := strings.TrimPrefix(ref.Directory, base+"-")
		rotated := ref.Directory != generation && len(generation) == 32 && strings.Trim(generation, "0123456789abcdef") == ""
		if ref.Version != 1 || ref.MemberIdentity != id || (ref.Directory != base && !rotated) || (ref.Pending && !rotated) {
			return ref, false, fmt.Errorf("%w: session directory reference", persistence.ErrInvalid)
		}
		if ref.Pending {
			exists, err := host.StateExists(ref.Directory)
			if err != nil || exists {
				return ref, false, fmt.Errorf("%w: pending session generation already exists", persistence.ErrInvalid)
			}
		}
		return ref, !ref.Pending, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return ref, false, err
	}
	exists, err := host.StateExists(base)
	if err != nil {
		return ref, false, err
	}
	if !exists {
		return ref, false, nil
	}
	return ref, false, fmt.Errorf("%w: session state directory has no adapter reference", persistence.ErrInvalid)
}
