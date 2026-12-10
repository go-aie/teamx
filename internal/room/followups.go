package room

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
)

// The current business schema owns all persisted reference followups.
const followupSchema = 2
const followupBytes int64 = 128 << 10
const followupCapacity = 10000

type followupHeader struct {
	Version int `json:"version"`
	MemberIdentity
}

type storedTarget struct {
	followupHeader
	Ref       string                  `json:"ref"`
	ObjectRef string                  `json:"object_ref"`
	Target    platform.TargetIdentity `json:"target"`
}

// A committed association owns its immutable source identity and resolution
// evidence. The input store independently owns original content and its retention.
type followupEvent struct {
	Location *inputstream.Location `json:"input_location,omitempty"`
	followupHeader
	Seq         uint64                     `json:"seq"`
	DeliveryID  string                     `json:"delivery_id"`
	SourceRef   string                     `json:"source_ref"`
	Source      platform.SourceRef         `json:"source"`
	ObjectRef   string                     `json:"object_ref,omitempty"`
	TargetRef   string                     `json:"target_ref,omitempty"`
	Access      platform.AccessContext     `json:"access"`
	Resolution  platform.TargetResolution  `json:"resolution"`
	LastAttempt *followupResolutionAttempt `json:"last_attempt,omitempty"`
	Revision    uint64                     `json:"revision"`
	ContextOnly bool                       `json:"context_only,omitempty"`
}

type followupResolutionAttempt struct {
	Resolution platform.TargetResolution `json:"resolution"`
	Access     platform.AccessContext    `json:"access"`
}

type followupUnit struct {
	AssignmentID string `json:"assignment_id,omitempty"`
	followupHeader
	Ref          string                `json:"unit_ref"`
	ObjectRef    string                `json:"object_ref"`
	TargetRef    string                `json:"target_ref"`
	Revision     uint64                `json:"revision"`
	Status       string                `json:"status"`
	Summary      string                `json:"summary,omitempty"`
	Next         string                `json:"next,omitempty"`
	Evidence     string                `json:"evidence,omitempty"`
	TurnNumber   uint64                `json:"turn_number"`
	UpdatedAt    time.Time             `json:"updated_at"`
	Questions    []followupQuestion    `json:"questions,omitempty"`
	Instructions []followupInstruction `json:"instructions,omitempty"`
	Actions      []referenceAction     `json:"actions,omitempty"`
}

func referenceDigest(prefix string, parts ...any) string {
	b, _ := json.Marshal(parts)
	h := sha256.Sum256(b)
	return prefix + hex.EncodeToString(h[:])
}

func targetReference(id MemberIdentity, target platform.TargetIdentity) string {
	key, _ := target.Key()
	return referenceDigest("ref_", id, key)
}

func objectIdentity(t platform.TargetIdentity) platform.TargetIdentity {
	t.Discussion, t.Message = platform.ExternalID{}, platform.ExternalID{}
	return t
}

func sameNativeTarget(a, b platform.TargetIdentity) bool {
	x, err := a.Key()
	y, other := b.Key()
	return err == nil && other == nil && x == y
}

func validOpaqueRef(ref, prefix string) bool {
	if !strings.HasPrefix(ref, prefix) {
		return false
	}
	b, err := hex.DecodeString(strings.TrimPrefix(ref, prefix))
	return err == nil && len(b) == sha256.Size && ref == strings.ToLower(ref)
}

func (s *Store) followupRoot(id MemberIdentity) string {
	return filepath.Join(s.dir, "agents", id.MembershipID, "followups")
}

func (s *Store) followupSchemaExistsLocked(id MemberIdentity) (bool, error) {
	if _, _, err := s.memberPath(id, "agent.json", false); err != nil {
		return false, err
	}
	var h followupHeader
	err := readSnapshot(filepath.Join(s.followupRoot(id), "schema.json"), &h, followupBytes)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if h.Version != followupSchema || h.MemberIdentity != id {
		return false, ErrVersion
	}
	return true, nil
}

// Initialize the current schema only on an empty followup directory.
func (s *Store) initReferenceFollowups(id MemberIdentity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.memberPath(id, "agent.json", true); err != nil {
		return err
	}
	enabled, err := s.followupSchemaExistsLocked(id)
	if err != nil || enabled {
		return err
	}
	if err := checkEmptyFollowupRoot(s.followupRoot(id)); err != nil {
		return err
	}
	return s.save(filepath.Join(s.followupRoot(id), "schema.json"), followupHeader{followupSchema, id}, followupBytes)
}

func (s *Store) checkFollowupsLocked(id MemberIdentity, writing bool) error {
	if _, _, err := s.memberPath(id, "agent.json", writing); err != nil {
		return err
	}
	enabled, err := s.followupSchemaExistsLocked(id)
	if err != nil {
		return err
	}
	if !enabled {
		return ErrVersion
	}
	return nil
}

func (s *Store) targetPath(id MemberIdentity, objectRef, ref string) string {
	return filepath.Join(s.followupRoot(id), "objects", objectRef, "targets", ref+".json")
}

func (s *Store) unitPath(id MemberIdentity, objectRef, ref string) string {
	return filepath.Join(s.followupRoot(id), "objects", objectRef, "units", ref+".json")
}

func (s *Store) saveFollowupUnitLocked(id MemberIdentity, u followupUnit) error {
	u.Actions = append([]referenceAction(nil), u.Actions...)
	kept := u.Actions[:0]
	for _, a := range u.Actions {
		if !a.Ledger {
			kept = append(kept, a)
		}
	}
	u.Actions = kept
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	if int64(len(b)+1) > followupBytes {
		return ErrCapacity
	}
	return s.save(s.unitPath(id, u.ObjectRef, u.Ref), u, followupBytes)
}

func (s *Store) saveTargetLocked(id MemberIdentity, t platform.TargetIdentity) (storedTarget, error) {
	if !t.Valid() {
		return storedTarget{}, platform.ErrReference
	}
	r := storedTarget{followupHeader{followupSchema, id}, targetReference(id, t), targetReference(id, objectIdentity(t)), t}
	var old storedTarget
	path := s.targetPath(id, r.ObjectRef, r.Ref)
	err := readSnapshot(path, &old, followupBytes)
	if err == nil {
		if old.followupHeader != r.followupHeader || old.Ref != r.Ref || old.ObjectRef != r.ObjectRef || !sameNativeTarget(old.Target, r.Target) {
			return r, ErrInvalid
		}
		return old, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return r, err
	}
	files, err := followupFiles(filepath.Join(s.followupRoot(id), "objects"), "targets")
	if err != nil {
		return r, err
	}
	if len(files) >= 4*followupCapacity {
		return r, ErrCapacity
	}
	return r, s.save(path, r, followupBytes)
}

func (s *Store) loadTargetLocked(id MemberIdentity, objectRef, ref string) (storedTarget, error) {
	var r storedTarget
	if !validOpaqueRef(objectRef, "ref_") || !validOpaqueRef(ref, "ref_") {
		return r, ErrRequest
	}
	if err := readSnapshot(s.targetPath(id, objectRef, ref), &r, followupBytes); err != nil {
		return r, err
	}
	if r.Version != followupSchema || r.MemberIdentity != id || !r.Target.Valid() || r.Ref != ref || r.ObjectRef != objectRef ||
		targetReference(id, r.Target) != ref || targetReference(id, objectIdentity(r.Target)) != objectRef {
		return r, ErrInvalid
	}
	return r, nil
}

func (s *Store) loadUnitLocked(id MemberIdentity, objectRef, ref string) (followupUnit, error) {
	return newFollowupRead(s, id).unit(objectRef, ref)
}

func (r *followupRead) unit(objectRef, ref string) (followupUnit, error) {
	s, id := r.store, r.id
	key := [2]string{objectRef, ref}
	if u, ok := r.units[key]; ok {
		return u, nil
	}
	var u followupUnit
	if !validOpaqueRef(objectRef, "ref_") {
		return u, invalidField("object_ref", "required stable ref_ reference")
	}
	if !validOpaqueRef(ref, "unit_") {
		return u, invalidField("unit_ref", "required stable unit_ reference")
	}
	if err := readSnapshot(s.unitPath(id, objectRef, ref), &u, followupBytes); err != nil {
		return u, err
	}
	if u.Version != followupSchema || u.MemberIdentity != id || u.ObjectRef != objectRef || u.Ref != ref ||
		u.Ref != referenceDigest("unit_", u.TargetRef) || u.Revision == 0 || u.TurnNumber == 0 || !validFollowupStatus(u.Status) || u.UpdatedAt.IsZero() {
		return u, ErrInvalid
	}
	if u.AssignmentID != "" {
		expected := referenceDigest("ref_", id, "assignment", u.AssignmentID)
		if !safeMembershipID(u.AssignmentID) || u.TargetRef != expected || u.ObjectRef != expected || len(u.Actions) != 0 || len(u.Instructions) != 0 {
			return u, ErrInvalid
		}
		return u, s.validateFollowupConversationLocked(id, u)
	}
	t, err := s.loadTargetLocked(id, objectRef, u.TargetRef)
	if err != nil {
		return u, err
	}
	if t.Target.Message.Valid() {
		return u, ErrInvalid // no semantic subtask or per-message followup units
	}
	if err := s.validateFollowupConversationLocked(id, u); err != nil {
		return u, err
	}
	if err := validateReferenceActions(u, t.Target); err != nil {
		return u, err
	}
	if err := r.projectActions(&u); err != nil {
		return u, err
	}
	r.units[key] = u
	return u, nil
}

func (s *Store) ensureUnitLocked(id MemberIdentity, target storedTarget, turn uint64) (followupUnit, error) {
	ref := referenceDigest("unit_", target.Ref)
	u, err := s.loadUnitLocked(id, target.ObjectRef, ref)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return u, err
	}
	files, err := followupFiles(filepath.Join(s.followupRoot(id), "objects"), "units")
	if err != nil {
		return u, err
	}
	if len(files) >= followupCapacity {
		return u, ErrCapacity
	}
	u = followupUnit{followupHeader: followupHeader{followupSchema, id}, Ref: ref, ObjectRef: target.ObjectRef, TargetRef: target.Ref,
		Revision: 1, Status: "pending", TurnNumber: turn, UpdatedAt: time.Now().UTC()}
	return u, s.saveFollowupUnitLocked(id, u)
}

func (s *Store) eventPath(id MemberIdentity, seq uint64) string {
	return filepath.Join(s.followupRoot(id), "events", inboxEntryName(seq))
}

func (s *Store) loadFollowupEventLocked(e InboxEntry) (followupEvent, error) {
	var r followupEvent
	if e.payloadType() != InboxPlatformNotification {
		return r, ErrRequest
	}
	r, err := readFollowupEventSnapshot(s.inputEventPath(e))
	if err != nil {
		return r, err
	}
	return s.validateFollowupEventLocked(e, r, s.inboxContextOnly(e))
}

// Business reads do not reopen the original Inbox entry. Source identity was
// checked against that entry before committing the association.
func (s *Store) followupEventAtLocked(id MemberIdentity, seq uint64) (followupEvent, error) {
	return newFollowupRead(s, id).event(seq)
}

func (read *followupRead) event(seq uint64) (followupEvent, error) {
	s, id := read.store, read.id
	var r followupEvent
	if seq == 0 {
		return r, ErrRequest
	}
	r, err := readFollowupEventSnapshot(s.eventPath(id, seq))
	if err != nil {
		return r, err
	}
	if r.Seq != seq || r.Location != nil {
		return r, ErrInvalid
	}
	return read.validateRecord(r)
}

// Use the retained input at association creation/update and explicit content
// reads. Its receipt is never a dependency of saved business facts.
func (s *Store) validateFollowupEventLocked(e InboxEntry, r followupEvent, contextOnly bool) (followupEvent, error) {
	if r.MemberIdentity != e.MemberIdentity || r.Seq != e.Seq || r.DeliveryID != e.Item.DeliveryID ||
		r.Source != e.Item.Source || r.SourceRef != inputSourceRef(e) || !reflect.DeepEqual(r.Location, e.Location) || r.ContextOnly && !contextOnly {
		return r, ErrInvalid
	}
	// Retained input can establish context-only classification for an older
	// association. Reclamation persists it before dropping the original input.
	checked := r
	checked.ContextOnly = contextOnly
	_, err := s.validateFollowupRecordLocked(e.MemberIdentity, checked)
	return r, err
}

func (s *Store) validateFollowupRecordLocked(id MemberIdentity, r followupEvent) (followupEvent, error) {
	return newFollowupRead(s, id).validateRecord(r)
}

func (read *followupRead) validateRecord(r followupEvent) (followupEvent, error) {
	s, id := read.store, read.id
	if r.Version != followupSchema || r.MemberIdentity != id || validateMemberHeader(formatVersion, id) != nil ||
		r.Seq == 0 || r.Revision == 0 || !validText(r.DeliveryID) || !validIntegrationSource(r.Source) || !validOpaqueRef(r.SourceRef, "src_") {
		return r, ErrInvalid
	}
	if r.Location != nil {
		if r.Location.Seq != r.Seq {
			return r, ErrInvalid
		}
		private := inputstream.PrivatePartitionRef(inputMember(id), r.Source.Provider)
		shared := inputstream.SharedPartitionRef(sharedInboxIdentity(id.RoomIdentity), r.Source.Provider)
		if r.Location.Partition != private && r.Location.Partition != shared {
			return r, ErrIdentity
		}
	}
	// Resolution validators consume source identity only, never original text.
	e := InboxEntry{MemberIdentity: id, Seq: r.Seq, Location: r.Location}
	e.Item.Source, e.Item.DeliveryID = r.Source, r.DeliveryID
	if r.Location == nil && r.SourceRef != inputSourceRef(e) {
		return r, ErrInvalid
	}
	if err := s.validateFollowupResolution(e, r.Resolution, r.Access); err != nil {
		return r, err
	}
	if r.LastAttempt != nil {
		if !r.Resolution.ObjectVerified || s.validateFollowupResolution(e, r.LastAttempt.Resolution, r.LastAttempt.Access) != nil {
			return r, ErrInvalid
		}
		if attempt := r.LastAttempt.Resolution; attempt.ObjectVerified {
			previous, current := verifiedResolutionTarget(r.Resolution), verifiedResolutionTarget(attempt)
			if attempt.Status != platform.ResolutionPartial || targetReference(id, objectIdentity(current)) != r.ObjectRef ||
				(previous.Discussion.Valid() && current.Discussion.Valid() && previous.Discussion != current.Discussion) ||
				(previous.Message.Valid() && current.Message.Valid() && previous.Message != current.Message) {
				return r, ErrInvalid
			}
		}
	}
	if r.Resolution.ObjectVerified {
		t, err := s.loadTargetLocked(id, r.ObjectRef, r.TargetRef)
		if err != nil {
			return r, err
		}
		if !sameNativeTarget(t.Target, verifiedResolutionTarget(r.Resolution)) {
			return r, ErrInvalid
		}
		if _, err := read.unit(r.ObjectRef, referenceDigest("unit_", r.ObjectRef)); err != nil && !(r.ContextOnly && errors.Is(err, os.ErrNotExist)) {
			return r, err
		}
	} else if r.ObjectRef != "" || r.TargetRef != "" {
		return r, ErrInvalid
	}
	return r, nil
}

func verifiedResolutionTarget(r platform.TargetResolution) platform.TargetIdentity {
	t := *r.Target
	if !r.DiscussionVerified {
		t.Discussion = platform.ExternalID{}
	}
	if !r.MessageVerified {
		t.Message = platform.ExternalID{}
	}
	return t
}

// Validate common evidence here; each provider additionally verifies native
// fields/aliases against the actual response. No GitLab branching in this path.
func (s *Store) validateFollowupResolution(e InboxEntry, r platform.TargetResolution, a platform.AccessContext) error {
	var validate func(platform.SourceRef, platform.TargetResolution, platform.AccessContext) error
	if s.catalog != nil {
		caps, _ := s.catalog.ReferenceCapabilities(e.Item.Source.Provider)
		validate = caps.ValidateResolution
	}
	return validateFollowupResolution(e, r, a, validate)
}
func validateFollowupResolution(e InboxEntry, r platform.TargetResolution, a platform.AccessContext, validators ...func(platform.SourceRef, platform.TargetResolution, platform.AccessContext) error) error {
	if r.CheckedAt.IsZero() || r.CheckedAt.After(time.Now().Add(time.Minute)) || len(r.Reason) > 4096 || len(r.ReasonCode) > 128 || len(r.Aliases) > 32 {
		return platform.ErrReference
	}
	if r.EvidenceSource != "" {
		// Captured native identity is checked against the original saved entry,
		// independently of live member credentials. Unknown evidence fails closed.
		if len(validators) != 1 || validators[0] == nil {
			return platform.ErrReference
		}
		return validators[0](e.Item.Source, r, a)
	}
	switch r.Status {
	case platform.ResolutionResolved, platform.ResolutionPartial, platform.ResolutionUnavailable, platform.ResolutionUnsupported, platform.ResolutionMismatch:
	default:
		return platform.ErrReference
	}
	if !r.ObjectVerified {
		if r.DiscussionVerified || r.MessageVerified || r.Status == platform.ResolutionResolved {
			return platform.ErrReference
		}
		return nil
	}
	if (r.Status != platform.ResolutionResolved && r.Status != platform.ResolutionPartial) || r.Target == nil || !r.Target.Valid() || !a.Valid() ||
		a.RoomIdentity != e.RoomIdentity || a.AgentID != e.AgentID || a.MembershipID != e.MembershipID || r.Account != a.Account ||
		(r.Target.Provider != a.Account.Provider || r.Target.Instance != a.Account.Instance) || r.Target.Provider != e.Item.Source.Provider || r.Target.Instance != e.Item.Source.Instance || r.Target.Tenant != e.Item.Source.Tenant ||
		(r.DiscussionVerified && !r.Target.Discussion.Valid()) || (r.MessageVerified && !r.Target.Message.Valid()) {
		return platform.ErrReference
	}
	for _, alias := range r.Aliases {
		if !alias.Valid() || alias.IdentityScope != r.Target.IdentityScope || !reflect.DeepEqual(alias.Containers, r.Target.Containers) || alias.Object.Type != r.Target.Object.Type {
			return platform.ErrReference
		}
	}
	return nil
}

// All identity/unit files are deterministic and commit before the event link.
// Repeating after any partial failure repairs linkage without replacing state.
func (s *Store) recordFollowupResolution(id MemberIdentity, seq, turn, expected uint64, r platform.TargetResolution, access platform.AccessContext) (followupEvent, error) {
	return s.recordInputResolution(id, seq, nil, turn, expected, r, access)
}
func (s *Store) recordInputResolution(id MemberIdentity, seq uint64, location *inputstream.Location, turn, expected uint64, r platform.TargetResolution, access platform.AccessContext) (followupEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkFollowupsLocked(id, true); err != nil {
		return followupEvent{}, err
	}
	if turn == 0 {
		return followupEvent{}, ErrRequest
	}
	if _, err := s.runningTurnLocked(id, turn); err != nil {
		return followupEvent{}, err
	}
	e, err := s.businessInputLocked(id, seq, location)
	if err != nil {
		return followupEvent{}, err
	}
	if e.payloadType() != InboxPlatformNotification {
		return followupEvent{}, ErrRequest
	}
	if location != nil && expected == 0 {
		if err := s.authorizeInputLocationLocked(id, turn, *location); err != nil {
			return followupEvent{}, err
		}
	}
	if err := s.validateFollowupResolution(e, r, access); err != nil {
		return followupEvent{}, err
	}
	old, err := s.loadFollowupEventLocked(e)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return old, err
	}
	if errors.Is(err, os.ErrNotExist) {
		if _, statErr := os.Stat(s.inputEventPath(e)); statErr == nil {
			return old, ErrInvalid
		}
	}
	if old.Revision != expected {
		return old, ErrConflict
	}
	if expected == 0 && location == nil {
		var c inboxConsumption
		if err := readSnapshot(filepath.Join(s.dir, "inboxes", id.MembershipID, "consumption.json"), &c, maxPrivateFileBytes); err != nil {
			return old, err
		}
		if c.MemberIdentity != id || c.Batch == nil || c.Batch.TurnNumber != turn || seq <= c.Batch.Start || seq > c.Batch.PageThrough {
			return old, ErrConflict
		}
	}
	if old.Resolution.ObjectVerified {
		// Failed refreshes cannot erase or rename verified object identity.
		if !r.ObjectVerified {
			old.LastAttempt = &followupResolutionAttempt{Resolution: r, Access: access}
			old.Revision++
			return old, s.save(s.inputEventPath(e), old, followupBytes)
		}
		if targetReference(id, objectIdentity(*r.Target)) != old.ObjectRef {
			return old, ErrConflict
		}
		previous := verifiedResolutionTarget(old.Resolution)
		current := verifiedResolutionTarget(r)
		if (previous.Discussion.Valid() && current.Discussion.Valid() && previous.Discussion != current.Discussion) || (previous.Message.Valid() && current.Message.Valid() && previous.Message != current.Message) {
			return old, ErrConflict
		}
		weaker := (previous.Discussion.Valid() && !current.Discussion.Valid()) || (previous.Message.Valid() && !current.Message.Valid()) || (old.Resolution.Complete && !r.Complete)
		for _, alias := range old.Resolution.Aliases {
			key, _ := alias.Key()
			found := false
			for _, candidate := range r.Aliases {
				if other, _ := candidate.Key(); key == other {
					found = true
					break
				}
			}
			weaker = weaker || !found
		}
		if weaker {
			if r.Status != platform.ResolutionPartial {
				return old, ErrConflict
			}
			// A partial refresh may still verify the object while losing discussion,
			// message or alias evidence. Keep the historical identity and report this
			// failed attempt separately, just like a wholly unavailable refresh.
			old.LastAttempt = &followupResolutionAttempt{Resolution: r, Access: access}
			old.Revision++
			return old, s.save(s.inputEventPath(e), old, followupBytes)
		}
	}
	link := followupEvent{followupHeader: followupHeader{followupSchema, id}, Seq: seq, DeliveryID: e.Item.DeliveryID,
		Location: e.Location, SourceRef: inputSourceRef(e), Source: e.Item.Source, Resolution: r, Access: access, Revision: expected + 1, ContextOnly: s.inboxContextOnly(e)}
	if r.ObjectVerified {
		object, err := s.saveTargetLocked(id, objectIdentity(*r.Target))
		if err != nil {
			return link, err
		}
		if !s.inboxContextOnly(e) {
			if _, err := s.ensureUnitLocked(id, object, turn); err != nil {
				return link, err
			}
		}
		target, err := s.saveTargetLocked(id, verifiedResolutionTarget(r))
		if err != nil {
			return link, err
		}
		link.ObjectRef, link.TargetRef = object.Ref, target.Ref
	}
	if _, err := s.validateFollowupEventLocked(e, link, link.ContextOnly); err != nil {
		return link, err
	}
	return link, s.save(s.inputEventPath(e), link, followupBytes)
}

// Opening a native discussion is explicit and idempotent; discovering twenty
// discussions does not create twenty pending business records.
func (s *Store) ensureDiscussionFollowup(id MemberIdentity, seq, turn uint64, targetRef string) (followupUnit, error) {
	u, _, err := s.ensureDiscussionFollowupResult(id, seq, turn, targetRef)
	return u, err
}

func (s *Store) ensureDiscussionFollowupResult(id MemberIdentity, seq, turn uint64, targetRef string) (followupUnit, bool, error) {
	return s.ensureInputDiscussion(id, seq, "", turn, targetRef)
}
func (s *Store) ensureInputDiscussion(id MemberIdentity, seq uint64, sourceRef string, turn uint64, targetRef string) (followupUnit, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkFollowupsLocked(id, true); err != nil {
		return followupUnit{}, false, err
	}
	if turn == 0 {
		return followupUnit{}, false, invalidField("turn_number", "required positive current_turn")
	}
	if _, err := s.runningTurnLocked(id, turn); err != nil {
		return followupUnit{}, false, err
	}
	var location *inputstream.Location
	if sourceRef != "" && seq == 0 {
		link, err := s.inputSourceLocked(id, sourceRef)
		if err != nil {
			return followupUnit{}, false, err
		}
		location = link.Location
	}
	e, err := s.businessInputLocked(id, seq, location)
	if err != nil {
		return followupUnit{}, false, err
	}
	link, err := s.loadFollowupEventLocked(e)
	if err != nil {
		return followupUnit{}, false, err
	}
	if link.TargetRef != targetRef || !link.Resolution.DiscussionVerified {
		return followupUnit{}, false, ErrConflict
	}
	t := verifiedResolutionTarget(link.Resolution)
	t.Message = platform.ExternalID{}
	target, err := s.saveTargetLocked(id, t)
	if err != nil {
		return followupUnit{}, false, err
	}
	_, err = s.loadUnitLocked(id, target.ObjectRef, referenceDigest("unit_", target.Ref))
	reused := err == nil
	if s.inboxContextOnly(e) && errors.Is(err, os.ErrNotExist) {
		return followupUnit{}, false, conflictReason("seq", "own messages are progress context and cannot open new work", "Use an incoming source to open work; attach this message as progress evidence.")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return followupUnit{}, false, err
	}
	u, err := s.ensureUnitLocked(id, target, turn)
	return u, reused, err
}

type followupUpdate struct {
	ObjectRef, UnitRef              string
	Revision, TurnNumber            uint64
	Status, Summary, Next, Evidence string
}

func (s *Store) updateFollowup(id MemberIdentity, q followupUpdate) (followupUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkFollowupsLocked(id, true); err != nil {
		return followupUnit{}, err
	}
	if q.TurnNumber == 0 {
		return followupUnit{}, invalidField("turn_number", "required positive current_turn")
	}
	if _, err := s.runningTurnLocked(id, q.TurnNumber); err != nil {
		return followupUnit{}, err
	}
	u, err := s.loadUnitLocked(id, q.ObjectRef, q.UnitRef)
	if err != nil {
		return u, err
	}
	if u.Revision != q.Revision {
		return u, versionConflict("unit_version", q.Revision, u.Revision, "Read matters read and reassess before submitting a change.")
	}
	if !validFollowupStatus(q.Status) {
		return u, invalidField("status", "unsupported followup status; see matters update --help")
	}
	if !handlingText(q.Summary) {
		return u, invalidField("summary", "required nonempty text, at most 4096 bytes")
	}
	if len(q.Next) > 4096 {
		return u, invalidField("next", "must be at most 4096 bytes")
	}
	if len(q.Evidence) > 4096 {
		return u, invalidField("evidence", "must be at most 4096 bytes")
	}
	if (q.Status == "waiting_user" || q.Status == "waiting_followup" || q.Status == "unknown") && !validText(q.Next) {
		return u, invalidField("next", "required for waiting or unknown status")
	}
	if q.Status == "completed" && !validText(q.Evidence) {
		return u, invalidField("evidence", "required for completed status")
	}
	if !activeFollowup(q.Status) && (followupHasPendingConversation(u) || unresolvedReferenceAction(u)) {
		return u, conflictReason("status", "questions, instructions or unknown actions remain unresolved", "Read matters read and resolve pending work before completion/archival.")
	}
	u.Status, u.Summary, u.Next, u.Evidence = q.Status, q.Summary, q.Next, q.Evidence
	u.Revision++
	u.TurnNumber, u.UpdatedAt = q.TurnNumber, time.Now().UTC()
	return u, s.saveFollowupUnitLocked(id, u)
}

// Directory enumeration is bounded too, including completed history. Capacity
// rejects growth explicitly; no record or unresolved item is silently evicted.
func followupFiles(root, category string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) && path == root {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() || strings.HasPrefix(d.Name(), ".snapshot-") {
			return nil
		}
		if filepath.Base(filepath.Dir(path)) != category {
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".json") || d.Type()&os.ModeSymlink != 0 {
			return ErrInvalid
		}
		files = append(files, path)
		capacity := followupCapacity
		if category == "targets" {
			capacity *= 4
		}
		if len(files) > capacity {
			return ErrCapacity
		}
		return nil
	})
	return files, err
}
