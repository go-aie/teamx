package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

// Browser projections are human-only and contain neither runtime configuration
// nor private claim records. Native facts stay behind the selected contribution.
type collaborationUIRequest struct {
	collaborationMemberRequest
	PlatformID      string          `json:"platform_id,omitempty"`
	PlatformVersion uint64          `json:"platform_version,omitempty"`
	Root            taskapi.TaskRef `json:"root,omitempty"`
	Text            string          `json:"text,omitempty"`
	Target          string          `json:"target_membership,omitempty"`
}
type collaborationTaskView struct {
	Kind        string          `json:"kind"`
	Ref         taskapi.TaskRef `json:"ref"`
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	Acceptance  string          `json:"acceptance"`
	State       taskapi.State   `json:"state"`
	NativeState string          `json:"native_state"`
	URL         string          `json:"url,omitempty"`
}
type collaborationMessageView struct {
	Seq     uint64   `json:"seq"`
	Author  Author   `json:"author"`
	Text    string   `json:"text"`
	Targets []string `json:"target_memberships"`
	Read    bool     `json:"read"`
}
type collaborationUIView struct {
	collaborationView
	Control  collaborationControl       `json:"control"`
	Presets  []teamMemberSummary        `json:"presets"`
	Messages []collaborationMessageView `json:"messages"`
	ReadAt   time.Time                  `json:"read_at"`
}

func (m *roomManager) collaborationOptions(req collaborationUIRequest) (any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return nil, err
	}
	file, err := m.readPlatforms()
	if err != nil {
		return nil, err
	}
	accounts := []managedPlatform{}
	for _, c := range file.Platforms {
		if _, ok := m.platformCatalog.TaskSource(c.Provider); !ok {
			continue
		}
		p, e := m.publicPlatformLocked(c.Platform)
		if e != nil {
			return nil, e
		}
		accounts = append(accounts, p)
	}
	return struct {
		Accounts        []managedPlatform `json:"accounts"`
		Restricted      bool              `json:"restricted"`
		DefaultParallel int               `json:"default_parallel"`
		MaxParallel     int               `json:"max_parallel"`
	}{accounts, m.config.hostTools.restricted, collaboration.DefaultParallelWorkers, collaboration.MaxParallelWorkers}, nil
}

func (m *roomManager) collaborationPreview(ctx context.Context, req collaborationUIRequest) (any, error) {
	m.mu.Lock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	source, ok := m.platformCatalog.TaskSource(req.Root.Provider)
	m.mu.Unlock()
	if !ok {
		return nil, taskapi.ErrUnsupported
	}
	var observation taskapi.Observation
	_, err := m.readQueryAccount(ctx, req.Root.Provider, platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: ServiceInfo{RoomIdentity: req.RoomIdentity, ServiceEpoch: req.ServiceEpoch}, Caller: req.Caller}, PlatformID: req.PlatformID, PlatformVersion: req.PlatformVersion}, false, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
		facts, e := source.Facts(a, req.Root)
		if e != nil {
			return e
		}
		observation, e = facts.ReadScope(ctx, taskapi.Scope{Root: req.Root, Limit: collaboration.MaxTasks})
		return e
	})
	if err != nil {
		return nil, err
	}
	if observation.Root != req.Root || observation.Truncated || observation.ObservedAt.IsZero() || len(observation.Tasks) == 0 {
		return nil, ErrCapacity
	}
	tasks := []collaborationTaskView{}
	for _, t := range observation.Tasks {
		link := ""
		if source.TaskURL != nil {
			link = source.TaskURL(t.Ref)
		}
		tasks = append(tasks, collaborationTaskView{t.Kind, t.Ref, t.Title, t.Body, t.Acceptance, t.State, t.NativeState, link})
	}
	return struct {
		Tasks      []collaborationTaskView `json:"tasks"`
		ObservedAt time.Time               `json:"observed_at"`
	}{tasks, observation.ObservedAt}, nil
}

func (m *roomManager) collaborationProjection(req collaborationUIRequest) (collaborationUIView, error) {
	base, err := m.readCollaboration(req.collaborationMemberRequest)
	if err != nil {
		return collaborationUIView{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v := collaborationUIView{collaborationView: base, Messages: []collaborationMessageView{}, ReadAt: time.Now().UTC()}
	v.Control, err = m.loadCollaborationControl(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	var c managedRoomConfig
	if err = readSnapshot(filepath.Join(m.roomDir(req.RoomID), "room-config.json"), &c, maxPrivateFileBytes); err != nil {
		return v, err
	}
	for _, p := range c.Collaboration.WorkerPresets {
		v.Presets = append(v.Presets, teamMemberSummary{ID: p.AgentID, Name: p.Name})
	}
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	if err != nil {
		return v, err
	}
	state, err := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
	if err != nil {
		return v, err
	}
	if req.AssignmentID != "" {
		var selected *collaboration.Assignment
		for i := range base.Assignments {
			if base.Assignments[i].ID == req.AssignmentID {
				selected = &base.Assignments[i]
			}
		}
		if selected == nil {
			return v, ErrIdentity
		}
		// The original Room Seq and current input owner's acknowledgement are the
		// only read status. A delivery never asserts business task completion.
		for _, msg := range state.Messages {
			if msg.Directed == nil || msg.Directed.SourceRef != "assignment:"+selected.ID {
				continue
			}
			read := true
			for _, target := range msg.Directed.Targets {
				through := uint64(0)
				for _, member := range state.Members {
					if member.MembershipID == target {
						through = member.ReadThrough
					}
				}
				for _, original := range j.Assignments {
					if original.Worker.MembershipID == target && original.RetiredMember != nil {
						through = original.RetiredMember.ReadThrough
					}
				}
				if through < msg.Seq {
					read = false
				}
			}
			text := msg.Text
			if msg.Directed.Category == "assignment_ready" {
				text = "已向执行者交付本任务的要求、执行范围与版本依据。"
			}
			v.Messages = append(v.Messages, collaborationMessageView{msg.Seq, msg.Author, text, slices.Clone(msg.Directed.Targets), read})
		}
		if len(v.Messages) > 100 {
			v.Messages = v.Messages[len(v.Messages)-100:]
		}
	}
	// Control receipts carry stable intents but aren't needed in the inspector.
	v.Control.Receipts = nil
	return v, nil
}

func (m *roomManager) collaborationSupplement(ctx context.Context, req collaborationUIRequest) (PostReceipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(req.ServiceEpoch, req.Caller); err != nil {
		return PostReceipt{}, err
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil || !entry.Selection.Collaboration {
		return PostReceipt{}, ErrIdentity
	}
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	if err != nil {
		return PostReceipt{}, err
	}
	var selected *collaborationMemberRecord
	for i := range j.Assignments {
		if j.Assignments[i].ID == req.AssignmentID {
			selected = &j.Assignments[i]
		}
	}
	if selected == nil {
		return PostReceipt{}, ErrIdentity
	}
	msg := AppendDirectedMessage{RoomIdentity: req.RoomIdentity, Caller: req.Caller, ClientMessageID: req.OperationID, Text: req.Text, Directed: RoomDirected{Targets: []string{req.Target}, Category: "human_update", SourceRef: "assignment:" + selected.ID}}
	state, err := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
	if err != nil {
		return PostReceipt{}, err
	}
	candidate := RoomMessage{Author: req.Caller.Author, ClientMessageID: req.OperationID, Text: req.Text, Directed: &msg.Directed}
	if receipt, ok := state.DirectedReceipts[directedMessageKey(candidate)]; ok {
		if receipt.Digest != directedMessageDigest(candidate) {
			return PostReceipt{}, ErrConflict
		}
		return PostReceipt{RoomIdentity: req.RoomIdentity, Seq: receipt.Seq, ClientMessageID: req.OperationID}, nil
	}
	var c managedRoomConfig
	if err = readSnapshot(filepath.Join(m.roomDir(req.RoomID), "room-config.json"), &c, maxPrivateFileBytes); err != nil {
		return PostReceipt{}, err
	}
	if req.Target != c.Collaboration.Definition.Lead.MembershipID {
		if req.Target != selected.Worker.MembershipID {
			return PostReceipt{}, ErrIdentity
		}
		run, e := m.loadCollaborationExecution(req.RoomIdentity, selected.ID)
		if selected.Phase != "prepared" || e != nil || run.Terminal() {
			if e != nil && !errors.Is(e, os.ErrNotExist) {
				return PostReceipt{}, e
			}
			return PostReceipt{}, ErrConflict
		}
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	if svc == nil || svc.closing.Load() || m.roomBusyLocked(req.RoomIdentity) {
		return PostReceipt{}, ErrBusy
	}
	return svc.room.Call[PostReceipt](ctx, msg)
}
