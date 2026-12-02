package scion

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/scion/settings"
)

func notificationApplication() *platforms.NotificationApplication {
	return &platforms.NotificationApplication{
		MemberConfig: memberNotificationConfig,
		NeedsRecovery: func(state notification.State, verified bool) bool {
			s, ok := platforms.NotificationNative(state).(scion.State)
			return ok && s.Config.Enabled && s.Status == "credentials_invalid"
		},
		RecoveryAtomic: false, RecoveryAdmission: false,
		ReadRepository: func(ctx context.Context, e platforms.NotificationExecution, a platforms.NotificationAccess, name string) (any, error) {
			if a.Account.CLIProfile == nil {
				return nil, notification.ErrIdentity
			}
			q := scion.QueryScope{Owner: a.Key.Owner, Target: a.Target, SubscriptionID: a.Key.SubscriptionID, Binding: scion.Binding{PlatformID: a.Account.PlatformID, Generation: a.Account.Generation, Account: a.Account.Identity, CredentialVersion: a.Account.CredentialVersion, Fingerprint: a.Account.CredentialFingerprint}, PlatformVersion: a.Account.PlatformVersion, Profile: *a.Account.CLIProfile}
			return scion.ReadRepository(ctx, func(ctx context.Context, q scion.QueryScope, args ...string) ([]byte, error) {
				return e.Execute(ctx, scionNotificationAccess(q), args...)
			}, q, name)
		},
		Process: &platforms.NotificationProcess{OutputLimit: scion.MaxNotificationOutput, Error: func(code int, data []byte, preparation error) error {
			if preparation != nil {
				switch preparation.Error() {
				case "identity_mismatch":
					return notification.ErrConflict
				case "credential_unavailable", "credential_rejected":
					return platform.ErrCredential
				default:
					return notificationQueryError(preparation.Error())
				}
			}
			if code != 0 {
				return notificationQueryError((Accounts{}).NativeErrorCode(code, data))
			}
			return nil
		}},
		Inspect: func(state notification.State) (any, bool) {
			s, ok := platforms.NotificationNative(state).(scion.State)
			if !ok {
				return nil, false
			}
			return settings.Subscription{State: s, RoomIdentity: s.RoomIdentity, SubscriptionID: s.SubscriptionID, SubscriptionVersion: s.SubscriptionVersion, Baseline: s.Baseline, RuntimeState: s.RuntimeState, Binding: s.Binding, Config: s.Config, Repository: s.Repository}, true
		},
		Configure: func(owner platform.RoomIdentity, current notification.State, a registry.Account, config, evidence any, now time.Time, _ int) (notification.State, error) {
			cfg, ok := config.(scion.Config)
			if !ok {
				return nil, notification.ErrRequest
			}
			var old *scion.State
			if current != nil {
				s, ok := platforms.NotificationNative(current).(scion.State)
				if !ok {
					return nil, notification.ErrInvalid
				}
				old = &s
			}
			repo, ok := evidence.(scion.RepositoryEvidence)
			if !ok {
				return nil, notification.ErrInvalid
			}
			b := scion.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
			return scion.Configure(owner, old, b, cfg, repo, now)
		},
		Recover: func(state notification.State, a registry.Account, now time.Time, _ bool, _ int) (notification.State, error) {
			s, ok := platforms.NotificationNative(state).(scion.State)
			if !ok {
				return nil, notification.ErrInvalid
			}
			if !s.Config.Enabled || s.Status != "credentials_invalid" || s.Binding.Generation != a.Generation || s.Binding.Account != a.Identity {
				return nil, nil
			}
			b := scion.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
			return scion.Configure(s.RoomIdentity, &s, b, s.Config, s.Repository, now)
		},
		View: scionNotificationView,
		Summary: func(state notification.State, _ time.Time) platforms.NotificationSummary {
			s := platforms.NotificationNative(state).(scion.State)
			return platforms.NotificationBaseSummary(s, s.RuntimeState)
		},
	}
}
func BindExecution(source notification.Source, host notification.RuntimeHost, e platforms.NotificationExecution) (notification.Runtime, error) {
	if e.Execute == nil {
		return notification.Runtime{}, notification.ErrRequest
	}
	s, ok := source.(*scion.Source)
	if !ok {
		return notification.Runtime{}, notification.ErrInvalid
	}
	bound := *s
	bound.Execute = func(ctx context.Context, q scion.QueryScope, args ...string) ([]byte, error) {
		return e.Execute(ctx, scionNotificationAccess(q), args...)
	}
	return BindRuntime(&bound, host)
}
func scionNotificationAccess(q scion.QueryScope) platforms.NotificationAccess {
	return platforms.NotificationAccess{Key: notification.Key{Owner: q.Owner, Source: scion.WorkitemsSourceID, SubscriptionID: q.SubscriptionID}, Target: q.Target, Account: notification.Account{PlatformID: q.Binding.PlatformID, Generation: q.Binding.Generation, Identity: q.Binding.Account, CLIProfile: &q.Profile, PlatformVersion: q.PlatformVersion, CredentialVersion: q.Binding.CredentialVersion, CredentialFingerprint: q.Binding.Fingerprint}}
}

func scionNotificationView(owner platform.RoomIdentity, native notification.State, now time.Time, policy notification.ExpiryPolicy, _ int) platforms.NotificationView {
	var s *scion.State
	if native != nil {
		v := platforms.NotificationNative(native).(scion.State)
		s = &v
	}
	v := platforms.NotificationView{RoomIdentity: owner, SourceID: scion.WorkitemsSourceID, Available: true, Status: "disabled", Config: scion.DefaultConfig("")}
	if s == nil {
		return v
	}
	v.Target = s.Config.Target
	v.PlatformID = s.Binding.PlatformID
	v.SubscriptionID = s.SubscriptionID
	v.Version = s.SubscriptionVersion
	v.Config = s.Config
	v.Status = s.Status
	v.Pending = len(s.Inbox)
	v.Account = s.Binding.Account
	v.Instance = s.Binding.Account.Instance
	v.Baseline = s.Baseline
	v.EffectiveAfter = s.Baseline
	if policy.SkipExpired {
		cutoff := policy.Cutoff(now)
		if cutoff.After(v.EffectiveAfter) {
			v.EffectiveAfter = cutoff
		}
	}
	if s.ExpiredBefore.After(v.EffectiveAfter) {
		v.EffectiveAfter = s.ExpiredBefore
	}
	v.LastCheck = s.LastCheck
	v.LastFull = s.Discovery.LastFull
	v.RetryAt = s.RetryAt
	v.ErrorCode = s.ErrorCode
	v.DeliveryErrorCode = s.DeliveryErrorCode
	v.Metrics = s.Metrics
	v.Scion = &s.Discovery
	return v
}

type notificationQueryError string

func (e notificationQueryError) Error() string            { return string(e) }
func (e notificationQueryError) NotificationCode() string { return string(e) }
