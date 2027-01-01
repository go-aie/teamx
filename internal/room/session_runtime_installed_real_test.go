//go:build e2e && linux

package room

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/authn"
)

// Seeds two synthetic owners in a disposable installed instance. Authentication
// is a fixture; subsequent requests run against the archive's real HTTP server,
// SRT, model probe and DSH. This does not qualify real OpenCSG login.
func TestSessionRuntimeInstalledUsers(t *testing.T) {
	stage := os.Getenv("TEAMX_SESSION_RUNTIME_INSTALLED_USERS")
	if stage == "" {
		t.Skip("explicit disposable installed fixture required")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if stage != "seed" && stage != "sessions" {
		t.Fatal("unknown installed fixture stage")
	}
	_, err := os.Stat("/.dockerenv")
	must(err)
	guard, err := os.ReadFile("/acceptance/allow-installed-fixture")
	must(err)
	if string(guard) != "session-runtime-stage3\n" || os.Geteuid() == 0 {
		t.Fatal("requires the ordinary account in the disposable stage 3 container")
	}
	var r serviceRegistration
	must(readSnapshot("/opt/teamx/service.json", &r, maxPrivateFileBytes))
	if r.Home != "/var/lib/teamx" || r.UID != os.Geteuid() {
		t.Fatal("unexpected installed fixture identity")
	}
	c, err := testApplication().readDeployment(filepath.Join(r.Home, "config.toml"), true, false)
	must(err)
	release, err := filepath.EvalSymlinks(filepath.Join(r.Root, "current"))
	must(err)
	// Match serve's assembly before copying its defaults into a new Space.
	// Persisting the moving current link here would manufacture a Space that
	// switches launchers at upgrade instead of retaining its physical release.
	must(pinBundledRuntime(&c, serverLayout{Root: r.Root, Home: r.Home, Release: release}))
	c.installationID = r.InstallationID
	a, err := newServerAccess(c, "http://127.0.0.1:18088")
	must(err)
	if a.users == nil {
		t.Fatal("requires the installed multi-user composition")
	}
	type owner struct {
		Name, UserID, SpaceID, Home, Cookie string
	}
	var owners []owner
	if stage == "seed" {
		if len(a.users.saved.Users) != 0 {
			t.Fatal("fresh instance required; do not overwrite an earlier fixture")
		}
		directory := spaceDirectory{Version: 1}
		initializer := &spaceServer{assembly: spaceRuntimeAssembly{defaults: c.Runtime, config: serviceConfig{teamsSource: teamDefaultsPath(c.path)}}}
		for _, name := range []string{"alice", "bob"} {
			u, err := a.users.reserve(authn.Identity{Provider: "opencsg", Authority: c.Deployment.Authentication.Issuer, Subject: name, DisplayName: name}, c.Deployment.Authentication)
			must(err)
			must(initializer.initializeSpace(u.DefaultSpace))
			directory.Spaces = append(directory.Spaces, u.DefaultSpace)
			owners = append(owners, owner{Name: name, UserID: u.ID, SpaceID: u.DefaultSpace.ID, Home: u.DefaultSpace.Roots.Home})
		}
		must((&snapshotWriter{ops: defaultSnapshotOps()}).save(filepath.Join(r.Home, "spaces.json"), directory, maxPrivateFileBytes))
	} else {
		must(readSnapshot("/acceptance/owners.json", &owners, maxPrivateFileBytes))
	}
	now := time.Now().UTC()
	saved := renewableSnapshot{Version: 3, Binding: a.sessionBinding(), Sessions: map[string]savedRenewableSession{}}
	for i := range owners {
		o := &owners[i]
		u, ok := a.users.user(o.UserID)
		if !ok || u.DefaultSpace.ID != o.SpaceID || u.Identity.Subject != o.Name {
			t.Fatal("fixture identity changed")
		}
		token, err := randomAccessToken()
		must(err)
		o.Cookie = a.cookieName() + "=" + token
		digest := tokenDigest(token)
		saved.Sessions[hex.EncodeToString(digest[:])] = savedRenewableSession{
			userSubject: userSubject{u.ID, u.AuthVersion}, Expires: now.Add(24 * time.Hour),
			Renewal: &renewableSession{Created: now, VerifiedAt: now, VerifiedUntil: now.Add(authn.IdentityVerificationWindow), Revision: 1,
				Grant: authn.Grant{Provider: u.Identity.Provider, Authority: u.Identity.Authority, Subject: u.Identity.Subject, ClientID: c.Deployment.Authentication.ClientID,
					AccessToken: "isolated-fixture-access", RefreshToken: "isolated-fixture-refresh", AccessExpires: now.Add(24 * time.Hour), Scope: "openid profile"}},
		}
	}
	writer := &snapshotWriter{ops: defaultSnapshotOps()}
	must(writer.save(a.sessionPath(), saved, maxHostedSessionBytes))
	must(writer.save("/acceptance/owners.json", owners, maxPrivateFileBytes))
	t.Logf("prepared %d synthetic owners; no external authentication or model request", len(owners))
}
