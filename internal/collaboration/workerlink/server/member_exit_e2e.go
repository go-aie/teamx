//go:build e2e

package server

import (
	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

// ImportMemberExit is an isolated, local operator action after a grant was
// revoked. The controller obtains the minimal receipt from the locked device
// directory independently of the old HTTP credential. No job is dispatched.
func (p *Proxy) ImportMemberExit(device, member string, e link.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.current
	id, request := e.Operation, e.Request
	t, ok := s.Turns[id]
	if !ok || !s.Revoked || s.Device != device || member == "" || s.Scope.Member != member || len(request) != 64 || t.Request != request || p.work[id] != nil {
		return link.ErrUnsettled
	}
	if e.Kind != "finish" || e.Failure != "" || link.Digest(e.Result) != link.Digest(agent.TurnResult{StopReason: "end_turn"}) {
		return link.ErrUnsettled
	}
	if t.Done {
		if t.Digest != finishDigest(e) {
			return link.ErrUnsettled
		}
		return nil
	}
	if !t.Claimed {
		return link.ErrUnsettled
	}
	s.complete(e)
	return p.save(s)
}
