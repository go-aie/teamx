package room

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func TestCodeMergeExplicitHTTPCLI(t *testing.T) {
	m, room, q, r := collaborationOperationActionFixture(t, true, false)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	svc.collaborationRun = r
	m.mu.Unlock()
	_, env := collaborationDiagnosticEndpoint(t, m, svc, agentCallerIdentity(r.Lead()), nil)
	e := r.Snapshot()
	run := func(rev uint64, acceptance string, want ...string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"merge": collaboration.MergeInput{DeliveryID: e.DeliveryID, AcceptanceID: acceptance}})
		args := []string{"merge", "--assignment", q.AssignmentID, "--id", "explicit", "--revision", strconv.FormatUint(rev, 10), "--input", "-"}
		err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] })
		for _, s := range want {
			if err == nil || !strings.Contains(err.Error(), s) {
				t.Errorf("missing %q in %v", s, err)
			}
		}
		if after := r.Snapshot(); after.Revision != e.Revision || len(after.CodeMerges) != 0 {
			t.Fatal("preflight saved merge")
		}
	}
	accepted := e.Acceptances[len(e.Acceptances)-1].ID
	run(e.Revision+1, accepted, collaboration.ReasonRevisionConflict, "not_applied", "code_merges")
	run(e.Revision, "ready", collaboration.ReasonAcceptanceStale, "already saved", "not_applied")
	run(e.Revision, accepted, "code_merge_not_authorized", "not_applied", "original_operation_id=explicit", "authorize_final")
}
