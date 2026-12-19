package room

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

// Reservations include offline Spaces and revoked grants. Only a live Space
// can serve requests, and its Proxy authenticates every operation.
type workerRouter struct {
	mu                       sync.Mutex
	attempts                 int
	window                   time.Time
	origin                   string
	owners                   map[string]string
	live                     map[string]*spaceWorkers
	legacySpace, repo, allow string
}

type spaceWorkers struct {
	pending  *workerPair // protected by router.mu
	router   *workerRouter
	access   *serverAccess
	dir      string
	mu       sync.RWMutex
	devices  map[string]*remoteWorker
	ctx      context.Context
	cancel   context.CancelFunc
	requests sync.WaitGroup
	drained  chan struct{}
}

func (s *spaceServer) initWorkers(records []SpaceRecord) error {
	a := s.access.authority()
	// Only a personal deployment may accept local cleartext connections.
	if a.activeMode != accessProxy && !personalCodex(a) {
		return nil
	}
	if !link.ValidOrigin(a.public) || link.LANOrigin(a.public) {
		return errors.New("invalid TeamX Worker origin")
	}
	router, err := newWorkerRouter(records)
	if err != nil {
		return err
	}
	router.origin = a.public
	if personalCodex(a) {
		router.legacySpace = a.space.SpaceID
		router.allow, router.repo = os.Getenv("TEAMX_WORKER_ALLOW"), os.Getenv("TEAMX_WORKER_REPO")
		if router.allow != "" && router.repo == "" {
			return ErrRequest
		}
	}
	s.workerRouter = router
	return nil
}

// requestOrigin also admits internal Agent aliases. Only advertise and
// accept private addresses listed in the active personal LAN settings.
func (a *serverAccess) workerLAN(req *http.Request, origin string) bool {
	return a.activeMode == accessLAN && personalCodex(a) && origin == "http://"+req.Host && a.lanHost(req.Host)
}

// Device requests use the service origin and their own credentials.
// Never use a browser's selected Space, cookies or an Agent endpoint alias.
func (s *spaceServer) serveWorker(out http.ResponseWriter, req *http.Request) {
	r := s.workerRouter
	origin, ok := s.access.requestOrigin(req)
	if r == nil || !ok || (origin != r.origin && !s.access.authority().workerLAN(req, origin)) || req.Header.Get("Origin") != "" || req.Header.Get("Cookie") != "" {
		accessError(out, http.StatusForbidden, "invalid_origin")
		return
	}
	if req.Method != http.MethodPost {
		out.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	// Only Worker transfers need longer deadlines than the normal web API.
	controller := http.NewResponseController(out)
	now := time.Now()
	_ = controller.SetReadDeadline(now.Add(30 * time.Second))
	_ = controller.SetWriteDeadline(now.Add(45 * time.Second))
	r.serveDeviceAt(out, req, origin)
}

func validWorkerID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == id
}

type savedWorker struct {
	path   string
	scope  link.Scope
	legacy bool
}

// Keep whitelist grants distinguishable from private grants so removing an
// entry never enables it implicitly on the next restart.
func savedWorkers(record SpaceRecord) (map[string]savedWorker, error) {
	result := map[string]savedWorker{}
	entries, err := os.ReadDir(record.Roots.Data)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		legacy := name == "worker-grant.json" || strings.HasPrefix(name, "worker-grant-")
		if !strings.HasSuffix(name, ".json") || (!legacy && !strings.HasPrefix(name, "worker-private-")) {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, ErrIdentity
		}
		path := filepath.Join(record.Roots.Data, name)
		id, scope, err := server.GrantIdentity(path)
		if err != nil {
			return nil, err
		}
		if !validWorkerID(id) || !scope.Valid() || !scope.Execution || scope.Account != record.OwnerUserID || scope.Space != record.ID || result[id].path != "" ||
			(name != "worker-grant.json" && name != "worker-grant-"+id+".json" && name != "worker-private-"+id+".json") {
			return nil, ErrIdentity
		}
		result[id] = savedWorker{path, scope, legacy}
	}
	return result, nil
}

func newWorkerRouter(records []SpaceRecord) (*workerRouter, error) {
	r := &workerRouter{owners: map[string]string{}, live: map[string]*spaceWorkers{}}
	// Check the whole directory before admitting the first credential. Startup
	// order must not decide which user gets a duplicated fingerprint.
	for _, record := range records {
		grants, err := savedWorkers(record)
		if err != nil {
			return nil, fmt.Errorf("cannot verify Worker grants for Space %s, check the original owner and scope: %w", record.ID, err)
		}
		for id := range grants {
			if r.owners[id] != "" {
				return nil, fmt.Errorf("conflicting Worker ownership, check the original Space for device %.12s: %w", id, ErrIdentity)
			}
			r.owners[id] = record.ID
		}
	}
	return r, nil
}

func (r *workerRouter) attach(a *serverAccess, dir string) (*spaceWorkers, error) {
	space := a.space.SpaceID
	if _, err := a.authorizeSpace(a.subject(), space); err != nil || a.identity.Space.Roots.Data != dir {
		return nil, ErrIdentity
	}
	grants, err := savedWorkers(a.identity.Space)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.live[space] != nil {
		return nil, ErrIdentity
	}
	w := &spaceWorkers{router: r, access: a, dir: dir, devices: map[string]*remoteWorker{}, drained: make(chan struct{})}
	for id, g := range grants {
		if owner := r.owners[id]; owner != "" && owner != space {
			return nil, ErrIdentity
		}
		r.owners[id] = space
		if g.legacy {
			continue
		}
		if err := w.load(id, g); err != nil {
			return nil, err
		}
	}
	if space == r.legacySpace && r.allow != "" && personalCodex(a) {
		if err := w.importLegacy(grants); err != nil {
			return nil, err
		}
	}
	w.ctx, w.cancel = context.WithCancel(context.Background())
	r.live[space] = w
	return w, nil
}

func (w *spaceWorkers) load(id string, g savedWorker) error {
	p, err := server.Open(g.path, g.scope)
	if err != nil {
		return err
	}
	if p.Status().Device != id {
		return ErrIdentity
	}
	w.devices[id] = p
	w.checkMarker(id, p)
	return nil
}

func (w *spaceWorkers) importLegacy(grants map[string]savedWorker) error {
	r := w.router
	scope := link.Scope{Account: w.access.space.OwnerUserID, Space: w.access.space.SpaceID, Repository: r.repo, Execution: true}
	if !scope.Valid() {
		return ErrRequest
	}
	ids := strings.Split(r.allow, ",")
	seen := map[string]bool{}
	for _, id := range ids {
		if !validWorkerID(id) || seen[id] {
			return ErrRequest
		}
		seen[id] = true
		if owner := r.owners[id]; owner != "" && owner != scope.Space {
			return ErrIdentity
		}
		if g, ok := grants[id]; ok && g.scope != scope {
			return ErrIdentity
		}
	}
	for i, id := range ids {
		if g, ok := grants[id]; ok {
			if g.legacy {
				if err := w.load(id, g); err != nil {
					return err
				}
			}
			continue
		}
		path := filepath.Join(w.dir, "worker-grant-"+id+".json")
		if i == 0 && len(grants) == 0 {
			path = filepath.Join(w.dir, "worker-grant.json")
		}
		if err := w.create(id, scope, path, "", link.Hello{}); err != nil {
			return err
		}
	}
	return nil
}

// Caller holds the router lock. Reserve before writing, including on an
// uncertain commit. Only publish the proxy after durable authorization.
func (w *spaceWorkers) create(id string, scope link.Scope, path, pairID string, hello link.Hello) error {
	if w.router.owners[id] != "" {
		return ErrIdentity
	}
	p, err := server.Open(path, scope)
	if err != nil {
		return err
	}
	w.router.owners[id] = scope.Space
	if err = p.AllowPair(id, pairID, hello); err != nil {
		return err
	}
	w.checkMarker(id, p)
	w.mu.Lock()
	w.devices[id] = p
	w.mu.Unlock()
	return nil
}

// Only for an already approved scope. Pairing and repository admission
// belong to the caller, never to the credential transport.
func (w *spaceWorkers) grant(subject userSubject, id string, scope link.Scope) error {
	w.router.mu.Lock()
	defer w.router.mu.Unlock()
	return w.grantLocked(subject, id, scope, "", link.Hello{})
}

func (w *spaceWorkers) grantLocked(subject userSubject, id string, scope link.Scope, pairID string, hello link.Hello) error {
	if !scope.Valid() || !scope.Execution || !validWorkerID(id) {
		return ErrRequest
	}
	r := w.router
	if _, err := w.access.authorizeSpace(subject, scope.Space); err != nil || subject.UserID != scope.Account || r.live[scope.Space] != w {
		return ErrIdentity
	}
	return w.create(id, scope, filepath.Join(w.dir, "worker-private-"+id+".json"), pairID, hello)
}

func (w *spaceWorkers) revoke(subject userSubject, id string) error {
	r := w.router
	r.mu.Lock()
	defer r.mu.Unlock()
	space := w.access.space.SpaceID
	if _, err := w.access.authorizeSpace(subject, space); err != nil || r.live[space] != w {
		return ErrIdentity
	}
	p := w.get(id)
	if p == nil {
		return ErrIdentity
	}
	return p.Revoke()
}

func (w *spaceWorkers) get(id string) *remoteWorker {
	if w == nil {
		return nil
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.devices[id]
}

func (w *spaceWorkers) hosts() map[string]string {
	if w == nil {
		return nil
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	hosts := make(map[string]string, len(w.devices))
	for id := range w.devices {
		hosts[id] = ""
	}
	return hosts
}

func (w *spaceWorkers) checkMarker(id string, p *remoteWorker) bool {
	for _, name := range []string{"worker-revoke", "worker-revoke-" + id} {
		if _, err := os.Lstat(filepath.Join(w.dir, name)); !errors.Is(err, os.ErrNotExist) {
			if !p.Status().Revoked {
				_ = p.Revoke()
			}
			return false
		}
	}
	return true
}

func (r *workerRouter) serveDeviceAt(out http.ResponseWriter, req *http.Request, origin string) {
	if req.URL.Path == link.Prefix+"pair" {
		r.servePair(out, req)
		return
	}
	key, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	id := link.Fingerprint(key)
	r.mu.Lock()
	space := r.owners[id]
	w := r.live[space]
	if w != nil {
		w.requests.Add(1)
	}
	r.mu.Unlock()
	if w == nil {
		// Grants are indexed before their Spaces start and survive detach.
		// Let the same session retry until the Space can authenticate it.
		if ok && space != "" {
			out.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		out.WriteHeader(http.StatusUnauthorized)
		return
	}
	defer w.requests.Done()
	p := w.get(id)
	if _, err := w.access.authorizeSpace(w.access.subject(), w.access.space.SpaceID); !ok || err != nil || p == nil || !w.checkMarker(id, p) {
		out.WriteHeader(http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	stop := context.AfterFunc(w.ctx, cancel)
	defer stop()
	p.ServeDevice(out, req.WithContext(ctx), origin)
}

func (w *spaceWorkers) detach(ctx context.Context) error {
	r := w.router
	r.mu.Lock()
	if space := w.access.space.SpaceID; r.live[space] == w {
		delete(r.live, space)
		w.cancel()
		go func() { w.requests.Wait(); close(w.drained) }()
	}
	r.mu.Unlock()
	select {
	case <-w.drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
