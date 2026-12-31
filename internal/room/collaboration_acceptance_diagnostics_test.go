package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Start the authenticated Room with a real Runner but no Worker session.
func taskRunnerFixture(t *testing.T) (*roomManager, *service, *collaboration.Runner) {
	t.Helper()
	m, c, a, f := prepareAssignmentRoomFixture(t)
	d := c.Collaboration.Definition
	e := collaboration.Execution{Version: d.InitialExecutionVersion(), Assignment: a, StartID: "diagnostic-start", Phase: "reserved", Baseline: collaborationTestDelivery().Base}
	runner, err := collaboration.NewRunner(d, e, f, f, f, assignmentFixtureHost(m, c.RoomIdentity))
	if err != nil {
		t.Fatal(err)
	}
	svc := startRunnerRoomFixture(t, m, c, runner)
	runner.TurnFinished(1, "diagnostic-turn", false)
	return m, svc, runner
}

// Let the Runner produce the saved delivery and receipts used by the API.
func collaborationDiagnosticFixture(t *testing.T, unverified ...string) (*roomManager, collaborationExecutionRequest, *service) {
	t.Helper()
	m, svc, runner := taskRunnerFixture(t)
	delivery := collaborationTestDelivery()
	delivery.Unverified = unverified
	if err := runner.Deliver(t.Context(), "diagnostic-delivery", delivery); err != nil {
		t.Fatal(err)
	}
	e := runner.Snapshot()
	req := collaborationExecutionRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(svc.collaborationRun.Lead()), AssignmentID: e.Assignment.ID, OperationID: "diagnostic-finish", Action: taskapi.CloseCompleted, DeliveryID: e.DeliveryID}
	return m, req, svc
}

func nativeDiagnosticFixture(t *testing.T) (*roomManager, collaborationExecutionRequest, string, *service) {
	t.Helper()
	m, _, req, dir := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		return collaborationConsumeInput(ctx, s, id)
	}, nil)
	req, svc := workerDiagnosticDelivery(t, m, req)
	return m, req, dir, svc
}

func workerDiagnosticDelivery(t *testing.T, m *roomManager, req collaborationExecutionRequest) (collaborationExecutionRequest, *service) {
	t.Helper()
	collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	d := collaborationTestDelivery()
	delivery := req
	delivery.OperationID, delivery.Delivery = "diagnostic-delivery", &d
	v := collaborationExecutionOperation(t, m, "delivery", delivery)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	req.ServiceInfo, req.Caller = svc.info, agentCallerIdentity(svc.collaborationRun.Lead())
	req.OperationID, req.Action, req.DeliveryID = "diagnostic-finish", taskapi.CloseCompleted, v.DeliveryID
	return req, svc
}

func TestCollaborationMissingIndicesHTTPAndProductionCLI(t *testing.T) {
	parallelFixtureTest(t)
	m, req, svc := collaborationDiagnosticFixture(t, "first check", "second check", "third check")
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	binary := productionFixtureCLI(t)
	before := svc.collaborationExecution(req.AssignmentID).Snapshot()
	req.OperationID, req.ExpectedRevision = "correctable-acceptance", before.Revision
	req.Acceptance = &collaboration.AcceptanceInput{DeliveryID: before.DeliveryID, DeliveryDigest: collaboration.DeliveryDigest(before.Assignment.Task, before.Delivery), Decision: "accepted", Summary: "Actual fixture conclusion",
		Checks:      []collaboration.AcceptanceCheck{{Commit: before.Delivery.Commit, Description: "Actual fixture check", Executor: "operator", Source: "manual", Result: "passed", Required: true, Evidence: []string{"fixture://check"}}},
		Resolutions: []collaboration.AcceptanceResolution{{Index: 1, Original: before.Delivery.Unverified[1], Outcome: "verified", Reason: "Actual fixture check", Evidence: []string{"fixture://check-1"}}}}
	w := managerHTTP(m, "/v1/collaboration/acceptance", req)
	var failure apiError
	if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || w.Code != 409 || failure.Field != "acceptance.resolutions" || failure.Reason != collaboration.ReasonAcceptanceChecks || failure.Outcome != "not_applied" || failure.OperationID != req.OperationID || !reflect.DeepEqual(failure.MissingIndices, []int{0, 2}) {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	run := func() ([]byte, []byte, error) {
		t.Helper()
		command := exec.CommandContext(t.Context(), binary, "collaboration", "acceptance", "--assignment", req.AssignmentID, "--id", req.OperationID, "--revision", fmt.Sprint(req.ExpectedRevision), "--input", "-")
		command.Env = os.Environ()
		for k, v := range env {
			command.Env = append(command.Env, k+"="+v)
		}
		body, err := json.Marshal(map[string]any{"acceptance": req.Acceptance})
		if err != nil {
			t.Fatal(err)
		}
		command.Stdin = bytes.NewReader(body)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		stdout, err := command.Output()
		return stdout, stderr.Bytes(), err
	}
	stdout, stderr, err := run()
	if err == nil || len(stdout) != 0 {
		t.Fatal("rejection must keep nonzero exit and empty stdout", string(stdout), string(stderr), err)
	}
	for _, want := range []string{"acceptance.resolutions", collaboration.ReasonAcceptanceChecks, "missing_indices=[0,2]", "outcome=not_applied", "original_operation_id=" + req.OperationID, failure.Hint} {
		if !strings.Contains(string(stderr), want) {
			t.Fatal("CLI lost diagnostic", want, string(stderr))
		}
	}
	after := svc.collaborationExecution(req.AssignmentID).Snapshot()
	if len(after.Acceptances) != 0 || after.Revision != before.Revision || after.FinishID != "" {
		t.Fatal("rejected request saved acceptance/finish", after)
	}
	// An author may not learn missing requirements through the Lead-only endpoint.
	unauthorized := req
	unauthorized.Caller = agentCallerIdentity(before.Assignment.Worker)
	w = managerHTTP(m, "/v1/collaboration/acceptance", unauthorized)
	if w.Code != 403 || strings.Contains(w.Body.String(), "missing_indices") {
		t.Fatal("permission must precede diagnostic disclosure", w.Code, w.Body.String())
	}
	for _, index := range failure.MissingIndices {
		req.Acceptance.Resolutions = append(req.Acceptance.Resolutions, collaboration.AcceptanceResolution{Index: index, Original: before.Delivery.Unverified[index], Outcome: "verified", Reason: "Actual supplemental fixture check", Evidence: []string{"fixture://supplemental"}})
	}
	stdout, stderr, err = run()
	var saved struct {
		collaboration.ExecutionView
		Receipt *collaborationWriteReceipt `json:"receipt"`
	}
	if err != nil || len(stderr) != 0 || json.Unmarshal(stdout, &saved) != nil || saved.CurrentAcceptanceID != req.OperationID || len(svc.collaborationExecution(req.AssignmentID).Snapshot().Acceptances) != 1 {
		t.Fatal("corrected request must retain successful JSON stdout", string(stdout), string(stderr), err)
	}
	if saved.Receipt == nil || saved.Receipt.Action != "acceptance" || saved.Receipt.ID != req.OperationID || saved.Receipt.State != "saved" || saved.Receipt.Decision != "accepted" || saved.Receipt.DeliveryID != before.DeliveryID || saved.Revision <= before.Revision || saved.Guidance == nil || saved.Guidance.AcceptanceID != req.OperationID {
		t.Fatal("write response must identify the saved conclusion and current next step", string(stdout))
	}
}

func TestCollaborationRecoveryOutcomeSurvivesHTTPAndCLI(t *testing.T) {
	for _, tc := range []struct{ reason, outcome, hint string }{
		{collaboration.ReasonNativeUnknown, "unknown", "Only the operator may reconcile the original intent read-only; never replay or replace its ID."},
		{collaboration.ReasonSettlementPending, "attempt_saved", "Wait for original physical settlement; keep the original ID/body/revision."},
		{"code_execution_requires_reconciliation", "applied", "The original result is saved; repair the original responsibility and do not repeat the write."},
		{collaboration.ReasonRevisionConflict, "not_applied", "Read current facts and reassess evidence; do not automatically replace the version."},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			app := &collaboration.Diagnostic{Cause: taskapi.ErrConflict, Reason: tc.reason, Outcome: tc.outcome, OperationID: "original-owner-operation", Field: "operation_id", Hint: tc.hint}
			w := httptest.NewRecorder()
			writeAPIError(w, collaborationDiagnostic(app))
			var failure apiError
			if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != 409 || failure.Outcome != app.Outcome || failure.OperationID != app.OperationID || failure.Hint != app.Hint {
				t.Fatal(w.Code, w.Body.String())
			}
			cli := failure.cliError().Error()
			if !strings.Contains(cli, "outcome="+app.Outcome) || !strings.Contains(cli, "original_operation_id="+app.OperationID) || !strings.Contains(cli, app.Hint) || strings.Contains(cli, "missing_indices") {
				t.Fatal("transport reinterpreted original outcome", cli)
			}
		})
	}
}

// Real bound execution credential and production CLI over the original manager.
// It exposes no test endpoint capable of writing an acceptance for the model.
func collaborationDiagnosticEndpoint(t *testing.T, m *roomManager, svc *service, caller Caller, wrap func(http.Handler) http.Handler) (*httptest.Server, map[string]string) {
	t.Helper()
	token, revoke, err := m.config.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(revoke)
	handler := m.config.access.wrap(m)
	if wrap != nil {
		handler = wrap(handler)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "127.0.0.1:8088"; handler.ServeHTTP(w, r) }))
	t.Cleanup(server.Close)
	return server, map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": caller.ID, "TEAMX_MEMBERSHIP_ID": caller.MembershipID, "TEAMX_EXECUTION_TOKEN": token}
}

func TestCollaborationAcceptanceDiagnosticHTTPAndProductionCLI(t *testing.T) {
	parallelFixtureTest(t)
	m, req, dir, svc := nativeDiagnosticFixture(t)
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	binary := productionFixtureCLI(t)
	before := svc.collaborationExecution(req.AssignmentID).Snapshot()
	for _, tc := range []struct{ id, reason string }{{"", collaboration.ReasonAcceptanceMissing}, {"invented-review", collaboration.ReasonAcceptanceNotFound}} {
		req.AcceptanceID = tc.id
		w := managerHTTP(m, "/v1/collaboration/finish", req)
		var failure apiError
		if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != 409 || failure.Code != "conflict" || failure.Reason != tc.reason || failure.Outcome != "not_applied" || failure.OperationID != req.OperationID || failure.Field != "acceptance_id" {
			t.Fatal(w.Code, w.Body.String())
		}
		command := exec.CommandContext(t.Context(), binary, "collaboration", "finish", "--assignment", req.AssignmentID, "--id", req.OperationID, "--input", "-")
		command.Env = os.Environ()
		for k, v := range env {
			command.Env = append(command.Env, k+"="+v)
		}
		body, _ := json.Marshal(map[string]any{"action": req.Action, "delivery_id": req.DeliveryID, "acceptance_id": tc.id})
		command.Stdin = bytes.NewReader(body)
		out, err := command.CombinedOutput()
		if err == nil || !strings.Contains(string(out), tc.reason) || !strings.Contains(string(out), "outcome=not_applied") || !strings.Contains(string(out), "original_operation_id="+req.OperationID) || !strings.Contains(string(out), "Lead/operator") || strings.Contains(string(out), "reconcile uncertain writes before any resend") {
			t.Fatal(string(out), err)
		}
	}
	after := svc.collaborationExecution(req.AssignmentID).Snapshot()
	if after.FinishID != before.FinishID || len(after.FinishReceipts) != len(before.FinishReceipts) || len(after.Acceptances) != len(before.Acceptances) || after.AcceptanceEpoch != before.AcceptanceEpoch || after.DeliveryID != before.DeliveryID {
		t.Fatal("rejected finish saved a business attempt")
	}
	if _, err := os.Stat(filepath.Join(dir, "closed-remotely")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected finish closed native task", err)
	}
	// Permission precedes any disclosure about acceptance or saved versions.
	req.Caller = agentCallerIdentity(svc.collaborationExecution(req.AssignmentID).Snapshot().Assignment.Worker)
	w := managerHTTP(m, "/v1/collaboration/finish", req)
	var failure apiError
	_ = json.Unmarshal(w.Body.Bytes(), &failure)
	if w.Code != 403 || failure.Reason != "" || failure.ActualVersion != nil || failure.Outcome != "" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestCollaborationAcceptanceDiagnosticNativeUnknownSurvivesHTTP(t *testing.T) {
	parallelFixtureTest(t)
	m, req, _, _ := nativeDiagnosticFixture(t)
	operator := req
	operator.Caller = humanCaller
	operator.ServiceEpoch = m.epoch
	operator = collaborationTestAccept(t, m, operator)
	original := m.platformHTTP
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		response, err := original.RoundTrip(r)
		if r.Method == http.MethodPatch && err == nil {
			_ = response.Body.Close()
			return nil, taskapi.ErrOutcomeUnknown
		}
		return response, err
	})
	w := managerHTTP(m, "/v1/collaboration/finish", operator)
	var failure apiError
	_ = json.Unmarshal(w.Body.Bytes(), &failure)
	if w.Code != 409 || failure.Reason != collaboration.ReasonNativeUnknown || failure.Outcome != "unknown" || failure.OperationID != operator.OperationID {
		t.Fatal(w.Code, w.Body.String())
	}
	// A new ID and fake acceptance cannot hide the existing native operation.
	req.OperationID, req.AcceptanceID = "do-not-probe", "invented"
	w = managerHTTP(m, "/v1/collaboration/finish", req)
	_ = json.Unmarshal(w.Body.Bytes(), &failure)
	if failure.Reason != collaboration.ReasonNativeUnknown || failure.OperationID != operator.OperationID || failure.Outcome != "unknown" {
		t.Fatal(w.Body.String())
	}
	_, err := m.collaborationExecutionOperation(t.Context(), req, "finish")
	if !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("new intent must preserve the conflict sentinel while reporting unknown native outcome", err)
	}
	m.platformHTTP = original
	cleanup := operator
	cleanup.OperationID = "test-operator-reconcile"
	cleanup.ExpectedRevision = svcControlRevision(t, m, cleanup)
	collaborationExecutionOperation(t, m, "reconcile", cleanup)
}

func svcControlRevision(t *testing.T, m *roomManager, req collaborationExecutionRequest) uint64 {
	t.Helper()
	return collaborationExecutionOperation(t, m, "status", req).ControlRevision
}

func TestCollaborationAcceptanceDiagnosticTransportPreservesSentinels(t *testing.T) {
	for _, reason := range []string{collaboration.ReasonAcceptanceMissing, collaboration.ReasonAcceptanceNotFound, collaboration.ReasonAcceptanceStale, collaboration.ReasonAcceptanceDecision, collaboration.ReasonDeliveryMismatch, collaboration.ReasonRevisionConflict, collaboration.ReasonAcceptanceChecks, collaboration.ReasonExecutionPaused, collaboration.ReasonControlPending, collaboration.ReasonNativeUnknown} {
		for _, base := range []error{taskapi.ErrConflict, taskapi.ErrInvalid, taskapi.ErrOutcomeUnknown} {
			t.Run(reason+"/"+base.Error(), func(t *testing.T) {
				expected, actual := uint64(7), uint64(8)
				cause := fmt.Errorf("%w: private-native-path-and-credential", base)
				app := &collaboration.Diagnostic{Cause: cause, Reason: reason, Field: "acceptance_id", OperationID: "original", Outcome: "not_applied", Hint: "Specific next step; do not replace with generic reconcile.", ExpectedVersion: &expected, ActualVersion: &actual}
				err := collaborationDiagnostic(app)
				if !errors.Is(err, base) {
					t.Fatal("sentinel lost", err)
				}
				w := httptest.NewRecorder()
				writeAPIError(w, err)
				var failure apiError
				_ = json.Unmarshal(w.Body.Bytes(), &failure)
				want := 409
				if base == taskapi.ErrInvalid {
					want = 400
				}
				if w.Code != want || failure.Reason != reason || failure.Outcome != "not_applied" || failure.OperationID != "original" || failure.ExpectedVersion == nil || *failure.ExpectedVersion != expected || failure.ActualVersion == nil || *failure.ActualVersion != actual || failure.Hint != app.Hint {
					t.Fatal(w.Code, w.Body.String())
				}
				if strings.Contains(w.Body.String(), "private-native-path-and-credential") || strings.Contains(failure.cliError().Error(), "private-native-path-and-credential") {
					t.Fatal("native detail leaked")
				}
				text := failure.cliError().Error()
				if !strings.Contains(text, reason) || !strings.Contains(text, "outcome=not_applied") || !strings.Contains(text, app.Hint) {
					t.Fatal(text)
				}
			})
		}
	}
}

func TestCollaborationAcceptanceDiagnosticRevokedWorkerNamesExactTarget(t *testing.T) {
	parallelFixtureTest(t)
	m, _, start := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		return collaborationConsumeInput(ctx, s, id)
	})
	req, svc := workerDiagnosticDelivery(t, m, start)
	operator := req
	operator.Caller = humanCaller
	operator.ServiceEpoch = m.epoch
	operator = collaborationTestAccept(t, m, operator)
	worker := svc.collaborationExecution(req.AssignmentID).Snapshot().Assignment.Worker
	m.mu.Lock()
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	var binding tool.Binding
	for _, b := range f.Bindings {
		if b.AgentID == worker.AgentID && b.MembershipID == worker.MembershipID {
			binding = b
			break
		}
	}
	revision := f.TargetRevisions[toolBindingKey(binding)]
	binding.PlatformGeneration = "" // Server-owned generation is never submitted as a human change.
	if err == nil {
		_, _, err = m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: req.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: &revision, Binding: binding, Enabled: false})
	}
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(m.toolBindingsPath(req.RoomIdentity))
	q := req
	q.OperationID = "request-after-revocation"
	q.ExpectedRevision = svc.collaborationExecution(req.AssignmentID).Snapshot().Revision
	q.Technical = &collaboration.TechnicalInput{DeliveryID: req.DeliveryID, AcceptanceID: operator.AcceptanceID, Kind: "verification", Summary: "Supplement actual evidence"}
	w := managerHTTP(m, "/v1/collaboration/request_changes", q)
	var failure apiError
	_ = json.Unmarshal(w.Body.Bytes(), &failure)
	if w.Code != 409 || failure.Reason != "worker_tool_disabled" || failure.Field != "membership_id" || !strings.Contains(failure.Hint, worker.MembershipID) || strings.Contains(failure.Hint, "repair this lead") {
		t.Fatal(w.Code, w.Body.String())
	}
	after, _ := os.ReadFile(m.toolBindingsPath(req.RoomIdentity))
	if !bytes.Equal(before, after) || len(svc.collaborationExecution(req.AssignmentID).Snapshot().TechnicalRequests) != 0 {
		t.Fatal("revocation was bypassed or request was admitted")
	}
}
