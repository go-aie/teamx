// Package server owns a single device grant and its concurrent operations.
// Reachability expires separately from the last durable observation.
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

const GrantDuration = 24 * time.Hour

const grantBytes = 1 << 20

func (t turn) wire(id string) workerlink.Turn {
	return workerlink.Turn{Runtime: t.Runtime, ID: id, Assignment: t.Assignment, Member: t.Member, Generation: t.Generation, Request: t.Request}
}

type turn struct {
	// Done ends scheduling responsibility. An isolated turn has no exit proof.
	Isolated        bool   `json:",omitempty"`
	ClaimRequest    string `json:",omitempty"`
	ClaimGeneration string `json:",omitempty"`
	ManagedCodex    bool   `json:",omitempty"`
	Runtime         string `json:",omitempty"`
	Member          string `json:",omitempty"`
	Generation      string `json:",omitempty"`
	Request         string `json:",omitempty"`
	Assignment      string
	Claimed, Done   bool
	Digest          string
}

type snapshot struct {
	Runtimes map[string]workerlink.Report `json:",omitzero"`
	Turns    map[string]turn
	LastSeen time.Time `json:",omitzero"`
	// Read single-operation grants written before concurrent execution.
	Claimed           bool   `json:",omitempty"`
	CompletedDigest   string `json:",omitempty"`
	Pending           string `json:",omitempty"`
	Completed         string `json:",omitempty"`
	Scope             workerlink.Scope
	Device            string
	Origin            string `json:",omitempty"`
	PairID            string `json:",omitempty"`
	Expires           time.Time
	Name              string `json:",omitempty"`
	Paused            bool   `json:",omitempty"`
	Revoked           bool
	Session, Revision string
	Hello             workerlink.Hello
	Report            *workerlink.Report
}
type Proxy struct {
	runtimeList bool
	offer       workerlink.MemberOffer // negotiated headers only, never persisted
	work        map[string]*operation
	mu          sync.Mutex
	current     snapshot
	path        string
	writer      *persistence.Writer
	changed     chan struct{}
	lastSync    time.Time
	wait        time.Duration
}

// GrantIdentity reads the routing fields without recovering or changing turns.
// Recovery belongs to the Space holding the data directory lock.
func GrantIdentity(path string) (string, workerlink.Scope, error) {
	var s snapshot
	if err := persistence.ReadJSON(path, &s, grantBytes); err != nil {
		return "", workerlink.Scope{}, err
	}
	if s.Hello != (workerlink.Hello{}) && s.Hello.Scope != s.Scope {
		return "", workerlink.Scope{}, workerlink.ErrAuthorization
	}
	return s.Device, s.Scope, nil
}

func Open(path string, scope workerlink.Scope) (*Proxy, error) {
	p := &Proxy{work: make(map[string]*operation), path: path, writer: persistence.NewWriter(persistence.DefaultOperations()), changed: make(chan struct{}), wait: 8 * time.Second}
	err := persistence.ReadJSON(path, &p.current, grantBytes)
	if errors.Is(err, os.ErrNotExist) {
		p.current.Scope = scope
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if p.current.Scope != scope {
		return nil, errors.New("device grant belongs to another scope")
	}
	s := p.current
	if s.Turns == nil {
		s.Turns = make(map[string]turn)
		if s.Pending != "" {
			s.Turns[s.Pending] = turn{Claimed: s.Claimed}
		}
		if s.Completed != "" {
			s.Turns[s.Completed] = turn{Done: true, Digest: s.CompletedDigest}
		}
		s.Pending, s.Completed, s.CompletedDigest, s.Claimed = "", "", "", false
	}
	if (scope.Members || s.Hello.MemberTools != "") && (len(s.Turns) > 0 || s.Hello != (workerlink.Hello{})) && (!ValidHello(s.Hello) || s.Hello.Scope != scope) {
		return nil, workerlink.ErrProtocol
	}
	owners := map[string]bool{}
	isolated := map[string]bool{}
	// A claim is persisted before any job body leaves the server.
	for id, t := range s.Turns {
		if t.Isolated || t.ClaimRequest != "" || t.ClaimGeneration != "" {
			owner := t.wire(id).Owner()
			if len(id) != 26 || owner == "" || len(t.ClaimRequest) != 64 || t.ClaimGeneration == "" ||
				t.Request != "" && t.Request != t.ClaimRequest || t.Member != "" && t.Generation != t.ClaimGeneration ||
				t.Isolated != t.Done || t.Claimed == t.Done {
				return nil, workerlink.ErrProtocol
			}
			// A replacement reservation may coexist with the old quarantine
			// only until its claim is committed.
			if t.Isolated {
				if isolated[owner] || t.Digest != t.finishDigest(workerlink.Event{Operation: id, Request: t.Request, Failure: "worker_turn_failed", IsolationRequest: t.ClaimRequest}) {
					return nil, workerlink.ErrProtocol
				}
				isolated[owner] = true
			}
		}
		if t.ManagedCodex && (t.Member == "" || !t.Claimed || t.Done) {
			return nil, workerlink.ErrProtocol
		}
		if t.Member != "" && !t.Isolated {
			if len(id) != 26 || owners[t.Member] || t.Claimed && t.Done {
				return nil, workerlink.ErrProtocol
			}
			owners[t.Member] = true
		}
		// A completed member receipt survives a later Worker downgrade.
		ownerScope := scope
		if t.Member != "" && scope.PerCollaboration && (t.Done || s.Hello.MemberTools == workerlink.MemberTools) {
			ownerScope.Members = true
		}
		if !t.wire(id).ValidOwner(ownerScope) {
			return nil, workerlink.ErrProtocol
		}
		if !t.Done && !t.Claimed {
			t.Done = true
			s.setTurn(id, t)
		}
	}
	if s.Revision != p.current.Revision {
		if err := p.save(s); err != nil {
			return nil, err
		}
	} else {
		p.current = s
	}
	return p, nil
}

// Snapshots remain immutable across failed writes and concurrent readers.
func (s *snapshot) setTurn(id string, t turn) {
	s.Turns = maps.Clone(s.Turns)
	if s.Turns == nil {
		s.Turns = make(map[string]turn)
	}
	s.Turns[id] = t
	s.Revision = rand.Text()
}

func (s snapshot) pending(id string) bool {
	t, ok := s.Turns[id]
	return ok && !t.Done
}

func (s snapshot) available() int {
	n := s.Hello.MaxWorkers
	for _, t := range s.Turns {
		if !t.Done {
			n--
		}
	}
	return max(0, n)
}

func (p *Proxy) save(next snapshot) error {
	// Checkpoint presence with ordinary grant writes. Never infer current
	// connectivity from a timestamp recovered after restart.
	if !p.lastSync.IsZero() {
		next.LastSeen = p.lastSync
	}
	if err := p.writer.Save(p.path, next, grantBytes); err != nil {
		return err
	}
	for id, op := range p.work {
		if next.Revoked {
			op.cancel(nil)
		} else if next.Session != op.session {
			t := next.Turns[id]
			if t.Claimed && (t.Member != "" || t.ClaimRequest != "") {
				op.cancel(errMemberReconnect)
			} else {
				op.cancel(nil)
			}
		}
	}
	p.current = next
	p.notify()
	return nil
}

func (p *Proxy) notify() {
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *Proxy) Allow(device string) error {
	return p.AllowPair(device, "", workerlink.Hello{})
}

func ValidHello(h workerlink.Hello) bool {
	return len(h.Host)+len(h.Adapter)+len(h.OS)+len(h.Arch) <= 128 && h.Protocol == workerlink.Protocol && capability(h) && h.ValidLimit() && h.Adapter != "" && h.OS != "" && h.Arch != ""
}

func (p *Proxy) AllowPair(device, pairID string, hello workerlink.Hello) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pairID == "" && hello != (workerlink.Hello{}) || pairID != "" && (!ValidHello(hello) || hello.Scope != p.current.Scope) {
		return workerlink.ErrProtocol
	}
	b, e := hex.DecodeString(device)
	if e != nil || len(b) != 32 || p.current.Device != "" {
		return errors.New("expected a fresh grant and a SHA-256 device fingerprint")
	}
	return p.save(snapshot{Scope: p.current.Scope, Device: device, Hello: hello, PairID: pairID, Expires: time.Now().Add(GrantDuration), Revision: rand.Text()})
}

func (p *Proxy) Rename(name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.current
	if s.Revoked || s.Device == "" {
		return workerlink.ErrAuthorization
	}
	s.Name = name
	return p.save(s)
}

// Renew only the reviewed grant. Replaying a confirmation cannot extend it again.
func (p *Proxy) Renew(previous, expires time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.current
	limit := time.Now().Add(GrantDuration)
	if s.Revoked || s.Device == "" || !s.Expires.Equal(previous) || !expires.After(previous) || expires.After(limit) || expires.Before(limit.Add(-5*time.Minute)) {
		return workerlink.ErrAuthorization
	}
	s.Expires = expires
	return p.save(s)
}

// Pause affects new Room reservations only. Existing assignments may still
// start turns, reconnect and settle with the original session and receipts.
func (p *Proxy) SetPaused(paused bool, revision string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.current
	if s.Revoked || s.Device == "" || !paused && (!s.active() || s.Revision != revision || !s.ready() || time.Since(p.lastSync) >= 20*time.Second) {
		return workerlink.ErrAuthorization
	}
	s.Paused = paused
	return p.save(s)
}

func (p *Proxy) Revoke() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := p.current
	if next.Device == "" {
		return errors.New("no paired device")
	}
	next.Revoked = true
	return p.save(next)
}

// Inspect coalesces outstanding requests. The revision survives a lost wakeup.
func (p *Proxy) Inspect() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.inspectLocked()
}

func (p *Proxy) inspectLocked() (string, error) {
	next := p.current
	if !next.active() {
		return "", workerlink.ErrAuthorization
	}
	if next.recorded() {
		next.Runtimes = nil
		next.Revision = rand.Text()
		next.Report = nil
		if err := p.save(next); err != nil {
			return "", err
		}
	}
	return next.Revision, nil
}
func (s snapshot) canRecheck() bool {
	if !s.recorded() {
		return false
	}
	for _, t := range s.Turns {
		if !t.Done {
			return false
		}
	}
	return true
}

func (s snapshot) active() bool { return !s.Revoked && time.Now().Before(s.Expires) }

// The grant and claim survive a restart. Run removes the live operation
// only after joining callbacks. Neither fact proves a native process exit.
func (p *Proxy) interrupted(id string) bool {
	return p.current.Revoked && p.current.Turns[id].ManagedCodex && p.work[id] == nil
}

type Status struct {
	interrupted        map[string]bool
	offer              workerlink.MemberOffer
	Runtimes           map[string]workerlink.Report
	Runtime            string
	MemberRead         bool
	Scope              workerlink.Scope
	Name               string
	Paused, Revoked    bool
	Origin             string
	PairID             string
	LastSync           time.Time
	turns              map[string]turn
	Device             string
	Expires            time.Time
	Authorized, Online bool
	Capacity           int
	Revision           string
	Hello              workerlink.Hello
	Report             *workerlink.Report
}

func (v Status) IsolationPending(id string) bool {
	return v.Pending(id) && v.turns[id].ClaimRequest != ""
}

func (v Status) Isolated(id, owner, generation string) bool {
	t := v.turns[id]
	return t.Isolated && t.wire(id).Owner() == owner && owner != "" && t.ClaimGeneration == generation
}

func (v Status) CompletedMember(id, member, generation, request string) bool {
	t := v.turns[id]
	return t.Done && !t.Isolated && member != "" && t.Member == member && t.Generation == generation && t.Request == request
}
func (v Status) InterruptedMember(id, member, generation, request string) bool {
	t := v.turns[id]
	return v.interrupted[id] && t.Member == member && t.Generation == generation && t.Request == request
}
func (v Status) PendingMembers() map[string]bool {
	owners := map[string]bool{}
	for id, t := range v.turns {
		if t.Member != "" && v.Pending(id) {
			owners[t.Member] = true
		}
	}
	return owners
}
func (v Status) Pending(id string) bool {
	t, ok := v.turns[id]
	return ok && !t.Done && !v.interrupted[id]
}
func (v Status) Completed(id, assignment string) bool {
	t := v.turns[id]
	// Legacy single-turn grants did not record the assignment.
	return t.Done && !t.Isolated && t.Member == "" && !strings.HasPrefix(assignment, "member:") && (t.Assignment == assignment || t.Assignment == "")
}

// Retire removes the transport receipt only after the Room has joined
// the execution. A pending device operation must still block archival.
func (p *Proxy) Retire(device, assignment string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.current
	if s.Device != device || assignment == "" {
		return workerlink.ErrAuthorization
	}
	// A failed, unclaimed replacement can leave both records present.
	turns := maps.Clone(s.Turns)
	for id, t := range s.Turns {
		if t.Assignment != assignment {
			continue
		}
		if !t.Done {
			return workerlink.ErrUnsettled
		}
		delete(turns, id)
	}
	if len(turns) == len(s.Turns) {
		return nil
	}
	s.Turns = turns
	return p.save(s)
}

func (p *Proxy) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.current
	v := Status{offer: p.offer, MemberRead: p.offer.MemberRead,
		Scope: s.Scope, Name: s.Name, Paused: s.Paused, Revoked: s.Revoked, PairID: s.PairID, Origin: s.Origin,
		LastSync: p.lastSync, turns: s.Turns, Device: s.Device, Expires: s.Expires,
		Authorized: s.active() && p.writer.Check(true) == nil, Revision: s.Revision, Hello: s.Hello,
	}
	if s.Revoked {
		v.interrupted = make(map[string]bool)
		for id := range s.Turns {
			if p.interrupted(id) {
				v.interrupted[id] = true
			}
		}
	}
	if v.LastSync.IsZero() {
		v.LastSync = s.LastSeen
	}
	v.Online = v.Authorized && time.Since(p.lastSync) < 20*time.Second
	if v.Online && s.ready() {
		v.Capacity = s.available()
	}
	if v.Online {
		v.Runtimes = maps.Clone(s.Runtimes)
	}
	if v.Online && s.Report != nil {
		r := *s.Report
		v.Report = &r
	}
	return v
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil {
		http.NotFound(w, r)
		return
	}
	p.ServeDevice(w, r, "")
}

// ServeDevice is called after the main server validates the transport and
// origin. Standalone listeners use ServeHTTP, which requires direct TLS.
func (p *Proxy) ServeDevice(w http.ResponseWriter, r *http.Request, origin string) {
	if r.Method != "POST" || !strings.HasPrefix(r.URL.Path, workerlink.Prefix) {
		w.WriteHeader(404)
		return
	}
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(key) < 26 {
		w.WriteHeader(401)
		return
	}
	if r.URL.Path == workerlink.Prefix+"operation" {
		p.operationHTTP(w, r, workerlink.Fingerprint(key))
		return
	}
	var q workerlink.Request
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || len(q.Session) != 26 {
		w.WriteHeader(400)
		return
	}
	q.RuntimeList = r.Header.Get(workerlink.RuntimeHeader) == workerlink.RuntimeProtocol
	q.CodexRecovery = r.Header.Get(workerlink.CodexRecoveryHeader) == workerlink.CodexRecovery
	q.MemberResume = r.Header.Get(workerlink.MemberResumeHeader) == workerlink.ClaudeRecovery
	q.MemberRecovery = r.Header.Get(workerlink.MemberRecoveryHeader) == workerlink.ClaudeRecovery
	q.SelectionRecovery = r.Header.Get(workerlink.SelectionRecoveryHeader) == workerlink.PrivateRecovery
	q.MemberSelection = r.Header.Get(workerlink.SelectionHeader) == workerlink.PrivateInbox
	q.WorkRecovery = r.Header.Get(workerlink.WorkRecoveryHeader) == workerlink.RoomWorkRecovery
	q.ClaudeRunning = r.Header.Get(workerlink.ClaudeRunningInputHeader) == workerlink.ClaudeRunningInput
	q.RunningInput = r.Header.Get(workerlink.RunningInputHeader) == workerlink.CodexRunningInput
	q.Materials = r.Header.Get(workerlink.MaterialsHeader) == workerlink.MemberMaterials
	q.MemberInbox = r.Header.Get(workerlink.MemberInboxHeader) == workerlink.RoomInbox
	q.NotificationSend = r.Header.Get(workerlink.NotificationSendHeader) == workerlink.NotificationSendTools
	q.ClaudeSend = r.Header.Get(workerlink.ClaudeSendHeader) == workerlink.MemberSendTools
	q.MemberSend = r.Header.Get(workerlink.MemberSendHeader) == workerlink.MemberSendTools
	q.MemberRead = r.Header.Get(workerlink.MemberReadHeader) == workerlink.MemberReadTools
	state, status := p.handleAt(r.Context(), origin, workerlink.Fingerprint(key), strings.TrimPrefix(r.URL.Path, workerlink.Prefix), q)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status == 200 {
		json.NewEncoder(w).Encode(state)
	}
}

func (p *Proxy) handleAt(ctx context.Context, origin, id, action string, q workerlink.Request) (workerlink.State, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var result workerlink.State
	waited := false
	for {
		s := p.current
		if p.writer.Check(true) != nil {
			return result, 503
		}
		if s.Device == "" {
			return result, 403
		}
		if s.Device != id || !s.active() {
			return result, 401
		}
		if action != "connect" && s.Session != q.Session {
			return result, 409
		}
		switch action {
		case "connect", "sync":
			h := q.Hello
			if h == nil || h.Scope != s.Scope || (s.PairID != "" || s.Scope.Members && s.Hello.Host != "") && (h.Host != s.Hello.Host || h.OS != s.Hello.OS || h.Arch != s.Hello.Arch) {
				return result, 401
			}
			if !ValidHello(*h) {
				return result, 426
			}
			if !q.RuntimeList {
				for _, t := range s.Turns {
					if !t.Done && t.Runtime != "" {
						return result, 426
					}
				}
			}
			if s.Session != q.Session || s.Hello != *h {
				if !h.ExecutionScope().Members {
					for _, t := range s.Turns {
						if t.Member != "" && !t.Done {
							return result, 426
						}
					}
				}
				if action != "connect" {
					return result, 409
				}
				if s.Session != "" {
					s.Revision = rand.Text()
					s.Report = nil
					s.Runtimes = nil
				}
				s.Session = q.Session
				s.Hello = *h
				// Reconnecting requires the original address, which also keys the local device directory.
				s.Origin = origin
				if err := p.save(s); err != nil {
					return result, 503
				}
			}
			if s.Runtimes != nil && !q.RuntimeList {
				return result, 426
			}
			p.runtimeList = q.RuntimeList && h.Scope.Execution && h.Scope.Member == ""
			p.offer = workerlink.MemberOffer{}
			if h.ExecutionScope().Members {
				p.offer = q.MemberOffer
				p.offer.WorkRecovery = q.WorkRecovery && p.runtimeList
				p.offer.CodexRecovery = q.CodexRecovery && p.runtimeList
				p.offer.MemberRecovery = q.MemberRecovery && p.runtimeList
			}
			p.lastSync = time.Now()
		case "recheck":
			// A job may have been admitted since the device last synchronized.
			// Never clear readiness while an operation still needs settlement.
			if q.Revision == s.Revision && s.canRecheck() {
				if _, err := p.inspectLocked(); err != nil {
					return result, 503
				}
				s = p.current
			}
			p.lastSync = time.Now()
		case "report":
			p.lastSync = time.Now()
			if q.Revision == s.Revision && q.Runtimes != nil {
				if !p.runtimeList || q.Report != nil || s.Report != nil || !validReports(q.Runtimes) {
					return result, 400
				}
				for _, r := range q.Runtimes {
					if r.Agent == workerlink.Claude && !s.Hello.ExecutionScope().Members {
						return result, 400
					}
				}
				if s.Runtimes == nil || !maps.Equal(s.Runtimes, q.Runtimes) {
					// Fence delayed reports from an earlier login check.
					s.Revision = rand.Text()
					s.Runtimes = maps.Clone(q.Runtimes)
					if err := p.save(s); err != nil {
						return result, 503
					}
				}
			} else if q.Revision == s.Revision {
				if s.Runtimes != nil {
					return result, 409
				}
				r := q.Report
				if r == nil || !validReport(*r) || r.Agent == workerlink.Claude || r.ModelOverride || r.EffortOverride {
					return result, 400
				}
				if s.Report == nil {
					s.Report = r
					if err := p.save(s); err != nil {
						return result, 503
					}
				} else if *s.Report != *r {
					return result, 409
				}
			}
		case "wait":
			if !waited && q.Revision == s.Revision {
				ch := p.changed
				timeout := min(p.wait, time.Until(s.Expires))
				for _, r := range s.Runtimes {
					if r.Failure == "checking" {
						timeout = min(timeout, 250*time.Millisecond)
						break
					}
				}
				p.mu.Unlock()
				waitChange(ctx, ch, timeout)
				p.mu.Lock()
				// Recheck authority even when woken by timeout or replacement.
				waited = true
				continue
			}
		default:
			return result, 404
		}
		members := s.Hello.ExecutionScope().Members
		result = workerlink.State{
			MemberCapabilities: members, UnifiedDM: members && p.offer.Materials, Materials: p.offer.Materials, ClaudeMembers: p.runtimeList && members,
			RuntimeList: p.runtimeList, ModelPreferences: true, Revision: s.Revision, Recorded: s.recorded(), CanRecheck: s.canRecheck(),
		}
		for id, t := range s.Turns {
			if t.Done {
				continue
			}
			op := p.work[id]
			w := t.wire(id)
			w.Reconcile = op == nil || op.session != s.Session || op.ctx.Err() != nil
			result.Turns = append(result.Turns, w)
		}
		return result, 200
	}
}

func waitChange(ctx context.Context, ch <-chan struct{}, timeout time.Duration) {
	select {
	case <-ctx.Done():
	case <-ch:
	case <-time.After(timeout):
	}
}
