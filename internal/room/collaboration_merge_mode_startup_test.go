package room

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func TestCollaborationMergeModeStartupSchemaAndConfirmation(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "new", true: "legacy"}[legacy], func(t *testing.T) {
			m, in, card := startupPolicyFixture(t)
			enableMergeModeClosureFixture(t, m)
			if card.Schema != 2 || card.Selection.SubtaskMergeMode != collaboration.SubtaskMergeLeadReview {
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
			_, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm")
			if legacy {
				if !errors.Is(err, ErrRequest) {
					t.Fatal("old card changed mode", err)
				}
			} else {
				var unsupported *collaboration.CodePolicyUnsupported
				if !errors.As(err, &unsupported) || len(unsupported.Preflight.Missing) != 1 || unsupported.Preflight.Missing[0] != "automatic_subtask_merge_unavailable" {
					t.Fatal(err)
				}
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) || len(m.index.Rooms) != rooms {
				t.Fatal("blocked confirmation changed saved intent or started execution")
			}
			// Re-open from disk and confirm strict mode on the original ID.
			m.mu.Lock()
			reopened, err := m.readCollaborationStartupLocked(card.ID)
			m.mu.Unlock()
			if err != nil || reopened.Schema != card.Schema {
				t.Fatal(err)
			}
			req.SubtaskMergeMode = collaboration.SubtaskMergeLeadReview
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
			if modeErr != nil || mode != collaboration.SubtaskMergeLeadReview {
				t.Fatal("strict confirmation changed policy", mode, modeErr)
			}
			if legacy && (saved.Schema != 1 || saved.Selection.CodePolicy.Version != 1 || saved.Selection.SubtaskMergeMode != "") {
				t.Fatal("legacy startup migrated", saved)
			}
			req.Version = saved.Version
			req.SubtaskMergeMode = collaboration.SubtaskMergeAuto
			if saved.Status == "accepted" {
				if _, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); err == nil {
					t.Fatal("accepted selection changed on retry")
				}
			}
		})
	}
}

func TestCollaborationMergeModeExplicitAutoStartupRetainsIntent(t *testing.T) {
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
	rooms := len(m.index.Rooms)
	// The older UI omits the new confirmation field. Preserve the explicit
	// original choice rather than silently falling back to Lead review.
	confirm := collaborationStartupRequest{ServiceInfo: request.ServiceInfo, Caller: request.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: card.Selection.TargetBranch, Integration: card.Selection.Integration}
	_, err = m.controlCollaborationStartup(t.Context(), confirm, "startup-confirm")
	var unsupported *collaboration.CodePolicyUnsupported
	if !errors.As(err, &unsupported) || unsupported.Preflight.Summary.SubtaskMergeMode != collaboration.SubtaskMergeAuto {
		t.Fatal("explicit choice lost", err)
	}
	if len(m.index.Rooms) != rooms {
		t.Fatal("auto started")
	}
	// A second ID cannot sidestep the original human card, even with a different mode.
	in.SubtaskMergeMode, in.ConfirmStart, in.CreateID = collaboration.SubtaskMergeLeadReview, false, "mode-bypass"
	if _, err := m.createCollaboration(t.Context(), in); err == nil {
		t.Fatal("pending card bypassed")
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
