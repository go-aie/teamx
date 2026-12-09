package collaboration

import (
	"context"
	"errors"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"sync/atomic"
	"testing"
	"time"
)

func TestExecutionNoProgressDedupRecoveryAndNewInterval(t *testing.T) {
	var notices atomic.Int32
	var fail atomic.Bool
	source := &executionSource{}
	r := executionFixture(t, source, ExecutionHost{Attention: func(context.Context, Execution) error {
		if fail.Load() {
			return errors.New("lost notification response")
		}
		notices.Add(1)
		return nil
	}})
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := r.Snapshot().LastProgressAt
	if err := r.CheckProgress(t.Context(), first.Add(NoProgressInterval-time.Second)); err != nil || notices.Load() != 0 {
		t.Fatal(err)
	}
	fail.Store(true)
	if err := r.CheckProgress(t.Context(), first.Add(NoProgressInterval)); err == nil || !r.Snapshot().ProgressAlertPending {
		t.Fatal("notification failure lost")
	}
	fail.Store(false)
	if err := r.CheckProgress(t.Context(), first.Add(NoProgressInterval)); err != nil {
		t.Fatal(err)
	}
	if err := r.CheckProgress(t.Context(), first.Add(2*NoProgressInterval)); err != nil || notices.Load() != 1 {
		t.Fatal("duplicate interval", notices.Load(), err)
	}
	checkpoint := taskapi.Checkpoint{Stage: "impl", Progress: "API implemented"}
	if err := r.Progress(t.Context(), "real-progress", checkpoint, ""); err != nil {
		t.Fatal(err)
	}
	second := r.Snapshot().LastProgressAt
	if err := r.Progress(t.Context(), "same-checkpoint", checkpoint, ""); err != nil {
		t.Fatal(err)
	}
	if r.Snapshot().LastProgressAt != second {
		t.Fatal("same checkpoint reset progress clock")
	}
	if err := r.CheckProgress(t.Context(), second.Add(NoProgressInterval)); err != nil || notices.Load() != 2 {
		t.Fatal(err, notices.Load())
	}
	r.mu.Lock()
	r.record.Paused = true
	r.record.ProgressAlerted = false
	r.mu.Unlock()
	if err := r.CheckProgress(t.Context(), second.Add(2*NoProgressInterval)); err != nil || notices.Load() != 2 {
		t.Fatal("paused execution notified", err)
	}
}
