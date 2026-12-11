package scion

import (
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"testing"
)

func TestReviewURLUsesScionWebRoute(t *testing.T) {
	r := codeapi.ReviewRef{Provider: "scion", Instance: "https://hub.invalid", Scope: "user/alice/repo", NativeID: "23"}
	if got := codeReviewSource().ReviewURL(r); got != "https://hub.invalid/src/user/alice/repo/reviews/23" {
		t.Fatal(got)
	}
	for _, change := range []func(*codeapi.ReviewRef){func(r *codeapi.ReviewRef) { r.Provider = "gitlab" }, func(r *codeapi.ReviewRef) { r.Instance = "https://secret@hub.invalid" }, func(r *codeapi.ReviewRef) { r.Instance += "?token=secret" }, func(r *codeapi.ReviewRef) { r.Scope = "../repo" }, func(r *codeapi.ReviewRef) { r.NativeID = "23/land" }, func(r *codeapi.ReviewRef) { r.NativeID = "023" }} {
		bad := r
		change(&bad)
		if got := reviewURL(bad); got != "" {
			t.Fatal(bad, got)
		}
	}
}
