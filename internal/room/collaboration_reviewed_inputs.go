package room

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

// Rebuild missing inputs from the same saved facts used for human notices.
// Include archived executions: retirement can precede the final summary.
// Room event receipts survive consumption, lost replies and dispatcher restart.
func (s *service) syncReviewedInputs(ctx context.Context, in collaboration.ProgressInput, progress collaboration.Progress) error {
	runs := make(map[string]collaboration.Execution)
	for _, e := range in.Executions {
		if e.ServiceReviewed(in.Definition) {
			runs[e.Assignment.ID] = e
		}
	}
	var result error
	for _, p := range progress.Tasks {
		e, ok := runs[p.AssignmentID]
		if !ok || e.Assignment.Task != p.Task || slices.Contains(in.Stopped, p.Task) || e.Delivery == nil || e.Paused || e.StopRequested || e.ControlPending != "" {
			continue
		}
		n := p.Next
		if p.Stage == "completed" && p.Task == in.Definition.Integration {
			n = collaboration.ProgressNext{Owner: "lead", Action: "report_result", AssignmentID: p.AssignmentID, CodeReferences: collaboration.CodeReferences{DeliveryID: e.DeliveryID, OperationID: e.FinishID}}
		}
		if n.Owner != "lead" || n.AssignmentID != p.AssignmentID || n.DeliveryID != e.DeliveryID {
			continue
		}
		// Initial delivery and its repair must use the identical original receipt.
		if n.Action == "verify_delivery" && e.Phase == "delivery_ready" && n.OperationID == "" {
			result = errors.Join(result, s.collaborationDeliveryReady(ctx, in.Definition, e))
			continue
		}
		var hint, input, previous string
		switch n.Action {
		case "verify_delivery":
			hint = "Check the exact author version. Reuse valid handoff_evidence and recheck affected inputs."
			// A previously accepted, target-dependent verdict may expire even
			// when all checks on the earlier ready report remain reusable.
			if count := len(e.Acceptances); count > 0 {
				a := e.Acceptances[count-1]
				if a.DeliveryID == e.DeliveryID && a.Decision == "accepted" {
					previous = a.ID
				}
			}
			if h := p.Code.HandoffEvidence; h != nil && h.Reason == "target_input_changed" {
				input = e.CodeReviewObservation.Snapshot.Target.Version.ID
			}
		case "request_changes", "prepare_review":
			hint = "Inspect the saved blocker and use the original Assignment and Review."
		case "merge":
			hint = "Check the current authorization and explicitly request managed merge."
		case "verify_merge_result":
			hint = "Independently verify the exact applied merge result."
		case "report_result":
			hint = "Recheck the complete scope and settlement in overview before reporting the final result."
		default:
			continue
		}
		key := fmt.Sprintf("%q", []string{n.Action, n.DeliveryID, n.AcceptanceID, n.MergeRequestID, n.OperationID, input, previous})
		id := collaborationDerivedID("review", key, p.AssignmentID)
		event := RoomEvent{ID: id, Kind: "attention_required", OperationID: id, ResultVersion: 1, ResultRef: "assignment:" + p.AssignmentID, Targets: []string{in.Definition.Lead.MembershipID}, Actor: Author{Kind: "system", ID: "collaboration"}}
		_, err := callRoomWrite[PostReceipt](ctx, s.room, AppendRoomEvent{RoomIdentity: in.Definition.Lead.RoomIdentity, Event: event, Summary: fmt.Sprintf("Assignment %s · %s. %s Check current guidance in collaboration status --assignment %s.", p.AssignmentID, n.Action, hint, p.AssignmentID), CreatedAt: e.DeliveryAt})
		result = errors.Join(result, err)
	}
	return result
}
