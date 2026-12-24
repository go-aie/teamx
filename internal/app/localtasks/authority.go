package localtasks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/persistence"
)

// Authority is constructed by the trusted execution host, never from client
// completion data. Bind the code destination as well as the worker tenure.
func (s *Store) Authority(v Version, task taskapi.TaskRef, h Holder, review codeapi.ReviewBinding, target codeapi.BranchRef) taskapi.Authority {
	return s.Facts(v, h.Worker.RoomIdentity).Authority(task, h, review, target)
}

func (f Facts) Authority(task taskapi.TaskRef, h Holder, review codeapi.ReviewBinding, target codeapi.BranchRef) taskapi.Authority {
	return &authority{f, task, h, review, target}
}

type authority struct {
	Facts
	task   taskapi.TaskRef
	holder Holder
	review codeapi.ReviewBinding
	target codeapi.BranchRef
}

func hash(fields ...any) string {
	b, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (a *authority) validCandidate(s codeapi.ReviewSnapshot) bool {
	r := a.review
	return s.Review.Provider == r.Provider && s.Review.Instance == r.Instance &&
		s.Review.Scope == r.Scope && s.Review.Repository == r.Repository && s.Review.NativeID != "" &&
		s.Head.Repository == r.Repository && s.Head.ID != "" && s.Target.Branch == a.target &&
		s.Target.Version.Repository == r.Repository && s.Target.Version.ID != "" &&
		s.State == codeapi.ReviewOpen && s.Token != ""
}

type operation struct {
	id        taskapi.RequestID
	action    string
	claim     taskapi.ClaimRef
	acquire   taskapi.RequestID
	input     any
	candidate *codeapi.ReviewSnapshot
	inspect   bool
}

func (a *authority) Acquire(ctx context.Context, q taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	if q.AgentLabel != "" && q.AgentLabel != a.holder.Worker.AgentID {
		return taskapi.AuthorityObservation{}, taskapi.ErrPermissionDenied
	}
	return a.apply(ctx, q.Task, operation{id: q.RequestID, action: "acquire", input: q})
}

func (a *authority) Observe(ctx context.Context, q taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	return a.apply(ctx, q.Task, operation{claim: q.ClaimRef, acquire: q.AcquireRequestID, inspect: true})
}

func (a *authority) Maintain(ctx context.Context, q taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	return a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, ClaimRef: q.ClaimRef})
}

func (a *authority) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	return a.transition(ctx, q, false)
}

func (a *authority) InspectTransition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	return a.transition(ctx, q, true)
}

func (a *authority) transition(ctx context.Context, q taskapi.AuthorityTransition, inspect bool) (taskapi.AuthorityObservation, error) {
	op := operation{id: q.RequestID, action: string(q.Action), claim: q.ClaimRef, input: q, inspect: inspect}
	switch q.Action {
	case taskapi.EnterReview, taskapi.ResumeEditing:
		op.candidate = q.Review
		if q.Review == nil || !a.validCandidate(*q.Review) {
			return taskapi.AuthorityObservation{}, taskapi.ErrConflict
		}
	case taskapi.ReleaseResponsibility:
		if q.Review != nil {
			return taskapi.AuthorityObservation{}, taskapi.ErrInvalid
		}
	default:
		return taskapi.AuthorityObservation{}, taskapi.ErrInvalid
	}
	return a.apply(ctx, q.Task, op)
}

func (a *authority) Complete(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	return a.complete(ctx, q, false)
}

func (a *authority) InspectCompletion(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	return a.complete(ctx, q, true)
}

func (a *authority) complete(ctx context.Context, q taskapi.CompletionRequest, inspect bool) (taskapi.CompletionObservation, error) {
	m := q.Merge

	var out taskapi.CompletionObservation
	if !a.validCandidate(m.Snapshot) || m.RequestID == "" || m.State != codeapi.MergeApplied || m.Rejection != "" ||
		m.AuthorHead != m.Snapshot.Head || m.TargetBefore.Repository != a.target.Repository || m.TargetBefore.ID == "" ||
		m.Result == nil || m.Result.Repository != a.target.Repository || m.Result.ID == "" || m.ObservedAt.IsZero() {
		return out, taskapi.ErrConflict
	}
	o, err := a.apply(ctx, q.Task, operation{id: q.RequestID, action: "complete", claim: q.ClaimRef, candidate: &m.Snapshot, input: q, inspect: inspect})
	if err != nil {
		return out, err
	}
	if o.Fact.State != taskapi.Completed || o.Fact.Claimed {
		return out, taskapi.ErrConflict
	}
	return taskapi.CompletionObservation{Task: q.Task, RequestID: q.RequestID, MergeRequestID: m.RequestID, Fact: *o.Fact, ObservedAt: o.ObservedAt}, nil
}

func (a *authority) apply(ctx context.Context, task taskapi.TaskRef, op operation) (taskapi.AuthorityObservation, error) {
	var zero taskapi.AuthorityObservation
	root := a.version.Root()
	root.NativeID = task.NativeID
	w, r := a.holder.Worker, a.review
	if w.RoomIdentity != a.room || task != a.task || task != root || a.holder.Assignment == "" ||
		w.RoomID == "" || w.RoomInstance == "" || w.AgentID == "" || w.MembershipID == "" ||
		r.Access.SpaceID != a.version.Owner.Space || r.Provider == "" || r.Instance == "" || r.Scope == "" ||
		r.Repository.Provider == "" || r.Repository.Instance == "" || r.Repository.RepositoryID == "" ||
		a.target.Repository != r.Repository || a.target.Name == "" {
		return zero, taskapi.ErrPermissionDenied
	}
	if op.action != "" && (op.id == "" || len(op.id) > 512 || !utf8.ValidString(string(op.id)) || op.action != "acquire" && op.claim == "") {
		return zero, taskapi.ErrInvalid
	}
	s := a.store
	if op.inspect {
		s.mu.RLock()
		defer s.mu.RUnlock()
	} else {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	st, p, v, err := a.read()
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	derived := task.NativeID == IntegrationID && task == a.integration
	if !derived && !slices.ContainsFunc(p.Tasks, func(t Task) bool { return t.ID == task.NativeID }) {
		return zero, taskapi.ErrInvalid
	}
	id := task.NativeID
	run := st.Run
	binding := hash(a.holder, a.review, a.target)
	if op.action == "" {
		claim, err := run.inspect(id, binding, op)
		if err != nil {
			return zero, err
		}
		return st.observation(task, claim), nil
	}
	digest := hash(binding, op.claim, op.input)
	if digest == "" {
		return zero, taskapi.ErrInvalid
	}
	if original, ok := run.Receipts[string(op.id)]; ok {
		if original.Action != op.action || original.Digest != digest || original.Task != id {
			return zero, taskapi.ErrConflict
		}
		return st.observation(task, original.Claim), nil
	}
	if op.inspect {
		return zero, taskapi.ErrOutcomeUnknown
	}
	entry := receipt{Task: id, Action: op.action, Digest: digest, Claim: string(op.claim)}
	if op.action == "acquire" {
		if derived && !st.integrationReady(v) || !derived && !slices.Contains(v.Ready, id) {
			return zero, taskapi.ErrConflict
		}
		entry.Generation = st.Revision + 1
		entry.Claim = rand.Text()
		entry.Holder = &a.holder
		entry.Binding = binding
		run.Active[id] = holding{Acquire: string(op.id)}
	} else {
		active := run.Active[id]
		acquired := run.Receipts[active.Acquire]
		if acquired.Action != "acquire" || acquired.Task != id || acquired.Claim != entry.Claim || acquired.Binding != binding {
			return zero, taskapi.ErrOwnershipLost
		}
		entry.Generation = acquired.Generation
		if err := st.change(id, active, op); err != nil {
			return zero, err
		}
	}
	run.Receipts[string(op.id)] = entry
	_, held := run.Active[id]
	if err := s.saveRun(&st, !held); err != nil {
		if errors.Is(err, persistence.ErrCommitUnknown) {
			return zero, errors.Join(taskapi.ErrOutcomeUnknown, err)
		}
		return zero, err
	}
	return st.observation(task, entry.Claim), nil
}

// When the acquire response is lost only its exact receipt can recover a grant.
// A fresh unoccupied fact without a receipt can settle a stop, never grant work.
func (r *runState) inspect(id, binding string, op operation) (string, error) {
	if op.claim == "" && op.acquire == "" {
		return "", taskapi.ErrInvalid
	}
	active := r.Active[id]
	key := string(op.acquire)
	if key == "" {
		key = active.Acquire
	}
	original, ok := r.Receipts[key]
	if op.acquire == "" && original.Claim != string(op.claim) {
		for _, x := range r.Receipts {
			if x.Action == "acquire" && x.Claim == string(op.claim) {
				original = x
				break
			}
		}
	}
	if !ok && op.claim == "" && active.Acquire == "" {
		return "", nil
	}
	if original.Action != "acquire" || original.Task != id || original.Binding != binding || original.Claim == "" ||
		op.claim != "" && original.Claim != string(op.claim) {
		return "", taskapi.ErrOwnershipLost
	}
	return original.Claim, nil
}

func (st *snapshot) change(id string, h holding, op operation) error {
	switch op.action {
	case string(taskapi.EnterReview):
		if len(h.Candidate) != 0 {
			return taskapi.ErrConflict
		}
		evidence, err := json.Marshal(op.candidate)
		if err != nil {
			return taskapi.ErrInvalid
		}
		h.Candidate = evidence
		st.Run.Active[id] = h
	case string(taskapi.ResumeEditing), "complete":
		var candidate codeapi.ReviewSnapshot
		if json.Unmarshal(h.Candidate, &candidate) != nil || !candidate.SameCandidate(*op.candidate) {
			return taskapi.ErrConflict
		}
		if op.action == "complete" {
			if id != IntegrationID {
				if st.Results == nil {
					st.Results = map[string]Result{}
				}
				st.Results[id] = Result{State: Completed, At: time.Now().UTC()}
			}
			delete(st.Run.Active, id)
		} else {
			h.Candidate = nil
			st.Run.Active[id] = h
		}
	case string(taskapi.ReleaseResponsibility):
		delete(st.Run.Active, id)
	default:
		return taskapi.ErrInvalid
	}
	return nil
}

func (st snapshot) observation(task taskapi.TaskRef, claim string) taskapi.AuthorityObservation {
	now := time.Now().UTC()
	// Runner persists this receipt. Keep Markdown and the graph in the pinned
	// package, accessible through ReadScope, even for very large documents.
	active, held := st.Run.Active[task.NativeID]
	fact := taskapi.Task{Ref: task, Kind: "task", State: st.state(task.NativeID), Claimed: held, UpdatedAt: st.Results[task.NativeID].At}
	o := taskapi.AuthorityObservation{Task: task, Fact: &fact, ClaimRef: taskapi.ClaimRef(claim), ObservedAt: now, ValidUntil: now.Add(time.Minute), Responsibility: taskapi.ResponsibilityEnded}
	if claim != "" && st.Run.Receipts[active.Acquire].Claim == claim {
		o.Responsibility = taskapi.ResponsibilityHeld
		o.Maintenance = taskapi.AuthorityMaintenance{Kind: taskapi.ObserveAuthority, DueAt: now.Add(30 * time.Second)}
		o.Allowed = []taskapi.AuthorityAction{taskapi.EditCode, taskapi.EnterReview, taskapi.ReleaseResponsibility}
		if len(active.Candidate) != 0 {
			o.Allowed = []taskapi.AuthorityAction{taskapi.MergeReview, taskapi.ResumeEditing, taskapi.ReleaseResponsibility}
		}
	}
	return o
}
