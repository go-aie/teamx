package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// NotificationRead has no credential or writer access. The selected native
// protocol validates requests, while the host admits the exact subscription.
type NotificationRead func(context.Context, QueryScope, string, url.Values) (json.RawMessage, error)
type Source struct{ Read NotificationRead }

func (*Source) ID() notification.SourceID { return MessagesSourceID }
func (*Source) Schema() int               { return 2 }
func (*Source) Decode(b []byte, owner platform.RoomIdentity) (notification.State, error) {
	var s State
	if inputstream.StrictDecode(b, &s) != nil || s.Validate(owner) != nil {
		return nil, notification.ErrInvalid
	}
	return s, nil
}
func (s *Source) NewRunner(h notification.StepHost) notification.Runner {
	return &runner{source: s, host: h}
}

type runner struct {
	source *Source
	host   notification.StepHost
}

// ReadNotification accepts only this source's bounded GET shapes. No origin,
// arbitrary headers, attachments, token APIs or write methods can be supplied.
func ReadNotification(ctx context.Context, t http.RoundTripper, a platform.AccountSnapshot, c platform.AccessCredential, path string, q url.Values) (json.RawMessage, error) {
	if a.Identity.Provider != "gmail" || a.Identity.Instance != Origin || !ValidSubject(a.Identity.ID) || c.Kind != "oauth" || c.Token.Reveal() == "" {
		return nil, failure("identity_mismatch")
	}
	allowed := map[string]bool{}
	switch {
	case path == "profile":
		allowed = map[string]bool{"fields": q.Get("fields") == "emailAddress,historyId"}
	case path == "messages":
		allowed = map[string]bool{"labelIds": q.Get("labelIds") == "INBOX", "maxResults": q.Get("maxResults") == strconv.Itoa(notificationPageSize), "q": len(q.Get("q")) < 200 && strings.HasPrefix(q.Get("q"), "after:"), "pageToken": validToken(q.Get("pageToken"))}
	case path == "history":
		allowed = map[string]bool{"startHistoryId": validHistory(q.Get("startHistoryId")), "maxResults": q.Get("maxResults") == strconv.Itoa(notificationPageSize), "historyTypes": q.Get("historyTypes") == "messageAdded", "pageToken": validToken(q.Get("pageToken"))}
	case strings.HasPrefix(path, "messages/") && validMessageID(strings.TrimPrefix(path, "messages/")):
		allowed = map[string]bool{"format": q.Get("format") == "full" || q.Get("format") == "metadata"}
	default:
		return nil, failure("invalid_request")
	}
	for k, v := range q {
		if !allowed[k] || len(v) != 1 {
			return nil, failure("invalid_request")
		}
	}
	for k, ok := range allowed {
		if !ok || k != "pageToken" && len(q[k]) != 1 {
			return nil, failure("invalid_request")
		}
	}
	var b json.RawMessage
	if e := requestLimit(ctx, t, "GET", Origin+"/gmail/v1/users/me/"+path+"?"+q.Encode(), nil, c.Token, &b, MaxResponseBytes); e != nil {
		return nil, e
	}
	return b, nil
}
func (r *runner) Step(ctx context.Context) (time.Duration, bool) {
	state, scope, e := r.host.Read(ctx)
	if e != nil {
		return time.Second, false
	}
	s, ok := state.(State)
	if !ok || !s.Config.Enabled || s.QueryPaused() {
		return time.Second, false
	}
	now := r.host.Now()
	force := r.host.ConsumeForce()
	if now.Before(s.ServerNotBefore) {
		return s.ServerNotBefore.Sub(now), false
	}
	if now.Before(s.RetryAt) {
		return s.RetryAt.Sub(now), false
	}
	if !force && now.Before(s.NextCheck) {
		return s.NextCheck.Sub(now), false
	}
	var q QueryScope
	if inputstream.StrictDecode(scope.Data, &q) != nil || q.Binding != s.Binding || q.Owner != s.RoomIdentity || q.Target != s.Config.Target || q.SubscriptionID != s.SubscriptionID || q.SubscriptionVersion != s.SubscriptionVersion || q.PlatformVersion == 0 || r.source.Read == nil {
		return time.Second, false
	}
	n := s.Expire(r.host.Limits().ExpireBefore).(State)
	commit := func() (time.Duration, bool) {
		if n.Validate(n.RoomIdentity) != nil || r.host.Commit(n) != nil {
			return time.Second, false
		}
		return 0, false
	}
	// Finalize a fully processed page in a separate durable local step. Never
	// publish a continuation before its pending/exclusion evidence is persisted.
	if p := n.Page; p != nil && p.Done == len(p.IDs) {
		if n.Scan != nil {
			if p.Next != "" {
				if slices.Contains(n.Scan.Tokens, p.Next) || len(n.Scan.Tokens) >= 1000 {
					n.beginGap("pagination_discontinuous", now)
					return commit()
				}
				n.Scan.Tokens = append(n.Scan.Tokens, p.Next)
				n.Scan.Token = p.Next
			} else {
				n.HistoryID = n.Scan.Anchor
				n.Scan = nil
				n.HistoryToken = ""
				n.HistoryTokens = []string{}
			}
		} else {
			if p.Next != "" {
				if slices.Contains(n.HistoryTokens, p.Next) || len(n.HistoryTokens) >= 1000 {
					n.beginGap("pagination_discontinuous", now)
					return commit()
				}
				n.HistoryTokens = append(n.HistoryTokens, p.Next)
				n.HistoryToken = p.Next
			} else {
				n.HistoryID = p.EndHistory
				n.HistoryToken = ""
				n.HistoryTokens = []string{}
				n.LastFull = now
				n.NextCheck = now.Add(time.Duration(n.Config.IntervalSeconds) * time.Second)
				if n.Gap != nil {
					n.Gap.Recovering = false
				}
			}
		}
		n.Page = nil
		return commit()
	}
	limits := r.host.Limits()
	if len(n.Inbox) >= limits.Inbox || len(n.Observed) >= limits.Observed {
		n.Status = "capacity"
		n.ErrorCode = "capacity"
		return commit()
	}
	var path string
	values := url.Values{}
	switch {
	case n.Page != nil:
		path = "messages/" + n.Page.IDs[n.Page.Done]
		values.Set("format", "full")
		if n.Page.MetadataOnly {
			values.Set("format", "metadata")
		}
	case n.HistoryID == "" && n.Scan == nil:
		path = "profile"
		values.Set("fields", "emailAddress,historyId")
	case n.Scan != nil:
		path = "messages"
		values = url.Values{"labelIds": {"INBOX"}, "maxResults": {strconv.Itoa(notificationPageSize)}, "q": {fmt.Sprintf("after:%d before:%d", n.Scan.From.Unix()-1, n.Scan.Until.Unix()+1)}}
		if n.Scan.Token != "" {
			values.Set("pageToken", n.Scan.Token)
		}
	default:
		path = "history"
		values = url.Values{"startHistoryId": {n.HistoryID}, "maxResults": {strconv.Itoa(notificationPageSize)}, "historyTypes": {"messageAdded"}}
		if n.HistoryToken != "" {
			values.Set("pageToken", n.HistoryToken)
		}
	}
	// Observed IDs can be skipped without another network call, including a
	// repeated messageAdded record or a replay after a failed acknowledgment.
	if n.Page != nil {
		if _, seen := n.Observed[messageKey(n.Binding.Account, n.Page.IDs[n.Page.Done])]; seen {
			n.Page.Done++
			n.Page.MetadataOnly = false
			return commit()
		}
	}
	query, cancel := notification.QueryContext(ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	raw, e := r.source.Read(query, q, path, values)
	n.LastCheck = now
	if ctx.Err() != nil {
		return time.Second, false
	}
	if e != nil {
		var native *Error
		errors.As(e, &native)
		if native != nil && native.Code == "too_large" && n.Page != nil && !n.Page.MetadataOnly {
			n.Page.MetadataOnly = true
			n.Metrics.Calls++
			return commit()
		}
		if native != nil && native.Status == 404 && strings.HasPrefix(path, "messages/") {
			id := n.Page.IDs[n.Page.Done]
			n.Observed[messageKey(n.Binding.Account, id)] = Observation{Created: now, Reason: "message_unavailable"}
			n.Skipped["message_unavailable"]++
			n.Page.Done++
			n.Page.MetadataOnly = false
			n.Metrics.Calls++
			return commit()
		}
		if native != nil && (native.Status == 404 && path == "history" || native.Status == 400 && (n.HistoryToken != "" || n.Scan != nil && n.Scan.Token != "")) {
			n.beginGap("history_or_page_expired", now)
			n.Metrics.Calls++
			return commit()
		}
		delay := n.RuntimeState.Failure(now, notification.Failure{Called: true, Duration: time.Since(start)}, r.host.Jitter)
		n.ErrorCode = Diagnostic(e)
		if native != nil && native.RetryAfter > 0 {
			n.ServerNotBefore = now.Add(native.RetryAfter)
			n.RetryAt = n.ServerNotBefore
			delay = native.RetryAfter
		}
		if errors.Is(e, notification.ErrConflict) {
			n.RuntimeState.ScopeFailed(e)
		}
		if errors.Is(e, platform.ErrCredential) || n.ErrorCode == "reauthorization_required" || native != nil && native.Status == 403 && n.ErrorCode != "quota_exceeded" && n.ErrorCode != "rate_limited" {
			n.RuntimeState.InvalidateCredential(true)
			n.ErrorCode = Diagnostic(e)
		}
		if n.Validate(n.RoomIdentity) == nil {
			_ = r.host.Commit(n)
		}
		return delay, false
	}
	n.Metrics.Calls++
	n.Metrics.ResponseBytes += int64(len(raw))
	n.Metrics.DurationMS += time.Since(start).Milliseconds()
	n.RuntimeState.Reset(true, n.LastFull.IsZero())
	switch {
	case n.Page != nil:
		var v nativeMessage
		if json.Unmarshal(raw, &v) != nil || v.ID != n.Page.IDs[n.Page.Done] {
			return r.invalid(n, now)
		}
		m, err := normalize(v)
		if err != nil {
			return r.invalid(n, now)
		}
		if n.Page.MetadataOnly {
			m.Complete = false
			m.Reasons = append(m.Reasons, "response_too_large")
		}
		createdMillis, err := strconv.ParseInt(m.InternalDate, 10, 64)
		if err != nil {
			return r.invalid(n, now)
		}
		created := time.UnixMilli(createdMillis).UTC()
		// Later arrivals belong to history after the fixed scan anchor, even
		// when their current labels would otherwise exclude them.
		if n.Scan != nil && created.After(n.Scan.Until) {
			n.Page.Done++
			n.Page.MetadataOnly = false
			return commit()
		}
		reason := "delivered"
		if !slices.Contains(m.LabelIDs, "INBOX") || slices.Contains(m.LabelIDs, "SPAM") || slices.Contains(m.LabelIDs, "TRASH") || slices.Contains(m.LabelIDs, "DRAFT") {
			reason = "outside_inbox"
		} else if created.Before(n.Baseline) || created.Before(n.DedupFloor) {
			reason = "before_start"
		} else if notification.Expired(created, n.ExpiredBefore) {
			reason = "expired"
		} else if !MatchLabelFilter(n.Config.LabelFilter, m.LabelIDs) {
			reason = "label_filtered"
		}
		key := messageKey(n.Binding.Account, m.ID)
		n.Observed[key] = Observation{Created: created, Reason: reason}
		if reason == "delivered" {
			item := messageItem(n, m, q.Username)
			n.Inbox[key] = item
			n.Metrics.NewItems++
		} else {
			n.Skipped[reason]++
		}
		n.Page.Done++
		n.Page.MetadataOnly = false
	case path == "profile":
		var p struct {
			Email   string `json:"emailAddress"`
			History string `json:"historyId"`
		}
		if json.Unmarshal(raw, &p) != nil || !validEmail(p.Email) || !validHistory(p.History) {
			return r.invalid(n, now)
		}
		if q.Username != "" && !strings.EqualFold(p.Email, q.Username) {
			n.RuntimeState.InvalidateCredential(true)
			n.ErrorCode = "identity_mismatch"
			return commit()
		}
		n.Scan = &Scan{From: n.DedupFloor, Until: now, Anchor: p.History, Tokens: []string{}}
	case path == "messages":
		var p struct {
			Messages []MessageID `json:"messages"`
			Next     string      `json:"nextPageToken"`
		}
		if json.Unmarshal(raw, &p) != nil || len(p.Messages) > notificationPageSize || !validToken(p.Next) {
			return r.invalid(n, now)
		}
		page := &Page{IDs: []string{}, Next: p.Next}
		for _, m := range p.Messages {
			if !validMessageID(m.ID) {
				return r.invalid(n, now)
			}
			page.IDs = append(page.IDs, m.ID)
		}
		n.Page = page
	case path == "history":
		var p struct {
			History []struct {
				ID    string `json:"id"`
				Added []struct {
					Message MessageID `json:"message"`
				} `json:"messagesAdded"`
			} `json:"history"`
			Next      string `json:"nextPageToken"`
			HistoryID string `json:"historyId"`
		}
		if json.Unmarshal(raw, &p) != nil || len(p.History) > notificationPageSize || !validHistory(p.HistoryID) || !validToken(p.Next) {
			return r.invalid(n, now)
		}
		page := &Page{IDs: []string{}, Next: p.Next, EndHistory: p.HistoryID}
		seen := map[string]bool{}
		for _, h := range p.History {
			if !validHistory(h.ID) {
				return r.invalid(n, now)
			}
			for _, v := range h.Added {
				if !validMessageID(v.Message.ID) {
					return r.invalid(n, now)
				}
				if !seen[v.Message.ID] {
					page.IDs = append(page.IDs, v.Message.ID)
					seen[v.Message.ID] = true
				}
			}
		}
		if len(page.IDs) > 50000 {
			return r.invalid(n, now)
		}
		n.Page = page
	}
	data, _ := json.Marshal(n)
	if int64(len(data)) > limits.Bytes {
		n = s.Clone()
		n.Status = "capacity"
		n.ErrorCode = "capacity"
	}
	return commit()
}
func (r *runner) invalid(n State, now time.Time) (time.Duration, bool) {
	delay := n.RuntimeState.Failure(now, notification.Failure{}, r.host.Jitter)
	n.ErrorCode = "invalid_response"
	_ = r.host.Commit(n)
	return delay, false
}
func (s *State) beginGap(reason string, now time.Time) {
	s.Gap = &Gap{Reason: reason, Detected: now, From: s.DedupFloor, UncoveredBefore: s.DedupFloor.After(s.Baseline), Recovering: true}
	s.HistoryID = ""
	s.HistoryToken = ""
	s.HistoryTokens = []string{}
	s.Page = nil
	s.Scan = nil
	s.NextCheck = time.Time{}
	s.RuntimeState.Reset(true, true)
}
