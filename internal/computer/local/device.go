//go:build darwin || linux

package local

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/computer/browser"
	"github.com/go-aie/teamx/internal/persistence"
)

type Confirm func(context.Context, computer.Binding, computer.Scope, string) bool

type Device struct {
	root, binary string
	worktab      *browser.Installation
	contract     computer.Contract
	desktop      computer.Contract
	confirm      Confirm
	monitor      func(*Turn) bool
	writer       *persistence.Writer
}

func Open(ctx context.Context, root, binary string, confirm Confirm) (*Device, error) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(binary) || confirm == nil {
		return nil, protocol
	}
	if err := persistence.MakeDurableDir(root); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(root, "inspect-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, err := start(ctx, binary, dir)
	if !c.close() || err != nil {
		return nil, protocol
	}
	return &Device{root: root, binary: binary, contract: c.contract, confirm: confirm, writer: persistence.NewWriter(persistence.DefaultOperations())}, nil
}

// Combine retains one lease, receipt journal and cancellation for both paths.
func Combine(desktop, web *Device) (*Device, error) {
	if desktop == nil || web == nil || desktop.root != web.root || web.worktab == nil {
		return nil, protocol
	}
	contract, err := browser.WithDesktop(desktop.contract)
	if err != nil {
		return nil, err
	}
	d := *desktop
	d.desktop, d.contract, d.worktab = desktop.contract, contract, web.worktab
	return &d, nil
}

func (d *Device) Contract() computer.Contract { return d.contract.Clone() }

type Turn struct {
	device                             *Device
	binding                            computer.Binding
	scope                              computer.Scope
	valid                              func() bool
	ctx                                context.Context
	cancel                             context.CancelFunc
	done                               chan struct{}
	mu                                 sync.Mutex
	file                               *os.File
	expiry                             *time.Timer
	client                             *client
	tab                                *browser.Session
	browserConnected                   bool
	consent                            *browser.Consent
	minutes                            int
	settled                            bool
	lease                              receipt
	pending, unknown, held, confirming atomic.Bool
	browserCall                        atomic.Bool
	failure                            atomic.Value
}
type receipt struct {
	Lease, Subject, Scope, ID, Digest, Tool, State string
	Updated                                        time.Time
	PID                                            int
}

func (d *Device) Begin(parent context.Context, b computer.Binding, scope computer.Scope, valid func() bool) (*Turn, error) {
	if b.Validate() != nil || scope.Session == "" || scope.Turn == "" || valid == nil {
		return nil, protocol
	}
	ctx, cancel := context.WithCancel(parent)
	t := &Turn{device: d, binding: b, scope: scope, valid: valid, ctx: ctx, cancel: cancel, done: make(chan struct{}), lease: receipt{Lease: rand.Text(), Subject: computer.Hash(b), Scope: computer.Hash(scope), State: "acquired"}}
	if d.worktab != nil {
		t.tab = &browser.Session{}
	}
	go t.watch()
	return t, nil
}
func (t *Turn) watch() {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	defer close(t.done)
	for {
		select {
		case <-ticker.C:
			if t.held.Load() && !t.allowed() {
				t.cancel()
			}
		case <-t.ctx.Done():
			t.mu.Lock()
			t.release()
			t.mu.Unlock()
			return
		}
	}
}

// ConfigureBrowser is called before the turn is exposed to the agent.
func (t *Turn) ConfigureBrowser(consent *browser.Consent, minutes int) {
	t.consent, t.minutes = consent, minutes
}

// Finish only preserves consent after explicit normal settlement, never on
// cancellation, a pending operation, an unresolved outcome or a stopped Mac.
func (t *Turn) Finish(ctx context.Context) error {
	if t.mu.TryLock() {
		t.settled = t.browserConnected && t.lease.State == "completed" && !t.unknown.Load() && ctx.Err() == nil && t.allowed()
		t.cancel()
		t.mu.Unlock()
	}
	return t.Stop(ctx)
}
func (t *Turn) Stop(ctx context.Context) error {
	t.cancel()
	select {
	case <-t.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *Device) lock() (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(d.root, "desktop.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func (d *Device) active() string { return filepath.Join(d.root, "active.json") }
func absent(path string) bool    { _, err := os.Lstat(path); return errors.Is(err, os.ErrNotExist) }
func (d *Device) stopped() bool  { return !absent(filepath.Join(d.root, "STOP")) }

type Status struct {
	Reason           string
	Pending, Unknown bool
}

func (d *Device) Status(t *Turn) Status {
	var s Status
	if t != nil {
		s.Pending = t.pending.Load()
		s.Unknown = t.unknown.Load()
		if t.ctx.Err() != nil {
			s.Reason = "turn_closed"
			if reason, ok := t.failure.Load().(string); ok {
				s.Reason = reason
			}
			return s
		}
		if t.held.Load() {
			if t.tab != nil && t.tab.Paused() {
				s.Reason = "browser_paused"
				return s
			}
			if s.Pending {
				s.Reason = "confirm_or_running"
				if t.browserCall.Load() {
					s.Reason = "browser_running"
				}
				if t.confirming.Load() {
					s.Reason = "confirming"
					if t.browserCall.Load() {
						s.Reason = "browser_confirming"
					}
				}
			}
			return s
		}
	}
	if d.stopped() {
		s.Unknown = !absent(d.active())
		s.Reason = "stopped"
		return s
	}
	f, err := d.lock()
	if err != nil {
		s.Reason = "busy"
		return s
	}
	defer f.Close()
	if !d.recoverLocked() {
		s.Reason = "recovery_required"
		s.Unknown = true
	}
	return s
}

func (t *Turn) allowed() bool { return t.ctx.Err() == nil && !t.device.stopped() && t.valid() }
func (t *Turn) save(path string) error {
	t.lease.Updated = time.Now().UTC()
	return t.device.writer.Save(path, t.lease, 4096)
}
func (t *Turn) dir() string { return filepath.Join(t.device.root, "run-"+t.lease.Lease) }

type taskSummaryKey struct{}

func (t *Turn) acquire(ctx context.Context, q computer.Call) error {
	if t.file != nil {
		return nil
	}
	d := t.device
	f, err := d.lock()
	if err != nil {
		return computer.Refuse(computer.Busy, "Mac in use; do not queue or retry")
	}
	if !t.allowed() || !d.recoverLocked() {
		f.Close()
		return computer.Refuse(computer.Unavailable, "Mac stopped or previous operation awaiting local review")
	}
	if t.save(d.active()) != nil {
		f.Close()
		return computer.Refuse(computer.Unavailable, "Cannot record desktop lease")
	}
	t.file = f
	t.held.Store(true)
	t.expiry = time.AfterFunc(5*time.Minute, t.cancel)
	if d.monitor != nil && !d.monitor(t) {
		t.failure.Store("locked")
		return computer.Refuse(computer.Unavailable, "Mac desktop unavailable")
	}
	return nil
}

func (t *Turn) prepareDesktop(ctx context.Context, q computer.Call) error {
	if t.client != nil {
		return nil
	}
	d := t.device

	var program struct{ Description string }
	_ = json.Unmarshal(q.Arguments, &program)
	summary := []rune(program.Description)
	if len(summary) > 120 {
		summary = append(summary[:120], '…')
	}
	if !t.confirm(context.WithValue(ctx, taskSummaryKey{}, string(summary)), "") || ctx.Err() != nil || !t.allowed() {
		return computer.Refuse(computer.Disabled, "Mac confirmation declined or expired; end this attempt")
	}
	var err error
	t.client, err = start(ctx, d.binary, t.dir())
	if err != nil || t.client.contract.Digest != d.desktopContract().Digest {
		return computer.Refuse(computer.Unavailable, "CUA unavailable or catalog changed")
	}
	t.lease.PID = t.client.cmd.Process.Pid
	if t.save(d.active()) != nil {
		return computer.Refuse(computer.Unavailable, "Cannot record CUA process")
	}
	return nil
}
func (d *Device) desktopContract() computer.Contract {
	if d.desktop.Digest != "" {
		return d.desktop
	}
	return d.contract
}

func (t *Turn) prepareBrowser(ctx context.Context, q computer.Call) error {
	if t.browserConnected {
		return nil
	}
	t.confirming.Store(true)
	defer t.confirming.Store(false)
	d := t.device
	// The MCP client stops waiting after 60s. Reserve 12s for the page
	// command and a margin for settlement and returning the result.
	approval, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if !d.worktab.Installed() {
		return computer.Refuse(computer.Disabled, "TeamX Chrome integration is not installed. No page opened. End this attempt.")
	}
	if err := t.tab.Connect(approval, d.worktab.Dir, t.binding, t.scope, q, t.cancel, t.consent, t.minutes, d.desktop.Digest != ""); err != nil {
		if errors.Is(err, browser.ErrAuthorizationClosed) {
			t.failure.Store("browser_closed")
			return err
		}
		return computer.Refuse(computer.Disabled, "Chrome connection failed before navigation. No page opened. No approval is pending. End this attempt.")
	}
	t.browserConnected = true
	return nil
}

func (t *Turn) release() {
	if t.file == nil {
		return
	}
	defer t.file.Close()
	t.expiry.Stop()
	// A lost response, failed stop or failed cleanup retains the durable
	// barrier even after the kernel releases the lock.
	if t.tab != nil {
		defer t.tab.Close()
	}
	stopped := t.client.close()
	if !stopped || os.RemoveAll(t.dir()) != nil {
		return
	}
	if t.unknown.Load() {
		t.lease.State = "stopped_unknown"
		_ = t.save(t.device.active())
		return
	}
	if os.Remove(t.device.active()) == nil && persistence.SyncDirectory(t.device.root) == nil && t.settled && !t.device.stopped() {
		t.tab.Finish()
	}
}

func (t *Turn) Call(parent context.Context, q computer.Call) (json.RawMessage, error) {
	if !t.mu.TryLock() {
		return nil, computer.Refuse(computer.Busy, "Mac call in progress")
	}
	defer t.mu.Unlock()
	d := t.device
	_, ok := d.contract.Tool(q.Tool)
	if parent.Err() != nil || !ok || q.Scope != t.scope || q.ID == "" || len(q.ID) > 128 || q.ContractDigest != d.contract.Digest || len(q.Arguments) > computer.RequestLimit || !json.Valid(q.Arguments) || !t.allowed() {
		return nil, computer.Refuse(computer.Stale, "Invalid or closed Mac turn")
	}
	if t.tab != nil && t.tab.Paused() {
		t.cancel()
		return nil, computer.Refuse(computer.Disabled, "Browser is under human control; stop this attempt without switching tools")
	}
	budget := 90 * time.Second
	if q.Tool == "browser_open" {
		budget = 57 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	stop := context.AfterFunc(t.ctx, cancel)
	defer stop()
	if q.Tool == reference {
		dir, err := os.MkdirTemp(d.root, "reference-")
		if err != nil {
			return nil, protocol
		}
		defer os.RemoveAll(dir)
		c, err := start(ctx, d.binary, dir)
		defer c.close()
		if err != nil || c.contract.Digest != d.desktopContract().Digest {
			return nil, protocol
		}
		return c.call(ctx, q.Tool, q.Arguments, nil)
	}
	key := computer.Hash(q.ID)
	path := filepath.Join(d.root, "receipts", key+".json")
	if t.file == nil {
		if err := t.previous(q, path); err != nil {
			return nil, err
		}
	}
	_, webCall := browser.FullContract().Tool(q.Tool)
	t.browserCall.Store(webCall)
	t.pending.Store(true)
	defer t.pending.Store(false)
	if err := t.acquire(ctx, q); err != nil {
		t.cancel()
		return nil, err
	}
	if err := t.previous(q, path); err != nil {
		return nil, err
	}
	var prepareErr error
	if webCall {
		prepareErr = t.prepareBrowser(ctx, q)
	} else {
		prepareErr = t.prepareDesktop(ctx, q)
	}
	if prepareErr != nil {
		t.cancel()
		return nil, prepareErr
	}
	if !webCall {
		if reason := t.client.readiness(ctx); reason != "" || !t.allowed() || ctx.Err() != nil {
			if reason != "" {
				t.failure.Store(reason)
			}
			t.cancel()
			return nil, computer.Refuse(computer.Unavailable, "Check Mac lock, accessibility, screen recording and authorization")
		}
	}
	t.lease.ID, t.lease.Digest, t.lease.Tool, t.lease.State = key, q.Digest(), q.Tool, "pending"
	if t.save(d.active()) != nil || t.save(path) != nil || !t.allowed() || ctx.Err() != nil {
		t.cancel()
		return nil, computer.Refuse(computer.Unavailable, "Mac admission closed before dispatch")
	}
	var raw json.RawMessage
	var err error
	if webCall {
		short, finish := context.WithTimeout(ctx, 12*time.Second)
		raw, err = t.tab.Call(short, q)
		finish()
		if computer.Is(err, computer.Disabled) {
			t.lease.State = "refused"
			if t.save(path) == nil {
				t.cancel()
				return nil, err
			}
		}
	} else {
		raw, err = t.client.call(ctx, q.Tool, q.Arguments, func(message string) bool {
			return t.allowed() && t.confirm(ctx, message) && t.allowed()
		})
	}
	var r struct{ IsError bool }
	if err != nil || ctx.Err() != nil || !t.allowed() || json.Unmarshal(raw, &r) != nil || r.IsError {
		t.lease.State = "unknown"
	} else {
		t.lease.State = "completed"
	}
	if t.save(path) != nil || t.lease.State != "completed" {
		t.unknown.Store(true)
		t.cancel()
		return nil, computer.Fail(computer.Unknown, "Mac operation may have taken effect; verify locally and never replay")
	}
	return raw, nil
}

// Check before asking for consent, and again under the desktop lock.
func (t *Turn) previous(q computer.Call, path string) error {
	var old receipt
	if err := persistence.ReadJSON(path, &old, 4096); err == nil {
		if old.Digest != q.Digest() || old.Subject != t.lease.Subject || old.ID != computer.Hash(q.ID) {
			return computer.Fail(computer.Invalid, "Mac operation identity conflict")
		}
		if old.State == "completed" || old.State == "refused" {
			return computer.Fail(computer.Stale, "Mac operation already completed; body expired, do not repeat")
		}
		return computer.Fail(computer.Unknown, "Previous Mac operation unresolved; do not repeat")
	} else if !errors.Is(err, os.ErrNotExist) {
		t.cancel()
		return computer.Fail(computer.Unknown, "Mac receipt unavailable; do not repeat")
	}
	return nil
}

// recoverLocked runs only under the OS lock. The operator acknowledges a
// specific abandoned lease after checking input release and business effects.
// Never signal a recorded PID after restart, since it may have been recycled.
func (d *Device) recoverLocked() bool {
	if absent(d.active()) {
		return true
	}
	var old receipt
	if persistence.ReadJSON(d.active(), &old, 4096) != nil || len(old.Lease) != 26 || !validLease(old.Lease) {
		return false
	}
	if old.PID != 0 && (old.PID < 2 || syscall.Kill(-old.PID, 0) != syscall.ESRCH) {
		return false
	}
	ack := filepath.Join(d.root, "reviewed-"+old.Lease)
	info, err := os.Lstat(ack)
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
		return false
	}
	if os.RemoveAll(filepath.Join(d.root, "run-"+old.Lease)) != nil {
		return false
	}
	old.State = "reviewed"
	old.Updated = time.Now().UTC()
	if d.writer.Save(filepath.Join(d.root, "reviews", old.Lease+".json"), old, 4096) != nil {
		return false
	}
	return os.Remove(ack) == nil && os.Remove(d.active()) == nil && persistence.SyncDirectory(d.root) == nil
}
func validLease(id string) bool {
	for _, r := range id {
		if !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7') {
			return false
		}
	}
	return true
}

func (t *Turn) confirm(ctx context.Context, question string) bool {
	t.confirming.Store(true)
	defer t.confirming.Store(false)
	ok := t.device.confirm(ctx, t.binding, t.scope, question)
	if !ok {
		t.failure.Store("declined")
	}
	return ok
}

// EmergencyStop also fences other TeamX processes on this login desktop.
func EmergencyStop(root string) error {
	if err := persistence.MakeDurableDir(root); err != nil {
		return err
	}
	f, err := os.CreateTemp(root, "stop-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(root, "STOP")); err != nil {
		return err
	}
	return persistence.SyncDirectory(root)
}

// Recover holds the desktop lock through local authentication so the user
// cannot acknowledge a different lease or clear a stop during execution.
func (d *Device) Recover(approve func() bool) error {
	f, err := d.lock()
	if err != nil {
		return err
	}
	defer f.Close()
	stop := filepath.Join(d.root, "STOP")
	original, statErr := os.Lstat(stop)
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if original == nil && absent(d.active()) {
		return protocol
	}
	if !approve() {
		return protocol
	}
	if !absent(d.active()) {
		var old receipt
		if persistence.ReadJSON(d.active(), &old, 4096) != nil || len(old.Lease) != 26 || !validLease(old.Lease) || old.PID != 0 && (old.PID < 2 || syscall.Kill(-old.PID, 0) != syscall.ESRCH) {
			return protocol
		}
		if os.WriteFile(filepath.Join(d.root, "reviewed-"+old.Lease), nil, 0600) != nil || !d.recoverLocked() {
			return protocol
		}
	}
	if original != nil {
		// A newer emergency stop during authentication supersedes this review.
		reviewed := filepath.Join(d.root, "stop-review-"+rand.Text())
		if err := os.Rename(stop, reviewed); err != nil {
			return err
		}
		info, err := os.Lstat(reviewed)
		if err != nil || !os.SameFile(original, info) {
			_ = EmergencyStop(d.root)
			return protocol
		}
		return os.Remove(reviewed)
	}
	return nil
}
