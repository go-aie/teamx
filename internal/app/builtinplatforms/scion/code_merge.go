package scion

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/codetiming"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

const minimumMergeWriteWindow = 5 * time.Second

// Evidence belongs to the original claim or the independent code operation.
// It is never included in CodeServices, public merge receipts or model input.
type privateManagedMerge struct {
	CoreRequestID   string `json:",omitempty"`
	Revoked         bool   `json:",omitempty"`
	Request         codeapi.MergeRequest
	NativeRequestID string `json:",omitempty"`
	TokenID, Token  string
	Expires         int64
	Sent            bool
	Rejected        bool
	Rejection       string `json:",omitempty"`
}
type scionManagedReviews struct {
	operations platforms.PrivateCodeOperations
	r          *scionReviews
	a          *retainedClaimAuthority
	access     platforms.SelectionAccess
	task       taskapi.TaskRef
	claim      taskapi.ClaimRef
}

// Cleanup runs only on the original explicit completion/release path, never
// from InspectMerge/InspectCompletion. Expiry also removes private raw tokens.
func (a *retainedClaimAuthority) clearMergeCredentials(ctx context.Context, ref taskapi.ClaimRef, v *privateTaskClaim) error {
	changed := false
	for i := range v.Code.Merges {
		m := &v.Code.Merges[i]
		if m.Token == "" {
			continue
		}
		if m.Expires > time.Now().UnixMilli() {
			started := time.Now()
			_, err := a.execute(ctx, "--json", "token", "revoke", m.TokenID)
			codetiming.Record(ctx, "write", "token_revoke", started, err)
			if err != nil {
				return taskapi.ErrOutcomeUnknown
			}
		}
		m.Token = ""
		changed = true
	}
	if changed {
		return a.save(ctx, ref, *v)
	}
	return nil
}

func managedReviews(a platforms.SelectionAccess, b codeapi.Bindings, task taskapi.TaskRef, claim taskapi.ClaimRef, store taskapi.PrivateClaims) (codeapi.Reviews, error) {
	partial, err := reviewDrafts(a, b, task, claim, store)
	if err != nil {
		return nil, err
	}
	authority, err := retainedAuthority(a, task, store)
	if err != nil {
		return nil, err
	}
	r := partial.(*scionReviews)
	r.managed = &scionManagedReviews{r: r, a: authority.(*retainedClaimAuthority), access: a, task: task, claim: claim}
	return r, nil
}
func (a *scionManagedReviews) valid(q codeapi.MergeRequest) bool {
	s := q.Expected
	return q.RequestID != "" && len(q.RequestID) <= 128 && q.Strategy == codeapi.MergeCommit && s.Review == a.r.ref(s.Review.NativeID) && reviewNumber(s.Review.NativeID) && reviewNumber(s.Token) && s.State == codeapi.ReviewOpen && s.Head.Repository == a.r.binding.Repository && scionCodeID(s.Head.ID) && s.Target.Branch.Repository == a.r.binding.Repository && validBindingProject(s.Target.Branch.Name)
}

// Call only after excluding an existing private intent, and strictly
// before the first private save. Do not pass through native diagnostics.
func mergeReadFailure(ctx context.Context, stage string, err error) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	f := codeExecutionFailure(stage, err)
	f.Cause = errors.Join(codeapi.ErrNotApplied, f.Cause)
	return f
}

func mergeRefusal(code, reason string) string {
	switch reason {
	case "MERGE_CONFLICT":
		if code == "ABORTED" {
			return codeapi.MergeConflict
		}
	case "PERMISSION_DENIED":
		return "permission_denied"
	case "CLAIM_LOST":
		return "ownership_lost"
	case "REVIEW_REVISION_MISMATCH", "REVIEW_HEAD_MISMATCH":
		return "candidate_changed"
	}
	return ""
}

// A new record is writable only after the original protocol's checks.
// Existing records are always inspection-only, even after a lost mint.
func (a *scionManagedReviews) mergeRecord(ctx context.Context, q codeapi.MergeRequest, create bool) (*privateManagedMerge, func() error, error) {
	if a.operations != nil {
		op, save, err := a.operation("land/"+q.RequestID, q)
		if err != nil {
			return nil, nil, err
		}
		if op.NativeID != "" {
			if op.Merge == nil || op.Merge.NativeRequestID != op.NativeID || !reflect.DeepEqual(op.Merge.Request, q) {
				return nil, nil, codeapi.ErrOutcomeUnknown
			}
			return op.Merge, save, nil
		}
		if !create {
			return nil, nil, codeapi.ErrOutcomeUnknown
		}
		op.Merge = &privateManagedMerge{}
		return op.Merge, func() error { op.NativeID = op.Merge.NativeRequestID; return save() }, nil
	}
	v, err := a.a.load(ctx, a.task, a.claim)
	if err != nil {
		return nil, nil, err
	}
	for i := range v.Code.Merges {
		m := &v.Code.Merges[i]
		if m.Request.RequestID == q.RequestID {
			if !reflect.DeepEqual(m.Request, q) {
				return nil, nil, codeapi.ErrOutcomeUnknown
			}
			return m, nil, nil
		}
	}
	if !create {
		return nil, nil, codeapi.ErrOutcomeUnknown
	}
	if len(v.Code.Merges) >= 32 || v.Code.Stage != "review" || v.Code.Review == nil || !v.Code.Review.SameCandidate(q.Expected) || v.Code.Completion != nil {
		return nil, nil, errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
	}
	v.Code.Merges = append(v.Code.Merges, privateManagedMerge{})
	return &v.Code.Merges[len(v.Code.Merges)-1], func() error { return a.a.save(ctx, a.claim, v) }, nil
}

func (a *scionManagedReviews) merge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	if !a.valid(q) {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrInvalid)
	}
	m, save, err := a.mergeRecord(ctx, q, true)
	if err != nil {
		return codeapi.MergeResult{}, err
	}
	if m.Request.RequestID != "" {
		return a.inspect(ctx, q)
	}
	o, err := a.r.Read(codetiming.Purpose(ctx, "merge_guard"), q.Expected.Review)
	if err != nil {
		return codeapi.MergeResult{}, mergeReadFailure(ctx, codeapi.MergeReviewRead, err)
	}
	if !o.Snapshot.SameVersion(q.Expected) || !o.MergeAllowed || len(o.Gates) != 0 {
		reason := "candidate_changed"
		if o.Snapshot.SameVersion(q.Expected) {
			reason = o.BlockReason
			if reason == "" {
				reason = codeapi.NativeGateUnknown
			}
		}
		return codeapi.MergeResult{}, &codeapi.OperationError{Failure: codeapi.Failure{Stage: codeapi.MergeReviewRead, Reason: reason}, Cause: errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)}
	}
	var lease native.TaskLease
	subject := a.access.Account.Identity.ID.Value
	if a.operations != nil {
		err = checkDestination(ctx, a.access, a.r.binding, q.Expected.Target.Branch)
	} else {
		subject = a.a.subject
		lease, err = a.r.fence(ctx)
		if err != nil {
			return codeapi.MergeResult{}, mergeReadFailure(ctx, codeapi.MergeAuthorityRead, err)
		}
		err = a.access.WithPrepared(ctx, func(use context.Context, p platforms.PreparedAccount) error {
			return native.InspectTokenIssuer(use, a.r.binding.Instance, subject, p.Values, p.Transport)
		})
	}
	if err != nil {
		return codeapi.MergeResult{}, mergeReadFailure(ctx, codeapi.MergeIssuerRead, err)
	}
	if err := ctx.Err(); err != nil {
		return codeapi.MergeResult{}, mergeReadFailure(ctx, codeapi.MergeWindow, err)
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < minimumMergeWriteWindow {
		return codeapi.MergeResult{}, mergeReadFailure(ctx, codeapi.MergeWindow, context.DeadlineExceeded)
	}
	// Save before even minting a token; a lost mint never authorizes reminting
	// or a land. The remote token has a fixed ten-minute lifetime.
	slog.DebugContext(ctx, "managed merge", "review", q.Expected.Review.NativeID, "stage", "private_intent")
	// Hub keys review writes by (repo, actor, request_id). Independent
	// assignments can share the actor and use identical local operation IDs.
	nativeID := "teamx-land-" + rand.Text()
	*m = privateManagedMerge{Request: q, NativeRequestID: nativeID}
	if err := save(); err != nil {
		return codeapi.MergeResult{}, err
	}
	if ctx.Err() != nil {
		return codeapi.MergeResult{}, mergeMintUnknown()
	}
	slog.DebugContext(ctx, "managed merge", "review", q.Expected.Review.NativeID, "stage", "issue_authority")
	startedCall := time.Now()
	b, err := a.access.Execute(ctx, "--json", "token", "create", "--description", "TeamX managed merge "+nativeID, "--scope", a.r.binding.Scope, "--action", "land", "--ref", q.Expected.Target.Branch.Name, "--ttl", "10m")
	codetiming.Record(ctx, "write", "token_create", startedCall, err)
	if err != nil {
		return codeapi.MergeResult{}, mergeMintUnknown()
	}
	var token struct {
		Schema, ID, Subject, Token, Kind string
		Scope                            []string
		Expires                          int64 `json:"expires_at_ms"`
	}
	if len(b) > 65536 || json.Unmarshal(b, &token) != nil || token.Schema != "scion.cli.token/v1" || token.ID == "" || token.Subject != subject || token.Kind != "pat" || token.Token == "" || !slices.Equal(token.Scope, []string{"land " + a.r.binding.Scope + " refs=" + q.Expected.Target.Branch.Name}) || token.Expires <= time.Now().UnixMilli() || token.Expires > time.Now().Add(11*time.Minute).UnixMilli() {
		return codeapi.MergeResult{}, mergeMintUnknown()
	}
	m.TokenID, m.Expires = token.ID, token.Expires
	if a.operations == nil {
		m.Token = token.Token
	}
	// Sent is durable before crossing the native write boundary. A failure
	// after this save permits only InspectMerge, never another POST.
	m.Sent = true
	if err := save(); err != nil {
		return codeapi.MergeResult{}, err
	}
	n, _ := strconv.ParseInt(q.Expected.Review.NativeID, 10, 64)
	revision, _ := strconv.ParseUint(q.Expected.Token, 10, 32)
	var response native.TaskHTTPResponse
	err = a.access.WithPrepared(ctx, func(use context.Context, p platforms.PreparedAccount) error {
		if use.Err() != nil || p.Values["instance"] != a.r.binding.Instance || time.Now().UnixMilli() >= m.Expires {
			return codeapi.ErrOutcomeUnknown
		}
		var err error
		slog.DebugContext(use, "managed merge", "review", q.Expected.Review.NativeID, "stage", "land")
		startedCall := time.Now()
		response, err = native.RestrictedReviewLandHTTP(use, a.r.binding.Instance, a.r.binding.Scope, token.Token, native.RestrictedReviewLand{Independent: a.operations != nil, Number: n, RequestID: nativeID, Head: q.Expected.Head.ID, Revision: uint32(revision), Lease: lease}, p.Transport)
		codetiming.Record(use, "write", "review_land", startedCall, err)
		return err
	})
	// Only the original Merge call may revoke the credential. If this
	// process stops, inspection waits for expiry without issuing any write.
	if err == nil && response.Status != http.StatusOK {
		var failure struct{ Error struct{ Code, Reason string } }
		if json.Unmarshal(response.Data, &failure) == nil {
			m.Rejection = mergeRefusal(failure.Error.Code, failure.Error.Reason)
			m.Rejected = m.Rejection != ""
		}
	}
	if a.operations != nil {
		if ctx.Err() == nil && time.Now().UnixMilli() < m.Expires {
			_, revokeErr := a.access.Execute(ctx, "--json", "token", "revoke", m.TokenID)
			m.Revoked = revokeErr == nil
		}
		if saveErr := save(); saveErr != nil {
			return codeapi.MergeResult{}, saveErr
		}
		if !m.Revoked && time.Now().UnixMilli() < m.Expires {
			return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
		}
	} else if m.Rejected {
		if err := save(); err != nil {
			return codeapi.MergeResult{}, err
		}
	}
	if m.Rejected {
		return a.refused(q, m.Rejection), nil
	}
	if err != nil || response.Status != http.StatusOK {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	return a.inspect(ctx, q)
}
func mergeMintUnknown() error {
	return &codeapi.OperationError{Failure: codeapi.Failure{Stage: "merge_token_create", Reason: "outcome_unknown"}, Cause: codeapi.ErrOutcomeUnknown}
}
func (a *scionManagedReviews) refused(q codeapi.MergeRequest, reason string) codeapi.MergeResult {
	result := a.result(q, codeapi.MergeRejected)
	result.Rejection = reason
	return result
}
func (*scionManagedReviews) result(q codeapi.MergeRequest, state codeapi.MergeState) codeapi.MergeResult {
	return codeapi.MergeResult{RequestID: q.RequestID, State: state, Snapshot: q.Expected, AuthorHead: q.Expected.Head, ObservedAt: time.Now().UTC()}
}
func (a *scionManagedReviews) inspect(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	ctx = codetiming.Verification(ctx)
	if !a.valid(q) {
		return codeapi.MergeResult{}, codeapi.ErrInvalid
	}
	original, save, err := a.mergeRecord(ctx, q, false)
	if err != nil {
		return codeapi.MergeResult{}, err
	}
	if !original.Sent {
		return codeapi.MergeResult{}, mergeMintUnknown()
	}
	if a.operations != nil && (original.TokenID == "" || original.Expires <= 0 || !original.Revoked && original.Expires > time.Now().UnixMilli()) {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	if original.Rejected {
		return a.refused(q, original.Rejection), nil
	}
	nativeID := original.NativeRequestID
	if nativeID == "" {
		// Older sent operations used the local ID verbatim.
		nativeID = original.Request.RequestID
	}
	var status struct {
		Schema, Repo, Operation, State, Head string
		ErrorCode                            string `json:"error_code"`
		ErrorReason                          string `json:"error_reason"`
		RequestID                            string `json:"request_id"`
		Number                               int64  `json:"review_number"`
		Revision                             int64
		Queued                               bool
		Tip                                  string `json:"landed_tip"`
	}
	if err := a.r.read(ctx, &status, "review", "op-status", nativeID); err != nil {
		return codeapi.MergeResult{}, err
	}
	if status.Schema != "scion.cli.review-write-status/v1" || status.Repo != a.r.binding.Scope || status.RequestID != nativeID || status.Operation != "land_review" || strconv.FormatInt(status.Number, 10) != q.Expected.Review.NativeID {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	// Failed land receipts omit the candidate. The saved sent request and
	// exact repo, operation, request ID and Review above bind the refusal.
	if status.State == "failed" && mergeRefusal(status.ErrorCode, status.ErrorReason) != "" &&
		!status.Queued && status.Tip == "" && (status.Head == "" || status.Head == q.Expected.Head.ID) &&
		(status.Revision == 0 || strconv.FormatInt(status.Revision, 10) == q.Expected.Token) {
		return a.refused(q, mergeRefusal(status.ErrorCode, status.ErrorReason)), nil
	}
	if status.Head != q.Expected.Head.ID || strconv.FormatInt(status.Revision, 10) != q.Expected.Token || status.State != "succeeded" {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	var review struct {
		Schema, Repo, State, Head, Target, Landed string
		Number, Revision                          int64
		CandidateVerification                     *struct {
			State     string
			RequestID string `json:"request_id"`
		} `json:"candidate_verification"`
		Timeline []struct{ Kind string }
	}
	if err := a.r.read(codetiming.Purpose(ctx, "merge_receipt"), &review, "review", "show", q.Expected.Review.NativeID); err != nil {
		return codeapi.MergeResult{}, err
	}
	if review.Schema != "scion.cli.review/v1" || review.Repo != a.r.binding.Scope || review.Number != status.Number || review.Revision != status.Revision || review.Head != status.Head || review.Target != q.Expected.Target.Branch.Name {
		return codeapi.MergeResult{}, codeapi.ErrConflict
	}
	if status.Queued {
		// A mutable current queue binding alone cannot identify an old queued
		// write: cancellation/reopen/requeue may replace it without a new head.
		// Require this Review's first and uninterrupted queue lifecycle. More
		// complex historical queues remain unknown; never attribute a later
		// request's result to the saved original intent.
		queues := 0
		if len(review.Timeline) == 0 || len(review.Timeline) > 4096 || review.Timeline[0].Kind != "created" {
			return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
		}
		for _, event := range review.Timeline {
			if event.Kind == "queued" {
				queues++
			}
			if queues > 0 && (event.Kind == "closed" || event.Kind == "reopened" || event.Kind == "bounced") {
				return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
			}
		}
		if queues != 1 {
			return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
		}
		cv := review.CandidateVerification
		if cv == nil || cv.RequestID == "" {
			return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
		}
		if a.operations != nil {
			if original.CoreRequestID == "" {
				original.CoreRequestID = cv.RequestID
				if err := save(); err != nil {
					return codeapi.MergeResult{}, err
				}
			} else if original.CoreRequestID != cv.RequestID {
				return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
			}
		}
		var core struct {
			Schema, Repo, State, Tip string
			RequestID                string `json:"request_id"`
		}
		if err := a.r.read(ctx, &core, "land", "--status", cv.RequestID); err != nil {
			return codeapi.MergeResult{}, err
		}
		if core.Schema != "scion.cli.land-status/v1" || core.Repo != a.r.binding.Scope || core.RequestID != cv.RequestID {
			return codeapi.MergeResult{}, codeapi.ErrConflict
		}
		switch core.State {
		case "queued", "verifying":
			return a.result(q, codeapi.MergePending), nil
		case "rejected":
			return a.result(q, codeapi.MergeRejected), nil
		case "landed":
			status.Tip = core.Tip
		default:
			return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
		}
	}
	if review.State != "landed" || !scionCodeID(review.Landed) || review.Landed != status.Tip {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	var history struct {
		Schema  string
		Entries []struct {
			ID      string
			Parents []string
		}
	}
	if err := a.r.read(ctx, &history, "log", review.Landed, "-n", "3"); err != nil {
		return codeapi.MergeResult{}, err
	}
	if history.Schema != "scion.cli.log/v1" || len(history.Entries) == 0 || len(history.Entries) > 3 {
		return codeapi.MergeResult{}, codeapi.ErrConflict
	}
	tip := history.Entries[0]
	if tip.ID != review.Landed || len(tip.Parents) != 2 || tip.Parents[1] != q.Expected.Head.ID || !scionCodeID(tip.Parents[0]) {
		return codeapi.MergeResult{}, codeapi.ErrConflict
	}
	target, author := tip.Parents[0], tip.Parents[1]
	if target == author || tip.ID == target || tip.ID == author {
		return codeapi.MergeResult{}, codeapi.ErrConflict
	}
	r := a.result(q, codeapi.MergeApplied)
	r.TargetBefore = codeapi.VersionRef{Repository: a.r.binding.Repository, ID: target}
	r.Result = &codeapi.VersionRef{Repository: a.r.binding.Repository, ID: tip.ID}
	// A parent ID alone does not establish object visibility. Log order
	// after the tip can differ from parent order or omit a parent entirely.
	if len(history.Entries) == 3 {
		x, y := history.Entries[1].ID, history.Entries[2].ID
		if x == target && y == author || x == author && y == target {
			r.DirectParents = &codeapi.MergeParents{Result: *r.Result, TargetID: target, AuthorID: author}
		}
	}
	return r, nil
}
