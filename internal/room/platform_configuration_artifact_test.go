//go:build integration || e2e

package room

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// Run the extracted CLI, lose its response after the original writer saves,
// then reopen the original store and recover with zero platform reads. This is
// separate from archive smoke and the schema reader matrix below.
func TestPlatformConfigurationArtifactSelectionRecovery(t *testing.T) {
	if os.Getenv("TEAMX_TEST_CLI") == "" {
		t.Skip("explicit extracted candidate CLI required")
	}
	binary := productionFixtureCLI(t)
	for _, provider := range []string{"lark", "gitlab", "scion", "gmail"} {
		for _, uncertain := range []bool{false, true} {
			t.Run(provider+"/receipt-unknown-"+map[bool]string{false: "false", true: "true"}[uncertain], func(t *testing.T) {
				var m *roomManager
				var svc *service
				var selected platformSelectionView
				var args []string
				schema := 1
				switch provider {
				case "lark":
					h, req := platformMemberHarness(t)
					m, svc = h.m, h.svc
					selected = larkConfirmedSelection(t, m, req, "")
					args = larkSelectionCLIArgs(selected, 0, "add")
				case "gitlab":
					var pick platformSelectionRequest
					m, svc, _, _, pick = gitlabProjectSelectionFixture(t)
					selected = chooseGitLabProject(t, m, pick)
					args = append(gitlabSelectionCLIArgs(selected, 0), "--events-enabled", "true")
				case "scion":
					var pick platformSelectionRequest
					m, svc, pick, _, _ = scionRepositorySelectionFixture(t)
					selected = scionConfirmedSelection(t, m, pick)
					args, schema = scionSelectionCLIArgs(selected), 4
				case "gmail":
					var pick platformSelectionRequest
					m, svc, _, pick, _ = gmailSelectionFixture(t, true)
					selected = gmailConfirmedSelection(t, m, pick)
					args, schema = gmailSelectionCLIArgs(selected), 6
				}
				id := selectionApplicationID(selected.ID, selected.ResultVersion)
				m.mu.Lock()
				original := m.store.ops
				if uncertain {
					m.store.ops.rename = func(from, to string) error {
						if to == m.platformMemberPath(id) {
							data, _ := os.ReadFile(from)
							var op platformMemberOperation
							if json.Unmarshal(data, &op) == nil && op.Status == "completed" {
								return os.ErrPermission
							}
						}
						return original.rename(from, to)
					}
				}
				m.mu.Unlock()
				// The TCP connection closes only after the handler has completed.
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/v1/platforms/member/notifications" {
						recorder := httptest.NewRecorder()
						m.ServeHTTP(recorder, r)
						conn, _, err := w.(http.Hijacker).Hijack()
						if err != nil {
							t.Error(err)
							return
						}
						_ = conn.Close()
						return
					}
					m.ServeHTTP(w, r)
				}))
				run := func(svc *service, endpoint string, args []string) ([]byte, error) {
					t.Helper()
					cmd := exec.CommandContext(t.Context(), binary, append([]string{"platforms"}, args...)...)
					cmd.Env = os.Environ()
					env := cliToolEnv(endpoint, svc, MemberState{AgentID: selected.AgentID, MembershipID: selected.MembershipID})
					for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
						cmd.Env = append(cmd.Env, key+"="+env(key))
					}
					return cmd.CombinedOutput()
				}
				output, err := run(svc, server.URL, args)
				server.Close()
				if err == nil || !strings.Contains(string(output), id) {
					t.Fatal("lost response omitted original recovery ID", err, string(output))
				}
				m.mu.Lock()
				m.store.ops = original
				m.mu.Unlock()
				catalog, root := m.platformCatalog, m.store.dir
				if err := m.close(); err != nil {
					t.Fatal(err)
				}
				reopened := testManagerWithCatalog(t, root, nil, catalog)
				reopened.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
					t.Error("historical recovery contacted platform")
					return nil, errors.New("offline recovery")
				})
				next := eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: selected.RoomIdentity}})
				server = httptest.NewServer(reopened)
				defer server.Close()
				query := platformMemberRequest{ServiceInfo: next.info, Caller: agentCaller(selected.AgentID, selected.MembershipID), Input: &platformMemberInput{PlatformID: selected.Input.PlatformID, PlatformVersion: selected.Input.PlatformVersion}}
				before := gitlabMemberGet(t, reopened, query)
				output, err = run(next, server.URL, args)
				var operation platformMemberOperation
				want := "completed"
				if uncertain {
					want = "unknown"
				}
				if err != nil || json.Unmarshal(output, &operation) != nil || operation.Status != want || operation.ID != id || operation.Schema != schema {
					t.Fatal("artifact recovery mismatch", err, string(output))
				}
				if !reflect.DeepEqual(before, gitlabMemberGet(t, reopened, query)) {
					t.Fatal("recovery rewrote authoritative configuration")
				}
				output, err = run(next, server.URL, []string{"member", "status", "--operation-id", id})
				if err != nil || !strings.Contains(string(output), `"operation_id":"`+id+`"`) {
					t.Fatal("artifact original receipt query failed", err)
				}
			})
		}
	}
}

// Exercise actual old legal receipt shapes, not a new schema migration. Schema
// 2 is the original capability receipt; schema 3 adds the tool revision rule.
func TestPlatformConfigurationReceiptSchemasReopen(t *testing.T) {
	m, _, _, req := memberToolFixture(t)
	op := gitlabMemberApply(t, m, "tool", req)
	if op.Schema != 3 {
		t.Fatal("expected current tool receipt")
	}
	for _, schema := range []int{2, 3} {
		legacy := op
		legacy.Schema = schema
		legacy.ID, _ = newOpaqueID()
		m.mu.Lock()
		err := m.savePlatformMemberLocked(legacy)
		m.mu.Unlock()
		if err != nil {
			t.Fatal("legacy tool schema rejected", schema, err)
		}
	}
	root, catalog := m.store.dir, m.platformCatalog
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	reopened := testManagerWithCatalog(t, root, nil, catalog)
	reopened.mu.Lock()
	records, err := reopened.platformMemberOperationsLocked()
	reopened.mu.Unlock()
	if err != nil || len(records) != 3 {
		t.Fatal("old tool receipts unreadable", err)
	}
	for _, record := range records {
		if record.Status != "completed" || record.Result.Version != op.Result.Version {
			t.Fatal("legacy result changed")
		}
	}
	for _, bound := range []bool{false, true} {
		gm, _, member, pick, _ := gmailSelectionFixture(t, true)
		selected := gmailConfirmedSelection(t, gm, pick)
		apply := gmailSelectionApplyRequest(t, member, selected)
		schema := 6
		if !bound {
			apply.Input.Selection = nil
			apply.OperationID, _ = newOpaqueID()
			schema = 5
		}
		receipt := gitlabMemberApply(t, gm, "notifications", apply)
		if receipt.Schema != schema || receipt.Status != "completed" {
			t.Fatal("native settings receipt mismatch", schema)
		}
		if err := gm.close(); err != nil {
			t.Fatal(err)
		}
		next := testManagerWithCatalog(t, gm.store.dir, nil, gm.platformCatalog)
		next.mu.Lock()
		saved, err := next.readPlatformMemberLocked(receipt.ID)
		next.mu.Unlock()
		if err != nil || !reflect.DeepEqual(saved, receipt) {
			t.Fatal("native settings receipt changed after reopen", schema, err)
		}
	}
}
