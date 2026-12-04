package room

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func (s *spaceServer) openApplicationCatalogs() error {
	for _, d := range s.assembly.config.platformCatalog.Definitions() {
		if d.OAuthApplications == nil {
			continue
		}
		if err := s.openApplicationCatalog(d.Type.Provider, d.OAuthApplications); err != nil {
			return err
		}
	}
	return nil
}
func (s *spaceServer) openApplicationCatalog(provider string, control *platforms.OAuthApplications) error {
	s.assembly.config.setApplicationSource(provider, registry.UnavailableOAuthApplications{})
	if control == nil {
		return nil
	}
	if !deploymentApplicationEnabled(s.access.config, provider) {
		return nil
	}
	path := filepath.Join(s.assembly.roots.Home, control.StorageFile)
	catalog, err := control.Open(registry.ApplicationStore{
		OtherGrant: func(app string, user int64, space string) (bool, error) {
			return s.otherApplicationGrant(provider, app, user, space)
		},
		Load: func() (registry.ApplicationSnapshot, error) {
			saved := registry.ApplicationSnapshot{Version: 1, Applications: []registry.Application{}}
			if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
				return saved, nil
			}
			err := readIdentitySnapshot(path, &saved)
			return saved, err
		},
		Save: func(saved registry.ApplicationSnapshot) error { return s.writer.save(path, saved, 1<<20) },
	})
	if err != nil {
		return err
	}
	if s.applicationCatalogs == nil {
		s.applicationCatalogs = map[string]registry.OAuthApplicationCatalog{}
	}
	s.applicationCatalogs[provider] = catalog
	return nil
}

func (a *serverAccess) serveApplications(w http.ResponseWriter, r *http.Request, provider string, control *platforms.OAuthApplications) {
	s := a.spaces
	if s.applicationCatalogs[provider] == nil {
		writeAPIError(w, hostToolUnavailable("managed_"+provider))
		return
	}
	if r.Method == http.MethodGet {
		apps := s.applicationCatalogs[provider].Public()
		// Include durable grant references, including closed/archived spaces. This
		// inventory is read-only; their original owners remain the only grant writers.
		impact, err := s.applicationGrantInventory(provider)
		if err != nil {
			writeAPIError(w, managedPlatformError(err))
			return
		}

		live := map[string]any{}
		for _, app := range apps {
			live[app.ID] = s.applicationCatalogs[provider].Impact(app.ID)
		}
		_ = writeJSON(w, map[string]any{"applications": apps, "grants": impact, "operations": live, "requires_restart": s.applicationCatalogs[provider].RequiresRestart()})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if readErr != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	input, decodeErr := control.Decode(data, a.public+control.CallbackPath)
	if decodeErr != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	if input.Settle {
		if err := s.applicationCatalogs[provider].Settle(r.Context(), input.Application.ID); err != nil {
			writeAPIError(w, managedPlatformError(err))
			return
		}
		_ = writeJSON(w, map[string]bool{"settled": true})
		return
	}
	app, err := s.applicationCatalogs[provider].Update(r.Context(), input.Application, input.Version)
	if err != nil {
		writeAPIError(w, managedPlatformError(err))
		return
	}
	_ = writeJSON(w, app)
}

type applicationGrantReference struct {
	ApplicationID string `json:"application_id"`
	OwnerUserID   string `json:"user_id"`
	SpaceID       string `json:"space_id"`
	CredentialID  string `json:"credential_id"`
	NativeUserID  int64  `json:"native_user_id"`
	State         string `json:"state"`
}

func (s *spaceServer) applicationGrantInventory(provider string) ([]applicationGrantReference, error) {
	out := []applicationGrantReference{}
	err := s.visitApplicationSnapshots(func(record SpaceRecord, saved registry.Snapshot) error {
		for _, grant := range saved.OAuthCredentials {
			if !controlGrantProvider(s.assembly.config.platformCatalog, provider, grant.Provider) {
				continue
			}
			if grant.OwnerUserID != record.OwnerUserID || grant.SpaceID != record.ID {
				return ErrIdentity
			}
			out = append(out, applicationGrantReference{grant.ApplicationID, record.OwnerUserID, record.ID, grant.ID, grant.UserID, grant.State})
		}
		return nil
	})
	return out, err
}

// This control-plane inventory is read-only. A service use holds the application
// gate while inspecting atomic snapshots, so a concurrent login/refresh cannot
// commit between this check and remote revocation. No Space lock is acquired.
func (s *spaceServer) visitApplicationSnapshots(visit func(SpaceRecord, registry.Snapshot) error) error {
	s.mu.Lock()
	records := append([]SpaceRecord{}, s.directory.Spaces...)
	s.mu.Unlock()
	for _, record := range records {
		var saved registry.Snapshot
		err := readIdentitySnapshot(filepath.Join(record.Roots.Data, "platform-connections.json"), &saved)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return ErrInvalid
		}
		if saved.Version != registry.OAuthSnapshotVersion {
			return ErrInvalid
		}
		if err := visit(record, saved); err != nil {
			return err
		}
	}
	return nil
}
func (s *spaceServer) otherApplicationGrant(provider, applicationID string, nativeUserID int64, spaceID string) (bool, error) {
	sharing := false
	err := s.visitApplicationSnapshots(func(record SpaceRecord, saved registry.Snapshot) error {
		for _, grant := range saved.OAuthCredentials {
			if !controlGrantProvider(s.assembly.config.platformCatalog, provider, grant.Provider) {
				continue
			}
			if grant.ApplicationID == applicationID && grant.UserID == nativeUserID && grant.State != "logged_out" {
				sharing = true
			}
		}
		for _, cleanup := range saved.OAuthCleanup {
			if !controlGrantProvider(s.assembly.config.platformCatalog, provider, cleanup.Provider) {
				continue
			}
			if record.ID != spaceID && cleanup.ApplicationID == applicationID && cleanup.State != "revoked" && (cleanup.NativeUserID == 0 || cleanup.NativeUserID == nativeUserID) {
				sharing = true
			}
		}
		return nil
	})
	return sharing, err
}

// Deployment policy remains in the trusted outer config boundary.
func deploymentApplicationEnabled(c startupConfig, provider string) bool {
	switch provider {
	case "gitlab":
		return c.Deployment.GitLab.Enabled
	}
	return false
}

func controlGrantProvider(c *platforms.Catalog, provider, stored string) bool {
	control := c.OAuthApplications(provider)
	return control != nil && control.GrantProvider(stored)
}
