package room

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestPlatformSelectionGuidanceCreationReplayAndRecovery(t *testing.T) {
	for _, provider := range []string{"lark", "gitlab", "scion"} {
		t.Run(provider, func(t *testing.T) {
			m, svc, req := selectionFixture(t)
			client, endpoint := toolPipeServer(t, m)
			env := cliToolEnv(endpoint, svc, MemberState{AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID})
			message := "请选择 **" + provider + " 账号**，完成后我会继续配置。\n\n请只在卡片中操作。"
			args := []string{"start", "--provider", provider, "--kind", "account", "--operation-id", req.OperationID, "--source-seq", strconv.FormatUint(req.SourceSeq, 10), "--message", message, "--notify", "inbox"}
			if provider == "gitlab" {
				args = append(args, "--origin", "https://gitlab.example.com")
			}
			run := func(args []string) platformSelectionView {
				t.Helper()
				var out bytes.Buffer
				if err := runPlatformSelectionCLI(t.Context(), args, &out, &out, env, client); err != nil {
					t.Fatal(err, out.String())
				}
				var v platformSelectionView
				if err := json.Unmarshal(out.Bytes(), &v); err != nil {
					t.Fatal(err)
				}
				return v
			}
			before, _ := svc.store.LoadRoom()
			first := run(args)
			if first.Message != message || first.Continuation.Mode != "inbox" || !strings.Contains(first.NextStep, "End this turn") {
				t.Fatal(first)
			}
			if replay := run(args); !reflect.DeepEqual(first, replay) {
				t.Fatal("retry changed the operation")
			}
			changed := platformSelectionRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.OperationID, SourceSeq: req.SourceSeq, Input: &first.Input, Message: message + "changed"}
			if w := managerHTTP(m, "/v1/platforms/selection/start", changed); w.Code != 409 {
				t.Fatal("changed guidance under original ID", w.Code, w.Body.String())
			}
			human := selectionQuery(req, true)
			for _, action := range []string{"update", "submit", "cancel", "candidates"} {
				q := human
				q.Message, q.Version = "human replacement", first.Version
				if w := managerHTTP(m, "/v1/platforms/selection-interactions/"+action, q); w.Code != 400 {
					t.Fatal("accepted guidance outside creation", action, w.Code)
				}
			}
			w := managerHTTP(m, "/v1/platforms/interactions/list", platformConnectInteractionRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller})
			var list struct {
				Selections []platformSelectionView `json:"selections"`
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Selections) != 1 || list.Selections[0].Message != message || list.Selections[0].NextStep != "" {
				t.Fatal("browser projection lost guidance", w.Code, w.Body.String())
			}
			after, _ := svc.store.LoadRoom()
			if after.LatestSeq != before.LatestSeq || len(after.Messages) != len(before.Messages) {
				t.Fatal("creating guidance also posted a Room message")
			}
			human.Version = first.Version
			done := selectionCall(t, m, "cancel", human, true)
			if done.Message != message {
				t.Fatal("terminal receipt lost guidance")
			}
			if replay := run(args); replay.Status != "cancelled" || replay.NextStep != "" {
				t.Fatal("terminal replay should not ask the Agent to wait", replay)
			}
			if err := m.close(); err != nil {
				t.Fatal(err)
			}
			reopened := testManager(t, m.store.dir, nil)
			live := eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: svc.info.RoomIdentity}})
			q := selectionQuery(req, false)
			q.ServiceInfo = live.info
			if restored := selectionCall(t, reopened, "status", q, false); restored.Message != message || restored.Status != "cancelled" {
				t.Fatal("restart lost original guidance", restored)
			}
		})
	}
}

func TestPlatformConnectUnsupportedProvider(t *testing.T) {
	catalog, err := platforms.NewCatalog(func() platforms.Definition {
		d := builtin.Definition()
		d.Connection.LoginConnect = nil
		return d
	})
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	m, svc, member, req := connectFixtureOnManager(t, m, true, "帮我接入 Scion", 1)
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, member)
	for _, provider := range []string{"scion", "unselected"} {
		args := []string{"connect", "start", "--provider", provider, "--name", "Scion", "--operation-id", req.OperationID, "--source-seq", strconv.FormatUint(req.SourceSeq, 10), "--notify", "inbox"}
		var out bytes.Buffer
		err := runPlatformConnectWithClient(t.Context(), args, &out, &out, env, client)
		if err == nil {
			t.Fatal("unexpected connection", out.String())
		}
		if provider == "scion" {
			for _, want := range []string{"unsupported_operation", "outcome=not_applied", "platforms skill --provider scion --topic configuration"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("missing %q in %v", want, err)
				}
			}
		} else if !strings.Contains(err.Error(), "unavailable in this build") || strings.Contains(err.Error(), "platforms skill --provider") {
			t.Fatal("unselected provider advertised a workflow", err)
		}
	}
	if w := managerHTTP(m, "/v1/platforms/connect/status", connectObservation(req)); w.Code != 404 {
		t.Fatal("rejected request left a connection operation", w.Code, w.Body.String())
	}
}

func TestPlatformConnectGuidanceCreationReplayAndRecovery(t *testing.T) {
	g, svc, member, req := gitlabConnectFixture(t)
	m := g.h.m
	req.Message = "请在下方卡片授权 **GitLab**，完成后我会继续配置。"
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, member)
	var out bytes.Buffer
	args := []string{"connect", "start", "--provider", "gitlab", "--name", req.Input.Name, "--origin", req.Input.Origin, "--application-id", req.Input.ApplicationID, "--account-username", req.Input.AccountUsername, "--operation-id", req.OperationID, "--source-seq", strconv.FormatUint(req.SourceSeq, 10), "--message", req.Message}
	if err := runPlatformConnectWithClient(t.Context(), args, &out, &out, env, client); err != nil {
		t.Fatal(err, out.String())
	}
	first := connectHTTP(t, m, "status", connectObservation(req))
	if first.Message != req.Message {
		t.Fatal(first)
	}
	if replay := connectHTTP(t, m, "start", req); !reflect.DeepEqual(first, replay) {
		t.Fatal("start retry changed guidance")
	}
	changed := req
	changed.Message += "changed"
	if w := managerHTTP(m, "/v1/platforms/connect/start", changed); w.Code != 409 {
		t.Fatal("changed guidance accepted", w.Code, w.Body.String())
	}
	for _, action := range []string{"status", "cancel", "notify", "acknowledge"} {
		q := connectObservation(req)
		q.Message = "replacement"
		if w := managerHTTP(m, "/v1/platforms/connect/"+action, q); w.Code != 400 {
			t.Fatal("accepted guidance outside creation", action, w.Code)
		}
	}
	w := managerHTTP(m, "/v1/platforms/interactions/list", platformConnectInteractionRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller})
	var list struct {
		Interactions []platformConnectInteractionView `json:"interactions"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Interactions) != 1 || list.Interactions[0].Message != req.Message {
		t.Fatal("browser projection lost connection guidance", w.Code, w.Body.String())
	}
	connectHTTP(t, m, "cancel", connectObservation(req))
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	reopened := testManager(t, m.store.dir, nil)
	got, err := reopened.readPlatformConnectLocked(req.OperationID)
	if err != nil || got.Message != req.Message || got.Status != "cancelled" {
		t.Fatal("restart lost connection guidance", got, err)
	}
}

func TestPlatformInteractionGuidanceValidationAndLegacyRecords(t *testing.T) {
	m, _, selection := selectionFixture(t)
	connect := platformConnectRequest{ServiceInfo: selection.ServiceInfo, Caller: selection.Caller, OperationID: selection.OperationID, SourceSeq: selection.SourceSeq, Input: &platformConnectInput{Provider: "lark", Name: "Work"}}
	for _, message := range []string{" \n\t", strings.Repeat("a", maxTextBytes+1)} {
		selection.Message, connect.Message = message, message
		for path, req := range map[string]any{"/v1/platforms/selection/start": selection, "/v1/platforms/connect/start": connect} {
			if w := managerHTTP(m, path, req); w.Code != 400 {
				t.Fatal("invalid guidance admitted", path, w.Code)
			}
		}
	}
	selection.Message = ""
	selectionCall(t, m, "start", selection, false)
	data, err := os.ReadFile(m.selectionPath(selection.OperationID))
	if err != nil || bytes.Contains(data, []byte(`"message"`)) {
		t.Fatal("old record shape changed", err, string(data))
	}
	if _, err := m.readPlatformSelectionLocked(selection.OperationID); err != nil {
		t.Fatal("old operation cannot be read", err)
	}
}
