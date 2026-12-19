package scion

import (
	"errors"
	"strings"
)

// Task values are distinct from notification Issue. CLI schemas and official
// proto3 REST envelopes are validated separately before sharing these values.
type TaskIssue struct {
	rest                      bool
	Schema                    string          `json:"schema"`
	Repo                      string          `json:"repo"`
	Number                    int64           `json:"number"`
	Title                     string          `json:"title"`
	Body                      string          `json:"body"`
	Acceptance                string          `json:"acceptance"`
	DesignDoc                 string          `json:"design_doc"`
	State                     string          `json:"state"`
	CloseReason               string          `json:"close_reason"`
	Kind                      string          `json:"kind"`
	ParentRepo                string          `json:"parent_repo"`
	ParentNumber              int64           `json:"parent_number"`
	Created                   int64           `json:"created_at_ms"`
	Updated                   int64           `json:"updated_at_ms"`
	Closed                    int64           `json:"closed_at_ms"`
	ClosedBy                  string          `json:"closed_by"`
	DeferUntil                int64           `json:"defer_until_ms"`
	Relations                 *[]TaskRelation `json:"relations"`
	Claim                     *TaskClaim      `json:"claim"`
	Submission                *TaskSubmission `json:"submission"`
	Progress                  []TaskProgress  `json:"progress"`
	AwaitingIndependentReview bool            `json:"awaiting_independent_review"`
}
type TaskRelation struct {
	Kind        string `json:"kind"`
	Repo        string `json:"repo,omitempty"`
	Number      int64  `json:"number"`
	State       string `json:"state"`
	CloseReason string `json:"close_reason"`
}

// TaskClaim and TaskSubmission are PRIVATE native values. Never serialize
// these structs into a Room, model input, UI projection or public API response.
type TaskClaim struct {
	Schema           string         `json:"schema,omitempty"`
	Repo             string         `json:"repo"`
	Number           int64          `json:"number"`
	RunID            string         `json:"run_id"`
	FencingToken     uint64         `json:"fencing_token"`
	Expires          int64          `json:"lease_expires_at_ms"`
	Claimed          int64          `json:"claimed_at_ms"`
	Heartbeat        int64          `json:"heartbeat_at_ms"`
	Stage            string         `json:"stage"`
	Progress         string         `json:"last_progress"`
	Branch           string         `json:"last_branch"`
	Commit           string         `json:"last_commit"`
	Issue            *TaskIssue     `json:"issue,omitempty"`
	PreviousProgress []TaskProgress `json:"previous_progress,omitempty"`
}

// TaskProgress includes the previous run's private native identifier. Recovery
// projections must copy only the checkpoint content, never this whole value.
type TaskProgress struct {
	RunID     string `json:"run_id"`
	Progress  string `json:"progress"`
	Branch    string `json:"branch"`
	Commit    string `json:"commit"`
	Created   int64  `json:"created_at_ms"`
	AgentID   string `json:"agent_id"`
	AgentName string `json:"agent_name"`
	Stage     string `json:"stage"`
}
type TaskSubmission struct {
	Schema       string     `json:"schema,omitempty"`
	Repo         string     `json:"repo"`
	Number       int64      `json:"number"`
	RunID        string     `json:"run_id"`
	FencingToken uint64     `json:"fencing_token"`
	Review       int64      `json:"review"`
	Revision     int64      `json:"revision"`
	Head         string     `json:"head"`
	Phase        string     `json:"phase"`
	Submitted    int64      `json:"submitted_at_ms"`
	Deadline     int64      `json:"deadline_at_ms"`
	Issue        *TaskIssue `json:"issue,omitempty"`
}
type TaskPage struct {
	Issues    []TaskIssue
	Truncated bool
}
type TaskCheckpoint struct{ Stage, Progress, Branch, Commit string }

var (
	ErrTaskRequest       = errors.New("scion_task_request_invalid")
	ErrTaskResponse      = errors.New("scion_task_response_invalid")
	ErrTaskUnclassified  = errors.New("scion_task_unclassified")
	ErrTaskUnavailable   = errors.New("scion_task_unavailable")
	ErrTaskUnknown       = errors.New("scion_task_outcome_unknown")
	ErrTaskPermission    = errors.New("scion_task_permission_denied")
	ErrTaskConflict      = errors.New("scion_task_claim_conflict")
	ErrTaskOwnershipLost = errors.New("scion_task_claim_ownership_lost")
)

func taskText(s string, max int) bool {
	return len(s) <= max && !strings.ContainsRune(s, 0)
}
func taskStage(s string) bool {
	switch s {
	case "", "plan", "impl", "test", "review", "blocked":
		return true
	}
	return false
}
func (c TaskClaim) valid(repo string, number int64) bool {
	return c.Repo == repo && c.Number == number && c.RunID != "" && taskText(c.RunID, 256) && c.FencingToken > 0 && c.Claimed > 0 && c.Heartbeat >= c.Claimed && c.Expires > c.Heartbeat && taskStage(c.Stage)
}
func (s TaskSubmission) valid(repo string, number int64) bool {
	return s.Repo == repo && s.Number == number && s.RunID != "" && taskText(s.RunID, 256) && s.FencingToken > 0 && s.Review > 0 && s.Revision > 0 && s.Head != "" && s.Phase != "" && s.Submitted > 0 && s.Deadline >= s.Submitted
}
func (i TaskIssue) valid(repo string) bool {
	schemaOK := !i.rest && i.Schema == "scion.cli.issue/v1" || i.rest && i.Schema == ""
	if !schemaOK || i.Repo != repo || i.Number <= 0 || i.Title == "" || (i.State != "open" && i.State != "closed") || i.Created <= 0 || i.Updated < i.Created || i.Relations == nil || i.ParentNumber < 0 || i.ParentRepo != "" && !validRepository(i.ParentRepo) {
		return false
	}
	for _, r := range *i.Relations {
		if r.Kind == "" || r.Number <= 0 || r.Repo != "" && !validRepository(r.Repo) || r.State != "open" && r.State != "closed" {
			return false
		}
	}
	return (i.Claim == nil || i.Claim.valid(repo, i.Number)) && (i.Submission == nil || i.Submission.valid(repo, i.Number))
}
