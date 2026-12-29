package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func (m *roomManager) supportsRemoteText(id MemberIdentity, source notification.SourceID, platformID string) bool {
	// A server opt-in names one exact membership and connection. A saved
	// subscription still owns the account, group range and current version.
	adapter := m.notificationAdapters[source]
	return m.remoteDirectEnabled() && !m.config.hostTools.restricted && m.config.access.config.Deployment.Mode != "multi-user" &&
		adapter.SupportsRemoteText != nil && adapter.AcceptRemoteText != nil && platformID != "" &&
		adapter.SupportsRemoteText(id.RoomIdentity, platformMemberTarget(id), platformID) &&
		environmentValue(m.config.environment, "TEAMX_REMOTE_MEMBER_NOTIFICATIONS") == id.MembershipID+"/"+platformID
}

func (m *roomManager) privateRecipient(id MemberIdentity, source notification.SourceID, platformID string, check func() bool) func(MemberState) bool {
	return func(v MemberState) bool {
		if canReceiveNotifications(v) {
			return true
		}
		if v.Runner.MemberMaterials && !v.Runner.UnifiedDM || !m.supportsRemoteText(id, source, platformID) ||
			!v.Runner.validRemoteMember(true, id.AgentID) || v.Runner.MemberReads && !v.Runner.MemberSends {
			return false
		}
		svc, _ := m.runtimeServiceLocked(id.RoomIdentity)
		if svc == nil || !svc.isDirect || !svc.unifiedInputs || svc.collaborationRun != nil {
			return false
		}
		f := svc.dshProfiles[v.Runner.Profile].remote
		return f != nil && f.member == id && f.device == v.Runner.Device && f.canSelect() && (check == nil || check())
	}
}

func (f *remoteFactory) canSelect() bool {
	if f.proxy == nil || f.materials && !f.unifiedDM || f.memberReads && !f.memberSends {
		return false
	}
	st := f.status()
	caps := st.MemberInput()
	return caps.PrivateNotifications && f.accepts(st) && (!f.memberSends || caps.NotificationSend && f.manager.memberSendsAvailable())
}

// This is an observation, never an independent grant. Recheck the saved
// membership, subscription and account at each live operation boundary.
type privateInboxAccess struct {
	member       MemberIdentity
	source       notification.SourceID
	subscription string
	version      uint64
	binding      notification.AccountBinding
	transfer     bool
}

func (f *remoteFactory) privateAccess() (*privateInboxAccess, error) {
	m := f.manager
	if m == nil || m.notifications == nil {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	target := platformMemberTarget(f.member)
	var access *privateInboxAccess
	for _, meta := range m.notifications.MetadataLocked(f.member.RoomIdentity) {
		if meta.Target != target || meta.Retired || !meta.Enabled {
			continue
		}
		source := meta.Key.Source
		// One exact private subscription is supported. Never silently
		// choose between subscriptions or drop one on capability loss.
		if access != nil || !m.supportsRemoteText(f.member, source, meta.PlatformID) || !f.canSelect() {
			return nil, link.ErrAuthorization
		}
		sub, err := m.currentRangeObservationLocked(f.member.RoomIdentity, source, meta.PlatformID, target)
		if err != nil {
			return nil, err
		}
		adapter := m.notificationAdapters[source]
		if sub == nil || !adapter.AcceptRemoteText(sub.State, nil) || !sub.Config.Enabled || sub.Retired || sub.Config.Target != target || sub.SubscriptionID == "" ||
			sub.SubscriptionID != meta.Key.SubscriptionID || sub.SubscriptionVersion != meta.Version {
			return nil, link.ErrAuthorization
		}
		acc, _, err := m.resolvePlatformAccountLocked(f.member.RoomIdentity, meta.PlatformID, source.Provider)
		if err != nil || accountBinding(acc) != sub.Binding {
			return nil, link.ErrAuthorization
		}
		access = &privateInboxAccess{f.member, source, sub.SubscriptionID, sub.SubscriptionVersion, sub.Binding, adapter.RemoteTextTransfer}
	}
	return access, nil
}

func (a *privateInboxAccess) allows(e InboxEntry, rec inputstream.StoredRecord) bool {
	src := e.Item.Source
	account := a.binding.Account
	return e.MemberIdentity == a.member && e.Item.Route.Target == platformMemberTarget(a.member) && e.Item.Route.Valid(a.version) &&
		src.Provider == a.source.Provider && src.Channel == a.source.Channel && src.SubscriptionID == a.subscription &&
		src.Instance == account.Instance && src.Reference.AccountTenant == account.Tenant && src.Reference.RecipientID == account.ID &&
		rec.Group.Precision == "context" && rec.Group.Subscription == a.subscription
}

func onlyRoomPending(d inputstream.Directory) bool {
	return d.Pending == 1 && len(d.Streams) == 1 && d.Streams[0].Kind == "room"
}

// Direct delivery uses the same bound Room read and native page proof.
// With no other input the proof itself releases work, without a selection turn.
func (t *remoteTurn) prepareMemberInput(ctx context.Context, job *link.Job, saved *memberCheckpoint, caps link.MemberInput) error {
	s := t.input()
	if s.roomDirectory == nil {
		return nil
	}
	mixed := s.private != nil && !onlyRoomPending(*s.roomDirectory)
	if t.memberSends && !caps.NotificationSend || mixed && !caps.Selection {
		return link.ErrAuthorization
	}
	// An attachment cannot cross the text-only Inbox callback. Drain the
	// frozen Room snapshot in order, offering notifications only on its last page.
	if t.unifiedDM && s.roomAttachments {
		page, err := s.peekRoom(ctx, &s.roomThrough, 1)
		if err != nil {
			return err
		}
		if len(page.Messages) != 1 {
			return ErrIdentity
		}
		if page.ScannedThrough < page.SnapshotSeq {
			return nil
		}
	}
	if saved != nil && saved.More && (!t.unifiedDM || saved.Inbox) {
		// A multi-page read retains its original transport and upper bound.
		if !saved.Inbox {
			return nil
		}
		if !caps.Inbox {
			return link.ErrAuthorization
		}
	} else {
		if !caps.Inbox {
			return nil
		}
		mode := link.AdvanceRoom
		if !t.unifiedDM || !s.roomAttachments {
			var err error
			mode, err = s.roomSelection(ctx)
			if err != nil {
				return err
			}
			if mode == link.AdvanceRoom && (t.memberSends || t.preferAdvance == nil || !t.preferAdvance(*s.roomDirectory)) {
				mode = link.RequiredRoom
			}
		}
		if s.service.isDirect && s.private == nil && saved == nil && onlyRoomPending(*s.roomDirectory) && s.inputWorkID() != "" {
			job.RunningInput, t.runningInput = caps.RunningInput, caps.RunningInput
			if job.RunningInput {
				// Live model authorization stays bound to the original job
				// even after the supplemental page gets its own receipt Call.
				t.rootCall = job.Call
			}
			if caps.WorkRecovery {
				job.Work = s.inputWorkID()
			}
		}
		if mixed {
			job.Selection, t.selection, t.rootCall = mode, mode, job.Call
		} else if mode == link.AdvanceRoom {
			return nil
		}
	}
	data, err := json.Marshal(s.roomDirectory)
	if err != nil {
		return err
	}
	job.Inbox = new(string(data))
	t.inbox = true
	return nil
}

func plainHumanText(m RoomMessage) bool {
	return validHumanEvidence(m) && len(m.Attachments) == 0
}

// Peek has no Call, reservation or receipt. Room.Read owns both the default
// limit and the byte budget. HasMore alone is false at the count limit.
func (s *inputSession) roomSelection(ctx context.Context) (string, error) {
	page, err := s.peekRoom(ctx, &s.startSeq, 0)
	if err != nil {
		return "", err
	}
	if len(page.Messages) == 0 {
		return link.OptionalInput, nil
	}
	if !s.service.isDirect || page.ScannedThrough != page.SnapshotSeq {
		return link.RequiredRoom, nil
	}
	for _, msg := range page.Messages {
		if !plainHumanText(msg) {
			return link.RequiredRoom, nil
		}
	}
	if len(page.Messages) == 1 {
		if _, complete := s.service.workRequestPreview(page.Messages[0]); !complete {
			return link.RequiredRoom, nil
		}
	} else {
		if s.roomDirectory == nil || !onlyRoomPending(*s.roomDirectory) {
			return link.RequiredRoom, nil
		}
		room, err := s.storage.store.LoadRoom()
		if err != nil {
			return "", err
		}
		// JSON escaping and metadata can expand a page of short texts.
		content := s.service.roomInputContent(room, s.storage.id, page.Messages, 0)
		body, err := s.renderInputPage(inputstream.ReadAttempt{Stream: roomStreamRef(s.storage.id)}, content)
		if err != nil || len(body) > maxPageBytes {
			return link.RequiredRoom, nil
		}
	}
	return link.AdvanceRoom, nil
}

func (s *inputSession) pendingDirectory(ctx context.Context) (string, error) {
	v, err := s.listInputStreams(ctx, []byte("{}"))
	if err != nil {
		return "", err
	}
	d, ok := v.(inputstream.Directory)
	if !ok || d.Stop != "" {
		return "", inputstream.ErrCapacity
	}
	data, err := json.Marshal(d)
	return string(data), err
}

func (s *inputSession) checkPrivateStream(ctx context.Context, stream string) error {
	s.knownMu.Lock()
	_, shown := s.known[stream]
	s.knownMu.Unlock()
	if !shown {
		return ErrIdentity
	}
	if stream == roomStreamRef(s.storage.id) {
		return nil
	}
	p := s.storage
	return p.run(ctx, "private_stream", func(context.Context) error {
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		entries, err := p.repository.PendingStream(s.execution, stream)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return ErrIdentity
		}
		for _, l := range entries {
			entry, err := p.store.businessInputLocked(p.id, 0, &l)
			if err != nil {
				return err
			}
			_, snap, err := p.repository.Locate(l)
			if err != nil {
				return err
			}
			rec, err := p.repository.Read(snap, l)
			if err != nil || !s.private.allows(entry, rec) {
				return ErrIdentity
			}
			if c := entry.Item.Content; c != nil && (c.Truncated || c.MetadataTruncated || len(c.Attachments) > 0) {
				return errors.New("private input requires complete text without attachments")
			}
		}
		return nil
	})
}

// The ordinary attachment path requires a platform tool binding. A private
// text subscription instead rechecks the original saved material and its
// exact authorization on both delivery and receipt. No download is allowed.
func (s *inputSession) checkPrivateMaterials(ctx context.Context, notices []materialNotice) error {
	p := s.storage
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	for _, n := range notices {
		if n.request.Local || len(n.images.Images) > 0 || n.request.ServiceInfo != s.service.info {
			return fmt.Errorf("notice mismatch: %w", ErrIdentity)
		}
		saved, err := p.store.inputSourceLocked(p.id, n.request.SourceRef)
		if err != nil || saved.Location == nil {
			return fmt.Errorf("private input location unavailable: %w", ErrIdentity)
		}
		if err = p.store.authorizeInputLocationLocked(p.id, s.execution.Turn, *saved.Location); err != nil {
			return err
		}
		e, err := p.store.businessInputLocked(p.id, 0, saved.Location)
		if err != nil || e.Item.Source != n.source || e.Item.Text != n.text || inputSourceRef(e) != n.request.SourceRef {
			return fmt.Errorf("source mismatch: %w", ErrIdentity)
		}
	}
	return ctx.Err()
}

// Only a matching device exit before work release can turn an interrupted
// selection into a continuation. The coordinator still owns all Call bindings
// here. Save a commitment to the same ordered proofs Work retains at close.
func (t *remoteTurn) rememberSelection(ctx context.Context) bool {
	s, p := t.input(), t.state.Page
	if t.selected || t.requested || p == nil || !p.Selecting || !p.Confirmed || p.Work == "" || p.Work != s.inputWorkID() || s.private == nil {
		return false
	}
	state, err := s.inputState(ctx)
	if err != nil || state.SelectionDone || len(state.Attempts) == 0 || len(state.Calls) != len(state.Attempts) {
		return false
	}
	last := state.Attempts[len(state.Attempts)-1]
	if last.Request.ID != p.Call || last.HasMore != p.More {
		return false
	}
	for _, a := range state.Attempts {
		b, ok := state.Calls[a.Request.ID]
		if !ok || b.Request != a.Request || b.Stream != a.Stream || a.Execution != s.execution || a.Phase != "settled" || !a.Received || len(a.Entries) == 0 {
			return false
		}
	}
	store := s.storage.store
	store.mu.Lock()
	defer store.mu.Unlock()
	w, err := s.storage.loadContinuationLocked()
	if err != nil || w.CurrentExecution != s.execution || w.WorkID != p.Work || w.Origin.Execution != s.execution || len(w.Pages) != len(state.Attempts) || s.storage.captureContinuationEvidenceLocked(&w) != nil {
		return false
	}
	p.PendingOperation, p.PendingRequest, p.PendingPage = t.state.Operation, t.state.Request, last.ID
	p.SelectionDigest = p.selectionDigest(w, s.private)
	if !p.matchesSelection(w, s.private) {
		p.PendingOperation, p.PendingRequest, p.PendingPage, p.SelectionDigest = "", "", "", ""
		return false
	}
	return true
}

// Bind the last Call and its delivery mode to the original subscription,
// ordered receipts and pre-release exit. Work remains the sole page owner.
func (p memberCheckpoint) selectionDigest(w workContinuation, a *privateInboxAccess) string {
	p.SelectionDigest = ""
	return link.Digest([]any{p, a.member, a.source, a.subscription, a.version, a.binding, w.Origin, w.Pages})
}

func (p memberCheckpoint) matchesSelection(w workContinuation, a *privateInboxAccess) bool {
	if !p.Selecting || a == nil || !p.Confirmed || p.Work != w.WorkID || w.Closure != nil || len(w.Pages) == 0 ||
		p.SelectionDigest != p.selectionDigest(w, a) || w.Pages[len(w.Pages)-1].ID != p.PendingPage {
		return false
	}
	for i, page := range w.Pages {
		if page.Execution != w.Origin.Execution || page.Shared != nil || page.Evidence == nil || !page.Evidence.Received || len(page.Locations) == 0 {
			return false
		}
		if i == 0 && (page.Kind != "room" || page.Snapshot.Through != p.Through) {
			return false
		}
	}
	return true
}

func (t *remoteTurn) resumeSelection(ctx context.Context, job *link.Job, p *memberCheckpoint, caps link.MemberInput) error {
	s := t.input()
	if !job.Resume || p.PendingOperation == "" || !caps.SelectionRecovery || s.private == nil || p.Work != s.inputWorkID() {
		return errors.New("private input selection interrupted; reconcile the original operation before continuing")
	}
	store := s.storage.store
	store.mu.Lock()
	w, err := s.storage.loadContinuationLocked()
	store.mu.Unlock()
	if err != nil {
		return err
	}
	if w.CurrentExecution != s.execution || w.Origin.Execution.Generation != job.Binding.Generation || !p.matchesSelection(w, s.private) {
		return ErrIdentity
	}
	if err := t.checkDirectReceipt(p, w); err != nil {
		return err
	}
	job.Call = p.Call
	job.Recovery = p.recovery(job.Binding.Generation, link.ErrMemberWorkPending.Error(), p.Body)
	t.beginSelectionRecovery(job, p.Inbox)
	t.requested = true
	t.more = p.More
	if last := w.Pages[len(w.Pages)-1]; p.More && last.Kind == "" {
		t.remainingStream = last.Stream
		if err := s.checkPrivateStream(ctx, last.Stream); err != nil {
			return err
		}
	}
	s.roomThrough = s.startSeq
	t.page = &agent.RoomPage{Call: p.Call, Confirm: func(ctx context.Context, call, body string) error {
		if call != p.Call || link.Fingerprint(body) != p.Body {
			return ErrIdentity
		}
		return t.authorizeMemberRecovery(ctx)
	}}
	return t.authorizeMemberRecovery(ctx)
}

func (t *remoteTurn) beginSelectionRecovery(job *link.Job, read bool) {
	job.Inbox = new(string)
	job.Selection = link.AdvanceRoom
	if read {
		job.Selection = link.RequiredRoom
	}
	t.inbox, t.selection, t.rootCall = true, job.Selection, job.Call
}

// Recheck only exact locations from confirmed Work pages. Never expand the
// member's ordinary History scope or use the newest body of a retained stream.
func (s *inputSession) privateHistoryEntry(l inputstream.Location) (InboxEntry, error) {
	p := s.storage
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	_, snap, err := p.repository.Locate(l)
	if err != nil {
		return InboxEntry{}, err
	}
	rec, err := p.repository.Read(snap, l)
	if err != nil {
		return InboxEntry{}, err
	}
	entry, err := p.store.businessInputLocked(p.id, 0, &l)
	if err != nil || !s.private.allows(entry, rec) {
		return InboxEntry{}, errHistoryAccess
	}
	ad, err := p.store.inboxAdmissionLocked(entry)
	if err != nil || !ad.Verified || ad.Decision != notification.AdmissionAllow {
		return InboxEntry{}, errHistoryAccess
	}
	if c := entry.Item.Content; c != nil && (c.Truncated || c.MetadataTruncated || len(c.Attachments) > 0) {
		return InboxEntry{}, errHistoryAccess
	}
	return entry, nil
}

// A replacement session may adopt one complete text request and its
// confirmed private notifications. Never infer a transfer from missing
// history, a partially read page, or a previous recovery attempt.
func (p memberCheckpoint) transferableSelection(w workContinuation, a *privateInboxAccess, from string, missing bool, turn uint64) bool {
	if a == nil || !a.transfer || missing || p.More || w.Origin.Execution.Generation != from || w.Origin.Execution.Turn != turn || !p.matchesSelection(w, a) {
		return false
	}
	if len(w.Pages[0].Locations) != 1 || w.Pages[0].Through != p.Through {
		return false
	}
	for _, page := range w.Pages[1:] {
		if page.Kind != "" {
			return false
		}
	}
	return true
}

func (s *inputSession) limitPrivateSelection(ctx context.Context) error {
	return s.mutateInput(ctx, func(r *inputstream.Repository) error {
		w, err := s.storage.loadContinuationLocked()
		if err != nil {
			return err
		}
		if w.WorkID != s.inputWorkID() || w.CurrentExecution != s.execution || w.Closure != nil {
			return ErrIdentity
		}
		if w.Origin.Execution == s.execution {
			return nil
		}
		return r.LimitSelection(s.execution, w.Origin.Private)
	})
}

// Only a completed initial receipt and an actual working tool boundary
// qualify. A second update or a later arrival stays with normal scheduling.
func (t *remoteTurn) canReadUpdate() bool {
	p := t.state.Page
	return t.runningInput && t.usedTool && t.workEnabled() && t.page != nil && p != nil && p.Confirmed &&
		!p.More && p.Call == t.page.Call && !p.AfterWork && p.Work == t.input().inputWorkID() && p.Through == t.input().startSeq
}

func (t *remoteTurn) roomUpdate(ctx context.Context, call string) (link.Reply, error) {
	var v link.Reply
	if !t.canReadUpdate() || call != t.page.Call {
		return v, ErrIdentity
	}
	if t.update == nil {
		s := t.input()
		state, err := s.storage.store.LoadRoom()
		if err != nil {
			return v, err
		}
		u, err := s.inputUpdates(state, s.roomThrough)
		if err != nil || u.Status != "updated" {
			return v, err
		}
		through, err := strconv.ParseUint(u.Through, 10, 64)
		if err != nil {
			return v, err
		}
		// This contract covers a single plain-text DM. Never skip an
		// intervening entry, expand History or move a platform snapshot.
		page, err := s.peekRoom(ctx, &through, 0)
		if err != nil || len(page.Messages) != 1 || page.Messages[0].Seq != through || !plainHumanText(page.Messages[0]) {
			return v, err
		}
		t.update = &link.RoomUpdate{Call: rand.Text(), Stream: u.Stream, Through: through}
	}
	if err := t.memberAuthorized(ctx); err != nil {
		return v, err
	}
	v.Update = t.update
	return v, nil
}
