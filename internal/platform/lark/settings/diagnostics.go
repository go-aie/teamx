package settings

import "time"

type Scan struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Token string `json:"page_token,omitempty"`
	Pages int    `json:"pages"`
}

type SearchMetrics struct {
	Pages         uint64 `json:"pages"`
	Batches       uint64 `json:"batches"`
	Singles       uint64 `json:"singles"`
	Verifications uint64 `json:"verifications"`
	Hits          uint64 `json:"hits"`
	Accepted      uint64 `json:"accepted"`
	Excluded      uint64 `json:"excluded"`
}
type LarkChatDiagnostic struct {
	ID           string    `json:"chat_id"`
	Name         string    `json:"name"`
	Mode         string    `json:"mode"`
	LastCheck    time.Time `json:"last_check,omitzero"`
	Completed    int64     `json:"completed"`
	ErrorCode    string    `json:"error_code,omitempty"`
	RetryAt      time.Time `json:"retry_at,omitzero"`
	Unlisted     bool      `json:"unlisted,omitempty"`
	Scan         *Scan     `json:"scan,omitempty"`
	Relationship string    `json:"relationship"`
}
type LarkDiagnostics struct {
	Search            *LarkSearchDiagnostic `json:"search,omitempty"`
	ExcludedItems     int                   `json:"excluded_items"`
	CLIVersion        string                `json:"cli_version"`
	PrivateScope      string                `json:"private_scope"`
	Baseline          time.Time             `json:"baseline,omitzero"`
	DirectoryLastFull time.Time             `json:"directory_last_full,omitzero"`
	DirectoryPages    int                   `json:"directory_pages"`
	DirectoryScanning bool                  `json:"directory_scanning"`
	FailedChats       int                   `json:"failed_chats"`
	UnlistedChats     int                   `json:"unlisted_chats"`
	GapChats          int                   `json:"gap_chats"`
	RequestIntervalMS int                   `json:"request_interval_ms"`
	DirectoryComplete bool                  `json:"directory_complete"`
	Unchecked         int                   `json:"unchecked"`
	OldestLagSeconds  int64                 `json:"oldest_lag_seconds"`
	Chats             []LarkChatDiagnostic  `json:"chats"`
}

type LarkSearchDiagnostic struct {
	Branches []LarkSearchBranchDiagnostic `json:"branches"`
	Metrics  SearchMetrics                `json:"metrics"`
}

type LarkSearchBranchDiagnostic struct {
	Kind        string    `json:"kind"`
	Completed   int64     `json:"completed"`
	LastSuccess time.Time `json:"last_success,omitzero"`
	RetryAt     time.Time `json:"retry_at,omitzero"`
	ErrorCode   string    `json:"error_code,omitempty"`
	Start       int64     `json:"start,omitempty"`
	End         int64     `json:"end,omitempty"`
	Stage       string    `json:"stage"`
	PageItems   int       `json:"page_items"`
	PageDone    int       `json:"page_done"`
}
