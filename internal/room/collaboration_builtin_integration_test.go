//go:build integration || e2e

package room

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
)

func TestBuiltinDerivedIntegration(t *testing.T) {
	for _, mode := range []collaboration.SubtaskMergeMode{collaboration.SubtaskMergeAuto, collaboration.SubtaskMergeLeadReview} {
		t.Run(string(mode), func(t *testing.T) { builtinDerivedIntegration(t, mode) })
	}
}

func builtinDerivedIntegration(t *testing.T, mode collaboration.SubtaskMergeMode) {
	m, in, _, code := builtinRoomFixture(t)
	ctx := t.Context()
	owner := localtasks.Owner{RoomIdentity: in.Source, Human: in.Caller.ID, Space: m.collaborationSpaceID()}
	plan := builtinParallelPlan()
	p, err := plan.Package()
	if err != nil {
		t.Fatal(err)
	}
	first, err := m.taskSets.Apply(owner, "create", localtasks.Change{Operation: "parallel"}, p)
	if err != nil {
		t.Fatal(err)
	}
	p.Files["assets/info.txt"] = []byte("version two")
	view, err := m.taskSets.Apply(owner, "update", localtasks.Change{ID: first.ID, Expected: first.Revision}, p)
	if err != nil {
		t.Fatal(err)
	}
	archive := func(version uint64) []byte {
		t.Helper()
		p, err := m.taskSets.Read(owner, view.ID, version)
		if err != nil {
			t.Fatal(err)
		}
		data, err := p.ZIP()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	v1, v2 := archive(1), archive(2)
	root := (localtasks.Version{Owner: owner, ID: view.ID}).Root()
	api := root
	api.NativeID = "api"
	input := collaborationSelection{TaskSet: view.ID, SourceSeq: in.SourceSeq, RepositoryURL: in.Root.Instance + "/" + in.Root.Scope, MaxParallelWorkers: 1, SubtaskMergeMode: mode}
	req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &input}
	result, err := m.controlCollaborationStartup(ctx, req, "startup")
	if err != nil {
		t.Fatal(err)
	}
	card := result.(collaborationStartup)
	final := root
	final.NativeID = localtasks.IntegrationID
	if card.Selection.Integration != final || len(card.Tasks) != 5 || card.Tasks[4].Ref != final || card.Preflight == nil || card.Preflight.Check() != nil {
		t.Fatal(card)
	}
	code.finalTarget = card.Selection.CodePolicy.Target
	req.Input = nil
	req.Version = card.Version
	req.TargetBranch = card.Selection.TargetBranch
	for range 2 {
		result, err = m.controlCollaborationStartup(ctx, req, "startup-confirm")
		if err != nil || result.(collaborationStartup).Status != "completed" {
			t.Fatal(result, err)
		}
	}
	cur, err := m.taskSets.Get(owner, view.ID)
	if err != nil || cur.Room == nil || cur.Count != 3 || cur.Version != 2 || cur.Digest != view.Digest || !bytes.Equal(v1, archive(1)) || !bytes.Equal(v2, archive(2)) {
		t.Fatal(cur, err)
	}
	qExec := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: *cur.Room, ServiceEpoch: m.epoch}, Caller: in.Caller}
	_, runner, d := pauseFirstBuiltinWorker(t, m, qExec)
	if d.ID != req.OperationID || d.Integration != final || len(d.Tasks) != 5 || d.Tasks[4] != final {
		t.Fatal(d)
	}
	// Reopen at a settled boundary, with the other terminal still outstanding.
	finishBuiltinTask(t, m, *cur.Room, d, runner)
	waitDispatch(t, m, qExec, func(j collaborationJournal) bool {
		return len(j.Assignments) == 1 && j.Assignments[0].Phase == "archived"
	})
	m = restartBuiltinManager(t, m)
	svc := openRoomOK(t, m, roomSummary{RoomIdentity: *cur.Room}, "reopen-parallel")
	v, err := m.builtinRoomVersion(*cur.Room, d)
	if err != nil {
		t.Fatal(err)
	}
	facts := m.taskSets.Facts(v, *cur.Room).WithIntegration(d.Integration, collaboration.MaxTasks)
	q := taskapi.Scope{Root: root}
	scope, err := frozenBuiltinScope(ctx, facts, d, q)
	if err != nil || len(scope.Tasks) != 5 || scope.Tasks[4].Ref != final || len(scope.Tasks[4].Relations) != 2 || *scope.Tasks[4].Relations[0].Target != api || scope.Tasks[4].Relations[1].Target.NativeID != "web" {
		t.Fatal(scope, err)
	}
	qExec.ServiceEpoch = m.epoch
	for index := 1; index <= 3; index++ {
		clean := index == 3 && mode == collaboration.SubtaskMergeAuto
		base := &codeInputBackend{base: code.merge.Result.ID, commit: fmt.Sprintf("c1%064x", 100+index)}
		if clean {
			base.commit = base.base
		}
		code.codeInputBackend = base
		code.Committer = &submissionRepository{codeInputBackend: base}
		dispatchControl(t, m, qExec, "continue_dispatch", fmt.Sprintf("resume-%d", index), 0)
		waitDispatch(t, m, qExec, func(j collaborationJournal) bool {
			if len(j.Assignments) != index+1 || j.Assignments[index].Phase != "prepared" {
				return false
			}
			runner = svc.collaborationExecution(j.Assignments[index].ID)
			return builtinWorkerReadyForDelivery(runner)
		})
		dispatchControl(t, m, qExec, "pause_dispatch", fmt.Sprintf("hold-%d", index), 0)
		if (runner.Snapshot().Assignment.Task == final) != (index == 3) {
			t.Fatal("wrong final order")
		}
		deliverBuiltinTask(t, m, *cur.Room, d, runner, clean)
		waitDispatch(t, m, qExec, func(j collaborationJournal) bool { return j.Assignments[index].Phase == "archived" })
		e := runner.Snapshot()
		target := d.CodePolicy.Epic
		if index == 3 {
			target = d.CodePolicy.Target
		}
		if index == 3 && (len(e.CodePreparation.Dependencies) != 2 || e.FinalAuthorization == nil || len(e.Acceptances) != 3 || e.Acceptances[2].Subject.Version != *code.merge.Result || e.Acceptances[2].Subject.Version == code.merge.AuthorHead) {
			t.Fatal("missing integration evidence", e.View())
		}
		if code.merge.Snapshot.Target.Branch != target || e.ValidateFormat() != nil || len(e.CodePublications) != 1 || (e.CodePublications[0].Receipt.PreparedFrom != "") != clean || (base.published == 0) != clean {
			t.Fatal("wrong delivery", e.View())
		}
	}
	finalRef := "assignment:" + runner.Snapshot().Assignment.ID
	state, err := svc.store.LoadRoom()
	if err != nil || !slices.ContainsFunc(state.Messages, func(msg RoomMessage) bool {
		return msg.Event != nil && msg.Event.Kind == "delivery_ready" && msg.Event.ResultRef == finalRef && strings.Contains(msg.Text, plan.Acceptance)
	}) {
		t.Fatal("missing frozen plan acceptance in the final Lead input", err)
	}
	scope, err = frozenBuiltinScope(ctx, facts, d, q)
	if err != nil || scope.Tasks[4].State != taskapi.Completed || scope.Tasks[4].Claimed || code.merges.Load() != 4 {
		t.Fatal("final settlement", scope, err)
	}
	cur, err = m.taskSets.Get(owner, view.ID)
	if err != nil || cur.Done != 3 || len(cur.Results) != 3 || !bytes.Equal(v2, archive(2)) {
		t.Fatal(cur, err)
	}
	ui := collaborationUIRequest{TaskSource: &in.Source, collaborationMemberRequest: collaborationMemberRequest{Caller: in.Caller, ServiceEpoch: m.epoch, RoomIdentity: *cur.Room}}
	roomView, err := m.refreshCollaborationProjection(t.Context(), ui)
	if err != nil || roomView.Progress == nil || roomView.Progress.Total != 3 || roomView.Progress.Counts["completed"] != 3 || roomView.Progress.Tasks[4].AssignmentID == "" || roomView.Progress.Tasks[4].Stage != "completed" {
		t.Fatal("Room progress", roomView.Progress, err)
	}
	picker, err := m.collaborationAttentionSummary(ui)
	if err != nil || picker.Total != 3 || picker.Completed != 3 || picker.Integration == nil || picker.Integration.Stage != "completed" {
		t.Fatal("picker", picker, picker.Integration, err)
	}
	source, err := m.conversationTasks(t.Context(), ui)
	if err != nil || source.Total != 3 || source.Counts["completed"] != 3 || len(source.Progress) != 5 || source.Progress[4].Task != final {
		t.Fatal("source", source.Total, source.Counts, err)
	}
	d.Tasks = d.Tasks[:4]
	if _, err := frozenBuiltinScope(ctx, facts, d, q); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("missing frozen node", err)
	}
}
