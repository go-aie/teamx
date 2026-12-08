package gmail

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func accountBinding(a registry.Account) native.Binding {
	return native.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
}
func notificationApplication() *platforms.NotificationApplication {
	return &platforms.NotificationApplication{
		SelectionConfig:       labelSelectionConfig,
		ValidSelectionReceipt: validLabelSelectionReceipt,
		Settings: &platforms.NotificationSettings{
			Decode:   func(b json.RawMessage) (any, error) { return native.DecodeConfig(b) },
			Defaults: func(id string, t notification.Target) any { c := native.DefaultConfig(id); c.Target = t; return c },
			ConfigHeader: func(v any) (platforms.NotificationConfigHeader, error) {
				c, ok := v.(native.Config)
				if !ok {
					return platforms.NotificationConfigHeader{}, notification.ErrRequest
				}
				return platforms.NotificationConfigHeader{PlatformID: c.PlatformID, Target: c.Target, Enabled: c.Enabled}, nil
			},
			Polling: &platforms.NotificationPollingSettings{Label: "Gmail · INBOX 新邮件", Channel: "messages", MinInterval: native.MinIntervalSeconds, MaxInterval: native.MaxIntervalSeconds},
		},
		MemberConfig: func(q platforms.NotificationMemberRequest) (platforms.NotificationMemberResult, error) {
			c := native.DefaultConfig(q.PlatformID)
			c.Target = q.Target
			if q.Config != nil {
				var ok bool
				c, ok = q.Config.(native.Config)
				if !ok {
					return platforms.NotificationMemberResult{}, notification.ErrInvalid
				}
			}
			if q.Selection != nil && q.Config != nil {
				base, ok := decodeLabelContext(q.Selection.Input)
				check := c
				check.LabelFilter = native.LabelFilter{}
				if !ok || !native.EqualConfig(check, base.BaseConfig) {
					return platforms.NotificationMemberResult{}, notification.ErrConflict
				}
			}
			if q.Patch != nil {
				v, ok := q.Patch.(native.Config)
				if !ok || v.PlatformID != q.PlatformID || v.Target != q.Target {
					return platforms.NotificationMemberResult{}, notification.ErrRequest
				}
				if v.Version == 1 && !c.LabelFilter.Empty() {
					return platforms.NotificationMemberResult{}, fmt.Errorf("%w: observe version 2 config before replacing label_filter", notification.ErrRequest)
				}
				c = v
			}
			if q.NotificationEnabled != nil {
				c.Enabled = *q.NotificationEnabled
			}
			if q.Config == nil {
				baseline, e := notification.BackfillBaseline(c.BackfillSeconds, c.BackfillStart, q.Now)
				if e != nil {
					return platforms.NotificationMemberResult{}, e
				}
				c.BackfillSeconds = 0
				c.BackfillStart = baseline.UTC().Truncate(time.Second)
			}
			c, e := native.NormalizeConfig(c)
			c.Version = 2
			old, exists := q.Config.(native.Config)
			return platforms.NotificationMemberResult{Config: c, Preserved: e == nil && exists && native.EqualConfig(old, c)}, e
		},
		NeedsRecovery: func(state notification.State, verified bool) bool {
			s, ok := platforms.NotificationNative(state).(native.State)
			return ok && s.Config.Enabled && (verified || s.Status == "credentials_invalid")
		},
		RecoveryAtomic: true,
		Inspect: func(state notification.State) (any, bool) {
			s, ok := platforms.NotificationNative(state).(native.State)
			return s, ok
		},
		Configure: func(owner platform.RoomIdentity, state notification.State, a registry.Account, cfg, evidence any, now time.Time, _ int) (notification.State, error) {
			c, ok := cfg.(native.Config)
			if !ok {
				return nil, notification.ErrRequest
			}
			var old *native.State
			if state != nil {
				v, ok := platforms.NotificationNative(state).(native.State)
				if !ok {
					return nil, notification.ErrInvalid
				}
				old = &v
			}
			b := accountBinding(a)
			if a.PlatformID == "" {
				b = native.Binding{}
			}
			return native.Configure(owner, old, b, c, now)
		},
		Recover: func(state notification.State, a registry.Account, now time.Time, verified bool, _ int) (notification.State, error) {
			s, ok := platforms.NotificationNative(state).(native.State)
			if !ok {
				return nil, notification.ErrInvalid
			}
			if !s.Config.Enabled || (!verified && s.Status != "credentials_invalid") || s.Binding.Generation != a.Generation || s.Binding.Account != a.Identity {
				return nil, nil
			}
			return native.Configure(s.RoomIdentity, &s, accountBinding(a), s.Config, now)
		},
		View: func(owner platform.RoomIdentity, state notification.State, _ time.Time, _ notification.ExpiryPolicy, _ int) platforms.NotificationView {
			v := platforms.NotificationView{RoomIdentity: owner, SourceID: native.MessagesSourceID, Available: true, Status: "disabled", Config: native.DefaultConfig("")}
			if state == nil {
				return v
			}
			s := platforms.NotificationNative(state).(native.State)
			v.PlatformID = s.Binding.PlatformID
			v.Target = s.Config.Target
			v.Account = s.Binding.Account
			v.SubscriptionID = s.SubscriptionID
			v.Version = s.SubscriptionVersion
			v.Config = s.Config
			v.Status = s.Status
			v.Pending = len(s.Inbox)
			v.LastCheck = s.LastCheck
			v.LastFull = s.LastFull
			v.Baseline = s.Baseline
			v.EffectiveAfter = s.DedupFloor
			v.RetryAt = s.RetryAt
			v.ErrorCode = s.ErrorCode
			v.DeliveryErrorCode = s.DeliveryErrorCode
			v.Metrics = s.Metrics
			v.Skipped = s.Skipped
			if s.Gap != nil {
				v.Gap = s.Gap
			}
			if s.Scan != nil {
				v.Progress = struct {
					From  time.Time `json:"from"`
					Until time.Time `json:"until"`
					Stage string    `json:"stage"`
				}{s.Scan.From, s.Scan.Until, "scan"}
			}
			return v
		},
		Summary: func(state notification.State, _ time.Time) platforms.NotificationSummary {
			s := platforms.NotificationNative(state).(native.State)
			v := platforms.NotificationBaseSummary(s, s.RuntimeState)
			if s.Gap != nil {
				v.Gap = s.Gap.Reason
			}
			return v
		},
	}
}
func BindExecution(source notification.Source, h notification.RuntimeHost, e platforms.NotificationExecution) (notification.Runtime, error) {
	s, ok := source.(*native.Source)
	if !ok || e.Read == nil {
		return notification.Runtime{}, notification.ErrRequest
	}
	bound := *s
	bound.Read = func(ctx context.Context, q native.QueryScope, path string, values url.Values) (json.RawMessage, error) {
		b := q.Binding
		a := platforms.NotificationAccess{Key: notification.Key{Owner: q.Owner, Source: native.MessagesSourceID, SubscriptionID: q.SubscriptionID}, Version: q.SubscriptionVersion, Target: q.Target, Account: notification.Account{PlatformID: b.PlatformID, Generation: b.Generation, Identity: b.Account, PlatformVersion: q.PlatformVersion, CredentialVersion: b.CredentialVersion, CredentialFingerprint: b.Fingerprint}}
		r, err := e.Read(ctx, a, path, values, http.Header{}, native.MaxResponseBytes)
		if err != nil {
			return nil, err
		}
		return r.Data, nil
	}
	return BindRuntime(&bound, h)
}
func BindRuntime(source notification.Source, h notification.RuntimeHost) (notification.Runtime, error) {
	s, ok := source.(*native.Source)
	if !ok || s == nil || h == nil {
		return notification.Runtime{}, notification.ErrRequest
	}
	bound := *s
	return notification.Runtime{Source: &bound, Admit: func(_ context.Context, state notification.State) (notification.Scope, error) {
		s, ok := state.(native.State)
		if !ok {
			return notification.Scope{}, notification.ErrInvalid
		}
		a, e := h.Account(s.RoomIdentity, s.Binding.PlatformID)
		if e != nil {
			return notification.Scope{}, e
		}
		b := native.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}
		if b.Generation != s.Binding.Generation || b.Account != s.Binding.Account {
			return notification.Scope{}, notification.ErrConflict
		}
		if b != s.Binding || a.CLIProfile != nil {
			return notification.Scope{}, platform.ErrCredential
		}
		q := native.QueryScope{Binding: b, Owner: s.RoomIdentity, Target: s.Config.Target, SubscriptionID: s.SubscriptionID, PlatformVersion: a.PlatformVersion, Username: a.Username, SubscriptionVersion: s.SubscriptionVersion}
		data, _ := json.Marshal(q)
		return notification.Scope{Data: data, Revision: fmt.Sprintf("%d|%s", a.PlatformVersion, data), CredentialStamp: fmt.Sprintf("%d|%s", b.CredentialVersion, b.Fingerprint)}, nil
	}, CheckLoaded: func(owner platform.RoomIdentity) error {
		for _, state := range h.States(owner) {
			s, ok := state.(native.State)
			if !ok || s.Validate(owner) != nil {
				return notification.ErrInvalid
			}
		}
		return nil
	}}, nil
}
