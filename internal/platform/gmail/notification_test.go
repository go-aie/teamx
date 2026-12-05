package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

type notificationHost struct {
	s       State
	now     time.Time
	limit   notification.Limits
	fail    bool
	commits int
	lastErr error
}

func (h *notificationHost) Read(context.Context) (notification.State, notification.Scope, error) {
	q := QueryScope{Binding: h.s.Binding, Owner: h.s.RoomIdentity, Target: h.s.Config.Target, SubscriptionID: h.s.SubscriptionID, PlatformVersion: 1, SubscriptionVersion: h.s.SubscriptionVersion}
	b, _ := json.Marshal(q)
	return h.s.Clone(), notification.Scope{Data: b}, nil
}
func (h *notificationHost) Commit(s notification.State) error {
	if h.fail {
		return errors.New("save failed")
	}
	h.lastErr = s.Validate(h.s.RoomIdentity)
	if h.lastErr != nil {
		return h.lastErr
	}
	h.s = s.(State).Clone()
	h.commits++
	return nil
}
func (h *notificationHost) Now() time.Time                       { return h.now }
func (h *notificationHost) Jitter(d time.Duration) time.Duration { return d }
func (h *notificationHost) Limits() notification.Limits          { return h.limit }
func (h *notificationHost) ConsumeForce() bool                   { return false }
func notificationFixture(t *testing.T) *notificationHost {
	t.Helper()
	now := time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)
	b := Binding{PlatformID: strings.Repeat("a", 32), Generation: strings.Repeat("b", 32), Account: platform.AccountIdentity{Provider: "gmail", Instance: Origin, ID: platform.ExternalID{Namespace: "google:sub", Value: "opaque-sub"}}, CredentialVersion: 1, Fingerprint: strings.Repeat("c", 64)}
	c := DefaultConfig(b.PlatformID)
	c.Enabled = true
	c.Target = notification.Target{Mode: "inbox", AgentID: "reader", MembershipID: "member-reader"}
	s, e := Configure(platform.RoomIdentity{RoomID: "room", RoomInstance: strings.Repeat("d", 32)}, nil, b, c, now)
	if e != nil {
		t.Fatal(e)
	}
	return &notificationHost{s: s, now: now.Add(time.Second), limit: notification.DefaultLimits()}
}
func notificationMailJSON(id, thread string, at time.Time, labels []string) json.RawMessage {
	b, _ := json.Marshal(nativeMessage{ID: id, ThreadID: thread, InternalDate: fmt.Sprint(at.UnixMilli()), LabelIDs: labels, Payload: &part{MIME: "text/plain", Headers: []Header{{Name: "Subject", Value: "hello"}, {Name: "From", Value: "external@example.test"}}}})
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	m["payload"].(map[string]any)["body"] = map[string]any{"data": base64.RawURLEncoding.EncodeToString([]byte("external body")), "size": 13}
	b, _ = json.Marshal(m)
	return b
}
func runUntil(t *testing.T, h *notificationHost, r notification.Runner, predicate func() bool) {
	t.Helper()
	for range 120 {
		if predicate() {
			return
		}
		before := h.commits
		_, _ = r.Step(t.Context())
		if h.lastErr != nil {
			t.Fatal(h.lastErr)
		}
		if h.commits == before {
			t.Fatalf("no progress status=%s code=%s scan=%+v page=%+v", h.s.Status, h.s.ErrorCode, h.s.Scan, h.s.Page)
		}
	}
	t.Fatal("did not converge")
}
func TestNotificationScanHistoryDurablePagesAndCodec(t *testing.T) {
	h := notificationFixture(t)
	scanPages, historyPages, reads := 0, 0, 0
	historyStart := []string{}
	source := &Source{Read: func(_ context.Context, _ QueryScope, path string, q url.Values) (json.RawMessage, error) {
		reads++
		switch path {
		case "profile":
			return json.RawMessage(`{"emailAddress":"person@example.test","historyId":"900719925474099312345"}`), nil
		case "messages":
			scanPages++
			if q.Get("pageToken") == "" {
				return json.RawMessage(`{"messages":[{"id":"a1"},{"id":"a2"}],"nextPageToken":"scan-next"}`), nil
			}
			return json.RawMessage(`{"messages":[{"id":"a3"},{"id":"a4"}]}`), nil
		case "history":
			historyPages++
			historyStart = append(historyStart, q.Get("startHistoryId"))
			if q.Get("pageToken") == "" {
				return json.RawMessage(`{"history":[{"id":"900719925474099312346","messages":[{"id":"bad"}],"messagesAdded":[{"message":{"id":"a1"}},{"message":{"id":"a5"}},{"message":{"id":"a5"}}]}],"nextPageToken":"history-next","historyId":"900719925474099312348"}`), nil
			}
			return json.RawMessage(`{"history":[{"id":"900719925474099312347","labelsAdded":[{"message":{"id":"a6"}}],"messagesAdded":[{"message":{"id":"a7"}}]}],"historyId":"900719925474099312349"}`), nil
		case "messages/a1", "messages/a2":
			return notificationMailJSON(strings.TrimPrefix(path, "messages/"), "ff", h.s.Baseline, []string{"INBOX"}), nil
		case "messages/a3":
			return notificationMailJSON("a3", "ff", h.s.Baseline.Add(-time.Second), []string{"INBOX"}), nil
		case "messages/a4":
			return notificationMailJSON("a4", "ff", h.now, []string{"SENT"}), nil
		case "messages/a5":
			return notificationMailJSON("a5", "ff", h.now.Add(time.Second), []string{"INBOX", "UNREAD"}), nil
		case "messages/a7":
			return nil, &Error{Status: 404, Code: "not_found"}
		}
		t.Fatalf("unexpected query %s", path)
		return nil, nil
	}}
	r := source.NewRunner(h)
	runUntil(t, h, r, func() bool { return h.s.Page != nil && h.s.Page.Done == 1 })
	// A failed commit cannot advance the page or pending queue. Restart uses only
	// the previous durable state and rereads exactly that candidate.
	old := h.s.Clone()
	h.fail = true
	_, _ = r.Step(t.Context())
	if !reflect.DeepEqual(h.s, old) {
		t.Fatal("failed save advanced state")
	}
	h.fail = false
	bytes, _ := json.Marshal(h.s)
	loaded, e := source.Decode(bytes, h.s.RoomIdentity)
	if e != nil {
		t.Fatal(e)
	}
	h.s = loaded.(State)
	r = source.NewRunner(h)
	runUntil(t, h, r, func() bool { return !h.s.LastFull.IsZero() })
	if scanPages != 2 || historyPages != 2 || len(h.s.Inbox) != 3 || len(h.s.Observed) != 5 || h.s.HistoryID != "900719925474099312349" || historyStart[0] != historyStart[1] || h.s.Skipped["message_unavailable"] != 1 {
		t.Fatalf("scan=%d history=%d pending=%d observed=%d skipped=%v", scanPages, historyPages, len(h.s.Inbox), len(h.s.Observed), h.s.Skipped)
	}
	caps := NotificationCapabilities()
	groups := map[string]bool{}
	for _, i := range h.s.PendingItems() {
		q, e := caps.Input.EncodeStoredInput(i)
		if e != nil {
			t.Fatal(e)
		}
		projection, e := caps.Input.Codec.Decode(1, q.Payload)
		if e != nil {
			t.Fatal(e)
		}
		g, _ := json.Marshal(projection.Group)
		groups[string(g)] = true
		rec := inputstream.StoredRecord{Schema: 1, Payload: q.Payload, Channel: q.Channel, CreatedAt: q.CreatedAt, DeliveryID: q.DeliveryID, DeliveryDigest: q.DeliveryDigest}
		if e = (inputCodec{}).ValidateStoredRecord(rec); e != nil {
			t.Fatal(e)
		}
		ref, e := ResolveNotification(i.Source, h.now)
		if e != nil || ref.Target.Object.ID.Value != i.Order {
			t.Fatal("reference", e)
		}
		h.s = h.s.Acknowledge(i.Key).(State)
		if _, seen := h.s.Observed[i.Key]; !seen {
			t.Fatal("ack removed dedup")
		}
	}
	if len(groups) != 1 {
		t.Fatal("same thread not grouped")
	}
	// The completed poll waits its configured interval, without another GET.
	before := reads
	_, _ = r.Step(t.Context())
	if reads != before {
		t.Fatal("busy poll")
	}
}
func TestNotificationGapPauseCapacityAndRecovery(t *testing.T) {
	h := notificationFixture(t)
	source := &Source{Read: func(_ context.Context, _ QueryScope, path string, q url.Values) (json.RawMessage, error) {
		switch path {
		case "profile":
			return json.RawMessage(`{"emailAddress":"person@example.test","historyId":"200"}`), nil
		case "messages":
			return json.RawMessage(`{"messages":[{"id":"aa"}]}`), nil
		case "messages/aa":
			return notificationMailJSON("aa", "bb", h.s.Baseline, []string{"INBOX"}), nil
		case "history":
			if q.Get("startHistoryId") == "100" {
				return nil, &Error{Status: 404, Code: "not_found"}
			}
			return json.RawMessage(`{"historyId":"300"}`), nil
		}
		return nil, errors.New("unexpected")
	}}
	h.s.HistoryID = "100"
	h.s.LastFull = h.now.Add(-24 * time.Hour)
	h.s.Status = "running"
	r := source.NewRunner(h)
	_, _ = r.Step(t.Context())
	if h.s.Gap == nil || !h.s.Gap.Recovering || h.s.HistoryID != "" {
		t.Fatal("404 did not persist gap")
	}
	runUntil(t, h, r, func() bool { return h.s.Page != nil && len(h.s.Inbox) == 1 })
	h.limit.Inbox = 1
	before := h.s.Clone()
	_, _ = r.Step(t.Context())
	_, _ = r.Step(t.Context())
	if h.s.Status != "capacity" || len(h.s.Inbox) != len(before.Inbox) {
		t.Fatal("capacity advanced")
	}
	c := h.s.Config
	c.Enabled = false
	n, e := Configure(h.s.RoomIdentity, &h.s, h.s.Binding, c, h.now)
	if e != nil {
		t.Fatal(e)
	}
	h.s = n
	old := h.s.Clone()
	_, _ = r.Step(t.Context())
	if !reflect.DeepEqual(old, h.s) {
		t.Fatal("paused query")
	}
	c.Enabled = true
	n, e = Configure(h.s.RoomIdentity, &h.s, h.s.Binding, c, h.now)
	if e != nil {
		t.Fatal(e)
	}
	h.s = n
	for k := range h.s.Inbox {
		h.s = h.s.Acknowledge(k).(State)
	}
	runUntil(t, h, r, func() bool { return h.s.HistoryID == "300" })
	if h.s.Gap.Recovering || h.s.Baseline != old.Baseline {
		t.Fatal("recovery changed baseline")
	}
}
func TestNotificationStrictStateAndRequestShapes(t *testing.T) {
	h := notificationFixture(t)
	b, _ := json.Marshal(h.s)
	source := &Source{}
	if _, e := source.Decode(b, h.s.RoomIdentity); e != nil {
		t.Fatal(e)
	}
	var v map[string]any
	_ = json.Unmarshal(b, &v)
	v["extra"] = "bad"
	b, _ = json.Marshal(v)
	if _, e := source.Decode(b, h.s.RoomIdentity); e == nil {
		t.Fatal("unknown field accepted")
	}
	b, _ = json.Marshal(h.s)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(b, &m)
	m["history_id"] = json.RawMessage(`9007199254740993`)
	b, _ = json.Marshal(m)
	if _, e := source.Decode(b, h.s.RoomIdentity); e == nil {
		t.Fatal("numeric history accepted")
	}
	c := h.s.Config
	c.IntervalSeconds = 29
	if _, e := NormalizeConfig(c); e == nil {
		t.Fatal("short interval")
	}
	c = h.s.Config
	c.BackfillStart = c.BackfillStart.Add(-time.Second)
	if _, e := Configure(h.s.RoomIdentity, &h.s, h.s.Binding, c, h.now); e == nil {
		t.Fatal("changed start")
	}
}

func TestNotificationLargeMessageUsesMetadataAndRetainsIncompleteEvidence(t *testing.T) {
	h := notificationFixture(t)
	h.s.HistoryID = "100"
	h.s.Status = "running"
	h.s.Page = &Page{IDs: []string{"aa"}, EndHistory: "200"}
	calls := 0
	source := &Source{Read: func(_ context.Context, _ QueryScope, path string, q url.Values) (json.RawMessage, error) {
		calls++
		if path != "messages/aa" {
			t.Fatal(path)
		}
		if q.Get("format") == "full" {
			return nil, &Error{Code: "too_large"}
		}
		return notificationMailJSON("aa", "ff", h.s.Baseline, []string{"INBOX"}), nil
	}}
	r := source.NewRunner(h)
	_, _ = r.Step(t.Context())
	if !h.s.Page.MetadataOnly || h.s.Page.Done != 0 {
		t.Fatal("fallback advanced")
	}
	b, _ := json.Marshal(h.s)
	loaded, e := source.Decode(b, h.s.RoomIdentity)
	if e != nil {
		t.Fatal(e)
	}
	h.s = loaded.(State)
	r = source.NewRunner(h)
	_, _ = r.Step(t.Context())
	if calls != 2 || len(h.s.Inbox) != 1 || !h.s.PendingItems()[0].Content.Truncated || !strings.Contains(h.s.PendingItems()[0].Text, "内容不完整") {
		t.Fatal("incomplete metadata not preserved")
	}
}
func TestNotificationExpiryPinsActiveScanAndProvesReleasedReceipt(t *testing.T) {
	h := notificationFixture(t)
	i := messageItem(h.s, Message{ID: "aa", ThreadID: "bb", InternalDate: fmt.Sprint(h.s.Baseline.UnixMilli()), Body: "test", Complete: true}, "person@example.test")
	h.s.Observed[i.Key] = Observation{Created: i.CreatedAt, Reason: "delivered"}
	h.s.Inbox[i.Key] = i
	h.s.LastFull = h.now
	h.s.Scan = &Scan{From: h.s.Baseline, Until: h.now, Anchor: "100", Tokens: []string{}}
	n := h.s.Expire(h.now.Add(time.Second)).(State)
	if n.DedupFloor != h.s.DedupFloor || len(n.Inbox) != 0 || len(n.Observed) != 1 {
		t.Fatal("expiry broke pinned dedup")
	}
	n.Scan = nil
	n = n.Expire(h.now.Add(time.Second)).(State)
	if len(n.Observed) != 0 {
		t.Fatal("expiry unbounded")
	}
	if _, ok := n.SourceTerminal(i); !ok {
		t.Fatal("missing monotonic release proof")
	}
}
func TestNotificationPageExpiryAndRateBackoffDoNotSkipProgress(t *testing.T) {
	for _, status := range []int{400, 403, 429} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			h := notificationFixture(t)
			h.s.HistoryID = "100"
			h.s.HistoryToken = "page"
			h.s.HistoryTokens = []string{"page"}
			h.s.Status = "running"
			calls := 0
			source := &Source{Read: func(context.Context, QueryScope, string, url.Values) (json.RawMessage, error) {
				calls++
				code := map[int]string{400: "query_failed", 403: "permission_denied", 429: "rate_limited"}[status]
				return nil, &Error{Status: status, Code: code, RetryAfter: time.Minute}
			}}
			r := source.NewRunner(h)
			_, _ = r.Step(t.Context())
			if status == 400 {
				if h.s.Gap == nil || h.s.HistoryID != "" {
					t.Fatal("page not recovered")
				}
			} else {
				if h.s.HistoryID != "100" || h.s.HistoryToken != "page" {
					t.Fatal("error skipped")
				}
				if status == 403 && !h.s.QueryPaused() {
					t.Fatal("permission denial kept requesting")
				}
				_, _ = r.Step(t.Context())
				if calls != 1 {
					t.Fatal("backoff ignored")
				}
			}
		})
	}
}
func TestNotificationBeforeAnchorAndDuringScanArrivalWindow(t *testing.T) {
	h := notificationFixture(t)
	source := &Source{Read: func(_ context.Context, _ QueryScope, path string, q url.Values) (json.RawMessage, error) {
		switch path {
		case "profile":
			return json.RawMessage(`{"emailAddress":"person@example.test","historyId":"100"}`), nil
		case "messages":
			return json.RawMessage(`{"messages":[{"id":"aa"},{"id":"ab"}]}`), nil
		case "history":
			return json.RawMessage(`{"history":[{"id":"101","messagesAdded":[{"message":{"id":"ab"}}]}],"historyId":"102"}`), nil
		case "messages/aa":
			return notificationMailJSON("aa", "bb", h.s.Baseline.Add(500*time.Millisecond), []string{"INBOX"}), nil
		case "messages/ab":
			return notificationMailJSON("ab", "bb", h.now.Add(2*time.Second), []string{"INBOX"}), nil
		}
		return nil, errors.New("unexpected")
	}}
	r := source.NewRunner(h)
	for range 40 {
		before := 0
		wrapped := source.Read
		source.Read = func(c context.Context, q QueryScope, p string, v url.Values) (json.RawMessage, error) {
			before++
			return wrapped(c, q, p, v)
		}
		_, _ = r.Step(t.Context())
		source.Read = wrapped
		if before > 1 {
			t.Fatal("more than one remote query in Step")
		}
		if !h.s.LastFull.IsZero() {
			break
		}
	}
	if len(h.s.Inbox) != 2 || h.s.HistoryID != "102" {
		t.Fatal("arrival window lost message")
	}
}

func TestNotificationReleaseRejectsDifferentRouteAndExcludedObservation(t *testing.T) {
	h := notificationFixture(t)
	i := messageItem(h.s, Message{ID: "aa", ThreadID: "bb", InternalDate: fmt.Sprint(h.s.Baseline.UnixMilli()), Body: "test", Complete: true}, "person@example.test")
	h.s.Observed[i.Key] = Observation{Created: i.CreatedAt, Reason: "delivered"}
	if _, ok := h.s.SourceTerminal(i); !ok {
		t.Fatal("valid receipt held")
	}
	bad := i
	bad.Route.Target.MembershipID = "other"
	if _, ok := h.s.SourceTerminal(bad); ok {
		t.Fatal("foreign target released")
	}
	h.s.Observed[i.Key] = Observation{Created: i.CreatedAt, Reason: "outside_inbox"}
	if _, ok := h.s.SourceTerminal(i); ok {
		t.Fatal("excluded candidate released as delivered")
	}
}

func TestNotificationMailTextAndDisplayFieldsStaySeparate(t *testing.T) {
	h := notificationFixture(t)
	n := nativeMail(t, `<h2>Review</h2><p>Please <a href="https://example.test/review?id=42">check the proposal</a>.</p><ul><li>Read</li><li>Reply</li></ul>`)
	n.Payload.MIME = "text/html"
	n.Payload.Headers = []Header{{Name: "Subject", Value: "Review *draft* [42]"}, {Name: "From", Value: "Reddit <noreply@redditmail.com>"}, {Name: "Message-ID", Value: "<review.42@example.test>"}}
	m, err := normalize(n)
	if err != nil {
		t.Fatal(err)
	}
	i := messageItem(h.s, m, "reader+work@example.test")
	v := notification.Project(i)
	if v.Sender.Name != "Reddit <noreply@redditmail.com>" || v.Conversation.Name != "Review *draft* [42]" {
		t.Fatalf("Markdown escaping leaked into display facts: %+v", v.Content)
	}
	if !strings.Contains(i.Text, `Review \*draft\* \[42\]`) || !strings.Contains(i.Text, `\<noreply＠redditmail.com\>`) || strings.Contains(i.Text, "<h2>") {
		t.Fatalf("notification text lost literal external-material quoting: %s", i.Text)
	}
	if !strings.Contains(i.Text, "> ## Review") || !strings.Contains(i.Text, "[check the proposal](<https://example.test/review?id=42>)") || !strings.Contains(m.Body, "[check the proposal](<https://example.test/review?id=42>)") || !strings.Contains(m.Body, "\n- Read\n- Reply") || v.Truncated {
		t.Fatalf("lost useful mail content: %q", m.Body)
	}
	u, err := url.Parse(v.Conversation.URL)
	if err != nil || u.Scheme != "https" || u.Host != "mail.google.com" || u.Query().Get("authuser") != "reader+work@example.test" || u.Fragment != "search/rfc822msgid:review.42@example.test" {
		t.Fatalf("wrong mailbox search URL: %q (%v)", v.Conversation.URL, err)
	}
	caps := NotificationCapabilities()
	q, err := caps.Input.EncodeStoredInput(i)
	if err != nil {
		t.Fatal(err)
	}
	record := inputstream.StoredRecord{Schema: 1, Channel: q.Channel, DeliveryID: q.DeliveryID, CreatedAt: q.CreatedAt, Payload: q.Payload, DeliveryDigest: q.DeliveryDigest}
	loaded, err := caps.Input.DecodeStoredInput(record)
	if err != nil || !reflect.DeepEqual(i, loaded) {
		t.Fatalf("mail preview changed durable input: %v", err)
	}
	// Older snapshots without a browser URL retain the same schema and codec.
	i.Content.Conversation.URL = ""
	if _, err := caps.Input.EncodeStoredInput(i); err != nil {
		t.Fatal(err)
	}
}

func TestMailMessageURLRequiresMailboxAndOneMessageID(t *testing.T) {
	for _, tc := range []struct{ mailbox, id string }{
		{"", "<message@example.test>"}, {"reader@example.test", ""},
		{"reader@example.test", "not-an-id"}, {"reader@example.test", "<message@example.test> OR from:other@example.test"},
		{"reader@example.test", "message@example.test\nnext@example.test"}, {"reader@example.test", `"a b"@example.test`},
	} {
		if got := mailMessageURL(tc.mailbox, tc.id); got != "" {
			t.Fatalf("invented link for %q: %s", tc.id, got)
		}
	}
}

func TestNotificationMailHeaderAndBodyBudgetsRemainBounded(t *testing.T) {
	h := notificationFixture(t)
	i := messageItem(h.s, Message{ID: "aa", ThreadID: "bb", InternalDate: fmt.Sprint(h.s.Baseline.UnixMilli()), Headers: []Header{{Name: "Subject", Value: strings.Repeat("<@*\\", 1024)}, {Name: "From", Value: "External\r\n@operator\x00"}}, Body: strings.Repeat("界<@*", 8<<10), Complete: true}, "reader@example.test")
	if err := validateItem(i); err != nil || !i.Content.Truncated || len(i.Text) > 16<<10 || strings.ContainsAny(i.Content.Sender.Name, "\r\n\x00") || !strings.Contains(i.Text, notification.TruncatedBodyNotice) {
		t.Fatalf("bytes=%d truncated=%v sender=%q err=%v", len(i.Text), i.Content.Truncated, i.Content.Sender.Name, err)
	}
}

func TestNewsletterMarkdownMatchesSharedRendererFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/newsletter.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		HTML, Markdown        string
		CodeHTML              string                            `json:"code_html"`
		CodeLimit             int                               `json:"code_limit"`
		TruncatedCodeMarkdown string                            `json:"truncated_code_markdown"`
		NestedCodes           []struct{ HTML, Markdown string } `json:"nested_codes"`
	}
	if err = json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	n := nativeMail(t, fixture.HTML)
	n.Payload.MIME = "text/html"
	m, err := normalize(n)
	if err != nil || m.BodyFormat != "text/markdown" || m.Body != fixture.Markdown {
		t.Fatalf("body=%q err=%v", m.Body, err)
	}
	h := notificationFixture(t)
	i := messageItem(h.s, m, "reader@example.test")
	if err := validateItem(i); err != nil || !strings.HasSuffix(i.Text, "> "+strings.ReplaceAll(fixture.Markdown, "\n", "\n> ")) {
		t.Fatalf("text=%q err=%v", i.Text, err)
	}
	code, err := htmlMarkdown(fixture.CodeHTML)
	if err != nil {
		t.Fatal(err)
	}
	if got, truncated := boundedMailMarkdown(code, fixture.CodeLimit); !truncated || got != fixture.TruncatedCodeMarkdown {
		t.Fatalf("truncated code=%q", got)
	}
	for _, nested := range fixture.NestedCodes {
		code, err := htmlMarkdown(nested.HTML)
		if err != nil {
			t.Fatal(err)
		}
		if got, truncated := boundedMailMarkdown(code, fixture.CodeLimit); !truncated || got != nested.Markdown {
			t.Fatalf("nested code=%q", got)
		}
	}
}

func TestMarkdownNotificationKeepsBodyBudgetAndTruncationNotice(t *testing.T) {
	h := notificationFixture(t)
	for _, source := range []string{
		strings.Repeat("<p>x</p>", 10<<10),
		`<p>Summary <a href="https://click.example.test/` + strings.Repeat("track", 4<<10) + `">Read more</a></p>`,
		"<pre>" + strings.Repeat("code\n", 4<<10) + "</pre>",
	} {
		n := nativeMail(t, source)
		n.Payload.MIME = "text/html"
		m, err := normalize(n)
		if err != nil {
			t.Fatal(err)
		}
		i := messageItem(h.s, m, "reader@example.test")
		if err := validateItem(i); err != nil || !i.Content.Truncated || len(i.Text) > 16<<10 || !strings.Contains(i.Text, notification.TruncatedBodyNotice) || strings.Contains(i.Text, "https://click.example.test/") {
			t.Fatalf("bytes=%d truncated=%v err=%v", len(i.Text), i.Content.Truncated, err)
		}
	}
}
