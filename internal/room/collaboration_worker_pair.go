package room

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

// One short-lived application per Space. Only the final grant survives
// detach/restart. Clearing Code consumes it even if approval later fails.
type workerPair struct {
	link.PairResult
	Code    string
	Device  string
	Hello   link.Hello
	subject userSubject
}

func (w *spaceWorkers) currentPair() *workerPair {
	if p := w.pending; p != nil {
		_, err := w.access.authorizeSpace(p.subject, p.Scope.Space)
		if time.Now().Before(p.Expires) && err == nil {
			return p
		}
		w.pending = nil
	}
	return w.pending
}

func (r *workerRouter) servePair(out http.ResponseWriter, req *http.Request) {
	out.Header().Set("Cache-Control", "no-store")
	var q link.PairRequest
	dec := json.NewDecoder(http.MaxBytesReader(out, req.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		out.WriteHeader(400)
		return
	}
	key, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok && (q.Action == "submit" || q.Action == "status") {
		out.WriteHeader(403)
		return
	}
	result, ok := r.exchange(q, key)
	if !ok {
		out.WriteHeader(403)
		return
	}
	out.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(out).Encode(result)
}

func (r *workerRouter) exchange(q link.PairRequest, key string) (link.PairResult, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	deny := link.PairResult{}
	id := link.Fingerprint(key)
	if q.Action == "status" {
		if len(key) < 26 || q.ID == "" {
			return deny, false
		}
		if w := r.live[r.owners[id]]; w != nil {
			if p := w.get(id); p != nil {
				s := p.Status()
				_, err := w.access.authorizeSpace(w.access.subject(), w.access.space.SpaceID)
				if err == nil && s.PairID == q.ID && s.Authorized && w.checkMarker(id, p) {
					return link.PairResult{ID: q.ID, Scope: s.Hello.Scope, Approved: true, Expires: s.Expires}, true
				}
			}
		}
		for _, w := range r.live {
			if p := w.pending; p != nil && p.ID == q.ID && p.Device == id && w.currentPair() != nil {
				return p.PairResult, true
			}
		}
		return deny, false
	}

	// Bound guesses across credentials, including behind a loopback gateway.
	if time.Since(r.window) >= time.Minute {
		r.window = time.Now()
		r.attempts = 0
	}
	if r.attempts >= 60 || len(q.Code) != 12 {
		return deny, false
	}
	for _, w := range r.live {
		p := w.pending
		if p == nil || p.Code != q.Code || w.currentPair() == nil {
			continue
		}
		if q.Action == "preview" {
			return p.PairResult, true
		}
		if p.ID != q.ID {
			break
		}
		if q.Action == "cancel" {
			w.pending = nil
			return p.PairResult, true
		}
		h := q.Hello
		if q.Action != "submit" || len(key) < 26 || h.Scope != p.Scope || !server.ValidHello(h) || strings.IndexFunc(h.Host, unicode.IsControl) >= 0 || !strings.Contains(h.Host, "@") {
			break
		}
		p.Code = ""
		if r.owners[id] != "" {
			w.pending = nil
			return deny, false
		}
		p.Hello, p.Device = h, id
		return p.PairResult, true
	}
	r.attempts++
	return deny, false
}

type workerRequest struct {
	ServiceInfo
	Caller   Caller    `json:"caller"`
	Name     string    `json:"name"`
	Previous time.Time `json:"previous"`
	Expires  time.Time `json:"expires"`
	Impact   string    `json:"impact"`
	Action   string    `json:"action"`
	ID       string    `json:"id"`
	Device   string    `json:"device"`
}

// LAN browser sessions must not carry device fingerprints or pairing codes
// over the network. The local user can still manage grants via loopback.
func (m *roomManager) workerManagement(req *http.Request) bool {
	if m.workers == nil {
		return false
	}
	a := m.workers.access.authority()
	if a.activeMode != accessLAN {
		return true
	}
	origin, ok := a.requestOrigin(req)
	return ok && a.localOrigin(origin)
}

func (m *roomManager) serveWorkers(out http.ResponseWriter, r *http.Request) {
	w := m.workers
	if !m.workerManagement(r) {
		http.NotFound(out, r)
		return
	}
	if !w.access.ownsRequest(r) {
		writeAPIError(out, ErrIdentity)
		return
	}
	subject := r.Context().Value(spaceContextKey{}).(authorizedSpace).Subject
	if r.Method == "POST" {
		var q workerRequest
		d := json.NewDecoder(http.MaxBytesReader(out, r.Body, 4096))
		d.DisallowUnknownFields()
		if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF {
			writeAPIError(out, ErrRequest)
			return
		}
		if err := m.changeWorker(subject, q); err != nil {
			writeAPIError(out, err)
			return
		}
	} else if r.Method != "GET" {
		out.WriteHeader(405)
		return
	}
	m.mu.Lock()
	tasks := map[string][]string{}
	usage := m.remoteOccupancy(tasks)
	m.mu.Unlock()
	router := w.router
	router.mu.Lock()
	var pending *workerPair
	if p := w.currentPair(); p != nil {
		snapshot := *p
		pending = &snapshot
	}
	live := router.live[w.access.space.SpaceID] == w
	router.mu.Unlock()
	if _, err := w.access.authorizeSpace(subject, w.access.space.SpaceID); err != nil || !live {
		writeAPIError(out, ErrIdentity)
		return
	}
	type device struct {
		ID, Name, Host, OS, Arch, Model, Impact string
		Scope                                   link.Scope
		Tasks                                   []string
		Paused, Revoked                         bool
		Expires, RenewUntil                     time.Time
		Online, Authorized, Ready               bool
		Used, Limit                             int
		LastSync                                time.Time
	}
	devices := []device{}
	until := time.Now().Add(server.GrantDuration)
	for _, id := range slices.Sorted(maps.Keys(w.hosts())) {
		p := w.get(id)
		w.checkMarker(id, p)
		s := p.Status()
		used := usage[id]
		if usage == nil {
			used = -1
		}
		if s.Revoked && used == 0 {
			continue
		}
		devices = append(devices, device{ID: id, Name: s.Name, Host: s.Hello.Host, OS: s.Hello.OS, Arch: s.Hello.Arch,
			Model: codex.Model, Scope: s.Scope, Expires: s.Expires, RenewUntil: until, Paused: s.Paused, Revoked: s.Revoked,
			Tasks: tasks[id], Impact: workerImpact(usage, tasks[id]), Online: s.Online, Authorized: s.Authorized, Ready: readyRemote(s),
			Used: used, Limit: s.Hello.MaxWorkers, LastSync: s.LastSync})
	}
	_ = json.NewEncoder(out).Encode(map[string]any{"devices": devices, "pending": pending, "origin": router.origin, "now": time.Now()})
}

func (m *roomManager) changeWorker(subject userSubject, q workerRequest) error {
	w := m.workers
	r := w.router
	space := w.access.space.SpaceID
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkCollaborationHuman(q.ServiceEpoch, q.Caller); err != nil {
		return err
	}
	if q.Caller.ID != subject.UserID {
		return ErrIdentity
	}
	switch q.Action {
	case "rename", "renew", "pause", "resume", "revoke":
		return m.manageWorkerLocked(subject, q)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.live[space] != w {
		return ErrConflict
	}
	if _, err := w.access.authorizeSpace(subject, space); err != nil {
		return ErrIdentity
	}
	p := w.currentPair()
	switch q.Action {
	case "create":
		if p != nil {
			return ErrConflict
		}
		p = &workerPair{subject: subject, Code: rand.Text()[:12]}
		p.Scope = link.Scope{Account: subject.UserID, Space: space, Execution: true, PerCollaboration: true}
		if !p.Scope.Valid() {
			return ErrRequest
		}
		p.ID, p.Expires = rand.Text(), time.Now().Add(time.Hour)
		w.pending = p
		return nil
	case "cancel", "confirm":
		if p == nil || p.ID != q.ID || p.subject != subject {
			return ErrIdentity
		}
		w.pending = nil
		if q.Action == "cancel" {
			return nil
		}
		if p.Device == "" || p.Device != q.Device {
			return ErrIdentity
		}
		return w.grantLocked(subject, p.Device, p.Scope, p.ID, p.Hello)
	default:
		return ErrRequest
	}
}

// Bind confirmation to the assignments shown to the owner, including the
// explicit unknown state if a Room journal cannot be read.
func workerImpact(usage map[string]int, tasks []string) string {
	if usage == nil {
		return "unknown"
	}
	slices.Sort(tasks)
	b, _ := json.Marshal(tasks)
	return link.Fingerprint(string(b))
}

// Hold the same manager lock as reservation through confirmation and save.
func (m *roomManager) manageWorkerLocked(subject userSubject, q workerRequest) error {
	w := m.workers
	space := w.access.space.SpaceID
	if q.Action == "revoke" {
		if w.get(q.Device) == nil {
			return ErrIdentity
		}
		tasks := map[string][]string{}
		usage := m.remoteOccupancy(tasks)
		if q.Impact != workerImpact(usage, tasks[q.Device]) {
			return invalidField("impact", "受影响的任务已变化，请刷新后重新核对。")
		}
		return w.revoke(subject, q.Device)
	}
	w.router.mu.Lock()
	defer w.router.mu.Unlock()
	if _, err := w.access.authorizeSpace(subject, space); err != nil || w.router.live[space] != w {
		return ErrIdentity
	}
	p := w.get(q.Device)
	if p == nil || !w.checkMarker(q.Device, p) {
		return ErrIdentity
	}
	s := p.Status()
	if s.Scope.Account != subject.UserID || s.Scope.Space != space || s.Revoked {
		return ErrIdentity
	}
	switch q.Action {
	case "rename":
		name := strings.TrimSpace(q.Name)
		if name == "" || len([]rune(name)) > 48 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return invalidField("name", "请输入 1 到 48 个字符的设备名称。")
		}
		return p.Rename(name)
	case "renew":
		err := p.Renew(q.Previous, q.Expires)
		if err == link.ErrAuthorization {
			return invalidField("expires", "授权时间已变化或确认已超时，请刷新后重新核对。")
		}
		return err
	case "pause", "resume":
		if q.Action == "resume" && (!s.Authorized || !readyRemote(s)) {
			return invalidField("device", "请确认设备授权有效、在线且通过 Codex 预检后再恢复派工。")
		}
		return p.SetPaused(q.Action == "pause", s.Revision)
	}
	return ErrRequest
}
