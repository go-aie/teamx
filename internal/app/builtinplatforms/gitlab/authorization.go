package gitlab

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlabauth"
	"github.com/go-aie/teamx/internal/platform/registry"
)

const AuthorizationPrefix = "/v1/platforms/gitlab/"
const CallbackPath = AuthorizationPrefix + "callback"
const CompletePath = AuthorizationPrefix + "complete"
const cookiePrefix = "teamx_gitlab_"

type AuthorizationRequest struct {
	OnboardingID   string                           `json:"onboarding_id,omitempty"`
	Scopes         []string                         `json:"scopes,omitempty"`
	ServiceEpoch   string                           `json:"service_epoch"`
	Caller         identity.Caller                  `json:"caller"`
	ID             string                           `json:"id,omitempty"`
	Version        uint64                           `json:"version,omitempty"`
	Name           string                           `json:"name,omitempty"`
	Origin         string                           `json:"origin,omitempty"`
	ApplicationID  string                           `json:"application_id,omitempty"`
	ClientImportID string                           `json:"client_import_id,omitempty"`
	SessionID      string                           `json:"session_id,omitempty"`
	Affected       []platforms.AuthenticationImpact `json:"affected,omitempty"`
}

func (q AuthorizationRequest) input(owner string) platforms.OAuthLoginInput {
	return platforms.OAuthLoginInput{ID: q.ID, Version: q.Version, Name: q.Name, Origin: q.Origin, ApplicationID: q.ApplicationID, ClientImportID: q.ClientImportID, Owner: owner, Scopes: q.Scopes, Affected: q.Affected}
}

type AuthorizationView struct {
	Followup        *platforms.AuthorizationFollowup `json:"followup,omitempty"`
	AccountUsername string                           `json:"account_username,omitempty"`
	OnboardingID    string                           `json:"onboarding_id,omitempty"`
	PlatformID      string                           `json:"platform_id"`
	SessionID       string                           `json:"session_id"`
	Status          string                           `json:"status"`
	URL             string                           `json:"authorization_url,omitempty"`
	ErrorCode       string                           `json:"error_code,omitempty"`
	RequestedScopes []string                         `json:"requested_scopes,omitempty"`
	MissingScopes   []string                         `json:"missing_scopes,omitempty"`
	Cleanup         string                           `json:"cleanup_status,omitempty"`
	ExpiresAt       time.Time                        `json:"expires_at"`
	Platforms       []json.RawMessage                `json:"platforms,omitempty"`
}

type authorizationDriver interface {
	AuthorizationURL(registry.OAuthApplication, []string, string, string) string
	VerifyApplicationOwnership(context.Context, registry.OAuthApplication, platform.Secret, http.RoundTripper) ([]string, error)
	MissingScopes([]string, []string) []string
}
type authorizationSession struct {
	grant                    *platforms.OAuthAuthorizationGrant
	host                     platforms.BrowserAuthorizationHost
	view                     AuthorizationView
	state, browser, verifier string
	ctx                      context.Context
	cancel                   context.CancelFunc
	done                     chan struct{}
	use                      registry.OAuthApplicationUse
	finishing, finished      bool
	connectErr               error
}

// Authorization is private to one selected Space. Its mutex never covers a host
// callback or protocol I/O. Host operations retain all grant/operation writers.
type Authorization struct {
	mu       sync.Mutex
	sessions map[string]*authorizationSession
	driver   authorizationDriver
}

func browserAuthorization() *platforms.BrowserAuthorization {
	return &platforms.BrowserAuthorization{Schema: sourceOAuthSchema(), Connection: sourceConnection(), Prefix: AuthorizationPrefix, CookiePrefix: cookiePrefix, Decode: decodeAuthorization, New: func(runtime platforms.ConnectionRuntime) platforms.BrowserAuthorizationRuntime {
		driver, ok := runtime.Native.(authorizationDriver)
		if !ok || driver == nil {
			return nil
		}
		return &Authorization{sessions: map[string]*authorizationSession{}, driver: driver}
	}}
}
func decodeAuthorization(raw json.RawMessage) (platforms.BrowserAuthorizationRequest, error) {
	var q AuthorizationRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF {
		return platforms.BrowserAuthorizationRequest{}, registry.ErrRequest
	}
	return platforms.BrowserAuthorizationRequest{ServiceEpoch: q.ServiceEpoch, Caller: q.Caller, Native: q}, nil
}
func randomAuthorization(bytes int) (string, error) {
	b := make([]byte, bytes)
	_, err := rand.Read(b)
	if bytes == 16 {
		return hex.EncodeToString(b), err
	}
	return base64.RawURLEncoding.EncodeToString(b), err
}
func CookieName(id string) string { return cookiePrefix + id }
func expectedAuthorizationUser(plan platforms.OAuthLoginPlan) int64 {
	if plan.ImportID != "" {
		return plan.Application.OwnerID
	}
	for _, record := range plan.Records {
		if record.ID == plan.Input.ID && record.CredentialID != "" {
			return record.Validation.UserID
		}
	}
	return 0
}
func conflictingAuthorization(plan platforms.OAuthLoginPlan, other platforms.OAuthLoginPlan) bool {
	a, b := plan.Application, other.Application
	return a.Origin == b.Origin && ((a.ClientID == b.ClientID && (plan.PreviousApplication.ID != "" || other.PreviousApplication.ID != "" || plan.Target.CredentialID == "" || expectedAuthorizationUser(other) == 0 || expectedAuthorizationUser(other) == plan.Target.Validation.UserID)) || slices.ContainsFunc(other.Records, func(c registry.Record) bool { return c.ID == plan.Input.ID }))
}
func (a *Authorization) snapshotLocked(s *authorizationSession) AuthorizationView {
	v := s.view
	if v.Status == "exchanging" {
		if p := s.grant.Progress.Load(); p != nil {
			v.Status = p.Stage
		}
	}
	v.RequestedScopes = slices.Clone(v.RequestedScopes)
	v.MissingScopes = slices.Clone(v.MissingScopes)
	v.Platforms = slices.Clone(v.Platforms)
	if v.Followup != nil {
		copy := *v.Followup
		copy.PendingPlatforms = slices.Clone(copy.PendingPlatforms)
		v.Followup = &copy
	}
	return v
}
func (a *Authorization) finish(s *authorizationSession, status, code string, waitingOnly bool) {
	a.mu.Lock()
	if s.finishing || s.finished || waitingOnly && s.view.Status != "waiting" {
		a.mu.Unlock()
		return
	}
	s.finishing = true
	s.view.Status, s.view.ErrorCode, s.view.URL, s.state, s.verifier = status, code, "", "", ""
	if code == "invalid_scope" && len(s.view.RequestedScopes) == 0 {
		s.view.RequestedScopes = slices.Clone(s.grant.Plan.Application.Scopes)
	}
	a.mu.Unlock()
	// Cancellation is intent; Done closes only after the original receipt writer
	// and actual Source.Use release have returned, including failed receipt saves.
	s.cancel()
	err := s.grant.Finish(platforms.OAuthAuthorizationOutcome{Status: status, ErrorCode: code})
	if s.use != nil {
		s.use.Close()
	}
	a.mu.Lock()
	s.connectErr = err
	s.finished = true
	close(s.done)
	a.mu.Unlock()
	s.grant.Changed()
}
func (a *Authorization) cancel(s *authorizationSession) {
	s.cancel()
	a.finish(s, "cancelled", "", true)
}
func (a *Authorization) start(h platforms.BrowserAuthorizationHost, input platforms.OAuthLoginInput, onboardingID, action string) (*authorizationSession, *http.Cookie, error) {
	id, err := randomAuthorization(16)
	if err != nil {
		return nil, nil, err
	}
	state, err := randomAuthorization(32)
	if err != nil {
		return nil, nil, err
	}
	browser, err := randomAuthorization(32)
	if err != nil {
		return nil, nil, err
	}
	verifier, err := randomAuthorization(32)
	if err != nil {
		return nil, nil, err
	}
	expires := time.Now().Add(10 * time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), expires)
	grant, err := h.Prepare(ctx, id, onboardingID, input, action)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	s := &authorizationSession{grant: grant, host: h, ctx: ctx, cancel: cancel, done: make(chan struct{}), state: state, browser: browser, verifier: verifier,
		view: AuthorizationView{SessionID: id, PlatformID: grant.Plan.Input.ID, OnboardingID: onboardingID, Status: "starting", ExpiresAt: expires, RequestedScopes: slices.Clone(grant.Plan.Scopes)}}
	a.mu.Lock()
	for key, other := range a.sessions {
		if other.finished {
			if time.Now().After(other.view.ExpiresAt.Add(time.Minute)) {
				delete(a.sessions, key)
			}
			continue
		}
		if conflictingAuthorization(grant.Plan, other.grant.Plan) {
			a.mu.Unlock()
			cancel()
			return nil, nil, h.Busy
		}
	}
	if len(a.sessions) >= 32 {
		a.mu.Unlock()
		cancel()
		return nil, nil, h.Capacity
	}
	a.sessions[id] = s
	a.mu.Unlock()
	use, err := grant.Register(state, cancel, s.done)
	if err != nil {
		a.mu.Lock()
		delete(a.sessions, id)
		a.mu.Unlock()
		cancel()
		return nil, nil, err
	}
	a.mu.Lock()
	s.use = use
	if use != nil {
		s.ctx = use.Context()
	}
	s.view.Status = "waiting"
	s.view.URL = a.driver.AuthorizationURL(grant.Plan.Application, grant.Plan.Scopes, state, verifier)
	if action == "logout" {
		s.view.Status, s.view.URL, s.state, s.verifier = "disconnecting", "", "", ""
	}
	a.mu.Unlock()
	grant.Changed()
	go func() {
		<-s.ctx.Done()
		if errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
			a.Expire(time.Now())
		} else {
			a.finish(s, "cancelled", "", true)
		}
	}()

	if action == "logout" {
		go a.logout(s)
	}
	cookie := &http.Cookie{Name: CookieName(id), Value: browser, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(grant.Plan.Application.RedirectURI, "https:"), SameSite: http.SameSiteLaxMode, MaxAge: 660}
	return s, cookie, nil
}
func (a *Authorization) Run(_ context.Context, h platforms.BrowserAuthorizationHost, q platforms.BrowserAuthorizationCall) (platforms.BrowserAuthorizationResponse, error) {
	switch q.Action {
	case "callback":
		return a.callback(h, q)
	case "complete":
		return a.complete(h, q)
	}
	request, ok := q.Native.(AuthorizationRequest)
	if !ok {
		return platforms.BrowserAuthorizationResponse{}, h.Request
	}
	if q.Action == "status" || q.Action == "cancel" {
		a.mu.Lock()
		s := a.sessions[request.SessionID]
		valid := s != nil && s.grant.Owner == h.Caller.ID && !time.Now().After(s.view.ExpiresAt.Add(time.Minute)) && q.Cookies[CookieName(request.SessionID)] == s.browser && request.ID == "" && request.Version == 0 && request.Name == "" && request.Origin == "" && request.ApplicationID == "" && request.ClientImportID == "" && len(request.Affected) == 0 && len(request.Scopes) == 0 && request.OnboardingID == ""
		a.mu.Unlock()
		if !valid {
			return platforms.BrowserAuthorizationResponse{}, h.Identity
		}
		if q.Action == "cancel" {
			a.cancel(s)
		}
		a.mu.Lock()
		view := a.snapshotLocked(s)
		a.mu.Unlock()
		return platforms.BrowserAuthorizationResponse{View: view}, nil
	}
	if request.SessionID != "" {
		return platforms.BrowserAuthorizationResponse{}, h.Busy
	}
	s, cookie, err := a.start(h, request.input(h.Caller.ID), request.OnboardingID, q.Action)
	if err != nil {
		return platforms.BrowserAuthorizationResponse{}, err
	}
	a.mu.Lock()
	view := a.snapshotLocked(s)
	a.mu.Unlock()
	return platforms.BrowserAuthorizationResponse{View: view, Cookie: cookie}, nil
}
func completionLocation(s *authorizationSession) string {
	prefix := ""
	if s.grant.SpaceID != "" {
		prefix = "/s/" + s.grant.SpaceID
	}
	location := prefix + CompletePath
	if s.grant.OperationID != "" {
		location += "?operation_id=" + url.QueryEscape(s.grant.OperationID)
	}
	return location
}
func (a *Authorization) callback(h platforms.BrowserAuthorizationHost, call platforms.BrowserAuthorizationCall) (platforms.BrowserAuthorizationResponse, error) {
	q, err := url.ParseQuery(call.Query)
	if err != nil || len(call.Query) > 8192 || len(q["state"]) != 1 || len(q["code"]) > 1 || len(q["error"]) > 1 || q.Get("code") != "" && q.Get("error") != "" {
		return platforms.BrowserAuthorizationResponse{}, h.Request
	}
	a.mu.Lock()
	var s *authorizationSession
	for _, candidate := range a.sessions {
		if candidate.view.Status == "waiting" && candidate.state != "" && candidate.state == q.Get("state") {
			s = candidate
			break
		}
	}
	valid := s != nil && h.Canonical && call.Cookies[CookieName(s.view.SessionID)] == s.browser
	a.mu.Unlock()
	if !valid {
		return platforms.BrowserAuthorizationResponse{}, h.Identity
	}
	response := platforms.BrowserAuthorizationResponse{Location: completionLocation(s)}
	if err := s.grant.Check(); err != nil {
		a.finish(s, "failed", "source_changed", true)
		return response, nil
	}
	a.mu.Lock()
	if s.finishing || s.view.Status != "waiting" || s.state != q.Get("state") {
		a.mu.Unlock()
		return platforms.BrowserAuthorizationResponse{}, h.Identity
	}
	s.state, s.view.URL = "", ""
	if q.Get("error") != "" || !platform.ValidCredential(q.Get("code")) {
		status, code := "cancelled", ""
		switch q.Get("error") {
		case "invalid_scope", "invalid_client":
			status, code = "failed", q.Get("error")
		case "", "access_denied":
		default:
			status, code = "failed", "authorization_failed"
		}
		a.mu.Unlock()
		a.finish(s, status, code, true)
		return response, nil
	}
	s.view.Status = "exchanging"
	verifier := s.verifier
	s.verifier = ""
	a.mu.Unlock()
	s.grant.Consume()
	s.grant.Changed()
	tokens, identity, exchangeErr := s.use.Exchange(platform.NewSecret(q.Get("code")), platform.NewSecret(verifier), expectedAuthorizationUser(s.grant.Plan), strings.Join(s.grant.Plan.Scopes, " "), h.Transport)
	code := "authorization_failed"
	var missingScopes []string
	if exchangeErr == nil && s.grant.Plan.ImportID != "" {
		missingScopes, err = a.driver.VerifyApplicationOwnership(s.ctx, s.grant.Plan.Application, tokens.AccessToken, h.Transport)
		if err != nil {
			exchangeErr = h.Identity
		} else if len(missingScopes) > 0 {
			exchangeErr, code = h.Request, "invalid_scope"
		}
	}
	a.mu.Lock()
	s.view.MissingScopes = missingScopes
	a.mu.Unlock()
	var protocolErr *gitlabauth.OAuthRefreshError
	if errors.As(exchangeErr, &protocolErr) {
		code = protocolErr.Code
	}
	if exchangeErr == nil {
		result, err := s.grant.Commit(tokens, identity)
		exchangeErr = err
		if err == nil {
			a.mu.Lock()
			s.view.Platforms, s.view.Followup = result.Platforms, result.Followup
			a.mu.Unlock()
			a.finish(s, "succeeded", "", false)
			return response, nil
		}
		code = result.ErrorCode
	}
	cleanup := "not_required"
	if tokens.AccessToken.Reveal() != "" || protocolErr != nil && protocolErr.State == "refresh_unknown" {
		cleanup = "unconfirmed"
	}
	cleanupID, keepErr := s.grant.KeepCandidate(tokens)
	if keepErr == nil && cleanupID != "" {
		cleanup = "pending"
	}
	if errors.Is(exchangeErr, registry.ErrAccountConnected) {
		code = "account_already_connected"
		a.mu.Lock()
		s.view.AccountUsername = identity.Username
		a.mu.Unlock()
	}
	a.mu.Lock()
	s.view.Status, s.view.Cleanup = "cleaning", cleanup
	a.mu.Unlock()
	s.grant.Changed()
	if keepErr == nil && cleanupID != "" {
		cleanup = s.grant.Revoke(cleanupID)
		a.mu.Lock()
		s.view.Cleanup = cleanup
		a.mu.Unlock()
	}
	a.finish(s, "failed", code, false)
	return response, nil
}
func (a *Authorization) logout(s *authorizationSession) {
	result, err := s.grant.Logout()
	a.mu.Lock()
	s.view.Platforms = result.Platforms
	a.mu.Unlock()
	if err != nil {
		status := "failed"
		if result.ErrorCode != "logout_unconfirmed" {
			status = "disconnected"
			a.mu.Lock()
			s.view.Cleanup = "pending"
			a.mu.Unlock()
		}
		a.finish(s, status, result.ErrorCode, false)
		return
	}
	a.mu.Lock()
	s.view.Cleanup = "pending"
	a.mu.Unlock()
	allConfirmed := true
	cleanup := "pending"
	for _, id := range result.CleanupIDs {
		cleanup = s.grant.Revoke(id)
		allConfirmed = allConfirmed && cleanup == "revoked"
	}
	views, confirmed := s.grant.ObserveLogout()
	allConfirmed = allConfirmed && confirmed
	if !allConfirmed {
		cleanup = "unconfirmed"
	}
	a.mu.Lock()
	s.view.Platforms, s.view.Cleanup = views, cleanup
	a.mu.Unlock()
	if cleanup != "revoked" {
		a.finish(s, "disconnected", "revocation_unconfirmed", false)
	} else {
		a.finish(s, "logged_out", "", false)
	}
}
func (a *Authorization) complete(h platforms.BrowserAuthorizationHost, call platforms.BrowserAuthorizationCall) (platforms.BrowserAuthorizationResponse, error) {
	q, err := url.ParseQuery(call.Query)
	if err != nil {
		return platforms.BrowserAuthorizationResponse{}, h.Request
	}
	destination := "/#platform-settings"
	a.mu.Lock()
	var s *authorizationSession
	if h.Canonical {
		for _, candidate := range a.sessions {
			if candidate.grant.OperationID != "" && candidate.grant.OperationID == q.Get("operation_id") && !time.Now().After(candidate.view.ExpiresAt.Add(time.Minute)) && call.Cookies[CookieName(candidate.view.SessionID)] == candidate.browser {
				s = candidate
				break
			}
		}
	}
	a.mu.Unlock()
	if s != nil {
		destination = s.grant.CompletionReference()
	}
	destination = h.CompletionPrefix + destination
	page := fmt.Sprintf(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>GitLab 授权结果</title><p>请返回 TeamX 查看授权结果。账号连接、通知恢复和接入设置会分别显示；此页不代表连接已保存。</p><p><a href="%s">返回 TeamX 查看结果</a></p><p>也可以关闭此页，回到原标签页。</p></html>`, html.EscapeString(destination))
	return platforms.BrowserAuthorizationResponse{HTML: page}, nil
}
func (a *Authorization) OpenOperation(_ context.Context, h platforms.BrowserAuthorizationHost, input platforms.OAuthLoginInput, cookies map[string]string) (platforms.BrowserAuthorizationResponse, error) {
	// The host's Prepare capability is already bound to the original operation.
	// Its ID is supplied in the prepared grant, never taken from browser JSON.
	operationID := h.OperationID
	a.mu.Lock()
	var existing *authorizationSession
	for _, s := range a.sessions {
		if s.grant.OperationID == operationID && operationID != "" {
			existing = s
			break
		}
	}
	if existing != nil {
		if existing.connectErr != nil {
			err := existing.connectErr
			a.mu.Unlock()
			return platforms.BrowserAuthorizationResponse{}, err
		}
		if existing.view.Status != "waiting" || existing.ctx.Err() != nil {
			a.mu.Unlock()
			return platforms.BrowserAuthorizationResponse{}, h.Conflict
		}
		if cookies[CookieName(existing.view.SessionID)] != existing.browser {
			a.mu.Unlock()
			return platforms.BrowserAuthorizationResponse{}, &platforms.BrowserAuthorizationFailure{Cause: h.Identity, Field: "browser_session", Message: "GitLab authorization is already bound to another browser session", Hint: "Continue in the browser that first opened authorization. Do not transfer cookies or session URLs."}
		}
		view := struct {
			URL string `json:"authorization_url"`
		}{existing.view.URL}
		a.mu.Unlock()
		return platforms.BrowserAuthorizationResponse{View: view}, nil
	}
	a.mu.Unlock()
	s, cookie, err := a.start(h, input, "", "login")
	if err != nil {
		return platforms.BrowserAuthorizationResponse{}, err
	}
	a.mu.Lock()
	view := struct {
		URL string `json:"authorization_url"`
	}{s.view.URL}
	a.mu.Unlock()
	return platforms.BrowserAuthorizationResponse{View: view, Cookie: cookie}, nil
}
func (a *Authorization) CancelOperation(id string) error {
	a.mu.Lock()
	var session *authorizationSession
	for _, s := range a.sessions {
		if s.grant.OperationID == id {
			session = s
			break
		}
	}
	a.mu.Unlock()
	if session != nil {
		a.cancel(session)
	}
	return nil
}
func (a *Authorization) PendingImports() []platforms.OAuthSetupUse {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []platforms.OAuthSetupUse{}
	for _, s := range a.sessions {
		if !s.finished {
			p := s.grant.Plan
			out = append(out, platforms.OAuthSetupUse{Origin: p.Application.Origin, ClientID: p.Application.ClientID, ImportID: p.ImportID, ApplicationID: p.Application.ID})
		}
	}
	return out
}

// Expire is the native timer ingress. It uses the same finish path as cancellation
// and protocol completion, including the real host receipt and Use release.
func (a *Authorization) Expire(now time.Time) {
	a.mu.Lock()
	var due []*authorizationSession
	for _, s := range a.sessions {
		if !now.Before(s.view.ExpiresAt) && s.view.Status == "waiting" && !s.finishing {
			due = append(due, s)
		}
	}
	a.mu.Unlock()
	for _, s := range due {
		a.finish(s, "expired", "", true)
	}
}
func (a *Authorization) Observe(sessionID, operationID string) (platforms.BrowserAuthorizationObservation, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, s := range a.sessions {
		if sessionID != "" && id == sessionID || sessionID == "" && operationID != "" && s.grant.OperationID == operationID {
			v := a.snapshotLocked(s)
			return platforms.BrowserAuthorizationObservation{View: v, SessionID: id, OperationID: s.grant.OperationID, Status: v.Status, URL: v.URL, ExpiresAt: v.ExpiresAt, Error: s.connectErr}, true
		}
	}
	return platforms.BrowserAuthorizationObservation{}, false
}
