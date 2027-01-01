package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Bindings require explicit selection; retired read-only or received-todos
// grants never become complete account permissions automatically.
type toolBindingsFile struct {
	LegacyUnknown bool           `json:"legacy_unknown,omitempty"`
	Disabled      []tool.Binding `json:"disabled"` // nil is historical unknown intent; new writes use an array
	RoomIdentity
	TargetRevisions map[string]uint64 `json:"target_revisions"`
	Version         int               `json:"version"`
	Revision        uint64            `json:"revision"`
	Bindings        []tool.Binding    `json:"bindings"`
}
type toolSelection struct {
	Availability         *memberCapabilityResult   `json:"availability,omitempty"`
	ActionAuthorization  *tool.ActionAuthorization `json:"action_authorization,omitempty"`
	ActionDisabledReason string                    `json:"action_disabled_reason,omitempty"`
	tool.Definition
	PlatformID        string   `json:"platform_id,omitempty"`
	Instance          string   `json:"instance,omitempty"`
	Username          string   `json:"username,omitempty"`
	Status            string   `json:"status,omitempty"`
	ToolType          string   `json:"tool_type"`
	PlatformName      string   `json:"platform_name,omitempty"`
	Capabilities      []string `json:"capabilities"`
	UnavailableReason string   `json:"unavailable_reason,omitempty"`
	AgentID           string   `json:"agent_id"`
	MembershipID      string   `json:"membership_id"`
}
type toolsRequest struct {
	ServiceInfo
	Caller     Caller           `json:"caller"`
	Tool       string           `json:"tool,omitempty"`
	Topic      string           `json:"topic,omitempty"`
	Args       []string         `json:"args,omitempty"`
	memberRead *memberReadGrant // Server-only. Never decoded from a tool request.
	toolRun    bool             // set only by serveToolRun
	platformID string           // server-owned routing evidence; never accepted over HTTP
}
type toolBindingChange struct {
	ReadDevice   string `json:"read_device,omitempty"`
	ServiceEpoch string `json:"service_epoch"`
	RoomIdentity
	Caller                  Caller       `json:"caller"`
	ExpectedBindingRevision *uint64      `json:"expected_binding_revision,omitempty"`
	Binding                 tool.Binding `json:"binding"`
	Enabled                 bool         `json:"enabled"`
	PlatformVersion         uint64       `json:"platform_version,omitempty"`
	requestedActions        []string
	prepared                *preparedCapabilityToolChange
	restoreGrants           bool // An observed Web switch is not a request for new actions.
}

func (m *roomManager) toolDefinitions() []tool.Definition {
	if !m.config.hostTools.restricted && m.toolCatalog != nil {
		return m.toolCatalog
	}
	catalog := m.platformCatalog
	if catalog != nil {
		definitions := catalog.Tools(func(name, override string) string {
			return tool.ResolveExecutable(name, environmentValue(m.config.environment, override))
		})
		for i := range definitions {
			definitions[i].ProcessEnvironment = m.config.environment
			if adapter, ok := catalog.ProcessAdapter(definitions[i].Provider); ok && adapter.Program != nil {
				definitions[i] = adapter.Program(m.connectionEnvironment(), definitions[i], m.config.hostTools.restricted)
			}
		}
		return definitions
	}
	return []tool.Definition{}
}
func (m *roomManager) toolDefinition(name string) (tool.Definition, error) {
	for _, d := range m.toolDefinitions() {
		if d.Name == name {
			return d, nil
		}
	}
	return tool.Definition{}, ErrRequest
}
func (m *roomManager) toolBindingsPath(owner RoomIdentity) string {
	return filepath.Join(m.roomDir(owner.RoomID), "tool-bindings.json")
}
func (m *roomManager) readToolBindingsLocked(owner RoomIdentity) (toolBindingsFile, error) {
	f := toolBindingsFile{RoomIdentity: owner, Version: 2, TargetRevisions: map[string]uint64{}, Bindings: []tool.Binding{}}
	entry, err := m.workspaceRoom(owner)
	if err != nil || entry.Status != "ready" && entry.Status != "deleting" {
		return f, ErrIdentity
	}
	if err = m.store.check(false); err != nil {
		return f, err
	}
	err = readSnapshot(m.toolBindingsPath(owner), &f, 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return toolBindingsFile{RoomIdentity: owner, Version: 2, TargetRevisions: map[string]uint64{}, Bindings: []tool.Binding{}}, nil
	}
	if err != nil {
		return f, err
	}
	if f.RoomIdentity != owner || (f.Version != 1 && f.Version != 2) || f.Revision == 0 || f.Bindings == nil || len(f.Bindings)+len(f.Disabled) > 3200 {
		return f, ErrInvalid
	}
	seen := map[[4]string]bool{}
	for i, b := range append(slices.Clone(f.Bindings), f.Disabled...) {
		key := [4]string{b.AgentID, b.MembershipID, b.Tool, b.PlatformID}
		if !validText(b.AgentID) || !safeMembershipID(b.MembershipID) || !tool.ValidName(b.Tool) || seen[key] || !b.ActionAuthorization.Valid() ||
			i < len(f.Bindings) && (b.PlatformID == "") != (b.PlatformGeneration == "") || b.PlatformID != "" && (!tool.OpaqueID(b.PlatformID) || b.PlatformGeneration != "" && !tool.OpaqueID(b.PlatformGeneration)) {
			return f, ErrInvalid
		}
		seen[key] = true
	}
	if f.Version == 1 {
		f.TargetRevisions = map[string]uint64{}
		for _, b := range append(slices.Clone(f.Bindings), f.Disabled...) {
			f.TargetRevisions[toolBindingKey(b)] = f.Revision
		}
	} else {
		if f.TargetRevisions == nil || len(f.TargetRevisions) > 3200 {
			return f, ErrInvalid
		}
		for key, revision := range f.TargetRevisions {
			var parts [4]string
			if json.Unmarshal([]byte(key), &parts) != nil || toolBindingKey(tool.Binding{AgentID: parts[0], MembershipID: parts[1], Tool: parts[2], PlatformID: parts[3]}) != key || !validText(parts[0]) || !safeMembershipID(parts[1]) || !tool.ValidName(parts[2]) || parts[3] != "" && !tool.OpaqueID(parts[3]) || revision == 0 || revision > f.Revision {
				return f, ErrInvalid
			}
		}
		for _, b := range append(slices.Clone(f.Bindings), f.Disabled...) {
			if f.TargetRevisions[toolBindingKey(b)] == 0 {
				return f, ErrInvalid
			}
		}
	}
	if f.Disabled == nil {
		f.LegacyUnknown = true
	}
	return f, nil
}

type toolMemberAccess uint8

const (
	toolNormalAccess toolMemberAccess = iota
	toolLedgerRead
	toolDiscoveryRead
)

func (m *roomManager) checkToolMemberLocked(ctx context.Context, req toolsRequest) error {
	return m.checkToolMemberAdmissionLocked(ctx, req, toolNormalAccess)
}

// An owner may inspect its persisted receipts while Session replacement waits
// for an unknown platform outcome. This admits no execution or target lookup.
func (m *roomManager) checkActionLedgerReaderLocked(ctx context.Context, req toolsRequest) error {
	return m.checkToolMemberAdmissionLocked(ctx, req, toolLedgerRead)
}

func (m *roomManager) checkToolMemberAdmissionLocked(ctx context.Context, req toolsRequest, access toolMemberAccess) error {
	if scope, ok := ctx.Value(memberSendKey{}).(*memberSendScope); ok {
		if scope.member != (MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) || !m.memberSendsAvailable() {
			return ErrIdentity
		}
		return m.checkMemberAccessLocked(ctx, req, access, func(v MemberState) bool { return v.Runner.MemberSends && v.Runner.Device == scope.device })
	}
	if req.memberRead != nil {
		return m.checkMemberAccessLocked(ctx, req, access, func(v MemberState) bool {
			return canUseTools(v) || v.Runner.MemberReads && v.Runner.Device != "" && req.memberRead.sends == v.Runner.MemberSends
		})
	}
	return m.checkMemberAccessLocked(ctx, req, access, canUseTools)
}

func (m *roomManager) checkMemberAccessLocked(ctx context.Context, req toolsRequest, access toolMemberAccess, eligible func(MemberState) bool) error {
	if m.closing {
		return ErrClosing
	}
	svc, rt := m.runtimeServiceLocked(req.RoomIdentity)
	id := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	if m.busy {
		return ErrBusy
	}
	if rt != nil && rt.busy && !rt.resuming && !m.unchangedCollaborationMemberLocked(rt, id) {
		// Starting a peer holds the room slot through remote preparation.
		// Only an existing worker may read its own unchanged context.
		if len(rt.startingWorkers) == 0 ||
			rt.startingWorkers[id] || svc == nil || svc.collaborationWorker(id) == nil ||
			(access != toolDiscoveryRead && !m.workerWorkspaceReadLocked(req)) {
			return ErrBusy
		}
	}
	if svc == nil || svc.closing.Load() || svc.restarting.Load() || req.ServiceInfo != svc.info || req.Caller.Kind != "agent" {
		return ErrIdentity
	}

	if m.platformMemberChanges[id] {
		return ErrBusy
	}
	if target := svc.target(id.MembershipID); !target.IsZero() {
		status, err := target.Call[MemberStatus](ctx, InspectMember{id})
		if err != nil {
			return ErrIdentity
		}
		if rotation := status.Rotation; rotation != nil && rotation.Status != "completed" {
			// A published model target waits for the admitted turn to settle.
			// That turn still needs its original CLI/platform calls. Once it
			// stops, the ordinary rotation and platform lifecycle gates apply.
			currentModelTurn := status.Active && rotation.Status == "waiting" && rotation.Reason == "model_change" && !rotation.Cancel && m.config.models != nil && m.config.models.gate(id) != ""
			if !currentModelTurn && access != toolLedgerRead {
				return ErrBusy
			}
		}
	}
	if err := m.store.check(true); err != nil {
		return err
	}
	members, err := m.toolRosterLocked(ctx, req.RoomIdentity)
	if err != nil || !memberEligible(members, req.Caller.ID, req.Caller.MembershipID, eligible) {
		return ErrIdentity
	}
	return nil
}

// Check the bound process at both entry lookup and call registration. The
// binding or the peer startup slot may change between those two lock holds.
func (m *roomManager) workerWorkspaceReadLocked(req toolsRequest) bool {
	if !req.toolRun || req.Tool == "workspace-git" {
		return false
	}
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return false
	}
	_, d, err := m.resolveToolBindingLocked(f, req)
	if err != nil || d.InternalOnly || m.platformCatalog.ToolRuntime(d.Provider) != nil {
		return false
	}
	adapter, ok := m.platformCatalog.ProcessAdapter(d.Provider)
	return ok && adapter.WorkspaceRead != nil && adapter.WorkspaceRead(req.Args)
}

func (m *roomManager) selectionsLocked(f toolBindingsFile, caller Caller) ([]toolSelection, error) {
	selections := []toolSelection{}
	var connections *registry.Snapshot
	for entry := range platforms.BoundTools(f.Bindings, m.toolDefinitions(), caller.ID, caller.MembershipID) {
		b, d := entry.Binding, entry.Definition
		s := toolSelection{Definition: d, ToolType: d.Name, PlatformID: b.PlatformID, ActionAuthorization: b.ActionAuthorization, Capabilities: []string{}}
		s.AgentID, s.MembershipID = b.AgentID, b.MembershipID
		// Internal action availability describes registered action adapters,
		// not the native account permissions of independent CLI tools.
		if caps, err := m.referenceCapabilities(d.Provider); err == nil {
			if len(caps.Actions) == 0 {
				s.ActionDisabledReason = "No sending adapter is implemented; newly introduced actions are disabled."
			} else {
				disabled := []string{}
				for _, cap := range caps.Actions {
					if cap.Spec.DisabledReason != "" {
						disabled = append(disabled, cap.Spec.DisabledReason)
					}
				}
				if len(disabled) == len(caps.Actions) {
					slices.Sort(disabled)
					s.ActionDisabledReason = strings.Join(slices.Compact(disabled), "; ")
				}
			}
		}
		if b.PlatformID != "" {
			if connections == nil {
				file, err := m.platforms.Load()
				if err != nil {
					return nil, err
				}
				connections = &file
			}
			s.Status = "unavailable"
			for _, c := range connections.Platforms {
				if entry.MatchesConnection(c) {
					public := registry.Public(*connections, c)
					s.Instance, s.Username, s.Status = public.URL, public.Validation.Username, public.Validation.Status
					s.Name, s.PlatformName = c.ToolEntryID, c.Name
					m.toolAvailability(*connections, c, b, d, &s)
					if m.hasAccountCapabilities(d.Provider) {
						if a, _, e := registry.ResolveAccessAccount(*connections, c); e == nil {
							p := m.memberCapabilityResultLocked(MemberIdentity{RoomIdentity: f.RoomIdentity, AgentID: b.AgentID, MembershipID: b.MembershipID}, "", a, f)
							s.Availability = &p
						}
					}
				}
			}
			if s.Name == d.Name {
				s.UnavailableReason = "platform_changed"
			}
		} else if d.Provider == "" {
			if tool.ExecutableAvailable(d.Executable) {
				s.Capabilities = append(s.Capabilities, "run")
			} else {
				s.UnavailableReason = "executable_unavailable"
			}
		}
		selections = append(selections, s)
	}
	return selections, nil
}
func (m *roomManager) changeToolBindingLocked(ctx context.Context, req toolBindingChange) (resultFile toolBindingsFile, resultWaits []<-chan struct{}, resultErr error) {
	saveAttempted := false
	defer func() {
		if resultErr != nil && !saveAttempted {
			resultErr = &toolChangeNotApplied{resultErr}
		}
	}()
	var empty toolBindingsFile
	if err := ctx.Err(); err != nil {
		return empty, nil, err
	}
	if req.prepared != nil {
		if err := m.recheckCapabilityToolChangeLocked(ctx, req); err != nil {
			return empty, nil, err
		}
		if req.prepared.Preserved {
			return m.currentPreparedToolBindingsLocked(req)
		}
	}
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return empty, nil, err
	}
	if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		return empty, nil, ErrIdentity
	}
	if m.closing || m.roomBusyLocked(req.RoomIdentity) {
		return empty, nil, ErrBusy
	}
	if err := m.store.check(true); err != nil {
		return empty, nil, err
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil || entry.Status != "ready" {
		return empty, nil, ErrIdentity
	}
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return f, nil, err
	}
	if err := checkBindingRevision(f, req.Binding, req.ExpectedBindingRevision); err != nil {
		return f, nil, err
	}
	b := req.Binding
	if !b.ActionAuthorization.Valid() {
		return f, nil, ErrRequest
	}
	if b.ActionAuthorization != nil {
		d, err := m.toolDefinition(b.Tool)
		if err != nil {
			return f, nil, err
		}
		caps, err := m.referenceCapabilities(d.Provider)
		if err != nil {
			return f, nil, err
		}
		if err := validateBindingEvidence(b, caps, req.Caller.ID); err != nil {
			return f, nil, err
		}
		for _, g := range b.ActionAuthorization.Grants {
			cap, ok := caps.Actions[platform.Operation(g.Operation)]
			if ok && cap.Spec.DisabledReason != "" {
				return f, nil, invalidField("action_authorization", cap.Spec.DisabledReason)
			}
			if !ok || cap.Spec.TargetKind != g.TargetKind || (len(cap.Spec.ObjectTypes) > 0 && !slices.Contains(cap.Spec.ObjectTypes, g.ObjectType)) {
				return f, nil, invalidField("action_authorization", "action adapter is not implemented for this target; sending remains disabled")
			}
		}
		b.ActionAuthorization = &tool.ActionAuthorization{Version: 1, Revision: f.Revision + 1, Grants: append([]tool.ActionGrant(nil), b.ActionAuthorization.Grants...)}
	} else if len(b.CapabilityEvidence) != 0 {
		return f, nil, ErrRequest
	}
	if !validText(b.AgentID) || !safeMembershipID(b.MembershipID) || !tool.ValidName(b.Tool) || b.PlatformGeneration != "" {
		return f, nil, ErrRequest
	}
	if req.Enabled {
		members, err := m.toolRosterLocked(ctx, req.RoomIdentity)
		if err != nil || !memberEligible(members, b.AgentID, b.MembershipID, func(v MemberState) bool {
			if req.ReadDevice == "" {
				return canBindTools(v)
			}
			if !entry.IsDirect || !entry.Selection.MemberReads || entry.Selection.MemberDevice != req.ReadDevice ||
				!v.Runner.MemberReads || v.Runner.Device != req.ReadDevice || !m.workerOwner(req.Caller.ID) ||
				!validMemberActions(b.ActionAuthorization, v.Runner.MemberSends) || len(b.CapabilityEvidence) != 0 || req.ExpectedBindingRevision == nil {
				return false
			}
			runner, _, e := m.selectMemberDevice(req.ReadDevice, v.Runner.Runtime, entry.Selection)
			return e == nil && v.Runner == runner
		}) {
			return f, nil, ErrIdentity
		}
		d, err := m.toolDefinition(b.Tool)
		if err != nil {
			return f, nil, err
		}
		if req.ReadDevice != "" && (m.platformCatalog.MemberRead(d.Provider) == nil || b.ActionAuthorization != nil && !m.memberSendProvider(d.Provider)) {
			return f, nil, ErrIdentity
		}
		if d.Provider != "" {
			file, err := m.platforms.Load()
			if err != nil {
				return f, nil, err
			}
			found := false
			for _, c := range file.Platforms {
				if c.ID == b.PlatformID && c.Provider == d.Provider {
					if c.ToolEntryID == "" {
						return f, nil, invalidField("tool", "platform type has no registered tool entry")
					}
					if c.Version != req.PlatformVersion {
						return f, nil, versionConflict("platform_version", req.PlatformVersion, c.Version, "Check the exact connection and account; this does not establish prior authorization.")
					}
					if _, _, err := registry.ResolveAccessAccount(file, c); err != nil {
						return f, nil, ErrConflict
					}
					for _, e := range b.CapabilityEvidence {
						if e.Account != c.Validation.Account || e.CredentialVersion != c.CredentialVersion {
							return f, nil, ErrIdentity
						}
					}
					b.PlatformGeneration = c.Generation
					found = true
				}
			}
			if !found {
				return f, nil, ErrRequest
			}
		} else if b.PlatformID != "" || req.PlatformVersion != 0 {
			return f, nil, ErrRequest
		}
	} else if req.PlatformVersion != 0 || b.PlatformID != "" && !tool.OpaqueID(b.PlatformID) {
		return f, nil, ErrRequest
	}
	// A revocation must identify the exact platform. Never disable a sibling
	// account based on a type name or whichever binding happens to be first.
	if !req.Enabled {
		d, err := m.toolDefinition(b.Tool)
		if err != nil || d.Provider != "" && b.PlatformID == "" || d.Provider == "" && b.PlatformID != "" {
			return f, nil, ErrRequest
		}
	}
	// An identical saved choice preserves its revision and active calls.
	if !req.Enabled && b.PlatformID != "" {
		// Keep the saved intent under the same revision check as the switch.
		// Evidence expires and must be checked again on restore.
		if saved := f.savedBinding(b); saved != nil {
			b = *saved
			b.CapabilityEvidence = nil
		}
	}
	for i, old := range append(slices.Clone(f.Bindings), f.Disabled...) {
		candidate := b
		if old.ActionAuthorization != nil && candidate.ActionAuthorization != nil && slices.Equal(old.ActionAuthorization.Grants, candidate.ActionAuthorization.Grants) {
			candidate.ActionAuthorization = old.ActionAuthorization
		}
		if req.Enabled == (i < len(f.Bindings)) && reflect.DeepEqual(old, candidate) {
			saveAttempted = true // The saved binding already exists; publication can still be uncertain.
			return f, nil, m.notifyCollaborationLeadToolLocked(ctx, req.RoomIdentity)
		}
	}
	if f.Disabled == nil {
		f.Disabled = []tool.Binding{}
	}
	f.Disabled = slices.DeleteFunc(f.Disabled, func(old tool.Binding) bool {
		return old.AgentID == b.AgentID && old.MembershipID == b.MembershipID && old.Tool == b.Tool && old.PlatformID == b.PlatformID
	})
	if !req.Enabled {
		f.Disabled = append(f.Disabled, b)
	}
	f.Bindings = slices.DeleteFunc(f.Bindings, func(old tool.Binding) bool {
		return old.AgentID == b.AgentID && old.MembershipID == b.MembershipID && old.Tool == b.Tool && old.PlatformID == b.PlatformID
	})
	if req.Enabled {
		f.Bindings = append(f.Bindings, b)
	}
	if len(f.Bindings)+len(f.Disabled) > 3200 || len(f.TargetRevisions) >= 3200 && f.TargetRevisions[toolBindingKey(b)] == 0 || f.Revision == ^uint64(0) {
		return f, nil, ErrCapacity
	}
	f.Revision++
	f.Version = 2
	f.TargetRevisions[toolBindingKey(b)] = f.Revision
	saveAttempted = true
	if err = m.store.save(m.toolBindingsPath(f.RoomIdentity), f, 1<<20); err != nil {
		return f, nil, err
	}
	m.invalidateRoomLocked("tools", MemberIdentity{RoomIdentity: f.RoomIdentity, AgentID: b.AgentID, MembershipID: b.MembershipID})
	if req.prepared != nil {
		projectCommittedCapabilityToolChange(req.prepared, f)
	}
	pending := m.cancelPlatformCallsLocked(func(c *platformCall) bool {
		return c.owner == req.RoomIdentity && c.agentID == b.AgentID && c.membershipID == b.MembershipID && (c.tool == membertools.ToolsList || c.tool == b.Tool && c.platformID == b.PlatformID)
	})
	err = m.notifyCollaborationLeadToolLocked(ctx, req.RoomIdentity)
	return f, pending, err
}

// Skill discovery and execution must use the same frozen repository binding.
func (m *roomManager) managedToolLead(id RoomIdentity, provider string) (*MemberIdentity, error) {
	entry, err := m.workspaceRoom(id)
	if err != nil || !entry.Selection.Collaboration {
		return nil, err
	}
	config, err := m.readWorkspaceRoomConfig(entry)
	if err != nil || config.Collaboration == nil {
		return nil, err
	}
	d := config.Collaboration.Definition
	if d.CodePolicy == nil || provider != d.CodePolicy.Bindings.Repository.Repository.Provider {
		return nil, nil
	}
	return &d.Lead, nil
}

// Agent tools add process-only preparation after the shared platform admission.
func (m *roomManager) prepareToolLocked(ctx context.Context, req toolsRequest) (tool.Process, *platformCall, context.Context, error) {
	if svc, _ := m.runtimeServiceLocked(req.RoomIdentity); svc != nil && req.Caller.Kind == "agent" && !svc.collaborationAdmitted(MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}) {
		return tool.Process{}, nil, nil, ErrConflict
	}
	if req.Tool == "workspace-git" {
		return m.prepareWorkspaceGitLocked(ctx, req)
	}
	var p tool.Process
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return p, nil, nil, err
	}
	_, definition, err := m.resolveToolBindingLocked(f, req)
	if err != nil {
		return p, nil, nil, err
	}
	if definition.InternalOnly {
		return p, nil, nil, ErrRequest
	}
	if entry, readErr := m.workspaceRoom(req.RoomIdentity); readErr == nil && entry.Selection.Collaboration {
		if source, ok := m.platformCatalog.TaskSource(definition.Provider); ok && source.ManagedArguments != nil {
			if err := source.ManagedArguments(req.Args); err != nil {
				return p, nil, nil, toolRuntimeError(err)
			}
		}
	}
	if len(req.Args) > 4096 {
		return p, nil, nil, ErrRequest
	}
	help := tool.Help(req.Args)
	managedCode := false
	adapter, hasAdapter := m.platformCatalog.ProcessAdapter(definition.Provider)
	if definition.Provider != "" && !hasAdapter {
		return p, nil, nil, ErrRequest
	}
	lead, err := m.managedToolLead(req.RoomIdentity, definition.Provider)
	if err != nil {
		return p, nil, nil, err
	}
	if lead != nil {
		managedCode = true
		if !hasAdapter || adapter.CodeArguments == nil {
			return p, nil, nil, ErrRequest
		}
		if adapter.CodeReadArgs != nil {
			req.Args, err = adapter.CodeReadArgs(req.Args)
			if err != nil {
				return p, nil, nil, toolRuntimeError(err)
			}
			p.Args = req.Args
		}
		arguments := adapter.CodeArguments
		if req.Caller.ID == lead.AgentID && req.Caller.MembershipID == lead.MembershipID && adapter.CodeVerificationArguments != nil {
			arguments = adapter.CodeVerificationArguments
		}
		if err := arguments(req.Args); err != nil {
			return p, nil, nil, toolRuntimeError(err)
		}
	}
	var memberCommand isolatedMemberCommand
	if hasAdapter {
		if m.config.hostTools.restricted && adapter.WorkspaceArguments != nil {
			memberCommand, err = m.isolatedToolWorkspaceLocked(req, definition.Provider)
			if err != nil {
				return p, nil, nil, err
			}
		}
		if memberCommand.directory != "" {
			help, err = adapter.WorkspaceArguments(req.Args)
		} else {
			help, err = adapter.Arguments(req.Args, m.config.hostTools.restricted)
		}
		if err != nil {
			return p, nil, nil, toolRuntimeError(err)
		}
	}
	admission, call, callCtx, err := m.preparePlatformCallLocked(ctx, req, help)
	if err != nil {
		return p, nil, nil, err
	}
	p.Definition = admission.definition
	p.TempRoot = m.config.platformTempRoot
	if m.config.hostTools.restricted && !hasAdapter {
		m.finishPlatformCallLocked(call)
		return p, nil, nil, hostToolUnavailable("external_tools")
	}
	p.Values = map[string]string{}
	if admission.account.PlatformID != "" {
		p.Values = map[string]string{"instance": admission.account.URL, "token": admission.secret.Reveal()}
	}
	prepared := false
	defer func() {
		if !prepared {
			m.finishPlatformCallLocked(call)
		}
	}()

	if hasAdapter {
		// Help receives only public executable metadata, never an access account.
		var profile *platform.CLIProfile
		if help {
			if file, loadErr := m.platforms.Load(); loadErr == nil {
				for _, c := range file.Platforms {
					if c.ID == call.platformID && c.Provider == definition.Provider && c.CLIProfile != nil {
						copy := *c.CLIProfile
						profile = &copy
					}
				}
			}
		}
		environment := m.platformExecutionEnvironment()
		if memberCommand.directory != "" {
			if !help && admission.account.URL != memberCommand.origin {
				return p, nil, nil, ErrConflict
			}
			p.Directory, environment.CommandExecution = memberCommand.directory, memberCommand.run
		}
		p, err = adapter.Prepare(platforms.ProcessRequest{Entry: req.Tool, Environment: environment, Process: p, Account: admission.account, HelpProfile: profile, Args: req.Args, Help: help, Restricted: m.config.hostTools.restricted, ManagedCode: managedCode})
		if err != nil {
			return p, nil, nil, toolRuntimeError(err)
		}
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil {
		return p, nil, nil, err
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return p, nil, nil, err
	}
	for _, member := range saved.Members {
		if m.config.hostTools.restricted {
			break // use the private process directory; never inspect a repository
		}
		if member.AgentID == req.Caller.ID && member.MembershipID == req.Caller.MembershipID && member.Workspace != "" {
			resolved := resolveMemberWorkspace(m.roomDir(req.RoomID), *saved.Workspace, member)
			dir := resolved.Directory
			if resolved.Source == "external" {
				if _, err := m.normalizeWorkspaceDirectories(saved, *saved.Workspace, true); err != nil {
					return p, nil, nil, err
				}
			}
			if err := checkWorkspaceDirectory(m.roomDir(req.RoomID), member.Workspace); err != nil {
				return p, nil, nil, err
			}
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				p.Directory = dir
			}
		}
	}
	prepared = true
	return p, call, callCtx, nil
}

// Called at every execution guard for adapters requiring an explicit new grant.
// Legacy capabilities retain their existing admission contract.
type actionAuthorizationUnavailable struct {
	cause      error
	ReasonCode string
	NextAction string
	Message    string
}

func (e *actionAuthorizationUnavailable) Error() string { return e.Message }
func (e *actionAuthorizationUnavailable) Unwrap() error { return e.cause }

func (m *roomManager) checkActionAuthorizationLocked(req toolsRequest, access platform.AccessContext, spec platform.ActionSpec, target platform.TargetIdentity) error {
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return err
	}
	for _, b := range f.Bindings {
		if b.AgentID == req.Caller.ID && b.MembershipID == req.Caller.MembershipID && b.PlatformID == access.PlatformID && b.PlatformGeneration == access.Generation && b.ActionAuthorization != nil {
			if access.ActionAuthorizationVersion != b.ActionAuthorization.Revision {
				return &actionAuthorizationUnavailable{cause: ErrConflict, ReasonCode: "action_revision_changed", NextAction: "retry_check", Message: "Member action settings changed; resolve the current target again."}
			}
			for _, g := range b.ActionAuthorization.Grants {
				if g.Operation == string(spec.Operation) && g.TargetKind == spec.TargetKind && g.ObjectType == target.Object.Type {
					if spec.BindingEvidence != "" && !currentCapabilityEvidence(b.Evidence(spec.BindingEvidence), spec, access, target) {
						return &actionAuthorizationUnavailable{cause: ErrIdentity, ReasonCode: "binding_evidence_missing_or_stale", NextAction: "enable_member_tool", Message: "The configured action needs current member evidence. Explicitly repair this member's granted capability."}
					}
					return nil
				}
			}
		}
	}
	return &actionAuthorizationUnavailable{cause: ErrConflict, ReasonCode: "member_action_not_configured", NextAction: "enable_member_tool", Message: "Member action is not configured. Explicitly enable the requested action for this member and exact platform."}
}

func (f toolBindingsFile) savedBinding(target tool.Binding) *tool.Binding {
	for _, bindings := range [][]tool.Binding{f.Bindings, f.Disabled} {
		for _, b := range bindings {
			if b.AgentID == target.AgentID && b.MembershipID == target.MembershipID && b.PlatformID == target.PlatformID && b.Tool == target.Tool {
				return &b
			}
		}
	}
	return nil
}

func (f toolBindingsFile) restoreBinding(target tool.Binding, generation string, requiresGrants bool) (*tool.Binding, error) {
	b := f.savedBinding(target)
	if b == nil {
		return nil, invalidField("binding", "no saved tool binding; use the complete tool workflow for initial setup")
	}
	if b.PlatformGeneration != generation || requiresGrants && b.ActionAuthorization == nil {
		return nil, conflictReason("binding", "saved tool authorization cannot be restored for this account", "Use member get and the complete tool workflow to reconcile the exact account and grants; never infer default actions.")
	}
	return b, nil
}

// Canonical JSON tuples avoid delimiter collisions and retain tombstones for ABA checks.
func toolBindingKey(b tool.Binding) string {
	data, _ := json.Marshal([4]string{b.AgentID, b.MembershipID, b.Tool, b.PlatformID})
	return string(data)
}
func checkBindingRevision(f toolBindingsFile, b tool.Binding, expected *uint64) error {
	actual := f.TargetRevisions[toolBindingKey(b)]
	if expected != nil && *expected != actual {
		return versionConflict("expected_binding_revision", *expected, actual, "Read this exact binding and reconcile the requested change; no configuration was saved.")
	}
	return nil
}
func (m *roomManager) currentPreparedToolBindingsLocked(req toolBindingChange) (toolBindingsFile, []<-chan struct{}, error) {
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err == nil {
		projectCommittedCapabilityToolChange(req.prepared, f)
	}
	return f, nil, err
}
func projectCommittedCapabilityToolChange(p *preparedCapabilityToolChange, f toolBindingsFile) {
	p.Capabilities.ToolRevision = f.Revision
	for _, b := range f.Bindings {
		if toolBindingKey(b) == toolBindingKey(p.Binding) {
			p.Binding = b
			if b.ActionAuthorization != nil {
				p.Capabilities.ActionRevision = b.ActionAuthorization.Revision
			}
		}
	}
}

// This proof is local to the authoritative save boundary. Every error after
// entering Store.save remains uncertain, including failures before rename.
type toolChangeNotApplied struct{ error }

func (e *toolChangeNotApplied) Unwrap() error { return e.error }
