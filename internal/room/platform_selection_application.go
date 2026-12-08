package room

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"reflect"
	"strconv"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// A deterministic reference reads the existing member operation. No application
// record, mutable selection result, background executor or second retry owner.
type selectionApplicationView struct {
	OperationID   string         `json:"operation_id"`
	State         string         `json:"state"`
	ResultVersion uint64         `json:"result_version,omitempty"`
	Result        onboardingStep `json:"result"`
}

func selectionApplicationID(id string, version uint64) string {
	h := sha256.Sum256([]byte("platform-selection-member:" + id + ":" + strconv.FormatUint(version, 10)))
	return hex.EncodeToString(h[:16])
}
func (m *roomManager) selectionApplicationLocked(s platformSelection) (*selectionApplicationView, error) {
	h, ok := m.selectionHandler(s.Input)
	if !ok || h.ResultOperation != "member" {
		return nil, nil
	}
	v := &selectionApplicationView{OperationID: selectionApplicationID(s.ID, 1), State: "waiting_selection"}
	if s.Status != "completed" {
		return v, nil
	}
	v.State = "pending"
	op, err := m.readPlatformMemberLocked(v.OperationID)
	if errors.Is(err, os.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return nil, err
	}
	if op.MemberIdentity != s.MemberIdentity || op.Input.Selection == nil || op.Input.Selection.OperationID != s.ID || op.Input.Selection.ResultVersion != s.ResultVersion || op.Account != s.Account || op.Source.Seq != s.Source.Seq || op.Source.Author != s.Source.Author {
		return nil, ErrInvalid
	}
	v.State, v.ResultVersion, v.Result = op.Status, op.ResultVersion, op.Result
	return v, nil
}
func validSelectionReference(ref *platforms.SelectionResultReference) bool {
	return ref != nil && tool.OpaqueID(ref.OperationID) && ref.ResultVersion == 1
}

func (m *roomManager) selectionMemberConfigLocked(req platformMemberRequest) (platformSelection, platforms.NotificationSelectionConfig, error) {
	var config platforms.NotificationSelectionConfig
	ref := req.Input.Selection
	if !validSelectionReference(ref) || req.OperationID != selectionApplicationID(ref.OperationID, ref.ResultVersion) || req.Input.Notification == nil || req.Input.Enabled != nil {
		return platformSelection{}, config, ErrRequest
	}
	s, err := m.readPlatformSelectionLocked(ref.OperationID)
	if err != nil {
		return s, config, err
	}
	if s.Status != "completed" || s.ResultVersion != ref.ResultVersion || s.ResultActor.Kind != "human" || s.ResultActor != s.Source.Author || s.MemberIdentity != req.member() || s.Source.Seq != req.SourceSeq || s.Input.PlatformID != req.Input.PlatformID || s.Input.PlatformVersion != req.Input.PlatformVersion {
		return s, config, ErrIdentity
	}
	app, ok := m.platformCatalog.NotificationApplication(notification.SourceID{Provider: s.Account.Provider, Channel: req.Input.Notification.Channel})
	if !ok || app.SelectionConfig == nil || app.Settings == nil {
		return s, config, ErrRequest
	}
	config, err = app.SelectionConfig(s.evidence(), platformMemberTarget(s.MemberIdentity))
	if err != nil {
		return s, config, notificationRoomError(err)
	}
	proposed, err := app.Settings.Decode(req.Input.Notification.Config)
	if err != nil || !reflect.DeepEqual(config.Config, proposed) || req.Input.NotificationVersion != config.Version {
		return s, config, ErrRequest
	}
	return s, config, nil
}
func (m *roomManager) selectionMemberFailureLocked(req platformMemberRequest, v platformMemberView, source RoomMessage, code string) (platformMemberOperation, error) {
	op := platformMemberOperation{Schema: 6, MemberIdentity: req.member(), ID: req.OperationID, Kind: "notifications", Input: *req.Input, Source: source, Account: v.Account, Notification: req.Input.Notification, Status: "failed", ResultVersion: 1, Result: onboardingStep{Status: "failed", ErrorCode: code}, CreatedAt: time.Now().UTC()}
	return op, m.savePlatformMemberLocked(op)
}
func (m *roomManager) validSelectionMemberReceipt(op platformMemberOperation) bool {
	if op.Input.Selection == nil {
		return op.Schema != 6
	}
	if op.Schema != 6 || op.Kind != "notifications" {
		return false
	}
	req := platformMemberRequest{ServiceInfo: ServiceInfo{RoomIdentity: op.RoomIdentity}, Caller: agentCallerIdentity(op.MemberIdentity), Input: &op.Input, OperationID: op.ID, SourceSeq: op.Source.Seq}
	s, _, err := m.selectionMemberConfigLocked(req)
	if err != nil || s.Account != op.Account || s.Source.Author != op.Source.Author || op.Notification == nil {
		return false
	}
	app, ok := m.platformCatalog.NotificationApplication(notification.SourceID{Provider: op.Account.Provider, Channel: op.Notification.Channel})
	if !ok || app.ValidSelectionReceipt == nil || app.Settings == nil {
		return false
	}
	config, err := app.Settings.Decode(op.Notification.Config)
	return err == nil && app.ValidSelectionReceipt(s.evidence(), platformMemberTarget(op.MemberIdentity), config, op.Status)
}

// Resolve only native evidence here; current subscription reads and the final
// version fence stay in the existing member/configuration owners.
func (m *roomManager) checkSelectionMemberAdmissionLocked(req platformMemberRequest, v platformMemberView, source RoomMessage) (platformMemberOperation, error) {
	s, expected, err := m.selectionMemberConfigLocked(req)
	if err != nil {
		return platformMemberOperation{}, err
	}
	if s.Account != v.Account || s.Source.Author != source.Author {
		return platformMemberOperation{}, ErrIdentity
	}
	if v.SubscriptionID != expected.SubscriptionID || v.NotificationVersion != expected.Version {
		return m.selectionMemberFailureLocked(req, v, source, "conflict")
	}
	if err := m.checkPlatformMemberSourceLocked(req, "notifications"); err != nil {
		return m.selectionMemberFailureLocked(req, v, source, "conflict")
	}
	return platformMemberOperation{}, nil
}
