package scion

import "testing"

func TestCodeReviewManagedArguments(t *testing.T) {
	for _, args := range [][]string{{"review", "create", "head"}, {"review", "push", "23", "head"}, {"review", "edit", "23", "--target", "other"}, {"review", "land", "23"}, {"review", "close", "23"}, {"review", "approve", "23"}, {"--repo=other", "review", "show", "23"}, {"review", "op-status", "id", "--repo=other"}, {"review", "unknown-write", "23"}, {"review", "show", "23", "-C", "/tmp"}} {
		if err := CodeArguments(args); err == nil {
			t.Fatalf("unmanaged Review write admitted: %v", args)
		}
	}
	for _, args := range [][]string{{"review", "show", "23"}, {"review", "ls"}, {"review", "op-status", "original-id"}} {
		if err := CodeArguments(args); err != nil {
			t.Fatal(args, err)
		}
	}
	// Ordinary managed working copies retain their native Review surface. The
	// stronger code-policy gate is selected by Room only for the new workflow.
	if _, err := WorkspaceArguments([]string{"review", "create", "head"}); err != nil {
		t.Fatal(err)
	}
}
