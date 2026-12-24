package collaboration

import (
	"context"
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/identity"
)

// DeliverySubmissionInput is one author report. Platform identities and exact
// intermediate receipts are recovered by the original delivery steps.
type DeliverySubmissionInput struct {
	Paths            []string              `json:"paths,omitempty"`
	Message          string                `json:"message,omitempty"`
	CheckedDigest    string                `json:"checked_digest,omitempty"`
	Commit           string                `json:"commit,omitempty"`
	Changes          []string              `json:"changes"`
	AuthorChecks     []taskapi.AuthorCheck `json:"author_checks,omitempty"`
	Unverified       []string              `json:"unverified,omitempty"`
	VerificationRefs []string              `json:"verification_refs"`
	Notes            []string              `json:"notes,omitempty"`
	Review           struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"review"`
	SupersedesDeliveryID string `json:"supersedes_delivery_id,omitempty"`
}

type DeliverySubmission struct {
	Proof           *DeliveryProofFailure   `json:"proof_failure,omitempty"`
	Managed         *CommitIntent           `json:"managed,omitempty"`
	ID              string                  `json:"id"`
	Author          identity.MemberIdentity `json:"author"`
	Revision        uint64                  `json:"revision"`
	Input           DeliverySubmissionInput `json:"input"`
	TechnicalID     string                  `json:"technical_id,omitempty"`
	PublicationID   string                  `json:"publication_id"`
	ReviewRequestID string                  `json:"review_request_id"`
}

// State is a projection of original receipts, never a second progress journal.
type DeliverySubmissionView struct {
	DeliverySubmission
	State       string           `json:"state"`
	OperationID string           `json:"operation_id,omitempty"`
	Owner       string           `json:"owner"`
	Failure     *codeapi.Failure `json:"failure,omitempty"`
}

func submissionChildID(assignment, id, action string) string {
	sum := sha256.Sum256([]byte(assignment + "\x00" + id + "\x00" + action))
	return fmt.Sprintf("%x", sum[:16])
}

// MatchesDeliveryVersion compares the recorded author report. PR title and
// body belong to the separate review receipt, not the delivery.
func (s DeliverySubmission) MatchesDeliveryVersion(d DeliveryVersion) bool {
	if d.ID != s.ID || d.Author != s.Author || d.Revision < s.Revision ||
		d.RecordedBy != "agent:"+s.Author.AgentID+"/"+s.Author.MembershipID || d.Delivery.PublicationID != s.PublicationID {
		return false
	}
	report := DeliverySubmissionInput{
		Commit: d.Delivery.Commit, Changes: d.Delivery.Changes, AuthorChecks: d.Delivery.AuthorChecks,
		Unverified: d.Delivery.Unverified, VerificationRefs: d.Delivery.VerificationRefs, Notes: d.Delivery.Notes,
		Review: s.Input.Review, SupersedesDeliveryID: d.Supersedes,
	}
	return reflect.DeepEqual(canonicalSubmission(report), canonicalSubmission(s.report()))
}

func canonicalSubmission(in DeliverySubmissionInput) DeliverySubmissionInput {
	if len(in.Paths) == 0 {
		in.Paths = nil
	}
	d := canonicalDelivery(taskapi.Delivery{Commit: in.Commit, Changes: in.Changes, AuthorChecks: in.AuthorChecks, Unverified: in.Unverified, VerificationRefs: in.VerificationRefs, Notes: in.Notes})
	in.Changes, in.AuthorChecks, in.Unverified, in.VerificationRefs, in.Notes = d.Changes, d.AuthorChecks, d.Unverified, d.VerificationRefs, d.Notes
	return in
}

// ValidateManaged checks the author report before synchronizing a remote
// workspace. Runner admission still validates the complete native delta.
func (in DeliverySubmissionInput) ValidateManaged() error {
	if in.Commit != "" || len(in.Paths) > 256 {
		return taskapi.ErrInvalid
	}
	if in.CheckedDigest == "" && (len(in.AuthorChecks) > 0 || len(in.Unverified) == 0) {
		return rejected(taskapi.ErrInvalid, "checks_changed", "checked_digest", "Run status --check or report missing verification in unverified.", "")
	}
	return validateSubmission(canonicalSubmission(in))
}

func validateSubmission(in DeliverySubmissionInput) error {
	if in.Commit == "" {
		if len(in.Paths) > 0 && !boundedText(in.Message, 4096) || len(in.Paths) == 0 && in.Message != "" || strings.TrimSpace(in.Message) != in.Message {
			return taskapi.ErrInvalid
		}
	} else if !boundedText(in.Commit, 256) || strings.TrimSpace(in.Commit) != in.Commit || in.Commit == "HEAD" || in.Paths != nil || in.Message != "" || in.CheckedDigest != "" {
		return taskapi.ErrInvalid
	}
	if !boundedList(in.Changes, 256, in.Commit != "" || len(in.Paths) > 0) || !boundedList(in.Unverified, 64, false) || !boundedList(in.Notes, 64, false) || in.SupersedesDeliveryID != "" && !codeText(in.SupersedesDeliveryID) {
		return taskapi.ErrInvalid
	}
	if !boundedText(in.Review.Title, 512) || !boundedText(in.Review.Body, 16384) {
		return rejected(taskapi.ErrInvalid, "review_text_invalid", "review", "Every submission, including supplemental verification, requires a nonblank title (up to 512 bytes) and body (up to 16384 bytes). Use pr.title and pr.body in the CLI.", "")
	}
	if !boundedList(in.VerificationRefs, 64, true) {
		return rejected(taskapi.ErrInvalid, "verification_refs_invalid", "delivery.verification_refs", "Include 1 to 64 nonblank verification_refs of at most 4096 bytes each, even when author_checks includes evidence.", "")
	}
	return validateAuthorChecks(taskapi.Delivery{Commit: in.Commit, AuthorChecks: in.AuthorChecks}, false)
}

// A prepared source has no worker commit. Its initial report must carry
// checks of the exact clean content before any review can be requested.
func (in DeliverySubmissionInput) preparedChecks() error {
	if len(in.Unverified) != 0 {
		return rejected(taskapi.ErrInvalid, "author_checks_incomplete", "delivery.unverified", "No submission saved. Resolve every unverified integration requirement before submitting. For a missing user decision, use collaboration question --help, save the question and end the turn. Read the directed answer, apply it and verify the result. Do not move requirements to notes or the PR description.", "")
	}
	if err := validateAuthorChecks(taskapi.Delivery{AuthorChecks: in.AuthorChecks}, true); err != nil {
		return rejected(taskapi.ErrInvalid, "author_checks_incomplete", "author_checks", "No submission saved. Verify the unchanged integration with status --check. Include checked_digest and at least one required passed check with evidence. Resolve failed or incomplete checks and unverified items before submitting.", "")
	}
	return nil
}

func (e Execution) submissionView(s DeliverySubmission) DeliverySubmissionView {
	v := DeliverySubmissionView{DeliverySubmission: s, State: "processing", Owner: "service", OperationID: s.PublicationID}
	if m := s.Managed; m != nil && m.Result == "" {
		v.OperationID = m.ID
		switch m.State {
		case "not_applied":
			v.State, v.Owner = "not_applied", "worker"
		case "unknown":
			v.State, v.Owner = "unknown", "operator"
		}
		return v
	}
	for _, d := range e.deliveryVersions() {
		if d.ID == s.ID {
			v.State, v.Owner, v.OperationID = "delivered", "lead", s.ID
			return v
		}
	}
	for _, p := range e.CodePublications {
		if p.Request.RequestID == s.PublicationID {
			v.Failure = p.Failure
			if p.State == "not_applied" {
				v.State, v.Owner = "not_applied", "worker"
				return v
			}
			if p.State != "published" || p.Receipt == nil {
				v.State, v.Owner = "unknown", "operator"
				return v
			}
			if p.Failure != nil && e.Error == "code_execution_requires_reconciliation" {
				v.Owner = "operator"
				return v
			}
			v.OperationID = s.ReviewRequestID
		}
	}
	for _, r := range e.CodeReviews {
		if r.Request.RequestID == s.ReviewRequestID {
			v.Failure = r.Failure
			if r.State == "not_applied" {
				v.State, v.Owner = "not_applied", "worker"
				return v
			}
			if r.State != "saved" || r.Snapshot == nil {
				v.State, v.Owner = "unknown", "operator"
				return v
			}
			if r.Failure != nil && e.Error == "code_execution_requires_reconciliation" {
				v.Owner = "operator"
				return v
			}
			v.OperationID = s.ID
			if c := s.Proof; c != nil {
				v.Failure = &c.Failure
				if c.RetryAt.IsZero() {
					v.State, v.Owner = "blocked", "operator"
				} else {
					v.State = "retrying"
				}
			}
		}
	}
	return v
}

// A saved, in-flight intent has no failed receipt to inspect. A pause
// or restoration changes the control generation and ends this projection.
func (e Execution) publishingSubmission() string {
	if !e.codingPhaseAllowed() || !e.acceptsBusinessUpdates() || len(e.DeliverySubmissions) == 0 || len(e.CodePublications) == 0 {
		return ""
	}
	s := e.DeliverySubmissions[len(e.DeliverySubmissions)-1]
	p := e.CodePublications[len(e.CodePublications)-1]
	if p.State == "pending" && p.ResumePhase != "" && p.Control == e.ControlRevision && p.Request.RequestID == s.PublicationID && p.Failure == nil {
		return s.PublicationID
	}
	return ""
}

func (e Execution) submissionViews() []DeliverySubmissionView {
	var out []DeliverySubmissionView
	check := e.publicationCheckIndex()
	review := e.reviewCheckID()
	for _, s := range e.DeliverySubmissions {
		v := e.submissionView(s)
		if check >= 0 && e.CodePublications[check].Request.RequestID == s.PublicationID || e.publishingSubmission() == s.PublicationID {
			v.State, v.Owner, v.OperationID = "processing", "service", s.PublicationID
		}
		if review != "" && review == s.ReviewRequestID {
			v.State, v.Owner, v.OperationID = "processing", "service", review
		}
		out = append(out, v)
	}
	return out
}
func (e Execution) activeDeliverySubmission() *DeliverySubmission {
	for i := len(e.DeliverySubmissions) - 1; i >= 0; i-- {
		s := &e.DeliverySubmissions[i]
		state := e.submissionView(*s).State
		if state != "delivered" && state != "not_applied" {
			return s
		}
	}
	return nil
}
func (e Execution) HasActiveDeliverySubmission() bool { return e.activeDeliverySubmission() != nil }

// A saved active intent closes coding. A definite not_applied receipt ends
// that intent; the original grants/controls still govern correcting its cause.
// Formal request_changes identifies a later attempt after successful delivery.
func (e Execution) submissionOwnsCoding() bool {
	if len(e.DeliverySubmissions) == 0 {
		return false
	}
	s := e.DeliverySubmissions[len(e.DeliverySubmissions)-1]
	return s.TechnicalID == e.TechnicalID && e.submissionView(s).State != "not_applied"
}
func submissionBusy(id string) error {
	return rejected(codeapi.ErrConflict, "delivery_submission_active", "submit_delivery", "The saved delivery submission owns managed publication, PR and delivery. End the worker turn; the service continues it. Preserve its original ID/body/revision; unresolved writes retain operator read-only recovery.", id)
}

// SubmitDelivery accepts only a durable business intent. It never calls the
// platform or waits for the caller's current Session/tools to exit.
func (r *Runner) SubmitDelivery(ctx context.Context, id string, worker identity.MemberIdentity, revision uint64, input DeliverySubmissionInput) error {
	if worker != r.assignment.Worker {
		return taskapi.ErrPermissionDenied
	}
	r.mu.Lock()
	saved := false
	for _, s := range r.record.DeliverySubmissions {
		if s.ID == id {
			saved = true
		}
	}
	supported := r.record.supportsSubmission() && r.definition.CodePolicy != nil && r.host.Code != nil
	r.mu.Unlock()
	if !supported {
		return codeapi.ErrUnsupported
	}
	// Host admission may read manager-owned controls/tools. Never acquire its
	// lock beneath Runner.mu; the original step rechecks before remote writing.
	if !saved && !r.ManagedCommit() && r.host.CheckTechnical != nil {
		if err := r.host.CheckTechnical(); err != nil {
			return err
		}
	}
	var delta *codeapi.Changes
	if !saved && r.ManagedCommit() {
		if current := r.Snapshot().Revision; revision == 0 || revision != current {
			return codeRevisionRejected(revision, current, id)
		}
		changes, err := r.WorkspaceChanges(ctx)
		if err != nil {
			return err
		}
		delta = &changes
	}
	return r.submitDelivery(id, worker, revision, input, delta)
}

// A committed but unpublished head has no dirty paths. Only the immediately
// preceding definitive refusal permits a fresh publication of that exact head.
// Admission and journal recovery must prove the same link.
func (e Execution) rejectedPublicationHead(prior []DeliverySubmission, next DeliverySubmission) bool {
	if len(prior) == 0 || next.Managed == nil || len(next.Managed.Changes.Files) != 0 || len(next.Input.Changes) == 0 {
		return false
	}
	prev := prior[len(prior)-1]
	if prev.Managed == nil || prev.Managed.State != "committed" || prev.Managed.Result != next.Managed.Changes.Parent ||
		prev.Author != next.Author || prev.TechnicalID != next.TechnicalID || prev.supersedes() != next.supersedes() || prev.Revision >= next.Revision {
		return false
	}
	for _, p := range e.CodePublications {
		if p.Request.RequestID == prev.PublicationID {
			return p.State == "not_applied" && p.Receipt == nil && p.Request.ExpectedHead.ID == prev.Managed.Result
		}
	}
	return false
}

func (r *Runner) submitDelivery(id string, worker identity.MemberIdentity, revision uint64, input DeliverySubmissionInput, delta *codeapi.Changes) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if worker != r.assignment.Worker {
		return taskapi.ErrPermissionDenied
	}
	if !r.record.supportsSubmission() || r.definition.CodePolicy == nil || r.host.Code == nil || r.host.Code.Reviews == nil {
		return codeapi.ErrUnsupported
	}
	if _, ok := r.host.Code.Repository.(codeapi.WorkspaceInspector); !ok {
		return codeapi.ErrUnsupported
	}
	input = canonicalSubmission(input)
	for _, s := range r.record.DeliverySubmissions {
		if s.ID == id {
			if s.Author != worker || s.Revision != revision || !reflect.DeepEqual(s.Input, input) {
				// Only an admitted revision of the current delivery can use
				// a new ID. A lost response still belongs to its saved intent.
				if s.Author == worker && id == r.record.DeliveryID && r.record.TechnicalID != "" &&
					r.record.Revision == revision && r.record.Error == "" && !r.record.HasActiveDeliverySubmission() {
					if err := r.technicalSafety(id); err != nil {
						return err
					}
					return rejected(codeapi.ErrConflict, "delivery_id_reused", "operation_id", "This ID belongs to the earlier delivery. No revision saved. For the admitted request_changes use a new submit_delivery --id distinct from both the delivery and request IDs. Keep the original ID, body and revision for exact retries only.", id)
				}
				return codeapi.ErrConflict
			}
			if r.record.Error == "execution_persistence_unavailable" {
				return codeapi.ErrConflict
			}
			return nil
		}
	}
	if r.ManagedCommit() != (input.Commit == "") {
		return rejected(taskapi.ErrInvalid, "delivery_mode", "commit", "Read status.managed_commit and submit_delivery --help. Managed workers supply paths and message without commit IDs. Legacy executions require the exact commit.", "")
	}
	if err := validateSubmission(input); err != nil {
		return err
	}
	if revision == 0 || revision != r.record.Revision {
		return codeRevisionRejected(revision, r.record.Revision, id)
	}
	if r.record.HasActiveDeliverySubmission() {
		return submissionBusy(id)
	}
	if err := r.technicalSafety(id); err != nil {
		return err
	}
	if id != "" && id == r.record.TechnicalID {
		return rejected(codeapi.ErrConflict, "technical_request_id_reused", "operation_id", "This ID identifies the original request_changes. No submission was saved. Keep the request and use a distinct submit_delivery --id for the response.", id)
	}
	if !codeText(id) || r.record.idUsed(id) || !r.active() || !r.record.codingPhaseAllowed() || !r.codeAllowed() || r.record.LocalSettled || r.record.FinishID != "" || r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || r.preparationDone != nil || !r.preparationMatches(r.record.CodePreparation) || r.record.CodePreparation.Receipt == nil {
		return codeapi.ErrConflict
	}
	supersedes := input.SupersedesDeliveryID
	if r.ManagedCommit() && supersedes == "" {
		supersedes = r.record.DeliveryID
	}
	if supersedes != r.record.DeliveryID {
		return codeapi.ErrConflict
	}
	if r.record.Delivery != nil {
		if r.record.TechnicalID == "" || len(r.record.TechnicalRequests) == 0 {
			return codeapi.ErrConflict
		}
		q := r.record.TechnicalRequests[len(r.record.TechnicalRequests)-1]
		if q.ID != r.record.TechnicalID || q.DeliveryID != supersedes || q.Seq == 0 || q.Kind == "rework" && r.record.Delivery.Commit == input.Commit {
			return codeapi.ErrConflict
		}
	}
	if len(r.record.DeliverySubmissions) >= 32 || len(r.record.CodePublications) >= 32 || len(r.record.CodeReviews) >= 32 || len(r.record.deliveryVersions()) >= 32 {
		return ErrCapacity
	}
	s := DeliverySubmission{ID: id, Author: worker, Revision: revision, Input: input, TechnicalID: r.record.TechnicalID, PublicationID: submissionChildID(r.assignment.ID, id, "publication"), ReviewRequestID: submissionChildID(r.assignment.ID, id, "review")}
	reusePublication := false
	if r.ManagedCommit() {
		if delta == nil || delta.Parent != r.record.commitParent() {
			return codeapi.ErrConflict
		}
		if err := validateDelta(input, *delta); err != nil {
			return err
		}
		s.Managed = &CommitIntent{Supersedes: supersedes, ID: submissionChildID(r.assignment.ID, id, "commit"), Changes: *delta, State: "ready"}
		if r.record.idUsed(s.Managed.ID) || s.Managed.ID == id {
			return codeapi.ErrConflict
		}
		if len(delta.Files) == 0 {
			s.Managed.State, s.Managed.Result = "committed", delta.Parent
			if r.preparedIntegration() && supersedes == "" && delta.Parent == r.record.CodePreparation.Request.Base.ID {
				if err := input.preparedChecks(); err != nil {
					return err
				}
				s.Managed.State = "prepared"
			} else if !r.record.rejectedPublicationHead(r.record.DeliverySubmissions, s) {
				if r.record.Delivery == nil || r.record.TechnicalRequests[len(r.record.TechnicalRequests)-1].Kind != "verification" || delta.Parent != r.record.Delivery.Commit {
					return scopeMismatch()
				}
				// Only a supplemental report reuses an existing publication.
				reusePublication = true
				s.PublicationID = r.record.Delivery.PublicationID
			}
		}
	}
	if s.PublicationID == id || s.ReviewRequestID == id || !reusePublication && r.record.idUsed(s.PublicationID) || r.record.idUsed(s.ReviewRequestID) {
		return codeapi.ErrConflict
	}
	next := cloneExecution(r.record)
	next.DeliverySubmissions = append(next.DeliverySubmissions, s)
	return r.commitTechnical(next)
}

// This private capability is only constructed by the Runner's step owner. It
// does not reopen coding/tool admission and is rechecked by each original step.
type deliveryStepKey struct{}
type deliveryStep struct {
	runner *Runner
	id     string
}

func (r *Runner) deliveryStepAllowed(ctx context.Context, id, action string) bool {
	s := r.record.activeDeliverySubmission()
	if s == nil {
		return !r.ManagedCommit() && !r.record.submissionIDUsed(id)
	}
	c, _ := ctx.Value(deliveryStepKey{}).(deliveryStep)
	if c.runner != r || c.id != s.ID || s.TechnicalID != r.record.TechnicalID || s.supersedes() != r.record.DeliveryID {
		return false
	}
	switch action {
	case "publication":
		return id == s.PublicationID
	case "review":
		return id == s.ReviewRequestID
	case "delivery":
		return id == s.ID
	}
	return false
}
func (e Execution) submissionIDUsed(id string) bool {
	for _, s := range e.DeliverySubmissions {
		if s.Managed != nil && s.Managed.ID == id || s.ID == id || s.PublicationID == id || s.ReviewRequestID == id {
			return true
		}
	}
	return false
}

// advanceDeliverySubmission owns at most ONE original side-effecting step per
// dispatch. Existing pending requests are never invoked here again: only read-only
// inspection of the original request can resolve an uncertain write.
func (r *Runner) advanceDeliverySubmission(ctx context.Context) error {
	if !r.submissionMu.TryLock() {
		codetiming.Gate(ctx, "submission_busy")
		return nil
	}
	defer r.submissionMu.Unlock()
	defer func() {
		e := r.Snapshot()
		if len(e.DeliverySubmissions) == 0 || r.host.Attention == nil {
			return
		}
		s := e.DeliverySubmissions[len(e.DeliverySubmissions)-1]
		if e.submissionView(s).State == "not_applied" {
			_ = r.host.Attention(ctx, e)
		}
	}()
	r.mu.Lock()
	current := r.record.activeDeliverySubmission()
	if current == nil {
		r.mu.Unlock()
		codetiming.Gate(ctx, "submission_inactive")
		return nil
	}
	if !r.active() || !r.record.codingPhaseAllowed() || !r.codeAllowed() || r.record.LocalSettled || r.record.TechnicalID != current.TechnicalID || r.record.DeliveryID != current.supersedes() || r.preparationDone != nil {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	if err := r.technicalSafety(current.ID); err != nil {
		r.mu.Unlock()
		return err
	}
	snapshot := cloneExecution(r.record)
	s := *snapshot.activeDeliverySubmission()
	r.mu.Unlock()
	if r.host.CheckDeliverySubmission != nil {
		if err := r.host.CheckDeliverySubmission(ctx, snapshot); err != nil {
			return err
		}
	}
	if s.Managed != nil && s.Managed.Result == "" {
		return r.advanceCommit(ctx, s)
	}
	report := s.report()
	use := context.WithValue(ctx, deliveryStepKey{}, deliveryStep{r, s.ID})
	for _, p := range snapshot.CodePublications {
		if p.Request.RequestID == s.PublicationID {
			if p.State == "not_applied" {
				return publicationRejection(s.PublicationID)
			}
			if p.State != "published" || p.Receipt == nil {
				return publicationUnknown(s.PublicationID, codeapi.ErrOutcomeUnknown)
			}
			for _, v := range snapshot.CodeReviews {
				if v.Request.RequestID == s.ReviewRequestID {
					if v.State == "not_applied" {
						return reviewRejection(s.ReviewRequestID)
					}
					if v.State != "saved" || v.Snapshot == nil {
						return reviewUnknown(s.ReviewRequestID, codeapi.ErrOutcomeUnknown)
					}
					return r.DeliverReferences(use, s.ID, "agent:"+s.Author.AgentID+"/"+s.Author.MembershipID, snapshot.Revision, s.supersedes(), DeliveryReferences{PublicationID: s.PublicationID, ReviewRequestID: s.ReviewRequestID, Commit: report.Commit, Changes: report.Changes, AuthorChecks: report.AuthorChecks, Unverified: s.Input.Unverified, VerificationRefs: s.Input.VerificationRefs, Notes: s.Input.Notes})
				}
			}
			return r.Review(use, s.ReviewRequestID, s.Author, snapshot.Revision, ReviewInput{PublicationID: s.PublicationID, Title: s.Input.Review.Title, Body: s.Input.Review.Body})
		}
	}
	return r.PublishCommit(use, s.PublicationID, s.Author, snapshot.Revision, report.Commit)
}

func (e Execution) validateSubmissions() error {
	if len(e.DeliverySubmissions) > 32 || len(e.DeliverySubmissions) > 0 && !e.supportsSubmission() {
		return taskapi.ErrInvalid
	}
	if e.ManagedCommit && (e.Version != reviewedExecutionVersion) {
		return taskapi.ErrInvalid
	}
	parent := ""
	if e.CodePreparation != nil {
		parent = e.CodePreparation.Request.Base.ID
	}
	ids := map[string]bool{}
	active := 0
	for i, s := range e.DeliverySubmissions {
		if (s.Managed != nil) != e.ManagedCommit || e.ManagedCommit != (s.Input.Commit == "") {
			return taskapi.ErrInvalid
		}
		if m := s.Managed; m != nil {
			if s.Input.SupersedesDeliveryID != "" && s.Input.SupersedesDeliveryID != m.Supersedes || m.ID != submissionChildID(e.Assignment.ID, s.ID, "commit") || ids[m.ID] || m.Changes.Parent != parent || validateDelta(s.Input, m.Changes) != nil {
				return taskapi.ErrInvalid
			}
			ids[m.ID] = true
			switch m.State {
			case "ready", "pending", "unknown", "not_applied":
				if m.Result != "" || len(m.Changes.Files) == 0 {
					return taskapi.ErrInvalid
				}
			case "prepared":
				if s.supersedes() != "" || s.TechnicalID != "" || len(m.Changes.Files) != 0 || e.CodePreparation == nil || m.Result != e.CodePreparation.Request.Base.ID || m.Result != parent || s.Input.preparedChecks() != nil {
					return taskapi.ErrInvalid
				}
			case "committed":
				if !codeText(m.Result) || (m.Result == parent) != (len(m.Changes.Files) == 0) {
					return taskapi.ErrInvalid
				}
				parent = m.Result
			default:
				return taskapi.ErrInvalid
			}
		}
		reuse := s.Managed != nil && s.Managed.State != "prepared" && len(s.Managed.Changes.Files) == 0 && !e.rejectedPublicationHead(e.DeliverySubmissions[:i], s)
		if reuse {
			found := false
			for _, d := range e.deliveryVersions() {
				if d.ID == s.supersedes() && d.Delivery.Commit == s.Managed.Result && d.Delivery.PublicationID == s.PublicationID && d.Author == s.Author && d.Revision <= s.Revision {
					found = true
					break
				}
			}
			if !found || !ids[s.PublicationID] {
				return taskapi.ErrInvalid
			}
		}
		if !codeText(s.ID) || s.Author != e.Assignment.Worker || s.Revision == 0 || s.Revision > e.Revision || validateSubmission(s.Input) != nil || !reuse && s.PublicationID != submissionChildID(e.Assignment.ID, s.ID, "publication") || s.ReviewRequestID != submissionChildID(e.Assignment.ID, s.ID, "review") {
			return taskapi.ErrInvalid
		}
		reserved := []string{s.ID, s.ReviewRequestID}
		if !reuse {
			reserved = append(reserved, s.PublicationID)
		}
		for _, id := range reserved {
			if ids[id] {
				return taskapi.ErrInvalid
			}
			ids[id] = true
		}
		if state := e.submissionView(s).State; state != "delivered" && state != "not_applied" {
			active++
		}
		other := e
		other.CodePublications = nil
		other.CodeReviews = nil
		other.DeliveryVersions = nil
		if other.DeliveryID == s.ID {
			other.DeliveryID = ""
			other.Delivery = nil
		}
		publications, reviews, deliveries := 0, 0, 0
		for _, p := range e.CodePublications {
			if p.Request.RequestID != s.PublicationID {
				other.CodePublications = append(other.CodePublications, p)
				continue
			}
			publications++
			if p.Receipt != nil && p.Receipt.PreparedFrom != e.preparedFrom(s.PublicationID) {
				return taskapi.ErrInvalid
			}
			if p.Assignment != e.Assignment || s.report().Commit == "" || p.Request.ExpectedHead.ID != s.report().Commit || !reuse && p.Revision < s.Revision || reuse && (p.State != "published" || p.Receipt == nil) {
				return taskapi.ErrInvalid
			}
		}
		for _, r := range e.CodeReviews {
			if r.Request.RequestID != s.ReviewRequestID {
				other.CodeReviews = append(other.CodeReviews, r)
				continue
			}
			reviews++
			if r.Request.Publication.PreparedFrom != e.preparedFrom(s.PublicationID) {
				return taskapi.ErrInvalid
			}
			if publications != 1 || r.Assignment != e.Assignment || r.Input != (ReviewInput{PublicationID: s.PublicationID, Title: s.Input.Review.Title, Body: s.Input.Review.Body}) || r.Request.Publication.RequestID != s.PublicationID || r.Request.Publication.Head.Version.ID != s.report().Commit || r.Request.Title != s.Input.Review.Title || r.Request.Body != s.Input.Review.Body || r.Revision < s.Revision {
				return taskapi.ErrInvalid
			}
		}
		for _, d := range e.deliveryVersions() {
			if d.ID != s.ID {
				other.DeliveryVersions = append(other.DeliveryVersions, d)
				continue
			}
			deliveries++
			if publications != 1 || reviews != 1 || !s.MatchesDeliveryVersion(d) {
				return taskapi.ErrInvalid
			}
		}
		if c := s.Proof; c != nil && (reviews != 1 || deliveries != 0 || e.submissionView(s).OperationID != s.ID || !c.valid()) {
			return taskapi.ErrInvalid
		}
		if reuse && publications != 1 || publications > 1 || reviews > 1 || deliveries > 1 {
			return taskapi.ErrInvalid
		}
		for _, id := range []string{s.ID, s.PublicationID, s.ReviewRequestID} {
			if other.operationIDUsed(id) {
				return taskapi.ErrInvalid
			}
		}
		if s.TechnicalID != "" {
			found := false
			for _, q := range e.TechnicalRequests {
				if q.ID == s.TechnicalID && q.DeliveryID == s.supersedes() && (!reuse || q.Kind == "verification") {
					found = true
				}
			}
			if !found {
				return taskapi.ErrInvalid
			}
		} else if s.supersedes() != "" || reuse {
			return taskapi.ErrInvalid
		}
	}
	if active > 1 {
		return taskapi.ErrInvalid
	}
	return nil
}

// Called only inside an original code I/O reservation, without Runner locks.
func (r *Runner) checkSubmissionWorkspace(ctx context.Context) error {
	r.mu.Lock()
	s := r.record.activeDeliverySubmission()
	if s == nil || r.record.CodePreparation == nil {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	commit := s.report().Commit
	request := r.record.CodePreparation.Request
	r.mu.Unlock()
	workspace, ok := r.host.Code.Repository.(codeapi.WorkspaceInspector)
	if !ok {
		return codeapi.ErrUnsupported
	}
	observed, err := workspace.InspectWorkspace(ctx, request)
	if err != nil {
		return err
	}
	if observed.Version.Repository != request.Branch.Repository || observed.Version.ID != commit || !freshCode(observed.ObservedAt) {
		return codeapi.ErrConflict
	}
	return nil
}

// Reuse the original idempotent formal-input owner after delivery persistence,
// including after a lost notification response or restart. No platform writes.
func (r *Runner) notifyDeliverySubmission(ctx context.Context, e Execution) error {
	if e.Error == "execution_persistence_unavailable" || r.host.DeliveryReady == nil {
		return nil
	}
	for _, s := range e.DeliverySubmissions {
		if s.ID == e.DeliveryID {
			return r.host.DeliveryReady(ctx, e)
		}
	}
	return nil
}

// Only the original service submission may clear a post-write block.
func (e Execution) canCheckSubmission() bool {
	return e.Phase == "blocked" && !e.Paused && !e.StopRequested && e.ControlPending == "" && e.PendingID == "" &&
		!e.LocalSettled && e.RecoveryFailure == nil && e.RenewalFailure == nil && e.ScopeFailure == nil &&
		!e.reviewPending() && !e.codeTransitionPending() && e.unresolvedMerge() == nil && e.TechnicalPending == "" && e.Claim != ""
}

func (e Execution) ownedSubmission() *DeliverySubmission {
	s := e.activeDeliverySubmission()
	if s == nil || s.Author != e.Assignment.Worker || s.TechnicalID != e.TechnicalID || s.supersedes() != e.DeliveryID {
		return nil
	}
	return s
}

// Only a saved pair on this submission can use live candidate inspection.
// Unknown writes and failed post-write checks keep their original owners.
func (e Execution) sealedReview() *CodeReview {
	s := e.ownedSubmission()
	if s == nil || e.pendingCommit() || e.publicationPending() {
		return nil
	}
	v, p := e.currentCodeReviewRecord(), e.currentCodePublication()
	if v == nil || v.Failure != nil || v.Request.RequestID != s.ReviewRequestID || p == nil || p.Failure != nil || p.Request.RequestID != s.PublicationID || v.Input.PublicationID != s.PublicationID {
		return nil
	}
	return v
}

func (e Execution) checkingSubmission() bool {
	return e.publicationCheckIndex() >= 0 || e.reviewCheckID() != ""
}

// Caller holds mu and the cancellable I/O slot. Drop mu only for the
// external checks. A concurrent control or another block always wins.
func (r *Runner) checkSubmissionAuthority(ctx context.Context, workspace bool) (unchanged bool, err error) {
	before := cloneExecution(r.record)
	r.mu.Unlock()
	if r.host.CheckTechnical != nil {
		err = r.host.CheckTechnical()
	}
	if err == nil && r.host.CheckDeliverySubmission != nil {
		err = r.host.CheckDeliverySubmission(ctx, before)
	}
	if err == nil && workspace {
		err = r.checkSubmissionWorkspace(ctx)
	}
	var grant taskapi.AuthorityObservation
	if err == nil {
		grant, err = r.host.Code.Authority.Observe(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: before.Claim})
	}
	r.mu.Lock()
	e := r.record
	if !e.canCheckSubmission() || r.externallyPaused.Load() || e.Error != before.Error || e.ControlRevision != before.ControlRevision ||
		e.DeliveryID != before.DeliveryID || e.TechnicalID != before.TechnicalID || e.Assignment != before.Assignment || e.Claim != before.Claim ||
		workspace && !reflect.DeepEqual(e.ownedSubmission(), before.ownedSubmission()) {
		return false, codeapi.ErrConflict
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err == nil && !r.codeAllowed() {
		err = taskapi.ErrOwnershipLost
	}
	return true, err
}

// Keep the original operation visible even after automatic checks stop.
func (e Execution) submissionAuthorityCheck() *DeliverySubmissionView {
	if e.Phase != "blocked" || e.Error != "code_execution_requires_reconciliation" {
		return nil
	}
	s := e.activeDeliverySubmission()
	if s == nil {
		return nil
	}
	v := e.submissionView(*s)
	if v.Owner == "operator" && v.State == "processing" {
		return &v
	}
	return nil
}
