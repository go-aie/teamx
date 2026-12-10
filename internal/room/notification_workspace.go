package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// This is a human Workspace choice, separate from the notification config and
// from Agent tool permissions. Existing selections without a choice do nothing.
type notificationWorkspaceChoice = platforms.SelectionWorkspaceChoice

type notificationWorkspaceOffer struct {
	Version uint64 `json:"workspace_version"`
	Members int    `json:"members"`
}

type notificationWorkspaceLink = platforms.NotificationWorkspaceLink

type notificationWorkspaceIntent struct {
	MemberIdentity
	Source          notification.SourceID       `json:"source,omitzero"`
	ID              string                      `json:"operation_id"`
	SelectionID     string                      `json:"selection_id,omitempty"`
	Actor           Author                      `json:"actor"`
	Binding         notification.AccountBinding `json:"binding"`
	PlatformVersion uint64                      `json:"platform_version"`
	Repository      string                      `json:"repository"`
	Version         uint64                      `json:"workspace_version"`
	Members         []workspaceMemberPathRecord `json:"members"`
	SubscriptionID  string                      `json:"subscription_id,omitempty"`
	Status          string                      `json:"status"`
	ErrorCode       string                      `json:"error_code,omitempty"`
	CreatedAt       time.Time                   `json:"created_at"`
}

func (m *roomManager) notificationWorkspaceIntentPath(source notification.SourceID, id string) string {
	return filepath.Join(m.store.dir, m.notificationWorkspaceDirectory(source), id+".json")
}

func (m *roomManager) notificationWorkspaceOfferLocked(owner RoomIdentity, source notification.SourceID) *notificationWorkspaceOffer {
	if _, ok := m.platformCatalog.NotificationWorkspace(source); !ok {
		return nil
	}
	if m.closing || !m.workspaceProviderAvailable(source.Provider) || m.notifications.Source(source) == nil {
		return nil
	}
	entry, err := m.workspaceRoom(owner)
	if err != nil || m.config.hostTools.restricted && entry.Selection.Collaboration {
		return nil
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil || saved.Workspace == nil || saved.Workspace.Repository != nil || len(saved.Workspace.MemberDirectories) != 0 || len(saved.Members) == 0 {
		return nil
	}
	for _, state := range m.notifications.StatesLocked(owner) {
		if _, ok := m.platformCatalog.NotificationWorkspace(state.Metadata().Key.Source); ok {
			return nil
		}
	}
	intents, err := m.allNotificationWorkspaceIntentsLocked()
	if err != nil {
		return nil
	}
	for _, in := range intents {
		if in.RoomIdentity == owner && m.notificationWorkspaceLinkLocked(in).Status != "failed" {
			return nil
		}
	}
	return &notificationWorkspaceOffer{Version: saved.WorkspaceVersion, Members: len(saved.Members)}
}

func (m *roomManager) readNotificationWorkspaceIntentLocked(source notification.SourceID, id string) (notificationWorkspaceIntent, error) {
	var in notificationWorkspaceIntent
	if _, ok := m.platformCatalog.NotificationWorkspace(source); !ok {
		return in, ErrRequest
	}
	if !tool.OpaqueID(id) {
		return in, ErrRequest
	}
	info, err := os.Lstat(m.notificationWorkspaceIntentPath(source, id))
	if err != nil {
		return in, err
	}
	if !info.Mode().IsRegular() {
		return in, ErrInvalid
	}
	err = readSnapshot(m.notificationWorkspaceIntentPath(source, id), &in, 128<<10)
	if err != nil {
		return in, err
	}
	if in.Source == (notification.SourceID{}) {
		inferred, ok := m.platformCatalog.NotificationWorkspaceSource(in.Binding.Account.Provider)
		if !ok {
			return in, ErrInvalid
		}
		in.Source = inferred
	}
	if in.Source != source || in.Binding.Account.Provider != source.Provider {
		return in, ErrInvalid
	}
	if in.ID != id || !validText(in.RoomID) || !tool.OpaqueID(in.RoomInstance) || !validText(in.AgentID) || !safeMembershipID(in.MembershipID) || in.SelectionID != "" && in.SelectionID != id || in.Actor.Kind != "human" || !validText(in.Actor.ID) || !m.validNotificationWorkspaceBinding(source, in.Binding) || in.PlatformVersion == 0 || in.Version == 0 || len(in.Members) == 0 || in.CreatedAt.IsZero() || in.Repository == "" || (in.Status != "waiting_notification" && in.Status != "pending" && in.Status != "failed") {
		return in, ErrInvalid
	}
	if repo, e := m.normalizeNotificationWorkspaceRepository(source, in.Binding.Account.Instance, in.Repository); e != nil || repo != in.Repository {
		return in, ErrInvalid
	}
	for _, member := range in.Members {
		if !validText(member.AgentID) || !safeMembershipID(member.MembershipID) || !safeResourcePath(member.Workspace) {
			return in, ErrInvalid
		}
	}
	return in, nil
}

func (m *roomManager) notificationWorkspaceIntentsLocked(source notification.SourceID) ([]notificationWorkspaceIntent, error) {
	if _, ok := m.platformCatalog.NotificationWorkspace(source); !ok {
		return nil, nil
	}
	dir := filepath.Dir(m.notificationWorkspaceIntentPath(source, "unused"))
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrInvalid
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(entries) > 1000 {
		return nil, ErrCapacity
	}
	var out []notificationWorkspaceIntent
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		in, err := m.readNotificationWorkspaceIntentLocked(source, strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

func (m *roomManager) saveNotificationWorkspaceIntentLocked(in notificationWorkspaceIntent) error {
	if _, ok := m.platformCatalog.NotificationWorkspace(in.Source); !ok {
		return ErrRequest
	}
	if err := m.store.check(true); err != nil {
		return err
	}
	if err := m.store.save(m.notificationWorkspaceIntentPath(in.Source, in.ID), in, 128<<10); err != nil {
		return err
	}
	m.invalidateRoomLocked("interactions", in.MemberIdentity)
	m.invalidateRoomLocked("notifications", in.MemberIdentity)
	return nil
}

func (m *roomManager) reserveNotificationWorkspaceLocked(ctx context.Context, source notification.SourceID, id, selectionID string, owner RoomIdentity, actor Author, cfg notification.RepositoryConfig, choice notificationWorkspaceChoice) error {
	if !choice.Enabled || !cfg.Enabled || !tool.OpaqueID(id) || actor.Kind != "human" || !validText(actor.ID) {
		return ErrRequest
	}
	a, _, err := m.resolvePlatformAccountLocked(owner, cfg.PlatformID, source.Provider)
	if err != nil {
		return err
	}
	repo, err := m.normalizeNotificationWorkspaceRepository(source, a.URL, cfg.Repository)
	if err != nil {
		return ErrRequest
	}
	member := MemberIdentity{RoomIdentity: owner, AgentID: cfg.Target.AgentID, MembershipID: cfg.Target.MembershipID}
	if old, err := m.readNotificationWorkspaceIntentLocked(source, id); err == nil {
		if old.MemberIdentity != member || old.SelectionID != selectionID || old.Actor != actor || old.Repository != repo || old.Binding != notificationAccountBinding(a) || old.Version != choice.Version {
			return ErrConflict
		}
		// An explicit retry of a notification save may reuse its original choice
		// after a confirmed pre-save failure. Never replay notification writes here.
		if old.Status == "failed" && old.ErrorCode == "notification_unconfirmed" {
			offer := m.notificationWorkspaceOfferLocked(owner, source)
			if offer == nil || offer.Version != choice.Version {
				return ErrConflict
			}
			old.Status, old.ErrorCode = "waiting_notification", ""
			if err := m.saveNotificationWorkspaceIntentLocked(old); err != nil {
				return err
			}
			m.startConnectNotificationsLocked()
			m.wakeConnectNotificationsLocked()
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	offer := m.notificationWorkspaceOfferLocked(owner, source)
	if offer == nil || offer.Version != choice.Version {
		return ErrConflict
	}
	if err := m.validateNotificationTargetLocked(ctx, owner, cfg.Target, true); err != nil {
		return err
	}
	entry, err := m.workspaceRoom(owner)
	if err != nil {
		return err
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return err
	}
	all, err := m.allNotificationWorkspaceIntentsLocked()
	if err != nil {
		return err
	}
	for _, existing := range all {
		if existing.ID == id {
			return ErrConflict
		}
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.OperationID == id {
			return ErrConflict
		}
	}
	if len(all) >= 1000 {
		return ErrCapacity
	}
	in := notificationWorkspaceIntent{Source: source, MemberIdentity: member, ID: id, SelectionID: selectionID, Actor: actor, Binding: notificationAccountBinding(a), PlatformVersion: a.PlatformVersion, Repository: repo, Version: choice.Version, Status: "waiting_notification", CreatedAt: time.Now().UTC()}
	for _, member := range saved.Members {
		in.Members = append(in.Members, workspaceMemberPathRecord{member.AgentID, member.MembershipID, member.Workspace})
	}
	if err := m.saveNotificationWorkspaceIntentLocked(in); err != nil {
		return err
	}
	m.startConnectNotificationsLocked()
	m.wakeConnectNotificationsLocked()
	return nil
}

func (m *roomManager) notificationWorkspaceLinkLocked(in notificationWorkspaceIntent) *notificationWorkspaceLink {
	link := &notificationWorkspaceLink{OperationID: in.ID, Status: in.Status, ErrorCode: in.ErrorCode}
	for _, op := range m.index.WorkspaceOperations {
		if op.OperationID == in.ID && op.RoomIdentity == in.RoomIdentity && op.Target.Binding != nil && op.Target.Binding.Provider == in.Source.Provider && op.Target.Binding.PlatformID == in.Binding.PlatformID && op.Target.Binding.Project == in.Repository {
			link.Status, link.ErrorCode = op.Status, op.ErrorCode
			break
		}
	}
	return link
}

func (m *roomManager) subscriptionWorkspaceLocked(owner RoomIdentity, source notification.SourceID, s platforms.RepositoryWorkspaceObservation, subscriptionID string) *notificationWorkspaceLink {
	all, err := m.notificationWorkspaceIntentsLocked(source)
	if err != nil {
		return nil
	}
	for _, in := range all {
		if in.RoomIdentity == owner && in.AgentID == s.Config.Target.AgentID && in.MembershipID == s.Config.Target.MembershipID && in.Binding == s.Binding && in.Repository == s.Config.Repository && (in.SubscriptionID == subscriptionID || in.SubscriptionID == "") {
			return m.notificationWorkspaceLinkLocked(in)
		}
	}
	return nil
}

// The existing manager worker advances only saved human intent. Preparation is
// read-only until startWorkspaceApply durably reserves the normal operation.
func (m *roomManager) advanceNotificationWorkspaces(ctx context.Context) {
	m.mu.Lock()
	all, err := m.allNotificationWorkspaceIntentsLocked()
	m.mu.Unlock()
	if err != nil {
		return
	}
	for _, in := range all {
		if ctx.Err() != nil {
			return
		}
		m.advanceNotificationWorkspace(ctx, in.Source, in.ID)
	}
}

func (m *roomManager) notificationWorkspaceTargetLocked(in notificationWorkspaceIntent) (workspaceConfig, error) {
	entry, err := m.workspaceRoom(in.RoomIdentity)
	if err != nil {
		return workspaceConfig{}, err
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return workspaceConfig{}, err
	}
	var members []workspaceMemberPathRecord
	for _, member := range saved.Members {
		members = append(members, workspaceMemberPathRecord{member.AgentID, member.MembershipID, member.Workspace})
	}
	if saved.WorkspaceVersion != in.Version || saved.Workspace == nil || saved.Workspace.Repository != nil || len(saved.Workspace.MemberDirectories) != 0 || !reflect.DeepEqual(members, in.Members) {
		return workspaceConfig{}, ErrConflict
	}
	a, _, err := m.resolvePlatformAccountLocked(in.RoomIdentity, in.Binding.PlatformID, in.Binding.Account.Provider)
	if err != nil || notificationAccountBinding(a) != in.Binding || a.PlatformVersion != in.PlatformVersion {
		return workspaceConfig{}, ErrConflict
	}
	w := *saved.Workspace
	app, ok := m.platformCatalog.WorkspaceApplication(in.Binding.Account.Provider)
	if !ok {
		return workspaceConfig{}, ErrRequest
	}
	native, ok := m.platformCatalog.NotificationWorkspace(in.Source)
	if !ok {
		return workspaceConfig{}, ErrRequest
	}
	source, binding := native.Target(a, in.Repository)
	w.Repository = &workspaceRepository{Kind: app.Kind, URL: source.URL, Branch: source.Branch}
	w.Binding = &binding
	if err := m.checkWorkspaceRepository(&w); err != nil {
		return workspaceConfig{}, err
	}
	return w, nil
}

func (m *roomManager) advanceNotificationWorkspace(ctx context.Context, source notification.SourceID, id string) {
	m.mu.Lock()
	in, err := m.readNotificationWorkspaceIntentLocked(source, id)
	if err != nil || m.closing {
		m.mu.Unlock()
		return
	}
	// Existing operations, including failures, are only observed here. Recovery
	// remains an explicit request against the original Workspace operation.
	if link := m.notificationWorkspaceLinkLocked(in); link.Status == "failed" || link.Status == "running" || link.Status == "completed" || link.Status == "superseded" {
		m.mu.Unlock()
		return
	}
	fail := func(code string) {
		in.Status, in.ErrorCode = "failed", code
		_ = m.saveNotificationWorkspaceIntentLocked(in)
	}
	native, _ := m.platformCatalog.NotificationWorkspace(source)
	if in.SelectionID != "" {
		s, e := m.readPlatformSelectionLocked(in.SelectionID)
		if e != nil || s.Status != "completed" {
			m.mu.Unlock()
			return
		}
		if m.platformCatalog.SelectionProvider(s.Input) != source.Provider || s.Input.Kind != native.SelectionKind || s.MemberIdentity != in.MemberIdentity || s.Draft.Repository == nil || selectionRepositoryName(native, s.Input, s.Draft, platformMemberTarget(in.MemberIdentity)) != in.Repository || s.Draft.Workspace == nil || !s.Draft.Workspace.Enabled {
			fail("conflict")
			m.mu.Unlock()
			return
		}
	}
	if in.Status == "waiting_notification" && time.Since(in.CreatedAt) > 24*time.Hour {
		fail("conflict")
		m.mu.Unlock()
		return
	}
	state, err := m.notifications.CurrentLocked(in.RoomIdentity, source, in.Binding.PlatformID, platformMemberTarget(in.MemberIdentity))
	sub, ok := native.Observe(state)
	if err != nil || !ok || !sub.Config.Enabled {
		m.mu.Unlock()
		return
	}
	if sub.Binding != in.Binding || sub.Config.Repository != in.Repository || in.SubscriptionID != "" && in.SubscriptionID != state.Metadata().Key.SubscriptionID {
		fail("conflict")
		m.mu.Unlock()
		return
	}
	if in.SelectionID != "" {
		s, err := m.readPlatformSelectionLocked(in.SelectionID)
		if err != nil || s.Draft.Repository == nil || !reflect.DeepEqual(native.SelectionEvidence(s.Draft), sub.Repository) {
			fail("conflict")
			m.mu.Unlock()
			return
		}
	}
	if in.SubscriptionID == "" {
		in.SubscriptionID, in.Status = state.Metadata().Key.SubscriptionID, "pending"
		if m.saveNotificationWorkspaceIntentLocked(in) != nil {
			m.mu.Unlock()
			return
		}
	}
	if m.busy || m.roomBusyLocked(in.RoomIdentity) {
		m.mu.Unlock()
		return
	}
	w, err := m.notificationWorkspaceTargetLocked(in)
	if err != nil {
		fail("conflict")
		m.mu.Unlock()
		return
	}
	svc, _ := m.runtimeServiceLocked(in.RoomIdentity)
	if svc == nil || svc.closing.Load() || svc.restarting.Load() {
		m.mu.Unlock()
		return
	}
	// Let the configuring Agent finish its turn and any other member operations.
	for _, member := range in.Members {
		identity := MemberIdentity{RoomIdentity: in.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
		if m.platformMemberChanges[identity] {
			m.mu.Unlock()
			return
		}
		target := svc.target(member.MembershipID)
		if target.IsZero() {
			m.mu.Unlock()
			return
		}
		use, cancel := context.WithTimeout(ctx, time.Second)
		status, e := target.Call[MemberStatus](use, InspectMember{identity})
		cancel()
		if e != nil || status.Active || status.Stopping {
			m.mu.Unlock()
			return
		}
	}
	req := workspaceApplyRequest{ServiceEpoch: m.epoch, RoomIdentity: in.RoomIdentity, Caller: Caller{Author: in.Actor}, OperationID: in.ID, ExpectedVersion: in.Version, PlatformVersion: in.PlatformVersion, Target: w}
	m.mu.Unlock()
	// Keep the notification's native repository identity across the gap between
	// selection/configuration and the Workspace's branch verification.
	raw, _ := json.Marshal(sub.Config)
	repo, err := m.verifyNotificationRepository(ctx, notification.Key{Owner: in.RoomIdentity, Source: source}, raw)
	if err == nil && !reflect.DeepEqual(repo, sub.Repository) {
		err = ErrConflict
	}
	if err == nil {
		err = m.prepareWorkspacePlatform(ctx, &req)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.closing {
		return
	}
	if err == nil {
		_, err = m.notificationWorkspaceTargetLocked(in)
	}
	if err == nil {
		_, err = m.startWorkspaceApply(req)
	}
	if errors.Is(err, ErrBusy) {
		return
	}
	if err != nil {
		if errors.Is(err, ErrConflict) || errors.Is(err, ErrIdentity) {
			fail("conflict")
		} else {
			fail("preparation_failed")
		}
	}
}

func (m *roomManager) serveNotificationWorkspaceRetry(w http.ResponseWriter, r *http.Request, source notification.SourceID) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req workspaceApplyRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" || req.ExpectedVersion != 0 || req.PlatformVersion != 0 || req.ReplacesOperationID != "" || !reflect.DeepEqual(req.Target, workspaceConfig{}) {
		writeAPIError(w, ErrRequest)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	in, err := m.readNotificationWorkspaceIntentLocked(source, req.OperationID)
	if err == nil && (in.RoomIdentity != req.RoomIdentity || in.Actor != req.Caller.Author) {
		err = ErrIdentity
	}
	if err == nil {
		hasOperation := false
		for _, op := range m.index.WorkspaceOperations {
			if op.OperationID == in.ID {
				if op.RoomIdentity != in.RoomIdentity || op.Target.Binding == nil || op.Target.Binding.Provider != source.Provider || op.Target.Binding.PlatformID != in.Binding.PlatformID || op.Target.Binding.Project != in.Repository {
					err = ErrConflict
					break
				}
				hasOperation = true
				_, err = m.retryWorkspace(in.RoomIdentity, in.ID)
				break
			}
		}
		if err == nil && !hasOperation && in.Status == "failed" {
			_, err = m.notificationWorkspaceTargetLocked(in)
			if err == nil {
				in.Status, in.ErrorCode = "pending", ""
				err = m.saveNotificationWorkspaceIntentLocked(in)
			}
		}
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	m.startConnectNotificationsLocked()
	m.wakeConnectNotificationsLocked()
	_ = json.NewEncoder(w).Encode(m.notificationWorkspaceLinkLocked(in))
}

// Workspace remains the existing owner. No subscription is enabled here.
func (m *roomManager) reserveSelectionWorkspaceLocked(ctx context.Context, req platformSelectionRequest, s platformSelection) error {
	if s.Draft.Workspace == nil || !s.Draft.Workspace.Enabled {
		return nil
	}
	source, ok := m.platformCatalog.NotificationWorkspaceSource(m.platformCatalog.SelectionProvider(s.Input))
	if !ok {
		return ErrRequest
	}
	native, _ := m.platformCatalog.NotificationWorkspace(source)
	if s.Input.Kind != native.SelectionKind {
		return ErrRequest
	}
	cfg, err := native.SelectionConfig(s.Input, s.Draft, platformMemberTarget(s.MemberIdentity))
	if err != nil {
		return notificationRoomError(err)
	}
	return m.reserveNotificationWorkspaceLocked(ctx, source, s.ID, s.ID, s.RoomIdentity, req.Caller.Author, cfg, *s.Draft.Workspace)
}

func (m *roomManager) allNotificationWorkspaceIntentsLocked() ([]notificationWorkspaceIntent, error) {
	var all []notificationWorkspaceIntent
	for _, source := range m.platformCatalog.NotificationWorkspaceSources() {
		records, err := m.notificationWorkspaceIntentsLocked(source)
		if err != nil {
			return nil, err
		}
		all = append(all, records...)
	}
	return all, nil
}
func (m *roomManager) notificationWorkspaceDirectory(source notification.SourceID) string {
	if a, ok := m.platformCatalog.NotificationWorkspace(source); ok {
		return a.Directory
	}
	return ""
}
func (m *roomManager) normalizeNotificationWorkspaceRepository(source notification.SourceID, origin, value string) (string, error) {
	if a, ok := m.platformCatalog.NotificationWorkspace(source); ok {
		return a.NormalizeRepository(origin, value)
	}
	return "", ErrRequest
}
func (m *roomManager) validNotificationWorkspaceBinding(source notification.SourceID, b notification.AccountBinding) bool {
	a, ok := m.platformCatalog.NotificationWorkspace(source)
	return ok && b.Account.Provider == source.Provider && a.ValidBinding(b)
}
func notificationAccountBinding(a registry.Account) notification.AccountBinding {
	return notification.AccountBinding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
}

func selectionRepositoryName(a *platforms.NotificationRepositoryWorkspace, in platforms.SelectionInput, d platforms.SelectionDraft, t notification.Target) string {
	cfg, err := a.SelectionConfig(in, d, t)
	if err != nil {
		return ""
	}
	return cfg.Repository
}
