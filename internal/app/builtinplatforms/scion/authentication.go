package scion

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/go-aie/teamx/internal/identity"
	"io"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	native "github.com/go-aie/teamx/internal/platform/scionauth"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type AuthenticationPAT string

func (AuthenticationPAT) MarshalJSON() ([]byte, error) { return json.Marshal("[REDACTED]") }
func (AuthenticationPAT) Format(s fmt.State, _ rune)   { _, _ = io.WriteString(s, "[REDACTED]") }

type AuthenticationRequest struct {
	ServiceEpoch string                           `json:"service_epoch"`
	Caller       identity.Caller                  `json:"caller"`
	Executable   string                           `json:"executable,omitempty"`
	URL          string                           `json:"url,omitempty"`
	PAT          AuthenticationPAT                `json:"pat,omitempty"`
	SessionID    string                           `json:"session_id,omitempty"`
	Profile      *platform.CLIProfile             `json:"cli_profile,omitempty"`
	Affected     []platforms.AuthenticationImpact `json:"affected,omitempty"`
}

func (AuthenticationRequest) Format(s fmt.State, _ rune) {
	_, _ = io.WriteString(s, "[REDACTED Scion authentication request]")
}

type AuthenticationView struct {
	SessionID string               `json:"session_id"`
	Status    string               `json:"status"`
	Profile   *platform.CLIProfile `json:"cli_profile,omitempty"`
	Username  string               `json:"username,omitempty"`
	ErrorCode string               `json:"error_code,omitempty"`
}
type authSession struct {
	view    AuthenticationView
	owner   string
	cancel  context.CancelFunc
	done    chan struct{}
	expires time.Time
}
type authentication struct {
	mu         sync.Mutex
	sessions   map[string]*authSession
	connecting int
}

func newAuthentication() platforms.AuthenticationRuntime {
	return &authentication{sessions: map[string]*authSession{}}
}

type discoveryRuntime interface {
	Discover(context.Context, platforms.ConnectionEnvironment, string, tool.Definition) (native.Discovery, error)
}
type authorizationRuntime interface {
	Login(context.Context, platforms.ConnectionEnvironment, string, string, platform.Secret, tool.Definition) (platform.CLIProfile, platform.Validation, error)
	Logout(platforms.ConnectionEnvironment, string, platform.CLIProfile) error
}

func authFailure(code string) error {
	switch code {
	case "cli_unavailable", "cli_version_mismatch", "credential_unavailable", "capacity", "timeout":
	default:
		code = "query_failed"
	}
	return &platforms.AuthenticationFailure{Code: code, Message: "Scion account detection failed"}
}
func (a *authentication) Authenticate(requestCtx context.Context, h platforms.AuthenticationHost, action string, raw json.RawMessage) (any, error) {
	var req AuthenticationRequest
	if !platforms.DecodeSelectionValue(raw, &req) {
		return nil, registry.ErrRequest
	}
	if action == "logout" {
		_, ok := h.Native.(authorizationRuntime)
		if !ok {
			return nil, registry.ErrRequest
		}
		if req.Profile == nil || !native.ValidProfile(*req.Profile) || req.PAT != "" || req.SessionID != "" || req.Executable != "" || len(req.Affected) > 100 {
			return nil, registry.ErrRequest
		}
		_, _, err := registry.Normalize("Scion", req.URL)
		if err != nil {
			return nil, registry.ErrRequest
		}
		// Invalidate and physically settle the original account before touching its credentials.
		result, err := h.Invalidate()
		if err != nil {
			return nil, err
		}

		return struct {
			Status    string `json:"status"`
			Platforms any    `json:"platforms"`
		}{"succeeded", result}, nil
	}
	if action == "login" {
		if _, ok := h.Native.(authorizationRuntime); !ok {
			return nil, registry.ErrRequest
		}
	}
	if action == "discover" {
		if _, ok := h.Native.(discoveryRuntime); !ok {
			return nil, registry.ErrRequest
		}
	}
	if req.Profile != nil || len(req.Affected) != 0 {
		return nil, registry.ErrRequest
	}
	if action == "status" || action == "cancel" {
		a.mu.Lock()
		session := a.sessions[req.SessionID]
		if session == nil || session.owner != h.Caller.ID || time.Now().After(session.expires) || req.PAT != "" || req.Executable != "" || req.URL != "" {
			a.mu.Unlock()
			return nil, registry.ErrConflict
		}
		a.mu.Unlock()
		if action == "cancel" {
			session.cancel()
			select {
			case <-session.done:
			case <-requestCtx.Done():
				return nil, notification.ErrBusy
			case <-time.After(8 * time.Second):
				return nil, notification.ErrBusy
			}
		}
		a.mu.Lock()
		view := session.view
		a.mu.Unlock()
		h.Changed(session.expires)
		return view, nil
	}
	_, origin, err := registry.Normalize("Scion", req.URL)
	if err != nil || action == "discover" && (req.PAT != "" || req.SessionID != "") || action == "login" && (!tool.OpaqueID(req.SessionID) || !platform.ValidCredential(string(req.PAT))) {
		return nil, registry.ErrRequest
	}
	var original *platform.CLIProfile
	if !h.Environment.ManagedProgram && req.Executable != "" {
		original = &platform.CLIProfile{Executable: req.Executable}
	}
	execution, err := h.Program(original)
	if err != nil {
		return nil, authFailure("cli_unavailable")
	}
	if h.Environment.ManagedProgram && req.Executable != "" && req.Executable != execution.Executable {
		return nil, registry.ErrRequest
	}
	id := req.SessionID
	if id == "" {
		id, err = nativeID()
		if err != nil {
			return nil, err
		}
	}
	parent := context.Background()
	if action == "discover" {
		parent = requestCtx
	}
	ctx, cancel := context.WithTimeout(parent, loginTimeout)
	session := &authSession{view: AuthenticationView{SessionID: id, Status: "starting"}, owner: h.Caller.ID, cancel: cancel, done: make(chan struct{}), expires: time.Now().Add(10 * time.Minute)}
	a.mu.Lock()
	a.pruneLocked()
	if a.sessions[id] != nil {
		a.mu.Unlock()
		cancel()
		return nil, registry.ErrConflict
	}
	if !a.hasCapacityLocked() {
		a.mu.Unlock()
		cancel()
		return nil, registry.ErrCapacity
	}
	a.sessions[id] = session
	a.mu.Unlock()
	// Never hold a native session lock while calling the host's admission gate.
	if err = h.Register(id, cancel, session.done); err != nil {
		a.mu.Lock()
		delete(a.sessions, id)
		a.mu.Unlock()
		cancel()
		close(session.done)
		return nil, err
	}
	h.Changed(session.expires)
	if action == "discover" {
		driver, ok := h.Native.(discoveryRuntime)
		if !ok {
			cancel()
			a.mu.Lock()
			close(session.done)
			delete(a.sessions, id)
			a.mu.Unlock()
			return nil, registry.ErrRequest
		}
		result, err := driver.Discover(ctx, h.Environment, origin, execution)
		cancel()
		a.mu.Lock()
		delete(a.sessions, id)
		a.mu.Unlock()
		h.Changed(time.Time{})
		close(session.done)
		if err != nil {
			return nil, authFailure(err.Error())
		}
		return struct {
			native.Discovery
			ManagedProgram bool `json:"managed_program,omitempty"`
		}{result, h.Environment.ManagedProgram}, nil
	}
	profileID, err := nativeID()
	if err != nil {
		cancel()
		a.mu.Lock()
		delete(a.sessions, id)
		a.mu.Unlock()
		h.Changed(time.Time{})
		close(session.done)
		return nil, err
	}
	pat := platform.NewSecret(string(req.PAT))
	req.PAT = ""
	driver, ok := h.Native.(authorizationRuntime)
	if !ok {
		cancel()
		a.mu.Lock()
		close(session.done)
		delete(a.sessions, id)
		a.mu.Unlock()
		return nil, registry.ErrRequest
	}
	go func() {
		defer cancel()
		profile, validation, err := driver.Login(ctx, h.Environment, origin, profileID, pat, execution)
		pat = platform.Secret{}
		a.mu.Lock()
		if err == nil && ctx.Err() == nil {
			session.view.Status, session.view.Profile, session.view.Username = "succeeded", &profile, validation.Username
		} else {
			session.view.Status = "failed"
			if err != nil {
				session.view.ErrorCode = err.Error()
			}
			if ctx.Err() == context.Canceled {
				session.view.Status = "cancelled"
			} else if ctx.Err() == context.DeadlineExceeded {
				session.view.ErrorCode = "timeout"
			}
		}
		viewDone := session.done
		a.mu.Unlock()
		h.Changed(time.Time{})
		close(viewDone)
	}()
	a.mu.Lock()
	view := session.view
	a.mu.Unlock()
	return view, nil
}

func nativeID() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

// Credential deletion is a bounded local operation invoked under the original
// catalog gate after invalidation and physical settlement. No network is run here.
func (a *authentication) Cleanup(e platforms.ConnectionEnvironment, native any, origin string, p platform.CLIProfile) error {
	driver, ok := native.(authorizationRuntime)
	if !ok {
		return registry.ErrRequest
	}
	if err := driver.Logout(e, origin, p); err != nil {
		return fmt.Errorf("%w: Scion local credential cleanup failed", registry.ErrInvalid)
	}
	return nil
}

func (a *authentication) pruneLocked() {
	for key, s := range a.sessions {
		select {
		case <-s.done:
			if time.Now().After(s.expires) {
				delete(a.sessions, key)
			}
		default:
		}
	}
}

const loginTimeout = 65 * time.Second

func (a *authentication) hasCapacityLocked() bool { return len(a.sessions)+a.connecting < 32 }
