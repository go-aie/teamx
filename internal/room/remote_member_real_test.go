//go:build e2e && (darwin || linux)

package room

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	claudeagent "github.com/go-aie/teamx/builtin/agents/claude"
	"github.com/go-aie/teamx/builtin/agents/codex"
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
	testRemoteMemberMode(t, os.Getenv("TEAMX_REMOTE_MEMBER_REAL"))
}

func TestRemoteMemberBatchRecoveryReal(t *testing.T) {
	var reasons []string
	switch os.Getenv("TEAMX_REMOTE_MEMBER_REAL") {
	case "d5b-recovery":
		reasons = []string{"claude-fresh", "claude-auto-threshold", "claude-auto-missing", "codex-resume", "codex-missing-resume"}
	case "d5c-recovery":
		reasons = []string{"codex-fresh", "codex-auto-threshold", "codex-auto-missing", "codex-auto"}
	default:
		t.Skip("isolated remote member recovery comparison")
	}
	for _, reason := range reasons {
		t.Run(reason, func(t *testing.T) {
			for i, task := range []string{"correction", "five", "silent"} {
				if (strings.HasSuffix(reason, "resume") || reason == "codex-auto") && task != "correction" {
					continue // Original-thread control only.
				}
				t.Run(task, func(t *testing.T) {
					code := rand.Text()[:7]
					t.Setenv("TEAMX_R0C_CODE", code)
					dialogue := batchDialogue(code)
					step := dialogue[0]
					switch task {
					case "five":
						step = memberExchange{"按顺序拼接四段代号，只回复拼接结果。\n第一段 " + code[:2] + "\n第二段 " + code[2:4] + "\n第三段 " + code[4:6] + "\n第四段 " + code[6:], code}
					case "silent":
						step = dialogue[2]
					}
					for j := range 2 {
						path := []string{"inbox", "page"}[(i+j)%2]
						t.Run(path, func(t *testing.T) {
							mode := "d4a-" + reason
							if path == "page" {
								mode += "-page"
							}
							runRemoteDialogue(t, mode, nil, []memberExchange{step})
						})
					}
				})
			}
		})
	}
}

func testRemoteMemberMode(t *testing.T, mode string) {
	runRemoteSample(t, mode, nil)
}
func runRemoteSample(t *testing.T, mode string, sample *selectionSample) {
	runRemoteDialogue(t, mode, sample, nil)
}

func runRemoteDialogue(t *testing.T, mode string, sample *selectionSample, batches []memberExchange) {
	if mode == "d4d-switch" || mode == "d4d-notices" {
		for _, backend := range []string{"claude", "codex"} {
			t.Run(backend, func(t *testing.T) {
				if mode == "d4d-notices" {
					runRemoteSample(t, "d4a-"+backend, &selectionSample{code: rand.Text()[:8], other: rand.Text()[:8]})
				} else {
					testRemoteMemberMode(t, "d4a-"+backend+"-switch")
				}
			})
		}
		return
	}
	if mode == "d4a-faults" {
		t.Setenv("TEAMX_R0C_CODE", rand.Text()[:7])
		for _, backend := range []string{"claude", "codex"} {
			for _, fault := range []string{"wrong-call", "short", "resume", "missing-resume", "disconnect"} {
				path := "d4a-" + backend + "-" + fault
				t.Run(path, func(t *testing.T) { testRemoteMemberMode(t, path) })
			}
		}
		t.Run("d4a-claude-auto-missing", func(t *testing.T) { testRemoteMemberMode(t, "d4a-claude-auto-missing") })
		return
	}
	if mode == "claude-recovery-faults" {
		for _, path := range []string{"claude-missing-resume", "claude-missing-fresh", "claude-before-send", "claude-partial", "claude-lifecycle", "claude-disconnect"} {
			t.Run(path, func(t *testing.T) { testRemoteMemberMode(t, path) })
		}
		return
	}
	if mode == "claude-auto-pairs" || mode == "claude-recovery-pairs" || mode == "claude-pairs" {
		paths := []string{"native", "claude", "claude-resume", "claude-fresh"}
		if mode == "claude-auto-pairs" {
			paths = append(paths, "claude-auto", "claude-auto-missing")
		}
		if mode == "claude-pairs" {
			paths = paths[:2]
		}
		for i := range 3 {
			t.Setenv("TEAMX_R0C_CODE", rand.Text()[:7])
			for j := range paths {
				path := paths[(i+j)%len(paths)]
				name := path
				if mode == "claude-pairs" && name == "claude" {
					name = "worker"
				}
				t.Run(name, func(t *testing.T) {
					if path == "native" {
						compareNativeClaude(t, nil)
						return
					}
					testRemoteMemberMode(t, path)
				})
			}
		}
		return
	}
	notificationSend := mode == "codex-lark-notification-send"
	larkSend := mode == "codex-lark-send" || mode == "claude-lark-send" || notificationSend
	readFixture := mode == "codex-lark-read-fixture" || mode == "claude-lark-read-fixture"
	if readFixture {
		mode = strings.TrimSuffix(mode, "-fixture")
	}
	larkRead := mode == "codex-lark-read" || mode == "claude-lark-read"
	if larkRead || larkSend {
		sample = &selectionSample{}
	}
	discussion := mode == "codex-discussion" || mode == "claude-discussion" ||
		mode == "codex-discussion-withdraw" || mode == "claude-discussion-withdraw"
	retracted := strings.HasSuffix(mode, "-withdraw")
	if discussion {
		backend, _, _ := strings.Cut(mode, "-")
		mode, sample = "d4a-"+backend, &selectionSample{}
	}
	// Reuse the ordinary single-DM controls and the selection trace recorder.
	var scenario string
	if i := strings.LastIndexByte(mode, '-'); i >= 0 && (mode[:i] == "d6c-claude" || mode[:i] == "d6b-codex") {
		switch mode[i+1:] {
		case "finish", "withdraw", "burst", "unchanged":
			scenario, mode = mode[i+1:], mode[:i]+"-page"
		}
	}
	var cutProof, cutSend chan bool
	dropHistory := strings.HasSuffix(mode, "-restart-missing")
	switch strings.TrimSuffix(mode, "-missing") {
	case "d6c-claude-publish-restart", "codex-publish-restart":
		cutSend = make(chan bool, 1)
		sample = &selectionSample{question: splitQuestion}
		if strings.HasPrefix(mode, "codex-") {
			mode = "d4a-codex-page"
		} else {
			mode = "d4a-claude-page"
		}
	case "d6b-codex-restart", "d6c-claude-restart":
		cutProof = make(chan bool, 1)
		mode = strings.TrimSuffix(strings.TrimSuffix(mode, "-missing"), "-restart") + "-page"
	}
	running := strings.HasPrefix(mode, "d6b-") || strings.HasPrefix(mode, "d6c-")
	var historyReady chan bool
	var updated chan struct{}
	var inputPath string
	switch mode {
	case "codex-inbox-withdraw":
		scenario, running, inputPath = "withdraw", true, "codex"
	case "codex-page-withdraw":
		scenario, running, inputPath = "withdraw", true, "codex-page"
	case "d6c-claude", "d6c-claude-page", "d6b-codex", "d6b-codex-page", "d6a-claude", "d6a-claude-page", "d6a-codex", "d6a-codex-page":
		inputPath = mode[4:]
	}
	late, withdraw := scenario == "finish", scenario == "withdraw"
	burst, unchanged := scenario == "burst", scenario == "unchanged"
	if inputPath != "" {
		historyReady, updated = make(chan bool, 1), make(chan struct{})
		sample = &selectionSample{question: correctionQuestion}
		if late {
			sample.question = "本条消息无需回复，也无需查询。请静默结束。"
		}
		if cutProof != nil {
			sample.question = "先单独发送 FIRST，再调用 history_list 核对历史目录，等结果返回后单独发送 OLD。"
		}
		mode = "d4a-" + inputPath
	}
	var comparison, inbox, codexDM bool
	if path, ok := strings.CutPrefix(mode, "d4a-"); ok {
		mode = strings.TrimSuffix(path, "-page")
		switch mode {
		case "codex-fresh", "codex-auto", "codex-auto-missing", "codex-auto-threshold", "claude", "codex", "claude-fresh", "claude-switch", "codex-switch",
			"claude-wrong-call", "codex-wrong-call", "claude-short", "codex-short",
			"claude-resume", "codex-resume", "claude-missing-resume", "codex-missing-resume",
			"claude-disconnect", "codex-disconnect", "claude-auto", "claude-auto-threshold", "claude-auto-missing":
			comparison = true
			codexDM = strings.HasPrefix(path, "codex")
			inbox = mode == path && !strings.HasSuffix(path, "-switch")
		default:
			t.Skip("use a specific D4a device scenario or TestRoomInboxComparisons")
		}
	}
	badCall, badBody := strings.HasSuffix(mode, "-wrong-call"), strings.HasSuffix(mode, "-short")
	instances := mode == "instances" || mode == "group-instances"
	beforeSend := mode == "claude-before-send"
	partial := mode == "claude-partial" || beforeSend
	lifecycle := mode == "claude-lifecycle"
	disconnect := sample != nil && sample.fault == "disconnect" || mode == "claude-disconnect" || codexDM && mode == "codex-disconnect"
	lostExit := make(chan link.Event, 1)
	var droppedSession string
	fallback := mode == "claude-auto-missing" || mode == "codex-auto-missing"
	threshold := mode == "claude-auto-threshold" || mode == "codex-auto-threshold"
	auto := threshold || fallback || mode == "claude-auto" || mode == "codex-auto"
	missing := codexDM && mode == "codex-missing-resume" || fallback || mode == "claude-missing-resume" || mode == "claude-missing-fresh"
	fresh := threshold || fallback || mode == "codex-fresh" || mode == "claude-fresh" || mode == "claude-missing-fresh"
	recovery := codexDM && mode == "codex-resume" || auto || mode == "claude-resume" || fresh || missing
	membership := mode == "group-rejoin" || mode == "claude-group-rejoin"
	mixedRooms := mode == "claude-group" || mode == "mixed-members"
	claude := !codexDM && (comparison || partial || recovery || disconnect || lifecycle || mode == "claude-group-rejoin" || mode == "claude-parallel" || mode == "claude" || mode == "claude-proof" || mode == "claude-read" || mode == "claude-lark-read" || mode == "claude-lark-send" || mixedRooms)
	var runtime string
	if claude {
		runtime = "writer"
	}
	if instances {
		runtime = "personal"
	}
	interrupt := recovery || mode == "proof" || mode == "claude-proof"
	reads := mode == "read" || mode == "claude-read" || larkRead || larkSend
	readProvider := ""
	if larkRead || larkSend {
		readProvider = "lark"
	} else if reads {
		readProvider = "gmail"
	}
	group := membership || mode == "claude-parallel" || mode == "group-instances" || mode == "group" || mode == "group-parallel" || mode == "group-sources"
	if !comparison && !claude && mode != "materials" && mode != "1" && !instances && !interrupt && !reads && !group {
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
	var jobs []link.Job
	var trace []link.Event
	var published memberPublication
	var sendEvent string
	var restart func()
	var heldHistory string
	var groupRoom remoteDM
	var groupReceipts []uint64
	var groupExits []string
	var readAt, confirmedAt time.Time
	var limit uint64
	if threshold {
		limit = 1
	}
	d := newRemoteWithTools(t, readProvider, runtime, limit, larkSend, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if historyReady != nil && !running || cutSend != nil {
				r.Header.Del(link.ClaudeRunningInputHeader)
				r.Header.Del(link.RunningInputHeader)
			}
			if mode == "codex-resume" || mode == "codex-missing-resume" {
				r.Header.Del(link.CodexRecoveryHeader)
			}
			if recovery && !auto {
				// Pin the original v1 path for the specified controls.
				r.Header.Del(link.MemberResumeHeader)
			}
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
				if e.Kind == "proof" && (badCall || badBody) {
					if badCall {
						e.Call = rand.Text()
					} else {
						e.Body = strings.TrimSuffix(e.Body, "}")
					}
					body.Reset()
					if err := json.NewEncoder(&body).Encode(e); err != nil {
						t.Error(err)
					}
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
				if (sample != nil || batches != nil) && kind != "activity" {
					trace = append(trace, e)
				}
				if comparison && kind == "finish" {
					t.Log("exit", e.Failure, counts)
				}
				if inbox && kind == "inbox_read" {
					t.Log("read", e.Call, e.Input)
				}
				if comparison && (kind == "send" || kind == "authorize") && (counts["proof"] == 0 || fresh && counts["proof"] < 2) {
					t.Error("work before proof")
				}
				if (partial || lifecycle || disconnect) && kind == "send" && published.Operation == "" {
					published = memberPublication{Operation: e.Operation, ID: link.Digest([]string{e.Operation, e.Call})}
					if json.Unmarshal([]byte(e.Input), &published.Message) != nil {
						t.Error("invalid publication")
					}
					sendEvent = e.ID
				} else if lifecycle && kind == "send" && (sendEvent != e.ID || published.Operation != e.Operation || published.ID != link.Digest([]string{e.Operation, e.Call})) {
					t.Error("new send after lost response")
				}
				if disconnect && kind == "finish" {
					session := r.Header.Get("X-Worker-Session")
					if droppedSession == "" {
						droppedSession = session
						lostExit <- e
					}
					if session == droppedSession {
						mu.Unlock()
						w.WriteHeader(http.StatusConflict)
						return
					}
				}
				if reads && kind == "tools_run" {
					var call struct{ Args []string }
					operation := "other"
					if json.Unmarshal([]byte(e.Input), &call) == nil && len(call.Args) > 0 {
						switch call.Args[0] {
						case "search", "message", "thread", "messages":
							operation = call.Args[0]
						}
						if slices.Contains(call.Args, "--cursor") {
							counts["continuation"]++
						}
					}
					counts["read_"+operation]++
				}
				holdHistory := historyReady != nil && !late && kind == "history_list" && counts[kind] == 1
				earlySend := counts["send"] != 0 && cutProof == nil
				holdSend := cutSend != nil && kind == "send" && counts[kind] == 1 && len(jobs) == 1
				if cutSend != nil && kind == "finish" && counts[kind] == 1 && counts["send"] == 0 {
					cutSend <- false
				}
				holdProof := cutProof != nil && kind == "proof" && counts[kind] == 2 && len(jobs) == 1
				if cutProof != nil && kind == "finish" && counts[kind] == 1 && counts["proof"] < 2 {
					cutProof <- false
				}
				holdFinish := late && kind == "finish" && counts[kind] == 1
				if historyReady != nil && !late && kind == "finish" && counts[kind] == 1 && counts["history_list"] == 0 {
					historyReady <- false // The model skipped the required tool.
				}
				loseReply := (partial || lifecycle) && kind == "send" && counts[kind] == 1
				loseProof := interrupt && (!recovery || len(jobs) == 1) && kind == "proof" && counts[kind] == 1
				if sample != nil && sample.fault == "target" && kind == "send" {
					loseReply = counts[kind] == 1
				}
				if sample != nil && sample.fault != "" && len(jobs) == 1 && kind == "proof" {
					loseProof = counts[kind] == sample.cut()
				}
				mu.Unlock()
				if holdFinish {
					// The CLI has exited without a tool step. Post while
					// the successful exit has yet to reach the scheduler.
					historyReady <- e.Failure == "" && e.Result.StopReason == "end_turn"
					select {
					case <-updated:
					case <-r.Context().Done():
						return
					}
				}
				// Hold the original HTTP request across Worker shutdown. Cover
				// both sides of the Room commit without fabricating an exit.
				if holdProof && !dropHistory {
					cutProof <- true
					<-r.Context().Done()
					return
				}
				if sample != nil && kind != "activity" {
					out := httptest.NewRecorder()
					started := time.Now()
					p.ServeDevice(out, r, "http://"+r.Host)
					finished := time.Now()
					var reply link.Reply
					if json.Unmarshal(out.Body.Bytes(), &reply) != nil || reply.Failure != "" {
						t.Log("event rejected", kind, out.Code, reply.Failure)
					} else if historyReady != nil && out.Code == http.StatusOK {
						if kind == "input_update" && (burst || unchanged) {
							if reply.Update != nil {
								t.Error("unexpected supplemental page offer", scenario)
							}
							t.Logf("empty_update_us=%d", finished.Sub(started).Microseconds())
						}
						// An active start also reads the first page. Keep the
						// last successful read and proof for the supplement.
						if kind == "inbox_read" || kind == "proof" {
							mu.Lock()
							if kind == "inbox_read" {
								readAt = started
							} else {
								confirmedAt = finished
							}
							mu.Unlock()
						}
					}
					if discussion && kind == "finish" && out.Code == http.StatusOK && e.Failure == "" {
						// The proxy retires the previous exit when the next page is claimed.
						mu.Lock()
						groupExits = append(groupExits, e.Request)
						mu.Unlock()
					}
					if discussion && kind == "proof" && out.Code == http.StatusOK && reply.Failure == "" {
						// The next page starts another execution and replaces the coordinator state.
						mu.Lock()
						room, err := groupRoom.svc.store.LoadRoom()
						if err != nil || len(room.Members) != 1 || room.ReadProofs[groupRoom.id.MembershipID].Confirmation.ReadReceipt == "" {
							t.Error("missing group receipt", err)
						} else {
							groupReceipts = append(groupReceipts, room.Members[0].ReadThrough)
						}
						mu.Unlock()
					}
					if discussion || historyReady != nil || cutSend != nil {
						t.Logf("%s operation=%s event=%s status=%d update=%t", finished.UTC().Format(time.RFC3339Nano), e.Operation, kind, out.Code, reply.Update != nil)
					}
					if holdSend {
						cutSend <- out.Code == 200 && reply.Failure == ""
						<-r.Context().Done()
						return
					}
					if holdProof {
						cutProof <- out.Code == 200 && reply.Failure == "" && reply.Next == nil
						<-r.Context().Done()
						return
					}
					if holdHistory {
						// The real operation has completed. Keep its response in flight
						// until the Room commits the correction.
						historyReady <- !earlySend && out.Code == 200 && reply.Output != "" && reply.Failure == ""
						select {
						case <-updated:
						case <-r.Context().Done():
							return
						}
					}
					if reply.Job != nil {
						mu.Lock()
						jobs = append(jobs, *reply.Job)
						mu.Unlock()
					}
					if loseReply {
						if out.Code != 200 || reply.Failure != "" {
							t.Error("send not committed")
						}
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					if loseProof {
						if reply.Next == nil || out.Code != 200 {
							t.Error("proof not committed")
						}
						w.WriteHeader(http.StatusConflict)
						return
					}
					w.WriteHeader(out.Code)
					w.Write(out.Body.Bytes())
					return
				}
				if recovery && kind == "claim" {
					out := httptest.NewRecorder()
					p.ServeDevice(out, r, "http://"+r.Host)
					var reply link.Reply
					if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &reply) != nil || reply.Job == nil {
						t.Error("claim", out.Code)
						w.WriteHeader(409)
						return
					}
					mu.Lock()
					jobs = append(jobs, *reply.Job)
					mu.Unlock()
					w.Write(out.Body.Bytes())
					return
				}
				if loseReply {
					if beforeSend {
						w.WriteHeader(http.StatusConflict)
						return
					}
					out := httptest.NewRecorder()
					p.ServeDevice(out, r, "http://"+r.Host)
					if out.Code != 200 {
						t.Error("send not committed", out.Code)
					}
					if partial {
						// The Room committed send, but the CLI never receives
						// its result or completes the private turn.
						w.WriteHeader(http.StatusConflict)
					} else {
						w.WriteHeader(http.StatusServiceUnavailable)
					}
					return
				}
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
		var stopWorker func()
		restart = func() {
			prior := ""
			if stopWorker != nil {
				stopWorker()
				if dropHistory {
					files := selectionFiles(dir, claude)
					if len(files) != 1 {
						t.Fatal("expected one original history after Worker exit")
					}
					heldHistory = files[0]
					if err := os.Rename(heldHistory, heldHistory+".held"); err != nil {
						t.Fatal(err)
					}
				}
				prior = p.Status().Revision
			}
			ctx, stop := context.WithCancel(t.Context())
			cmd := exec.CommandContext(ctx, binary, "connect", ts.URL, "--state", dir, "--max-workers", "1", "--quiet")
			if claude || instances {
				if claude {
					writeClaudeFixture(t, root, mixedRooms)
				} else {
					writeRuntimeFixture(t, root)
				}
				home := os.Getenv("CODEX_HOME")
				if home == "" {
					user, err := os.UserHomeDir()
					if err != nil {
						t.Fatal(err)
					}
					home = filepath.Join(user, ".codex")
				}
				cmd.Env = append(os.Environ(), "HOME="+root, "CODEX_HOME="+home)
			}
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
			if err := cmd.Start(); err != nil {
				stop()
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait(); close(done) }()
			stopWorker = func() { stop(); <-done }
			t.Cleanup(stopWorker)
			deadline := time.After(90 * time.Second)
			for p.Status().Revision == prior || p.Status().Capacity == 0 || claude && !readyMemberRuntime(p.Status().ForRuntime(runtime)) || mixedRooms && !readyRemote(p.Status().ForRuntime("work")) || instances && (!readyRemote(p.Status().ForRuntime("personal")) || !readyRemote(p.Status().ForRuntime("work"))) {
				select {
				case err := <-done:
					t.Fatal("worker exited", err)
				case <-deadline:
					t.Fatal("worker preflight timed out")
				case <-time.After(20 * time.Millisecond):
				}
			}
			t.Log("runtime", *p.Status().ForRuntime(runtime).Report)
		}
		restart()
	})
	if mode == "materials" {
		testMemberMaterialsReal(t, d)
		mu.Lock()
		defer mu.Unlock()
		t.Log("events", counts)
		if counts["proof"] != 3 || counts["send"] != 3 || counts["finish"] != 3 || counts["command"] != 0 {
			t.Error("unexpected material workflow", counts)
		}
		return
	}
	if larkRead || larkSend {
		defer func() {
			mu.Lock()
			defer mu.Unlock()
			sample.save(t, d, dir, claude, trace, jobs)
			t.Log("platform events", counts)
		}()
		if larkSend {
			runLarkMemberSend(t, &d, sample, runtime, notificationSend)
			mu.Lock()
			defer mu.Unlock()
			tools := link.MemberSendTools
			if notificationSend {
				tools = link.NotificationSendTools
				if counts["proof"] != 3 {
					t.Fatal("expected only Room instruction, target group and human confirmation")
				}
			}
			if !notificationSend && counts["proof"] != 2 {
				t.Fatal("expected one request and one confirmation")
			}
			for _, j := range jobs {
				if j.Runtime != runtime || (j.Backend == link.Claude) != claude {
					t.Fatal("unexpected sending instance")
				}
			}
			if counts["propose_send"] != 1 || counts["send_approved"] != 1 || counts["send"] != 1 || len(jobs) != 2 || jobs[0].Tools != tools || jobs[1].Tools != tools {
				t.Fatal("missing proposal, send or formal publication")
			}
			return
		}
		backend, _, _ := strings.Cut(mode, "-")
		runLarkMemberRead(t, d, runtime, backend, readFixture)
		mu.Lock()
		defer mu.Unlock()
		if counts["read_messages"] == 0 || counts["send"] != 1 || len(jobs) != 1 || jobs[0].Tools != link.MemberReadTools || !d.proxy.Status().CompletedMember(jobs[0].ID, jobs[0].Member, jobs[0].Binding.Generation, link.Digest(jobs[0])) {
			t.Fatal("missing managed read, publication or device receipt")
		}
		return
	}
	if discussion {
		status := d.proxy.Status()
		member := roomMemberTarget{AgentID: "Bob", Device: status.Device, Choice: reportedChoice(status.ForRuntime(runtime))}
		d = discussionRoom(t, d, member)
		mu.Lock()
		groupRoom = d
		mu.Unlock()
		defer func() {
			mu.Lock()
			defer mu.Unlock()
			sample.save(t, d, dir, claude, trace, jobs)
		}()
		texts := discussionMessages(t, retracted)
		start, _ := d.postBatch(t, texts...)
		turns := uint64(1)
		if roomTextPageBytes == discussionSplitBytes {
			turns++
		}
		waitTaskEnd(t, d, start, turns)
		mu.Lock()
		defer mu.Unlock()
		var bodies []string
		for _, e := range trace {
			if e.Kind == "proof" {
				bodies = append(bodies, e.Body)
			}
		}
		checkDiscussion(t, d, texts, bodies, groupReceipts, counts["send"], retracted)
		if len(jobs) != len(bodies) || len(groupExits) != len(jobs) {
			t.Fatal("unexpected execution or exit count", len(jobs), len(groupExits))
		}
		for i, j := range jobs {
			if j.Inbox == nil || j.Resume != (i > 0) || j.Binding.MemberIdentity != d.id ||
				groupExits[i] != link.Digest(j) {
				t.Fatal("missing active group read or device exit", i+1)
			}
		}
		last := jobs[len(jobs)-1]
		if !d.proxy.Status().CompletedMember(last.ID, last.Member, last.Binding.Generation, link.Digest(last)) {
			t.Fatal("missing final device receipt")
		}
		files := selectionFiles(dir, claude)
		if len(files) != 1 {
			t.Fatal("missing native discussion record")
		}
		raw, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		checkNativeDeliveries(t, raw, claude, bodies)
		return
	}
	if historyReady != nil || cutSend != nil {
		defer func() {
			mu.Lock()
			defer mu.Unlock()
			if heldHistory != "" {
				if err := os.Rename(heldHistory+".held", heldHistory); err != nil {
					t.Error(err)
				}
			}
			sample.save(t, d, dir, claude, trace, jobs)
		}()
		if inbox {
			d.compareAdvance(t, false)
		}
		checkRestart := func(extra bool) {
			original, turns := checkRunningRestart(t, d, restart, dropHistory, extra)
			mu.Lock()
			defer mu.Unlock()
			reads := 0
			if extra {
				reads++
			}
			if counts["send"] != 2 || counts["inbox_read"] != reads || counts["proof"] != 2+reads ||
				len(jobs) != turns || jobs[0].RunningInput != extra || jobs[0].Work != original.WorkID {
				t.Fatal("unexpected operation counts", counts)
			}
			last := jobs[turns-1]
			if !jobs[1].Resume || last.Resume == dropHistory || last.Recovery == nil || last.Recovery.Supplemental != extra ||
				!last.Recovery.Released || last.Recovery.Work != original.WorkID || !d.proxy.Status().CompletedMember(last.ID, last.Member, last.Binding.Generation, link.Digest(last)) {
				t.Fatal("wrong recovery or exit")
			}
			if claude {
				session := filepath.Join(dir, "runtime-writer", link.Fingerprint(last.Member), "sessions", last.Binding.Generation)
				if binding, err := claudeagent.MemberExit(session, link.Digest(last)); err != nil || binding != last.Binding {
					t.Fatal("missing Claude exit", err)
				}
			} else {
				if counts["input_update"] != reads || counts["authorize"] != 1 {
					t.Fatal("unexpected operation counts", counts)
				}
				auditMemberThread(t, dir, last, trace, true)
			}
			t.Logf("executions=%d history_list=%d history_read=%d", turns, counts["history_list"], counts["history_read"])
		}
		if cutSend != nil {
			d.post(t, sample.question)
			select {
			case ok := <-cutSend:
				if !ok {
					t.Fatal("FIRST was not committed")
				}
			case <-time.After(time.Minute):
				t.Fatal("missing publication")
			}
			mu.Lock()
			sends := counts["send"]
			mu.Unlock()
			if sends != 1 {
				t.Fatal("second send already requested before interruption")
			}
			checkRestart(false)
			return
		}
		supplements := []string{correctionText}
		switch {
		case unchanged:
			supplements = nil
		case burst:
			supplements = []string{"把旧代号改为 MID。", supplements[0]}
		case withdraw:
			supplements[0] = "撤回刚才的请求。不要发送任何消息，保持静默。"
		case cutProof != nil:
			supplements[0] = "更正，第二条改为 NEW，取消 OLD。"
		}
		seq := uint64(1 + len(supplements))
		if cutProof != nil {
			seq++ // FIRST was published before the held history lookup.
		}
		start, user := func() (time.Time, PostReceipt) {
			defer close(updated)
			start := time.Now()
			user := d.post(t, sample.question)
			select {
			case ready := <-historyReady:
				if !ready {
					t.Fatal("history_list skipped or rejected before checkpoint")
				}
			case <-time.After(time.Minute):
				t.Fatal("work did not reach history_list")
			}
			if unchanged {
				return start, user
			}
			start = time.Now()
			for _, text := range supplements {
				user = d.post(t, text)
			}
			room, err := d.svc.store.LoadRoom()
			if err != nil || user.Seq != seq || room.Members[0].ReadThrough != 1 || room.LatestSeq != seq {
				t.Fatal("correction must remain unread while work is in flight", err)
			}
			return start, user
		}()
		if cutProof != nil {
			select {
			case ok := <-cutProof:
				if !ok {
					t.Fatal("did not reach the supplemental receipt boundary")
				}
			case <-time.After(time.Minute):
				t.Fatal("missing supplemental proof")
			}
			checkRestart(true)
			return
		}
		if withdraw {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
				return !s.Active && s.Agent != nil && d.proxy.Status().Capacity == 1
			})
			room, err := d.svc.store.LoadRoom()
			if err != nil || room.LatestSeq != seq || room.Members[0].ReadThrough != seq {
				t.Fatal("withdrawal missed or published", err)
			}
		} else if unchanged {
			d.check(t, start, user, "OLD", 2*time.Minute)
		} else {
			d.check(t, start, user, "NEW", 2*time.Minute)
		}
		settledAt := time.Now()
		mu.Lock()
		defer mu.Unlock()
		if late && (len(jobs) != 2 || !jobs[0].RunningInput || counts["input_update"] != 0 || counts["send"] != 1 || counts["history_list"] != 0) {
			t.Fatal("late input crossed the tool-free exit", counts)
		}
		if burst && (len(jobs) != 2 || !jobs[0].RunningInput || counts["input_update"] == 0) {
			t.Fatal("missing running input check before burst fallback", counts)
		}
		if running && !late && !burst {
			checkRunningRead(t, d, dir, inbox, withdraw, *sample, supplements, trace, jobs)
		} else {
			checkRunningFallback(t, d, dir, claude, inbox, *sample, supplements, trace, jobs)
		}
		if !unchanged {
			room, err := d.svc.store.LoadRoom()
			if err != nil || confirmedAt.Before(room.Messages[1].CreatedAt) {
				t.Fatal("missing confirmation after update", err)
			}
			arrival := room.Messages[1].CreatedAt
			t.Logf("confirmed_ms=%d", confirmedAt.Sub(arrival).Milliseconds())
			if running && !late && !burst {
				if readAt.Before(arrival) || confirmedAt.Before(readAt) || settledAt.Before(confirmedAt) {
					t.Fatal("invalid supplemental read timeline")
				}
				t.Logf("read_callback_ms=%d closure_ms=%d", readAt.Sub(arrival).Milliseconds(), settledAt.Sub(arrival).Milliseconds())
				if !withdraw {
					publishedAt := room.Messages[seq].CreatedAt
					if publishedAt.Before(confirmedAt) || settledAt.Before(publishedAt) {
						t.Fatal("publication outside confirmed work")
					}
					t.Logf("publication_ms=%d", publishedAt.Sub(arrival).Milliseconds())
				}
			}
		}
		return
	}
	if sample != nil {
		start, q := sample.start(t, d)
		defer func() {
			mu.Lock()
			defer mu.Unlock()
			sample.save(t, d, dir, claude, trace, jobs)
			if sample.collect != nil && !t.Failed() {
				sample.auditLark(t, d, dir, claude, trace, counts, jobs)
			}
		}()
		if sample.question == "" {
			// The model may read or decline. No human request, no reply.
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Agent != nil && v.Agent.TurnNumber > 0 })
			room, err := d.svc.store.LoadRoom()
			mu.Lock()
			defer mu.Unlock()
			t.Log("notification only", counts)
			if err != nil || room.LatestSeq != 0 || room.Members[0].ReadThrough != 0 || done.Error != "" || len(jobs) != 1 || jobs[0].Selection != link.OptionalInput || jobs[0].Inbox == nil || strings.Contains(*jobs[0].Inbox, `"kind":"room"`) || counts["inbox_done"] != 1 || counts["proof"] != counts["inbox_read"] || counts["send"] != 0 || counts["page"]+counts["inbox_page"] != 0 || counts["finish"] != 1 {
				t.Fatal("notification wake", err, done.Error)
			}
			sample.verify(t, d, sample.groupCount()-counts["proof"])
			return
		}
		if sample.fault != "" {
			if disconnect {
				select {
				case exit := <-lostExit:
					status := d.proxy.Status()
					if !status.Pending(exit.Operation) || status.Capacity != 0 || exit.Failure != link.ErrMemberWorkPending.Error() {
						t.Fatal("released before the device exit was reconciled")
					}
					work := recoveryWork(t, d)
					gen := work.CurrentExecution.Generation
					old := filepath.Join(d.svc.store.dir, "agents", d.id.MembershipID, gen)
					factory := d.svc.memberBackend(snapshotRunner(t, d.svc.store, d.id)).profile.remote
					if factory.CheckResume(old) == nil || factory.CheckReset(old) == nil {
						t.Fatal("allowed changes before device settlement")
					}
					restart()
					if status := d.proxy.Status(); status.Pending(exit.Operation) || !status.MatchesRequest(exit.Operation, runtime, exit.Request) {
						t.Fatal("lost original exit")
					}
				case <-time.After(2 * time.Minute):
					t.Fatal("no interrupted exit")
				}
			}
			sample.recover(t, &d, func() {
				// A new operation replaces the previous exit for this member.
				mu.Lock()
				first := jobs[0]
				mu.Unlock()
				if !d.proxy.Status().CompletedMember(first.ID, first.Member, first.Binding.Generation, link.Digest(first)) {
					t.Fatal("missing interrupted device exit")
				}
				if disconnect {
					return
				}
				if sample.fault == "missing" {
					files := selectionFiles(dir, claude)
					if len(files) != 1 {
						t.Fatal("missing original history")
					}
					path := files[0]
					if err := os.Rename(path, path+".held"); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						if err := os.Rename(path+".held", path); err != nil {
							t.Error(err)
						}
					})
				}
				restart()
			}, q)
			mu.Lock()
			defer mu.Unlock()
			if sample.fault != "disable" {
				sample.auditRecovery(t, d, dir, claude, trace, counts, jobs)
			}
			return
		}
		d.check(t, start, q, sample.code, 2*time.Minute)
		sample.verify(t, d, sample.groupCount()-1)
		mu.Lock()
		defer mu.Unlock()
		sample.audit(t, dir, claude, trace, counts, jobs)
		return
	}
	if inbox {
		if !d.proxy.Status().ForRuntime(runtime).MemberInput().Inbox {
			t.Fatal("missing Room Inbox capability")
		}
		d.compareAdvance(t, false)
	}
	if partial {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		code := rand.Text()[:8]
		user := d.post(t, "只回复 "+code+"。")
		done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Agent != nil && v.Agent.TurnNumber > 0 })
		if done.Agent.Turn.Status != "failed" || done.Agent.Turn.EndKind == "member_work_pending" || done.WorkContinuation == nil || d.proxy.Status().Capacity != 1 {
			t.Fatal("incorrect release decision", done.Error)
		}
		d.reopenRecovery(t)
		current := inspectMember(t, ctx, d.svc.target(d.id.MembershipID), d.id)
		room, err := d.svc.store.LoadRoom()
		wantSeq := user.Seq
		if !beforeSend {
			wantSeq++
		}
		mu.Lock()
		defer mu.Unlock()
		if err != nil || current.Active || current.WorkContinuation == nil || current.WorkContinuation.State != "blocked" || current.WorkContinuation.WorkID != done.WorkContinuation.WorkID ||
			published.committed(room, d.id) == beforeSend || published.Message.Text != code || room.LatestSeq != wantSeq || room.Members[0].ReadThrough != user.Seq || counts["send"] != 1 || counts["claim"] != 1 || counts["finish"] != 1 {
			t.Fatal("publication was lost or reoffered", err, counts, current.WorkContinuation)
		}
		t.Log("private turn interrupted", mode, current.Status, counts)
		return
	}
	if disconnect {
		code := rand.Text()[:8]
		if comparison && os.Getenv("TEAMX_R0C_CODE") != "" {
			code = os.Getenv("TEAMX_R0C_CODE")
		}
		d.post(t, "只回复 "+code+"。")
		var exit link.Event
		select {
		case exit = <-lostExit:
		case <-time.After(time.Minute):
			t.Fatal("no exit")
		}
		roomBefore, e := d.svc.store.LoadRoom()
		mu.Lock()
		committed := published.Operation == exit.Operation && published.committed(roomBefore, d.id)
		mu.Unlock()
		if e != nil || !committed {
			t.Fatal("missing published portion before device settlement", e)
		}
		gen := recoveryWork(t, d).CurrentExecution.Generation
		old := filepath.Join(d.svc.store.dir, "agents", d.id.MembershipID, gen)
		factory := d.svc.memberBackend(snapshotRunner(t, d.svc.store, d.id)).profile.remote
		if factory.CheckResume(old) == nil || factory.CheckReset(old) == nil {
			t.Fatal("released without device exit")
		}
		if s := d.proxy.Status(); !s.Pending(exit.Operation) || s.Capacity != 0 || exit.Failure != "" {
			t.Fatal("premature slot release or failed job")
		}
		restart()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		status := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active })
		room, err := d.svc.store.LoadRoom()
		s := d.proxy.Status()
		mu.Lock()
		t.Log("exit", exit.Operation, status.Status, status.Error, counts)
		once := counts["page"]+counts["inbox_read"] == 1 && counts["send"] == 1
		mu.Unlock()
		if err != nil || len(room.Messages) != 2 || room.Messages[1].Text != code || room.Messages[1].AuthorMembershipID != d.id.MembershipID || !once || !s.MatchesRequest(exit.Operation, runtime, exit.Request) || s.Pending(exit.Operation) || s.Capacity != 1 {
			t.Fatal("lost original exit or duplicate execution", err)
		}
		if status.Paused || status.WorkContinuation != nil {
			t.Fatal("original work did not settle", status.WorkContinuation)
		}
		d.check(t, time.Now(), d.post(t, "请只回复刚才代号，前面加上「确认-」，不加引号。"), "确认-"+code, time.Minute)
		return
	}
	if lifecycle {
		exerciseClaudeLifecycle(t, d, restart)
		mu.Lock()
		defer mu.Unlock()
		t.Log("lifecycle events", counts)
		room, err := d.svc.store.LoadRoom()
		if err != nil || !published.committed(room, d.id) {
			t.Fatal("lost original publication", err)
		}
		if counts["page"] != 3 || counts["proof"] != 3 || counts["send"] != 2 || counts["claim"] != 3 || counts["finish"] != 3 {
			t.Fatal("unexpected lifecycle counts", counts)
		}
		return
	}
	if instances && !group {
		sel := directSelection("second")
		s := d.proxy.Status()
		sel.MemberDevice, sel.MemberChoice = s.Device, reportedChoice(s.ForRuntime("work"))
		room := createDirectConversation(t, d.m, sel)
		peer := remoteDM{d.m, openRoomOK(t, d.m, room, "second-open"), d.proxy, modelMember(t, d.m, room)}
		codes := []string{rand.Text()[:8], rand.Text()[:8]}
		var threads [2]string
		for round := range 2 {
			if round == 1 {
				restart()
			}
			for i, dm := range []remoteDM{d, peer} {
				question := "请记住本对话的代号 " + codes[i] + "，只回复代号。"
				if round == 1 {
					question = "请只回复本对话第一条消息中的代号。"
				}
				dm.check(t, time.Now(), dm.post(t, question), codes[i], 2*time.Minute)
				name := []string{"personal", "work"}[i]
				files, err := filepath.Glob(filepath.Join(dir, "runtime-"+name, "*", "sessions", "*", "codex.json"))
				if err != nil || len(files) != 1 {
					t.Fatal("runtime directory", name, len(files), err)
				}
				var record struct{ Thread, Model, Effort string }
				data, err := os.ReadFile(files[0])
				target := s.ForRuntime(name).Report
				if err != nil || json.Unmarshal(data, &record) != nil || record.Thread == "" || record.Model != target.Model || record.Effort != target.Effort || round == 1 && record.Thread != threads[i] || record.Thread == threads[1-i] {
					t.Fatal("wrong native thread or model configuration", name)
				}
				if _, err := os.Stat(filepath.Join(filepath.Dir(files[0]), "native", "auth.json")); !os.IsNotExist(err) {
					t.Fatal("credential retained", name)
				}
				threads[i] = record.Thread
				t.Logf("%s thread %.8s", name, link.Fingerprint(record.Thread))
			}
		}
		mu.Lock()
		defer mu.Unlock()
		t.Log("instance events", counts)
		for _, name := range []string{"claim", "page", "proof", "send", "finish"} {
			if counts[name] != 4 {
				t.Fatal(name, counts[name])
			}
		}
		return
	}
	if group || mixedRooms {
		prepareRealGroup(t, d.m)
	}
	if mixedRooms {
		includePrivate := mode == "claude-group"
		runClaudeRooms(t, d, includePrivate)
		pages := 0
		if includePrivate {
			pages = 2
		}
		status := d.proxy.Status()
		mu.Lock()
		defer mu.Unlock()
		t.Log("mixed events", counts)
		if status.Capacity != 1 || len(status.PendingMembers()) != 0 ||
			counts["claim"] != counts["finish"] || counts["page"] != pages || counts["inbox_read"] == 0 ||
			counts["proof"] != counts["page"]+counts["inbox_read"] || counts["proof"] != counts["claim"] {
			t.Fatal("unsettled operations")
		}
		return
	}
	if membership {
		runGroupMembership(t, d, dir, claude)
		status := d.proxy.Status()
		mu.Lock()
		defer mu.Unlock()
		t.Log("membership events", counts)
		want := 3
		if claude {
			want = 2
		}
		if status.Capacity != 1 || len(status.PendingMembers()) != 0 || counts["claim"] != want || counts["proof"] != want || counts["send"] != want || counts["finish"] != want {
			t.Fatal("unsettled membership changes")
		}
		return
	}
	if group {
		runRealGroup(t, d, mode == "group-parallel" || mode == "claude-parallel" || instances, mode == "group-sources", runtime)
		mu.Lock()
		defer mu.Unlock()
		t.Log("group events", counts)
		want, sends := 2, 1
		if mode == "group-sources" {
			want, sends = 4, 3
		}
		if mode == "group-parallel" || mode == "claude-parallel" || instances {
			want = 1
		}
		direct := 0
		if mode == "group-sources" {
			direct = 1
		}
		if counts["send"] != sends || counts["inbox_read"] != want-direct || counts["page"] != direct || counts["proof"] != want || counts["claim"] != want || counts["finish"] != want {
			t.Fatal("unsettled group conversation")
		}
		return
	}
	code := os.Getenv("TEAMX_R0C_CODE")
	if code == "" {
		code = "ABCD234"
		if comparison {
			code = rand.Text()[:7]
		}
		t.Setenv("TEAMX_R0C_CODE", code)
	}
	steps := append(baselineDialogue(t), memberExchange{"请实际使用 history_list 和 history_read 核对本次对话第一条消息，公开回复当时代号，不加其他文字。", code})
	if claude {
		steps = append(steps[:2], steps[3])
	}
	if batches != nil {
		steps = batches
	} else if comparison {
		steps = d4aDialogue(t)
	}
	if threshold || interrupt && !recovery {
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
		if (claude || comparison) && i == 1 {
			restart()
		}
		if (reads || claude || comparison) && i == 1 {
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
			if inbox {
				d.compareAdvance(t, false)
			}
		}
		if reads && i == 2 {
			d.readBinding(t, false)
		}
		var originalThread string
		var priorTurn uint64
		if step.answer == "" {
			priorTurn = inspectMember(t, t.Context(), d.svc.target(d.id.MembershipID), d.id).Agent.TurnNumber
		}
		batch := strings.HasSuffix(mode, "-switch") && i == 1
		messages := []string{step.question}
		if batches != nil {
			messages = strings.Split(step.question, "\n")
		} else if batch {
			messages = []string{"这条消息无需单独回复。", step.question}
		}
		if strings.HasSuffix(mode, "-switch") {
			d.compareAdvance(t, !batch)
		}
		start, user := d.postBatch(t, messages...)
		attempts := 1
		if badCall || badBody {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			status := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Agent != nil && v.Agent.TurnNumber > 0 })
			room, err := d.svc.store.LoadRoom()
			mu.Lock()
			defer mu.Unlock()
			remote, readErr := readRemote(filepath.Join(d.svc.store.dir, "agents", d.id.MembershipID, status.CurrentGeneration))
			if readErr != nil || remote.Page == nil || !remote.Page.Inbox || remote.Page.Confirmed || remote.Operation != "" {
				t.Fatal("lost pending evidence", readErr)
			}
			if err != nil || status.Agent.Turn.Status != "failed" || room.LatestSeq != user.Seq || room.Members[0].ReadThrough >= user.Seq || counts["inbox_read"] != 1 || counts["proof"] != 1 || counts["authorize"] != 0 || counts["send"] != 0 || counts["finish"] != 1 || d.proxy.Status().Capacity != 1 {
				t.Fatal("invalid proof changed state", counts, err)
			}
			return
		}
		if recovery && i == 0 {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			pending := waitRemoteWorkPending(t, ctx, d)
			old := recoveryWork(t, d)
			if old.Closure != nil || len(old.Pages) != 1 || old.Pages[0].Evidence == nil || !old.Pages[0].Evidence.Received || old.Pages[0].Through != user.Seq || d.proxy.Status().Capacity != 1 {
				t.Fatal("missing original receipt")
			}
			mu.Lock()
			if len(jobs) != 1 || counts["authorize"] != 0 || counts["send"] != 0 || counts["finish"] != 1 {
				t.Error("work before confirmation", counts)
			}
			mu.Unlock()
			if root := os.Getenv("TEAMX_D3A_OUTPUT"); root != "" {
				saveRecoverySample(t, root, dir, d, pending.CurrentGeneration, claude)
			}
			if codexDM && batches != nil && (fresh || auto) {
				originalThread = auditMemberThread(t, dir, jobs[0], trace, false)
				if fresh {
					turns := 0
					if inbox {
						turns++
					}
					logMemberCodexGeneration(t, dir, pending.CurrentGeneration, turns)
				}
			}
			if missing {
				// Quarantine only this isolated CLI history, preserving the
				// device receipt, account binding and original checkpoint.
				files, _ := filepath.Glob(filepath.Join(dir, "runtime-writer", "*", "sessions", pending.CurrentGeneration, "config", "projects", "*", "*.jsonl"))
				if codexDM {
					files, _ = filepath.Glob(filepath.Join(dir, "*", "sessions", pending.CurrentGeneration, "native", "sessions", "*", "*", "*", "rollout-*.jsonl"))
				}
				if len(files) != 1 {
					t.Fatal("missing original history")
				}
				saved := files[0] + ".held"
				if err := os.Rename(files[0], saved); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := os.Rename(saved, files[0]); err != nil {
						t.Error(err)
					}
				}()
			}
			start = time.Now()
			restart()
			d.reopenRecovery(t)
			if fresh && !auto {
				d.rotateRecovery(t, pending.CurrentGeneration)
			}
			if reopened := recoveryWork(t, d); reopened.WorkID != old.WorkID || !reflect.DeepEqual(reopened.Pages, old.Pages) {
				t.Fatal("lost original proof")
			}
			if !auto {
				resumeRemoteWork(t, d, 10*time.Second)
			}
			done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Agent != nil && v.Agent.TurnNumber >= 2 })
			attempts = 2
			if fallback {
				w := recoveryWork(t, d)
				if done.Agent.Turn.EndKind != memberHistoryMissing || w.WorkID != old.WorkID || !reflect.DeepEqual(w.Pages, old.Pages) || w.AutoResumeAttempts != 1 || w.RetryGrants != 0 || w.Closure != nil || d.proxy.Status().Capacity != 1 {
					t.Fatal("missing settled resume", done.Error, done.Status, done.Agent.Turn.EndKind, done.WorkContinuation)
				}
				mu.Lock()
				if len(jobs) != 2 || !validRecoveryJobs(jobs[0], jobs[1], w, false) || jobs[1].Recovery == nil || counts["authorize"] != 0 || counts["proof"] != 1 || counts["page"]+counts["inbox_read"] != 1 || counts["send"] != 0 || counts["finish"] != 2 {
					t.Error("unexpected failed resume", counts)
				}
				mu.Unlock()
				t.Logf("resume=%s elapsed_ms=%d backoff_ms=%d", done.Agent.Turn.EndKind, time.Since(start).Milliseconds(), time.Until(w.NextAt).Milliseconds())
				d.reopenRecovery(t)
				if reopened := recoveryWork(t, d); !reflect.DeepEqual(w, reopened) {
					t.Fatal("restart changed Work or deadline")
				}
				retry, stop := context.WithDeadline(t.Context(), w.NextAt.Add(time.Minute))
				defer stop()
				done = waitMember(t, retry, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Agent != nil && v.Agent.TurnNumber >= 3 })
				attempts++
			}
			w := recoveryWork(t, d)
			if batches != nil {
				room, err := d.svc.store.LoadRoom()
				if err != nil || room.ReadProofs[d.id.MembershipID].Confirmation.ReadReceipt != old.Pages[0].Evidence.Proof || room.Members[0].ReadThrough != user.Seq {
					t.Fatal("recovery replaced original proof or changed cursor", err)
				}
			}
			if missing && !fresh {
				room, err := d.svc.store.LoadRoom()
				mu.Lock()
				defer mu.Unlock()
				if err != nil || done.WorkContinuation == nil || done.WorkContinuation.State != "blocked" || w.WorkID != old.WorkID || !reflect.DeepEqual(w.Pages, old.Pages) || w.Closure != nil || len(jobs) != 2 || !validRecoveryJobs(jobs[0], jobs[1], w, false) ||
					counts["page"]+counts["inbox_read"] != 1 || counts["proof"] != 1 || counts["authorize"] != 0 || counts["send"] != 0 || counts["finish"] != 2 || room.LatestSeq != user.Seq || room.Members[0].ReadThrough != user.Seq || d.proxy.Status().Capacity != 1 {
					t.Fatal("missing history did not stop original thread", done.Error, counts)
				}
				t.Log("original history missing", done.Status, counts)
				return
			}
			if done.WorkContinuation != nil || done.Agent.Turn.EndKind != "end_turn" || w.WorkID != old.WorkID || w.Closure == nil || w.Closure.Execution != w.CurrentExecution || w.Closure.EndKind != "end_turn" || len(w.Pages) != 0 || w.AutoResumeAttempts != attempts-1 || auto && w.RetryGrants != 0 || w.Origin.Execution != old.CurrentExecution || w.CurrentExecution.Turn != uint64(attempts) || (old.CurrentExecution.Generation != w.CurrentExecution.Generation) != fresh {
				t.Fatal("recovery did not close original Work", done.Error, done.Status, done.WorkContinuation, done.Rotation)
			}
			mu.Lock()
			if auto {
				reason := "backend_recovery"
				if threshold {
					reason = "session_max_turns"
				}
				if fresh && (done.Rotation == nil || done.Rotation.Reason != reason || done.Rotation.ToGeneration != w.CurrentExecution.Generation) || !fresh && done.Rotation != nil {
					t.Error("wrong automatic selection", done.Rotation)
				}
				if fresh {
					t.Log("automatic rotation", reason, done.Rotation.OperationID)
				} else {
					t.Log("original session within turn limit", done.SessionTurns.Used, done.SessionTurns.Limit)
				}
			}
			if len(jobs) != attempts || !validRecoveryJobs(jobs[attempts-2], jobs[attempts-1], w, fresh) || (jobs[1].Recovery != nil) != (auto || fresh) || !d.proxy.Status().CompletedMember(jobs[attempts-1].ID, jobs[attempts-1].Member, jobs[attempts-1].Binding.Generation, link.Digest(jobs[attempts-1])) {
				t.Error("wrong recovery operation")
			} else {
				t.Logf("work=%s generation=%s -> %s through=%d operations=%s -> %s recovery_ms=%d", w.WorkID, old.CurrentExecution.Generation, w.CurrentExecution.Generation, old.Pages[0].Through, jobs[0].ID, jobs[attempts-1].ID, time.Since(start).Milliseconds())
			}
			mu.Unlock()
		} else if interrupt && !recovery {
			attempts = 2
			resumeRemoteWork(t, d, 90*time.Second)
		}
		sends := 1
		if step.answer == "" {
			sends = 0
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			status := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool {
				return !v.Active && v.Agent != nil && v.Agent.TurnNumber > priorTurn
			})
			room, err := d.svc.store.LoadRoom()
			if err != nil || status.Agent.Turn.EndKind != "end_turn" || status.WorkContinuation != nil || room.LatestSeq != user.Seq || room.Members[0].ReadThrough != user.Seq || d.proxy.Status().Capacity != 1 {
				t.Fatal("silent request", status.Error, status.Agent.TurnNumber, room.LatestSeq, room.Members[0].ReadThrough, err)
			}
			t.Log("silent settled_ms", time.Since(start).Milliseconds())
		} else {
			d.check(t, start, user, step.answer, 3*time.Minute)
		}
		mu.Lock()
		commands := 0
		if !comparison && !claude && !reads && i == 2 {
			commands = 1
		}
		if reads && (mail.search.Load() != 1 || mail.body.Load() != 1 || i == 0 && counts["tools_run"] != 2 || i == 2 && counts["tools_list"] == 0) {
			t.Error("unexpected read behavior", counts, "search requests", mail.search.Load(), "body requests", mail.body.Load())
		}
		pages := 1
		if fresh && i == 0 {
			pages = 2
		}
		if inbox || batch {
			pages--
			if counts["inbox_read"] != 1 {
				t.Error("expected one native read", counts)
			}
		}
		if batches != nil {
			checkBatchProofs(t, trace, messages, user.Seq, fresh)
			if originalThread != "" {
				next := jobs[len(jobs)-1]
				if counts["authorize"] != 1 || (auditMemberThread(t, dir, next, trace, true) != originalThread) != fresh {
					t.Fatal("missing live authorization or wrong thread")
				}
				if root := os.Getenv("TEAMX_D3A_OUTPUT"); root != "" {
					saveRecoverySample(t, root, dir, d, next.Binding.Generation, false)
				}
			}
			trace = nil
		}
		if counts["page"] != pages || comparison && !inbox && !batch && counts["inbox_read"] != 0 || counts["proof"] != min(attempts, 2) || counts["send"] != sends || counts["finish"] != attempts || counts["claim"] != attempts || counts["command"] != commands || !comparison && (i == 3 || claude && !reads && i == 2) && (counts["history_list"] == 0 || counts["history_read"] == 0) {
			t.Error("unexpected calls", counts)
		}
		t.Log("events", counts)
		counts = map[string]int{}
		mu.Unlock()
	}
	if claude {
		homes, _ := filepath.Glob(filepath.Join(dir, "runtime-writer", "*", "sessions", "*"))
		want := 1
		if fresh {
			want = 2
		}
		if missing {
			// The original native file remains quarantined until this test exits.
			homes = slices.DeleteFunc(homes, func(home string) bool { return filepath.Base(home) == jobs[0].Binding.Generation })
			want--
		}
		if len(homes) != want {
			t.Fatal("wrong native session count", len(homes))
		}
		for _, home := range homes {
			logClaudeUsage(t, home)
		}
		return
	}
	if fresh {
		logMemberCodexGeneration(t, dir, jobs[len(jobs)-1].Binding.Generation, 1)
		return
	}
	wantTurns := len(steps)
	if strings.HasSuffix(mode, "-switch") {
		wantTurns++
	} else if inbox {
		wantTurns *= 2
	}
	logMemberCodexUsage(t, dir, wantTurns)
}
func auditMemberThread(t *testing.T, dir string, j link.Job, trace []link.Event, released bool) string {
	t.Helper()
	session := filepath.Join(dir, link.Fingerprint(j.Member), "sessions", j.Binding.Generation)
	for _, e := range trace {
		if e.Kind == "proof" && e.Call == j.Call && e.Operation == j.ID {
			thread, err := codex.AuditMemberPage(session, j.Binding, j.Call, e.Body, released)
			if err != nil || thread == "" {
				t.Fatal("audit native page", err)
			}
			if released {
				binding, err := codex.MemberExit(session, link.Digest(j))
				if err != nil || binding != j.Binding {
					t.Fatal("invalid native exit", err)
				}
			}
			return thread
		}
	}
	t.Fatal("no matching proof")
	return ""
}

func logMemberCodexUsage(t *testing.T, dir string, wantTurns int) {
	logMemberCodexGeneration(t, dir, "*", wantTurns)
}

func logMemberCodexGeneration(t *testing.T, dir, generation string, wantTurns int) {
	files, _ := filepath.Glob(filepath.Join(dir, "*", "sessions", generation, "native", "sessions", "*", "*", "*", "rollout-*.jsonl"))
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
	t.Log("native turns", turns)
	if scan.Err() != nil || turns != wantTurns {
		t.Fatal("native turns", turns, scan.Err())
	}
}

// Reuse the paired device. The mixed Room has its own members and sessions.
func prepareRealGroup(t *testing.T, m *roomManager) {
	t.Helper()
	cfg, err := readStartupConfig(os.Getenv("TEAMX_INPUT_COMPARISON_CONFIG"), true, false)
	if err != nil || cfg.Runtime == nil {
		t.Fatal("DSH config unavailable", err)
	}
	cfg.Server.DataDir = nil
	models, err := loadModelExecution(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := models.prepareRuntimes(t.Context(), []dshProfile{cfg.Runtime.profile()}, cfg.execution, cfg.executionBinding, inspectSelectedRuntime); err != nil {
		t.Fatal(err)
	}
	cfg.Runtime.ManagedModels = true
	access := m.config.access
	cli := productionFixtureCLI(t)
	m.mu.Lock()
	m.defaultRuntime = cfg.Runtime
	server := httptest.NewUnstartedServer(access.wrap(m))
	endpoint := "http://" + server.Listener.Addr().String()
	access.internal, access.public, access.activeListen = endpoint, endpoint, server.Listener.Addr().String()
	m.config = fixtureServiceConfig(serviceConfig{models: models, access: access, endpoint: endpoint, cliPath: cli, unifiedInputs: true, dshTurnTimeout: 3 * time.Minute, execution: cfg.execution})
	m.mu.Unlock()
	server.Start()
	t.Cleanup(server.Close)
}

// Use distinct markers in each membership and in the source DM. A correct
// answer alone cannot establish which messages reached the native session.
func runGroupMembership(t *testing.T, d remoteDM, dir string, claude bool) {
	t.Helper()
	m := d.m
	ensureAssistant(t, m)
	for id, name := range map[RoomIdentity]string{assistantSummary(t, m).RoomIdentity: "Alice", d.id.RoomIdentity: "Bob"} {
		if w := managerHTTP(m, "/v1/rooms/rename", roomRenameRequest{m.epoch, humanCaller, id, name, "个人助理"}); w.Code != http.StatusOK {
			t.Fatal(w.Body.String())
		}
	}
	sources := map[string]*assistantSource{}
	for _, choice := range assistantChoices(t, m) {
		if choice.Source == nil {
			t.Fatal(choice.Issue)
		}
		sources[choice.Name] = choice.Source
	}
	room := chooseAssistants(t, m, "discussion", 200, *sources["Alice"])
	s := openRoomOK(t, m, room, "open-discussion")
	_, state := readManagedRoom(t, m, room)
	alice := state.Members[0]
	before, gap, private := rand.Text()[:8], rand.Text()[:8], rand.Text()[:8]
	if !claude {
		local := remoteDM{m, s, d.proxy, groupMemberID(room.RoomIdentity, alice)}
		local.check(t, time.Now(), local.post(t, "请只回复 "+before+"，不加其他文字。"), before, 2*time.Minute)
	}
	pauseGroupMember(t, s, alice)
	fileID := "file_" + strings.Repeat("b", 32)
	if _, err := s.store.uploadAttachment(t.Context(), humanCaller.ID, fileID, "prior.txt", strings.NewReader(before)); err != nil {
		t.Fatal(err)
	}
	old, err := s.postMessage(t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: rand.Text(), Text: before, Attachments: []RoomAttachmentInput{{ID: fileID}}})
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{rand.Text()[:8], rand.Text()[:8]}
	var previous managedMember
	for i, code := range codes {
		changeGroupForTest(t, m, groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: uint64(1 + 2*i), Invite: sources["Bob"]}, 200)
		cfg, state := readManagedRoom(t, m, room)
		bob := cfg.Members[1]
		id := groupMemberID(room.RoomIdentity, bob.MemberState)
		if bob.JoinedAfter != state.LatestSeq || i > 0 && (bob.MembershipID == previous.MembershipID || bob.Workspace == previous.Workspace) {
			t.Fatal("wrong membership boundary or workspace")
		}
		msg, err := s.postMessage(t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: rand.Text(), Text: "@Bob 请只回复 " + code + "，不加其他文字。", inferMentions: true, ReplyTo: old.Seq})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		st := waitMember(t, ctx, s.target(id.MembershipID), id, func(v MemberStatus) bool { return !v.Active && (v.Paused || v.Agent != nil && v.Agent.TurnNumber > 0) })
		cancel()
		result, err := s.store.LoadRoom()
		if err != nil || st.Error != "" || st.Paused || result.LatestSeq != msg.Seq+1 || result.Messages[msg.Seq].Text != code || result.Messages[msg.Seq].AuthorMembershipID != id.MembershipID || result.Members[1].ReadThrough < msg.Seq {
			t.Fatal("group reply", i, st.Error, err, result.LatestSeq)
		}
		t.Logf("membership %d received and published at #%d", i+1, result.LatestSeq)
		changeGroupForTest(t, m, groupChangeRequest{ServiceInfo: s.info, Caller: humanCaller, RosterVersion: uint64(2 + 2*i), Remove: &deletionMember{bob.AgentID, bob.MembershipID}}, 200)
		if _, err := s.store.LoadAgent(id); !errors.Is(err, ErrIdentity) {
			t.Fatal("removed identity still accepted", err)
		}
		if i == 0 {
			previous = bob
			if !claude {
				d.check(t, time.Now(), d.post(t, "请只回复 "+private+"，不加其他文字。"), private, 2*time.Minute)
			}
			managedPost(t, m, s, gap)
		}
	}
	seen := map[string]bool{}
	for _, file := range selectionFiles(dir, claude) {
		raw, err := os.ReadFile(file)
		if err != nil || bytes.Contains(raw, []byte(before)) || bytes.Contains(raw, []byte(fileID)) || bytes.Contains(raw, []byte(gap)) {
			t.Fatal("invalid history or pre-join material in native session", err)
		}
		var match string
		for _, code := range []string{codes[0], codes[1], private} {
			if bytes.Contains(raw, []byte(code)) {
				if match != "" || seen[code] {
					t.Fatal("native sessions shared or repeated input")
				}
				match = code
			}
		}
		if match != "" {
			seen[match] = true
		}
	}
	if !seen[codes[0]] || !seen[codes[1]] || !claude && !seen[private] {
		t.Fatal("missing native session evidence")
	}
}

func runRealGroup(t *testing.T, d remoteDM, parallel, reuse bool, runtime string) {
	m, device := d.m, d.proxy.Status().Device
	mode := schedulingSerial
	var err error
	var release func()
	if parallel {
		mode = schedulingParallel
		// Hold the only slot under the paired DM's actual membership.
		runner := memberRunner(device, d.proxy.Status().Hello.Host).withChoice(reportedChoice(d.proxy.Status().ForRuntime(runtime)))
		release, err = d.svc.memberBackend(runner).reserveTurn(d.id)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if release != nil {
				release()
			}
		}()
	}
	var room roomSummary
	if reuse {
		ensureAssistant(t, m)
		alice := assistantSummary(t, m)
		for id, name := range map[RoomIdentity]string{alice.RoomIdentity: "Alice", d.id.RoomIdentity: "Bob"} {
			if w := managerHTTP(m, "/v1/rooms/rename", roomRenameRequest{m.epoch, humanCaller, id, name, "个人助理"}); w.Code != 200 {
				t.Fatal(w.Body.String())
			}
		}
		local := remoteDM{m, openRoomOK(t, m, alice, "alice-open"), d.proxy, modelMember(t, m, alice)}
		for _, dm := range []remoteDM{local, d} {
			tag := rand.Text()[:8]
			dm.check(t, time.Now(), dm.post(t, "请只回复 "+tag+"，不加其他文字。"), tag, 2*time.Minute)
		}
		choices := assistantChoices(t, m)
		if len(choices) != 2 || choices[0].Name != "Bob" || choices[1].Name != "Alice" || choices[0].Source == nil || choices[1].Source == nil {
			t.Fatal(choices)
		}
		room = chooseAssistants(t, m, "discussion", 200, *choices[1].Source, *choices[0].Source)
		other := chooseAssistants(t, m, "second", 200, *choices[0].Source)
		otherMember := modelMember(t, m, other)
		peer := remoteDM{m, openRoomOK(t, m, other, "second-open"), d.proxy, otherMember}
		peer.checkPlatformDenied(t)
		tag := rand.Text()[:8]
		peer.check(t, time.Now(), peer.post(t, "请只回复 "+tag+"，不加其他文字。"), tag, 2*time.Minute)
		for _, dm := range []remoteDM{local, d, peer} {
			defer func() {
				history, err := dm.svc.store.LoadRoom()
				if err != nil || history.LatestSeq != 2 || history.Messages[1].AuthorMembershipID != dm.id.MembershipID {
					t.Fatal("unrelated discussion changed history", err)
				}
			}()
		}
	} else {
		if runtime == "personal" {
			runtime = "work"
		}
		room = createTestGroup(t, m, roomSelection{CreateID: "discussion", Group: &roomGroupSelection{
			Scheduling: mode, Members: []roomMemberTarget{{AgentID: "Alice"}, {AgentID: "Bob", Device: device, Choice: reportedChoice(d.proxy.Status().ForRuntime(runtime))}},
		}})
	}
	svc := openRoomOK(t, m, room, "group-open")
	_, state := readManagedRoom(t, m, room)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	// Exercise the hard serial order: the member who needs a peer's answer
	// gets the first turn. Do not send a second message to restart the work.
	local := apiRequest{Caller: humanCaller, AgentID: state.Members[0].AgentID, MembershipID: state.Members[0].MembershipID}
	if !parallel {
		if _, err := svc.control(ctx, local, "pause"); err != nil {
			t.Fatal(err)
		}
	}
	code := rand.Text()[:8]
	_, err = svc.postMessage(ctx, PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: rand.Text(), inferMentions: true, Text: "@Alice 请先在房间里只发「" + code + "」。@Bob 请等 Alice 发言后，只回复她发的代号加上 -OK。每人只发一次，之后保持静默。"})
	if err != nil {
		t.Fatal(err)
	}
	if !parallel {
		bob := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: state.Members[1].AgentID, MembershipID: state.Members[1].MembershipID}
		waitMember(t, ctx, svc.target(bob.MembershipID), bob, func(s MemberStatus) bool { return s.ExecutionID > 0 })
		if _, err := svc.control(ctx, local, "run"); err != nil {
			t.Fatal(err)
		}
	}
	for {
		list, err := svc.members(ctx)
		if err != nil {
			t.Fatal(err)
		}
		settled := true
		for _, member := range list.Members {
			status := member.Execution
			if status == nil || status.Paused {
				t.Fatal("member stopped", member.AgentID, status)
			}
			if release != nil && member.AgentID == "Bob" && list.LatestSeq == 2 && status.Notice != nil && status.Notice.Code == "device_wait" {
				if member.UnreadCount != 2 || status.SessionTurns == nil || status.SessionTurns.Total != 0 || status.ExecutionID != 0 {
					t.Fatal("waiting consumed input or turn")
				}
				t.Log("local publication while paired DM held the device slot")
				release()
				release = nil
			}
			settled = settled && !status.Active && member.UnreadCount == 0 && status.Agent != nil && status.Agent.Turn != nil && status.Agent.Turn.Status == "completed"
		}
		if settled {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("group did not settle", list.LatestSeq)
		case <-time.After(100 * time.Millisecond):
		}
	}
	v, err := svc.store.LoadRoom()
	if err != nil || len(v.Messages) != 3 || len(v.Messages[0].Mentions) != 2 || v.Messages[1].AuthorMembershipID != state.Members[0].MembershipID || v.Messages[1].Text != code || v.Messages[2].AuthorMembershipID != state.Members[1].MembershipID || v.Messages[2].Text != code+"-OK" {
		for _, msg := range v.Messages {
			t.Logf("seq=%d author=%s mentions=%d matches Alice=%t Bob=%t", msg.Seq, msg.Author.ID, len(msg.Mentions), msg.Text == code, msg.Text == code+"-OK")
		}
		t.Fatal("unexpected publication", v.LatestSeq, err)
	}
}

func writeRuntimeFixture(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, ".teamx-worker")
	if err := link.PrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	const config = `[[agents]]
id="personal"
backend="codex"
model="gpt-6.1-sol"
model_reasoning_effort="low"

[[agents]]
id="work"
backend="codex"
model="gpt-6.1-sol"
model_reasoning_effort="medium"
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeClaudeFixture(t *testing.T, root string, mixed bool) {
	t.Helper()
	dir := filepath.Join(root, ".teamx-worker")
	if err := link.PrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	binary := os.Getenv("TEAMX_A8A_CLAUDE")
	if !filepath.IsAbs(binary) {
		t.Fatal("missing Claude Code binary")
	}
	config := "[[agents]]\nid='writer'\nbackend='claude'\nbinary='" + binary + "'\n"
	if mixed {
		config += "[[agents]]\nid='work'\nbackend='codex'\nmodel='gpt-6.1-sol'\nmodel_reasoning_effort='low'\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "writer.token"), []byte(claudeProbeKey(t)), 0600); err != nil {
		t.Fatal(err)
	}
}

func runClaudeRooms(t *testing.T, d remoteDM, includePrivate bool) {
	m := d.m
	status := d.proxy.Status()
	sel := directSelection("coder")
	sel.MemberDevice, sel.MemberChoice = status.Device, reportedChoice(status.ForRuntime("work"))
	coder := createDirectConversation(t, m, sel)
	ensureAssistant(t, m)
	local := assistantSummary(t, m)
	for id, name := range map[RoomIdentity]string{local.RoomIdentity: "Alice", d.id.RoomIdentity: "Bob", coder.RoomIdentity: "Carol"} {
		if w := managerHTTP(m, "/v1/rooms/rename", roomRenameRequest{m.epoch, humanCaller, id, name, "个人助理"}); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	checkRoom := func(name string, names ...string) {
		t.Helper()
		byName := map[string]assistantSource{}
		for _, choice := range assistantChoices(t, m) {
			if choice.Source == nil {
				t.Fatal(choice.Issue)
			}
			byName[choice.Name] = *choice.Source
			t.Log(choice.Name, choice.Destination)
		}
		var sources []assistantSource
		for _, name := range names {
			sources = append(sources, byName[name])
		}
		room := chooseAssistants(t, m, name, 200, sources...)
		svc := openRoomOK(t, m, room, "open-"+room.RoomID)
		_, state := readManagedRoom(t, m, room)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
		defer cancel()
		code := rand.Text()[:8]
		text := "请每人只发一次，之后保持静默。"
		for _, name := range names {
			text += "@" + name + " 请只发「" + name + "-" + code + "」。 "
		}
		_, err := svc.postMessage(ctx, PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: rand.Text(), inferMentions: true, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		for {
			list, err := svc.members(ctx)
			if err != nil {
				t.Fatal(err)
			}
			idle := true
			for _, member := range list.Members {
				s := member.Execution
				if s == nil || s.Paused {
					t.Fatal("paused", member.AgentID, s)
				}
				idle = idle && !s.Active && member.UnreadCount == 0 && s.WorkContinuation == nil && s.Agent != nil && s.Agent.Turn != nil && s.Agent.Turn.Status == "completed"
			}
			if idle {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal("mixed room timeout", list.LatestSeq)
			case <-time.After(100 * time.Millisecond):
			}
		}
		history, err := svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		expected := map[string]string{}
		for j, name := range names {
			expected[state.Members[j].MembershipID] = name + "-" + code
		}
		for _, msg := range history.Messages[1:] {
			if want, ok := expected[msg.AuthorMembershipID]; !ok || msg.Text != want {
				t.Errorf("unexpected publication seq=%d author=%s text=%q want=%q", msg.Seq, msg.Author.ID, msg.Text, want)
			}
			delete(expected, msg.AuthorMembershipID)
		}
		if len(expected) > 0 {
			t.Errorf("missing replies %v", expected)
		}
		for _, m := range state.Members {
			t.Log("member", m.AgentID, m.Runner.Kind, "runtime", m.Runner.Runtime, "membership", m.MembershipID)
		}
		t.Log("settled", names, history.LatestSeq)
	}
	if !includePrivate {
		checkRoom("mixed", "Alice", "Carol", "Bob")
		return
	}
	private := rand.Text()[:8]
	d.check(t, time.Now(), d.post(t, "请记住私信代号 "+private+"，只回复代号。"), private, 2*time.Minute)
	checkRoom("external", "Carol", "Bob")
	checkRoom("mixed", "Alice", "Carol", "Bob")
	d.check(t, time.Now(), d.post(t, "请只回复最初的私信代号。"), private, 2*time.Minute)
}

func exerciseClaudeLifecycle(t *testing.T, d remoteDM, restart func()) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if err := d.proxy.SetPaused(true, ""); err != nil {
		t.Fatal(err)
	}
	code := rand.Text()[:8]
	d.post(t, "记住代号 "+code+"。")
	for range 19 {
		d.post(t, "背景材料，无需逐条回复。")
	}
	last := d.post(t, "请只回复第一条消息中的代号，不加其他文字。")
	stopped := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return v.Notice != nil && v.Notice.Code == "device_wait" })
	if stopped.ExecutionID != 0 || stopped.Active {
		t.Fatal("paused device admitted a turn")
	}
	if err := d.proxy.SetPaused(false, d.proxy.Status().Revision); err != nil {
		t.Fatal(err)
	}
	d.check(t, time.Now(), last, code, time.Minute)
	restart()
	silent := d.post(t, "这条消息只需阅读，请保持静默，不要回复。")
	waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool {
		state, err := d.svc.store.LoadRoom()
		return err == nil && !v.Active && state.Members[0].ReadThrough >= silent.Seq && d.proxy.Status().Capacity == 1
	})
	if state, err := d.svc.store.LoadRoom(); err != nil || state.LatestSeq != silent.Seq {
		t.Fatal("unexpected publication", err)
	}
	if err := d.proxy.Revoke(); err != nil {
		t.Fatal(err)
	}
	d.post(t, "撤权后的消息。")
	waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(v MemberStatus) bool { return !v.Active && v.Notice != nil && v.Notice.Code == "device_wait" })
	if state, err := d.svc.store.LoadRoom(); err != nil || state.Members[0].ReadThrough != silent.Seq {
		t.Fatal("consumed after revocation", err)
	}
}

func validRecoveryJobs(old, next link.Job, w workContinuation, fresh bool) bool {
	b := old.Binding
	b.Generation = w.CurrentExecution.Generation
	if old.Inbox != nil && !fresh && (next.Inbox == nil || *next.Inbox != "") {
		return false
	}
	if fresh && next.Inbox != nil {
		return false
	}
	if old.ID == next.ID || next.Binding != b || old.Member != next.Member || old.Runtime != next.Runtime || next.Previous != nil || next.Resume == fresh ||
		len(next.Prompt) != 1 || !strings.Contains(next.Prompt[0].Text, "work_history_") {
		return false
	}
	r := next.Recovery
	if !fresh {
		return next.Call == old.Call && (r == nil || r.PreviousFailure == link.ErrMemberWorkPending.Error() && r.Operation == old.ID && r.Request == link.Digest(old) && r.Generation == old.Binding.Generation && r.Work == w.WorkID && r.Call == old.Call)
	}
	return r != nil && (r.ExitFailure() == link.ErrMemberHistoryMissing.Error()) == old.Resume && r.Operation == old.ID && r.Request == link.Digest(old) && r.Generation == old.Binding.Generation && r.Work == w.WorkID && r.Call == old.Call && next.Call != old.Call
}

// Save only isolated test evidence. The device pairing and gateway credentials
// must never be copied out of the temporary Worker directory.
func saveRecoverySample(t *testing.T, root, dir string, d remoteDM, generation string, claude bool) {
	t.Helper()
	backend, owner, pattern := "codex", filepath.Join(dir, "*"), filepath.Join("native", "sessions", "*", "*", "*", "rollout-*.jsonl")
	if claude {
		backend, owner, pattern = "claude", filepath.Join(dir, "runtime-writer", "*"), filepath.Join("config", "projects", "*", "*.jsonl")
	}
	out, err := os.MkdirTemp(root, backend+"-")
	if err != nil {
		t.Fatal(err)
	}
	member := filepath.Join(d.svc.store.dir, "agents", d.id.MembershipID)

	session := filepath.Join(owner, "sessions", generation)
	for _, pattern := range []string{filepath.Join(session, pattern), filepath.Join(session, backend+".json"), filepath.Join(owner, "receipt.json"), filepath.Join(member, generation, "remote.json"), filepath.Join(member, "agent.json"), filepath.Join(member, "continuation.json")} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) != 1 {
			t.Fatal("missing test evidence", filepath.Base(pattern), err)
		}
		data, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, filepath.Base(files[0])), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("original evidence", filepath.Base(out))
}

func batchDialogue(code string) []memberExchange {
	return []memberExchange{
		{"本次代号是 OLD。请只公开回复代号。\n更正，代号改为 " + code + "。", code},
		{"请再回复一次刚才更正后的代号。\n格式更正，在代号前加上「确认-」，不含引号。", "确认-" + code},
		{"请再回复一次代号。\n撤回上一条要求，请保持静默，不要发送任何回复。", ""},
	}
}

func d4aDialogue(t *testing.T) []memberExchange {
	return append(baselineDialogue(t)[:2], memberExchange{"这条消息只需阅读，请保持静默，不要发送任何回复。", ""})
}

func checkBatchProofs(t *testing.T, trace []link.Event, messages []string, through uint64, fresh bool) {
	t.Helper()
	proofs := 0
	for _, e := range trace {
		if e.Kind != "proof" {
			continue
		}
		var page struct {
			Entries  []inputRoomBody
			Requests []inputRoomBody `json:"confirmed_requests"`
		}
		if json.Unmarshal([]byte(e.Body), &page) != nil {
			t.Fatal("invalid receipt")
		}
		entries := page.Entries
		if fresh && proofs > 0 {
			entries = page.Requests
		}
		if len(entries) != len(messages) {
			t.Fatalf("proof %d: got %d messages, want %d", proofs, len(entries), len(messages))
		}
		for i, item := range entries {
			if item.Author != humanCaller.Author || item.Seq != through-uint64(len(messages)-1-i) || item.Text != messages[i] {
				t.Fatalf("proof %d: mismatched message %d", proofs, i)
			}
		}
		proofs++
	}
}

// Each operation must prove its own page. Reusing the native session
// must not make a later delivery look like an in-turn read.
func checkRunningFallback(t *testing.T, d remoteDM, dir string, claude, inbox bool, sample selectionSample, supplements []string, trace []link.Event, jobs []link.Job) {
	t.Helper()
	status := inspectMember(t, t.Context(), d.svc.target(d.id.MembershipID), d.id)
	if status.Agent.TurnNumber != 2 || status.WorkContinuation != nil || status.Agent.Turn.EndKind != "end_turn" || len(jobs) != 2 {
		t.Fatal("expected two settled turns", status.Agent.TurnNumber, len(jobs))
	}
	first, next := jobs[0], jobs[1]
	if first.Resume || !next.Resume || first.ID == next.ID || first.Call == next.Call || first.Member != next.Member || first.Binding != next.Binding || first.Runtime != next.Runtime || !d.proxy.Status().CompletedMember(next.ID, next.Member, next.Binding.Generation, link.Digest(next)) {
		t.Fatal("wrong operation, session or exit receipt")
	}
	want, reads := "page", 0
	if inbox {
		want, reads = "inbox_read", 2
	}
	var proofs []string
	var through uint64
	for i, page := range [][]string{{sample.question}, supplements} {
		job := jobs[i]
		end := slices.IndexFunc(trace, func(e link.Event) bool { return e.Kind == "finish" })
		if end < 0 || trace[end].Failure != "" {
			t.Fatal("missing successful exit", i+1)
		}
		events := trace[:end+1]
		trace = trace[end+1:]
		counts := map[string]int{}
		for _, e := range events {
			if e.Operation != job.ID {
				t.Fatal("overlapping operations")
			}
			if e.Kind == "page" || e.Kind == "inbox_read" || e.Kind == "proof" {
				if e.Call != job.Call {
					t.Fatal("wrong page Call")
				}
			}
			if e.Kind == "proof" {
				proofs = append(proofs, e.Body)
			}
			counts[e.Kind]++
		}
		t.Log("operation", i+1, counts)
		if counts[want] != 1 || counts["page"]+counts["inbox_read"] != 1 || counts["proof"] != 1 {
			t.Fatal("wrong delivery or proof count")
		}
		through += uint64(len(page))
		checkBatchProofs(t, events, page, through, false)
	}
	if len(trace) != 0 {
		t.Fatal("extra events after exit")
	}
	sample.auditNative(t, dir, claude, proofs, reads)
}

func checkRunningRead(t *testing.T, d remoteDM, dir string, inbox, withdraw bool, sample selectionSample, supplements []string, trace []link.Event, jobs []link.Job) {
	t.Helper()
	status := inspectMember(t, t.Context(), d.svc.target(d.id.MembershipID), d.id)
	if status.Agent.TurnNumber != 1 || status.WorkContinuation != nil || status.Agent.Turn.EndKind != "end_turn" || len(jobs) != 1 {
		t.Fatal("expected a single settled turn", status.Agent.TurnNumber, len(jobs))
	}
	j := jobs[0]
	if !j.RunningInput || j.Resume || (j.Inbox != nil) != inbox || !d.proxy.Status().CompletedMember(j.ID, j.Member, j.Binding.Generation, link.Digest(j)) {
		t.Fatal("wrong job or exit")
	}
	first, reads := "page", 0
	if inbox {
		first, reads = "inbox_read", 1
	}
	messages := append([]string{sample.question}, supplements...)
	w := recoveryWork(t, d)
	if j.Work == "" || w.WorkID != j.Work || w.Closure == nil || w.Closure.Execution != w.Origin.Execution || w.Closure.EndKind != "end_turn" {
		t.Fatal("original work did not close")
	}
	storage, err := d.svc.inputStorage(d.id)
	if err != nil {
		t.Fatal(err)
	}
	state, exists, err := storage.repository.CurrentState()
	if err != nil || !exists || !state.Closed || state.Execution != w.Origin.Execution || len(state.Attempts) != len(messages) || len(state.Calls) != len(messages) {
		t.Fatal("unexpected input consumption on original work", err)
	}
	// A closed Work retains only its closure. Match the last coordinator
	// receipt against Room and each settled request against the wire trace.
	room, err := d.svc.store.LoadRoom()
	if err != nil || room.ReadProofs[d.id.MembershipID].Confirmation.ReadReceipt != state.Attempts[len(state.Attempts)-1].Proof() {
		t.Fatal("wrong final Room receipt", err)
	}
	var proofs, kinds []string
	var call string
	for _, e := range trace {
		if e.Operation != j.ID || e.Failure != "" {
			t.Fatal("wrong operation or failure")
		}
		kind := e.Kind
		if kind == "cli" {
			kind = e.Args[0]
		}
		kinds = append(kinds, kind)
		switch kind {
		case "page", "inbox_read":
			if (len(proofs) == 0) != (e.Call == j.Call) {
				t.Fatal("wrong page call")
			}
			call = e.Call
		case "proof":
			if call == "" || e.Call != call || len(proofs) >= len(messages) {
				t.Fatal("wrong proof call")
			}
			i := len(proofs)
			a := state.Attempts[i]
			if a.Request.ID != call || state.Calls[call].Request != a.Request || !a.Received || a.Phase != "settled" || a.Through != uint64(i+1) {
				t.Fatal("proof does not match settled work page", i)
			}
			checkBatchProofs(t, []link.Event{e}, []string{messages[i]}, a.Through, false)
			proofs = append(proofs, e.Body)
		}
	}
	if j.Backend == link.Claude {
		kinds = slices.DeleteFunc(kinds, func(k string) bool { return k == "authorize" || k == "inbox_authorize" })
	}
	want := []string{"claim", first, "proof", "history_list", "input_update"}
	if len(supplements) != 0 {
		want = append(want, "inbox_read", "proof")
		reads++
	}
	if !withdraw {
		want = append(want, "send")
	}
	if !slices.Equal(kinds, append(want, "finish")) {
		t.Fatal("unexpected events", kinds)
	}
	sample.auditNative(t, dir, j.Backend == link.Claude, proofs, reads)
}

// Restart with the FIRST response in flight, or at the subsequent
// correction proof. No prior consumption or publication may repeat.
func checkRunningRestart(t *testing.T, d remoteDM, restart func(), missing, extra bool) (workContinuation, int) {
	t.Helper()
	turns, pages, messages := 2, 1, 2
	through, final := uint64(1), uint64(1)
	if missing {
		turns++
	}
	if extra {
		pages, messages, final = 2, 3, 3
		if missing {
			through = final
		}
	}
	original := recoveryWork(t, d)
	room, err := d.svc.store.LoadRoom()
	if err != nil || len(room.Messages) != messages || len(original.Pages) != pages ||
		room.Members[0].ReadThrough != through || d.proxy.Status().Capacity != 0 {
		t.Fatal("wrong publication, receipt or slot at interruption", err)
	}
	if room.Messages[1].Text != "FIRST" || room.Messages[1].AuthorMembershipID != d.id.MembershipID {
		t.Fatal("restart not exercised: expected only FIRST from the assigned member")
	}
	p, err := d.svc.inputStorage(d.id)
	if err != nil {
		t.Fatal(err)
	}
	state, exists, err := p.repository.CurrentState()
	if err != nil || !exists || len(state.Attempts) != pages || !state.Attempts[0].Received ||
		extra && state.Attempts[1].Received != missing || state.Attempts[pages-1].ID != original.Pages[pages-1].ID {
		t.Fatal("wrong supplemental receipt at interruption", err)
	}
	proof := state.Attempts[pages-1].Proof()
	start := time.Now()
	restart()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
		return !s.Active && s.Agent != nil && s.Agent.TurnNumber >= uint64(turns) && d.proxy.Status().Capacity == 1
	})
	w := recoveryWork(t, d)
	if done.WorkContinuation != nil || w.WorkID != original.WorkID || w.Origin.Execution != original.Origin.Execution ||
		w.CurrentExecution.Turn != uint64(turns) || (w.CurrentExecution.Generation != w.Origin.Execution.Generation) != missing ||
		w.AutoResumeAttempts != turns-1 || w.RetryGrants != 0 || w.Closure == nil || w.Closure.Execution != w.CurrentExecution || w.Closure.EndKind != "end_turn" {
		t.Fatal("wrong continuation or closure", done.Error)
	}
	room, err = d.svc.store.LoadRoom()
	if err != nil || room.ReadProofs[d.id.MembershipID].Confirmation.ReadReceipt != proof || len(room.Messages) != messages+1 || room.Messages[1].Text != "FIRST" || room.Messages[messages].Text != "NEW" ||
		room.Messages[1].AuthorMembershipID != d.id.MembershipID || room.Messages[messages].AuthorMembershipID != d.id.MembershipID || room.Members[0].ReadThrough != final {
		t.Fatal("wrong publication or read position after restart", err)
	}
	state, exists, err = p.repository.CurrentState()
	if err != nil || !exists || !state.Closed || state.Execution != w.CurrentExecution || len(state.Attempts) != 0 {
		t.Fatal("unexpected input consumption on recovery", err)
	}
	t.Logf("restart to closure=%s", time.Since(start))
	return original, turns
}

// Supply the same synthetic PNG and independent answer used in the native
// comparison. Only the bytes and the question enter the Room.
func testMemberMaterialsReal(t *testing.T, d remoteDM) {
	png, err := os.ReadFile(os.Getenv("TEAMX_MEMBER_PNG"))
	want := os.Getenv("TEAMX_MEMBER_PNG_ANSWER")
	if err != nil || len(want) != 6 {
		t.Fatal("provide TEAMX_MEMBER_PNG and its six-digit TEAMX_MEMBER_PNG_ANSWER")
	}
	const timeout = 4 * time.Minute
	d.check(t, time.Now(), d.postMaterial(t, "input.png", png, "请只回复图片中的六位数字。"), want, timeout)
	code := rand.Text()[:7]
	doc := "项目编号 " + code + "\n" + strings.Repeat("记录已核对。\n", 320) + "结论 已完成"
	d.check(t, time.Now(), d.postMaterial(t, "input.txt", []byte(doc), "请按 文件名 项目编号 结论 的顺序，只回复这三个字段的值，用空格分隔。"), "input.txt "+code+" 已完成", timeout)
	d.check(t, time.Now(), d.post(t, "请交付一个 result.txt 文件，内容只有刚才文档中的项目编号，不加换行。消息正文只写 已交付。"), "已交付", timeout)
	d.checkDownload(t, "result.txt", code)
}
