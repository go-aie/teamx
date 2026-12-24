package collaboration

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// CommitIntent belongs to the author submission. Input and the observed
// delta stay unchanged when the native version becomes known.
type CommitIntent struct {
	Supersedes string          `json:"supersedes,omitempty"`
	ID         string          `json:"id"`
	Changes    codeapi.Changes `json:"changes"`
	State      string          `json:"state"`
	Result     string          `json:"result,omitempty"`
}

func (s DeliverySubmission) supersedes() string {
	if s.Managed != nil {
		return s.Managed.Supersedes
	}
	return s.Input.SupersedesDeliveryID
}

func (s DeliverySubmission) report() DeliverySubmissionInput {
	in := s.Input
	if s.Managed != nil {
		in.Commit = s.Managed.Result
		in.SupersedesDeliveryID = s.supersedes()
		if len(in.Changes) == 0 && len(s.Managed.Changes.Files) == 0 {
			if s.Managed.State == "prepared" {
				in.Changes = []string{"Verified integrated changes at the prepared version"}
			} else {
				in.Changes = []string{"Supplemental verification of unchanged content"}
			}
		}
		in.AuthorChecks = slices.Clone(in.AuthorChecks)
		for i := range in.AuthorChecks {
			in.AuthorChecks[i].Commit = in.Commit
		}
		in.Paths = nil
		in.CheckedDigest = ""
		in.Message = ""
	}
	return in
}

func (r *Runner) ManagedCommit() bool { return r.definition.ManagedCommit }

func (r *Runner) WorkspaceChanges(ctx context.Context) (codeapi.Changes, error) {
	return r.WithWorkspace(ctx, nil)
}

// WithWorkspace holds the same cancellable slot across baseline inspection,
// workspace synchronization and independent native verification.
func (r *Runner) WithWorkspace(ctx context.Context, syncFiles func(context.Context, codeapi.PrepareRequest, codeapi.Changes) error) (codeapi.Changes, error) {
	if !r.ManagedCommit() || r.CheckWorkerAdmission(ctx) != nil {
		return codeapi.Changes{}, codeapi.ErrConflict
	}
	repo, ok := r.host.Code.Repository.(codeapi.Committer)
	if !ok {
		return codeapi.Changes{}, codeapi.ErrUnsupported
	}
	if r.host.CheckTechnical != nil {
		if err := r.host.CheckTechnical(); err != nil {
			return codeapi.Changes{}, err
		}
	}
	e := r.Snapshot()
	if !r.preparationMatches(e.CodePreparation) || e.CodePreparation.Receipt == nil {
		return codeapi.Changes{}, codeapi.ErrConflict
	}
	r.mu.Lock()
	if !r.Admitted() || r.record.Revision != e.Revision {
		r.mu.Unlock()
		return codeapi.Changes{}, codeapi.ErrConflict
	}
	use, finish, err := r.codeInspection(ctx)
	r.mu.Unlock()
	if err != nil {
		return codeapi.Changes{}, err
	}
	defer func() { r.mu.Lock(); finish(); r.mu.Unlock() }()
	q := e.CodePreparation.Request
	changes, err := repo.Changes(use, q)
	// A transient status failure after a test must not replay the command
	// or any file synchronization. Re-observe within this inspection slot.
	if syncFiles == nil && use.Err() == nil && retryImmediateRead(err) {
		return repo.Changes(use, q)
	}
	if err != nil || syncFiles == nil {
		return changes, err
	}
	if err = syncFiles(use, q, changes); err != nil {
		return codeapi.Changes{}, err
	}
	return repo.Changes(use, q)
}

func (e Execution) commitParent() string {
	for _, s := range slices.Backward(e.DeliverySubmissions) {
		if s.Managed != nil && s.Managed.Result != "" {
			return s.Managed.Result
		}
	}
	if e.CodePreparation == nil {
		return ""
	}
	return e.CodePreparation.Request.Base.ID
}

func validateDelta(in DeliverySubmissionInput, delta codeapi.Changes) error {
	if !codeText(delta.Parent) || len(delta.Digest) != 64 || len(in.Paths) > 256 || len(in.Paths) != len(delta.Files) {
		return scopeMismatch()
	}
	paths := slices.Sorted(slices.Values(in.Paths))
	for i, p := range paths {
		f := delta.Files[i]
		if !fs.ValidPath(p) || p == "." || strings.ContainsAny(p, "\\\x00\r\n") || i > 0 && paths[i-1] == p || p != f.Path || !slices.Contains([]string{"A", "M", "D"}, f.Kind) {
			return scopeMismatch()
		}
	}
	if delta.Excluded < 0 || delta.Excluded > 0 && (len(in.AuthorChecks) > 0 || len(in.Unverified) == 0 || in.CheckedDigest != "") {
		return rejected(taskapi.ErrInvalid, "checks_excluded_inputs", "unverified", "No submission saved. Ignored files could affect tests. Isolate those inputs and repeat checks, or omit author_checks and checked_digest and record the gap in unverified.", "")
	}
	if in.CheckedDigest != "" && in.CheckedDigest != delta.Digest || in.CheckedDigest == "" && (len(in.AuthorChecks) != 0 || len(in.Unverified) == 0) {
		return rejected(taskapi.ErrInvalid, "checks_changed", "checked_digest", "No submission saved. Run collaboration status --check -- COMMAND and use its checked_digest for that content. Rerun affected checks after changes. Without a matching observation omit author_checks and list the gaps in unverified.", "")
	}
	return nil
}

func scopeMismatch() error {
	return rejected(taskapi.ErrInvalid, "delivery_paths", "paths", "No submission saved. Read status and include every changed relative file path exactly once. Resolve unrelated changes before testing. Use an empty list for verification of an unchanged automatic integration, supplemental verification or retrying a definitively rejected publication of the same managed commit.", "")
}

func (e Execution) pendingCommit() bool {
	s := e.activeDeliverySubmission()
	return s != nil && s.Managed != nil && (s.Managed.State == "pending" || s.Managed.State == "unknown")
}

// Keep the same cancellation and physical join boundary as publication.
// Persist pending before invoking the native writer. Every subsequent entry
// (including crash recovery) is inspection only.
func (r *Runner) advanceCommit(ctx context.Context, s DeliverySubmission) error {
	repo, ok := r.host.Code.Repository.(codeapi.Committer)
	if !ok {
		return codeapi.ErrUnsupported
	}
	r.mu.Lock()
	active := r.record.activeDeliverySubmission()
	if active == nil || active.ID != s.ID || active.Managed.State != s.Managed.State || r.preparationDone != nil || !r.preparationMatches(r.record.CodePreparation) || r.record.CodePreparation.Receipt == nil {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	inspect := r.record.pendingCommit()
	control := r.record.ControlRevision
	q := codeapi.CommitRequest{Preparation: r.record.CodePreparation.Request, Changes: s.Managed.Changes, ID: s.Managed.ID, Message: s.Input.Message, AgentID: s.Author.AgentID, MembershipID: s.Author.MembershipID}
	use, finish, err := r.codeInspection(ctx)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	defer func() { r.mu.Lock(); finish(); r.mu.Unlock() }()
	var result string
	if inspect {
		result, err = repo.InspectCommit(use, q)
	} else {
		if r.host.CheckTechnical != nil {
			if err = r.host.CheckTechnical(); err != nil {
				return err
			}
		}
		if err = r.checkCodeWriteAdmission(use, control); err != nil {
			return err
		}
		r.mu.Lock()
		current := r.record.activeDeliverySubmission()
		if current == nil || current.ID != s.ID || current.Managed.State != "ready" || !r.active() || !r.codeAllowed() || !r.record.codingPhaseAllowed() || r.record.ControlRevision != control || use.Err() != nil {
			r.mu.Unlock()
			return codeapi.ErrConflict
		}
		current.Managed.State = "pending"
		err = r.save()
		if err == nil {
			r.activeCommit.Store(&nativeWriteCall{q.ID, r.record.Revision, use})
			defer r.activeCommit.Store(nil)
		}
		r.mu.Unlock()
		if err != nil {
			return err
		}
		result, err = repo.Commit(use, q)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current := r.record.activeDeliverySubmission()
	if current == nil || current.ID != s.ID || !r.record.pendingCommit() {
		return codeapi.ErrConflict
	}
	switch {
	case err == nil && codeText(result) && result != q.Changes.Parent:
		current.Managed.State, current.Managed.Result = "committed", result
	case !inspect && errors.Is(err, codeapi.ErrNotApplied):
		current.Managed.State = "not_applied"
	default:
		if current.Managed.State == "unknown" {
			return codeapi.ErrOutcomeUnknown
		}
		current.Managed.State = "unknown"
		err = codeapi.ErrOutcomeUnknown
	}
	if saveErr := r.save(); saveErr != nil {
		return saveErr
	}
	return err
}

func (r *Runner) reconcileCommit(ctx context.Context) error {
	e := r.Snapshot()
	if !e.pendingCommit() {
		return nil
	}
	return r.advanceCommit(ctx, *e.activeDeliverySubmission())
}
