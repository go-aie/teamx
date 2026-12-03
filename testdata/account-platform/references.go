package accountplatform

import (
	"context"
	"encoding/json"
	"time"

	"github.com/go-aie/teamx/platform"
	platforms "github.com/go-aie/teamx/platform/account"
)

func targetFor(a platform.AccountIdentity) platform.TargetIdentity {
	return platform.TargetIdentity{IdentityScope: a.IdentityScope, Object: platform.NativeIdentity{Type: "issue", ID: platform.ExternalID{Namespace: "controlled:issue", Value: "one"}}}
}
func resolveSource(s platform.SourceRef, a platform.AccountIdentity) (platform.TargetResolution, error) {
	if s.Provider != a.Provider || s.Instance != a.Instance || s.Channel != "updates" || s.Reference.RecipientID != a.ID || s.Reference.Target.Type != "issue" || s.Reference.Target.ID != (platform.ExternalID{Namespace: "controlled:issue", Value: "one"}) {
		return platform.TargetResolution{}, platform.ErrReference
	}
	t := targetFor(a)
	return platform.TargetResolution{Status: platform.ResolutionResolved, Target: &t, Account: a, ObjectVerified: true, Complete: true, CheckedAt: time.Now().UTC(), EvidenceSource: "notification"}, nil
}
func referenceCapabilities() platform.ReferenceCapabilities {
	return platform.ReferenceCapabilities{Actions: map[platform.Operation]platform.ActionCapability{platform.OperationObjectComment: {Spec: platform.ActionSpec{Operation: platform.OperationObjectComment, TargetKind: "object", ObjectTypes: []string{"issue"}, InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["body"],"properties":{"body":{"type":"string"}}}`), Retry: platform.RetryPolicy{MaxAttempts: 1}}, Inspect: func(context.Context, platform.TargetActionRequest, platform.AccessContext) (platform.TargetActionInspection, error) {
		return platform.TargetActionInspection{}, platform.ErrReference
	}, Execute: func(context.Context, platform.TargetActionRequest, platform.AccessContext) (platform.TargetActionResult, error) {
		return platform.TargetActionResult{}, platform.ErrReference
	}}}}
}
func referenceApplication(native Native) *platforms.References {
	return &platforms.References{Capabilities: referenceCapabilities(),
		Timeout: 30 * time.Second, LocalFollowup: true,
		Access: func(a platform.AccessContext, account platforms.Account, receiver platform.AccountIdentity) platform.AccessContext {
			a.Account = account.Identity
			a.Receiver = receiver
			return a
		},
		Followup: func(ctx context.Context, s platform.SourceRef, _ platform.AccessContext) (platform.TargetResolution, error) {
			a := platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: s.Provider, Instance: s.Instance}, ID: s.Reference.RecipientID}
			return resolveSource(s, a)
		},
		Bind: func(h platforms.ReferenceHost) (platform.ReferenceCapabilities, error) {
			caps := referenceCapabilities()
			check := func(ctx context.Context) error {
				if h.Context.Err() != nil {
					return h.Context.Err()
				}
				return h.Check(ctx)
			}
			caps.Resolve = func(ctx context.Context, l platform.TargetLocator, a platform.AccessContext) (platform.TargetResolution, error) {
				if err := check(ctx); err != nil {
					return platform.TargetResolution{}, err
				}
				if l.Source == nil || l.Candidate != nil || l.URL != "" || l.Self || l.Query != nil {
					return platform.TargetResolution{}, platform.ErrReference
				}
				return resolveSource(*l.Source, a.Account)
			}
			caps.Read = func(ctx context.Context, q platform.ReadTargetRequest, a platform.AccessContext) (platform.TargetPage, error) {
				if err := check(ctx); err != nil {
					return platform.TargetPage{}, err
				}
				if !sameTarget(q.Target, targetFor(a.Account)) || !q.Limits.Valid() || q.Cursor != nil {
					return platform.TargetPage{}, platform.ErrReference
				}
				return platform.TargetPage{Status: platform.ResolutionResolved, Target: q.Target, Account: a.Account, Complete: true, Contents: []platform.TargetContent{{Target: q.Target, Body: "Controlled issue", Complete: true}}}, nil
			}
			action := caps.Actions[platform.OperationObjectComment]
			action.Inspect = func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionInspection, error) {
				if err := check(ctx); err != nil {
					return platform.TargetActionInspection{}, err
				}
				if !sameTarget(q.Target, targetFor(a.Account)) {
					return platform.TargetActionInspection{}, platform.ErrReference
				}
				return platform.TargetActionInspection{Target: q.Target, Account: a.Account}, nil
			}
			action.Execute = func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionResult, error) {
				if err := check(ctx); err != nil {
					return platform.TargetActionResult{}, err
				}
				if !sameTarget(q.Target, targetFor(a.Account)) || q.Operation != platform.OperationObjectComment || q.IdempotencyKey == "" {
					return platform.TargetActionResult{}, platform.ErrReference
				}
				var input struct {
					Body string `json:"body"`
				}
				if h.ValidateInput(q.Input, &input) != nil || input.Body == "" {
					return platform.TargetActionResult{}, platform.ErrReference
				}
				return native.Comment(ctx, *h.Account.CLIProfile, a.Account, q)
			}
			caps.Actions[platform.OperationObjectComment] = action
			return caps, nil
		},
	}
}
func sameTarget(a, b platform.TargetIdentity) bool {
	ak, e := a.Key()
	bk, f := b.Key()
	return e == nil && f == nil && ak == bk
}
func (e Endpoint) Comment(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, q platform.TargetActionRequest) (platform.TargetActionResult, error) {
	if err := e.Collect(ctx, p, a); err != nil {
		return platform.TargetActionResult{}, err
	}
	return platform.TargetActionResult{Target: q.Target, Account: a, Status: "succeeded", ResultID: platform.ExternalID{Namespace: "controlled:comment", Value: q.IdempotencyKey}, RetryClass: "never"}, nil
}
