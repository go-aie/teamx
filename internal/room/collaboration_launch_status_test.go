package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func launchStatusCLI(t *testing.T, env func(string) string, args ...string) collaborationLaunchView {
	t.Helper()
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), append([]string{"launch-status"}, args...), nil, &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	var v collaborationLaunchView
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err, out.String())
	}
	return v
}

// Include file contents, modification times and directories so an idempotent
// rewrite or runtime-created directory cannot pass as a read-only query.
func launchStatusFiles(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range roots {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			var data []byte
			if info.Mode().IsRegular() {
				data, err = os.ReadFile(path)
				if err != nil {
					return err
				}
			}
			out[path] = fmt.Sprintf("%v:%d:%s", info.Mode(), info.ModTime().UnixNano(), data)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestCollaborationLaunchStatusPendingInitializationIsReadOnlyAndRecoverable(t *testing.T) {
	parallelFixtureTest(t)
	m, in, nativeDir, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	m.mu.Lock()
	e, _ := m.workspaceRoom(room.RoomIdentity)
	c, _ := m.readWorkspaceRoomConfig(e)
	// Model a durable reservation surviving interruption before initialization.
	for i := range m.index.Rooms {
		if m.index.Rooms[i].RoomIdentity == room.RoomIdentity {
			m.index.Rooms[i].Status = "creating"
			m.index.Rooms[i].Initialization = &roomInitialization{Config: c}
		}
	}
	if err := m.saveIndex(m.index); err != nil {
		t.Fatal(err)
	}
	runtimes := len(m.runtimes)
	m.mu.Unlock()
	if err := os.RemoveAll(m.roomDir(room.RoomID)); err != nil {
		t.Fatal(err)
	}
	for _, failed := range []bool{false, true} {
		if failed {
			// A failed initializer may not even have a usable Room directory.
			if err := os.WriteFile(m.roomDir(room.RoomID), []byte("blocked"), 0600); err != nil {
				t.Fatal(err)
			}
			m.mu.Lock()
			for i := range m.index.Rooms {
				if m.index.Rooms[i].RoomIdentity == room.RoomIdentity {
					m.index.Rooms[i].Error = "PRIVATE_INITIALIZATION_ERROR"
				}
			}
			if err := m.saveIndex(m.index); err != nil {
				t.Fatal(err)
			}
			m.mu.Unlock()
		}
		roots := []string{filepath.Join(m.store.dir, "rooms.json"), m.roomDir(room.RoomID), m.roomDir(in.Source.RoomID), nativeDir}
		before := launchStatusFiles(t, roots...)
		for i := 0; i < 3; i++ {
			v := launchStatusCLI(t, env, "--id", in.CreateID)
			if v.Status != "room_created" || v.Room.RoomIdentity != room.RoomIdentity || v.Workspace != nil || v.Control != nil || v.Effects.Room != "created" {
				t.Fatalf("lost reservation: %+v", v)
			}
			if want := "#room/" + room.RoomID + "/" + room.RoomInstance; v.RoomLink != want {
				t.Fatalf("Room link = %q, want %q", v.RoomLink, want)
			}
			if failed && v.Blocker != "room_initialization_failed" {
				t.Fatal(v)
			}
			raw, _ := json.Marshal(v)
			if bytes.Contains(raw, []byte("PRIVATE")) {
				t.Fatal(string(raw))
			}
		}
		if after := launchStatusFiles(t, roots...); !reflect.DeepEqual(before, after) {
			t.Fatal("status changed files/directories")
		}
		m.mu.Lock()
		if len(m.runtimes) != runtimes || m.platformCalls.Len() != 0 || len(m.index.WorkspaceOperations) != 0 {
			t.Fatal("status started execution")
		}
		m.mu.Unlock()
	}
	if err := os.Remove(m.roomDir(room.RoomID)); err != nil {
		t.Fatal(err)
	}
	// Only the original create owner resumes, using the normalized frozen intent.
	in.collaborationSelection = c.Collaboration.Request
	again := createCollaborationRoom(t, m, in)
	if again.RoomIdentity != room.RoomIdentity || again.Status != "ready" {
		t.Fatal(again)
	}
	if got := launchStatusCLI(t, env, "--id", in.CreateID); got.Status != "workspace_not_reserved" {
		t.Fatal(got)
	}
}

func TestCollaborationLaunchPartialErrorAndOriginalRecovery(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	// Existing partial Rooms bypass the new preflight and keep the original
	// final Workspace check and recovery owner, even if the baseline is now gone.
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.CreateID = "partial-launch"
	createCollaborationRoom(t, m, in)
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("empty"), 0600); err != nil {
		t.Fatal(err)
	}
	in.Source = RoomIdentity{}
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	body, _ := json.Marshal(in.collaborationSelection)
	var out bytes.Buffer
	err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "partial-launch"}, bytes.NewReader(body), &out, io.Discard, env)
	if err == nil || !strings.Contains(err.Error(), "outcome=partial") || !strings.Contains(err.Error(), `"failed_stage":"workspace_verification"`) || !strings.Contains(err.Error(), `"room_id":`) || !strings.Contains(err.Error(), "repository_empty") {
		t.Fatal(err, out.String())
	}
	v := launchStatusCLI(t, env, "--id", "partial-launch")
	if v.Status != "workspace_not_reserved" || v.Blocker != "" || v.Workspace != nil || v.Effects.Workspace != "not_started" {
		t.Fatal(v)
	}
	// The query must not re-probe even after new remote facts become available.
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	before := launchStatusFiles(t, dir, m.roomDir(v.Room.RoomID), filepath.Join(m.store.dir, "rooms.json"))
	if got := launchStatusCLI(t, env, "--id", "partial-launch"); got.Status != "workspace_not_reserved" {
		t.Fatal(got)
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, dir, m.roomDir(v.Room.RoomID), filepath.Join(m.store.dir, "rooms.json"))) {
		t.Fatal("query performed recovery")
	}
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "partial-launch"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	got := launchStatusCLI(t, env, "--id", "partial-launch")
	if got.Status != "dispatch_enabled" || got.Room.RoomIdentity != v.Room.RoomIdentity || got.Workspace == nil || got.Control == nil || got.Control.OperationID == "" {
		t.Fatal(got)
	}
	m.mu.Lock()
	control, _ := m.loadCollaborationControl(got.Room.RoomIdentity)
	m.mu.Unlock()
	for _, action := range []taskapi.Action{"pause_dispatch", "end"} {
		control, err = m.controlCollaboration(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: got.Room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller, Action: action, ExpectedRevision: control.Revision, OperationID: "human-" + string(action)})
		if err != nil {
			t.Fatal(err)
		}
		want := "dispatch_paused"
		if action == "end" {
			want = "ended"
		}
		before := launchStatusFiles(t, m.roomDir(got.Room.RoomID), filepath.Join(m.store.dir, "rooms.json"))
		if got = launchStatusCLI(t, env, "--id", "partial-launch"); got.Status != want {
			t.Fatal(got)
		}
		if !reflect.DeepEqual(before, launchStatusFiles(t, m.roomDir(got.Room.RoomID), filepath.Join(m.store.dir, "rooms.json"))) {
			t.Fatal("status changed human control")
		}
		out.Reset()
		err = runCollaborationCLI(t.Context(), []string{"launch", "--id", "replacement-" + string(action)}, bytes.NewReader(body), &out, io.Discard, env)
		if err == nil || !strings.Contains(err.Error(), "launch_intent_already_accepted") || !strings.Contains(err.Error(), `"status":"`+want+`"`) {
			t.Fatal("duplicate launch lost saved human control", err)
		}
		if !reflect.DeepEqual(before, launchStatusFiles(t, m.roomDir(got.Room.RoomID), filepath.Join(m.store.dir, "rooms.json"))) {
			t.Fatal("duplicate launch changed human control or Workspace")
		}
		out.Reset()
		if err = runCollaborationCLI(t.Context(), []string{"launch", "--id", "partial-launch"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
			t.Fatal(err)
		}
		if got = launchStatusCLI(t, env, "--id", "partial-launch"); got.Status != want {
			t.Fatal("replay undid human control", got)
		}
	}
}

func TestCollaborationLaunchStatusSourceSearchAndAdmission(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	first := createCollaborationRoom(t, m, in)
	// Seed valid historical duplicates without going through today's admission
	// twice for the same intent: create under a new human request, then restore
	// the old record's source seq directly as pre-L2b data.
	oldSeq := in.SourceSeq
	in.SourceSeq = collaborationNewSourceMessage(t, m, in.Source, "historical-second-request")
	in.CreateID = "historical-second-launch"
	second := createCollaborationRoom(t, m, in)
	m.mu.Lock()
	e2, _ := m.workspaceRoom(second.RoomIdentity)
	c2, err := m.readWorkspaceRoomConfig(e2)
	if err == nil {
		c2.Collaboration.Request.SourceSeq = oldSeq
		c2.Collaboration.Definition.SourceSeq = oldSeq
		err = m.store.save(filepath.Join(m.roomDir(second.RoomID), "room-config.json"), c2, maxPrivateFileBytes)
	}
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	in.SourceSeq = oldSeq
	before := launchStatusFiles(t, dir, filepath.Join(m.store.dir, "rooms.json"), m.roomDir(first.RoomID), m.roomDir(second.RoomID))
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"launch-status", "--source-seq", fmt.Sprint(in.SourceSeq)}, nil, &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	var matches collaborationLaunchMatches
	if err := json.Unmarshal(out.Bytes(), &matches); err != nil || len(matches.Launches) != 2 || matches.Warning == "" || matches.Truncated {
		t.Fatal(err, out.String())
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, dir, filepath.Join(m.store.dir, "rooms.json"), m.roomDir(first.RoomID), m.roomDir(second.RoomID))) {
		t.Fatal("source lookup changed records")
	}
	blocked := in
	blocked.CreateID = "third-probe"
	w := managerHTTP(m, "/v1/collaboration/create", blocked)
	var failure apiError
	if w.Code != http.StatusConflict || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Reason != "multiple_launches_for_source" || failure.OperationID != blocked.CreateID || failure.Launch == nil || failure.Launch.Room != nil || failure.Launch.Query.SourceSeq != oldSeq || failure.Outcome != "not_applied" {
		t.Fatal(w.Code, w.Body.String())
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, dir, filepath.Join(m.store.dir, "rooms.json"), m.roomDir(first.RoomID), m.roomDir(second.RoomID))) {
		t.Fatal("duplicate admission changed historical records")
	}
	for _, args := range [][]string{{}, {"--id", in.CreateID, "--source-seq", "1"}, {"--id", in.CreateID, "--input", "-"}, {"--id", in.CreateID, "--assignment", "arbitrary"}, {"--id", in.CreateID, "--revision", "1"}, {"--source-seq", "0"}, {"--id", "absent"}, {"--source-seq", "99999"}} {
		out.Reset()
		if err := runCollaborationCLI(t.Context(), append([]string{"launch-status"}, args...), nil, &out, io.Discard, env); err == nil {
			t.Fatal("invalid query accepted", args, out.String())
		}
	}
	req := collaborationLaunchStatusRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: env("TEAMX_SERVICE_EPOCH")}, Caller: Caller{Author: Author{Kind: "agent", ID: env("TEAMX_AGENT_ID")}, MembershipID: env("TEAMX_MEMBERSHIP_ID")}, OperationID: in.CreateID}
	for _, mutate := range []func(*collaborationLaunchStatusRequest){
		func(r *collaborationLaunchStatusRequest) { r.Caller.MembershipID = "other-member" },
		func(r *collaborationLaunchStatusRequest) { r.RoomIdentity = first.RoomIdentity },
		func(r *collaborationLaunchStatusRequest) { r.ServiceEpoch = "old-epoch" },
		func(r *collaborationLaunchStatusRequest) { r.SourceSeq = in.SourceSeq },
	} {
		bad := req
		mutate(&bad)
		raw, _ := json.Marshal(bad)
		w := accessRequest(m.config.access.wrap(m), http.MethodPost, "/v1/collaboration/launch-status", env("TEAMX_EXECUTION_TOKEN"), "", string(raw), nil)
		if w.Code == 200 || strings.Contains(w.Body.String(), second.RoomID) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	// An otherwise valid caller cannot inspect a launch linked to another source.
	m.mu.Lock()
	e, c, _, err := m.readCollaborationCreate(in.CreateID)
	if err != nil {
		t.Fatal(err)
	}
	c.Collaboration.Request.Source = second.RoomIdentity
	c.Collaboration.Definition.Source = second.RoomIdentity
	if err := m.store.save(filepath.Join(m.roomDir(e.RoomID), "room-config.json"), c, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	m.mu.Unlock()
	raw, _ := json.Marshal(req)
	w = accessRequest(m.config.access.wrap(m), http.MethodPost, "/v1/collaboration/launch-status", env("TEAMX_EXECUTION_TOKEN"), "", string(raw), nil)
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), second.RoomID) {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestCollaborationLaunchErrorEnvelopeRetainsPartialForKnownCauses(t *testing.T) {
	for _, cause := range []error{ErrConflict, ErrCommitUnknown, taskapi.ErrConflict, taskapi.ErrOutcomeUnknown, taskapi.ErrPermissionDenied, context.Canceled, fmt.Errorf("PRIVATE_PATH PRIVATE_TOKEN")} {
		t.Run(cause.Error(), func(t *testing.T) {
			v := collaborationLaunchView{LaunchID: "original", Room: &roomSummary{RoomIdentity: RoomIdentity{RoomID: "created", RoomInstance: "instance"}, Status: "ready"}, Status: "workspace_not_reserved"}
			w := httptest.NewRecorder()
			writeAPIError(w, &collaborationLaunchError{cause: cause, Launch: v})
			var failure apiError
			if json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Launch == nil || failure.Outcome != "partial" || failure.Launch.Room.RoomID != "created" || strings.Contains(w.Body.String(), "PRIVATE") {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

func TestCollaborationLaunchStatusWorkspaceFailureRunningAndRestart(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	bin := filepath.Join(dir, "scn")
	script, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	script = bytes.Replace(script, []byte("assert args[0]=='clone'"), []byte("assert args[0]=='clone'\nif mode=='clone-failed':\n print('PRIVATE_CLONE_SECRET',file=sys.stderr);sys.exit(4)"), 1)
	if err = os.WriteFile(bin, script, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "mode"), []byte("clone-failed"), 0600); err != nil {
		t.Fatal(err)
	}
	in.Source = RoomIdentity{}
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	body := launchImmediateSelection(t, in.collaborationSelection)
	var out bytes.Buffer
	if err = runCollaborationCLI(t.Context(), []string{"launch", "--id", "workspace-failed-launch"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	v := launchStatusCLI(t, env, "--id", "workspace-failed-launch")
	if v.Status != "workspace_failed" || v.Workspace == nil || v.Workspace.Phase != "preparing" || v.Control == nil || v.Control.Revision != 1 || v.Control.OperationID != "" || v.Effects.Dispatch != "not_started" {
		t.Fatal(v)
	}
	m.mu.Lock()
	var failed workspaceOperation
	for _, op := range m.index.WorkspaceOperations {
		if op.OperationID == v.Workspace.OperationID {
			failed = op
		}
	}
	m.mu.Unlock()
	// A valid saved running reservation without a live owner models interrupted
	// preparation. Reading it must not launch/recover that owner.
	for _, state := range []string{"running", "failed", "commit_unknown"} {
		m.mu.Lock()
		for i, op := range m.index.WorkspaceOperations {
			if op.OperationID == failed.OperationID {
				m.index.WorkspaceOperations[i] = failed
				if state == "running" {
					m.index.WorkspaceOperations[i].Status = "running"
					m.index.WorkspaceOperations[i].ErrorCode = ""
				}
				if state == "commit_unknown" {
					m.index.WorkspaceOperations[i].ErrorCode = "commit_unknown"
				}
			}
		}
		if err = m.saveIndex(m.index); err != nil {
			t.Fatal(err)
		}
		m.mu.Unlock()
		roots := []string{dir, m.roomDir(v.Room.RoomID), filepath.Join(m.store.dir, "rooms.json")}
		before := launchStatusFiles(t, roots...)
		want := "workspace_failed"
		if state == "running" {
			want = "workspace_running"
		}
		for i := 0; i < 3; i++ {
			got := launchStatusCLI(t, env, "--id", v.LaunchID)
			if got.Status != want {
				t.Fatal(got)
			}
			if state == "commit_unknown" && (got.Workspace.ErrorCode != "commit_unknown" || got.Effects.Workspace != "unknown") {
				t.Fatal("unknown commit lost", got)
			}
		}
		if !reflect.DeepEqual(before, launchStatusFiles(t, roots...)) {
			t.Fatal("query resumed Workspace or wrote files")
		}
	}
	root := m.store.dir
	source := RoomIdentity{RoomID: env("TEAMX_ROOM_ID"), RoomInstance: env("TEAMX_ROOM_INSTANCE")}
	caller := Caller{Author: Author{Kind: "agent", ID: env("TEAMX_AGENT_ID")}, MembershipID: env("TEAMX_MEMBERSHIP_ID")}
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManager(t, root, managerTestProfiles(t))
	restored.config = serviceConfig{endpoint: "http://127.0.0.1:1", cliPath: os.Args[0]}
	restored.factory = controlledActivationFactory(nil, nil)
	// Opening the source is explicit; the target remains closed throughout.
	svc := openRoomOK(t, restored, roomSummary{RoomIdentity: source}, "source-after-restart")
	before := launchStatusFiles(t, dir, restored.roomDir(v.Room.RoomID), filepath.Join(root, "rooms.json"))
	value, err := restored.collaborationLaunchStatus(t.Context(), collaborationLaunchStatusRequest{ServiceInfo: svc.info, Caller: caller, OperationID: v.LaunchID})
	if err != nil {
		t.Fatal(err)
	}
	got := value.(collaborationLaunchView)
	if got.Status != "workspace_failed" || got.Room.RoomIdentity != v.Room.RoomIdentity || got.Workspace.OperationID != v.Workspace.OperationID {
		t.Fatal(got)
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, dir, restored.roomDir(v.Room.RoomID), filepath.Join(root, "rooms.json"))) {
		t.Fatal("restart query changed original receipt")
	}
	restored.mu.Lock()
	defer restored.mu.Unlock()
	if svc, _ := restored.runtimeServiceLocked(v.Room.RoomIdentity); svc != nil || restored.platformCalls.Len() != 0 {
		t.Fatal("query opened target runtime or native Call")
	}
}
