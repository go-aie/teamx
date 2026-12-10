package platforms_test

import (
	"testing"

	builtiningitlab "github.com/go-aie/teamx/builtin/platforms/gitlab"
	builtinscion "github.com/go-aie/teamx/builtin/platforms/scion"
	"github.com/go-aie/teamx/extension"
	scionplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/platform"
)

func TestCollaborationTaskSourceSelectedComposition(t *testing.T) {
	for _, tc := range []struct {
		name      string
		entries   []extension.Extension
		available bool
	}{
		{"empty", nil, false},
		{"other-platform", []extension.Extension{builtiningitlab.Extension()}, false},
		{"scion", []extension.Extension{builtinscion.Extension()}, true},
		{"external-tool", []extension.Extension{{Name: "local", Tools: []platform.Tool{{Name: "local", Executable: "/must-not-run"}}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected, err := extension.Compose(tc.entries...)
			if err != nil {
				t.Fatal(err)
			}
			catalog, err := extensions.Catalog(selected)
			if err != nil {
				t.Fatal(err)
			}
			repository, repositoryOK := catalog.CodeRepository("scion")
			reviews, reviewOK := catalog.CodeReviews("scion")
			if repositoryOK != tc.available || reviewOK != tc.available {
				t.Fatal("code sources ignored selected composition")
			}
			if repositoryOK {
				repository.Workspace = nil
				reviews.Validate = nil
				defs := catalog.Definitions()
				defs[0].CodeRepository.Workspace = nil
				defs[0].CodeReviews.Validate = nil
				repository, _ = catalog.CodeRepository("scion")
				reviews, _ = catalog.CodeReviews("scion")
				if repository.Workspace == nil || repository.Bind == nil || reviews.Validate == nil || reviews.Bind == nil || reviews.Combination == nil || !reviews.TargetProtection {
					t.Fatal("code contributions mutable or retained combination missing")
				}
			}
			source, ok := catalog.TaskSource("scion")
			if ok != tc.available || ok && source.Facts == nil {
				t.Fatal("task source did not follow selection")
			}
			if ok {
				// Both accessor and Definitions return detached declarations.
				source.Facts = nil
				defs := catalog.Definitions()
				defs[0].Collaboration.Facts = nil
				source, ok = catalog.TaskSource("scion")
				if !ok || source.Facts == nil {
					t.Fatal("catalog contribution was mutable")
				}
			}
		})
	}
	d := scionplatform.Definition()
	d.Collaboration = &platforms.TaskSource{}
	if _, err := platforms.NewCatalog(func() platforms.Definition { return d }); err == nil {
		t.Fatal("incomplete source admitted")
	}
}
