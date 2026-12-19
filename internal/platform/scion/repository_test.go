package scion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestRepositoryCanonicalBranchEvidence(t *testing.T) {
	for _, mode := range []string{"valid", "missing", "empty", "wrong-repo", "wrong-schema", "digest-only", "git-sha", "wrong-kind", "transport", "invalid-json"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			run := func(_ context.Context, _ string, _ map[string]string, exe string, args ...string) ([]byte, error) {
				calls++
				if exe != "scion" {
					t.Fatal(exe)
				}
				if calls == 1 {
					return []byte(`{"schema":"scion.cli.repo/v1","name":"Org/repo","default_branch":"main"}`), nil
				}
				if mode == "transport" {
					return nil, errors.New("read failed")
				}
				if mode == "invalid-json" {
					return []byte("{"), nil
				}
				id := "c1" + strings.Repeat("a", 64)
				repo, schema := "Org/repo", "scion.cli.branches/v1"
				switch mode {
				case "wrong-repo":
					repo = "Org/other"
				case "wrong-schema":
					schema = "unknown"
				case "digest-only":
					id = strings.Repeat("a", 64)
				case "git-sha":
					id = strings.Repeat("a", 40)
				case "wrong-kind":
					id = "b1" + strings.Repeat("a", 64)
				case "empty":
					id = ""
				}
				refs := []map[string]string{{"name": "main", "changeset": id}}
				if mode == "missing" {
					refs = nil
				}
				return json.Marshal(map[string]any{"schema": schema, "repo": repo, "branches": refs})
			}
			facts, err := InspectRepository(context.Background(), run, "Org/repo", "")
			if mode == "valid" {
				if err != nil || facts.Branch != "main" || facts.Changeset != "c1"+strings.Repeat("a", 64) {
					t.Fatal(facts, err)
				}
			} else if err == nil {
				t.Fatal("accepted invalid evidence", mode)
			}
		})
	}
}

type repositoryReadExit struct {
	code   int
	output []byte
}

func (e repositoryReadExit) Error() string      { return "PRIVATE_NATIVE_FAILURE" }
func (e repositoryReadExit) ExitCode() int      { return e.code }
func (e repositoryReadExit) ExitOutput() []byte { return e.output }

func TestRepositoryVerificationReasonsAndCauses(t *testing.T) {
	const repo = `{"schema":"scion.cli.repo/v1","name":"Org/repo","default_branch":"main"}`
	valid := `{"schema":"scion.cli.branches/v1","repo":"Org/repo","branches":[{"name":"main","changeset":"c1` + strings.Repeat("a", 64) + `"}]}`
	transport := errors.New("PRIVATE_TRANSPORT_FAILURE")
	permission := &repositoryReadExit{5, []byte(`{"schema":"scion.cli.error/v1","reason":"PERMISSION_DENIED","exit_code":5,"error":"PRIVATE_SECRET"}`)}
	for _, tc := range []struct {
		name, metadata, branches, reason string
		cause                            error
		at                               int
	}{
		{name: "empty", branches: `{"schema":"scion.cli.branches/v1","repo":"Org/repo","branches":[]}`, reason: "repository_empty"},
		{name: "missing", branches: strings.Replace(valid, `"name":"main"`, `"name":"other"`, 1), reason: "branch_not_found"},
		{name: "unsafe default branch label", metadata: strings.Replace(repo, `"main"`, `"PRIVATE_SECRET<script>"`, 1), branches: valid, reason: "branch_not_found"},
		{name: "no changeset", branches: strings.Replace(valid, `"c1`+strings.Repeat("a", 64)+`"`, `""`, 1), reason: "branch_without_changeset"},
		{name: "identity", metadata: strings.Replace(repo, "Org/repo", "other/repo", 1), reason: "repository_identity_changed"},
		{name: "branch identity", branches: strings.Replace(valid, "Org/repo", "other/repo", 1), reason: "repository_identity_changed"},
		{name: "schema", branches: strings.Replace(valid, "scion.cli.branches/v1", "PRIVATE_SCHEMA", 1), reason: "repository_invalid_response"},
		{name: "metadata schema", metadata: `{"schema":"PRIVATE_SCHEMA"}`, reason: "repository_invalid_response"},
		{name: "invalid JSON", branches: `{"PRIVATE_SECRET":`, reason: "repository_invalid_response"},
		{name: "missing list", branches: `{"schema":"scion.cli.branches/v1","repo":"Org/repo"}`, reason: "repository_invalid_response"},
		{name: "null list", branches: `{"schema":"scion.cli.branches/v1","repo":"Org/repo","branches":null}`, reason: "repository_invalid_response"},
		{name: "truncated empty", branches: `{"schema":"scion.cli.branches/v1","repo":"Org/repo","branches":[],"truncated":true}`, reason: "repository_read_incomplete"},
		{name: "truncated match", branches: strings.TrimSuffix(valid, "}") + `,"truncated":true}`, reason: "repository_read_incomplete"},
		{name: "oversize", branches: strings.Repeat(" ", 64<<10) + valid, reason: "repository_invalid_response"},
		{name: "archived", metadata: strings.TrimSuffix(repo, "}") + `,"archived":true}`, reason: "repository_unavailable"},
		{name: "transport", cause: transport, at: 2, reason: "repository_read_failed"},
		{name: "permission", cause: permission, at: 2, reason: "permission_denied"},
		{name: "unknown exit", cause: &repositoryReadExit{5, []byte(`{"reason":"PERMISSION_DENIED","exit_code":5}`)}, at: 1, reason: "repository_read_failed"},
		{name: "mismatched exit", cause: &repositoryReadExit{4, permission.output}, at: 1, reason: "repository_read_failed"},
		{name: "unavailable", cause: exec.ErrNotFound, at: 1, reason: "cli_unavailable"},
		{name: "cancelled", cause: context.Canceled, at: 2, reason: "repository_read_cancelled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			_, err := VerifyRepository(t.Context(), func(_ context.Context, _ string, _ map[string]string, _ string, _ ...string) ([]byte, error) {
				calls++
				if tc.cause != nil && calls >= tc.at {
					return nil, fmt.Errorf("wrapped: %w", tc.cause)
				}
				if calls == 1 {
					if tc.metadata != "" {
						return []byte(tc.metadata), nil
					}
					return []byte(repo), nil
				}
				return []byte(tc.branches), nil
			}, "Org/repo", "")
			var failure *RepositoryError
			if !errors.As(err, &failure) || failure.Reason != tc.reason || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal(err)
			}
			if tc.cause != nil && calls != tc.at {
				t.Fatal("unexpected retry", calls)
			}
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatal("lost cause", err)
			}
			_, message, hint, _, reason := failure.WorkspaceDiagnostic()
			if reason != tc.reason || message == "" || strings.Contains(message+hint, "PRIVATE") {
				t.Fatal(reason, message, hint)
			}
			if tc.name == "missing" && !strings.Contains(message, "'main'") {
				t.Fatal("missing safe target branch label", message)
			}
		})
	}
}

func TestRepositoryVerificationCancelledBeforeRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := VerifyRepository(ctx, func(context.Context, string, map[string]string, string, ...string) ([]byte, error) {
		t.Fatal("started cancelled read")
		return nil, nil
	}, "Org/repo", "")
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRepositoryReadTimeoutRecovery(t *testing.T) {
	for _, tc := range []struct {
		name        string
		timeoutAt   []int
		want        string
		failedStage string
	}{
		{"independent deadlines", nil, "IB", ""},
		{"info", []int{1}, "IIB", ""},
		{"branches", []int{2}, "IBB", ""},
		{"info still unavailable", []int{1, 2}, "II", "repo info"},
		{"shared retry exhausted", []int{1, 3}, "IIB", "branch ls"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls string
				run := func(ctx context.Context, _ string, _ map[string]string, _ string, args ...string) ([]byte, error) {
					var result string
					switch strings.Join(args, " ") {
					case "--json repo info Org/repo":
						calls += "I"
						result = `{"schema":"scion.cli.repo/v1","name":"Org/repo","default_branch":"main"}`
					case "--json --repo Org/repo branch ls":
						calls += "B"
						result = `{"schema":"scion.cli.branches/v1","repo":"Org/repo","branches":[{"name":"main","changeset":"c1` + strings.Repeat("a", 64) + `"}]}`
					default:
						t.Fatal(args)
					}
					if slices.Contains(tc.timeoutAt, len(calls)) {
						<-ctx.Done()
						if calls == "IB" {
							// A late success cannot establish a baseline.
							return []byte(result), nil
						}
						return nil, fmt.Errorf("read: %w", ctx.Err())
					}
					time.Sleep(10 * time.Second)
					return []byte(result), ctx.Err()
				}
				facts, err := InspectRepository(t.Context(), run, "Org/repo", "")
				if calls != tc.want {
					t.Fatal(calls, err)
				}
				if tc.failedStage != "" {
					var failure *RepositoryError
					if !errors.As(err, &failure) || !errors.Is(err, context.DeadlineExceeded) || facts != (RepositoryBaseline{}) {
						t.Fatal(facts, err)
					}
					_, msg, _, _, reason := failure.WorkspaceDiagnostic()
					if reason != "repository_read_timeout" || !strings.Contains(msg, tc.failedStage) {
						t.Fatal(reason, msg)
					}
				} else if err != nil || facts.Branch != "main" {
					t.Fatal(facts, err)
				}
			})
		})
	}
}
