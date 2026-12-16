package room

import (
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationOperationRecoveryGuidance(t *testing.T) {
	svc, d, e := liveReviewedRoomSnapshot(t)
	d.Version, e.Version = 3, 4
	e.FinishID = "original"
	e.FinishReceipts = map[string]collaboration.FinishReceipt{"original": {Action: taskapi.Submit, DeliveryID: e.DeliveryID, AcceptanceID: "ready", Basis: collaboration.CodeActionBasis{Kind: "reviewed", Actor: "verifier"}}}
	e.CodeTransitions = []collaboration.CodeTransition{{State: "planned", Request: taskapi.AuthorityTransition{RequestID: "original", Action: taskapi.EnterReview}}}
	check := func(owner, hint string) {
		t.Helper()
		n := e.CodeReviewNext(d, time.Now())
		g := localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
		if n == nil || g == nil || n.Owner != owner || g.Owner != owner || g.OperationID != "original" || !strings.Contains(g.Hint, hint) {
			t.Fatal(n, g)
		}
	}
	check("lead", "action=submit")
	e.CodeTransitions[0].State = "pending"
	check("operator", "read-only reconcile")
	e.CodeTransitions[0].State = "not_applied"
	e.CodeTransitions[0].Failure = &codeapi.Failure{Reason: "candidate_changed"}
	check("lead", "changed candidate")
	for range 2 {
		if err := svc.collaborationExecutionAttention(t.Context(), d, e); err != nil {
			t.Fatal(err)
		}
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, m := range state.Messages {
		if m.Event != nil && m.Event.Kind == "attention_required" && m.Event.ResultRef == "assignment:"+e.Assignment.ID {
			count++
		}
	}
	if count != 1 {
		t.Fatal("expected one blocker reminder", count)
	}
}
