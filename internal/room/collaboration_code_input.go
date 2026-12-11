package room

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

// Only the Agent request boundary accepts compact shapes. Operator requests and
// persisted business records keep their original complete types.
type collaborationExecutionWire collaborationExecutionRequest
type collaborationCodeWire struct {
	collaborationExecutionWire
	Publish    json.RawMessage `json:"publish,omitempty"`
	Delivery   json.RawMessage `json:"delivery,omitempty"`
	Acceptance json.RawMessage `json:"acceptance,omitempty"`
}

func (r *collaborationExecutionRequest) UnmarshalJSON(data []byte) error {
	var wire collaborationCodeWire
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&wire); err != nil {
		return err
	}
	next := collaborationExecutionRequest(wire.collaborationExecutionWire)
	if err := next.decodeCodeInputs(wire.Publish, wire.Delivery); err != nil {
		return err
	}
	if err := next.decodeAcceptanceInput(wire.Acceptance); err != nil {
		return err
	}
	*r = next
	return nil
}

func (r collaborationExecutionRequest) MarshalJSON() ([]byte, error) {
	wire := collaborationCodeWire{collaborationExecutionWire: collaborationExecutionWire(r)}
	var err error
	if r.Publish != nil && r.PublishCommit != nil {
		return nil, collaborationCodeInputError("publish.expected_head", "mixed_code_input", "Use one compact or complete input, never both.")
	}
	if r.Delivery != nil && r.DeliveryReferences != nil {
		return nil, collaborationCodeInputError("delivery", "mixed_code_input", "Use one compact or complete input, never both.")
	}
	if r.PublishCommit != nil {
		wire.Publish, err = json.Marshal(struct {
			ExpectedHead string `json:"expected_head"`
		}{*r.PublishCommit})
	} else if r.Publish != nil {
		wire.Publish, err = json.Marshal(r.Publish)
	}
	if err != nil {
		return nil, err
	}
	if r.DeliveryReferences != nil {
		wire.Delivery, err = json.Marshal(r.DeliveryReferences)
	} else if r.Delivery != nil {
		wire.Delivery, err = json.Marshal(r.Delivery)
	}
	if err != nil {
		return nil, err
	}
	wire.Acceptance, err = r.marshalAcceptanceInput()
	if err != nil {
		return nil, err
	}
	return json.Marshal(wire)
}

func collaborationCodeInputError(field, reason, message string) error {
	return &requestDiagnostic{cause: ErrRequest, Field: field, Reason: reason, Outcome: "not_applied", Message: message,
		Hint: `Read collaboration publish --help or delivery --help. Publish uses {"publish":{"expected_head":"FULL_COMMIT"}}; code delivery uses publication_id, review_request_id, commit and actual author evidence. Keep the original ID/body/revision on retry.`}
}

func codeInputFields(data json.RawMessage) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	for name, value := range fields {
		fields[strings.ToLower(name)] = value
	}
	return fields, nil
}

func decodeCodeInput(data json.RawMessage, target any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(target)
}

func (r *collaborationExecutionRequest) decodeCodeInputs(publish, delivery json.RawMessage) error {
	if len(publish) != 0 && string(publish) != "null" {
		fields, err := codeInputFields(publish)
		if err != nil {
			return err
		}
		if head := bytes.TrimSpace(fields["expected_head"]); len(head) > 0 && head[0] == '"' {
			var input struct {
				ExpectedHead string `json:"expected_head"`
			}
			if err := decodeCodeInput(publish, &input); err != nil {
				return collaborationCodeInputError("publish.expected_head", "invalid_publish_input", "Use expected_head alone with the complete authored commit.")
			}
			if strings.TrimSpace(input.ExpectedHead) != input.ExpectedHead || input.ExpectedHead == "" || input.ExpectedHead == "HEAD" {
				return collaborationCodeInputError("publish.expected_head", "invalid_publish_input", "Supply the complete authored commit, never HEAD, a branch or a tag.")
			}
			r.PublishCommit = &input.ExpectedHead
		} else {
			if err := decodeCodeInput(publish, &r.Publish); err != nil {
				return err
			}
		}
	}
	if len(delivery) != 0 && string(delivery) != "null" {
		fields, err := codeInputFields(delivery)
		if err != nil {
			return err
		}
		if _, compact := fields["review_request_id"]; compact {
			for _, legacy := range []string{"base", "branch", "dependencies", "review_id", "review_snapshot"} {
				if _, mixed := fields[legacy]; mixed {
					return collaborationCodeInputError("delivery."+legacy, "mixed_delivery_input", "Use review_request_id without complete delivery fields, including empty or null values.")
				}
			}
			var input collaboration.DeliveryReferences
			if err := decodeCodeInput(delivery, &input); err != nil {
				return err
			}
			for _, field := range []struct{ name, value string }{{"publication_id", input.PublicationID}, {"review_request_id", input.ReviewRequestID}, {"commit", input.Commit}} {
				if field.value == "" || strings.TrimSpace(field.value) != field.value {
					return collaborationCodeInputError("delivery."+field.name, "invalid_delivery_reference", "Supply exact saved publication and Review operation IDs and the complete actual commit.")
				}
			}
			r.DeliveryReferences = &input
		} else {
			if err := decodeCodeInput(delivery, &r.Delivery); err != nil {
				return err
			}
		}
	}
	return nil
}
