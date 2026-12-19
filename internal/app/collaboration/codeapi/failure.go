package codeapi

// Failure contains only classifications authored by the operation owner. Native
// text, credentials and private responsibility handles must never be retained.
type Failure struct {
	Stage  string `json:"stage"`
	Reason string `json:"reason"`
}

// OperationError preserves a sanitized classification across provider adapters.
// Cause must be a public sentinel, never a native error or stderr.
type OperationError struct {
	Failure
	Cause error
	// The adapter already spent its read retries within this call.
	ReadRetriesExhausted bool
}

func (e *OperationError) Error() string { return e.Stage + ": " + e.Reason }
func (e *OperationError) Unwrap() error { return e.Cause }
