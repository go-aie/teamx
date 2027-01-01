package room

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
)

// The source is a creation receipt and a human navigation aid only. It never
// becomes the identity used for dispatch, tools, or session recovery.
type assistantSource struct {
	MemberIdentity
	Revision string `json:"revision"`
}

type assistantChoice struct {
	choice      remoteChoice
	Name        string           `json:"name"`
	ModelLabel  string           `json:"model_label,omitempty"`
	Destination string           `json:"destination"`
	Remote      bool             `json:"remote,omitempty"`
	Issue       string           `json:"issue,omitempty"`
	Source      *assistantSource `json:"source,omitempty"`
}

func (v assistantChoice) changeReason() string {
	if v.Issue != "" {
		return v.Issue
	}
	return "私信设置或接收方已变化"
}

func validAssistantSources(sources []assistantSource) bool {
	if len(sources) == 0 || len(sources) > maxMembers {
		return false
	}
	seen := map[RoomIdentity]bool{}
	for _, s := range sources {
		if seen[s.RoomIdentity] || !safeMembershipID(s.RoomID) || validateMemberHeader(formatVersion, s.MemberIdentity) != nil || !teamIdentifier(s.AgentID) || s.Revision == "" || !validContentDigest(s.Revision) {
			return false
		}
		seen[s.RoomIdentity] = true
	}
	return true
}

func (m *roomManager) ownsAssistantRequest(r *http.Request) bool {
	a := m.config.access
	return a != nil && a.ownsRequest(r) && requestOperator(r) == a.space.OwnerUserID
}

func (m *roomManager) serveRoomAssistants(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !m.ownsAssistantRequest(r) {
		writeAPIError(w, ErrIdentity)
		return
	}
	if err := m.store.check(false); err != nil {
		writeAPIError(w, err)
		return
	}
	choices := []assistantChoice{}
	for _, room := range m.catalog.Load().rooms {
		if room.IsDirect && room.Status == "ready" {
			choice, _ := m.assistantChoice(r, roomIndexEntry{roomSummary: room.roomSummary, Selection: room.selection})
			choices = append(choices, choice)
		}
	}
	_ = json.NewEncoder(w).Encode(choices)
}

// Read only the committed configuration and membership header. No history
// segments, private state, credentials or running Room are needed.
func (m *roomManager) assistantChoice(r *http.Request, e roomIndexEntry) (assistantChoice, managedMember) {
	v := assistantChoice{Name: e.Name, Remote: e.Selection.MemberDevice != "", Issue: "私信配置不可用"}
	if !e.IsDirect || e.Status != "ready" || !validAgentName(e.Name) {
		return v, managedMember{}
	}
	c, err := m.readWorkspaceRoomConfig(e)
	var header RoomSnapshot
	if err != nil || len(c.Members) != 1 || readSnapshot(filepath.Join(m.roomDir(e.RoomID), "room.json"), &header, maxRoomFileBytes) != nil || len(header.Members) != 1 || checkManagedSnapshotIdentity(c, header) != nil {
		return v, managedMember{}
	}
	member := c.Members[0]
	id := MemberIdentity{RoomIdentity: e.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
	var binding string
	switch {
	case !v.Remote && m.defaultRuntime == nil:
		v.Issue = "未配置房间运行环境"
	case v.Remote:
		v.Destination = "远程设备"
		if _, ok := m.workerManagementOrigin(r); !ok {
			v.Issue = "当前入口无法使用远程设备"
			break
		}
		s, err := m.memberDeviceStatus(member.Runner.Device)
		if err != nil {
			v.Issue = "原设备不可用"
			break
		}
		s = s.ForRuntime(member.Runner.Runtime)
		name := s.Name
		if name == "" {
			name = member.Runner.Host
		}
		v.Destination = fmt.Sprintf("%s · %s", name, targetKey(s.Device[:8], member.Runner.Runtime))
		if readyMemberRuntime(s) {
			v.choice = reportedChoice(s)
			target := v.choice.effective()
			if v.choice.Backend != "" {
				v.Destination += " · Claude Code · OpenCSG " + target.Model
			} else {
				v.Destination += fmt.Sprintf(" · Codex · OpenAI %s · 推理强度配置 %s", target.Model, target.Effort)
			}
		}
		v.Issue = memberDeviceIssue(s)
		if v.Issue == "" && (member.Runner.Host != s.Hello.Host || e.Selection.MemberChoice.Backend != v.choice.Backend) {
			v.Issue = "设备与原私信不符"
		}
		binding = s.PairID
	default:
		v.Destination = "内置 DSH"
		model := m.defaultRuntime.Model
		if m.defaultRuntime.ManagedModels {
			if member.ModelSelection == nil || m.config.models == nil {
				v.Issue = "缺少模型选择"
				break
			}
			target, err := m.config.models.assistantModel(*member.ModelSelection, m.defaultRuntime.profile())
			if err != nil {
				v.Issue = "所选模型不可用，请检查模型设置"
				break
			}
			model = target.materialize()
			binding = referenceDigest("", target.ID, target.executionDigest())
			v.ModelLabel = target.Name
			if member.ModelSelection.Mode == "default" {
				v.ModelLabel = "默认模型 · " + target.Name
				v.Destination += " · 跟随默认"
			}
		} else if member.ModelSelection != nil || c.Runtime.Model.ModelID != model.ModelID || c.Runtime.Model.BaseURL != model.BaseURL || c.Runtime.Model.Protocol != model.Protocol {
			v.Issue = "内置模型与原私信不符"
			break
		}
		v.Destination += " · " + model.ModelID
		if u, err := url.Parse(model.BaseURL); err == nil && u.Host != "" {
			v.Destination += " · " + u.Host
		}
		v.Issue = ""
	}
	if v.Issue == "" {
		revision := referenceDigest("", m.config.access.space.SpaceID, requestOperator(r), id, e.Name, member.Runner, member.ModelSelection, member.ModelSelectionVersion, binding, v.Destination)
		v.Source = &assistantSource{MemberIdentity: id, Revision: revision}
	}
	return v, member
}

func (e *modelExecution) assistantModel(selection modelSelection, profile dshProfile) (modelEntry, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	entry, _, err := e.resolveLocked(selection, profile)
	if err != nil {
		return modelEntry{}, err
	}
	return selection.executionEntry(entry)
}

func (m *roomManager) createAssistantRoom(r *http.Request, caller Caller, selection roomSelection, sources []assistantSource) (roomSummary, error) {
	if !m.ownsAssistantRequest(r) || caller.Kind != "human" || caller.MembershipID != "" || caller.ID != requestOperator(r) {
		return roomSummary{}, ErrIdentity
	}
	if !selection.equal(roomSelection{CreateID: selection.CreateID, Name: selection.Name}) || selection.CreateID == defaultAssistantCreateID || !safeMembershipID(selection.CreateID) {
		return roomSummary{}, ErrRequest
	}
	if !validAssistantSources(sources) {
		return roomSummary{}, invalidField("assistants", fmt.Sprintf("请选择 1 至 %d 位不同的助理。", maxMembers))
	}
	// Reuse the reserved targets even if a source has disappeared. Compare
	// the ordered request again in createPreparedRoom, including the name.
	for _, entry := range m.index.Rooms {
		if entry.CreateID == selection.CreateID {
			original := entry.creationSelection().Group
			if original == nil || !slices.Equal(original.Sources, sources) {
				return roomSummary{}, ErrConflict
			}
			selection.Group = original
			return m.createForOperator(r, caller, selection)
		}
	}
	group := &roomGroupSelection{Scheduling: schedulingSerial, Sources: sources}
	selection.Group = group
	var members []teamMember
	var hosts []string
	for i, source := range sources {
		e, err := m.workspaceRoom(source.RoomIdentity)
		if err != nil || !e.IsDirect || e.Status != "ready" {
			return roomSummary{}, conflictReason("assistants", "来源私信已不可用，未创建房间。", "请刷新助理列表。")
		}
		v, member := m.assistantChoice(r, e)
		if v.Source == nil || *v.Source != source {
			return roomSummary{}, conflictReason("assistants", fmt.Sprintf("%s：%s，未创建房间。", e.Name, v.changeReason()), "请刷新助理列表后重新确认。")
		}
		id := fmt.Sprintf("assistant-%d", i+1)
		group.Members = append(group.Members, roomMemberTarget{AgentID: id, Device: member.Runner.Device, Choice: v.choice})
		hosts = append(hosts, member.Runner.Host)
		members = append(members, teamMember{ID: id, AgentName: e.Name, Name: "助理", Instructions: groupMemberRole, ModelSelection: member.ModelSelection})
	}
	if err := m.checkCreateOperator(r, caller, selection); err != nil {
		return roomSummary{}, err
	}
	return m.createPreparedRoom(selection, func(s roomSelection) (roomIndexEntry, error) {
		e, err := m.prepareGroup(s, members)
		if err != nil {
			return e, err
		}
		for i, member := range e.Initialization.Config.Members {
			if member.Runner.Host != hosts[i] {
				return roomIndexEntry{}, conflictReason("assistants", "设备已变化，未创建房间。", "请刷新助理列表。")
			}
		}
		return e, nil
	})
}
