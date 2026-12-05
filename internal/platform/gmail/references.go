package gmail

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/platform"
)

// Gmail IDs are mailbox-relative. The stable Google subject is part of every
// target; a URL or RFC Message-ID header cannot establish another mailbox.
func Target(a platform.AccountIdentity, kind, id string) platform.TargetIdentity {
	return platform.TargetIdentity{IdentityScope: a.IdentityScope, Containers: []platform.NativeIdentity{{Type: "mailbox", ID: a.ID}}, Object: platform.NativeIdentity{Type: kind, ID: platform.ExternalID{Namespace: "gmail:" + kind + ":id", Value: id}}}
}
func TargetRequest(t platform.TargetIdentity, a platform.AccountIdentity) (ReadRequest, error) {
	kind := t.Object.Type
	id := t.Object.ID.Value
	if (kind != "message" && kind != "thread") || !validMessageID(id) || !reflect.DeepEqual(t, Target(a, kind, id)) {
		return ReadRequest{}, failure("identity_mismatch")
	}
	return ReadRequest{Operation: kind, ID: id}, nil
}
func Resolve(ctx context.Context, t http.RoundTripper, a platform.AccountSnapshot, c platform.AccessCredential, l platform.TargetLocator) (platform.TargetResolution, error) {
	if l.Source != nil && l.Candidate == nil && l.URL == "" && !l.Self && l.Query == nil && l.TargetRef == "" {
		result, e := ResolveNotification(*l.Source, time.Now().UTC())
		if e != nil || result.Account != a.Identity {
			return platform.TargetResolution{}, failure("identity_mismatch")
		}
		l.Source = nil
		l.Candidate = result.Target
	}
	if l.Candidate == nil || l.URL != "" || l.Source != nil || l.Self || l.Query != nil || l.TargetRef != "" {
		return platform.TargetResolution{}, failure("invalid_request")
	}
	q, e := TargetRequest(*l.Candidate, a.Identity)
	if e != nil {
		return platform.TargetResolution{}, e
	}
	if e = CheckAccount(ctx, t, a, c); e != nil {
		return platform.TargetResolution{}, e
	}
	var object struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	}
	path := "messages/"
	if q.Operation == "thread" {
		path = "threads/"
	}
	if e = get(ctx, t, c.Token, path+q.ID, url.Values{"format": {"minimal"}, "fields": {"id"}}, &object); e != nil {
		return platform.TargetResolution{}, e
	}
	if object.ID != q.ID {
		return platform.TargetResolution{}, failure("invalid_response")
	}
	target := Target(a.Identity, q.Operation, q.ID)
	return platform.TargetResolution{Status: platform.ResolutionResolved, Target: &target, Account: a.Identity, AccountLabel: a.Username, ObjectVerified: true, MessageVerified: q.Operation == "message", Complete: true, CheckedAt: time.Now().UTC()}, nil
}
func (r *Reader) ReadTarget(ctx context.Context, t http.RoundTripper, a platform.AccountSnapshot, c platform.AccessCredential, q platform.ReadTargetRequest, access platform.AccessContext) (platform.TargetPage, error) {
	in, e := TargetRequest(q.Target, a.Identity)
	if e != nil {
		return platform.TargetPage{}, e
	}
	if q.Scope != "content" || !q.Limits.Valid() {
		return platform.TargetPage{}, failure("invalid_request")
	}
	in.Limit = q.Limits.Items
	if in.Operation == "message" {
		in.Limit = 0
	}
	if q.Cursor != nil {
		if !q.Cursor.ValidFor(q.Target, access, q.Scope) {
			return platform.TargetPage{}, failure("cursor_expired_or_mismatch")
		}
		in.Cursor = q.Cursor.Token
	}
	raw, e := r.Read(ctx, t, a, c, access, in)
	if e != nil {
		return platform.TargetPage{}, e
	}
	var p MessagePage
	if json.Unmarshal(raw, &p) != nil {
		return platform.TargetPage{}, failure("invalid_response")
	}
	page := platform.TargetPage{Status: platform.ResolutionResolved, Target: q.Target, Account: a.Identity, Complete: p.Complete, Contents: []platform.TargetContent{}}
	used := 0
	for _, m := range p.Messages {
		body := m.Body
		complete := m.Complete
		max := min(q.Limits.BodyBytes, q.Limits.Bytes-used)
		if max < 0 {
			max = 0
		}
		if len(body) > max {
			if m.BodyFormat == "text/markdown" {
				body, _ = boundedMailMarkdown(body, max)
			} else {
				body = truncateUTF8(body, max)
			}
			complete = false
			page.Complete = false
			page.ReasonCode = "body_truncated"
		}
		used += len(body)
		page.Contents = append(page.Contents, platform.TargetContent{Target: Target(a.Identity, "message", m.ID), Body: body, Complete: complete})
	}
	if len(p.Reasons) > 0 {
		page.ReasonCode = p.Reasons[0]
	}
	if !page.Complete {
		page.Status = platform.ResolutionPartial
	}
	if p.Next != "" {
		key, _ := q.Target.Key()
		page.Next = &platform.ReadCursor{Token: p.Next, TargetKey: key, Access: access, Scope: q.Scope}
	}
	return page, nil
}
