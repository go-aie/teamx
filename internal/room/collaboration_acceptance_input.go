package room

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func acceptanceInputError(field, reason, message string) error {
	return &requestDiagnostic{cause: ErrRequest, Field: field, Reason: reason, Outcome: "not_applied", Message: message,
		Hint: "Read collaboration acceptance --help. Use explicit author/pr_request_id/commit or merge_result/merge_request_id/commit; target_input=true author checks require the complete actual subject.snapshot/version. Preserve the original ID/body/revision on retry."}
}

func (r *collaborationExecutionRequest) decodeAcceptanceInput(data json.RawMessage) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	var wire struct {
		collaboration.AcceptanceInput
		Subject json.RawMessage `json:"subject,omitempty"`
	}
	if err := decodeCodeInput(data, &wire); err != nil {
		return err
	}
	if len(wire.Subject) == 0 || string(wire.Subject) == "null" {
		r.Acceptance = &wire.AcceptanceInput
		return nil
	}
	subject, err := normalizePRField(wire.Subject, "pr_request_id", "review_request_id")
	if err != nil {
		return err
	}
	wire.Subject = subject
	fields, err := codeInputFields(wire.Subject)
	if err != nil {
		return err
	}
	_, commit := fields["commit"]
	_, review := fields["review_request_id"]
	_, merge := fields["merge_request_id"]
	_, snapshot := fields["snapshot"]
	_, version := fields["version"]
	if snapshot && !commit && !review {
		normalized, err := normalizePRField(fields["snapshot"], "pr", "review")
		if err != nil {
			return err
		}
		if !bytes.Equal(normalized, fields["snapshot"]) {
			fields["snapshot"] = normalized
			wire.Subject, err = json.Marshal(fields)
			if err != nil {
				return err
			}
		}
	}
	if commit || review || merge && !snapshot && !version {
		if snapshot || version {
			return acceptanceInputError("acceptance.subject", "mixed_acceptance_input", "Compact and complete subject fields cannot be combined, even with null or empty values.")
		}
		var ref collaboration.AcceptanceReference
		if err := decodeCodeInput(wire.Subject, &ref); err != nil {
			return err
		}
		if ref.Stage == "author" && (!review || merge) || ref.Stage == "merge_result" && (!merge || review) || ref.Stage != "author" && ref.Stage != "merge_result" {
			return acceptanceInputError("acceptance.subject.stage", "invalid_acceptance_reference", "Explicit stage must be author with pr_request_id, or merge_result with merge_request_id.")
		}
		for _, value := range []string{ref.Commit, ref.ReviewRequestID + ref.MergeRequestID} {
			if value == "" || strings.TrimSpace(value) != value || value == "HEAD" {
				return acceptanceInputError("acceptance.subject", "invalid_acceptance_reference", "Supply an exact saved operation ID and the actual complete checked commit, never HEAD.")
			}
		}
		if ref.Stage == "author" {
			for _, c := range wire.Checks {
				if c.TargetInput {
					return acceptanceInputError("acceptance.checks.target_input", "acceptance_target_input_requires_subject", "target_input=true requires the complete subject.snapshot/version actually checked; a PR request ID cannot identify its target input.")
				}
			}
		}
		r.AcceptanceReference = &ref
	} else if err := decodeCodeInput(wire.Subject, &wire.AcceptanceInput.Subject); err != nil {
		return err
	}
	r.Acceptance = &wire.AcceptanceInput
	return nil
}

func (r collaborationExecutionRequest) marshalAcceptanceInput() (json.RawMessage, error) {
	if r.AcceptanceReference == nil {
		if r.Acceptance == nil {
			return nil, nil
		}
		return json.Marshal(r.Acceptance)
	}
	if r.Acceptance == nil || r.Acceptance.Subject != nil {
		return nil, acceptanceInputError("acceptance.subject", "mixed_acceptance_input", "Use one compact or complete subject, never both.")
	}
	return json.Marshal(struct {
		*collaboration.AcceptanceInput
		Subject *collaboration.AcceptanceReference `json:"subject"`
	}{r.Acceptance, r.AcceptanceReference})
}
