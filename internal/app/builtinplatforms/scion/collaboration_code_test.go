package scion

import (
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"strings"
	"testing"
)

func TestCodeRepositoryUsesExplicitIdentity(t *testing.T) {
	b := codeapi.RepositoryBinding{Repository: codeapi.RepositoryRef{Provider: "scion", Instance: "https://scion.invalid", RepositoryID: "code/independent"}, Kind: "scion", Access: codeapi.AccessRef{SpaceID: "space", PlatformID: strings.Repeat("a", 32), PlatformVersion: 1}}
	source, binding, err := codeRepositorySource().Workspace(b)
	if err != nil || source.URL != "https://scion.invalid/code/independent" || binding.Project != "code/independent" || binding.PlatformID != strings.Repeat("a", 32) {
		t.Fatal(source, binding, err)
	}
	resolved, review, err := codeRepositorySource().ResolveURL(b.Repository.Instance, source.URL, b.Access)
	if err != nil || resolved != b || review.Repository != b.Repository || review.Access != b.Access {
		t.Fatal("repository URL", err)
	}
	for _, link := range []string{source.URL + "/issues/42", source.URL + "/issues/0", source.URL + "?ref=other", source.URL + "/..", "https://scion.invalid.other/code/independent", "https://scion.invalid/-other"} {
		if _, _, err := resolveCodeURL(b.Repository.Instance, link, b.Access); err == nil {
			t.Fatal(link)
		}
	}
	b.Kind = "git"
	if _, _, err := codeRepositorySource().Workspace(b); err == nil {
		t.Fatal("mismatched Workspace kind accepted")
	}
	if codeRepositorySource().Preparation == nil || codeRepositorySource().Bind == nil || codeReviewSource().Bind == nil || codeReviewSource().Combination == nil || !codeReviewSource().TargetProtection || !taskSource().SafeCodeCompletion || taskSource().Authority == nil {
		t.Fatal("retained-claim contribution not assembled")
	}
}
