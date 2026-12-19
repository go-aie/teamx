package collaboration

import (
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestOperationNoticeFormatAndAutomaticContinuation(t *testing.T) {
	h, _, v, c, d := automaticFixture(t)
	e := h.r.Snapshot()
	n := OperationNotice{Key: "notice-original", Kind: "native_approval", Source: h.r.definition.Source, HumanID: h.r.definition.CodePolicy.Authorization.HumanID, Text: "need platform approval", Basis: `{"review":"original"}`, CreatedAt: time.Now().UTC()}
	if err := h.r.SaveOperationNotice(n); err != nil {
		t.Fatal(err)
	}
	if err := h.r.SaveOperationNotice(n); err != nil {
		t.Fatal(err)
	}
	saved := h.r.Snapshot()
	if saved.Version != 3 || saved.Revision != e.Revision || len(saved.OperationNotices) != 1 {
		t.Fatal(saved)
	}
	old := saved
	old.Version = 2
	if old.ValidateFormat() == nil {
		t.Fatal("old outer version accepted notices")
	}
	old = saved
	old.OperationNotices[0].Text = "changed"
	if h.r.SaveOperationNotice(old.OperationNotices[0]) == nil {
		t.Fatal("notice original content changed")
	}
	// The new receipt format retains the complete original automatic chain.
	deliverAutomatic(t, h, d)
	for _, step := range []func() error{func() error { return h.r.SubmitAutomatic(t.Context(), "notice-submit") }, func() error { return h.r.MergeAutomatic(t.Context(), "notice-merge") }, func() error { return h.r.FinishAutomatic(t.Context(), "notice-finish") }} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if e = h.r.Snapshot(); !e.completedCodeBasis(h.r.definition) || e.ValidateFormat() != nil || v.writes.Load() != 1 || c.writes.Load() != 1 {
		t.Fatal(e.View())
	}
}

func TestFinalAuthorizationSaveFailureRetainsOriginalRevision(t *testing.T) {
	h, _, _, _, _ := automaticFixture(t)
	h.r.mu.Lock()
	h.r.definition.Integration = h.r.assignment.Task
	original := h.r.host.Save
	failed := true
	h.r.host.Save = func(e Execution) error {
		if e.FinalAuthorization != nil && failed {
			return errors.New("isolated persistence failure")
		}
		return original(e)
	}
	revision := h.r.record.Revision
	d := h.r.definition
	h.r.mu.Unlock()
	if err := h.r.AuthorizeFinalMerge(t.Context(), "original-grant", d.CodePolicy.Authorization.HumanID, revision, d.Source, 42); err == nil {
		t.Fatal("failure ignored")
	}
	if h.r.Snapshot().FinalAuthorization != nil || h.r.Snapshot().Revision != revision {
		t.Fatal("failed save changed recovery parameters")
	}
	failed = false
	if err := h.r.AuthorizeFinalMerge(t.Context(), "original-grant", d.CodePolicy.Authorization.HumanID, revision, d.Source, 42); err != nil {
		t.Fatal(err)
	}
	if err := h.r.AuthorizeFinalMerge(t.Context(), "original-grant", d.CodePolicy.Authorization.HumanID, revision, d.Source, 42); err != nil {
		t.Fatal(err)
	}
	if err := h.r.AuthorizeFinalMerge(t.Context(), "original-grant", "other", revision, d.Source, 42); !errors.Is(err, taskapi.ErrConflict) && err == nil {
		t.Fatal("changed caller admitted")
	}
}

func TestOperationNoticeReconcileRestoresOnlyItsReviewPause(t *testing.T) {
	for _, pause := range []bool{false, true} {
		t.Run(map[bool]string{false: "restore_review", true: "preserve_later_pause"}[pause], func(t *testing.T) {
			h, _, v, _, d := automaticFixture(t)
			deliverAutomatic(t, h, d)
			if err := h.r.SubmitAutomatic(t.Context(), "notice-submit"); err != nil {
				t.Fatal(err)
			}
			v.lost = true
			if err := h.r.MergeAutomatic(t.Context(), "original-unknown-merge"); err == nil {
				t.Fatal("response loss missing")
			}
			n := OperationNotice{Key: "original-merge-notice", Kind: "operator_reconcile", Source: h.r.definition.Source, HumanID: h.r.definition.CodePolicy.Authorization.HumanID, Text: "inspect original merge", Basis: `{"operation":"original-unknown-merge"}`, CreatedAt: time.Now().UTC()}
			if err := h.r.SaveOperationNotice(n); err != nil {
				t.Fatal(err)
			}
			e := h.r.Snapshot()
			a := NoticeAction{CreatedAt: time.Now().UTC(), ID: "inspect-original", NoticeKey: n.Key, Action: "reconcile", Basis: n.Basis, Revision: e.Revision, ControlRevision: e.ControlRevision, ResumeReview: true}
			if err := h.r.SaveNoticeAction(a); err != nil {
				t.Fatal(err)
			}
			if err := h.r.Control(t.Context(), a.ID, "reconcile", a.ControlRevision); err != nil {
				t.Fatal(err)
			}
			if h.r.Snapshot().SettledPause() {
				t.Fatal("temporary review inspection released worker capacity")
			}
			if pause {
				e = h.r.Snapshot()
				if err := h.r.Control(t.Context(), "later-human-pause", "pause", e.ControlRevision); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.r.ResumeNoticeReview(t.Context(), a.ID); err != nil {
				t.Fatal(err)
			}
			e = h.r.Snapshot()
			if e.Paused != pause || e.SettledPause() != pause || v.writes.Load() != 1 || e.appliedMerge() == nil {
				t.Fatal("wrong recovery owner or replay", e.View(), v.writes.Load())
			}
			if err := h.r.ResumeNoticeReview(t.Context(), a.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOperationNoticeCollaborationRoomAndAuthorizationIdentity(t *testing.T) {
	h, _, _, _, _ := automaticFixture(t)
	h.r.mu.Lock()
	h.r.definition.Integration = h.r.assignment.Task
	d := h.r.definition
	h.r.mu.Unlock()
	n := OperationNotice{Key: "room-notice", Kind: "final_authorization", Source: d.Lead.RoomIdentity, HumanID: d.CodePolicy.Authorization.HumanID, Text: "authorize", Basis: "{}", CreatedAt: time.Now().UTC()}
	if err := h.r.SaveOperationNotice(n); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Snapshot().validateCodePolicyFormat(d); err != nil {
		t.Fatal("room notice cannot be restored", err)
	}
	for _, kind := range []string{"foreign_room", "foreign_instance", "foreign_human"} {
		bad := n
		bad.Key = kind
		switch kind {
		case "foreign_room":
			bad.Source.RoomID = "foreign"
		case "foreign_instance":
			bad.Source.RoomInstance = "foreign"
		case "foreign_human":
			bad.HumanID = "another"
		}
		if err := h.r.SaveOperationNotice(bad); err == nil {
			t.Fatal("foreign notice admitted", kind)
		}
	}
	revision := h.r.Snapshot().Revision
	badRoom := d.Lead.RoomIdentity
	badRoom.RoomInstance = "foreign"
	if err := h.r.AuthorizeFinalMerge(t.Context(), "foreign-grant", n.HumanID, revision, badRoom, 42); err == nil {
		t.Fatal("foreign instance authorized")
	}
	if err := h.r.AuthorizeFinalMerge(t.Context(), "room-grant", n.HumanID, revision, d.Lead.RoomIdentity, 42); err != nil {
		t.Fatal(err)
	}
	a := h.r.Snapshot().FinalAuthorization
	if a == nil || !a.Matches(d, h.r.assignment.ID) {
		t.Fatal("room grant not recognized", a)
	}
	if err := h.r.mergeAuthorization("merge"); err != nil {
		t.Fatal("room grant not accepted by merge admission", err)
	}
	legacy := *a
	legacy.Source = d.Source
	if !legacy.Matches(d, h.r.assignment.ID) {
		t.Fatal("legacy grant lost")
	}
	bad := *a
	bad.Source.RoomInstance = "foreign"
	if bad.Matches(d, h.r.assignment.ID) {
		t.Fatal("foreign instance matched grant")
	}
	bad = *a
	bad.Target.Name = "other"
	if bad.Matches(d, h.r.assignment.ID) {
		t.Fatal("foreign target matched grant")
	}
}
