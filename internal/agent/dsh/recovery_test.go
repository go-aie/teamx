package dsh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPrelaunchFailureRetainsSettlement(t *testing.T) {
	for _, resume := range []bool{false, true} {
		for _, failure := range []string{"observation", "observation-at-start", "execution-observation", "cancelled"} {
			name := fmt.Sprintf("resume=%v/%s", resume, failure)
			t.Run(name, func(t *testing.T) {
				opts := fixtureOptions(t)
				if resume {
					s := openFixture(t, opts)
					if err := s.Close(t.Context()); err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(filepath.Join(opts.Workspace, "session-new.called")); err != nil {
						t.Fatal(err)
					}
				}
				observer := opts.inspect
				ctx := t.Context()
				want := ErrUnavailable
				if failure != "cancelled" {
					calls := 0
					opts.inspect = func() (map[int]processIdentity, error) {
						calls++
						if failure == "observation-at-start" && calls == 1 {
							return observer()
						}
						return nil, errors.New("cannot inspect owned DSH processes")
					}
					if failure == "execution-observation" {
						opts.Execution = nativeExecution{inspect: opts.inspect}
					}
				} else {
					var cancel context.CancelFunc
					ctx, cancel = context.WithCancel(ctx)
					cancel()
					want = context.Canceled
				}
				s, err := open(ctx, opts, resume)
				if s != nil || !errors.Is(err, want) || !strings.Contains(err.Error(), "execution not started") {
					t.Fatal("prelaunch failure lost its cause or retained execution", s, err)
				}
				for _, marker := range []string{"session-new.called", "session-resume.called"} {
					if _, err := os.Stat(filepath.Join(opts.Workspace, marker)); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("prelaunch failure sent a session request", marker, err)
					}
				}
				if err := CheckReset(opts.StateDir); err != nil {
					t.Fatal("prelaunch failure cannot be safely rotated", err)
				}
				if err := CheckResume(opts.StateDir); !errors.Is(err, ErrRecoveryUnsupported) {
					t.Fatal("failed original generation became resumable", err)
				}
				// Retry through a fresh generation, preserving the failed evidence.
				opts.inspect = observer
				opts.Execution = nil
				opts.StateDir = filepath.Join(filepath.Dir(opts.StateDir), "replacement")
				s = openFixture(t, opts)
				if _, err := s.Run(t.Context(), "hello"); err != nil {
					t.Fatal(err)
				}
				if err := s.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestRuntimeIdentityWithoutConfiguredArtifact(t *testing.T) {
	opts := fixtureOptions(t)
	opts.Artifact = Artifact{}
	if err := CheckConfig(opts); err != nil {
		t.Fatal(err)
	}
	s := openFixture(t, opts)
	if s.opts.Limits.TurnTimeout != 15*time.Minute {
		t.Fatal("unexpected default turn timeout", s.opts.Limits.TurnTimeout)
	}
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	ref, err := recoveryReference(opts.StateDir)
	if err != nil || ref.Artifact != (Artifact{Source: "fixture", Version: "test"}) {
		t.Fatal("runtime identity was not recorded", ref, err)
	}
	opts.Limits.TurnTimeout = 30 * time.Minute
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal(err)
	}
	resumed, err := Resume(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close(context.Background())
	if resumed.id != s.id {
		t.Fatal("replaced original session")
	}
	if resumed.opts.Limits.TurnTimeout != 30*time.Minute {
		t.Fatal("resumed Session did not use current timeout")
	}
}

func TestChangedRuntimeRejectedBeforeSessionResume(t *testing.T) {
	for _, change := range []string{"version", "name"} {
		t.Run(change, func(t *testing.T) {
			opts := fixtureOptions(t)
			opts.Artifact = Artifact{}
			s := openFixture(t, opts)
			if err := s.Close(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(opts.Workspace, "session-new.called")); err != nil {
				t.Fatal(err)
			}
			if change == "version" {
				opts.ToolEnv["TEAMX_DSH_TEST_VERSION"] = "next"
			} else {
				opts.ToolEnv["TEAMX_DSH_MODE"] = "changed-agent-name"
			}
			if session, err := Resume(context.Background(), opts); session != nil || !errors.Is(err, ErrRecoveryUnsupported) {
				t.Fatal("accepted changed runtime", session, err)
			}
			for _, marker := range []string{"session-new.called", "session-resume.called"} {
				if _, err := os.Stat(filepath.Join(opts.Workspace, marker)); !os.IsNotExist(err) {
					t.Fatal("sent a session request to changed runtime", marker, err)
				}
			}
			if err := CheckResume(opts.StateDir); err == nil {
				t.Fatal("failed resume retained reusable shutdown evidence")
			}
		})
	}
}

func TestArtifactMetadataMustBeCompleteWhenProvided(t *testing.T) {
	for _, artifact := range []Artifact{{Source: "build"}, {Version: "1"}} {
		opts := fixtureOptions(t)
		opts.Artifact = artifact
		if err := CheckConfig(opts); err == nil {
			t.Fatal("accepted incomplete artifact", artifact)
		}
		if session, err := Open(context.Background(), opts); err == nil || session != nil {
			t.Fatal("opened with incomplete artifact", session, err)
		}
	}
}

func TestInvalidInstalledVersionDoesNotOpenSession(t *testing.T) {
	for _, mode := range []string{"bad-cli-version", "oversized-cli-version", "cli-version-stall"} {
		t.Run(mode, func(t *testing.T) {
			opts := fixtureOptions(t)
			opts.Artifact = Artifact{}
			opts.ToolEnv["TEAMX_DSH_MODE"] = mode
			opts.Limits.HandshakeTimeout = 100 * time.Millisecond
			if session, err := Open(context.Background(), opts); err == nil || session != nil {
				t.Fatal("accepted an invalid installed version", session, err)
			}
			if _, err := os.Stat(filepath.Join(opts.Workspace, "session-new.called")); !os.IsNotExist(err) {
				t.Fatal("created session without a usable version", err)
			}
			lock, err := lockDirectory(opts.StateDir)
			if err != nil {
				t.Fatal("failed version query retained state lock", err)
			}
			_ = lock.Close()
		})
	}
}

func TestNormalResumeKeepsMemoryAndRefreshesEnvironment(t *testing.T) {
	opts := fixtureOptions(t)
	opts.ToolEnv["TEAMX_SERVICE_EPOCH"] = "old"
	s := openFixture(t, opts)
	if _, err := s.Run(context.Background(), "remember"); err != nil {
		t.Fatal(err)
	}
	if err := CheckResume(opts.StateDir); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := CheckResume(opts.StateDir); err != nil {
		t.Fatal(err)
	}
	// Preflight must leave all earlier profiles untouched, including the profile without compaction.
	home := filepath.Join(opts.StateDir, "home")
	path := filepath.Join(home, "cordis.patch.yml")
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := s.opts
	old.Model.ContextWindow, old.Model.MaxTokens = 65536, 4096
	for _, saved := range [][]map[string]any{baseProfile(old), modelProfile(old)} {
		if err := atomicJSON(home, "cordis.patch.yml", saved); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil || bytes.Equal(before, current) {
			t.Fatal("expected an older profile", err)
		}
		if err := CheckResumeConfig(opts); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, before) {
			t.Fatal("preflight changed the saved profile", err)
		}
	}
	opts.ToolEnv["TEAMX_SERVICE_EPOCH"] = "current"
	resumed, err := Resume(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close(context.Background())
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, current) {
		t.Fatal("resume did not restore the current profile", err)
	}
	if resumed.id != s.id {
		t.Fatal("replaced session")
	}
	result, err := resumed.Run(context.Background(), "recall")
	if err != nil || result.Text != "private-memory|current|"+s.id {
		t.Fatal(result, err)
	}
	data, err := os.ReadFile(filepath.Join(opts.StateDir, "backend.json"))
	var ref reference
	if err != nil || json.Unmarshal(data, &ref) != nil || ref.Stopped {
		t.Fatal("resume did not consume shutdown evidence", string(data), err)
	}
	if _, err := Resume(context.Background(), opts); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
}

func TestResumeRetiresNativeSearchCredential(t *testing.T) {
	opts := fixtureOptions(t)
	opts.Model.APIKeyEnv = "OPENAI_API_KEY"
	opts.Credential = &Credential{Ref: "model", Value: "fixture"}
	opts.InputBridge = true
	original := openFixture(t, opts)
	if err := original.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	dir := original.opts.StateDir
	home := filepath.Join(dir, "home")
	ref, err := recoveryReference(dir)
	if err != nil {
		t.Fatal(err)
	}
	ref.CredentialBridge = true
	if err := atomicJSON(dir, "backend.json", ref); err != nil {
		t.Fatal(err)
	}
	old := slices.Insert(modelProfile(original.opts), 3,
		map[string]any{"id": "credentials", "config": map[string]any{"path": filepath.Join(filepath.Dir(dir), "member-credentials.yaml")}},
		map[string]any{"insert": []map[string]any{{"id": "teamx-credential-bridge", "name": filepath.Join(home, "credential_bridge.mjs")}}},
	)
	if err := atomicJSON(home, "cordis.patch.yml", old); err != nil {
		t.Fatal(err)
	}
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal(err)
	}
	session, err := Resume(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, "cordis.patch.yml"))
	if err != nil || session.id != original.id || session.reference.CredentialBridge ||
		bytes.Contains(data, []byte("credential_bridge")) || bytes.Contains(data, []byte("member-credentials")) ||
		bytes.Contains(data, []byte("web-deepseek-api")) {
		t.Fatal("unexpected restored session or web configuration", err)
	}
}

func TestModelCompactionBudget(t *testing.T) {
	for _, tc := range []struct {
		protocol                          string
		window, output, headroom, summary int
	}{
		{"openai-completions", 0, 0, 65536, 32768},
		{"openai-completions", 0, 8192, 65536, 8192},
		{"openai-completions", 32768, 0, 4096, 4096},
		{"openai-completions", 65536, 0, 8192, 8192},
		{"openai-completions", 131072, 32768, 16384, 16384},
		{"openai-completions", 1048576, 32768, 65536, 32768},
		{"openai-completions", 65536, 60000, 2768, 2768},
		{"deepseek-messages", 0, 0, 0, 0},
	} {
		opts := Options{Model: ModelConfig{Protocol: tc.protocol, ModelID: "fixture", ContextWindow: tc.window, MaxTokens: tc.output}}
		var got, want []any
		for _, patch := range profile(opts) {
			if patch["id"] == "compaction-basic" {
				got = append(got, patch["config"])
			}
		}
		if tc.protocol == "openai-completions" {
			want = []any{map[string]any{"modelPolicies": []map[string]any{{
				"provider": "teamx", "model": "fixture",
				"headroomTokens": tc.headroom, "maxTokens": tc.summary,
			}}}}
		}
		if !bytes.Equal(mustJSON(got), mustJSON(want)) {
			t.Fatalf("model %+v: got %v, want %v", tc, got, want)
		}
	}
}

func TestConfiguredTokenLimitsMaterializedAndRecoveryBound(t *testing.T) {
	opts := fixtureOptions(t)
	opts.Model.ContextWindow, opts.Model.MaxTokens = 1048576, 16384
	if err := CheckConfig(opts); err != nil {
		t.Fatal(err)
	}
	s := openFixture(t, opts)
	data, err := os.ReadFile(filepath.Join(opts.StateDir, "home", "cordis.patch.yml"))
	var patches []struct {
		ID     string `json:"id"`
		Config struct {
			Providers map[string]struct {
				Models []struct {
					ContextWindow int `json:"contextWindow"`
					MaxTokens     int `json:"maxTokens"`
				} `json:"models"`
			} `json:"providers"`
		} `json:"config"`
	}
	if err != nil || json.Unmarshal(data, &patches) != nil {
		t.Fatal(err, string(data))
	}
	found := false
	for _, patch := range patches {
		if patch.ID != "llm-pi-ai" {
			continue
		}
		models := patch.Config.Providers["teamx"].Models
		if len(models) != 1 || models[0].ContextWindow != 1048576 || models[0].MaxTokens != 16384 {
			t.Fatal(models)
		}
		found = true
	}
	if !found {
		t.Fatal("missing model catalog")
	}
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"context_window", "max_tokens"} {
		t.Run(field, func(t *testing.T) {
			changed := opts
			if field == "context_window" {
				changed.Model.ContextWindow *= 2
			} else {
				changed.Model.MaxTokens *= 2
			}
			if err := CheckResumeConfig(changed); !errors.Is(err, ErrRecoveryUnsupported) {
				t.Fatalf("changed %s accepted: %v", field, err)
			}
		})
	}
	// Even an otherwise exact old profile cannot replace explicit limits.
	saved := s.opts
	saved.Model.ContextWindow, saved.Model.MaxTokens = 65536, 4096
	if err := atomicJSON(filepath.Join(opts.StateDir, "home"), "cordis.patch.yml", profile(saved)); err != nil {
		t.Fatal(err)
	}
	if err := CheckResumeConfig(opts); !errors.Is(err, ErrRecoveryUnsupported) {
		t.Fatalf("legacy defaults replaced explicit limits: %v", err)
	}
}

func TestResumeFailsClosedWithoutReplacement(t *testing.T) {
	for _, mode := range []string{"missing", "unsettled", "legacy", "corrupt", "role", "model", "artifact", "workspace", "history", "role-file", "profile-file", "no-resume", "resume-error"} {
		t.Run(mode, func(t *testing.T) {
			opts := fixtureOptions(t)
			s := openFixture(t, opts)
			if err := s.Close(context.Background()); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(opts.StateDir, "backend.json")
			data, _ := os.ReadFile(path)
			var ref reference
			_ = json.Unmarshal(data, &ref)
			switch mode {
			case "missing":
				_ = os.Remove(path)
			case "unsettled":
				ref.Stopped = false
				_ = atomicJSON(opts.StateDir, "backend.json", ref)
			case "legacy":
				ref.ConfigSHA256 = ""
				_ = atomicJSON(opts.StateDir, "backend.json", ref)
			case "corrupt":
				_ = os.WriteFile(path, []byte("bad"), 0600)
			case "role":
				opts.Instructions += "changed"
			case "model":
				opts.Model.ModelID = "changed"
			case "artifact":
				opts.Artifact.Version = "changed"
			case "workspace":
				opts.Workspace = t.TempDir()
			case "history":
				_ = os.RemoveAll(filepath.Join(opts.StateDir, "home"))
			case "role-file":
				_ = os.WriteFile(filepath.Join(opts.StateDir, "home", "AGENTS.md"), []byte("other role"), 0600)
			case "profile-file":
				_ = os.WriteFile(filepath.Join(opts.StateDir, "home", "cordis.patch.yml"), []byte("{}"), 0600)
			default:
				opts.ToolEnv["TEAMX_DSH_MODE"] = mode
			}
			if session, err := Resume(context.Background(), opts); err == nil || session != nil {
				t.Fatal("unsafe resume succeeded", err)
			}
			if mode == "no-resume" || mode == "resume-error" {
				if err := CheckResume(opts.StateDir); err == nil {
					t.Fatal("failed activation could be retried")
				}
			}
		})
	}
}

func TestFailedSessionCannotAuthorizeNormalResume(t *testing.T) {
	opts := fixtureOptions(t)
	s := openFixture(t, opts)
	if _, err := s.Run(context.Background(), "bad"); err == nil {
		t.Fatal("expected protocol failure")
	}
	_ = s.Close(context.Background())
	if err := CheckResume(opts.StateDir); err == nil || !strings.Contains(err.Error(), "shutdown") {
		t.Fatal(err)
	}
}

func TestCloseDuringUncertainTurnDoesNotAuthorizeResume(t *testing.T) {
	opts := fixtureOptions(t)
	opts.ToolEnv["TEAMX_DSH_MODE"] = "bad-cancel"
	s := openFixture(t, opts)
	done := make(chan error, 1)
	go func() { _, err := s.Run(context.Background(), "hold"); done <- err }()
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.active != nil && s.active.result.Text == "started"
	})
	if err := s.Close(context.Background()); !errors.Is(err, ErrRecoveryUnsupported) || errors.Is(err, ErrCleanupPending) {
		t.Fatal("uncertain turn failure disappeared during cleanup", err)
	}
	if err := <-done; !errors.Is(err, ErrUncertain) {
		t.Fatal(err)
	}
	if err := CheckResume(opts.StateDir); err == nil {
		t.Fatal("uncertain turn during normal process close authorized recovery")
	}
}

func TestProviderFailureAllowsExplicitResetAfterSettlement(t *testing.T) {
	for _, tc := range []struct {
		prompt string
		want   error
		hint   string
		status int
	}{
		{"rate-limited", ErrRateLimited, "HTTP 429", 0},
		{"authentication-failed", nil, "HTTP 401", 401},
		{"bad-gateway", nil, "HTTP 502", 502},
		{"model-not-found", ErrModelNotFound, "HTTP 404", 0},
		{"model-unavailable", ErrModelUnavailable, "HTTP 503", 0},
	} {
		t.Run(tc.prompt, func(t *testing.T) {
			opts := fixtureOptions(t)
			s := openFixture(t, opts)
			if err := CheckReset(opts.StateDir); !errors.Is(err, ErrLocked) {
				t.Fatal("live execution allowed reset", err)
			}
			_, err := s.Run(context.Background(), tc.prompt)
			if !errors.Is(err, ErrUncertain) || (tc.want != nil && !errors.Is(err, tc.want)) ||
				!strings.Contains(err.Error(), tc.hint) || strings.Contains(err.Error(), "secret-fixture-key") {
				t.Fatal("missing safe provider diagnostic", err)
			}
			if tc.status != 0 {
				var status *HTTPStatusError
				if !errors.As(err, &status) || status.StatusCode != tc.status {
					t.Fatal("turn lost HTTP status", err)
				}
			}
			err = s.Close(context.Background())
			if !errors.Is(err, ErrRecoveryUnsupported) || !CleanupSettled(err) {
				t.Fatal("failed prompt lost its completed cleanup evidence", err)
			}
			if (tc.want != nil && !errors.Is(err, tc.want)) || !strings.Contains(err.Error(), tc.hint) || strings.Contains(err.Error(), "secret-fixture-key") {
				t.Fatal("cleanup lost safe provider diagnostic", err)
			}
			if tc.status != 0 {
				var status *HTTPStatusError
				if !errors.As(err, &status) || status.StatusCode != tc.status {
					t.Fatal("cleanup lost HTTP status", err)
				}
			}
			if err := CheckResume(opts.StateDir); err == nil {
				t.Fatal("failed original session became resumable")
			}
			if err := CheckReset(opts.StateDir); err != nil {
				t.Fatal("failed but stopped execution cannot be explicitly reset", err)
			}
			if CleanupSettled(errors.Join(ErrCleanupPending, &ClosedError{Err: ErrRecoveryUnsupported})) {
				t.Fatal("unfinished cleanup was accepted as settled")
			}
		})
	}
}

func TestResumeConsumesResetEvidenceBeforeLaunch(t *testing.T) {
	opts := fixtureOptions(t)
	s := openFixture(t, opts)
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := CheckReset(opts.StateDir); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after preparing a resume but before starting its child.
	opts = s.opts
	lock, _, err := prepare(&opts, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if err := CheckReset(opts.StateDir); err == nil {
		t.Fatal("free lock reused stale reset evidence after an unproven restart")
	}
}

func TestResumeConfigPreflightDoesNotConsumeEvidenceOrRequireSecrets(t *testing.T) {
	opts := fixtureOptions(t)
	s := openFixture(t, opts)
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(opts.StateDir, "backend.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(opts.Model.APIKeyEnv, "")
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("preflight consumed normal-close evidence")
	}
	for _, kind := range []string{"model", "instructions", "artifact", "binary", "workspace"} {
		t.Run(kind, func(t *testing.T) {
			changed := opts
			switch kind {
			case "model":
				changed.Model.ModelID = "other"
			case "instructions":
				changed.Instructions += "other"
			case "artifact":
				changed.Artifact.Version = "other"
			case "binary":
				changed.BinaryPath = "/bin/sh"
			case "workspace":
				changed.Workspace = t.TempDir()
			}
			if err := CheckResumeConfig(changed); err == nil {
				t.Fatal("accepted changed", kind)
			}
			after, _ := os.ReadFile(path)
			if string(before) != string(after) {
				t.Fatal("failed preflight consumed evidence")
			}
		})
	}
}

// Input bridge configuration embeds StateDir. A caller may keep the original
// symlink spelling across restart; that does not change backend configuration.
func TestInputBridgeResumeConfigThroughStateSymlink(t *testing.T) {
	opts := fixtureOptions(t)
	physical := t.TempDir()
	link := filepath.Join(t.TempDir(), "state-link")
	if err := os.Symlink(physical, link); err != nil {
		t.Fatal(err)
	}
	opts.StateDir = link
	opts.InputBridge = true
	session := openFixture(t, opts)
	if err := session.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal("same physical state rejected", err)
	}
	// Canonicalization must not waive real material tampering.
	if err := os.WriteFile(filepath.Join(physical, "home", "cordis.patch.yml"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CheckResumeConfig(opts); !errors.Is(err, ErrRecoveryUnsupported) {
		t.Fatal("changed backend accepted", err)
	}
}
