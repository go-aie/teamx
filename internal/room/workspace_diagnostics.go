package room

import "errors"

// Project only provider-authored verification diagnostics at the Workspace
// adapter boundary. Keep native causes, HTTP identity semantics and settlement.
func workspaceDiagnostic(err error) error {
	var native interface {
		WorkspaceDiagnostic() (string, string, string, string, string)
	}
	if !errors.As(err, &native) {
		return err
	}
	field, message, hint, kind, reason := native.WorkspaceDiagnostic()
	cause := err
	switch {
	case errors.Is(err, ErrIdentity):
		reason, message = "repository_identity_changed", "The selected repository account identity is unavailable or changed."
	case kind == "identity":
		cause = errors.Join(ErrIdentity, err)
	case kind == "conflict":
		cause = errors.Join(ErrConflict, err)
	}
	return &requestDiagnostic{cause: cause, Field: field, Message: message, Hint: hint, Reason: reason}
}
