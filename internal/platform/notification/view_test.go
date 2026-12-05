package notification

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/platform"
)

func TestBusinessViewKeepsScopesAndExcludesDeliveryFields(t *testing.T) {
	item := Item{Key: "dedup", DeliveryID: "delivery", Order: "sort", Text: "saved original", Source: platform.SourceRef{
		Provider: "lark", Channel: "messages", Instance: "https://open.feishu.cn", SubscriptionID: "subscription", ItemKey: "dedup",
		Tenant: platform.ExternalID{Namespace: "lark:tenant_key", Value: "external"}, Reference: platform.NotificationReference{
			RecipientID: platform.ExternalID{Namespace: "lark:open_id:cli_a", Value: "ou_reader"}, AccountTenant: platform.ExternalID{Namespace: "lark:tenant_key", Value: "internal"},
			Target:   platform.ObjectReference{Type: "message", ID: platform.ExternalID{Namespace: "lark:message_id:cli_a", Value: "om_message"}},
			ParentID: platform.ExternalID{Namespace: "lark:message_id:cli_a", Value: "om_parent"}}}}
	item = WithContent(item, &Content{Structured: true, Text: "body", Mentions: []Participant{{Name: "reader", IsReceiver: true}}})
	v := Project(item)
	if v.Tenant.Value != "external" || v.Receiver.Tenant.Value != "internal" || v.MessageID.Value != "om_message" || v.ReplyTo.Value != "om_parent" {
		t.Fatal("identity scopes collapsed", v)
	}
	v.Mentions[0].Name = "changed"
	if item.Content.Mentions[0].Name != "reader" {
		t.Fatal("projection mutated durable snapshot")
	}
	b, _ := json.Marshal(v)
	for _, key := range []string{`"subscription_id":`, `"item_key":`, `"key":`, `"delivery_id":`, `"route":`, `"order":`, `"version":`} {
		if strings.Contains(string(b), key) {
			t.Fatal("internal field exposed", key)
		}
	}
}

func TestContentBudgetAccountsForJSONEscapingWithoutChangingRawEvidence(t *testing.T) {
	raw := strings.Repeat("\x01", 15<<10)
	item := WithContent(Item{Text: raw}, &Content{Structured: true, Text: raw})
	if item.Text != raw || item.Content == nil || !item.Content.Truncated || !item.Content.Valid() {
		t.Fatal("budget changed raw evidence or hid truncation")
	}
	if strings.Count(item.Content.Text, TruncatedBodyNotice) != 1 {
		t.Fatal("budget reduction lost its explicit notice")
	}
	b, _ := json.Marshal(item)
	if len(b) > 96<<10 {
		t.Fatal("combined JSON budget exceeded", len(b))
	}
}

func TestTruncatedProjectionCompletesOldBodyNoticeWithoutChangingStorage(t *testing.T) {
	for _, body := range []string{"old shortened body…", "> body\n> " + TruncatedBodyNotice, "> body\n> " + TruncatedBodyNotice + "\n[内容不完整：body_truncated]"} {
		item := Item{Text: "saved envelope", Content: &Content{Text: body, Truncated: true}}
		before, _ := json.Marshal(item)
		view := Project(item)
		if !view.Truncated || strings.Count(view.Text, TruncatedBodyNotice) != 1 {
			t.Fatal("projection lost or duplicated its notice", view)
		}
		after, _ := json.Marshal(item)
		if string(after) != string(before) {
			t.Fatal("projection rewrote stored evidence")
		}
	}
	item := Item{Content: &Content{Text: "body ends…"}}
	if v := Project(item); v.Truncated || v.Text != item.Content.Text {
		t.Fatal("inferred truncation", v)
	}
}

func TestContextOnlyIsAnAdapterSuppliedFact(t *testing.T) {
	id := platform.ExternalID{Namespace: "native:account", Value: "reader"}
	item := Item{Source: platform.SourceRef{Provider: "any-provider", Reference: platform.NotificationReference{RecipientID: id}}, Content: &Content{Sender: &Participant{ID: id, IsReceiver: true}}}
	if Project(item).ContextOnly {
		t.Fatal("common projection inferred provider business policy from authorship")
	}
	item.Content.ContextOnly = true
	if !Project(item).ContextOnly {
		t.Fatal("adapter context-only fact was lost")
	}
}
