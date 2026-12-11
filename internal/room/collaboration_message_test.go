package room

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestCollaborationMessageTargetInput(t *testing.T) {
	for _, body := range []string{
		`{"target":{"kind":"lead"},"text":"progress"}`,
		`{"target":{"kind":"assignment","id":"assignment-1"},"shared":true}`,
		`{"target_assignment_id":"assignment-1","target_membership_id":"member-1"}`,
		`{"target_assignment_id":"","target_membership_id":"lead-1"}`,
		`{"target_membership":"lead-1"}`,
	} {
		var req collaborationCoordinationRequest
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Fatal(body, err)
		}
	}
	for _, body := range []string{
		`{"target":{"kind":"lead"},"target_assignment_id":""}`,
		`{"target":{"kind":"lead"},"target_membership_id":null}`,
		`{"target":{"kind":"lead"},"target_membership":""}`,
		`{"TARGET":{"kind":"lead"},"TARGET_ASSIGNMENT_ID":""}`,
		`{"target":null}`,
		`{"target":{}}`,
		`{"target":{"kind":"lead","id":"worker-1"}}`,
		`{"target":{"kind":"assignment"}}`,
		`{"target":{"kind":"name","id":"worker-1"}}`,
	} {
		var req collaborationCoordinationRequest
		err := json.Unmarshal([]byte(body), &req)
		var d *requestDiagnostic
		if !errors.Is(err, ErrRequest) || !errors.As(err, &d) || d.Field != "target" || d.Outcome != "not_applied" {
			t.Fatal(body, err)
		}
	}
	for _, body := range []string{
		`{"target":{"kind":"lead","membership_id":"guess"}}`,
		`{"target":{"kind":"lead"},"unknown":"field"}`,
	} {
		var req collaborationCoordinationRequest
		if err := json.Unmarshal([]byte(body), &req); err == nil {
			t.Fatal("unknown field accepted", body)
		}
	}
}
