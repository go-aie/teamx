package collaboration

import (
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

// Progress is a read model, never admission or a second durable task state.
// Source times and owner revisions deliberately remain separate.
type Progress struct {
	RuntimeComplete   bool              `json:"runtime_complete"`
	Unclassified      int               `json:"unclassified"` // missing native facts cannot identify leaf vs container
	PendingAnswers    int               `json:"pending_answers"`
	OperatorItems     int               `json:"operator_items"`
	DispatchFreshness ProgressFreshness `json:"dispatch_freshness"`
	Tasks             []TaskProgress    `json:"tasks"`
	Counts            map[string]int    `json:"counts"`
	Total             int               `json:"total"`
	Cancelled         int               `json:"cancelled"` // settled not_planned tasks, excluded from Total
	Occupied          int               `json:"occupied"`
	Running           int               `json:"running"`
	Freshness         ProgressFreshness `json:"freshness"`
}
type ProgressFreshness struct {
	ObservedAt time.Time `json:"observed_at"`
	Complete   bool      `json:"complete"`
	Stale      bool      `json:"stale"`
	Error      string    `json:"error,omitempty"`
}
type ProgressReason struct {
	Code         string           `json:"code"`
	Impact       string           `json:"impact"`
	Owner        string           `json:"owner"`
	AssignmentID string           `json:"assignment_id,omitempty"`
	Task         *taskapi.TaskRef `json:"task_ref,omitempty"`
	QuestionRef  string           `json:"question_ref,omitempty"`
}
type ProgressNext struct {
	CodeReferences
	Owner        string                   `json:"owner"`
	Action       string                   `json:"action"`
	Task         taskapi.TaskRef          `json:"task_ref"`
	AssignmentID string                   `json:"assignment_id,omitempty"`
	Member       *identity.MemberIdentity `json:"member,omitempty"`
	PlatformID   string                   `json:"platform_id,omitempty"`
}
type ProgressNative struct {
	State         taskapi.State       `json:"state"`
	NativeState   string              `json:"native_state"`
	Claimed       bool                `json:"claimed"`
	ReviewPending bool                `json:"review_pending"`
	Handoff       *taskapi.Handoff    `json:"handoff,omitempty"`
	Checkpoint    *taskapi.Checkpoint `json:"checkpoint,omitempty"`
	ObservedAt    time.Time           `json:"observed_at"`
}
type ProgressDelivery struct {
	ID                  string `json:"id"`
	Commit              string `json:"commit"`
	Acceptance          string `json:"acceptance"`
	VersionVerified     bool   `json:"version_verified"`
	TestEvidence        string `json:"test_evidence"`
	RepeatsAssignmentID string `json:"repeats_assignment_id,omitempty"`
}
type ProgressAttempt struct {
	DeliveryID   string                  `json:"delivery_id,omitempty"`
	AssignmentID string                  `json:"assignment_id"`
	Attempt      int                     `json:"attempt"`
	Worker       identity.MemberIdentity `json:"worker"`
	Archived     bool                    `json:"archived"`
	Phase        string                  `json:"phase"`
	Commit       string                  `json:"commit,omitempty"`
	Error        string                  `json:"error,omitempty"`
}
type ProgressQuestion struct {
	AssignmentID string                  `json:"assignment_id"`
	Owner        identity.MemberIdentity `json:"owner"`
	ObjectRef    string                  `json:"object_ref"`
	UnitRef      string                  `json:"unit_ref"`
	ID           string                  `json:"id"`
	Seq          uint64                  `json:"seq"`
	Answered     bool                    `json:"answered"`
}
type ProgressBasis struct {
	ExecutionObservedAt time.Time             `json:"execution_observed_at"`
	Room                identity.RoomIdentity `json:"room"`
	JournalRevision     uint64                `json:"journal_revision"`
	ControlRevision     uint64                `json:"control_revision"`
	ExecutionRevision   uint64                `json:"execution_revision,omitempty"`
	ScopeObservedAt     time.Time             `json:"scope_observed_at"`
	ReadyObservedAt     time.Time             `json:"ready_observed_at"`
	RuntimeObservedAt   time.Time             `json:"runtime_observed_at"`
}
type TaskProgress struct {
	Code         *ProgressCode      `json:"code,omitempty"`
	Task         taskapi.TaskRef    `json:"task_ref"`
	Container    bool               `json:"container"`
	AssignmentID string             `json:"assignment_id,omitempty"`
	Attempt      int                `json:"attempt,omitempty"`
	Stage        string             `json:"stage"`
	RuntimeState string             `json:"runtime_state"`
	Native       *ProgressNative    `json:"native,omitempty"`
	Reasons      []ProgressReason   `json:"reasons"`
	Next         ProgressNext       `json:"next"`
	Delivery     *ProgressDelivery  `json:"delivery,omitempty"`
	Questions    []ProgressQuestion `json:"questions,omitempty"`
	History      []ProgressAttempt  `json:"history,omitempty"`
	Freshness    ProgressFreshness  `json:"freshness"`
	Basis        ProgressBasis      `json:"basis"`
}

// Public receipts from the original execution owner, never native authority
// handles or a second workflow state. Stage/Next retain their existing owner.
type ProgressCode struct {
	MergeCheck         *MergeCheck                `json:"merge_check,omitempty"`
	HandoffEvidence    *HandoffEvidence           `json:"handoff_evidence,omitempty"`
	MergeMode          SubtaskMergeMode           `json:"merge_mode"`
	Completion         *CompletionView            `json:"completion,omitempty"`
	FinalAuthorization *FinalMergeAuthorization   `json:"final_authorization,omitempty"`
	Bindings           codeapi.Bindings           `json:"bindings"`
	Preparation        *PreparationView           `json:"preparation,omitempty"`
	Publications       []PublicationView          `json:"publications,omitempty"`
	Reviews            []ReviewView               `json:"reviews,omitempty"`
	Transitions        []CodeTransitionView       `json:"transitions,omitempty"`
	Observation        *codeapi.ReviewObservation `json:"observation,omitempty"`
	Merges             []MergeView                `json:"merges,omitempty"`
	LocalSettled       bool                       `json:"local_settled"`
}

// DispatchDecision is recorded by the existing dispatch owner, including remote
// dependency-version verification. Reading Progress never queries the provider.
type DispatchDecision struct {
	Task       taskapi.TaskRef `json:"task_ref"`
	Code       string          `json:"code"`
	ObservedAt time.Time       `json:"observed_at"`
}
type TurnFailure struct {
	Turn         uint64
	WorkID, Code string
}

type ProgressInput struct {
	TurnFailures                     map[identity.MemberIdentity]TurnFailure
	DispatchDisabled                 bool
	DispatchError                    string
	Definition                       Definition
	Scope                            taskapi.Observation
	Assignments                      []Assignment // original journal order, including archived attempts
	Executions                       []Execution
	Runtime                          map[identity.MemberIdentity]string
	RuntimeObservedAt                time.Time
	Questions                        []ProgressQuestion // already filtered by the caller's visibility rules
	Dispatch                         []DispatchDecision
	ReadyAt                          time.Time
	SourceError                      string
	LeadToolReason                   string // bounded classification from the Room tool binding owner
	JournalRevision, ControlRevision uint64
	DispatchPaused, Paused, Ended    bool
	Stopped                          []taskapi.TaskRef
	Now                              time.Time
}

func ProjectProgress(in ProgressInput) Progress {
	type operatorItem struct {
		Task                 taskapi.TaskRef
		AssignmentID, Action string
	}
	operatorItems := map[operatorItem]bool{}
	out := Progress{Tasks: []TaskProgress{}, Counts: map[string]int{}, RuntimeComplete: true}
	// The caller supplies the observation clock; projecting never reads time.
	now := in.Now
	facts := map[taskapi.TaskRef]taskapi.Task{}
	complete := in.Scope.Root == in.Definition.Root && !in.Scope.Truncated && len(in.Scope.Tasks) == len(in.Definition.Tasks)
	for _, t := range in.Scope.Tasks {
		if _, ok := facts[t.Ref]; ok || !slices.Contains(in.Definition.Tasks, t.Ref) {
			complete = false
		}
		facts[t.Ref] = t
	}
	out.Freshness = ProgressFreshness{ObservedAt: in.Scope.ObservedAt, Complete: complete, Stale: !complete || !freshProgressTime(now, in.Scope.ObservedAt) || in.SourceError != "", Error: in.SourceError}
	out.DispatchFreshness = ProgressFreshness{ObservedAt: in.ReadyAt, Complete: !in.ReadyAt.IsZero(), Stale: !freshProgressTime(now, in.ReadyAt) || in.DispatchPaused || in.DispatchDisabled || in.Paused || in.Ended, Error: in.DispatchError}
	seenWorkers := map[identity.MemberIdentity]bool{}
	for _, a := range in.Assignments {
		if a.Phase == "archived" {
			continue
		}
		out.Occupied++
		if seenWorkers[a.Worker] {
			continue
		}
		seenWorkers[a.Worker] = true
		state := in.Runtime[a.Worker]
		if state == "running" {
			out.Running++
		}
		if state == "" || state == "unknown" {
			out.RuntimeComplete = false
		}
	}
	runs := map[string]Execution{}
	for _, e := range in.Executions {
		runs[e.Assignment.ID] = e
	}
	for _, ref := range in.Definition.Tasks {
		p := TaskProgress{Task: ref, Stage: "unknown", RuntimeState: "unknown", Reasons: []ProgressReason{}, Freshness: out.Freshness,
			Next: ProgressNext{Owner: "none", Action: "none", Task: ref}, Basis: ProgressBasis{Room: in.Definition.Lead.RoomIdentity, JournalRevision: in.JournalRevision, ControlRevision: in.ControlRevision, ScopeObservedAt: in.Scope.ObservedAt, ReadyObservedAt: in.ReadyAt, RuntimeObservedAt: in.RuntimeObservedAt}}
		fact, exists := facts[ref]
		if exists {
			p.Container = fact.Kind == "epic"
			for _, t := range in.Scope.Tasks {
				if t.Parent != nil && *t.Parent == ref {
					p.Container = true
				}
			}
			p.Native = &ProgressNative{State: fact.State, NativeState: fact.NativeState, Claimed: fact.Claimed, ReviewPending: fact.AwaitingIndependentReview || fact.Handoff != nil && fact.State != taskapi.Completed, Handoff: fact.Handoff, Checkpoint: fact.Checkpoint, ObservedAt: in.Scope.ObservedAt}
		}
		add := func(code, impact, owner string) {
			p.Reasons = append(p.Reasons, ProgressReason{Code: code, Impact: impact, Owner: owner, AssignmentID: p.AssignmentID})
		}
		next := func(owner, action string) {
			p.Next = ProgressNext{Owner: owner, Action: action, AssignmentID: p.AssignmentID, Task: ref}
		}
		var selected *Assignment
		active, attempt := 0, 0
		for i := range in.Assignments {
			a := &in.Assignments[i]
			if a.Task != ref {
				continue
			}
			attempt++
			e, has := runs[a.ID]
			h := ProgressAttempt{AssignmentID: a.ID, Attempt: attempt, Worker: a.Worker, Archived: a.Phase == "archived", Phase: a.Phase}
			if has && e.Assignment.Task == a.Task && e.Assignment.Worker == a.Worker {
				h.Phase = e.Phase
				if e.Error != "" && !e.checkingSubmission() {
					h.Error = "execution_error"
				}
				if e.RenewalFailure != nil {
					h.Error = "renewal_" + e.RenewalFailure.Reason
				}
				if e.Delivery != nil {
					h.Commit = e.Delivery.Commit
					h.DeliveryID = e.DeliveryID
				}
			}
			p.History = append(p.History, h)
			if a.Phase != "archived" {
				active++
				selected = a
				p.Attempt = attempt
			} else if active == 0 {
				selected = a
				p.Attempt = attempt
			}
		}
		// Once the task stop is cleared, a released attempt belongs only to
		// history. Project current readiness until dispatch binds a new worker.
		if selected != nil && selected.Phase == "archived" && fact.State == taskapi.Open && !in.Ended && !slices.Contains(in.Stopped, ref) {
			last := runs[selected.ID]
			if last.Assignment.Task == ref && last.Assignment.Worker == selected.Worker && last.Phase == "released" && last.LocalSettled {
				selected, p.Attempt = nil, 0
			}
		}
		var e Execution
		hasRun := false
		if selected != nil {
			p.AssignmentID = selected.ID
			e, hasRun = runs[selected.ID]
			if hasRun && (e.Assignment.Task != ref || e.Assignment.Worker != selected.Worker) {
				active = 2
				hasRun = false
			}
			p.RuntimeState = in.Runtime[selected.Worker]
			if p.RuntimeState == "" {
				p.RuntimeState = "unknown"
			}
			if selected.Phase == "archived" {
				p.RuntimeState = "retired"
			}
			p.Basis.ExecutionRevision = e.Revision
			p.Basis.ExecutionObservedAt = e.ObservedAt
		}
		if active > 1 {
			// There is no current owner to select when identities conflict.
			p.AssignmentID = ""
			p.Attempt = 0
			p.RuntimeState = "unknown"
			p.Basis.ExecutionRevision = 0
			p.Basis.ExecutionObservedAt = time.Time{}
			hasRun = false
		}
		if hasRun && in.Definition.CodePolicy != nil {
			mode, _ := in.Definition.EffectiveCodeMergeMode(e.Assignment.Task)
			p.Code = &ProgressCode{MergeMode: mode, Completion: e.completionView(), FinalAuthorization: e.FinalAuthorization, Bindings: in.Definition.CodePolicy.Bindings,
				Preparation: e.preparationView(), Publications: e.publicationViews(), Reviews: e.reviewViews(), Transitions: e.transitionViews(),
				Observation: e.CodeReviewObservation, MergeCheck: e.currentMergeCheck(), Merges: e.mergeViews(), LocalSettled: e.LocalSettled}
		}
		if hasRun && e.Delivery != nil {
			p.Delivery = &ProgressDelivery{ID: e.DeliveryID, Commit: e.Delivery.Commit, Acceptance: "pending", VersionVerified: e.Verification != nil && e.Verification.Commit == e.Delivery.Commit && e.Verification.Base == e.Delivery.Base, TestEvidence: "author_reported"}
			if len(e.Delivery.VerificationRefs) == 0 {
				p.Delivery.TestEvidence = "unknown"
			}
			if a := e.currentAcceptance(); a != nil {
				p.Delivery.Acceptance = a.Decision
				for _, c := range a.Checks {
					if c.Source == "independent_execution" && c.Result == "passed" {
						p.Delivery.TestEvidence = "reviewer_reported_independent"
					}
				}
			}
			if in.Definition.CodePolicy == nil && len(e.Acceptances) == 0 && e.BusinessCompleted() && e.AcceptedBy != "" {
				p.Delivery.Acceptance = "legacy_completed"
			}
			if e.completedCodeBasis(in.Definition) && e.CodeCompletion != nil && e.FinishReceipts[string(e.CodeCompletion.Request.RequestID)].Basis.Kind == "automatic" {
				p.Delivery.Acceptance = "automatic_completed"
				p.Delivery.TestEvidence = "author_reported"
			}
			for _, h := range p.History {
				if h.AssignmentID == p.AssignmentID {
					break
				}
				if h.Commit == e.Delivery.Commit {
					p.Delivery.RepeatsAssignmentID = h.AssignmentID
				}
			}
		}
		finishBlocked := false
		reviewNext := func(clock time.Time) {
			if n := e.CodeReviewNext(in.Definition, clock); n != nil {
				next(n.Owner, n.Action)
				p.Next.CodeReferences = n.References()
				for _, reason := range n.Reasons {
					switch reason {
					case "platform_access_denied", "post_merge_verification_failed", "local_cleanup_failed", "completion_inspection_failed", "completion_preflight_failed":
						finishBlocked = true
					}
					add(reason, "blocks_completion", n.Owner)
				}
			}
		}
		checkingAuthority := hasRun && in.Definition.CodePolicy != nil && (e.checkingAuthority(now) || e.submissionAuthorityCheck() != nil && e.reviewCheckID() != "")
		switch {
		case active > 1:
			add("identity_conflict", "blocks_execution", "operator")
			next("operator", "inspect_conflicting_assignments")
		case !exists:
			add("task_observation_missing", "blocks_conclusion", "external")
			next("external", "refresh_source")
		case checkingAuthority:
			p.Stage = "checking_authority"
			reviewNext(now)
		case hasRun && e.publishingSubmission() != "":
			p.Stage = "submitting_delivery"
			reviewNext(now)
		case hasRun && e.publicationCheckIndex() >= 0:
			p.Stage = "checking_publication"
			reviewNext(now)
		case hasRun && in.Definition.CodePolicy != nil && e.technicalRecovery():
			p.Stage = "rework_pending"
			reviewNext(now)
		case hasRun && e.TechnicalPending != "" && e.TechnicalAttempts >= 3:
			p.Stage = "needs_check"
			reviewNext(now)
		case hasRun && (e.liveReviewID != "" || e.reviewCheckID() != "" || e.liveCommitID != ""):
			p.Stage = "submitting_delivery"
			reviewNext(now)
		case hasRun && (e.Phase == "claim_unknown" || e.Phase == "outcome_unknown" || (e.codeTransitionUnknown() && e.liveFinishID == "") || e.pendingCommit() || e.publicationPending() || e.reviewPending() || e.PendingActionUnresolved() && e.Phase != "finalizing" && e.Phase != "stopping" && !e.CodingEnded()):
			add(e.unresolvedWriteReason(), "blocks_execution", "operator")
			next("operator", "reconcile")
		case hasRun && e.unresolvedMerge() != nil:
			reviewNext(now)
			if e.unresolvedMerge().State == codeapi.MergePending || p.Next.Owner == "service" {
				p.Stage = "merge_pending"
			}
		case hasRun && e.codeTransitionPending():
			p.Stage = "finalizing"
			reviewNext(now)
		case hasRun && (e.Phase == "stopping" || e.StopRequested && !e.CodingEnded() || (e.Phase == "released" || e.Phase == "rejected") && !e.LocalSettled):
			p.Stage = "stopping"
			next("none", "await_settlement")
		case hasRun && e.Phase == "finalizing" && e.CodeCompletion == nil:
			p.Stage = "finalizing"
			next("none", "await_completion")
			if f, ok := e.FinishReceipts[e.FinishID]; ok && !f.NativeStarted && f.FailureStage != "" {
				add("finish_prewrite_failed", "blocks_completion", "lead")
				next("lead", "retry_finish_or_request_changes")
			}
		case hasRun && e.BusinessCompleted():
			verified := e.LocalSettled && p.Delivery != nil && p.Delivery.VersionVerified && !p.Freshness.Stale
			if in.Definition.CodePolicy != nil {
				verified = verified && e.completedCodeBasis(in.Definition)
			} else {
				verified = verified && e.AcceptedBy != "" && (len(e.Acceptances) == 0 || e.currentAcceptance() != nil && e.currentAcceptance().Decision == "accepted")
			}
			switch {
			case verified && fact.State == taskapi.Completed && !fact.Claimed && fact.Handoff == nil:
				p.Stage = "completed"
			case verified && in.Definition.CodePolicy != nil && fact.State == taskapi.Open && fact.Handoff == nil &&
				in.Scope.ObservedAt.Before(e.CodeCompletion.Receipt.ObservedAt) && !e.CodeCompletion.Receipt.ObservedAt.After(now):
				// The cached scope predates the confirmed close. Wait for a new
				// observation without counting completion or hiding a later reopen.
				p.Stage = "finalizing"
				next("external", "refresh_source")
			default:
				add("completion_needs_reconciliation", "blocks_conclusion", "operator")
				next("operator", "reconcile")
			}
		case hasRun && e.CodeCompletion != nil:
			p.Stage = "merged_awaiting_task_completion"
			reviewNext(now)
			if !finishBlocked && e.CodeCompletion.State != "applied" {
				add("task_completion_pending", "blocks_completion", p.Next.Owner)
			}
			if e.CodeCompletion.State == "applied" {
				p.Stage = "source_completed_awaiting_settlement"
			}
		case hasRun && e.appliedMerge() != nil:
			p.Stage = "merged_awaiting_verification"
			reviewNext(now)
			if p.Next.Action == "finish" || p.Next.Action == "reviewed_finish" {
				p.Stage = "merged_awaiting_task_completion"
			}
		case fact.State == taskapi.Completed:
			if selected == nil && (fact.Claimed || fact.Handoff != nil) {
				add("native_state_conflict", "blocks_conclusion", "external")
				next("external", "inspect_native_task")
			} else if selected == nil {
				if !p.Freshness.Stale {
					p.Stage = "native_completed"
				} else {
					next("external", "refresh_source")
				}
			} else {
				add("native_local_mismatch", "blocks_conclusion", "operator")
				next("operator", "reconcile")
			}
		case fact.State == taskapi.NotPlanned:
			// Cancellation is a source fact, not successful delivery or permission
			// to retire an unsettled execution. Keep the frozen scope for audit.
			if active == 0 && (!hasRun || e.CanArchive()) && !fact.Claimed && fact.Handoff == nil && !p.Freshness.Stale {
				p.Stage = "cancelled"
			} else {
				add("native_state_conflict", "blocks_conclusion", "operator")
				next("operator", "reconcile")
			}
		case hasRun && (e.Phase == "released" || e.Phase == "rejected"):
			p.Stage = "stopped"
			add("execution_"+e.Phase, "stopped", "operator")
			next("operator", "inspect_execution")
		case hasRun && in.Definition.CodePolicy != nil && e.authorityLoss() != "" && e.ControlPending == "":
			p.Stage = "needs_check"
			reviewNext(now)
		case hasRun && e.HasActiveDeliverySubmission():
			p.Stage = "submitting_delivery"
			next("service", "submit_delivery")
		case hasRun && in.Definition.CodePolicy != nil && e.TechnicalID != "":
			p.Stage = "supplemental_verification"
			for _, q := range e.TechnicalRequests {
				if q.ID == e.TechnicalID && q.Kind == "rework" {
					p.Stage = "reworking"
				}
			}
			next("worker", "revise_delivery")
		case hasRun && in.Definition.CodePolicy != nil && e.reviewHandedOff():
			p.Stage = "awaiting_review"
			next("lead", "verify_delivery")
			if a := e.currentAcceptance(); a != nil && a.Decision == "accepted" {
				p.Stage = "accepted"
			}
			observationClock := now
			if p.Freshness.Stale {
				observationClock = time.Time{}
			}
			reviewNext(observationClock)
			p.Code.HandoffEvidence = e.handoffEvidence(observationClock)
		case fact.Handoff != nil || fact.AwaitingIndependentReview || hasRun && e.Phase == "submitted":
			p.Stage = "native_review"
			next("external", "review")
		case fact.State != taskapi.Open:
			add("native_not_completed", "blocks_dispatch", "external")
			next("external", "inspect_native_task")
		case hasRun && e.TechnicalID != "":
			p.Stage = "supplemental_verification"
			for _, q := range e.TechnicalRequests {
				if q.ID == e.TechnicalID && q.Kind == "rework" {
					p.Stage = "reworking"
				}
			}
			next("worker", "revise_delivery")
		case p.Delivery != nil && in.Definition.CodePolicy != nil:
			p.Stage = "awaiting_acceptance"
			if automaticTask(in.Definition, e) {
				p.Stage = "awaiting_automatic_handoff"
			} else if a := e.currentAcceptance(); a != nil {
				p.Stage = a.Decision
			}
			reviewNext(now)
		case p.Delivery != nil:
			p.Stage = "awaiting_acceptance"
			next("lead", "verify_delivery")
			if a := e.currentAcceptance(); a != nil {
				switch a.Decision {
				case "accepted":
					p.Stage = "accepted"
					next("lead", "finish_delivery")
				case "ready_for_review":
					p.Stage = "ready_for_review"
					next("lead", "submit_review")
				case "needs_verification":
					p.Stage = "needs_verification"
				case "changes_requested":
					p.Stage = "changes_requested"
					next("lead", "request_changes")
				}
			}
		case selected != nil && !hasRun:
			if selected.Phase == "archived" {
				p.Stage = "not_started"
			} else {
				p.Stage = "preparing"
				next("operator", "prepare_execution")
			}
		case hasRun:
			switch e.Phase {
			case "reserved", "claiming", "preparing_code", "handing_off":
				p.Stage = "preparing"
				next("worker", "await_execution")
			case "running", "waiting", "needs_attention":
				p.Stage = "executing"
				next("worker", "continue_execution")
				if p.RuntimeState == "idle" && e.Waiting == "" || e.Phase == "needs_attention" {
					p.Stage = "needs_check"
					failure := in.TurnFailures[selected.Worker]
					if p.RuntimeState == "idle" && failure.Code != "" && failure.Turn == e.Turn && failure.WorkID == e.WorkID {
						next("operator", "inspect_progress")
						add(failure.Code, "needs_attention", "operator")
					} else {
						next("lead", "inspect_progress")
						add("no_usable_delivery", "needs_attention", "lead")
					}
				}
			default:
				add("execution_blocked", "blocks_execution", "operator")
				next("operator", "reconcile")
			}
		default:
			p.Stage = "not_started"
			for _, r := range fact.Relations {
				if r.Kind != "blocked_by" {
					continue
				}
				if r.Target == nil || r.UnresolvedTargetID != "" {
					p.Stage = "unknown"
					add("dependency_unresolved", "blocks_dispatch", "external")
					next("external", "resolve_dependency")
					continue
				}
				dep, ok := facts[*r.Target]
				if !ok || !slices.Contains(in.Definition.Tasks, *r.Target) {
					p.Stage = "unknown"
					add("dependency_outside_scope", "blocks_dispatch", "external")
					p.Reasons[len(p.Reasons)-1].Task = r.Target
					next("external", "resolve_dependency")
					continue
				}
				if r.State != taskapi.Completed || dep.State != taskapi.Completed {
					if p.Stage != "unknown" {
						p.Stage = "waiting_dependencies"
					}
					add("dependency_incomplete", "blocks_dispatch", "external")
					p.Reasons[len(p.Reasons)-1].Task = r.Target
				}
			}
			if p.Stage == "waiting_dependencies" {
				next("external", "await_dependencies")
			}
			if p.Stage == "not_started" {
				decision := ""
				if !in.DispatchPaused && !in.DispatchDisabled && !in.Paused && !in.Ended && freshProgressTime(now, in.ReadyAt) && !p.Freshness.Stale {
					for _, d := range in.Dispatch {
						if d.Task == ref && freshProgressTime(now, d.ObservedAt) {
							decision = d.Code
						}
					}
				}
				switch decision {
				case "eligible", "capacity":
					p.Stage = "waiting_dispatch"
					next("none", "await_dispatch")
					if decision == "capacity" {
						add("parallel_capacity", "blocks_dispatch", "none")
					}
				case "dependency_version_missing", "dependency_version_unavailable":
					p.Stage = "waiting_dependency_verification"
					add(decision, "blocks_dispatch", "lead")
					next("lead", "verify_dependency_version")
				case "":
					add("ready_unobserved", "blocks_dispatch", "external")
					next("external", "await_ready_observation")
				default:
					add(decision, "blocks_dispatch", "operator")
					next("operator", "inspect_dispatch")
				}
			}
		}
		s := e.ownedSubmission()
		proofBlocked := hasRun && s != nil && s.Proof != nil && s.Proof.RetryAt.IsZero() && !e.StopRequested && !e.CodingEnded() && e.authorityLoss() == ""
		if hasRun && !proofBlocked && !checkingAuthority && !e.checkingSubmission() && e.Error != "" && e.Error != "task_facts_require_reconciliation" && selected.Phase != "archived" {
			add("execution_error", "needs_attention", "operator")
		}
		if hasRun && e.Paused || in.Paused {
			add("execution_paused", "blocks_execution", "operator")
		}
		if in.DispatchDisabled {
			add("dispatch_disabled", "blocks_dispatch", "operator")
		}
		if in.DispatchPaused {
			add("dispatch_paused", "blocks_dispatch", "operator")
		}
		if in.Ended {
			add("collaboration_ended", "blocks_dispatch", "operator")
		}
		if slices.Contains(in.Stopped, ref) {
			add("task_stopped", "blocks_dispatch", "operator")
		}
		if (p.Stage == "awaiting_acceptance" || p.Stage == "needs_verification") && in.LeadToolReason != "" {
			add(in.LeadToolReason, "blocks_acceptance", "operator")
			next("operator", "configure_lead_tool")
			p.Next.Member = &in.Definition.Lead
			p.Next.PlatformID = in.Definition.PlatformID
		}
		if proofBlocked {
			p.Stage = "needs_check"
			reviewNext(now)
		} else if hasRun && !checkingAuthority && e.Phase == "blocked" && !e.checkingSubmission() {
			if p.Code != nil && p.Stage != "unknown" {
				p.Stage = "needs_check"
			}
			reason := "execution_authority_unavailable"
			if e.Error == "task_facts_require_reconciliation" {
				reason = "task_facts_require_reconciliation"
			}
			if !finishBlocked {
				if n := e.CodeReviewNext(in.Definition, now); n != nil && slices.Contains(n.Reasons, "platform_access_denied") {
					reason = "platform_access_denied"
				}
				add(reason, "blocks_execution", "operator")
			}
			next("operator", "reconcile")
		}
		for _, q := range in.Questions {
			belongs := false
			for _, h := range p.History {
				belongs = belongs || h.AssignmentID == q.AssignmentID && (h.Worker == q.Owner || q.Owner == in.Definition.Lead)
			}
			if !belongs {
				continue
			}
			p.Questions = append(p.Questions, q)
			if !q.Answered {
				out.PendingAnswers++
				add("human_answer_pending", "needs_answer", "operator")
				p.Reasons[len(p.Reasons)-1].AssignmentID = q.AssignmentID
				p.Reasons[len(p.Reasons)-1].QuestionRef = q.ID
			}
		}
		if (in.Paused || hasRun && e.Paused) && p.Stage != "unknown" && p.Stage != "completed" && p.Stage != "native_completed" && p.Stage != "stopped" && p.Stage != "stopping" && p.Stage != "finalizing" && p.Next.Action != "reconcile" {
			if in.Paused {
				next("operator", "continue_collaboration")
			} else {
				next("operator", "continue_execution")
			}
		}
		if hasRun && slices.Contains(in.Stopped, ref) && !e.CodingEnded() && p.Stage != "stopping" && p.Stage != "finalizing" && p.Next.Action != "reconcile" {
			next("operator", "inspect_execution")
		}
		if p.Stage == "not_started" && in.DispatchPaused {
			next("operator", "continue_dispatch")
		}
		if p.Stage == "not_started" && in.DispatchDisabled {
			next("operator", "enable_dispatch")
		}
		if p.Stage == "not_started" && slices.Contains(in.Stopped, ref) {
			next("operator", "continue_task")
		}
		if in.Ended && p.Stage != "unknown" && p.Stage != "stopping" && p.Stage != "finalizing" {
			next("none", "none")
		}
		if hasRun && p.Next.Action == "reconcile" {
			if n := e.CodeReviewNext(in.Definition, now); n != nil && n.Action == "reconcile" {
				p.Next.CodeReferences = n.References()
			}
		}
		if p.Next.Action != "configure_lead_tool" {
			p.Next.Member = nil
			p.Next.PlatformID = ""
		}
		if p.Next.Owner == "lead" {
			p.Next.Member = &in.Definition.Lead
		}
		if p.Next.Owner == "worker" && selected != nil {
			p.Next.Member = &selected.Worker
		}
		if p.Next.Action == "configure_lead_tool" {
			operatorItems[operatorItem{Action: "configure_lead_tool"}] = true
		}
		if !p.Container && p.Next.Owner == "operator" && (p.Next.Action == "reconcile" || p.Next.Action == "inspect_conflicting_assignments" || p.Next.Action == "continue_execution" || p.Next.Action == "continue_collaboration" || p.Next.Action == "continue_dispatch" || p.Next.Action == "continue_task" || p.Next.Action == "enable_dispatch") {
			key := operatorItem{Task: p.Task, AssignmentID: p.AssignmentID, Action: p.Next.Action}
			if p.Next.Action == "continue_collaboration" || p.Next.Action == "continue_dispatch" || p.Next.Action == "enable_dispatch" {
				key = operatorItem{Action: p.Next.Action}
			}
			operatorItems[key] = true
		}

		if p.Freshness.Stale {
			add("source_stale", "blocks_conclusion", "external")
		}
		if p.Container {
			p.Stage = "container"
		} else if !exists {
			out.Unclassified++
		} else if p.Stage == "cancelled" {
			out.Cancelled++
		} else {
			out.Total++
			out.Counts[p.Stage]++
		}
		out.Tasks = append(out.Tasks, p)
	}
	// Direct dependency responsibility follows the same already projected owner.
	// Never walk a graph recursively or turn a cycle into a success/ready claim.
	byRef := map[taskapi.TaskRef]int{}
	for i, p := range out.Tasks {
		byRef[p.Task] = i
	}
	for i := range out.Tasks {
		p := &out.Tasks[i]
		if p.Stage != "waiting_dependencies" {
			continue
		}
		for j := range p.Reasons {
			reason := &p.Reasons[j]
			if reason.Code != "dependency_incomplete" || reason.Task == nil {
				continue
			}
			index, ok := byRef[*reason.Task]
			if !ok {
				continue
			}
			dep := out.Tasks[index]
			if dep.Stage == "waiting_dependencies" || dep.Stage == "unknown" || dep.Next.Owner == "none" {
				continue
			}
			reason.Owner = dep.Next.Owner
			if p.Next.Action == "await_dependencies" {
				p.Next = dep.Next
			}
		}
	}
	out.OperatorItems = len(operatorItems)
	return out
}
func freshProgressTime(now, at time.Time) bool {
	return !now.IsZero() && !at.IsZero() && !at.After(now.Add(5*time.Second)) && now.Sub(at) <= 55*time.Second
}
