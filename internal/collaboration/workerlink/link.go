// Package workerlink connects explicitly scoped devices. No launch,
// environment, application credentials or paths belong on this wire.
package workerlink

import (
	"bytes"
	"context"

	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
)

const Prefix = "/v1/collaboration/workers/"
const Protocol = 1
const MaxWorkers = 31
const Inspect = "inspect-runtime/v1"

// ValidOrigin also guards the address embedded in the copyable connect
// command. Plain HTTP must never depend on DNS resolution or a proxy.
func ValidOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || origin != u.Scheme+"://"+u.Host || strings.ContainsAny(u.Host, "$;&|`'()<>") {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	addr, err := netip.ParseAddr(u.Hostname())
	return u.Scheme == "http" && err == nil && addr.IsLoopback() || LANOrigin(origin)
}

// LANOrigin accepts only a canonical private IP and explicit port, as listed by TeamX.
func LANOrigin(origin string) bool {
	host, ok := strings.CutPrefix(origin, "http://")
	if !ok {
		return false
	}
	ap, err := netip.ParseAddrPort(host)
	return err == nil && ap.Port() != 0 && ap.Addr().IsPrivate() && ap.Addr().Zone() == "" && ap.String() == host
}

type Scope struct {
	// Members preserves the original R1/R2 binding on disk and on the wire.
	// Member is the isolated R0 grant.
	Members                    bool   `json:",omitempty"`
	Member                     string `json:",omitempty"`
	Account, Space, Repository string
	Execution                  bool
	// Existing grants retain their fixed repository, including on renewal.
	PerCollaboration bool `json:",omitempty"`
}

func (s Scope) Valid() bool {
	if s.Account == "" || s.Space == "" || len(s.Account)+len(s.Space)+len(s.Repository) > 512 {
		return false
	}
	if s.Member != "" {
		return !s.Members && memberExecution && s.Execution && !s.PerCollaboration && s.Repository == "" && len(s.Member) == len("member:")+64 && strings.HasPrefix(s.Member, "member:")
	}
	if s.Members && !s.Execution {
		return false
	}
	if s.PerCollaboration {
		return s.Execution && s.Repository == ""
	}
	return s.Members || s.Repository != ""
}

// AllowsRepository checks the device restriction only. The accepted collaboration
// separately binds the repository and the human-selected devices.
func (s Scope) AllowsRepository(repo string) bool {
	return s.Valid() && s.Execution && repo != "" && (s.PerCollaboration || s.Repository == repo)
}

type Hello struct {
	MemberTools                   string `json:",omitempty"`
	Protocol, MaxWorkers          int
	Scope                         Scope
	OS, Arch, Adapter, Capability string
	Host                          string
}

// ExecutionScope keeps the paired identity unchanged. Only a Worker that
// advertises the text protocol can run private conversations on a standard
// pairing. A fixed-repository grant never gains that ability on upgrade.
func (h Hello) ExecutionScope() Scope {
	s := h.Scope
	if s.PerCollaboration && h.MemberTools == MemberTools {
		s.Members = true
	}
	return s
}

func (h Hello) ValidLimit() bool {
	return h.MaxWorkers == 1 || h.Scope.Execution && h.MaxWorkers > 1 && h.MaxWorkers <= MaxWorkers
}

// MemberCapabilities describes one checked runtime. A missing report field
// conveys no support, even if another instance has the same CLI version.
type MemberCapabilities struct {
	UnifiedDM                                                   bool `json:",omitempty"`
	PageRecovery, RunningInput, PrivateNotifications, Materials bool
}

type Report struct {
	Capabilities                   MemberCapabilities `json:",omitzero"`
	Images                         bool               `json:",omitempty"`
	ModelOverride                  bool               `json:",omitempty"`
	EffortOverride                 bool               `json:",omitempty"`
	Agent, Version, Model, Failure string
	// Effort is present only after the server has advertised model selection.
	Effort         string `json:",omitempty"`
	ModelFromFile  bool   `json:",omitempty"`
	EffortFromFile bool   `json:",omitempty"`
}

// Negotiated per live connection, outside the strictly decoded v1 Hello
// and pair records. The server acknowledges the offer on opted-in Jobs only.
const CodexRecoveryHeader = "X-TeamX-Codex-Recovery"
const CodexRecovery = "codex-room-page/v1"
const MemberRecoveryHeader = "X-TeamX-Member-Recovery"
const MemberResumeHeader = "X-TeamX-Member-Resume"
const ClaudeRecovery = "claude-room-text/v1"
const SelectionRecoveryHeader = "X-TeamX-Selection-Recovery"
const PrivateRecovery = "private-recovery/v1"
const SelectionHeader = "X-TeamX-Member-Selection"
const PrivateInbox = "private-inbox/v1"
const MemberInboxHeader = "X-TeamX-Member-Inbox"
const WorkRecoveryHeader = "X-TeamX-Work-Recovery"
const RoomWorkRecovery = "room-text/v1"
const RunningInputHeader = "X-TeamX-Running-Input"
const ClaudeRunningInputHeader = "X-TeamX-Claude-Running-Input"
const ClaudeRunningInput = "claude-room/v1"
const CodexRunningInput = "codex-room/v1"
const RoomInbox = "room-inbox/v1"
const NotificationSendHeader = "X-TeamX-Notification-Send"
const ClaudeSendHeader = "X-TeamX-Claude-Send"
const MemberSendHeader = "X-TeamX-Member-Send"
const MaterialsHeader = "X-TeamX-Room-Materials"
const UnifiedDMTools = "room-materials/v2"
const MemberMaterials = "room-materials/v1"
const MemberReadHeader = "X-TeamX-Member-Read"

// MemberOffer contains only connection headers. Never serialize these in
// a v1 request, persist them on a device grant, or treat them as authority.
type MemberOffer struct {
	Materials                                                     bool
	WorkRecovery, ClaudeRunning                                   bool
	RunningInput, SelectionRecovery, MemberSelection, MemberInbox bool
	CodexRecovery, MemberResume, MemberRecovery                   bool
	MemberRead, MemberSend, ClaudeSend, NotificationSend          bool
}

type Request struct {
	MemberOffer `json:"-"`
	RuntimeList bool              `json:"-"`
	Runtimes    map[string]Report `json:",omitzero"`
	Session     string
	Hello       *Hello `json:",omitempty"`
	Revision    string
	Report      *Report `json:",omitempty"`
}
type Turn struct {
	Runtime        string `json:",omitempty"`
	Member         string `json:",omitempty"`
	Generation     string `json:",omitempty"`
	Request        string `json:",omitempty"`
	ID, Assignment string
	Reconcile      bool
}
type State struct {
	// Older servers strictly decode Report. Only send fields they acknowledge.
	UnifiedDM          bool   `json:",omitempty"`
	MemberCapabilities bool   `json:",omitempty"`
	Materials          bool   `json:",omitempty"`
	ClaudeMembers      bool   `json:",omitempty"`
	RuntimeList        bool   `json:",omitempty"`
	ModelPreferences   bool   `json:",omitempty"`
	Turns              []Turn `json:",omitempty"`
	Revision           string
	Recorded           bool
	CanRecheck         bool `json:",omitempty"`
}

func Fingerprint(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }

type Connector struct {
	Isolation bool // Only set while holding the exclusive device directory lock.
	MemberOffer
	ManagedCodex         bool // Codex Room members have no local execution environment.
	Runtimes             map[string]Runtime
	OnIncompatible       func()
	OnConnection         func(online bool)
	OnReceipt            func(Turn, bool)
	Execute              Executor
	Recover              func(Turn) (agent.TurnResult, error)
	Client               *http.Client
	Origin, Key, Session string
	Hello                Hello
	Probe                func(context.Context, State) Report
	NeedsProbe           func() bool
}

var (
	ErrAuthorization = errors.New("worker authorization expired, revoked or outside approved scope")
	ErrReplaced      = errors.New("another connection replaced this worker")
	ErrProtocol      = errors.New("incompatible worker protocol or capabilities")
	errRetry         = errors.New("worker server unavailable")
	errPending       = errors.New("awaiting device approval")
)

func retryableStatus(code int) bool {
	return code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code >= 500
}

func (c *Connector) post(ctx context.Context, action, key string, q any) (*http.Response, error) {
	b, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.Origin+Prefix+action, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	if action == "connect" || action == "sync" {
		req.Header.Set(RuntimeHeader, RuntimeProtocol)
		if c.Hello.ExecutionScope().Members {
			if c.Materials {
				req.Header.Set(MaterialsHeader, MemberMaterials)
			}
			if c.MemberSelection && c.MemberInbox {
				req.Header.Set(SelectionHeader, PrivateInbox)
				if c.SelectionRecovery {
					req.Header.Set(SelectionRecoveryHeader, PrivateRecovery)
				}
			}
			if c.WorkRecovery {
				req.Header.Set(WorkRecoveryHeader, RoomWorkRecovery)
			}
			if c.MemberInbox {
				req.Header.Set(MemberInboxHeader, RoomInbox)
				if c.CodexRecovery {
					req.Header.Set(CodexRecoveryHeader, CodexRecovery)
				}
				if c.ClaudeRunning {
					req.Header.Set(ClaudeRunningInputHeader, ClaudeRunningInput)
				}
				if c.RunningInput {
					req.Header.Set(RunningInputHeader, CodexRunningInput)
				}
			}
			if c.NotificationSend {
				req.Header.Set(NotificationSendHeader, NotificationSendTools)
			}
			if c.ClaudeSend {
				req.Header.Set(ClaudeSendHeader, MemberSendTools)
			}
			if c.MemberSend {
				req.Header.Set(MemberSendHeader, MemberSendTools)
			}
			if c.MemberRead {
				req.Header.Set(MemberReadHeader, MemberReadTools)
			}
			if c.MemberRecovery {
				req.Header.Set(MemberRecoveryHeader, ClaudeRecovery)
				if c.MemberResume {
					req.Header.Set(MemberResumeHeader, ClaudeRecovery)
				}
			}
		}
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			return nil, cert
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errRetry
	}
	if retryableStatus(resp.StatusCode) {
		resp.Body.Close()
		return nil, errRetry
	}
	return resp, nil
}

func (c *Connector) call(ctx context.Context, action string, q Request) (State, error) {
	var s State
	q.Session = c.Session
	resp, err := c.post(ctx, action, c.Key, q)
	if err != nil {
		return s, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		data, e := io.ReadAll(io.LimitReader(resp.Body, (32<<10)+1))
		if e != nil || len(data) > 32<<10 || json.Unmarshal(data, &s) != nil || s.Revision == "" {
			return s, errRetry
		}
		return s, nil
	case 400:
		if c.Hello.Scope.Members {
			return s, fmt.Errorf("%w: upgrade the TeamX server for remote members", ErrProtocol)
		}
		return s, ErrProtocol
	case 401:
		return s, ErrAuthorization
	case 403:
		return s, errPending
	case 409:
		return s, ErrReplaced
	case 426:
		return s, ErrProtocol
	default:
		return s, fmt.Errorf("worker request rejected (%d)", resp.StatusCode)
	}
}

// Wait returns on change or timeout. Both require a fresh reconciliation.
func (c *Connector) Wait(ctx context.Context, revision string) (changed bool, err error) {
	s, err := c.call(ctx, "wait", Request{Revision: revision})
	return err == nil && s.Revision != revision, err
}

type changeWaiter interface {
	Wait(context.Context, string) (bool, error)
}

func (c *Connector) Run(ctx context.Context) error {
	return c.reconcile(ctx, c)
}

// A probe can outlast the presence window. Keep the same authenticated
// session alive without accepting work or confirming a report prematurely.
func (c *Connector) probe(ctx context.Context, state State) (Report, error) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan Report, 1)
	go func() { done <- c.Probe(ctx, state) }()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	defer cancel()
	for {
		select {
		case report := <-done:
			return report, ctx.Err()
		case <-ctx.Done():
			<-done
			return Report{}, ctx.Err()
		case <-ticker.C:
			beat, stop := context.WithTimeout(ctx, 4*time.Second)
			// Only a session conflict (409) means replacement. A previous
			// operation settling can advance the revision during a valid probe.
			// The report acknowledgement below fences stale revisions.
			_, err := c.call(beat, "sync", Request{Hello: &c.Hello})
			stop()
			if err != nil && err != errRetry && err != context.DeadlineExceeded {
				cancel()
				<-done
				return Report{}, err
			}
		}
	}
}

// Keep the original report for local claim checks, including on older servers.
func (r Report) forServer(s State) Report {
	if !s.MemberCapabilities {
		r.Capabilities = MemberCapabilities{}
	}
	r.Capabilities.UnifiedDM = s.UnifiedDM && r.Capabilities.UnifiedDM
	r.Images = s.Materials && r.Images
	return r
}

func (c *Connector) reconcile(ctx context.Context, notifications changeWaiter) error {
	delay := time.Second
	deadline := time.Now().Add(3 * time.Minute)
	action := "connect"
	var online, reported bool
	connection := func(ok bool) {
		if c.OnConnection != nil && (!reported || online != ok) {
			c.OnConnection(ok)
			online, reported = ok, true
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	var probes runtimeProbes
	defer func() { cancel(); probes.wg.Wait() }()
	active := make(activeJobs)
	defer active.stop()
	var receipt Request
	for ctx.Err() == nil {
		s, err := c.call(ctx, action, Request{Hello: &c.Hello})
		if err == nil {
			action = "sync"
			if s.CanRecheck && len(active) == 0 && c.NeedsProbe != nil && c.NeedsProbe() {
				s, err = c.call(ctx, "recheck", Request{Revision: s.Revision})
			}
			if err == nil && c.Runtimes != nil && s.RuntimeList {
				if probes.reports == nil && !s.ClaudeMembers && c.OnIncompatible != nil {
					for _, runtime := range c.Runtimes {
						if runtime.Backend == Claude {
							c.OnIncompatible()
							break
						}
					}
				}
				if probes.refresh(ctx, c.Runtimes, s) {
					rev := s.Revision
					reports := make(map[string]Report, len(probes.reports))
					for id, report := range probes.reports {
						reports[id] = report.forServer(s)
					}
					s, err = c.call(ctx, "report", Request{Revision: rev, Runtimes: reports})
					if err == nil {
						if s.Revision != rev {
							continue
						}
						probes.dirty = false
					}
				}
			} else if err == nil && !s.Recorded {
				if receipt.Revision != s.Revision {
					var report Report
					var probeErr error
					if c.Runtimes != nil {
						// An older server can still reconcile original unnamed requests.
						report = Report{Agent: "codex", Failure: "preflight"}
						if c.OnIncompatible != nil {
							c.OnIncompatible()
						}
					} else {
						report, probeErr = c.probe(ctx, s)
					}
					if probeErr != nil {
						return probeErr
					}
					receipt = Request{Revision: s.Revision, Report: &report}
				}
				report := receipt.Report.forServer(s)
				s, err = c.call(ctx, "report", Request{Revision: receipt.Revision, Report: &report})
				if err == nil && s.Revision != receipt.Revision {
					continue
				}
			}
			if err == nil {
				connection(true)
				reports := probes.reports
				if receipt.Report != nil && c.Runtimes == nil {
					reports = map[string]Report{"": *receipt.Report}
				}
				if err = active.update(ctx, c, s.Turns, reports); err != nil {
					return err
				}
				delay = time.Second
				_, err = notifications.Wait(ctx, s.Revision)
				if err == nil {
					continue
				}
			}
		}
		if err == errRetry && ctx.Err() == nil {
			connection(false)
		}
		if err != errRetry && !(err == errPending && time.Now().Before(deadline)) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, 8*time.Second)
	}
	return ctx.Err()
}

// SupportsCodex limits execution separately from read-only device inspection.
func (h Hello) SupportsCodex() bool {
	return (h.OS == "darwin" || h.OS == "linux") && (h.Arch == "amd64" || h.Arch == "arm64")
}
