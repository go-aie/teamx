package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func collaborationSourceCLIFixture(t *testing.T) (*roomManager, collaborationCreateRequest, string, func(string) string) {
	t.Helper()
	m, in, dir := collaborationMembersFixture(t)
	access, _, _ := accessFixture(t)
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.mu.Lock()
	m.config.access = access
	source, _ := m.runtimeServiceLocked(in.Source)
	snapshot, _ := source.store.LoadRoom()
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.teams = map[string]teamDefinition{}
	m.mu.Unlock()
	caller := agentCallerIdentity(MemberIdentity{RoomIdentity: in.Source, AgentID: snapshot.Members[0].AgentID, MembershipID: snapshot.Members[0].MembershipID})
	credential, release, err := m.config.access.issueExecution(executionBinding{ServiceInfo: source.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	handler := m.config.access.wrap(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "127.0.0.1:8088"; handler.ServeHTTP(w, r) }))
	t.Cleanup(server.Close)
	values := map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": source.info.RoomID, "TEAMX_ROOM_INSTANCE": source.info.RoomInstance, "TEAMX_SERVICE_EPOCH": source.info.ServiceEpoch, "TEAMX_AGENT_ID": caller.ID, "TEAMX_MEMBERSHIP_ID": caller.MembershipID, "TEAMX_EXECUTION_TOKEN": credential}
	return m, in, dir, func(k string) string { return values[k] }
}

func TestCollaborationStdinHelpExamplesThroughAuthenticatedCLI(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	replace := strings.NewReplacer("https://scion.example", in.Root.Instance, "owner/repository", in.Root.Scope, "PLATFORM_ID", in.PlatformID,
		`"source_seq":1`, fmt.Sprintf(`"source_seq":%d`, in.SourceSeq), `"source_seq": 1`, fmt.Sprintf(`"source_seq": %d`, in.SourceSeq),
		`"platform_version":1`, fmt.Sprintf(`"platform_version":%d`, in.PlatformVersion), `"platform_version": 1`, fmt.Sprintf(`"platform_version": %d`, in.PlatformVersion),
		`"native_id":"2"`, `"native_id":"`+in.Root.NativeID+`"`, `"native_id":"3"`, `"native_id":"`+in.Integration.NativeID+`"`, `"integration_id": "3"`, `"integration_id": "`+in.Integration.NativeID+`"`, "/issues/2", "/issues/"+in.Root.NativeID)
	for _, action := range []string{"plan", "launch"} {
		t.Run(action, func(t *testing.T) {
			help, _ := collaborationHelpText(action)
			before, body, ok := strings.Cut(help, " <<'JSON'\n")
			if !ok {
				t.Fatal("missing stdin example")
			}
			body, _, ok = strings.Cut(body, "\nJSON")
			if !ok {
				t.Fatal("unterminated stdin example")
			}
			lines := strings.Split(before, "\n")
			args := strings.Fields(lines[len(lines)-1])
			var out bytes.Buffer
			if err := runCLIWithCatalog(t.Context(), args[1:], strings.NewReader(replace.Replace(body)), &out, io.Discard, env, m.platformCatalog); err != nil {
				t.Fatal(err, out.String())
			}
			if action == "launch" {
				var view collaborationLaunchView
				if err := json.Unmarshal(out.Bytes(), &view); err != nil || view.Status != "awaiting_confirmation" || view.Selection == nil || view.Room != nil || view.Effects.Room != "not_started" {
					t.Fatal("default help example skipped startup confirmation", err, out.String())
				}
			}
			var result map[string]json.RawMessage
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err, out.String())
			}
			if action == "plan" {
				var root taskapi.TaskRef
				if json.Unmarshal(result["root"], &root) != nil || root.NativeID != in.Root.NativeID {
					t.Fatal(out.String())
				}
			} else if !bytes.Contains(result["status"], []byte("awaiting_confirmation")) {
				t.Fatal(out.String())
			}
		})
	}
	// Both public entry points use the same operation text without credentials/I/O.
	for _, action := range []string{"plan", "launch", "launch-status", "overview", "status"} {
		help, _ := collaborationHelpText(action)
		for _, direct := range []bool{false, true} {
			var out bytes.Buffer
			env := func(string) string { t.Fatal("help inspected execution environment"); return "" }
			var err error
			if direct {
				err = runCollaborationCLI(t.Context(), []string{action, "--help"}, nil, &out, io.Discard, env)
			} else {
				err = runCLIWithCatalog(t.Context(), []string{"collaboration", action, "--help"}, nil, &out, io.Discard, env, m.platformCatalog)
			}
			if err != nil || out.String() != help {
				t.Fatal(action, err, out.String())
			}
		}
	}
}

func TestCollaborationSourceRoleAndInputDiagnostics(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	m.mu.Lock()
	before, _ := json.Marshal(m.index)
	m.mu.Unlock()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"overview"}, "not_collaboration_lead"},
		{[]string{"status"}, "requires --assignment"},
		{[]string{"launch", "--id", "same-launch", "--input", `{"PRIVATE_SECRET":"value"}`}, "never inline JSON"},
		{[]string{"plan", "--input", "/PRIVATE_PATH/absent.json"}, "requires FILE"},
	} {
		var out bytes.Buffer
		err := runCollaborationCLI(t.Context(), tc.args, nil, &out, io.Discard, env)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "PRIVATE") || out.Len() != 0 {
			t.Fatal(tc.args, err, out.String())
		}
	}
	q := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: env("TEAMX_SERVICE_EPOCH")}, Caller: Caller{Author: Author{Kind: "agent", ID: env("TEAMX_AGENT_ID")}, MembershipID: env("TEAMX_MEMBERSHIP_ID")}}
	data, _ := json.Marshal(q)
	w := accessRequest(m.config.access.wrap(m), http.MethodPost, "/v1/collaboration/status", env("TEAMX_EXECUTION_TOKEN"), "", string(data), nil)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "missing_assignment") {
		t.Fatal(w.Code, w.Body.String())
	}
	q.Caller = humanCaller
	q.ServiceEpoch = m.epoch
	if w = managerHTTP(m, "/v1/collaboration/status", q); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code, w.Body.String())
	}
	m.mu.Lock()
	after, _ := json.Marshal(m.index)
	m.mu.Unlock()
	if !bytes.Equal(before, after) {
		t.Fatal("diagnostics changed durable index")
	}
}

func TestCollaborationEmptyRepositoryBlocksBeforeCreation(t *testing.T) {
	m, in, dir, env := collaborationSourceCLIFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("empty"), 0600); err != nil {
		t.Fatal(err)
	}
	in.Source = RoomIdentity{}
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	body := launchImmediateSelection(t, in.collaborationSelection)
	var out bytes.Buffer
	err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "empty-launch", "--input", "-"}, bytes.NewReader(body), &out, io.Discard, env)
	if err == nil || !strings.Contains(err.Error(), "repository_empty") || !strings.Contains(err.Error(), "conflict:") || !strings.Contains(err.Error(), "outcome=not_applied") || !strings.Contains(err.Error(), `"failed_stage":"repository_preflight"`) {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, room := range m.index.Rooms {
		if room.CreateID == "empty-launch" {
			count++
		}
	}
	if count != 0 || len(m.index.WorkspaceOperations) != 0 || m.platformCalls.Len() != 0 {
		t.Fatal("creation/settlement boundary changed", count, len(m.index.WorkspaceOperations), m.platformCalls.Len())
	}
	if _, err := os.Stat(filepath.Join(dir, "clones")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("clone started", err)
	}
}
