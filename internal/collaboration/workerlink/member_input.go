package workerlink

// Pin the verified wire capability independently of future CLI upgrades.
const claudeMemberVersion = "2.1.132"

// MemberInput is the intersection of the current connection's protocols
// and one checked runtime. It grants no access to a member or a prior exit.
type MemberInput struct {
	Materials, Images, UnifiedDM                       bool
	WorkRecovery                                       bool
	Inbox, Selection, SelectionRecovery                bool
	Transfer, BoundResume, RunningInput                bool
	ManualSend, PrivateNotifications, NotificationSend bool
	selectionTransfer                                  bool
}

// MemberInput uses the selected report, never a partially constructed Job.
// The Claude recovery headers identify a protocol implemented only by the
// named, preflight-checked Claude adapter. Both adapters can reprove a
// selection in place. Running input is negotiated per adapter.
func (q MemberOffer) MemberInput(r *Report) MemberInput {
	if r == nil || r.Failure != "" || r.Version == "" {
		return MemberInput{}
	}
	var c MemberInput
	switch r.Agent {
	case Claude:
		c.WorkRecovery = q.WorkRecovery
		c.RunningInput = c.WorkRecovery && q.MemberInbox && q.ClaudeRunning && r.Version == claudeMemberVersion
		c.Transfer = q.MemberRecovery
		c.BoundResume = c.Transfer && q.MemberResume
		c.selectionTransfer = c.Transfer
		c.PrivateNotifications = r.Version == claudeMemberVersion
	case "codex":
		caps := r.Capabilities
		c.Materials = q.Materials && q.WorkRecovery && r.Model != "" && r.Effort != "" && caps.Materials
		c.Images = c.Materials && r.Images
		c.UnifiedDM = c.Materials && q.MemberInbox && caps.PageRecovery && caps.UnifiedDM
		if q.MemberInbox {
			// A mixed selection still requires the original Codex thread.
			c.Transfer = q.CodexRecovery && caps.PageRecovery
			c.BoundResume = c.Transfer
			c.WorkRecovery = q.WorkRecovery && caps.PageRecovery
			c.RunningInput = q.RunningInput && caps.RunningInput
			c.PrivateNotifications = caps.PrivateNotifications
		}
	default:
		return MemberInput{}
	}
	c.Inbox = q.MemberInbox
	c.Selection = c.Inbox && q.MemberSelection
	c.SelectionRecovery = c.Selection && q.SelectionRecovery
	// Older Workers advertised room-send/v1 for Codex alone.
	c.ManualSend = q.MemberRead && q.MemberSend && (r.Agent == "codex" || q.ClaudeSend && r.Version == claudeMemberVersion)
	// Notification acceptance is independent of running input and single-page recovery.
	c.PrivateNotifications = c.PrivateNotifications && c.SelectionRecovery
	c.NotificationSend = c.PrivateNotifications && r.Agent == "codex" && q.NotificationSend && c.ManualSend
	return c
}

func (c MemberInput) CanTransfer(selection, automatic bool) bool {
	return c.Transfer && (!automatic || c.BoundResume) && (!selection || c.SelectionRecovery && c.selectionTransfer)
}

// AllowsInput is checked on reservation, on live callbacks and before the
// Worker invokes its executor. Reconciliation needs only the original exit.
func (q MemberOffer) AllowsInput(r *Report, j Job) bool {
	if j.Member == "" {
		return true
	}
	if r == nil || r.Failure != "" || !(r.Agent == "codex" && j.Backend == "" || r.Agent == Claude && j.Backend == Claude) {
		return false
	}
	c := q.MemberInput(r)
	if j.Tools == MemberMaterials {
		return c.Materials && j.Model == r.Model && j.Effort == r.Effort && j.Inbox == nil && !j.RunningInput && j.Selection == "" && (j.Recovery == nil || j.Resume)
	}
	if j.Tools == UnifiedDMTools {
		if !c.UnifiedDM || j.Model != r.Model || j.Effort != r.Effort || j.Selection != "" && !c.PrivateNotifications {
			return false
		}
	} else if j.Tools != "" && !q.MemberRead {
		return false
	}
	if j.RunningInput && !c.RunningInput || j.Inbox != nil && !c.Inbox || j.Selection != "" && !c.Selection {
		return false
	}
	if j.Tools == MemberSendTools && !c.ManualSend || j.Tools == NotificationSendTools && !c.NotificationSend {
		return false
	}
	if j.Work != "" && !c.WorkRecovery {
		return false
	}
	if j.Recovery == nil {
		return true
	}
	if j.Recovery.Released {
		return c.WorkRecovery && (j.Backend != Claude || !j.Recovery.Supplemental || c.RunningInput)
	}
	if j.SelectionRecovery() {
		return c.SelectionRecovery && (j.Resume || c.selectionTransfer)
	}
	return c.CanTransfer(false, j.Recovery.PreviousFailure != "")
}
