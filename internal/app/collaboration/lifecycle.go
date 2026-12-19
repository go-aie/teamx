package collaboration

import "time"

// CodingEnded describes the end of the existing author's attempt. In the
// legacy workflow submission ends coding, but does not complete the task or
// permit retirement. Keep those decisions separate from this predicate.
func (e Execution) CodingEnded() bool {
	return e.Phase == "completed" || e.Phase == "submitted" || e.Phase == "released" || e.Phase == "rejected"
}

// BusinessCompleted reports the saved completion outcome, independently of
// physical settlement and fresh source/version verification by consumers.
func (e Execution) BusinessCompleted() bool { return e.Phase == "completed" }

// SettledPause reports whether the worker has joined and will stay paused
// until an explicit continuation. The task can still hold responsibility.
func (e Execution) SettledPause() bool {
	if !e.Paused || !e.LocalSettled {
		return false
	}
	// A review inspection can undo its own temporary pause without an
	// explicit continue. Keep its reservation until that action completes.
	for _, a := range e.NoticeActions {
		if a.ResumeReview && !a.Done && e.ControlRevision == a.ControlRevision+1 && !e.ControlReceipts[a.ID].Cancelled {
			return false
		}
	}
	return true
}

// CanArchive requires both an ended responsibility and physical settlement.
// A submitted legacy attempt still owns a submission and occupies its slot.
// Released/rejected attempts can retire without claiming business success.
func (e Execution) CanArchive() bool {
	return (e.BusinessCompleted() || e.Phase == "released" || e.Phase == "rejected") && e.LocalSettled
}

// Terminal retains the old attempt-level meaning for existing callers. New
// lifecycle consumers use the specific coding, completion or archive decision.
func (e Execution) Terminal() bool { return e.CodingEnded() }

// These are the existing TaskClaims protocol's maintenance/observation rules,
// not general responsibility rules. In particular the legacy submitted mode
// has no heartbeat. New review authority must supply its own bounded grants
// and maintenance instructions when it is wired in, rather than using CodingEnded.
func (e Execution) needsClaimMaintenance() bool {
	return e.legacyClaimActive() && e.Claim != ""
}

func (e Execution) needsClaimObservation() bool {
	return e.legacyClaimActive() && e.Phase != "reserved" && e.Phase != "claiming" && e.Phase != "claim_unknown"
}

func (e Execution) legacyClaimActive() bool {
	switch e.Phase {
	case "completed", "released", "rejected", "submitted":
		return false
	default:
		return true
	}
}

func (e Execution) canRefreshTaskFacts() bool {
	return e.legacyClaimActive() && e.Phase != "stopping" && e.Phase != "finalizing" && e.PendingID == ""
}

func (e Execution) canReport() bool {
	return e.HandoffSeq != 0 && !e.CodingEnded() && !e.StopRequested && e.Phase != "stopping" && e.Phase != "finalizing"
}

func (e Execution) acceptsBusinessUpdates() bool {
	return !e.StopRequested && e.ControlPending == "" && !e.Paused && !e.CodingEnded() && e.Claim != "" && e.PendingID == "" && e.Phase != "blocked" && e.Phase != "stopping" && e.Phase != "finalizing"
}

// Only these phases admit model/tool execution. Delivery reporting and local
// business updates keep their existing separate gates; neither grants coding.
func (e Execution) codingPhaseAllowed() bool {
	return !e.Paused && (e.Phase == "running" || e.Phase == "waiting" || e.Phase == "needs_attention")
}

type executionAdmission struct {
	maintenanceDone   <-chan struct{}
	coding            bool
	expires, observed time.Time
	reportable        bool
	code              bool
	grantUntil        time.Time
}

func (a *executionAdmission) allowsCoding(now time.Time) bool {
	if a != nil && a.code {
		return a.coding && now.Before(a.grantUntil) && !now.Before(a.observed)
	}
	return a != nil && a.coding && legacyClaimUsable(a.expires, now) && !a.observed.IsZero() && now.Sub(a.observed) < time.Minute
}

// Preserve the legacy lease safety window. This is deliberately not a generic
// Authority grant: a source without leases must not manufacture ExpiresAt.
func legacyClaimUsable(expires, now time.Time) bool { return expires.Sub(now) > 30*time.Second }

func legacyRenewalDue(expires, now time.Time) bool { return expires.Sub(now) <= 2*time.Minute }
