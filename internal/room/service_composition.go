package room

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/go-aie/teamx/internal/delivery"
)

func serviceReleaseComposition(release string) (delivery.Composition, error) {
	m, err := delivery.Read(release)
	if err != nil {
		return delivery.Composition{}, err
	}
	return m.Identity(), nil
}
func serviceCurrentComposition(root string) (delivery.Composition, error) {
	release, err := filepath.EvalSymlinks(filepath.Join(root, "current"))
	if err != nil {
		return delivery.Composition{}, err
	}
	if filepath.Dir(release) != filepath.Join(root, "releases") {
		return delivery.Composition{}, errors.New("current release escapes installation")
	}
	return serviceReleaseComposition(release)
}
func recordedServiceComposition(c *delivery.Composition) (delivery.Composition, error) {
	if c == nil {
		return delivery.DefaultComposition(), nil
	}
	return *c, c.Validate()
}
func requireSameServiceComposition(a, b delivery.Composition) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if err := b.Validate(); err != nil {
		return err
	}
	if a.ID != b.ID {
		return errors.New("cross-composition replacement is not supported; use an archive with the installed composition")
	}
	return nil
}

// Both publication and selection check the boundary. This rejects before
// backup/stop, and repeats before the final switch under maintenance locks.
func checkServiceReplacement(root, next string) error {
	saved, registered, err := serviceRecordedComposition(root)
	if err != nil {
		return err
	}
	current, err := serviceCurrentComposition(root)
	if errors.Is(err, os.ErrNotExist) {
		// A lost current target must not erase the recorded upgrade boundary.
		if _, statErr := os.Stat(filepath.Join(root, "current")); errors.Is(statErr, os.ErrNotExist) {
			if registered {
				current, err = saved, nil
			} else if _, linkErr := os.Lstat(filepath.Join(root, "current")); errors.Is(linkErr, os.ErrNotExist) {
				return nil
			}
		}
	}
	if err != nil {
		return err
	}
	if registered {
		if err := requireSameServiceComposition(saved, current); err != nil {
			return err
		}
	}
	target, err := serviceReleaseComposition(next)
	if err != nil {
		return err
	}
	return requireSameServiceComposition(current, target)
}

func serviceRecordedComposition(root string) (delivery.Composition, bool, error) {
	raw, err := os.ReadFile(filepath.Join(root, "service.json"))
	if errors.Is(err, os.ErrNotExist) {
		return delivery.Composition{}, false, nil
	}
	if err != nil {
		return delivery.Composition{}, false, err
	}
	var record struct {
		Composition *delivery.Composition `json:"composition"`
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return delivery.Composition{}, true, err
	}
	c, err := recordedServiceComposition(record.Composition)
	return c, true, err
}

// Run before creating Home or opening business state on managed startup.
func checkManagedComposition(layout serverLayout) error {
	saved, registered, err := serviceRecordedComposition(layout.Root)
	if err != nil || !registered {
		return err
	}
	selected, err := serviceReleaseComposition(layout.Release)
	if err != nil {
		return err
	}
	return requireSameServiceComposition(saved, selected)
}
