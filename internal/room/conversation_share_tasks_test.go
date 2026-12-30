package room

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
)

func sharedTaskFixture() sharedTaskFacts {
	now := time.Date(2026, 12, 30, 6, 0, 0, 0, time.UTC)
	ref := func(id string) taskapi.TaskRef {
		return taskapi.TaskRef{Provider: "builtin", Instance: "private-space", Scope: "private-plan", NativeID: id}
	}
	root, first, second, cancelled, final := ref("/set"), ref("private-a"), ref("private-b"), ref("private-c"), ref(localtasks.IntegrationID)
	lead := MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "private-room", RoomInstance: "private-instance"}, AgentID: "private-lead", MembershipID: "private-membership"}
	worker := MemberIdentity{RoomIdentity: lead.RoomIdentity, AgentID: "private-worker", MembershipID: "private-worker-member"}
	a := collaboration.Assignment{ID: "private-assignment", Task: first, Worker: worker, Phase: "prepared"}
	d := collaboration.Definition{Root: root, Tasks: []taskapi.TaskRef{root, first, second, cancelled, final}, Lead: lead, Integration: final}
	tasks := []taskapi.Task{
		{Ref: root, Kind: "epic", Title: "改进导出体验", State: taskapi.Open},
		{Ref: first, Parent: &root, Title: "生成报表", Body: "支持按月导出。", Acceptance: "空月份也要包含表头。", State: taskapi.Open, Checkpoint: &taskapi.Checkpoint{Progress: "private-checkpoint"}},
		{Ref: second, Parent: &root, Title: "检查导出结果", State: taskapi.Open, Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &first, State: taskapi.Open}}},
		{Ref: cancelled, Parent: &root, Title: "邮件通知", State: taskapi.NotPlanned},
		{Ref: final, Parent: &root, Title: "最终集成与验证", State: taskapi.Open, Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &second, State: taskapi.Open}}},
	}
	e := collaboration.Execution{Assignment: a, Phase: "delivery_ready", DeliveryID: "private-delivery", Delivery: &taskapi.Delivery{Base: "private-base", Commit: "private-head", Branch: "private-branch", VerificationRefs: []string{"private-log"}}}
	in := collaboration.ProgressInput{Now: now, Definition: d, Scope: taskapi.Observation{Root: root, Tasks: tasks, ObservedAt: now},
		Assignments: []collaboration.Assignment{a}, Executions: []collaboration.Execution{e},
		Questions: []collaboration.ProgressQuestion{{AssignmentID: a.ID, Owner: worker, ID: "private-question"}}}
	return sharedTaskFacts{in: in, names: map[string]string{a.ID: "开发者"}}
}

func TestSharedTaskPanel(t *testing.T) {
	f := sharedTaskFixture()
	before, _ := json.Marshal(f.in)
	fixed, err := f.preview("snapshot")
	if err != nil {
		t.Fatal(err)
	}
	live, err := f.preview("live")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(f.in)
	if string(before) != string(after) || !reflect.DeepEqual(fixed.Panel, live.Panel) || fixed.TaskDigest == live.TaskDigest || fixed.live != nil {
		t.Fatal("preview changed facts or confused the two modes")
	}
	// This is also the standalone reader fixture. Check the entire wire shape
	// so adding a field to an internal receipt cannot silently expand it.
	wire, err := json.MarshalIndent(fixed.Panel, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/conversation_share_tasks.json")
	if err != nil || string(wire)+"\n" != string(want) {
		t.Fatalf("unexpected reader JSON: %v\n%s", err, wire)
	}
	for _, preview := range []sharedTaskPreview{fixed, live} {
		b, err := json.Marshal(preview)
		if err != nil || strings.Contains(string(b), "private-") {
			t.Fatal("internal data in preview", string(b), err)
		}
	}
	f.in.Now = f.in.Now.Add(time.Second)
	f.in.Scope.ObservedAt = f.in.Now
	f.in.Scope.Tasks[1].Checkpoint.Progress = "private-change"
	f.in.JournalRevision++
	again, err := f.preview("snapshot")
	if err != nil || again.TaskDigest != fixed.TaskDigest || again.Panel.Version != fixed.Panel.Version {
		t.Fatal("poll or hidden change invalidated preview", err)
	}
	f.in.Questions[0].Answered = true
	e := &f.in.Executions[0]
	e.Phase, e.LocalSettled, e.AcceptedBy = "completed", true, "private-accepted"
	e.Verification = &taskapi.DeliveryVerification{Commit: e.Delivery.Commit, Base: e.Delivery.Base}
	f.in.Scope.Tasks[1].State = taskapi.Completed
	f.in.Scope.Tasks[2].Relations[0].State = taskapi.Completed
	f.names[e.Assignment.ID] = "复核员"
	changed, err := f.preview("snapshot")
	if err != nil || changed.TaskDigest == fixed.TaskDigest || changed.Panel.Version == fixed.Panel.Version || changed.Panel.Counts["completed"] != 1 || len(changed.Panel.Tasks[2].BlockedBy) != 0 || fixed.Panel.Tasks[1].Stage != "awaiting_acceptance" || fixed.Panel.Tasks[1].Assignee != "开发者" {
		t.Fatal("snapshot drift or missing completion", changed, err)
	}
	continued, err := f.preview("live")
	if err != nil || continued.TaskDigest != live.TaskDigest {
		t.Fatal("allowed progress invalidated live confirmation", err)
	}
	f.in.Definition.Lead.RoomInstance += "other"
	other, err := f.preview("live")
	if err != nil || other.TaskDigest == live.TaskDigest {
		t.Fatal("confirmation not bound to Room", err)
	}
}

func TestSharedTaskLiveScope(t *testing.T) {
	f := sharedTaskFixture()
	preview, err := f.preview("live")
	if err != nil {
		t.Fatal(err)
	}
	tasks := f.in.Scope.Tasks
	tasks[1].Title, tasks[1].Body, tasks[1].Acceptance = "private-edit", "private-body", "private-acceptance"
	edited, err := f.preview("live")
	if err != nil || edited.TaskDigest == preview.TaskDigest {
		t.Fatal("changed text not bound to confirmation", err)
	}
	newTask := tasks[2]
	newTask.Ref.NativeID = "private-new"
	newTask.Parent = &tasks[1].Ref
	f.in.Definition.Tasks = append(f.in.Definition.Tasks, newTask.Ref)
	f.in.Scope.Tasks = append(tasks, newTask)
	slices.Reverse(f.in.Scope.Tasks)
	panel, err := f.livePanel(preview.live)
	if err != nil || !reflect.DeepEqual(panel, preview.Panel) {
		t.Fatal("live share expanded or renumbered", panel, err)
	}
	foreign := f.in.Definition.Tasks[1]
	foreign.Scope = "private-other"
	for i := range f.in.Scope.Tasks {
		row := &f.in.Scope.Tasks[i]
		if row.Ref == f.in.Definition.Tasks[2] {
			row.Relations = []taskapi.Relation{{Kind: "blocked_by", Target: &foreign}, {Kind: "blocked_by", Target: &newTask.Ref}, {Kind: "blocked_by", UnresolvedTargetID: "private-a"}}
		}
	}
	panel, err = f.livePanel(preview.live)
	if err != nil || !panel.Tasks[2].ExternalDependency || len(panel.Tasks[2].DependsOn) != 0 || len(panel.Tasks[2].BlockedBy) != 0 || panel.Tasks[2].Stage != "unknown" {
		t.Fatal("external edge resolved by short ID", panel, err)
	}
	for i := range f.in.Scope.Tasks {
		if f.in.Scope.Tasks[i].Ref == f.in.Definition.Tasks[1] {
			f.in.Scope.Tasks[i].Ref = foreign
		}
	}
	f.in.Definition.Tasks[1] = foreign
	panel, err = f.livePanel(preview.live)
	if err != nil || panel.Tasks[1].Stage != "unknown" || panel.Tasks[1].Assignee != "" || panel.Tasks[1].Delivery != nil || panel.Unclassified != 1 {
		t.Fatal("lost identity retained dynamic data", panel, err)
	}
}

func TestSharedTaskProgressUnavailable(t *testing.T) {
	f := sharedTaskFixture()
	f.in.Scope.Tasks[2].Relations = nil
	p, err := f.preview("live")
	if err != nil {
		t.Fatal(err)
	}
	f.in.Now = f.in.Now.Add(time.Minute)
	stale, err := f.livePanel(p.live)
	if err != nil || !stale.Stale || stale.Tasks[2].Stage != "unknown" || stale.ObservedAt.IsZero() || stale.Version == p.Panel.Version {
		t.Fatal("expired observation reported as current", stale, err)
	}
	f.in.Scope = taskapi.Observation{}
	if _, err := f.preview("live"); err != errShareTasksUnavailable {
		t.Fatal("authorized unseen tasks", err)
	}
	f = sharedTaskFixture()
	f.in.Scope.Tasks = append(f.in.Scope.Tasks, f.in.Scope.Tasks[1])
	if _, err := f.preview("snapshot"); err != errShareTasksUnavailable {
		t.Fatal("ambiguous observation accepted", err)
	}
	partial, err := f.livePanel(p.live)
	if err != nil || partial.Unclassified != 1 || partial.Tasks[1].Title != "生成报表" ||
		partial.Tasks[1].Delivery != nil || partial.Tasks[1].Assignee != "" || partial.Tasks[2].Parent != 1 {
		t.Fatal("ambiguous identity was selected or affected unrelated text", partial, err)
	}
}

func TestSharedTaskLimits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*collaboration.ProgressInput)
	}{
		{"tasks", func(in *collaboration.ProgressInput) {
			in.Definition.Tasks = make([]taskapi.TaskRef, collaboration.MaxTasks+1)
		}},
		{"relations", func(in *collaboration.ProgressInput) {
			in.Scope.Tasks[1].Relations = make([]taskapi.Relation, maxSharedTaskRelations+1)
		}},
		{"text", func(in *collaboration.ProgressInput) {
			in.Scope.Tasks[1].Body = strings.Repeat("x", maxSharedTaskText+1)
		}},
		{"encoded", func(in *collaboration.ProgressInput) {
			for i := range in.Scope.Tasks {
				in.Scope.Tasks[i].Body = strings.Repeat("<", maxSharedTaskText)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := sharedTaskFixture()
			tc.change(&f.in)
			if _, err := f.preview("snapshot"); err != errShareTasksLimit {
				t.Fatal("expected explicit limit", err)
			}
		})
	}
}

func TestSharedTaskReviewAndMerge(t *testing.T) {
	f := sharedTaskFixture()
	f.in.Definition.CodePolicy = &collaboration.CodePolicy{}
	e := &f.in.Executions[0]
	e.Phase, e.LocalSettled = "awaiting_review", true
	s := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{NativeID: "private-review"}, Head: codeapi.VersionRef{ID: e.Delivery.Commit}, State: codeapi.ReviewOpen, Token: "private-token", ObservedAt: f.in.Now}
	e.CodeReviews = []collaboration.CodeReview{{State: "saved", Snapshot: &s}}
	e.CodeReviewObservation = &codeapi.ReviewObservation{Snapshot: s, Gates: []codeapi.ReviewGate{{Code: codeapi.NativeApprovalRequired, State: "waiting", Approvers: []string{"private-account"}}}}
	e.CodeTransitions = []collaboration.CodeTransition{{State: "applied", Request: taskapi.AuthorityTransition{Action: taskapi.EnterReview}}}
	preview, err := f.preview("live")
	if err != nil {
		t.Fatal(err)
	}
	review := preview.Panel.Tasks[1]
	if review.Stage != "awaiting_review" || review.Review != "open" || !slices.Contains(review.Blockers, codeapi.NativeApprovalRequired) {
		t.Fatal("approval gate missing", review)
	}
	e.CodeReviewObservation.Gates = nil
	e.CodeReviewObservation.MergeAllowed = true
	open, err := f.livePanel(preview.live)
	if err != nil || open.Version == preview.Panel.Version || slices.Contains(open.Tasks[1].Blockers, codeapi.NativeApprovalRequired) {
		t.Fatal("review-only update missed", open, err)
	}
	result := codeapi.VersionRef{ID: "private-result"}
	e.CodeMerges = []collaboration.CodeMerge{{State: codeapi.MergeApplied, Request: codeapi.MergeRequest{RequestID: "private-merge"}, Receipt: &codeapi.MergeResult{Snapshot: s, Result: &result}}}
	merged, err := f.livePanel(preview.live)
	if err != nil || merged.Tasks[1].Stage != "merged_awaiting_verification" || merged.Tasks[1].Merge != "merged" {
		t.Fatal("merge misreported", merged, err)
	}
	e.Acceptances = []collaboration.Acceptance{{AcceptanceInput: collaboration.AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: collaboration.DeliveryDigest(e.Assignment.Task, e.Delivery), Decision: "accepted", Subject: &codeapi.VerificationSubject{Stage: codeapi.VerifyResult, Snapshot: s, Version: result, MergeRequestID: "private-merge"}}}}
	verified, err := f.livePanel(preview.live)
	if err != nil || verified.Tasks[1].Stage != "merged_awaiting_task_completion" || verified.Tasks[1].Delivery.Acceptance != "accepted" || verified.Counts["completed"] != 0 {
		t.Fatal("verified merge counted as completed", verified, err)
	}
	for _, panel := range []sharedTaskPanel{preview.Panel, merged, verified} {
		raw, err := json.Marshal(panel)
		if err != nil || strings.Contains(string(raw), "private-") {
			t.Fatal("leaked delivery details", string(raw), err)
		}
	}
}
