package room

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
	"io"
	"net/http"
	"time"
)

// The original query owner admits and physically settles metadata reads. Native
// filters and relationship evidence remain with the selected directory adapter.
func (m *roomManager) queryDirectory(ctx context.Context, provider string, req platforms.AccountQueryRequest, q platforms.DirectoryQuery, member bool) (platforms.DirectoryPage, registry.Account, error) {
	var page platforms.DirectoryPage
	app, ok := m.platformCatalog.Directory(provider)
	if !ok || !app.Valid(q, member) {
		return page, registry.Account{}, ErrRequest
	}
	run := m.connectionProviders[provider].Directory
	if run.Query == nil {
		return page, registry.Account{}, ErrConflict
	}
	a, err := m.readDirectoryAccount(ctx, provider, req, member, func(ctx context.Context, a registry.Account) error {
		var err error
		page, err = run.Query(ctx, a, q, member)
		return err
	})
	return page, a, err
}
func (m *roomManager) readDirectoryAccount(ctx context.Context, provider string, req platforms.AccountQueryRequest, member bool, read func(context.Context, registry.Account) error) (registry.Account, error) {
	app, ok := m.platformCatalog.Directory(provider)
	if !ok {
		return registry.Account{}, ErrRequest
	}
	return m.readQueryAccount(ctx, provider, req, member, 30*time.Second, func(ctx context.Context, access platforms.SelectionAccess) error { return read(ctx, access.Account) }, accountQueryPolicy{ValidAccount: app.ValidAccount, MemberContext: true, RecordFailure: true})
}

func (m *roomManager) serveDirectory(w http.ResponseWriter, r *http.Request, provider string, app *platforms.Directory) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	req, q, err := app.Decode(raw)
	if err != nil {
		writeAPIError(w, managedPlatformError(err))
		return
	}
	page, _, err := m.queryDirectory(r.Context(), provider, req, q, false)
	if err != nil {
		m.writeToolReadError(w, err, provider)
		return
	}
	_ = json.NewEncoder(w).Encode(page.Response)
}
func memberDirectoryRequest(req platformMemberRequest) platforms.AccountQueryRequest {
	return platforms.AccountQueryRequest{QueryIdentity: platforms.QueryIdentity{ServiceInfo: req.ServiceInfo, Caller: req.Caller}, PlatformID: req.Input.PlatformID, PlatformVersion: req.Input.PlatformVersion}
}
func (m *roomManager) verifyMemberDirectory(ctx context.Context, provider string, req platformMemberRequest, q platforms.DirectoryVerification) ([]json.RawMessage, error) {
	_, ok := m.platformCatalog.Directory(provider)
	if !ok {
		return nil, ErrRequest
	}
	run := m.connectionProviders[provider].Directory
	if run.Verify == nil {
		return nil, ErrConflict
	}
	var evidence []json.RawMessage
	_, err := m.readDirectoryAccount(ctx, provider, memberDirectoryRequest(req), true, func(ctx context.Context, a registry.Account) error {
		var err error
		evidence, err = run.Verify(ctx, a, q)
		return err
	})
	return evidence, err
}
