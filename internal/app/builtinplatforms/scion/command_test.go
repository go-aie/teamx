package scion

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func TestCommandBackendRequiresExplicitSelectionAndResources(t *testing.T) {
	e := platforms.ConnectionEnvironment{Environment: []string{"PATH=/not-installed", "TEAMX_SCION_BIN=" + os.Args[0]}}
	profile := &platform.CLIProfile{Executable: os.Args[0]}
	e.CommandExecution = func(context.Context, command.Request) command.Result {
		t.Fatal("unexpected execution during selection")
		return command.Result{}
	}
	e.ManagedProgram = true
	d, err := (Accounts{}).Program(e, profile)
	if err != nil || d.Execute != nil || d.TempRoot != "" {
		t.Fatal("managed program selected isolation implicitly", d, err)
	}
	e.RequireIsolation = true
	if _, err := (Accounts{}).Program(e, profile); err == nil {
		t.Fatal("missing private root admitted")
	}
	e.TempRoot = t.TempDir()
	d, err = (Accounts{}).Program(e, profile)
	if err != nil || d.Execute == nil || d.TempRoot != e.TempRoot {
		t.Fatal("selected isolation lost", d, err)
	}
	e.CommandExecution = nil
	if _, err := (Accounts{}).Program(e, profile); err == nil {
		t.Fatal("missing backend admitted native fallback")
	}
}

func verificationProfile(t *testing.T, origin string) (string, *platform.CLIProfile, func(string)) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("a", 32), Executable: os.Args[0], CLIVersion: native.CLIVersion}
	source := filepath.Join(root, "scion-profiles", profile.Profile, "credentials.json")
	if err = os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(subject string) {
		data, _ := json.Marshal(map[string]string{origin: subject})
		if err := os.WriteFile(source, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("alice")
	return root, profile, write
}

func TestReviewVerificationScope(t *testing.T) {
	f := newNativeReviewFixture(t)
	origin := f.a.binding.Instance
	root, profile, write := verificationProfile(t, origin)
	a := platform.AccountSnapshot{URL: origin, CLIProfile: profile, Identity: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "scion", Instance: origin}, ID: platform.ExternalID{Namespace: "scion:subject", Value: "alice"}}}
	env := platforms.ConnectionEnvironment{ManagedProgram: true, RequireIsolation: true, DataRoot: root}
	def := native.Definition(os.Args[0])
	def.TempRoot = root
	versions, checks := 0, 0
	refresh := false
	def.Execute = func(_ context.Context, r command.Request) command.Result {
		switch r.Args[0] {
		case "--version":
			versions++
			r.Stdout.Write([]byte("scn " + native.CLIVersion))
		case "--json":
			checks++
			path := workspaceEnvironmentValue(r.Environment, "SCION_CREDENTIALS_FILE")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var creds map[string]string
			if err = json.Unmarshal(data, &creds); err != nil {
				t.Fatal(err)
			}
			if refresh {
				updated, _ := json.Marshal(map[string]string{origin: "refreshed"})
				if err := os.WriteFile(path, updated, 0600); err != nil {
					t.Fatal(err)
				}
			}
			json.NewEncoder(r.Stdout).Encode(map[string]string{"schema": "scion.cli.whoami/v1", "endpoint": origin, "subject": creds[origin]})
		default:
			t.Fatal(r.Args)
		}
		return command.Result{Settled: true}
	}
	replace := false
	f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
		dir := t.TempDir()
		values, err := (Accounts{}).PrepareCredentials(ctx, env, a, def, dir)
		if err != nil {
			return nil, err
		}
		if filepath.Dir(values["credentials_file"]) != dir {
			t.Fatal("shared writable copy")
		}
		if replace && args[3] == "branch" {
			write("bob")
		}
		return f.run(ctx, args...)
	}
	s, err := f.a.Create(t.Context(), f.q)
	if err != nil || checks != 1 || versions != 1 {
		t.Fatal(err, versions, checks)
	}
	if _, err := f.a.InspectWrite(t.Context(), f.q); err != nil || checks != 2 || versions != 2 {
		t.Fatal(err, versions, checks)
	}
	// An operator-selected binary is not pinned by the deployment.
	env.ManagedProgram = false
	before := checks
	if _, err := f.a.Read(t.Context(), s.Review); err != nil || checks-before != 2 {
		t.Fatal(err, checks)
	}
	env.ManagedProgram = true
	refresh = true
	before = checks
	if _, err := f.a.Read(t.Context(), s.Review); err != nil || checks-before != 2 {
		t.Fatal("private refresh authorized a fresh copy of the original credential", err, checks)
	}
	refresh = false
	versions, checks = 0, 0
	// A profile replacement between source inspection and the native write
	// must fail before the command can use the other account.
	f.q.Existing = &s
	f.q.RequestID = "other"
	replace = true
	if _, err := f.a.Update(t.Context(), f.q); !errors.Is(err, taskapi.ErrPermissionDenied) || checks != 2 || versions != 2 || f.writes != 1 {
		t.Fatal(err, versions, checks, f.writes)
	}
}

// Contains runs independent ancestry reads concurrently within one binding.
func TestScionRepositoryVerificationScope(t *testing.T) {
	f := nativePreparationFixture(t)
	b := f.a.binding
	origin := b.Repository.Instance
	root, profile, write := verificationProfile(t, origin)
	var versions, identities, reads atomic.Int32
	var bindingErr error
	h := platforms.WorkspaceHost{
		Environment: platforms.ConnectionEnvironment{RequireIsolation: true, ManagedProgram: true, TempRoot: root, DataRoot: root,
			Environment: []string{"TEAMX_SCION_BIN=" + os.Args[0]}, CommandExecution: func(context.Context, command.Request) command.Result { panic("unexpected backend") }},
		Runtime: BindConnection(),
		Account: platform.AccountSnapshot{URL: origin, PlatformID: b.Access.PlatformID, PlatformVersion: b.Access.PlatformVersion, CLIProfile: profile,
			Identity: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "scion", Instance: origin}, ID: platform.ExternalID{Namespace: "scion:subject", Value: "alice"}}},
		Identity: errors.New("identity"), Invalid: errors.New("invalid"),
		Check: func() error { return bindingErr },
		Run: func(context.Context, string, map[string]string, string, ...string) ([]byte, error) {
			panic("unexpected local execution")
		},
		RunCommand: func(ctx context.Context, _ tool.Definition, dir string, env map[string]string, args ...string) ([]byte, error) {
			data, err := os.ReadFile(env["SCION_CREDENTIALS_FILE"])
			if err != nil {
				return nil, err
			}
			var credentials map[string]string
			if err = json.Unmarshal(data, &credentials); err != nil {
				return nil, err
			}
			switch {
			case args[0] == "--version":
				versions.Add(1)
				return []byte("scn " + native.CLIVersion), nil
			case args[1] == "whoami":
				identities.Add(1)
				return json.Marshal(map[string]string{"schema": "scion.cli.whoami/v1", "endpoint": origin, "subject": credentials[origin]})
			default:
				reads.Add(1)
				if credentials[origin] != "alice" {
					t.Error("unverified invocation")
				}
				return f.run(ctx, dir, args...)
			}
		},
	}
	bind := func() codeapi.Repository {
		repo, err := preparationRepository(h, b)
		if err != nil {
			t.Fatal(err)
		}
		return repo
	}
	q := codeapi.ContainmentRequest{
		Version:  codeapi.VersionRef{Repository: b.Repository, ID: f.head},
		Required: []codeapi.VersionRef{f.q.Base, {Repository: b.Repository, ID: "c1" + strings.Repeat("d", 64)}},
	}
	r := bind()
	if got, err := r.Contains(t.Context(), q); err != nil || !got.Contains || versions.Load() != 1 || identities.Load() != 1 || reads.Load() != 2 {
		t.Fatal(got, err, versions.Load(), identities.Load(), reads.Load())
	}
	bindingErr = errors.New("revoked")
	if _, err := r.Contains(t.Context(), q); err == nil || reads.Load() != 2 {
		t.Fatal("revoked binding ran", err)
	}
	bindingErr = nil
	write("bob")
	if _, err := r.Contains(t.Context(), q); err == nil || reads.Load() != 2 {
		t.Fatal("changed credentials ran", err)
	}
	// A failed subject check must never make the next invocation eligible.
	prior := identities.Load()
	if _, err := r.Contains(t.Context(), q); err == nil || identities.Load() == prior || reads.Load() != 2 {
		t.Fatal("failed check reused", err)
	}
	write("alice")
	prior = identities.Load()
	if got, err := bind().Contains(t.Context(), q); err != nil || !got.Contains || identities.Load() != prior+1 || reads.Load() != 4 {
		t.Fatal("verification leaked across calls", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 || entries[0].Name() != "scion-profiles" {
		t.Fatal("private command directory retained", entries, err)
	}
}
