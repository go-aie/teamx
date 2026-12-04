package extensions

import (
	"context"
	"maps"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
	"github.com/go-aie/teamx/platform/account"
)

func accountDefinition(a account.Declaration) platforms.Definition {
	d := platforms.Definition{Type: platform.TypeDefinition{Provider: a.Provider, ToolType: a.ToolType}, Guidance: a.Guidance, RecoverNotificationsOnStart: a.RecoverNotificationsOnStart, Notifications: notification.Capabilities{Input: a.Input}}
	if queries := a.Queries; queries != nil {
		d.Queries = &platforms.AccountQueries{Routes: append([]platforms.QueryRoute{}, queries.Routes...), Commands: append([]platforms.QueryCommand{}, queries.Commands...)}
		for _, op := range queries.Operations {
			q := platforms.AccountQuery{Target: op.Target, OperationID: op.OperationID, Timeout: op.Timeout, Decode: op.Decode, MemberQuery: op.MemberQuery, MemberResult: op.MemberResult}
			if bind := op.Bind; bind != nil {
				q.Bind = func(platforms.ConnectionRuntime) platforms.AccountQueryFunc { return bind() }
			}
			d.Queries.Operations = append(d.Queries.Operations, q)
		}
	}
	if connection := a.Connection; connection != nil {
		c := *connection
		d.Connection = &platforms.Connection{Authorization: c.Authorization, ProfileSettings: c.ProfileSettings, Normalize: c.Normalize, ValidProfile: c.ValidProfile, ValidMemberAccount: c.ValidMemberAccount}
		if c.Bind != nil {
			d.Connection.Bind = func() platforms.ConnectionRuntime {
				r := c.Bind()
				runtime := platforms.ConnectionRuntime{Reads: platformtools.Reads{AccountMessages: r.AccountMessages, AccountTarget: r.AccountTarget, Available: r.Available, Messages: r.Messages, Invalidate: r.Invalidate}}
				if r.VerifyIdentity != nil {
					runtime.VerifyIdentity = func(ctx context.Context, _ platforms.ConnectionEnvironment, origin string, p platform.CLIProfile) platform.Validation {
						return r.VerifyIdentity(ctx, origin, p)
					}
				}
				return runtime
			}
		}
	}
	if t := a.Tool; t != nil {
		d.Tool = &platforms.Tool{Guidance: t.Guidance, Definition: tool.Definition{Name: t.Name, Provider: a.Provider, Description: t.Description, InternalOnly: true}}
		if bind := t.Bind; bind != nil {
			d.Tool.Bind = func(h platformtools.Host) platformtools.Runtime { return bind(h) }
		}
	}
	for _, s := range a.Sources {
		source := platforms.Source{ID: s.ID, New: s.New, Bind: s.Bind}
		if n := s.Application; n != nil {
			if s.Bind != nil {
				source.BindExecution = func(src notification.Source, h notification.RuntimeHost, _ platforms.NotificationExecution) (notification.Runtime, error) {
					return s.Bind(src, h)
				}
			}
			source.Application = &platforms.NotificationApplication{Settings: n.Settings, MemberConfig: n.MemberConfig, Inspect: n.Inspect, Configure: n.Configure, NeedsRecovery: n.NeedsRecovery, Recover: n.Recover, View: n.View, Summary: n.Summary}
		}
		d.Sources = append(d.Sources, source)
		d.Type.NotificationChannels = append(d.Type.NotificationChannels, s.ID.Channel)
	}
	if references := a.References; references != nil {
		refs := *references
		caps := refs.Capabilities
		d.References = &caps
		app := &platforms.ReferenceApplication{Timeout: refs.Timeout, LocalFollowup: refs.LocalFollowup, Access: refs.Access}
		if refs.Followup != nil {
			app.Followup = func(ctx context.Context, s platform.SourceRef, a platform.AccessContext, _ platforms.AccountRead) (platform.TargetResolution, error) {
				return refs.Followup(ctx, s, a)
			}
		}
		if refs.Bind != nil {
			app.Bind = func(h platforms.ReferenceHost) (platformtools.ActionSession, error) {
				caps, err := refs.Bind(account.ReferenceHost{Context: h.Context, Account: h.Account, Access: h.Access, Check: h.Check, ValidateInput: h.ValidateInput, Acquire: h.Acquire, Transport: h.Transport})
				if err != nil {
					return platformtools.ActionSession{}, err
				}
				caps.Actions = maps.Clone(caps.Actions)
				for op, action := range caps.Actions {
					execute := action.Execute
					if execute == nil {
						continue
					}
					action.Execute = func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionResult, error) {
						if err := h.Context.Err(); err != nil {
							return platform.TargetActionResult{}, err
						}
						if err := h.Check(ctx); err != nil {
							return platform.TargetActionResult{}, err
						}
						final, ok := ctx.Value(platformtools.DispatchCheckKey{}).(platformtools.DispatchCheck)
						if !ok {
							return platform.TargetActionResult{}, platform.ErrReference
						}
						if err := final(ctx, q, ""); err != nil {
							return platform.TargetActionResult{}, err
						}
						call, cancel := context.WithCancel(ctx)
						defer cancel()
						stop := context.AfterFunc(h.Context, cancel)
						defer stop()
						return execute(call, q, a)
					}
					caps.Actions[op] = action
				}
				return platformtools.ActionSession{Access: h.Access, Capabilities: caps, Check: h.Check, CommitCheck: h.CommitCheck, Close: h.Close}, nil
			}
		}
		d.ReferenceApplication = app
	}
	return d
}
