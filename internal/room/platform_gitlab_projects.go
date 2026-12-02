package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	gitlabtypes "github.com/go-aie/teamx/internal/platform/gitlab/types"
	"github.com/go-aie/teamx/internal/platform/registry"
)

type gitlabProjectsRequest struct {
	ServiceEpoch string `json:"service_epoch"`
	RoomIdentity
	Caller          Caller `json:"caller"`
	PlatformID      string `json:"platform_id"`
	PlatformVersion uint64 `json:"platform_version"`
	Search          string `json:"search,omitempty"`
	Page            int    `json:"page,omitempty"`
	member          *toolsRequest
	verifyID        int64
	verifyPath      string
}

func (m *roomManager) checkGitLabProjectsLocked(ctx context.Context, req gitlabProjectsRequest, expected *registry.Account) (registry.Account, platform.Secret, error) {
	if err := ctx.Err(); err != nil {
		return registry.Account{}, platform.Secret{}, err
	}
	if req.member != nil {
		if req.member.RoomIdentity != req.RoomIdentity || req.member.ServiceEpoch != req.ServiceEpoch || req.member.Caller != req.Caller {
			return registry.Account{}, platform.Secret{}, ErrIdentity
		}
		if err := m.checkToolMemberLocked(ctx, *req.member); err != nil {
			return registry.Account{}, platform.Secret{}, err
		}
	} else if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		return registry.Account{}, platform.Secret{}, ErrIdentity
	}
	if m.busy || m.roomBusyLocked(req.RoomIdentity) {
		return registry.Account{}, platform.Secret{}, ErrBusy
	}
	a, secret, err := m.resolvePlatformAccountLocked(req.RoomIdentity, req.PlatformID, "gitlab")
	if err != nil {
		return a, secret, err
	}
	if a.PlatformVersion != req.PlatformVersion || expected != nil && a != *expected {
		return a, secret, ErrConflict
	}
	return a, secret, nil
}

func (m *roomManager) listGitLabProjects(ctx context.Context, req gitlabProjectsRequest) (gitlabtypes.ProjectPage, error) {
	reader, err := m.gitlabReads()
	if err != nil {
		return gitlabtypes.ProjectPage{}, err
	}
	if !reader.ValidProjectSearch(req.Search) || req.Page < 0 || req.Page > 1000 {
		return gitlabtypes.ProjectPage{}, ErrRequest
	}
	if req.Page == 0 {
		req.Page = 1
	}
	req.Search = strings.TrimSpace(req.Search)
	m.mu.Lock()
	a, secret, err := m.checkGitLabProjectsLocked(ctx, req, nil)
	if err != nil {
		m.mu.Unlock()
		return gitlabtypes.ProjectPage{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	call := &platformCall{owner: req.RoomIdentity, platformID: a.PlatformID}
	if req.member != nil {
		call.agentID, call.membershipID = req.Caller.ID, req.Caller.MembershipID
	}
	call.Call = m.platformCalls.Register(call, cancel)
	m.mu.Unlock()
	defer m.finishPlatformCall(call)
	var page gitlabtypes.ProjectPage
	if req.verifyID != 0 {
		var p gitlabtypes.Project
		p, err = reader.GetProject(callCtx, m.gitlabAccountRead(req.RoomIdentity, a, secret), req.verifyID)
		if err == nil && p.Path != req.verifyPath {
			err = ErrConflict
		}
		if err == nil {
			page.Projects = []gitlabtypes.Project{p}
		}
	} else {
		page, err = reader.ListProjects(callCtx, m.gitlabAccountRead(req.RoomIdentity, a, secret), req.Search, req.Page)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, _, checkErr := m.checkGitLabProjectsLocked(callCtx, req, &a); checkErr != nil {
		return gitlabtypes.ProjectPage{}, checkErr
	}
	return page, err
}

func (m *roomManager) serveGitLabProjects(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req gitlabProjectsRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	page, err := m.listGitLabProjects(r.Context(), req)
	if err != nil {
		if errors.Is(err, platform.ErrCredential) {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(struct {
				Code string `json:"code"`
			}{"credential"})
			return
		}
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(page)
}

func writePlatformSetupReadError(w http.ResponseWriter, err error) {
	var read *platformtools.ReadError
	if errors.As(err, &read) && read.Status >= 400 && read.Status <= 599 && json.Valid(read.Body) {
		w.WriteHeader(read.Status)
		_ = json.NewEncoder(w).Encode(read.Body)
		return
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		status, code := http.StatusRequestTimeout, "cancelled"
		if errors.Is(err, context.DeadlineExceeded) {
			status, code = http.StatusGatewayTimeout, "timeout"
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(struct {
			Code string `json:"code"`
		}{code})
		return
	}
	writeAPIError(w, toolRuntimeError(err))
}
