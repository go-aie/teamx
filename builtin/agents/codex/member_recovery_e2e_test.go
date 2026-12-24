//go:build e2e

package codex

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Run separately with each installed binary. Only synthetic input is injected.
// Check the real file through the same version and format checks used by members.
func TestMemberTrialFormat(t *testing.T) {
	w, ctx := probeWorker(t, "TEAMX_R0C5_PROBE", "Do not use tools.")
	call, body := rand.Text(), "Synthetic input "+rand.Text()
	err := w.withServer(ctx, func(s *server) error {
		th, e := w.attach(s, "receive")
		if e != nil {
			return e
		}
		w.v.Thread, w.v.AwaitingPage = th.ID, false
		if e = injectMessage(s, th.ID, call, body); e != nil {
			return e
		}
		return s.unsubscribe(th.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.injected(call, body); err != nil {
		t.Fatal("native history did not prove the injected input", err)
	}
}

// Exercise both sandbox profiles on one real server, including the downgrade.
// command/exec selects an explicit profile, so also check the attached thread
// via attach on every transition.
func TestMemberTrialPermissions(t *testing.T) {
	w, ctx := probeWorker(t, "TEAMX_R0C5_PROBE", "Do not use tools.")
	prefs, err := ReadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	w.v.Model, w.v.Effort = prefs.Model, prefs.Effort
	w.v.ConfigDigest = hashText(prefs.Selection.config(newSessionConfig()))
	t.Log("checking permissions", prefs.Model, prefs.Effort)
	// A worker nested in a checkout must start without reading the host's instructions.
	root := filepath.Dir(w.v.Workspace)
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("Host instructions."), 0600); err != nil {
		t.Fatal(err)
	}
	err = w.withServer(ctx, func(s *server) error {
		for i, profile := range []string{"receive", "worker", "receive"} {
			th, e := w.attach(s, profile)
			if e != nil {
				return e
			}
			w.v.Thread, w.v.AwaitingPage = th.ID, false
			if i == 0 {
				if e = injectMessage(s, th.ID, rand.Text(), "Synthetic permission check."); e != nil {
					return e
				}
			}
			var out struct {
				ExitCode *int
				Stdout   string
			}
			cmd := []string{"/bin/sh", "-c", `if test -r "$1" || test -r ../AGENTS.md; then echo exposed; exit 2; fi; echo checked; printf x > probe`, "sh", filepath.Join(w.dir, "native", "auth.json")}
			if e = s.call("command/exec", object{"command": cmd, "permissionProfile": profile, "timeoutMs": 5000}, &out); e != nil {
				return e
			}
			path := filepath.Join(w.v.Workspace, "probe")
			data, err := os.ReadFile(path)
			if out.ExitCode == nil || out.Stdout != "checked\n" || (*out.ExitCode == 0) != (profile == "worker") || profile == "worker" && (err != nil || string(data) != "x") || profile == "receive" && !os.IsNotExist(err) {
				return errProof
			}
			t.Logf("%s writable=%t", profile, err == nil)
			if err == nil {
				if e = os.Remove(path); e != nil {
					return e
				}
			}
			if e = s.unsubscribe(th.ID); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Exercise the actual native compactor on synthetic input. A persisted
// original line is insufficient once the active context has been replaced.
func TestMemberTrialCompaction(t *testing.T) {
	w, ctx := probeWorker(t, "TEAMX_R0C5_PROBE", "Do not use tools.")
	call, body := rand.Text(), "Keep the following identifier. "+rand.Text()
	err := w.withServer(ctx, func(s *server) error {
		th, e := w.attach(s, "receive")
		if e != nil {
			return e
		}
		w.v.Thread, w.v.AwaitingPage = th.ID, false
		if e = injectMessage(s, th.ID, call, body); e != nil {
			return e
		}
		if e = s.unsubscribe(th.ID); e != nil {
			return e
		}
		if e = w.injected(call, body); e != nil {
			return e
		}
		if _, e = w.attach(s, "receive"); e != nil {
			return e
		}
		var reply object
		if e = s.call("thread/compact/start", object{"threadId": th.ID}, &reply); e != nil {
			return e
		}
		for {
			m, e := s.next()
			if e != nil {
				return e
			}
			if m.ID != nil {
				return errProof
			}
			if m.Method != "turn/completed" {
				continue
			}
			var r struct {
				ThreadID string
				Turn     struct{ Status string }
			}
			if json.Unmarshal(m.Params, &r) != nil || r.ThreadID != th.ID || r.Turn.Status != "completed" {
				return errProof
			}
			return nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	paths, _ := filepath.Glob(filepath.Join(w.dir, "native/sessions/*/*/*/*.jsonl"))
	if len(paths) != 1 {
		t.Fatal("missing native file")
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	var compacted, original bool
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var r struct {
			Type    string
			Payload struct{ ID, Type string }
		}
		if json.Unmarshal(line, &r) != nil {
			t.Fatal("invalid native record")
		}
		compacted = compacted || r.Type == "compacted"
		original = original || r.Payload.ID == call
	}
	t.Logf("original=%t compacted=%t", original, compacted)
	_, auditErr := w.rolloutBody(call, true)
	if !compacted || !original || w.injected(call, body) == nil || auditErr == nil {
		t.Fatal("unverified compaction boundary")
	}
}
