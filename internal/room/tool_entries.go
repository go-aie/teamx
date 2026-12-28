package room

import (
	"context"
	"errors"
	"slices"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Snapshot I/O stays inside the existing manager gate. The pure resolver asks
// for connections only when lookup reaches a binding that needs them.
func (m *roomManager) resolveToolBindingLocked(f toolBindingsFile, req toolsRequest) (tool.Binding, tool.Definition, error) {
	if m.managedWorkerLocked(req) {
		return tool.Binding{}, tool.Definition{}, managedWorkerToolDenied()
	}
	query := platforms.ToolQuery{AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID, Tool: req.Tool, PlatformID: req.platformID}
	definitions := m.toolDefinitions()
	entry, err := platforms.ResolveToolEntry(f.Bindings, definitions, query, nil)
	var resolution *platforms.EntryError
	if errors.As(err, &resolution) && resolution.Code == platforms.EntryConnectionsRequired {
		file, loadErr := m.platforms.Load()
		if loadErr != nil {
			return entry.Binding, entry.Definition, loadErr
		}
		entry, err = platforms.ResolveToolEntry(f.Bindings, definitions, query, &file)
		if err == nil && req.memberRead != nil {
			err = req.memberRead.check(m, f, entry, file, req.Tool)
		}
	} else if req.memberRead != nil {
		// A type alias or process entry cannot establish an exact account.
		return entry.Binding, entry.Definition, ErrIdentity
	}
	return entry.Binding, entry.Definition, toolEntryError(err)
}

// Keep existing request/conflict details at the admission boundary.
func toolEntryError(err error) error {
	var resolution *platforms.EntryError
	if !errors.As(err, &resolution) {
		return err
	}
	switch resolution.Code {
	case platforms.EntryNotFound:
		return ErrRequest
	case platforms.EntryAmbiguous:
		return conflictReason("tool", "platform is ambiguous", "Use the exact entry from teamx tools list.")
	case platforms.EntryProviderAlias:
		return invalidField("tool", "use an exact entry from teamx tools list")
	default:
		return err
	}
}

func (m *roomManager) checkToolEntryLocked(req toolsRequest) error {
	return toolEntryError(platforms.CheckPublicToolEntry(m.toolDefinitions(), req.Tool))
}

func (m *roomManager) toolAvailability(file registry.Snapshot, p registry.Record, b tool.Binding, d tool.Definition, s *toolSelection) {
	defer func() { slices.Sort(s.Capabilities) }()
	account, _, err := registry.ResolveAccessAccount(file, p)
	if err != nil {
		s.Status = "unavailable"
		s.UnavailableReason = "account_unavailable"
		return
	}
	executable := d.Executable
	if m.connectionProviders[d.Provider].Runtime.Program != nil && account.CLIProfile != nil {
		execution, _ := m.selectedPlatformProgram(d.Provider, account.CLIProfile)
		d.Executable = execution.Executable
		d.Dependencies = execution.Dependencies
		d.ProcessEnvironment = execution.ProcessEnvironment
		executable = d.Executable
	}
	if m.hasAccountCapabilities(d.Provider) && account.CLIProfile != nil {
		if runtime, ok := m.connectionProviders[d.Provider].Runtime.Native.(interface {
			Executable(platform.CLIProfile) string
		}); ok {
			executable = runtime.Executable(*account.CLIProfile)
		} else {
			executable = ""
		}
	}
	reads := m.connectionProviders[d.Provider].Runtime.Reads
	readAvailable := reads.Available != nil && account.CLIProfile != nil && reads.Available(*account.CLIProfile) && (reads.Messages != nil || reads.Document != nil || reads.Target != nil)
	if reads.AccountMessages != nil && reads.Messages == nil && account.CLIProfile == nil && m.connectionProviders[d.Provider].Authorization != nil {
		readAvailable = true
	}
	available := d.InternalOnly && readAvailable
	if !available {
		available = tool.ExecutableAvailable(executable) && tool.DependenciesAvailable(d)
	}
	if readAvailable {
		s.Capabilities = append(s.Capabilities, "read")
	}
	if !d.InternalOnly && available {
		s.Capabilities = append(s.Capabilities, "run")
	}
	if !available {
		s.UnavailableReason = "executable_unavailable"
	}
	// Selected HTTP actions may operate independently of a tool executable.
	reference, _ := m.platformCatalog.ReferenceApplication(d.Provider)
	if reference.IndependentOfTool || m.platformCatalog.ProfileAuthorization(d.Provider) != nil && available {
		s.Capabilities = append(s.Capabilities, "read")
		if m.connectionProviders[d.Provider].Capability.SupportsPin != nil && !m.connectionProviders[d.Provider].Capability.SupportsPin() {
			s.ActionDisabledReason = "Account-pinned actions are unavailable on this server."
			return
		}
		if caps, err := m.referenceCapabilities(d.Provider); err == nil {
			for _, cap := range caps.Actions {
				if cap.Spec.DisabledReason != "" {
					continue
				}
				if cap.Spec.RequiresAuthorization {
					granted := false
					if b.ActionAuthorization != nil {
						for _, g := range b.ActionAuthorization.Grants {
							if g.Operation == string(cap.Spec.Operation) {
								granted = true
							}
						}
					}
					if cap.Spec.BindingEvidence != "" {
						e := b.Evidence(cap.Spec.BindingEvidence)
						if e == nil || !e.Current(cap.Spec.BindingEvidence, platform.AccessContext{Account: account.Identity, CredentialVersion: account.CredentialVersion}, e.Target) {
							granted = false
						}
					}
					if !granted {
						continue
					}
				}
				if m.hasAccountCapabilities(d.Provider) {
					ready := false
					for _, checked := range m.platformCapabilityResultLocked(p).Capabilities {
						if checked.Name == string(cap.Spec.Operation) && checked.State == "ready" {
							ready = true
						}
					}
					if !ready {
						continue
					}
				}
				s.Capabilities = append(s.Capabilities, string(cap.Spec.Operation))
			}
		}
	}
}

func (m *roomManager) entrySkillTopic(d tool.Definition, entry, topic string) ([]byte, error) {
	return m.platformCatalog.ReadToolSkill(d.Name, entry, topic, m.config.hostTools.restricted)
}

// An explicit entry constrains all nested built-in operations, including calls
// that restore a saved reference. A mismatch is rejected before admission.
type toolEntryContextKey struct{}
type toolEntryContext struct{ entry, platformID, provider, toolType string }

func (m *roomManager) withToolEntry(ctx context.Context, req toolsRequest) (context.Context, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.managedWorkerLocked(req) {
		return ctx, managedWorkerToolDenied()
	}
	if err := m.checkToolMemberLocked(ctx, req); err != nil {
		return ctx, err
	}
	// Workspace Git retains its independent repository admission contract.
	if req.Tool == "workspace-git" {
		if req.memberRead != nil {
			return ctx, ErrIdentity
		}
		if m.config.hostTools.restricted {
			return ctx, hostToolUnavailable("managed_repository")
		}
		return ctx, nil
	}
	if err := m.checkToolEntryLocked(req); err != nil {
		return ctx, err
	}
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return ctx, err
	}
	b, d, err := m.resolveToolBindingLocked(f, req)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, toolEntryContextKey{}, toolEntryContext{req.Tool, b.PlatformID, d.Provider, d.Name}), nil
}

func constrainToolRequest(ctx context.Context, req toolsRequest) (toolsRequest, error) {
	if entry, ok := ctx.Value(toolEntryContextKey{}).(toolEntryContext); ok {
		if req.platformID != "" && req.platformID != entry.platformID || req.Tool != entry.provider && req.Tool != entry.toolType && req.Tool != entry.entry {
			return req, ErrIdentity
		}
		req.Tool, req.platformID = entry.entry, entry.platformID
		if scope, ok := ctx.Value(memberSendKey{}).(*memberSendScope); ok {
			req.memberRead = scope.grant
		}
	}
	return req, nil
}

// Source envelopes retain their subscription identity. Resolve that exact
// saved association before consulting any member binding, including retired
// sources; never guess an account from the native object or provider alone.
func (m *roomManager) sourcePlatformLocked(owner RoomIdentity, source platform.SourceRef) (string, error) {
	for _, state := range m.notifications.StatesLocked(owner) {
		meta := state.Metadata()
		if meta.Key.SubscriptionID == source.SubscriptionID && meta.Key.Source.Provider == source.Provider && meta.Key.Source.Channel == source.Channel {
			return meta.PlatformID, nil
		}
	}
	// Imported historical envelopes may outlive the saved source. Their exact
	// native recipient and instance can resolve a unique account, but a missing
	// recipient or duplicate platform is ambiguous and must never pick a default.
	if !source.Reference.RecipientID.Valid() {
		return "", ErrIdentity
	}
	file, err := m.platforms.Load()
	if err != nil {
		return "", err
	}
	id := ""
	for _, p := range file.Platforms {
		a, _, err := registry.ResolveAccessAccount(file, p)
		if err != nil || a.Identity.Provider != source.Provider || a.Identity.Instance != source.Instance || a.Identity.ID != source.Reference.RecipientID || source.Reference.AccountTenant.Valid() && a.Identity.Tenant != source.Reference.AccountTenant {
			continue
		}
		if id != "" {
			return "", ErrIdentity
		}
		id = p.ID
	}
	if id == "" {
		return "", ErrIdentity
	}
	return id, nil
}

// Retain the original account binding as a revocable service grant. It never
// grants a managed author direct access to platform processes or their Skills.
func (m *roomManager) managedWorkerLocked(req toolsRequest) bool {
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	if svc == nil {
		return false
	}
	run := svc.collaborationWorker(MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID})
	return run != nil && run.ManagedCommit()
}

func managedWorkerToolDenied() error {
	return &requestDiagnostic{
		cause: ErrIdentity, Reason: "managed_worker", Outcome: "not_applied",
		Message: "TeamX handles platform access for this assignment. No tool binding change is needed.",
		Hint:    `Work in the assigned directory. Use "$TEAMX_CLI" collaboration status --check -- COMMAND and collaboration submit_delivery --help. Ask the Lead for missing platform information via collaboration message.`,
	}
}

func (m *roomManager) discoveryBindingsLocked(ctx context.Context, req toolsRequest) (toolBindingsFile, error) {
	if m.managedWorkerLocked(req) {
		return toolBindingsFile{}, managedWorkerToolDenied()
	}
	if err := m.checkToolMemberAdmissionLocked(ctx, req, toolDiscoveryRead); err != nil {
		return toolBindingsFile{}, err
	}
	return m.readToolBindingsLocked(req.RoomIdentity)
}

func (m *roomManager) toolListLocked(ctx context.Context, req toolsRequest) ([]agentToolEntry, uint64, error) {
	f, err := m.discoveryBindingsLocked(ctx, req)
	if err != nil {
		return nil, 0, err
	}
	if req.memberRead != nil {
		allowed := map[string]string{}
		for _, d := range m.toolDefinitions() {
			if m.platformCatalog.MemberRead(d.Provider) != nil {
				allowed[d.Name] = d.Provider
			}
		}
		f.Bindings = slices.DeleteFunc(f.Bindings, func(b tool.Binding) bool {
			return allowed[b.Tool] == "" || !validMemberActions(b.ActionAuthorization, req.memberRead.sends && m.memberSendProvider(allowed[b.Tool])) || len(b.CapabilityEvidence) != 0
		})
	}
	selections, err := m.selectionsLocked(f, req.Caller)
	if err != nil {
		return nil, 0, err
	}
	entries := projectToolSelections(m.platformCatalog, m.config.hostTools.restricted, selections)
	if req.memberRead != nil {
		for i, e := range entries {
			// No transport, internal routing, action or management information.
			entries[i] = agentToolEntry{Name: e.Name, ToolType: e.ToolType, Description: m.platformCatalog.MemberReadDescription(e.Provider), PlatformName: e.PlatformName, Username: e.Username, Status: e.Status, UnavailableReason: e.UnavailableReason, Capabilities: []string{}}
			if e.UnavailableReason == "" && e.Name != "" {
				entries[i].Capabilities = []string{"read"}
				if req.memberRead.sends && e.ConfiguredActions != nil {
					entries[i].Capabilities = append(entries[i].Capabilities, "group_send")
					entries[i].Description += "。可通过 propose_send 核对并提交群消息草稿"
				}
				entries[i].Skill = `tools_skill({"entry":"` + e.Name + `"})`
			}
		}
	}
	return entries, f.Revision, nil
}

func (m *roomManager) toolSkill(ctx context.Context, req toolsRequest) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, err := m.discoveryBindingsLocked(ctx, req)
	if err != nil {
		return nil, err
	}
	if err := m.checkToolEntryLocked(req); err != nil {
		return nil, err
	}
	_, d, err := m.resolveToolBindingLocked(f, req)
	if err != nil {
		return nil, ErrRequest
	}
	if req.Topic == "" {
		if text, ok := m.platformCatalog.ToolText(d.Name, m.config.hostTools.restricted); ok && text.Topics["managed-code"] != "" {
			lead, err := m.managedToolLead(req.RoomIdentity, d.Provider)
			if err != nil {
				return nil, err
			}
			if lead != nil {
				req.Topic = "managed-code"
			}
		}
	}
	data, err := m.entrySkillTopic(d, req.Tool, req.Topic)
	if err != nil {
		if req.Topic != "" {
			return nil, invalidField("topic", err.Error())
		}
		return nil, ErrRequest
	}
	return data, nil
}
