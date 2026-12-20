package collaboration

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

func taskProgressFixture() ProgressInput {
	now := time.Now().UTC()
	root := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "root"}
	in := ProgressInput{Now: now, Definition: Definition{Root: root, Tasks: []taskapi.TaskRef{root}, Lead: identity.MemberIdentity{RoomIdentity: identity.RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "lead", MembershipID: "lead-member"}, PlatformID: "account"}, Scope: taskapi.Observation{Root: root, ObservedAt: now, Tasks: []taskapi.Task{{Ref: root, Kind: "epic", State: taskapi.Open}}}, ReadyAt: now, JournalRevision: 5, ControlRevision: 3}
	for i, id := range []string{"3", "4", "5", "6", "7", "8", "9", "10"} {
		ref := root
		ref.NativeID = id
		in.Definition.Tasks = append(in.Definition.Tasks, ref)
		task := taskapi.Task{Ref: ref, Parent: &root, Kind: "task", State: taskapi.Open, NativeState: "developing"}
		if i > 0 {
			dep := in.Definition.Tasks[1]
			if i > 3 {
				dep = in.Definition.Tasks[i-2]
			}
			task.Relations = []taskapi.Relation{{Kind: "blocked_by", Target: &dep, State: taskapi.Open}}
		}
		in.Scope.Tasks = append(in.Scope.Tasks, task)
	}
	for i, id := range []string{"old", "current"} {
		worker := in.Definition.Lead
		worker.AgentID = id
		worker.MembershipID = id + "-member"
		a := Assignment{ID: id, Task: in.Definition.Tasks[1], Worker: worker, Phase: "prepared"}
		e := Execution{Assignment: a, Phase: "delivery_ready", Revision: uint64(i + 1), DeliveryID: id + "-delivery", Delivery: &taskapi.Delivery{Base: "base", Commit: "same-commit", VerificationRefs: []string{"author test log"}}, Verification: &taskapi.DeliveryVerification{Base: "base", Commit: "same-commit"}}
		if i == 0 {
			a.Phase = "archived"
			e.Phase = "released"
			e.LocalSettled = true
			e.StopRequested = true
			e.Error = "PRIVATE_NATIVE_CREDENTIAL"
		}
		in.Assignments = append(in.Assignments, a)
		in.Executions = append(in.Executions, e)
	}
	in.Runtime = map[identity.MemberIdentity]string{in.Assignments[1].Worker: "idle"}
	in.LeadToolReason = "lead_tool_missing"
	return in
}

func TestProgressScopeFailureDoesNotClaimAuthorityLost(t *testing.T) {
	in := taskProgressFixture()
	e := &in.Executions[1]
	e.Phase, e.Error = "blocked", "task_facts_require_reconciliation"
	p := ProjectProgress(in).Tasks[1]
	if !hasProgressReason(p, "task_facts_require_reconciliation") || hasProgressReason(p, "execution_authority_unavailable") || hasProgressReason(p, "execution_error") {
		t.Fatal("scope failure mislabeled as an authority failure", p.Reasons)
	}
}

func TestCodeProgressPublicReceiptsPreserveVersionsAndIdentity(t *testing.T) {
	in := taskProgressFixture()
	d, _ := codePolicyFixture()
	in.Definition.CodePolicy = d.CodePolicy
	e := &in.Executions[1]
	e.Claim = "PRIVATE_CLAIM"
	e.CodePreparation = &CodePreparation{State: "prepared", BindingID: "PRIVATE_BINDING", Request: codeapi.PrepareRequest{RequestID: "prepare", Directory: "/PRIVATE_DIRECTORY", Base: codeapi.VersionRef{ID: "initial"}}}
	e.CodePublications = []CodePublication{{State: "published", Receipt: &codeapi.Publication{Head: codeapi.BranchHead{Version: codeapi.VersionRef{ID: "author"}}}}}
	e.CodeReviews = []CodeReview{{State: "saved", Snapshot: &codeapi.ReviewSnapshot{Token: "opaque-review-token", Head: codeapi.VersionRef{ID: "author"}}}}
	e.CodeMerges = []CodeMerge{{State: codeapi.MergeApplied, Receipt: &codeapi.MergeResult{AuthorHead: codeapi.VersionRef{ID: "author"}, TargetBefore: codeapi.VersionRef{ID: "actual-target-input"}, Result: &codeapi.VersionRef{ID: "landed-result"}}}}
	before, _ := json.Marshal(in)
	p := ProjectProgress(in).Tasks[1]
	if p.Code == nil || p.Code.Bindings != d.CodePolicy.Bindings || p.Code.Preparation.Base.ID != "initial" || p.Code.Publications[0].Receipt.Head.Version.ID != "author" || p.Code.Reviews[0].Snapshot.Token != "opaque-review-token" || p.Code.Merges[0].Receipt.TargetBefore.ID != "actual-target-input" || p.Code.Merges[0].Receipt.Result.ID != "landed-result" || p.Code.LocalSettled {
		t.Fatal(p.Code)
	}
	if p.Stage != "merged_awaiting_verification" || p.Next.Owner != "lead" || p.Next.Action != "verify_merge_result" {
		t.Fatal(p)
	}
	raw, _ := json.Marshal(p)
	for _, secret := range []string{"PRIVATE_CLAIM", "PRIVATE_BINDING", "PRIVATE_DIRECTORY"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private execution data exposed", secret)
		}
	}
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatal("projection changed execution facts")
	}
	in.Assignments = append(in.Assignments, in.Assignments[1])
	if ProjectProgress(in).Tasks[1].Code != nil {
		t.Fatal("ambiguous assignment exposed current code receipts")
	}
	in.Assignments = in.Assignments[:2]
	in.Definition.CodePolicy = nil
	if ProjectProgress(in).Tasks[1].Code != nil {
		t.Fatal("legacy workflow acquired code policy projection")
	}
}
func hasProgressReason(p TaskProgress, code string) bool {
	for _, r := range p.Reasons {
		if r.Code == code {
			return true
		}
	}
	return false
}

func TestTaskProgressCancelledTasksRetainScopeAndBlockDependencies(t *testing.T) {
	in := taskProgressFixture()
	in.Assignments, in.Executions = nil, nil
	in.Scope.Tasks[1].State = taskapi.NotPlanned
	in.Scope.Tasks[1].NativeState = "closed"
	in.Scope.Tasks[1].CloseReason = "not_planned"
	before, _ := json.Marshal(in)
	p := ProjectProgress(in)
	if p.Total != 7 || p.Cancelled != 1 || p.Counts["unknown"] != 0 || p.Counts["completed"] != 0 || p.Tasks[1].Stage != "cancelled" || p.Tasks[1].Next.Owner != "none" {
		t.Fatal("cancelled task counted as unknown or completed", p)
	}
	if p.Tasks[2].Stage != "waiting_dependencies" || !hasProgressReason(p.Tasks[2], "dependency_incomplete") || !p.Freshness.Complete {
		t.Fatal("cancellation unlocked dependency or changed frozen scope", p)
	}
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatal("projection changed scope")
	}
	for _, change := range []func(*ProgressInput){
		func(in *ProgressInput) { in.Scope.Tasks[1].Claimed = true },
		func(in *ProgressInput) { in.Scope.Tasks[1].Handoff = &taskapi.Handoff{ReviewID: "pending"} },
		func(in *ProgressInput) { in.Scope.ObservedAt = in.Now.Add(-2 * time.Minute) },
		func(in *ProgressInput) { in.Assignments = taskProgressFixture().Assignments },
	} {
		candidate := in
		candidate.Scope.Tasks = append([]taskapi.Task(nil), in.Scope.Tasks...)
		change(&candidate)
		p := ProjectProgress(candidate)
		if p.Cancelled != 0 || p.Total != 8 || p.Tasks[1].Stage == "cancelled" {
			t.Fatal("cancellation hid unresolved ownership or stale facts", p)
		}
	}
}

func TestTaskProgressEightTasksHistoricalDelivery(t *testing.T) {
	in := taskProgressFixture()
	before, _ := json.Marshal(in)
	got := ProjectProgress(in)
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatal("projection mutated owner facts")
	}
	if got.Total != 8 || got.Counts["awaiting_acceptance"] != 1 || got.Counts["waiting_dependencies"] != 7 || got.Occupied != 1 || got.Running != 0 || got.Freshness.Stale {
		t.Fatalf("wrong summary: %+v", got)
	}
	p := got.Tasks[1]
	if p.AssignmentID != "current" || p.Attempt != 2 || p.Stage != "awaiting_acceptance" || p.RuntimeState != "idle" || len(p.History) != 2 || p.History[0].Error != "execution_error" || hasProgressReason(p, "execution_error") {
		t.Fatalf("history polluted current attempt: %+v", p)
	}
	if p.Next.Owner != "operator" || p.Next.Action != "configure_lead_tool" || *p.Next.Member != in.Definition.Lead || p.Next.PlatformID != "account" {
		t.Fatal(p.Next)
	}
	if p.Delivery.RepeatsAssignmentID != "old" || !p.Delivery.VersionVerified || p.Delivery.TestEvidence != "author_reported" || p.Delivery.Acceptance != "pending" {
		t.Fatal(p.Delivery)
	}
	for i := 2; i < 5; i++ {
		if !reflect.DeepEqual(got.Tasks[i].Reasons[0].Task, &in.Definition.Tasks[1]) {
			t.Fatal("direct dependencies lost", got.Tasks[i])
		}
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "PRIVATE_NATIVE_CREDENTIAL") {
		t.Fatal("private diagnostic escaped")
	}
	in.LeadToolReason = ""
	got = ProjectProgress(in)
	if got.Tasks[1].Next.Owner != "lead" || got.OperatorItems != 0 || hasProgressReason(got.Tasks[1], "lead_tool_missing") {
		t.Fatal("repaired capability stayed blocked", got.Tasks[1])
	}
}

func TestTaskProgressCompletionAndSafety(t *testing.T) {
	for _, tc := range []struct {
		name          string
		change        func(*ProgressInput)
		stage, reason string
	}{
		{"legacy complete", func(in *ProgressInput) {
			e := &in.Executions[1]
			e.Phase = "completed"
			e.LocalSettled = true
			e.AcceptedBy = "lead"
			in.Scope.Tasks[1].State = taskapi.Completed
		}, "completed", ""},
		{"reopened", func(in *ProgressInput) {
			e := &in.Executions[1]
			e.Phase = "completed"
			e.LocalSettled = true
			e.AcceptedBy = "lead"
		}, "unknown", "completion_needs_reconciliation"},
		{"external complete active", func(in *ProgressInput) { in.Scope.Tasks[1].State = taskapi.Completed }, "unknown", "native_local_mismatch"},
		{"unknown write retains delivery", func(in *ProgressInput) { in.Executions[1].Phase = "outcome_unknown" }, "unknown", "write_outcome_unknown"},
		{"pending write retains owner", func(in *ProgressInput) { in.Executions[1].PendingID = "saved-intent" }, "unknown", "write_outcome_unknown"},
		{"finalizing", func(in *ProgressInput) { in.Executions[1].Phase = "finalizing"; in.Executions[1].PendingID = "finish" }, "finalizing", ""},
		{"settlement", func(in *ProgressInput) { in.Executions[1].Phase = "released"; in.Executions[1].StopRequested = true }, "stopping", ""},
		{"stopped settled", func(in *ProgressInput) {
			in.Executions[1].Phase = "released"
			in.Executions[1].StopRequested = true
			in.Executions[1].LocalSettled = true
		}, "stopped", "execution_released"},
		{"paused delivered", func(in *ProgressInput) { in.Executions[1].Paused = true }, "awaiting_acceptance", "execution_paused"},
		{"dual ownership", func(in *ProgressInput) { in.Assignments[0].Phase = "prepared" }, "unknown", "identity_conflict"},
		{"wrong membership", func(in *ProgressInput) { in.Executions[1].Assignment.Worker.MembershipID = "replaced" }, "unknown", "identity_conflict"},
		{"idle without delivery", func(in *ProgressInput) { in.Executions[1].Delivery = nil; in.Executions[1].Phase = "running" }, "needs_check", "no_usable_delivery"},
		{"failed worker turn", func(in *ProgressInput) {
			e := &in.Executions[1]
			e.Delivery, e.Phase, e.Turn, e.WorkID = nil, "needs_attention", 1, "work"
			in.TurnFailures = map[identity.MemberIdentity]TurnFailure{e.Assignment.Worker: {1, "work", "worker_snapshot_invalid"}}
		}, "needs_check", "worker_snapshot_invalid"},
		{"previous worker turn", func(in *ProgressInput) {
			e := &in.Executions[1]
			e.Delivery, e.Phase, e.Turn, e.WorkID = nil, "needs_attention", 2, "work"
			in.TurnFailures = map[identity.MemberIdentity]TurnFailure{e.Assignment.Worker: {1, "work", "worker_snapshot_invalid"}}
		}, "needs_check", "no_usable_delivery"},
		{"queued", func(in *ProgressInput) {
			in.Executions[1].Delivery = nil
			in.Executions[1].Phase = "running"
			in.Runtime[in.Assignments[1].Worker] = "queued"
		}, "executing", ""},
		{"native review", func(in *ProgressInput) { in.Scope.Tasks[1].Handoff = &taskapi.Handoff{ReviewID: "review"} }, "native_review", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := taskProgressFixture()
			tc.change(&in)
			p := ProjectProgress(in).Tasks[1]
			if p.Stage != tc.stage || tc.reason != "" && !hasProgressReason(p, tc.reason) {
				t.Fatalf("%+v", p)
			}
			if tc.name == "unknown write retains delivery" && p.Delivery == nil {
				t.Fatal("lost saved delivery")
			}
		})
	}
	in := taskProgressFixture()
	in.Assignments = nil
	in.Executions = nil
	in.Scope.Tasks[1].State = taskapi.Completed
	if p := ProjectProgress(in).Tasks[1]; p.Stage != "native_completed" || p.Delivery != nil {
		t.Fatal("forged local acceptance", p)
	}
	in.Scope.ObservedAt = in.Now.Add(-2 * time.Minute)
	if p := ProjectProgress(in).Tasks[1]; p.Stage == "native_completed" || !p.Freshness.Stale {
		t.Fatal("stale facts asserted success", p)
	}
}

func TestTaskProgressDispatchAfterStop(t *testing.T) {
	in := taskProgressFixture()
	in.Assignments, in.Executions = in.Assignments[:1], in.Executions[:1]
	in.Executions[0].Paused = true
	ref := in.Assignments[0].Task
	in.Dispatch = []DispatchDecision{{Task: ref, Code: "eligible", ObservedAt: in.Now}}
	in.Stopped = []taskapi.TaskRef{ref}
	if p := ProjectProgress(in).Tasks[1]; p.Stage != "stopped" || p.AssignmentID != "old" {
		t.Fatal(p)
	}
	in.Stopped = nil
	p := ProjectProgress(in).Tasks[1]
	if p.Stage != "waiting_dispatch" || p.Next.Action != "await_dispatch" || p.AssignmentID != "" || p.Delivery != nil || len(p.History) != 1 || p.History[0].AssignmentID != "old" {
		t.Fatal(p)
	}
}

func TestTaskProgressDispatchUsesOnlyObservedDecisions(t *testing.T) {
	for _, tc := range []struct {
		name, code, stage, reason string
		paused                    bool
	}{
		{"no ready", "", "not_started", "ready_unobserved", false},
		{"eligible", "eligible", "waiting_dispatch", "", false},
		{"capacity", "capacity", "waiting_dispatch", "parallel_capacity", false},
		{"version absent", "dependency_version_missing", "waiting_dependency_verification", "dependency_version_missing", false},
		{"version remote failure", "dependency_version_unavailable", "waiting_dependency_verification", "dependency_version_unavailable", false},
		{"not native ready", "native_not_ready", "not_started", "native_not_ready", false},
		{"paused ready", "eligible", "not_started", "dispatch_paused", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := taskProgressFixture()
			in.Assignments = nil
			in.Executions = nil
			in.DispatchPaused = tc.paused
			in.Dispatch = []DispatchDecision{{Task: in.Definition.Tasks[1], Code: tc.code, ObservedAt: in.Now}}
			p := ProjectProgress(in).Tasks[1]
			if p.Stage != tc.stage || tc.reason != "" && !hasProgressReason(p, tc.reason) {
				t.Fatal(p)
			}
		})
	}
	in := taskProgressFixture()
	in.Assignments = nil
	in.Executions = nil
	wrong := in.Definition.Tasks[1]
	wrong.Scope = "other-repo"
	in.Dispatch = []DispatchDecision{{Task: wrong, Code: "eligible", ObservedAt: in.Now}}
	if p := ProjectProgress(in).Tasks[1]; p.Stage == "waiting_dispatch" {
		t.Fatal("bare number matched different scope", p)
	}
	in.Dispatch[0].Task = in.Definition.Tasks[1]
	in.ReadyAt = in.Now.Add(-2 * time.Minute)
	if p := ProjectProgress(in).Tasks[1]; p.Stage == "waiting_dispatch" {
		t.Fatal("old ready used as current", p)
	}
	in.Scope.Truncated = true
	got := ProjectProgress(in)
	if !got.Freshness.Stale || got.Freshness.Complete || got.Tasks[1].Stage == "waiting_dispatch" {
		t.Fatal("partial scope passed as complete", got)
	}
}

func TestTaskProgressQuestionsAndExternalDependency(t *testing.T) {
	in := taskProgressFixture()
	in.Questions = []ProgressQuestion{{AssignmentID: "current", Owner: in.Assignments[1].Worker, ID: "public-question", Seq: 5}, {AssignmentID: "old", Owner: in.Assignments[0].Worker, ID: "old-question", Seq: 3, Answered: true}}
	p := ProjectProgress(in)
	if p.PendingAnswers != 1 || len(p.Tasks[1].Questions) != 2 || !hasProgressReason(p.Tasks[1], "human_answer_pending") {
		t.Fatal(p)
	}
	in.Questions[0].Owner.MembershipID = "wrong"
	if ProjectProgress(in).PendingAnswers != 0 {
		t.Fatal("question associated with wrong membership")
	}
	dep := in.Definition.Tasks[1]
	dep.Scope = "outside"
	in.Scope.Tasks[2].Relations[0].Target = &dep
	p = ProjectProgress(in)
	if p.Tasks[2].Stage != "unknown" || !hasProgressReason(p.Tasks[2], "dependency_outside_scope") {
		t.Fatal(p.Tasks[2])
	}
}

func TestDispatchExplanationsMatchCandidates(t *testing.T) {
	in := taskProgressFixture()
	ready := taskapi.Observation{Root: in.Scope.Root, ObservedAt: in.Now, Tasks: []taskapi.Task{in.Scope.Tasks[1]}}
	tasks, decisions, err := CandidatesExplained(in.Definition, in.Scope, ready, nil, nil, 1)
	if err != nil || len(tasks) != 1 || len(decisions) != len(in.Scope.Tasks) || decisions[0].Code != "eligible" {
		t.Fatal(tasks, decisions, err)
	}
	_, decisions, err = CandidatesExplained(in.Definition, in.Scope, ready, in.Assignments, nil, 1)
	if err != nil || decisions[0].Code != "assignment_occupied" {
		t.Fatal(decisions, err)
	}
	_, decisions, err = CandidatesExplained(in.Definition, in.Scope, ready, nil, []taskapi.TaskRef{ready.Tasks[0].Ref}, 1)
	if err != nil || decisions[0].Code != "task_stopped" {
		t.Fatal(decisions, err)
	}
	ready.Truncated = true
	if _, decisions, err = CandidatesExplained(in.Definition, in.Scope, ready, nil, nil, 1); err == nil || len(decisions) != 0 {
		t.Fatal("invalid observations retained decisions")
	}
}

func TestTaskProgressMissingScopeDoesNotInventLeafTotals(t *testing.T) {
	in := taskProgressFixture()
	in.Scope = taskapi.Observation{}
	got := ProjectProgress(in)
	if got.Total != 0 || got.Unclassified != len(in.Definition.Tasks) || got.Freshness.Complete || !got.Freshness.Stale {
		t.Fatal(got)
	}
	if got.Tasks[1].Delivery == nil || got.Tasks[1].Stage != "unknown" {
		t.Fatal("lost saved evidence or invented stage", got.Tasks[1])
	}
}

func TestTaskProgressRuntimeCountsDoNotSelectConflictingOwner(t *testing.T) {
	in := taskProgressFixture()
	in.Assignments[0].Phase = "prepared"
	for _, a := range in.Assignments {
		in.Runtime[a.Worker] = "running"
	}
	got := ProjectProgress(in)
	if got.Running != 2 || !got.RuntimeComplete || got.Tasks[1].RuntimeState != "unknown" || got.Tasks[1].AssignmentID != "" {
		t.Fatal(got)
	}
	delete(in.Runtime, in.Assignments[0].Worker)
	got = ProjectProgress(in)
	if got.Running != 1 || got.RuntimeComplete {
		t.Fatal("unknown runtime presented as a complete count", got)
	}
}

func TestTaskProgressRequiresAnObservationClock(t *testing.T) {
	in := taskProgressFixture()
	in.Now = time.Time{}
	if got := ProjectProgress(in); !got.Freshness.Stale {
		t.Fatal("missing projection clock asserted freshness")
	}
}

func TestTaskProgressTechnicalAcceptanceDoesNotImplyCompletion(t *testing.T) {
	in := taskProgressFixture()
	in.LeadToolReason = ""
	e := &in.Executions[1]
	e.Acceptances = []Acceptance{{ID: "technical", AcceptanceInput: testAcceptance(*e), Reviewer: "lead", Epoch: e.AcceptanceEpoch}}
	p := ProjectProgress(in).Tasks[1]
	if p.Stage != "accepted" || p.Next.Action != "finish_delivery" || p.Delivery.Acceptance != "accepted" || p.Native.State != taskapi.Open {
		t.Fatal(p)
	}
	e.Acceptances[0].Decision = "ready_for_review"
	p = ProjectProgress(in).Tasks[1]
	if p.Stage != "ready_for_review" || p.Next.Action != "submit_review" {
		t.Fatal(p)
	}
	e.TechnicalID = "repair"
	e.Phase = "running"
	e.TechnicalRequests = []TechnicalRequest{{ID: "repair", TechnicalInput: TechnicalInput{DeliveryID: e.DeliveryID, Kind: "rework"}}}
	p = ProjectProgress(in).Tasks[1]
	if p.Stage != "reworking" || p.Next.Owner != "worker" || p.Delivery.Acceptance != "pending" {
		t.Fatal(p)
	}
	e.TechnicalID = ""
	e.Phase = "finalizing"
	e.FinishID = "finish"
	e.FinishReceipts = map[string]FinishReceipt{"finish": {FailureStage: "version_verification"}}
	p = ProjectProgress(in).Tasks[1]
	if p.Stage != "finalizing" || p.Next.Action != "retry_finish_or_request_changes" {
		t.Fatal(p)
	}
}

func TestCompleteTaskScopeBeforeFreeze(t *testing.T) {
	root := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "1"}
	child, outside := root, root
	child.NativeID = "2"
	outside.Scope = "other"
	for name, change := range map[string]func(*taskapi.Observation){
		"foreign root":   func(o *taskapi.Observation) { o.Root = outside },
		"missing root":   func(o *taskapi.Observation) { o.Tasks = o.Tasks[1:] },
		"foreign task":   func(o *taskapi.Observation) { o.Tasks[1].Ref = outside },
		"duplicate":      func(o *taskapi.Observation) { o.Tasks[1].Ref = root },
		"missing parent": func(o *taskapi.Observation) { o.Tasks[1].Parent = &outside },
		"truncated":      func(o *taskapi.Observation) { o.Truncated = true },
		"stale":          func(o *taskapi.Observation) { o.ObservedAt = time.Now().Add(-2 * time.Minute) },
		"future":         func(o *taskapi.Observation) { o.ObservedAt = time.Now().Add(time.Hour) },
	} {
		o := taskapi.Observation{Root: root, ObservedAt: time.Now(), Tasks: []taskapi.Task{{Ref: root, Parent: &outside}, {Ref: child, Parent: &root, Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &outside}}}}}
		if !CompleteTaskScope(root, o) {
			t.Fatal("external parent of root or external dependency rejected")
		}
		change(&o)
		if CompleteTaskScope(root, o) {
			t.Error(name)
		}
	}
}
