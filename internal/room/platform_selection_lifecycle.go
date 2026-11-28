package room

import (
	"context"
	"time"
)

func selectionWaitingVersion(s platformSelection, version uint64) error {
	if s.Status != "waiting" || s.Version != version || !time.Now().Before(s.ExpiresAt) {
		return ErrConflict
	}
	return nil
}

// Candidate reads reject changed drafts as well as identity/account changes.
func (m *roomManager) checkSelectionCurrentLocked(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) error {
	_, err := m.selectionAfterReadLocked(ctx, req, s, member)
	return err
}

// Submissions return a concurrent winner's immutable receipt; candidates must
// still reject that terminal state. Active reads recheck membership and account.
func (m *roomManager) selectionAfterReadLocked(ctx context.Context, req platformSelectionRequest, s platformSelection, member platformMemberRequest) (platformSelection, error) {
	current, err := m.readPlatformSelectionLocked(s.ID)
	if err == nil {
		err = m.checkSelectionCallerLocked(ctx, req, &current, true)
	}
	if err != nil {
		return current, err
	}
	if req.Version != 0 && current.Status == "completed" && current.SubmittedVersion == req.Version {
		return current, nil
	}
	if err := selectionWaitingVersion(current, s.Version); err != nil {
		return current, err
	}
	a, err := m.platformMemberAccountLocked(ctx, member)
	if err == nil && a.Identity != s.Account {
		err = ErrConflict
	}
	return current, err
}
func (m *roomManager) finishSelectionLocked(s platformSelection, status string, actor Author) (platformSelection, error) {
	s.Status = status
	// The existing Room event protocol records human operators or the system.
	// Agent cancellation is an automated outcome, not a human selection.
	if actor.Kind != "human" {
		actor = Author{}
	}
	s.ResultActor = actor
	s.ResultVersion = 1
	s.SubmittedVersion = s.Version
	s.Version++
	s.ResultAt = time.Now().UTC()
	err := m.savePlatformSelectionLocked(s)
	if err == nil {
		m.wakeConnectNotificationsLocked()
	}
	return s, err
}
