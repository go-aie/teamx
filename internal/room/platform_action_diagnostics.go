package room

import (
	"errors"
)

// Platform action errors are projected at the Room adapter boundary, separately
// from the provider-independent Agent request contract.
func agentActionDiagnostic(err error) error {
	err = toolRuntimeError(err)
	var unavailable *actionAuthorizationUnavailable
	if errors.As(err, &unavailable) {
		return &requestDiagnostic{cause: err, Field: "operation", Message: unavailable.Message, Hint: unavailable.NextAction + ": read platforms skill and inspect this exact member/account; never substitute a recipient or account."}
	}

	var native interface {
		ActionDiagnostic() (string, string, string, string)
	}
	if errors.As(err, &native) {
		field, message, hint, kind := native.ActionDiagnostic()
		if field != "" {
			cause := ErrConflict
			if kind == "identity" {
				cause = ErrIdentity
			}
			return &requestDiagnostic{cause: errors.Join(cause, err), Field: field, Message: message, Hint: hint}
		}
	}

	var d *requestDiagnostic
	if !errors.As(err, &d) {
		return err
	}
	copy := *d
	switch d.Field {
	case "authority.rule_version", "authority.instruction_version":
		copy.Field = "authority.version"
	}
	return &copy
}
