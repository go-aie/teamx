package codeapi

// ClosureGates records the two independently proven closure requirements of
// the first workflow. Values come from the selected adapters' verified native
// contracts/configuration, never user authorization, CLI version or fixtures.
// This is not a capability registry or proof of preparation/publication/etc.
// P2 launch integration must check all other fixed workflow requirements too.
type ClosureGates struct {
	TargetProtection   bool
	SafeTaskCompletion bool
}

type ClosureBlocker string

const (
	MissingTargetProtection   ClosureBlocker = "target_protection_unsupported"
	MissingSafeTaskCompletion ClosureBlocker = "safe_task_completion_unsupported"
)

// ClosureUnsupported preserves both missing gates for read-only planning and
// launch feedback. It is a known preflight refusal, not an unknown remote write.
type ClosureUnsupported struct{ Missing []ClosureBlocker }

func (e *ClosureUnsupported) Error() string {
	message := ErrUnsupported.Error() + ": "
	for i, missing := range e.Missing {
		if i != 0 {
			message += ", "
		}
		message += string(missing)
	}
	return message
}

func (e *ClosureUnsupported) Unwrap() error { return ErrUnsupported }

// Check must succeed before creating members, claiming tasks or writing launch
// branches. Plan may report this error without writing. A missing gate never
// selects another account/source or a partial daily workflow. This pure check
// is frozen here; production composition/admission is connected in P2.
func (g ClosureGates) Check() error {
	var missing []ClosureBlocker
	if !g.TargetProtection {
		missing = append(missing, MissingTargetProtection)
	}
	if !g.SafeTaskCompletion {
		missing = append(missing, MissingSafeTaskCompletion)
	}
	if len(missing) != 0 {
		return &ClosureUnsupported{Missing: missing}
	}
	return nil
}
