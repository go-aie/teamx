package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func TestCollaborationCodeInputsWireAndMixedShapes(t *testing.T) {
	for _, body := range []string{
		`{"publish":{"expected_head":"c1` + strings.Repeat("b", 64) + `"}}`,
		`{"delivery":{"publication_id":"publication","review_request_id":"review","commit":"exact","changes":["one"],"verification_refs":["actual"],"unverified":["pending"],"notes":["note"]}}`,
		`{"publish":{"expected_head":{"repository":{"provider":"git","instance":"local","repository_id":"repo"},"id":"exact"}}}`,
		`{"delivery":{"base":"base","branch":"task/one","commit":"exact","changes":["one"],"verification_refs":["actual"]}}`,
	} {
		var first, second collaborationExecutionRequest
		if err := json.Unmarshal([]byte(body), &first); err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(first)
		if err != nil || json.Unmarshal(wire, &second) != nil || !reflect.DeepEqual(first, second) {
			t.Fatal("wire changed input", err, string(wire))
		}
	}
	for _, legacy := range []string{"base", "branch", "dependencies", "review_id", "review_snapshot", "ReViEw_SnApShOt"} {
		for _, value := range []string{`null`, `""`, `[]`} {
			body := `{"delivery":{"publication_id":"publication","review_request_id":"review","commit":"exact","` + legacy + `":` + value + `}}`
			var req collaborationExecutionRequest
			var d *requestDiagnostic
			if err := json.Unmarshal([]byte(body), &req); !errors.As(err, &d) || d.Reason != "mixed_delivery_input" || d.Field != "delivery."+strings.ToLower(legacy) || d.Outcome != "not_applied" {
				t.Fatal("mixed shape accepted", body, err)
			}
		}
	}
	for _, body := range []string{
		`{"publish":{"expected_head":"HEAD"}}`,
		`{"publish":{"expected_head":" full "}}`,
		`{"publish":{"expected_head":"full","repository":null}}`,
		`{"delivery":{"publication_id":"publication","review_request_id":null,"commit":"exact"}}`,
		`{"delivery":{"publication_id":"publication","review_request_id":"review","commit":"exact","target":"other"}}`,
	} {
		var req collaborationExecutionRequest
		if err := json.Unmarshal([]byte(body), &req); err == nil {
			t.Fatal("invalid shape accepted", body)
		}
	}
}

func TestCollaborationCodeInputsAuthenticatedSuccess(t *testing.T) {
	m, svc, req, backend := collaborationCodeInputFixture(t)
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	run := func(action, id string, input any, revision uint64) collaboration.ExecutionView {
		t.Helper()
		body, _ := json.Marshal(input)
		args := []string{action, "--assignment", req.AssignmentID, "--id", id, "--input", "-"}
		if revision > 0 {
			args = append(args, "--revision", strconv.FormatUint(revision, 10))
		}
		var out bytes.Buffer
		if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, func(k string) string { return env[k] }); err != nil {
			t.Fatal(action, err, out.String())
		}
		var v collaboration.ExecutionView
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	pubRevision := svc.collaborationExecution(req.AssignmentID).Snapshot().Revision
	v := run("publish", "compact-publication", map[string]any{"publish": map[string]string{"expected_head": backend.commit}}, pubRevision)
	// New operations report the correct execution revision before saving intent;
	// the publication's original precondition is never silently refreshed.
	stale := req
	stale.OperationID, stale.ExpectedRevision = "compact-review", pubRevision
	stale.Review = &collaboration.ReviewInput{PublicationID: "compact-publication", Title: "Actual change", Body: "Actual author evidence"}
	w := managerHTTP(m, "/v1/collaboration/review", stale)
	var failure apiError
	if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || w.Code != http.StatusConflict || failure.Reason != "execution_revision_conflict" || failure.Field != "expected_revision" || failure.Outcome != "not_applied" {
		t.Fatal("lost revision diagnosis", w.Code, w.Body.String(), err)
	}
	if len(svc.collaborationExecution(req.AssignmentID).Snapshot().CodeReviews) != 0 {
		t.Fatal("stale revision saved a Review intent")
	}
	v = run("review", "compact-review", map[string]any{"review": collaboration.ReviewInput{PublicationID: "compact-publication", Title: "Actual change", Body: "Actual author evidence"}}, v.Revision)
	input := collaboration.DeliveryReferences{PublicationID: "compact-publication", ReviewRequestID: "compact-review", Commit: backend.commit, Changes: []string{"one.txt"}, VerificationRefs: []string{"actual author test record"}, Unverified: []string{"independent check pending"}, Notes: []string{"author note"}}
	v = run("delivery", "compact-delivery", map[string]any{"delivery": input}, 0)
	if v.Delivery == nil || v.Delivery.Base != backend.base || v.Delivery.Branch != backend.branch.Name || v.Delivery.ReviewID != backend.review.Review.NativeID || v.Delivery.ReviewSnapshot == nil || len(v.Delivery.Unverified) != 1 || len(v.Delivery.Notes) != 1 || v.DeliveryDigest == "" || v.Phase != "delivery_ready" {
		t.Fatal(v)
	}
	// Legacy full retries resolve exactly the same publication and delivery.
	run("publish", "compact-publication", map[string]any{"publish": collaboration.PublishInput{ExpectedHead: v.Publications[0].ExpectedHead}}, pubRevision)
	run("delivery", "compact-delivery", map[string]any{"delivery": v.Delivery}, 0)
	run("delivery", "compact-delivery", map[string]any{"delivery": input}, 0)
	backend.mu.Lock()
	published, created := backend.published, backend.created
	backend.mu.Unlock()
	if published != 1 || created != 1 {
		t.Fatal("retried native writes", published, created)
	}
}
