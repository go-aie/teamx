package accountplatform

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/go-aie/teamx/platform"
	platforms "github.com/go-aie/teamx/platform/account"
	"github.com/go-aie/teamx/platform/notification"
)

type Config struct {
	Schema          int                 `json:"schema"`
	PlatformID      string              `json:"platform_id"`
	Target          notification.Target `json:"target"`
	Enabled         bool                `json:"enabled"`
	IntervalSeconds int                 `json:"interval_seconds"`
}

func DefaultConfig(id string, target notification.Target) Config {
	return Config{Schema: 1, PlatformID: id, Target: target, IntervalSeconds: 3}
}
func (c Config) valid() bool {
	return c.Schema == 1 && c.PlatformID != "" && c.Target.Valid() && c.Target.Mode == "inbox" && c.IntervalSeconds >= 1 && c.IntervalSeconds <= 3600
}
func strict(data []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return notification.ErrRequest
	}
	return nil
}
func decodeConfig(raw json.RawMessage) (any, error) {
	var c Config
	if strict(raw, &c) != nil || !c.valid() {
		return nil, notification.ErrRequest
	}
	return c, nil
}
func configHeader(v any) (platforms.NotificationConfigHeader, error) {
	c, ok := v.(Config)
	if !ok || !c.valid() {
		return platforms.NotificationConfigHeader{}, notification.ErrRequest
	}
	return platforms.NotificationConfigHeader{PlatformID: c.PlatformID, Target: c.Target, Enabled: c.Enabled}, nil
}

type State struct {
	Schema        int                   `json:"schema"`
	Provider      string                `json:"provider"`
	Owner         platform.RoomIdentity `json:"owner"`
	Subscription  string                `json:"subscription_id"`
	Version       uint64                `json:"version"`
	Config        Config                `json:"config"`
	Account       notification.Account  `json:"account"`
	Cursor        int                   `json:"cursor"`
	Pending       *notification.Item    `json:"pending,omitempty"`
	Paused        bool                  `json:"paused,omitempty"`
	Retired       bool                  `json:"retired,omitempty"`
	DeliveryError string                `json:"delivery_error,omitempty"`
}

func SourceID(provider string) notification.SourceID {
	return notification.SourceID{Provider: provider, Channel: "updates"}
}
func (s State) Metadata() notification.Metadata {
	n := 0
	if s.Pending != nil {
		n = 1
	}
	return notification.Metadata{Key: notification.Key{Owner: s.Owner, Source: SourceID(s.Provider), SubscriptionID: s.Subscription}, Version: s.Version, Target: s.Config.Target, PlatformID: s.Config.PlatformID, Enabled: s.Config.Enabled, Retired: s.Retired, Observed: s.Cursor, Pending: n, DeliveryError: s.DeliveryError}
}
func (s State) Validate(owner platform.RoomIdentity) error {
	id, err := hex.DecodeString(s.Subscription)
	if s.Schema != 1 || s.Provider == "" || s.Owner != owner || owner.RoomID == "" || owner.RoomInstance == "" || err != nil || len(id) != 16 || s.Version == 0 || !s.Config.valid() || s.Cursor < 0 || s.Cursor > 1 || s.Account.PlatformID != s.Config.PlatformID || s.Account.Identity.Provider != s.Provider || !s.Account.Identity.Valid() || s.Account.Generation == "" || s.Account.CredentialVersion == 0 || s.Account.PlatformVersion == 0 || s.Account.Identity.ID.Namespace != "controlled:subject" || s.Account.CLIProfile == nil || s.Account.CLIProfile.Profile != s.Account.Identity.ID.Value {
		return notification.ErrInvalid
	}
	if s.Pending != nil {
		item := s.Pending
		if s.Cursor != 1 || item.Key != "one" || item.DeliveryID != notification.DeliveryID(s.Metadata().Key, item.Key) || item.Source.Provider != s.Provider || item.Source.Channel != "updates" || item.Source.SubscriptionID != s.Subscription || item.Source.Instance != s.Account.Identity.Instance || item.Source.Reference.RecipientID != s.Account.Identity.ID || item.Route.Target != s.Config.Target || !item.Route.Valid(s.Version) || item.CreatedAt.IsZero() || item.Text != s.Account.CLIProfile.Profile+"/notification" {
			return notification.ErrInvalid
		}
	}
	return nil
}
func (s State) CloneState() notification.State {
	if s.Pending != nil {
		p := *s.Pending
		s.Pending = &p
	}
	if s.Account.CLIProfile != nil {
		p := *s.Account.CLIProfile
		s.Account.CLIProfile = &p
	}
	return s
}
func (s State) PendingItems() []notification.Item {
	if s.Pending == nil {
		return nil
	}
	return []notification.Item{*s.Pending}
}
func (s State) Notification(key string) (notification.Item, bool) {
	if s.Pending == nil || s.Pending.Key != key {
		return notification.Item{}, false
	}
	return *s.Pending, true
}
func (s State) Acknowledge(key string) notification.State {
	if s.Pending != nil && s.Pending.Key == key {
		s.Pending = nil
		s.DeliveryError = ""
	}
	return s
}
func (s State) WithDeliveryError(code string) notification.State { s.DeliveryError = code; return s }
func (s State) InvalidateCredential() (notification.State, error) {
	s.Paused = true
	s.Version++
	return s, nil
}
func (s State) ScopeFailed(error) notification.State { s.Paused = true; return s }
func (s State) QueryPaused() bool                    { return s.Paused }

type source struct {
	provider string
	native   Native
}

func (s source) ID() notification.SourceID { return SourceID(s.provider) }
func (source) Schema() int                 { return 1 }
func (s source) Decode(b []byte, owner platform.RoomIdentity) (notification.State, error) {
	var v State
	if strict(b, &v) != nil || v.Provider != s.provider {
		return nil, notification.ErrInvalid
	}
	return v, v.Validate(owner)
}
func (s source) NewRunner(h notification.StepHost) notification.Runner { return runner{s, h} }
func (s source) bind(_ notification.Source, h notification.RuntimeHost) (notification.Runtime, error) {
	return notification.Runtime{Source: s, Admit: func(ctx context.Context, state notification.State) (notification.Scope, error) {
		if err := ctx.Err(); err != nil {
			return notification.Scope{}, err
		}
		v, ok := state.(State)
		if !ok || v.Provider != s.provider || v.Validate(v.Owner) != nil {
			return notification.Scope{}, notification.ErrInvalid
		}
		a, err := h.Account(v.Owner, v.Config.PlatformID)
		if err != nil {
			return notification.Scope{}, err
		}
		if a.Generation != v.Account.Generation || a.Identity != v.Account.Identity || a.CredentialVersion != v.Account.CredentialVersion || a.CredentialFingerprint != v.Account.CredentialFingerprint {
			return notification.Scope{}, notification.ErrConflict
		}
		raw, _ := json.Marshal(a)
		return notification.Scope{Data: raw, Revision: fmt.Sprintf("%s/%d/%d/%s", a.Generation, a.PlatformVersion, a.CredentialVersion, a.CredentialFingerprint), CredentialStamp: fmt.Sprintf("%s/%d/%s", a.Generation, a.CredentialVersion, a.CredentialFingerprint)}, nil
	}, CheckLoaded: func(owner platform.RoomIdentity) error {
		for _, v := range h.States(owner) {
			if v.Validate(owner) != nil {
				return notification.ErrInvalid
			}
		}
		return nil
	}}, nil
}

type runner struct {
	source source
	host   notification.StepHost
}

func (r runner) Step(ctx context.Context) (time.Duration, bool) {
	current, scope, err := r.host.Read(ctx)
	if err != nil {
		return time.Second, false
	}
	s := current.(State)
	if s.Cursor > 0 {
		return time.Hour, false
	}
	var a notification.Account
	if json.Unmarshal(scope.Data, &a) != nil {
		return time.Second, false
	}
	// The native endpoint is bounded, cancellable and tied to this admitted account.
	if err := r.source.native.Collect(ctx, *a.CLIProfile, a.Identity); err != nil {
		if errors.Is(err, platform.ErrCredential) {
			s.Paused = true
			if r.host.Commit(s) == nil {
				return time.Hour, true
			}
		}
		return time.Second, false
	}
	s.Cursor = 1
	key := "one"
	s.Pending = &notification.Item{Key: key, DeliveryID: notification.DeliveryID(s.Metadata().Key, key), CreatedAt: r.host.Now(), Order: key, Text: a.CLIProfile.Profile + "/notification", Route: notification.Route{Target: s.Config.Target, Version: s.Version}, Source: platform.SourceRef{Provider: s.Provider, Channel: "updates", Instance: a.Identity.Instance, SubscriptionID: s.Subscription, ItemKey: key, Reference: platform.NotificationReference{Version: 1, RecipientID: a.Identity.ID, Target: platform.ObjectReference{Type: "issue", ID: platform.ExternalID{Namespace: "controlled:issue", Value: key}}}}}
	// Never update a runtime cursor before the original owner commits the entire
	// pending candidate. The next step rereads authoritative state on every retry.
	if r.host.Commit(s) != nil {
		return time.Second, false
	}
	return time.Duration(s.Config.IntervalSeconds) * time.Second, false
}
func (e Endpoint) Collect(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e.Verify(ctx, a.Instance, p).Account != a {
		return platform.ErrCredential
	}
	return nil
}
func notificationAccount(a platforms.Account) notification.Account {
	return notification.Account{PlatformID: a.PlatformID, Generation: a.Generation, Identity: a.Identity, CLIProfile: a.CLIProfile, PlatformVersion: a.PlatformVersion, CredentialVersion: a.CredentialVersion, CredentialFingerprint: a.CredentialFingerprint}
}
func notificationApplication(provider string) *platforms.NotificationApplication {
	return &platforms.NotificationApplication{
		Settings: &platforms.NotificationSettings{Decode: decodeConfig, ConfigHeader: configHeader, Defaults: func(id string, t notification.Target) any { return DefaultConfig(id, t) }, Polling: &platforms.NotificationPollingSettings{Label: "账号更新", Channel: "updates", MinInterval: 1, MaxInterval: 3600}},
		MemberConfig: func(q platforms.NotificationMemberRequest) (platforms.NotificationMemberResult, error) {
			c := DefaultConfig(q.PlatformID, q.Target)
			if q.Config != nil {
				c = q.Config.(Config)
			}
			if q.Patch != nil {
				c = q.Patch.(Config)
			}
			if q.NotificationEnabled != nil {
				c.Enabled = *q.NotificationEnabled
			}
			if c.PlatformID != q.PlatformID || c.Target != q.Target || !c.valid() {
				return platforms.NotificationMemberResult{}, notification.ErrRequest
			}
			return platforms.NotificationMemberResult{Config: c}, nil
		},
		Inspect: func(v notification.State) (any, bool) { s, ok := v.(State); return s, ok },
		Configure: func(owner platform.RoomIdentity, current notification.State, a platforms.Account, cfg, evidence any, now time.Time, schema int) (notification.State, error) {
			c, ok := cfg.(Config)
			if !ok || !c.valid() {
				return nil, notification.ErrRequest
			}
			s := State{Schema: 1, Provider: provider, Owner: owner, Config: c, Version: 1, Account: notificationAccount(a)}
			if current != nil {
				old, ok := current.(State)
				if !ok || old.Config.PlatformID != c.PlatformID || old.Config.Target != c.Target || old.Retired {
					return nil, notification.ErrIdentity
				}
				s = old
				s.Config = c
				s.Version++
				if c.Enabled && (a.Generation != old.Account.Generation || a.Identity != old.Account.Identity) {
					return nil, notification.ErrConflict
				}
				if c.Enabled {
					s.Account = notificationAccount(a)
					s.Paused = false
				}
			} else {
				var b [16]byte
				if _, err := rand.Read(b[:]); err != nil {
					return nil, err
				}
				s.Subscription = hex.EncodeToString(b[:])
			}
			return s, s.Validate(owner)
		},
		NeedsRecovery: func(v notification.State, verified bool) bool { return v.(State).Paused },
		Recover: func(v notification.State, a platforms.Account, _ time.Time, _ bool, _ int) (notification.State, error) {
			s := v.(State)
			if a.Generation != s.Account.Generation || a.Identity != s.Account.Identity {
				return nil, notification.ErrConflict
			}
			s.Account = notificationAccount(a)
			s.Paused = false
			s.Version++
			return s, s.Validate(s.Owner)
		},
		Summary: func(v notification.State, _ time.Time) platforms.NotificationSummary {
			s := v.(State)
			return notificationSummary(s)
		},
		View: func(owner platform.RoomIdentity, v notification.State, _ time.Time, _ notification.ExpiryPolicy, _ int) platforms.NotificationView {
			out := platforms.NotificationView{RoomIdentity: owner, SourceID: SourceID(provider), Available: true, Status: "idle"}
			if v == nil {
				return out
			}
			s := v.(State)
			meta := s.Metadata()
			out.PlatformID = s.Config.PlatformID
			out.Target = s.Config.Target
			out.Account = s.Account.Identity
			out.SubscriptionID = s.Subscription
			out.Version = s.Version
			out.Config = s.Config
			out.Pending = meta.Pending
			out.Retired = s.Retired
			out.DeliveryErrorCode = s.DeliveryError
			if !s.Config.Enabled {
				out.Status = "disabled"
			}
			if s.Paused {
				out.Status = "paused"
				out.ErrorCode = "credential_rejected"
			}
			return out
		},
	}
}
func notificationSummary(s State) platforms.NotificationSummary {
	m := s.Metadata()
	return platforms.NotificationSummary{Target: m.Target, Version: m.Version, Enabled: m.Enabled, Retired: m.Retired, PlatformID: m.PlatformID, Pending: m.Pending, DeliveryError: m.DeliveryError}
}

type codec struct{ provider string }

func (c codec) Descriptor() notification.InputDescriptor {
	return notification.InputDescriptor{Provider: c.provider, Codec: c.provider + ".notification", Schema: 1, GroupingVersion: 1, Channels: []string{"updates"}, Policy: notification.DefaultInputPolicy()}
}
func (c codec) Decode(schema int, raw json.RawMessage) (notification.InputProjection, error) {
	var item notification.Item
	if schema != 1 || strict(raw, &item) != nil || item.Source.Provider != c.provider || item.Source.Channel != "updates" || item.Source.SubscriptionID == "" || !item.Route.Target.Valid() || !item.Source.Reference.Valid() || !item.Source.Reference.RecipientID.Valid() || item.DeliveryID == "" {
		return notification.InputProjection{}, notification.ErrInvalid
	}
	return notification.InputProjection{Group: notification.StoredInputGroup(item), Label: "Account updates", SourceLabel: c.provider}, nil
}
func (c codec) encode(item notification.Item) (notification.AppendRequest, error) {
	b, err := json.Marshal(item)
	if err != nil {
		return notification.AppendRequest{}, err
	}
	if _, err = c.Decode(1, b); err != nil {
		return notification.AppendRequest{}, err
	}
	return notification.AppendRequest{DeliveryID: item.DeliveryID, Channel: item.Source.Channel, CreatedAt: item.CreatedAt, Payload: b, DeliveryDigest: notification.InputDigest(b)}, nil
}
func (c codec) decode(r notification.StoredRecord) (notification.Item, error) {
	var item notification.Item
	if strict(r.Payload, &item) != nil {
		return item, notification.ErrInvalid
	}
	q, err := c.encode(item)
	if err != nil {
		return item, err
	}
	if r.Schema != 1 || r.Codec != c.Descriptor().Codec || r.Channel != q.Channel || r.DeliveryID != q.DeliveryID || r.DeliveryDigest != q.DeliveryDigest || !r.CreatedAt.Equal(q.CreatedAt) {
		return item, notification.ErrInvalid
	}
	return item, nil
}
