package room

import (
	"errors"
	"os"
	"slices"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/localtasks"
)

func collaborationQuestionReferenceError(cause error, reason, message string) error {
	return &requestDiagnostic{cause: cause, Field: "question_ref", Reason: reason, Outcome: "not_applied", Message: message, Hint: `Use {"question_ref":"SAVED_QUESTION"} with its exact --assignment; read collaboration question_read --help or publish_question --help. Historical input requires both original object_ref and unit_ref, plus question_owner for a Lead-owned question. Do not guess refs or create a replacement question.`}
}

func (r collaborationCoordinationRequest) validateQuestionReference() error {
	if !validOpaqueRef(r.QuestionRef, "question_") {
		return collaborationQuestionReferenceError(ErrRequest, "invalid_question_ref", "Provide the exact saved question_ref.")
	}
	if (r.ObjectRef != "" || r.UnitRef != "" || r.QuestionOwner != nil) && (r.ObjectRef == "" || r.UnitRef == "") {
		return collaborationQuestionReferenceError(ErrRequest, "partial_question_reference", "Use question_ref alone or the complete historical original references; partial owner/object/unit inputs are not supported.")
	}
	return nil
}

// Only the two original Assignment owners are candidates. Read saved units
// directly: the public question projection intentionally omits unpublished asks.
// This lookup neither initializes followups nor creates a missing unit.
func (s *Store) resolveCollaborationQuestion(a collaboration.Assignment, lead MemberIdentity, ref string) (MemberIdentity, followupUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var owner MemberIdentity
	var unit followupUnit
	for _, candidate := range []MemberIdentity{a.Worker, lead} {
		if candidate == owner { // A repeated identity is not a second match.
			continue
		}
		u, err := s.assignmentQuestionsLocked(candidate, a.ID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return MemberIdentity{}, followupUnit{}, err
		}
		for _, q := range u.Questions {
			if q.Ref != ref {
				continue
			}
			if owner != (MemberIdentity{}) {
				return MemberIdentity{}, followupUnit{}, collaborationQuestionReferenceError(ErrIdentity, "ambiguous_question_ref", "The saved question reference is not unique in this Assignment.")
			}
			owner, unit = candidate, u
		}
	}
	if owner == (MemberIdentity{}) {
		return owner, unit, collaborationQuestionReferenceError(ErrIdentity, "unresolved_question_ref", "No accessible original question matches this Assignment and reference.")
	}
	return owner, unit, nil
}

// Question identity already includes owner, Assignment unit and complete text.
// Reuse that saved fact before requiring a new running turn. No operation index
// or second question receipt is introduced for cross-Session recovery.
func (s *Store) savedCollaborationQuestion(owner MemberIdentity, assignment, text string) (followupUnit, followupQuestion, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.assignmentQuestionsLocked(owner, assignment)
	if errors.Is(err, os.ErrNotExist) {
		return followupUnit{}, followupQuestion{}, false, nil
	}
	if err != nil {
		return u, followupQuestion{}, false, err
	}
	ref := questionReference(u, followupQuestion{TargetRef: u.TargetRef, Text: text})
	for _, q := range u.Questions {
		if q.Ref == ref {
			return u, q, true, nil
		}
	}
	return u, followupQuestion{}, false, nil
}

func (s *Store) assignmentQuestionsLocked(owner MemberIdentity, assignment string) (followupUnit, error) {
	obj := referenceDigest("ref_", owner, "assignment", assignment)
	u, err := s.loadUnitLocked(owner, obj, referenceDigest("unit_", obj))
	if err == nil && u.AssignmentID != assignment {
		return u, ErrIdentity
	}
	return u, err
}

// A Lead can ask independently of the worker. Check both original owners,
// including saved questions not yet published. Progress only shows public asks.
func (s *Store) checkIntegrationAcceptance(e collaboration.Execution, lead MemberIdentity, req collaborationExecutionRequest) error {
	a := e.Assignment
	if a.Task.Provider != "builtin" || a.Task.NativeID != localtasks.IntegrationID ||
		(req.Acceptance.Decision != "ready_for_review" && req.Acceptance.Decision != "accepted") ||
		slices.ContainsFunc(e.Acceptances, func(v collaboration.Acceptance) bool { return v.ID == req.OperationID }) {
		return nil // The runner compares original receipts, including conflicting retries.
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, owner := range []MemberIdentity{a.Worker, lead} {
		u, err := s.assignmentQuestionsLocked(owner, a.ID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, q := range u.Questions {
			if len(q.Answers) != 0 {
				continue
			}
			hint := "Wait for the user's written answer to " + q.Ref + ", then verify this candidate against the decision. Merge authorization does not answer the question."
			if q.Seq == 0 {
				hint = "The Lead must publish the saved original question before the user can answer."
				if req.Caller.Kind == "agent" {
					hint = "Use collaboration publish_question --assignment " + a.ID + " with the original question_ref " + q.Ref + " and wait for the user's answer."
				}
			}
			return &requestDiagnostic{cause: ErrConflict, Field: "question_ref", Reason: "answer_pending", Outcome: "not_applied",
				Message: "No acceptance saved. An integration decision is still pending.", Hint: hint, OperationID: req.OperationID}
		}
	}
	return nil
}

// A user may answer during the turn that asked the question. Saving or
// forwarding that reply does not mean the integration worker has read it.
func (s *Store) checkIntegrationAnswers(worker MemberIdentity, assignment string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.assignmentQuestionsLocked(worker, assignment)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(u.Questions) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	state, err := s.loadRoom()
	if err != nil {
		return err
	}
	for _, member := range state.Members {
		if member.MembershipID == worker.MembershipID && member.AgentID == worker.AgentID {
			return state.checkQuestionAnswers(u.Questions, member.ReadThrough)
		}
	}
	return ErrIdentity
}

func (state RoomSnapshot) checkQuestionAnswers(questions []followupQuestion, through uint64) error {
	for _, q := range questions {
		if len(q.Answers) == 0 {
			return &requestDiagnostic{cause: ErrConflict, Field: "question_ref", Reason: "answer_pending", Outcome: "not_applied",
				Message: "No delivery saved. Your integration question " + q.Ref + " is awaiting a user answer.",
				Hint:    "End this turn. Resume from the directed reply and verify the chosen result before submitting."}
		}
		for _, answer := range q.Answers {
			key := directedMessageKey(RoomMessage{Author: answer.Message.Author, ClientMessageID: q.answerMessageID(answer)})
			if receipt, ok := state.DirectedReceipts[key]; !ok || receipt.Seq > through {
				return &requestDiagnostic{cause: ErrConflict, Field: "question_ref", Reason: "answer_unread", Outcome: "not_applied",
					Message: "No delivery saved. The user answered " + q.Ref + " but the directed reply has not been read.",
					Hint:    "Read the directed reply through the Room input stream when offered, then apply the decision and verify the result before submitting."}
			}
		}
	}
	return nil
}
