package lark

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func referenceApplication() *platforms.ReferenceApplication {
	return &platforms.ReferenceApplication{MemberGroupTarget: lark.GroupSendTarget, ProjectTarget: projectActionTarget, ProjectReceipt: projectActionReceipt, DefaultGrants: DefaultActionGrants, GrantPlan: ToolGrantPlan, Inbox: referenceInbox(), EvidenceKind: "self_delivery", EvidenceFailure: func() error {
		return &platformtools.Diagnostic{Conflict: true, Field: "self_delivery", Message: "本人自聊关系待核验，未启用投递", Hint: "Verify native self membership and target permissions."}
	}, Evidence: resolveSelfEvidence, Access: referenceAccess, Bind: bindReferenceActions, LocalFollowup: true, Timeout: 180 * time.Second,
		PrepareInput: func(string, func(json.RawMessage, any) error) (bool, error) { return true, nil }, ValidateLocator: validateLocator,
		Followup: func(ctx context.Context, s platform.SourceRef, _ platform.AccessContext, _ platforms.AccountRead) (platform.TargetResolution, error) {
			if err := ctx.Err(); err != nil {
				return platform.TargetResolution{}, err
			}
			return lark.ResolveNotification(s, time.Now().UTC()), nil
		},
	}
}

func referenceAccess(a platform.AccessContext, account registry.Account, receiver platform.AccountIdentity) platform.AccessContext {
	a.Account = account.Identity
	a.Receiver = receiver
	return a
}

func locatorDiagnostic(field, message string) error {
	return &platformtools.Diagnostic{Field: field, Message: message}
}

func validateLocator(l platform.TargetLocator) error {
	if l.Query != nil {
		query := l.Query
		if query.ObjectType != "chat" && query.ObjectType != "user" {
			return locatorDiagnostic("locator.query.object_type", "expected chat or user")
		}
		if !utf8.ValidString(query.Text) || len([]rune(query.Text)) > 50 || strings.ContainsAny(query.Text, "\x00\r\n") {
			return locatorDiagnostic("locator.query.text", "expected a nonempty name of at most 50 characters, without NUL or line breaks")
		}
	}
	return nil
}

func bindReferenceActions(host platforms.ReferenceHost) (platformtools.ActionSession, error) {
	return BindReferenceActions(host, lark.AcceptedActionCapabilities, true)
}

// BindReferenceActions also supports isolated native readiness acceptance.
func BindReferenceActions(host platforms.ReferenceHost, capabilities func(lark.SendReader, lark.ReplyWriter, lark.SendWriter) platform.ReferenceCapabilities, images bool) (platformtools.ActionSession, error) {
	r, ok := host.Runtime.Native.(*ConnectionRuntime)
	if !ok || r == nil || host.Account.CLIProfile == nil {
		return platformtools.ActionSession{}, host.Identity
	}
	pin, err := r.clients.Pin(host.Context, *host.Account.CLIProfile, host.Account.Identity)
	if err != nil {
		return platformtools.ActionSession{}, err
	}
	return BindActions(ActionHost{Context: host.Context, Access: host.Access, AccountLabel: host.Account.Username, Pin: pin, Check: host.Check, CheckSelf: host.CheckSelf, Images: host.Images, Request: host.Request, Conflict: host.Conflict, Close: host.Close,
		ValidateInput: func(raw json.RawMessage, images bool) error {
			if images {
				return host.ValidateInput(raw, &lark.ImageSendInput{})
			}
			return host.ValidateInput(raw, &struct {
				Body string `json:"body"`
			}{})
		},
	}, capabilities, images)
}

func resolveSelfEvidence(ctx context.Context, runtime platforms.ConnectionRuntime, a registry.Account, access platform.AccessContext) (platform.TargetResolution, error) {
	r, ok := runtime.Native.(*ConnectionRuntime)
	if !ok || r == nil || a.CLIProfile == nil {
		return platform.TargetResolution{}, platform.ErrReference
	}
	pin, err := r.clients.Pin(ctx, *a.CLIProfile, a.Identity)
	if err != nil {
		return platform.TargetResolution{}, err
	}
	defer pin.Close()
	return lark.ResolveSendTarget(ctx, platform.TargetLocator{Self: true}, access, pin.SendReader())
}

func (r *ConnectionRuntime) SupportsPin() bool { return r.clients.SupportsPin() }

func referenceInbox() *platforms.ReferenceInbox {
	return &platforms.ReferenceInbox{
		Inspect: func(states, all []notification.State, source platform.SourceRef) (platforms.ReferenceInboxSnapshot, error) {
			var original *lark.State
			for _, state := range states {
				if s, ok := platforms.NotificationNative(state).(lark.State); ok && s.SubscriptionID == source.SubscriptionID && s.Binding.Account.ID == source.Reference.RecipientID && s.Binding.Account.Instance == source.Instance && (!source.Reference.AccountTenant.Valid() || s.Binding.Account.Tenant == source.Reference.AccountTenant) {
					original = &s
					break
				}
			}
			if original == nil {
				return platforms.ReferenceInboxSnapshot{}, platform.ErrReference
			}
			result := platforms.ReferenceInboxSnapshot{PlatformID: original.Binding.PlatformID, Generation: original.Binding.Generation, Account: original.Binding.Account}
			for _, state := range all {
				if s, ok := platforms.NotificationNative(state).(lark.State); ok && s.Binding.Account == original.Binding.Account {
					r := s.Chats[source.Reference.ChatID.Value].Chat.Relation
					if r.MatchesSource(source) {
						result.Evidence, _ = json.Marshal(r)
						break
					}
				}
			}
			return result, nil
		},
		Read: func(ctx context.Context, runtime platforms.ConnectionRuntime, a registry.Account, source platform.SourceRef) (json.RawMessage, error) {
			r, ok := runtime.Native.(*ConnectionRuntime)
			if !ok || r == nil || a.CLIProfile == nil {
				return nil, platform.ErrReference
			}
			client, err := r.clients.New(*a.CLIProfile)
			if err != nil {
				return nil, err
			}
			chat, err := client.NotificationChat(ctx, a.Identity, source.Reference.ChatID.Value)
			if err != nil {
				return nil, err
			}
			if !chat.Relation.MatchesSource(source) {
				return nil, platform.ErrReference
			}
			return json.Marshal(chat.Relation)
		},
	}
}

func (r *ConnectionRuntime) Executable(p platform.CLIProfile) string { return r.clients.Executable(p) }
