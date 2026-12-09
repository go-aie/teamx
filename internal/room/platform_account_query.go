package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Admission is intentionally distinct from Selection: a human list does not
// need a live member, SourceSeq, tool grant, subscription or operation record.
func (m *roomManager) checkAccountQueryLocked(ctx context.Context, req platforms.AccountQueryRequest, provider string, member bool, expected *registry.Account) (registry.Account, error) {
	if err := ctx.Err(); err != nil {
		return registry.Account{}, err
	}
	if member {
		if err := m.checkToolMemberLocked(ctx, toolsRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller}); err != nil {
			return registry.Account{}, err
		}
	} else if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		return registry.Account{}, ErrIdentity
	}
	if req.Target != (notification.Target{}) {
		if req.Target.Mode != "inbox" {
			return registry.Account{}, ErrRequest
		}
		if err := m.checkNotificationTargetLocked(ctx, req.RoomIdentity, req.Target); err != nil {
			return registry.Account{}, err
		}
	}
	if m.busy || m.roomBusyLocked(req.RoomIdentity) {
		return registry.Account{}, ErrBusy
	}
	a, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, req.PlatformID, provider)
	if err == nil && (a.PlatformVersion != req.PlatformVersion || expected != nil && !reflect.DeepEqual(a, *expected)) {
		err = ErrConflict
	}
	return a, err
}
func (m *roomManager) queryAccount(ctx context.Context, provider string, op platforms.AccountQuery, req platforms.AccountQueryRequest, member bool) (platforms.AccountQueryResult, registry.Account, error) {
	var result platforms.AccountQueryResult
	m.mu.Lock()
	run := m.connectionProviders[provider].Queries[op.OperationID]
	m.mu.Unlock()
	if run == nil {
		return result, registry.Account{}, ErrRequest
	}
	if op.Target && req.Target.Mode != "inbox" {
		return result, registry.Account{}, ErrRequest
	}
	a, err := m.readQueryAccount(ctx, provider, req, member, op.Timeout, func(ctx context.Context, access platforms.SelectionAccess) error {
		var err error
		result, err = run(ctx, access, req.Query)
		return err
	})
	if err != nil {
		return platforms.AccountQueryResult{}, a, err
	}
	return result, a, nil
}

// readQueryAccount keeps the existing account-query admission and completion
// fences shared by lists and member object verification. The private read runs
// outside the lock; no platform receives a submission or persistence callback.
type accountQueryPolicy struct {
	ValidAccount                 func(registry.Account) bool
	MemberContext, RecordFailure bool
}

func (m *roomManager) readQueryAccount(ctx context.Context, provider string, req platforms.AccountQueryRequest, member bool, timeout time.Duration, read func(context.Context, platforms.SelectionAccess) error, policies ...accountQueryPolicy) (registry.Account, error) {
	var policy accountQueryPolicy
	if len(policies) > 0 {
		policy = policies[0]
	}
	m.mu.Lock()
	a, err := m.checkAccountQueryLocked(ctx, req, provider, member, nil)
	if err == nil && policy.ValidAccount != nil && !policy.ValidAccount(a) {
		err = ErrConflict
	}
	if err == nil && policy.MemberContext {
		err = m.checkPlatformMemberContextLocked(ctx)
	}
	if err != nil {
		m.mu.Unlock()
		return a, managedPlatformError(err)
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	call := &platformCall{owner: req.RoomIdentity, platformID: a.PlatformID, account: a}
	if member {
		call.agentID, call.membershipID = req.Caller.ID, req.Caller.MembershipID
	}
	call.Call = m.platformCalls.Register(call, cancel)
	access := platforms.SelectionAccess{Owner: req.RoomIdentity, Target: req.Target, Account: a, Read: m.accountQueryRead(callCtx, req.RoomIdentity, a), Execute: m.accountQueryExecute(callCtx, req.RoomIdentity, a), WithPrepared: m.accountQueryPrepared(callCtx, req.RoomIdentity, a)}
	m.mu.Unlock()
	defer m.finishPlatformCall(call)
	err = read(callCtx, access)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, checkErr := m.checkAccountQueryLocked(callCtx, req, provider, member, &a); checkErr != nil {
		return a, checkErr
	}
	if policy.MemberContext {
		if checkErr := m.checkPlatformMemberContextLocked(callCtx); checkErr != nil {
			return a, checkErr
		}
	}
	if err != nil && policy.RecordFailure {
		if saveErr := m.recordToolReadFailureLocked(a, err); saveErr != nil {
			return a, saveErr
		}
		err = toolRuntimeError(err)
	}
	return a, managedPlatformError(err)
}
func memberAccountQueryRequest(req platformMemberRequest, q platforms.AccountQueryInput) platforms.AccountQueryRequest {
	return platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion, Query: q}
}

func (m *roomManager) serveAccountQuery(w http.ResponseWriter, r *http.Request, provider string, route platforms.QueryRoute) {
	if route.Audience == platforms.QueryMember {
		w.Header().Set("Cache-Control", "no-store")
	}
	if r.Method != route.Method {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	op, ok := m.platformCatalog.QueryOperation(provider, route.OperationID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var req platforms.AccountQueryRequest
	var err error
	member := route.Audience == platforms.QueryMember
	if member {
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
			writeAPIError(w, ErrIdentity)
			return
		}
		var in platformMemberRequest
		if !decodeToolRequest(w, r, &in) {
			return
		}
		// Preserve the member metadata envelope and its zero-value rules.
		m.mu.Lock()
		err = m.checkToolMemberLocked(r.Context(), toolsRequest{ServiceInfo: in.ServiceInfo, Caller: in.Caller})
		if err == nil {
			err = validMemberQueryRequest(in)
		}
		m.mu.Unlock()
		if err == nil {
			var q platforms.AccountQueryInput
			q, err = op.MemberQuery(in.Query, in.PageToken)
			if err == nil {
				req = memberAccountQueryRequest(in, q)
			}
		}
	} else {
		data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
		if e != nil {
			writeAPIError(w, ErrRequest)
			return
		}
		// The native adapter cannot replace the subject supplied in the envelope.
		var envelope struct {
			platforms.QueryIdentity
			PlatformID      string              `json:"platform_id"`
			PlatformVersion uint64              `json:"platform_version"`
			Target          notification.Target `json:"target"`
		}
		if json.Unmarshal(data, &envelope) != nil {
			writeAPIError(w, ErrRequest)
			return
		}
		req, err = op.Decode(data)
		req.QueryIdentity, req.PlatformID, req.PlatformVersion = envelope.QueryIdentity, envelope.PlatformID, envelope.PlatformVersion
		if op.Target {
			req.Target = envelope.Target
		}
	}
	var result platforms.AccountQueryResult
	var account registry.Account
	if err == nil {
		result, account, err = m.queryAccount(r.Context(), provider, op, req, member)
	}
	var response any = result.Candidates
	if err == nil && member {
		// The original member endpoint additionally rechecks member account admission.
		m.mu.Lock()
		var current registry.Account
		current, err = m.platformMemberAccountLocked(r.Context(), platformMemberRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, Input: &platformMemberInput{PlatformID: req.PlatformID, PlatformVersion: req.PlatformVersion}})
		if err == nil && !reflect.DeepEqual(current, account) {
			err = ErrConflict
		}
		m.mu.Unlock()
		if err == nil {
			response = op.MemberResult(account, result)
			if response == nil {
				err = ErrInvalid
			}
		}
	}
	if err != nil {
		err = managedPlatformError(err)
		if member || op.HumanReadDiagnostics {
			writePlatformSetupReadError(w, err)
		} else if errors.Is(err, platform.ErrCredential) {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(struct {
				Code string `json:"code"`
			}{"credential"})
		} else {
			writeAPIError(w, err)
		}
		return
	}
	_ = json.NewEncoder(w).Encode(response)
}

func validMemberQueryRequest(req platformMemberRequest) error {
	if req.Input == nil || req.OperationID != "" || req.SourceSeq != 0 || req.ObserveCurrent || req.Type != "" {
		return ErrRequest
	}
	minimal := platformMemberInput{PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion}
	if !reflect.DeepEqual(minimal, *req.Input) || !tool.OpaqueID(minimal.PlatformID) || minimal.PlatformVersion == 0 {
		return ErrRequest
	}
	return nil
}

func (m *roomManager) accountQueryCatalog() *platforms.Catalog { return m.platformCatalog }
func (s *service) accountQueryCatalog() *platforms.Catalog     { return s.store.catalog }
