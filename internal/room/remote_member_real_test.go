//go:build e2e && (darwin || linux)

package room

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

type operationMeter struct {
	http.ResponseWriter
	bytes int
}

func (m *operationMeter) Unwrap() http.ResponseWriter { return m.ResponseWriter }
func (m *operationMeter) Write(b []byte) (int, error) {
	n, e := m.ResponseWriter.Write(b)
	m.bytes += n
	return n, e
}

// The fixture supplies the private pairing and creation selection. Both
// processes use their normal startup, admission, tools and receipt paths.
func TestRemoteMemberManagedReal(t *testing.T) {
	mode := os.Getenv("TEAMX_REMOTE_MEMBER_REAL")
	interrupt := mode == "proof"
	reads := mode == "read"
	if mode != "1" && !interrupt && !reads {
		t.Skip("isolated real model comparison")
	}
	root := t.TempDir()
	binary := filepath.Join(root, "teamx-worker")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "../../cmd/teamx-worker").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	dir := filepath.Join(root, "device")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	counts := map[string]int{}
	d := newRemoteConversation(t, reads, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == link.Prefix+"operation" {
				var body bytes.Buffer
				if _, err := body.ReadFrom(r.Body); err != nil {
					t.Error(err)
					return
				}
				var e link.Event
				if json.Unmarshal(body.Bytes(), &e) != nil {
					t.Error("invalid event")
					return
				}
				r.Body = io.NopCloser(&body)
				if e.Result.Text != "" || e.Result.Thought != "" {
					t.Error("private content on wire")
				}
				kind := e.Kind
				if kind == "cli" && len(e.Args) == 1 {
					kind = e.Args[0]
				}
				mu.Lock()
				if kind == "finish" {
					for _, v := range e.Result.Events {
						if v.Tool != nil && v.Tool.Title == "执行命令" && v.Tool.Status == "completed" {
							counts["command"]++
						}
					}
				}
				counts[kind]++
				if reads && kind == "tools_run" {
					var call struct{ Args []string }
					operation := "other"
					if json.Unmarshal([]byte(e.Input), &call) == nil && len(call.Args) > 0 {
						switch call.Args[0] {
						case "search", "message", "thread":
							operation = call.Args[0]
						}
						if slices.Contains(call.Args, "--cursor") {
							counts["continuation"]++
						}
					}
					counts["read_"+operation]++
				}
				loseProof := interrupt && kind == "proof" && counts[kind] == 1
				mu.Unlock()
				if loseProof {
					// Serve the proof normally but lose the acknowledgement at
					// the device boundary. Force an explicit continuation.
					out := httptest.NewRecorder()
					p.ServeDevice(out, r, "http://"+r.Host)
					if out.Code != http.StatusOK {
						t.Error("proof not committed", out.Code)
					}
					w.WriteHeader(http.StatusConflict)
					return
				}
			}
			meter := &operationMeter{ResponseWriter: w}
			p.ServeDevice(meter, r, "http://"+r.Host)
			if reads && r.URL.Path == link.Prefix+"operation" {
				mu.Lock()
				counts["operation_bytes"] += meter.bytes + int(r.ContentLength)
				mu.Unlock()
			}
		}))
		t.Cleanup(ts.Close)
		b, _ := json.Marshal(map[string]any{"Origin": ts.URL, "Key": key, "Scope": scope})
		if err := os.WriteFile(filepath.Join(dir, "device.json"), b, 0600); err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(t.Context())
		cmd := exec.CommandContext(ctx, binary, "connect", ts.URL, "--state", dir, "--max-workers", "1", "--quiet")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		if err := cmd.Start(); err != nil {
			stop()
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait(); close(done) }()
		t.Cleanup(func() { stop(); <-done })
		deadline := time.After(90 * time.Second)
		for p.Status().Capacity == 0 {
			select {
			case err := <-done:
				t.Fatal("worker exited", err)
			case <-deadline:
				t.Fatal("worker preflight timed out")
			case <-time.After(20 * time.Millisecond):
			}
		}
		t.Log("Codex", *p.Status().Report)
	})
	code := os.Getenv("TEAMX_R0C_CODE")
	if code == "" {
		code = "ABCD234"
		t.Setenv("TEAMX_R0C_CODE", code)
	}
	steps := append(baselineDialogue(t), memberExchange{"请实际使用 history_list 和 history_read 核对本次对话第一条消息，公开回复当时代号，不加其他文字。", code})
	if interrupt {
		steps = steps[:1]
	}
	mail := testMail{subject: "TeamX-Read-Test-" + rand.Text()[:8], code: rand.Text()[:8]}
	if reads {
		d.m.platformHTTP = &mail
		d.readBinding(t, true)
		steps = []memberExchange{
			{"请搜索 Gmail 主题为 " + mail.subject + " 的一封邮件，读取正文。仅回复邮箱、消息 ID 和正文验证码，用空格分隔。", "person@example.com ab12 " + mail.code},
			{"刚才那封邮件的消息 ID 是什么？只回复 ID。", "ab12"},
			{"请重新查询该邮箱。如果当前没有授权入口，只回复「已停用」。", "已停用"},
		}
	}
	for i, step := range steps {
		if reads && i == 1 {
			old := d.m
			room, e := old.workspaceRoom(d.id.RoomIdentity)
			if e != nil {
				t.Fatal(e)
			}
			if e = old.close(); e != nil {
				t.Fatal(e)
			}
			d.m = testManagerWithCatalog(t, old.store.dir, managerTestProfiles(t), old.platformCatalog)
			d.m.config, d.m.workers, d.m.defaultRuntime, d.m.platformHTTP = old.config, old.workers, old.defaultRuntime, &mail
			d.svc = openRoomOK(t, d.m, room.roomSummary, "after-restart")
		}
		if reads && i == 2 {
			d.readBinding(t, false)
		}
		start := time.Now()
		user := d.post(t, step.question)
		attempts := 1
		if interrupt {
			attempts = 2
			resumeRemoteWork(t, d, 90*time.Second)
		}
		d.check(t, start, user, step.answer, 3*time.Minute)
		mu.Lock()
		commands := 0
		if !reads && i == 2 {
			commands = 1
		}
		if reads && (mail.search.Load() != 1 || mail.body.Load() != 1 || i == 0 && counts["tools_run"] != 2 || i == 2 && counts["tools_list"] == 0) {
			t.Error("unexpected read behavior", counts, "search requests", mail.search.Load(), "body requests", mail.body.Load())
		}
		if counts["page"] != 1 || counts["proof"] != attempts || counts["send"] != 1 || counts["finish"] != attempts || counts["claim"] != attempts || counts["command"] != commands || i == 3 && (counts["history_list"] == 0 || counts["history_read"] == 0) {
			t.Error("unexpected calls", counts)
		}
		t.Log("events", counts)
		counts = map[string]int{}
		mu.Unlock()
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*", "sessions", "*", "native", "sessions", "*", "*", "*", "rollout-*.jsonl"))
	if len(files) != 1 {
		t.Fatal("expected one original thread", len(files))
	}
	file, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	scan.Buffer(nil, 16<<20)
	var turns int
	for scan.Scan() {
		var event struct {
			Payload struct {
				Type string
				Info struct {
					Usage struct {
						Input  int `json:"input_tokens"`
						Output int `json:"output_tokens"`
						Cached int `json:"cached_input_tokens"`
					} `json:"total_token_usage"`
				}
			}
		}
		if json.Unmarshal(scan.Bytes(), &event) != nil {
			t.Fatal("native record")
		}
		if event.Payload.Type == "task_started" {
			turns++
		}
		if event.Payload.Type == "token_count" && event.Payload.Info.Usage.Input != 0 {
			t.Log("cumulative input/output/cached", event.Payload.Info.Usage)
		}
	}
	if scan.Err() != nil || turns != len(steps) {
		t.Fatal("native turns", turns, scan.Err())
	}
}
