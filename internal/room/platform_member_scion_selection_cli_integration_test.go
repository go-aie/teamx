//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/platform/scion"
)

func scionConfirmedSelection(t *testing.T, m *roomManager, pick platformSelectionRequest) platformSelectionView {
	t.Helper()
	started := selectionCall(t, m, "start", pick, false)
	q := selectionQuery(pick, true)
	q.Version = started.Version
	q.Draft = &platformSelectionDraft{Repository: selectionValue(&scion.RepositoryEvidence{Name: "Owner/repo", Created: 100})}
	edited := selectionCall(t, m, "update", q, true)
	q.Version, q.Draft = edited.Version, nil
	return selectionCall(t, m, "submit", q, true)
}

func scionSelectionCLIArgs(s platformSelectionView) []string {
	return []string{"member", "notifications", "--scion-from-selection", s.ID, "--result-version", strconv.FormatUint(s.ResultVersion, 10), "--source-seq", strconv.FormatUint(s.SourceSeq, 10), "--notification-version", "0", "--enabled", "true", "--scion-backfill-seconds", "86400"}
}

func runScionSelectionCLI(t *testing.T, m *roomManager, svc *service, s platformSelectionView, args []string) (platformMemberOperation, error) {
	t.Helper()
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, MemberState{AgentID: s.AgentID, MembershipID: s.MembershipID})
	var out bytes.Buffer
	err := runPlatformMemberCLI(t.Context(), args, &out, &out, env, client)
	var op platformMemberOperation
	if err == nil && json.Unmarshal(out.Bytes(), &op) != nil {
		t.Fatal(out.String())
	}
	return op, err
}

func TestScionSelectionShortCLIOriginalRequestAndRecovery(t *testing.T) {
	m, svc, pick, _, _ := scionRepositorySelectionFixture(t)
	s := scionConfirmedSelection(t, m, pick)
	args := scionSelectionCLIArgs(s)
	var requests []platformMemberRequest
	client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/platforms/member/notifications" {
			data, _ := io.ReadAll(r.Body)
			var req platformMemberRequest
			if json.Unmarshal(data, &req) != nil || bytes.Contains(data, []byte("selection")) {
				t.Error("CLI convenience leaked into wire request", string(data))
			}
			requests = append(requests, req)
			r.Body = io.NopCloser(bytes.NewReader(data))
		}
		m.ServeHTTP(w, r)
	}))
	env := cliToolEnv(endpoint, svc, MemberState{AgentID: s.AgentID, MembershipID: s.MembershipID})
	run := func(command []string) platformMemberOperation {
		t.Helper()
		var out bytes.Buffer
		if err := runPlatformMemberCLI(t.Context(), command, &out, &out, env, client); err != nil {
			t.Fatal(err, out.String())
		}
		var op platformMemberOperation
		if json.Unmarshal(out.Bytes(), &op) != nil || op.Status != "completed" || op.Schema != 4 {
			t.Fatal(out.String())
		}
		return op
	}
	first := run(args)
	if first.ID != selectionApplicationID(s.ID, 1) || first.Input.Selection != nil || first.ScionConfig.BackfillStart.IsZero() {
		t.Fatal(first)
	}
	full := []string{"member", "notifications", "--platform-id", s.Input.PlatformID, "--platform-version", strconv.FormatUint(s.Input.PlatformVersion, 10), "--operation-id", first.ID, "--source-seq", strconv.FormatUint(s.SourceSeq, 10), "--notification-version", "0", "--enabled", "true", "--scion-repository", "Owner/repo", "--scion-backfill-seconds", "86400"}
	if !reflect.DeepEqual(first, run(full)) || len(requests) != 2 || !reflect.DeepEqual(requests[0], requests[1]) {
		t.Fatal("short and original commands differ", requests)
	}
	// Editing later settings must not make a historical short command reapply.
	edit := scionMemberRequest(t, m, svc, s.MemberIdentity, s.Input.PlatformID, s.Input.PlatformVersion)
	edit.Input.NotificationVersion = first.ResultVersion
	edit.Input.Scion = &platformMemberScionPatch{IntervalSeconds: ptrScion(61)}
	gitlabMemberApply(t, m, "notifications", edit)
	before := gitlabMemberGet(t, m, edit)
	if !reflect.DeepEqual(first, run(args)) || !reflect.DeepEqual(before, gitlabMemberGet(t, m, edit)) {
		t.Fatal("historical retry changed current state")
	}
	changed := append(append([]string{}, args...), "--scion-interval-seconds", "90")
	if _, err := runScionSelectionCLI(t, m, svc, s, changed); err == nil || !strings.Contains(err.Error(), "original_operation_id="+first.ID) {
		t.Fatal("changed options bypassed original ID", err)
	}
	final := selectionCall(t, m, "status", selectionQuery(pick, false), false)
	if final.Continuation.HandledVersion != 0 || final.Application != nil || !reflect.DeepEqual(s.platformSelection, final.platformSelection) || before.ToolEnabled {
		t.Fatal("CLI acknowledged selection, changed tool or invented application state", final)
	}
}

func TestScionSelectionShortCLIConflictAndStaleObservation(t *testing.T) {
	for _, oldWriter := range []bool{false, true} {
		t.Run(strconv.FormatBool(oldWriter), func(t *testing.T) {
			m, svc, pick, _, _ := scionRepositorySelectionFixture(t)
			s := scionConfirmedSelection(t, m, pick)
			req := platformMemberRequest{ServiceInfo: svc.info, Caller: pick.Caller, SourceSeq: pick.SourceSeq, Input: &platformMemberInput{PlatformID: s.Input.PlatformID, PlatformVersion: s.Input.PlatformVersion, Scion: &platformMemberScionPatch{Repository: ptrScion("Owner/repo")}}}
			req.OperationID, _ = newOpaqueID()
			if !oldWriter {
				// Same account configured through settings after the old absent observation.
				cfg := scion.DefaultConfig(s.Input.PlatformID)
				cfg.Target, cfg.Repository = platformMemberTarget(s.MemberIdentity), "Owner/repo"
				scionHTTPConfig(t, m, s.MemberIdentity, cfg, nil)
			} else {
				gitlabMemberApply(t, m, "notifications", req)
			}
			before := gitlabMemberGet(t, m, req)
			_, err := runScionSelectionCLI(t, m, svc, s, scionSelectionCLIArgs(s))
			if err == nil || !reflect.DeepEqual(before, gitlabMemberGet(t, m, req)) {
				t.Fatal("stale or already applied intent was written", err)
			}
			if oldWriter && !strings.Contains(err.Error(), req.OperationID) {
				t.Fatal("missing original full-command receipt", err)
			}
		})
	}
}

func TestScionSelectionShortCLILostResponseAndRestart(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		t.Run(strconv.FormatBool(unknown), func(t *testing.T) {
			m, svc, pick, _, _ := scionRepositorySelectionFixture(t)
			s := scionConfirmedSelection(t, m, pick)
			id := selectionApplicationID(s.ID, 1)
			real := m.store.ops
			if unknown {
				m.mu.Lock()
				m.store.ops.rename = func(from, to string) error {
					if to == m.platformMemberPath(id) {
						data, _ := os.ReadFile(from)
						var op platformMemberOperation
						if json.Unmarshal(data, &op) == nil && op.Status == "completed" {
							return os.ErrPermission
						}
					}
					return real.rename(from, to)
				}
				m.mu.Unlock()
			}
			client, endpoint := toolPipeServer(t, m)
			transport := client.Transport
			client.Transport = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				response, err := transport.RoundTrip(r)
				if err == nil && r.URL.Path == "/v1/platforms/member/notifications" {
					_, _ = io.Copy(io.Discard, response.Body)
					response.Body.Close()
					return nil, io.ErrUnexpectedEOF
				}
				return response, err
			})
			env := cliToolEnv(endpoint, svc, MemberState{AgentID: s.AgentID, MembershipID: s.MembershipID})
			err := runPlatformMemberCLI(t.Context(), scionSelectionCLIArgs(s), io.Discard, io.Discard, env, client)
			if err == nil || !strings.Contains(err.Error(), id) {
				t.Fatal("lost response omitted recovery ID", err)
			}
			m.mu.Lock()
			m.store.ops = real
			state, stateErr := m.notifications.CurrentLocked(s.RoomIdentity, scion.WorkitemsSourceID, s.Input.PlatformID, platformMemberTarget(s.MemberIdentity))
			m.mu.Unlock()
			if stateErr != nil || state == nil {
				t.Fatal("missing saved subscription", stateErr)
			}
			before := state.(scion.State)
			if before.SubscriptionVersion != 1 {
				t.Fatal(before)
			}
			if err := m.close(); err != nil {
				t.Fatal(err)
			}
			reopened := testManager(t, m.store.dir, nil)
			next := eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: pick.RoomIdentity}})
			op, err := runScionSelectionCLI(t, reopened, next, s, scionSelectionCLIArgs(s))
			want := "completed"
			if unknown {
				want = "unknown"
			}
			req := platformMemberRequest{ServiceInfo: next.info, Caller: pick.Caller, Input: &platformMemberInput{PlatformID: s.Input.PlatformID, PlatformVersion: s.Input.PlatformVersion}}
			after := gitlabMemberGet(t, reopened, req)
			if err != nil || op.Status != want || op.ID != id || before.SubscriptionVersion != after.NotificationVersion || before.SubscriptionID != after.SubscriptionID || !before.Baseline.Equal(after.Baseline) {
				t.Fatal("restart replayed writer or refroze relative start", op, err)
			}
		})
	}
}

func TestScionSelectionShortCLIRejectsInvalidEvidence(t *testing.T) {
	m, svc, pick, _, _ := scionRepositorySelectionFixture(t)
	s := scionConfirmedSelection(t, m, pick)
	for _, change := range []string{"waiting", "cancelled", "expired", "result", "source", "member", "room", "actor", "account", "kind", "repository"} {
		t.Run(change, func(t *testing.T) {
			bad := s
			switch change {
			case "waiting", "cancelled", "expired":
				bad.Status = change
			case "result":
				bad.ResultVersion++
			case "source":
				bad.SourceSeq++
			case "member":
				bad.MembershipID = "other"
			case "room":
				bad.RoomInstance = strings.Repeat("b", 32)
			case "actor":
				bad.ResultActor.ID = "other-human"
			case "account":
				bad.Account.Provider = "gmail"
			case "kind":
				bad.Input.Kind = "account"
			case "repository":
				bad.Draft.Repository = selectionValue(map[string]any{"name": "Owner/repo", "created_at_ms": 0})
			}
			client, endpoint := toolPipeServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/platforms/selection/status" {
					t.Error("invalid evidence reached write", r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(bad)
			}))
			env := cliToolEnv(endpoint, svc, MemberState{AgentID: s.AgentID, MembershipID: s.MembershipID})
			if err := runPlatformMemberCLI(t.Context(), scionSelectionCLIArgs(s), io.Discard, io.Discard, env, client); err == nil {
				t.Fatal("invalid evidence accepted")
			}
		})
	}
}
