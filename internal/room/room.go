//go:generate go run github.com/go-aie/actorx/cmd/actorx-gen

package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-aie/teamx/internal/inputstream"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/go-aie/actorx"
)

const (
	maxPageMessages = 100
	maxPageBytes    = 1 << 20
	readReceiptTTL  = 30 * time.Second
)

type pendingRead struct {
	id       string
	from     uint64
	through  uint64
	expires  time.Time
	snapshot uint64
	entries  []uint64
}

// Room owns committed business state. Disk writes see immutable candidates;
// only serial task completions install them and publish success replies.
//
//actorx:actor
type Room struct {
	observeCatalog  func() // membership shape changes; receipts and attachment do not affect directory
	observeMembers  func()
	observeMessages func() // optional signal after installation; no query or error result

	bindTaskPlan       func(*RoomSnapshot, bool)
	state              RoomSnapshot
	save               func(RoomSnapshot) error
	resolveAttachments func(string, []RoomAttachmentInput) ([]RoomAttachment, func(), error)
	targets            map[string]actorx.Addr
	pages              map[string]pendingRead
	confirmed          map[string]ReadConfirmation
	confirming         string // Pins this member's receipt while its cursor is committing.
	committing         bool
	writeErr           error

	now func() time.Time

	owner      actorx.Context
	pending    map[string]UnreadChanged
	notifying  bool
	nextNotify time.Time
	nextSync   time.Time

	maintenanceInterval time.Duration
	notificationTimeout time.Duration
}

// NewRoom loads an already initialized store before Spawn. The caller owns the
// Store and must wait for Room exit before closing it. Assembly reattaches
// recovered members separately; loading never resets member cursors.
func NewRoom(store *Store) (*Room, error) {
	state, err := store.LoadRoom()
	if err != nil {
		return nil, err
	}
	confirmed := make(map[string]ReadConfirmation)
	for id, proof := range state.ReadProofs {
		confirmed[id] = proof.Confirmation
	}
	return &Room{
		state: state, save: store.SaveRoom, now: time.Now, resolveAttachments: store.prepareRoomAttachments,
		targets: make(map[string]actorx.Addr), pages: make(map[string]pendingRead),
		confirmed: confirmed,
	}, nil
}

func (r *Room) Started(ctx actorx.Context, _ actorx.Started) error {
	if r.save == nil || r.now == nil || r.targets == nil || r.pages == nil || r.confirmed == nil {
		return fmt.Errorf("%w: construct Room with NewRoom", ErrRequest)
	}
	if err := r.state.validate(); err != nil {
		return err
	}
	r.owner = ctx.WithContext(context.WithoutCancel(ctx))
	r.pending = make(map[string]UnreadChanged)
	if r.maintenanceInterval == 0 {
		r.maintenanceInterval = time.Second
	}
	return r.startMaintenance()
}

func (r *Room) Add(ctx actorx.Context, msg AddMember, reply actorx.Reply[MemberInfo]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	if err := validateMemberHeader(formatVersion, msg.MemberIdentity); err != nil || msg.Target.IsZero() {
		return fmt.Errorf("%w: invalid member identity or target", ErrRequest)
	}
	for _, m := range r.state.Members {
		if m.AgentID == msg.AgentID || m.MembershipID == msg.MembershipID {
			if m.AgentID == msg.AgentID && m.MembershipID == msg.MembershipID &&
				r.targets[m.MembershipID] == msg.Target && m.Runner == msg.Runner {
				reply.Complete(r.memberInfo(m), nil)
				return nil
			}
			return ErrConflict
		}
	}
	if r.state.Version == collaborationRoomVersion {
		return fmt.Errorf("%w: collaboration membership requires managed assignment lifecycle", ErrConflict)
	}
	if msg.Runner.Device != "" || r.state.hasRemoteMember() {
		return fmt.Errorf("%w: remote membership is fixed at creation", ErrConflict)
	}
	if r.state.IsDirect {
		return fmt.Errorf("%w: direct conversation membership is fixed", ErrConflict)
	}
	if len(r.state.Members) >= maxMembers {
		return ErrCapacity
	}
	m := MemberState{AgentID: msg.AgentID, MembershipID: msg.MembershipID, ReadThrough: r.state.LatestSeq, Runner: msg.Runner}
	next := r.candidate()
	next.Members = append(next.Members, m)
	if err := next.validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrRequest, err)
	}
	result := MemberInfo{MemberState: m, Attached: true}
	return commitRoom(r, ctx, next, reply, result, func() {
		r.targets[m.MembershipID] = msg.Target
		if r.observeCatalog != nil {
			r.observeCatalog()
		}
	})
}

func (r *Room) Remove(ctx actorx.Context, msg RemoveMember, reply actorx.Reply[MemberInfo]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	i, err := r.member(msg.AgentID, msg.MembershipID)
	if err != nil {
		return err
	}
	if r.state.Version == collaborationRoomVersion {
		return fmt.Errorf("%w: collaboration membership requires managed assignment lifecycle", ErrConflict)
	}
	if r.state.IsDirect {
		return fmt.Errorf("%w: delete the direct conversation instead of removing its agent", ErrConflict)
	}
	if r.state.hasRemoteMember() {
		return fmt.Errorf("%w: remote membership is fixed at creation", ErrConflict)
	}
	m := r.state.Members[i]
	result := r.memberInfo(m)
	result.Attached = false
	next := r.candidate()
	next.Members = slices.Delete(next.Members, i, i+1)
	delete(next.ReadProofs, m.MembershipID)
	return commitRoom(r, ctx, next, reply, result, func() {
		r.detach(m.MembershipID)
		if r.observeCatalog != nil {
			r.observeCatalog()
		}
	})
}

func (r *Room) detach(membership string) {
	delete(r.targets, membership)
	delete(r.pending, membership)
	delete(r.pages, membership)
	delete(r.confirmed, membership)
}

func (r *Room) Attach(_ actorx.Context, msg AttachMember) (MemberInfo, error) {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return MemberInfo{}, err
	}
	i, err := r.member(msg.AgentID, msg.MembershipID)
	if err != nil {
		return MemberInfo{}, err
	}
	if msg.Target.IsZero() {
		return MemberInfo{}, ErrRequest
	}
	if old := r.targets[msg.MembershipID]; !old.IsZero() && old != msg.Target && old != msg.settledTarget {
		return MemberInfo{}, ErrConflict
	}
	changed := r.targets[msg.MembershipID] != msg.Target
	r.targets[msg.MembershipID] = msg.Target
	if changed && r.observeMembers != nil {
		r.observeMembers()
	}
	r.pending[msg.MembershipID] = r.notification(r.state.Members[i])
	r.dispatchNotifications()
	return r.memberInfo(r.state.Members[i]), nil
}

func (r *Room) List(_ actorx.Context, msg ListMembers) (MemberList, error) {
	if err := r.identity(msg.RoomIdentity); err != nil {
		return MemberList{}, err
	}
	result := MemberList{
		RoomIdentity: r.state.RoomIdentity, IsDirect: r.state.IsDirect, LatestSeq: r.state.LatestSeq,
		Revision: r.state.Revision, Committing: r.committing,
		Members: make([]MemberInfo, 0, len(r.state.Members)),
	}
	if r.writeErr != nil {
		result.WriteError = r.writeErr.Error()
	}
	for _, m := range r.state.Members {
		result.Members = append(result.Members, r.memberInfo(m))
	}
	return result, nil
}

func (r *Room) Post(ctx actorx.Context, msg PostMessage, reply actorx.Reply[PostReceipt]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	author, err := r.caller(msg.Caller)
	if err != nil {
		return err
	}
	if msg.PlanTasks && (msg.Caller.Kind != "human" || !validText(msg.Text) || r.bindTaskPlan == nil ||
		r.state.Version == collaborationRoomVersion || r.state.hasRemoteMember()) {
		return invalidField("plan_tasks", "未发送。请在支持任务草稿的普通会话中填写规划要求。")
	}
	if len(msg.Attachments) > 0 && r.state.hasRemoteMember() && (!r.state.materialDM() || len(msg.Attachments) != 1) {
		return ErrRequest
	}
	remote := author >= 0 && r.state.Members[author].Runner.Device != ""
	if remote && (msg.WorkspaceRootID != "" || msg.memberInput == nil) {
		return ErrRequest
	}
	if msg.browserRetrySeq != 0 {
		if err := r.prepareBrowserRetry(&msg); err != nil {
			return err
		}
	}
	if msg.controlledQuestion && (!msg.FollowupNotice || msg.DurablePublication || msg.ReplyTo != 0 || msg.Caller.Kind != "agent") {
		return ErrIdentity
	}
	if msg.Caller.Kind == "agent" && r.state.participation(MemberIdentity{RoomIdentity: r.state.RoomIdentity, AgentID: msg.Caller.ID, MembershipID: msg.Caller.MembershipID}) == ParticipationWorker && !msg.controlledQuestion {
		return fmt.Errorf("%w: workers must use directed collaboration messages", ErrIdentity)
	}
	if !validMentions(msg.Text, msg.Mentions) {
		return ErrRequest
	}
	if !validMessageWorkspaceRoot(msg.WorkspaceRootID, msg.Caller.Author, msg.Caller.MembershipID) || msg.WorkspaceRootID != "" && (msg.FollowupNotice || msg.DurablePublication) {
		return ErrRequest
	}
	if !validText(msg.ClientMessageID) || !validRoomMessageText(msg.Text, len(msg.Attachments)) || !validAttachmentInputs(msg.Attachments) || msg.ReplyTo > r.state.LatestSeq {
		return ErrRequest
	}
	if len(msg.Attachments) > 0 && (msg.Caller.Kind != "human" && !(remote && r.state.materialDM()) || msg.FollowupNotice || msg.DurablePublication) {
		return ErrIdentity
	}
	if receipt, ok := r.state.FollowupNoticeReceipts[msg.ClientMessageID]; ok {
		if receipt.Author != msg.Caller.Author || receipt.MembershipID != msg.Caller.MembershipID || receipt.Digest != noticeDigest(msg.Text) || msg.ReplyTo != 0 {
			return ErrConflict
		}
		reply.Complete(PostReceipt{RoomIdentity: r.state.RoomIdentity, Seq: receipt.Seq, ClientMessageID: msg.ClientMessageID}, nil)
		return nil
	}
	if (msg.FollowupNotice || msg.DurablePublication) && (msg.Caller.Kind != "agent" || msg.ReplyTo != 0) {
		return ErrIdentity
	}
	if (msg.FollowupNotice || msg.DurablePublication) && len(r.state.FollowupNoticeReceipts) >= maxRoomReceipts {
		return ErrCapacity
	}
	if _, ok := r.state.DirectedReceipts[directedMessageKey(RoomMessage{Author: msg.Caller.Author, AuthorMembershipID: msg.Caller.MembershipID, ClientMessageID: msg.ClientMessageID})]; ok {
		return ErrConflict
	}
	bytes := 0
	for _, m := range r.state.Messages {
		bytes += roomMessageBytes(m)
		if m.Author == msg.Caller.Author && m.ClientMessageID == msg.ClientMessageID {
			// An omitted target on retry keeps the original private reply,
			// even if another request has since become active.
			if msg.ReplyTo == 0 && m.AuthorMembershipID == msg.Caller.MembershipID && r.state.planReplyTarget(m.ReplyTo, msg.Caller) {
				msg.ReplyTo = m.ReplyTo
			}
			if !m.ordinary() || m.Text != msg.Text || m.PlanTasks != msg.PlanTasks || m.ReplyTo != msg.ReplyTo || !attachmentIDsEqual(m.Attachments, msg.Attachments) || (msg.FollowupNotice || msg.DurablePublication) || !msg.inferMentions && !slices.Equal(m.Mentions, msg.Mentions) {
				return ErrConflict
			}
			reply.Complete(PostReceipt{RoomIdentity: r.state.RoomIdentity, Seq: m.Seq, ClientMessageID: m.ClientMessageID}, nil)
			return nil
		}
	}
	if seq := msg.replyTurn.singleRequest(r.state); seq != 0 && r.state.planReplyTarget(seq, msg.Caller) {
		msg.ReplyTo = seq
	}
	// Check freshness after receipt lookup so lost responses are safe to retry.
	if s := msg.localInput; s != nil {
		if remote || msg.Caller != agentCallerIdentity(s.storage.id) {
			return ErrIdentity
		}
		if err := s.roomBudgetError(); err != nil {
			return err
		}
		// A later user correction or an unfinished snapshot can invalidate
		// a reply even after the first page was successfully confirmed.
		update, err := s.inputUpdates(r.state, s.startSeq)
		if err != nil {
			return err
		}
		proof := r.state.ReadProofs[msg.Caller.MembershipID]
		if update.Status != "unchanged" || proof.Snapshot > r.state.Members[author].ReadThrough {
			return &requestDiagnostic{cause: ErrConflict, Reason: "room_input_pending", Outcome: "not_applied", Message: "Message not sent. Read the pending Room input before replying."}
		}
	}
	if s := msg.memberInput; s != nil {
		if !remote || msg.Caller != agentCallerIdentity(s.storage.id) || s.checkLifecycle(ctx) != nil {
			return ErrIdentity
		}
		update, err := s.inputUpdates(r.state, s.startSeq)
		if err != nil {
			return err
		}
		if _, newest := r.unread(r.state.Members[author]); update.Status != "unchanged" || newest != 0 {
			return errors.New("Message not sent. New Room input is waiting. End this turn without retrying.")
		}
	}
	if msg.browserRetrySeq != 0 && msg.browserRetrySeq != r.state.LatestSeq {
		return ErrConflict
	}
	// Preserve idempotent receipts above. New input reopens conversation even
	// if it arrives while the same Agent execution is winding down.
	if msg.browserReplySeq != 0 && msg.browserReplySeq == r.state.LatestSeq {
		return conflictReason("browser_authorization", "TeamX already reported that the browser request ended.", "Nothing is pending. End this turn without sending another message.")
	}
	for _, mention := range msg.Mentions {
		if mention.Kind == "agent" {
			if _, err := r.member(mention.ID, mention.MembershipID); err != nil {
				return err
			}
		}
	}
	if msg.ReplyTo > r.state.ClearedThrough {
		target := r.state.Messages[msg.ReplyTo-r.state.ClearedThrough-1]
		if !r.state.visibleTo(target, msg.Caller, true) {
			return ErrIdentity
		}
		// Technical work can precede the human notice. Check the reply target
		// itself even when there is no reminder to deduplicate yet.
		if r.state.Version == collaborationRoomVersion && isCollaborationReviewEvent(target.Event) {
			return &requestDiagnostic{
				cause: ErrRequest, Field: "reply_to",
				Message: "Message not sent. Technical review events are internal.",
				Hint:    "Do not resend this reply. Follow current task guidance and leave authorization reminders to collaboration_attention_required.",
			}
		}
	}
	if err := checkCollaborationReminder(r.state, msg, r.now()); err != nil {
		return err
	}
	if msg.ReplyTo != 0 && msg.ReplyTo <= r.state.ClearedThrough {
		return ErrRequest
	}
	if r.state.LatestSeq == math.MaxUint64 || len(r.state.Messages) >= maxMessages || bytes+len(msg.Text)+len(msg.WorkspaceRootID) > maxHistoryBytes {
		return ErrCapacity
	}
	next := r.candidate()
	next.LatestSeq++
	next.Messages = append(next.Messages, RoomMessage{
		Seq: next.LatestSeq, ClientMessageID: msg.ClientMessageID, Author: msg.Caller.Author,
		Text: msg.Text, ReplyTo: msg.ReplyTo, PlanTasks: msg.PlanTasks, CreatedAt: r.now().UTC(), AuthorMembershipID: msg.Caller.MembershipID,
		// Match the omitempty representation used by the immutable Room log.
		Mentions:        append([]MessageMention(nil), msg.Mentions...),
		WorkspaceRootID: msg.WorkspaceRootID,
	})
	if msg.FollowupNotice || msg.DurablePublication {
		if next.FollowupNoticeReceipts == nil {
			next.FollowupNoticeReceipts = map[string]followupNoticeReceipt{}
		}
		next.FollowupNoticeReceipts[msg.ClientMessageID] = followupNoticeReceipt{Seq: next.LatestSeq, Author: msg.Caller.Author, MembershipID: msg.Caller.MembershipID, Digest: noticeDigest(msg.Text)}
	}
	result := PostReceipt{RoomIdentity: next.RoomIdentity, Seq: next.LatestSeq, ClientMessageID: msg.ClientMessageID}
	inputs := slices.Clone(msg.Attachments)
	return commitRoomPrepared(r, ctx, next, reply, result, nil, func(candidate *RoomSnapshot) (func(), error) {
		if !remote && candidate.IsDirect && msg.Caller.Kind == "human" && r.bindTaskPlan != nil {
			r.bindTaskPlan(candidate, msg.taskRepository)
		}
		if len(inputs) == 0 {
			return nil, nil
		}
		if r.resolveAttachments == nil {
			return nil, ErrRequest
		}
		attachments, release, err := r.resolveAttachments(attachmentOwner(msg.Caller.Author, msg.Caller.MembershipID), inputs)
		if err != nil {
			return nil, err
		}
		candidate.Messages[len(candidate.Messages)-1].Attachments = attachments
		if bytes+roomMessageBytes(candidate.Messages[len(candidate.Messages)-1]) > maxHistoryBytes {
			release()
			return nil, ErrCapacity
		}
		return release, nil
	})
}

func (r *Room) Clear(ctx actorx.Context, msg ClearMessages, reply actorx.Reply[ClearReceipt]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	if _, err := r.caller(msg.Caller); err != nil || msg.Caller.Kind != "human" {
		return ErrIdentity
	}
	if msg.ThroughSeq > r.state.LatestSeq {
		return ErrRequest
	}
	result := ClearReceipt{RoomIdentity: r.state.RoomIdentity, ClearedThrough: max(msg.ThroughSeq, r.state.ClearedThrough)}
	if msg.ThroughSeq <= r.state.ClearedThrough {
		reply.Complete(result, nil)
		return nil
	}
	for _, p := range r.pages {
		if r.state.InputLog != nil && r.now().Before(p.expires) && p.from < msg.ThroughSeq {
			return ErrBusy
		}
	}
	if r.state.InputLog != nil {
		records := []inputstream.StoredRecord{}
		sizes := map[uint64]int{}
		facts := inputstream.ReleaseSet{Revision: inputstream.Ref("clear_", r.state.Revision, msg.ThroughSeq), Records: map[uint64]inputstream.ReleaseFacts{}}
		partition := roomPartitionRef(r.state.RoomIdentity)
		for _, m := range r.state.Messages {
			if m.Seq > msg.ThroughSeq {
				break
			}
			b, _ := json.Marshal(m)
			sizes[m.Seq] = len(b) + 1
			records = append(records, inputstream.StoredRecord{Location: inputstream.Location{Partition: partition, Seq: m.Seq}, CreatedAt: m.CreatedAt, ReceivedAt: m.CreatedAt})
			pendingEvent := (m.Event != nil || m.Directed != nil) && slices.ContainsFunc(r.state.Members, func(member MemberState) bool {
				return member.ReadThrough < m.Seq && r.state.deliverable(m, MemberIdentity{RoomIdentity: r.state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID})
			})
			facts.Records[m.Seq] = inputstream.ReleaseFacts{Revision: facts.Revision, SourceConfirmed: true, BusinessReleased: true, Skipped: true, InFlight: pendingEvent}
		}
		plan, err := inputstream.PlanReclaim(inputstream.Snapshot{Partition: partition, Revision: r.state.Revision, Through: r.state.LatestSeq, Reclaimed: r.state.ClearedThrough}, inputstream.RoomPolicy(), records, sizes, facts, r.now())
		if err != nil {
			return err
		}
		if plan.Through != msg.ThroughSeq {
			return ErrBusy
		}
	}
	next := r.candidate()
	// Clone the retained suffix so deleted text is no longer held by the slice.
	next.Messages = append([]RoomMessage{}, next.Messages[msg.ThroughSeq-next.ClearedThrough:]...)
	next.ClearedThrough = msg.ThroughSeq
	next.TaskPlans = maps.Clone(next.TaskPlans)
	maps.DeleteFunc(next.TaskPlans, func(seq uint64, _ taskPlanRequest) bool { return seq <= msg.ThroughSeq })
	for i := range next.Members {
		if p := next.ReadProofs[next.Members[i].MembershipID]; p.Segment != nil && msg.ThroughSeq > p.From {
			delete(next.ReadProofs, next.Members[i].MembershipID)
		}
		next.Members[i].ReadThrough = max(next.Members[i].ReadThrough, msg.ThroughSeq)
	}
	return commitRoom(r, ctx, next, reply, result, func() {
		clear(r.pages)
		clear(r.confirmed)
	})
}

func (r *Room) Read(_ actorx.Context, msg ReadMessages) (ReadPage, error) {
	if err := r.identity(msg.RoomIdentity); err != nil {
		return ReadPage{}, err
	}
	i, err := r.caller(msg.Caller)
	if err != nil {
		return ReadPage{}, err
	}
	snapshot := r.state.LatestSeq
	if msg.SnapshotSeq != nil {
		snapshot = *msg.SnapshotSeq
	}
	if snapshot > r.state.LatestSeq || msg.Limit < 0 || msg.Limit > maxMessages || (msg.Mode != ReadUnread && (msg.Peek || msg.Limit != 0)) {
		return ReadPage{}, ErrRequest
	}
	if snapshot < r.state.ClearedThrough {
		return ReadPage{}, ErrReadExpired
	}
	reader := MemberIdentity{RoomIdentity: r.state.RoomIdentity, AgentID: msg.Caller.ID, MembershipID: msg.Caller.MembershipID}
	if msg.PublicTimeline && (msg.Caller.Kind != "human" || msg.Mode == ReadUnread) {
		return ReadPage{}, ErrRequest
	}
	public := msg.PublicTimeline && r.state.Version == collaborationRoomVersion
	subscribed := msg.SubscriptionPreview && i >= 0 && r.state.Members[i].Participation == ParticipationWorker
	from, remaining := uint64(0), 0
	switch msg.Mode {
	case ReadAll:
		if msg.After != nil || msg.Latest != 0 {
			return ReadPage{}, ErrRequest
		}
	case ReadLatest:
		if msg.After != nil || msg.Latest <= 0 || msg.Latest > maxMessages {
			return ReadPage{}, ErrRequest
		}
		if subscribed || public {
			matched := 0
			for j := int(snapshot-r.state.ClearedThrough) - 1; j >= 0; j-- {
				m := r.state.Messages[j]
				if public && r.state.publicMessage(m) || subscribed && r.state.deliverable(m, reader) {
					matched++
					if matched == msg.Latest {
						from = m.Seq - 1
						break
					}
				}
			}
		} else if uint64(msg.Latest) < snapshot {
			from = snapshot - uint64(msg.Latest)
		}
	case ReadRange:
		if msg.After == nil || msg.Latest != 0 {
			return ReadPage{}, ErrRequest
		}
		from = *msg.After
	case ReadUnread:
		if i < 0 || msg.Latest != 0 {
			return ReadPage{}, ErrRequest
		}
		from = r.state.Members[i].ReadThrough
		if p := r.state.ReadProofs[msg.Caller.MembershipID]; p.Segment != nil {
			if !msg.Peek {
				return ReadPage{}, ErrBusy
			}
			if msg.After == nil {
				snapshot = min(snapshot, p.Snapshot)
			}
		}
		if msg.After != nil {
			if msg.Peek && msg.SnapshotSeq != nil && *msg.After >= from {
				from = *msg.After
			} else if *msg.After != from {
				return ReadPage{}, ErrReadExpired
			}
		}
		remaining = msg.Limit
		if remaining == 0 {
			remaining = 20
		}
		if !msg.Peek {
			if r.writeErr != nil {
				return ReadPage{}, r.writeErr
			}
			if r.confirming == msg.Caller.MembershipID {
				return ReadPage{}, ErrBusy
			}
			if p, exists := r.pages[msg.Caller.MembershipID]; exists && r.now().Before(p.expires) {
				return ReadPage{}, ErrBusy
			}
		}
	default:
		return ReadPage{}, ErrRequest
	}
	if from > snapshot {
		return ReadPage{}, ErrRequest
	}
	from = max(from, r.state.ClearedThrough)
	if i >= 0 {
		from = max(from, r.state.Members[i].JoinedAfter)
		if from > snapshot {
			return ReadPage{}, ErrReadExpired
		}
	}
	page := ReadPage{
		RoomIdentity: r.state.RoomIdentity, MembershipID: msg.Caller.MembershipID,
		Revision: r.state.Revision, SnapshotSeq: snapshot, FromExclusive: from,
		ScannedThrough: from, ClearedThrough: r.state.ClearedThrough, Messages: make([]RoomMessage, 0),
	}
	if public {
		start := uint64(0)
		for _, m := range r.state.Messages[:snapshot-r.state.ClearedThrough] {
			if r.state.publicMessage(m) {
				start = m.Seq
				break
			}
		}
		page.TimelineStart = &start
	}
	if i >= 0 {
		page.UnreadCount, _ = r.unread(r.state.Members[i])
	}
	bytes := 0
	for _, m := range r.state.Messages[from-r.state.ClearedThrough : snapshot-r.state.ClearedThrough] {
		self := public && !r.state.publicMessage(m) || !roomVisible(m, msg.Caller, msg.Mode != ReadUnread) || (msg.Mode == ReadUnread || subscribed) && !r.state.deliverable(m, reader)
		if !self {
			if len(page.Messages) == maxPageMessages || bytes+roomMessageBytes(m) > maxPageBytes {
				break
			}
			// Only the public projection omits internal references. Keep links
			// to public messages outside this page and to cleared history.
			if public && m.ReplyTo > r.state.ClearedThrough && !r.state.publicMessage(r.state.Messages[m.ReplyTo-r.state.ClearedThrough-1]) {
				m.ReplyTo = 0
			}
			if i >= 0 {
				m = r.state.memberMessage(m, reader)
			}
			m.Attachments = slices.Clone(m.Attachments)
			page.Messages = append(page.Messages, m)
			bytes += roomMessageBytes(m)
			if msg.Mode == ReadUnread {
				remaining--
			}
		}
		page.ScannedThrough = m.Seq
		if msg.Mode == ReadUnread && remaining == 0 {
			break
		}
	}
	page.NextAfter = page.ScannedThrough
	page.Remaining = remaining
	page.HasMore = page.ScannedThrough < snapshot && (msg.Mode != ReadUnread || remaining > 0)
	if msg.Mode == ReadUnread && !msg.Peek && page.ScannedThrough > from {
		id, err := newOpaqueID()
		if err != nil {
			return ReadPage{}, err
		}
		page.ReadReceipt = id
		page.ExpiresAt = r.now().Add(readReceiptTTL)
		seqs := make([]uint64, 0, len(page.Messages))
		for _, message := range page.Messages {
			seqs = append(seqs, message.Seq)
		}
		r.pages[msg.Caller.MembershipID] = pendingRead{id: id, from: from, through: page.ScannedThrough, expires: page.ExpiresAt, snapshot: snapshot, entries: seqs}
		delete(r.confirmed, msg.Caller.MembershipID)
	}
	return page, nil
}

func (r *Room) Confirm(ctx actorx.Context, msg ConfirmRead, reply actorx.Reply[ReadConfirmation]) error {
	if err := r.writable(msg.RoomIdentity); err != nil {
		return err
	}
	i, err := r.member(msg.AgentID, msg.MembershipID)
	if err != nil {
		return err
	}
	if msg.ReadReceipt == "" {
		return ErrReadExpired
	}
	if previous, ok := r.confirmed[msg.MembershipID]; ok && previous.ReadReceipt == msg.ReadReceipt {
		reply.Complete(previous, nil)
		return nil
	}
	p, ok := r.pages[msg.MembershipID]
	if !ok || p.id != msg.ReadReceipt || !r.now().Before(p.expires) || p.from != r.state.Members[i].ReadThrough {
		return ErrReadExpired
	}
	next := r.candidate()
	next.Members[i].ReadThrough = p.through
	// Count against the current committed history, including arrivals after the
	// page snapshot. Those arrivals are never covered by this confirmation.
	m := next.Members[i]
	count, _ := r.unread(m)
	result := ReadConfirmation{MemberIdentity: msg.MemberIdentity, ReadReceipt: p.id, ReadThrough: p.through, UnreadCount: count, Revision: next.Revision + 1}
	proof := roomReadProof{Confirmation: result, From: p.from, Snapshot: p.snapshot, Entries: p.entries}
	proof.Digest = proof.digest()
	if next.ReadProofs == nil {
		next.ReadProofs = make(map[string]roomReadProof)
	}
	next.ReadProofs[msg.MembershipID] = proof
	err = commitRoom(r, ctx, next, reply, result, func() {
		delete(r.pages, msg.MembershipID)
		r.confirmed[msg.MembershipID] = result
	})
	if err == nil {
		r.confirming = msg.MembershipID
	}
	return err
}

func (r *Room) identity(id RoomIdentity) error {
	if id != r.state.RoomIdentity {
		return ErrIdentity
	}
	return nil
}

func (r *Room) writable(id RoomIdentity) error {
	if err := r.identity(id); err != nil {
		return err
	}
	if r.writeErr != nil {
		return r.writeErr
	}
	if r.committing {
		return ErrBusy
	}
	return nil
}

func (r *Room) member(agentID, membershipID string) (int, error) {
	for i, m := range r.state.Members {
		if m.AgentID == agentID && m.MembershipID == membershipID {
			return i, nil
		}
	}
	return -1, ErrIdentity
}

func (r *Room) caller(c Caller) (int, error) {
	if !validText(c.ID) {
		return -1, ErrIdentity
	}
	if c.Kind == "human" && c.MembershipID == "" {
		return -1, nil
	}
	if c.Kind == "agent" {
		return r.member(c.ID, c.MembershipID)
	}
	return -1, ErrIdentity
}

func (r *Room) unread(m MemberState) (int, uint64) {
	count, newest := 0, uint64(0)
	for _, message := range r.state.Messages[m.ReadThrough-r.state.ClearedThrough:] {
		if r.state.deliverable(message, MemberIdentity{RoomIdentity: r.state.RoomIdentity, AgentID: m.AgentID, MembershipID: m.MembershipID}) {
			count++
			newest = message.Seq
		}
	}
	return count, newest
}

func (r *Room) memberInfo(m MemberState) MemberInfo {
	count, newest := r.unread(m)
	return MemberInfo{MemberState: m, UnreadCount: count, NewestUnreadSeq: newest, Attached: !r.targets[m.MembershipID].IsZero()}
}

func (r *Room) candidate() RoomSnapshot {
	next := r.state
	next.Messages, next.Members = cloneRoomLogMessages(next.Messages), slices.Clone(next.Members)
	next.FollowupNoticeReceipts = maps.Clone(next.FollowupNoticeReceipts)
	next.ReadProofs = maps.Clone(next.ReadProofs)
	return next
}

func commitRoom[R any](r *Room, ctx actorx.Context, next RoomSnapshot, reply actorx.Reply[R], result R, install func()) error {
	return commitRoomPrepared(r, ctx, next, reply, result, install, nil)
}
func commitRoomPrepared[R any](r *Room, ctx actorx.Context, next RoomSnapshot, reply actorx.Reply[R], result R, install func(), prepare func(*RoomSnapshot) (func(), error)) error {
	if next.Revision == math.MaxUint64 {
		return ErrCapacity
	}
	next.Revision++
	save := r.save
	r.committing = true
	// Request cancellation cannot roll back a commit. Owner shutdown still
	// cancels the task, and Wait joins any file operation already in progress.
	_, err := actorx.StartTask(ctx.WithContext(context.WithoutCancel(ctx)),
		func(ctx context.Context) (struct{}, error) {
			if err := ctx.Err(); err != nil {
				return struct{}{}, err
			}
			if prepare != nil {
				release, err := prepare(&next)
				if err != nil {
					return struct{}{}, err
				}
				if release != nil {
					defer release()
				}
			}
			return struct{}{}, save(next)
		},
		func(_ struct{}, err error) bool {
			r.committing = false
			r.confirming = ""
			if err != nil {
				if errors.Is(err, ErrCommitUnknown) {
					r.writeErr = err
				}
				if r.observeMembers != nil {
					r.observeMembers()
				}
				var zero R
				reply.Complete(zero, err)
				return true
			}
			messagesChanged := r.state.LatestSeq != next.LatestSeq || r.state.ClearedThrough != next.ClearedThrough
			r.state = next
			if install != nil {
				install()
			}
			// List exposes the installed revision and the end of committing even
			// when only a receipt changed. Message notices still require real data.
			if r.observeMembers != nil {
				r.observeMembers()
			}
			if messagesChanged && r.observeMessages != nil {
				r.observeMessages()
			}
			r.queueNotifications()
			r.dispatchNotifications()
			reply.Complete(result, nil)
			return true
		}, nil,
	)
	if err != nil {
		r.committing = false
	}
	return err
}
