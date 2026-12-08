package gmail

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
)

var MessagesSourceID = notification.SourceID{Provider: "gmail", Channel: "messages"}

const MinIntervalSeconds = 30
const MaxIntervalSeconds = 3600
const notificationPageSize = 100

type Config struct {
	Version         int                 `json:"version"`
	PlatformID      string              `json:"platform_id"`
	Target          notification.Target `json:"target"`
	Enabled         bool                `json:"enabled"`
	Label           string              `json:"label"`
	IntervalSeconds int                 `json:"interval_seconds"`
	BackfillSeconds int                 `json:"backfill_seconds"`
	BackfillStart   time.Time           `json:"backfill_start,omitzero"`
	LabelFilter     LabelFilter         `json:"label_filter"`
}

// Historical operation receipts retain the exact v1 config shape. In
// particular reading a completed receipt must not add a v2 clear-filter field.
// Invalid v1 filters are still serialized so strict decoding rejects them.
func (c Config) MarshalJSON() ([]byte, error) {
	type plain Config
	if c.Version != 1 || !c.LabelFilter.Empty() {
		return json.Marshal(plain(c))
	}
	return json.Marshal(struct {
		plain
		LabelFilter *LabelFilter `json:"label_filter,omitempty"`
	}{plain: plain(c)})
}

func DefaultConfig(id string) Config {
	return Config{Version: 2, PlatformID: id, Label: "INBOX", IntervalSeconds: 60}
}
func DecodeConfig(b json.RawMessage) (Config, error) {
	var c Config
	if inputstream.StrictDecode(b, &c) != nil {
		return c, notification.ErrRequest
	}
	return NormalizeConfig(c)
}
func validBackfill(seconds int, start time.Time) bool {
	normalized, e := notification.NormalizeBackfill(seconds, start)
	return e == nil && normalized.Equal(start)
}
func NormalizeConfig(c Config) (Config, error) {
	if (c.Version != 1 && c.Version != 2) || !tool.OpaqueID(c.PlatformID) || !c.Target.Valid() || c.Target.Mode != "inbox" || c.Label != "INBOX" || c.IntervalSeconds < MinIntervalSeconds || c.IntervalSeconds > MaxIntervalSeconds || !validBackfill(c.BackfillSeconds, c.BackfillStart) {
		return c, notification.ErrRequest
	}
	if c.Version == 1 && !c.LabelFilter.Empty() {
		return c, notification.ErrRequest
	}
	filter, err := NormalizeLabelFilter(c.LabelFilter)
	if err != nil {
		return c, err
	}
	c.LabelFilter = filter
	return c, nil
}

type Binding struct {
	PlatformID        string                   `json:"platform_id"`
	Generation        string                   `json:"generation"`
	Account           platform.AccountIdentity `json:"account"`
	CredentialVersion uint64                   `json:"credential_version"`
	Fingerprint       string                   `json:"fingerprint"`
}

func (b Binding) Valid() bool {
	return tool.OpaqueID(b.PlatformID) && tool.OpaqueID(b.Generation) && b.Account.Provider == "gmail" && b.Account.Instance == Origin && ValidSubject(b.Account.ID) && b.CredentialVersion > 0 && len(b.Fingerprint) == 64 && strings.Trim(b.Fingerprint, "0123456789abcdef") == ""
}

type QueryScope struct {
	Binding             Binding               `json:"binding"`
	Owner               platform.RoomIdentity `json:"owner"`
	Target              notification.Target   `json:"target"`
	SubscriptionID      string                `json:"subscription_id"`
	PlatformVersion     uint64                `json:"platform_version"`
	SubscriptionVersion uint64                `json:"subscription_version"`
	Username            string                `json:"username"`
}
type Observation struct {
	Created time.Time `json:"created"`
	Reason  string    `json:"reason"`
}

// Page is committed before any detail request. The continuation is published only
// after every candidate's delivery or exclusion has been durably accounted for.
type Page struct {
	IDs          []string `json:"ids"`
	Done         int      `json:"done"`
	Next         string   `json:"next,omitempty"`
	EndHistory   string   `json:"end_history,omitempty"`
	MetadataOnly bool     `json:"metadata_only,omitempty"`
}
type Scan struct {
	From   time.Time `json:"from"`
	Until  time.Time `json:"until"`
	Anchor string    `json:"anchor"`
	Token  string    `json:"token,omitempty"`
	Tokens []string  `json:"tokens"`
}
type Gap struct {
	Reason          string    `json:"reason"`
	Detected        time.Time `json:"detected"`
	From            time.Time `json:"from"`
	UncoveredBefore bool      `json:"uncovered_before"`
	Recovering      bool      `json:"recovering"`
}
type State struct {
	platform.RoomIdentity
	Schema              int                          `json:"schema"`
	SubscriptionID      string                       `json:"subscription_id"`
	SubscriptionVersion uint64                       `json:"subscription_version"`
	Binding             Binding                      `json:"binding"`
	Config              Config                       `json:"config"`
	Baseline            time.Time                    `json:"baseline"`
	DedupFloor          time.Time                    `json:"dedup_floor"`
	HistoryID           string                       `json:"history_id,omitempty"`
	HistoryToken        string                       `json:"history_token,omitempty"`
	HistoryTokens       []string                     `json:"history_tokens"`
	Scan                *Scan                        `json:"scan,omitempty"`
	Page                *Page                        `json:"page,omitempty"`
	Gap                 *Gap                         `json:"gap,omitempty"`
	Observed            map[string]Observation       `json:"observed"`
	Inbox               map[string]notification.Item `json:"inbox"`
	LastCheck           time.Time                    `json:"last_check,omitzero"`
	LastFull            time.Time                    `json:"last_full,omitzero"`
	NextCheck           time.Time                    `json:"next_check,omitzero"`
	Skipped             map[string]int               `json:"skipped"`
	notification.RuntimeState
}

func hash(v any) string                                       { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func messageKey(a platform.AccountIdentity, id string) string { return hash([]any{a, "message", id}) }
func validHistory(s string) bool {
	return len(s) > 0 && len(s) <= 64 && strings.Trim(s, "0123456789") == ""
}
func validToken(s string) bool { return len(s) <= 8192 && !strings.ContainsAny(s, "\r\n\x00") }
func (s State) Metadata() notification.Metadata {
	return notification.Metadata{Key: notification.Key{Owner: s.RoomIdentity, Source: MessagesSourceID, SubscriptionID: s.SubscriptionID}, Target: s.Config.Target, Version: s.SubscriptionVersion, Enabled: s.Config.Enabled, PlatformID: s.Binding.PlatformID, Observed: len(s.Observed), Pending: len(s.Inbox), DeliveryError: s.DeliveryErrorCode}
}
func (s State) Validate(owner platform.RoomIdentity) error {
	c, e := NormalizeConfig(s.Config)
	if e != nil || !EqualConfig(c, s.Config) || c.Version != 2 || s.Schema != 2 || owner != s.RoomIdentity || owner.RoomID == "" || owner.RoomInstance == "" || !tool.OpaqueID(s.SubscriptionID) || s.SubscriptionVersion == 0 || !s.Binding.Valid() || s.Binding.PlatformID != c.PlatformID || s.Baseline.IsZero() || s.DedupFloor.Before(s.Baseline) || s.Observed == nil || s.Inbox == nil || s.Skipped == nil || s.RuntimeState.Validate(c.Enabled) != nil || s.HistoryID != "" && !validHistory(s.HistoryID) || !validToken(s.HistoryToken) || len(s.HistoryTokens) > 1000 {
		return notification.ErrInvalid
	}
	if !c.BackfillStart.IsZero() && !c.BackfillStart.Equal(s.Baseline) {
		return notification.ErrInvalid
	}
	if s.HistoryToken != "" && s.HistoryID == "" || !validTokens(s.HistoryTokens, s.HistoryToken) {
		return notification.ErrInvalid
	}
	if v := s.Scan; v != nil {
		if v.From.Before(s.DedupFloor) || v.Until.Before(v.From) || !validHistory(v.Anchor) || !validToken(v.Token) || len(v.Tokens) > 1000 || !validTokens(v.Tokens, v.Token) || s.HistoryID != "" || s.HistoryToken != "" {
			return notification.ErrInvalid
		}
	}
	if p := s.Page; p != nil {
		if len(p.IDs) > 50000 || p.Done < 0 || p.Done > len(p.IDs) || !validToken(p.Next) || s.Scan == nil && !validHistory(p.EndHistory) {
			return notification.ErrInvalid
		}
		for _, id := range p.IDs {
			if !validMessageID(id) {
				return notification.ErrInvalid
			}
		}
	}
	if s.Gap != nil && (s.Gap.Reason == "" || s.Gap.Detected.IsZero() || s.Gap.From.Before(s.Baseline)) {
		return notification.ErrInvalid
	}
	for k, o := range s.Observed {
		if len(k) != 64 || strings.Trim(k, "0123456789abcdef") != "" || o.Created.IsZero() || !validObservation(o.Reason) {
			return notification.ErrInvalid
		}
	}
	for reason, count := range s.Skipped {
		if !validObservation(reason) || reason == "delivered" || count < 0 {
			return notification.ErrInvalid
		}
	}
	for k, i := range s.Inbox {
		o, ok := s.Observed[k]
		if !ok || o.Reason != "delivered" || !o.Created.Equal(i.CreatedAt) || validateItem(i) != nil || i.Key != k || i.Source.SubscriptionID != s.SubscriptionID || i.Source.Reference.RecipientID != s.Binding.Account.ID || i.Route.Target != c.Target || !i.Route.Valid(s.SubscriptionVersion) || i.DeliveryID != i.Route.DeliveryID(notification.DeliveryID(s.Metadata().Key, k)) {
			return notification.ErrInvalid
		}
	}
	return nil
}
func (s State) Clone() State {
	b, _ := json.Marshal(s)
	var n State
	_ = json.Unmarshal(b, &n)
	return n
}
func (s State) CloneState() notification.State { return s.Clone() }
func (s State) PendingItems() []notification.Item {
	out := []notification.Item{}
	for _, i := range s.Inbox {
		out = append(out, i)
	}
	slices.SortFunc(out, func(a, b notification.Item) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return out
}
func (s State) Notification(k string) (notification.Item, bool) { i, ok := s.Inbox[k]; return i, ok }
func (s State) Acknowledge(k string) notification.State {
	n := s.Clone()
	delete(n.Inbox, k)
	n.ResumeCapacity()
	n.DeliveryErrorCode = ""
	return n
}
func (s State) WithDeliveryError(code string) notification.State {
	n := s.Clone()
	n.DeliveryErrorCode = code
	return n
}
func (s State) InvalidateCredential() (notification.State, error) {
	n := s.Clone()
	if n.SubscriptionVersion == ^uint64(0) {
		return nil, notification.ErrCapacity
	}
	n.SubscriptionVersion++
	n.RuntimeState.InvalidateCredential(n.Config.Enabled)
	return n, nil
}
func (s State) ScopeFailed(e error) notification.State {
	n := s.Clone()
	n.RuntimeState.ScopeFailed(e)
	return n
}
func (s State) NotificationOwner() platform.RoomIdentity { return s.RoomIdentity }
func Configure(owner platform.RoomIdentity, current *State, b Binding, c Config, now time.Time) (State, error) {
	c, e := NormalizeConfig(c)
	if e != nil {
		return State{}, e
	}
	if c.BackfillStart.After(now) {
		return State{}, notification.ErrRequest
	}
	if current != nil && c.Version == 1 && !current.Config.LabelFilter.Empty() {
		return State{}, fmt.Errorf("%w: observe version 2 config before replacing label_filter", notification.ErrRequest)
	}
	c.Version = 2
	var n State
	if current == nil {
		baseline, e := notification.BackfillBaseline(c.BackfillSeconds, c.BackfillStart, now)
		if e != nil {
			return n, e
		}
		var id [16]byte
		if _, e = rand.Read(id[:]); e != nil {
			return n, e
		}
		// Freeze before profile/H0. Relative starts never move on retry or restart.
		baseline = baseline.UTC().Truncate(time.Second)
		c.BackfillSeconds = 0
		c.BackfillStart = baseline
		n = State{RoomIdentity: owner, Schema: 2, SubscriptionID: hex.EncodeToString(id[:]), Baseline: baseline, DedupFloor: baseline, Observed: map[string]Observation{}, Inbox: map[string]notification.Item{}, Skipped: map[string]int{}, HistoryTokens: []string{}}
	} else {
		n = current.Clone()
		if b == (Binding{}) && !c.Enabled {
			b = n.Binding
		}
		if b.PlatformID != n.Binding.PlatformID || b.Generation != n.Binding.Generation || b.Account != n.Binding.Account || c.Target != n.Config.Target {
			return n, notification.ErrConflict
		}
		if c.BackfillSeconds != n.Config.BackfillSeconds || !c.BackfillStart.Equal(n.Config.BackfillStart) {
			return n, notification.ErrRequest
		}
	}
	if n.SubscriptionVersion == ^uint64(0) {
		return n, notification.ErrCapacity
	}
	n.SubscriptionVersion++
	n.Binding = b
	n.Config = c
	n.NextCheck = time.Time{}
	n.RuntimeState.Reset(c.Enabled, n.LastFull.IsZero())
	return n, n.Validate(owner)
}

// The existing expiry policy supplies the only permitted discard boundary.
// Running scans pin deduplication until their fixed interval has completed.
func (s State) Expire(cutoff time.Time) notification.State {
	n := s.Clone()
	if cutoff.After(n.ExpiredBefore) {
		n.ExpiredBefore = cutoff
	}
	if cutoff.After(n.DedupFloor) && n.Scan == nil && n.Page == nil && n.HistoryToken == "" {
		floor := minTime(cutoff, n.LastFull)
		if floor.After(n.DedupFloor) {
			n.DedupFloor = floor
		}
	}
	for k, o := range n.Observed {
		if notification.Expired(o.Created, n.ExpiredBefore) {
			if _, pending := n.Inbox[k]; pending {
				delete(n.Inbox, k)
				n.Metrics.ExpiredSkipped++
			}
		}
		if o.Created.Before(n.DedupFloor) {
			if _, pending := n.Inbox[k]; !pending {
				delete(n.Observed, k)
			}
		}
	}
	if len(n.Observed) < len(s.Observed) || len(n.Inbox) < len(s.Inbox) {
		n.ResumeCapacity()
	}
	return n
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func (s State) SourceTerminal(i notification.Item) (string, bool) {
	if validateItem(i) != nil || i.Source.SubscriptionID != s.SubscriptionID || i.Source.Reference.RecipientID != s.Binding.Account.ID || i.Route.Target != s.Config.Target || !i.Route.Valid(s.SubscriptionVersion) || i.DeliveryID != i.Route.DeliveryID(notification.DeliveryID(s.Metadata().Key, i.Key)) {
		return "", false
	}
	o, ok := s.Observed[i.Key]
	if ok && o.Reason == "delivered" && o.Created.Equal(i.CreatedAt) {
		return "committed_observation", true
	}
	return "committed_expiry_floor", notification.Expired(i.CreatedAt, s.ExpiredBefore)
}
func (s State) QueryPaused() bool { return s.RuntimeState.QueryPaused() }

func validObservation(reason string) bool {
	switch reason {
	case "delivered", "outside_inbox", "before_start", "message_unavailable", "expired", "label_filtered":
		return true
	}
	return false
}
func validTokens(tokens []string, current string) bool {
	seen := map[string]bool{}
	for _, token := range tokens {
		if token == "" || !validToken(token) || seen[token] {
			return false
		}
		seen[token] = true
	}
	return current == "" && len(tokens) == 0 || len(tokens) > 0 && tokens[len(tokens)-1] == current
}
