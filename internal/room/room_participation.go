package room

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Only newly created collaboration Rooms use these versions. Agent checkpoints
// and ordinary Room/config versions retain their existing formats.
const collaborationRoomVersion = 2
const collaborationConfigVersion = 3

// New strategy metadata has an outer discriminator old builds already reject.
// No production creation path emits this format before full launch admission.
const legacyCodeCollaborationConfigVersion = 4
const leadFinishConfigVersion = 5
const codeCollaborationConfigVersion = 6

func isCodeCollaborationConfig(v int) bool {
	return v == legacyCodeCollaborationConfigVersion || v == leadFinishConfigVersion || v == codeCollaborationConfigVersion
}

func isCollaborationConfig(v int) bool {
	return v == collaborationConfigVersion || isCodeCollaborationConfig(v)
}

type Participation string

const (
	ParticipationConversation Participation = "conversation"
	ParticipationLead         Participation = "lead"
	ParticipationWorker       Participation = "worker"
)

func (s RoomSnapshot) validateRoomHeader() error {
	if err := validateHeader(formatVersion, s.RoomIdentity); err != nil {
		return err
	}
	return s.validateParticipation()
}

func (s RoomSnapshot) validateParticipation() error {
	if s.Version != formatVersion && s.Version != collaborationRoomVersion {
		return ErrVersion
	}
	leads := 0
	for _, m := range s.Members {
		if s.Version == formatVersion {
			if m.Participation != "" && m.Participation != ParticipationConversation {
				return ErrVersion
			}
		} else {
			switch m.Participation {
			case ParticipationLead:
				leads++
			case ParticipationWorker:
			default:
				return ErrInvalid
			}
		}
	}
	if s.Version == collaborationRoomVersion && (s.IsDirect || leads != 1 || s.InputLog == nil) {
		return fmt.Errorf("%w: collaboration requires a native input log and exactly one lead", ErrInvalid)
	}
	return nil
}

func (s RoomSnapshot) participation(id MemberIdentity) Participation {
	for _, m := range s.Members {
		if m.AgentID == id.AgentID && m.MembershipID == id.MembershipID {
			return m.Participation
		}
	}
	return ParticipationConversation
}

func (s RoomSnapshot) deliverable(m RoomMessage, id MemberIdentity) bool {
	for _, member := range s.Members {
		if member.AgentID == id.AgentID && member.MembershipID == id.MembershipID {
			return m.Seq > member.JoinedAfter && roomDeliverable(m, id, member.Participation)
		}
	}
	return false
}

// A single explicit classification is shared by delivery, hints, materials and
// reminders. An absent Event alone does not make a directed body public chat.
func (m RoomMessage) ordinary() bool {
	return (m.Type == "" || m.Type == "message") && m.Event == nil && m.Directed == nil
}

// Persisted participation cannot be changed by a state-only save or a format
// downgrade. Later managed retirement may remove an identity, never reclassify it.
func (s *Store) checkParticipationCommit(next RoomSnapshot) error {
	var old RoomSnapshot
	err := readSnapshot(filepath.Join(s.dir, "room.json"), &old, maxRoomFileBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return checkRoomParticipationCommit(old, next)
}

func checkRoomParticipationCommit(old, next RoomSnapshot) error {
	if old.Version != next.Version && (old.Version == collaborationRoomVersion || next.Version == collaborationRoomVersion) {
		return ErrVersion
	}
	for _, before := range old.Members {
		for _, after := range next.Members {
			if before.MembershipID == after.MembershipID && (before.JoinedAfter != after.JoinedAfter || old.Version == collaborationRoomVersion && (before.AgentID != after.AgentID || before.Participation != after.Participation)) {
				return ErrConflict
			}
		}
	}
	for key, receipt := range old.DirectedReceipts {
		if next.DirectedReceipts[key] != receipt {
			return ErrConflict
		}
	}
	return nil
}
