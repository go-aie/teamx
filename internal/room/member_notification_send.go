package room

import (
	"context"
	"errors"
	"slices"

	"github.com/go-aie/teamx/internal/platform"
)

var errGroupSourceChanged = errors.New("No new send or proposal. Cannot verify the selected notification, original message revision or current subscription. Check the original source and use check_send for previous results.")

// The same native message may have several deliveries, revisions, proposals
// and confirmations. Only the existing member-scoped Actions ledger owns it.
func notificationSendID(account platform.AccountIdentity, src platform.SourceRef) string {
	return referenceDigest("group-send-", account, src.Reference.ChatID, src.Reference.Target.ID)
}

// Proposals require a receipt in this Work. After closure its pages are
// released. The exact server-authored draft then names the retained source.
func (s *inputSession) groupSendSource(ref string, proposing bool) *platform.SourceRef {
	if s.private == nil {
		return nil
	}
	p := s.storage
	p.store.mu.Lock()
	saved, err := p.store.inputSourceLocked(p.id, ref)
	if err == nil && saved.Location != nil && proposing {
		w, e := p.loadContinuationLocked()
		if e != nil || w.Closure != nil || w.CurrentExecution != s.execution || w.WorkID != s.inputWorkID() || p.captureContinuationEvidenceLocked(&w) != nil ||
			!slices.ContainsFunc(w.Pages, func(page workContinuationPage) bool {
				return page.Kind == "" && page.Shared == nil && page.Evidence != nil && page.Evidence.Received && slices.Contains(page.Locations, *saved.Location)
			}) {
			err = ErrIdentity
		}
	}
	p.store.mu.Unlock()
	if err != nil || saved.Location == nil {
		return nil
	}
	entry, err := s.privateHistoryEntry(*saved.Location)
	if err != nil || inputSourceRef(entry) != ref || entry.Item.Source != saved.Source || entry.Item.Route.Version != s.private.version {
		return nil
	}
	return &entry.Item.Source
}

func (s *inputSession) bindGroupSource(ctx context.Context, target platform.TargetIdentity, src *platform.SourceRef) bool {
	scope := ctx.Value(memberSendKey{}).(*memberSendScope)
	g, b := scope.grant, s.private.binding
	if g.id != b.PlatformID || g.generation != b.Generation || g.account != b.Account || g.credential != b.CredentialVersion ||
		target.Object.ID != src.Reference.ChatID || !src.Reference.Target.ID.Valid() {
		return false
	}
	scope.source, scope.target = src, target
	return true
}
