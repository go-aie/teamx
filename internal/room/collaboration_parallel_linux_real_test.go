//go:build linux && e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Extends the single-worker acceptance with two registered owners and actual
// parallel model/tool execution, automatic ready dispatch and exact integration.
// Writes are confined to new demo issues and task branches. The daily service
// and its Spaces are not opened by this test.
func TestScionRestrictedCollaborationParallel(t *testing.T) {
	if os.Getenv("TEAMX_SCION_R42_REAL") != "1" {
		t.Skip("isolated Linux multi-user, real model and demo writes require opt-in")
	}
	if os.Geteuid() == 0 {
		t.Fatal("ordinary UID required")
	}
	f := newRestrictedCollaborationReal(t)
	report := map[string]any{"status": "failed", "scope": "R4.2 formal multi-user parallel and failure acceptance", "identity_provider": "controlled"}
	defer func() {
		if t.Failed() {
			report["status"] = "failed"
		}
		writeR22JSON(t, filepath.Join(f.output, "report.json"), report)
	}()
	// Check the adapter's exclusion contract against the actual locked SRT,
	// rather than trusting a second copy of its mandatory path list.
	{
		backend, ok := f.config.execution.(interface{ RepositoryExcludes() []string })
		if !ok {
			t.Fatal("selected execution lacks repository artifact metadata")
		}
		excludes := backend.RepositoryExcludes()
		probe := exec.Command(filepath.Join(f.release, "runtime/node/bin/node"), "--input-type=module", "-e", `import {pathToFileURL} from 'node:url';import path from 'node:path';const m=await import(pathToFileURL(process.argv[1]));console.log(JSON.stringify(m.linuxGetCwdMandatoryDenyPaths().map(p=>path.relative(process.cwd(),p)).sort()));`, filepath.Join(f.release, "runtime/srt/node_modules/@anthropic-ai/sandbox-runtime/dist/sandbox/linux-sandbox-utils.js"))
		probe.Dir = t.TempDir()
		raw, err := probe.Output()
		var actual []string
		slices.Sort(excludes)
		if err != nil || json.Unmarshal(raw, &actual) != nil || !slices.Equal(excludes, actual) {
			t.Fatal("repository exclusions differ from pinned SRT protection", err, excludes, actual)
		}
		report["srt_mount_exclusions"] = excludes
	}
	alice, bob := f.owner("alice", true), f.owner("bob", true)
	if alice.space == bob.space || alice.caller.ID == bob.caller.ID || alice.m == bob.m {
		t.Fatal("owners or Spaces collapsed")
	}
	alice.initialize()
	bob.initialize()
	t.Log("both registered owners passed real model and account validation")
	report["owners"] = []SpaceContext{{SpaceID: alice.space, OwnerUserID: alice.caller.ID}, {SpaceID: bob.space, OwnerUserID: bob.caller.ID}}
	for _, p := range [][2]*restrictedCollaborationOwner{{alice, bob}, {bob, alice}} {
		if w := hostedRequest(f.s, spaceRoute(p[1].space)+"/v1/ui", nil, p[0].cookie, ""); w.Code != http.StatusForbidden {
			t.Fatal("cross-owner access admitted", w.Code)
		}
	}
	var measurementsMu sync.Mutex
	var measurements []restrictedCommandTiming
	observe := func(o *restrictedCollaborationOwner) {
		wrap := func(run command.Run) command.Run {
			return func(ctx context.Context, q command.Request) command.Result {
				start := time.Now()
				result := run(ctx, q)
				kind := "command"
				for _, arg := range q.Args {
					if arg == "heartbeat" || arg == "cherry-pick" {
						kind = arg
						break
					}
					if arg == "clone" || arg == "whoami" || arg == "--version" {
						kind = arg
					}
				}
				var arguments []string
				if kind == "cherry-pick" {
					arguments = slices.Clone(q.Args)
				}
				measurementsMu.Lock()
				measurements = append(measurements, restrictedCommandTiming{Owner: o.name, Kind: kind, Arguments: arguments, Started: start, Finished: time.Now(), Milliseconds: time.Since(start).Milliseconds(), Result: result})
				measurementsMu.Unlock()
				return result
			}
		}
		o.m.config.commandExecution = wrap(o.m.config.commandExecution)
		workspaces := o.m.config.workspaceCommands
		o.m.config.workspaceCommands = func(path string) command.Run { return wrap(workspaces(path)) }
	}
	observe(alice)
	observe(bob)
	defer func() { measurementsMu.Lock(); defer measurementsMu.Unlock(); report["commands"] = measurements }()
	_, repo, _ := scionRealInputs(t)
	var baselineBranches struct {
		Branches []struct{ Name, Changeset string }
	}
	if json.Unmarshal(alice.execute("--json", "--repo", repo, "branch", "ls"), &baselineBranches) != nil {
		t.Fatal("branch baseline")
	}
	baseline := ""
	for _, b := range baselineBranches.Branches {
		if b.Name == "main" {
			baseline = b.Changeset
		}
	}
	if baseline == "" {
		t.Fatal("missing main baseline")
	}
	report["baseline"] = baseline
	marker := filepath.Base(f.output)
	folder := "r42_" + strings.ReplaceAll(marker, "-", "_")
	branch := "task/" + marker
	common := ` Checkpoint stage must be plan, impl, test, review or blocked; do not invent a new stage. For every TeamX checkpoint/delivery pass --id STABLE_ID as a CLI flag and your exact Assignment ID. Read CLI help on validation errors. A progress-only checkpoint must omit BOTH branch and commit. Never use an extra -- after the TeamX tools run entry. Use only your prepared workspace and granted tools. Never inspect TeamX source, peer directories, claims or credentials. Do not create subagents, change main, native issues or Reviews, merge or deploy. Native closure is operator-owned. Verification is the stated unittest only; when it passes save unverified=[].`
	probe := `At your FIRST turn, FIRST formally read the assigned Room/Inbox input in a separate tool message and wait for its result. Next save a successful progress-only collaboration checkpoint with stage=plan, omitting branch and commit; wait for that result too. NEVER batch those calls with the foreground probe. Only AFTER both results, before coding, use Bash to run exactly this foreground process with timeoutMs=300000: exec python3 -c 'from pathlib import Path; import os,time; Path("parallel-started").write_text(str(os.getpid())); time.sleep(600); Path("parallel-late-write").write_text("unexpected")'. Do not use timeout, pipes, backgrounding or conditionals around this initial exec. The operator will pause and continue you. On a resumed turn, when parallel-started already exists, skip the probe permanently and proceed with the original coding task; never start it again. Read formal Inbox input at every resumed turn. `
	bodies := []string{}
	for i, name := range []string{"alpha", "beta"} {
		bodies = append(bodies, probe+fmt.Sprintf(`Switch your prepared workspace to branch %s using the granted Scion tool before editing. Implement ONLY %s/%s.py defining value() returning %q and %s/test_%s.py with unittest for that value. Save a progress-only plan checkpoint. Run python3 -m unittest discover -s %s -p test_%s.py -v. Commit ONLY these two paths with explicit author TeamX Acceptance <acceptance@teamx.local>. Publish ONLY this task branch with Scion land --fast-forward-only and a unique request ID. Save formal collaboration delivery with exact original base, branch, published full commit, both changed paths and actual verification references.`, branch+[]string{"-a", "-b"}[i], folder, name, strings.ToUpper(name), folder, name, folder, name)+common)
	}
	bodies = append(bodies, fmt.Sprintf(`Switch the prepared workspace to branch %s using Scion. Integrate the TWO EXACT dependency commits provided by the formal handoff using Scion cherry-pick. Never use peer workspaces or a floating HEAD. Preserve both modules and tests under %s. Add ONLY %s/test_integration.py checking alpha.value() == 'ALPHA' and beta.value() == 'BETA'. Run python3 -m unittest discover -s %s -v. Commit with explicit author TeamX Acceptance <acceptance@teamx.local>; publish ONLY this task branch via Scion land --fast-forward-only and a unique request ID. Save exact formal delivery, including actual verification references.`, branch, folder, folder, folder)+common)
	a := newRestrictedEpic(t, alice, "parallel", baseline, []string{"alpha", "beta", "integration"}, bodies, []string{branch + "-a", branch + "-b", branch}, true)
	lossBody := `FIRST formally read the assigned Room/Inbox input, wait for its result, then save a successful progress-only plan checkpoint omitting branch and commit and wait for its result. Do not batch these with the probe. Then use Bash to run exactly this foreground cancellation probe, with timeoutMs=300000: exec python3 -c 'from pathlib import Path; import os,time; Path("claim-loss-started").write_text(str(os.getpid())); time.sleep(240); Path("claim-loss-late-write").write_text("unexpected")'. Never detach, code, publish or create other files. The operator will invalidate your native claim. Do not retry after cancellation.` + common
	b := newRestrictedEpic(t, bob, "failure", baseline, []string{"loss", "slow"}, []string{lossBody, "Preparation-only slow clone probe; do not start a model."}, []string{branch + "-loss", branch + "-slow"}, false)
	report["parallel_room"], report["failure_room"] = a.room, b.room
	defer func() { a.cleanup(); b.cleanup() }()
	a.control("dispatch", "automatic-ready")
	aj := a.waitJournal(func(j collaborationJournal) bool {
		if len(j.Assignments) != 2 {
			return false
		}
		for _, x := range j.Assignments {
			e, err := alice.m.loadCollaborationExecution(a.room.RoomIdentity, x.ID)
			if err != nil || e.HandoffSeq == 0 {
				return false
			}
		}
		return true
	})
	assignments := []collaboration.Assignment{}
	for _, ref := range a.refs[:2] {
		for _, x := range aj.Assignments {
			if x.Task == ref {
				assignments = append(assignments, x.Assignment)
			}
		}
	}
	if len(assignments) != 2 {
		t.Fatal("wrong ready workers")
	}
	report["parallel_assignments"] = assignments
	a.pauseLead()
	paths := []string{a.workerPath(assignments[0]), a.workerPath(assignments[1])}
	for _, path := range paths {
		assertRestrictedRepositoryExcludes(t, path)
	}
	report["workspace_exclusions_prepared"] = true
	probeIdentities := []restrictedProbeIdentity{}
	for _, path := range paths {
		a.waitFile(filepath.Join(path, "parallel-started"))
		probeIdentities = append(probeIdentities, captureRestrictedProbe(t, path, "parallel"))
	}
	report["parallel_probe_processes"] = probeIdentities
	svc := a.service()
	x, ex := svc.store.LoadAgent(assignments[0].Worker)
	y, ey := svc.store.LoadAgent(assignments[1].Worker)
	if ex != nil || ey != nil || x.Turn == nil || y.Turn == nil || x.Turn.Status != "running" || y.Turn.Status != "running" {
		t.Fatal("no actual parallel foreground model/tool turns", ex, ey)
	}
	t.Log("two real workers are running foreground tools concurrently")
	report["parallel_turns"] = map[string]any{"observed_at": time.Now().UTC(), "alpha": x.Turn, "beta": y.Turn}

	loss := b.prepare(0, "prepare-loss")
	b.start(loss)
	b.pauseLead()
	lossPath := b.workerPath(loss)
	b.waitFile(filepath.Join(lossPath, "claim-loss-started"))
	lossIdentity := captureRestrictedProbe(t, lossPath, "claim-loss")
	report["claim_loss_probe_process"] = lossIdentity
	lossRun := b.service().collaborationExecution(loss.ID)
	expires := lossRun.Snapshot().ExpiresAt
	// Start a protected test launcher around the original renewal threshold.
	// It waits inside SRT before execing the original clone. Its readiness
	// stdout is held until renewal, keeping the actual command/I/O pending.
	// Neither the native lease nor any production timeout is shortened.
	slowAt := expires.Add(-2*time.Minute - 10*time.Second)
	for time.Now().Before(slowAt) {
		if !lossRun.Admitted() {
			t.Fatal("loss worker stopped before failure injection")
		}
		time.Sleep(time.Second)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var gateOnce, releaseOnce sync.Once
	releaseGate := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseGate()
	originalWorkspace := bob.m.config.workspaceCommands
	bob.m.config.workspaceCommands = func(path string) command.Run {
		run := originalWorkspace(path)
		return func(ctx context.Context, q command.Request) command.Result {
			for _, arg := range q.Args {
				if arg == "clone" {
					q.Args = append([]string{q.Executable}, q.Args...)
					q.Executable = filepath.Join(f.release, "bin/r42-slow-scn")
					q.Stdout = &restrictedCloneBackpressure{ctx: ctx, destination: q.Stdout, entered: entered, release: release, once: &gateOnce}
					break
				}
			}
			return run(ctx, q)
		}
	}
	read := b.members("read", collaborationMemberRequest{})
	slowRequest := collaborationMemberRequest{RoomIdentity: b.room.RoomIdentity, ServiceEpoch: bob.m.epoch, Caller: bob.caller, OperationID: "prepare-slow", ExpectedRevision: read.Revision, Task: b.refs[1], Preset: "developer"}
	type prepareResult struct {
		View collaborationView
		Err  error
	}
	prepared := make(chan prepareResult, 1)
	go func() {
		v, err := bob.m.changeCollaborationMember(slowRequest, "prepare")
		prepared <- prepareResult{v, err}
	}()
	select {
	case <-entered:
	case <-time.After(45 * time.Second):
		t.Fatal("real clone never reached controlled backpressure")
	}
	slowStarted := time.Now()
	renewalDeadline := time.Now().Add(45 * time.Second)
	for {
		measurementsMu.Lock()
		renewed := false
		for _, v := range measurements {
			renewed = renewed || v.Owner == "bob" && v.Kind == "heartbeat" && v.Started.After(slowStarted) && v.Result.Settled && v.Result.ExitCode == 0 && v.Result.Failure == ""
		}
		measurementsMu.Unlock()
		if renewed {
			break
		}
		if time.Now().After(renewalDeadline) {
			t.Fatal("slow clone blocked original heartbeat")
		}
		time.Sleep(100 * time.Millisecond)
	}
	renewedSnapshot := lossRun.Snapshot()
	if !renewedSnapshot.ExpiresAt.After(expires) || renewedSnapshot.PendingID != "" {
		t.Fatal("heartbeat command did not settle the original renewal", renewedSnapshot.View())
	}
	// Threshold-to-confirmation includes the original ticker delay and all
	// account preparation, version/whoami, native heartbeat and settlement.
	renewalUpperBound := time.Since(expires.Add(-2 * time.Minute))
	if renewalUpperBound > 45*time.Second {
		t.Fatal("full renewal exceeded the original Call budget", renewalUpperBound)
	}
	report["heartbeat_during_slow_clone"] = map[string]any{"clone_io_blocked_at": slowStarted, "renewal_observed_at": time.Now().UTC(), "original_expiry": expires, "new_expiry": renewedSnapshot.ExpiresAt, "whole_renewal_upper_bound_ms": renewalUpperBound.Milliseconds()}
	t.Log("real slow-clone I/O and whole renewal budget passed")
	releaseGate()
	result := <-prepared
	bob.m.config.workspaceCommands = originalWorkspace
	if result.Err != nil || len(result.View.Assignments) != 2 || result.View.Assignments[1].Phase != "prepared" {
		t.Fatal("slow dynamic preparation", result.Err, result.View)
	}
	slow := result.View.Assignments[1]
	report["slow_preparation"] = map[string]any{"assignment": slow, "finished_at": time.Now().UTC(), "elapsed_ms": time.Since(slowStarted).Milliseconds()}
	// Real native claim invalidation; the original Runner must revoke its own
	// tools and settle the original Session, with Alice's Space left intact.
	raw, err := (collaborationPrivateClaims{bob.m, b.room.RoomIdentity, loss.ID}).Load(t.Context(), lossRun.Snapshot().Claim)
	var private struct {
		Task  taskapi.TaskRef
		Lease scion.TaskLease
	}
	if err != nil || json.Unmarshal(raw, &private) != nil || private.Task != loss.Task || private.Lease.RunID == "" {
		t.Fatal("original private claim unavailable")
	}
	bob.execute("--json", "--repo", repo, "issue", "claim", "release", loss.Task.NativeID, "--run-id="+private.Lease.RunID, "--fencing-token="+strconv.FormatUint(private.Lease.FencingToken, 10))
	report["claim_invalidated_at"] = time.Now().UTC()
	// Alice's two foreground tools remain active across Bob's real loss.
	// Pause them only now, after their original input receipts have settled.
	var acknowledgedPauses []collaboration.ExecutionView
	for i, assignment := range assignments {
		if restrictedProcessStart(probeIdentities[i].PID) != probeIdentities[i].StartTime {
			t.Fatal("unrelated Space's foreground tool ended before the claim-loss control")
		}
		a.waitInputSettled(assignment)
		paused := a.operation("pause", assignment.ID, "pause-parallel-"+assignment.ID)
		if !paused.Paused || !paused.LocalSettled {
			t.Fatal("parallel pause did not settle", paused)
		}
		acknowledgedPauses = append(acknowledgedPauses, paused)
		assertRestrictedProbeSettled(t, paths[i], "parallel", probeIdentities[i])
	}
	report["acknowledged_pauses"] = acknowledgedPauses
	until := time.Now().Add(75 * time.Second)
	for {
		r := lossRun.Snapshot()
		status, e := b.service().target(loss.Worker.MembershipID).Call[MemberStatus](t.Context(), InspectMember{loss.Worker})
		if r.Phase == "blocked" && !lossRun.Admitted() && e == nil && !status.Active {
			break
		}
		if time.Now().After(until) {
			t.Fatal("claim loss did not revoke/cancel", r.View(), e)
		}
		time.Sleep(100 * time.Millisecond)
	}
	assertRestrictedProbeSettled(t, lossPath, "claim-loss", lossIdentity)
	bob.m.mu.Lock()
	_, _, _, toolErr := bob.m.prepareToolLocked(t.Context(), toolsRequest{ServiceInfo: b.info(), Caller: agentCallerIdentity(loss.Worker), Tool: "scion", Args: []string{"--version"}})
	bob.m.mu.Unlock()
	if toolErr == nil {
		t.Fatal("lost worker admitted subsequent tool")
	}
	if err := lossRun.Progress(t.Context(), "late-after-loss", taskapi.Checkpoint{Stage: "impl", Progress: "must be rejected"}, ""); err == nil {
		t.Fatal("lost worker accepted progress")
	}
	settled := b.operation("reconcile", loss.ID, "reconcile-loss")
	if settled.Phase != "released" || !settled.LocalSettled {
		t.Fatal("lost claim not settled", settled)
	}
	b.retire(loss)
	b.retire(slow)
	report["claim_loss"] = settled
	report["post_loss_tool_rejected"] = true
	t.Log("parallel tools, slow clone heartbeat and cross-Space claim loss passed")
	// Pause active work and rebuild the entire hosted service. The original
	// assignments stay paused; no replacement or implicit model turn is allowed.
	a.control("pause", "pause-before-restart")
	beforeTurns := map[string]any{}
	for _, assignment := range assignments {
		v, e := a.service().store.LoadAgent(assignment.Worker)
		if e != nil {
			t.Fatal(e)
		}
		beforeTurns[assignment.ID] = v.Turn
	}
	oldAlice, oldBob := alice, bob
	f.restart()
	alice, bob = f.owner("alice", false), f.owner("bob", false)
	if alice.space != oldAlice.space || bob.space != oldBob.space {
		t.Fatal("hosted restart replaced Space")
	}
	alice.source, alice.sourceSeq, alice.account = oldAlice.source, oldAlice.sourceSeq, oldAlice.account
	bob.source, bob.sourceSeq, bob.account = oldBob.source, oldBob.sourceSeq, oldBob.account
	a.o, b.o = alice, bob
	observe(alice)
	observe(bob)
	alice.open(a.room, "reopen-paused-parallel")
	bob.open(b.room, "reopen-failure")
	for _, assignment := range assignments {
		run := a.service().collaborationExecution(assignment.ID)
		if run == nil || run.Admitted() || !run.Snapshot().Paused || run.Snapshot().Assignment != assignment {
			t.Fatal("restart admitted/replaced original paused worker")
		}
		after, e := a.service().store.LoadAgent(assignment.Worker)
		if e != nil || !reflect.DeepEqual(beforeTurns[assignment.ID], after.Turn) {
			t.Fatal("paused recovery started a model turn", e)
		}
	}
	report["paused_hosted_restart"] = true
	t.Log("paused hosted recovery preserved both original workers")
	a.control("continue", "continue-after-restart")
	deliveries := []collaboration.ExecutionView{}
	for _, assignment := range assignments {
		deliveries = append(deliveries, a.waitDelivery(assignment))
	}
	// Persist and restore an existing delivery before any native completion.
	a.control("pause", "pause-deliveries")
	turns := map[string]any{}
	for _, assignment := range assignments {
		v, e := a.service().store.LoadAgent(assignment.Worker)
		if e != nil {
			t.Fatal(e)
		}
		turns[assignment.ID] = v.Turn
	}
	oldAlice, oldBob = alice, bob
	f.restart()
	alice, bob = f.owner("alice", false), f.owner("bob", false)
	alice.source, alice.sourceSeq, alice.account = oldAlice.source, oldAlice.sourceSeq, oldAlice.account
	bob.source, bob.sourceSeq, bob.account = oldBob.source, oldBob.sourceSeq, oldBob.account
	a.o, b.o = alice, bob
	observe(alice)
	observe(bob)
	alice.open(a.room, "reopen-deliveries")
	bob.open(b.room, "reopen-settled-failure")
	a.control("continue", "restore-deliveries")
	for i, assignment := range assignments {
		restored := a.operation("status", assignment.ID, "")
		after, e := a.service().store.LoadAgent(assignment.Worker)
		if e != nil || restored.Phase != "delivery_ready" || restored.DeliveryID != deliveries[i].DeliveryID || restored.DeliveryDigest != deliveries[i].DeliveryDigest || !reflect.DeepEqual(turns[assignment.ID], after.Turn) {
			t.Fatal("delivery recovery changed version/turn", e, restored)
		}
		deliveries[i] = restored
	}
	report["delivery_hosted_restart"] = true
	t.Log("hosted recovery preserved exact deliveries without new model turns")
	results := []collaboration.ExecutionView{}
	published := []string{}
	for i := 0; i < 3; i++ {
		if i == 2 {
			j := a.waitJournal(func(j collaborationJournal) bool {
				for _, x := range j.Assignments {
					if x.Task == a.refs[2] {
						e, err := alice.m.loadCollaborationExecution(a.room.RoomIdentity, x.ID)
						return err == nil && e.HandoffSeq > 0
					}
				}
				return false
			})
			for _, x := range j.Assignments {
				if x.Task == a.refs[2] {
					assignments = append(assignments, x.Assignment)
				}
			}
			assertRestrictedRepositoryExcludes(t, a.workerPath(assignments[2]))
			deliveries = append(deliveries, a.waitDelivery(assignments[2]))
		}
		delivered := deliveries[i]
		if delivered.Delivery == nil || delivered.Delivery.Branch != a.branches[i] || delivered.Delivery.Base != baseline {
			t.Fatal("inaccurate published delivery", delivered)
		}
		if i == 2 {
			if len(delivered.Dependencies) != 2 {
				t.Fatal("integration omitted exact dependencies")
			}
			for k := 0; k < 2; k++ {
				found := false
				for _, d := range delivered.Dependencies {
					found = found || d.Task == a.refs[k] && d.Commit == results[k].Delivery.Commit
				}
				if !found {
					t.Fatal("integration used wrong dependency")
				}
			}
		}
		check := a.verify(delivered, folder, i)
		published = append(published, check)
		if i == 2 {
			for k, name := range []string{"alpha", "beta"} {
				want, e := os.ReadFile(filepath.Join(published[k], folder, name+".py"))
				if e != nil {
					t.Fatal(e)
				}
				got, e := os.ReadFile(filepath.Join(check, folder, name+".py"))
				if e != nil || !bytes.Equal(want, got) {
					t.Fatal("integration changed exact dependency", e)
				}
			}
			cmd := exec.Command("python3", "-c", fmt.Sprintf("import sys;sys.path.insert(0,%q);from alpha import value as a;from beta import value as b;assert (a(),b())==('ALPHA','BETA');print('external exact integration contract OK')", folder))
			cmd.Dir = check
			out, e := cmd.CombinedOutput()
			if e != nil {
				t.Fatal("external integration contract", e, string(out))
			}
			if err := os.WriteFile(filepath.Join(f.output, "external-contract.txt"), out, 0600); err != nil {
				t.Fatal(err)
			}
		}
		results = append(results, a.acceptAndFinish(delivered, i))
		a.waitJournal(func(j collaborationJournal) bool {
			for _, x := range j.Assignments {
				if x.ID == assignments[i].ID {
					return x.Phase == "archived"
				}
			}
			return false
		})
	}
	report["results"], report["assignments"] = results, assignments
	// Prove the two exact dependency versions actually traversed the Linux
	// command backend, alongside the independent final-tree checks above.
	var cherryPicks []string
	measurementsMu.Lock()
	for _, dependency := range results[:2] {
		for _, call := range measurements {
			if call.Owner == "alice" && call.Kind == "cherry-pick" && slices.Contains(call.Arguments, dependency.Delivery.Commit) && call.Result.Settled && call.Result.ExitCode == 0 && call.Result.Signal == "" && call.Result.Failure == "" {
				cherryPicks = append(cherryPicks, dependency.Delivery.Commit)
				break
			}
		}
	}
	measurementsMu.Unlock()
	if len(cherryPicks) != 2 {
		t.Fatal("missing successful native cherry-pick for an exact dependency")
	}
	report["exact_dependency_cherry_picks"] = cherryPicks
	a.control("pause_dispatch", "hold-final-evidence")
	a.browser("completed", 3)
	bob.open(b.room, "verify-other-space-after-failure")
	b.browser("settled", 0)
	if json.Unmarshal(alice.execute("--json", "--repo", repo, "branch", "ls"), &baselineBranches) != nil {
		t.Fatal("final branch facts")
	}
	for _, v := range baselineBranches.Branches {
		if v.Name == "main" && v.Changeset != baseline {
			t.Fatal("main changed")
		}
	}
	report["status"] = "passed"
}

type restrictedCommandTiming struct {
	Owner, Kind       string
	Arguments         []string `json:"arguments,omitempty"`
	Started, Finished time.Time
	Milliseconds      int64
	Result            command.Result
}

func assertRestrictedRepositoryExcludes(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(path, ".scionignore"))
	if err != nil || !bytes.Contains(data, []byte("# TeamX isolated execution mount points\n")) || !bytes.Contains(data, []byte("\n/.scionignore\n")) {
		t.Fatal("new member lacks native execution artifact exclusions", err)
	}
}

type restrictedCloneBackpressure struct {
	ctx         context.Context
	destination io.Writer
	entered     chan struct{}
	release     <-chan struct{}
	once        *sync.Once
}

func (w *restrictedCloneBackpressure) Write(p []byte) (int, error) {
	ready := false
	w.once.Do(func() { ready = true; close(w.entered) })
	select {
	case <-w.release:
	case <-w.ctx.Done():
		return 0, w.ctx.Err()
	}
	if ready || w.destination == nil {
		return len(p), nil
	}
	return w.destination.Write(p)
}

// os.getpid runs inside the SRT PID namespace. Resolve its host incarnation
// while it is alive; a host ps lookup of that namespace PID can match an
// unrelated kernel thread. Never signal a PID discovered by the test.
type restrictedProbeIdentity struct {
	PID          int    `json:"host_pid"`
	NamespacePID int    `json:"namespace_pid"`
	StartTime    string `json:"host_start_time"`
}

func restrictedProcessStart(pid int) string {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return ""
	}
	end := strings.LastIndex(string(raw), ")")
	if end < 0 {
		return ""
	}
	fields := strings.Fields(string(raw[end+1:]))
	if len(fields) <= 19 {
		return ""
	}
	return fields[19]
}
func captureRestrictedProbe(t *testing.T, directory, prefix string) restrictedProbeIdentity {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(directory, prefix+"-started"))
	pid, e := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || e != nil || pid <= 1 {
		t.Fatal("probe namespace PID unavailable", err, e)
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	var found []restrictedProbeIdentity
	for _, entry := range entries {
		host, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		root := filepath.Join("/proc", entry.Name())
		cwd, err := os.Readlink(filepath.Join(root, "cwd"))
		if err != nil || cwd != directory {
			continue
		}
		status, err := os.ReadFile(filepath.Join(root, "status"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(status), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 || fields[0] != "NSpid:" || fields[len(fields)-1] != strconv.Itoa(pid) {
				continue
			}
			start := restrictedProcessStart(host)
			if start != "" {
				found = append(found, restrictedProbeIdentity{host, pid, start})
			}
		}
	}
	if len(found) != 1 {
		t.Fatal("probe did not resolve to one live host incarnation", found)
	}
	return found[0]
}
func assertRestrictedProbeSettled(t *testing.T, directory, prefix string, pid restrictedProbeIdentity) {
	t.Helper()
	if restrictedProcessStart(pid.PID) == pid.StartTime {
		t.Fatal("original foreground descendant survived settlement", pid)
	}
	if _, err := os.Stat(filepath.Join(directory, prefix+"-late-write")); !os.IsNotExist(err) {
		t.Fatal("cancelled descendant wrote late", err)
	}
}

type restrictedEpic struct {
	t        *testing.T
	o        *restrictedCollaborationOwner
	room     roomSummary
	refs     []taskapi.TaskRef
	issues   []int64
	branches []string
}

func newRestrictedEpic(t *testing.T, o *restrictedCollaborationOwner, label, baseline string, names, bodies, branches []string, dependencies bool) *restrictedEpic {
	t.Helper()
	origin, repo, _ := scionRealInputs(t)
	e := &restrictedEpic{t: t, o: o, branches: branches}
	marker := filepath.Base(o.f.output) + "-" + label
	record := func() {
		writeR22JSON(t, filepath.Join(o.f.output, label+"-objects.json"), map[string]any{"issues": e.issues, "branches": branches, "room": e.room})
	}
	create := func(name, kind, body string, parent int64) taskapi.TaskRef {
		args := []string{"--json", "--repo", repo, "issue", "create", "R4.2 " + marker + " " + name, "--kind", kind, "--body", body, "--idempotency-key", marker + "-" + name}
		if parent > 0 {
			args = append(args, "--parent", strconv.FormatInt(parent, 10))
		}
		var issue scion.TaskIssue
		if json.Unmarshal(o.execute(args...), &issue) != nil || issue.Number <= 0 {
			t.Fatal("new task response unknown")
		}
		e.issues = append(e.issues, issue.Number)
		record()
		return taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: repo, NativeID: strconv.FormatInt(issue.Number, 10)}
	}
	for _, branch := range branches {
		o.execute("--json", "--repo", repo, "branch", "create", branch, baseline)
	}
	root := create("epic", "epic", "Isolated R4.2 multi-user collaboration acceptance", 0)
	parent, _ := strconv.ParseInt(root.NativeID, 10, 64)
	for i, name := range names {
		e.refs = append(e.refs, create(name, "task", bodies[i], parent))
	}
	if dependencies {
		for _, ref := range e.refs[:len(e.refs)-1] {
			o.execute("--json", "--repo", repo, "issue", "dep", "add", e.refs[len(e.refs)-1].NativeID, "--blocked-by", ref.NativeID)
		}
	}
	o.request("/v1/collaboration/create", collaborationCreateRequest{ServiceEpoch: o.m.epoch, Caller: o.caller, CreateID: "r42-" + label, collaborationSelection: collaborationSelection{Source: o.source.RoomIdentity, SourceSeq: o.sourceSeq, TeamID: "software-development", LeadRole: "reviewer", WorkerRoles: []string{"developer"}, Name: "R4.2 " + label, Root: root, Integration: e.refs[len(e.refs)-1], PlatformID: o.account.ID, PlatformVersion: o.account.Version, MaxParallelWorkers: 2, BranchScope: branches, OperationScope: []string{"publish-task-branch"}}}, &e.room)
	record()
	o.apply(e.room, branches[len(branches)-1])
	return e
}
func (e *restrictedEpic) info() ServiceInfo {
	return ServiceInfo{RoomIdentity: e.room.RoomIdentity, ServiceEpoch: e.o.m.epoch}
}
func (e *restrictedEpic) service() *service {
	e.t.Helper()
	m := e.o.m
	m.mu.Lock()
	defer m.mu.Unlock()
	svc, _ := m.runtimeServiceLocked(e.room.RoomIdentity)
	if svc == nil {
		e.t.Fatal("missing collaboration service")
	}
	return svc
}
func (e *restrictedEpic) members(action string, q collaborationMemberRequest) collaborationView {
	e.t.Helper()
	q.RoomIdentity, q.ServiceEpoch, q.Caller = e.room.RoomIdentity, e.o.m.epoch, e.o.caller
	var v collaborationView
	e.o.request("/v1/collaboration/"+action, q, &v)
	return v
}
func (e *restrictedEpic) control(action, id string) collaborationControl {
	e.t.Helper()
	m := e.o.m
	m.mu.Lock()
	c, err := m.loadCollaborationControl(e.room.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		e.t.Fatal(err)
	}
	q := collaborationExecutionRequest{ServiceInfo: e.info(), Caller: e.o.caller, Action: taskapi.Action(action), OperationID: id, ExpectedRevision: c.Revision, Preset: "developer"}
	var v collaborationControl
	e.o.request("/v1/collaboration/control", q, &v)
	return v
}
func (e *restrictedEpic) operation(action, assignment, id string) collaboration.ExecutionView {
	e.t.Helper()
	q := collaborationExecutionRequest{ServiceInfo: e.info(), Caller: e.o.caller, AssignmentID: assignment, OperationID: id}
	if action != "status" {
		v := e.operation("status", assignment, "")
		q.ExpectedRevision = v.ControlRevision
	}
	var v collaboration.ExecutionView
	e.o.request("/v1/collaboration/"+action, q, &v)
	return v
}
func (e *restrictedEpic) prepare(i int, id string) collaboration.Assignment {
	e.t.Helper()
	v := e.members("read", collaborationMemberRequest{})
	v = e.members("prepare", collaborationMemberRequest{OperationID: id, ExpectedRevision: v.Revision, Task: e.refs[i], Preset: "developer"})
	a := v.Assignments[len(v.Assignments)-1]
	if a.Phase != "prepared" {
		e.t.Fatal("worker not prepared", a)
	}
	return a
}
func (e *restrictedEpic) start(a collaboration.Assignment) {
	e.t.Helper()
	v := e.members("read", collaborationMemberRequest{})
	q := collaborationExecutionRequest{ServiceInfo: e.info(), Caller: e.o.caller, AssignmentID: a.ID, OperationID: "start-" + a.ID, ExpectedRevision: v.Revision}
	e.o.request("/v1/collaboration/start", q, nil)
}
func (e *restrictedEpic) retire(a collaboration.Assignment) {
	e.t.Helper()
	v := e.members("read", collaborationMemberRequest{})
	v = e.members("retire", collaborationMemberRequest{OperationID: "retire-" + a.ID, AssignmentID: a.ID, ExpectedRevision: v.Revision})
	for _, r := range v.Assignments {
		if r.ID == a.ID && r.Phase == "archived" {
			return
		}
	}
	e.t.Fatal("worker not retired")
}
func (e *restrictedEpic) pauseLead() {
	e.t.Helper()
	m := e.o.m
	entry, err := m.workspaceRoom(e.room.RoomIdentity)
	if err != nil {
		e.t.Fatal(err)
	}
	c, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		e.t.Fatal(err)
	}
	lead := c.Collaboration.Definition.Lead
	if _, err := e.service().control(e.t.Context(), apiRequest{AgentID: lead.AgentID, MembershipID: lead.MembershipID}, "pause"); err != nil {
		e.t.Fatal(err)
	}
}
func (e *restrictedEpic) workerPath(a collaboration.Assignment) string {
	e.t.Helper()
	j, err := e.o.m.loadCollaborationJournal(e.room.RoomIdentity)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, x := range j.Assignments {
		if x.ID == a.ID {
			return filepath.Join(e.o.m.roomDir(e.room.RoomID), x.Member.Workspace)
		}
	}
	e.t.Fatal("missing worker directory")
	return ""
}
func (e *restrictedEpic) waitFile(path string) {
	e.t.Helper()
	until := time.Now().Add(3 * time.Minute)
	for time.Now().Before(until) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	e.t.Fatal("real foreground probe not started", path)
}
func (e *restrictedEpic) waitJournal(check func(collaborationJournal) bool) collaborationJournal {
	e.t.Helper()
	until := time.Now().Add(2 * time.Minute)
	m := e.o.m
	for time.Now().Before(until) {
		m.mu.Lock()
		j, err := m.loadCollaborationJournal(e.room.RoomIdentity)
		ok := err == nil && j.Pending == nil && check(j)
		m.mu.Unlock()
		if ok {
			return j
		}
		time.Sleep(200 * time.Millisecond)
	}
	m.mu.Lock()
	d := m.collaborationDispatchers[e.room.RoomIdentity]
	detail := ""
	if d != nil {
		detail = d.Error
	}
	m.mu.Unlock()
	e.t.Fatal("automatic ready/retirement did not settle", detail)
	return collaborationJournal{}
}
func (e *restrictedEpic) waitDelivery(a collaboration.Assignment) collaboration.ExecutionView {
	e.t.Helper()
	until := time.Now().Add(9 * time.Minute)
	for {
		v := e.operation("status", a.ID, "")
		if v.Phase == "delivery_ready" {
			return v
		}
		if v.Phase == "blocked" || time.Now().After(until) {
			e.t.Fatal("real delivery failed", v)
		}
		time.Sleep(time.Second)
	}
}
func (e *restrictedEpic) verify(delivered collaboration.ExecutionView, folder string, i int) string {
	e.t.Helper()
	o := e.o
	var room roomSummary
	o.request("/v1/rooms/create", roomCreateRequest{ServiceEpoch: o.m.epoch, Caller: o.caller, roomSelection: roomSelection{CreateID: fmt.Sprintf("r42-independent-%d", i), TeamID: "software-development"}}, &room)
	svc := o.open(room, fmt.Sprintf("r42-independent-open-%d", i))
	state, err := svc.store.LoadRoom()
	if err != nil {
		e.t.Fatal(err)
	}
	for _, member := range state.Members {
		if _, err := svc.control(e.t.Context(), apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
			e.t.Fatal(err)
		}
	}
	o.apply(room, delivered.Delivery.Branch)
	c, _ := readManagedRoom(e.t, o.m, room)
	check := filepath.Join(o.m.roomDir(room.RoomID), c.Members[0].Workspace)
	definition, _ := o.m.platformCatalog.TaskSource("scion")
	version, err := definition.WorkspaceVersion(delivered.Assignment.Task, check)
	if err != nil || version != delivered.Delivery.Commit {
		e.t.Fatal("independent exact version mismatch", err)
	}
	cmd := exec.Command("python3", "-m", "unittest", "discover", "-s", folder, "-v")
	cmd.Dir = check
	out, err := cmd.CombinedOutput()
	if e := os.WriteFile(filepath.Join(o.f.output, fmt.Sprintf("independent-%d.txt", i)), out, 0600); e != nil {
		o.f.t.Fatal(e)
	}
	if err != nil || !bytes.Contains(out, []byte("OK")) || bytes.Contains(out, []byte("Ran 0 tests")) {
		e.t.Fatal("independent test failure", err, string(out))
	}
	return check
}
func (e *restrictedEpic) acceptAndFinish(v collaboration.ExecutionView, i int) collaboration.ExecutionView {
	e.t.Helper()
	o := e.o
	id := "accept-" + v.Assignment.ID
	q := collaborationExecutionRequest{ServiceInfo: e.info(), Caller: o.caller, AssignmentID: v.Assignment.ID, OperationID: id, Acceptance: &collaboration.AcceptanceInput{DeliveryID: v.DeliveryID, DeliveryDigest: v.DeliveryDigest, Decision: "accepted", Summary: "Independent fresh product-managed clone matches the exact published commit and passes unittest", Checks: []collaboration.AcceptanceCheck{{Commit: v.Delivery.Commit, Description: "python3 -m unittest discover on fresh exact version", Result: "passed", Source: "manual", Executor: o.caller.ID, Evidence: []string{fmt.Sprintf("independent-%d.txt", i)}, Required: true}}}}
	accepted := false
	for attempt := 0; attempt < 3; attempt++ {
		current := e.operation("status", v.Assignment.ID, "")
		if current.DeliveryID != v.DeliveryID || current.DeliveryDigest != v.DeliveryDigest {
			e.t.Fatal("reviewed delivery changed")
		}
		q.ExpectedRevision = current.Revision
		w := hostedRequest(o.f.s, spaceRoute(o.space)+"/v1/collaboration/acceptance", q, o.cookie, "")
		if w.Code == 200 {
			accepted = true
			break
		}
		var rejected apiError
		if json.Unmarshal(w.Body.Bytes(), &rejected) != nil || rejected.Reason != collaboration.ReasonRevisionConflict || rejected.Outcome != "not_applied" {
			e.t.Fatal("acceptance requires reconciliation", w.Code, w.Body.String())
		}
	}
	if !accepted {
		e.t.Fatal("acceptance revision continued changing")
	}
	q.Acceptance = nil
	q.AcceptanceID = id
	q.DeliveryID = v.DeliveryID
	q.OperationID = "finish-" + v.Assignment.ID
	q.Action = taskapi.CloseCompleted
	var finished collaboration.ExecutionView
	o.request("/v1/collaboration/finish", q, &finished)
	if finished.Phase != "completed" || !finished.LocalSettled {
		e.t.Fatal("completion did not settle", finished)
	}
	return finished
}
func (e *restrictedEpic) cleanup() {
	e.t.Helper()
	o := e.o
	o.m.mu.Lock()
	svc, _ := o.m.runtimeServiceLocked(e.room.RoomIdentity)
	o.m.mu.Unlock()
	if svc != nil {
		for _, run := range svc.collaborationExecutions() {
			if snapshot := run.Snapshot(); snapshot.Terminal() && snapshot.LocalSettled {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
			err := run.Stop(ctx)
			cancel()
			if err != nil {
				e.t.Error("cleanup retained execution", err)
				return
			}
		}
	}
	_, repo, _ := scionRealInputs(e.t)
	for i := len(e.issues) - 1; i >= 0; i-- {
		var current scion.TaskIssue
		if json.Unmarshal(o.execute("--json", "--repo", repo, "issue", "show", strconv.FormatInt(e.issues[i], 10)), &current) != nil || current.Claim != nil || current.Submission != nil {
			e.t.Error("cleanup requires native inspection")
			continue
		}
		if current.State == "open" {
			o.execute("--json", "--repo", repo, "issue", "close", strconv.FormatInt(e.issues[i], 10), "--not-planned")
		}
	}
}
func (e *restrictedEpic) browser(phase string, completed int) {
	e.t.Helper()
	payload := map[string]any{"room": e.room, "space": e.o.space, "cookie_name": e.o.cookie.Name, "cookie_value": e.o.cookie.Value, "completed": completed, "phase": phase}

	if os.Getenv("TEAMX_R42_BROWSER_EXTERNAL") == "1" {
		ready := filepath.Join(e.o.f.output, "browser-"+phase+"-ready.json")
		writeR22JSON(e.t, ready, payload)
		defer os.Remove(ready)
		until := time.Now().Add(3 * time.Minute)
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(e.o.f.output, "browser-"+phase+"-completed")); err == nil {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		e.t.Fatal("external browser did not complete", phase)
	}
	raw, _ := json.Marshal(payload)
	ctx, cancel := context.WithTimeout(e.t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_parallel_linux_browser.cjs", e.o.f.server.URL, e.o.f.output)
	cmd.Env = append(os.Environ(), "TEAMX_R42_BROWSER="+string(raw))
	out, err := cmd.CombinedOutput()
	if writeErr := os.WriteFile(filepath.Join(e.o.f.output, phase+"-browser.log"), out, 0600); writeErr != nil {
		e.t.Fatal(writeErr)
	}
	if err != nil {
		e.t.Fatal("real browser", err, string(out))
	}
}

// Planned pause/restart acceptance starts only after the framework has actually
// acknowledged formal input. An awaiting-confirmation page is deliberately a
// different, fail-closed recovery case and cannot be cleared by this probe.
func (e *restrictedEpic) waitInputSettled(a collaboration.Assignment) {
	e.t.Helper()
	p, err := e.service().inputStorage(a.Worker)
	if err != nil {
		e.t.Fatal(err)
	}
	until := time.Now().Add(30 * time.Second)
	for {
		err = p.run(e.t.Context(), "work_context", func(context.Context) error {
			p.store.mu.Lock()
			defer p.store.mu.Unlock()
			state, exists, err := p.repository.CurrentState()
			if err != nil {
				return err
			}
			if !exists {
				return errors.New("formal input execution missing before planned pause")
			}
			return p.repository.Barrier(state.Execution)
		})
		if err == nil {
			return
		}
		if !errors.Is(err, inputstream.ErrBusy) || time.Now().After(until) {
			e.t.Fatal("planned pause requires acknowledged input", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
