package scion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/go-aie/teamx/internal/platform"
)

type TaskHTTPResponse struct {
	Status int
	Data   []byte
}

// TaskHTTPExecute is service-private and bound to one admitted account Call.
// It is not an HTTP tool or a caller-selected destination.
type TaskHTTPExecute func(context.Context, string, string, url.Values, []byte) (TaskHTTPResponse, error)

func taskAPIPath(repo string) string {
	parts := strings.Split(repo, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
		if p == "-" {
			parts[i] = "%2D"
		}
	}
	return "/api/v1/repos/" + strings.Join(parts, "/") + "/-/issues"
}

// TaskHTTPFromPrepared consumes only the already verified private snapshot.
// Callers must use it within the preparation callback, before private cleanup.
func TaskHTTPFromPrepared(origin, repo string, values map[string]string, transport http.RoundTripper) (TaskHTTPExecute, error) {
	if !validRepository(repo) {
		return nil, ErrTaskRequest
	}
	secret, err := preparedScionCredential(origin, values)
	if err != nil {
		return nil, err
	}
	return taskHTTPForCredential(origin, repo, secret, transport), nil
}

func preparedScionCredential(origin string, values map[string]string) (string, error) {
	if !validInstance(origin) || values["instance"] != origin {
		return "", ErrTaskRequest
	}
	f, err := os.Open(values["credentials_file"])
	if err != nil {
		return "", ErrTaskPermission
	}
	b, readErr := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	closeErr := f.Close()
	var credentials map[string]string
	if readErr != nil || closeErr != nil || len(b) > 1<<20 || json.Unmarshal(b, &credentials) != nil || !platform.ValidCredential(credentials[origin]) {
		return "", ErrTaskPermission
	}
	return credentials[origin], nil
}

func taskHTTPForCredential(origin, repo, secret string, transport http.RoundTripper) TaskHTTPExecute {
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	base := taskAPIPath(repo)
	return func(ctx context.Context, method, path string, q url.Values, body []byte) (TaskHTTPResponse, error) {
		// Only these three native operations can cross the prepared boundary.
		if !validTaskHTTP(method, path, base, q, body) {
			return TaskHTTPResponse{}, ErrTaskRequest
		}
		if ctx.Err() != nil {
			return TaskHTTPResponse{}, ctx.Err()
		}
		target := origin + path
		if len(q) > 0 {
			target += "?" + q.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
		if err != nil {
			return TaskHTTPResponse{}, ErrTaskRequest
		}
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Accept", "application/json")
		if method == http.MethodPatch {
			req.Header.Set("Content-Type", "application/json")
		}
		response, err := client.Do(req)
		if err != nil {
			return TaskHTTPResponse{}, taskTransportError(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(io.LimitReader(response.Body, MaxNotificationOutput+1))
		if err != nil {
			return TaskHTTPResponse{}, taskTransportError(err)
		}
		if len(data) > MaxNotificationOutput {
			return TaskHTTPResponse{}, ErrTaskResponse
		}
		return TaskHTTPResponse{Status: response.StatusCode, Data: data}, nil
	}
}

// Do not retain a URL, response text or credential in a transport failure.
func taskTransportError(err error) error {
	var network net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return context.DeadlineExceeded
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ECONNREFUSED):
		return ErrTaskUnavailable
	default:
		return ErrTaskUnclassified
	}
}

type taskCloseBody struct {
	State        string `json:"state"`
	CloseReason  string `json:"closeReason"`
	RunID        string `json:"runId"`
	FencingToken string `json:"fencingToken"`
}

func validTaskHTTP(method, path, base string, q url.Values, body []byte) bool {
	if method == http.MethodGet && path == base && len(body) == 0 {
		if len(q) < 3 || len(q) > 6 || len(q["state"]) != 1 || (q.Get("state") != "all" && !(q.Get("state") == "open" && q.Get("readyOnly") == "true")) || !canonicalPositive(q.Get("epicNumber")) || !canonicalPositive(q.Get("pageSize")) {
			return false
		}
		n, _ := strconv.Atoi(q.Get("pageSize"))
		if n > taskRESTPageSize {
			return false
		}
		for k, v := range q {
			if len(v) != 1 {
				return false
			}
			switch k {
			case "state", "epicNumber", "pageSize":
			case "readyOnly":
				if v[0] != "true" {
					return false
				}
			case "sort":
				if v[0] != "ready" || q.Get("readyOnly") != "true" {
					return false
				}
			case "pageToken":
				if v[0] == "" || !taskText(v[0], 4096) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if !strings.HasPrefix(path, base+"/") || !canonicalPositive(strings.TrimPrefix(path, base+"/")) || len(q) != 0 {
		return false
	}
	if method == http.MethodGet {
		return len(body) == 0
	}
	if method != http.MethodPatch || len(body) > 2048 {
		return false
	}
	var close taskCloseBody
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	return d.Decode(&close) == nil && d.Decode(new(any)) == io.EOF && close.State == "ISSUE_STATE_CLOSED" && close.CloseReason == "completed" && close.RunID != "" && taskText(close.RunID, 256) && canonicalUint(close.FencingToken)
}
func canonicalPositive(s string) bool {
	n, e := strconv.ParseInt(s, 10, 64)
	return e == nil && n > 0 && strconv.FormatInt(n, 10) == s
}
func canonicalUint(s string) bool {
	n, e := strconv.ParseUint(s, 10, 64)
	return e == nil && n > 0 && strconv.FormatUint(n, 10) == s
}

// REST uses proto3 JSON: 64-bit integers are strings, zero values may be
// absent, and enum names are explicit. Never reinterpret absent state as open.
type taskProtoInt int64

func (n *taskProtoInt) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		return ErrTaskResponse
	}
	v, e := strconv.ParseInt(s, 10, 64)
	if e != nil || strconv.FormatInt(v, 10) != s {
		return ErrTaskResponse
	}
	*n = taskProtoInt(v)
	return nil
}

type taskProtoUint uint64

func (n *taskProtoUint) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		return ErrTaskResponse
	}
	v, e := strconv.ParseUint(s, 10, 64)
	if e != nil || strconv.FormatUint(v, 10) != s {
		return ErrTaskResponse
	}
	*n = taskProtoUint(v)
	return nil
}

type taskRESTIssue struct {
	Repo                    string
	Number                  taskProtoInt
	Title, Body, Acceptance string
	DesignDoc               string `json:"designDoc"`
	State                   string
	CloseReason             string `json:"closeReason"`
	Kind                    string
	ParentRepo              string       `json:"parentRepo"`
	ParentNumber            taskProtoInt `json:"parentNumber"`
	Created                 taskProtoInt `json:"createdAtMs"`
	Updated                 taskProtoInt `json:"updatedAtMs"`
	Closed                  taskProtoInt `json:"closedAtMs"`
	ClosedBy                string       `json:"closedBy"`
	DeferUntil              taskProtoInt `json:"deferUntilMs"`
	Relations               []struct {
		Kind, Repo  string
		Number      taskProtoInt
		State       string
		CloseReason string `json:"closeReason"`
	}
	Claim                     *taskRESTClaim
	Submission                *taskRESTSubmission
	AwaitingIndependentReview bool `json:"awaitingIndependentReview"`
}
type taskRESTClaim struct {
	Repo         string
	Number       taskProtoInt
	RunID        string        `json:"runId"`
	FencingToken taskProtoUint `json:"fencingToken"`
	Expires      taskProtoInt  `json:"leaseExpiresAtMs"`
	Claimed      taskProtoInt  `json:"claimedAtMs"`
	Heartbeat    taskProtoInt  `json:"heartbeatAtMs"`
	Stage        string
	Progress     string `json:"lastProgress"`
	Branch       string `json:"lastBranch"`
	Commit       string `json:"lastCommit"`
}
type taskRESTSubmission struct {
	Repo         string
	Number       taskProtoInt
	RunID        string        `json:"runId"`
	FencingToken taskProtoUint `json:"fencingToken"`
	Review       taskProtoInt
	Revision     taskProtoInt
	Head, Phase  string
	Submitted    taskProtoInt `json:"submittedAtMs"`
	Deadline     taskProtoInt `json:"deadlineAtMs"`
}

func taskRESTState(s string) string {
	switch s {
	case "ISSUE_STATE_OPEN":
		return "open"
	case "ISSUE_STATE_CLOSED":
		return "closed"
	}
	return ""
}
func (r taskRESTIssue) issue(repo string) (TaskIssue, error) {
	i := TaskIssue{rest: true, Repo: r.Repo, Number: int64(r.Number), Title: r.Title, Body: r.Body, Acceptance: r.Acceptance, DesignDoc: r.DesignDoc, State: taskRESTState(r.State), CloseReason: r.CloseReason, Kind: r.Kind, ParentRepo: r.ParentRepo, ParentNumber: int64(r.ParentNumber), Created: int64(r.Created), Updated: int64(r.Updated), Closed: int64(r.Closed), ClosedBy: r.ClosedBy, DeferUntil: int64(r.DeferUntil), AwaitingIndependentReview: r.AwaitingIndependentReview}
	relations := make([]TaskRelation, 0, len(r.Relations))
	seen := map[string]bool{}
	for _, edge := range r.Relations {
		if !validRepository(edge.Repo) {
			return TaskIssue{}, ErrTaskResponse
		}
		key := edge.Kind + "\x00" + edge.Repo + "\x00" + strconv.FormatInt(int64(edge.Number), 10)
		if seen[key] {
			return TaskIssue{}, ErrTaskResponse
		}
		seen[key] = true
		relations = append(relations, TaskRelation{Kind: edge.Kind, Repo: edge.Repo, Number: int64(edge.Number), State: taskRESTState(edge.State), CloseReason: edge.CloseReason})
	}
	i.Relations = &relations
	if c := r.Claim; c != nil {
		i.Claim = &TaskClaim{Repo: c.Repo, Number: int64(c.Number), RunID: c.RunID, FencingToken: uint64(c.FencingToken), Expires: int64(c.Expires), Claimed: int64(c.Claimed), Heartbeat: int64(c.Heartbeat), Stage: c.Stage, Progress: c.Progress, Branch: c.Branch, Commit: c.Commit}
	}
	if s := r.Submission; s != nil {
		i.Submission = &TaskSubmission{Repo: s.Repo, Number: int64(s.Number), RunID: s.RunID, FencingToken: uint64(s.FencingToken), Review: int64(s.Review), Revision: int64(s.Revision), Head: s.Head, Phase: s.Phase, Submitted: int64(s.Submitted), Deadline: int64(s.Deadline)}
	}
	if !i.valid(repo) {
		return TaskIssue{}, ErrTaskResponse
	}
	return i, nil
}

func decodeTaskREST(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return ErrTaskResponse
	}
	return nil
}
func (c *TaskClient) restExecute(ctx context.Context, write bool, method, path string, q url.Values, body []byte) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, taskExecutionFailure(ctx, false, ctx.Err())
	}
	r, err := c.rest(ctx, method, path, q, body)
	if err != nil || ctx.Err() != nil {
		return nil, taskExecutionFailure(ctx, write, err)
	}
	if len(r.Data) > MaxNotificationOutput {
		return nil, c.badResponse(write)
	}
	if r.Status == http.StatusOK {
		return r.Data, nil
	}
	var failure struct{ Error struct{ Code, Reason string } }
	if decodeTaskREST(r.Data, &failure) == nil {
		if r.Status == 403 && failure.Error.Code == "PERMISSION_DENIED" {
			return nil, ErrTaskPermission
		}
		if write && r.Status == 409 && failure.Error.Code == "ABORTED" {
			switch failure.Error.Reason {
			case "CLAIM_LOST":
				return nil, ErrTaskOwnershipLost
			case "ALREADY_CLAIMED":
				return nil, ErrTaskConflict
			}
		}
	}
	if write {
		return nil, ErrTaskUnknown
	}
	switch r.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, ErrTaskPermission
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return nil, taskExecutionFailure(ctx, false, context.DeadlineExceeded)
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable:
		return nil, ErrTaskUnavailable
	default:
		return nil, ErrTaskUnclassified
	}
}
func (c *TaskClient) restRead(ctx context.Context, n int64) (TaskIssue, error) {
	ctx, cancel := context.WithTimeout(ctx, TaskQueryTimeout)
	defer cancel()
	b, err := c.restExecute(ctx, false, http.MethodGet, taskAPIPath(c.repo)+"/"+strconv.FormatInt(n, 10), nil, nil)
	if err != nil {
		return TaskIssue{}, err
	}
	return c.restIssue(b, n, false)
}
func (c *TaskClient) restIssue(b []byte, n int64, write bool) (TaskIssue, error) {
	var response struct {
		Issue *taskRESTIssue
		Error json.RawMessage
	}
	if decodeTaskREST(b, &response) != nil || response.Issue == nil || len(response.Error) > 0 {
		return TaskIssue{}, c.badResponse(write)
	}
	i, err := response.Issue.issue(c.repo)
	if err != nil || i.Number != n {
		return TaskIssue{}, c.badResponse(write)
	}
	return i, nil
}

const taskRESTPageSize = 100

func (c *TaskClient) restList(ctx context.Context, root int64, limit int, ready bool) (TaskPage, error) {
	ctx, cancel := context.WithTimeout(ctx, TaskQueryTimeout)
	defer cancel()
	result := TaskPage{}
	token := ""
	tokens := map[string]bool{}
	seen := map[int64]bool{root: true}
	total := int64(-1)
	bytesRead := 0
	for pages := 0; pages < MaxTaskLimit; pages++ {
		size := min(taskRESTPageSize, limit-len(result.Issues))
		q := url.Values{"state": {"all"}, "epicNumber": {strconv.FormatInt(root, 10)}, "pageSize": {strconv.Itoa(size)}}
		if token != "" {
			q.Set("pageToken", token)
		}
		if ready {
			q.Set("readyOnly", "true")
			q.Set("state", "open")
			q.Set("sort", "ready")
		}
		b, err := c.restExecute(ctx, false, http.MethodGet, taskAPIPath(c.repo), q, nil)
		if err != nil {
			return TaskPage{}, err
		}
		bytesRead += len(b)
		if bytesRead > MaxNotificationOutput {
			return TaskPage{}, ErrTaskResponse
		}
		var page struct {
			Issues []taskRESTIssue
			Next   string       `json:"nextPageToken"`
			Total  taskProtoInt `json:"totalCount"`
			Error  json.RawMessage
		}
		if decodeTaskREST(b, &page) != nil || len(page.Error) > 0 || page.Total < 0 || len(page.Issues) > size || !taskText(page.Next, 4096) {
			return TaskPage{}, ErrTaskResponse
		}
		if total < 0 {
			total = int64(page.Total)
		} else if total != int64(page.Total) {
			return TaskPage{}, ErrTaskResponse
		}
		for _, r := range page.Issues {
			i, e := r.issue(c.repo)
			if e != nil || seen[i.Number] || ready && (i.State != "open" || i.Kind == "epic" || i.Claim != nil || i.Submission != nil) {
				return TaskPage{}, ErrTaskResponse
			}
			seen[i.Number] = true
			result.Issues = append(result.Issues, i)
		}
		if int64(len(result.Issues)) > total {
			return TaskPage{}, ErrTaskResponse
		}
		if page.Next == "" || len(result.Issues) == limit {
			result.Truncated = page.Next != "" || int64(len(result.Issues)) < total
			return result, nil
		}
		if len(page.Issues) == 0 || tokens[page.Next] {
			return TaskPage{}, ErrTaskResponse
		}
		tokens[page.Next] = true
		token = page.Next
	}
	return TaskPage{}, ErrTaskResponse
}
func (c *TaskClient) restClose(ctx context.Context, lease TaskLease) (TaskIssue, error) {
	ctx, cancel := context.WithTimeout(ctx, TaskQueryTimeout)
	defer cancel()
	body, _ := json.Marshal(taskCloseBody{State: "ISSUE_STATE_CLOSED", CloseReason: "completed", RunID: lease.RunID, FencingToken: strconv.FormatUint(lease.FencingToken, 10)})
	b, err := c.restExecute(ctx, true, http.MethodPatch, taskAPIPath(c.repo)+"/"+strconv.FormatInt(lease.Number, 10), nil, body)
	if err != nil {
		return TaskIssue{}, err
	}
	i, err := c.restIssue(b, lease.Number, true)
	if err != nil {
		return TaskIssue{}, err
	}
	if i.State != "closed" || i.CloseReason != "completed" || i.Claim != nil || i.Submission != nil {
		return TaskIssue{}, ErrTaskUnknown
	}
	return i, nil
}
