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

func TestCollaborationAcceptanceInputsWire(t *testing.T) {
	for _, subject := range []string{
		`{"stage":"author","pr_request_id":"original-review","commit":"actual-commit"}`,
		`{"stage":"author","snapshot":{"pr":{"native_id":"13"}},"version":{}}`,
		`{"stage":"author","review_request_id":"original-review","commit":"actual-commit"}`,
		`{"stage":"merge_result","merge_request_id":"original-merge","commit":"actual-result"}`,
		`{"stage":"author","snapshot":{},"version":{}}`,
		`{"stage":"merge_result","merge_request_id":"original-merge","snapshot":{},"version":{}}`,
		`null`,
	} {
		var first, second collaborationExecutionRequest
		if err := json.Unmarshal([]byte(`{"acceptance":{"subject":`+subject+`,"checks":[]}}`), &first); err != nil {
			t.Fatal(subject, err)
		}
		body, err := json.Marshal(first)
		if err != nil || json.Unmarshal(body, &second) != nil || !reflect.DeepEqual(first, second) {
			t.Fatal(subject, string(body), err)
		}
	}
	for _, field := range []string{"snapshot", "version", "SnApShOt", "VeRsIoN"} {
		for _, value := range []string{`null`, `{}`, `""`} {
			var q collaborationExecutionRequest
			var d *requestDiagnostic
			body := `{"acceptance":{"subject":{"stage":"author","review_request_id":"review","commit":"actual","` + field + `":` + value + `}}}`
			if err := json.Unmarshal([]byte(body), &q); !errors.As(err, &d) || d.Reason != "mixed_acceptance_input" || d.Outcome != "not_applied" {
				t.Fatal(body, err)
			}
		}
	}
	for _, subject := range []string{
		`{"stage":"author","pr_request_id":"pr","review_request_id":"review","commit":"actual"}`,
		`{"review_request_id":"review","commit":"actual"}`,
		`{"stage":"other","review_request_id":"review","commit":"actual"}`,
		`{"stage":"author","review_request_id":"review","merge_request_id":null,"commit":"actual"}`,
		`{"stage":"author","review_request_id":"review","commit":"HEAD"}`,
		`{"stage":"merge_result","review_request_id":"review","commit":"actual"}`,
		`{"stage":"merge_result","merge_request_id":null,"commit":"actual"}`,
	} {
		var q collaborationExecutionRequest
		if err := json.Unmarshal([]byte(`{"acceptance":{"subject":`+subject+`}}`), &q); err == nil {
			t.Fatal("invalid subject accepted", subject)
		}
	}
	var q collaborationExecutionRequest
	var d *requestDiagnostic
	err := json.Unmarshal([]byte(`{"acceptance":{"subject":{"stage":"author","review_request_id":"review","commit":"actual"},"checks":[{"target_input":true}]}}`), &q)
	if !errors.As(err, &d) || d.Reason != "acceptance_target_input_requires_subject" || d.Field != "acceptance.checks.target_input" {
		t.Fatal(err)
	}
}

func collaborationAcceptanceInputFixture(t *testing.T, unverified ...string) (*roomManager, *service, collaborationExecutionRequest, *codeInputBackend) {
	t.Helper()
	m, svc, req, backend := collaborationCodeInputFixture(t)
	runner := svc.collaborationExecution(req.AssignmentID)
	req.OperationID, req.ExpectedRevision, req.PublishCommit = "acceptance-publication", runner.Snapshot().Revision, &backend.commit
	collaborationExecutionOperation(t, m, "publish", req)
	req.PublishCommit = nil
	req.OperationID, req.ExpectedRevision, req.Review = "acceptance-review", runner.Snapshot().Revision, &collaboration.ReviewInput{PublicationID: "acceptance-publication", Title: "Controlled code", Body: "Controlled author evidence"}
	collaborationExecutionOperation(t, m, "review", req)
	req.Review = nil
	req.OperationID, req.DeliveryReferences = "acceptance-delivery", &collaboration.DeliveryReferences{PublicationID: "acceptance-publication", ReviewRequestID: "acceptance-review", Commit: backend.commit, Unverified: unverified, Changes: []string{"controlled artifact"}, VerificationRefs: []string{"fixture author report only"}}
	collaborationExecutionOperation(t, m, "delivery", req)
	req.DeliveryReferences = nil
	req.Caller = agentCallerIdentity(runner.Lead())
	return m, svc, req, backend
}

func TestCollaborationAcceptanceInputsAuthenticatedCLI(t *testing.T) {
	m, svc, req, backend := collaborationAcceptanceInputFixture(t)
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	e := svc.collaborationExecution(req.AssignmentID).Snapshot()
	body := []byte(strings.NewReplacer("EXACT_DELIVERY_ID", e.DeliveryID, "CHECKED_DIGEST", e.View().DeliveryDigest,
		"SAVED_PR_OPERATION_ID", "acceptance-review", "ACTUAL_FULL_CHECKED_COMMIT", backend.commit).Replace(acceptanceHelpExample(t)))
	args := []string{"acceptance", "--assignment", req.AssignmentID, "--id", "compact-acceptance", "--revision", strconv.FormatUint(e.Revision, 10), "--input", "-"}
	var out bytes.Buffer
	// Round 13: all four rejected variants must leave the original revision reusable.
	for want, invalid := range map[string]string{
		"acceptance_stale":             strings.Replace(string(body), `"subject":{"stage":"author","pr_request_id":"acceptance-review","commit":"`+backend.commit+`"},`, "", 1),
		"unknown field":                strings.Replace(string(body), `"stage"`, `"kind"`, 1),
		"invalid_acceptance_reference": strings.Replace(string(body), `"stage":"author",`, "", 1),
		"acceptance_checks_incomplete": strings.Replace(string(body), `"required":true`, `"required":true,"executor":"other"`, 1),
	} {
		if err := runCollaborationCLI(t.Context(), args, strings.NewReader(invalid), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want %s, got %v", want, err)
		}
	}
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, func(k string) string { return env[k] }); err != nil {
		t.Fatal(err, out.String())
	}
	saved := svc.collaborationExecution(req.AssignmentID).Snapshot()
	if len(saved.Acceptances) != 1 || saved.Acceptances[0].Subject == nil || saved.Acceptances[0].Subject.Version.ID != backend.commit || saved.Acceptances[0].Checks[0].Executor != "agent:"+req.Caller.ID+"/"+req.Caller.MembershipID {
		t.Fatal(saved.View())
	}
	// Full historic calls and compact retry return the same original conclusion.
	req.Acceptance, req.OperationID, req.ExpectedRevision = &saved.Acceptances[0].AcceptanceInput, "compact-acceptance", e.Revision
	if w := managerHTTP(m, "/v1/collaboration/acceptance", req); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	if len(svc.collaborationExecution(req.AssignmentID).Snapshot().Acceptances) != 1 {
		t.Fatal("retry saved another conclusion")
	}
	// Membership authentication still blocks the author from self-verification,
	// including when the original acceptance ID is already saved.
	worker := req
	worker.Caller = agentCallerIdentity(saved.Assignment.Worker)
	if w := managerHTTP(m, "/v1/collaboration/acceptance", worker); w.Code != http.StatusForbidden {
		t.Fatal("author self-verification admitted", w.Code, w.Body.String())
	}
	// Mixed HTTP input keeps a local, field-specific not_applied diagnostic.
	encoded, _ := json.Marshal(req)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(encoded, &fields)
	fields["acceptance"] = json.RawMessage(`{"subject":{"stage":"author","review_request_id":"acceptance-review","commit":"actual","snapshot":null}}`)
	w := managerHTTP(m, "/v1/collaboration/acceptance", fields)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"reason":"mixed_acceptance_input"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	// Parameter details are available directly from the routed offline help,
	// including for old/custom roles, without expanding the resident role.
	help, ok := collaborationHelpText("acceptance")
	if !ok || !strings.Contains(collaborationLeadInstructions, "acceptance --help") || !strings.Contains(help, "pr_request_id") || !strings.Contains(help, "merge_request_id") || !strings.Contains(help, "target_input=true") {
		t.Fatal("routed guidance missing bounded contract", help)
	}
}

func acceptanceHelpExample(t *testing.T) string {
	t.Helper()
	help, _ := collaborationHelpText("acceptance")
	_, rest, found := strings.Cut(help[:min(len(help), 5000)], "--input - <<'JSON'\n")
	body, _, closed := strings.Cut(rest, "\nJSON\n")
	if !found || !closed || !json.Valid([]byte(body)) {
		t.Fatal("acceptance example must provide a complete JSON body directly after the command")
	}
	return body
}

func TestCollaborationAcceptanceHelpCompleteInput(t *testing.T) {
	acceptanceHelpExample(t)
	help, _ := collaborationHelpText("acceptance")
	if len(help) > 8525 {
		t.Errorf("acceptance help exceeds round 13 budget: %d bytes", len(help))
	}
	help = help[:min(len(help), 5000)]
	for _, hint := range []string{"subject.stage", "merge_result", "target_input=true", "Omit executor", "Keep stderr separate", "exit status before parsing stdout", "status --assignment ID --detail"} {
		if !strings.Contains(help, hint) {
			t.Errorf("missing acceptance guidance %q", hint)
		}
	}
}

func TestCollaborationAcceptanceInputsNonCodeIsolation(t *testing.T) {
	m, req, _, svc := collaborationDiagnosticFixture(t)
	e := svc.collaborationExecution(req.AssignmentID).Snapshot()
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	body := `{"acceptance":{"subject":{"stage":"author","review_request_id":"foreign-review","commit":"actual"},"delivery_id":"` + e.DeliveryID + `","delivery_digest":"` + e.View().DeliveryDigest + `","decision":"needs_verification","summary":"Actual report"}}`
	err := runCollaborationCLI(t.Context(), []string{"acceptance", "--assignment", req.AssignmentID, "--id", "noncode-reject", "--revision", strconv.FormatUint(e.Revision, 10), "--input", "-"}, strings.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] })
	if err == nil || !strings.Contains(err.Error(), "code_capability_unsupported") {
		t.Fatal("compact code input entered non-code acceptance", err)
	}
	if len(svc.collaborationExecution(req.AssignmentID).Snapshot().Acceptances) != 0 {
		t.Fatal("rejected compact input persisted")
	}
}
