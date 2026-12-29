package room

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// The deleting user is the durable recovery record. Until the last snapshot
// commits, the name stays reserved and the account cannot be re-enabled.
// The caller holds adminMu, including on retries after restart.
func (s *spaceServer) deleteLocal(input userManagementInput) (err error) {
	if !s.access.localAccounts() {
		return ErrIdentity
	}
	if !validOperatorID(input.UserID) || !validLocalName(input.Name) || input.Status != "" {
		return ErrRequest
	}
	if err := s.writer.checkWriter(true); err != nil {
		return err
	}
	u := s.access.users
	user, ok := u.user(input.UserID)
	if !ok || user.Identity.Subject != input.Name || user.Status != "disabled" && user.Status != "deleting" {
		return ErrConflict
	}
	if !s.userSettled(user.ID) {
		return ErrBusy
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return ErrClosing
	}
	s.lifecycle.Add(1)
	defer s.lifecycle.Done()
	records := slices.Clone(s.directory.Spaces)
	s.mu.Unlock()

	home := u.home
	targets := []string{filepath.Join(home, "user-credentials", user.ID)}

	for _, record := range records {
		if record.OwnerUserID != user.ID {
			continue
		}
		root := filepath.Join(home, "spaces", record.ID)
		if !validSpaceID(record.ID) || record.Roots != (spaceRoots{root, filepath.Join(root, "data"), filepath.Join(root, "teams")}) {
			return ErrIdentity
		}
		targets = append(targets, root, filepath.Join(home, "space-reset", record.ID))
		for _, dir := range []string{root, record.Roots.Data, record.Roots.Teams} {
			lock, lockErr := lockDeletionDirectory(dir, dir == root)
			if lockErr != nil {
				return lockErr
			}
			if lock == nil {
				continue
			}
			defer func() { err = errors.Join(err, unlockDirectory(lock)) }()
			if dir == record.Roots.Data && checkSpaceResetSettled(dir) != nil {
				return ErrBusy
			}
		}
	}
	// Reuse the reset walker's descriptor-relative removal and mount checks.
	// Only whole private roots are eligible. External workspaces are never targets.
	storage := &spaceResetStorage{}
	for _, target := range targets {
		for _, keep := range []string{adminTokenPath(s.access.config), s.access.config.Deployment.Execution.Manifest, s.assembly.config.teamsSource} {
			if keep != "" && pathWithin(target, keep) {
				return resetPathError()
			}
		}
		if err := storage.inspect(target); err != nil {
			return err
		}
	}
	if user.Status == "disabled" {
		if _, err := u.changeAuthentication(user.ID, "deleting", ""); err != nil {
			return err
		}
	}
	for _, target := range targets {
		if err := storage.removePrivateTree(target); err != nil {
			return err
		}
	}
	if err := s.forgetUserSpaces(user.ID); err != nil {
		return err
	}
	return u.forgetLocal(user.ID)
}

// A partially cleaned account may already lack some directories. Do not
// recreate them on retry, or follow a replacement link to an unrelated root.
func lockDeletionDirectory(dir string, home bool) (*os.File, error) {
	if resolved, err := resolveFutureDirectory(dir); err != nil || resolved != dir {
		return nil, resetPathError()
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.IsDir() {
		return nil, resetPathError()
	}
	name := ".lock"
	if home {
		name = ".bundle.lock"
	}
	info, err = os.Lstat(filepath.Join(dir, name))
	if !errors.Is(err, os.ErrNotExist) && (err != nil || !info.Mode().IsRegular()) {
		return nil, resetPathError()
	}
	return lockDirectoryFile(dir, name)
}

func (x *spaceResetStorage) removePrivateTree(path string) error {
	parent := filepath.Dir(path)
	if resolved, err := resolveFutureDirectory(parent); err != nil || resolved != parent {
		return resetPathError()
	}
	root, err := os.OpenRoot(parent)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	id, err := resetIdentity(info)
	if err != nil {
		return err
	}
	return x.removeEntry(root, filepath.Base(path), path, id.Device)
}

// Publish in dependency order. Claims must never reference an absent Space,
// and a Space must never outlive its registered owner.
func (s *spaceServer) forgetUserSpaces(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := map[string]bool{}
	next := s.directory
	next.Spaces = slices.DeleteFunc(slices.Clone(next.Spaces), func(record SpaceRecord) bool {
		if record.OwnerUserID != id {
			return false
		}
		removed[record.ID] = true
		return true
	})
	if len(removed) == 0 {
		return nil
	}
	c := s.claims
	c.mu.Lock()
	defer c.mu.Unlock()
	claims := c.saved
	claims.Claims = slices.DeleteFunc(slices.Clone(claims.Claims), func(claim spacePathClaim) bool { return removed[claim.SpaceID] })
	claims.Computers = maps.Clone(claims.Computers)
	maps.DeleteFunc(claims.Computers, func(_ string, space string) bool { return removed[space] })
	if len(claims.Claims) != len(c.saved.Claims) || len(claims.Computers) != len(c.saved.Computers) {
		if err := c.writer.save(filepath.Join(c.home, "workspace-claims.json"), claims, maxPrivateFileBytes); err != nil {
			return err
		}
		c.saved = claims
	}
	if err := s.writer.save(filepath.Join(s.assembly.roots.Home, "spaces.json"), next, maxPrivateFileBytes); err != nil {
		return err
	}
	s.directory = next
	c.directory = next
	for space := range removed {
		delete(s.entries, space)
		delete(s.resetBusy, space)
	}
	return nil
}

func (u *hostedUsers) forgetLocal(id string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.failed {
		return ErrCommitUnknown
	}
	next := u.saved
	next.Users = slices.DeleteFunc(slices.Clone(next.Users), func(user externalUser) bool { return user.ID == id && user.Status == "deleting" })
	if len(next.Users) == len(u.saved.Users) {
		return ErrConflict
	}
	return u.saveLocked(next)
}
