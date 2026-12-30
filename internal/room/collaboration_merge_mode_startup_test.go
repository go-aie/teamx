package room

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func TestCollaborationMergeModeStartupSchemaAndConfirmation(t *testing.T) {
	parallelFixtureTest(t)
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "new", true: "legacy"}[legacy], func(t *testing.T) {
			m, in, card := startupPolicyFixture(t, enableMergeModeClosureFixture)
			if card.Schema != 2 || card.Selection.SubtaskMergeMode != collaboration.SubtaskMergeAuto {
				t.Fatal(card)
			}
			if legacy {
				card.Schema, card.Selection.SubtaskMergeMode, card.Preflight = 1, "", nil
				m.mu.Lock()
				err := m.saveCollaborationStartupLocked(card)
				m.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
			}
			path := m.collaborationStartupPath(card.ID)
			before, _ := os.ReadFile(path)
			rooms := len(m.index.Rooms)
			req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: "main", Integration: card.Selection.Integration, SubtaskMergeMode: collaboration.SubtaskMergeAuto}
			if legacy {
				_, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm")
				if !errors.Is(err, ErrRequest) {
					t.Fatal("old card changed mode", err)
				}
				after, _ := os.ReadFile(path)
				if !bytes.Equal(before, after) || len(m.index.Rooms) != rooms {
					t.Fatal("blocked legacy confirmation changed saved intent or started execution")
				}
			}
			// Re-open from disk and retain the original ID and selected mode.
			m.mu.Lock()
			reopened, err := m.readCollaborationStartupLocked(card.ID)
			m.mu.Unlock()
			if err != nil || reopened.Schema != card.Schema {
				t.Fatal(err)
			}
			want := collaboration.SubtaskMergeAuto
			if legacy {
				want = collaboration.SubtaskMergeLeadReview
			}
			req.SubtaskMergeMode = want
			// Code launch is allowed by the fixture; preparation need not succeed
			// to prove the original choice was durably accepted first.
			_, _ = m.controlCollaborationStartup(t.Context(), req, "startup-confirm")
			m.mu.Lock()
			saved, err := m.readCollaborationStartupLocked(card.ID)
			m.mu.Unlock()
			if err != nil || saved.Status != "accepted" && saved.Status != "completed" || saved.Selection.CodePolicy == nil {
				t.Fatal(saved, err)
			}
			mode, modeErr := saved.Selection.CodePolicy.MergeMode()
			if modeErr != nil || mode != want {
				t.Fatal("confirmation changed selected policy", mode, modeErr)
			}
			if legacy && (saved.Schema != 1 || saved.Selection.CodePolicy.Version != 1 || saved.Selection.SubtaskMergeMode != "") {
				t.Fatal("legacy startup migrated", saved)
			}
			req.Version = saved.Version
			req.SubtaskMergeMode = collaboration.SubtaskMergeLeadReview
			if legacy {
				req.SubtaskMergeMode = collaboration.SubtaskMergeAuto
			}
			if saved.Status == "accepted" {
				if _, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); err == nil {
					t.Fatal("accepted selection changed on retry")
				}
			}
		})
	}
}

func TestCollaborationMergeModeExplicitAutoStartupRetainsIntent(t *testing.T) {
	parallelFixtureTest(t)
	m, in, _, _ := collaborationSourceCLIFixture(t)
	enableMergeModeClosureFixture(t, m)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.CodePolicy, in.DeliveryMode, in.SubtaskMergeMode = nil, "code", collaboration.SubtaskMergeAuto
	in.ConfirmStart = true
	request := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &in.collaborationSelection}
	value, err := m.controlCollaborationStartup(t.Context(), request, "startup")
	if err != nil {
		t.Fatal(err)
	}
	card := value.(collaborationStartup)
	if card.Schema != 2 || card.Initial.SubtaskMergeMode != collaboration.SubtaskMergeAuto || card.Selection.SubtaskMergeMode != collaboration.SubtaskMergeAuto || card.Preflight == nil || card.Preflight.Summary.IndependentVerification || !card.Preflight.Summary.FinalIndependentVerification {
		t.Fatal(card)
	}
	// A second ID cannot sidestep the original pending human card.
	bypass := in
	bypass.SubtaskMergeMode, bypass.ConfirmStart, bypass.CreateID = collaboration.SubtaskMergeLeadReview, false, "mode-bypass"
	if _, err := m.createCollaboration(t.Context(), bypass); err == nil {
		t.Fatal("pending card bypassed")
	}
	// The older UI omits the new confirmation field. Preserve the explicit
	// original choice rather than silently falling back to Lead review.
	confirm := collaborationStartupRequest{ServiceInfo: request.ServiceInfo, Caller: request.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: card.Selection.TargetBranch, Integration: card.Selection.Integration}
	// Preparation may fail in this synthetic fixture; the original choice must
	// nevertheless be admitted and frozen before execution preparation begins.
	_, _ = m.controlCollaborationStartup(t.Context(), confirm, "startup-confirm")
	m.mu.Lock()
	saved, err := m.readCollaborationStartupLocked(card.ID)
	m.mu.Unlock()
	if err != nil || saved.Status != "accepted" && saved.Status != "completed" || saved.Selection.CodePolicy == nil || saved.Selection.CodePolicy.SubtaskMergeMode != collaboration.SubtaskMergeAuto {
		t.Fatal("explicit auto choice was not accepted", saved, err)
	}
	// Saved schema 2 cannot lose its discriminator, and schema 1 cannot embed auto.
	bad := card
	bad.Selection.SubtaskMergeMode = ""
	if bad.validateMergeFormat() == nil {
		t.Fatal("saved mode silently defaulted")
	}
	bad.Selection.DeliveryMode = ""
	if bad.validateMergeFormat() == nil {
		t.Fatal("saved selection reinterpreted as unnormalized new input")
	}
	bad = card
	bad.Schema = 1
	if bad.validateMergeFormat() == nil {
		t.Fatal("new fields accepted as legacy startup")
	}
}

func TestCollaborationStartupFinalAuthorization(t *testing.T) {
	parallelFixtureTest(t)
	// TestCodeMergeModeFinalVerificationAndAdmission covers the full policy
	// matrix. Exercise both confirmation values against the opposite subtask
	// default so deriving the final grant from the mode cannot pass.
	for _, tc := range []struct {
		mode  collaboration.SubtaskMergeMode
		grant bool
	}{
		{collaboration.SubtaskMergeAuto, false},
		{collaboration.SubtaskMergeLeadReview, true},
	} {
		mode, grant := tc.mode, tc.grant
		t.Run(string(mode)+map[bool]string{false: "/manual", true: "/auto"}[grant], func(t *testing.T) {
			m, in, card := startupPolicyFixture(t, enableMergeModeClosureFixture)
			req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: "main", Integration: card.Selection.Integration, SubtaskMergeMode: mode, MergeFinal: &grant}
			_, launchErr := m.controlCollaborationStartup(t.Context(), req, "startup-confirm")
			m.mu.Lock()
			saved, err := m.readCollaborationStartupLocked(card.ID)
			m.mu.Unlock()
			if err != nil || saved.Status != "accepted" && saved.Status != "completed" || saved.Selection.CodePolicy == nil || saved.Preflight == nil {
				t.Fatal(err, launchErr)
			}
			p, summary := saved.Selection.CodePolicy, saved.Preflight.Summary
			if p.SubtaskMergeMode != mode || p.Authorization.MergeFinal != grant || summary.SubtaskMergeMode != mode || summary.FinalAuthorizationRequired == grant || !summary.FinalIndependentVerification {
				t.Fatal(p, summary)
			}
			if saved.Status == "accepted" {
				req.Version = saved.Version
				opposite := !grant
				req.MergeFinal = &opposite
				if _, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); !errors.Is(err, ErrConflict) {
					t.Fatal("changed frozen authorization", err)
				}
			}
		})
	}
}

func TestCollaborationStartupRejectsUnscopedFinalGrant(t *testing.T) {
	parallelFixtureTest(t)
	m, in, card := startupPolicyFixture(t)
	grant := true
	req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", Integration: card.Selection.Integration, MergeFinal: &grant}
	for _, delivery := range []string{"code", "task_branch", "non_code"} {
		req.DeliveryMode = delivery
		if _, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); !errors.Is(err, ErrRequest) {
			t.Fatal(delivery, err)
		}
	}
	req.DeliveryMode, req.TargetBranch = "code", "main"
	card.Schema, card.Selection.SubtaskMergeMode, card.Preflight = 1, "", nil
	m.mu.Lock()
	err := m.saveCollaborationStartupLocked(card)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); !errors.Is(err, ErrRequest) {
		t.Fatal("legacy grant", err)
	}
}
