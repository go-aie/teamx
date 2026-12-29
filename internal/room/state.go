// Package room implements TeamX Room coordination, persistence and the local CLI.
package room

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/agents"
	"github.com/go-aie/teamx/internal/identity"
)

const (
	formatVersion   = 1
	maxMembers      = agents.MaxMembers
	maxMessages     = 10_000
	maxTextBytes    = 16 << 10
	maxHistoryBytes = 64 << 20
)

// RoomIdentity survives a restart. ServiceEpoch deliberately does not belong
// to any snapshot: every service start creates a new value.
type RoomIdentity = identity.RoomIdentity

type MemberIdentity = identity.MemberIdentity

// ToolIdentity is the JSON boundary for member tool requests. Actor addresses,
// tasks and contexts stay in process and never enter this or a snapshot.
type ToolIdentity struct {
	MemberIdentity
	ServiceEpoch string `json:"service_epoch"`
}

func newOpaqueID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

type Author = identity.Author

type RoomMessage struct {
	Attachments        []RoomAttachment   `json:"attachments,omitempty"`
	Type               string             `json:"type,omitempty"`
	Directed           *RoomDirected      `json:"directed,omitempty"`
	Event              *RoomEvent         `json:"event,omitempty"`
	AuthorMembershipID string             `json:"author_membership_id,omitempty"`
	WorkspaceRootID    string             `json:"workspace_root_id,omitempty"`
	AgentName          string             `json:"agent_name,omitempty"`
	Mentions           []MessageMention   `json:"mentions,omitempty"`
	Seq                uint64             `json:"seq"`
	ClientMessageID    string             `json:"client_message_id"`
	Author             Author             `json:"author"`
	Text               string             `json:"text"`
	Source             *IntegrationSource `json:"source,omitempty"`
	PlanTasks          bool               `json:"plan_tasks,omitempty"`
	ReplyTo            uint64             `json:"reply_to,omitempty"`
	CreatedAt          time.Time          `json:"created_at"`
}

// Device and Host are frozen only for managed remote conversations.
type RunnerConfig struct {
	Runtime         string `json:"runtime,omitempty"`
	MemberMaterials bool   `json:"member_materials,omitempty"`
	UnifiedDM       bool   `json:"unified_dm,omitempty"`
	MemberSends     bool   `json:"member_sends,omitempty"`
	MemberReads     bool   `json:"member_reads,omitempty"`
	Device          string `json:"device,omitempty"`
	Host            string `json:"host,omitempty"`
	Kind            string `json:"kind"`
	Profile         string `json:"profile"`
}

// Standalone membership changes cannot introduce a device binding. Remote
// profiles require the frozen room type and the exact member ID.
func (r RunnerConfig) valid() bool {
	return r.Runtime == "" && r.Device == "" && r.Host == "" && !r.MemberMaterials && !r.UnifiedDM && !r.MemberReads && !r.MemberSends && (r.Kind == "dsh" || r.Kind == "codex") && validText(r.Profile)
}

func (r RunnerConfig) usesRoomPage() bool { return r.Kind == "codex" || r.Device != "" }

func (r RunnerConfig) validRemoteMember(direct bool, agentID string) bool {
	if !validRuntimeID(r.Runtime) || !validWorkerID(r.Device) || !validText(r.Host) || len(r.Host) > 128 {
		return false
	}
	expected := memberRunner(r.Device, r.Host)
	if direct {
		if agentID != assistantRoleID {
			return false
		}
		if r.Kind == "codex" && !r.MemberReads {
			expected.MemberMaterials = r.MemberMaterials
			if r.MemberMaterials {
				expected.UnifiedDM = r.UnifiedDM
			}
		}
		expected.MemberReads = r.MemberReads
		if r.MemberReads {
			expected.MemberSends = r.MemberSends
		}
	} else {
		if !teamIdentifier(agentID) {
			return false
		}
		expected = groupRunner(agentID, r.Device, r.Host)
	}
	if r.Kind == "claude" && r.Runtime != "" {
		expected.Kind = r.Kind
	}
	return r == expected.withRuntime(r.Runtime)
}

func (s RoomSnapshot) materialDM() bool {
	return s.IsDirect && len(s.Members) == 1 && s.Members[0].Runner.MemberMaterials
}

func (s RoomSnapshot) hasRemoteMember() bool {
	return slices.ContainsFunc(s.Members, func(m MemberState) bool { return m.Runner.Device != "" })
}

// Decode only the current runner configuration.
func (r *RunnerConfig) UnmarshalJSON(data []byte) error {
	type config RunnerConfig
	var next config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&next); err != nil {
		return err
	}
	*r = RunnerConfig(next)
	return nil
}

type MemberState struct {
	// JoinedAfter is the immutable history boundary, independent of read receipts.
	JoinedAfter   uint64        `json:"joined_after,omitempty"`
	Participation Participation `json:"participation,omitempty"`
	AgentID       string        `json:"agent_id"`
	MembershipID  string        `json:"membership_id"`
	ReadThrough   uint64        `json:"read_through"`
	Runner        RunnerConfig  `json:"runner"`
}

type RoomSnapshot struct {
	TaskPlans        map[uint64]taskPlanRequest  `json:"task_plans,omitempty"`
	DirectedReceipts map[string]roomEventReceipt `json:"directed_receipts,omitempty"`
	InputLog         *roomLogRoot                `json:"input_log,omitempty"`
	EventReceipts    map[string]roomEventReceipt `json:"event_receipts,omitempty"`
	Version          int                         `json:"version"`
	RoomIdentity
	IsDirect               bool                             `json:"is_direct"`
	LatestSeq              uint64                           `json:"latest_seq"`
	ClearedThrough         uint64                           `json:"cleared_through,omitempty"`
	Revision               uint64                           `json:"revision"`
	Messages               []RoomMessage                    `json:"messages"`
	Members                []MemberState                    `json:"members"`
	ReadProofs             map[string]roomReadProof         `json:"read_proofs,omitempty"`
	IntegrationReceipts    map[string]IntegrationReceipt    `json:"integration_receipts,omitempty"`
	FollowupNoticeReceipts map[string]followupNoticeReceipt `json:"followup_notice_receipts,omitempty"`
}

// Ordinary messages store their deduplication key (Author, ClientMessageID).
// Integration receipts remain authoritative after their chat bodies are cleared.
func (s RoomSnapshot) validate() error {
	if err := s.validateRoomHeader(); err != nil {
		return err
	}
	if len(s.Messages) > maxMessages || len(s.Members) > maxMembers {
		return fmt.Errorf("room capacity exceeded")
	}
	if s.Messages == nil || s.Members == nil {
		return fmt.Errorf("missing messages or members array")
	}
	for seq, plan := range s.TaskPlans {
		if !s.IsDirect || seq <= s.ClearedThrough || seq > s.LatestSeq || plan.Space == "" || plan.AgentID == "" || plan.MembershipID == "" {
			return ErrInvalid
		}
	}
	if s.IsDirect && len(s.Members) != 1 {
		return fmt.Errorf("direct conversation requires exactly one agent")
	}
	if s.ClearedThrough > s.LatestSeq || s.LatestSeq-s.ClearedThrough != uint64(len(s.Messages)) || s.Revision < s.LatestSeq {
		return fmt.Errorf("inconsistent sequence or revision")
	}
	type messageKey struct {
		Author Author
		ID     string
	}
	keys := make(map[messageKey]bool, len(s.Messages))
	bytes := 0
	// An invited text-only member cannot see earlier attachments or plans.
	remoteAfter := s.LatestSeq
	for _, member := range s.Members {
		if member.Runner.Device != "" {
			remoteAfter = min(remoteAfter, member.JoinedAfter)
		}
	}
	for i, m := range s.Messages {
		remote := m.Seq > remoteAfter
		if m.PlanTasks && (remote || s.Version == collaborationRoomVersion || !validHumanEvidence(m)) {
			return fmt.Errorf("message %d: invalid draft request", i+1)
		}
		if len(m.Attachments) != 0 && (remote || m.Author.Kind == "agent") && !s.validMemberAttachments(m) {
			return fmt.Errorf("message %d: attachments unavailable for this membership", i+1)
		}
		if m.Seq != s.ClearedThrough+uint64(i+1) || m.ReplyTo >= m.Seq || m.CreatedAt.IsZero() {
			return fmt.Errorf("message %d: invalid sequence, reference or timestamp", i+1)
		}
		if (m.Author.Kind != "human" && m.Author.Kind != "agent" && m.Author.Kind != "integration" && !(m.Author.Kind == "system" && m.Event != nil)) || !validText(m.Author.ID) || !validText(m.ClientMessageID) {
			return fmt.Errorf("message %d: invalid author or client ID", i+1)
		}
		if m.Author.Kind == "integration" {
			receipt, ok := s.IntegrationReceipts[m.ClientMessageID]
			if m.Source == nil || m.Author.ID != m.Source.Provider || !validIntegrationSource(*m.Source) || !ok || receipt.Seq != m.Seq || receipt.Source != *m.Source {
				return fmt.Errorf("invalid integration message")
			}
		} else if m.Source != nil {
			return fmt.Errorf("unexpected integration source")
		}
		if m.AuthorMembershipID != "" && (m.Author.Kind != "agent" || !safeMembershipID(m.AuthorMembershipID)) {
			return fmt.Errorf("message %d: invalid author membership", i+1)
		}
		if !validMessageWorkspaceRoot(m.WorkspaceRootID, m.Author, m.AuthorMembershipID) || m.WorkspaceRootID != "" && (m.Event != nil || m.Source != nil) {
			return fmt.Errorf("message %d: invalid workspace root", i+1)
		}
		if !validMentions(m.Text, m.Mentions) {
			return fmt.Errorf("message %d: invalid mentions", i+1)
		}
		if !validRoomMessageText(m.Text, len(m.Attachments)) || !validRoomAttachments(m) {
			return fmt.Errorf("message %d: invalid text", i+1)
		}
		if m.Directed != nil && s.Version != collaborationRoomVersion {
			return ErrVersion
		}
		if err := validateRoomDirected(m); err != nil {
			return err
		}
		if err := validateRoomEvent(m); err != nil {
			return err
		}
		key := messageKey{m.Author, m.ClientMessageID}
		if keys[key] {
			return fmt.Errorf("message %d: duplicate client ID for author", i+1)
		}
		keys[key] = true
		bytes += roomMessageBytes(m)
	}
	if bytes > maxHistoryBytes {
		return fmt.Errorf("history byte capacity exceeded")
	}
	if err := s.validateDirectedReceipts(); err != nil {
		return err
	}
	if len(s.EventReceipts) > maxRoomReceipts {
		return ErrCapacity
	}
	for key, receipt := range s.EventReceipts {
		if key == "" || receipt.Seq == 0 || receipt.Seq > s.LatestSeq || len(receipt.Digest) != 64 {
			return ErrInvalid
		}
		if receipt.Seq > s.ClearedThrough {
			m := s.Messages[receipt.Seq-s.ClearedThrough-1]
			if m.Event == nil || roomEventKey(*m.Event) != key || roomEventDigest(m) != receipt.Digest {
				return ErrInvalid
			}
		}
	}
	if len(s.IntegrationReceipts) > maxRoomReceipts {
		return ErrCapacity
	}
	if len(s.FollowupNoticeReceipts) > maxRoomReceipts {
		return ErrCapacity
	}
	for key, receipt := range s.FollowupNoticeReceipts {
		digest, err := hex.DecodeString(receipt.Digest)
		if !validText(key) || receipt.Seq == 0 || receipt.Seq > s.LatestSeq || receipt.Author.Kind != "agent" ||
			!validText(receipt.Author.ID) || !safeMembershipID(receipt.MembershipID) || !validPublicationID(key, receipt.MembershipID) || err != nil || len(digest) != 32 {
			return fmt.Errorf("invalid durable publication receipt")
		}
		if receipt.Seq > s.ClearedThrough {
			m := s.Messages[receipt.Seq-s.ClearedThrough-1]
			if m.ClientMessageID != key || m.Author != receipt.Author || m.ReplyTo != 0 || noticeDigest(m.Text) != receipt.Digest {
				return fmt.Errorf("durable publication receipt differs from message")
			}
		}
	}
	for id, receipt := range s.IntegrationReceipts {
		if !validText(id) || receipt.Seq == 0 || receipt.Seq > s.LatestSeq || !validIntegrationSource(receipt.Source) {
			return fmt.Errorf("invalid integration receipt")
		}
	}
	agents, memberships := map[string]bool{}, map[string]bool{}
	for _, m := range s.Members {
		if !validText(m.AgentID) || !safeMembershipID(m.MembershipID) || m.JoinedAfter > m.ReadThrough || m.ReadThrough < s.ClearedThrough || m.ReadThrough > s.LatestSeq {
			return fmt.Errorf("invalid member identity or read cursor")
		}
		if agents[m.AgentID] || memberships[m.MembershipID] {
			return fmt.Errorf("duplicate agent or membership")
		}
		if m.Runner.Device != "" {
			if s.Version != formatVersion || !m.Runner.validRemoteMember(s.IsDirect, m.AgentID) {
				return fmt.Errorf("invalid remote runner for member %q", m.AgentID)
			}
		} else if !m.Runner.valid() || m.Runner.Kind == "codex" && m.Participation != ParticipationWorker {
			return fmt.Errorf("unsupported runner %q or missing profile", m.Runner.Kind)
		}
		agents[m.AgentID], memberships[m.MembershipID] = true, true
	}
	return s.validateReadProofs()
}

// This optional execution fact contains no path or permission. Old messages
// remain valid without it; only native Agent messages may carry it.
func validMessageWorkspaceRoot(root string, author Author, membership string) bool {
	if root == "" {
		return true
	}
	if author.Kind != "agent" || !safeMembershipID(membership) || len(root) != 68 || !strings.HasPrefix(root, "wr1_") {
		return false
	}
	for _, c := range root[4:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

const (
	stopIntentNone = "none"
	stopIntentUser = "user"
)

type TurnRecord struct {
	WorkID         string `json:"work_id,omitempty"`
	WorkGeneration string `json:"work_generation,omitempty"`
	EndKind        string `json:"end_kind,omitempty"`
	// Empty identifies older checkpoints; new turns record whether the user stopped them.
	StopIntent       string `json:"stop_intent,omitempty"`
	InboxStart       uint64 `json:"inbox_start,omitempty"`
	InboxSnapshotSeq uint64 `json:"inbox_snapshot_seq,omitempty"`
	Number           uint64 `json:"number"`
	Status           string `json:"status"` // running, completed, failed, interrupted
	StartReadThrough uint64 `json:"start_read_through"`
	SnapshotSeq      uint64 `json:"snapshot_seq"`
	OfferedUnreadSeq uint64 `json:"offered_unread_seq"`
	Error            string `json:"error,omitempty"`
}

type AgentSnapshot struct {
	InputStateRef string `json:"input_state_ref,omitempty"`
	Version       int    `json:"version"`
	MemberIdentity
	LastOfferedInboxSeq     uint64      `json:"last_offered_inbox_seq,omitempty"`
	LastOfferedInboxThrough uint64      `json:"last_offered_inbox_through,omitempty"`
	LastOfferedUnreadSeq    uint64      `json:"last_offered_unread_seq"`
	TurnNumber              uint64      `json:"turn_number"`
	Turn                    *TurnRecord `json:"turn,omitempty"`
}

func (s AgentSnapshot) validate() error {
	if err := validateMemberHeader(s.Version, s.MemberIdentity); err != nil {
		return err
	}
	if s.Turn == nil {
		if s.TurnNumber != 0 || s.LastOfferedUnreadSeq != 0 || s.LastOfferedInboxSeq != 0 || s.LastOfferedInboxThrough != 0 {
			return fmt.Errorf("missing turn record")
		}
		return nil
	}
	t := s.Turn
	if t.WorkID == "" {
		if t.WorkGeneration != "" || t.EndKind != "" {
			return ErrInvalid
		}
	} else if s.InputStateRef != "input-state.json" || !validText(t.WorkID) || !validText(t.WorkGeneration) || (t.EndKind != "" && t.EndKind != "end_turn" && !t.canContinueSession() && t.EndKind != memberHistoryMissing && t.EndKind != "refusal" && t.EndKind != "cancelled" && t.EndKind != "service_interrupted") || (t.Status == "completed" && t.EndKind != "end_turn") || (t.Status != "completed" && t.EndKind == "end_turn" || t.Status == "running" && t.EndKind != "" || t.EndKind == "service_interrupted" && t.Status != "interrupted") {
		return ErrInvalid
	}
	if t.StopIntent != "" && t.StopIntent != stopIntentNone && t.StopIntent != stopIntentUser {
		return ErrInvalid
	}

	if s.InputStateRef != "" {
		if s.InputStateRef != "input-state.json" || t.Number == 0 || t.Number != s.TurnNumber || t.StartReadThrough > t.SnapshotSeq || t.OfferedUnreadSeq > t.SnapshotSeq || t.OfferedUnreadSeq != s.LastOfferedUnreadSeq || t.InboxStart != 0 || t.InboxSnapshotSeq != 0 || s.LastOfferedInboxSeq != 0 || s.LastOfferedInboxThrough != 0 {
			return fmt.Errorf("inconsistent input-stream turn")
		}
		switch t.Status {
		case "running", "completed", "failed", "interrupted":
			return nil
		default:
			return fmt.Errorf("invalid turn status %q", t.Status)
		}
	}
	if t.Number == 0 || t.Number != s.TurnNumber || t.StartReadThrough > t.SnapshotSeq ||
		(t.OfferedUnreadSeq == 0 && t.InboxSnapshotSeq == 0) || t.OfferedUnreadSeq > t.SnapshotSeq || t.OfferedUnreadSeq != s.LastOfferedUnreadSeq ||
		t.InboxStart > t.InboxSnapshotSeq || (t.InboxSnapshotSeq != 0 && (t.InboxStart == t.InboxSnapshotSeq || t.InboxSnapshotSeq-t.InboxStart > inboxBatchSize || t.InboxSnapshotSeq != s.LastOfferedInboxSeq || t.InboxStart != s.LastOfferedInboxThrough)) ||
		s.LastOfferedInboxThrough > s.LastOfferedInboxSeq || (s.LastOfferedInboxSeq != 0 && s.LastOfferedInboxThrough == s.LastOfferedInboxSeq) {
		return fmt.Errorf("inconsistent turn boundaries")
	}
	switch t.Status {
	case "running", "completed", "failed", "interrupted":
		return nil
	default:
		return fmt.Errorf("invalid turn status %q", t.Status)
	}
}

func validateHeader(version int, id RoomIdentity) error {
	if version != formatVersion {
		return fmt.Errorf("%w: got %d, support %d", ErrVersion, version, formatVersion)
	}
	if !validText(id.RoomID) || !validText(id.RoomInstance) {
		return fmt.Errorf("invalid room identity")
	}
	return nil
}

func validateMemberHeader(version int, id MemberIdentity) error {
	if err := validateHeader(version, id.RoomIdentity); err != nil {
		return err
	}
	if !validText(id.AgentID) || !safeMembershipID(id.MembershipID) {
		return fmt.Errorf("invalid member identity")
	}
	return nil
}

func validText(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s)
}

// Membership IDs become directory names; logical agent and room names do not.
func safeMembershipID(s string) bool {
	if len(s) == 0 || len(s) > 128 || s == "." || s == ".." {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
