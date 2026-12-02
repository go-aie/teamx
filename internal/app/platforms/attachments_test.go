package platforms_test

import (
	"testing"

	gitlabapp "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkapp "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	scionapp "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
)

func TestAttachmentSelectionHasNoCrossProviderFallback(t *testing.T) {
	providers := []string{"lark", "gitlab", "scion"}
	factories := []platforms.Factory{larkapp.Definition, gitlabapp.Definition, scionapp.Definition}
	for mask := range 8 {
		var selected []platforms.Factory
		for i, f := range factories {
			if mask&(1<<i) != 0 {
				selected = append(selected, f)
			}
		}
		c, err := platforms.NewCatalog(selected...)
		if err != nil {
			t.Fatal(err)
		}
		for i, provider := range providers {
			_, ok := c.Attachments(provider)
			if ok != (provider != "scion" && mask&(1<<i) != 0) {
				t.Fatalf("selection %d: unexpected attachment capability for %s", mask, provider)
			}
		}
		for _, provider := range []string{"scion", "unknown"} {
			if _, ok := c.Attachments(provider); ok || c.FindImages("![image](lark-image:img_fixture)", platform.SourceRef{Provider: provider}).References != 0 {
				t.Fatal("unsupported provider acquired another provider's images", provider)
			}
		}
	}
}

func TestAttachmentCatalogIsStaticValidatedAndDetached(t *testing.T) {
	original := gitlabapp.Definition()
	called := false
	discover := original.Attachments.Discover
	original.Attachments.Discover = func(text string, source platform.SourceRef) platforms.ImageReferences {
		called = true
		return discover(text, source)
	}
	c, err := platforms.NewCatalog(func() platforms.Definition { return original })
	if err != nil || called {
		t.Fatal("catalog invoked attachment callbacks", err)
	}
	original.Attachments.Download = nil
	c.Definitions()[0].Attachments.Account = nil
	a, _ := c.Attachments("gitlab")
	a.Match = nil
	a, ok := c.Attachments("gitlab")
	if !ok || a.Match == nil || a.Account == nil || a.Download == nil {
		t.Fatal("catalog attachment contract was mutated")
	}
	for _, change := range []func(*platforms.AttachmentApplication){
		func(a *platforms.AttachmentApplication) { a.Discover = nil },
		func(a *platforms.AttachmentApplication) { a.Match = nil },
		func(a *platforms.AttachmentApplication) { a.Account = nil },
		func(a *platforms.AttachmentApplication) { a.Download = nil },
	} {
		if _, err := platforms.NewCatalog(func() platforms.Definition {
			d := gitlabapp.Definition()
			change(d.Attachments)
			return d
		}); err == nil {
			t.Fatal("incomplete attachment contract accepted")
		}
	}
}
