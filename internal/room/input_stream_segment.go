package room

import (
	"fmt"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/inputstream"
)

// Room owns the last verified prefix. A new Call cannot choose its offset or
// replace an unfinished message with another entry, even after a restart.
func (p roomReadProof) checkSegment(a inputstream.ReadAttempt) error {
	part := a.Segment
	if part == nil {
		if p.Segment != nil {
			return ErrConflict
		}
		return nil
	}
	if len(a.Entries) != 1 || !validRoomSegment(part) || part.Partial() && !a.HasMore {
		return ErrConflict
	}
	if p.Segment == nil {
		if part.Number != 1 {
			return ErrConflict
		}
		return nil
	}
	prev := p.Segment
	if a.From != p.From || a.Snapshot.Through != p.Snapshot || a.Entries[0].Seq != p.Entries[0] ||
		part.Previous != p.Confirmation.ReadReceipt || part.Start != prev.End || part.Number != prev.Number+1 ||
		part.Size != prev.Size || part.Digest != prev.Digest {
		return ErrConflict
	}
	return nil
}

func validRoomSegment(p *inputstream.TextSegment) bool {
	return p.Number > 0 && p.Start >= 0 && p.Start < p.End && p.End <= p.Size && p.Size <= maxTextBytes &&
		len(p.Digest) == 64 && (p.Number == 1) == (p.Start == 0) && (p.Number == 1) == (p.Previous == "") &&
		(p.Number != 1 || p.Partial())
}

func oversizedRoomMessage(seq uint64, budget int) error {
	return &requestDiagnostic{cause: ErrCapacity, Reason: "room_message_too_large", Outcome: "not_applied",
		Message: fmt.Sprintf("Room #%d cannot be delivered within the %d-byte tool result budget on this path. It remains unread. Stop affected work until this message can be delivered in full.", seq, budget)}
}

// The same Session must contain the earlier pieces. Never release work on
// a suffix alone after a replacement Session or a changed text projection.
func (s *inputSession) segmentDigest(text string) string {
	return inputstream.Ref("", s.execution.Generation, text)
}

func (s *inputSession) fitRoomSegment(content inputPageContent, total, budget int, prior roomReadProof) (*inputstream.TextSegment, error) {
	entry := content.roomEntries[0]
	text := entry.Text
	// A remote in-work update has one supplemental Call and no second
	// receive step. Reject before handing off an unconfirmable prefix.
	if s.roomThrough > s.startSeq || len(text) > maxTextBytes || !utf8.ValidString(text) {
		return nil, oversizedRoomMessage(entry.Seq, budget)
	}
	part := &inputstream.TextSegment{Number: 1, Size: len(text), Digest: s.segmentDigest(text)}
	if prev := prior.Segment; prev != nil {
		if prior.Entries[0] != entry.Seq || prev.Digest != part.Digest || prev.Size != part.Size {
			return nil, &requestDiagnostic{cause: ErrCapacity, Reason: "room_segment_unavailable", Outcome: "not_applied",
				Message: fmt.Sprintf("Room #%d remains unread. Restore the original Session and message before continuing.", entry.Seq)}
		}
		part.Number, part.Start, part.Previous = prev.Number+1, prev.End, prior.Confirmation.ReadReceipt
	}
	content.roomEntries = []agentRoomMessage{entry}
	// Measure real JSON, including required escapes and the final marker.
	// Try the entire suffix first: the final page may have shorter metadata.
	suffix := []rune(text[part.Start:])
	n, err := s.fittingPrefix(len(suffix), budget, func(n int) inputPageContent {
		final := n == len(suffix)
		content.part = &roomTextPart{Number: part.Number, Final: final}
		content.remaining = total
		if final {
			content.remaining--
		}
		content.roomEntries[0].Text = string(suffix[:n])
		return content
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, oversizedRoomMessage(entry.Seq, budget)
	}
	part.End = part.Start + len(string(suffix[:n]))
	return part, nil
}
