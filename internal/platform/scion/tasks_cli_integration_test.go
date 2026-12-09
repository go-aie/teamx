//go:build integration || e2e

package scion

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
)

// This is a wire/CLI contract test, NOT a Hub implementation or acceptance.
// The fixture always returns synthetic facts; it implements no claim policy,
// atomicity, dependency resolution, review verification or lease enforcement.
func TestTaskPinnedCLIContract(t *testing.T) {
	program := os.Getenv("TEAMX_SCN_BIN")
	if program == "" {
		t.Skip("set TEAMX_SCN_BIN to the locked native CLI; loopback fixture only")
	}
	program, err := filepath.Abs(program)
	if err != nil {
		t.Fatal(err)
	}
	verifyTaskCLI(t, program)
	var failClaim atomic.Bool
	var graphProbe atomic.Bool
	server := httptest.NewServer(h2c.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failClaim.Load() && strings.HasSuffix(r.URL.Path, "/ClaimIssue") {
			taskRPCWrite(w, nil, "6")
			return
		}
		if graphProbe.Load() && strings.HasSuffix(r.URL.Path, "/ListIssues") {
			// Issue 2 depends on other/repo#3. A same-number local #3 must
			// not be used to invent the dependency's repository identity.
			_, _ = io.Copy(io.Discard, r.Body)
			taskRPCWrite(w, taskPB(taskPBBytes(1, taskPBIssue(2, 1, "")), taskPBBytes(1, taskPBIssue(3, 1, ""))), "0")
			return
		}
		taskRPCFixture(w, r)
	}), &http2.Server{}))
	t.Cleanup(server.Close)
	private := t.TempDir()
	env := []string{}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if strings.HasPrefix(key, "SCION_") || strings.HasPrefix(key, "XDG_") || key == "HOME" || strings.HasSuffix(strings.ToUpper(key), "_PROXY") {
			continue
		}
		env = append(env, v)
	}
	env = append(env, "HOME="+private, "SCION_CONFIG_FILE="+filepath.Join(private, "config"), "SCION_CREDENTIALS_FILE="+filepath.Join(private, "credentials"), "SCION_CREDENTIALS=file", "SCION_NO_DAEMON=1", "SCION_TOKEN=task-contract-synthetic-token")
	fixture := ""
	run := func(ctx context.Context, _ QueryScope, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, program, append([]string{"--endpoint", server.URL, "--hub", server.URL}, args...)...)
		cmd.Dir = private
		cmd.Env = env
		b, err := cmd.Output()
		var got, want any
		if json.Unmarshal(b, &got) != nil || json.Unmarshal(taskFixture(t, fixture), &want) != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("CLI schema changed for %s: %s", fixture, b)
		}
		return b, err
	}
	c, err := NewTaskClient(run, QueryScope{}, "fixture/repo")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	fixture = "show"
	if _, err = c.Read(ctx, 1); err != nil {
		t.Fatal(err)
	}
	fixture = "tree"
	if _, err = run(ctx, QueryScope{}, "--json", "--repo", "fixture/repo", "issue", "tree", "1"); err != nil {
		t.Fatal(err)
	}
	fixture = "ls"
	if _, err = c.Descendants(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	fixture = "ready"
	if _, err = c.Ready(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	fixture = "claim"
	claim, err := c.Acquire(ctx, 2, "fixture-agent")
	if err != nil {
		t.Fatal(err)
	}
	fixture = "heartbeat"
	if _, err = c.Renew(ctx, claim.Lease(), TaskCheckpoint{}); err != nil {
		t.Fatal(err)
	}
	for _, action := range []TaskTransition{TaskComplete, TaskRelease, TaskSubmit, TaskResume, TaskReleaseSubmission} {
		fixture = string(action)
		review := int64(0)
		if action == TaskSubmit {
			review = 3
		}
		if _, err = c.Transition(ctx, claim.Lease(), action, review, ""); err != nil {
			t.Fatal(action, err)
		}
	}
	// Check the proposed alternative query with the fixed real serializer.
	// Graph edges also omit repository identity; a numeric edge is not an
	// authoritative resolution of the original cross-repository relation.
	graphProbe.Store(true)
	cmd := exec.CommandContext(ctx, program, "--endpoint", server.URL, "--hub", server.URL, "--json", "--repo", "fixture/repo", "issue", "graph", "--epic", "1")
	cmd.Dir, cmd.Env = private, env
	graphJSON, err := cmd.Output()
	var graph struct {
		Schema, Repo string
		Edges        []map[string]any
	}
	if err != nil || json.Unmarshal(graphJSON, &graph) != nil || graph.Schema != "scion.cli.issue-graph/v1" || graph.Repo != "fixture/repo" || len(graph.Edges) == 0 {
		t.Fatalf("graph contract changed: %s", graphJSON) // Synthetic values only.
	}
	if !slices.ContainsFunc(graph.Edges, func(edge map[string]any) bool {
		return edge["from"] == float64(3) && edge["to"] == float64(2) && edge["kind"] == "blocked_by"
	}) {
		t.Fatal("numeric graph projection changed; re-audit dependency identity resolution")
	}
	for _, edge := range graph.Edges {
		if _, ok := edge["repo"]; ok {
			t.Fatal("graph now carries dependency identity; re-audit unresolved dependency handling")
		}
		if _, ok := edge["from_repo"]; ok {
			t.Fatal("graph now carries dependency identity; re-audit unresolved dependency handling")
		}
		if _, ok := edge["to_repo"]; ok {
			t.Fatal("graph now carries dependency identity; re-audit unresolved dependency handling")
		}
	}
	graphProbe.Store(false)
	// A gRPC AlreadyExists response has no structured reason in this CLI.
	// Do not infer claim conflict by parsing its human diagnostic text.
	fixture = "error-already-exists"
	failClaim.Store(true)
	if _, err = c.Acquire(ctx, 2, "fixture-agent"); !errors.Is(err, ErrTaskUnknown) {
		t.Fatal("unconfirmed rejection was made retryable", err)
	}
}

func verifyTaskCLI(t *testing.T, program string) {
	t.Helper()
	var lock struct {
		Version   string
		Platforms map[string]struct {
			SHA string `json:"binary_sha256"`
		}
	}
	b, err := os.ReadFile("../../../tools/scion/scn.lock.json")
	if err != nil || json.Unmarshal(b, &lock) != nil {
		t.Fatal("cannot read CLI lock", err)
	}
	b, err = os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if lock.Version != CLIVersion || hex.EncodeToString(sum[:]) != lock.Platforms[runtime.GOOS+"_"+runtime.GOARCH].SHA {
		t.Fatal("TEAMX_SCN_BIN must match the current version and binary lock")
	}
}

func taskPBBytes(field uint64, value []byte) []byte {
	b := binary.AppendUvarint(nil, field*8+2)
	b = binary.AppendUvarint(b, uint64(len(value)))
	return append(b, value...)
}
func taskPBString(field uint64, value string) []byte { return taskPBBytes(field, []byte(value)) }
func taskPBInt(field, value uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(nil, field*8), value)
}
func taskPB(fields ...[]byte) []byte {
	var b []byte
	for _, f := range fields {
		b = append(b, f...)
	}
	return b
}
func taskPBIssue(number, state uint64, reason string) []byte {
	title, kind := "Fixture task", "task"
	if number == 1 {
		title, kind = "Fixture Epic", "epic"
	}
	b := taskPB(taskPBString(1, "fixture/repo"), taskPBInt(2, number), taskPBString(3, title), taskPBString(4, "Synthetic task body"), taskPBString(5, "fixture-user"), taskPBInt(6, state), taskPBString(7, reason), taskPBInt(12, 100), taskPBInt(13, 200), taskPBString(20, kind))
	if number != 1 {
		b = append(b, taskPBInt(21, 1)...)
		// The native wire carries a target repo, but this CLI's JSON omits it.
		b = append(b, taskPBBytes(25, taskPB(taskPBString(1, "blocked_by"), taskPBString(2, "other/repo"), taskPBInt(3, 3), taskPBString(4, "Fixture predecessor"), taskPBInt(5, 2), taskPBString(6, "completed")))...)
	}
	return b
}
func taskPBClaim() []byte {
	return taskPB(taskPBString(1, "fixture/repo"), taskPBInt(2, 2), taskPBString(3, "fixture-user"), taskPBString(4, "fixture-agent"), taskPBString(5, "fixture-run-private"), taskPBInt(6, 7), taskPBInt(7, 500), taskPBInt(8, 100), taskPBInt(9, 200))
}

func taskPBProgress() []byte {
	return taskPB(taskPBString(1, "fixture-previous-run-private"), taskPBString(2, "tests passed"), taskPBString(3, "task"), taskPBString(4, "0123456789abcdef"), taskPBInt(5, 100), taskPBString(6, "fixture-user"), taskPBString(7, "fixture-agent"), taskPBString(8, "test"))
}
func taskPBSubmission() []byte {
	return taskPB(taskPBString(1, "fixture/repo"), taskPBInt(2, 2), taskPBString(3, "fixture-user"), taskPBString(4, "fixture-agent"), taskPBString(5, "fixture-submission-private"), taskPBInt(6, 8), taskPBInt(7, 3), taskPBInt(8, 1), taskPBString(9, "0123456789abcdef"), taskPBString(10, "verifying"), taskPBInt(11, 200), taskPBInt(12, 200), taskPBInt(13, 600))
}
func taskRPCFixture(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	var b []byte
	status := "0"
	switch method {
	case "ExchangeToken":
		status = "12" // Native PAT fallback, no real credentials.
	case "GetServerInfo":
		b = taskPBBytes(1, taskPB(taskPBString(1, "1.0"), taskPBBytes(3, taskPBInt(1, 100)), taskPBInt(5, 1), taskPBString(6, "task-contract-fixture")))
	case "GetRepo":
	case "GetIssue":
		b = taskPBBytes(1, taskPBIssue(1, 1, ""))
	case "ListIssues":
		b = taskPBBytes(1, taskPBIssue(2, 1, ""))
	case "ListIssueComments":
	case "ClaimIssue", "ResumeIssueClaim":
		b = taskPB(taskPBBytes(1, taskPBClaim()), taskPBBytes(2, taskPBIssue(2, 1, "")), taskPBBytes(3, taskPBProgress()))
	case "HeartbeatIssueClaim":
		b = taskPBBytes(1, taskPBClaim())
	case "SubmitIssueClaim":
		b = taskPB(taskPBBytes(1, taskPBSubmission()), taskPBBytes(2, taskPBIssue(2, 1, "")))
	case "CompleteIssueClaim":
		b = taskPBBytes(1, taskPBIssue(2, 1, ""))
	case "ReleaseIssueClaim", "ReleaseIssueSubmission":
		b = taskPBBytes(1, taskPBIssue(2, 1, ""))
	default:
		status = "12"
	}
	taskRPCWrite(w, b, status)
}

func taskRPCWrite(w http.ResponseWriter, b []byte, status string) {
	w.Header().Set("Content-Type", "application/grpc")
	w.Header().Set("Trailer", "Grpc-Status")
	w.WriteHeader(http.StatusOK)
	if status == "0" {
		frame := make([]byte, 5)
		binary.BigEndian.PutUint32(frame[1:], uint32(len(b)))
		_, _ = w.Write(append(frame, b...))
	}
	w.Header().Set("Grpc-Status", status)
}
