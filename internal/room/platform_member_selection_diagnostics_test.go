package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestPlatformMemberCLIRejectsSelectionPatchBeforeIO(t *testing.T) {
	base := []string{"member", "notifications", "--platform-id", strings.Repeat("a", 32), "--source-seq", "1", "--selection-operation-id", strings.Repeat("b", 32), "--selection-result-version", "1"}
	complete := []string{"--platform-version", "1", "--notification-version", "0", "--operation-id", strings.Repeat("c", 32)}
	for _, extra := range [][]string{
		// The reported first-use failure, including without complete versions.
		{"--enabled", "true", "--scion-repository", "private-test-secret/repo", "--scion-object-type", "issue", "--scion-backfill-start", "2026-12-10T00:00:00+08:00"},
		{"--enabled", "false"},
		{"--add-chat-id", "oc_group"},
		{"--project-id", "1", "--project-path", "owner/repo"},
		{"--notification-channel", "messages", "--notification-config", `{}`, "--enabled", "false"},
		// An explicit zero flag must not disappear into an omitted patch.
		{"--notification-channel", "messages", "--notification-config", `{}`, "--project-id", "0"},
	} {
		for _, versions := range [][]string{nil, complete} {
			args := append(append(append([]string{}, base...), versions...), extra...)
			err := runPlatformMemberCLI(t.Context(), args, io.Discard, io.Discard, func(string) string {
				t.Fatal("invalid combination reached identity/network")
				return ""
			}, nil)
			var d *requestDiagnostic
			if !errors.Is(err, ErrRequest) || !errors.As(err, &d) || d.Reason != "invalid_combination" || d.Outcome != "not_applied" || !strings.Contains(err.Error(), "--selection-operation-id") || !strings.Contains(d.Hint, "use the confirmed repository") || !strings.Contains(d.Hint, "without selection binding flags") || strings.Contains(err.Error(), "private-test-secret") {
				t.Fatal(args, err)
			}
		}
	}
}

func TestPlatformMemberHTTPRejectsSelectionPatchBeforeIO(t *testing.T) {
	const native = `"notification":{"channel":"messages","config":{}}`
	for _, fields := range []string{
		`"enabled":true,"scion":{"repository":"private-test-secret/repo","object_types":["issue"],"backfill_start":"2026-12-10T00:00:00+08:00"}`,
		`"add_chat_ids":["oc_group"]`,
		`"project_id":1,"project_path":"owner/repo"`,
		native + `,"enabled":false`,
		native + `,"enabled":null`,
		native + `,"project_id":0`,
		native + `,"scion":null`,
		native + `,"groups":null`,
	} {
		payload := fmt.Sprintf(`{"source_seq":1,"operation_id":%q,"input":{"platform_id":%q,"platform_version":1,"notification_version":0,"selection":{"operation_id":%q,"result_version":1},%s}}`, strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 32), fields)
		r := httptest.NewRequest(http.MethodPost, "/v1/platforms/member/notifications", strings.NewReader(payload))
		w := httptest.NewRecorder()
		// No stores, accounts or native runner: rejection must precede all I/O.
		(&roomManager{}).servePlatformMember(w, r)
		var failure apiError
		if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Code != "request" || failure.Reason != "invalid_combination" || failure.Outcome != "not_applied" || !strings.HasPrefix(failure.Field, "input.") || strings.Contains(w.Body.String(), "private-test-secret") {
			t.Fatal(fields, w.Code, w.Body.String())
		}
	}
	// Internal callers must get the same diagnostic without relying on HTTP.
	_, err := (&roomManager{}).configurePlatformMember(t.Context(), "notifications", platformMemberRequest{Input: &platformMemberInput{Selection: &platforms.SelectionResultReference{}, Enabled: boolPointer(true)}})
	var d *requestDiagnostic
	if !errors.As(err, &d) || d.Reason != "invalid_combination" || d.Outcome != "not_applied" {
		t.Fatal(err)
	}
}

func TestPlatformMemberSelectionDiagnosticPreservesLegacyInputs(t *testing.T) {
	m := &roomManager{platformCatalog: defaultPlatformCatalog()}
	base := platformMemberInput{PlatformID: strings.Repeat("a", 32), PlatformVersion: 1}
	for _, patch := range []func(*platformMemberInput){
		func(in *platformMemberInput) { in.Enabled = boolPointer(true) },
		func(in *platformMemberInput) { in.Scion = &platformMemberScionPatch{Repository: new("Owner/repo")} },
		func(in *platformMemberInput) { in.AddChatIDs = []string{"oc_group"} },
		func(in *platformMemberInput) { in.ProjectID, in.ProjectPath = 1, "owner/repo" },
		func(in *platformMemberInput) {
			in.Selection = &platforms.SelectionResultReference{OperationID: strings.Repeat("b", 32), ResultVersion: 1}
			in.Notification = &memberNotificationSettings{Channel: "messages", Config: json.RawMessage(`{"enabled":false}`)}
		},
	} {
		in := base
		patch(&in)
		if err := validatePlatformMemberSelectionInput(in); err != nil || !m.validPlatformMemberInput("notifications", in) {
			t.Fatal("legal old input rejected", in, err)
		}
	}
}

func TestPlatformMemberCLIErrorPreservesOutcome(t *testing.T) {
	for _, outcome := range []string{"", "unknown", "partial"} {
		cause := &requestDiagnostic{cause: ErrRequest, Message: "authored failure", Reason: "invalid_combination", OperationID: strings.Repeat("a", 32), Outcome: outcome}
		err := configurationNotApplied(cause)
		want := outcome
		if want == "" {
			want = "not_applied"
		}
		client := &http.Client{Transport: workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			writeAPIError(w, err)
			return w.Result(), nil
		})}
		env := map[string]string{"TEAMX_ENDPOINT": "http://fixture.invalid", "TEAMX_ROOM_ID": "room", "TEAMX_ROOM_INSTANCE": "instance", "TEAMX_SERVICE_EPOCH": "epoch", "TEAMX_AGENT_ID": "agent", "TEAMX_MEMBERSHIP_ID": "member"}
		var out bytes.Buffer
		cliErr := runPlatformMemberCLI(t.Context(), []string{"member", "notifications", "--platform-id", strings.Repeat("b", 32), "--source-seq", "1", "--enabled", "true"}, &out, &out, func(k string) string { return env[k] }, client)
		if cliErr == nil || !strings.Contains(cliErr.Error(), "outcome="+want) || !strings.Contains(cliErr.Error(), "invalid_combination") || !strings.Contains(cliErr.Error(), "original_operation_id="+cause.OperationID) || cause.Outcome != outcome {
			t.Fatal(want, cliErr)
		}
	}
	uncertain := fmt.Errorf("save: %w", ErrCommitUnknown)
	if got := configurationNotApplied(uncertain); got != uncertain {
		t.Fatal("unknown commit was relabelled", got)
	}
}
