package claude

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
)

// Re-read the joined CLI's transcript before acknowledging any page. A
// supplemental proof must never be downgraded to pre-release pending work.
func (s *session) confirm(ctx context.Context, p *agent.RoomPage) ([]string, error) {
	bodies, err := s.verifyHistory()
	if err != nil {
		return nil, err
	}
	if err = s.save(); err != nil {
		return nil, err
	}
	if err = p.Confirm(ctx, p.Call, bodies[len(bodies)-1]); err != nil {
		if !s.Released && (!s.More || p.Inbox != nil && p.Inbox.End != nil) {
			return nil, errors.Join(ErrWorkPending, err)
		}
		return nil, err
	}
	return bodies, nil
}

func (s *session) verifyHistory() ([]string, error) {
	rows, sum, err := s.history()
	if err != nil {
		return nil, err
	}
	bodies, err := s.proof(rows)
	if err != nil {
		return nil, err
	}
	s.History = sum
	return bodies, nil
}

// A work process never gets Inbox tools. At a tool boundary finish it
// locally, join it, then use the existing restricted receiver on the same
// thread and deadline. Only one extra page is offered per execution.
func (s *session) work(ctx context.Context, prompt string, bodies []string) error {
	check := s.Updates
	for {
		if err := s.Authorize(ctx); err != nil {
			if s.Released {
				return err
			}
			return errors.Join(ErrWorkPending, err)
		}
		s.Released, s.PendingUpdate = true, false
		if err := s.save(); err != nil {
			return err
		}
		step := *s
		var update *agent.RoomUpdate
		if check != nil {
			step.localAck = &atomic.Bool{}
			step.Call = func(ctx context.Context, id, name, args string) (string, error) {
				out, err := s.Call(ctx, id, name, args)
				if errors.Is(err, membertools.ErrChannel) || name == membertools.Send && err == nil {
					return out, err
				}
				u, e := check(ctx)
				if errors.Is(e, membertools.ErrChannel) {
					return "", e
				}
				if e == nil && u != nil {
					update = u
					step.localAck.Store(true)
				}
				return out, err
			}
		}
		err := step.run(ctx, uuid(), prompt, bodies, true)
		if errors.Is(err, ErrPending) {
			return err
		}
		if _, e := s.verifyHistory(); e != nil {
			return errors.Join(err, e)
		}
		if err != nil {
			return errors.Join(err, s.save())
		}
		if update == nil {
			return nil
		}
		check = nil
		p := update.Page
		n := len(s.Pages)
		if p == nil || p.Call == "" || p.Call == s.Pages[n-1].Call || p.Confirm == nil || p.Inbox == nil || p.Inbox.Advance || p.Inbox.Call == nil || p.Inbox.Directory == "" || p.Inbox.End != nil || p.Next != nil {
			return errProof
		}
		s.PendingUpdate = true
		if err := s.receiveInbox(ctx, p, update); err != nil {
			return err
		}
		if len(s.Pages) == n {
			// The receiver finished privately without taking a page.
			s.PendingUpdate = false
			_, err := s.verifyHistory()
			return err
		}
		if s.More {
			return errProof
		}
		bodies, err = s.confirm(ctx, p)
		if err != nil {
			return err
		}
		prompt = "Host confirmed the additional input. Continue only the remaining work under the latest instructions."
	}
}
