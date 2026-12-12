package room

// publicMessage is the human conversation projection. It is deliberately
// independent of Agent delivery, History permission and current task state.
// Ordinary Rooms retain their original display, including operation events.
// In collaboration Rooms, directed bodies and operation records belong in
// details; leads publish conclusions as ordinary public messages. Pending human
// work is internal input too; only an unanswered necessary fallback and legacy
// public notices are system-visible, without introducing another member.
func (s RoomSnapshot) publicMessage(m RoomMessage) bool {
	return s.Version != collaborationRoomVersion || m.ordinary() || m.Event != nil && (m.Event.Kind == "collaboration_action_required" || m.Event.Kind == "collaboration_attention_fallback")
}

func (s RoomSnapshot) lastPublicMessage() (RoomMessage, bool) {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		if s.publicMessage(s.Messages[i]) {
			return s.Messages[i], true
		}
	}
	return RoomMessage{}, false
}
