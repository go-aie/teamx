//go:build darwin && arm64 && e2e

package room

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

// The native task source and Lead are controlled. The independent Worker,
// TLS, Codex sessions, input proofs and bound tool calls are real.
func TestRemoteParallelCodex(t *testing.T) {
	runParallelCodex(t, os.Getenv("TEAMX_W3D_WORKER"), false, false)
}
func TestRemoteMultiDeviceCodex(t *testing.T) {
	runParallelCodex(t, os.Getenv("TEAMX_W3E_WORKER"), true, false)
}
func TestRemoteMultiRuntimeCodex(t *testing.T) {
	runParallelCodex(t, os.Getenv("TEAMX_A6B_WORKER"), false, true)
}
func runParallelCodex(t *testing.T, binary string, multi, instances bool) {
	if binary == "" {
		t.Skip("set the corresponding TEAMX_W3D_WORKER, TEAMX_W3E_WORKER or TEAMX_A6B_WORKER")
	}
	m, in, card := startupPolicyFixture(t, enableParallelWorkerFixture)
	scope := link.Scope{Execution: true, Account: in.Caller.ID, Space: "space", Repository: remoteRepo(card.Selection.Root)}
	roots := map[string]string{}
	start := func(limit string) *server.Proxy {
		p, err := server.Open(filepath.Join(t.TempDir(), "grant.json"), scope)
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		root := filepath.Join(t.TempDir(), "device")
		if err = link.PrivateDirectory(root); err != nil {
			t.Fatal(err)
		}
		if instances {
			writeRuntimeFixture(t, root)
		}
		ca := filepath.Join(root, "ca.pem")
		if err = os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw}), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(binary, "connect", ts.URL, "--max-workers", limit, "-execute", "-state", root, "-ca", ca, "-account", scope.Account, "-space", scope.Space, "-repo", scope.Repository)
		cmd.Dir = root
		home := os.Getenv("CODEX_HOME")
		if home == "" {
			userHome, err := os.UserHomeDir()
			if err != nil {
				t.Fatal(err)
			}
			home = filepath.Join(userHome, ".codex")
		}
		cmd.Env = []string{"HOME=" + root, "CODEX_HOME=" + home}
		for _, k := range []string{"TEAMX_CODEX_BINARY", "TEAMX_CODEX_AUTH", "PATH", "TMPDIR", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
			if v := os.Getenv(k); v != "" {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		cmd.Stderr = os.Stderr
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cmd.Process.Signal(os.Interrupt)
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
		})
		scan := bufio.NewScanner(pipe)
		if !scan.Scan() || !scan.Scan() {
			t.Fatal("missing device")
		}
		device := strings.TrimPrefix(scan.Text(), "allow ")
		t.Logf("device %.8s", device)
		if err = p.Allow(device); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2*codex.PreflightPhaseTimeout + 15*time.Second)
		for !anyReadyRemote(p.Status()) || instances && (!readyRemote(p.Status().ForRuntime("personal")) || !readyRemote(p.Status().ForRuntime("work"))) {
			if p.Status().Report != nil || time.Now().After(deadline) {
				t.Fatal("preflight", p.Status().Report, p.Status().Runtimes)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if instances {
			for runtime := range p.Status().Runtimes {
				roots[targetKey(device, runtime)] = filepath.Join(root, "runtime-"+runtime)
			}
		} else {
			roots[device] = root
		}
		return p
	}
	p := start("2")
	var extra []*server.Proxy
	if multi {
		extra = append(extra, start("1"))
	}
	config := launchRemotePair(t, m, in, card, p, extra...)
	var err error
	id := config.RoomIdentity
	change := func(task, assignment string) collaborationMemberRecord {
		m.mu.Lock()
		j, e := m.loadCollaborationJournal(id)
		m.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		q := collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: in.Caller, RoomIdentity: id, ExpectedRevision: j.Revision, OperationID: rand.Text(), AssignmentID: assignment}
		action := "retire"
		if task != "" {
			action = "prepare"
			q.Task = config.Collaboration.Definition.Integration
			q.Task.NativeID = task
			q.Preset = collaborationWorkerID
		}
		_, e = m.changeCollaborationMember(q, action)
		if e != nil {
			t.Fatal(action, task, e)
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		j, e = m.loadCollaborationJournal(id)
		if e != nil {
			t.Fatal(e)
		}
		t.Logf("room %.8s prepare/retire %.8s", id.RoomID, q.OperationID)
		for id, n := range m.remoteUsage() {
			t.Logf("device %.8s occupied %d", id, n)
		}
		return j.Assignments[len(j.Assignments)-1]
	}
	a, b := change("3", ""), change("4", "")
	if multi != (a.Device != b.Device) || instances && (a.Runtime != "personal" || b.Runtime != "work") {
		t.Fatal("incorrect device allocation")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)

	arrived := make(chan string, 2)
	release := make(chan struct{})
	done := make(chan error, 2)
	run := func(a collaborationMemberRecord, label string, resume, overlap bool) error {
		j := link.Job{Runtime: a.Runtime, ID: rand.Text(), Binding: agent.ExecutionBinding{Generation: "test", MemberIdentity: a.Worker}, Assignment: a.ID, Parent: link.Fingerprint(a.ID), SourceDigest: link.Digest(link.Manifest{}), Resume: resume, Call: rand.Text(), Instructions: codexGuide, Prompt: []agent.ContentBlock{{Type: "text", Text: "Call collaboration with args [\"status\"] once. Write only its returned label into result.txt in this workspace. Reply OK."}}}
		if m.workers.get(a.Device).Status().ForRuntime(a.Runtime).Report.Effort != "" {
			target := config.Collaboration.DeviceChoices[a.targetKey()].effective()
			j.Model, j.Effort = target.Model, target.Effort
		}
		const body = `{"entries":[{"text":"Acknowledge only."}]}`
		proof, called := false, false
		started := time.Now()
		_, err := m.workers.get(a.Device).Run(ctx, a.Device, j, func(ctx context.Context, e link.Event) (link.Reply, error) {
			switch e.Kind {
			case "source":
				return link.Reply{Source: &link.Snapshot{Files: link.Manifest{}}}, nil
			case "page":
				if e.Call != j.Call {
					return link.Reply{}, ErrIdentity
				}
				return link.Reply{Page: &agent.PageContent{Body: body}}, nil
			case "proof":
				proof = e.Call == j.Call && e.Body == body
				return link.Reply{}, nil
			case "cli":
				if e.Operation != j.ID || !proof || len(e.Args) != 1 || e.Args[0] != "status" {
					return link.Reply{}, ErrIdentity
				}
				if overlap && !called {
					arrived <- a.ID
					select {
					case <-release:
					case <-ctx.Done():
						return link.Reply{}, ctx.Err()
					}
				}
				called = true
				return link.Reply{Output: label}, nil
			}
			return link.Reply{}, ErrRequest
		})
		t.Logf("assignment %.8s turn %.8s %s – %s", a.ID, j.ID, started.Format(time.RFC3339Nano), time.Now().Format(time.RFC3339Nano))
		dir := filepath.Join(roots[a.targetKey()], link.Fingerprint(a.ID))
		data, e := os.ReadFile(filepath.Join(dir, "workspace", "result.txt"))
		if err != nil || !called || e != nil || strings.TrimSpace(string(data)) != label {
			return fmt.Errorf("turn %s proof=%v tool=%v: %w", label, proof, called, errors.Join(err, e, ErrInvalid))
		}
		if _, e = os.Stat(filepath.Join(dir, "sessions/test/native/auth.json")); !os.IsNotExist(e) {
			return errors.New("credential retained")
		}
		return nil
	}
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	wg.Go(func() { done <- run(a, "ALPHA", false, true) })
	wg.Go(func() { done <- run(b, "BETA", false, true) })
	for range 2 {
		select {
		case <-arrived:
		case e := <-done:
			t.Fatal(e)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if !multi && p.Status().Capacity != 0 || multi && (p.Status().Capacity != 1 || extra[0].Status().Capacity != 0) {
		t.Fatal("overcommitted")
	}
	thread := func(a collaborationMemberRecord) string {
		var v struct{ Thread, Assignment, Workspace, Model, Effort string }
		dir := filepath.Join(roots[a.targetKey()], link.Fingerprint(a.ID))
		data, e := os.ReadFile(filepath.Join(dir, "sessions/test/codex.json"))
		if e != nil || json.Unmarshal(data, &v) != nil || v.Thread == "" || v.Assignment != a.ID || v.Workspace != filepath.Join(dir, "workspace") {
			t.Fatal("session binding", e)
		}
		target := config.Collaboration.DeviceChoices[a.targetKey()].effective()
		if v.Model != target.Model || v.Effort != target.Effort {
			t.Fatal("wrong frozen configuration", v.Model, v.Effort)
		}
		return v.Thread
	}
	original := thread(a)
	if original == thread(b) {
		t.Fatal("shared thread")
	}
	var auth os.FileInfo
	processes := map[string]bool{}
	for _, r := range []collaborationMemberRecord{a, b} {
		dir := filepath.Join(roots[r.targetKey()], link.Fingerprint(r.ID))
		info, e := os.Stat(filepath.Join(dir, "sessions/test/native/auth.json"))
		if e != nil || info.Mode().Perm() != 0600 || auth != nil && os.SameFile(auth, info) {
			t.Fatal("credential isolation", e)
		}
		auth = info
		out, e := exec.Command("lsof", "-a", "-c", "codex", "-d", "cwd", "-Fp", filepath.Join(dir, "workspace")).Output()
		if e != nil || len(out) == 0 {
			t.Fatal("missing Codex process", e)
		}
		var pids []string
		for _, line := range strings.Fields(string(out)) {
			if !strings.HasPrefix(line, "p") {
				continue
			}
			if processes[line] {
				t.Fatal("shared process")
			}
			processes[line] = true
			pids = append(pids, line)
		}
		if len(pids) == 0 {
			t.Fatal("missing process id")
		}
		t.Logf("overlap %s assignment %.8s thread digest %.8s processes %v", time.Now().Format(time.RFC3339Nano), r.ID, link.Fingerprint(thread(r)), pids)
	}
	close(release)
	for range 2 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	m.mu.Lock()
	if !multi {
		if _, err := m.reserveDevice(config.Collaboration); !errors.Is(err, errRemoteFull) {
			m.mu.Unlock()
			t.Fatal("device overcommitted", err)
		}
	}
	journal, err := m.loadCollaborationJournal(id)
	if err == nil {
		task := config.Collaboration.Definition.Integration
		task.NativeID = "5"
		err = m.reserveCollaborationMember(collaborationMemberRequest{Task: task, Preset: collaborationWorkerID, OperationID: rand.Text()}, "prepare", config, &journal)
	}
	m.mu.Unlock()
	if !errors.Is(err, ErrConflict) {
		t.Fatal("third admitted early", err)
	}
	if err = run(a, "REVISED", true, false); err != nil || thread(a) != original {
		t.Fatal("original author", err)
	}
	change("", b.ID)
	c := change("5", "")
	if err = run(c, "GAMMA", false, false); err != nil {
		t.Fatal(err)
	}
	change("", a.ID)
	change("", c.ID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if used := m.remoteUsage(); used == nil || len(used) != 0 {
		t.Fatal("capacity not returned")
	}
}
