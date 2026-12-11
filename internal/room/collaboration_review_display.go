package room

import (
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

// Decorate only authorized, saved views. No platform reads, writes or runtime
// activation: historical snapshots remain historical even if native state moved.
func (m *roomManager) collaborationReviewLinks(v collaborationView) []platforms.ReviewLink {
	if v.Scope == nil || v.Scope.CodePolicy == nil {
		return nil
	}
	var out []platforms.ReviewLink
	seen := map[codeapi.ReviewRef]bool{}
	add := func(s *codeapi.ReviewSnapshot) {
		if s != nil && !seen[s.Review] {
			seen[s.Review] = true
			out = append(out, m.platformCatalog.ReviewLink(v.Scope.CodePolicy.Bindings.Review, s.Review))
		}
	}
	for _, e := range v.Executions {
		for _, r := range e.CodeReviews {
			add(r.Snapshot)
		}
		if e.Delivery != nil {
			add(e.Delivery.ReviewSnapshot)
		}
		for _, d := range e.DeliveryVersions {
			add(d.Delivery.ReviewSnapshot)
		}
		for _, a := range e.Acceptances {
			if a.Subject != nil {
				add(&a.Subject.Snapshot)
			}
		}
	}
	return out
}
