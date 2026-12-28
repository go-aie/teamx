package room

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

// One application per Space. Only a matched candidate or a device already
// belonging to the owner is visible. Never expose candidate codes to the browser.
type workerPair struct {
	link.PairResult
	Device         string
	ExistingDevice string `json:",omitempty"` // UI hint, never a matched candidate.
	Hello          link.Hello
	subject        userSubject
	candidates     map[string]pairCandidate
	failures       int
}

type pairCandidate struct {
	device string
	hello  link.Hello
}

func (p *workerPair) newCode() string {
	for {
		var b [8]byte
		rand.Read(b[:])
		for i, v := range b {
			b[i] = link.PairAlphabet[v&31]
		}
		if _, exists := p.candidates[string(b[:])]; !exists {
			return string(b[:])
		}
	}
}

func (r *workerRouter) pairLimited() bool {
	if time.Since(r.window) >= time.Minute {
		r.window, r.attempts = time.Now(), 0
	}
	return r.attempts >= 60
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
	if !ok || len(key) < 26 {
		out.WriteHeader(403)
		return
	}
	r.mu.Lock()
	space := r.owners[link.Fingerprint(key)]
	if space != "" && r.live[space] == nil && (q.Action == "binding" || q.Action == "status") {
		r.mu.Unlock()
		out.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	result, ok := r.exchangeLocked(q, key)
	r.mu.Unlock()
	if !ok {
		// Distinguish a finished application from a gateway/origin refusal.
		if q.Action == "status" {
			out.WriteHeader(http.StatusGone)
			return
		}
		out.WriteHeader(http.StatusForbidden)
		return
	}
	out.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(out).Encode(result)
}

func (r *workerRouter) exchangeLocked(q link.PairRequest, key string) (link.PairResult, bool) {
	deny := link.PairResult{}
	id := link.Fingerprint(key)
	if len(key) < 26 || q.ID == "" {
		return deny, false
	}
	if q.Action == "binding" {
		// Never infer revocation from an inaccessible Space or missing grant.
		w := r.live[r.owners[id]]
		if w == nil || q.ID != id {
			return deny, false
		}
		subject := w.access.subject()
		if _, err := w.access.authorizeSpace(subject, w.access.space.SpaceID); err != nil {
			return deny, false
		}
		p := w.get(id)
		if p == nil {
			return deny, false
		}
		w.checkMarker(id, p)
		s := p.Status()
		if s.Device != id || s.Scope.Space != w.access.space.SpaceID || s.Scope.Account != subject.UserID {
			return deny, false
		}
		result := link.PairResult{ID: id, Scope: s.Scope, Expires: s.Expires}
		switch {
		case s.Revoked:
			result.Binding = link.BindingRevoked
		case s.Authorized:
			result.Binding = link.BindingActive
		case !s.Expires.IsZero() && !time.Now().Before(s.Expires):
			result.Binding = link.BindingExpired
		default:
			return deny, false
		}
		// The device key identifies the owner. The application ID only links
		// this invocation to a waiting page in the same account and Space.
		if q.PairID != "" && result.Binding != link.BindingRevoked {
			if pair := w.currentPair(); pair != nil && pair.ID == q.PairID && pair.subject == subject &&
				pair.Device == "" && len(pair.candidates) == 0 && pair.ExistingDevice == "" {
				pair.ExistingDevice = id
			}
		}
		return result, true
	}
	if q.Action == "status" {
		if w := r.live[r.owners[id]]; w != nil {
			if p := w.get(id); p != nil {
				s := p.Status()
				_, err := w.access.authorizeSpace(w.access.subject(), w.access.space.SpaceID)
				if err == nil && s.PairID == q.ID && s.Authorized && w.checkMarker(id, p) {
					return link.PairResult{ID: q.ID, Scope: s.Hello.Scope, Approved: true, Expires: s.Expires}, true
				}
			}
		}
	} else if r.pairLimited() {
		return deny, false
	}
	for _, w := range r.live {
		p := w.pending
		if p == nil || p.ID != q.ID || w.currentPair() == nil {
			continue
		}
		result := p.PairResult
		if q.Action == "status" {
			if p.Device == id {
				return result, true
			}
			for code, candidate := range p.candidates {
				if candidate.device == id {
					result.Code = code
					return result, true
				}
			}
			return deny, false
		}
		if p.Device != "" || r.owners[id] != "" {
			break
		}
		if q.Action == "preview" {
			return result, true
		}
		h := q.Hello
		if q.Action != "submit" || h.Scope != p.Scope || !server.ValidHello(h) || strings.IndexFunc(h.Host, unicode.IsControl) >= 0 || !strings.Contains(h.Host, "@") {
			break
		}
		for _, candidate := range p.candidates {
			if candidate.device == id {
				return deny, false
			}
		}
		if len(p.candidates) >= 8 {
			break
		}
		p.ExistingDevice = ""
		result.Code = p.newCode()
		p.candidates[result.Code] = pairCandidate{id, h}
		return result, true
	}
	if q.Action != "status" {
		r.attempts++
	}
	return deny, false
}

func (w *spaceWorkers) matchPair(input string) error {
	p, r := w.pending, w.router
	if p.Device != "" {
		return ErrConflict
	}
	if r.pairLimited() {
		return &requestDiagnostic{cause: ErrRequest, Message: "尝试次数过多，请稍后再试。"}
	}
	code := strings.ToUpper(strings.Join(strings.Fields(strings.ReplaceAll(input, "-", "")), ""))
	candidate, ok := p.candidates[code]
	if !ok {
		r.attempts++
		p.failures++
		if p.failures >= 5 {
			w.pending = nil
			return invalidField("code", "配对码已输错 5 次，申请已失效。请重新添加设备。")
		}
		return invalidField("code", fmt.Sprintf("配对码不正确，还可尝试 %d 次。", 5-p.failures))
	}
	p.Device, p.Hello = candidate.device, candidate.hello
	p.candidates = nil
	return nil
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
	Code     string    `json:"code"`
	Device   string    `json:"device"`
}

func (m *roomManager) workerManagementOrigin(req *http.Request) (string, bool) {
	if m.workers == nil {
		return "", false
	}
	a := m.workers.access.authority()
	if a.activeMode != accessLAN {
		return a.public, true
	}
	origin, ok := a.requestOrigin(req)
	if ok && a.workerLAN(req, origin) {
		return origin, true
	}
	// Normalize localhost to the numeric loopback endpoint used by the CLI.
	return a.public, ok && a.localOrigin(origin)
}

func (m *roomManager) serveWorkers(out http.ResponseWriter, r *http.Request) {
	w := m.workers
	origin, ok := m.workerManagementOrigin(r)
	if !ok {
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
	reads := m.memberReadsAvailable()
	sends := m.memberSendsAvailable()
	m.mu.Unlock()
	router := w.router
	router.mu.Lock()
	type pairView struct {
		workerPair
		TextDM bool
	}
	var pending *pairView
	if p := w.currentPair(); p != nil && p.subject == subject {
		pending = &pairView{*p, p.Hello.ExecutionScope().Members}
	}
	live := router.live[w.access.space.SpaceID] == w
	router.mu.Unlock()
	if _, err := w.access.authorizeSpace(subject, w.access.space.SpaceID); err != nil || !live {
		writeAPIError(out, ErrIdentity)
		return
	}
	type runtimeView struct {
		Backend                       string       `json:",omitempty"`
		Runtime                       string       `json:",omitempty"`
		Choice                        remoteChoice `json:",omitzero"`
		Model                         string       `json:",omitempty"`
		Effort                        string       `json:",omitempty"`
		ModelFromFile, EffortFromFile bool
		ModelOverride                 bool   `json:",omitempty"`
		EffortOverride                bool   `json:",omitempty"`
		Failure                       string `json:",omitempty"`
		Ready, Checking, SendDM       bool
	}
	describe := func(s server.Status) runtimeView {
		v := runtimeView{Runtime: s.Runtime, Ready: readyMemberRuntime(s), Checking: s.Online && s.Report == nil}
		if r := s.Report; r != nil {
			if r.Agent == link.Claude {
				v.Backend = link.Claude
			}
			switch r.Failure {
			case "login", "network", "runtime", "preflight", "paused":
				v.Failure = r.Failure
			case "checking":
				v.Checking = true
			}
			if v.Ready {
				v.SendDM = sends && !s.Paused && s.Hello.ExecutionScope().Members && s.MemberInput().ManualSend
				v.Choice = reportedChoice(s)
				v.Model, v.Effort = r.Model, v.Choice.effective().Effort
				v.ModelFromFile, v.EffortFromFile = r.ModelFromFile, r.EffortFromFile
				v.ModelOverride, v.EffortOverride = r.ModelOverride, r.EffortOverride
			}
		}
		return v
	}
	type device struct {
		runtimeView
		Runtimes                         []runtimeView `json:",omitzero"`
		ID, Name, Host, OS, Arch, Impact string
		Scope                            link.Scope
		Tasks                            []string
		Paused, Revoked, TextDM, ReadDM  bool
		Expires, RenewUntil              time.Time
		Online, Authorized               bool
		Origin                           string `json:",omitempty"`

		Used, Limit int
		LastSync    time.Time
	}
	devices := []device{}
	until := time.Now().Add(server.GrantDuration)
	a := w.access.authority()
	for _, id := range slices.Sorted(maps.Keys(w.hosts())) {
		p := w.get(id)
		w.checkMarker(id, p)
		s := p.Status()
		used := usage[id]
		if usage == nil {
			used = -1
		}
		if s.Revoked && usage != nil && len(tasks[id]) == 0 {
			continue
		}
		v := describe(s)
		var runtimes []runtimeView
		if s.Runtimes != nil {
			v = runtimeView{Ready: anyReadyRemote(s)}
			runtimes = make([]runtimeView, 0, len(s.Runtimes))
			for _, rid := range slices.Sorted(maps.Keys(s.Runtimes)) {
				runtimes = append(runtimes, describe(s.ForRuntime(rid)))
			}
		}
		var reconnect string
		// Never substitute the browser address or offer a LAN address the server no longer accepts.
		if s.PairID != "" && (s.Origin == router.origin || (a.activeMode == accessLAN && link.LANOrigin(s.Origin) && a.lanHost(strings.TrimPrefix(s.Origin, "http://")))) {
			reconnect = s.Origin
		}
		devices = append(devices, device{runtimeView: v, Runtimes: runtimes, Origin: reconnect, ID: id, Name: s.Name, Host: s.Hello.Host, OS: s.Hello.OS, Arch: s.Hello.Arch,
			TextDM: s.Hello.ExecutionScope().Members, ReadDM: reads && s.MemberRead, Scope: s.Scope, Expires: s.Expires, RenewUntil: until, Paused: s.Paused, Revoked: s.Revoked,
			Tasks: tasks[id], Impact: workerImpact(usage, tasks[id]), Online: s.Online, Authorized: s.Authorized,
			Used: used, Limit: s.Hello.MaxWorkers, LastSync: s.LastSync})
	}
	view := map[string]any{"server_version": distributionVersion, "devices": devices, "pending": pending, "origin": router.origin, "now": time.Now()}
	if origin != router.origin {
		view["lan_origin"] = origin
	}
	if pending != nil && pending.Device == "" {
		a.mu.Lock()
		view["restart_required"] = a.settingsView().RestartRequired
		a.mu.Unlock()
		// The saved port can differ from the running listener until restart.
		if a.activeMode == accessLAN && personalCodex(a) {
			port := portFromAddress(strings.TrimPrefix(a.internal, "http://"))
			origins := make([]string, 0, len(a.lanHosts))
			for _, host := range a.lanHosts {
				address := "http://" + net.JoinHostPort(host, port)
				if link.LANOrigin(address) {
					origins = append(origins, address)
				}
			}
			view["lan_origins"] = origins
		}
	}
	_ = json.NewEncoder(out).Encode(view)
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
		p = &workerPair{subject: subject, candidates: make(map[string]pairCandidate)}
		p.Scope = link.Scope{Account: subject.UserID, Space: space, Execution: true, PerCollaboration: true}
		if !p.Scope.Valid() {
			return ErrRequest
		}
		p.ID, p.Expires = rand.Text(), time.Now().Add(5*time.Minute)
		w.pending = p
		return nil
	case "match", "cancel", "confirm":
		if p == nil || p.ID != q.ID || p.subject != subject {
			return ErrIdentity
		}
		if q.Action == "match" {
			return w.matchPair(q.Code)
		}
		if q.Action == "cancel" && q.Device != "" && q.Device != p.ExistingDevice {
			return ErrConflict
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
		if q.Action == "resume" && (!s.Authorized || !anyReadyRemote(s)) {
			return invalidField("device", "请确认设备授权有效、在线且通过预检后再恢复派工。")
		}
		return p.SetPaused(q.Action == "pause", s.Revision)
	}
	return ErrRequest
}
