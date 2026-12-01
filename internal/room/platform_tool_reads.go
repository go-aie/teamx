package room

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func (m *roomManager) checkToolReadLocked(ctx context.Context, req toolsRequest, expected registry.Account, toolName, provider string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.checkToolMemberLocked(ctx, req); err != nil {
		return err
	}
	f, err := m.readToolBindingsLocked(req.RoomIdentity)
	if err != nil {
		return err
	}
	for _, b := range f.Bindings {
		if b.Tool == toolName && b.AgentID == req.Caller.ID && b.MembershipID == req.Caller.MembershipID && b.PlatformID == expected.PlatformID && b.PlatformGeneration == expected.Generation {
			current, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, b.PlatformID, provider)
			if err != nil {
				return err
			}
			if current.Identity != expected.Identity || current.PlatformVersion != expected.PlatformVersion || current.CredentialVersion != expected.CredentialVersion || current.CredentialFingerprint != expected.CredentialFingerprint {
				return ErrConflict
			}
			return nil
		}
	}
	return ErrConflict
}

func (m *roomManager) recordToolReadFailureLocked(account registry.Account, err error) error {
	invalidate := m.connectionProviders[account.Identity.Provider].Runtime.Reads.Invalidate
	if invalidate == nil {
		return nil
	}
	code := invalidate(err)
	if code == "" {
		return nil
	}
	// Preserve saved intent and notification progress; invalidate only the exact
	// observed connection, under the original verification/version writer.
	ticket, beginErr := m.platforms.BeginVerification(account.PlatformID, account.PlatformVersion)
	if beginErr != nil {
		return managedPlatformError(beginErr)
	}
	_, saveErr := m.platforms.CompleteVerification(ticket, platform.Validation{Status: "failed", CheckedAt: time.Now().UTC(), ErrorCode: code})
	if saveErr != nil {
		return managedPlatformError(saveErr)
	}
	return nil
}
