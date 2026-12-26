package room

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
)

// One source resolution owns its admitted call through durable linkage. This
// private scope carries no identity DTO and is never persisted or sent to Agents.
type referenceResolutionScope struct {
	ctx    context.Context
	finish func()
}
type referenceResolutionScopeKey struct{}

// Static capability descriptions require neither credentials nor tool processes.
type referenceAdapterFactory func() platform.ReferenceCapabilities

func (m *roomManager) initPlatformReferences() {
	var definitions []platforms.Definition
	if m.platformCatalog != nil {
		definitions = m.platformCatalog.Definitions()
	}
	if m.toolBindingPreparers == nil {
		m.toolBindingPreparers = map[string]bindingEvidencePreparer{}
		for _, d := range definitions {
			if d.ReferenceApplication != nil && d.ReferenceApplication.GrantPlan != nil {
				m.toolBindingPreparers[d.Type.Provider] = m.prepareCapabilityToolChange
			}
		}
	}
	if m.bindingEvidencePreparers == nil {
		m.bindingEvidencePreparers = map[string]bindingEvidencePreparer{}
		for _, d := range definitions {
			if d.ReferenceApplication != nil && d.ReferenceApplication.Evidence != nil {
				m.bindingEvidencePreparers[d.Type.Provider] = m.prepareCapabilityBindingEvidence
			}
		}
	}

	if m.inboxAdmissionResolvers == nil {
		m.inboxAdmissionResolvers = map[string]inboxAdmissionResolver{}
		for _, d := range definitions {
			if d.ReferenceApplication != nil && d.ReferenceApplication.Inbox != nil {
				m.inboxAdmissionResolvers[d.Type.Provider] = m.resolvePlatformInboxAdmission
			}
		}
	}

	if m.referenceAdapters == nil {
		m.referenceAdapters = map[string]referenceAdapterFactory{}
		for _, d := range definitions {
			if d.References != nil {
				provider := d.Type.Provider
				m.referenceAdapters[provider] = func() platform.ReferenceCapabilities {
					caps, _ := m.platformCatalog.ReferenceCapabilities(provider)
					return caps
				}
			}
		}
	}
	if m.referenceExecutors == nil {
		m.referenceExecutors = map[string]referenceActionPreparer{}
		for _, d := range definitions {
			if d.ReferenceApplication != nil {
				provider := d.Type.Provider
				m.referenceExecutors[provider] = func(ctx context.Context, id MemberIdentity, a platform.AccessContext) (referenceActionSession, error) {
					return m.prepareReferenceAction(ctx, id, a, provider, false)
				}
			}
		}
	}
	if m.actionResolvers == nil {
		m.actionResolvers = map[string]actionTargetResolver{}
		for _, d := range definitions {
			if d.ReferenceApplication != nil {
				provider := d.Type.Provider
				m.actionResolvers[provider] = func(ctx context.Context, id MemberIdentity, l platform.TargetLocator) (platform.TargetResolution, referenceActionSession, error) {
					return m.resolveReferenceActionTarget(ctx, id, l, provider)
				}
			}
		}
	}
	if m.referenceResolvers == nil {
		m.referenceResolvers = map[string]followupResolver{}
		for _, d := range definitions {
			if d.ReferenceApplication != nil && d.ReferenceApplication.Followup != nil {
				m.referenceResolvers[d.Type.Provider] = m.resolveReferenceFollowup
			}
		}
	}
}

func (m *roomManager) referenceCapabilities(provider string) (platform.ReferenceCapabilities, error) {
	factory := m.referenceAdapters[provider]
	if factory == nil {
		return platform.ReferenceCapabilities{}, platform.ErrReference
	}
	return factory(), nil
}

// Shared by runtime assembly and isolated provider acceptance. Registration
// changes only the adapter maps; ownership and capability dispatch stay here.
func (m *roomManager) bindPlatformReferences(svc *service) {
	svc.maintainShared.Store(&sharedInboxMaintenance{run: func(ctx context.Context) error { return m.maintainSharedInbox(ctx, svc) }})
	svc.maintainInbox.Store(&inboxMaintenance{run: func(ctx context.Context, id MemberIdentity) error {
		return m.maintainMemberInbox(ctx, svc, id)
	}})

	svc.resolveInboxAdmission = func(ctx context.Context, source platform.SourceRef) (json.RawMessage, error) {
		resolve := m.inboxAdmissionResolvers[source.Provider]
		if resolve == nil {
			return nil, ErrBusy
		}
		return resolve(ctx, svc, source)
	}
	svc.authorizeReceipt = func(id MemberIdentity, entries []InboxEntry) (func(), error) {
		// The input owner already holds Store.mu. Never wait for a manager
		// that may be waiting on this Room or its actors.
		if !m.mu.TryLock() {
			return nil, ErrBusy
		}
		current, _ := m.runtimeServiceLocked(id.RoomIdentity)
		if current != svc || m.closing || svc.closing.Load() || svc.restarting.Load() {
			m.mu.Unlock()
			return nil, ErrIdentity
		}
		for _, entry := range entries {
			if err := m.checkInboxSourceLocked(id.RoomIdentity, entry.Item.Source); err != nil {
				m.mu.Unlock()
				return nil, err
			}
		}
		return m.mu.Unlock, nil
	}
	svc.materialAttachments = svc.roomMaterialAttachments(&materialAttachments{download: m.downloadAttachment, check: m.checkMaterialAttachments, checkInbox: m.checkMCPInboxSources})
	svc.beginPlatformMemberChange = func(ctx context.Context, id MemberIdentity) (func(), error) {
		return m.beginPlatformMemberChange(ctx, svc, id)
	}
	// Serialize only the final evidence check and durable linkage with binding
	// changes. Network requests and cancellation waits never hold this gate.
	svc.referenceCommit = func(ctx context.Context, id MemberIdentity, access platform.AccessContext, commit func() (followupEvent, error)) (followupEvent, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		req := toolsRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(id), Tool: m.platformToolType(access.Account.Provider)}
		current, _ := m.runtimeServiceLocked(id.RoomIdentity)
		if current != svc {
			return followupEvent{}, ErrIdentity
		}
		if err := m.checkToolMemberLocked(ctx, req); err != nil {
			return followupEvent{}, err
		}
		if scope, _ := ctx.Value(referenceResolutionScopeKey{}).(*referenceResolutionScope); scope != nil && scope.ctx != nil {
			if err := scope.ctx.Err(); err != nil {
				return followupEvent{}, err
			}
		}

		if access.Valid() {
			if err := m.checkReferenceAccessLocked(ctx, req, access); err != nil {
				return followupEvent{}, err
			}
		}
		return commit()
	}

	svc.referenceSpecs = func(provider string) []platform.ActionSpec {
		capabilities, _ := m.referenceCapabilities(provider)
		specs := []platform.ActionSpec{}
		for _, action := range capabilities.Actions {
			specs = append(specs, action.Spec)
		}
		sort.Slice(specs, func(i, j int) bool { return specs[i].Operation < specs[j].Operation })
		return specs
	}
	svc.referenceResolver = func(ctx context.Context, id MemberIdentity, source platform.SourceRef) (platform.TargetResolution, platform.AccessContext, error) {
		m.mu.Lock()
		current, _ := m.runtimeServiceLocked(id.RoomIdentity)
		resolve := m.referenceResolvers[source.Provider]
		closing := m.closing
		m.mu.Unlock()
		if closing || current != svc {
			return platform.TargetResolution{}, platform.AccessContext{}, ErrIdentity
		}
		if resolve == nil {
			return platform.TargetResolution{Status: platform.ResolutionUnsupported, ReasonCode: "unsupported", Reason: "reference resolution capability is unavailable", CheckedAt: time.Now().UTC()}, platform.AccessContext{}, nil
		}
		return resolve(ctx, id, source)
	}
}

// The managed resolver path also supports direct in-package contract tests.
func (m *roomManager) readReferenceInbox(ctx context.Context, req apiRequest) (referenceInboxPage, error) {
	tr := toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}
	m.mu.Lock()
	err := m.checkToolMemberLocked(ctx, tr)
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		return referenceInboxPage{}, err
	}
	if svc == nil || req.AgentID != "" || req.MembershipID != "" {
		return referenceInboxPage{}, ErrIdentity
	}
	id := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	return svc.readReferenceInbox(ctx, id, req.TurnNumber, req.Limit, func(ctx context.Context, id MemberIdentity, source platform.SourceRef) (platform.TargetResolution, platform.AccessContext, error) {
		m.mu.Lock()
		current, _ := m.runtimeServiceLocked(req.RoomIdentity)
		if current != svc || m.checkToolMemberLocked(ctx, tr) != nil {
			m.mu.Unlock()
			return platform.TargetResolution{}, platform.AccessContext{}, ErrIdentity
		}
		resolve := m.referenceResolvers[source.Provider]
		m.mu.Unlock()
		if resolve == nil {
			return platform.TargetResolution{Status: platform.ResolutionUnsupported, ReasonCode: "unsupported", Reason: "reference resolution capability is unavailable", CheckedAt: time.Now().UTC()}, platform.AccessContext{}, nil
		}
		return resolve(ctx, id, source)
	})
}
