package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/membertools"
)

func capability(h link.Hello) bool {
	if h.ExecutionScope().Members {
		return h.Scope.Valid() && h.MemberTools == link.MemberTools && h.Host != "" && h.Capability == link.Execute && h.Adapter == "codex/v1" && h.SupportsCodex()
	}
	if h.MemberTools != "" {
		return false
	}
	if h.Scope.Member != "" {
		return h.Scope.Valid() && h.MaxWorkers == 1 && h.Host != "" && h.Capability == link.MemberCapability && h.Adapter == "codex/v1" && h.SupportsCodex()
	}
	if h.Scope.Execution {
		return h.Host != "" && h.Capability == link.Execute && h.Adapter == "codex/v1" && h.SupportsCodex()
	}
	return h.Capability == link.Inspect
}

type Handler func(context.Context, link.Event) (link.Reply, error)

var errMemberReconnect = errors.New("member device reconnected")

type operation struct {
	ctx       context.Context
	cancel    context.CancelCauseFunc
	session   string
	job       link.Job
	authorize func(context.Context) error
	handle    Handler
	done      chan link.Event
	mu        sync.Mutex
	receipts  map[string]receipt
	readBytes int
}
type receipt struct {
	digest string
	reply  link.Reply
}

func (p *Proxy) Run(ctx context.Context, device string, job link.Job, handle Handler) (agent.TurnResult, error) {
	return p.run(ctx, device, job, handle, nil)
}

// RunMember rechecks the live Room execution on claim and on each retry,
// including when the response already exists in the transport cache.
func (p *Proxy) RunMember(ctx context.Context, device string, job link.Job, handle Handler, authorize func(context.Context) error) (agent.TurnResult, error) {
	if job.Member == "" || authorize == nil || handle == nil {
		return agent.TurnResult{}, link.ErrAuthorization
	}
	return p.run(ctx, device, job, handle, authorize)
}
func (p *Proxy) offers(job link.Job) bool {
	return p.offer.AllowsInput(p.current.report(job.Runtime), job)
}

func (p *Proxy) run(ctx context.Context, device string, job link.Job, handle Handler, authorize func(context.Context) error) (agent.TurnResult, error) {
	var zero agent.TurnResult
	p.mu.Lock()
	s := p.current
	scope := s.Hello.ExecutionScope()
	report := s.report(job.Runtime)
	if !p.offers(job) || job.Member != "" && (scope.Members && authorize == nil || s.Paused || !ValidHello(s.Hello)) || s.Hello.Scope != s.Scope || !scope.AllowsJob(job) || !s.active() || !s.Scope.Execution || s.Device != device || s.available() == 0 || report == nil || report.Failure != "" || time.Since(p.lastSync) >= 20*time.Second {
		p.mu.Unlock()
		return zero, link.ErrAuthorization
	}
	// Check the original exit before the next reservation replaces the
	// owner's last receipt. A completed operation alone is insufficient.
	if r := job.Recovery; r != nil {
		if !s.Turns[r.Operation].matchesExit(job.Member, job.Runtime, *r) {
			p.mu.Unlock()
			return zero, link.ErrAuthorization
		}
	}
	// Check under the same lock as reservation. A reconnect between Room
	// admission and Run must never redirect a fresh generation. Resumes are
	// checked by the device against its original checkpoint instead.
	if job.Backend == link.Claude || report.Agent == link.Claude {
		if job.Backend != report.Agent || job.Model != report.Model {
			p.mu.Unlock()
			return zero, link.ErrAuthorization
		}
	} else if report.Effort == "" {
		if job.Model != "" || job.Effort != "" {
			p.mu.Unlock()
			return zero, link.ErrProtocol
		}
	} else if job.Model == "" || job.Effort == "" || !job.Resume && (job.Model != report.Model || job.Effort != report.Effort) {
		p.mu.Unlock()
		return zero, link.ErrAuthorization
	}
	pending := turn{Runtime: job.Runtime, Assignment: job.Assignment}
	if job.Member != "" || job.Runtime != "" {
		pending.Request = link.Digest(job)
		if job.Member != "" && scope.Members {
			pending.Member, pending.Generation = job.Member, job.Binding.Generation
		}
	}
	owner := pending.wire(job.ID).Owner()
	if _, known := s.Turns[job.ID]; known || len(job.ID) != 26 || len(job.Assignment) > 128 || (s.Hello.MaxWorkers > 1 && owner == "") || ctx.Err() != nil {
		p.mu.Unlock()
		return zero, link.ErrProtocol
	}
	for _, t := range s.Turns {
		if t.Isolated && t.wire("").Owner() == owner && (job.Resume || job.Recovery != nil || job.Binding.Generation == "" || job.Binding.Generation == t.ClaimGeneration || job.Runtime != t.Runtime || job.Backend != "") {
			p.mu.Unlock()
			return zero, link.ErrUnsettled
		}
		if !t.Done && (t.wire("").Owner() == owner || t.wire("").Owner() == "") {
			p.mu.Unlock()
			return zero, link.ErrUnsettled
		}
	}
	use, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	op := &operation{authorize: authorize, ctx: use, cancel: cancel, session: s.Session, job: job, handle: handle, done: make(chan link.Event, 1), receipts: map[string]receipt{}}
	s.setTurn(job.ID, pending)
	// Keep the last durable receipt per assignment until its next turn.
	for id, t := range s.Turns {
		if t.Done && !t.Isolated && t.wire(id).Owner() == owner {
			delete(s.Turns, id)
		}
	}
	if err := p.save(s); err != nil {
		p.mu.Unlock()
		return zero, err
	}
	p.work[job.ID] = op
	p.mu.Unlock()
	defer func() {
		op.mu.Lock()
		defer op.mu.Unlock()
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.work, job.ID)
		if p.interrupted(job.ID) {
			p.notify()
		} else if p.current.pending(job.ID) {
			next := p.current
			if !next.Turns[job.ID].Claimed {
				pending.Done = true
				next.setTurn(job.ID, pending)
			} else {
				next.Revision = rand.Text()
			}
			_ = p.save(next)
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	stopped := use.Done()
	var reconcileUntil time.Time
	for {
		select {
		case e := <-op.done:
			if e.Failure != "" {
				if pending.Member != "" && e.Interrupted != nil && e.Interrupted.Work == job.Work {
					return e.Result, e.Interrupted
				}
				if pending.Member != "" && e.Failure == link.ErrMemberWorkPending.Error() {
					return e.Result, link.ErrMemberWorkPending
				}
				if job.Resume && job.Recovery != nil && e.Failure == link.ErrMemberHistoryMissing.Error() && link.Digest(e.Result) == link.Digest(zero) {
					return e.Result, link.ErrMemberHistoryMissing
				}
				code := link.FailureCode(e.Failure)
				if code == "" {
					code = "worker_turn_failed"
				}
				return e.Result, errors.New(code)
			}
			return e.Result, nil
		case <-stopped:
			// A new connection cancels all callbacks immediately. Keep only
			// the original waiter for one heartbeat window so an exact exit
			// can still settle confirmed work without running it again.
			if context.Cause(use) == errMemberReconnect && ctx.Err() == nil {
				stopped = ctx.Done()
				reconcileUntil = time.Now().Add(20 * time.Second)
				continue
			}
			if ctx.Err() != nil {
				return zero, ctx.Err()
			}
			return zero, link.ErrAuthorization
		case <-tick.C:
			status := p.Status().ForRuntime(job.Runtime)
			if status.Completed(job.ID, job.Assignment) || status.CompletedMember(job.ID, pending.Member, pending.Generation, pending.Request) {
				continue
			}
			if status.Online && context.Cause(use) == errMemberReconnect && (reconcileUntil.IsZero() || time.Now().Before(reconcileUntil)) {
				continue
			}
			if !reconcileUntil.IsZero() || !status.Online || status.Report == nil || status.Report.Failure != "" {
				cancel(nil)
				return zero, errors.New("device disconnected; reconcile pending operation " + job.ID)
			}
		}
	}
}
func (s *snapshot) complete(e link.Event) {
	t := s.Turns[e.Operation]
	t.ManagedCodex = false
	t.Isolated = e.IsolationRequest != ""
	if !t.Isolated {
		t.ClaimRequest, t.ClaimGeneration = "", ""
	}
	t.Claimed, t.Done, t.Digest = false, true, t.finishDigest(e)
	s.setTurn(e.Operation, t)
}

// Match the exact failure, including the native receipt for released work.
// A generic failed or completed operation cannot authorize continuation.
func (t turn) matchesExit(member, runtime string, r link.MemberRecovery) bool {
	var proof *link.WorkExit
	if r.ExitFailure() == link.WorkInterrupted {
		proof = r.WorkExit()
	}
	return t.Done && !t.Isolated && t.Member == member && member != "" && t.Runtime == runtime && t.Generation == r.Generation && t.Request == r.Request &&
		t.Digest == t.finishDigest(link.Event{Operation: r.Operation, Request: r.Request, Failure: r.ExitFailure(), Interrupted: proof})
}

func (s Status) MemberExitMatches(member string, r link.MemberRecovery) bool {
	return s.turns[r.Operation].matchesExit(member, s.Runtime, r)
}

func (t turn) finishDigest(e link.Event) string {
	if e.IsolationRequest != "" {
		return link.Digest([]any{e.Operation, e.Request, e.Failure, e.IsolationRequest})
	}
	if e.Interrupted != nil {
		return link.Digest([]any{e.Operation, e.Request, e.Result, e.Failure, e.Interrupted})
	}
	if t.Member != "" || t.Runtime != "" {
		// Only a specific failure can authorize resuming confirmed work.
		return link.Digest([]any{e.Operation, e.Request, e.Result, e.Failure})
	}
	// Keep the original collaboration and single-slot receipt encoding.
	return link.Digest([]any{e.Operation, e.Result, e.Failure != ""})
}

func (p *Proxy) operationHTTP(w http.ResponseWriter, r *http.Request, id string) {
	session := r.Header.Get("X-Worker-Session")
	p.mu.Lock()
	valid := func() bool {
		s := p.current
		return s.active() && s.Scope.Execution && s.Device == id && s.Session == session && session != "" && p.writer.Check(true) == nil
	}
	ok := valid()
	p.mu.Unlock()
	if !ok {
		w.WriteHeader(401)
		return
	}
	var e link.Event
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, link.MaxTransfer))
	d.DisallowUnknownFields()
	if d.Decode(&e) != nil || d.Decode(new(any)) != io.EOF || len(e.Operation) != 26 || len(e.ID) != 26 {
		w.WriteHeader(400)
		return
	}
	p.mu.Lock()
	if !valid() {
		p.mu.Unlock()
		w.WriteHeader(401)
		return
	}
	s := p.current
	op := p.work[e.Operation]
	if s.Turns[e.Operation].Runtime != e.Runtime {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	if e.Kind == "finish" && s.Turns[e.Operation].Member == "" && s.Scope.Member == "" && e.Runtime == "" && e.Request != "" {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	if e.Kind == "finish" && (s.Scope.Member != "" || s.Turns[e.Operation].Member != "" || e.Runtime != "") && (e.Request == "" || s.Turns[e.Operation].Request != e.Request) {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	var tools string
	if op != nil {
		tools = op.job.Tools
	}
	if e.IsolationRequest != "" && e.IsolationRequest != s.Turns[e.Operation].ClaimRequest {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	if (s.Turns[e.Operation].Member != "" || e.IsolationRequest != "") && !e.ValidForJob(tools, op != nil && op.job.Inbox != nil, op != nil && op.job.Selection != "", op != nil && op.job.RunningInput) {
		p.mu.Unlock()
		w.WriteHeader(400)
		return
	}
	if e.Kind == "finish" && s.Turns[e.Operation].Done && s.Turns[e.Operation].Digest != s.Turns[e.Operation].finishDigest(e) {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	if e.Kind == "finish" && s.Turns[e.Operation].Done {
		p.mu.Unlock()
		json.NewEncoder(w).Encode(link.Reply{})
		return
	}
	if !s.pending(e.Operation) {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	p.mu.Unlock()
	if op != nil {
		op.mu.Lock()
		defer op.mu.Unlock()
		// Do not record a claim if the member has already lost access.
		// A matching exit can still settle a previously claimed job.
		if e.Kind != "finish" && op.authorize != nil && op.authorize(op.ctx) != nil {
			if e.Kind != "activity" {
				op.cancel(nil)
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	p.mu.Lock()
	offerLost := op != nil && !p.offers(op.job)
	if e.Kind != "finish" && offerLost || !valid() || !p.current.pending(e.Operation) || op != p.work[e.Operation] {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	if e.Kind != "claim" && !p.current.Turns[e.Operation].Claimed {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	if e.Kind == "finish" {
		next := p.current
		next.complete(e)
		if err := p.save(next); err != nil {
			p.mu.Unlock()
			w.WriteHeader(503)
			return
		}
		if op != nil {
			if op.session == session || context.Cause(op.ctx) == errMemberReconnect {
				op.done <- e
			} else {
				op.cancel(nil)
			}
		}
		p.mu.Unlock()
		json.NewEncoder(w).Encode(link.Reply{})
		return
	}
	if op == nil || op.ctx.Err() != nil || op.handle == nil && e.Kind != "claim" || op.session != session || time.Since(p.lastSync) >= 20*time.Second {
		p.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	var reply link.Reply
	if e.Kind == "claim" {
		next := p.current
		t := next.Turns[e.Operation]
		managed := t.Member != "" && op.job.Backend == "" && r.Header.Get(link.ManagedCodexHeader) == link.ManagedCodexMode
		reply.Isolation = r.Header.Get(link.IsolationHeader) == "1" && op.job.Backend == "" && (managed || t.Assignment != "") && op.job.Binding.Generation != ""
		if t.Claimed && (t.ManagedCodex != managed || (t.ClaimRequest != "") != reply.Isolation) {
			p.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		if !t.Claimed {
			t.Claimed, t.ManagedCodex = true, managed
			if reply.Isolation {
				t.ClaimRequest, t.ClaimGeneration = link.Digest(op.job), op.job.Binding.Generation
			}
			next.setTurn(e.Operation, t)
			// An unclaimed reservation must not erase the quarantine.
			for id, old := range next.Turns {
				if old.Isolated && old.wire(id).Owner() == t.wire(e.Operation).Owner() {
					if !reply.Isolation {
						p.mu.Unlock()
						w.WriteHeader(409)
						return
					}
					delete(next.Turns, id)
				}
			}
			if err := p.save(next); err != nil {
				p.mu.Unlock()
				w.WriteHeader(503)
				return
			}
		}
	}
	p.mu.Unlock()
	switch e.Kind {
	case "claim":
		reply.Job = &op.job
	case "activity":
		// Ephemeral diagnostics never consume the 256 business receipts.
		if r.Context().Err() != nil || len(e.Result.Events) > link.MaxActivityEvents {
			w.WriteHeader(400)
			return
		}
		if _, err := op.handle(op.ctx, e); err != nil {
			w.WriteHeader(409)
			return
		}
	case "input_update":
		// Read-only. Never cache or spend a business receipt on a hint.
		if !op.job.RunningInput || op.authorize == nil || e.Call != op.job.Call {
			w.WriteHeader(409)
			return
		}
		v, err := op.handle(op.ctx, e)
		if err != nil {
			w.WriteHeader(409)
			return
		}
		reply = v
	case "authorize", "inbox_authorize":
		// op.authorize ran under the operation lock. This check has no
		// side effects and must never reuse a previous authorization.
		if op.job.Backend != link.Claude && !((op.job.CodexPageRecovery() || op.job.Tools == link.MemberMaterials) && e.Kind == "authorize") || op.authorize == nil || op.job.Call != e.Call {
			w.WriteHeader(409)
			return
		}
		if _, err := op.handle(op.ctx, e); err != nil {
			w.WriteHeader(409)
			return
		}
	case "inbox_done", "inbox_page", "inbox_list", "inbox_read", "observe", "source", "upload", "page", "proof", "cli":
		digest := link.Digest(e)
		if old, ok := op.receipts[e.ID]; ok {
			if old.digest != digest {
				w.WriteHeader(409)
				return
			}
			reply = old.reply
		} else {
			if len(op.receipts) >= 256 {
				w.WriteHeader(429)
				return
			}
			callCtx := op.ctx
			if e.Kind == "cli" && (tools == link.MemberReadTools || tools == link.MemberSendTools || tools == link.NotificationSendTools) && membertools.IsRead(e.Args[0]) {
				use, cancel := context.WithCancel(op.ctx)
				defer cancel()
				stop := context.AfterFunc(r.Context(), cancel)
				defer stop()
				callCtx = use
			}
			v, err := op.handle(callCtx, e)
			reply = v
			if err != nil {
				reply.Failure = err.Error()
			}
			if delivery := reply.Delivery; delivery != nil {
				if delivery.Finish != nil {
					defer delivery.Finish()
				}
				reply.Delivery = &link.Delivery{Check: delivery.Check}
				reply = op.boundRead(reply)
			}
			if e.Kind != "source" {
				op.receipts[e.ID] = receipt{digest, reply}
			}
		}
	default:
		w.WriteHeader(400)
		return
	}
	if e.Kind == "source" {
		if reply.Failure != "" || reply.Source == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("Accept") != link.ArchiveType {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		// Extend only the authorized download. Release a blocked writer on
		// revocation or Space shutdown before releasing the operation lock.
		ctx, cancel := context.WithCancel(op.ctx)
		defer cancel()
		detach := context.AfterFunc(r.Context(), cancel)
		defer detach()
		controller := http.NewResponseController(w)
		_ = controller.SetWriteDeadline(time.Now().Add(link.SourceTimeout))
		done := make(chan struct{})
		stop := context.AfterFunc(ctx, func() {
			_ = controller.SetWriteDeadline(time.Now())
			close(done)
		})
		defer func() {
			if !stop() {
				<-done
			}
		}()
		w.Header().Set("Content-Type", link.ArchiveType)
		// A failed stream has no gzip trailer. The receiver rejects it
		// without retrying a changed source as a connection failure.
		_ = reply.Source.WriteArchive(ctx, w)
		return
	}
	if op.job.Member != "" {
		// A Room callback may outlive the grant. Check again before releasing
		// the page or acknowledging proof, without holding the lock over I/O.
		p.mu.Lock()
		authorized := valid() && time.Since(p.lastSync) < 20*time.Second
		p.mu.Unlock()
		if !authorized || op.authorize != nil && op.authorize(op.ctx) != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// Canceled input must not enable work. Keep completed tool receipts
		// intact so a committed publication can still be reconciled.
		if op.ctx.Err() != nil && (e.Kind != "cli" || len(e.Args) != 1 || e.Args[0] != membertools.Send) {
			reply = link.Reply{Failure: context.Canceled.Error()}
		}
	}
	if delivery := reply.Delivery; delivery != nil {
		use, release, err := delivery.Check(op.ctx)
		if err != nil {
			reply = link.Reply{Failure: "Access changed. No result delivered. Check tools_list before continuing."}
		} else {
			defer release()
			controller := http.NewResponseController(w)
			_ = controller.SetWriteDeadline(time.Now().Add(15 * time.Second))
			done := make(chan struct{})
			stop := context.AfterFunc(use, func() { _ = controller.SetWriteDeadline(time.Now()); close(done) })
			defer func() {
				if !stop() {
					<-done
				}
			}()
			if use.Err() != nil || r.Context().Err() != nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			if json.NewEncoder(w).Encode(reply) == nil {
				_ = controller.Flush()
			}
			return
		}
	}
	json.NewEncoder(w).Encode(reply)
}

// Charge escaped wire bytes to the operation. Never cache a prefix as a
// successful response, or let retries execute the same rejected read again.
func (op *operation) boundRead(reply link.Reply) link.Reply {
	raw, err := json.Marshal(reply)
	if err != nil || len(raw)+1 > link.MaxTransfer || len(reply.Output)+len(reply.Failure) > 128<<10 {
		return link.Reply{Failure: "Result not delivered in full. Narrow the request or use a smaller page."}
	}
	if op.readBytes+len(raw) > 4<<20 {
		return link.Reply{Failure: "Read budget exhausted. No result delivered. Stop and narrow the task in a new turn."}
	}
	op.readBytes += len(raw)
	return reply
}

// WaitSettled joins the server's obligation, not necessarily a native exit.
// A managed claim can also settle after explicit revocation and callback
// cleanup. Loss of connectivity or expiry alone leaves it pending.
func (p *Proxy) WaitSettled(ctx context.Context, id string) error {
	for {
		p.mu.Lock()
		s, ch := p.current, p.changed
		settled := s.Turns[id].Done || p.interrupted(id)
		p.mu.Unlock()
		if settled {
			return nil
		}
		if !s.pending(id) || !s.active() && !s.Turns[id].ManagedCodex {
			return link.ErrUnsettled
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
