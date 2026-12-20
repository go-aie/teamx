package scion

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/platform/scion"
	scionsettings "github.com/go-aie/teamx/internal/platform/scion/settings"
	"github.com/go-aie/teamx/internal/workspace"
	workspacescion "github.com/go-aie/teamx/internal/workspace/scion"
)

// TaskFacts is the typed application adapter. The selected task-source
// contribution binds its executor through the existing account/Call lifecycle.
// Selecting Scion alone does not construct it or start collaboration.
type TaskFacts struct {
	native         *scion.TaskClient
	instance, repo string
}

var _ taskapi.TaskFacts = (*TaskFacts)(nil)

func NewTaskFacts(repo string, execute scion.NativeExecute, query scion.QueryScope, rest scion.TaskHTTPExecute) (*TaskFacts, error) {
	instance := query.Binding.Account.Instance
	if query.Binding.Account.Provider != "scion" || !scionsettings.ValidInstance(instance) {
		return nil, taskapi.ErrInvalid
	}
	client, err := scion.NewTaskClientWithREST(execute, query, repo, rest)
	if err != nil {
		return nil, taskapi.ErrInvalid
	}
	return &TaskFacts{native: client, instance: instance, repo: repo}, nil
}
func taskNumber(ref taskapi.TaskRef) (int64, error) {
	n, err := strconv.ParseInt(ref.NativeID, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != ref.NativeID {
		return 0, taskapi.ErrInvalid
	}
	return n, nil
}
func (a *TaskFacts) number(ref taskapi.TaskRef) (int64, error) {
	if ref.Provider != "scion" || ref.Instance != a.instance || ref.Scope != a.repo {
		return 0, taskapi.ErrInvalid
	}
	return taskNumber(ref)
}
func (a *TaskFacts) ref(repo string, n int64) taskapi.TaskRef {
	return taskapi.TaskRef{Provider: "scion", Instance: a.instance, Scope: repo, NativeID: strconv.FormatInt(n, 10)}
}
func taskState(state, reason string) taskapi.State {
	if state == "open" {
		return taskapi.Open
	}
	switch reason {
	case "completed":
		return taskapi.Completed
	case "not_planned":
		return taskapi.NotPlanned
	}
	return taskapi.ClosedUnknown
}
func (a *TaskFacts) fact(i scion.TaskIssue) taskapi.Task {
	t := taskapi.Task{Ref: a.ref(i.Repo, i.Number), Title: i.Title, Body: i.Body, Kind: i.Kind, State: taskState(i.State, i.CloseReason), NativeState: i.State, CloseReason: i.CloseReason, UpdatedAt: time.UnixMilli(i.Updated), Claimed: i.Claim != nil, AwaitingIndependentReview: i.AwaitingIndependentReview}
	t.Acceptance, t.DesignDoc = i.Acceptance, i.DesignDoc
	if c := i.Claim; c != nil {
		t.Checkpoint = &taskapi.Checkpoint{Stage: c.Stage, Progress: c.Progress, Branch: c.Branch, Commit: c.Commit}
	}
	if i.ParentNumber > 0 {
		repo := i.ParentRepo
		if repo == "" {
			repo = i.Repo
		}
		ref := a.ref(repo, i.ParentNumber)
		t.Parent = &ref
	}
	for _, r := range *i.Relations {
		relation := taskapi.Relation{Kind: r.Kind, State: taskState(r.State, r.CloseReason)}
		if r.Repo != "" {
			ref := a.ref(r.Repo, r.Number)
			relation.Target = &ref
		} else {
			relation.UnresolvedTargetID = strconv.FormatInt(r.Number, 10)
		}
		t.Relations = append(t.Relations, relation)
	}
	if i.Submission != nil {
		s := i.Submission
		t.Handoff = &taskapi.Handoff{ReviewID: strconv.FormatInt(s.Review, 10), Revision: s.Revision, Head: s.Head, Phase: s.Phase}
	}
	return t
}
func taskError(err error) error {
	var kind error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, scion.ErrTaskRequest):
		kind = taskapi.ErrInvalid
	case errors.Is(err, scion.ErrTaskUnknown):
		kind = taskapi.ErrOutcomeUnknown
	case errors.Is(err, scion.ErrTaskConflict):
		kind = taskapi.ErrConflict
	case errors.Is(err, scion.ErrTaskOwnershipLost):
		kind = taskapi.ErrOwnershipLost
	case errors.Is(err, scion.ErrTaskPermission):
		kind = taskapi.ErrPermissionDenied
	case errors.Is(err, scion.ErrTaskResponse):
		return taskapi.ErrInvalidResponse
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, scion.ErrTaskUnavailable):
		kind = taskapi.ErrUnavailable
	default:
		return codeExecutionFailure("task_read", err)
	}
	// Preserve only known classifications, never native text/private handles.
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errors.Join(kind, context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return errors.Join(kind, context.Canceled)
	case errors.Is(err, scion.ErrTaskResponse):
		return errors.Join(kind, taskapi.ErrInvalidResponse)
	}
	return kind
}

func scopeReadResult(ctx context.Context, operation string, started time.Time, err error) error {
	codetiming.Record(ctx, "read", operation, started, err)
	if err != nil {
		// Log only the sanitized classification, never native output or task IDs.
		err = taskError(err)
		slog.WarnContext(ctx, "Scion scope read failed", "operation", operation, "failure", err.Error(), "elapsed", time.Since(started))
	}
	return err
}

type taskReadVerificationKey struct{}

// Only the REST reads of one observation share identity evidence. Each GET
// still goes through WithPrepared for account admission and a fresh snapshot.
func taskReadCall(ctx context.Context) context.Context {
	return context.WithValue(ctx, taskReadVerificationKey{}, &operationVerification{})
}

func (a *TaskFacts) ReadScope(ctx context.Context, s taskapi.Scope) (taskapi.Observation, error) {
	n, err := a.number(s.Root)
	if err != nil || s.Limit < 1 || s.Limit > scion.MaxTaskLimit {
		return taskapi.Observation{}, taskapi.ErrInvalid
	}
	// The total bound includes the root. Even a one-task budget must report
	// whether descendants were omitted; never silently call it complete.
	ctx = taskReadCall(ctx)
	started := time.Now()
	root, err := a.native.Read(ctx, n)
	if err := scopeReadResult(ctx, "scope_root", started, err); err != nil {
		return taskapi.Observation{}, err
	}
	limit := s.Limit - 1
	if limit == 0 {
		limit = 1
	}
	started = time.Now()
	page, err := a.native.Descendants(ctx, n, limit)
	if err := scopeReadResult(ctx, "scope_descendants", started, err); err != nil {
		return taskapi.Observation{}, err
	}
	result := taskapi.Observation{Root: s.Root, Tasks: []taskapi.Task{a.fact(root)}, Truncated: page.Truncated, ObservedAt: time.Now().UTC()}
	for _, i := range page.Issues {
		if len(result.Tasks) == s.Limit {
			result.Truncated = true
			break
		}
		result.Tasks = append(result.Tasks, a.fact(i))
	}
	return result, nil
}
func (a *TaskFacts) Ready(ctx context.Context, s taskapi.Scope) (taskapi.Observation, error) {
	n, err := a.number(s.Root)
	if err != nil {
		return taskapi.Observation{}, err
	}
	page, err := a.native.Ready(taskReadCall(ctx), n, s.Limit)
	if err != nil {
		return taskapi.Observation{}, taskError(err)
	}
	result := taskapi.Observation{Root: s.Root, Truncated: page.Truncated, ObservedAt: time.Now().UTC()}
	for _, i := range page.Issues {
		result.Tasks = append(result.Tasks, a.fact(i))
	}
	return result, nil
}

// Preserve account rejections before the native client strips private errors.
func taskExecutionError(err error) error {
	if err == nil {
		return nil
	}
	switch codeExecutionFailure("account", err).Reason {
	case "permission_denied", "credential_unavailable", "credential_rejected", "identity_mismatch":
		return scion.ErrTaskPermission
	case "unavailable":
		return scion.ErrTaskUnavailable
	case "timeout":
		return context.DeadlineExceeded
	case "cancelled":
		return context.Canceled
	case "invalid_response", "output_limit":
		return scion.ErrTaskResponse
	}
	return err
}

func bindTaskFacts(access platforms.SelectionAccess, root taskapi.TaskRef) (*TaskFacts, error) {
	a := access.Account
	if access.Execute == nil || access.WithPrepared == nil {
		return nil, taskapi.ErrUnsupported
	}
	if a.CLIProfile == nil || root.Provider != a.Identity.Provider || root.Instance != a.Identity.Instance {
		return nil, taskapi.ErrInvalid
	}
	q := scion.QueryScope{Owner: access.Owner, PlatformVersion: a.PlatformVersion, Profile: *a.CLIProfile,
		Binding: scion.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}}
	facts, err := NewTaskFacts(root.Scope, func(ctx context.Context, _ scion.QueryScope, args ...string) ([]byte, error) {
		return access.Execute(ctx, args...)
	}, q, func(ctx context.Context, method, path string, values url.Values, body []byte) (response scion.TaskHTTPResponse, err error) {
		err = access.WithPrepared(ctx, func(use context.Context, prepared platforms.PreparedAccount) error {
			run, e := scion.TaskHTTPFromPrepared(a.Identity.Instance, root.Scope, prepared.Values, prepared.Transport)
			if e != nil {
				return e
			}
			response, e = run(use, method, path, values, body)
			return e
		})
		return response, taskExecutionError(err)
	})
	if err == nil {
		_, err = facts.number(root)
	}
	return facts, err
}

func taskSource() *platforms.TaskSource {
	return &platforms.TaskSource{
		DefaultCodeBindings: defaultCodeBindings,
		Authority:           retainedAuthority,
		SafeCodeCompletion:  true,
		ResolveTaskURL:      resolveTaskURL,
		TaskURL: func(ref taskapi.TaskRef) string {
			return ref.Instance + "/" + ref.Scope + "/issues/" + url.PathEscape(ref.NativeID)
		},
		WorkspaceVersion: func(root taskapi.TaskRef, dir string) (string, error) {
			return workspacescion.InitialVersion(context.Background(), workspace.Source{URL: root.Instance + "/" + root.Scope}, dir)
		},
		ManagedArguments: func(args []string) error {
			if _, help := scion.CodeHelpPath(args); help {
				return nil
			}
			for i, arg := range args {
				if arg == "issue" {
					if i+1 < len(args) {
						switch args[i+1] {
						case "show", "ls", "ready", "tree", "graph", "workbench", "--help", "-h":
							return nil
						}
					}
					return &platformtools.Diagnostic{Cause: taskapi.ErrPermissionDenied, Field: "args", Reason: "managed_task_write_required", Outcome: "not_applied", Message: "Native task responsibility and completion are service owned.", Hint: "Use collaboration status --assignment ID; technical handoff/completion uses collaboration finish --help. Never claim, close or release directly."}
				}
			}
			return nil
		},
		Facts: func(a platforms.SelectionAccess, r taskapi.TaskRef) (taskapi.TaskFacts, error) {
			return bindTaskFacts(a, r)
		},
		Claims: func(a platforms.SelectionAccess, r taskapi.TaskRef, s taskapi.PrivateClaims) (taskapi.TaskClaims, error) {
			f, e := bindTaskFacts(a, r)
			if e != nil {
				return nil, e
			}
			if s == nil {
				return nil, taskapi.ErrInvalid
			}
			return &taskClaims{facts: f, store: s}, nil
		},
		Deliveries: func(a platforms.SelectionAccess, r taskapi.TaskRef) (taskapi.TaskDeliveries, error) {
			f, e := bindTaskFacts(a, r)
			if e != nil {
				return nil, e
			}
			return &taskDeliveries{facts: f, execute: a.Execute}, nil
		},
	}
}

// Parsing belongs to the native contribution; a link never selects a different
// account or bypasses the normal authoritative task read.
func resolveTaskURL(instance, link string) (taskapi.TaskRef, error) {
	u, err := url.Parse(link)
	base, baseErr := url.Parse(instance)
	if err != nil || baseErr != nil || u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return taskapi.TaskRef{}, taskapi.ErrInvalid
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || parts[len(parts)-2] != "issues" {
		return taskapi.TaskRef{}, taskapi.ErrInvalid
	}
	number, repo := parts[len(parts)-1], strings.Join(parts[:len(parts)-2], "/")
	n, err := strconv.ParseInt(number, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != number || !scionsettings.ValidRepository(repo) {
		return taskapi.TaskRef{}, taskapi.ErrInvalid
	}
	return taskapi.TaskRef{Provider: "scion", Instance: instance, Scope: repo, NativeID: number}, nil
}
