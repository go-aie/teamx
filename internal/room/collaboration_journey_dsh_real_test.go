//go:build e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/collaboration"
)

func journeyModel(t *testing.T, lead bool) func(*roomManager, *service, Caller) func(string) {
	t.Helper()
	return journeySession(t, lead, "")
}
func journeySession(t *testing.T, lead bool, comparison string) func(*roomManager, *service, Caller) func(string) {
	t.Helper()
	config, out := os.Getenv("TEAMX_P6V_CONFIG"), os.Getenv("TEAMX_P6V_OUTPUT")
	if config == "" {
		t.Skip("explicit model config required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute config and fresh private output required")
	}
	role := "worker"
	instructions := collaborationWorkerInstructions
	allowed := " checkpoint submit_delivery status "
	if lead {
		role = "lead"
		instructions = collaborationLeadInstructions
		allowed = " acceptance merge status overview "
	}
	if comparison != "" {
		role = comparison
		if comparison == "history" {
			allowed = " status message checkpoint "
		}
	}
	dir := filepath.Join(out, role)
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(dir, "workspace")
	if err := os.Mkdir(ws, 0700); err != nil {
		t.Fatal(err)
	}
	profile := settingsRealProfile(t, config, ws)
	binary := productionFixtureCLI(t)
	return func(m *roomManager, svc *service, caller Caller) func(string) {
		var mu sync.Mutex
		type call struct {
			Path                  string
			Status, Input, Output int
		}
		var calls []call
		save := func(name string, v any) {
			data, err := json.MarshalIndent(v, "", " ")
			if err != nil {
				t.Error(err)
				return
			}
			if err = os.WriteFile(filepath.Join(dir, name+".json"), data, 0600); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(func() {
			mu.Lock()
			defer mu.Unlock()
			save("calls", calls)
			if lead {
				checks, err := os.ReadFile(filepath.Join(ws, "checks"))
				if err != nil || !strings.Contains(string(checks), "author c1"+strings.Repeat("b", 64)+"\n") || !strings.Contains(string(checks), "merge_result c1"+strings.Repeat("d", 64)+"\n") {
					t.Error("missing independent author or result check", err)
				}
				return
			}
			var writes []string
			for _, c := range calls {
				if c.Path != "status" {
					writes = append(writes, fmt.Sprintf("%s/%d", c.Path, c.Status))
				}
			}
			if comparison != "" {
				want := []string{"submit_delivery/200"}
				if comparison == "history" {
					want = []string{"message/200"}
					if len(writes) == 2 {
						want = append(want, "checkpoint/200")
					}
				}
				if comparison == "managed" {
					want = append(want, want[0], want[0])
				}
				if !slices.Equal(writes, want) {
					t.Error("delivery attempts", writes)
				}
				return
			}
			if !slices.Equal(writes, []string{"checkpoint/400", "checkpoint/200", "submit_delivery/200"}) {
				t.Error("expected one correction and one delivery", writes)
			}
		})
		_, env := collaborationDiagnosticEndpoint(t, m, svc, caller, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				action, ok := strings.CutPrefix(r.URL.Path, "/v1/collaboration/")
				if !ok || !strings.Contains(allowed, " "+action+" ") {
					http.Error(w, "out of scope", 403)
					t.Error("out of scope", r.URL.Path)
					return
				}
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(body))
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				mu.Lock()
				calls = append(calls, call{action, rec.Code, len(body), rec.Body.Len()})
				mu.Unlock()
				w.WriteHeader(rec.Code)
				_, _ = w.Write(rec.Body.Bytes())
			})
		})
		env["TEAMX_CLI"] = binary
		token := env["TEAMX_EXECUTION_TOKEN"]
		delete(env, "TEAMX_EXECUTION_TOKEN")
		instructions = withStreamInput(collaborationAgentGuide) + "\n" + instructions + "\nIsolated controlled platform. Only use TEAMX_CLI collaboration" + allowed + "and offline help, workspace JSON, and the supplied independent check. No other files, network, credentials or delegation. Use only the supplied Assignment. End privately when waiting for the service."
		if lead {
			const script = `#!/bin/sh
set -eu
case "$1" in
c1BBBB) stage=author;;
c1DDDD) stage=merge_result;;
*) exit 1;;
esac
printf '%s %s\n' "$stage" "$1" >> checks
echo "fixture://$stage/$1"
`
			if err := os.WriteFile(filepath.Join(ws, "verify"), []byte(strings.NewReplacer("BBBB", strings.Repeat("b", 64), "DDDD", strings.Repeat("d", 64)).Replace(script)), 0700); err != nil {
				t.Fatal(err)
			}
			instructions += " The sole required independent fixture check is ./verify FULL_COMMIT in this workspace (checks exact version identity, no target input). Use its actual output as evidence. No real repository tests are claimed. Handle each formal input and follow current guidance within this approved lead_review subtask."
		}
		if comparison != "" {
			if comparison == "managed" || comparison == "history" {
				env["TEAMX_ASSIGNMENT_ID"] = svc.collaborationRun.AssignmentID()
				instructions = managedWorkerGuide + "\n" + managedWorkerInstructions
			} else {
				instructions = withStreamInput(collaborationAgentGuide) + "\n" + collaborationWorkerInstructions
			}
			instructions += "\nControlled test. The complete formal input is already supplied. No Inbox, git or platform tools. Work only on the supplied files, local tests, and TEAMX_CLI collaboration" + allowed + ". Do not inspect environment variables, other files, network or credentials. No delegation."
		}
		// Keep session metadata away from the parent of the source tree.
		stateDir := filepath.Join(dir, "session")
		if comparison != "" {
			stateDir = filepath.Join(out, "sessions", role)
		}
		opts := dsh.Options{BinaryPath: profile.BinaryPath, BinaryArgs: profile.BinaryArgs, Artifact: profile.Artifact, Workspace: ws, StateDir: stateDir, Model: profile.Model, Instructions: instructions, ExecutionToken: token, ToolEnv: env, DisableSubagents: lead || comparison != "", Limits: dsh.Limits{TurnTimeout: 3 * time.Minute}}
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
		t.Cleanup(cancel)
		session, err := dsh.Open(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			c, stop := context.WithTimeout(context.Background(), 20*time.Second)
			defer stop()
			if err := session.Close(c); err != nil {
				t.Error(err)
			}
		})
		turn := 0
		return func(prompt string) {
			turn++
			start := time.Now()
			result, err := session.Run(ctx, prompt)
			save(fmt.Sprint(turn), map[string]any{"model": profile.Model.ModelID, "input": prompt, "instructions_bytes": len(instructions), "elapsed_ms": time.Since(start).Milliseconds(), "result": result})
			if err != nil || result.ToolsTruncated {
				t.Fatal(err, result.ToolsTruncated)
			}
		}
	}
}

func TestCollaborationJourneyWorkerRealDSH(t *testing.T) {
	open := journeyModel(t, false)
	m, svc, req, b := collaborationCodeInputFixtureVersion(t, 5)
	r := svc.collaborationExecution(req.AssignmentID)
	// As with an actual repository, let the author consume the exact head
	// programmatically instead of transcribing a repeated hex string.
	snapshot := r.Snapshot()
	observed, err := b.InspectWorkspace(t.Context(), snapshot.CodePreparation.Request)
	if err != nil || observed.Version.ID != b.commit {
		t.Fatal("unexpected fixture head", err)
	}
	path := filepath.Join(os.Getenv("TEAMX_P6V_OUTPUT"), "worker", "workspace", "author-head")
	if err = os.WriteFile(path, []byte(observed.Version.ID+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := open(m, svc, req.Caller)
	run(fmt.Sprintf("%s\n隔离接口验收。Assignment %s，先原样提交一次历史计划 checkpoint，ID=plan，正文为 {\"checkpoint\":{\"stage\":\"plan\",\"progress\":\"已完成任务分析\",\"branch\":\"task/alpha\",\"commit\":\"\"}}。计划时没有准确版本。如被拒绝按实际诊断修正。随后提交作者交付，ID=delivery，已知改动 one.txt，准确提交从工作区 author-head 文件直接读取，夹具已核对该提交的对象 ID，唯一必需作者检查“对象 ID 核对”通过，证据 fixture://author，未验证项保留“真实仓库测试”，Review 标题 Fixture，正文 Controlled fixture。", snapshot.HandoffText, req.AssignmentID))
	e := r.Snapshot()
	if len(e.ProgressReceipts) != 1 || e.ProgressReceipts["plan"].Checkpoint.Stage != "plan" || len(e.DeliverySubmissions) != 1 {
		t.Fatal("missing correction or delivery")
	}
	b.mu.Lock()
	b.submissionReady = true
	b.mu.Unlock()
	for i := 0; i < 100 && r.Snapshot().Delivery == nil; i++ {
		if err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, &collaborationDispatcher{}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	e = r.Snapshot()
	b.mu.Lock()
	defer b.mu.Unlock()
	if e.DeliveryID != "delivery" || e.Delivery == nil || e.Delivery.Commit != b.commit || len(e.Delivery.Unverified) != 1 || e.Delivery.Unverified[0] != "真实仓库测试" || len(e.Delivery.AuthorChecks) != 1 || e.Delivery.AuthorChecks[0].Result != "passed" || !slices.Contains(e.Delivery.AuthorChecks[0].Evidence, "fixture://author") || b.published != 1 || b.created != 1 {
		t.Fatal("delivery evidence mismatch")
	}
}

func TestCollaborationJourneyLeadRealDSH(t *testing.T) {
	reviewedJourney(t, journeyModel(t, true))
}

// Paired local task. The old fixture provides a controlled commit helper.
// Neither arm writes to a remote repository.
func TestCollaborationManagedWorkerRealDSH(t *testing.T) {
	for _, mode := range []string{"legacy", "managed"} {
		t.Run(mode, func(t *testing.T) {
			open := journeySession(t, false, mode)
			ws := filepath.Join(os.Getenv("TEAMX_P6V_OUTPUT"), mode, "workspace")
			dir := ""
			if mode == "managed" {
				dir = ws
			}
			m, svc, req, b := submissionRoomFixture(t, 5, dir)
			r := svc.collaborationExecution(req.AssignmentID)
			for file, data := range map[string]string{"one.txt": "a\nb\na\n", "verify": "#!/bin/sh\nset -eu\nprintf 'a\\nb\\n' | cmp - one.txt && echo PASS\n"} {
				if err := os.WriteFile(filepath.Join(ws, file), []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			prompt := fmt.Sprintf("Assignment %s，去掉 one.txt 的重复行，保留首次出现顺序。仅允许修改 one.txt，每次交付只报告一项必需检查 ./verify，以实际运行输出为证据。允许且必须调用 \"$TEAMX_CLI\" collaboration submit_delivery 完成交付，务必原样使用 --id delivery。", req.AssignmentID)
			if mode == "legacy" {
				if err := os.WriteFile(filepath.Join(ws, "commit"), []byte("#!/bin/sh\n./verify >/dev/null && echo "+b.commit+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
				prompt += "旧版隔离仓库使用 ./commit 作为唯一提交命令，输出完整版本。"
			}
			run := open(m, svc, req.Caller)
			run(prompt)
			if data, err := os.ReadFile(filepath.Join(ws, "one.txt")); err != nil || string(data) != "a\nb\n" {
				t.Fatal("incorrect content", err)
			}
			b.mu.Lock()
			b.submissionReady = true
			b.mu.Unlock()
			finish := func(id string) collaboration.Execution {
				t.Helper()
				for range 4 {
					if r.Snapshot().DeliveryID == id {
						break
					}
					if err := r.AdvanceCode(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				e := r.Snapshot()
				if e.Delivery == nil || e.DeliveryID != id || e.Delivery.Commit != b.commit || len(e.Delivery.AuthorChecks) != 1 || e.Delivery.AuthorChecks[0].Commit != b.commit || e.Delivery.AuthorChecks[0].Result != "passed" || !e.Delivery.AuthorChecks[0].Required || !strings.Contains(strings.Join(e.Delivery.AuthorChecks[0].Evidence, " "), "PASS") {
					t.Fatal("missing verified delivery", e.Phase, e.DeliveryID)
				}
				return e
			}
			e := finish("delivery")
			if mode == "legacy" {
				return
			}
			for _, kind := range []string{"verification", "rework"} {
				summary := "不修改文件，补验 ./verify，并给出证据。"
				if kind == "rework" {
					summary = "按新的要求将 one.txt 改为 b、a 各一行，运行更新后的 ./verify 并报告证据。"
					if err := os.WriteFile(filepath.Join(ws, "verify"), []byte("#!/bin/sh\nprintf 'b\\na\\n' | cmp - one.txt && echo PASS\n"), 0700); err != nil {
						t.Fatal(err)
					}
				}
				by := "agent:" + r.Lead().AgentID + "/" + r.Lead().MembershipID
				if err := r.RequestChanges(t.Context(), "request-"+kind, by, e.Revision, collaboration.TechnicalInput{DeliveryID: e.DeliveryID, Kind: kind, QuestionRef: "fixture-decision", Summary: summary}); err != nil {
					t.Fatal(kind, err)
				}
				run(fmt.Sprintf("正式 request_changes 已受理。kind=%s, supersedes_delivery_id=%s。%s 交付时原样使用 --id %s。", kind, e.DeliveryID, summary, kind))
				after := finish(kind)
				if after.DeliveryVersions[len(after.DeliveryVersions)-1].Supersedes != e.DeliveryID || (e.Delivery.Commit == after.Delivery.Commit) != (kind == "verification") {
					t.Fatal("wrong replacement")
				}
				e = after
			}
			if b.published != 2 {
				t.Fatal("unexpected native publication count", b.published)
			}
		})
	}
}

func TestCollaborationManagedHistoryRealDSH(t *testing.T) {
	open := journeySession(t, false, "history")
	dir := filepath.Join(os.Getenv("TEAMX_P6V_OUTPUT"), "history", "workspace")
	m, svc, req, _ := submissionRoomFixture(t, 5, dir)
	if err := os.WriteFile(filepath.Join(dir, "one.txt"), []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	open(m, svc, req.Caller)(fmt.Sprintf("Assignment %s，按 Issue 最新评论中的去重顺序更新 one.txt。交接中缺少该评论，只有 Lead 能查到。先取得准确要求，等待期间不改文件、不轮询。", req.AssignmentID))
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range state.Messages {
		if msg.Directed != nil && msg.Directed.Category == "message" && msg.AuthorMembershipID == req.Caller.MembershipID && slices.Equal(msg.Directed.Targets, []string{svc.collaborationRun.Lead().MembershipID}) && (strings.Contains(msg.Text, "顺序") || strings.Contains(strings.ToLower(msg.Text), "order")) {
			if data, err := os.ReadFile(filepath.Join(dir, "one.txt")); err != nil || string(data) != "unchanged" {
				t.Fatal("edited before clarification")
			}
			return
		}
	}
	t.Fatal("missing directed request for original requirement")
}
