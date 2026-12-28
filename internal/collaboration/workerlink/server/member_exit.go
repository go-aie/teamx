package server

import link "github.com/go-aie/teamx/internal/collaboration/workerlink"

// ImportMemberExit is an isolated, local operator action after a grant was
// revoked. The controller obtains the minimal receipt from the locked device
// directory independently of the old HTTP credential. No job is dispatched.
func (p *Proxy) ImportMemberExit(device, member string, e link.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.current
	id, request := e.Operation, e.Request
	t, ok := s.Turns[id]
	if !ok || p.interrupted(id) || e.Runtime != t.Runtime || !s.Revoked || s.Device != device || member == "" || (t.Member != member && s.Scope.Member != member) || len(request) != 64 || t.Request != request || p.work[id] != nil {
		return link.ErrUnsettled
	}
	// Validate the same bounded summary as the live finish path. Keep it
	// intact for finishDigest, including on a repeated import after restart.
	if e.Kind != "finish" || !e.ValidMemberEvent() {
		return link.ErrUnsettled
	}
	if t.Member == "" && (len(e.Result.Events) != 0 || e.Result.EventsTruncated) {
		return link.ErrUnsettled // Legacy single-slot grants use minimal receipts.
	}
	success := e.Failure == "" && e.Result.StopReason == "end_turn"
	failed := e.Failure == "worker_turn_failed" && e.Result.StopReason == ""
	if !success && !failed {
		return link.ErrUnsettled
	}
	if t.Done {
		if t.Digest != t.finishDigest(e) {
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
