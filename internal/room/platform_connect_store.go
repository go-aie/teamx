package room

import (
	"errors"
	"github.com/go-aie/teamx/internal/app/platforms"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/permission"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Fixed business input is distinct from observation and result delivery policy.
// Existing connections can only be reused at the explicitly observed version.
type platformConnectInput = platforms.ConnectionInput
type platformConnectRequest struct {
	ServiceInfo
	Caller        Caller                `json:"caller"`
	Provider      string                `json:"provider,omitempty"`
	Topic         string                `json:"topic,omitempty"`
	OperationID   string                `json:"operation_id,omitempty"`
	Message       string                `json:"message,omitempty"`
	SourceSeq     uint64                `json:"source_seq,omitempty"`
	Input         *platformConnectInput `json:"input,omitempty"`
	Notify        *string               `json:"notify,omitempty"`
	ResultVersion uint64                `json:"result_version,omitempty"`
	Intent        string                `json:"intent,omitempty"`
	PlatformID    string                `json:"platform_id,omitempty"`
}
type platformConnectInteraction struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Live views only. Never serialize OAuth URLs, QR images or session IDs to disk.
	URL       string `json:"authorization_url,omitempty"`
	QRCodeURL string `json:"qrcode_url,omitempty"`
}
type platformConnectOperation struct {
	Hint              string                 `json:"hint,omitempty"` // live projection only
	Login             *loginEvidence         `json:"login,omitempty"`
	ParentOperationID string                 `json:"parent_operation_id,omitempty"`
	Native            *nativeConnectEvidence `json:"native,omitempty"`
	NativeView        *nativeConnectView     `json:"native_view,omitempty"`
	Schema            int                    `json:"schema"`
	ID                string                 `json:"operation_id"`
	Message           string                 `json:"message,omitempty"`
	MemberIdentity
	Caller                 Caller                         `json:"caller"`
	Source                 RoomMessage                    `json:"source"`
	Input                  platformConnectInput           `json:"input"`
	ConfiguredOrigin       string                         `json:"configured_origin,omitempty"`
	Version                uint64                         `json:"version"`
	ResultVersion          uint64                         `json:"result_version"`
	Status                 string                         `json:"status"`
	CancelRequested        bool                           `json:"cancel_requested,omitempty"`
	Stage                  string                         `json:"stage"`
	ErrorCode              string                         `json:"error_code,omitempty"`
	PlatformID             string                         `json:"platform_id"`
	Account                platform.AccountIdentity       `json:"account"`
	BoundApplicationID     string                         `json:"bound_application_id,omitempty"`
	ApplicationImport      bool                           `json:"application_import,omitempty"`
	Setup                  *sourceConnectionSetup         `json:"setup,omitempty"` // live projection only
	ApplicationFingerprint string                         `json:"application_fingerprint,omitempty"`
	Profile                *platform.CLIProfile           `json:"cli_profile,omitempty"`
	Application            onboardingStep                 `json:"application"`
	Authorization          onboardingStep                 `json:"authorization"`
	Connection             onboardingStep                 `json:"connection"`
	Interaction            platformConnectInteraction     `json:"interaction"`
	CreatedAt              time.Time                      `json:"created_at"`
	UpdatedAt              time.Time                      `json:"updated_at"`
	Continuation           *platformOperationContinuation `json:"continuation,omitempty"` // live projection only
	AuthorizationImpact    []profileAuthPlatform          `json:"authorization_impact,omitempty"`
	AuthorizationTargets   []profileAuthorizationTarget   `json:"authorization_targets,omitempty"`
	Permissions            *permission.PermissionCheck    `json:"permissions,omitempty"`
}

func connectIntent(in platformConnectInput) string {
	if in.Intent == "" {
		return "connect"
	}
	return in.Intent
}

func connectTerminal(status string) bool {
	switch status {
	case "completed", "cancelled", "expired", "failed", "unknown":
		return true
	}
	return false
}
func (m *roomManager) connectPath(id string) string {
	return filepath.Join(m.store.dir, "platform-connect", id+".json")
}
func (m *roomManager) validPlatformConnect(op platformConnectOperation) bool {
	if op.Hint != "" || op.Continuation != nil || op.Setup != nil || op.NativeView != nil || !validInteractionMessage(op.Message) {
		return false
	}
	if (op.Schema != 1 && op.Schema != 2 && op.Schema != 3 && op.Schema != loginConnectSchema) || !tool.OpaqueID(op.ID) || !tool.OpaqueID(op.PlatformID) || !tool.OpaqueID(op.RoomInstance) || !safeMembershipID(op.MembershipID) || !validText(op.RoomID) || !validText(op.AgentID) || op.Caller != agentCallerIdentity(op.MemberIdentity) || !validHumanEvidence(op.Source) || !validText(op.Input.Name) || len(op.Input.Name) > 128 || op.Version == 0 || op.CreatedAt.IsZero() || op.UpdatedAt.Before(op.CreatedAt) || op.Interaction.ID != op.ID || op.Interaction.URL != "" || op.Interaction.QRCodeURL != "" {
		return false
	}
	if op.Schema == 1 && (op.Input.Intent != "" || len(op.AuthorizationTargets) != 0 || len(op.AuthorizationImpact) != 0 || op.Permissions != nil) {
		return false
	}
	if op.ParentOperationID != "" && (op.Native == nil || !tool.OpaqueID(op.ParentOperationID) || op.ParentOperationID == op.ID) {
		return false
	}
	if !m.validConnectProvider(op) {
		return false
	}
	if op.Schema != loginConnectSchema && m.sourceConnectionApplication(op.Input.Provider) == nil && op.Native == nil && op.ConfiguredOrigin != "" {
		return false
	}
	if op.Account != (platform.AccountIdentity{}) && (!op.Account.Valid() || op.Account.Provider != op.Input.Provider || op.Account.Instance != m.connectOperationOrigin(op)) {
		return false
	}
	if op.Input.PlatformID != "" && (!tool.OpaqueID(op.Input.PlatformID) || op.Input.PlatformID != op.PlatformID || op.Input.PlatformVersion == 0) || op.Input.PlatformID == "" && op.Input.PlatformVersion != 0 {
		return false
	}
	if op.Status == "cancelling" && !op.CancelRequested || op.CancelRequested && op.Status != "cancelling" && op.Status != "cancelled" {
		return false
	}
	if connectTerminal(op.Status) != (op.ResultVersion > 0) {
		return false
	}
	switch op.Stage {
	case "application", "authorization", "connection", "complete":
	default:
		return false
	}
	switch op.Status {
	case "running", "waiting", "cancelling", "completed", "cancelled", "expired", "failed", "unknown":
	default:
		return false
	}
	for i, step := range []onboardingStep{op.Application, op.Authorization, op.Connection} {
		if i == 0 && op.Schema == loginConnectSchema && step.Status == "not_applicable" {
			continue
		}
		switch step.Status {
		case "pending", "applied", "connected", "failed", "unknown", "reused":
		default:
			return false
		}
	}
	return op.Status != "completed" || op.Connection.Status == "connected" && op.Account.Valid()
}
func (m *roomManager) readPlatformConnectLocked(id string) (platformConnectOperation, error) {
	var op platformConnectOperation
	if !tool.OpaqueID(id) {
		return op, ErrRequest
	}
	if err := m.store.check(false); err != nil {
		return op, err
	}
	info, err := os.Lstat(m.connectPath(id))
	if err != nil {
		return op, err
	}
	if !info.Mode().IsRegular() {
		return op, ErrInvalid
	}
	if err = readSnapshot(m.connectPath(id), &op, 128<<10); err != nil {
		return op, err
	}
	if op.Native != nil {
		auth := m.connectionProviders[op.Input.Provider].Authorization
		if auth == nil || auth.Origin != op.Native.Origin || auth.InteractionKind != op.Interaction.Kind {
			return op, ErrInvalid
		}
	}
	if op.ID != id || !m.validPlatformConnect(op) {
		return op, ErrInvalid
	}
	return op, nil
}
func (m *roomManager) savePlatformConnectLocked(op *platformConnectOperation) error {
	if err := m.store.check(true); err != nil {
		return err
	}
	op.Version++
	op.UpdatedAt = time.Now().UTC()
	if !m.validPlatformConnect(*op) {
		return ErrInvalid
	}
	err := m.store.save(m.connectPath(op.ID), op, 128<<10)
	m.invalidateRoomLocked("interactions", op.MemberIdentity)
	return err
}
func (m *roomManager) platformConnectOperationsLocked() ([]platformConnectOperation, error) {
	dir := filepath.Dir(m.connectPath("unused"))
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []platformConnectOperation{}, nil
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
	ops := []platformConnectOperation{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		op, err := m.readPlatformConnectLocked(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, nil
}

// Startup is the only recovery writer. status remains a pure observation.
// Never resume a temporary OAuth session or create a connection during recovery.
func (m *roomManager) recoverPlatformConnectLocked() error {
	selections, err := m.platformSelectionsLocked()
	if err != nil {
		return err
	}
	for _, s := range selections {
		if _, err := m.readSelectionNotificationLocked(s); err != nil {
			return err
		}
	}
	ops, err := m.platformConnectOperationsLocked()
	if err != nil {
		return err
	}
	file, err := m.platforms.Load()
	if err != nil {
		return err
	}
	for _, op := range ops {
		if op.Native == nil || connectTerminal(op.Status) {
			continue
		}
		committed := false
		for _, c := range file.Platforms {
			if c.ID != op.PlatformID || c.Provider != op.Input.Provider {
				continue
			}
			cred, app, e := registry.OAuthRecord(file, c.CredentialID)
			if e != nil || cred.OperationID != op.ID || nativeAppFingerprint(app) != op.ApplicationFingerprint {
				continue
			}
			committed = true
			op.Account = c.Validation.Account
			op.Connection = onboardingStep{Status: "connected", Version: c.Version}
			op.Authorization = onboardingStep{Status: "applied", Version: c.CredentialVersion}
			op.Status = "failed"
			op.ErrorCode = "member_tool_incomplete"
			op.ResultVersion = 1
			member, e := m.readPlatformMemberLocked(op.Native.ToolOperationID)
			notificationsComplete := true
			if op.Native.Version == 2 && !op.Input.OnlyPlatform && op.ParentOperationID == "" && (op.Input.Notifications == nil || *op.Input.Notifications) {
				n, readErr := m.readPlatformMemberLocked(op.Native.NotificationOperationID)
				notificationsComplete = op.Native.NotificationsComplete || readErr == nil && n.Status == "completed"
				if !notificationsComplete && e == nil && member.Status == "completed" {
					op.ErrorCode = "member_notifications_incomplete"
				}
			}
			if op.Input.OnlyPlatform || op.ParentOperationID != "" || e == nil && member.Status == "completed" && notificationsComplete {
				op.Status = "completed"
				op.ErrorCode = ""
				op.Stage = "complete"
			}
		}
		if !committed && op.Native.Attempt == 0 {
			continue
		}
		if !committed {
			op.Status = "expired"
			op.ErrorCode = "service_restarted"
			op.ResultVersion = 1
		}
		if op.CancelRequested {
			op.Status = "cancelled"
			op.ErrorCode = "cancelled"
		}
		if e := m.savePlatformConnectLocked(&op); e != nil {
			return e
		}
	}
	for _, op := range ops {
		if op.Schema == loginConnectSchema {
			if op.Status == "waiting" {
				if err := m.expireLoginLocked(op); err != nil {
					return err
				}
			} else if !connectTerminal(op.Status) || op.Login != nil && op.Login.Pending {
				if _, err := m.reconcileLoginLocked(op, "service_restarted"); err != nil {
					return err
				}
			}
			continue
		}
		if op.Native != nil || connectTerminal(op.Status) || m.sourceConnectionApplication(op.Input.Provider) != nil && op.ApplicationFingerprint == "" && op.Status == "waiting" {
			continue
		}
		op.Status, op.ErrorCode, op.ResultVersion = "unknown", "service_restarted", 1
		if op.CancelRequested {
			op.Status, op.ErrorCode = "cancelled", "cancelled"
		}
		for _, c := range file.Platforms {
			// An old verified connection is not evidence that an interrupted OAuth committed.
			if connectIntent(op.Input) == "authorize" {
				continue
			}
			if op.CancelRequested || c.ID != op.PlatformID || c.Provider != op.Input.Provider || c.Name != op.Input.Name {
				continue
			}
			if m.sourceConnectionApplication(op.Input.Provider) != nil && !m.sourceConnectionApplication(op.Input.Provider).RecordMatches(sourceConnectionState(op), file, c) {
				continue
			}
			if op.Profile != nil && !reflect.DeepEqual(c.CLIProfile, op.Profile) {
				continue
			}
			if a, _, e := registry.ResolveAccessAccount(file, c); e == nil && op.Account.Valid() && a.Identity == op.Account {
				op.Status, op.Stage, op.ErrorCode = "completed", "complete", ""
				op.Connection = onboardingStep{Status: "connected", Version: c.Version}
			}
		}
		if err := m.savePlatformConnectLocked(&op); err != nil {
			return err
		}
	}
	for _, op := range ops {
		// Recovery may have settled an interrupted operation above.
		current, err := m.readPlatformConnectLocked(op.ID)
		if err != nil {
			return err
		}
		if _, err := m.readConnectNotificationLocked(current); err != nil {
			return err
		}
	}
	return nil
}
