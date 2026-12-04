package room

import (
	"context"
	"reflect"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func (m *roomManager) selectionHandler(in platformSelectionInput) (platforms.Selection, bool) {
	return m.platformCatalog.Selection(m.platformCatalog.SelectionProvider(in))
}

// Empty provider is interpreted only at the legacy selection read boundary.

func (s platformSelection) evidence() platforms.SelectionEvidence {
	return platforms.SelectionEvidence{Input: s.Input, Draft: s.Draft, Status: s.Status, Account: s.Account, Project: s.Project, Chats: s.Chats}
}
func (m *roomManager) prepareSelectionLocked(ctx context.Context, s *platformSelection, member platformMemberRequest) error {
	if s.Input.Kind == "account" {
		return nil
	}
	a, err := m.platformMemberAccountLocked(ctx, member)
	if err == nil && a.Identity.Provider != m.platformCatalog.SelectionProvider(s.Input) {
		err = ErrRequest
	}
	if err == nil {
		s.Account = a.Identity
	}
	return err
}
func (m *roomManager) selectionCandidatesLocked(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (any, error) {
	m.mu.Unlock()
	result, err := m.querySelection(ctx, s, member, req.Query, req.PageToken, false)
	m.mu.Lock()
	if err == nil {
		err = m.checkSelectionCurrentLocked(ctx, req, s, member)
	}
	return result.Candidates, err
}
func (m *roomManager) submitSelectionObjects(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (platformSelection, error) {
	result, err := m.querySelection(ctx, s, member, "", "", true)
	if err != nil {
		return s, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, err := m.selectionAfterReadLocked(ctx, req, s, member)
	if err != nil || current.Status == "completed" {
		return current, err
	}
	current.Project, current.Chats = result.Project, result.Chats
	h, ok := m.selectionHandler(current.Input)
	completed := current.evidence()
	completed.Status = "completed"
	if !ok || !h.ValidResult(completed) {
		return current, ErrInvalid
	}
	if err := m.reserveSelectionWorkspaceLocked(ctx, req, current); err != nil {
		return current, err
	}
	return m.finishSelectionLocked(current, "completed", req.Caller.Author)
}

// All remote work uses a selected runtime with one admitted account snapshot.
// Calls and late-result fences stay with the original Room owner.
func (m *roomManager) querySelection(ctx context.Context, s platformSelection, member platformMemberRequest, query, token string, submit bool) (platforms.SelectionQueryResult, error) {
	var result platforms.SelectionQueryResult
	m.mu.Lock()
	h, ok := m.selectionHandler(s.Input)
	var run platforms.SelectionQueryFunc
	if ok {
		run = h.Bind(m.connectionProviders[m.platformCatalog.SelectionProvider(s.Input)].Runtime)
	}
	if run == nil {
		m.mu.Unlock()
		return result, ErrRequest
	}
	a, err := m.platformMemberAccountLocked(ctx, member)
	if err == nil && a.Identity != s.Account {
		err = ErrConflict
	}
	if err == nil && h.MemberContext {
		err = m.checkPlatformMemberContextLocked(ctx)
	}
	if err == nil && h.Target {
		err = m.checkNotificationTargetLocked(ctx, s.RoomIdentity, platformMemberTarget(s.MemberIdentity))
	}
	if err != nil {
		m.mu.Unlock()
		return result, err
	}
	use, cancel := context.WithTimeout(ctx, h.Timeout)
	call := &platformCall{owner: s.RoomIdentity, platformID: a.PlatformID, agentID: s.AgentID, membershipID: s.MembershipID}
	call.Call = m.platformCalls.Register(call, cancel)
	access := platforms.SelectionAccess{Owner: s.RoomIdentity, Target: platformMemberTarget(s.MemberIdentity), Account: a}
	// These closures retain the original lease and process owners. Only a provider
	// whose query needs that access invokes them; binding performs no native I/O.
	access.Read = m.selectionAccountRead(s.RoomIdentity, a)
	access.Execute = m.selectionAccountExecute(s.RoomIdentity, platformMemberTarget(s.MemberIdentity), a)
	m.mu.Unlock()
	defer m.finishPlatformCall(call)
	result, err = run(use, access, platforms.SelectionQuery{Input: s.Input, Draft: s.Draft, Query: query, PageToken: token, Submit: submit})
	m.mu.Lock()
	defer m.mu.Unlock()
	current, checkErr := m.platformMemberAccountLocked(use, member)
	if checkErr == nil && !reflect.DeepEqual(current, a) {
		checkErr = ErrConflict
	}
	if checkErr == nil && h.MemberContext {
		checkErr = m.checkPlatformMemberContextLocked(use)
	}
	if checkErr == nil && h.Target {
		checkErr = m.checkNotificationTargetLocked(use, s.RoomIdentity, platformMemberTarget(s.MemberIdentity))
	}
	if checkErr != nil {
		return platforms.SelectionQueryResult{}, checkErr
	}
	if err != nil {
		if saveErr := m.recordToolReadFailureLocked(a, err); saveErr != nil {
			return platforms.SelectionQueryResult{}, saveErr
		}
		return platforms.SelectionQueryResult{}, notificationRoomError(managedPlatformError(err))
	}
	return result, nil
}

func (m *roomManager) selectionResultSummary(s platformSelection) string {
	if h, ok := m.selectionHandler(s.Input); ok {
		return h.Summary(s.evidence())
	}
	return platforms.SelectionOutcome(s.evidence(), "平台", "")
}
