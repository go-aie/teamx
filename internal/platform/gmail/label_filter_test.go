package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform/notification"
)

func TestLabelFilterNormalizationAndMatching(t *testing.T) {
	f, err := NormalizeLabelFilter(LabelFilter{IncludeAny: []string{"work-opaque", "IMPORTANT", "work-opaque"}, ExcludeAny: []string{"CATEGORY_PROMOTIONS"}})
	if err != nil || !reflect.DeepEqual(f.IncludeAny, []string{"IMPORTANT", "work-opaque"}) {
		t.Fatal(f, err)
	}
	for _, tc := range []struct {
		labels []string
		want   bool
	}{
		{nil, false}, {[]string{"UNREAD"}, false}, {[]string{"work-opaque"}, true},
		{[]string{"IMPORTANT"}, true}, {[]string{"work-opaque", "CATEGORY_PROMOTIONS"}, false},
	} {
		if got := MatchLabelFilter(f, tc.labels); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if !MatchLabelFilter(LabelFilter{}, nil) || !MatchLabelFilter(LabelFilter{ExcludeAny: []string{"deleted-id"}}, []string{"INBOX"}) {
		t.Fatal("empty/deleted exclude")
	}
	if MatchLabelFilter(LabelFilter{IncludeAny: []string{"deleted-id"}}, []string{"INBOX", "same-name-new-id"}) {
		t.Fatal("missing include widened reception")
	}
	for _, f := range []LabelFilter{
		{IncludeAny: []string{"x"}, ExcludeAny: []string{"x"}},
		{IncludeAny: []string{"INBOX"}}, {ExcludeAny: []string{"SPAM"}},
		{IncludeAny: []string{"CATEGORY_PURCHASES"}}, {IncludeAny: []string{"SENT"}},
		{IncludeAny: []string{""}}, {IncludeAny: []string{" x"}}, {IncludeAny: []string{"x\n"}},
		{IncludeAny: []string{string([]byte{0xff})}}, {IncludeAny: []string{strings.Repeat("x", 257)}},
		{IncludeAny: make([]string, 101)}, {ExcludeAny: make([]string, 101)},
	} {
		if _, err := NormalizeLabelFilter(f); err == nil {
			t.Fatalf("accepted %+v", f)
		}
	}
	h := notificationFixture(t)
	c := h.s.Config
	c.LabelFilter = LabelFilter{IncludeAny: []string{"work-opaque", "IMPORTANT", "work-opaque"}}
	n, err := Configure(h.s.RoomIdentity, &h.s, h.s.Binding, c, h.now)
	if err != nil {
		t.Fatal(err)
	}
	c.LabelFilter.IncludeAny[0] = "changed"
	clone := n.Clone()
	clone.Config.LabelFilter.IncludeAny[0] = "changed"
	if n.Config.LabelFilter.IncludeAny[0] != "IMPORTANT" || n.Validate(n.RoomIdentity) != nil {
		t.Fatal("config alias")
	}
	zone := n.Config
	zone.BackfillStart = zone.BackfillStart.In(time.FixedZone("other", 3600))
	if !EqualConfig(n.Config, zone) {
		t.Fatal("timestamp semantic comparison")
	}
	v1 := n.Config
	v1.Version = 1
	v1.LabelFilter = LabelFilter{}
	if _, err := Configure(n.RoomIdentity, &n, n.Binding, v1, h.now); !errors.Is(err, notification.ErrRequest) {
		t.Fatal("v1 erased filter", err)
	}
	v2 := n.Config
	v2.LabelFilter = LabelFilter{}
	if cleared, err := Configure(n.RoomIdentity, &n, n.Binding, v2, h.now); err != nil || !cleared.Config.LabelFilter.Empty() {
		t.Fatal("v2 clear", err)
	}
	raw, _ := json.Marshal(h.s.Config)
	var wire map[string]any
	_ = json.Unmarshal(raw, &wire)
	wire["label_filter"] = map[string]any{"include_any": []string{}, "unknown": true}
	raw, _ = json.Marshal(wire)
	if _, err := DecodeConfig(raw); err == nil {
		t.Fatal("unknown filter field")
	}
}

func TestNotificationLabelFilterCandidateCommit(t *testing.T) {
	for _, stage := range []string{"scan", "history", "recovery", "metadata"} {
		t.Run(stage, func(t *testing.T) {
			h := notificationFixture(t)
			h.s.Config.LabelFilter = LabelFilter{IncludeAny: []string{"work"}, ExcludeAny: []string{"CATEGORY_SOCIAL"}}
			h.s.HistoryID = "100"
			h.s.Page = &Page{IDs: []string{"a1", "a2", "a3", "a4", "a5", "a2"}, EndHistory: "102"}
			if stage == "scan" || stage == "recovery" {
				h.s.HistoryID = ""
				h.s.Scan = &Scan{From: h.s.Baseline, Until: h.now, Anchor: "100", Tokens: []string{}}
				if stage == "recovery" {
					h.s.Gap = &Gap{Reason: "history_or_page_expired", Detected: h.now, From: h.s.Baseline, Recovering: true}
				}
			}
			reads := map[string]int{}
			r := (&Source{Read: func(_ context.Context, _ QueryScope, path string, q url.Values) (json.RawMessage, error) {
				id := strings.TrimPrefix(path, "messages/")
				reads[id]++
				if stage == "metadata" && q.Get("format") == "full" {
					return nil, failure("too_large")
				}
				labels := map[string][]string{"a1": {"INBOX", "work"}, "a2": {"INBOX", "work", "CATEGORY_SOCIAL"}, "a3": {"INBOX", "UNREAD"}, "a4": {"INBOX", "SPAM", "work"}, "a5": {"INBOX", "work"}}
				return notificationMailJSON(id, "ff", h.s.Baseline, labels[id]), nil
			}}).NewRunner(h)
			h.fail = true
			_, _ = r.Step(t.Context())
			if h.s.Page.Done != 0 || len(h.s.Observed) != 0 || len(h.s.Inbox) != 0 {
				t.Fatal("failed commit advanced")
			}
			h.fail = false
			runUntil(t, h, r, func() bool { return h.s.Page == nil })
			if len(h.s.Inbox) != 2 || len(h.s.Observed) != 5 || h.s.Skipped["label_filtered"] != 2 || h.s.Skipped["outside_inbox"] != 1 {
				t.Fatalf("pending=%d observed=%d skipped=%v", len(h.s.Inbox), len(h.s.Observed), h.s.Skipped)
			}
			wantReads := 1
			if stage == "metadata" {
				wantReads = 2
			}
			if reads["a2"] != wantReads {
				t.Fatal("duplicate filtered candidate reread", reads)
			}
			before := h.s.Clone()
			cfg := h.s.Config
			cfg.LabelFilter = LabelFilter{IncludeAny: []string{"never"}}
			n, err := Configure(h.s.RoomIdentity, &h.s, h.s.Binding, cfg, h.now)
			if err != nil || !reflect.DeepEqual(n.Inbox, before.Inbox) || !reflect.DeepEqual(n.Observed, before.Observed) || n.HistoryID != before.HistoryID || !n.DedupFloor.Equal(before.DedupFloor) {
				t.Fatal("rule update rewrote evidence", err)
			}
			h.s = n
			h.s.Page = &Page{IDs: []string{"a1", "a2", "a6"}, EndHistory: "103"}
			r = (&Source{Read: func(_ context.Context, _ QueryScope, path string, _ url.Values) (json.RawMessage, error) {
				if path != "messages/a6" {
					t.Fatal("observed reconsidered", path)
				}
				return notificationMailJSON("a6", "ff", h.now, []string{"INBOX", "work"}), nil
			}}).NewRunner(h)
			runUntil(t, h, r, func() bool { return h.s.Page == nil })
			if len(h.s.Inbox) != 2 || h.s.Skipped["label_filtered"] != 3 {
				t.Fatal("new rule not applied")
			}
		})
	}
}

func TestNotificationLabelFieldsAndScanUntil(t *testing.T) {
	for _, labels := range []string{`[]`, `null`, `"bad"`, `[1]`, `[""]`, `["INBOX"]`, `omitted`} {
		for _, later := range []bool{false, true} {
			t.Run(labels+"/"+map[bool]string{true: "later", false: "current"}[later], func(t *testing.T) {
				h := notificationFixture(t)
				h.s.Scan = &Scan{From: h.s.Baseline, Until: h.now, Anchor: "100", Tokens: []string{}}
				h.s.Page = &Page{IDs: []string{"a1"}}
				h.s.Config.LabelFilter = LabelFilter{IncludeAny: []string{"work"}}
				at := h.now
				if later {
					at = at.Add(time.Second)
				}
				raw := notificationMailJSON("a1", "ff", at, nil)
				var obj map[string]json.RawMessage
				_ = json.Unmarshal(raw, &obj)
				if labels == "omitted" {
					delete(obj, "labelIds")
				} else {
					obj["labelIds"] = json.RawMessage(labels)
				}
				raw, _ = json.Marshal(obj)
				r := (&Source{Read: func(context.Context, QueryScope, string, url.Values) (json.RawMessage, error) { return raw, nil }}).NewRunner(h)
				_, _ = r.Step(t.Context())
				invalid := labels == `"bad"` || labels == `[1]` || labels == `[""]`
				if invalid {
					if h.s.Page.Done != 0 || h.s.ErrorCode != "invalid_response" || len(h.s.Observed) != 0 {
						t.Fatal("invalid response advanced")
					}
				} else if later {
					if h.s.Page.Done != 1 || len(h.s.Observed) != 0 || len(h.s.Skipped) != 0 {
						t.Fatal("late arrival observed")
					}
				} else {
					reason := "outside_inbox"
					if labels == `["INBOX"]` {
						reason = "label_filtered"
					}
					if h.s.Page.Done != 1 || h.s.Skipped[reason] != 1 || len(h.s.Inbox) != 0 {
						t.Fatal("wrong exclusion", h.s.Skipped)
					}
					_, _ = r.Step(t.Context())
					if h.s.Page != nil || h.s.HistoryID != "100" || len(h.s.Inbox) != 0 {
						t.Fatal("all-filtered page stalled")
					}

				}
			})
		}
	}
}

func TestNotificationUpgradePreservesStateAndStrictOldCodec(t *testing.T) {
	h := notificationFixture(t)
	h.s.Scan = &Scan{From: h.s.Baseline, Until: h.now, Anchor: "100", Tokens: []string{"next"}, Token: "next"}
	h.s.Page = &Page{IDs: []string{"a1", "a2"}, Done: 1, Next: "last"}
	m, _ := normalizeMessageForUpgradeTest(h)
	key := messageKey(h.s.Binding.Account, m.ID)
	h.s.Observed[key] = Observation{Created: h.s.Baseline, Reason: "delivered"}
	h.s.Inbox[key] = messageItem(h.s, m, "person@example.test")
	h.s.Observed[strings.Repeat("e", 64)] = Observation{Created: h.s.Baseline, Reason: "outside_inbox"}
	h.s.Skipped["outside_inbox"] = 1
	want := h.s.Clone()
	raw, _ := json.Marshal(want)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	var cfg map[string]json.RawMessage
	_ = json.Unmarshal(fields["config"], &cfg)
	delete(cfg, "label_filter")
	cfg["version"] = json.RawMessage(`1`)
	fields["config"], _ = json.Marshal(cfg)
	fields["schema"] = json.RawMessage(`1`)
	old, _ := json.Marshal(fields)
	if _, err := (&Source{}).Decode(old, h.s.RoomIdentity); err == nil {
		t.Fatal("runtime accepted schema 1")
	}
	after, err := UpgradeState(old, h.s.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	got, err := (&Source{}).Decode(after, h.s.RoomIdentity)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("upgrade changed evidence", err)
	}
	for _, mutate := range []func(){
		func() { cfg["label_filter"] = json.RawMessage(`{}`); fields["config"], _ = json.Marshal(cfg) },
		func() { fields["unexpected"] = json.RawMessage(`true`) },
		func() { fields["schema"] = json.RawMessage(`2`) },
	} {
		fields = nil
		cfg = nil
		_ = json.Unmarshal(old, &fields)
		_ = json.Unmarshal(fields["config"], &cfg)
		mutate()
		bad, _ := json.Marshal(fields)
		if _, err := UpgradeState(bad, h.s.RoomIdentity); err == nil {
			t.Fatal("accepted invalid predecessor")
		}
	}
}

func normalizeMessageForUpgradeTest(h *notificationHost) (Message, error) {
	var n nativeMessage
	_ = json.Unmarshal(notificationMailJSON("a1", "ff", h.s.Baseline, []string{"INBOX"}), &n)
	return normalize(n)
}
