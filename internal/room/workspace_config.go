package room

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
)

// Workspace is effective room configuration, never a set of runtime overrides.
type workspaceConfig struct {
	MemberDirectories map[string]string    `json:"member_directories,omitempty"`
	Root              string               `json:"root"`
	Repository        *workspaceRepository `json:"repository,omitempty"`
	Binding           *workspaceBinding    `json:"binding,omitempty"`
}

type workspaceRepository struct {
	Kind   string `json:"kind,omitempty"`
	URL    string `json:"url"`
	Branch string `json:"branch,omitempty"`
}

type workspaceBinding = platform.ProjectBinding

// Team suggestions may omit authentication; an effective binding must have
// exactly one source. Normalization always copies nested values.
func normalizeWorkspace(input workspaceConfig, suggestion bool, catalogs ...*platforms.Catalog) (workspaceConfig, error) {
	w := input
	w.MemberDirectories = nil
	for id, directory := range input.MemberDirectories {
		if !safeMembershipID(id) {
			return workspaceConfig{}, ErrIdentity
		}
		if directory == "" {
			continue
		}
		if !validDirectoryPath(directory) {
			return workspaceConfig{}, directoryError("directory_not_allowed")
		}
		if w.MemberDirectories == nil {
			w.MemberDirectories = map[string]string{}
		}
		w.MemberDirectories[id] = filepath.Clean(directory)
	}
	if w.Root == "" {
		w.Root = "workspaces"
	}
	if !validText(w.Root) || strings.ContainsAny(w.Root, "\\\x00") || strings.Contains(w.Root, "${") ||
		strings.HasPrefix(w.Root, "~") || strings.ContainsRune(w.Root, ':') ||
		len(w.Root) > 1024 || strings.IndexFunc(w.Root, unicode.IsControl) >= 0 || path.IsAbs(w.Root) {
		return workspaceConfig{}, fmt.Errorf("%w: workspace root must be a room-relative directory", ErrRequest)
	}
	w.Root = path.Clean(w.Root)
	if w.Root == "." || w.Root == ".." || strings.HasPrefix(w.Root, "../") {
		return workspaceConfig{}, fmt.Errorf("%w: workspace root escapes its directory", ErrRequest)
	}
	// Root-level management files and directories must not become workspaces.
	switch strings.ToLower(strings.Split(w.Root, "/")[0]) {
	case "agents", "resources", "notifications", "notification-queries", "room.json", "room-config.json", "collaboration", "collaboration.json", "discussion-restart.json", "human-read.json", askResultsFile, "room-input", inputUpgradeDirectory, inputUpgradeJournal, ".lock":
		return workspaceConfig{}, fmt.Errorf("%w: workspace root overlaps room management data", ErrRequest)
	}
	return normalizeWorkspaceBackend(w, suggestion, catalogs...)
}

// Return static diagnostics: URLs can contain credentials and must not be echoed.
func workspaceHTTPSURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" ||
		len(value) > 4096 || strings.IndexFunc(value, unicode.IsSpace) >= 0 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return &url.URL{}, ErrRequest
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u, nil
}

func workspaceProjectPath(value string) bool {
	if value == "" || len(value) > 2048 {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return false
			}
		}
	}
	return true
}

func workspaceMemberPath(w workspaceConfig, membership string) string {
	return path.Join(w.Root, membership)
}

func workspacePathsOverlap(a, b string) bool {
	// Conservatively protect case-insensitive hosts as well as Linux.
	a, b = strings.ToLower(a), strings.ToLower(b)
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// Check existing components, including the member directory, before reading or
// creating anything. Missing directories are allowed; symlinks are not.
func checkWorkspaceDirectory(roomDir, relative string) error {
	if !safeResourcePath(relative) {
		return ErrInvalid
	}
	current := roomDir
	parts := append([]string{""}, strings.Split(relative, "/")...)
	for _, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: workspace path contains a symlink or non-directory", ErrInvalid)
		}
	}
	return nil
}

func validateWorkspaceSnapshot(c managedRoomConfig, catalogs ...*platforms.Catalog) error {
	if c.PlatformToolsVersion < 0 || c.PlatformToolsVersion > 1 {
		return ErrInvalid
	}
	if c.Workspace == nil || c.WorkspaceVersion == 0 {
		return fmt.Errorf("%w: workspace and workspace_version must be present together", ErrInvalid)
	}
	w, err := normalizeWorkspace(*c.Workspace, false, catalogs...)
	if err != nil || !equalWorkspace(w, *c.Workspace) {
		return fmt.Errorf("%w: invalid or noncanonical workspace snapshot", ErrInvalid)
	}
	if err := validateMemberDirectories(w, c.Members); err != nil {
		return err
	}
	for _, member := range c.Members {
		if member.Workspace != workspaceMemberPath(w, member.MembershipID) {
			return fmt.Errorf("%w: member workspace differs from room configuration", ErrInvalid)
		}
	}
	return nil
}

func equalWorkspace(a, b workspaceConfig) bool {
	if !maps.Equal(a.MemberDirectories, b.MemberDirectories) || a.Root != b.Root || (a.Repository == nil) != (b.Repository == nil) || (a.Binding == nil) != (b.Binding == nil) {
		return false
	}
	return (a.Repository == nil || *a.Repository == *b.Repository) && (a.Binding == nil || *a.Binding == *b.Binding)
}
