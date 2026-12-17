package workerlink

import "time"

// Pairing codes are exchanged only in HTTPS request bodies. The random
// request ID identifies the same decision after a lost response.
type PairRequest struct {
	Action, ID, Code string
	Hello            Hello
}

type PairResult struct {
	ID       string
	Scope    Scope
	Expires  time.Time
	Approved bool
}
