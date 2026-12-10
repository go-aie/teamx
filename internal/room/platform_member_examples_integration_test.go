//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/guidance"
	"github.com/go-aie/teamx/internal/platform/scion"
)

func memberExampleArgs(e guidance.MemberExample, values map[string]string) []string {
	args := append([]string{"member", e.Action}, e.Args...)
	for i := 3; i < len(args); i += 2 {
		if v, ok := values[args[i]]; ok {
			args[i] = v
		}
	}
	return args
}

func TestPlatformMemberDeclaredExamplesThroughParserAndWriter(t *testing.T) {
	for _, provider := range []string{"scion", "lark", "gitlab", "gmail"} {
		// Each example starts from the same absent notification/binding fixture.
		count := 2
		if provider == "scion" || provider == "lark" || provider == "gitlab" || provider == "gmail" {
			count = 3
		}
		if provider == "gitlab" {
			count = 4
		}
		declared, ok := defaultPlatformCatalog().PlatformGuidance(provider)
		if !ok || len(declared.MemberExamples) != count {
			t.Fatal("missing example declarations", provider)
		}
		for index := 0; index < count; index++ {
			t.Run(provider+"/"+strconv.Itoa(index), func(t *testing.T) {
				e := declared.MemberExamples[index]
				var m *roomManager
				var svc *service
				var req platformMemberRequest
				values := map[string]string{"OWNER/REPO": "Owner/repo", "RFC3339": "2026-12-01T00:00:00Z", "CHAT_ID": "oc_group_two", "PROJECT_ID": "7", "namespace/project": "group/project"}
				switch provider {
				case "scion":
					var id MemberIdentity
					var c managedPlatform
					m, _, svc, c, id, _ = scionNotificationHarness(t)
					req = scionMemberRequest(t, m, svc, id, c.ID, c.Version)
					m.toolCatalog = nil
					if slices.Contains(e.Args, "--scion-from-selection") {
						var pick platformSelectionRequest
						m, svc, pick, _, _ = scionRepositorySelectionFixture(t)
						m.toolCatalog = nil
						s := scionConfirmedSelection(t, m, pick)
						req = platformMemberRequest{ServiceInfo: svc.info, Caller: pick.Caller, SourceSeq: pick.SourceSeq, Input: &platformMemberInput{PlatformID: pick.Input.PlatformID, PlatformVersion: pick.Input.PlatformVersion}}
						values["PICK_ID"], values["RESULT_VERSION"] = s.ID, strconv.FormatUint(s.ResultVersion, 10)
					}
				case "lark":
					h, in := platformMemberHarness(t)
					m, svc, req = h.m, h.svc, in
					if slices.Contains(e.Args, "--lark-from-selection") {
						s := larkConfirmedSelection(t, m, req, "")
						values["PICK_ID"], values["RESULT_VERSION"] = s.ID, strconv.FormatUint(s.ResultVersion, 10)
					}
				case "gitlab":
					if slices.Contains(e.Args, "--gitlab-from-selection") {
						var pick platformSelectionRequest
						m, svc, _, req, pick = gitlabProjectSelectionFixture(t)
						s := chooseGitLabProject(t, m, pick)
						values["PICK_ID"], values["RESULT_VERSION"] = s.ID, strconv.FormatUint(s.ResultVersion, 10)
						break
					}
					m, svc, _, req = gitlabMemberFixture(t)
					m.platformProject = func(context.Context, string, string, workspaceSecret) (int64, error) { return 7, nil }
					old := m.platformHTTP
					m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
						if strings.HasSuffix(r.URL.Path, "/projects/7") {
							return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"id":7,"name":"Project","path_with_namespace":"group/project"}`))}, nil
						}
						return old.RoundTrip(r)
					})
				case "gmail":
					var config any
					manager, service, member, pick, cfg := gmailSelectionFixture(t, false)
					m, svc, req, config = manager, service, member, cfg
					req.SourceSeq = pick.SourceSeq
					req.OperationID, _ = newOpaqueID()
					raw, _ := json.Marshal(config)
					values["CONFIG_JSON"] = string(raw)
					if slices.Contains(e.Args, "--from-selection") {
						selected := gmailConfirmedSelection(t, m, pick)
						values["PICK_ID"], values["RESULT_VERSION"] = selected.ID, strconv.FormatUint(selected.ResultVersion, 10)
					}
				}
				g, ok := m.platformCatalog.PlatformGuidance(provider)
				if !ok || len(g.MemberExamples) != count {
					t.Fatal("missing declaration", provider, g)
				}
				if !reflect.DeepEqual(e, g.MemberExamples[index]) {
					t.Fatal("fixture declaration differs from selected catalog")
				}
				var help bytes.Buffer
				if err := runPlatformMemberCLIWithCatalog(t.Context(), []string{"member", e.Action, "--provider", provider, "--help"}, &help, &help, func(string) string { t.Fatal("help accessed bound context"); return "" }, nil, m.platformCatalog); err != nil || !strings.Contains(help.String(), e.Command()) {
					t.Fatal("CLI and guidance examples differ", err, help.String())
				}
				if provider == "gmail" && e.Action == "notifications" && (!strings.Contains(help.String(), "--selection-operation-id") || !strings.Contains(help.String(), "--notification-config")) {
					t.Fatal("native binding help missing")
				}
				values["ID"], values["V"], values["N"] = req.Input.PlatformID, strconv.FormatUint(req.Input.PlatformVersion, 10), strconv.FormatUint(gitlabMemberGet(t, m, req).NotificationVersion, 10)
				values["SEQ"], values["STEP_ID"] = strconv.FormatUint(req.SourceSeq, 10), req.OperationID
				values["TOOL_STEP_ID"], _ = newOpaqueID()
				client, endpoint := toolPipeServer(t, m)
				env := cliToolEnv(endpoint, svc, MemberState{AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID})
				args := memberExampleArgs(e, values)
				var out bytes.Buffer
				if err := runPlatformMemberCLIWithCatalog(t.Context(), args, &out, &out, env, client, m.platformCatalog); err != nil {
					t.Fatal(args, err, out.String())
				}
				var op platformMemberOperation
				if err := json.Unmarshal(out.Bytes(), &op); err != nil || op.Status != "completed" {
					t.Fatal(out.String(), err)
				}
				state := gitlabMemberGet(t, m, req)
				if e.Action == "tool" {
					if !state.ToolEnabled {
						t.Fatal("example did not enable tools", state)
					}
				} else {
					if state.NotificationVersion == 0 {
						t.Fatal("example did not save subscription", state)
					}
					switch provider {
					case "scion":
						if state.Scion == nil || state.Scion.Repository != "Owner/repo" || !state.Scion.Enabled {
							t.Fatal(state)
						}
					case "lark":
						if state.Config == nil || !reflect.DeepEqual(rangeConfigForTest(state.Config).Groups.ChatIDs, []string{"oc_group_two"}) {
							t.Fatal(state)
						}
					case "gitlab":
						if state.GitLab == nil || slices.Contains(e.Args, "--todos-enabled") && !state.GitLab.Config.Todos.Enabled || slices.Contains(e.Args, "--project-path") && state.GitLab.Config.Events.Project != "group/project" || slices.Contains(e.Args, "--gitlab-from-selection") && state.GitLab.Config.Events.Project != "team/project" {
							t.Fatal(state)
						}
					case "gmail":
						if gmailSourceState(t, m, req.RoomIdentity).Config.Enabled {
							t.Fatal("paused intent lost")
						}
					}
				}
				out.Reset()
				if err := runPlatformMemberCLIWithCatalog(t.Context(), args, &out, &out, env, client, m.platformCatalog); err != nil {
					t.Fatal("receipt recovery", err)
				}
				var replay platformMemberOperation
				if json.Unmarshal(out.Bytes(), &replay) != nil || !reflect.DeepEqual(op, replay) {
					t.Fatal("example replay changed receipt")
				}
				if !reflect.DeepEqual(state, gitlabMemberGet(t, m, req)) {
					t.Fatal("example replay changed settings")
				}
				if provider == "scion" && e.Action == "notifications" {
					args = append(args, "--selection-operation-id", strings.Repeat("a", 32), "--selection-result-version", "1")
					if err := runPlatformMemberCLIWithCatalog(t.Context(), args, &out, &out, func(string) string { t.Fatal("mixed example read credentials"); return "" }, nil, m.platformCatalog); err == nil {
						t.Fatal("mixed selection accepted")
					}
				}
			})
		}
	}
}

func TestPlatformMemberScionExamplePreservesWorkspaceFailure(t *testing.T) {
	testPlatformMemberScionExamplePreservesWorkspaceFailure(t, 0)
}

func TestPlatformMemberScionSelectionPreservesWorkspaceFailure(t *testing.T) {
	testPlatformMemberScionExamplePreservesWorkspaceFailure(t, 2)
}

func testPlatformMemberScionExamplePreservesWorkspaceFailure(t *testing.T, example int) {
	m, _, pick, _, dir := scionRepositorySelectionFixture(t)
	svc := enableScionNotificationWorkspaceFixture(t, m, dir)
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("fail-branch"), 0600); err != nil {
		t.Fatal(err)
	}
	m.toolCatalog = nil
	pick.ServiceInfo = svc.info
	started := selectionCall(t, m, "start", pick, false)
	q := selectionQuery(pick, true)
	q.Version = started.Version
	q.Draft = &platformSelectionDraft{Repository: selectionValue(&scion.RepositoryEvidence{Name: "Owner/repo", Created: 100}), Workspace: &notificationWorkspaceChoice{Enabled: true, Version: started.WorkspaceOffer.Version}}
	edited := selectionCall(t, m, "update", q, true)
	q.Version, q.Draft = edited.Version, nil
	done := selectionCall(t, m, "submit", q, true)
	if done.Workspace == nil || done.Workspace.Status != "waiting_notification" {
		t.Fatal(done)
	}
	g, _ := m.platformCatalog.PlatformGuidance("scion")
	toolID, _ := newOpaqueID()
	notificationID, _ := newOpaqueID()
	values := map[string]string{"ID": pick.Input.PlatformID, "V": strconv.FormatUint(pick.Input.PlatformVersion, 10), "N": "0", "SEQ": strconv.FormatUint(pick.SourceSeq, 10), "TOOL_STEP_ID": toolID, "STEP_ID": notificationID, "OWNER/REPO": "Owner/repo", "RFC3339": "2026-12-01T00:00:00Z"}
	values["PICK_ID"], values["RESULT_VERSION"] = done.ID, strconv.FormatUint(done.ResultVersion, 10)
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, MemberState{AgentID: pick.Caller.ID, MembershipID: pick.Caller.MembershipID})
	for _, index := range []int{1, example} {
		var out bytes.Buffer
		if err := runPlatformMemberCLIWithCatalog(t.Context(), memberExampleArgs(g.MemberExamples[index], values), &out, &out, env, client, m.platformCatalog); err != nil {
			t.Fatal(err, out.String())
		}
		var op platformMemberOperation
		if json.Unmarshal(out.Bytes(), &op) != nil || op.Status != "completed" {
			t.Fatal(out.String())
		}
	}
	link := awaitScionWorkspaceLink(t, m, done.ID, "failed")
	if link.ErrorCode != "preparation_failed" {
		t.Fatal(link)
	}
	if link.OperationID != done.ID {
		t.Fatal("Workspace did not retain human selection intent", link)
	}
	m.mu.Lock()
	current, _ := m.runtimeServiceLocked(pick.RoomIdentity)
	m.mu.Unlock()
	if current == nil {
		t.Fatal("failed Workspace preflight stopped service")
	}
	req := platformMemberRequest{ServiceInfo: current.info, Caller: pick.Caller, Input: &platformMemberInput{PlatformID: pick.Input.PlatformID, PlatformVersion: pick.Input.PlatformVersion}}
	state := gitlabMemberGet(t, m, req)
	if state.NotificationVersion != 1 || state.Scion == nil || !state.Scion.Enabled || state.Scion.Repository != "Owner/repo" || !state.ToolEnabled {
		t.Fatal("Workspace continuation changed member settings", state)
	}
}
