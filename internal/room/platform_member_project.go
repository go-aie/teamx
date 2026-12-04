package room

import (
	"context"

	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
)

// Exact verification belongs to member configuration, not the public list
// operation. Reuse the selected native verifier and the original account-query
// fences without creating a Selection or requiring a list contribution.
func (m *roomManager) verifyMemberProject(ctx context.Context, req platformMemberRequest) (*json.RawMessage, error) {
	m.mu.Lock()
	g := m.notificationGroup()
	if g == nil {
		m.mu.Unlock()
		return nil, ErrRequest
	}
	provider := g.Provider
	selection, ok := m.platformCatalog.Selection(provider)
	var run platforms.SelectionQueryFunc
	if ok {
		run = selection.Bind(m.connectionProviders[provider].Runtime)
	}
	m.mu.Unlock()
	if run == nil {
		return nil, ErrRequest
	}
	var result platforms.SelectionQueryResult
	_, err := m.readQueryAccount(ctx, provider, memberAccountQueryRequest(req, platforms.AccountQueryInput{}), true, selection.Timeout, func(ctx context.Context, access platforms.SelectionAccess) error {
		var err error
		result, err = run(ctx, access, platforms.SelectionQuery{Submit: true, Draft: platforms.SelectionDraft{ProjectID: req.Input.ProjectID, ProjectPath: req.Input.ProjectPath}})
		return err
	})
	if err != nil {
		return nil, err
	}
	if !g.ValidateMemberProject(result.Project, req.Input.ProjectID, req.Input.ProjectPath) {
		return nil, ErrInvalid
	}
	return result.Project, nil
}
