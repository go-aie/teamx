package room

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func TestCollaborationCheckpointHTTPAndProductionCLI(t *testing.T) {
	binary := productionFixtureCLI(t)
	help, err := exec.CommandContext(t.Context(), binary, "collaboration", "checkpoint", "--help").Output()
	if err != nil {
		t.Fatal(err)
	}
	var examples []string
	for line := range strings.SplitSeq(string(help), "\n") {
		if strings.HasPrefix(line, "{") {
			examples = append(examples, line)
		}
	}
	if len(examples) != 3 || examples[0] != `{"checkpoint":{"stage":"plan","progress":"已完成任务分析"}}` ||
		!strings.Contains(string(help), "plan, impl, test, review or blocked") || !strings.Contains(string(help), "never HEAD") {
		t.Fatal(string(help))
	}
	m, _, req, _ := collaborationExecutionFixture(t, nil, nil)
	collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	_, env := collaborationDiagnosticEndpoint(t, m, svc, agentCallerIdentity(v.Assignment.Worker), nil)
	runner := svc.collaborationExecution(req.AssignmentID)
	run := func(id, body string, wantError ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), binary, "collaboration", "checkpoint", "--assignment", req.AssignmentID, "--id", id, "--input", "-")
		cmd.Env = os.Environ()
		for k, value := range env {
			cmd.Env = append(cmd.Env, k+"="+value)
		}
		cmd.Stdin = strings.NewReader(body)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if len(wantError) == 0 {
			var result collaboration.ExecutionView
			if err != nil || json.Unmarshal(out, &result) != nil || result.Checkpoint != runner.Snapshot().Checkpoint {
				t.Fatal(err, string(out), stderr.String())
			}
			return
		}
		if err == nil || len(out) != 0 || strings.Contains(stderr.String(), "PRIVATE") {
			t.Fatal("unexpected rejection output", err, string(out), stderr.String())
		}
		for _, want := range wantError {
			if !strings.Contains(stderr.String(), want) {
				t.Fatal(want, stderr.String())
			}
		}
	}
	before := runner.Snapshot()
	const invalid = `{"checkpoint":{"stage":"plan","progress":"PRIVATE","branch":"task/PRIVATE","commit":""}}`
	run("plan-1", invalid, "checkpoint_invalid", "checkpoint.commit", "exact commit", "omit both branch and commit", "outcome=not_applied", "original_operation_id=plan-1")
	after := runner.Snapshot()
	if after.Revision != before.Revision || after.Checkpoint != before.Checkpoint || after.ProgressEpoch != before.ProgressEpoch ||
		after.Waiting != before.Waiting || !reflect.DeepEqual(after.ProgressReceipts, before.ProgressReceipts) {
		t.Fatal("rejected checkpoint changed progress or receipts")
	}
	run("plan-1", examples[0])
	saved := runner.Snapshot()
	if saved.Checkpoint.Stage != "plan" || saved.Checkpoint.Branch != "" || saved.Checkpoint.Commit != "" || saved.ProgressReceipts["plan-1"].Checkpoint != saved.Checkpoint {
		t.Fatal("minimal correction missing")
	}
	run("plan-1", examples[0])
	run("plan-1", invalid, "conflict")
	if runner.Snapshot().Revision != saved.Revision {
		t.Fatal("replay or conflict changed revision")
	}
	run("impl-1", strings.ReplaceAll(examples[1], "EXACT_VERSION", "abc123"))
	run("blocked-1", examples[2])
	if runner.Snapshot().Waiting == "" {
		t.Fatal("waiting reason missing")
	}
}
