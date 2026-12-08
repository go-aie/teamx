package room

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/calendar"
	"github.com/go-aie/teamx/internal/inputstream"
)

func TestWorkContinuationRecoveryPreservesCalendarResults(t *testing.T) {
	svc, input, _, _ := calendarAgentFixture(t)
	id := input.storage.id
	task := calendarCreate(t, svc, time.Now().Add(3*time.Minute))
	run := calendarRunNow(t, svc, task)
	binding, err := svc.calendarBinding(id, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]string{"run_id": run.ID})
	if _, err := svc.calendarCall(t.Context(), "claim", data, agentCallerIdentity(id), 1, &binding); err != nil {
		t.Fatal(err)
	}
	readInputStream(t, input, "mixed", roomStreamRef(id), 100, true)
	root := inspectContinuation(t, input)
	a, err := svc.store.LoadAgent(id)
	if err != nil {
		t.Fatal(err)
	}
	a.Turn.Status = "failed"
	a.Turn.Error = "injected mixed turn failure"
	if err := svc.store.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	svc.calendarTurnFinished(id, turnExecution(binding), *a.Turn, true)
	previous := calendarAwait(t, svc, func(s calendar.State) bool { return s.Runs[run.ID].Status == "unknown" })
	definition := calendarDefinition(time.Now().Add(4 * time.Minute))
	data, _ = json.Marshal(calendar.Request{Action: "create", OperationID: "create-independent", Definition: &definition})
	created, err := svc.calendarCall(t.Context(), "update", data, humanCaller, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	task2 := created.(calendar.Result).Task
	value, err := svc.calendarCurrent().call(t.Context(), true, func(_ context.Context, state *calendar.State) (any, error) {
		state.Evaluate(task2.NextAt.Add(time.Second))
		for _, r := range state.Runs {
			if r.Task.ID == task2.ID {
				return r, nil
			}
		}
		return nil, ErrRequest
	})
	if err != nil {
		t.Fatal(err)
	}
	queued := value.(*calendar.Run)
	next := inputstream.Execution{Generation: "session.json.dsh-" + strings.Repeat("a", 32), Turn: 2}
	view := svc.store.continuationStatus(id)
	w, err := svc.store.prepareInputWork(t.Context(), id, next, view)
	if err != nil {
		t.Fatal(err)
	}
	a.TurnNumber = 2
	a.LastOfferedUnreadSeq = 0
	room, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	a.Turn = &TurnRecord{Number: 2, Status: "running", WorkID: w.WorkID, WorkGeneration: next.Generation, SnapshotSeq: room.LatestSeq}
	if err := svc.store.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	resumed, err := newInputSession(t.Context(), svc, input.storage, next.Generation, 2, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	context, err := resumed.continuationContext(t.Context(), true)
	if err != nil || len(context.Calendar) != 1 || context.Calendar[0].RunID != run.ID || context.Calendar[0].Status != "unknown" {
		t.Fatal(context, err)
	}
	// Supply and claim retain the original Calendar algorithms and cannot start
	// unrelated queued work while this execution owns the input continuation.
	// The service's binding provider reads the current backend reference.
	svc.store.mu.Lock()
	err = svc.store.save(filepath.Join(svc.store.dir, "agents", id.MembershipID, "session.json"), sessionReference{Version: formatVersion, MemberIdentity: id, Directory: next.Generation}, maxPrivateFileBytes)
	svc.store.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if supplied, err := svc.supplyCalendar(t.Context(), id, 2); err != nil || len(supplied) != 0 {
		t.Fatal(supplied, err)
	}
	data, _ = json.Marshal(map[string]string{"run_id": queued.ID})
	if _, err := svc.calendarCall(t.Context(), "claim", data, agentCallerIdentity(id), 2, nil); err == nil {
		t.Fatal("recovery claimed unrelated Calendar run")
	}
	a.Turn.Status = "completed"
	a.Turn.EndKind = "end_turn"
	if err := svc.store.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	svc.calendarTurnFinished(id, turnExecution{Generation: next.Generation, Turn: 2}, *a.Turn, true)
	now := svc.calendarCurrent().projection.Load().state
	if now.Runs[run.ID].Status != "unknown" || now.Runs[run.ID].Binding != previous.Runs[run.ID].Binding || now.Runs[queued.ID].Status != "queued" || len(now.Runs[queued.ID].Supplies) != 0 || inspectContinuation(t, resumed).Closure == nil || w.WorkID != root.WorkID {
		t.Fatal("input success changed independent Calendar result", now.Runs[run.ID], now.Runs[queued.ID])
	}
}
