//go:build e2e

package room

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Repository/account facts and clones are native and real. Task facts alone
// come from the existing deterministic fixture; controlled members cannot
// claim, publish or modify any remote task. The extracted CLI is never rebuilt.
func TestPlatformConfigurationCollaborationRealRepository(t *testing.T) {
	output := os.Getenv("TEAMX_C4_COLLAB_OUTPUT")
	if output == "" {
		t.Skip("explicit isolated output, real account/repositories and extracted CLI required")
	}
	origin, repository, subject := scionRealInputs(t)
	emptyRepository := os.Getenv("TEAMX_SCION_EMPTY_REPO")
	if canonical, err := scion.NormalizeRepository(origin, emptyRepository); err != nil || canonical != emptyRepository || emptyRepository == repository {
		t.Fatal("explicit distinct empty repository required")
	}
	if !filepath.IsAbs(output) || os.Getenv("TEAMX_TEST_CLI") == "" {
		t.Fatal("absolute fresh output and extracted CLI required")
	}
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	binary := productionFixtureCLI(t)
	contents, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	credential, err := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_CREDENTIALS"))
	if err != nil {
		t.Fatal("isolated credential unavailable")
	}
	for _, mode := range []string{"ready", "empty"} {
		t.Run(mode, func(t *testing.T) {
			repo := repository
			if mode == "empty" {
				repo = emptyRepository
			}
			report := map[string]any{"status": "failed", "repository": repo, "real_native_repository": true, "task_facts": "synthetic", "remote_business_writes": 0, "cli_sha256": fmt.Sprintf("%x", sha256.Sum256(contents))}
			defer func() {
				data, _ := json.MarshalIndent(report, "", "  ")
				_ = os.WriteFile(filepath.Join(output, mode+".json"), data, 0600)
			}()
			m, in, _, env := collaborationSourceCLIFixture(t)
			profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("b", 32), Executable: os.Getenv("TEAMX_SCION_BIN"), CLIVersion: scion.CLIVersion}
			private := filepath.Join(m.store.dir, "scion-profiles", profile.Profile)
			if os.MkdirAll(private, 0700) != nil || os.WriteFile(filepath.Join(private, "credentials.json"), credential, 0600) != nil {
				t.Fatal("cannot prepare isolated profile")
			}
			account := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("e", 32), Name: "C4 isolated repository", Provider: "scion", URL: origin, CLIProfile: profile})
			account = verifyScion(t, m, account)
			if account.Validation.Account.ID.Value != subject {
				t.Fatal("native account identity changed")
			}
			// Only task HTTP reads are synthetic. Native repository operations
			// retain the real account process, endpoint and credential isolation.
			m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || "https://"+r.URL.Host != origin || !strings.Contains(r.URL.Path, "/issues") {
					return nil, errors.New("only synthetic task GET allowed")
				}
				name := "rest-list"
				if strings.HasSuffix(r.URL.Path, "/1") || strings.HasSuffix(r.URL.Path, "/2") {
					name = "rest-show"
				}
				data, err := os.ReadFile("../platform/scion/testdata/tasks/" + name + ".json")
				if err != nil {
					return nil, err
				}
				data = bytes.ReplaceAll(data, []byte("fixture/repo"), []byte(repo))
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data))}, nil
			})
			in.Root.Instance, in.Root.Scope = origin, repo
			in.Integration.Instance, in.Integration.Scope = origin, repo
			in.PlatformID, in.PlatformVersion = account.ID, account.Version
			in.Source = RoomIdentity{}
			in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
			body := launchImmediateSelection(t, in.collaborationSelection)
			run := func(environment func(string) string, args ...string) ([]byte, error) {
				cmd := exec.CommandContext(t.Context(), binary, append([]string{"collaboration"}, args...)...)
				cmd.Stdin = bytes.NewReader(body)
				cmd.Env = os.Environ()
				for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID", "TEAMX_EXECUTION_TOKEN"} {
					cmd.Env = append(cmd.Env, key+"="+environment(key))
				}
				return cmd.CombinedOutput()
			}
			result, err := run(env, "plan", "--input", "-")
			var plan struct {
				Repository collaborationRepositoryReadiness `json:"repository_readiness"`
			}
			if err != nil || json.Unmarshal(result, &plan) != nil {
				t.Fatal("artifact plan", err, string(result))
			}
			report["repository_preflight"] = plan.Repository
			if mode == "empty" {
				if plan.Repository.Status != "blocked" || plan.Repository.Blocker == nil || plan.Repository.Blocker.Reason != "repository_empty" {
					t.Fatal("native empty baseline not blocked", string(result))
				}
				m.mu.Lock()
				rooms := len(m.index.Rooms)
				m.mu.Unlock()
				result, err = run(env, "launch", "--id", "c4-empty-repository", "--input", "-")
				if err == nil || !bytes.Contains(result, []byte("repository_empty")) {
					t.Fatal("empty launch accepted", err, string(result))
				}
				m.mu.Lock()
				defer m.mu.Unlock()
				if len(m.index.Rooms) != rooms || len(m.index.WorkspaceOperations) != 0 || m.platformCalls.Len() != 0 {
					t.Fatal("empty launch created state or leaked account Call")
				}
				report["status"], report["launch"] = "passed", "not_applied; no Room or Workspace"
				return
			}
			if plan.Repository.Status != "ready" || plan.Repository.Branch != "main" || len(plan.Repository.Changeset) != 66 {
				t.Fatal("native ready baseline missing", string(result))
			}
			// Close TCP after the launch owner has saved its actual result.
			handler := m.config.access.wrap(m)
			var original collaborationLaunchView
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Host = "127.0.0.1:8088"
				if r.URL.Path != "/v1/collaboration/launch" {
					handler.ServeHTTP(w, r)
					return
				}
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, r)
				if recorder.Code != 200 || json.Unmarshal(recorder.Body.Bytes(), &original) != nil {
					t.Errorf("launch handler: %d %s", recorder.Code, recorder.Body.String())
				}
				connection, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = connection.Close()
				}
			}))
			lostEnv := func(key string) string {
				if key == "TEAMX_ENDPOINT" {
					return server.URL
				}
				return env(key)
			}
			_, err = run(lostEnv, "launch", "--id", "c4-native-launch", "--input", "-")
			server.Close()
			if err == nil || original.Status != "dispatch_enabled" || original.Workspace == nil || !original.Workspace.ConfigCommitted {
				t.Fatal("launch did not commit before response loss", err, original)
			}
			report["original_launch"] = original
			root, catalog := m.store.dir, m.platformCatalog
			if err := m.close(); err != nil {
				t.Fatal(err)
			}
			restored := testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
			restored.config = serviceConfig{endpoint: "http://127.0.0.1:1", cliPath: binary}
			restored.factory = controlledActivationFactory(nil, nil)
			restored.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
				t.Error("historical query contacted platform")
				return nil, errors.New("offline")
			})
			source := RoomIdentity{RoomID: env("TEAMX_ROOM_ID"), RoomInstance: env("TEAMX_ROOM_INSTANCE")}
			svc := openRoomOK(t, restored, roomSummary{RoomIdentity: source}, "c4-native-restarted")
			server = httptest.NewServer(restored)
			defer server.Close()
			nextEnv := cliToolEnv(server.URL, svc, MemberState{AgentID: env("TEAMX_AGENT_ID"), MembershipID: env("TEAMX_MEMBERSHIP_ID")})
			before := launchStatusFiles(t, restored.roomDir(original.Room.RoomID), filepath.Join(root, "rooms.json"))
			result, err = run(nextEnv, "launch-status", "--id", "c4-native-launch")
			var recovered collaborationLaunchView
			if err != nil || json.Unmarshal(result, &recovered) != nil || !reflect.DeepEqual(original, recovered) {
				t.Fatal("original artifact receipt not recovered", err, string(result))
			}
			if !reflect.DeepEqual(before, launchStatusFiles(t, restored.roomDir(original.Room.RoomID), filepath.Join(root, "rooms.json"))) {
				t.Fatal("recovery query rewrote Room or receipt")
			}
			report["recovered_launch"], report["status"] = recovered, "passed"
		})
	}
}
