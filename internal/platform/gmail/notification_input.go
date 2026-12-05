package gmail

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func sourceRef(s State, id, thread, key string) platform.SourceRef {
	object := platform.ObjectReference{Type: "message", ID: platform.ExternalID{Namespace: "gmail:message:id", Value: id}}
	return platform.SourceRef{Provider: "gmail", Channel: "messages", Instance: Origin, SubscriptionID: s.SubscriptionID, ItemKey: key, Object: "message", Reference: platform.NotificationReference{Version: 1, RecipientID: s.Binding.Account.ID, Target: object, Object: object, Scope: "messageAdded", DiscussionID: platform.ExternalID{Namespace: "gmail:thread:id", Value: thread}}}
}
func messageItem(s State, m Message, username string) notification.Item {
	key := messageKey(s.Binding.Account, m.ID)
	route := notification.Route{Target: s.Config.Target, Version: s.SubscriptionVersion}
	ms, _ := strconv.ParseInt(m.InternalDate, 10, 64)
	subject, from, messageID := "", "", ""
	for _, h := range m.Headers {
		switch strings.ToLower(h.Name) {
		case "subject":
			subject = mailHeader(h.Value, 1024)
		case "from":
			from = mailHeader(h.Value, 512)
		case "message-id":
			messageID = h.Value
		}
	}
	body, truncated := notification.BoundedBody(m.Body, 8<<10)
	truncated = truncated || !m.Complete
	text := fmt.Sprintf("Gmail · %s\n发件人：%s\n%s", notification.Fact(subject, 1024), notification.Fact(from, 512), notification.QuoteExcerpt(body, 12<<10, truncated))
	if len(m.Reasons) > 0 {
		text += "\n[内容不完整：" + notification.Fact(strings.Join(m.Reasons, ", "), 256) + "]"
	}
	i := notification.Item{Key: key, Route: route, DeliveryID: route.DeliveryID(notification.DeliveryID(s.Metadata().Key, key)), CreatedAt: time.UnixMilli(ms).UTC(), Order: m.ID, Text: text, Source: sourceRef(s, m.ID, m.ThreadID, key)}
	return notification.WithContent(i, &notification.Content{Structured: true, Text: text, Action: "messageAdded", Truncated: truncated, Sender: &notification.Participant{Name: from}, Conversation: &notification.Context{Name: subject, ID: platform.ExternalID{Namespace: "gmail:thread:id", Value: m.ThreadID}, Type: "thread", URL: mailMessageURL(username, messageID)}})
}

// Display fields are plain text; Markdown escaping belongs only in Item.Text.
func mailHeader(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, value)
	text, _ := notification.BoundedBody(strings.TrimSpace(value), limit)
	return text
}

// API hex IDs are not supported Gmail web permalinks. Search by the RFC
// Message-ID instead, with the current mailbox as a browser account hint.
// This human navigation URL is never used to establish native target identity.
func mailMessageURL(username, messageID string) string {
	id := strings.TrimSpace(messageID)
	if strings.HasPrefix(id, "<") && strings.HasSuffix(id, ">") {
		id = id[1 : len(id)-1]
	}
	address, err := mail.ParseAddress(id)
	if !validEmail(username) || len(id) > 998 || err != nil || address.Name != "" || address.Address != id || strings.ContainsFunc(id, unicode.IsSpace) || strings.ContainsAny(id, "\"\\<>()") {
		return ""
	}
	return "https://mail.google.com/mail/?" + url.Values{"authuser": {username}}.Encode() + "#search/" + url.PathEscape("rfc822msgid:"+id)
}
func ValidateSource(s platform.SourceRef) bool {
	a := platform.AccountIdentity{Provider: "gmail", Instance: Origin, ID: s.Reference.RecipientID}
	id, thread := s.Reference.Target.ID.Value, s.Reference.DiscussionID.Value
	return ValidSubject(a.ID) && validMessageID(id) && validMessageID(thread) && s.SubscriptionID != "" && s == sourceRef(State{SubscriptionID: s.SubscriptionID, Binding: Binding{Account: a}}, id, thread, messageKey(a, id))
}
func validateItem(i notification.Item) error {
	if !ValidateSource(i.Source) || i.Key != i.Source.ItemKey || i.Order != i.Source.Reference.Target.ID.Value || i.CreatedAt.IsZero() || i.Text == "" || len(i.Text) > 16<<10 || !utf8.ValidString(i.Text) || strings.ContainsRune(i.Text, 0) || i.Content == nil || !i.Content.Valid() || i.Content.Text != i.Text || i.Content.Conversation == nil || i.Content.Conversation.ID != i.Source.Reference.DiscussionID || !i.Route.Target.Valid() || i.Route.Target.Mode != "inbox" || i.Route.Version == 0 || i.DeliveryID == "" {
		return inputstream.ErrInvalid
	}
	return nil
}

type inputPayload struct {
	Item notification.Item `json:"item"`
}
type inputCodec struct{}

func (inputCodec) Descriptor() inputstream.Descriptor {
	return inputstream.Descriptor{Provider: "gmail", Codec: "gmail.notification", Schema: 1, GroupingVersion: 1, Channels: []string{"messages"}, Policy: inputstream.PlatformPolicy()}
}
func decodePayload(schema int, b json.RawMessage) (notification.Item, error) {
	var p inputPayload
	if schema != 1 {
		return p.Item, inputstream.ErrVersion
	}
	if inputstream.StrictDecode(b, &p) != nil || validateItem(p.Item) != nil {
		return p.Item, inputstream.ErrInvalid
	}
	return p.Item, nil
}
func (inputCodec) Decode(schema int, b json.RawMessage) (inputstream.Projection, error) {
	i, e := decodePayload(schema, b)
	if e != nil {
		return inputstream.Projection{}, e
	}
	r := i.Source.Reference
	g := inputstream.Group{Version: 1, Instance: Origin, Account: notification.NativeID(r.RecipientID), Subscription: i.Source.SubscriptionID, Precision: "context", Context: []string{"thread", r.DiscussionID.Value}}
	return inputstream.Projection{Group: g, Label: i.Content.Conversation.Name, SourceLabel: "Gmail", Incomplete: i.Content.Truncated}, g.Validate()
}
func (inputCodec) ValidateStoredRecord(rec inputstream.StoredRecord) error {
	_, e := decodeStoredInput(rec)
	return e
}
func encodeInput(i notification.Item) (inputstream.AppendRequest, error) {
	if e := validateItem(i); e != nil {
		return inputstream.AppendRequest{}, e
	}
	i.CreatedAt = i.CreatedAt.UTC()
	b, _ := json.Marshal(inputPayload{i})
	original := i
	original.Content = nil
	raw, _ := json.Marshal(original)
	return inputstream.AppendRequest{DeliveryID: i.DeliveryID, Channel: "messages", CreatedAt: i.CreatedAt, Payload: b, DeliveryDigest: inputstream.Digest(raw)}, nil
}
func decodeStoredInput(rec inputstream.StoredRecord) (notification.Item, error) {
	i, e := decodePayload(rec.Schema, rec.Payload)
	if e != nil {
		return i, e
	}
	q, e := encodeInput(i)
	if e != nil || rec.Channel != q.Channel || rec.DeliveryID != q.DeliveryID || !rec.CreatedAt.Equal(q.CreatedAt) || rec.DeliveryDigest != q.DeliveryDigest || !bytes.Equal(rec.Payload, q.Payload) {
		return i, inputstream.ErrCorrupt
	}
	return i, nil
}
func NotificationCapabilities() notification.Capabilities {
	return notification.Capabilities{Project: notification.Project, Input: &notification.InputCapability{Codec: inputCodec{}, EncodeStoredInput: encodeInput, DecodeStoredInput: decodeStoredInput}}
}
func ResolveNotification(s platform.SourceRef, at time.Time) (platform.TargetResolution, error) {
	if !ValidateSource(s) {
		return platform.TargetResolution{}, platform.ErrReference
	}
	a := platform.AccountIdentity{Provider: "gmail", Instance: Origin, ID: s.Reference.RecipientID}
	target := Target(a, "message", s.Reference.Target.ID.Value)
	return platform.TargetResolution{Status: platform.ResolutionResolved, Account: a, Target: &target, Complete: true, ObjectVerified: true, MessageVerified: true, CheckedAt: at}, nil
}
