//go:build e2e

package scion

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	native "github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Opt-in native acceptance through the selected application contribution and
// its real account preparation. No Room/worker, claim store or maintenance.
func TestTaskSourceRealHubAdapter(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_ADAPTER_REAL") != "1" {
		t.Skip("set TEAMX_SCION_TEST_ADAPTER_REAL=1: selected-adapter isolated Hub write opt-in required")
	}
	program, root, profileID := os.Getenv("TEAMX_SCN_BIN"), os.Getenv("TEAMX_SCION_PROFILE_ROOT"), os.Getenv("TEAMX_SCION_PROFILE_ID")
	origin, repo, subject := os.Getenv("TEAMX_SCION_INSTANCE"), os.Getenv("TEAMX_SCION_REPO"), os.Getenv("TEAMX_SCION_SUBJECT")
	output := os.Getenv("TEAMX_SCION_TEST_OUTPUT_DIR")
	if !filepath.IsAbs(program) || !filepath.IsAbs(root) || !filepath.IsAbs(output) || len(profileID) != 32 || subject == "" || len(filepath.Base(output)) > 64 {
		t.Fatal("explicit absolute CLI/profile root/new evidence directory, profile ID and expected subject required")
	}
	var lock struct {
		Version   string
		Platforms map[string]struct {
			Hash string `json:"binary_sha256"`
		}
	}
	b, err := os.ReadFile("../../../../tools/scion/scn.lock.json")
	if err != nil || json.Unmarshal(b, &lock) != nil {
		t.Fatal("CLI lock unavailable")
	}
	b, err = os.ReadFile(program)
	sum := sha256.Sum256(b)
	if err != nil || lock.Version != native.CLIVersion || hex.EncodeToString(sum[:]) != lock.Platforms[runtime.GOOS+"_"+runtime.GOARCH].Hash {
		t.Fatal("CLI is not the pinned official binary")
	}
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal("new private evidence directory required", err)
	}
	profile := platform.CLIProfile{Version: 1, Brand: "scion", Profile: profileID, CLIVersion: native.CLIVersion, Executable: program}
	a := registry.Account{PlatformID: strings.Repeat("a", 32), PlatformVersion: 1, URL: origin, CLIProfile: &profile, Identity: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "scion", Instance: origin}, ID: platform.ExternalID{Namespace: "scion:subject", Value: subject}}}
	environment := platforms.ConnectionEnvironment{DataRoot: root, Environment: []string{"PATH=" + os.Getenv("PATH")}}
	rt := BindConnection()
	execution, err := rt.Program(environment, &profile)
	if err != nil {
		t.Fatal("selected program unavailable")
	}
	var sequence atomic.Uint64
	record := func(kind string, value any) {
		data, e := json.MarshalIndent(value, "", "  ")
		if e != nil {
			t.Error("receipt encoding failed")
			return
		}
		if e = os.WriteFile(filepath.Join(output, strconv.FormatUint(sequence.Add(1), 10)+"-"+kind+".json"), data, 0600); e != nil {
			t.Error("receipt write failed")
		}
	}
	var closeCalls atomic.Int64
	var loseClose atomic.Bool
	transport := taskAdapterTransport(func(r *http.Request) (*http.Response, error) {
		response, e := http.DefaultTransport.RoundTrip(r)
		if e != nil {
			return nil, e
		}
		data, e := io.ReadAll(io.LimitReader(response.Body, native.MaxNotificationOutput+1))
		_ = response.Body.Close()
		if e != nil || len(data) > native.MaxNotificationOutput {
			return nil, errors.New("bounded native response failed")
		}
		record("http", map[string]any{"method": r.Method, "resource": r.URL.RequestURI(), "status": response.StatusCode, "response": string(data)})
		if r.Method == http.MethodPatch {
			closeCalls.Add(1)
			if response.StatusCode == 200 && loseClose.Swap(false) {
				return nil, errors.New("injected lost response after Hub close succeeded")
			}
		}
		response.Body = io.NopCloser(bytes.NewReader(data))
		return response, nil
	})
	prepare := func(ctx context.Context, use func(context.Context, platforms.PreparedAccount) error) error {
		private, e := platform.PrivateTemp("", "teamx-task-probe-adapter-")
		if e != nil {
			return e
		}
		defer os.RemoveAll(private)
		values, e := rt.AccountProcess.Prepare(ctx, environment, a, execution, private)
		if e != nil {
			return e
		}
		return use(ctx, platforms.PreparedAccount{Values: values, Transport: transport})
	}
	execute := func(ctx context.Context, args ...string) (data []byte, e error) {
		e = prepare(ctx, func(use context.Context, p platforms.PreparedAccount) error {
			var out, diagnostic bytes.Buffer
			code := (tool.Process{Definition: execution, Values: p.Values, Output: &out, Error: &diagnostic}).Run(use, args)
			data = append([]byte(nil), out.Bytes()...)
			record("cli", map[string]any{"args": args, "exit": code, "stdout": out.String(), "stderr": diagnostic.String()})
			if code != 0 {
				return errors.New("native operation failed; inspect private receipt")
			}
			return nil
		})
		return data, e
	}
	access := platforms.SelectionAccess{Account: a, Execute: execute, WithPrepared: prepare}
	var nativeRoot int64
	create := func(label string, parent int64) int64 {
		args := []string{"--json", "--repo", repo, "issue", "create", "Task probe " + filepath.Base(output) + " " + label, "--kind", "task", "--body", "Isolated formal adapter acceptance. No worker or code changes.", "--idempotency-key", "task-probe-" + filepath.Base(output) + "-" + label}
		if parent == 0 {
			args[7] = "epic"
		} else {
			args = append(args, "--parent", strconv.FormatInt(parent, 10))
		}
		data, e := execute(t.Context(), args...)
		var i native.TaskIssue
		if e != nil || json.Unmarshal(data, &i) != nil || i.Repo != repo || i.Number <= 0 {
			t.Fatal("create outcome unconfirmed; inspect receipt before retry")
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			data, e := execute(ctx, "--json", "--repo", repo, "issue", "show", strconv.FormatInt(i.Number, 10))
			var current native.TaskIssue
			if e != nil || json.Unmarshal(data, &current) != nil || current.Claim != nil || current.Submission != nil {
				t.Error("isolated task cleanup blocked by unknown occupancy")
				return
			}
			if current.State == "open" {
				if _, e := execute(ctx, "--json", "--repo", repo, "issue", "close", strconv.FormatInt(i.Number, 10), "--not-planned"); e != nil {
					t.Error("isolated task cleanup failed")
				}
			}
		})
		return i.Number
	}
	nativeRoot = create("epic", 0)
	pre, n := create("predecessor", nativeRoot), create("candidate", nativeRoot)
	if _, err := execute(t.Context(), "--json", "--repo", repo, "issue", "dep", "add", strconv.FormatInt(n, 10), "--blocked-by", strconv.FormatInt(pre, 10)); err != nil {
		t.Fatal(err)
	}
	ref := taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: repo, NativeID: strconv.FormatInt(nativeRoot, 10)}
	factsInterface, err := Definition().Collaboration.Facts(access, ref)
	if err != nil {
		t.Fatal(err)
	}
	facts := factsInterface.(*TaskFacts)
	observation, err := facts.ReadScope(t.Context(), taskapi.Scope{Root: ref, Limit: 10})
	if err != nil || observation.Truncated || len(observation.Tasks) != 3 {
		t.Fatal("formal task-source scope read failed", err)
	}
	resolved := false
	for _, task := range observation.Tasks {
		if task.Ref.NativeID == strconv.FormatInt(n, 10) {
			for _, edge := range task.Relations {
				resolved = edge.Target != nil && edge.Target.Provider == "scion" && edge.Target.Instance == origin && edge.Target.Scope == repo && edge.Target.NativeID == strconv.FormatInt(pre, 10) && edge.UnresolvedTargetID == ""
			}
		}
	}
	if !resolved {
		t.Fatal("formal task source did not resolve exact native dependency identity")
	}
	if bounded, e := facts.ReadScope(t.Context(), taskapi.Scope{Root: ref, Limit: 2}); e != nil || !bounded.Truncated {
		t.Fatal("bounded scope silently became complete", e)
	}
	ready, err := facts.Ready(t.Context(), taskapi.Scope{Root: ref, Limit: 10})
	if err != nil || len(ready.Tasks) != 1 || ready.Tasks[0].Ref.NativeID != strconv.FormatInt(pre, 10) {
		t.Fatal("formal ready did not retain Hub dependency semantics", err)
	}
	retain := func(lease native.TaskLease) {
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			i, e := facts.native.Inspect(ctx, lease.Number, &lease)
			if e != nil {
				t.Error("private owner cleanup inspection failed")
				return
			}
			if i.Ownership == native.TaskOwned && i.Issue.Claim != nil {
				if _, e := facts.native.Transition(ctx, lease, native.TaskRelease, 0, ""); e != nil {
					t.Error("private owner cleanup failed")
				}
			}
		})
	}
	p, err := facts.native.Acquire(t.Context(), pre, "Task probe formal adapter")
	if err != nil {
		t.Fatal(err)
	}
	retain(p.Lease())
	if _, err := facts.native.Transition(t.Context(), p.Lease(), native.TaskCloseCompleted, 0, ""); err != nil {
		t.Fatal("formal native fenced predecessor close failed", err)
	}
	ready, err = facts.Ready(t.Context(), taskapi.Scope{Root: ref, Limit: 10})
	if err != nil || len(ready.Tasks) != 1 || ready.Tasks[0].Ref.NativeID != strconv.FormatInt(n, 10) {
		t.Fatal("fenced completion did not unlock candidate", err)
	}
	first, err := facts.native.Acquire(t.Context(), n, "Task probe formal A")
	if err != nil {
		t.Fatal(err)
	}
	retain(first.Lease())
	if _, err := facts.native.Transition(t.Context(), first.Lease(), native.TaskRelease, 0, ""); err != nil {
		t.Fatal(err)
	}
	second, err := facts.native.Acquire(t.Context(), n, "Task probe formal B")
	if err != nil {
		t.Fatal(err)
	}
	retain(second.Lease())
	if _, err := facts.native.Transition(t.Context(), first.Lease(), native.TaskCloseCompleted, 0, ""); !errors.Is(taskError(err), taskapi.ErrOwnershipLost) {
		t.Fatal("formal old-owner error lost its type", err)
	}
	count := closeCalls.Load()
	loseClose.Store(true)
	if _, err := facts.native.Transition(t.Context(), second.Lease(), native.TaskCloseCompleted, 0, ""); !errors.Is(taskError(err), taskapi.ErrOutcomeUnknown) {
		t.Fatal("lost close response became definite failure/success", err)
	}
	if closeCalls.Load() != count+1 {
		t.Fatal("formal adapter retried unknown write")
	}
	final, err := facts.ReadScope(t.Context(), taskapi.Scope{Root: ref, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	completed := false
	for _, task := range final.Tasks {
		if task.Ref.NativeID == strconv.FormatInt(n, 10) {
			completed = task.State == taskapi.Completed && !task.Claimed
		}
	}
	if !completed {
		t.Fatal("formal facts could not reconcile unknown close outcome")
	}
	data, _ := json.Marshal(final)
	if bytes.Contains(data, []byte(second.RunID)) || bytes.Contains(data, []byte("fencing")) {
		t.Fatal("formal task facts leaked private claim")
	}
	record("result", map[string]any{"status": "passed", "root": nativeRoot, "exact_dependency_identity": true, "native_ready": true, "bounded_scope": true, "stale_fence_rejected": true, "lost_close_response_reconciled_without_retry": true, "workers_started": 0})
}

type taskAdapterTransport func(*http.Request) (*http.Response, error)

func (f taskAdapterTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
