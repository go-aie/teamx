package codex

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
)

var ErrMemberWorkPending = errors.New("member page recorded before work release")

func (w *worker) RunPrompt(ctx context.Context, p []agent.ContentBlock) (agent.TurnResult, error) {
	return w.RunPage(ctx, p, nil)
}

// The caller can reopen an interrupted member page with its original Call.
// In that case Confirm checks the full native body against the host's saved
// page. Read must not deliver the page again.
func (w *worker) RunPage(ctx context.Context, p []agent.ContentBlock, page *agent.RoomPage) (r agent.TurnResult, err error) {
	if w.updates != nil && (page == nil || !w.inject || !w.reuse || w.tool == nil || page.Inbox != nil && (page.Inbox.End != nil || page.Inbox.Directory == "")) {
		return r, errProof
	}
	if page != nil && page.Inbox != nil && !w.inject {
		return r, errProof
	}
	if w.owner == nil || w.pending != 0 || w.v.Active {
		return r, errors.New("Codex session unavailable")
	}
	if page == nil {
		if w.inject || !w.v.Ready && !w.v.PendingWork {
			return r, errProof
		}
	} else if page.Confirm == nil || page.Call == "" || page.Read == nil {
		return r, errProof
	}
	if w.inject {
		if page.Authorize != nil {
			previous := w.authorize
			defer func() { w.authorize = previous }()
			w.authorize = page.Authorize
		}
		w.inbox = page.Inbox != nil
		// Only a new Call may use a different delivery path. admitInjection
		// below requires settlement or the original closed-page receipt.
		if page.Call == w.v.Call && w.inbox != (w.v.Inbox != nil || w.v.Selection) {
			return r, errProof
		}
		if w.inbox && (!w.reuse || w.tool == nil || page.Inbox.Call == nil || (page.Call == w.v.Call) != (page.Inbox.Directory == "")) {
			return r, errProof
		}
		if err = w.v.admitInjection(page.Call, page.Previous); err != nil {
			return r, err
		}
		if err = w.checkHistory(); err != nil {
			return r, err
		}
	}
	var prompt strings.Builder
	for _, b := range p {
		if b.Type != "text" {
			return r, errors.New("Codex requires text input")
		}
		prompt.WriteString(b.Text)
		prompt.WriteString("\n")
	}
	a := &turnActivity{observe: w.observe, measure: w.measure}
	w.activity.Store(a)
	defer w.activity.Store(nil)
	ctx, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	if page != nil && !w.inject {
		w.v.Ready, w.v.PendingWork = false, false
	}
	w.v.ExitedRequest = ""
	w.v.Active = true
	if err = w.save(); err != nil {
		return r, err
	}
	defer func() {
		if !errors.Is(err, ErrPending) {
			w.v.Active = false
			if w.inject && (w.v.hasMemberPage() && page.Call == w.v.Call || w.v.Selection && w.v.ExitedRequest != "") {
				var e error
				w.v.HistorySHA256, e = w.historyDigest()
				if e != nil {
					err = errors.Join(err, e)
				} else if err == nil && r.StopReason == "end_turn" && w.v.Ready {
					w.v.ExitedRequest = w.request
				}
			}
			saveErr := w.save()
			if err != nil && saveErr == nil && !w.v.afterWork() && w.tool != nil && page != nil && page.Call == w.v.Call && w.v.hasMemberPage() && (!w.v.More || page.Inbox != nil && page.Inbox.End != nil) && !w.v.Ready && (w.v.PendingWork || w.v.AwaitingProof) && w.v.HistorySHA256 != "" {
				// The Server must independently verify confirmation. The next
				// attempt must still prove this exact page on this thread.
				err = errors.Join(ErrMemberWorkPending, err)
			}
			err = errors.Join(err, saveErr)
		}
	}()

	var input receivedPage
	work := func(s *server) error {
		r, err = w.runWork(ctx, s, a, prompt.String(), input)
		return err
	}
	if page == nil {
		err = w.withServer(ctx, work)
		return r, err
	}

	// Only this invocation may continue selecting. Keep the last confirmed
	// Call for work, even when the final receive elects to read nothing.
	// Both paths release the receive subscription before inspecting history.
	// Without reuse, exiting the receive process releases it.
	err = w.withServer(ctx, func(s *server) error {
		var previous []state
		for next := page; next != nil; next = next.Next {
			var received receivedPage
			if e := w.receivePage(ctx, s, next, &received); e != nil {
				return e
			}
			if !w.reuse {
				input = received
				return nil
			}
			if e := s.unsubscribe(w.v.Thread); e != nil {
				return e
			}
			if e := w.checkServer(ctx, s); e != nil {
				return e
			}
			if received.skipped {
				if next.Inbox == nil || next.Inbox.End == nil {
					return errProof
				}
				// All earlier pages already passed strict pre-work proof.
				// Recheck each against this same unsubscribed rollout.
				for _, v := range previous {
					reader := worker{dir: w.dir, v: v}
					body, e := reader.rolloutBody(v.Call, true)
					if e != nil || hashText(body) != v.BodySHA256 {
						return errProof
					}
				}
				if e := w.checkSelectionEnd(received.turn, input.call != ""); e != nil {
					return e
				}
				if e := next.Inbox.End(ctx); e != nil {
					return e
				}
				w.v.Selection = true
				if input.call == "" {
					r.StopReason = "end_turn"
					w.v.ExitedRequest = w.request
					return nil
				}
				w.v.More, w.v.PendingWork = false, true
				input.turn = received.turn
				break
			}
			input, page = received, next
			if e := w.confirmDelivery(ctx, page, &input); e != nil {
				return e
			}
			if page.Next == nil {
				if input.More {
					// This receive job has settled. The saved More flag keeps
					// work disabled until a later job confirms the final page.
					r.StopReason = "end_turn"
					return nil
				}
				break
			}
			if page.Next.Call == page.Call || page.Next.Inbox == nil || page.Next.Inbox.Advance {
				return errProof
			}
			previous = append(previous, w.v)
		}
		if e := w.checkServer(ctx, s); e != nil {
			return e
		}
		s.steer.check = w.updates
		if e := work(s); e != nil || s.steer.workTurn == "" {
			return e
		}
		// Same execution, server, deadline and thread. Never hand the
		// body to a working tool or trust a nested code-mode result.
		next, workTurn := s.steer.update.Page, s.steer.workTurn
		s.steer, s.memberTool, s.publish = steering{}, nil, nil
		if e := s.unsubscribe(w.v.Thread); e != nil {
			return e
		}
		if next == nil || next.Call == "" || next.Call == page.Call || next.Inbox == nil || next.Inbox.Call == nil || next.Inbox.Advance || next.Inbox.End != nil || next.Confirm == nil {
			return errProof
		}
		prior, original := w.v, page
		page, input = next, receivedPage{workTurn: workTurn}
		if e := w.receivePage(ctx, s, page, &input); e != nil {
			return e
		}
		if e := s.unsubscribe(w.v.Thread); e != nil {
			return e
		}
		if e := w.checkServer(ctx, s); e != nil {
			return e
		}
		reader := worker{dir: w.dir, v: prior}
		if body, e := reader.rolloutBody(prior.Call, true); e != nil || hashText(body) != prior.BodySHA256 || input.More {
			return errProof
		}
		if input.skipped {
			// A clean receive without handoff leaves this update unread.
			page = original
			return w.checkSelectionEnd(input.turn, false)
		}
		if e := w.confirmDelivery(ctx, page, &input); e != nil {
			return e
		}
		return work(s)
	})
	if err != nil || w.reuse {
		return r, err
	}
	if err = w.confirmDelivery(ctx, page, &input); err == nil && !input.More {
		err = w.withServer(ctx, work)
	}
	return r, err
}

// Only a modeled receive has a native turn ID. On recovery, the body comes
// directly from native history during confirmation.
type receivedPage struct {
	agent.PageContent
	call, turn string
	skipped    bool
	workTurn   string
}

func (w *worker) receivePage(ctx context.Context, s *server, page *agent.RoomPage, input *receivedPage) error {
	input.call = page.Call
	th, err := w.attach(s, "receive")
	if err != nil {
		return err
	}
	if w.v.AwaitingPage {
		w.v.Thread, w.v.AwaitingPage = th.ID, false
		if err = w.save(); err != nil {
			return err
		}
	}
	if err = w.checkServer(ctx, s); err != nil {
		return err
	}
	if w.inject && input.call == w.v.Call {
		return nil
	}
	if page.Inbox != nil && !page.Inbox.Advance {
		return w.receiveInbox(ctx, s, page.Inbox, input)
	}
	input.PageContent, err = page.Read(ctx)
	if err != nil {
		return err
	}
	if input.Body == "" || input.PNG != "" && !w.SupportsImages() {
		return errProof
	}
	if w.inject {
		w.v.Selection = page.Inbox != nil
		return w.injectPage(s, input.call, input.PageContent)
	}
	start := time.Now()
	input.turn, _, err = s.run(ctx, th.ID, "receive", input.call, input.Body, nil)
	w.elapsed("receive", start)
	return err
}

func (w *worker) confirmDelivery(ctx context.Context, page *agent.RoomPage, input *receivedPage) error {
	if page.Call != input.call {
		return errProof
	}
	if w.inject {
		start := time.Now()
		body, err := w.rolloutBody(page.Call, false)
		if err != nil || w.v.Call != page.Call || hashText(body) != w.v.BodySHA256 || input.Body != "" && body != input.ReceiptBody() {
			return errProof
		}
		input.PageContent = agent.PageContent{Body: body, More: w.v.More}
		w.elapsed("history", start)
		return w.confirmInput(ctx, page, input.PageContent)
	}
	confirm := func(reader *server) error {
		start := time.Now()
		var read struct{ Thread thread }
		if err := reader.call("thread/read", object{"threadId": w.v.Thread, "includeTurns": true}, &read); err != nil {
			return err
		}
		w.elapsed("history", start)
		return w.confirmPage(ctx, read.Thread, input.turn, page, input.PageContent)
	}
	if !w.reuse {
		return w.withServer(ctx, confirm)
	}
	// A modeled receive still requires an independent reader. Leave the
	// running server's configuration and credentials untouched.
	env := appServerEnv(ctx, w.dir, filepath.Join(w.dir, "native"))
	return w.serve(ctx, env, func(reader *server, _ int) error { return confirm(reader) })
}

func (w *worker) runWork(ctx context.Context, s *server, a *turnActivity, prompt string, input receivedPage) (agent.TurnResult, error) {
	var r agent.TurnResult
	native, e := w.attach(s, "worker")
	if e != nil {
		return r, e
	}
	if e = w.checkServer(ctx, s); e != nil {
		return r, e
	}
	if w.inject {
		e = w.beginReceivedWork(ctx, native, input.call, input.Body, input.turn)
	} else {
		e = w.v.beginWork(native)
	}
	if e != nil {
		return r, e
	}
	if e = w.save(); e != nil {
		return r, e
	}
	s.activity, s.publish = a, w.send
	if w.tool != nil {
		s.memberTool = func(ctx context.Context, call, tool, args string) (string, error) {
			if err := w.checkServer(ctx, s); err != nil {
				return "", errors.Join(ErrMemberChannel, err)
			}
			return w.tool(ctx, call, tool, args)
		}
	} else if w.reuse {
		s.publish = func(ctx context.Context, call, body string) (string, error) {
			if err := w.checkServer(ctx, s); err != nil {
				return "", err
			}
			return w.send(ctx, call, body)
		}
	}
	start := time.Now()
	_, r, e = s.run(ctx, native.ID, "worker", rand.Text(), "Host confirmed input. Work is now enabled.\n"+prompt, w.cli)
	w.elapsed("work", start)
	snapshot := a.snapshot()
	r.Events, r.EventsTruncated = snapshot.Events, snapshot.EventsTruncated
	return r, e
}

func (w *worker) elapsed(name string, start time.Time) {
	if w.measure != nil {
		w.measure(name, time.Since(start))
	}
}

// Pin the credentials actually given to this process. A second account/read
// on the same server can return a cached login even after local revocation.
func (w *worker) checkServer(ctx context.Context, s *server) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if !w.reuse {
		return nil
	}
	data, account, e := w.login()
	if e != nil {
		return e
	}
	if account != w.v.Account || sha256.Sum256(data) != s.loginDigest {
		return ErrLogin
	}
	return w.v.runtimeID().check(w.binary)
}

func (w *worker) confirmPage(ctx context.Context, native thread, turn string, page *agent.RoomPage, content agent.PageContent) error {
	if err := native.verify(w.v.Thread, turn, page.Call, content.Body); err != nil {
		return err
	}
	w.v.Turn, w.v.Call, w.v.BodySHA256 = turn, page.Call, hashText(content.Body)
	if err := w.save(); err != nil {
		return err
	}
	return w.confirmInput(ctx, page, content)
}

func (w *worker) confirmInput(ctx context.Context, page *agent.RoomPage, content agent.PageContent) error {
	if err := page.Confirm(ctx, page.Call, content.Body); err != nil {
		return err
	}
	w.v.AwaitingProof = false
	w.v.PendingWork = !content.More
	return nil
}

func (v *state) beginWork(native thread) error {
	if v.hasMemberPage() {
		return errProof
	}
	if v.PendingWork {
		body, err := native.receipt(v.Thread, v.Turn, v.Call)
		if err != nil || hashText(body) != v.BodySHA256 {
			return errProof
		}
		v.PendingWork, v.Ready = false, true
	}
	if !v.Ready {
		return errProof
	}
	return nil
}
