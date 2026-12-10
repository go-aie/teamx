package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type collaborationCoordinationRequest struct {
	QuestionOwner *MemberIdentity `json:"question_owner,omitempty"`
	Task          taskapi.TaskRef `json:"task,omitempty"`
	Target        string          `json:"target_membership,omitempty"`
	ServiceInfo
	Caller             Caller `json:"caller"`
	AssignmentID       string `json:"assignment_id"`
	OperationID        string `json:"operation_id"`
	TargetAssignmentID string `json:"target_assignment_id,omitempty"`
	TargetMembershipID string `json:"target_membership_id,omitempty"`
	Text               string `json:"text,omitempty"`
	Shared             bool   `json:"shared,omitempty"`
	TurnNumber         uint64 `json:"turn_number,omitempty"`
	ObjectRef          string `json:"object_ref,omitempty"`
	UnitRef            string `json:"unit_ref,omitempty"`
	QuestionRef        string `json:"question_ref,omitempty"`
	SourceSeq          uint64 `json:"source_seq,omitempty"`
}

// The host checks assignment membership. Room sees only immutable delivery
// facts and remains the single publisher and receipt owner.
func (m *roomManager) coordinateCollaboration(ctx context.Context, req collaborationCoordinationRequest, action string) (any, error) {
	if action == "message" && req.Target != "" && req.Caller.Kind == "human" {
		return m.collaborationSupplement(ctx, collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.RoomIdentity, ServiceEpoch: req.ServiceEpoch, Caller: req.Caller, AssignmentID: req.AssignmentID, OperationID: req.OperationID, Task: req.Task}, Text: req.Text, Target: req.Target})
	}
	m.mu.Lock()
	var err error
	if req.Caller.Kind == "human" {
		err = m.checkCollaborationHuman(req.ServiceEpoch, req.Caller)
	} else {
		err = m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller})
	}
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	var c managedRoomConfig
	if err == nil {
		c, err = m.readWorkspaceRoomConfig(entry)
	}
	if err != nil || c.Collaboration == nil {
		m.mu.Unlock()
		return nil, ErrIdentity
	}
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, ErrBusy
	}
	var a collaboration.Assignment
	for _, v := range j.Assignments {
		if v.ID == req.AssignmentID {
			a = v.Assignment
		}
	}
	if a.ID == "" {
		return nil, ErrIdentity
	}
	lead := c.Collaboration.Definition.Lead
	caller := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	human, isLead := req.Caller.Kind == "human", caller == lead
	own := caller == a.Worker
	if !human && !isLead && !own {
		return nil, ErrIdentity
	}
	if action == "message" {
		if !safeMembershipID(req.OperationID) || !handlingText(req.Text) || !safeMembershipID(req.TargetMembershipID) {
			return nil, ErrRequest
		}
		targets := []string{req.TargetMembershipID}
		if req.Shared && req.TargetMembershipID != lead.MembershipID {
			targets = append(targets, lead.MembershipID)
		}
		category := "message"
		if human {
			category = "human_update"
		}
		msg := AppendDirectedMessage{RoomIdentity: req.RoomIdentity, Caller: req.Caller, ClientMessageID: req.OperationID, Text: req.Text, Directed: RoomDirected{Targets: targets, Category: category, SourceRef: "assignment:" + a.ID, ArtifactRefs: []string{"assignment:" + req.TargetAssignmentID}}}
		if req.TargetAssignmentID == "" {
			msg.Directed.ArtifactRefs = nil
		}
		// First consult the original receipt, before current execution admission.
		state, e := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
		if e != nil {
			return nil, e
		}
		candidate := RoomMessage{Author: req.Caller.Author, AuthorMembershipID: req.Caller.MembershipID, ClientMessageID: msg.ClientMessageID, Text: msg.Text, Directed: &msg.Directed}
		if receipt, ok := state.DirectedReceipts[directedMessageKey(candidate)]; ok {
			if receipt.Digest != directedMessageDigest(candidate) {
				return nil, ErrConflict
			}
			return PostReceipt{RoomIdentity: req.RoomIdentity, Seq: receipt.Seq, ClientMessageID: msg.ClientMessageID}, nil
		}
		if a.Phase != "prepared" {
			return nil, ErrBusy
		}
		if !human && !isLead {
			admitted := svc.collaborationAdmitted(a.Worker)
			if req.TargetMembershipID == lead.MembershipID && req.TargetAssignmentID == "" {
				if run := svc.collaborationWorker(a.Worker); run != nil {
					admitted = run.CanReport()
				}
			}
			if !admitted {
				return nil, ErrBusy
			}
		}
		validTarget := req.TargetMembershipID == lead.MembershipID && req.TargetAssignmentID == ""
		for _, target := range j.Assignments {
			if target.ID == req.TargetAssignmentID && target.Worker.MembershipID == req.TargetMembershipID && target.Phase == "prepared" {
				validTarget = true
			}
		}
		if !validTarget {
			return nil, ErrIdentity
		}
		if req.TargetAssignmentID == "" {
			msg.Directed.ArtifactRefs = nil
		}
		return callRoomWrite[PostReceipt](ctx, svc.room, msg)
	}
	owner := a.Worker // Historical callers without question_owner retain worker semantics.
	if req.QuestionOwner != nil {
		owner = *req.QuestionOwner
	} else if action == "question" && isLead {
		owner = lead
	}
	if owner != a.Worker && owner != lead || !human && !isLead && owner != caller {
		return nil, ErrIdentity
	}
	if action == "question" {
		if caller != owner || !svc.collaborationAdmitted(owner) || a.Phase != "prepared" || !handlingText(req.Text) {
			return nil, ErrIdentity
		}
		if err = svc.store.initReferenceFollowups(owner); err != nil {
			return nil, err
		}
		u, err := svc.store.ensureAssignmentFollowup(owner, a.ID, req.TurnNumber)
		if err != nil {
			return nil, err
		}
		u, q, err := svc.store.prepareFollowupQuestion(owner, followupQuestionChange{followupCommand: followupCommand{ObjectRef: u.ObjectRef, UnitRef: u.Ref, Revision: u.Revision, TurnNumber: req.TurnNumber}, Text: req.Text})
		if err != nil {
			return nil, err
		}
		if owner == lead {
			return u, nil // The lead publishes its saved original question explicitly.
		}
		_, err = callRoomWrite[PostReceipt](ctx, svc.room, AppendDirectedMessage{RoomIdentity: req.RoomIdentity, Caller: agentCallerIdentity(owner), ClientMessageID: q.ClientMessageID + "-lead", Text: q.Text, Directed: RoomDirected{Targets: []string{lead.MembershipID}, Category: "attention_required", SourceRef: "assignment:" + a.ID, ArtifactRefs: []string{q.Ref, u.ObjectRef, u.Ref}}})
		return u, err
	}
	// Never impersonate the worker at the private matters API. This trusted
	// adapter loads the original owner and permits only saved question content.
	svc.store.mu.Lock()
	u, err := svc.store.loadUnitLocked(owner, req.ObjectRef, req.UnitRef)
	svc.store.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("load original collaboration question: %w", err)
	}
	if u.AssignmentID != a.ID {
		return nil, ErrIdentity
	}
	var q followupQuestion
	for _, v := range u.Questions {
		if v.Ref == req.QuestionRef {
			q = v
		}
	}
	if q.Ref == "" {
		return nil, ErrIdentity
	}
	switch action {
	case "question_read":
		return q, nil
	case "publish_question":
		if !human && !isLead {
			return nil, ErrIdentity
		}
		state, e := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
		if e != nil {
			return nil, e
		}
		if receipt, ok := state.FollowupNoticeReceipts[q.ClientMessageID]; ok {
			if receipt.Author != (Author{Kind: "agent", ID: owner.AgentID}) || receipt.MembershipID != owner.MembershipID || receipt.Digest != noticeDigest(q.Text) {
				return nil, ErrIdentity
			}
			if e = svc.store.linkSavedQuestion(owner, u.ObjectRef, u.Ref, q.Ref, receipt.Seq); e != nil {
				return nil, e
			}
			return PostReceipt{RoomIdentity: req.RoomIdentity, Seq: receipt.Seq, ClientMessageID: q.ClientMessageID}, nil
		}
		if a.Phase != "prepared" {
			return nil, ErrBusy
		}
		receipt, e := callRoomWrite[PostReceipt](ctx, svc.room, PostMessage{RoomIdentity: req.RoomIdentity, Caller: agentCallerIdentity(owner), ClientMessageID: q.ClientMessageID, Text: q.Text, FollowupNotice: true, controlledQuestion: true})
		if e != nil {
			return nil, fmt.Errorf("publish original collaboration question: %w", e)
		}
		if e = svc.store.linkSavedQuestion(owner, u.ObjectRef, u.Ref, q.Ref, receipt.Seq); e != nil {
			return nil, fmt.Errorf("link original collaboration question: %w", e)
		}
		return receipt, nil
	case "reply":
		if human && req.SourceSeq == 0 && req.Text != "" {
			for _, answer := range q.Answers {
				if answer.Message.ClientMessageID == req.OperationID && answer.Message.Author == req.Caller.Author {
					if answer.Message.Text != req.Text {
						return nil, ErrConflict
					}
					req.SourceSeq = answer.Message.Seq
				}
			}
		}
		if human && req.SourceSeq == 0 && handlingText(req.Text) && safeMembershipID(req.OperationID) {
			// The detail answer explicitly selects one original question. Use
			// the same durable publication and ordinary human reply evidence.
			published, e := m.coordinateCollaboration(ctx, req, "publish_question")
			if e != nil {
				return nil, e
			}
			questionSeq := published.(PostReceipt).Seq
			receipt, e := callRoomWrite[PostReceipt](ctx, svc.room, PostMessage{RoomIdentity: req.RoomIdentity, Caller: req.Caller, ClientMessageID: req.OperationID, Text: req.Text, ReplyTo: questionSeq, DurablePublication: false})
			if e != nil {
				return nil, e
			}
			req.SourceSeq = receipt.Seq
		}
		if !human || req.SourceSeq == 0 {
			return nil, ErrIdentity
		}
		if err = svc.syncCollaborationAnswers(ctx, owner, lead); err != nil {
			return nil, err
		}
		svc.store.mu.Lock()
		defer svc.store.mu.Unlock()
		u, err = svc.store.loadUnitLocked(owner, u.ObjectRef, u.Ref)
		if err != nil {
			return nil, err
		}
		for _, v := range u.Questions {
			if v.Ref == q.Ref {
				for _, answer := range v.Answers {
					if answer.Message.Seq == req.SourceSeq && answer.Message.Author == req.Caller.Author {
						return v, nil
					}
				}
			}
		}
		return nil, ErrIdentity // ambiguous/unrelated messages are never decisions
	}
	return nil, ErrRequest
}

func (s *Store) ensureAssignmentFollowup(id MemberIdentity, assignment string, turn uint64) (followupUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkFollowupsLocked(id, true); err != nil {
		return followupUnit{}, err
	}
	if _, err := s.runningTurnLocked(id, turn); err != nil {
		return followupUnit{}, err
	}
	ref := referenceDigest("ref_", id, "assignment", assignment)
	unit := referenceDigest("unit_", ref)
	u, err := s.loadUnitLocked(id, ref, unit)
	if !errors.Is(err, os.ErrNotExist) {
		return u, err
	}
	units, err := s.followupUnitsLocked(id, "")
	if err != nil {
		return u, err
	}
	if len(units) >= followupCapacity {
		return u, ErrCapacity
	}
	u = followupUnit{followupHeader: followupHeader{followupSchema, id}, AssignmentID: assignment, Ref: unit, ObjectRef: ref, TargetRef: ref, Revision: 1, Status: "pending", TurnNumber: turn, UpdatedAt: time.Now().UTC()}
	return u, s.saveFollowupUnitLocked(id, u)
}

// Linkage and answers remain in the original question owner's snapshot. No
// model turn or lead availability is needed to save human evidence.
func (s *Store) linkSavedQuestion(id MemberIdentity, obj, unit, ref string, seq uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.loadUnitLocked(id, obj, unit)
	if err != nil {
		return err
	}
	room, err := s.loadRoom()
	if err != nil {
		return err
	}
	for i, q := range u.Questions {
		if q.Ref == ref {
			receipt, ok := room.FollowupNoticeReceipts[q.ClientMessageID]
			if !ok || receipt.Seq != seq || receipt.Author != (Author{Kind: "agent", ID: id.AgentID}) || receipt.MembershipID != id.MembershipID || receipt.Digest != noticeDigest(q.Text) {
				return ErrIdentity
			}
			if q.Seq == seq {
				return nil
			}
			if q.Seq != 0 {
				return ErrConflict
			}
			u.Questions[i].Seq = seq
			touchFollowup(&u, u.TurnNumber)
			return s.saveFollowupUnitLocked(id, u)
		}
	}
	return ErrIdentity
}
func (s *service) syncCollaborationAnswers(ctx context.Context, worker, lead MemberIdentity) error {
	s.store.mu.Lock()
	units, err := s.store.followupUnitsLocked(worker, "")
	s.store.mu.Unlock()
	if err != nil {
		return err
	}
	for _, unit := range units {
		if unit.AssignmentID == "" {
			continue
		} // Native platform conversations keep their own synchronization owner.
		if unit.AssignmentID != "" {
			s.store.mu.Lock()
			state, e := s.store.loadRoom()
			s.store.mu.Unlock()
			if e != nil {
				return e
			}
			active := slices.ContainsFunc(state.Members, func(m MemberState) bool { return m.MembershipID == worker.MembershipID })
			if active {
				for _, q := range unit.Questions {
					if len(q.Answers) != 0 {
						continue
					}
					if worker == lead {
						continue
					}
					_, e = callRoomWrite[PostReceipt](ctx, s.room, AppendDirectedMessage{RoomIdentity: worker.RoomIdentity, Caller: agentCallerIdentity(worker), ClientMessageID: q.ClientMessageID + "-lead", Text: q.Text, Directed: RoomDirected{Targets: []string{lead.MembershipID}, Category: "attention_required", SourceRef: "assignment:" + unit.AssignmentID, ArtifactRefs: []string{q.Ref, unit.ObjectRef, unit.Ref}}})
					if e != nil {
						return e
					}
				}
			}
		}
		// Repair publication/link gaps using the original durable Room receipt.
		for _, q := range unit.Questions {
			if q.Seq != 0 {
				continue
			}
			s.store.mu.Lock()
			state, e := s.store.loadRoom()
			s.store.mu.Unlock()
			if e != nil {
				return e
			}
			if receipt, ok := state.FollowupNoticeReceipts[q.ClientMessageID]; ok {
				if e = s.store.linkSavedQuestion(worker, unit.ObjectRef, unit.Ref, q.Ref, receipt.Seq); e != nil {
					return e
				}
			}
		}
		s.store.mu.Lock()
		u, e := s.store.loadUnitLocked(worker, unit.ObjectRef, unit.Ref)
		if e != nil {
			s.store.mu.Unlock()
			return e
		}
		state, e := s.store.loadRoom()
		if e != nil {
			s.store.mu.Unlock()
			return e
		}
		changed := false
		for i, q := range u.Questions {
			if q.Seq == 0 {
				continue
			}
			for _, msg := range state.Messages {
				if validHumanEvidence(msg) && msg.ReplyTo == q.Seq {
					added, e := addFollowupAnswer(&u, i, msg, "Room 显式回复关联", u.TurnNumber)
					if e != nil {
						s.store.mu.Unlock()
						return e
					}
					changed = changed || added
				}
			}
		}
		if changed {
			e = s.store.saveFollowupUnitLocked(worker, u)
		}
		s.store.mu.Unlock()
		if e != nil {
			return e
		}
		active := slices.ContainsFunc(state.Members, func(m MemberState) bool { return m.MembershipID == worker.MembershipID })
		if !active {
			continue
		} // Late replies stay with the retired original owner.
		for _, q := range u.Questions {
			for _, answer := range q.Answers {
				targets := []string{worker.MembershipID, lead.MembershipID}
				targets = slices.Compact(targets)
				_, e = callRoomWrite[PostReceipt](ctx, s.room, AppendDirectedMessage{RoomIdentity: worker.RoomIdentity, Caller: Caller{Author: answer.Message.Author}, ClientMessageID: fmt.Sprintf("%s-answer-%d", q.Ref, answer.Message.Seq), Text: answer.Message.Text, Directed: RoomDirected{Targets: targets, Category: "human_update", SourceRef: q.Ref, ArtifactRefs: []string{fmt.Sprintf("room:%d", answer.Message.Seq)}}})
				if e != nil {
					return e
				}
			}
		}
	}
	return nil
}

func (s *service) syncAllCollaborationAnswers(ctx context.Context) error {
	if s.collaborationLead != (MemberIdentity{}) {
		if err := s.syncCollaborationAnswers(ctx, s.collaborationLead, s.collaborationLead); err != nil {
			return err
		}
	}
	for _, r := range s.collaborationExecutions() {
		if err := s.syncCollaborationAnswers(ctx, r.Worker(), r.Lead()); err != nil {
			return err
		}
	}
	return nil
}
