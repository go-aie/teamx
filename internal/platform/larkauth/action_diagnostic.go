package larkauth

// ActionDiagnostic projects only known native failure categories. Remote bodies
// and credentials never enter Agent feedback.
func (e *Error) ActionDiagnostic() (field, message, hint, kind string) {
	switch e.Code {
	case "identity_mismatch", "account_pinning_unavailable":
		return "target_ref", e.Code, "revalidate_account: use platforms skill to verify the same bound account; never switch accounts or guess a replacement target.", "identity"
	case "permission_denied":
		return "operation", "The current account cannot verify or send to this target.", "Inspect this account's capability reason/next_action with platforms skill; repair only the requested member/account.", "conflict"
	}
	return
}
