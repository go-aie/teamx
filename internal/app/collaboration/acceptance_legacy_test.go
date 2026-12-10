package collaboration

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Old snapshots omit the new optional acceptance/history fields. Reading them
// must neither erase original unverified items nor invent a modern review.
func TestExecutionLegacyAcceptanceSnapshot(t *testing.T) {
	for _, completed := range []bool{false, true} {
		t.Run(map[bool]string{false: "pending-unverified", true: "historically-completed"}[completed], func(t *testing.T) {
			source := &executionSource{}
			var r *Runner
			if completed {
				r = deliveredRunner(t, source, ExecutionHost{})
			} else {
				r = deliveredRunner(t, source, ExecutionHost{}, "original unresolved check")
			}
			old := r.Snapshot()
			if completed {
				old.Phase = "completed"
				old.AcceptedBy = "historical-operator"
				old.LocalSettled = true
			}
			encoded, err := json.Marshal(old)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"Acceptances", "DeliveryVersions", "TechnicalRequests", "TechnicalID", "TechnicalPending", "AcceptanceEpoch", "FinishReceipts"} {
				delete(fields, key)
			}
			encoded, err = json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			var restored Execution
			if err := json.Unmarshal(encoded, &restored); err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(restored)
			view := restored.View()
			after, _ := json.Marshal(restored)
			if string(before) != string(after) || !reflect.DeepEqual(view.Delivery, old.Delivery) || view.DeliveryID != old.DeliveryID || len(view.Acceptances) != 0 || view.CurrentAcceptanceID != "" {
				t.Fatal("read changed historical evidence", view)
			}
			if completed {
				if !view.DeliveryAccepted || view.Phase != "completed" || !view.LocalSettled {
					t.Fatal("historical completion lost", view)
				}
			} else {
				if view.DeliveryAccepted || len(view.Delivery.Unverified) != 1 {
					t.Fatal("old unresolved item bypassed", view)
				}
				// Restore through the original owner; no delivery/acceptance migration.
				rr, err := NewRunner(source.d, restored, source, source, source, r.host)
				if err != nil {
					t.Fatal(err)
				}
				defer rr.Close(t.Context())
				err = rr.Finish(t.Context(), "legacy-finish", "operator", taskapi.CloseCompleted, restored.DeliveryID, "invented")
				if !errors.Is(err, taskapi.ErrConflict) || source.transitioned.Load() != 0 {
					t.Fatal("old pending delivery closed without acceptance", err)
				}
			}
		})
	}
}
