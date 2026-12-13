package browser

import (
	"bufio"
	"encoding/json"
	"net"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/computer"
)

// Consent retains at most one explicitly approved Chrome port in memory.
// No tab, action sequence or turn grant is carried into another turn.
type Consent struct {
	mu         sync.Mutex
	idle       *port
	generation uint64
}

type port struct {
	net.Conn
	frames                            chan []byte
	done                              chan struct{}
	binding                           computer.Binding
	session, site, contract, previous string
	write                             bool
	deadline                          time.Time
	timer                             *time.Timer
}

func newPort(c net.Conn, b computer.Binding, session, site, contract string) *port {
	p := &port{Conn: c, frames: make(chan []byte, 1), done: make(chan struct{}), binding: b, session: session, site: site, contract: contract}
	go func() {
		defer close(p.done)
		defer close(p.frames)
		defer p.Close()
		scanner := bufio.NewScanner(c)
		for scanner.Scan() {
			select {
			case p.frames <- append([]byte(nil), scanner.Bytes()...):
			default:
				return
			}
		}
	}()
	return p
}

func (a *Consent) RevokeMember(id computer.Member) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.idle != nil && a.idle.binding.Member == id {
		a.idle.Close()
		a.idle = nil
	}
}

func (a *Consent) Revoke() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.generation++
	if a.idle != nil {
		a.idle.Close()
		a.idle = nil
	}
}

func (a *Consent) take(b computer.Binding, session, site, contract, access string) (*port, uint64) {
	if a == nil {
		return nil, 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.idle
	a.idle = nil
	if p != nil {
		select {
		case <-p.done:
			return nil, a.generation
		default:
		}
		if p.binding == b && p.session == session && p.site == site && p.contract == contract && time.Now().Before(p.deadline) &&
			(access == "" || access == "read" || access == "write" && p.write) {
			return p, a.generation
		}
		p.Close()
	}
	return nil, a.generation
}

// Finish is only called for a settled, successful turn. A missing idle
// acknowledgment, cancellation or revocation always closes the port.
func (s *Session) Finish() {
	if s.consent == nil || s.conn == nil || s.Paused() || s.seq == 0 || s.download || !time.Now().Before(s.conn.deadline) {
		return
	}
	p := s.conn
	if p.SetDeadline(time.Now().Add(time.Second)) != nil || json.NewEncoder(p).Encode(map[string]string{"event": "finish", "grant": s.grant}) != nil {
		return
	}
	if !<-s.idle || p.SetDeadline(time.Time{}) != nil {
		return
	}
	a := s.consent
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.generation != s.generation || !time.Now().Before(p.deadline) {
		return
	}
	p.previous = s.grant
	a.idle = p
	s.conn = nil
}
