//go:build integration || e2e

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
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func sourceEndRequest(t *testing.T, m *roomManager, target RoomIdentity, operation string) collaborationSourceEndRequest {
	t.Helper()
	m.mu.Lock()
	e, err := m.workspaceRoom(target)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	c, err := m.readWorkspaceRoomConfig(e)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	source, _ := m.runtimeServiceLocked(c.Collaboration.Definition.Source)
	control, err := m.loadCollaborationControl(target)
	m.mu.Unlock()
	if err != nil || source == nil {
		t.Fatal(err, "source not running")
	}
	message, err := callRoomWrite[PostReceipt](t.Context(), source.room, PostMessage{RoomIdentity: source.info.RoomIdentity, Caller: humanCaller, ClientMessageID: "end-linked-collaboration-" + operation, Text: "End this exact linked collaboration and retain history."})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	member := snapshot.Members[0]
	return collaborationSourceEndRequest{ServiceInfo: source.info,
		Caller:      agentCallerIdentity(MemberIdentity{RoomIdentity: source.info.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}),
		OperationID: operation, ExpectedRevision: control.Revision,
		collaborationSourceEndInput: collaborationSourceEndInput{SourceSeq: message.Seq, LaunchID: e.CreateID, Target: target}}
}

func TestCollaborationSourceEndCLIReceiptReplayAndRestart(t *testing.T) {
	m, in, native, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	originalHistory, err := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	req := sourceEndRequest(t, m, room.RoomIdentity, "end-from-source")
	body, _ := json.Marshal(req.collaborationSourceEndInput)
	args := []string{"end", "--id", req.OperationID, "--revision", fmt.Sprint(req.ExpectedRevision), "--input", "-"}
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	var view collaborationLaunchView
	if err := json.Unmarshal(out.Bytes(), &view); err != nil || view.End == nil || !view.End.Done || !view.End.ResponsibilitySettled || view.End.Pending || view.Status != "ended" || view.Room.RoomIdentity != room.RoomIdentity {
		t.Fatal(view, err, out.String())
	}
	if view.End.OperationID == req.OperationID || view.End.SourceOperationID != req.OperationID || view.End.ExpectedRevision != req.ExpectedRevision {
		t.Fatal("missing actual derived control reference", view.End)
	}
	m.mu.Lock()
	control, err := m.loadCollaborationControl(room.RoomIdentity)
	m.mu.Unlock()
	if err != nil || !control.Ended || !control.Paused || !control.DispatchPaused || control.Pending != "" {
		t.Fatal(control, err)
	}
	saved := control.Receipts[view.End.OperationID].Source
	if saved == nil || saved.HumanID != humanCaller.ID || saved.Member.RoomIdentity != in.Source || saved.SourceSeq != req.SourceSeq || saved.LaunchID != in.CreateID || saved.RequestDigest == "" {
		t.Fatal("source proof not saved on original receipt", saved)
	}
	roots := []string{m.roomDir(room.RoomID), filepath.Join(m.store.dir, "rooms.json"), native}
	before := launchStatusFiles(t, roots...)
	out.Reset()
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal("lost-response replay failed", err)
	}
	got := launchStatusCLI(t, env, "--id", in.CreateID)
	if !reflect.DeepEqual(got.End, view.End) || !reflect.DeepEqual(before, launchStatusFiles(t, roots...)) {
		t.Fatal("replay/query changed the original result")
	}
	history, err := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	if err != nil || !reflect.DeepEqual(history, originalHistory) {
		t.Fatal("end lost retained history", err)
	}
	for _, change := range []func(*collaborationSourceEndRequest){
		func(r *collaborationSourceEndRequest) { r.ExpectedRevision++ },
		func(r *collaborationSourceEndRequest) { r.SourceSeq = in.SourceSeq },
		func(r *collaborationSourceEndRequest) { r.Target.RoomInstance = "another-instance" },
		func(r *collaborationSourceEndRequest) { r.LaunchID = "another-launch" },
	} {
		bad := req
		change(&bad)
		if _, err := m.endCollaborationFromSource(t.Context(), bad); err == nil {
			t.Fatal("changed end intent accepted", bad)
		}
	}
	newInstruction := sourceEndRequest(t, m, room.RoomIdentity, "another-instruction")
	changed := req
	changed.SourceSeq = newInstruction.SourceSeq
	if _, err := m.endCollaborationFromSource(t.Context(), changed); !errors.Is(err, ErrConflict) {
		t.Fatal("same ID accepted a different genuine instruction", err)
	}
	// A second legitimate linked target must not turn the same operation ID
	// into two accepted ends, even with a fresh visible instruction and revision.
	m.mu.Lock()
	sourceService, _ := m.runtimeServiceLocked(in.Source)
	m.mu.Unlock()
	secondStart, err := callRoomWrite[PostReceipt](t.Context(), sourceService.room, PostMessage{RoomIdentity: in.Source, Caller: humanCaller, ClientMessageID: "second-target-start", Text: "Start a second linked collaboration."})
	if err != nil {
		t.Fatal(err)
	}
	secondInput := in
	secondInput.CreateID, secondInput.SourceSeq = "second-linked-target", secondStart.Seq
	secondRoom := createCollaborationRoom(t, m, secondInput)
	retargeted := sourceEndRequest(t, m, secondRoom.RoomIdentity, "second-target-end")
	retargeted.OperationID = req.OperationID
	if _, err := m.endCollaborationFromSource(t.Context(), retargeted); !errors.Is(err, ErrConflict) {
		t.Fatal("same source end ID moved to another real target", err)
	}
	secondControl, err := m.loadCollaborationControl(secondRoom.RoomIdentity)
	if err != nil || secondControl.Ended || len(secondControl.Receipts) != 0 {
		t.Fatal("retargeting changed the second target", secondControl, err)
	}
	root := m.store.dir
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, root, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	source := openRoomOK(t, restored, roomSummary{RoomIdentity: in.Source}, "source-end-restart")
	req.ServiceInfo = source.info
	before = launchStatusFiles(t, roots...)
	replay, err := restored.endCollaborationFromSource(t.Context(), req)
	if err != nil || !reflect.DeepEqual(replay.End, view.End) || !reflect.DeepEqual(before, launchStatusFiles(t, roots...)) {
		t.Fatal("restart lost receipt or changed files", replay, err)
	}
	restored.mu.Lock()
	defer restored.mu.Unlock()
	if svc, _ := restored.runtimeServiceLocked(room.RoomIdentity); svc != nil {
		t.Fatal("completed retry opened target runtime")
	}
}

func TestCollaborationSourceEndRejectsUnrelatedEvidenceAndForgedTransport(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	req := sourceEndRequest(t, m, room.RoomIdentity, "permission-end")
	for name, change := range map[string]func(*collaborationSourceEndRequest){
		"old-message":         func(r *collaborationSourceEndRequest) { r.SourceSeq = in.SourceSeq },
		"missing-message":     func(r *collaborationSourceEndRequest) { r.SourceSeq = 99999 },
		"source-room":         func(r *collaborationSourceEndRequest) { r.Target = in.Source },
		"invalid-target-path": func(r *collaborationSourceEndRequest) { r.Target.RoomID = "../../unrelated" },
		"other-source":        func(r *collaborationSourceEndRequest) { r.RoomIdentity = room.RoomIdentity },
		"stale-epoch":         func(r *collaborationSourceEndRequest) { r.ServiceEpoch = "stale" },
		"stale-membership":    func(r *collaborationSourceEndRequest) { r.Caller.MembershipID = "stale" },
		"human-caller":        func(r *collaborationSourceEndRequest) { r.Caller = humanCaller },
		"wrong-revision":      func(r *collaborationSourceEndRequest) { r.ExpectedRevision++ },
	} {
		t.Run(name, func(t *testing.T) {
			bad := req
			change(&bad)
			before := launchStatusFiles(t, m.roomDir(room.RoomID))
			if _, err := m.endCollaborationFromSource(t.Context(), bad); err == nil {
				t.Fatal("unrelated source evidence accepted")
			}
			if !reflect.DeepEqual(before, launchStatusFiles(t, m.roomDir(room.RoomID))) {
				t.Fatal("denied request changed target")
			}
		})
	}
	for _, extra := range []string{`,"caller":{"kind":"human","id":"operator"}`, `,"action":"continue"`, `,"assignment_id":"worker"`} {
		body, _ := json.Marshal(req.collaborationSourceEndInput)
		body = append(body[:len(body)-1], []byte(extra+"}")...)
		var out bytes.Buffer
		if err := runCollaborationCLI(t.Context(), []string{"end", "--id", req.OperationID, "--revision", "1"}, bytes.NewReader(body), &out, io.Discard, env); err == nil {
			t.Fatal("CLI accepted alternate authority/action", string(body))
		}
	}
	for _, args := range [][]string{{"end"}, {"end", "--id", "x"}, {"end", "--id", "x", "--revision", "1", "--assignment", "a"}, {"end", "--id", "x", "--revision", "1", "--room", room.RoomID}} {
		var out bytes.Buffer
		if err := runCollaborationCLI(t.Context(), args, strings.NewReader(`{}`), &out, io.Discard, env); err == nil {
			t.Fatal("invalid flags accepted", args)
		}
	}
	bad := req
	bad.RoomIdentity = room.RoomIdentity
	body, _ := json.Marshal(bad)
	w := accessRequest(m.config.access.wrap(m), http.MethodPost, "/v1/collaboration/source-end", env("TEAMX_EXECUTION_TOKEN"), "", string(body), nil)
	if w.Code != http.StatusForbidden {
		t.Fatal("execution credential allowed target impersonation", w.Code, w.Body.String())
	}
	// A genuine newer message from a different human still cannot end this launch.
	m.mu.Lock()
	source, _ := m.runtimeServiceLocked(in.Source)
	m.mu.Unlock()
	message, err := callRoomWrite[PostReceipt](t.Context(), source.room, PostMessage{RoomIdentity: in.Source, Caller: Caller{Author: Author{Kind: "human", ID: "different-human"}}, ClientMessageID: "other-human-end", Text: "end collaboration"})
	if err != nil {
		t.Fatal(err)
	}
	bad = req
	bad.SourceSeq = message.Seq
	if _, err := m.endCollaborationFromSource(t.Context(), bad); !errors.Is(err, ErrIdentity) {
		t.Fatal("another human acquired launch authority", err)
	}
}

func TestCollaborationSourceEndPendingDisconnectAndRetry(t *testing.T) {
	entered, cancelled, settle := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m, room, start, native := collaborationExecutionFixture(t, func(s *service, _ MemberIdentity, ctx context.Context) error {
		if s.collaborationRun != nil {
			close(entered)
		}
		<-ctx.Done()
		close(cancelled)
		<-settle
		return ctx.Err()
	}, nil)
	t.Cleanup(func() {
		select {
		case <-settle:
		default:
			close(settle)
		}
	})
	collaborationExecutionOperation(t, m, "start", start)
	<-entered
	req := sourceEndRequest(t, m, room.RoomIdentity, "end-live-source")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := m.endCollaborationFromSource(ctx, req); done <- err }()
	select {
	case <-cancelled:
	case err := <-done:
		t.Fatal("end rejected before cancellation", err)
	case <-time.After(8 * time.Second):
		t.Fatal("end did not reach original execution")
	}
	cancel() // Losing the request must not cancel the accepted control owner.
	q := collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.LaunchID}
	value, err := m.collaborationLaunchStatus(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	pending := value.(collaborationLaunchView)
	if pending.Status != "end_pending" || pending.End == nil || pending.End.Done || !pending.End.Pending || pending.End.ResponsibilitySettled {
		t.Fatal("unsettled end reported success", pending)
	}
	close(settle)
	select {
	case <-done: // The cancelled transport can fail its final read.
	case <-time.After(8 * time.Second):
		t.Fatal("accepted end did not finish after disconnect")
	}
	view, err := m.endCollaborationFromSource(t.Context(), req)
	if err != nil || view.End == nil || !view.End.Done || !view.End.ResponsibilitySettled {
		t.Fatal(view, err)
	}
	data, _ := os.ReadFile(filepath.Join(native, "task-calls"))
	if strings.Count(string(data), `"claim", "release"`) != 1 || strings.Contains(string(data), `"claim", "complete"`) {
		t.Fatal("end did not release exactly once", string(data))
	}
	record, err := m.loadCollaborationExecution(room.RoomIdentity, start.AssignmentID)
	if err != nil || !record.CanArchive() || record.Phase != "released" {
		t.Fatal(record.View(), err)
	}
}

func TestCollaborationSourceEndPausedAndSubmittedResponsibility(t *testing.T) {
	for _, phase := range []string{"paused", "submitted", "completed"} {
		for _, action := range []string{"end", "stop_task"} {
			t.Run(phase+"/"+action, func(t *testing.T) {
				m, room, start, native := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
				// The selected native CLI fixture supports explicit submission
				// release, without completing or closing the unfinished task.
				path := filepath.Join(native, "scn")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				data = bytes.Replace(data, []byte("if action=='release':\n   i.pop('claim',None);"), []byte("if action in ('release','release-submission'):\n   i.pop('submission',None);i.pop('claim',None);"), 1)
				data = bytes.Replace(data, []byte("cli.pop('claim',None);print(json.dumps(cli));sys.exit()"), []byte("cli.pop('claim',None);cli.pop('submission',None);print(json.dumps(cli));sys.exit()"), 1)
				if err := os.WriteFile(path, data, 0700); err != nil {
					t.Fatal(err)
				}
				collaborationExecutionOperation(t, m, "start", start)
				if phase == "paused" {
					pause := start
					pause.OperationID, pause.Action, pause.ExpectedRevision = "pause-before-end", "pause", 1
					if _, err := m.controlCollaboration(pause); err != nil {
						t.Fatal(err)
					}
				} else {
					delivery := collaborationTestDelivery()
					if phase == "submitted" {
						delivery.ReviewID = "9"
					}
					report := start
					report.OperationID, report.Delivery = "delivery-before-end", &delivery
					v := collaborationExecutionOperation(t, m, "delivery", report)
					finish := start
					finish.OperationID, finish.Action = "finish-before-end", taskapi.CloseCompleted
					if phase == "submitted" {
						accept := start
						accept.OperationID, accept.ExpectedRevision = "ready-before-end", v.Revision
						accept.Acceptance = &collaboration.AcceptanceInput{DeliveryID: v.DeliveryID, DeliveryDigest: v.DeliveryDigest, Decision: "ready_for_review", Summary: "Fixture author version reviewed", Checks: []collaboration.AcceptanceCheck{{Commit: delivery.Commit, Description: "Fixture independent verification", Result: "passed", Source: "manual", Executor: humanCaller.ID, Evidence: delivery.VerificationRefs, Required: true}}}
						for attempt := 0; attempt < 5; attempt++ {
							_, err = m.collaborationExecutionOperation(t.Context(), accept, "acceptance")
							if err == nil {
								break
							}
							var rejected *requestDiagnostic
							if !errors.As(err, &rejected) || rejected.Reason != collaboration.ReasonRevisionConflict || rejected.Outcome != "not_applied" {
								t.Fatal(err)
							}
							current := collaborationExecutionOperation(t, m, "status", start)
							if current.DeliveryID != v.DeliveryID || current.DeliveryDigest != v.DeliveryDigest {
								t.Fatal("reviewed delivery changed")
							}
							accept.ExpectedRevision = current.Revision
						}
						if err != nil {
							t.Fatal(err)
						}
						finish.Action, finish.AcceptanceID, finish.DeliveryID = taskapi.Submit, accept.OperationID, v.DeliveryID
					} else {
						finish = collaborationTestAccept(t, m, finish)
					}
					v = collaborationExecutionOperation(t, m, "finish", finish)
					if v.Phase != phase {
						t.Fatal(v)
					}
				}
				req := sourceEndRequest(t, m, room.RoomIdentity, "terminate-responsibility")
				if action == "end" {
					v, err := m.endCollaborationFromSource(t.Context(), req)
					if err != nil || v.End == nil || !v.End.ResponsibilitySettled {
						t.Fatal(v, err)
					}
				} else {
					stop := start
					stop.OperationID, stop.Action, stop.ExpectedRevision = "stop-original-assignment", "stop_task", req.ExpectedRevision
					if _, err := m.controlCollaboration(stop); err != nil {
						t.Fatal(err)
					}
				}
				record, err := m.loadCollaborationExecution(room.RoomIdentity, start.AssignmentID)
				if err != nil || !record.CanArchive() || phase != "completed" && record.Phase != "released" || phase == "completed" && record.Phase != "completed" {
					t.Fatal(record.View(), err)
				}
				calls, _ := os.ReadFile(filepath.Join(native, "task-calls"))
				wantRelease := "release"
				if phase == "submitted" {
					wantRelease = "release-submission"
				}
				count := strings.Count(string(calls), `"claim", "`+wantRelease+`"`)
				if phase == "completed" && count != 0 || phase != "completed" && count != 1 {
					t.Fatal("incorrect native release count", string(calls))
				}
			})
		}
	}
}

func TestCollaborationSourceEndPendingRestartPreservesOriginalIntent(t *testing.T) {
	entered := make(chan struct{})
	m, room, start, native := collaborationExecutionFixture(t, func(s *service, _ MemberIdentity, ctx context.Context) error {
		if s.collaborationRun != nil {
			close(entered)
		}
		<-ctx.Done()
		return ctx.Err()
	}, nil)
	collaborationExecutionOperation(t, m, "start", start)
	select {
	case <-entered:
	case <-time.After(8 * time.Second):
		t.Fatal("worker backend did not open")
	}
	pause := start
	pause.OperationID, pause.Action, pause.ExpectedRevision = "pause-before-interrupted-end", "pause", 1
	if _, err := m.controlCollaboration(pause); err != nil {
		t.Fatal(err)
	}
	req := sourceEndRequest(t, m, room.RoomIdentity, "interrupted-source-end")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	svc.settleCollaborationTools = func(context.Context, MemberIdentity) error { return ErrBusy }
	view, err := m.endCollaborationFromSource(t.Context(), req)
	if !errors.Is(err, ErrBusy) || view.End == nil || !view.End.Pending || view.End.Done || view.End.ResponsibilitySettled {
		t.Fatal("failed settlement lost original pending end", view, err)
	}
	svc.settleCollaborationTools = nil
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(native, "task-calls"))
	if strings.Contains(string(data), `"claim", "release"`) {
		t.Fatal("ordinary Close released paused responsibility", string(data))
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	source := openRoomOK(t, restored, roomSummary{RoomIdentity: req.RoomIdentity}, "source-interrupted-end-restart")
	req.ServiceInfo = source.info
	value, err := restored.collaborationLaunchStatus(t.Context(), collaborationLaunchStatusRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.LaunchID})
	if err != nil || value.(collaborationLaunchView).End.Done || value.(collaborationLaunchView).End.OperationID != view.End.OperationID {
		t.Fatal(value, err)
	}
	finished, err := restored.endCollaborationFromSource(t.Context(), req)
	if err != nil || finished.End == nil || !finished.End.Done || !finished.End.ResponsibilitySettled || finished.End.OperationID != view.End.OperationID {
		t.Fatal("original end did not recover", finished, err)
	}
	data, _ = os.ReadFile(filepath.Join(native, "task-calls"))
	if strings.Count(string(data), `"claim", "release"`) != 1 || strings.Count(string(data), `"claim", "2"`) != 1 {
		t.Fatal("restart duplicated responsibility", string(data))
	}
}

func TestCollaborationSourceEndUnknownReleaseRequiresOriginalReconcile(t *testing.T) {
	m, room, start, native := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	collaborationExecutionOperation(t, m, "start", start)
	path := filepath.Join(native, "scn")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The native release applies but its response is lost/invalid. Retrying the
	// source request must preserve that uncertainty instead of releasing again.
	data = bytes.Replace(data, []byte("cli.pop('claim',None);print(json.dumps(cli));sys.exit()"), []byte("cli.pop('claim',None);print(json.dumps(dict(unverified=True)));sys.exit()"), 1)
	if err := os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
	req := sourceEndRequest(t, m, room.RoomIdentity, "end-unknown-release")
	for range 2 {
		v, err := m.endCollaborationFromSource(t.Context(), req)
		if !errors.Is(err, taskapi.ErrOutcomeUnknown) || v.End == nil || !v.End.Pending || v.End.Done || v.End.ResponsibilitySettled {
			t.Fatal("unknown release was hidden or replayed", v, err)
		}
	}
	// The existing authenticated human retry can inspect/continue the same
	// end, retaining its proof and the unknown-action reconciliation gate.
	humanRetry := start
	humanRetry.OperationID = collaborationDerivedID("source-end", req.OperationID, req.RoomInstance)
	humanRetry.ExpectedRevision, humanRetry.Action, humanRetry.AssignmentID = req.ExpectedRevision, "end", ""
	if _, err := m.controlCollaboration(humanRetry); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal("human could not continue the original source end", err)
	}
	calls, _ := os.ReadFile(filepath.Join(native, "task-calls"))
	if strings.Count(string(calls), `"claim", "release"`) != 1 {
		t.Fatal("unknown native release was replayed", string(calls))
	}
	// Reconciliation remains an explicit original human operation and only
	// reads the saved intent/native result. It does not acquire or complete work.
	status := collaborationExecutionOperation(t, m, "status", start)
	reconcile := start
	reconcile.OperationID, reconcile.ExpectedRevision = "inspect-original-unknown-release", status.ControlRevision
	collaborationExecutionOperation(t, m, "reconcile", reconcile)
	v, err := m.endCollaborationFromSource(t.Context(), req)
	if err != nil || v.End == nil || !v.End.ResponsibilitySettled {
		t.Fatal("original end did not continue after reconciliation", v, err)
	}
	calls, _ = os.ReadFile(filepath.Join(native, "task-calls"))
	if strings.Count(string(calls), `"claim", "release"`) != 1 || strings.Count(string(calls), `"claim", "2"`) != 1 {
		t.Fatal("reconciliation wrote native responsibility", string(calls))
	}
}
