package room

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Published only while holding manager.mu (or during exclusive startup).
// Everything reachable from this snapshot is immutable, including names and
// ServiceInfo. Readers never retain a mutable runtime or index entry.
type roomsCatalogSnapshot struct {
	rooms     []roomRuntimeSummary
	teams     []teamSummary
	assistant *defaultAssistantRecord
	busy      bool
	names     *agentNameRegistry
}

func (m *roomManager) publishRoomsCatalogLocked() {
	view := &roomsCatalogSnapshot{rooms: make([]roomRuntimeSummary, 0, len(m.index.Rooms)), teams: m.teamSummaries(), busy: m.busy, names: &agentNameRegistry{}}
	if m.agentNames != nil {
		view.names.value.Store(m.agentNames.value.Load())
	}
	if m.index.DefaultAssistant != nil {
		record := *m.index.DefaultAssistant
		view.assistant = &record
	}
	for _, entry := range m.index.Rooms {
		summary := roomRuntimeSummary{AssistantGroup: entry.assistantGroup(), selection: entry.Selection, roomSummary: entry.roomSummary, Avatar: entry.Selection.Avatar,
			MemberMaterials: entry.Selection.MemberMaterials && m.memberMaterialsAvailable(), RemoteCodex: entry.Selection.hasRemoteMember(), RuntimeStatus: "closed", Busy: m.roomBusyLocked(entry.RoomIdentity)}
		if entry.Status == "ready" && entry.GroupChange == nil && entry.assistantGroup() {
			summary.RosterVersion = entry.RosterRevision + 1
			summary.RemovalPending = entry.Retiring != nil
		}
		if entry.LastMessageAt != nil {
			stamp := *entry.LastMessageAt
			summary.LastMessageAt = &stamp
		}
		if svc, rt := m.runtimeServiceLocked(entry.RoomIdentity); rt != nil {
			summary.RuntimeStatus, summary.RuntimeError = rt.status, rt.err
			summary.Busy = summary.Busy || rt.ending
			if rt.status == "ready" && svc != nil && !svc.closing.Load() {
				info := svc.info
				summary.Service = &info
			}
		}
		view.rooms = append(view.rooms, summary)
	}
	m.catalog.Store(view)
}

// Install the readable view before notifying clients. Observers only signal;
// they never rebuild the catalog or call into a producer that holds its lock.
func (m *roomManager) catalogChangedLocked() {
	m.publishRoomsCatalogLocked()
	m.updates.mark(uiUpdate{Topic: "catalog"})
}

func (m *roomManager) serveRoomsCatalog(w http.ResponseWriter, r *http.Request) {
	if err := m.store.check(false); err != nil {
		writeAPIError(w, err)
		return
	}
	view := m.catalog.Load()
	displayName := requestOperatorDisplayName(r)
	rooms := make([]roomRuntimeSummary, 0, len(view.rooms))
	directs := map[MemberIdentity]bool{}
	shares, uncertain := m.catalogShares(r)
	for _, base := range view.rooms {
		summary := base
		summary.SummaryStatus = "ready"
		dir := m.roomDir(base.RoomID)
		if info, err := os.Stat(filepath.Join(dir, "room.json")); err == nil && info.ModTime().After(summary.UpdatedAt) {
			summary.UpdatedAt = info.ModTime().UTC()
		}
		// Both files are committed snapshots. No Room/Store/manager gate is
		// acquired, and receipts are projected for this request's operator only.
		snapshot, snapshotErr, reading := readHumanReadCatalog(dir, base.RoomIdentity, requestOperator(r), displayName)
		summary.HumanRead = reading
		if snapshotErr != nil {
			summary.SummaryStatus, summary.SummaryError = "unavailable", snapshotErr.Error()
		} else if snapshot.Version == collaborationRoomVersion {
			// Never let a stale index timestamp keep internal activity at the
			// top of the human conversation list (including internal-only Rooms).
			summary.LastMessageAt, summary.LastMessagePreview = nil, nil
		}
		if last, ok := snapshot.lastPublicMessage(); snapshotErr == nil && ok {
			summary.LastMessageAt = &last.CreatedAt
			summary.LastMessagePreview = summarizeRoomMessage(last)
			if last.Author.Kind == "agent" {
				summary.LastMessagePreview.AgentName = view.names.name(MemberIdentity{RoomIdentity: base.RoomIdentity, AgentID: last.Author.ID, MembershipID: last.AuthorMembershipID})
			}
			if len(last.Mentions) > 0 {
				last.Text = renderMentionText(last, func(at MessageMention) string {
					return view.names.name(MemberIdentity{RoomIdentity: base.RoomIdentity, AgentID: at.ID, MembershipID: at.MembershipID})
				})
				summary.LastMessagePreview.Text = summarizeRoomMessage(last).Text
			}
		}
		var saved managedRoomConfig
		err := readSnapshot(filepath.Join(dir, "room-config.json"), &saved, maxPrivateFileBytes)
		if err == nil && saved.RoomIdentity != base.RoomIdentity {
			err = ErrIdentity
		}
		if err != nil {
			summary.RosterVersion = 0
			summary.SummaryStatus, summary.SummaryError = "unavailable", err.Error()
		} else {
			if summary.RosterVersion != 0 && (snapshotErr != nil || checkManagedSnapshotIdentity(saved, snapshot) != nil) {
				summary.RosterVersion = 0
			}
			if saved.Collaboration != nil {
				summary.Collaboration = &collaborationSummary{Source: saved.Collaboration.Definition.Source, Root: saved.Collaboration.Definition.Root}
			}
			if base.Status == "ready" && base.IsDirect && saved.IsDirect && snapshotErr == nil && len(saved.Members) == 1 && len(snapshot.Members) == 1 && checkManagedSnapshotIdentity(saved, snapshot) == nil {
				member := saved.Members[0]
				directs[MemberIdentity{RoomIdentity: base.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}] = true
			}
			for _, member := range saved.Members {
				summary.Members = append(summary.Members, teamMemberSummary{ID: member.AgentID, Name: member.Name, AgentName: view.names.name(MemberIdentity{RoomIdentity: base.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID})})
			}
		}
		if saved.Collaboration != nil && base.Status == "ready" {
			if control, readErr := m.loadCollaborationControl(base.RoomIdentity); readErr == nil {
				if summary.Collaboration != nil {
					summary.Collaboration.ControlStatus = control.catalogStatus()
				}
				for _, receipt := range control.Receipts {
					if receipt.Deletion != nil {
						v := deletionView(*receipt.Deletion, control, roomIndexEntry{roomSummary: base.roomSummary})
						summary.Deletion = &v
						break
					}
				}
			}
		}
		if state, ok := shares[base.RoomIdentity]; ok {
			v := &shareCatalogView{Mode: state.Grant.Mode, Revision: state.Revision, ExpiresAt: state.Grant.ExpiresAt}
			if snapshotErr == nil && base.Status == "ready" && summary.Deletion == nil && m.config.access.sharingEnabled() && !uncertain && !state.Expired && !state.AuthChanged {
				origin, err := m.shareMessageOrigin(base.RoomIdentity)
				v.Active = err == nil && state.Grant.matches((shareMessageHistory{room: snapshot, restartID: origin.restartID}).source())
			}
			summary.Share = v
		}
		rooms = append(rooms, summary)
	}
	for _, room := range rooms {
		g := room.selection.Group
		if g == nil || len(g.Sources) != len(room.Members) {
			continue
		}
		for i, source := range g.Sources {
			if directs[source.MemberIdentity] && room.Members[i].ID == g.Members[i].AgentID {
				room.Members[i].Source = &source.RoomIdentity
			}
		}
	}
	response := roomsResponse{settingsView: m.settings.snapshot().settingsView, ServiceEpoch: m.epoch, Rooms: rooms,
		Operator: requestOperator(r), Busy: view.busy, Teams: view.teams, AgentRoles: builtinAgentRoleSummaries(), DefaultAssistant: view.assistant}
	if err := m.store.check(true); err == ErrCommitUnknown {
		response.WriteError = err.Error()
	}
	_ = json.NewEncoder(w).Encode(response)
}

// This describes dispatch controls only. Delivery requires the full progress view.
func (c collaborationControl) catalogStatus() string {
	switch {
	case c.Pending != "":
		return "pending"
	case c.Ended:
		return "ended"
	case c.Paused:
		return "paused"
	case c.DispatchPaused:
		return "dispatch_paused"
	case c.DispatchEnabled:
		return "dispatch_enabled"
	default:
		return "dispatch_disabled"
	}
}

type shareCatalogView struct {
	Mode      string    `json:"mode"`
	Revision  uint64    `json:"revision"`
	Active    bool      `json:"active"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Copy owner state once, outside history I/O. Only the summary is serialized.
func (m *roomManager) catalogShares(r *http.Request) (map[RoomIdentity]conversationShareState, bool) {
	scope, ok := r.Context().Value(spaceContextKey{}).(authorizedSpace)
	s := m.shares
	if !ok || s == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.file.Records) == 0 {
		return nil, false
	}
	result := make(map[RoomIdentity]conversationShareState, len(s.file.Records))
	now := s.now()
	owner := conversationShareScope{s.root, scope.Subject.AuthVersion}
	for _, record := range s.file.Records {
		if record.Grant != nil {
			result[record.RoomIdentity] = record.state(owner, now)
		}
	}
	return result, s.pending != ""
}
