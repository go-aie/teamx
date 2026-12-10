package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// The original control owner records startup preparation, not another launch
// journal. Directory and native credentials remain with Workspace/Account Call.
type collaborationEpicPreparation struct {
	RequestID  string             `json:"request_id"`
	Branch     codeapi.BranchRef  `json:"branch"`
	Base       codeapi.VersionRef `json:"base"`
	BindingID  string             `json:"binding_id"`
	State      string             `json:"state"`
	ObservedAt time.Time          `json:"observed_at,omitempty"`
}

func (m *roomManager) collaborationEpicReady(c managedRoomConfig, v collaborationControl) bool {
	if c.Collaboration.Definition.CodePolicy == nil {
		return true
	}
	p := v.EpicPreparation
	return p != nil && p.State == "prepared" && p.Branch == c.Collaboration.Definition.CodePolicy.Epic && p.Base.Repository == p.Branch.Repository && p.Base.ID != "" && !p.ObservedAt.IsZero()
}

func collaborationCodeFresh(t time.Time) bool {
	now := time.Now()
	return !t.IsZero() && !now.Before(t) && now.Sub(t) < time.Minute
}

func epicPreparationError(err error) error {
	return &requestDiagnostic{cause: err, Reason: "epic_preparation_unverified", Message: "Epic branch preparation is not confirmed", Hint: "Keep the original launch ID and input. Read launch-status, then reconcile the original preparation; do not recreate or take over an existing branch. Unknown preparation blocks dispatch."}
}

// Reserve the existing runtime operation during I/O. Pause/end are rechecked
// before commit; replay inspects the saved intent and never creates again.
func (m *roomManager) prepareCollaborationEpic(ctx context.Context, id RoomIdentity) (resultErr error) {
	m.mu.Lock()
	entry, err := m.workspaceRoom(id)
	var c managedRoomConfig
	if err == nil {
		c, err = m.readWorkspaceRoomConfig(entry)
	}
	if err != nil {
		m.mu.Unlock()
		return err
	}
	d := c.Collaboration.Definition
	if d.CodePolicy == nil {
		m.mu.Unlock()
		return nil
	}
	control, err := m.loadCollaborationControl(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if m.collaborationEpicReady(c, control) {
		m.mu.Unlock()
		return nil
	}
	if control.Paused || control.Ended || control.DispatchPaused || control.Pending != "" || control.DispatchEnabled || m.roomBusyLocked(id) {
		m.mu.Unlock()
		return ErrBusy
	}
	if c.Workspace == nil || c.Workspace.Binding == nil || !d.CodePolicy.Authorization.CreateEpic {
		m.mu.Unlock()
		return ErrConflict
	}
	resolved, err := m.resolveWorkspacePlatformLocked(id, *c.Workspace)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	b := d.CodePolicy.Bindings.Repository
	if resolved.account.PlatformID != b.Access.PlatformID || resolved.account.PlatformVersion != b.Access.PlatformVersion {
		m.mu.Unlock()
		return ErrConflict
	}
	source, ok := m.platformCatalog.CodeRepository(b.Repository.Provider)
	if !ok || source.Bind == nil {
		m.mu.Unlock()
		return codeapi.ErrUnsupported
	}
	var lead managedMember
	for _, v := range c.Members {
		if v.AgentID == d.Lead.AgentID && v.MembershipID == d.Lead.MembershipID {
			lead = v
		}
	}
	if lead.MembershipID == "" {
		m.mu.Unlock()
		return ErrIdentity
	}
	directory := resolveMemberWorkspace(m.roomDir(id.RoomID), *c.Workspace, lead).Directory
	data, _ := json.Marshal(struct {
		Binding codeapi.RepositoryBinding
		Account registry.Account
	}{b, resolved.account})
	sum := sha256.Sum256(data)
	bindingID := hex.EncodeToString(sum[:])
	rt := m.reserveRuntimeLocked(id)
	saved := control.EpicPreparation
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.finishRuntimeLocked(rt, resultErr); m.mu.Unlock() }()
	use, cancel := context.WithTimeout(ctx, 5*time.Minute)
	stop := context.AfterFunc(rt.operationContext, cancel)
	defer cancel()
	defer stop()
	tasks := &collaborationTaskBinding{m: m, definition: d}
	repository := &collaborationCodeRepository{tasks: tasks, resolved: resolved, binding: b, source: source}
	if saved == nil {
		observed, e := repository.ReadBranch(use, d.CodePolicy.Target)
		if e != nil {
			return epicPreparationError(e)
		}
		if observed.Head.Branch != d.CodePolicy.Target || observed.Head.Version.Repository != b.Repository || observed.Head.Version.ID == "" || !collaborationCodeFresh(observed.ObservedAt) {
			return epicPreparationError(codeapi.ErrConflict)
		}
		saved = &collaborationEpicPreparation{RequestID: collaborationDerivedID("epic", d.ID, id.RoomInstance), Branch: d.CodePolicy.Epic, Base: observed.Head.Version, BindingID: bindingID, State: "pending"}
		m.mu.Lock()
		current, e := m.loadCollaborationControl(id)
		if e == nil && (current.Paused || current.Ended || current.DispatchPaused || current.Pending != "" || current.EpicPreparation != nil) {
			e = ErrConflict
		}
		if e == nil {
			current.EpicPreparation = saved
			current.Revision++
			e = m.saveCollaborationControl(current)
		}
		m.mu.Unlock()
		if e != nil {
			return e
		}
	} else if saved.BindingID != bindingID || saved.Branch != d.CodePolicy.Epic || saved.RequestID != collaborationDerivedID("epic", d.ID, id.RoomInstance) || saved.Base.Repository != b.Repository {
		return epicPreparationError(ErrConflict)
	}
	request := codeapi.PrepareRequest{RequestID: saved.RequestID, Directory: directory, Branch: saved.Branch, Base: saved.Base}
	var receipt codeapi.Preparation
	if control.EpicPreparation == nil {
		receipt, err = repository.Prepare(use, request)
	} else {
		receipt, err = repository.InspectPreparation(use, request)
	}
	if err == nil && (receipt.RequestID != request.RequestID || receipt.Branch != request.Branch || receipt.Base != request.Base || len(receipt.Required) != 0 || !collaborationCodeFresh(receipt.ObservedAt)) {
		err = codeapi.ErrConflict
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, readErr := m.loadCollaborationControl(id)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if current.EpicPreparation == nil || current.EpicPreparation.RequestID != saved.RequestID {
		return ErrConflict
	}
	if err != nil {
		current.EpicPreparation.State = "unknown"
	} else {
		current.EpicPreparation.State = "prepared"
		current.EpicPreparation.ObservedAt = receipt.ObservedAt
	}
	current.Revision++
	if e := m.saveCollaborationControl(current); e != nil {
		return errors.Join(err, e)
	}
	if err != nil {
		return epicPreparationError(err)
	}
	if current.Paused || current.Ended || current.DispatchPaused || current.Pending != "" {
		return ErrBusy
	}
	return nil
}
