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
func serviceCurrentManifest(root string) (delivery.Manifest, error) {
	release, err := filepath.EvalSymlinks(filepath.Join(root, "current"))
	if err != nil {
		return delivery.Manifest{}, err
	}
	if filepath.Dir(release) != filepath.Join(root, "releases") {
		return delivery.Manifest{}, errors.New("current release escapes installation")
	}
	return delivery.Read(release)
}

func serviceCurrentComposition(root string) (delivery.Composition, error) {
	m, err := serviceCurrentManifest(root)
	return m.Identity(), err
}

// Before profiles were recorded only standard could be installed.
func recordedServiceProfile(profile string) string {
	if profile == "" {
		return "standard"
	}
	return profile
}

func requireSameServiceDelivery(a, b delivery.Manifest) error {
	if err := requireSameServiceComposition(a.Identity(), b.Identity()); err != nil {
		return err
	}
	if !delivery.ServiceProfile(a.Profile) || a.Profile != b.Profile {
		return errors.New("cross-profile replacement is not supported; use an exact offline archive with the installed profile and composition")
	}
	return nil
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
	return checkServiceUpgradeTarget(root, next, "")
}

func historicalStandard(m delivery.Manifest) bool {
	return m.Profile == "standard" && m.Composition != nil && m.Composition.Validate() == nil && m.Composition.ID == delivery.DefaultComposition().ID
}

func checkServiceUpgradeTarget(root, next, profile string) error {
	saved, registered, err := serviceRecordedDelivery(root)
	if err != nil {
		return err
	}
	current, err := serviceCurrentManifest(root)
	if profile == "" && errors.Is(err, os.ErrNotExist) {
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
		if err := requireSameServiceDelivery(saved, current); err != nil {
			return err
		}
	}
	target, err := delivery.Read(next)
	if err != nil {
		return err
	}
	if profile != "" {
		if !registered || !delivery.HistoricalMigrationTarget(profile) || target.Profile != profile || !delivery.IsProductDefault(profile, target.Identity()) {
			return errors.New("--profile requires a registered installation and the exact selected product archive")
		}
		if historicalStandard(saved) && historicalStandard(current) {
			return nil
		}
	}
	if historicalStandard(current) && delivery.HistoricalMigrationTarget(target.Profile) && delivery.IsProductDefault(target.Profile, target.Identity()) {
		return errors.New("cross-composition replacement requires explicit migration: use the target install.sh --upgrade --archive FILE --profile standard or opencsg")
	}
	return requireSameServiceDelivery(current, target)
}

func serviceRecordedDelivery(root string) (delivery.Manifest, bool, error) {
	var record delivery.Manifest
	raw, err := os.ReadFile(filepath.Join(root, "service.json"))
	if errors.Is(err, os.ErrNotExist) {
		return record, false, nil
	}
	if err != nil {
		return record, false, err
	}
	var fields struct {
		Profile     string                `json:"profile"`
		Composition *delivery.Composition `json:"composition"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return record, true, err
	}
	record.Profile, record.Composition = recordedServiceProfile(fields.Profile), fields.Composition
	return record, true, record.Identity().Validate()
}

// Run before creating Home or opening business state on managed startup.
func checkManagedComposition(root string, selected delivery.Manifest) error {
	saved, registered, err := serviceRecordedDelivery(root)
	if err != nil || !registered {
		return err
	}
	return requireSameServiceDelivery(saved, selected)
}
