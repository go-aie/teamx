package platforms

import (
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/platform"
	"testing"
)

func TestReviewLinkUsesOnlySelectedReviewSource(t *testing.T) {
	repo := codeapi.RepositoryRef{Provider: "git", Instance: "https://code.invalid", RepositoryID: "code"}
	binding := codeapi.ReviewBinding{Provider: "review", Instance: "https://reviews.invalid", Scope: "reviews", Repository: repo}
	ref := codeapi.ReviewRef{Provider: binding.Provider, Instance: binding.Instance, Scope: binding.Scope, Repository: repo, NativeID: "23"}
	link := "https://reviews.invalid/changes/23"
	c := &Catalog{definitions: []Definition{{Type: platform.TypeDefinition{Provider: "review"}, CodeReviews: &CodeReviewSource{ReviewURL: func(got codeapi.ReviewRef) string {
		if got != ref {
			t.Fatal("different review", got)
		}
		return link
	}}}}}
	if v := c.ReviewLink(binding, ref); v.URL != link || v.Unavailable != "" {
		t.Fatal(v)
	}
	for _, bad := range []string{"javascript:alert(1)", "//reviews.invalid/23", "https://other.invalid/23", "https://u:p@reviews.invalid/23", "https://reviews.invalid/23?token=private", "https://reviews.invalid/23?", "https://reviews.invalid/23#private", "https://reviews.invalid/\\other"} {
		link = bad
		if v := c.ReviewLink(binding, ref); v.URL != "" || v.Unavailable != "review_web_unsafe" {
			t.Fatal(bad, v)
		}
	}
	other := ref
	other.Provider = "task-source"
	if v := c.ReviewLink(binding, other); v.URL != "" || v.Unavailable != "review_source_mismatch" {
		t.Fatal(v)
	}
	c.definitions[0].CodeReviews.ReviewURL = nil
	if v := c.ReviewLink(binding, ref); v.URL != "" || v.Unavailable != "review_web_unavailable" {
		t.Fatal(v)
	}
}
