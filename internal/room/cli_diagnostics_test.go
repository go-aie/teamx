package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAgentCommandHelpIsScopedAndOffline(t *testing.T) {
	for key := range referenceCommandHelps {
		parts := strings.Split(key, "/")
		for _, flag := range []string{"--help", "-h"} {
			t.Run(key+flag, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				err := runCLI(context.Background(), append(parts, flag), &stdout, &stderr, func(string) string { return "" })
				// Help must not require a binding or connect to a service.
				if err != nil {
					t.Fatal(err)
				}
				for _, section := range []string{"Usage: teamx " + strings.Join(parts, " "), "Parameters:", "Returns:", "Example:", "Constraints:"} {
					if !strings.Contains(stdout.String(), section) {
						t.Fatal("missing", section, stdout.String())
					}
				}
				if stderr.Len() != 0 || strings.Contains(stdout.String(), "schema 2, JSON output") {
					t.Fatal(stdout.String(), stderr.String())
				}
				if key != "actions/execute" && strings.Contains(stdout.String(), "Ordinary comments allow at most two") {
					t.Fatal("unrelated action help", stdout.String())
				}
			})
		}
	}
	for _, args := range [][]string{{"--help"}, {"matters", "--help"}, {"policy", "--help"}, {"actions", "--help"}, {"inbox", "--help"}, {"send", "--help"}, {"skill", "--help"}, {"skill", "usage", "--help"}} {
		var stdout bytes.Buffer
		err := runCLI(context.Background(), args, &stdout, io.Discard, func(string) string { return "" })
		// send retains their pre-existing flag.ErrHelp exit contract.
		wantHelpError := args[0] == "send"
		if (err != nil && !(wantHelpError && errors.Is(err, flag.ErrHelp))) || !strings.Contains(stdout.String(), "Usage:") {
			t.Fatal(args, err, stdout.String())
		}
	}
	for key, snippets := range map[string][]string{
		"matters/read":    {"reply_to", "revision", "unit_version", "registered_actions", "new-ID"},
		"actions/execute": {"target_ref", "context", "human_reply {type,room_seq,reason", "policy_token", "unknown may already be sent", "ORIGINAL_ID", "input_schema"},
		"inbox/read":      {"Full page output", "Confirmation failure", "business completion", "context_only=true", "origin.kind=agent", "evidence_source=notification", "not_read"},
		"policy/update":   {"suggest saves suggested only", "One-off consent", "source_text", "body {text,expires_at?}", "not blanket permission", "not natural-language applicability"},
	} {
		parts := strings.Split(key, "/")
		help := referenceHelpText(parts[0], parts[1])
		for _, snippet := range snippets {
			if !strings.Contains(help, snippet) {
				t.Fatal(key, "lost constraint", snippet)
			}
		}
	}
}

// Published examples must remain accepted by the same strict CLI contract.
func TestAgentPolicyHelpExamplesMatchContract(t *testing.T) {
	count := 0
	for _, line := range strings.Split(referenceCommandHelps["policy/update"].example, "\n") {
		const prefix = "teamx policy update --change '"
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		payload := strings.TrimSuffix(strings.TrimPrefix(line, prefix), "'")
		var q agentPolicyChange
		if err := json.Unmarshal([]byte(payload), &q); err != nil {
			t.Fatal(line, err)
		}
		if err := q.validate(); err != nil {
			t.Fatal(line, err)
		}
		count++
	}
	if count != 4 {
		t.Fatalf("expected save/style, save/convention, confirm and revoke examples; got %d", count)
	}
	for _, old := range []string{"Rules require", "Preferences confer", "kind:rule/preference", "body.scope", "scope_from?"} {
		if strings.Contains(referenceHelpText("policy", "update"), old) {
			t.Fatal("obsolete policy guidance", old)
		}
	}
}

func TestAgentJSONDiagnosticsDoNotSendMalformedRequests(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) }))
	defer server.Close()
	for _, tc := range []struct{ command, op, flag, payload, field, message string }{
		{"actions", "execute", "--request", `{"input":{"body":42}}`, "input.body", "expected string"},
		{"actions", "execute", "--request", `{"authority":{"typo":"private-test-secret"}}`, "authority.typo", "unknown JSON field"},
		{"policy", "update", "--change", `{"type":"save","body":{"scope":{"account_id":{"typo":"private-test-secret"}}}}`, "body.scope", "unknown JSON field"},
		{"matters", "update", "--change", `{"unit_version":"private-test-secret"}`, "unit_version", "expected uint64"},
		{"matters", "notify", "--change", `{"proposed":{"body":42}}`, "proposed.body", "expected string"},
		{"matters", "instruct", "--change", `{"intent":{"typo":true}}`, "intent.typo", "unknown JSON field"},
		{"matters", "reply", "--change", `{"source_seq":`, "", "incomplete JSON"},
		{"matters", "update", "--change", `{"status":!}`, "", "invalid character"},
		{"policy", "update", "--change", `{"type":"save","id":"style","source_seq":18,"turn_number":1,"basis":"explicit","body":{"text":"short"}} {}`, "", "exactly one JSON"},
		{"matters", "instruction-status", "--change", ``, "", "missing JSON"},
		{"matters", "instruct", "--change", `{"expires_at":"private-test-secret"}`, "expires_at", "RFC3339"},
		{"policy", "update", "--change", `{"type":"save","body":{"expires_at":"private-test-secret"}}`, "body.expires_at", "RFC3339"},
	} {
		t.Run(tc.command+"/"+tc.op+"/"+tc.message, func(t *testing.T) {
			var stdout bytes.Buffer
			err := runCLI(context.Background(), []string{tc.command, tc.op, tc.flag, tc.payload}, &stdout, io.Discard, func(k string) string {
				if k == "TEAMX_ENDPOINT" {
					return server.URL
				}
				return ""
			})
			if !errors.Is(err, ErrRequest) || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), tc.field) || strings.Contains(err.Error(), "private-test-secret") || stdout.Len() != 0 {
				t.Fatal(err, stdout.String())
			}
		})
	}
	t.Run("tasks/create preserves the original request", func(t *testing.T) {
		args := []string{"create", "--source-seq", "42", "--id", "draft", "--input", "-", "--endpoint", server.URL}
		input := strings.NewReader(`{"tasks":[{"acceptance_criteria":"private-test-secret"}]}`)
		err := taskSetCLI(t.Context(), args, input, io.Discard, io.Discard, func(string) string { return "" })
		if !errors.Is(err, ErrRequest) || strings.Contains(err.Error(), "private-test-secret") {
			t.Fatal(err)
		}
		for _, part := range []string{"tasks[0].acceptance_criteria", "No create request sent", "--source-seq 42", "--id"} {
			if !strings.Contains(err.Error(), part) {
				t.Fatalf("missing %q in %v", part, err)
			}
		}
	})
	if calls.Load() != 0 {
		t.Fatal("malformed request reached HTTP", calls.Load())
	}
}

func diagnosticHTTP(t *testing.T, svc *service, req apiRequest, path string) (int, apiError) {
	t.Helper()
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	svc.ServeHTTP(w, httptest.NewRequest("POST", path, bytes.NewReader(data)))
	var failure apiError
	if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil {
		t.Fatal(err, w.Body)
	}
	return w.Code, failure
}

func TestAgentVersionDiagnosticsRespectMemberGateAndKeepState(t *testing.T) {
	h, svc, units, _ := conversationHarness(t, 1)
	svc.requests = make(chan struct{}, 32)
	u := units[0]
	q := agentProgressChange{followupCommand: conversationCommand(u, 1), Status: "in_progress", Summary: "test"}
	q.Revision = u.Revision + 1
	req := apiRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(h.id), Progress: &q}
	status, failure := diagnosticHTTP(t, svc, req, "/v1/matters/update")
	if status != 409 || failure.Code != "conflict" || failure.Field != "unit_version" || failure.ExpectedVersion == nil || *failure.ExpectedVersion != q.Revision || failure.ActualVersion == nil || *failure.ActualVersion != u.Revision || failure.Hint == "" {
		t.Fatal(status, failure)
	}
	cli := entryCLI(t, svc)
	if err := cli(entryChange(t, "matters", "update", q), nil); err == nil || !strings.Contains(err.Error(), "unit_version") || !strings.Contains(err.Error(), "expected=") {
		t.Fatal(err)
	}
	req.ServiceInfo = svc.info
	q.Revision, q.TurnNumber = u.Revision, 2
	status, failure = diagnosticHTTP(t, svc, req, "/v1/matters/update")
	if status != 409 || failure.Field != "turn_number" || failure.ActualVersion == nil || *failure.ActualVersion != 1 {
		t.Fatal(status, failure)
	}
	for _, mutate := range []func(*apiRequest){
		func(r *apiRequest) { r.Caller.MembershipID = "other-membership" },
		func(r *apiRequest) { r.RoomID = "other-room" },
		func(r *apiRequest) { r.ServiceEpoch = "old-service" },
		func(r *apiRequest) { r.AgentID = "other-agent" },
	} {
		bad := req
		mutate(&bad)
		status, failure := diagnosticHTTP(t, svc, bad, "/v1/matters/update")
		if status != 403 || failure.Code != "identity" || failure.ExpectedVersion != nil || failure.ActualVersion != nil {
			t.Fatal("leaked member version", status, failure)
		}
	}
	got, err := h.store.readFollowup(h.id, u.ObjectRef, u.Ref)
	if err != nil || !reflect.DeepEqual(got, u) {
		t.Fatal("rejected changes mutated unit", err, got)
	}
}

func TestAgentPolicyAndActionDiagnosticRecovery(t *testing.T) {
	h, svc, _, _ := conversationHarness(t, 1)
	source := postConversationReply(t, h, "diagnostic-rule", "以后按规则办理", 0)
	q := conversationRule(source.Seq)
	if _, err := svc.referencePolicyChange(h.ctx, h.id, agentCallerIdentity(h.id), q); err != nil {
		t.Fatal(err)
	}
	// A true replay must reconcile before version checks.
	if _, err := svc.referencePolicyChange(h.ctx, h.id, agentCallerIdentity(h.id), q); err != nil {
		t.Fatal("replay rejected", err)
	}
	q.Change.Text += " new change"
	_, err := svc.referencePolicyChange(h.ctx, h.id, agentCallerIdentity(h.id), q)
	assertVersionDiagnostic(t, err, "change.version", 0, 1)

	f := referenceExecuteTest(t, "object")
	f.q.Input.Body = ""
	if _, err := f.run(); !errors.Is(err, ErrRequest) || !strings.Contains(err.Error(), "input.body") || f.calls.Load() != 0 {
		t.Fatal(err)
	}
	f.q.Input.Body = "本次按方案 A 答复"
	f.q.Revision++
	_, err = f.run()
	assertVersionDiagnostic(t, err, "unit_version", f.q.Revision, f.unit(t).Revision)
	f.q.Revision--
	f.q.Authority.RuleID, f.q.Authority.RuleVersion = "rule", 1
	if _, err := f.run(); !errors.Is(err, ErrRequest) || !strings.Contains(err.Error(), "authority") || f.calls.Load() != 0 {
		t.Fatal(err)
	}
	f.q.Authority.RuleID, f.q.Authority.RuleVersion = "", 0
	first, err := f.run()
	if err != nil || first.Status != "succeeded" {
		t.Fatal(first, err)
	}
	f.q.TurnNumber, f.q.Revision = 99, 99
	if again, err := f.run(); err != nil || !reflect.DeepEqual(again, first) || f.calls.Load() != 1 {
		t.Fatal("same ID replay changed", again, err)
	}
	f.q.Input.Body = "different body"
	if _, err := f.run(); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "different business content") || f.calls.Load() != 1 {
		t.Fatal(err)
	}
}

func assertVersionDiagnostic(t *testing.T, err error, field string, expected, actual uint64) {
	t.Helper()
	var d *requestDiagnostic
	if !errors.Is(err, ErrConflict) || !errors.As(err, &d) || d.Field != field || d.ExpectedVersion == nil || *d.ExpectedVersion != expected || d.ActualVersion == nil || *d.ActualVersion != actual {
		t.Fatalf("wrong version diagnostic: %v", err)
	}
}

func TestAPIDiagnosticsDoNotEchoPrivateErrors(t *testing.T) {
	for _, err := range []error{fmt.Errorf("remote private-test-secret"), fmt.Errorf("%w: private-test-secret", ErrIdentity), fmt.Errorf("%w: private-test-secret", ErrConflict)} {
		w := httptest.NewRecorder()
		writeAPIError(w, err)
		if strings.Contains(w.Body.String(), "private-test-secret") {
			t.Fatal(w.Body)
		}
		var failure apiError
		if json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Message == "" || failure.Error == "" || failure.Code == "" {
			t.Fatal(w.Body)
		}
	}
}

func TestAgentCLIRejectsIrrelevantFlags(t *testing.T) {
	var calls atomic.Int32
	var got apiRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/matters/list" || json.NewDecoder(r.Body).Decode(&got) != nil {
			t.Error("unexpected request", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()
	env := map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": "room", "TEAMX_ROOM_INSTANCE": "instance", "TEAMX_SERVICE_EPOCH": "epoch", "TEAMX_AGENT_ID": "agent", "TEAMX_MEMBERSHIP_ID": "membership"}
	for _, args := range [][]string{
		{"matters", "list", "--target", "ignored", "--version", "7", "--peek"},
		{"skill", "usage", "--path", "../gitlab/SKILL.md"},
		{"skill", "gitlab"},
	} {
		err := runCLI(context.Background(), args, io.Discard, io.Discard, func(k string) string { return env[k] })
		if !errors.Is(err, ErrRequest) || calls.Load() != 0 {
			t.Fatal("irrelevant input reached HTTP", args, got, err)
		}
	}
}

func TestAgentHTTPJSONDiagnosticsAndLegacyError(t *testing.T) {
	h, svc, _, _ := conversationHarness(t, 1)
	svc.requests = make(chan struct{}, 32)
	w := httptest.NewRecorder()
	svc.ServeHTTP(w, httptest.NewRequest("POST", "/v1/matters/update", strings.NewReader(`{"followup":{"unit_version":"private-test-secret"}}`)))
	var failure apiError
	if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != 400 || failure.Code != "request" || failure.Field != "followup.unit_version" || strings.Contains(w.Body.String(), "private-test-secret") {
		t.Fatal(w.Code, w.Body)
	}
	// The same bounded decoder is used by the managed action endpoint.
	w = httptest.NewRecorder()
	if decodeToolRequest(w, httptest.NewRequest("POST", "/v1/actions/execute", strings.NewReader(`{"action_request":{"input":{"body":false}}}`)), new(apiRequest)) {
		t.Fatal("bad action JSON accepted")
	}
	if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != 400 || failure.Field != "action_request.input.body" {
		t.Fatal(w.Code, w.Body)
	}
	if got := (apiError{Code: "conflict", Error: "legacy detail"}).cliError().Error(); got != "conflict: legacy detail" {
		t.Fatal(got)
	}
	// A valid bound request still produces the unprojected existing result.
	cli := entryCLI(t, svc)
	var result agentPolicyView
	if err := cli([]string{"policy", "read"}, &result); err != nil || result.MemberIdentity != h.id {
		t.Fatal(result, err)
	}
}
