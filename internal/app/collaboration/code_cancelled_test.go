package collaboration

import (
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCodeFinalScopeCancelledHistoryDoesNotRequireDelivery(t *testing.T) {
	d, _ := codePolicyFixture()
	d.Integration.NativeID = "final"
	d.Tasks = append(d.Tasks, d.Integration)
	final, cancelled := d.Integration, d.Root
	cancelled.NativeID = "cancelled-history"
	d.Tasks = append(d.Tasks, cancelled)
	r := &Runner{definition: d, assignment: Assignment{Task: final}, host: ExecutionHost{Code: &CodeServices{}}}
	scope := taskapi.Observation{Root: d.Root, ObservedAt: time.Now().UTC(), Tasks: []taskapi.Task{
		{Ref: d.Root, Kind: "epic", State: taskapi.Open},
		{Ref: final, State: taskapi.Open},
		{Ref: cancelled, State: taskapi.NotPlanned},
	}}
	if _, err := r.codeInputs(t.Context(), scope, Execution{}); err != nil {
		t.Fatal("cancelled historical leaf required a successful delivery", err)
	}
	for _, change := range []func(*taskapi.Task){
		func(f *taskapi.Task) { f.State = taskapi.Open },
		func(f *taskapi.Task) { f.State = taskapi.ClosedUnknown },
		func(f *taskapi.Task) { f.Claimed = true },
		func(f *taskapi.Task) { f.Handoff = &taskapi.Handoff{ReviewID: "pending"} },
	} {
		candidate := scope
		candidate.Tasks = append([]taskapi.Task(nil), scope.Tasks...)
		change(&candidate.Tasks[2])
		if _, err := r.codeInputs(t.Context(), candidate, Execution{}); err == nil {
			t.Fatal("unfinished work or active responsibility omitted from final gate")
		}
	}
	// Cancelled direct dependencies still block both dispatch and delivery
	// version verification; excluding history never turns cancellation into done.
	scope.Tasks[1].Relations = []taskapi.Relation{{Kind: "blocked_by", Target: &cancelled, State: taskapi.NotPlanned}}
	d.Tasks = []taskapi.TaskRef{d.Root, final, cancelled}
	if _, err := ScopeCheck(d, final, scope); err == nil {
		t.Fatal("cancelled prerequisite unlocked dispatch")
	}
	if _, err := CompletedCodeDependencies(d, scope.Tasks[1], scope, nil); err == nil {
		t.Fatal("cancelled prerequisite acquired a delivery version")
	}
}
