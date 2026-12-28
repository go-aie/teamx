//go:build e2e && (darwin || linux)

package room

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func TestRemoteMemberPrivateComparison(t *testing.T) {
	if os.Getenv("TEAMX_REMOTE_MEMBER_REAL") != "d4b-pairs" {
		t.Skip("isolated private input comparison")
	}
	stopped := map[string]bool{}
	for i := range 3 {
		q := selectionSample{question: privateQuestion, code: rand.Text()[:8], other: rand.Text()[:8], reverse: i%2 == 1}
		for j := range 2 {
			q.advance = (i+j)%2 == 1
			name := "active"
			if q.advance {
				name = "advance"
			}
			for _, backend := range []string{"claude", "codex"} {
				path := backend + "-" + name
				if stopped[path] {
					continue
				}
				if !t.Run(fmt.Sprintf("%s/%d", path, i+1), func(t *testing.T) {
					runRemoteSample(t, "d4a-"+backend, &q)
				}) {
					stopped[path] = true
				}
			}
		}
	}
}
func (s selectionSample) audit(t *testing.T, dir string, claude bool, trace []link.Event, counts map[string]int, jobs []link.Job) {
	if len(jobs) != 1 || jobs[0].Inbox == nil || jobs[0].Resume {
		t.Fatal("expected one fresh job")
	}
	raw, _ := json.Marshal(jobs[0])
	if strings.Contains(string(raw), s.code) || s.other != "" && strings.Contains(string(raw), s.other) || strings.Contains(string(raw), s.question) {
		t.Fatal("body leaked into initial job")
	}
	index := strings.Index(*jobs[0].Inbox, "发布验证群")
	other := strings.Index(*jobs[0].Inbox, "值班验证群")
	if s.collect == nil && (index < 0 || other < 0 || (index > other) != s.reverse) {
		t.Fatal("directory order")
	}
	t.Helper()
	reads, advance := 2, 0
	if s.advance {
		reads, advance = 1, 1
	}
	if counts["inbox_read"] != reads || counts["inbox_page"] != advance || counts["page"] != 0 || counts["proof"] != 2 || counts["inbox_done"] != 1 || counts["send"] != 1 || counts["finish"] != 1 || counts["claim"] != 1 || counts["command"] != 0 {
		t.Error("unexpected events", counts)
	}
	var proofs []string
	for _, e := range trace {
		if e.Kind == "proof" {
			proofs = append(proofs, e.Body)
		}
	}
	if len(proofs) != 2 || !strings.Contains(proofs[0], s.question) || !strings.Contains(proofs[1], s.code) {
		t.Fatal("wrong proof order")
	}
	s.auditNative(t, dir, claude, proofs, reads)
}
func selectionFiles(dir string, claude bool) []string {
	home, pattern := dir, "native/sessions/*/*/*/rollout-*.jsonl"
	if claude {
		home, pattern = filepath.Join(home, "runtime-writer"), "config/projects/*/*.jsonl"
	}
	files, _ := filepath.Glob(filepath.Join(home, "*", "sessions", "*", pattern))
	return files
}
func (s selectionSample) auditNative(t *testing.T, dir string, claude bool, proofs []string, reads int) {
	files := selectionFiles(dir, claude)
	expected := 1
	if s.fresh {
		expected++
	}
	if len(files) != expected {
		t.Fatal("missing native evidence")
	}
	var data []byte
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, raw...)
	}
	for _, code := range []string{s.code, s.other} {
		if code == "" {
			continue
		}
		selected := strings.Contains(strings.Join(proofs, ""), code)
		if (s.fault == "disable" || s.question != "" && code == s.other) && selected {
			t.Fatal("unexpected private proof")
		}
		if strings.Contains(string(data), code) != selected {
			t.Fatal("native history differs from confirmed selection")
		}
	}
	checkNativeDeliveries(t, data, claude, proofs)
	if claude {
		var attempted, rejected int
		ids := map[string]bool{}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var row struct {
				Message struct{ Content json.RawMessage }
			}
			if json.Unmarshal([]byte(line), &row) != nil {
				t.Fatal("invalid history")
			}
			var blocks []struct {
				Type, Name, ID string
				Tool           string `json:"tool_use_id"`
				Error          bool   `json:"is_error"`
			}
			if json.Unmarshal(row.Message.Content, &blocks) != nil {
				continue
			}
			for _, b := range blocks {
				if b.Type == "tool_use" && b.Name == "mcp__teamx__inbox_read" {
					ids[b.ID] = true
					attempted++
				}
				if b.Type == "tool_result" && ids[b.Tool] && b.Error {
					rejected++
				}
			}
		}
		t.Log("native read attempts/rejected", attempted, rejected)
		if attempted-rejected != reads {
			t.Error("unaccounted native reads")
		}
		for _, file := range files {
			logClaudeUsage(t, filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(file)))))
		}
	} else {
		turns := reads + 2
		if s.question == "" && reads == 0 {
			turns = 1 // Declining all streams closes selection without a work turn.
		} else if len(proofs) == 1 && reads == 0 {
			turns = 1 // One directly delivered DM, no supplemental read or second work turn.
		} else if s.fault == "disable" {
			turns = reads
		}
		logMemberCodexUsage(t, dir, turns)
	}
}

func checkNativeDeliveries(t *testing.T, data []byte, claude bool, proofs []string) {
	t.Helper()
	// Count model-facing records only. Native queues and diagnostic events
	// also mirror results, but are not deliveries to the model.
	delivered := make(map[string]int)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var row struct {
			Type    string
			Message struct{ Content json.RawMessage }
			Payload json.RawMessage
		}
		if json.Unmarshal([]byte(line), &row) != nil {
			t.Fatal("invalid native history")
		}
		var content json.RawMessage
		switch {
		case claude && row.Type == "user":
			content = row.Message.Content
		case !claude && row.Type == "response_item":
			content = row.Payload
		default:
			continue
		}
		for _, body := range proofs {
			encoded, _ := json.Marshal(body)
			if strings.Contains(string(content), string(encoded)) {
				delivered[body]++
			}
		}
	}
	for _, body := range proofs {
		if delivered[body] != 1 {
			t.Fatal("native delivery count", delivered[body])
		}
	}
}

func (s selectionSample) save(t *testing.T, d remoteDM, dir string, claude bool, trace []link.Event, jobs []link.Job) {
	if root := os.Getenv("TEAMX_D4B_OUTPUT"); filepath.IsAbs(root) {
		files := selectionFiles(dir, claude)
		out, err := os.MkdirTemp(root, "selection-")
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.svc.inputStorage(d.id)
		if err != nil {
			t.Fatal(err)
		}
		state, _, err := p.repository.CurrentState()
		if err != nil {
			t.Fatal(err)
		}
		room, err := d.svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		for key, value := range map[string]any{"jobs": jobs, "events": trace, "room": room, "state": state} {
			b, err := json.Marshal(value)
			if err != nil || os.WriteFile(filepath.Join(out, key+".json"), b, 0600) != nil {
				t.Fatal("save evidence", err)
			}
		}
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil || os.WriteFile(filepath.Join(out, filepath.Base(file)), data, 0600) != nil {
				t.Fatal("native evidence", err)
			}
		}
		t.Log("evidence", filepath.Base(out))
	}
}

func TestRemoteMemberPrivateRecoveryReal(t *testing.T) {
	if os.Getenv("TEAMX_REMOTE_MEMBER_REAL") != "d4c" {
		t.Skip("isolated mixed recovery")
	}
	for _, backend := range []string{"claude", "codex"} {
		for _, fresh := range []bool{false, true} {
			if fresh && backend == "codex" {
				continue
			}
			path := backend + "-resume"
			if fresh {
				path = backend + "-fresh"
			}
			faults := []string{"room", "target", "cancel"}
			if !fresh {
				faults = append(faults, "missing", "disconnect")
			}
			for _, fault := range faults {
				s := selectionSample{question: privateQuestion, code: rand.Text()[:8], other: rand.Text()[:8], fault: fault, fresh: fresh, reverse: fault == "target"}
				for j := range 2 {
					s.advance = (j == 1) != s.reverse
					strategy := "active"
					if s.advance {
						strategy = "advance"
					}
					t.Run(path+"/"+fault+"/"+strategy, func(t *testing.T) { runRemoteSample(t, "d4a-"+backend, &s) })
				}
			}
		}
	}
}
func (s selectionSample) auditRecovery(t *testing.T, d remoteDM, dir string, claude bool, trace []link.Event, counts map[string]int, jobs []link.Job) {
	t.Log("events", counts)
	if len(jobs) != 2 || jobs[1].Recovery == nil || jobs[1].Recovery.Operation != jobs[0].ID || jobs[1].Recovery.Request != link.Digest(jobs[0]) || jobs[1].Resume == s.fresh {
		t.Fatal("wrong operation")
	}
	first, next := jobs[0], jobs[1]
	rec := next.Recovery
	work := recoveryWork(t, d)
	if first.Resume || first.Inbox == nil || !next.SelectionRecovery() || next.Inbox == nil || *next.Inbox != "" || rec.Work != work.WorkID || rec.Generation != first.Binding.Generation || first.Member != next.Member || first.Runtime != next.Runtime || !d.proxy.Status().CompletedMember(next.ID, next.Member, next.Binding.Generation, link.Digest(next)) {
		t.Fatal("wrong execution or exit")
	}
	raw, _ := json.Marshal(jobs)
	if strings.Contains(string(raw), s.question) || s.other != "" && strings.Contains(string(raw), s.other) || strings.Contains(string(raw), s.code) {
		t.Fatal("premature body")
	}
	if s.fault == "missing" {
		if counts["finish"] != 2 || counts["proof"] != 2 || counts["inbox_done"] != 0 || counts["send"]+counts["authorize"] != 0 || counts["inbox_page"]+counts["inbox_read"] != 2 {
			t.Fatal("work without native history")
		}
		return
	}
	reads, pages, sends := 2, 0, 1
	if s.advance {
		reads--
		pages++
	}
	if s.fresh {
		pages++
	}
	if s.fault == "cancel" {
		reads++
		sends = 0
	}
	if s.fault == "target" {
		sends++
	} // lost send reply, same event ID
	exits := 2
	if s.fault == "disconnect" {
		exits++ // first exit reported again after reconnect
	}
	if counts["inbox_read"] != reads || counts["inbox_page"] != pages || counts["page"] != 0 || counts["inbox_done"] != 1 || counts["send"] != sends || counts["finish"] != exits || counts["claim"] != 2 || counts["command"] != 0 {
		t.Fatal("unexpected events", counts)
	}
	var proofs []link.Event
	var bodies []string
	var sent *link.Event
	released := false
	for _, e := range trace {
		switch e.Kind {
		case "proof":
			if len(proofs) == s.cut() {
				old := proofs[len(proofs)-1]
				if rec.Call != old.Call || next.Call != e.Call || rec.ContextDigest != link.Fingerprint(e.Body) || e.Operation != next.ID || (old.Call == e.Call) != next.Resume || (old.Body == e.Body) != next.Resume {
					t.Fatal("wrong native reproof")
				}
				if s.fresh && (!strings.Contains(e.Body, s.question) || strings.Contains(e.Body, s.code) != (s.cut() == 2)) {
					t.Fatal("wrong transfer materials")
				}
			}
			if len(proofs) != s.cut() || s.fresh {
				bodies = append(bodies, e.Body)
			}
			proofs = append(proofs, e)
		case "finish":
			if e.Operation == first.ID && (e.Failure != link.ErrMemberWorkPending.Error() || len(proofs) != s.cut()) {
				t.Fatal("wrong failure")
			}
		case "inbox_done":
			if e.Operation != next.ID {
				t.Fatal("early release")
			}
			released = true
		case "cli", "authorize":
			if !released || e.Operation != next.ID {
				t.Fatal("premature work")
			}
			if e.Kind == "cli" && e.Args[0] == "send" {
				if sent != nil && (sent.ID != e.ID || sent.Call != e.Call || sent.Input != e.Input) {
					t.Fatal("duplicate send")
				}
				sent = &e
			}
		}
	}
	expectedProofs := reads + pages
	if next.Resume {
		expectedProofs++
	}
	target := 1
	if s.cut() == 1 {
		target = 2 // the second proof is the reproof or projection of Room
	}
	if len(proofs) != expectedProofs || !strings.Contains(proofs[0].Body, s.question) || !strings.Contains(proofs[target].Body, s.code) ||
		s.fault == "cancel" && !strings.Contains(proofs[len(proofs)-1].Body, "别发了") {
		t.Fatal("wrong proof sequence")
	}
	if sent != nil {
		room, err := d.svc.store.LoadRoom()
		pub := memberPublication{ID: link.Digest([]string{sent.Operation, sent.Call}), Operation: sent.Operation}
		if err != nil || json.Unmarshal([]byte(sent.Input), &pub.Message) != nil || !pub.committed(room, d.id) {
			t.Fatal("unmatched message receipt")
		}
	}
	s.auditNative(t, dir, claude, bodies, reads)
}
