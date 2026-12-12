package scion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

// Bounded credential/operation evidence belongs to the original private claim.
// It is never included in CodeServices, public merge receipts or model input.
type privateManagedMerge struct {
	Request        codeapi.MergeRequest
	TokenID, Token string
	Expires        int64
	Sent           bool
	Rejected       bool
}
type scionManagedReviews struct {
	r      *scionReviews
	a      *retainedClaimAuthority
	access platforms.SelectionAccess
	task   taskapi.TaskRef
	claim  taskapi.ClaimRef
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
			if _, err := a.execute(ctx, "--json", "token", "revoke", m.TokenID); err != nil {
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
func (a *scionManagedReviews) merge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	if !a.valid(q) {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrInvalid)
	}
	v, err := a.a.load(ctx, a.task, a.claim)
	if err != nil {
		return codeapi.MergeResult{}, err
	}
	for _, m := range v.Code.Merges {
		if m.Request.RequestID == q.RequestID {
			return a.inspect(ctx, q)
		}
	}
	if len(v.Code.Merges) >= 32 || v.Code.Stage != "review" || v.Code.Review == nil || !v.Code.Review.SameCandidate(q.Expected) || v.Code.Completion != nil {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
	}
	o, err := a.r.Read(ctx, q.Expected.Review)
	if err != nil {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, err)
	}
	if !o.Snapshot.SameCandidate(q.Expected) || !o.MergeAllowed {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
	}
	lease, err := a.r.fence(ctx)
	if err != nil {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, err)
	}
	if err := a.access.WithPrepared(ctx, func(use context.Context, p platforms.PreparedAccount) error {
		return native.InspectTokenIssuer(use, a.task.Instance, a.a.subject, p.Values, p.Transport)
	}); err != nil {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, err)
	}
	// Save before even minting a token; a lost mint never authorizes reminting
	// or a land. The remote token has a fixed ten-minute lifetime.
	v.Code.Merges = append(v.Code.Merges, privateManagedMerge{Request: q})
	index := len(v.Code.Merges) - 1
	if err := a.a.save(ctx, a.claim, v); err != nil {
		return codeapi.MergeResult{}, err
	}
	b, err := a.access.Execute(ctx, "--json", "token", "create", "--description", "TeamX managed merge "+q.RequestID, "--scope", a.task.Scope, "--action", "land", "--ref", q.Expected.Target.Branch.Name, "--ttl", "10m")
	if err != nil {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrOutcomeUnknown)
	}
	var token struct {
		Schema, ID, Subject, Token, Kind string
		Scope                            []string
		Expires                          int64 `json:"expires_at_ms"`
	}
	if len(b) > 65536 || json.Unmarshal(b, &token) != nil || token.Schema != "scion.cli.token/v1" || token.ID == "" || token.Subject != a.a.subject || token.Kind != "pat" || token.Token == "" || !slices.Equal(token.Scope, []string{"land " + a.task.Scope + " refs=" + q.Expected.Target.Branch.Name}) || token.Expires <= time.Now().UnixMilli() || token.Expires > time.Now().Add(11*time.Minute).UnixMilli() {
		return codeapi.MergeResult{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrConflict)
	}
	m := &v.Code.Merges[index]
	m.TokenID, m.Token, m.Expires = token.ID, token.Token, token.Expires
	// Sent is durable before crossing the native write boundary. A failure
	// after this save permits only InspectMerge, never another POST.
	m.Sent = true
	if err := a.a.save(ctx, a.claim, v); err != nil {
		return codeapi.MergeResult{}, err
	}
	n, _ := strconv.ParseInt(q.Expected.Review.NativeID, 10, 64)
	revision, _ := strconv.ParseUint(q.Expected.Token, 10, 32)
	var response native.TaskHTTPResponse
	err = a.access.WithPrepared(ctx, func(use context.Context, p platforms.PreparedAccount) error {
		if p.Values["instance"] != a.task.Instance || time.Now().UnixMilli() >= m.Expires {
			return codeapi.ErrOutcomeUnknown
		}
		var err error
		response, err = native.RestrictedReviewLandHTTP(use, a.task.Instance, a.task.Scope, m.Token, native.RestrictedReviewLand{Number: n, RequestID: q.RequestID, Head: q.Expected.Head.ID, Revision: uint32(revision), Lease: lease}, p.Transport)
		return err
	})
	if err != nil {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	if response.Status != http.StatusOK {
		var failure struct{ Error struct{ Code, Reason string } }
		if json.Unmarshal(response.Data, &failure) == nil && (failure.Error.Code == "ABORTED" && failure.Error.Reason == "MERGE_CONFLICT" || failure.Error.Reason == "PERMISSION_DENIED" || failure.Error.Reason == "REVIEW_REVISION_MISMATCH" || failure.Error.Reason == "REVIEW_HEAD_MISMATCH" || failure.Error.Reason == "CLAIM_LOST") {
			m.Rejected = true
			if err := a.a.save(ctx, a.claim, v); err != nil {
				return codeapi.MergeResult{}, err
			}
			return a.result(q, codeapi.MergeRejected), nil
		}
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	return a.inspect(ctx, q)
}
func (*scionManagedReviews) result(q codeapi.MergeRequest, state codeapi.MergeState) codeapi.MergeResult {
	return codeapi.MergeResult{RequestID: q.RequestID, State: state, Snapshot: q.Expected, AuthorHead: q.Expected.Head, ObservedAt: time.Now().UTC()}
}
func (a *scionManagedReviews) inspect(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	if !a.valid(q) {
		return codeapi.MergeResult{}, codeapi.ErrInvalid
	}
	v, err := a.a.load(ctx, a.task, a.claim)
	if err != nil {
		return codeapi.MergeResult{}, err
	}
	var original *privateManagedMerge
	for i := range v.Code.Merges {
		if v.Code.Merges[i].Request.RequestID == q.RequestID {
			original = &v.Code.Merges[i]
			break
		}
	}
	if original == nil || !reflect.DeepEqual(original.Request, q) {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	if !original.Sent || original.Rejected {
		return a.result(q, codeapi.MergeRejected), nil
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
	if err := a.r.read(ctx, &status, "review", "op-status", q.RequestID); err != nil {
		return codeapi.MergeResult{}, err
	}
	if status.Schema != "scion.cli.review-write-status/v1" || status.Repo != a.task.Scope || status.RequestID != q.RequestID || status.Operation != "land_review" || strconv.FormatInt(status.Number, 10) != q.Expected.Review.NativeID {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	// Failed land receipts omit the candidate. The saved sent request and
	// exact repo, operation, request ID and Review above bind the refusal.
	if status.State == "failed" && status.ErrorCode == "ABORTED" && status.ErrorReason == "MERGE_CONFLICT" &&
		!status.Queued && status.Tip == "" && (status.Head == "" || status.Head == q.Expected.Head.ID) &&
		(status.Revision == 0 || strconv.FormatInt(status.Revision, 10) == q.Expected.Token) {
		return a.result(q, codeapi.MergeRejected), nil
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
	if err := a.r.read(ctx, &review, "review", "show", q.Expected.Review.NativeID); err != nil {
		return codeapi.MergeResult{}, err
	}
	if review.Schema != "scion.cli.review/v1" || review.Repo != a.task.Scope || review.Number != status.Number || review.Revision != status.Revision || review.Head != status.Head || review.Target != q.Expected.Target.Branch.Name {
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
		var core struct {
			Schema, Repo, State, Tip string
			RequestID                string `json:"request_id"`
		}
		if err := a.r.read(ctx, &core, "land", "--status", cv.RequestID); err != nil {
			return codeapi.MergeResult{}, err
		}
		if core.Schema != "scion.cli.land-status/v1" || core.Repo != a.task.Scope || core.RequestID != cv.RequestID {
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
	if err := a.r.read(ctx, &history, "log", review.Landed, "-n", "1"); err != nil {
		return codeapi.MergeResult{}, err
	}
	if history.Schema != "scion.cli.log/v1" || len(history.Entries) != 1 || history.Entries[0].ID != review.Landed || len(history.Entries[0].Parents) != 2 || history.Entries[0].Parents[1] != q.Expected.Head.ID || !scionCodeID(history.Entries[0].Parents[0]) {
		return codeapi.MergeResult{}, codeapi.ErrConflict
	}
	r := a.result(q, codeapi.MergeApplied)
	r.TargetBefore = codeapi.VersionRef{Repository: a.r.binding.Repository, ID: history.Entries[0].Parents[0]}
	result := codeapi.VersionRef{Repository: a.r.binding.Repository, ID: review.Landed}
	r.Result = &result
	return r, nil
}
