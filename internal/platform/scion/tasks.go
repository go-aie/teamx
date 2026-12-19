package scion

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

const MaxTaskLimit = 2000
const TaskQueryTimeout = 15 * time.Second

// TaskClient uses ONLY the host-supplied, account-pinned executor. The host owns
// admission, credentials, output bounds and physical process settlement. This
// client does not spawn, retry, discover scn or fall back to a global account.
type TaskClient struct {
	run   NativeExecute
	query QueryScope
	repo  string
	rest  TaskHTTPExecute
}

// NewTaskClientWithREST explicitly selects official Hub facts and fenced close.
// Claim/heartbeat/Review handoff still use the fixed CLI. There is no automatic
// fallback between transports when either capability is unavailable.
func NewTaskClientWithREST(run NativeExecute, query QueryScope, repo string, rest TaskHTTPExecute) (*TaskClient, error) {
	c, err := NewTaskClient(run, query, repo)
	if err != nil || rest == nil {
		return nil, ErrTaskRequest
	}
	c.rest = rest
	return c, nil
}

func NewTaskClient(run NativeExecute, query QueryScope, repo string) (*TaskClient, error) {
	if run == nil || !validRepository(repo) {
		return nil, ErrTaskRequest
	}
	return &TaskClient{run: run, query: query, repo: repo}, nil
}

// TaskFailure is sanitized. Native diagnostics may contain private lease data.
// Cause is intentionally not retained or exposed through Error/Unwrap.
type TaskFailure struct {
	Kind                                error
	Exit                                int
	TimedOut, Canceled, InvalidResponse bool
}

// TaskExecutionError preserves only verified structured business reasons at
// the account-process boundary, whose failed stdout is otherwise discarded.
func TaskExecutionError(code int, data []byte) error {
	var f struct {
		Schema, Reason string
		Exit           int `json:"exit_code"`
	}
	if json.Unmarshal(data, &f) != nil || f.Schema != "scion.cli.error/v1" || f.Exit != code {
		return nil
	}
	var kind error
	if code == 1 {
		switch f.Reason {
		case "ALREADY_CLAIMED":
			kind = ErrTaskConflict
		case "CLAIM_LOST", "SUBMISSION_LOST":
			kind = ErrTaskOwnershipLost
		}
	}
	if code == 5 && f.Reason == "PERMISSION_DENIED" {
		kind = ErrTaskPermission
	}
	if kind == nil {
		return nil
	}
	return &TaskFailure{Kind: kind, Exit: code}
}

func (e *TaskFailure) Error() string { return e.Kind.Error() }
func (e *TaskFailure) Unwrap() error { return e.Kind }
func (e *TaskFailure) Is(target error) bool {
	return e.TimedOut && target == context.DeadlineExceeded || e.Canceled && target == context.Canceled || e.InvalidResponse && target == ErrTaskResponse
}

func (c *TaskClient) execute(ctx context.Context, write bool, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, TaskQueryTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return nil, taskExecutionFailure(ctx, false, ctx.Err())
	}
	args = append([]string{"--json", "--repo", c.repo, "issue"}, args...)
	b, err := c.run(ctx, c.query, args...)
	for _, kind := range []error{ErrTaskConflict, ErrTaskOwnershipLost, ErrTaskPermission} {
		if errors.Is(err, kind) {
			return nil, &TaskFailure{Kind: kind}
		}
	}
	if len(b) > MaxNotificationOutput {
		return nil, c.badResponse(write)
	}
	var failure struct {
		Schema string `json:"schema"`
		Reason string `json:"reason"`
		Exit   int    `json:"exit_code"`
	}
	if json.Unmarshal(b, &failure) == nil && failure.Schema == "scion.cli.error/v1" {
		kind := ErrTaskUnclassified
		if write {
			kind = ErrTaskUnknown
		} else if failure.Exit == 4 {
			kind = ErrTaskUnavailable
		}
		if failure.Exit == 5 && failure.Reason == "PERMISSION_DENIED" {
			kind = ErrTaskPermission
		}
		// Isolated real Hub probes confirm these structured reasons. Bare gRPC
		// status and diagnostic text are deliberately not classification input.
		if write && failure.Exit == 1 {
			switch failure.Reason {
			case "ALREADY_CLAIMED":
				kind = ErrTaskConflict
			case "CLAIM_LOST", "SUBMISSION_LOST":
				kind = ErrTaskOwnershipLost
			}
		}
		return nil, &TaskFailure{Kind: kind, Exit: failure.Exit}
	}
	if err != nil || ctx.Err() != nil {
		return nil, taskExecutionFailure(ctx, write, err)
	}
	return b, nil
}

// Only a recognized read failure can be retried. A transport failure after
// dispatch never proves that a write was rejected.
func taskExecutionFailure(ctx context.Context, write bool, err error) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	f := &TaskFailure{Kind: ErrTaskUnclassified, TimedOut: errors.Is(err, context.DeadlineExceeded), Canceled: errors.Is(err, context.Canceled), InvalidResponse: errors.Is(err, ErrTaskResponse)}
	switch {
	case write:
		f.Kind = ErrTaskUnknown
	case f.TimedOut || f.Canceled || errors.Is(err, ErrTaskUnavailable):
		f.Kind = ErrTaskUnavailable
	case errors.Is(err, ErrTaskPermission):
		f.Kind = ErrTaskPermission
	case errors.Is(err, ErrTaskRequest):
		f.Kind = ErrTaskRequest
	case f.InvalidResponse:
		f.Kind = ErrTaskResponse
	}
	return f
}

func (c *TaskClient) badResponse(write bool) error {
	if write {
		return &TaskFailure{Kind: ErrTaskUnknown, InvalidResponse: true}
	}
	return ErrTaskResponse
}
func validTaskQuery(root int64, limit int) bool {
	return root > 0 && limit > 0 && limit <= MaxTaskLimit
}

// Descendants includes all native states; hierarchy is not a dependency edge.
// Read the root separately. Truncation is preserved and never implies success.
func (c *TaskClient) Descendants(ctx context.Context, root int64, limit int) (TaskPage, error) {
	return c.list(ctx, root, limit, false)
}
func (c *TaskClient) Ready(ctx context.Context, root int64, limit int) (TaskPage, error) {
	return c.list(ctx, root, limit, true)
}
func (c *TaskClient) list(ctx context.Context, root int64, limit int, ready bool) (TaskPage, error) {
	if !validTaskQuery(root, limit) {
		return TaskPage{}, ErrTaskRequest
	}
	if c.rest != nil {
		return c.restList(ctx, root, limit, ready)
	}
	args := []string{"ls", "--state", "all"}
	if ready {
		args = []string{"ready"}
	}
	args = append(args, "--epic", strconv.FormatInt(root, 10), "--limit", strconv.Itoa(limit))
	b, err := c.execute(ctx, false, args...)
	if err != nil {
		return TaskPage{}, err
	}
	var page struct {
		Schema    string       `json:"schema"`
		Repo      string       `json:"repo"`
		Issues    *[]TaskIssue `json:"issues"`
		Truncated *bool        `json:"truncated"`
	}
	if json.Unmarshal(b, &page) != nil || page.Schema != "scion.cli.issue-list/v1" || page.Repo != c.repo || page.Issues == nil || page.Truncated == nil || len(*page.Issues) > limit {
		return TaskPage{}, ErrTaskResponse
	}
	seen := map[int64]bool{root: true}
	for _, i := range *page.Issues {
		if !i.valid(c.repo) || seen[i.Number] || ready && (i.State != "open" || i.Kind == "epic" || i.Claim != nil || i.Submission != nil) {
			return TaskPage{}, ErrTaskResponse
		}
		seen[i.Number] = true
	}
	return TaskPage{Issues: *page.Issues, Truncated: *page.Truncated}, nil
}
func (c *TaskClient) Read(ctx context.Context, number int64) (TaskIssue, error) {
	if number <= 0 {
		return TaskIssue{}, ErrTaskRequest
	}
	if c.rest != nil {
		return c.restRead(ctx, number)
	}
	b, err := c.execute(ctx, false, "show", strconv.FormatInt(number, 10))
	if err != nil {
		return TaskIssue{}, err
	}
	return c.issue(b, number, false)
}

type TaskOwnership string

const (
	TaskOwned            TaskOwnership = "owned"
	TaskOwnershipUnknown TaskOwnership = "unknown"
	TaskOwnershipLost    TaskOwnership = "lost"
)

type TaskInspection struct {
	Issue     TaskIssue
	Ownership TaskOwnership
}

// Inspect never recovers ownership from an agent display name or shared account.
// Without a previously persisted private lease, a read cannot disambiguate a
// lost acquisition response from a different client's successful acquisition.
// Matching an expired lease also does not prove a former writer has stopped.
func (c *TaskClient) Inspect(ctx context.Context, number int64, known *TaskLease) (TaskInspection, error) {
	if known != nil && (!known.valid(c.repo) || known.Number != number) {
		return TaskInspection{}, ErrTaskRequest
	}
	i, err := c.Read(ctx, number)
	if err != nil {
		return TaskInspection{}, err
	}
	state := TaskOwnershipUnknown
	if known != nil {
		state = TaskOwnershipLost
		if i.Claim != nil && i.Claim.RunID == known.RunID && i.Claim.FencingToken == known.FencingToken || i.Submission != nil && i.Submission.RunID == known.RunID && i.Submission.FencingToken == known.FencingToken {
			state = TaskOwned
		}
	}
	return TaskInspection{Issue: i, Ownership: state}, nil
}
func (c *TaskClient) issue(b []byte, number int64, write bool) (TaskIssue, error) {
	var i TaskIssue
	if json.Unmarshal(b, &i) != nil || !i.valid(c.repo) || i.Number != number {
		return TaskIssue{}, c.badResponse(write)
	}
	return i, nil
}
func (c *TaskClient) Acquire(ctx context.Context, number int64, agent string) (TaskClaim, error) {
	if number <= 0 || !taskText(agent, 256) {
		return TaskClaim{}, ErrTaskRequest
	}
	b, err := c.execute(ctx, true, "claim", strconv.FormatInt(number, 10), "--agent="+agent)
	if err != nil {
		return TaskClaim{}, err
	}
	return c.claim(b, number, true)
}
func (c *TaskClient) claim(b []byte, number int64, withIssue bool) (TaskClaim, error) {
	var claim TaskClaim
	if json.Unmarshal(b, &claim) != nil || claim.Schema != "scion.cli.issue-claim/v1" || !claim.valid(c.repo, number) || withIssue && (claim.Issue == nil || !claim.Issue.valid(c.repo) || claim.Issue.Number != number) {
		return TaskClaim{}, c.badResponse(true)
	}
	return claim, nil
}

// TaskLease is PRIVATE. Only the native adapter/private handle store sees it.
// No method accepts an arbitrary command or changes the selected repository.
type TaskLease struct {
	Repo         string
	Number       int64
	RunID        string
	FencingToken uint64
}

func (c TaskClaim) Lease() TaskLease { return TaskLease{c.Repo, c.Number, c.RunID, c.FencingToken} }
func (s TaskSubmission) Lease() TaskLease {
	return TaskLease{s.Repo, s.Number, s.RunID, s.FencingToken}
}
func (l TaskLease) valid(repo string) bool {
	return l.Repo == repo && l.Number > 0 && l.RunID != "" && taskText(l.RunID, 256) && l.FencingToken > 0
}
func (l TaskLease) args(action string) []string {
	return []string{"claim", action, strconv.FormatInt(l.Number, 10), "--run-id=" + l.RunID, "--fencing-token=" + strconv.FormatUint(l.FencingToken, 10)}
}
func (c *TaskClient) Renew(ctx context.Context, lease TaskLease, checkpoint TaskCheckpoint) (TaskClaim, error) {
	if !lease.valid(c.repo) || !taskStage(checkpoint.Stage) || !taskText(checkpoint.Progress, 8192) || !taskText(checkpoint.Branch, 1024) || !taskText(checkpoint.Commit, 256) || checkpoint.Commit == "HEAD" || (checkpoint.Branch == "") != (checkpoint.Commit == "") {
		return TaskClaim{}, ErrTaskRequest
	}
	args := append(lease.args("heartbeat"), "--stage="+checkpoint.Stage, "--progress="+checkpoint.Progress, "--branch="+checkpoint.Branch, "--commit="+checkpoint.Commit)
	b, err := c.execute(ctx, true, args...)
	if err != nil {
		return TaskClaim{}, err
	}
	claim, err := c.claim(b, lease.Number, false)
	if err == nil && (claim.RunID != lease.RunID || claim.FencingToken != lease.FencingToken) {
		return TaskClaim{}, c.badResponse(true)
	}
	return claim, err
}

type TaskTransition string

const (
	// TaskComplete ends the native run; the returned Issue can remain open.
	// It is not an atomic close or evidence that dependency delivery completed.
	TaskComplete          TaskTransition = "complete"
	TaskRelease           TaskTransition = "release"
	TaskSubmit            TaskTransition = "submit"
	TaskResume            TaskTransition = "resume"
	TaskReleaseSubmission TaskTransition = "release-submission"
	// TaskCloseCompleted closes the task while its current editing claim is
	// checked atomically by Hub. Caller still owns delivery/Review policy.
	TaskCloseCompleted TaskTransition = "close-completed"
)

type TaskTransitionResult struct {
	Issue      *TaskIssue
	Claim      *TaskClaim
	Submission *TaskSubmission
}

func (c *TaskClient) Transition(ctx context.Context, lease TaskLease, action TaskTransition, review int64, reason string) (TaskTransitionResult, error) {
	if !lease.valid(c.repo) || !taskText(reason, 2048) || (action == TaskSubmit) != (review > 0) || review < 0 || reason != "" && action != TaskReleaseSubmission {
		return TaskTransitionResult{}, ErrTaskRequest
	}
	if action == TaskCloseCompleted {
		if c.rest == nil {
			return TaskTransitionResult{}, ErrTaskUnavailable
		}
		i, err := c.restClose(ctx, lease)
		if err != nil {
			return TaskTransitionResult{}, err
		}
		return TaskTransitionResult{Issue: &i}, nil
	}
	switch action {
	case TaskComplete, TaskRelease, TaskSubmit, TaskResume, TaskReleaseSubmission:
	default:
		return TaskTransitionResult{}, ErrTaskRequest
	}
	args := lease.args(string(action))
	if action == TaskSubmit {
		args = append(args, "--review", strconv.FormatInt(review, 10))
	}
	if action == TaskReleaseSubmission {
		args = append(args, "--reason="+reason)
	}
	b, err := c.execute(ctx, true, args...)
	if err != nil {
		return TaskTransitionResult{}, err
	}
	if action == TaskResume {
		claim, err := c.claim(b, lease.Number, true)
		if err != nil {
			return TaskTransitionResult{}, err
		}
		return TaskTransitionResult{Claim: &claim}, nil
	}
	if action == TaskSubmit {
		var s TaskSubmission
		if json.Unmarshal(b, &s) != nil || s.Schema != "scion.cli.issue-submission/v1" || !s.valid(c.repo, lease.Number) || s.Review != review || s.Issue == nil || !s.Issue.valid(c.repo) || s.Issue.Number != lease.Number {
			return TaskTransitionResult{}, c.badResponse(true)
		}
		return TaskTransitionResult{Submission: &s}, nil
	}
	i, err := c.issue(b, lease.Number, true)
	if err != nil {
		return TaskTransitionResult{}, err
	}
	return TaskTransitionResult{Issue: &i}, nil
}
