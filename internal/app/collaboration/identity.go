package collaboration

// AssignmentID is immutable throughout a Runner's lifetime. Looking it up must
// never take the state lock while the host's account/lifecycle lock is held.
func (r *Runner) AssignmentID() string { return r.record.Assignment.ID }
