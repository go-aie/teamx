package room

import (
	"testing"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func TestOAuthPlanningKeepsTokensAndOtherProviderGrantsWithOwner(t *testing.T) {
	file := registry.Snapshot{Version: registry.OAuthSnapshotVersion,
		Platforms: []registry.Record{
			{Platform: platform.Platform{ID: "selected", Provider: "gitlab"}, CredentialID: "credential"},
			{Platform: platform.Platform{ID: "other", Provider: "gmail"}, CredentialID: "other-credential"},
		},
		OAuthApplications: []registry.OAuthApplication{{ID: "app"}, {ID: "other-app", Provider: "gmail"}},
		OAuthCredentials: []registry.OAuthCredential{
			{ID: "credential", ApplicationID: "app", AccessToken: "access", RefreshToken: "refresh"},
			{ID: "other-credential", ApplicationID: "other-app", AccessToken: "other-access", RefreshToken: "other-refresh"},
		},
		OAuthClientImports: []registry.OAuthClientImport{
			{ID: "import", ActorID: "owner"},
			{ID: "other-user-import", ActorID: "another"},
			{ID: "other-app-import", ActorID: "owner", ReplacesApplicationID: "other-app"},
		},
		OAuthCleanup: []registry.OAuthCleanup{{ID: "cleanup"}},
	}
	plan := oauthPlanningSnapshot(file, "gitlab", "owner")
	if len(plan.Platforms) != 1 || plan.Platforms[0].ID != "selected" || len(plan.OAuthCredentials) != 1 || len(plan.OAuthApplications) != 1 || len(plan.OAuthClientImports) != 1 || len(plan.OAuthCleanup) != 0 {
		t.Fatal("planning received another owner/provider's state")
	}
	credential, app, err := registry.OAuthRecord(plan, "credential")
	if err != nil || app.ID != "app" || credential.AccessToken != "" || credential.RefreshToken != "" {
		t.Fatal("planning lost metadata or received token material")
	}
	if file.OAuthCredentials[0].AccessToken != "access" || file.OAuthCredentials[0].RefreshToken != "refresh" {
		t.Fatal("planning changed the grant owner's snapshot")
	}
}
