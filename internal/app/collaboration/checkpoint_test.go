package collaboration

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCheckpointDiagnosticsAndReceiptPriority(t *testing.T) {
	r := executionFixture(t, &executionSource{}, ExecutionHost{})
	ctx := t.Context()
	if err := r.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	plan := taskapi.Checkpoint{Stage: "plan", Progress: "已完成任务分析"}
	if err := r.Progress(ctx, "plan-1", plan, ""); err != nil {
		t.Fatal(err)
	}
	before := r.Snapshot()
	for _, tc := range []struct {
		p                    taskapi.Checkpoint
		waiting, field, hint string
	}{
		{taskapi.Checkpoint{Branch: "private"}, "", "checkpoint.commit", "exact commit"},
		{taskapi.Checkpoint{Commit: "private"}, "", "checkpoint.branch", "branch"},
		{taskapi.Checkpoint{Branch: "private", Commit: "HEAD"}, "", "checkpoint.commit", "HEAD"},
		{taskapi.Checkpoint{Stage: "private"}, "", "checkpoint.stage", "plan, impl, test, review or blocked"},
		{taskapi.Checkpoint{Progress: "private\x00"}, "", "checkpoint.progress", "NUL"},
		{taskapi.Checkpoint{Progress: strings.Repeat("x", 8193)}, "", "checkpoint.progress", "8192"},
		{taskapi.Checkpoint{Branch: "private\x00"}, "", "checkpoint.branch", "1024"},
		{taskapi.Checkpoint{Commit: "private\x00"}, "", "checkpoint.commit", "256"},
		{plan, "private\x00", "waiting", "4096"},
	} {
		err := r.Progress(ctx, "impl-1", tc.p, tc.waiting)
		var d *Diagnostic
		if !errors.Is(err, taskapi.ErrInvalid) || !errors.As(err, &d) || d.Reason != "checkpoint_invalid" ||
			d.Field != tc.field || d.Outcome != "not_applied" || d.OperationID != "impl-1" ||
			!strings.Contains(d.Hint, tc.hint) || strings.Contains(d.Error(), "private") {
			t.Fatalf("%s: %+v", tc.field, err)
		}
	}
	for _, id := range []string{"plan-1", before.StartID} {
		if err := r.Progress(ctx, id, taskapi.Checkpoint{Stage: "invalid"}, ""); err != taskapi.ErrConflict {
			t.Fatal("expected original ID conflict", err)
		}
	}
	if !reflect.DeepEqual(before, r.Snapshot()) {
		t.Fatal("rejected checkpoint changed execution")
	}
	impl := taskapi.Checkpoint{Stage: "impl", Branch: "task/parser", Commit: "abc123", Progress: "parser implemented"}
	if err := r.Progress(ctx, "impl-1", impl, ""); err != nil {
		t.Fatal(err)
	}
	saved := r.Snapshot()
	if saved.Checkpoint != impl || saved.ProgressReceipts["impl-1"].Checkpoint != impl {
		t.Fatal("corrected version was not saved")
	}
	if err := r.Progress(ctx, "plan-1", plan, ""); err != nil || !reflect.DeepEqual(saved, r.Snapshot()) {
		t.Fatal("original receipt replay changed newer progress", err)
	}
}
