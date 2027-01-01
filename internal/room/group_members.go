package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-aie/actorx"
)

// Only rooms composed from existing DMs have a replaceable group roster.
// The original selection remains the receipt for retries of rooms/create.
func (e roomIndexEntry) assistantGroup() bool {
	return e.Selection.Group != nil && len(e.Selection.Group.Sources) > 0
}

func (e roomIndexEntry) creationSelection() roomSelection {
	selection := e.Selection
	if e.OriginalGroup != nil {
		selection.Group = e.OriginalGroup
	}
	return selection
}

type groupChangeRequest struct {
	ServiceInfo
	Caller        Caller           `json:"caller"`
	RosterVersion uint64           `json:"roster_version"`
	Invite        *assistantSource `json:"invite,omitempty"`
	Remove        *deletionMember  `json:"remove,omitempty"`
	Reconcile     bool             `json:"reconcile,omitempty"`
}

// rooms.json reserves one change. Publishing the Room snapshot commits it.
// A restart can distinguish both sides even after unrelated messages and reads.
type groupChange struct {
	BeforeDigest string             `json:"before_digest"`
	After        managedRoomConfig  `json:"after"`
	Group        roomGroupSelection `json:"group"`
	Name         string             `json:"name,omitempty"`
	Removed      *MemberState       `json:"removed,omitempty"`
}

func (m *roomManager) serveGroupChange(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var q groupChangeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || (q.Invite != nil && q.Remove != nil) || q.Reconcile != (q.Invite == nil && q.Remove == nil) {
		writeAPIError(w, ErrRequest)
		return
	}
	if !m.ownsAssistantRequest(r) || q.Caller.Kind != "human" || q.Caller.ID != requestOperator(r) || q.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	if err := m.changeGroup(r, q); err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(struct{}{})
}

// Hold the Room lifecycle slot, never the catalog lock, while joining a
// member. The service owns the operation even if the browser disconnects.
func (m *roomManager) changeGroup(r *http.Request, q groupChangeRequest) error {
	m.mu.Lock()
	e, err := m.workspaceRoom(q.RoomIdentity)
	s, rt := m.runtimeServiceLocked(q.RoomIdentity)
	if err != nil || e.Status != "ready" || !e.assistantGroup() || s == nil || s.info != q.ServiceInfo {
		m.mu.Unlock()
		return ErrIdentity
	}
	if m.closing || m.roomBusyLocked(e.RoomIdentity) || s.closing.Load() || rt.status != "ready" || e.GroupChange != nil || !s.management.TryLock() {
		m.mu.Unlock()
		return ErrBusy
	}
	defer s.management.Unlock()
	if q.RosterVersion != e.RosterRevision+1 || (e.Retiring != nil) != q.Reconcile {
		m.mu.Unlock()
		return conflictReason("roster_version", "成员列表已变化。", "请刷新后核对当前成员。")
	}
	if restart := s.discussionRestartStatus(); restart != nil && restart.Status != "completed" {
		m.mu.Unlock()
		return ErrBusy
	}
	rt = m.reserveRuntimeLocked(e.RoomIdentity)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.finishRuntimeLocked(rt, nil)
		m.notifications.WakeRoomLocked(e.RoomIdentity)
	}()
	if q.Reconcile {
		if err := m.settleGroupRemoval(s, *e.Retiring); err != nil {
			return &requestDiagnostic{cause: err, Outcome: "partial", Message: "成员已移除，原执行或授权仍待核对。", Hint: "请保留原设备和会话记录，稍后再次核对。"}
		}
		return nil
	}

	state, err := s.store.LoadRoom()
	if err != nil {
		return err
	}
	if q.Invite != nil {
		for _, member := range state.Members {
			if s.target(member.MembershipID).IsZero() {
				return &requestDiagnostic{cause: ErrBusy, Message: "房间成员尚未全部启动。", Hint: "请先重开房间核对成员。"}
			}
		}
	}
	m.mu.Lock()
	before, err := m.readWorkspaceRoomConfig(e)
	if err == nil {
		err = checkManagedSnapshotIdentity(before, state)
	}
	var p *groupChange
	if err == nil {
		p, err = m.prepareGroupChange(r, q, e, before, state.LatestSeq)
	}
	if err != nil {
		m.mu.Unlock()
		return err
	}
	next := m.copyIndex()
	for i := range next.Rooms {
		if next.Rooms[i].RoomIdentity == e.RoomIdentity {
			next.Rooms[i].GroupChange = p
		}
	}
	err = m.saveIndex(next)
	m.mu.Unlock()
	if err != nil {
		return err
	}

	if p.Removed != nil && s.beginPlatformMemberChange != nil {
		release, err := s.beginPlatformMemberChange(s.ctx, groupMemberID(e.RoomIdentity, *p.Removed))
		if err != nil {
			m.mu.Lock()
			defer m.mu.Unlock()
			return errors.Join(err, m.finishGroupChange(e.RoomIdentity, false))
		}
		defer release()
	}

	s.changes.Lock()
	_, err = s.room.Call[struct{}](s.ctx, applyGroupChange{before, p})
	if err == nil {
		s.textOnly = e.withGroup(p).Selection.hasRemoteMember()
	}
	s.changes.Unlock()
	if errors.Is(err, ErrCommitUnknown) || s.ctx.Err() != nil {
		return &requestDiagnostic{cause: errors.Join(ErrCommitUnknown, err), Outcome: "unknown", Message: "暂时无法确认成员变更是否生效。", Hint: "请重启服务后核对名单，避免重复操作。"}
	}
	m.mu.Lock()
	publishErr := m.finishGroupChange(e.RoomIdentity, err == nil)
	m.mu.Unlock()
	if err != nil {
		return errors.Join(err, publishErr)
	}
	if p.Removed != nil {
		publishErr = errors.Join(publishErr, m.settleGroupRemoval(s, *p.Removed))
	} else if publishErr == nil {
		publishErr = m.attachGroupMember(s, p.After.Members[len(p.After.Members)-1])
	}
	if publishErr != nil {
		return &requestDiagnostic{cause: publishErr, Outcome: "partial", Message: "成员变更已生效，仍有步骤待完成。", Hint: "请刷新核对成员和待处理操作。若名单不一致，重启服务后再核对。"}
	}
	return nil
}

func groupMemberID(room RoomIdentity, member MemberState) MemberIdentity {
	return MemberIdentity{RoomIdentity: room, AgentID: member.AgentID, MembershipID: member.MembershipID}
}

func (e roomIndexEntry) withGroup(p *groupChange) roomIndexEntry {
	if e.OriginalGroup == nil {
		e.OriginalGroup = e.Selection.Group
	}
	e.Selection.Group = &p.Group
	e.Retiring = p.Removed
	e.GroupChange = nil
	e.RosterRevision++
	return e
}

func (m *roomManager) prepareGroupChange(r *http.Request, q groupChangeRequest, e roomIndexEntry, before managedRoomConfig, latest uint64) (*groupChange, error) {
	p := &groupChange{BeforeDigest: referenceDigest("", before), After: before, Group: *e.Selection.Group}
	p.After.Members = slices.Clone(before.Members)
	g := &p.Group
	g.Members = slices.Clone(g.Members)
	g.Sources = slices.Clone(g.Sources)
	if remove := q.Remove; remove != nil {
		if len(g.Members) <= 1 {
			return nil, invalidField("remove", "房间至少保留一位助理。")
		}
		i := slices.IndexFunc(before.Members, func(v managedMember) bool {
			return v.AgentID == remove.AgentID && v.MembershipID == remove.MembershipID
		})
		if i < 0 {
			return nil, ErrIdentity
		}
		p.Removed = &before.Members[i].MemberState
		p.After.Members = slices.Delete(p.After.Members, i, i+1)
		g.Members = slices.Delete(g.Members, i, i+1)
		g.Sources = slices.Delete(g.Sources, i, i+1)
	} else {
		src := *q.Invite
		if !validAssistantSources([]assistantSource{src}) {
			return nil, ErrRequest
		}
		if len(g.Members) >= maxMembers {
			return nil, ErrCapacity
		}
		if slices.ContainsFunc(g.Sources, func(v assistantSource) bool { return v.RoomIdentity == src.RoomIdentity }) {
			return nil, conflictReason("invite", "这位助理已在房间中。", "请刷新成员列表。")
		}
		direct, err := m.workspaceRoom(src.RoomIdentity)
		if err != nil {
			return nil, ErrIdentity
		}
		choice, member := m.assistantChoice(r, direct)
		if choice.Source == nil || *choice.Source != src {
			return nil, conflictReason("invite", fmt.Sprintf("%s：%s，未邀请。", choice.Name, choice.changeReason()), "请刷新助理列表后重新确认。")
		}
		// Reuse creation admission for just the new assistant. Existing
		// members keep their frozen settings even if their DMs are gone.
		id, err := newOpaqueID()
		if err != nil {
			return nil, err
		}
		target := roomMemberTarget{AgentID: "assistant-" + id, Device: member.Runner.Device, Choice: choice.choice}
		one := roomSelection{CreateID: id, Group: &roomGroupSelection{Scheduling: g.Scheduling, Members: []roomMemberTarget{target}, Sources: []assistantSource{src}}}
		prepared, err := m.prepareGroup(one, []teamMember{{ID: target.AgentID, AgentName: choice.Name, Name: "助理", Instructions: groupMemberRole, ModelSelection: member.ModelSelection}})
		if err != nil {
			return nil, err
		}
		config := prepared.Initialization.Config
		added := config.Members[0]
		if added.Runner.Host != member.Runner.Host {
			return nil, conflictReason("invite", "设备已变化，未邀请。", "请刷新助理列表后重新确认。")
		}
		if config.Runtime != nil {
			if before.Runtime == nil {
				p.After.Runtime = config.Runtime
			} else if before.Runtime.ManagedModels != config.Runtime.ManagedModels || !before.Runtime.ManagedModels && referenceDigest("", before.Runtime.Model) != referenceDigest("", config.Runtime.Model) {
				return nil, conflictReason("invite", "房间与助理的内置模型设置不一致。", "请核对房间原有模型。")
			}
		}
		added.JoinedAfter = latest
		p.After.Members = append(p.After.Members, added)
		g.Members = append(g.Members, target)
		g.Sources = append(g.Sources, src)
		p.Name = choice.Name
		dir := m.roomDir(e.RoomID)
		if err := checkWorkspaceDirectory(dir, added.Workspace); err != nil {
			return nil, err
		}
		for _, path := range []string{added.Workspace, filepath.Join("agents", added.MembershipID)} {
			if _, err := os.Lstat(filepath.Join(dir, path)); !errors.Is(err, os.ErrNotExist) {
				return nil, ErrConflict
			}
		}
	}
	if err := validateInitialization(e.withGroup(p), roomInitialization{Config: p.After}, m.platformCatalog); err != nil {
		return nil, err
	}
	return p, nil
}

type applyGroupChange struct {
	Before managedRoomConfig
	Change *groupChange
}

func (r *Room) ApplyGroupChange(ctx actorx.Context, msg applyGroupChange, reply actorx.Reply[struct{}]) error {
	if err := r.writable(msg.Before.RoomIdentity); err != nil {
		return err
	}
	if r.state.IsDirect || r.state.Version != formatVersion || msg.Before.TeamID != "" || checkManagedSnapshotIdentity(msg.Before, r.state) != nil {
		return ErrIdentity
	}
	next := r.candidate()
	p := msg.Change
	if old := p.Removed; old != nil {
		i, err := r.member(old.AgentID, old.MembershipID)
		if err != nil {
			return err
		}
		next.Members = slices.Delete(next.Members, i, i+1)
		delete(next.ReadProofs, old.MembershipID)
	} else {
		added := p.After.Members[len(p.After.Members)-1].MemberState
		if added.JoinedAfter != next.LatestSeq {
			return ErrConflict
		}
		added.ReadThrough = added.JoinedAfter
		next.Members = append(next.Members, added)
	}
	if err := checkManagedSnapshotIdentity(p.After, next); err != nil {
		return err
	}
	return commitRoom(r, ctx, next, reply, struct{}{}, func() {
		if p.Removed != nil {
			r.detach(p.Removed.MembershipID)
		}
		if r.observeCatalog != nil {
			r.observeCatalog()
		}
	})
}

// Requires manager ownership. Replay only the exact reserved configuration;
// the source DM and today's device preferences are irrelevant after commit.
func (m *roomManager) finishGroupChange(id RoomIdentity, committed bool) error {
	next := m.copyIndex()
	for i, e := range next.Rooms {
		if e.RoomIdentity != id {
			continue
		}
		p := e.GroupChange
		if p == nil {
			return ErrIdentity
		}
		if !committed {
			next.Rooms[i].GroupChange = nil
			return m.saveIndex(next)
		}
		e = e.withGroup(p)
		if err := validateInitialization(e, roomInitialization{Config: p.After}, m.platformCatalog); err != nil {
			return err
		}
		dir := m.roomDir(id.RoomID)
		if p.Removed == nil {
			added := p.After.Members[len(p.After.Members)-1]
			if !validAgentName(p.Name) {
				return ErrInvalid
			}
			if err := checkWorkspaceDirectory(dir, added.Workspace); err != nil {
				return err
			}
			if err := makeDurableDir(filepath.Join(dir, added.Workspace)); err != nil {
				return err
			}
			if e.AgentNames == nil {
				e.AgentNames = map[string]agentDisplayName{}
			}
			e.AgentNames[added.MembershipID] = agentDisplayName{AgentID: added.AgentID, AgentName: p.Name}
		}
		if err := m.store.save(filepath.Join(dir, "room-config.json"), p.After, maxPrivateFileBytes); err != nil {
			return err
		}
		e.UpdatedAt = time.Now().UTC()
		next.Rooms[i] = e
		return m.saveIndex(next)
	}
	return ErrIdentity
}

func (m *roomManager) recoverGroupChanges() error {
	for _, e := range m.index.Rooms {
		p := e.GroupChange
		if p == nil {
			continue
		}
		if !safeMembershipID(e.RoomID) || !validRoomSource(e) || !e.assistantGroup() || e.Status != "ready" || p.After.RoomIdentity != e.RoomIdentity || !validRoomSource(e.withGroup(p)) {
			return ErrIdentity
		}
		delta := len(p.After.Members) - len(e.Selection.Group.Members)
		if p.Removed == nil && delta != 1 || p.Removed != nil && delta != -1 {
			return ErrIdentity
		}
		dir := m.roomDir(e.RoomID)
		state, err := readPublishedRoom(dir, e.RoomIdentity)
		if err != nil {
			return err
		}
		var config managedRoomConfig
		if err := readSnapshot(filepath.Join(dir, "room-config.json"), &config, maxPrivateFileBytes); err != nil {
			return err
		}
		committed := checkManagedSnapshotIdentity(p.After, state) == nil
		if referenceDigest("", config) != p.BeforeDigest && (!committed || referenceDigest("", config) != referenceDigest("", p.After)) {
			return ErrIdentity
		}
		if !committed && checkManagedSnapshotIdentity(config, state) != nil {
			return ErrIdentity
		}
		if err := m.finishGroupChange(e.RoomIdentity, committed); err != nil {
			return fmt.Errorf("recover room membership: %w", err)
		}
	}
	return nil
}

func (m *roomManager) attachGroupMember(s *service, member managedMember) error {
	config, err := m.activationConfig(s.info.RoomIdentity)
	if err != nil {
		return err
	}
	s.installMemberConfig(member.Runner.Profile, config)
	if err = s.attachManagedMember(member, actorx.Addr{}); err != nil {
		return err
	}
	_, err = s.control(s.ctx, apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "run")
	return err
}

// Keep the original membership and runner until both the live owner and
// the saved execution agree on exit. Retrying never dispatches a turn.
func (m *roomManager) settleGroupRemoval(s *service, member MemberState) error {
	id := groupMemberID(s.info.RoomIdentity, member)
	if target := s.target(id.MembershipID); !target.IsZero() {
		_ = target.Stop(nil)
	}
	var computerErr error
	if x := s.computerMembers(); x != nil {
		computerErr = x.retire(s.ctx, id)
	}
	sharedErr := s.closeRetiredSharedMember(s.ctx, id)
	s.inboxMu.Lock()
	inboxErr := s.stopInboxLocked(s.ctx, id.MembershipID)
	s.inboxMu.Unlock()
	stopErr := s.settleMemberRemoval(id.MembershipID)
	if err := errors.Join(computerErr, sharedErr, inboxErr, stopErr); err != nil {
		return errors.Join(ErrBusy, err)
	}
	s.collaborationMu.Lock()
	delete(s.memberConfigs, member.Runner.Profile)
	s.collaborationMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.copyIndex()
	for i, e := range next.Rooms {
		if e.RoomIdentity != id.RoomIdentity {
			continue
		}
		if e.Retiring == nil || *e.Retiring != member {
			return ErrIdentity
		}
		if err := m.checkRetiredSession(id, member.Runner); err != nil {
			return errors.Join(ErrBusy, err)
		}
		next.Rooms[i].Retiring = nil
		return m.saveIndex(next)
	}
	return ErrIdentity
}

func (m *roomManager) checkRetiredSession(id MemberIdentity, runner RunnerConfig) error {
	dir := filepath.Join(m.roomDir(id.RoomID), "agents", id.MembershipID)
	opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(dir, "session.json")}
	ref, exists, err := readSessionReference(opts.StatePath, id)
	if err != nil || ref.Pending {
		return err
	}
	if !exists {
		var a AgentSnapshot
		err := readSnapshot(filepath.Join(dir, "agent.json"), &a, maxPrivateFileBytes)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if a.MemberIdentity != id || a.validate() != nil || a.Turn != nil && !legacySessionAdmissionFailure(opts, a) {
			return ErrInvalid
		}
		return nil
	}
	if runner.Device != "" {
		if err := m.reconcileClosedWorker(opts, ref.Directory, runner); err != nil {
			return err
		}
	}
	return checkSessionGenerationSettled(filepath.Join(dir, ref.Directory))
}
