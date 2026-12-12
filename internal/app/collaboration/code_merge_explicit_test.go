package collaboration

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestCodeMergeExplicitReferences(t *testing.T) {
	h, v, in := mergeFixture(t)
	r := h.r
	before := r.Snapshot()
	by := codeReviewer(h)
	const id = "alpha"
	ready := in
	ready.AcceptanceID = "ready"
	var d *Diagnostic
	if err := r.Merge(t.Context(), "beta", by, before.Revision, ready); !errors.As(err, &d) || d.Reason != ReasonAcceptanceStale || d.Field != "acceptance_id" || d.Outcome != "not_applied" || !strings.Contains(d.Hint, "already saved") {
		t.Errorf("wrong ID must not prompt another verification: %v", err)
	}
	stale := before.Revision - 1
	if err := r.Merge(t.Context(), id, by, stale, in); !errors.As(err, &d) || d.Reason != ReasonRevisionConflict || d.Outcome != "not_applied" || d.OperationID != id || d.ExpectedVersion == nil || *d.ExpectedVersion != stale || d.ActualVersion == nil || *d.ActualVersion != before.Revision {
		t.Fatal(err)
	}
	e := r.Snapshot()
	next := e.CodeReviewNext(r.definition, time.Now())
	if e.Revision != before.Revision || len(e.CodeMerges) != 0 || v.writes.Load() != 0 || next == nil || next.Owner != "lead" || next.Action != "merge" || next.AcceptanceID != in.AcceptanceID || next.DeliveryID != in.DeliveryID {
		t.Fatal("expected unchanged admitted candidate", next)
	}
	merge := func(rev uint64, input MergeInput) error { return r.Merge(t.Context(), id, by, rev, input) }
	if err := merge(e.Revision, in); err != nil {
		t.Fatal(err)
	}
	saved := r.Snapshot()
	for _, err := range []error{merge(saved.Revision, in), merge(e.Revision, ready)} {
		if !errors.Is(err, codeapi.ErrConflict) || !errors.As(err, &d) || d.Outcome != "attempt_saved" || d.OperationID != id || d.Reason != ReasonOperationConflict || !strings.Contains(d.Hint, "--detail") {
			t.Fatal("saved ID conflict mistaken for preflight rejection", err)
		}
	}
	if err := merge(e.Revision, in); err != nil {
		t.Fatal(err)
	}
	after := r.Snapshot()
	if v.writes.Load() != 1 || after.Revision != saved.Revision || len(after.CodeMerges) != 1 || after.CodeMerges[0].Receipt == nil || after.CodeMerges[0].Receipt.RequestID != id || after.CodeMerges[0].State != codeapi.MergeApplied {
		t.Fatal("lost original receipt")
	}
}

func TestCodeMergeExplicitFinalGrantRechecksNativeGate(t *testing.T) {
	h, v, in := mergeFixture(t)
	r := h.r
	p := r.definition.CodePolicy
	p.Authorization.MergeFinal = false
	e := r.Snapshot()
	if n := e.CodeReviewNext(r.definition, time.Now()); n == nil || n.Owner != "operator" || n.Action != "authorize_final_merge" {
		t.Fatal(n)
	}
	if err := r.AuthorizeFinalMerge(t.Context(), "grant", p.Authorization.HumanID, e.Revision, p.Authorization.Source, 9); err != nil {
		t.Fatal(err)
	}
	granted := r.Snapshot()
	if n := granted.CodeReviewNext(r.definition, time.Now()); n == nil || n.Owner != "lead" || n.Action != "merge" || n.AcceptanceID != in.AcceptanceID {
		t.Fatal(n)
	}
	v.allowed.Store(false)
	if err := runMerge(t, h, in); err == nil {
		t.Fatal("grant bypassed native gate")
	}
	after := r.Snapshot()
	if after.FinalAuthorization == nil || !after.FinalAuthorization.Matches(r.definition, e.Assignment.ID) || len(after.CodeMerges) != 0 || v.writes.Load() != 0 {
		t.Fatal("lost grant or wrote despite native gate")
	}
}
