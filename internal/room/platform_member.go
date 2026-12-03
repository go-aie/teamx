package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	larksettings "github.com/go-aie/teamx/internal/platform/lark/settings"
	scionsettings "github.com/go-aie/teamx/internal/platform/scion/settings"

	"github.com/go-aie/teamx/internal/platform"
	gitlabtypes "github.com/go-aie/teamx/internal/platform/gitlab/types"
	lark "github.com/go-aie/teamx/internal/platform/lark/types"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func (req platformMemberRequest) member() MemberIdentity {
	return MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
}
func platformMemberTarget(id MemberIdentity) notification.Target {
	return notification.Target{Mode: "inbox", AgentID: id.AgentID, MembershipID: id.MembershipID}
}
func (req platformMemberRequest) chatsRequest() larkChatsRequest {
	typ := req.Type
	if typ == "" {
		typ = "group"
	}
	return larkChatsRequest{member: &toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, ServiceEpoch: req.ServiceEpoch, RoomIdentity: req.RoomIdentity, Caller: req.Caller, PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion, Query: req.Query, PageToken: req.PageToken, Type: typ}
}

func (req platformMemberRequest) projectsRequest() gitlabProjectsRequest {
	page, _ := strconv.Atoi(req.PageToken)
	return gitlabProjectsRequest{member: &toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, ServiceEpoch: req.ServiceEpoch, RoomIdentity: req.RoomIdentity, Caller: req.Caller, PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion, Search: req.Query, Page: page}
}

type platformMemberView struct {
	Notification *notificationView `json:"notification,omitempty"`
	account      registry.Account
	Capabilities *larkMemberCapabilityResult `json:"capabilities,omitempty"`
	MemberIdentity
	PlatformID          string                   `json:"platform_id"`
	PlatformVersion     uint64                   `json:"platform_version"`
	Account             platform.AccountIdentity `json:"account"`
	SubscriptionID      string                   `json:"subscription_id,omitempty"`
	NotificationVersion uint64                   `json:"notification_version"`
	Config              *larksettings.Config     `json:"notification_config,omitempty"`
	GitLab              *gitlabNotificationView  `json:"gitlab_notifications,omitempty"`
	Scion               *scionsettings.Config    `json:"scion_notifications,omitempty"`
	Baseline            time.Time                `json:"baseline,omitzero"`
	BindingRevision     uint64                   `json:"binding_revision"`
	ToolEnabled         bool                     `json:"tool_enabled"`
	Tool                *toolSelection           `json:"tool,omitempty"`
}

func (m *roomManager) platformMemberViewLocked(ctx context.Context, req platformMemberRequest) (platformMemberView, error) {
	v := platformMemberView{MemberIdentity: req.member()}
	a, err := m.platformMemberAccountLocked(ctx, req)
	if err != nil {
		return v, err
	}
	v.PlatformID, v.PlatformVersion, v.Account, v.account = a.PlatformID, a.PlatformVersion, a.Identity, a
	if a.Identity.Provider == "gitlab" {
		n, err := m.gitlabNotificationViewForTargetLocked(req.RoomIdentity, a.PlatformID, platformMemberTarget(v.MemberIdentity))
		if err != nil {
			return v, err
		}
		v.NotificationVersion, v.GitLab = n.Version, &n
		v.Baseline = n.Config.BackfillStart
		if v.Baseline.IsZero() {
			v.Baseline = m.gitlabMemberBaselineLocked(req)
		}
	} else if a.Identity.Provider == "scion" {
		s, err := m.currentScionObservationLocked(req)
		if err != nil {
			return v, err
		}
		if s != nil {
			v.NotificationVersion, v.Scion, v.Baseline, v.SubscriptionID = s.SubscriptionVersion, &s.Config, s.Baseline, s.SubscriptionID
		}
	} else if a.Identity.Provider == "lark" {
		s, err := m.currentLarkObservationLocked(req.RoomIdentity, a.PlatformID, platformMemberTarget(v.MemberIdentity))
		if err != nil {
			return v, err
		}
		if s != nil {
			v.NotificationVersion, v.Config, v.Baseline, v.SubscriptionID = s.SubscriptionVersion, &s.Config, s.Baseline, s.SubscriptionID
		}
	}
	if id, ok := m.selectedMemberSource(a.Identity.Provider, req.Input); ok {
		state, err := m.notifications.CurrentLocked(req.RoomIdentity, id, a.PlatformID, platformMemberTarget(v.MemberIdentity))
		if err != nil {
			return v, notificationRoomError(err)
		}
		view, err := m.notificationViewLocked(req.RoomIdentity, id, state)
		if err != nil {
			return v, err
		}
		if state == nil {
			app, _ := m.platformCatalog.NotificationApplication(id)
			view.Config = app.Settings.Defaults(a.PlatformID, platformMemberTarget(v.MemberIdentity))
		}
		v.Notification = &view
		v.NotificationVersion, v.SubscriptionID = view.Version, view.SubscriptionID
	}
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	v.BindingRevision = f.TargetRevisions[toolBindingKey(tool.Binding{AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID, Tool: m.platformToolType(a.Identity.Provider), PlatformID: a.PlatformID})]
	selections, err := m.selectionsLocked(f, req.Caller)
	if err != nil {
		return v, err
	}
	for _, s := range selections {
		if s.PlatformID == a.PlatformID {
			v.ToolEnabled, v.Tool = true, &s
			break
		}
	}
	if a.Identity.Provider == "lark" {
		p := m.larkMemberCapabilitiesLocked(req.member(), "", a, f)
		v.Capabilities = &p
	}
	return v, nil
}

type platformMemberContextKey struct{}
type platformMemberAdmission struct {
	ToolBinding     *tool.Binding // server-observed intent for a short tool switch
	AccountSnapshot registry.Account
	SubscriptionID  string
	Request         platformMemberRequest
	Account         platform.AccountIdentity
	Kind            string
	BindingRevision uint64
}

// This guard runs inside the existing configuration lock, including after
// remote reads and immediately before writes. Human management admission stays
// unchanged; the internal call uses the server-read human evidence as operator.
func (m *roomManager) checkPlatformMemberContextLocked(ctx context.Context) error {
	a, ok := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission)
	if !ok {
		return nil
	}
	v, err := m.platformMemberViewLocked(ctx, a.Request)
	if err != nil {
		return err
	}
	if v.Account != a.Account || larkBinding(v.account) != larkBinding(a.AccountSnapshot) || !reflect.DeepEqual(v.account.CLIProfile, a.AccountSnapshot.CLIProfile) {
		return conflictReason("account", "the exact platform account or credentials changed", "Inspect member get and the account; no authorization history can be inferred from this conflict.")
	}
	if a.Kind == "notifications" && v.NotificationVersion != a.Request.Input.NotificationVersion {
		return versionConflict("notification_version", a.Request.Input.NotificationVersion, v.NotificationVersion, "Read the exact member subscription and reconcile the original intent; never refresh the observed version automatically.")
	}
	if a.Kind == "notifications" && v.SubscriptionID != a.SubscriptionID {
		return conflictReason("subscription_id", "the observed subscription was retired or replaced", "Read the exact member subscription and reconcile the original intent; no replacement was authorized.")
	}
	if a.Kind == "tool" && v.BindingRevision != a.BindingRevision {
		return versionConflict("expected_binding_revision", a.BindingRevision, v.BindingRevision, "Read the exact member binding and reconcile; no configuration was saved.")
	}
	return nil
}

func normalizePlatformMemberInput(input *platformMemberInput) *platformMemberInput {
	if input != nil {
		copy := *input
		if input.Notification != nil {
			n := *input.Notification
			if len(n.Config) > 0 {
				var value any
				dec := json.NewDecoder(bytes.NewReader(n.Config))
				dec.UseNumber()
				if dec.Decode(&value) == nil {
					if raw, err := json.Marshal(value); err == nil {
						n.Config = raw
					}
				}
			}
			copy.Notification = &n
		}
		copy.Actions = slices.Clone(copy.Actions)
		slices.Sort(copy.Actions)
		copy.Actions = slices.Compact(copy.Actions)
		if len(copy.Actions) == 0 {
			copy.Actions = nil
		}
		return &copy
	}
	return nil
}

// A persisted unknown record is an at-most-once submission fence. Neither status
// nor repeated configure calls execute it again, even after a service restart.
func (m *roomManager) configurePlatformMember(ctx context.Context, kind string, req platformMemberRequest) (returned platformMemberOperation, returnedErr error) {
	defer func() {
		if returnedErr != nil && returned.Status == "" {
			returnedErr = configurationNotApplied(returnedErr)
		}
	}()
	originalReq := req
	shortTool := req.ObserveCurrent && kind == "tool"
	if req.ObserveCurrent && !shortTool {
		return m.configureCurrentPlatformMemberNotifications(ctx, kind, req)
	}
	var op platformMemberOperation
	if shortTool {
		if req.Input == nil || req.Input.Enabled == nil || !tool.OpaqueID(req.Input.PlatformID) || !reflect.DeepEqual(*req.Input, platformMemberInput{PlatformID: req.Input.PlatformID, Enabled: req.Input.Enabled}) || req.OperationID != "" {
			return op, ErrRequest
		}
		req.OperationID = platformMemberSwitchID(req, kind)
	}
	req.Input = normalizePlatformMemberInput(req.Input)
	if req.Input != nil && req.Input.ToolRevision != 0 {
		return op, invalidField("tool_revision", "Room tool revisions are retired; use optional expected_binding_revision")
	}
	if req.Input == nil || !shortTool && !validPlatformMemberInput(kind, *req.Input) || !tool.OpaqueID(req.OperationID) || req.SourceSeq == 0 || req.Type != "" || req.Query != "" || req.PageToken != "" {
		return op, ErrRequest
	}
	m.mu.Lock()
	if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}); err != nil {
		m.mu.Unlock()
		return op, err
	}
	prior, err := m.readPlatformMemberLocked(req.OperationID)
	if err == nil {
		m.mu.Unlock()
		if prior.MemberIdentity != req.member() {
			return op, ErrIdentity
		}
		sameInput := reflect.DeepEqual(prior.Input, *req.Input)
		if shortTool {
			sameInput = prior.Input.PlatformID == req.Input.PlatformID && prior.Input.Enabled != nil && *prior.Input.Enabled == *req.Input.Enabled
		}
		if prior.Source.Seq != req.SourceSeq || prior.Kind != kind || !sameInput {
			return op, operationConflict("operation_id", prior.ID, "operation ID has different business input")
		}
		return prior, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		m.mu.Unlock()
		return op, err
	}
	if err := m.checkPlatformMemberSourceLocked(req, kind); err != nil {
		m.mu.Unlock()
		return op, err
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		m.mu.Unlock()
		return op, err
	}
	source, err := roomHumanMessage(snapshot, req.SourceSeq)
	if err != nil {
		m.mu.Unlock()
		return op, ErrIdentity
	}
	var v platformMemberView
	var savedBinding *tool.Binding
	if shortTool {
		req, v, err = m.observePlatformMemberLocked(ctx, req)
		if err == nil {
			savedBinding, err = m.currentPlatformMemberToolBindingLocked(req, v)
		}
		if err == nil {
			in := *req.Input
			in.ExpectedBindingRevision = &v.BindingRevision
			req.Input = &in
		}
	} else {
		v, err = m.platformMemberViewLocked(ctx, req)
	}
	if err != nil {
		m.mu.Unlock()
		return op, err
	}
	if !validPlatformMemberProviderInput(v.Account.Provider, kind, *req.Input) || kind == "tool" && m.platformToolType(v.Account.Provider) == "" {
		m.mu.Unlock()
		return op, ErrRequest
	}
	if kind == "tool" && req.Input.ExpectedBindingRevision != nil && *req.Input.ExpectedBindingRevision != v.BindingRevision {
		m.mu.Unlock()
		return op, versionConflict("expected_binding_revision", *req.Input.ExpectedBindingRevision, v.BindingRevision, "Read the exact binding and reconcile; no configuration was saved.")
	}
	admission := platformMemberAdmission{ToolBinding: savedBinding, Request: req, Account: v.Account, AccountSnapshot: v.account, SubscriptionID: v.SubscriptionID, Kind: kind, BindingRevision: v.BindingRevision}
	ctx = context.WithValue(ctx, platformMemberContextKey{}, admission)
	if err = m.checkPlatformMemberContextLocked(ctx); err != nil {
		m.mu.Unlock()
		return op, err
	}
	if kind == "notifications" && req.Input.pureNotificationToggle() {
		op = platformMemberOperation{Schema: 1, MemberIdentity: req.member(), ID: req.OperationID, Kind: kind, Source: source, Input: *req.Input, Account: v.Account, Status: "unknown", Result: onboardingStep{Status: "unknown", ErrorCode: "submission_unconfirmed"}, CreatedAt: time.Now().UTC()}
		if v.Account.Provider == "scion" {
			op.Schema = 4
		}
		op, err = m.reservePlatformMemberNotificationsLocked(v, req, op)
		m.mu.Unlock()
		if err != nil || op.Status == "completed" {
			return op, err
		}
		return m.applyPlatformMemberNotifications(ctx, req, op)
	}
	m.mu.Unlock()
	var preparedChange *toolBindingChange
	if kind == "tool" && v.Account.Provider == "lark" && *req.Input.Enabled {
		change := toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: req.RoomIdentity, Caller: Caller{Kind: "human", ID: source.Author.ID}, ExpectedBindingRevision: &admission.BindingRevision, PlatformVersion: req.Input.PlatformVersion, Enabled: true, Binding: tool.Binding{AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID, PlatformID: req.Input.PlatformID, Tool: "lark"}, requestedActions: req.Input.Actions}
		if savedBinding != nil {
			change.Binding.ActionAuthorization = savedBinding.ActionAuthorization
		}
		if e := m.prepareBindingEvidence(ctx, &change); e != nil {
			var required *userAuthorizationRequired
			if errors.As(e, &required) {
				return platformMemberOperation{Schema: 3, MemberIdentity: req.member(), ID: req.OperationID, Kind: kind, Source: source, Input: *req.Input, Account: v.Account, Status: "not_applied", Result: onboardingStep{Status: "not_applied", ErrorCode: "user_authorization_required"}, Capabilities: &required.Capabilities}, nil
			}
			return op, e
		}
		preparedChange = &change
	}
	var chats []lark.Chat
	if ids := req.Input.verifiedGroupIDs(); len(ids) > 0 {
		q := req.chatsRequest()
		q.Type = "group"
		q.verifyIDs = ids
		page, err := m.listLarkChats(ctx, q)
		if err != nil {
			return op, err
		}
		chats = page.Chats
	}
	if ids := req.Input.verifiedPrivateIDs(); len(ids) > 0 {
		q := req.chatsRequest()
		q.Type, q.verifyIDs = "p2p", ids
		page, err := m.listLarkChats(ctx, q)
		if err != nil {
			return op, err
		}
		chats = append(chats, page.Chats...)
	}
	var project *gitlabtypes.Project
	if req.Input.ProjectID != 0 {
		q := req.projectsRequest()
		q.verifyID, q.verifyPath = req.Input.ProjectID, req.Input.ProjectPath
		page, e := m.listGitLabProjects(ctx, q)
		if e != nil {
			return op, e
		}
		project = &page.Projects[0]
	}
	m.mu.Lock()
	// Recheck ID and source reservations after yielding for exact-ID verification.
	if _, err = m.readPlatformMemberLocked(req.OperationID); !errors.Is(err, os.ErrNotExist) {
		m.mu.Unlock()
		if err == nil {
			return m.configurePlatformMember(ctx, kind, originalReq)
		}
		return op, err
	}
	err = m.checkPlatformMemberSourceLocked(req, kind)
	if err == nil {
		err = m.checkPlatformMemberContextLocked(ctx)
	}
	if err != nil {
		m.mu.Unlock()
		return op, err
	}
	op = platformMemberOperation{Schema: 1, MemberIdentity: req.member(), ID: req.OperationID, Kind: kind, Source: source, Input: *req.Input, Account: v.Account, Status: "unknown", Result: onboardingStep{Status: "unknown", ErrorCode: "submission_unconfirmed"}, Chats: chats, Project: project, CreatedAt: time.Now().UTC()}
	if kind == "tool" {
		op.Schema = 3
		if savedBinding != nil {
			op.Authorization = savedBinding.ActionAuthorization
		}
	}
	if v.Account.Provider == "scion" {
		op.Schema = 4
	}
	if preparedChange != nil {
		p := preparedChange.prepared
		op.Schema = 3
		op.RequestedActions = p.RequestedActions
		op.Authorization = preparedChange.Binding.ActionAuthorization
		op.Capabilities = &p.Capabilities
	}
	if kind == "notifications" {
		op, err = m.reservePlatformMemberNotificationsLocked(v, req, op)
		m.mu.Unlock()
		if err != nil || op.Status == "completed" {
			return op, err
		}
		return m.applyPlatformMemberNotifications(ctx, req, op)
	}
	if preparedChange != nil {
		if err = m.recheckLarkToolChangeLocked(ctx, *preparedChange); err != nil {
			m.mu.Unlock()
			return platformMemberOperation{}, err
		}
	}
	if err = m.savePlatformMemberLocked(op); err != nil {
		m.mu.Unlock()
		return op, err
	}
	if kind == "tool" {
		if preparedChange != nil {
			var next toolBindingsFile
			var waits []<-chan struct{}
			next, waits, err = m.changeToolBindingLocked(ctx, *preparedChange)
			op.Result = onboardingStep{Status: "applied", Version: next.Revision}
			if preparedChange.prepared.Preserved {
				op.Result.Status = "preserved"
			}
			if err == nil {
				op.Authorization = preparedChange.prepared.Binding.ActionAuthorization
				op.Capabilities = &preparedChange.prepared.Capabilities
				err = m.waitOnboardingToolLocked(ctx, waits)
			}
		} else {
			op.Result, err = m.applyPlatformMemberToolLocked(ctx, op)
		}
		m.mu.Unlock()
	}
	return m.finishPlatformMemberOperation(op, err)
}

func (m *roomManager) finishPlatformMemberOperation(op platformMemberOperation, err error) (platformMemberOperation, error) {
	if err != nil {
		// A failure after admission may follow a durable write or failed join.
		// Keep it unknown and inspect the authoritative settings before recovery.
		var notApplied *toolChangeNotApplied
		if op.Kind == "tool" && errors.As(err, &notApplied) {
			op.Status, op.ResultVersion = "failed", 1
			op.Result = onboardingStep{Status: "failed", ErrorCode: onboardingFailure(err)}
		} else {
			op.Result.Status = "unknown"
			if op.Result.ErrorCode == "" {
				op.Result.ErrorCode = onboardingFailure(err)
			}
		}
	} else {
		op.Status, op.ResultVersion = "completed", 1
	}
	m.mu.Lock()
	err = m.savePlatformMemberLocked(op)
	m.mu.Unlock()
	return op, err
}

// Apply only the frozen request and target. Both entry modes share the existing
// configuration services, whose write guards recheck the original admission.
func (m *roomManager) applyPlatformMemberNotifications(ctx context.Context, req platformMemberRequest, op platformMemberOperation) (platformMemberOperation, error) {
	if err := ctx.Err(); err != nil {
		return m.finishPlatformMemberOperation(op, err)
	}
	var err error
	if op.Notification != nil {
		admission := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission)
		key := notification.Key{Owner: req.RoomIdentity, Source: notification.SourceID{Provider: op.Account.Provider, Channel: op.Notification.Channel}, SubscriptionID: admission.SubscriptionID}
		var next notification.State
		next, err = m.configureSelectedNotification(ctx, key, req.Input.NotificationVersion, op.Notification.Config)
		if next != nil {
			op.Result = onboardingStep{Status: "applied", Version: next.Metadata().Version}
		}
	} else if op.GitLabConfig != nil {
		var next gitlabNotificationView
		next, err = m.configureGitLabNotifications(ctx, req.RoomIdentity, req.Input.NotificationVersion, *op.GitLabConfig)
		op.Result = onboardingStep{Status: "applied", Version: next.Version}
		if next.Version != 0 {
			op.GitLabConfig = &next.Config
		}
		if err == nil && (next.Applying || len(next.Errors) != 0 || next.Pending["events"] || next.Pending["todos"]) {
			op.Result.ErrorCode = "source_apply_pending"
			err = ErrConflict
		}
	} else if op.ScionConfig != nil {
		admission := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission)
		key := notification.Key{Owner: req.RoomIdentity, Source: scionsettings.WorkitemsSourceID, SubscriptionID: admission.SubscriptionID}
		var next scionsettings.Subscription
		next, err = m.configureScionNotification(ctx, key, req.Input.NotificationVersion, *op.ScionConfig)
		op.Result = onboardingStep{Status: "applied", Version: next.SubscriptionVersion}
	} else {
		key := notification.Key{Owner: req.RoomIdentity, Source: larksettings.MessagesSourceID}
		admission := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission)
		key.SubscriptionID = admission.SubscriptionID
		var next larksettings.Subscription
		next, err = m.configureLarkNotification(ctx, key, req.Input.NotificationVersion, *op.Config)
		op.Result = onboardingStep{Status: "applied", Version: next.SubscriptionVersion}
	}
	return m.finishPlatformMemberOperation(op, err)
}

func (m *roomManager) applyPlatformMemberToolLocked(ctx context.Context, op platformMemberOperation) (onboardingStep, error) {
	if err := m.checkPlatformMemberContextLocked(ctx); err != nil {
		return onboardingStep{}, err
	}
	f, err := m.readToolBindingsLocked(op.RoomIdentity)
	if err != nil {
		return onboardingStep{}, err
	}
	admission, ok := ctx.Value(platformMemberContextKey{}).(platformMemberAdmission)
	if !ok {
		return onboardingStep{}, ErrIdentity
	}
	account, err := m.platformMemberAccountLocked(ctx, admission.Request)
	if err != nil {
		return onboardingStep{}, err
	}
	enabled := *op.Input.Enabled
	toolType := m.platformToolType(op.Account.Provider)
	if toolType == "" {
		return onboardingStep{}, ErrRequest
	}
	for i, b := range append(slices.Clone(f.Bindings), f.Disabled...) {
		if b.AgentID == op.AgentID && b.MembershipID == op.MembershipID && b.PlatformID == op.Input.PlatformID && b.Tool == toolType && enabled == (i < len(f.Bindings)) && (!enabled || b.PlatformGeneration == account.Generation) {
			// Preserve existing grants and unrelated settings on repeated enable.
			return onboardingStep{Status: "preserved", Version: f.Revision}, nil
		}
	}
	version := op.Input.PlatformVersion
	if !enabled {
		version = 0
	}
	next, waits, err := m.changeToolBindingLocked(ctx, toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: op.RoomIdentity, Caller: Caller{Kind: "human", ID: op.Source.Author.ID}, ExpectedBindingRevision: &admission.BindingRevision, PlatformVersion: version, Binding: tool.Binding{AgentID: op.AgentID, MembershipID: op.MembershipID, PlatformID: op.Input.PlatformID, Tool: toolType}, Enabled: enabled, disabledIntent: admission.ToolBinding})
	if err == nil {
		err = m.waitOnboardingToolLocked(ctx, waits)
	}
	return onboardingStep{Status: "applied", Version: next.Revision}, err
}

func (m *roomManager) platformMemberStatusLocked(req platformMemberRequest) ([]platformMemberOperation, error) {
	ops := []platformMemberOperation{}
	if req.OperationID != "" {
		op, err := m.readPlatformMemberLocked(req.OperationID)
		if err != nil {
			return nil, err
		}
		if op.MemberIdentity != req.member() {
			return nil, ErrIdentity
		}
		return append(ops, op), nil
	}
	all, err := m.platformMemberOperationsLocked()
	if err != nil {
		return nil, err
	}
	for _, op := range all {
		if op.MemberIdentity == req.member() && op.Source.Seq == req.SourceSeq {
			ops = append(ops, op)
		}
	}
	if len(ops) == 0 {
		return nil, os.ErrNotExist
	}
	return ops, nil
}

func (m *roomManager) servePlatformMember(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	var req platformMemberRequest
	if !decodeToolRequest(w, r, &req) {
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/v1/platforms/member/")
	if r.URL.Path == "/v1/platforms/chats" || r.URL.Path == "/v1/platforms/projects" {
		action = strings.TrimPrefix(r.URL.Path, "/v1/platforms/")
	}
	var result any
	var err error
	if action == "notifications" || action == "tool" {
		if req.Query != "" || req.PageToken != "" || req.Type != "" {
			err = ErrRequest
		} else {
			ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
			defer cancel()
			result, err = m.configurePlatformMember(ctx, action, req)
		}
	} else {
		m.mu.Lock()
		err = m.checkToolMemberLocked(r.Context(), toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller})
		if err == nil {
			switch action {
			case "status":
				if req.ObserveCurrent || req.Input != nil || (req.OperationID == "") == (req.SourceSeq == 0) || req.Query != "" || req.PageToken != "" || req.Type != "" {
					err = ErrRequest
				} else {
					var ops []platformMemberOperation
					ops, err = m.platformMemberStatusLocked(req)
					result = struct {
						Operations []platformMemberOperation `json:"operations"`
					}{ops}
				}
			case "get", "chats", "projects":
				if req.Input == nil || req.OperationID != "" || req.SourceSeq != 0 {
					err = ErrRequest
				} else {
					minimal := platformMemberInput{PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion}
					validVersion := minimal.PlatformVersion != 0
					if req.ObserveCurrent {
						validVersion = action == "get" && minimal.PlatformVersion == 0
					}
					if !reflect.DeepEqual(minimal, *req.Input) || !tool.OpaqueID(minimal.PlatformID) || !validVersion || action == "get" && (req.Query != "" || req.PageToken != "") || action != "chats" && req.Type != "" || action == "chats" && req.Type != "" && req.Type != "group" && req.Type != "p2p" {
						err = ErrRequest
					} else if action == "get" {
						if req.ObserveCurrent {
							_, result, err = m.observePlatformMemberLocked(r.Context(), req)
						} else {
							result, err = m.platformMemberViewLocked(r.Context(), req)
						}
					}
				}
			default:
				err = ErrRequest
			}
		}
		m.mu.Unlock()
		if err == nil && action == "projects" {
			if req.PageToken != "" {
				n, e := strconv.Atoi(req.PageToken)
				if e != nil || n < 1 || n > 1000 {
					err = ErrRequest
				}
			}
			if err == nil {
				var page gitlabtypes.ProjectPage
				page, err = m.listGitLabProjects(r.Context(), req.projectsRequest())
				if err == nil {
					m.mu.Lock()
					account, checkErr := m.platformMemberAccountLocked(r.Context(), req)
					m.mu.Unlock()
					err = checkErr
					if err == nil {
						result = struct {
							PlatformID      string                   `json:"platform_id"`
							PlatformVersion uint64                   `json:"platform_version"`
							Account         platform.AccountIdentity `json:"account"`
							gitlabtypes.ProjectPage
						}{req.Input.PlatformID, req.Input.PlatformVersion, account.Identity, page}
					}
				}
			}
		}
		if err == nil && action == "chats" {
			var page lark.ChatPage
			page, err = m.listLarkChats(r.Context(), req.chatsRequest())
			if err == nil {
				m.mu.Lock()
				account, checkErr := m.checkLarkChatsLocked(r.Context(), req.chatsRequest(), nil)
				m.mu.Unlock()
				if checkErr != nil {
					m.writeToolReadError(w, checkErr, "lark")
					return
				}
				result = struct {
					PlatformID      string                   `json:"platform_id"`
					PlatformVersion uint64                   `json:"platform_version"`
					Account         platform.AccountIdentity `json:"account"`
					lark.ChatPage
				}{req.Input.PlatformID, req.Input.PlatformVersion, account.Identity, page}
			}
		}
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(apiError{Error: "member configuration operation not found", Code: "operation_not_found", Message: "No member configuration operation matches this request."})
		} else {
			writePlatformSetupReadError(w, err)
		}
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

// Original-ID recovery precedes this fence. A different ID cannot reuse the
// same source or execute an older source after a newer target intent is recorded.
func (m *roomManager) checkPlatformMemberSourceLocked(req platformMemberRequest, kind string) error {
	ops, err := m.platformMemberOperationsLocked()
	if err != nil {
		return err
	}
	if len(ops) >= 1000 {
		return ErrCapacity
	}
	for _, p := range ops {
		if p.MemberIdentity == req.member() && p.Kind == kind && p.Input.PlatformID == req.Input.PlatformID && p.Source.Seq >= req.SourceSeq {
			return operationConflict("source_seq", p.ID, "configuration operation already exists for this source or a newer source")
		}
	}
	return nil
}
