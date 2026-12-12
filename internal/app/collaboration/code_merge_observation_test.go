package collaboration

import (
	"context"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCodeMergeServiceObservationNeverReplaysOrLiftsControls(t *testing.T) {
	for _, scenario := range []string{"confirmed", "unknown", "paused", "recovery_denied", "bad_proof"} {
		t.Run(scenario, func(t *testing.T) {
			h, reviews, input := mergeFixture(t)
			reviews.lost = true
			if err := runMerge(t, h, input); err == nil {
				t.Fatal("lost response was treated as success")
			}
			if scenario == "paused" {
				if err := h.r.Control(t.Context(), "human-pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "unknown" {
				reviews.unknown = true
			}
			if scenario == "recovery_denied" {
				h.r.host.CheckRecovery = func(context.Context) error { return taskapi.ErrPermissionDenied }
			}
			if scenario == "bad_proof" {
				h.r.host.Code.Repository.(*mergeRepository).badProof = true
			}
			before := h.r.Snapshot()
			err := h.r.ObservePendingMerge(t.Context())
			after := h.r.Snapshot()
			confirmed := scenario == "confirmed" || scenario == "paused"
			if confirmed && err != nil || !confirmed && err == nil {
				t.Fatal(scenario, err)
			}
			if (after.CodeMerges[0].State == codeapi.MergeApplied) != confirmed || after.Paused != before.Paused || after.ControlRevision != before.ControlRevision || after.StopRequested != before.StopRequested || after.BusinessCompleted() || after.CanArchive() || reviews.writes.Load() != 1 || h.started.Load() != 1 || h.a.acquired.Load() != 1 {
				t.Fatal("inspection changed execution, controls or native writes", after.View())
			}
			if scenario == "recovery_denied" && reviews.reads.Load() != 0 {
				t.Fatal("inspection bypassed its original owner or recovery gate")
			}
		})
	}
}
