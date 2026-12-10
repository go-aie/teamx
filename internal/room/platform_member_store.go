package room

import (
	"encoding/json"
	"errors"
	"github.com/go-aie/teamx/internal/app/platforms"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Each setting change has its own stable ID and frozen input. Configuration
// remains authoritative in the existing subscription and tool stores.
type memberNotificationSettings struct {
	Channel string          `json:"channel"`
	Config  json.RawMessage `json:"config,omitempty"`
}

type platformMemberInput struct {
	Selection               *platforms.SelectionResultReference `json:"selection,omitempty"`
	Notification            *memberNotificationSettings         `json:"notification,omitempty"`
	PlatformID              string                              `json:"platform_id"`
	PlatformVersion         uint64                              `json:"platform_version"`
	NotificationVersion     uint64                              `json:"notification_version"`
	ExpectedBindingRevision *uint64                             `json:"expected_binding_revision,omitempty"`
	ToolRevision            uint64                              `json:"tool_revision,omitempty"`
	Actions                 []string                            `json:"actions,omitempty"`
	Enabled                 *bool                               `json:"enabled,omitempty"`
	EventsEnabled           *bool                               `json:"events_enabled,omitempty"`
	ProjectID               int64                               `json:"project_id,omitempty"`
	ProjectPath             string                              `json:"project_path,omitempty"`
	EventsFilter            *json.RawMessage                    `json:"events_filter,omitempty"`
	TodosFilter             *json.RawMessage                    `json:"todos_filter,omitempty"`
	TodosEnabled            *bool                               `json:"todos_enabled,omitempty"`
	AddChatIDs              []string                            `json:"add_chat_ids,omitempty"`
	RemoveChatIDs           []string                            `json:"remove_chat_ids,omitempty"`
	GroupMessageMode        string                              `json:"group_message_mode,omitempty"`
	Groups                  *platformMemberGroupPatch           `json:"groups,omitempty"`
	Private                 *platformMemberPrivatePatch         `json:"private,omitempty"`
	Scion                   *platformMemberScionPatch           `json:"scion,omitempty"`
}

func (in platformMemberInput) pureNotificationToggle() bool {
	return in.Selection == nil && in.Notification == nil && in.Enabled != nil && in.Scion == nil && !in.hasRangeNotificationFields() && in.TodosEnabled == nil && in.EventsEnabled == nil && in.ProjectID == 0 && in.ProjectPath == "" && in.EventsFilter == nil && in.TodosFilter == nil && len(in.Actions) == 0 && in.ExpectedBindingRevision == nil && in.ToolRevision == 0
}

type platformMemberRequest struct {
	ServiceInfo
	ObserveCurrent bool                 `json:"observe_current,omitempty"` // request only; never persisted in input or receipts
	Caller         Caller               `json:"caller"`
	OperationID    string               `json:"operation_id,omitempty"`
	SourceSeq      uint64               `json:"source_seq,omitempty"`
	Input          *platformMemberInput `json:"input,omitempty"`
	Query          string               `json:"query,omitempty"`
	PageToken      string               `json:"page_token,omitempty"`
	Type           string               `json:"type,omitempty"` // chats only: group (default) or p2p personnel
}

type platformMemberOperation struct {
	Notification *memberNotificationSettings `json:"notification,omitempty"`
	Schema       int                         `json:"schema"`
	MemberIdentity
	ID               string                             `json:"operation_id"`
	Kind             string                             `json:"kind"`
	Source           RoomMessage                        `json:"source"`
	Input            platformMemberInput                `json:"input"`
	Account          platform.AccountIdentity           `json:"account"`
	Status           string                             `json:"status"`
	ResultVersion    uint64                             `json:"result_version"`
	Result           onboardingStep                     `json:"result"`
	Config           *platforms.NotificationConfig      `json:"notification_config,omitempty"`
	GroupConfig      *platforms.NotificationGroupConfig `json:"gitlab_notification_config,omitempty"`
	ScionConfig      *notification.RepositoryConfig     `json:"scion_notification_config,omitempty"`
	Project          *json.RawMessage                   `json:"project,omitempty"`
	Chats            []json.RawMessage                  `json:"chats,omitempty"`
	RequestedActions []tool.ActionGrant                 `json:"requested_actions,omitempty"`
	Authorization    *tool.ActionAuthorization          `json:"action_authorization,omitempty"`
	Capabilities     *memberCapabilityResult            `json:"capabilities,omitempty"`
	CreatedAt        time.Time                          `json:"created_at"`
}

func (m *roomManager) platformMemberPath(id string) string {
	return filepath.Join(m.store.dir, "platform-member", id+".json")
}

func invalidMemberSelectionCombination(field string) error {
	return &requestDiagnostic{
		cause: ErrRequest, Field: field, Reason: "invalid_combination", Outcome: "not_applied",
		Message: "selection binding (--selection-operation-id/--selection-result-version) requires a complete native notification config (--notification-channel and --notification-config); it cannot include --enabled, Scion repository patches, Lark ranges or GitLab project fields; no configuration was saved",
		Hint:    "For Scion, use the confirmed repository in the existing complete edit command with the observed platform/notification versions, original source sequence and stable member operation ID, without selection binding flags. Read platforms skill for the provider's source-edit workflow. Selection acknowledgement does not apply configuration.",
	}
}

// The legacy binding protocol accepts a complete native config, not a partial
// repository/range/project result. Check this before reading accounts or receipts.
func validatePlatformMemberSelectionInput(in platformMemberInput) error {
	if in.Selection == nil {
		return nil
	}
	plain := in
	plain.Selection, plain.Notification = nil, nil
	if in.Notification == nil || len(in.Notification.Config) == 0 || !reflect.DeepEqual(plain, platformMemberInput{PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion, NotificationVersion: in.NotificationVersion}) {
		return invalidMemberSelectionCombination("selection")
	}
	if !validSelectionReference(in.Selection) {
		return invalidField("selection", "provide both the original confirmed selection operation ID and its exact immutable result version")
	}
	return nil
}

func (m *roomManager) validPlatformMemberInput(kind string, in platformMemberInput) bool {
	if in.Selection != nil {
		plain := in
		plain.Selection = nil
		return kind == "notifications" && validatePlatformMemberSelectionInput(in) == nil && m.validPlatformMemberInput(kind, plain)
	}
	if in.Notification != nil {
		plain := in
		plain.Notification = nil
		return kind == "notifications" && tool.ValidName(in.Notification.Channel) && len(in.Notification.Config) <= 32<<10 && (len(in.Notification.Config) == 0 || json.Valid(in.Notification.Config)) && m.validPlatformMemberInput(kind, platformMemberInput{PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion, Enabled: new(bool)}) && reflect.DeepEqual(plain, platformMemberInput{PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion, NotificationVersion: in.NotificationVersion, Enabled: in.Enabled}) && (in.Enabled != nil || len(in.Notification.Config) > 0)
	}
	if !tool.OpaqueID(in.PlatformID) || in.PlatformVersion == 0 {
		return false
	}
	groupFields := in.EventsEnabled != nil || in.ProjectID != 0 || in.ProjectPath != "" || in.EventsFilter != nil || in.TodosFilter != nil
	if kind == "tool" {
		if in.Scion != nil || groupFields || len(in.Actions) > 32 || len(in.Actions) > 0 && (in.Enabled == nil || !*in.Enabled) {
			return false
		}
		return in.Enabled != nil && in.TodosEnabled == nil && in.NotificationVersion == 0 && !in.hasRangeNotificationFields()
	}
	if len(in.Actions) > 0 {
		return false
	}
	if in.Scion != nil {
		return kind == "notifications" && in.ExpectedBindingRevision == nil && in.ToolRevision == 0 && !groupFields && in.TodosEnabled == nil && !in.hasRangeNotificationFields()
	}
	if kind == "notifications" && (in.TodosEnabled != nil || groupFields) {
		g := m.notificationGroup()
		raw, _ := json.Marshal(in)
		if g == nil || !g.ValidateMemberInput(raw) {
			return false
		}
		return in.ExpectedBindingRevision == nil && in.ToolRevision == 0 && !in.hasRangeNotificationFields()
	}
	return kind == "notifications" && in.ExpectedBindingRevision == nil && in.ToolRevision == 0 && (in.Enabled != nil || in.hasRangeNotificationFields()) && m.validMemberRangePatch(in)
}

func (m *roomManager) validPlatformMemberOperation(op platformMemberOperation) bool {
	if (op.Schema != 1 && op.Schema != 2 && op.Schema != 3 && op.Schema != 4 && op.Schema != 5 && op.Schema != 6) || !tool.OpaqueID(op.ID) || !tool.OpaqueID(op.RoomInstance) || !validText(op.RoomID) || !validText(op.AgentID) || !safeMembershipID(op.MembershipID) || !validHumanEvidence(op.Source) || !m.validPlatformMemberInput(op.Kind, op.Input) || !op.Account.Valid() || op.CreatedAt.IsZero() {
		return false
	}
	if op.Schema == 5 || op.Schema == 6 {
		if op.Kind != "notifications" || op.Notification == nil || !tool.ValidName(op.Notification.Channel) || len(op.Notification.Config) == 0 || len(op.Notification.Config) > 32<<10 || !json.Valid(op.Notification.Config) || op.Config != nil || op.GroupConfig != nil || op.ScionConfig != nil || len(op.RequestedActions) > 0 || op.Authorization != nil || op.Capabilities != nil {
			return false
		}
	} else if op.Notification != nil || op.Input.Notification != nil {
		return false
	}
	verifications := m.memberRangeVerifications(op.Account.Provider, op.Input)
	evidenceCount := 0
	for _, v := range verifications {
		evidenceCount += len(v.IDs)
	}
	if !m.validSelectionMemberReceipt(op) || !m.validPlatformMemberProviderInput(op.Account.Provider, op.Kind, op.Input) || len(op.Chats) != evidenceCount {
		return false
	}
	if op.Project != nil && (m.notificationGroup() == nil || !m.notificationGroup().ValidateMemberProject(op.Project, op.Input.ProjectID, op.Input.ProjectPath)) || op.Project == nil && op.Input.ProjectID != 0 {
		return false
	}
	if (op.Kind == "notifications" && m.isRangeProvider(op.Account.Provider)) != (op.Config != nil) || (op.Kind == "notifications" && m.notificationGroup() != nil && op.Account.Provider == m.notificationGroup().Provider) != (op.GroupConfig != nil) {
		return false
	}
	if len(op.Chats) > 0 {
		app, ok := m.platformCatalog.Directory(op.Account.Provider)
		if !ok {
			return false
		}
		offset := 0
		for _, v := range verifications {
			end := offset + len(v.IDs)
			if !app.ValidateEvidence(op.Account, op.Chats[offset:end], v) {
				return false
			}
			offset = end
		}
	}

	if op.Config != nil {
		cfg, err := m.normalizeRangeConfig(op.Account.Provider, *op.Config)
		if err != nil || !reflect.DeepEqual(cfg, *op.Config) || cfg.PlatformID != op.Input.PlatformID || cfg.Target != platformMemberTarget(op.MemberIdentity) {
			return false
		}
	}
	if op.GroupConfig != nil {
		cfg, err := m.notificationGroup().Normalize(*op.GroupConfig)
		if err != nil || !equalNotificationGroupConfig(cfg, *op.GroupConfig) || cfg.PlatformID != op.Input.PlatformID || cfg.Target != platformMemberTarget(op.MemberIdentity) {
			return false
		}
	}
	if op.Schema == 1 && (len(op.Input.Actions) > 0 || len(op.RequestedActions) > 0 || op.Authorization != nil || op.Capabilities != nil) {
		return false
	}
	if op.Schema == 2 || op.Schema == 3 && op.Capabilities != nil {
		if op.Kind != "tool" || !m.hasAccountCapabilities(op.Account.Provider) || op.Input.Enabled == nil || !*op.Input.Enabled || !m.validCapabilityReceipt(op.Account.Provider, op.MemberIdentity, op.Input.PlatformID, op.Account, op.RequestedActions, op.Authorization, op.Capabilities) {
			return false
		}
		if op.Capabilities.PlatformVersion != op.Input.PlatformVersion || op.Capabilities.ActionRevision != op.Authorization.Revision {
			return false
		}
		if op.Status == "completed" && (op.Capabilities.ToolRevision != op.Result.Version || op.Capabilities.ActionRevision != op.Authorization.Revision) {
			return false
		}
	}
	if op.Schema == 3 && m.hasAccountCapabilities(op.Account.Provider) && op.Input.Enabled != nil && *op.Input.Enabled && op.Capabilities == nil {
		return false
	}
	if op.Schema == 3 && (op.Kind != "tool" || op.Input.ToolRevision != 0) {
		return false
	}
	switch op.Status {
	case "unknown":
		return op.ResultVersion == 0 && op.Result.Status == "unknown"
	case "completed":
		return op.ResultVersion == 1 && (op.Result.Status == "applied" || op.Result.Status == "preserved")
	case "failed":
		return op.ResultVersion == 1 && op.Result.Status == "failed"
	}
	return false
}

func (m *roomManager) validPlatformMemberProviderInput(provider, kind string, in platformMemberInput) bool {
	// Plain tool switches have no native settings. Admission resolves the
	// selected provider and its declared tool type before persisting anything.
	if kind == "tool" && len(in.Actions) == 0 {
		return provider != "" && m.validPlatformMemberInput(kind, in)
	}
	if kind == "notifications" && (in.Notification != nil || in.pureNotificationToggle()) && !m.isRangeProvider(provider) && (m.notificationGroup() == nil || provider != m.notificationGroup().Provider) {
		return true
	}
	if g := m.notificationGroup(); g != nil && provider == g.Provider {
		return in.Scion == nil && len(in.Actions) == 0 && !in.hasRangeNotificationFields() && (kind == "tool" || in.Enabled != nil || in.TodosEnabled != nil || in.EventsEnabled != nil || in.ProjectID != 0 || in.EventsFilter != nil || in.TodosFilter != nil)
	}
	if _, app, ok := m.rangeMemberSource(provider); ok {
		return app.ValidInput(kind, memberInputJSON(in))
	}

	return len(in.Actions) == 0 && !in.hasRangeNotificationFields() && in.TodosEnabled == nil && in.EventsEnabled == nil && in.ProjectID == 0 && in.ProjectPath == "" && in.EventsFilter == nil && in.TodosFilter == nil && (kind == "tool" && in.Scion == nil || kind == "notifications" && (in.Enabled != nil || in.Scion != nil))
}

func (m *roomManager) readPlatformMemberLocked(id string) (platformMemberOperation, error) {
	var op platformMemberOperation
	if !tool.OpaqueID(id) {
		return op, ErrRequest
	}
	if err := m.store.check(false); err != nil {
		return op, err
	}
	info, err := os.Lstat(m.platformMemberPath(id))
	if err != nil {
		return op, err
	}
	if !info.Mode().IsRegular() {
		return op, ErrInvalid
	}
	if err := readSnapshot(m.platformMemberPath(id), &op, 128<<10); err != nil {
		return op, err
	}
	if op.ID != id || !m.validPlatformMemberOperation(op) || !m.validSelectedMemberReceipt(op) {
		return op, ErrInvalid
	}
	return op, nil
}

func (m *roomManager) savePlatformMemberLocked(op platformMemberOperation) error {
	if !m.validPlatformMemberOperation(op) || !m.validSelectedMemberReceipt(op) {
		return ErrInvalid
	}
	if err := m.store.check(true); err != nil {
		return err
	}
	err := m.store.save(m.platformMemberPath(op.ID), op, 128<<10)
	m.invalidateRoomLocked("interactions", op.MemberIdentity)
	return err
}

func (m *roomManager) platformMemberOperationsLocked() ([]platformMemberOperation, error) {
	dir := filepath.Dir(m.platformMemberPath("unused"))
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []platformMemberOperation{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrInvalid
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(entries) > 1000 {
		return nil, ErrCapacity
	}
	ops := []platformMemberOperation{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		op, err := m.readPlatformMemberLocked(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, nil
}
