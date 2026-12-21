package room

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platformtools"
)

func TestCollaborationEachCommandHelpIsOfflineAndFocused(t *testing.T) {
	actions := strings.Fields("tasks link plan launch launch-status end delete prepare-lead overview message question question_read publish_question reply constraints status checkpoint publish delivery review merge acceptance request_changes start finish stop pause continue reconcile control")
	for _, action := range actions {
		t.Run(action, func(t *testing.T) {
			var out bytes.Buffer
			if err := runCollaborationCLI(t.Context(), []string{action, "--help"}, nil, &out, io.Discard, func(string) string { t.Fatal("offline help read environment"); return "" }); err != nil {
				t.Fatal(err)
			}
			help, ok := collaborationHelpText(action)
			if !ok || help != out.String() || !strings.Contains(help, "teamx collaboration "+action) || help == collaborationCLIHelp {
				t.Fatal("unfocused help", out.String())
			}
			if (action == "launch" || action == "plan") && (!strings.Contains(help, "omit subtask_merge_mode") || strings.Contains(collaborationLaunchExample, "subtask_merge_mode")) {
				t.Fatal("leave the default merge mode to the backend", action)
			}
			if (action == "question" || action == "publish_question") && (!strings.Contains(help, "written") || !strings.Contains(help, `"$TEAMX_CLI" send --reply-to SOURCE_SEQ`)) {
				t.Fatal("question help must distinguish written answers from approval reminders", help)
			}
			if action != "acceptance" && action != "finish" && strings.Contains(help, "Technical acceptance workflow") {
				t.Fatal("unrelated acceptance workflow", action)
			}
		})
	}
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), nil, nil, &out, io.Discard, func(string) string { t.Fatal("root help read environment"); return "" }); err != nil {
		t.Fatal(err)
	}
	if out.String() != collaborationCLIHelp || strings.Contains(out.String(), `"acceptance":{`) || strings.Contains(out.String(), `"target_membership_id":`) {
		t.Fatal("root is not a directory")
	}
}

func TestToolLocalDiagnosticKeepsOutcomeAndUnknownBoundary(t *testing.T) {
	private := errors.New("PRIVATE cause")
	err := toolRuntimeError(&platformtools.Diagnostic{Cause: private, Field: "args.--repo", Reason: "managed_repository_override", Outcome: "not_applied", Message: "This repository is already bound.", Hint: "Remove --repo; use tools run ENTRY review ls."})
	var d *requestDiagnostic
	if !errors.Is(err, ErrRequest) || !errors.Is(err, private) || !errors.As(err, &d) {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	writeAPIError(w, err)
	for _, want := range []string{`"code":"request"`, `"reason":"managed_repository_override"`, `"field":"args.--repo"`, `"outcome":"not_applied"`, `Remove --repo`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatal(w.Body.String())
		}
	}
	if strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), "Outcome may be uncertain") {
		t.Fatal(w.Body.String())
	}
	original := errors.New("PRIVATE native response lost")
	if toolRuntimeError(original) != original {
		t.Fatal("untyped failure converted")
	}
	w = httptest.NewRecorder()
	writeAPIError(w, toolRuntimeError(original))
	if strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), "not_applied") || !strings.Contains(w.Body.String(), "Outcome may be uncertain") {
		t.Fatal("unknown boundary changed", w.Body.String())
	}
}

func TestCollaborationCoordinationLocalDiagnostics(t *testing.T) {
	ready := make(chan error, 1)
	var manager *roomManager
	var assignment string
	m, _, start := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		request := collaborationCoordinationRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(id), AssignmentID: assignment, OperationID: "diagnostic-message", Text: "Actual handoff"}
		for _, tc := range []struct {
			action, reason, field string
			target                bool
		}{
			{"message", "missing_message_target", "target", false},
			{"message", "invalid_message_target", "target", true},
			{"question", "missing_question_turn", "turn_number", false},
		} {
			request.TargetMembershipID = ""
			if tc.target {
				request.TargetMembershipID = id.MembershipID
			}
			_, err := manager.coordinateCollaboration(ctx, request, tc.action)
			var d *requestDiagnostic
			if !errors.As(err, &d) || d.Reason != tc.reason || d.Field != tc.field || d.Outcome != "not_applied" {
				ready <- fmt.Errorf("%s: %w", tc.action, err)
				<-ctx.Done()
				return ctx.Err()
			}
		}
		ready <- nil
		<-ctx.Done()
		return ctx.Err()
	})
	manager, assignment = m, start.AssignmentID
	collaborationExecutionOperation(t, m, "start", start)
	select {
	case err := <-ready:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("diagnostic callback did not run")
	}
}
