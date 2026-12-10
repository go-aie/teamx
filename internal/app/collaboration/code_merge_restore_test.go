package collaboration

import (
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestCodeMergeRestoreAllRoomsBeforeNewWrites(t *testing.T) {
	repo := codeapi.RepositoryRef{Provider: "repository", Instance: "fixture", RepositoryID: "shared"}
	makeMerge := func(assignment, target string) CodeMerge {
		return CodeMerge{Assignment: Assignment{ID: assignment}, Bindings: codeapi.Bindings{Repository: codeapi.RepositoryBinding{Repository: repo}}, State: codeapi.MergeUnknown,
			Request: codeapi.MergeRequest{RequestID: "original-" + assignment, Strategy: codeapi.MergeCommit, Expected: codeapi.ReviewSnapshot{Target: codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: repo, Name: target}}}}}
	}
	one, two := makeMerge("room-one", "epic"), makeMerge("room-two", "main")
	c := &MergeCoordinator{}
	if err := c.Restore([]Execution{{Assignment: one.Assignment, CodeMerges: []CodeMerge{one}}, {Assignment: two.Assignment, CodeMerges: []CodeMerge{two}}}); err != nil {
		t.Fatal(err)
	}
	if c.reserve(makeMerge("new-room", "epic")) || c.reserve(makeMerge("new-room", "main")) {
		t.Fatal("unassembled Room lost its pending reservation")
	}
	if !c.reserve(one) || !c.reserve(two) {
		t.Fatal("original owner could not inspect")
	}
	// A malformed/conflicting restoration cannot partially reserve another key.
	fresh, conflict := makeMerge("fresh", "other"), makeMerge("different-owner", "epic")
	if err := c.Restore([]Execution{{Assignment: fresh.Assignment, CodeMerges: []CodeMerge{fresh}}, {Assignment: conflict.Assignment, CodeMerges: []CodeMerge{conflict}}}); err == nil {
		t.Fatal("conflicting durable owners accepted")
	}
	if !c.reserve(makeMerge("legitimate", "other")) {
		t.Fatal("failed restore changed coordinator")
	}
	c.release(one)
	if !c.reserve(makeMerge("new-room", "epic")) {
		t.Fatal("verified settlement did not release target")
	}
}
