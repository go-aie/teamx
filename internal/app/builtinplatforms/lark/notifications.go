package lark

import (
	"encoding/json"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/lark/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func notificationApplication() *platforms.NotificationApplication {
	return &platforms.NotificationApplication{
		Range: rangeApplication(),
		Settings: &platforms.NotificationSettings{Decode: func(raw json.RawMessage) (any, error) {
			var c settings.Config
			if !platforms.DecodeSelectionValue(raw, &c) {
				return nil, notification.ErrRequest
			}
			v, e := settings.NormalizeConfig(c)
			return projectRangeConfig(v), e
		}, ConfigHeader: func(value any) (platforms.NotificationConfigHeader, error) {
			c, ok := value.(platforms.NotificationConfig)
			if !ok {
				return platforms.NotificationConfigHeader{}, notification.ErrRequest
			}
			return platforms.NotificationConfigHeader{PlatformID: c.PlatformID, Target: c.Target, Enabled: c.Enabled}, nil
		}, Defaults: func(id string, t notification.Target) any {
			c := defaultNotificationConfig(lark.SearchSchema)
			c.PlatformID, c.Target = id, t
			return projectRangeConfig(c)
		}},
		MemberConfig: memberNotificationConfig,
		NeedsRecovery: func(state notification.State, verified bool) bool {
			s, ok := platforms.NotificationNative(state).(lark.State)
			return ok && !s.Retired && s.Config.Enabled && s.Status == "credentials_invalid"
		},
		RecoveryAtomic: true, RecoveryAdmission: false,
		Inspect: func(state notification.State) (any, bool) {
			s, ok := platforms.NotificationNative(state).(lark.State)
			if !ok {
				return nil, false
			}
			return settings.Subscription{State: s, RoomIdentity: s.RoomIdentity, SubscriptionID: s.SubscriptionID, SubscriptionVersion: s.SubscriptionVersion, Baseline: s.Baseline, RuntimeState: s.RuntimeState, Binding: s.Binding, Config: s.Config, Retired: s.Retired}, true
		},
		Configure: func(owner platform.RoomIdentity, current notification.State, a registry.Account, config, evidence any, now time.Time, schema int) (notification.State, error) {
			var old *lark.State
			if current != nil {
				s, ok := platforms.NotificationNative(current).(lark.State)
				if !ok {
					return nil, notification.ErrInvalid
				}
				old = &s
			}
			if value, ok := evidence.(notification.AccountBinding); ok {
				evidence = lark.Binding{PlatformID: value.PlatformID, Generation: value.Generation, Account: value.Account, CredentialVersion: value.CredentialVersion, Fingerprint: value.Fingerprint}
			}
			b, ok := evidence.(lark.Binding)
			if !ok {
				b = lark.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
			}
			if value, ok := config.(platforms.NotificationConfig); ok {
				var e error
				config, e = rangeConfig(value)
				if e != nil {
					return nil, e
				}
			}
			cfg, ok := config.(lark.Config)
			if !ok {
				return nil, notification.ErrRequest
			}
			if cfg.Groups.Scope == "all" && schema != lark.SearchSchema {
				return nil, notification.ErrRequest
			}
			if schema == lark.SearchSchema {
				return lark.ConfigureSearch(owner, old, b, cfg, now)
			}
			return lark.Configure(owner, old, b, cfg, now)
		},
		Retire: func(state notification.State) (notification.State, error) {
			s, ok := platforms.NotificationNative(state).(lark.State)
			if !ok {
				return nil, notification.ErrInvalid
			}
			return lark.Retire(s)
		},
		Recover: func(state notification.State, a registry.Account, now time.Time, verified bool, schema int) (notification.State, error) {
			s, ok := platforms.NotificationNative(state).(lark.State)
			if !ok {
				return nil, notification.ErrInvalid
			}
			if s.Retired || !s.Config.Enabled || s.Status != "credentials_invalid" || s.Binding.Generation != a.Generation || s.Binding.Account != a.Identity {
				return nil, nil
			}
			return notificationApplication().Configure(s.RoomIdentity, s, a, s.Config, nil, now, schema)
		},
		View: larkNotificationView,
		Summary: func(state notification.State, now time.Time) platforms.NotificationSummary {
			s := platforms.NotificationNative(state).(lark.State)
			v := platforms.NotificationBaseSummary(s, s.RuntimeState)
			if s.Search != nil {
				for i, b := range s.Search.Branches {
					if i < len(v.BranchErrors) {
						v.BranchErrors[i] = b.ErrorCode
					}
				}
			} else {
				for _, p := range s.Chats {
					if p.ErrorCode != "" {
						v.FailedChats++
					}
					if p.Unlisted {
						v.UnlistedChats++
					}
					if now.Unix()-max(s.Baseline.Unix(), p.Completed) > 86400 {
						v.GapChats++
					}
				}
			}
			return v
		},
	}
}
func BindExecution(source notification.Source, host notification.RuntimeHost, e platforms.NotificationExecution) (notification.Runtime, error) {
	bound, err := BindSource(source, SourceBindings{Reader: func(q lark.QueryScope) (lark.MessageReader, error) {
		native, ok := e.Runtime.Native.(interface {
			MessageReader(platform.CLIProfile) (lark.MessageReader, error)
		})
		if !ok {
			return nil, notification.ErrRequest
		}
		return native.MessageReader(q.Profile)
	}})
	if err != nil {
		return notification.Runtime{}, err
	}
	return BindRuntime(bound, host)
}
func larkNotificationView(owner platform.RoomIdentity, state notification.State, now time.Time, _ notification.ExpiryPolicy, schema int) platforms.NotificationView {
	var s *lark.State
	if state != nil {
		v := platforms.NotificationNative(state).(lark.State)
		s = &v
	}
	diagnostics := &settings.LarkDiagnostics{CLIVersion: lark.CLIVersion, Chats: []settings.LarkChatDiagnostic{}}
	v := platforms.NotificationView{RoomIdentity: owner, SourceID: lark.MessagesSourceID, Available: true, Status: "disabled", Config: defaultNotificationConfig(schema), Lark: diagnostics}
	if s == nil {
		return v
	}
	v.Target = s.Config.Target
	v.SubscriptionID, v.Version, v.Config, v.Status, v.Pending = s.SubscriptionID, s.SubscriptionVersion, s.Config, s.Status, s.Metadata().Pending
	diagnostics.ExcludedItems = s.ExcludedItems()
	v.LastCheck, v.LastFull, v.RetryAt, v.ErrorCode, v.Metrics, v.DeliveryErrorCode = s.LastCheck, s.LastFull, s.RetryAt, s.ErrorCode, s.Metrics, s.DeliveryErrorCode
	v.Retired = s.Retired
	v.Account = s.Binding.Account
	v.PlatformID = s.Binding.PlatformID
	v.Instance = s.Binding.Account.Instance
	diagnostics.Baseline = s.Baseline

	if s.Search != nil {
		diagnostics.Search = &settings.LarkSearchDiagnostic{Branches: []settings.LarkSearchBranchDiagnostic{}, Metrics: s.Search.Metrics}
		for _, b := range s.Search.Branches {
			d := settings.LarkSearchBranchDiagnostic{Kind: b.Kind, Completed: b.Completed, LastSuccess: b.LastSuccess, RetryAt: b.RetryAt, ErrorCode: b.ErrorCode, Stage: "waiting"}
			if b.Scan != nil {
				d.Start, d.End, d.Stage = b.Scan.Start, b.Scan.End, "search"
				if p := b.Scan.Page; p != nil {
					d.Stage, d.PageItems, d.PageDone = "page", len(p.Items), p.Done
				}
			}
			diagnostics.Search.Branches = append(diagnostics.Search.Branches, d)
		}
		// Search progress is independent of directory completeness. Never expose
		// fingerprints, cursors, candidate IDs, member tokens or message bodies.
		return v
	}
	diagnostics.PrivateScope = "specified"
	diagnostics.DirectoryComplete = true
	diagnostics.RequestIntervalMS = int(lark.AccountRequestInterval.Milliseconds())
	if s.Config.DiscoverPrivate() {
		diagnostics.PrivateScope = "all"
		diagnostics.DirectoryComplete = s.Directory != nil && !s.Directory.LastFull.IsZero() && s.Directory.Scan == nil
		if s.Directory != nil {
			diagnostics.DirectoryLastFull = s.Directory.LastFull
			if s.Directory.Scan != nil {
				diagnostics.DirectoryScanning = true
				diagnostics.DirectoryPages = s.Directory.Scan.Pages
			}
		}
	}
	for _, p := range s.Chats {
		if p.Unlisted {
			diagnostics.UnlistedChats++
		}
	}
	for _, id := range s.ChatIDs() {
		p, ok := s.Chats[id]
		d := settings.LarkChatDiagnostic{ID: id, Name: p.Chat.Name, Mode: p.Chat.Mode, LastCheck: p.LastCheck, Completed: p.Completed, ErrorCode: p.ErrorCode, RetryAt: p.RetryAt, Unlisted: p.Unlisted}
		d.Relationship = "business"
		if !ok || p.Chat.Mode == "p2p" {
			d.Relationship = "pending"
			if p.Chat.Relation.ValidFor(s.Binding.Account, id) && !p.NeedsVerification {
				d.Relationship = p.Chat.Relation.Kind
			}
		}
		if !ok && !s.Config.DiscoverPrivate() {
			diagnostics.DirectoryComplete = false
		}
		if !ok || p.Completed == 0 || p.Scan != nil || p.NeedsVerification || p.ErrorCode != "" || now.Unix()-p.Completed >= int64(s.Config.IntervalSeconds) {
			diagnostics.Unchecked++
		}
		if p.Scan != nil {
			x := *p.Scan
			x.Token = ""
			d.Scan = &x
		}
		if p.ErrorCode != "" {
			diagnostics.FailedChats++
		}
		lag := now.Unix() - max(s.Baseline.Unix(), p.Completed)
		if lag > 86400 {
			diagnostics.GapChats++
		}
		diagnostics.OldestLagSeconds = max(diagnostics.OldestLagSeconds, lag)
		diagnostics.Chats = append(diagnostics.Chats, d)
	}
	// No page tokens, profile details or message bodies are exposed here.
	return v
}
func defaultNotificationConfig(schema int) lark.Config {
	if schema == lark.SearchSchema {
		return lark.DefaultSearchConfig("")
	}
	return lark.DefaultConfig("")
}
