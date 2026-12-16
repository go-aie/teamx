package scion

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scionauth"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Discovery reads only TeamX-managed profiles, never the operator's global CLI
// login. Paths and credentials are private; the selected native account is public.
type ProfileOption = scionauth.ProfileOption
type Discovery = scionauth.Discovery

// ResolveCLI accepts either the thin wrapper or native scn. Both report the
// same pinned version and run through TeamX's isolated process environment.
func ResolveCLI(ctx context.Context, execution tool.Definition) (string, error) {
	executable := execution.Executable
	p := platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("0", 32), CLIVersion: CLIVersion, Executable: executable}
	if !ValidProfile(p) {
		return "", failure("cli_unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out := &boundedOutput{cancel: cancel}
	process := tool.Process{Definition: execution, Input: strings.NewReader(""), Output: out, Error: io.Discard}
	code := process.Run(ctx, []string{"--version"})
	if ctx.Err() != nil {
		return "", failure("timeout")
	}
	if code == 127 {
		return "", failure("cli_unavailable")
	}
	if code != 0 || strings.TrimSpace(string(out.data)) != "scn "+CLIVersion {
		return "", failure("cli_version_mismatch")
	}
	return executable, nil
}

func Discover(ctx context.Context, root, origin string, execution tool.Definition) (Discovery, error) {
	result := Discovery{Profiles: []ProfileOption{}}
	var err error
	result.Executable, err = ResolveCLI(ctx, execution)
	if err != nil {
		return result, err
	}
	parent := filepath.Join(root, "scion-profiles")
	info, err := os.Lstat(parent)
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return result, failure("credential_unavailable")
	}
	dir, err := os.Open(parent)
	if err != nil {
		return result, failure("credential_unavailable")
	}
	defer dir.Close()
	entries, err := dir.ReadDir(129)
	if err != nil && err != io.EOF {
		return result, failure("credential_unavailable")
	}
	if len(entries) > 128 {
		return result, failure("capacity")
	}
	for _, entry := range entries {
		if _, e := os.Lstat(filepath.Join(parent, entry.Name(), ".login-pending")); !os.IsNotExist(e) {
			continue
		}
		if !tool.OpaqueID(entry.Name()) {
			continue
		}
		p := platform.CLIProfile{Version: 1, Brand: "scion", Profile: entry.Name(), CLIVersion: CLIVersion, Executable: result.Executable}
		validation := VerifyProfile(ctx, root, origin, p, execution)
		if ctx.Err() != nil {
			return result, failure("timeout")
		}
		// A concurrent login may have created its marker after ReadDir.
		if _, e := os.Lstat(filepath.Join(parent, entry.Name(), ".login-pending")); !os.IsNotExist(e) {
			continue
		}
		if validation.Status == "valid" {
			result.Profiles = append(result.Profiles, ProfileOption{Profile: p.Profile, Username: validation.Username})
		} else {
			result.Unavailable++
		}
	}
	sort.Slice(result.Profiles, func(i, j int) bool {
		if result.Profiles[i].Username == result.Profiles[j].Username {
			return result.Profiles[i].Profile < result.Profiles[j].Profile
		}
		return result.Profiles[i].Username < result.Profiles[j].Username
	})
	return result, nil
}

// Login creates a fresh managed profile and delegates token validation/storage
// to the pinned CLI. A failed or cancelled login removes only its own new dir.
// The PAT exists only in memory/stdin and the CLI-owned private credential file.
func Login(ctx context.Context, root, origin, id string, pat platform.Secret, execution tool.Definition) (profile platform.CLIProfile, validation platform.Validation, err error) {
	return login(ctx, root, origin, id, "", pat, execution)
}

// LoginPending keeps the profile private until its registry record is durable.
func LoginPending(ctx context.Context, root, origin, id, owner string, pat platform.Secret, execution tool.Definition) (platform.CLIProfile, platform.Validation, error) {
	if !tool.OpaqueID(owner) {
		return platform.CLIProfile{}, platform.Validation{}, failure("invalid_profile")
	}
	return login(ctx, root, origin, id, owner, pat, execution)
}

func login(ctx context.Context, root, origin, id, owner string, pat platform.Secret, execution tool.Definition) (profile platform.CLIProfile, validation platform.Validation, err error) {
	if !tool.OpaqueID(id) || !platform.ValidCredential(pat.Reveal()) {
		return profile, validation, failure("invalid_profile")
	}
	executable, err := ResolveCLI(ctx, execution)
	if err != nil {
		return
	}
	profile = platform.CLIProfile{Version: 1, Brand: "scion", Profile: id, CLIVersion: CLIVersion, Executable: executable}
	parent := filepath.Join(root, "scion-profiles")
	if e := os.Mkdir(parent, 0700); e != nil && !os.IsExist(e) {
		return profile, validation, failure("credential_unavailable")
	}
	info, e := os.Lstat(parent)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return profile, validation, failure("credential_unavailable")
	}
	dir := filepath.Join(parent, id)
	if os.Mkdir(dir, 0700) != nil {
		return profile, validation, failure("credential_unavailable")
	}
	if os.WriteFile(filepath.Join(dir, ".login-pending"), []byte(owner), 0600) != nil {
		_ = os.RemoveAll(dir)
		return profile, validation, failure("credential_unavailable")
	}
	completed := false
	defer func() {
		// Conversation attempts are settled under the registry gate, including
		// failed logins whose credential file may already exist.
		if !completed && owner == "" {
			_ = os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, "credentials.json")
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out := &boundedOutput{cancel: cancel}
	privateRoot, e := filepath.EvalSymlinks(dir)
	if e != nil {
		return profile, validation, failure("credential_unavailable")
	}
	process := tool.Process{TempRoot: privateRoot, Definition: execution, Values: ProgramValues(origin, path, execution), Input: strings.NewReader(pat.Reveal()), Output: out, Error: io.Discard}
	code := process.Run(ctx, []string{"--json", "login", origin, "--with-token"})
	if ctx.Err() != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return profile, validation, failure("timeout")
		}
		return profile, validation, failure("cancelled")
	}
	if owner != "" && code == 5 {
		return profile, validation, failure("credential_rejected")
	}
	if code != 0 {
		return profile, validation, failure("login_failed")
	}
	var login struct{ Schema, Endpoint, Subject string }
	if json.Unmarshal(out.data, &login) != nil || login.Schema != "scion.cli.login/v1" || login.Endpoint != origin {
		return profile, validation, failure("invalid_response")
	}
	validation = VerifyProfile(ctx, root, origin, profile, execution)
	if validation.Status != "valid" {
		return profile, validation, failure(validation.ErrorCode)
	}
	if validation.Username != login.Subject || owner != "" && strings.Contains(login.Subject, pat.Reveal()) {
		return profile, validation, failure("identity_mismatch")
	}
	if ctx.Err() != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return profile, validation, failure("timeout")
		}
		return profile, validation, failure("cancelled")
	}
	if owner == "" && os.Remove(filepath.Join(dir, ".login-pending")) != nil {
		return profile, validation, failure("credential_unavailable")
	}
	completed = true
	return profile, validation, nil
}

// Logout removes only a TeamX-managed profile. It never invokes the operator's
// global CLI logout or revokes the PAT on the remote instance. The caller must
// first invalidate every sharing connection and settle its credential copies.
func Logout(root, origin string, profile platform.CLIProfile) error {
	if !ValidProfile(profile) {
		return failure("invalid_profile")
	}
	parent := filepath.Join(root, "scion-profiles")
	dir := filepath.Join(parent, profile.Profile)
	for _, path := range []string{parent, dir} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			return failure("credential_unavailable")
		}
	}
	path := filepath.Join(dir, "credentials.json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if os.RemoveAll(dir) != nil {
			return failure("credential_unavailable")
		}
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 1<<20 {
		return failure("credential_unavailable")
	}
	f, err := os.Open(path)
	if err != nil {
		return failure("credential_unavailable")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return failure("credential_unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	var credentials map[string]string
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &credentials) != nil || len(credentials) != 1 || !platform.ValidCredential(credentials[origin]) {
		return failure("credential_unavailable")
	}
	if os.RemoveAll(dir) != nil {
		return failure("credential_unavailable")
	}
	return nil
}

// SettlePending only touches the exact attempt. A missing marker can mean
// publication already succeeded, never permission to delete a directory.
func SettlePending(root, id, owner string, publish bool) error {
	if !tool.OpaqueID(id) || !tool.OpaqueID(owner) {
		return failure("invalid_profile")
	}
	parent := filepath.Join(root, "scion-profiles")
	dir := filepath.Join(parent, id)
	for _, path := range []string{parent, dir} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) && !publish {
			return nil
		}
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			return failure("credential_unavailable")
		}
	}
	if publish {
		info, err := os.Lstat(filepath.Join(dir, "credentials.json"))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() == 0 || info.Size() > 1<<20 {
			return failure("credential_unavailable")
		}
	}
	marker := filepath.Join(dir, ".login-pending")
	info, err := os.Lstat(marker)
	if os.IsNotExist(err) && publish {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != int64(len(owner)) {
		return failure("credential_unavailable")
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != owner {
		return failure("credential_unavailable")
	}
	if publish {
		return os.Remove(marker)
	}
	return os.RemoveAll(dir)
}
