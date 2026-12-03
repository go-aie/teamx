package platforms

import (
	"testing"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func TestProfileSettingsSelectionAndSnapshotIsolation(t *testing.T) {
	binds := 0
	settings := &ProfileSettings{Label: "Account profile", Template: platform.CLIProfile{Version: 1, Executable: "/controlled/native"}}
	definition := Definition{Type: platform.TypeDefinition{Provider: "profile-test"}, Connection: &Connection{
		ProfileSettings: settings, Normalize: registry.Normalize, ValidProfile: func(string, platform.CLIProfile) bool { return true }, ValidMemberAccount: func(registry.Account) bool { return true }, Bind: func() ConnectionRuntime { binds++; return ConnectionRuntime{} },
	}}
	catalog, err := NewCatalog(func() Definition { return definition })
	if err != nil {
		t.Fatal(err)
	}
	settings.Template.Executable = "/mutated"
	got := catalog.GuidanceViews(nil)
	if len(got) != 1 || got[0].ProfileSettings.Template.Executable != "/controlled/native" || binds != 0 {
		t.Fatal(got, binds)
	}
	got[0].ProfileSettings.Template.Executable = "/projection-mutation"
	catalog.Definitions()[0].Connection.ProfileSettings.Label = "mutated"
	if next := catalog.GuidanceViews(nil); next[0].ProfileSettings.Template.Executable != "/controlled/native" || next[0].ProfileSettings.Label != "Account profile" {
		t.Fatal(next)
	}
	if disabled := catalog.GuidanceViews(map[string]string{"profile-test": "disabled"}); disabled[0].ProfileSettings != nil {
		t.Fatal("disabled editor advertised")
	}
	empty, _ := NewCatalog()
	if len(empty.GuidanceViews(nil)) != 0 || binds != 0 {
		t.Fatal("unselected account acquired resources")
	}
}
