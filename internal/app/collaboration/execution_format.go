package collaboration

import (
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func (e Execution) supportsSubmission() bool {
	return e.Version == 4 || e.Version == reviewedExecutionVersion
}

// ValidateFormat rejects semantic extensions under the old outer format. It
// validates immutable historical references, without granting current admission.
func (e Execution) ValidateFormat() error {
	if e.Version < 1 || e.Version > reviewedExecutionVersion || len(e.DeliveryVersions) > 32 || len(e.CodeMerges) > 32 || len(e.CodeTransitions) > 128 || len(e.FinishReceipts) > 64 {
		return taskapi.ErrInvalid
	}
	if c := e.MergePreflight; c != nil && (e.Version < 2 || !c.valid() || c.Failure.Stage != "merge_preflight") {
		return taskapi.ErrInvalid
	}
	if err := e.validateSubmissions(); err != nil {
		return err
	}
	checkDelivery := func(d taskapi.Delivery) error {
		if len(d.AuthorChecks) != 0 && e.Version < 2 {
			return taskapi.ErrInvalid
		}
		return validateAuthorChecks(d, false)
	}
	if e.Delivery != nil {
		if err := checkDelivery(*e.Delivery); err != nil {
			return err
		}
	}
	for _, v := range e.DeliveryVersions {
		if err := checkDelivery(v.Delivery); err != nil {
			return err
		}
	}
	checkBasis := func(b CodeActionBasis, delivery, acceptance, by string) error {
		if e.Version == 1 {
			if b != (CodeActionBasis{}) {
				return taskapi.ErrInvalid
			}
			return nil
		}
		if b.DeliveryID != delivery || b.DeliveryDigest == "" || b.Epoch > e.AcceptanceEpoch || b.AcceptanceID != acceptance {
			return taskapi.ErrInvalid
		}
		found := false
		for _, v := range e.deliveryVersions() {
			if v.ID == delivery && b.DeliveryDigest == DeliveryDigest(e.Assignment.Task, &v.Delivery) {
				found = true
				if b.Kind == "automatic" {
					if err := validateAuthorChecks(v.Delivery, true); err != nil {
						return err
					}
				}
			}
		}
		if !found {
			return taskapi.ErrInvalid
		}
		switch b.Kind {
		case "automatic":
			if b.Actor != "policy" || acceptance != "" || by != "" {
				return taskapi.ErrInvalid
			}
		case "reviewed":
			if e.Version == reviewedExecutionVersion && b.Actor == "service" && by == "" && acceptance != "" {
				return nil
			}
			if b.Actor != "verifier" || acceptance == "" || by == "" {
				return taskapi.ErrInvalid
			}
		default:
			return taskapi.ErrInvalid
		}
		return nil
	}
	for id, f := range e.FinishReceipts {
		if err := checkBasis(f.Basis, f.DeliveryID, f.AcceptanceID, f.By); err != nil {
			return err
		}
		if f.Basis.Actor == "service" && !e.validServiceReceipt(id, f) {
			return taskapi.ErrInvalid
		}
		if f.ResultVerified && e.Version < 2 {
			return taskapi.ErrInvalid
		}
		if f.Basis.Kind == "automatic" && f.Action == taskapi.CloseCompleted {
			c, m := e.CodeCompletion, e.appliedMerge()
			if c == nil || string(c.Request.RequestID) != id || m == nil || m.Receipt.Result == nil || f.Basis.MergeRequestID != m.Request.RequestID || f.Basis.Result != *m.Receipt.Result || f.Done && !f.ResultVerified {
				return taskapi.ErrInvalid
			}
		}
	}
	for _, m := range e.CodeMerges {
		if !m.validCheck(e) {
			return taskapi.ErrInvalid
		}
		if m.Basis.Actor == "service" {
			return taskapi.ErrInvalid
		}
		if err := checkBasis(m.Basis, m.Input.DeliveryID, m.Input.AcceptanceID, m.By); err != nil {
			return err
		}
	}
	for _, t := range e.CodeTransitions {
		if t.Request.Action == taskapi.EnterReview {
			f, ok := e.FinishReceipts[string(t.Request.RequestID)]
			if !ok || t.Basis != f.Basis {
				return taskapi.ErrInvalid
			}
		} else if t.Basis != (CodeActionBasis{}) {
			return taskapi.ErrInvalid
		}
	}
	for _, q := range e.TechnicalRequests {
		if q.AutomaticDeliveryID != "" && (e.Version < 2 || q.AutomaticDeliveryID != q.DeliveryID || q.AcceptanceID != "" || q.QuestionRef != "") {
			return taskapi.ErrInvalid
		}
	}
	if err := e.validateNotices(); err != nil {
		return err
	}
	return executionCapacity(e)
}

// Match immutable references, including superseded handoffs. Current authority
// and freshness are checked separately at admission.
func (e Execution) validServiceReceipt(id string, f FinishReceipt) bool {
	b := f.Basis
	if !codeText(id) || b.Kind != "reviewed" {
		return false
	}
	for _, a := range e.Acceptances {
		if a.ID != b.AcceptanceID {
			continue
		}
		if a.Reviewer == "" || a.Subject == nil || a.Epoch != b.Epoch || a.DeliveryID != b.DeliveryID || a.DeliveryDigest != b.DeliveryDigest {
			return false
		}
		switch f.Action {
		case taskapi.Submit:
			if a.Decision != "ready_for_review" || a.Subject.Stage != codeapi.VerifyAuthor || b.MergeRequestID != "" || b.Result != (codeapi.VersionRef{}) || f.ResultVerified {
				return false
			}
			for _, t := range e.CodeTransitions {
				if string(t.Request.RequestID) == id && t.Request.Action == taskapi.EnterReview && t.Basis == b &&
					t.Assignment == e.Assignment && t.Request.Task == e.Assignment.Task && t.Request.Review != nil &&
					a.Subject.SameSubject(codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: *t.Request.Review, Version: t.Request.Review.Head}) {
					return true
				}
			}
		case taskapi.CloseCompleted:
			c, s := e.CodeCompletion, e.resultSubject()
			return c != nil && c.Assignment == e.Assignment && c.Request.Task == e.Assignment.Task &&
				string(c.Request.RequestID) == id && c.Request.Merge.RequestID == b.MergeRequestID &&
				c.Request.Merge.Result != nil && *c.Request.Merge.Result == b.Result &&
				s != nil && a.Decision == "accepted" && a.Subject.SameSubject(*s) &&
				b.MergeRequestID == s.MergeRequestID && b.Result == s.Version && (!f.Done || f.ResultVerified)
		}
		return false
	}
	return false
}

func (e Execution) validateCodePolicyFormat(d Definition) error {
	if d.ManagedCommit != e.ManagedCommit || (d.Version == CodeDefinitionVersion) != (e.Version == reviewedExecutionVersion) ||
		e.Version >= 2 && (d.CodePolicy == nil || d.Version != LeadFinishDefinitionVersion && d.Version != CodeDefinitionVersion) {
		return taskapi.ErrInvalid
	}
	for _, n := range e.OperationNotices {
		if d.CodePolicy == nil || (n.Source != d.Source && n.Source != d.Lead.RoomIdentity) || n.HumanID != d.CodePolicy.Authorization.HumanID {
			return taskapi.ErrInvalid
		}
	}
	for _, f := range e.FinishReceipts {
		if f.Basis.Actor == "service" {
			if !e.ServiceReviewed(d) {
				return taskapi.ErrInvalid
			}
			for _, a := range e.Acceptances {
				if a.ID == f.AcceptanceID && !a.validCodeReviewer(d, e.Assignment) {
					return taskapi.ErrInvalid
				}
			}
		}
		if f.Basis.Kind == "automatic" && !automaticTask(d, e) {
			return taskapi.ErrInvalid
		}
	}
	for _, m := range e.CodeMerges {
		if m.Basis.Kind == "automatic" && !automaticTask(d, e) {
			return taskapi.ErrInvalid
		}
	}
	for _, q := range e.TechnicalRequests {
		if q.AutomaticDeliveryID != "" && !automaticTask(d, e) {
			return taskapi.ErrInvalid
		}
	}
	return nil
}
