package room

import (
	"errors"
	"os"

	"github.com/go-aie/teamx/internal/app/collaboration"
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
		obj := referenceDigest("ref_", candidate, "assignment", a.ID)
		u, err := s.loadUnitLocked(candidate, obj, referenceDigest("unit_", obj))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return MemberIdentity{}, followupUnit{}, err
		}
		if u.AssignmentID != a.ID {
			return MemberIdentity{}, followupUnit{}, ErrIdentity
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
	obj := referenceDigest("ref_", owner, "assignment", assignment)
	u, err := s.loadUnitLocked(owner, obj, referenceDigest("unit_", obj))
	if errors.Is(err, os.ErrNotExist) {
		return followupUnit{}, followupQuestion{}, false, nil
	}
	if err != nil {
		return u, followupQuestion{}, false, err
	}
	if u.AssignmentID != assignment {
		return u, followupQuestion{}, false, ErrIdentity
	}
	ref := questionReference(u, followupQuestion{TargetRef: u.TargetRef, Text: text})
	for _, q := range u.Questions {
		if q.Ref == ref {
			return u, q, true, nil
		}
	}
	return u, followupQuestion{}, false, nil
}
