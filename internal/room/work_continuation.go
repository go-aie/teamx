package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
)

const (
	workContinuationVersion   = 1
	workContinuationPages     = 256
	workContinuationLocations = 4096
	workContinuationBytes     = 1 << 20
)

var errWorkContextCapacity = errors.New("work_context_capacity")

// Input context and retention, never an execution or business-result authority.
type workContinuation struct {
	Version int `json:"version"`
	MemberIdentity
	Revision           uint64                   `json:"revision"`
	Checksum           string                   `json:"checksum"`
	WorkID             string                   `json:"work_id"`
	Origin             workContinuationOrigin   `json:"origin"`
	CurrentExecution   inputstream.Execution    `json:"current_execution"`
	AutoResumeAttempts int                      `json:"auto_resume_attempts,omitempty"`
	NextAt             time.Time                `json:"next_at,omitempty"`
	RetryGrants        uint64                   `json:"retry_grants,omitempty"`
	LastRetryAt        time.Time                `json:"last_retry_at,omitempty"`
	Pages              []workContinuationPage   `json:"pages"`
	Closure            *workContinuationClosure `json:"closure,omitempty"`
}

type workContinuationOrigin struct {
	Execution inputstream.Execution           `json:"execution"`
	Room      inputstream.Snapshot            `json:"room"`
	Private   map[string]inputstream.Snapshot `json:"private"`
}

type workContinuationPage struct {
	Segment   *inputstream.TextSegment `json:"segment,omitempty"`
	Provider  string                   `json:"provider,omitempty"`
	Shared    *inputstream.SharedPage  `json:"shared,omitempty"`
	ID        string                   `json:"page_id"`
	Execution inputstream.Execution    `json:"execution"`
	Kind      string                   `json:"kind,omitempty"`
	Stream    string                   `json:"stream_ref"`
	Snapshot  inputstream.Snapshot     `json:"snapshot"`
	Locations []inputstream.Location   `json:"locations"`
	From      uint64                   `json:"from"`
	Through   uint64                   `json:"through"`
	// Evidence is copied from the original coordinator before Begin replaces it.
	// A candidate has no Evidence. A high cursor is never delivery evidence.
	Evidence *workPageEvidence `json:"evidence,omitempty"`
}
type workPageEvidence struct {
	Proof           string `json:"proof"`
	ResultDigest    string `json:"result_digest"`
	ReceiptRequired bool   `json:"receipt_required,omitempty"`
	Received        bool   `json:"received,omitempty"`
}
type workContinuationClosure struct {
	Execution    inputstream.Execution `json:"execution"`
	EndKind      string                `json:"end_kind"`
	StopRevision uint64                `json:"stop_revision,omitempty"`
}

func validWorkGeneration(s string) bool {
	return validText(s) && len(s) <= 255 && filepath.Base(s) == s && s != "." && s != ".."
}

func workChecksum(v workContinuation) string {
	v.Checksum = ""
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func workExecution(t *TurnRecord) inputstream.Execution {
	return inputstream.Execution{Generation: t.WorkGeneration, Turn: t.Number}
}
func (v workContinuation) validate(id MemberIdentity) error {
	if v.Version != workContinuationVersion || v.MemberIdentity != id || v.Revision == 0 || !validText(v.WorkID) || v.Checksum != workChecksum(v) || !validWorkGeneration(v.Origin.Execution.Generation) || v.Origin.Execution.Turn == 0 || !validWorkGeneration(v.CurrentExecution.Generation) || v.CurrentExecution.Turn < v.Origin.Execution.Turn || v.Origin.Room.Partition != roomPartitionRef(id.RoomIdentity) || v.Origin.Room.Reclaimed > v.Origin.Room.Through {
		return fmt.Errorf("%w: invalid continuation identity, revision or checksum", ErrInvalid)
	}
	if v.AutoResumeAttempts < 0 || v.AutoResumeAttempts > 3 || (v.RetryGrants == 0) != v.LastRetryAt.IsZero() {
		return ErrInvalid
	}
	pages := map[string]bool{}
	locations := map[inputstream.Location]bool{}
	for provider, bound := range v.Origin.Private {
		if !validText(provider) || bound.Partition != inputstream.PrivatePartitionRef(inputMember(id), provider) || bound.Reclaimed > bound.Through {
			return ErrIdentity
		}
	}
	for _, p := range v.Pages {
		limit := inputstream.PlatformReadLimit
		if p.Segment != nil && (p.Kind != "room" || len(p.Locations) != 1 || !validRoomSegment(p.Segment) || p.Evidence != nil && !p.Evidence.ReceiptRequired) {
			return ErrInvalid
		}
		if p.Kind == "room" {
			limit = 100
		}
		if len(p.Locations) > limit {
			return ErrInvalid
		}
		if !validText(p.ID) || pages[p.ID] || !validText(p.Stream) || !validWorkGeneration(p.Execution.Generation) || p.Execution.Turn < v.Origin.Execution.Turn || p.Execution.Turn > v.CurrentExecution.Turn || p.From > p.Through || p.Through > p.Snapshot.Through || p.Snapshot.Reclaimed > p.From || (p.Kind != "" && p.Kind != "room" && p.Kind != "shared") {
			return ErrInvalid
		}
		if p.Kind == "room" && (p.Snapshot.Partition != v.Origin.Room.Partition || p.Stream != roomStreamRef(id)) {
			return ErrIdentity
		}
		if p.Kind == "" {
			provider := p.Provider
			if provider == "" {
				for name, bound := range v.Origin.Private {
					if bound.Partition == p.Snapshot.Partition {
						provider = name
					}
				}
			}
			if !validText(provider) || p.Snapshot.Partition != inputstream.PrivatePartitionRef(inputMember(id), provider) {
				return ErrIdentity
			}
		} else if p.Provider != "" {
			return ErrInvalid
		}
		if (p.Kind == "shared") != (p.Shared != nil) {
			return ErrInvalid
		}
		if shared := p.Shared; shared != nil {
			q := shared.Request
			if q.Member != inputMember(id) || q.Execution != p.Execution || q.Page != p.ID || q.Partition != p.Snapshot.Partition || shared.Snapshot != p.Snapshot || shared.Request.From != p.From || shared.Through != p.Through || !slices.Equal(shared.Entries, p.Locations) || !validText(q.Grant) || !validText(shared.Digest) || p.Stream != inputstream.SharedStreamRef(q.Inbox, q.Member, q.Grant, q.Stream) {
				return ErrIdentity
			}
		}
		pages[p.ID] = true
		last := p.From
		for _, l := range p.Locations {
			if l.Partition != p.Snapshot.Partition || l.Seq <= last || l.Seq > p.Through {
				return ErrInvalid
			}
			last = l.Seq
			locations[l] = true
		}
		if e := p.Evidence; e != nil {
			digest, err := hex.DecodeString(e.ResultDigest)
			a := inputstream.ReadAttempt{Segment: p.Segment, ResultDigest: e.ResultDigest, ID: p.ID, Execution: p.Execution, Stream: p.Stream, Snapshot: p.Snapshot, From: p.From, Through: p.Through, Entries: p.Locations}
			if e.Proof != a.Proof() || err != nil || len(digest) != 32 || e.ReceiptRequired && !e.Received {
				return ErrInvalid
			}
		}
	}
	if len(v.Pages) > workContinuationPages || len(locations) > workContinuationLocations {
		return errWorkContextCapacity
	}
	if c := v.Closure; c != nil && (c.Execution != v.CurrentExecution || c.EndKind != "end_turn" && c.EndKind != "refusal" && c.EndKind != "user_stop" || (c.EndKind == "user_stop") != (c.StopRevision > 0) || c.StopRevision >= v.Revision || len(v.Pages) != 0) {
		return ErrInvalid
	}
	return nil
}

// Caller holds Store.mu and runs in the member input owner.
func (p *platformInputStorage) loadContinuationLocked() (workContinuation, error) {
	return p.store.loadMemberContinuationLocked(p.id)
}

// Disk is authoritative even for members with no input Actor. All publication
// and reclamation callers share Store.mu with continuation writes.
func (s *Store) loadMemberContinuationLocked(id MemberIdentity) (workContinuation, error) {
	var v workContinuation
	path, _, err := s.memberPath(id, "continuation.json", false)
	if err != nil {
		return v, err
	}
	if err := readSnapshot(path, &v, workContinuationBytes); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			var agent AgentSnapshot
			if e := readSnapshot(filepath.Join(s.dir, "agents", id.MembershipID, "agent.json"), &agent, maxPrivateFileBytes); e != nil && !errors.Is(e, os.ErrNotExist) {
				return v, e
			}
			if agent.Turn != nil && agent.Turn.WorkID != "" {
				return v, fmt.Errorf("%w: tracked continuation missing", ErrInvalid)
			}
		}
		return v, err
	}
	return v, v.validate(id)
}
func (p *platformInputStorage) saveContinuationLocked(v workContinuation) error {
	v.Revision++
	v.Checksum = workChecksum(v)
	if err := v.validate(p.id); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if len(b)+1 > workContinuationBytes {
		return errWorkContextCapacity
	}
	path, _, err := p.store.memberPath(p.id, "continuation.json", true)
	if err != nil {
		return err
	}
	if err := p.store.save(path, v, workContinuationBytes); err != nil {
		return err
	}
	p.publishContinuation(v)
	return nil
}

// The caller has already admitted an execution. No scheduler/Session is started
// here. Expected identity/revision make a lost response safe to reconcile.
func (p *platformInputStorage) prepareContinuation(ctx context.Context, e inputstream.Execution, expected string, revision uint64) (workContinuation, error) {
	return inputOwnerValue(ctx, p, "work_context", func(context.Context) (workContinuation, error) {
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		if err := p.checkLocked(); err != nil {
			return workContinuation{}, err
		}
		v, err := p.loadContinuationLocked()
		if (errors.Is(err, os.ErrNotExist) || err == nil && v.Closure != nil) && expected == "" && revision == 0 {
			if err == nil && e.Turn <= v.CurrentExecution.Turn {
				return v, ErrConflict
			}
			id, err := newOpaqueID()
			if err != nil {
				return v, err
			}
			room, err := p.store.loadRoom()
			if err != nil {
				return v, err
			}
			origin := workContinuationOrigin{Execution: e, Room: inputstream.Snapshot{Partition: roomPartitionRef(p.id.RoomIdentity), Revision: room.Revision, Through: room.LatestSeq, Reclaimed: room.ClearedThrough}, Private: p.repository.ExistingSnapshots()}
			v = workContinuation{Version: workContinuationVersion, MemberIdentity: p.id, WorkID: id, Origin: origin, CurrentExecution: e, Pages: []workContinuationPage{}}
		} else {
			if err != nil {
				return v, err
			}
			if expected == "" && revision == 0 && v.Revision == 1 && v.Origin.Execution == e && v.CurrentExecution == e && v.Closure == nil {
				return v, nil
			}
			if v.WorkID != expected {
				return v, ErrConflict
			}
			if v.CurrentExecution == e && v.Revision == revision+1 && v.Closure == nil {
				return v, nil
			}
			if v.Revision != revision || v.Closure != nil {
				return v, ErrConflict
			}
			control, err := p.store.loadSchedulingLocked(p.id)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return v, err
			}
			if control.UserStop != nil && control.UserStop.WorkID == v.WorkID {
				return v, ErrBusy
			}
			a, err := p.loadContinuationAgentLocked()
			if err != nil {
				return v, err
			}
			if err := p.reconcileContinuationLocked(&v, a); err != nil {
				return v, err
			}
			if v.Closure != nil {
				return v, ErrConflict
			}
			if a.Turn == nil || a.Turn.WorkID != v.WorkID || workExecution(a.Turn) != v.CurrentExecution || (a.Turn.Status != "failed" && a.Turn.Status != "interrupted") || e.Turn <= v.CurrentExecution.Turn {
				return v, ErrConflict
			}
			if err := p.continuationBarrierLocked(v); err != nil {
				return v, p.result(err)
			}
			// Terminal SaveAgent saved all exact evidence before this rebind.
			if err := p.captureContinuationEvidenceLocked(&v); err != nil {
				return v, err
			}
			v.CurrentExecution = e
			v.NextAt = time.Time{}
		}
		if err := p.saveContinuationLocked(v); err != nil {
			return v, err
		}
		return p.loadContinuationLocked()
	})
}

func (p *platformInputStorage) loadContinuationAgentLocked() (AgentSnapshot, error) {
	var a AgentSnapshot
	path, _, err := p.store.memberPath(p.id, "agent.json", false)
	if err != nil {
		return a, err
	}
	if err := readSnapshot(path, &a, maxPrivateFileBytes); err != nil {
		return a, err
	}
	if a.MemberIdentity != p.id {
		return a, ErrIdentity
	}
	return a, a.validate()
}

func (s *inputSession) recordContinuationPage(ctx context.Context, a inputstream.ReadAttempt) error {
	if !s.unified && s.inputWorkID() == "" {
		return nil
	}
	return s.storage.run(ctx, "work_context", func(ctx context.Context) error {
		p := s.storage
		if s.inputWorkID() == "" {
			if !s.unified || len(a.Entries) == 0 {
				return nil
			}
			// Calendar-only turns acquire an input root on their first formal
			// page, before output. Keep the running association in the same owner.
			agent, err := p.store.LoadAgent(p.id)
			if err != nil {
				return err
			}
			if agent.Turn == nil || agent.Turn.Status != "running" || agent.Turn.Number != s.execution.Turn {
				return ErrConflict
			}
			v, err := p.prepareContinuation(ctx, s.execution, "", 0)
			if err != nil {
				return err
			}
			agent.Turn.WorkID, agent.Turn.WorkGeneration = v.WorkID, s.execution.Generation
			if err := p.store.saveAgentSnapshot(agent); err != nil {
				return err
			}
			s.setInputWorkID(v.WorkID)
		}
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		if err := p.checkLocked(); err != nil {
			return err
		}
		v, err := p.loadContinuationLocked()
		if err != nil {
			return err
		}
		if v.WorkID != s.inputWorkID() || v.CurrentExecution != s.execution || v.Closure != nil {
			return ErrIdentity
		}
		page := workContinuationPage{Segment: a.Segment, ID: a.ID, Execution: a.Execution, Kind: a.Kind, Stream: a.Stream, Snapshot: a.Snapshot, Locations: a.Entries, From: a.From, Through: a.Through, Shared: a.Shared}
		if a.Kind == "" {
			for provider, bound := range p.repository.ExistingSnapshots() {
				if bound.Partition == a.Snapshot.Partition {
					page.Provider = provider
				}
			}
		}
		for _, prior := range v.Pages {
			if prior.ID == a.ID {
				prior.Evidence = nil
				// Shared release mutates its native state/proof after delivery;
				// the fixed page identity and digest remain the same.
				if prior.Shared != nil && page.Shared != nil && prior.Shared.Digest == page.Shared.Digest {
					page.Shared = prior.Shared
				}
				if !reflect.DeepEqual(prior, page) {
					return ErrConflict
				}
				return nil
			}
		}
		v.Pages = append(v.Pages, page)
		return p.saveContinuationLocked(v)
	})
}

func (p *platformInputStorage) captureContinuationEvidenceLocked(v *workContinuation) error {
	state, exists, err := p.continuationInputStateLocked(*v)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	for _, a := range state.Attempts {
		if a.Phase == "failed_before_output" {
			continue
		}
		found := false
		for i := range v.Pages {
			page := &v.Pages[i]
			if page.ID != a.ID {
				continue
			}
			found = true
			if !reflect.DeepEqual(page.Segment, a.Segment) || page.Execution != a.Execution || page.Stream != a.Stream || page.Snapshot != a.Snapshot || page.From != a.From || page.Through != a.Through || !slices.Equal(page.Locations, a.Entries) {
				return ErrConflict
			}
			if a.Phase == "settled" && (!a.ReceiptRequired || a.Received) {
				page.Evidence = &workPageEvidence{Proof: a.Proof(), ResultDigest: a.ResultDigest, ReceiptRequired: a.ReceiptRequired, Received: a.Received}
			}
		}
		if !found && len(a.Entries) != 0 {
			return fmt.Errorf("%w: missing continuation page", ErrInvalid)
		}
	}
	return nil
}

// Called only after the authoritative terminal checkpoint is durable. Also used
// to repair the success-checkpoint/closure crash window before another attempt.
func (p *platformInputStorage) reconcileContinuationLocked(v *workContinuation, a AgentSnapshot) error {
	if v.Closure != nil {
		return nil
	}
	t := a.Turn
	if t == nil || t.WorkID != v.WorkID || workExecution(t) != v.CurrentExecution {
		return ErrConflict
	}
	if t.Status == "running" {
		return nil
	}
	if t.StopIntent == stopIntentUser {
		control, err := p.store.loadSchedulingLocked(p.id)
		if err != nil {
			return err
		}
		stop := control.UserStop
		if stop == nil || stop.Turn != t.Number || stop.Generation != t.WorkGeneration {
			return ErrConflict
		}
		revision := stop.ExpectedRevision
		if revision == 0 {
			revision = v.Revision
		}
		if err := p.continuationBarrierLocked(*v); err != nil {
			return p.result(err)
		}
		v.Closure = &workContinuationClosure{Execution: v.CurrentExecution, EndKind: "user_stop", StopRevision: revision}
		v.Pages = nil
		return p.saveContinuationLocked(*v)
	}
	if t.Status != "completed" && t.EndKind != "refusal" {
		if v.NextAt.IsZero() {
			v.NextAt = time.Now().Add(workContinuationDelay(v.AutoResumeAttempts))
			return p.saveContinuationLocked(*v)
		}
		return nil
	}
	if t.Status == "completed" && t.EndKind != "end_turn" {
		return ErrInvalid
	}
	if err := p.continuationBarrierLocked(*v); err != nil {
		return p.result(err)
	}
	v.Closure = &workContinuationClosure{Execution: v.CurrentExecution, EndKind: t.EndKind}
	v.Pages = nil // Keep one small closure receipt, not an unbounded work history.
	return p.saveContinuationLocked(*v)
}

func (p *platformInputStorage) reconcileContinuation(ctx context.Context) (workContinuation, error) {
	return inputOwnerValue(ctx, p, "work_context", func(context.Context) (workContinuation, error) {
		p.store.mu.Lock()
		defer p.store.mu.Unlock()
		if err := p.checkLocked(); err != nil {
			return workContinuation{}, err
		}
		v, err := p.loadContinuationLocked()
		if err != nil {
			return v, err
		}
		a, err := p.loadContinuationAgentLocked()
		if err != nil {
			return v, err
		}
		if err := p.reconcileContinuationLocked(&v, a); err != nil {
			return v, err
		}
		return p.loadContinuationLocked()
	})
}

// Bounded by the Room roster and per-member file cap. No Actor calls or remote
// work under Store.mu. Corrupt/missing tracked state fences GC, never releases.
func (s *Store) continuationProtectionLocked() (map[inputstream.Location]bool, error) {
	room, err := s.loadRoom()
	if err != nil {
		return nil, err
	}
	locations := map[inputstream.Location]bool{}
	for _, member := range room.Members {
		id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
		v, err := s.loadMemberContinuationLocked(id)
		if errors.Is(err, os.ErrNotExist) {
			var a AgentSnapshot
			if e := readSnapshot(filepath.Join(s.dir, "agents", id.MembershipID, "agent.json"), &a, maxPrivateFileBytes); e != nil && !errors.Is(e, os.ErrNotExist) {
				return nil, e
			}
			if a.Turn != nil && a.Turn.WorkID != "" {
				return nil, ErrInvalid
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if v.Closure != nil {
			continue
		}
		for _, page := range v.Pages {
			for _, l := range page.Locations {
				locations[l] = true
			}
		}
	}
	return locations, nil
}

// A work is prepared before Open/Run, so a failed Open may have no input
// execution at all. Absence is only accepted with zero pages for that exact
// attempt; an older input execution must still pass its original barrier.
func (p *platformInputStorage) continuationInputStateLocked(v workContinuation) (inputstream.CoordinatorState, bool, error) {
	state, exists, err := p.repository.CurrentState()
	if err != nil {
		return state, false, p.result(err)
	}
	if exists && state.Execution == v.CurrentExecution {
		return state, true, nil
	}
	for _, page := range v.Pages {
		if page.Execution == v.CurrentExecution {
			return state, false, ErrConflict
		}
	}
	if exists {
		if state.Execution.Turn >= v.CurrentExecution.Turn {
			return state, false, ErrConflict
		}
		if err := p.repository.Barrier(state.Execution); err != nil {
			return state, false, p.result(err)
		}
	}
	return inputstream.CoordinatorState{}, false, nil
}

func (p *platformInputStorage) continuationBarrierLocked(v workContinuation) error {
	_, exists, err := p.continuationInputStateLocked(v)
	if err != nil || !exists {
		return err
	}
	return p.result(p.repository.Barrier(v.CurrentExecution))
}
