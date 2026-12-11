package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

type collaborationMessageTarget struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// Detect mixed shapes even when a legacy field is explicitly empty or null.
// This runs at both CLI and HTTP decoding, before the CLI can omit empty fields.
func (r *collaborationCoordinationRequest) UnmarshalJSON(data []byte) error {
	type wire collaborationCoordinationRequest
	var v wire
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for name, value := range fields {
		fields[strings.ToLower(name)] = value // Match encoding/json's field-name handling.
	}
	if _, compact := fields["target"]; compact {
		for _, name := range []string{"target_assignment_id", "target_membership_id", "target_membership"} {
			if _, mixed := fields[name]; mixed {
				return collaborationMessageTargetError(ErrRequest, "mixed_message_target", "Use target alone; do not combine it with legacy target fields.")
			}
		}
		if v.MessageTarget == nil {
			return collaborationMessageTargetError(ErrRequest, "invalid_message_target", "target must select the frozen Lead or an exact Assignment.")
		}
	}
	// question_ref alone is the compact shape. Explicit legacy fields must
	// form a complete reference, even when supplied as empty strings/null.
	if _, question := fields["question_ref"]; question {
		for _, name := range []string{"object_ref", "unit_ref", "question_owner"} {
			if _, legacy := fields[name]; legacy && (v.ObjectRef == "" || v.UnitRef == "") {
				return collaborationQuestionReferenceError(ErrRequest, "partial_question_reference", "Use question_ref alone or complete historical original references.")
			}
		}
	}
	*r = collaborationCoordinationRequest(v)
	return r.validateMessageTarget()
}

func collaborationMessageTargetError(cause error, reason, message string) error {
	return &requestDiagnostic{cause: cause, Field: "target", Reason: reason, Outcome: "not_applied", Message: message, Hint: `Use {"target":{"kind":"lead"},"text":"..."} or {"target":{"kind":"assignment","id":"EXACT_ASSIGNMENT"},"text":"..."}; read collaboration message --help. Never guess a member from a name.`}
}

func (r collaborationCoordinationRequest) validateMessageTarget() error {
	if r.MessageTarget == nil {
		return nil // Historical Agent and browser/operator contracts remain valid.
	}
	if r.TargetAssignmentID != "" || r.TargetMembershipID != "" || r.Target != "" {
		return collaborationMessageTargetError(ErrRequest, "mixed_message_target", "Use target alone; do not combine it with legacy target fields.")
	}
	t := *r.MessageTarget
	if t.Kind == "lead" && t.ID == "" || t.Kind == "assignment" && safeMembershipID(t.ID) {
		return nil
	}
	return collaborationMessageTargetError(ErrRequest, "invalid_message_target", "target must select kind=lead without an ID, or kind=assignment with an exact Assignment ID.")
}

// Resolve only an exact historical Assignment, including an archived one for
// receipt comparison. Never search by task, display name or current worker.
func collaborationMessageAssignment(j collaborationJournal, id string) (collaboration.Assignment, bool) {
	var found collaboration.Assignment
	for _, a := range j.Assignments {
		if a.ID == id {
			if found.ID != "" {
				return collaboration.Assignment{}, false
			}
			found = a.Assignment
		}
	}
	return found, found.ID != "" && found.Worker.RoomIdentity == j.RoomIdentity && safeMembershipID(found.Worker.MembershipID)
}

func (m *roomManager) coordinateCollaborationMessage(ctx context.Context, req collaborationCoordinationRequest, svc *service, j collaborationJournal, a collaboration.Assignment, lead MemberIdentity) (any, error) {
	if !safeMembershipID(req.OperationID) || !handlingText(req.Text) {
		return nil, &requestDiagnostic{cause: ErrRequest, Field: "message", Reason: "invalid_message", Outcome: "not_applied", Message: "A directed message requires a stable operation ID and nonempty bounded text.", Hint: "Use collaboration message --help; --assignment is the associated task, --id names the message."}
	}
	state, err := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
	if err != nil {
		return nil, err
	}
	candidate := RoomMessage{Author: req.Caller.Author, AuthorMembershipID: req.Caller.MembershipID, ClientMessageID: req.OperationID, Text: req.Text}
	receipt, replay := state.DirectedReceipts[directedMessageKey(candidate)]
	if t := req.MessageTarget; t != nil {
		req.TargetAssignmentID = t.ID
		if t.Kind == "lead" {
			req.TargetMembershipID = lead.MembershipID
		} else if replay && receipt.Seq > state.ClearedThrough {
			// The original directed body fixes the recipient, independent of
			// target ordering. Only the frozen Lead can be an additional copy.
			// The full digest also checks Assignment, copies and text.
			original := state.Messages[receipt.Seq-state.ClearedThrough-1]
			if original.Directed == nil || len(original.Directed.Targets) == 0 {
				return nil, ErrConflict
			}
			for _, member := range original.Directed.Targets {
				if member == lead.MembershipID && len(original.Directed.Targets) > 1 {
					continue
				}
				if req.TargetMembershipID != "" {
					return nil, ErrConflict
				}
				req.TargetMembershipID = member
			}
		} else if target, ok := collaborationMessageAssignment(j, t.ID); ok {
			// Cleared bodies can still be proven against the original receipt
			// using the saved Assignment identity; its phase is irrelevant here.
			req.TargetMembershipID = target.Worker.MembershipID
		} else {
			if replay {
				return nil, ErrConflict // No exact original facts: never reroute.
			}
			return nil, collaborationMessageTargetError(ErrIdentity, "invalid_message_target", "The target does not identify an Assignment in this collaboration.")
		}
	}
	if !safeMembershipID(req.TargetMembershipID) {
		if replay {
			return nil, ErrConflict
		}
		return nil, collaborationMessageTargetError(ErrRequest, "missing_message_target", "A directed message requires a Lead or exact Assignment target.")
	}
	targets := []string{req.TargetMembershipID}
	if req.Shared && req.TargetMembershipID != lead.MembershipID {
		targets = append(targets, lead.MembershipID)
	}
	category := "message"
	if req.Caller.Kind == "human" {
		category = "human_update"
	}
	msg := AppendDirectedMessage{RoomIdentity: req.RoomIdentity, Caller: req.Caller, ClientMessageID: req.OperationID, Text: req.Text, Directed: RoomDirected{Targets: targets, Category: category, SourceRef: "assignment:" + a.ID}}
	if req.TargetAssignmentID != "" {
		msg.Directed.ArtifactRefs = []string{"assignment:" + req.TargetAssignmentID}
	}
	candidate.Directed = &msg.Directed
	if replay {
		if receipt.Digest != directedMessageDigest(candidate) {
			return nil, ErrConflict
		}
		return PostReceipt{RoomIdentity: req.RoomIdentity, Seq: receipt.Seq, ClientMessageID: msg.ClientMessageID}, nil
	}
	if a.Phase != "prepared" {
		return nil, &requestDiagnostic{cause: ErrBusy, Field: "assignment_id", Reason: "message_assignment_inactive", Outcome: "not_applied", OperationID: req.OperationID,
			Message: "The associated Assignment is no longer prepared for new messages.",
			Hint:    fmt.Sprintf("Assignment %s (agent_id=%s membership_id=%s) has phase=%s. Stop this message attempt; do not retry unchanged or notify this worker again. The Lead/operator must use the original collaboration's existing result/control path. Historical same-ID/body message receipts remain recoverable.", a.ID, a.Worker.AgentID, a.Worker.MembershipID, a.Phase)}
	}
	caller := MemberIdentity{RoomIdentity: req.RoomIdentity, AgentID: req.Caller.ID, MembershipID: req.Caller.MembershipID}
	if req.Caller.Kind != "human" && caller != lead {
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
	if req.TargetAssignmentID != "" {
		target, ok := collaborationMessageAssignment(j, req.TargetAssignmentID)
		validTarget = ok && target.Worker.MembershipID == req.TargetMembershipID && target.Phase == "prepared"
		if ok && target.Worker.MembershipID == req.TargetMembershipID && target.Phase != "prepared" {
			return nil, &requestDiagnostic{cause: ErrIdentity, Field: "target", Reason: "message_target_inactive", Outcome: "not_applied", OperationID: req.OperationID,
				Message: "The target Assignment cannot receive a new message.",
				Hint:    fmt.Sprintf("Assignment %s (agent_id=%s membership_id=%s) has phase=%s. Stop notifying this worker; do not retry unchanged or select a replacement worker. The Lead/operator must use the original collaboration's saved result and existing control path. Historical same-ID/body message receipts remain recoverable.", target.ID, target.Worker.AgentID, target.Worker.MembershipID, target.Phase)}
		}
	}
	if !validTarget {
		return nil, collaborationMessageTargetError(ErrIdentity, "invalid_message_target", "The target does not identify an admitted recipient. An archived Assignment cannot receive a new message.")
	}
	return callRoomWrite[PostReceipt](ctx, svc.room, msg)
}
