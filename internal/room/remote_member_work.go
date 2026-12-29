package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/inputstream"
)

// Saved at handoff, before the device can act. This is a lookup key, never
// proof that work started. The owner retains only its most recent exit.
type memberInterruption struct {
	Operation, Request string
	Turn               uint64
	Missing            bool
}

func (v remoteSession) interruptedRecovery() *link.MemberRecovery {
	p := v.Page
	x := p.Interrupted
	failure := link.WorkInterrupted
	if x.Missing {
		failure = link.ErrMemberHistoryMissing.Error()
	}
	return &link.MemberRecovery{Operation: x.Operation, Request: x.Request, Generation: v.Binding.Generation,
		Work: p.Work, Call: p.Call, OriginalBody: p.Body, OriginalRole: v.Instructions, PreviousFailure: failure, Released: true, Supplemental: p.AfterWork}
}

// The operation recorded before work release binds the saved input. It
// does not prove exit. Only a manual transfer may use an isolated page.
func (v remoteSession) isolatedPage(st server.Status) bool {
	p := v.Page
	return v.isolated(st) && v.Started && (v.Tools == link.MemberTools || v.Tools == link.UnifiedDMTools) && p != nil && p.Confirmed &&
		p.Interrupted != nil && !p.Interrupted.Missing && p.Interrupted.Operation == v.Operation && p.Interrupted.Request == v.Request
}

func (v remoteSession) matchesInterruptedExit(st server.Status) bool {
	p := v.Page
	caps := st.MemberInput()
	supported := v.Tools == link.UnifiedDMTools && caps.UnifiedDM && caps.WorkRecovery || v.Tools == link.MemberTools && caps.WorkRecovery || v.Tools == link.MemberMaterials && caps.Materials
	return p != nil && p.Interrupted != nil && v.Started && supported &&
		(v.Operation == "" || v.Operation == p.Interrupted.Operation && v.Request == p.Interrupted.Request) &&
		v.matchesMemberDevice(st) &&
		st.Runtime == v.Choice.Runtime && st.MemberExitMatches(v.Member, *v.interruptedRecovery())
}

// On Server restart the original Worker may still be returning its receipt.
// Poll only the bound exit, leaving all admission and configuration checks
// in place. No local file reads from the member scheduling loop.
func (f remoteFactory) interruptedExit(dir string, t *TurnRecord) func() bool {
	v, err := readRemote(dir)
	if err != nil || f.proxy == nil || v.Page == nil || v.Page.Interrupted == nil || v.Page.Interrupted.Missing ||
		v.Page.Work != t.WorkID || v.Page.Interrupted.Turn != t.Number || v.Binding.Generation != t.WorkGeneration || v.Binding.MemberIdentity != f.member {
		return nil
	}
	return func() bool { return v.matchesInterruptedExit(f.status()) }
}

func (s *service) checkWorkControl(id MemberIdentity, work string, turn uint64) error {
	control, err := s.store.loadScheduling(id)
	if err != nil {
		return err
	}
	if !control.Enabled || control.UserStop != nil && (control.UserStop.WorkID == work || control.UserStop.Turn == turn) {
		return link.ErrAuthorization
	}
	return nil
}

// Only the additional page can still lack a Room receipt. Authenticate its
// original bound result, then reuse the Room's idempotent publication and
// the original coordinator. No replacement read, new Call or cursor repair.
func (s *service) settleSupplement(ctx context.Context, v remoteSession) error {
	id, cp := v.Binding.MemberIdentity, v.Page
	if cp.Confirmed {
		return nil
	}
	if !cp.AfterWork || cp.Interrupted.Missing {
		return ErrIdentity
	}
	p, err := s.inputStorage(id)
	if err != nil {
		return err
	}
	return p.run(ctx, "recover_receipt", func(ctx context.Context) error {
		state, exists, err := p.repository.CurrentState()
		if err != nil {
			return err
		}
		if !exists || state.Owner != inputMember(id) || state.Execution.Generation != v.Binding.Generation || state.Execution.Turn != cp.Interrupted.Turn || len(state.Attempts) != 2 || state.Closed {
			return ErrIdentity
		}
		a := state.Attempts[1]
		b, ok := state.Calls[cp.Call]
		if !ok || b.Request != a.Request || b.Stream != a.Stream || a.Request.ID != cp.Call ||
			a.Execution != state.Execution || a.ID != inputstream.Ref("page_", state.Owner, a.Execution, cp.Call) ||
			a.Kind != "room" || a.Stream != roomStreamRef(id) || a.Through != cp.Through || a.HasMore || !a.ReceiptRequired ||
			a.From != state.Attempts[0].Through || !state.Attempts[0].Received || len(a.Entries) != 1 {
			return ErrIdentity
		}
		data, err := p.repository.Result(state.Execution, a.ID)
		var result inputPageResult
		if err != nil || json.Unmarshal(data, &result) != nil || len(result.Images) != 0 || link.Fingerprint(string(result.Body)) != cp.Body {
			return ErrIdentity
		}
		s.store.mu.Lock()
		w, err := p.loadContinuationLocked()
		s.store.mu.Unlock()
		if err != nil {
			return err
		}
		if w.WorkID != cp.Work || w.Closure != nil || w.CurrentExecution != a.Execution || w.Origin.Execution != a.Execution ||
			len(w.Pages) != 2 || w.Pages[1].ID != a.ID || w.Pages[0].ID != state.Attempts[0].ID {
			return ErrIdentity
		}
		if err := s.checkWorkControl(id, w.WorkID, a.Execution.Turn); err != nil {
			return err
		}
		if a.Phase == "settled" && a.Received {
			return nil
		}
		if a.Phase != "awaiting_confirmation" || a.Received {
			return ErrIdentity
		}
		if _, err := s.room.Call[ReadConfirmation](ctx, ConfirmInputRead{MemberIdentity: id, Attempt: a}); err != nil {
			return err
		}
		return p.result(p.repository.SettleOwned(a.Execution, a.ID, a.Proof()))
	})
}

func (t *remoteTurn) settleInterrupted(ctx context.Context) error {
	if err := t.memberAuthorized(ctx); err != nil {
		return err
	}
	p := t.state.Page
	if err := t.input().service.settleSupplement(ctx, t.state); err != nil {
		return err
	}
	p.Confirmed = true
	return nil
}

// Check before preparing the next execution, while the original coordinator
// and its saved result still exist. Recheck at transfer and dispatch.
func (s *service) checkInterruptedWork(ctx context.Context, dir string, v remoteSession, view *workContinuationView, transfer bool) error {
	id := v.Binding.MemberIdentity
	x := v.Page.Interrupted
	if view.Execution.Turn != x.lastTurn() {
		return ErrIdentity
	}
	if err := s.checkWorkControl(id, view.WorkID, view.Execution.Turn); err != nil {
		return err
	}
	if !v.Page.Confirmed || v.Operation != "" && !v.Isolated {
		if err := s.settleSupplement(ctx, v); err != nil {
			return err
		}
		v.Page.Confirmed = true
		v.Operation, v.Request = "", ""
		if err := s.store.save(filepath.Join(dir, "remote.json"), v, 128<<10); err != nil {
			return err
		}
	}
	p := s.store.continuationInputHandle(id)
	if p == nil {
		return ErrIdentity
	}
	// Validate the same protected page set before spending a turn or rotating.
	w, err := inputOwnerValue(ctx, p, "work_context", func(context.Context) (workContinuation, error) {
		s.store.mu.Lock()
		defer s.store.mu.Unlock()
		w, err := p.loadContinuationLocked()
		if err != nil {
			return w, err
		}
		if w.Closure != nil || w.WorkID != view.WorkID || w.CurrentExecution != view.Execution || w.Revision != view.Revision {
			return w, ErrConflict
		}
		err = p.captureContinuationEvidenceLocked(&w)
		return w, err
	})
	if err != nil {
		return err
	}
	_, _, err = s.interruptedRequest(v.Page, w, transfer)
	return err
}

func (x memberInterruption) lastTurn() uint64 {
	if x.Missing {
		return x.Turn + 1
	}
	return x.Turn
}

func (t *remoteTurn) prepareInterruptedWork(ctx context.Context, job *link.Job, old remoteSession) error {
	s := t.input()
	p := old.Page
	b := job.Binding
	b.Generation = old.Binding.Generation
	role := job.Instructions
	if !job.Resume && b.Generation == dshStateDir("session.json") {
		role = strings.TrimSuffix(role, rotatedSessionNotice)
	}
	st := t.status()
	if t.isolatedRecovery {
		if job.Resume || !old.isolatedPage(st) || old.Device != t.device || old.Host != t.host {
			return link.ErrAuthorization
		}
	} else if old.Operation != "" || !old.matchesInterruptedExit(st) {
		return link.ErrAuthorization
	}
	if !s.service.isDirect || s.private != nil || t.page != nil || !p.Confirmed || old.Binding != b || old.Member != job.Member ||
		old.Tools != t.state.Tools || old.Choice != t.state.Choice || old.Instructions != link.Fingerprint(role) {
		return link.ErrAuthorization
	}
	store := s.storage.store
	store.mu.Lock()
	w, err := s.storage.loadContinuationLocked()
	store.mu.Unlock()
	if err != nil {
		return err
	}
	x := p.Interrupted
	if w.WorkID != p.Work || w.Closure != nil || w.CurrentExecution != s.execution || w.Origin.Execution.Generation != b.Generation ||
		w.Origin.Execution.Turn != x.Turn || x.lastTurn()+1 != s.execution.Turn || x.Missing && job.Resume {
		return ErrIdentity
	}
	work, err := s.continuationContext(ctx, false)
	if err != nil {
		return err
	}
	if work == nil || work.NewHuman || work.Request == "" {
		return errHistoryAccess
	}
	body, request, err := s.service.interruptedRequest(p, w, !job.Resume)
	if err != nil {
		return err
	}
	if len(request.Requests) != work.MaterialCount {
		return ErrIdentity
	}
	t.previousReplies = request.Published
	job.Call = rand.Text()
	if !t.isolatedRecovery {
		job.Recovery = old.interruptedRecovery()
		job.Recovery.ContextDigest = link.Fingerprint(body)
	}
	job.Prompt = append(job.Prompt, agent.ContentBlock{Type: "text", Text: "Continue only unfinished steps under current authorization. Respect later corrections and withdrawals. Skip successful effects. For unrecorded writes, verify the original target first and stop if uncertain. Do not repeat a published reply."})
	t.page = t.recoveryPage(job.Call, body)
	s.roomThrough = s.startSeq
	return nil
}

type memberWorkRequest struct {
	Requests  []agentRoomMessage `json:"confirmed_requests"`
	Published []agentRoomMessage `json:"published_replies,omitempty"`
}

// Rebuild every delivered page in order from the protected Work locations.
// Only Room publications by this member during this Work are role-visible.
func (s *service) interruptedRequest(p *memberCheckpoint, w workContinuation, transfer bool) (string, *memberWorkRequest, error) {
	room, err := s.store.LoadRoom()
	if err != nil {
		return "", nil, err
	}
	id := w.MemberIdentity
	if len(w.Pages) != 1 && len(w.Pages) != 2 || p.AfterWork != (len(w.Pages) == 2) || room.RoomIdentity != id.RoomIdentity {
		return "", nil, ErrIdentity
	}
	last := w.Pages[len(w.Pages)-1]
	if w.Origin.Execution.Turn != p.Interrupted.Turn || w.Pages[0].Through != w.Origin.Room.Through || last.ID != inputstream.Ref("page_", inputMember(id), w.Origin.Execution, p.Call) || last.Through != p.Through {
		return "", nil, ErrIdentity
	}
	var request memberWorkRequest
	for i, page := range w.Pages {
		if page.Execution != w.Origin.Execution || page.Kind != "room" || page.Evidence == nil || !page.Evidence.Received || page.Through != page.Snapshot.Through ||
			i > 0 && page.From != w.Pages[i-1].Through {
			return "", nil, ErrIdentity
		}
		digest := p.Body
		if i == 0 && p.AfterWork {
			digest = p.FirstBody
		}
		messages, err := s.confirmedRoomMessages(room, id, page, page.ID == last.ID, digest)
		if err != nil {
			return "", nil, err
		}
		request.Requests = append(request.Requests, messages...)
	}
	for _, m := range room.Messages {
		if m.Seq <= w.Pages[0].Through {
			continue
		}
		if m.AuthorMembershipID == id.MembershipID && m.Author == agentCallerIdentity(id).Author && m.ordinary() {
			msg := projectRoomMessage(m)
			for i := range msg.Attachments {
				msg.Attachments[i].Save = ""
			}
			request.Published = append(request.Published, msg)
		} else if m.Seq > p.Through && room.deliverable(m, id) {
			return "", nil, errors.New("new input requires reconciliation before continuing the saved request")
		}
	}
	if transfer && (hasMemberFiles(request.Requests) || hasMemberFiles(request.Published)) {
		return "", nil, errMaterialTransfer
	}
	data, err := json.Marshal(request)
	if len(data) > 128<<10 {
		return "", nil, ErrCapacity
	}
	return string(data), &request, err
}
