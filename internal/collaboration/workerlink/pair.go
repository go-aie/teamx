package workerlink

import "time"

const PairAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

type BindingState string

const (
	BindingActive  BindingState = "active"
	BindingExpired BindingState = "expired"
	BindingRevoked BindingState = "revoked"
)

// ID identifies the web application, or the device fingerprint for a
// read-only binding check. Both require the device's own key.
type PairRequest struct {
	Action, ID string
	Hello      Hello
}

type PairResult struct {
	ID       string
	Scope    Scope
	Expires  time.Time
	Approved bool
	Code     string       `json:",omitempty"`
	Binding  BindingState `json:",omitempty"`
}
