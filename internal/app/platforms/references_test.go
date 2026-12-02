package platforms_test

import (
	"testing"

	gitlabapp "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkapp "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
)

func TestReferenceAndWorkspaceDeclarationIsolation(t *testing.T) {
	catalog, err := platforms.NewCatalog(larkapp.Definition, gitlabapp.Definition)
	if err != nil {
		t.Fatal(err)
	}
	app, _ := catalog.ReferenceApplication("lark")
	app.Inbox.Read = nil
	app.Bind = nil
	copy, _ := catalog.ReferenceApplication("lark")
	if copy.Bind == nil || copy.Inbox.Read == nil {
		t.Fatal("caller mutated catalog native binding")
	}
	w, _ := catalog.WorkspaceApplication("gitlab")
	w.Askpass = nil
	next, _ := catalog.WorkspaceApplication("gitlab")
	if next.Askpass == nil {
		t.Fatal("caller mutated workspace capability")
	}
	definition := larkapp.Definition()
	definition.ReferenceApplication.Bind = nil
	if _, err := platforms.NewCatalog(func() platforms.Definition { return definition }); err == nil {
		t.Fatal("incomplete native binding accepted")
	}
	definition = gitlabapp.Definition()
	definition.Workspace.Execute = nil
	if _, err := platforms.NewCatalog(func() platforms.Definition { return definition }); err == nil {
		t.Fatal("incomplete workspace binding accepted")
	}
	// A missing provider never calls any selected native resolver.
	if _, ok := catalog.ReferenceApplication("scion"); ok {
		t.Fatal("unsupported provider acquired actions")
	}
}
func TestLarkLocatorValidationRunsBeforeNativeAdmission(t *testing.T) {
	app := larkapp.Definition().ReferenceApplication
	for _, q := range []platform.TargetQuery{{ObjectType: "project", Text: "example"}, {ObjectType: "chat", Text: "a\nb"}} {
		if err := app.ValidateLocator(platform.TargetLocator{Query: &q}); err == nil {
			t.Fatal("invalid native query accepted")
		}
	}
}
