package collaboration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// MergeCheck records a failed admission, never an outstanding write.
// A zero RetryAt leaves the exact operation with the operator.
type MergeCheck struct {
	DeliveryID string          `json:"delivery_id"`
	Failure    codeapi.Failure `json:"failure"`
	Attempts   int             `json:"attempts"`
	RetryAt    time.Time       `json:"retry_at,omitzero"`
}

const maxMergeChecks = 4

func newMergeCheck(delivery string, f codeapi.Failure, previous *MergeCheck) *MergeCheck {
	c := &MergeCheck{DeliveryID: delivery, Failure: f, Attempts: 1}
	if previous != nil && previous.DeliveryID == delivery {
		c.Attempts += previous.Attempts
	}
	if c.Attempts < maxMergeChecks && (f.Reason == "timeout" || f.Reason == "unavailable") {
		c.RetryAt = time.Now().UTC().Add(10 * time.Second << (c.Attempts - 1))
	}
	return c
}

func (c MergeCheck) valid() bool {
	return c.DeliveryID != "" && c.Attempts > 0 && c.Attempts <= maxMergeChecks && (c.RetryAt.IsZero() || c.Attempts < maxMergeChecks && (c.Failure.Reason == "timeout" || c.Failure.Reason == "unavailable"))
}

// Bind prewrite evidence to the entire saved intent and original responsibility.
// Exclude the checksum itself. No claim or request body enters the public view.
func (m CodeMerge) checkDigest(e Execution) string {
	m.CheckDigest = ""
	b, _ := json.Marshal(struct {
		Start string
		Claim taskapi.ClaimRef
		Merge CodeMerge
	}{e.StartID, e.Claim, m})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (m CodeMerge) validCheck(e Execution) bool {
	if m.State == codeapi.MergeNotApplied && (m.Failure == nil || !m.Failure.MergePrewrite() || m.Receipt != nil) {
		return false
	}
	if m.Check == nil {
		return m.CheckDigest == "" && m.CheckAuthorization == nil
	}
	if m.Failure == nil || m.Failure.Reason != "timeout" && m.Failure.Reason != "unavailable" || m.CheckAuthorization == nil {
		return false
	}
	return m.Check.valid() && m.State == codeapi.MergeNotApplied && m.Failure.MergePrewrite() &&
		m.Receipt == nil && m.Basis.Kind == "automatic" && m.By == "" && m.Input.AcceptanceID == "" && m.Input.DeliveryID == m.Check.DeliveryID &&
		m.Assignment == e.Assignment && m.Request.Strategy == codeapi.MergeCommit && m.Revision != 0 && e.Claim != "" &&
		(m.Check.Failure == *m.Failure || m.Check.Failure.Stage == "merge_preflight") && m.CheckDigest == m.checkDigest(e)
}

func (e Execution) checkMergeGates(m CodeMerge) bool {
	o := e.CodeReviewObservation
	if o == nil || !m.Request.Expected.SameVersion(o.Snapshot) {
		return false
	}
	if m.Check != nil {
		return !m.Check.RetryAt.IsZero()
	}
	if m.Failure != nil {
		switch m.Failure.Reason {
		case codeapi.NativeApprovalRequired, codeapi.NativeChecksPending, codeapi.NativeChecksFailed, codeapi.ReviewDraft, codeapi.NativeGateUnknown:
			return true
		}
	}
	return false
}

func (e Execution) currentMergeCheck() *MergeCheck {
	if e.TechnicalID != "" || e.Delivery == nil || e.appliedMerge() != nil {
		return nil
	}
	for i := len(e.CodeMerges) - 1; i >= 0; i-- {
		m := e.CodeMerges[i]
		if m.Input.DeliveryID == e.DeliveryID {
			return m.Check
		}
	}
	if c := e.MergePreflight; c != nil && c.DeliveryID == e.DeliveryID {
		return c
	}
	return nil
}

func (c MergeCheck) next(id string) *CodeNext {
	n := &CodeNext{Owner: "operator", Action: "reconcile", DeliveryID: c.DeliveryID, OperationID: id, MergeRequestID: id, Reasons: []string{"merge_check_failed"}}
	if accessDenied(c.Failure.Reason) {
		n.Reasons = []string{"merge_permission_denied"}
	} else if !c.RetryAt.IsZero() {
		n.Owner, n.Action, n.Reasons = "service", "automatic_merge", []string{"merge_check_retry"}
		if c.Failure.Reason == "timeout" {
			n.Reasons = []string{"merge_check_timeout"}
		}
	}
	return n
}

// Called with mu held, after the target has been released. Background
// refreshes must never reset the admission counter. A failed resumption
// cannot be replaced by a new intent, even when its candidate has drifted.
func (r *Runner) mergePreflightFailed(m CodeMerge, index int, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	f := codeFailure("merge_preflight", err)
	f.Stage = "merge_preflight"
	temporary := retryableRead(err) && (f.Reason == "timeout" || f.Reason == "unavailable")
	if !temporary && (f.Reason == "unavailable" || f.Reason == "timeout") {
		f.Reason = "admission_changed"
	}
	if index >= 0 {
		current := &r.record.CodeMerges[index]
		current.Check = newMergeCheck(m.Input.DeliveryID, *f, m.Check)
		current.CheckDigest = current.checkDigest(r.record)
	} else {
		r.record.MergePreflight = newMergeCheck(m.Input.DeliveryID, *f, r.record.MergePreflight)
	}
	return errors.Join(err, r.save())
}
