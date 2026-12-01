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
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// This is a human Workspace choice, separate from the notification config and
// from Agent tool permissions. Existing selections without a choice do nothing.
type scionWorkspaceChoice = platforms.SelectionWorkspaceChoice

type scionWorkspaceOffer struct {
	Version uint64 `json:"workspace_version"`
	Members int    `json:"members"`
}

type scionWorkspaceLink struct {
	OperationID string `json:"operation_id"`
	Status      string `json:"status"`
	ErrorCode   string `json:"error_code,omitempty"`
}

type scionWorkspaceIntent struct {
	MemberIdentity
	ID              string                      `json:"operation_id"`
	SelectionID     string                      `json:"selection_id,omitempty"`
	Actor           Author                      `json:"actor"`
	Binding         scion.Binding               `json:"binding"`
	PlatformVersion uint64                      `json:"platform_version"`
	Repository      string                      `json:"repository"`
	Version         uint64                      `json:"workspace_version"`
	Members         []workspaceMemberPathRecord `json:"members"`
	SubscriptionID  string                      `json:"subscription_id,omitempty"`
	Status          string                      `json:"status"`
	ErrorCode       string                      `json:"error_code,omitempty"`
	CreatedAt       time.Time                   `json:"created_at"`
}

func (m *roomManager) scionWorkspaceIntentPath(id string) string {
	return filepath.Join(m.store.dir, "scion-workspace-intents", id+".json")
}

func (m *roomManager) scionWorkspaceOfferLocked(owner RoomIdentity) *scionWorkspaceOffer {
	if m.closing || m.config.hostTools.restricted || m.notifications.Source(scion.WorkitemsSourceID) == nil {
		return nil
	}
	entry, err := m.workspaceRoom(owner)
	if err != nil {
		return nil
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil || saved.Workspace == nil || saved.Workspace.Repository != nil || len(saved.Workspace.MemberDirectories) != 0 || len(saved.Members) == 0 {
		return nil
	}
	for _, state := range m.notifications.StatesLocked(owner) {
		if state.Metadata().Key.Source == scion.WorkitemsSourceID {
			return nil
		}
	}
	intents, err := m.scionWorkspaceIntentsLocked()
	if err != nil {
		return nil
	}
	for _, in := range intents {
		if in.RoomIdentity == owner && m.scionWorkspaceLinkLocked(in).Status != "failed" {
			return nil
		}
	}
	return &scionWorkspaceOffer{Version: saved.WorkspaceVersion, Members: len(saved.Members)}
}

func (m *roomManager) readScionWorkspaceIntentLocked(id string) (scionWorkspaceIntent, error) {
	var in scionWorkspaceIntent
	if !tool.OpaqueID(id) {
		return in, ErrRequest
	}
	info, err := os.Lstat(m.scionWorkspaceIntentPath(id))
	if err != nil {
		return in, err
	}
	if !info.Mode().IsRegular() {
		return in, ErrInvalid
	}
	err = readSnapshot(m.scionWorkspaceIntentPath(id), &in, 128<<10)
	if err != nil {
		return in, err
	}
	if in.ID != id || !validText(in.RoomID) || !tool.OpaqueID(in.RoomInstance) || !validText(in.AgentID) || !safeMembershipID(in.MembershipID) || in.SelectionID != "" && in.SelectionID != id || in.Actor.Kind != "human" || !validText(in.Actor.ID) || !in.Binding.Valid() || in.PlatformVersion == 0 || in.Version == 0 || len(in.Members) == 0 || in.CreatedAt.IsZero() || in.Repository == "" || (in.Status != "waiting_notification" && in.Status != "pending" && in.Status != "failed") {
		return in, ErrInvalid
	}
	if repo, e := scion.NormalizeRepository(in.Binding.Account.Instance, in.Repository); e != nil || repo != in.Repository {
		return in, ErrInvalid
	}
	for _, member := range in.Members {
		if !validText(member.AgentID) || !safeMembershipID(member.MembershipID) || !safeResourcePath(member.Workspace) {
			return in, ErrInvalid
		}
	}
	return in, nil
}

func (m *roomManager) scionWorkspaceIntentsLocked() ([]scionWorkspaceIntent, error) {
	dir := filepath.Dir(m.scionWorkspaceIntentPath("unused"))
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
	var out []scionWorkspaceIntent
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		in, err := m.readScionWorkspaceIntentLocked(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

func (m *roomManager) saveScionWorkspaceIntentLocked(in scionWorkspaceIntent) error {
	if err := m.store.check(true); err != nil {
		return err
	}
	if err := m.store.save(m.scionWorkspaceIntentPath(in.ID), in, 128<<10); err != nil {
		return err
	}
	m.invalidateRoomLocked("interactions", in.MemberIdentity)
	m.invalidateRoomLocked("notifications", in.MemberIdentity)
	return nil
}

func (m *roomManager) reserveScionWorkspaceLocked(ctx context.Context, id, selectionID string, owner RoomIdentity, actor Author, cfg scion.Config, choice scionWorkspaceChoice) error {
	if !choice.Enabled || !cfg.Enabled || !tool.OpaqueID(id) || actor.Kind != "human" || !validText(actor.ID) {
		return ErrRequest
	}
	a, _, err := m.resolvePlatformAccountLocked(owner, cfg.PlatformID, "scion")
	if err != nil {
		return err
	}
	repo, err := scion.NormalizeRepository(a.URL, cfg.Repository)
	if err != nil {
		return ErrRequest
	}
	member := MemberIdentity{RoomIdentity: owner, AgentID: cfg.Target.AgentID, MembershipID: cfg.Target.MembershipID}
	if old, err := m.readScionWorkspaceIntentLocked(id); err == nil {
		if old.MemberIdentity != member || old.SelectionID != selectionID || old.Actor != actor || old.Repository != repo || old.Binding != scionBinding(a) || old.Version != choice.Version {
			return ErrConflict
		}
		// An explicit retry of a notification save may reuse its original choice
		// after a confirmed pre-save failure. Never replay notification writes here.
		if old.Status == "failed" && old.ErrorCode == "notification_unconfirmed" {
			offer := m.scionWorkspaceOfferLocked(owner)
			if offer == nil || offer.Version != choice.Version {
				return ErrConflict
			}
			old.Status, old.ErrorCode = "waiting_notification", ""
			if err := m.saveScionWorkspaceIntentLocked(old); err != nil {
				return err
			}
			m.startConnectNotificationsLocked()
			m.wakeConnectNotificationsLocked()
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	offer := m.scionWorkspaceOfferLocked(owner)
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
	all, err := m.scionWorkspaceIntentsLocked()
	if err != nil {
		return err
	}
	if len(all) >= 1000 {
		return ErrCapacity
	}
	in := scionWorkspaceIntent{MemberIdentity: member, ID: id, SelectionID: selectionID, Actor: actor, Binding: scionBinding(a), PlatformVersion: a.PlatformVersion, Repository: repo, Version: choice.Version, Status: "waiting_notification", CreatedAt: time.Now().UTC()}
	for _, member := range saved.Members {
		in.Members = append(in.Members, workspaceMemberPathRecord{member.AgentID, member.MembershipID, member.Workspace})
	}
	if err := m.saveScionWorkspaceIntentLocked(in); err != nil {
		return err
	}
	m.startConnectNotificationsLocked()
	m.wakeConnectNotificationsLocked()
	return nil
}

func (m *roomManager) scionWorkspaceLinkLocked(in scionWorkspaceIntent) *scionWorkspaceLink {
	link := &scionWorkspaceLink{OperationID: in.ID, Status: in.Status, ErrorCode: in.ErrorCode}
	for _, op := range m.index.WorkspaceOperations {
		if op.OperationID == in.ID && op.RoomIdentity == in.RoomIdentity {
			link.Status, link.ErrorCode = op.Status, op.ErrorCode
			break
		}
	}
	return link
}

func (m *roomManager) scionSubscriptionWorkspaceLocked(owner RoomIdentity, s scion.State) *scionWorkspaceLink {
	all, err := m.scionWorkspaceIntentsLocked()
	if err != nil {
		return nil
	}
	for _, in := range all {
		if in.RoomIdentity == owner && in.AgentID == s.Config.Target.AgentID && in.MembershipID == s.Config.Target.MembershipID && in.Binding == s.Binding && in.Repository == s.Config.Repository && (in.SubscriptionID == s.SubscriptionID || in.SubscriptionID == "") {
			return m.scionWorkspaceLinkLocked(in)
		}
	}
	return nil
}

// The existing manager worker advances only saved human intent. Preparation is
// read-only until startWorkspaceApply durably reserves the normal operation.
func (m *roomManager) advanceScionWorkspaces(ctx context.Context) {
	m.mu.Lock()
	all, err := m.scionWorkspaceIntentsLocked()
	m.mu.Unlock()
	if err != nil {
		return
	}
	for _, in := range all {
		if ctx.Err() != nil {
			return
		}
		m.advanceScionWorkspace(ctx, in.ID)
	}
}

func (m *roomManager) scionWorkspaceTargetLocked(in scionWorkspaceIntent) (workspaceConfig, error) {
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
	a, _, err := m.resolvePlatformAccountLocked(in.RoomIdentity, in.Binding.PlatformID, "scion")
	if err != nil || scionBinding(a) != in.Binding || a.PlatformVersion != in.PlatformVersion {
		return workspaceConfig{}, ErrConflict
	}
	w := *saved.Workspace
	w.Repository = &workspaceRepository{Kind: "scion", URL: a.URL + "/" + in.Repository}
	w.Binding = &workspaceBinding{Provider: "scion", URL: a.URL, Project: in.Repository, PlatformID: a.PlatformID}
	return w, nil
}

func (m *roomManager) advanceScionWorkspace(ctx context.Context, id string) {
	m.mu.Lock()
	in, err := m.readScionWorkspaceIntentLocked(id)
	if err != nil || m.closing {
		m.mu.Unlock()
		return
	}
	// Existing operations, including failures, are only observed here. Recovery
	// remains an explicit request against the original Workspace operation.
	if link := m.scionWorkspaceLinkLocked(in); link.Status == "failed" || link.Status == "running" || link.Status == "completed" || link.Status == "superseded" {
		m.mu.Unlock()
		return
	}
	fail := func(code string) { in.Status, in.ErrorCode = "failed", code; _ = m.saveScionWorkspaceIntentLocked(in) }
	if in.SelectionID != "" {
		s, e := m.readPlatformSelectionLocked(in.SelectionID)
		if e != nil || s.Status != "completed" {
			m.mu.Unlock()
			return
		}
		if s.MemberIdentity != in.MemberIdentity || s.Draft.Repository == nil || selectionRepository(s.Draft).Name != in.Repository || s.Draft.Workspace == nil || !s.Draft.Workspace.Enabled {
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
	state, err := m.notifications.CurrentLocked(in.RoomIdentity, scion.WorkitemsSourceID, in.Binding.PlatformID, platformMemberTarget(in.MemberIdentity))
	sub, ok := state.(scion.State)
	if err != nil || !ok || !sub.Config.Enabled {
		m.mu.Unlock()
		return
	}
	if sub.Binding != in.Binding || sub.Config.Repository != in.Repository || in.SubscriptionID != "" && in.SubscriptionID != sub.SubscriptionID {
		fail("conflict")
		m.mu.Unlock()
		return
	}
	if in.SelectionID != "" {
		s, err := m.readPlatformSelectionLocked(in.SelectionID)
		if err != nil || s.Draft.Repository == nil || selectionRepository(s.Draft) != sub.Repository {
			fail("conflict")
			m.mu.Unlock()
			return
		}
	}
	if in.SubscriptionID == "" {
		in.SubscriptionID, in.Status = sub.SubscriptionID, "pending"
		if m.saveScionWorkspaceIntentLocked(in) != nil {
			m.mu.Unlock()
			return
		}
	}
	if m.busy || m.roomBusyLocked(in.RoomIdentity) {
		m.mu.Unlock()
		return
	}
	w, err := m.scionWorkspaceTargetLocked(in)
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
	repo, err := m.verifyScionNotificationRepository(ctx, in.RoomIdentity, sub.Config)
	if err == nil && repo != sub.Repository {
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
		_, err = m.scionWorkspaceTargetLocked(in)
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

func (m *roomManager) serveScionWorkspaceRetry(w http.ResponseWriter, r *http.Request) {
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
	in, err := m.readScionWorkspaceIntentLocked(req.OperationID)
	if err == nil && (in.RoomIdentity != req.RoomIdentity || in.Actor != req.Caller.Author) {
		err = ErrIdentity
	}
	if err == nil {
		hasOperation := false
		for _, op := range m.index.WorkspaceOperations {
			if op.OperationID == in.ID {
				hasOperation = true
				_, err = m.retryWorkspace(in.RoomIdentity, in.ID)
				break
			}
		}
		if !hasOperation && in.Status == "failed" {
			_, err = m.scionWorkspaceTargetLocked(in)
			if err == nil {
				in.Status, in.ErrorCode = "pending", ""
				err = m.saveScionWorkspaceIntentLocked(in)
			}
		}
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	m.startConnectNotificationsLocked()
	m.wakeConnectNotificationsLocked()
	_ = json.NewEncoder(w).Encode(m.scionWorkspaceLinkLocked(in))
}

// Workspace remains the existing owner. No subscription is enabled here.
func (m *roomManager) reserveSelectionWorkspaceLocked(ctx context.Context, req platformSelectionRequest, s platformSelection) error {
	if s.Draft.Workspace == nil || !s.Draft.Workspace.Enabled {
		return nil
	}
	if selectionProvider(s.Input) != "scion" || s.Input.Kind != "repositories" {
		return ErrRequest
	}
	// Strict selected validation has already checked provider/kind/evidence.
	cfg := scion.DefaultConfig(s.Input.PlatformID)
	cfg.Repository, cfg.Target = selectionRepository(s.Draft).Name, platformMemberTarget(s.MemberIdentity)
	return m.reserveScionWorkspaceLocked(ctx, s.ID, s.ID, s.RoomIdentity, req.Caller.Author, cfg, *s.Draft.Workspace)
}
func selectionRepository(d platformSelectionDraft) scion.RepositoryEvidence {
	var repository scion.RepositoryEvidence
	if d.Repository != nil {
		platforms.DecodeSelectionValue(*d.Repository, &repository)
	}
	return repository
}
