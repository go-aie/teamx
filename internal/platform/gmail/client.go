// Package gmail owns Google's bounded OAuth and Gmail REST protocol.
package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-aie/teamx/internal/platform"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const Origin = "https://gmail.googleapis.com"
const ReadScope = "https://www.googleapis.com/auth/gmail.readonly"

var Scopes = []string{ReadScope, "https://www.googleapis.com/auth/userinfo.email", "openid"}

type Error struct {
	Code       string
	Status     int
	RetryAfter time.Duration
}

func (e *Error) Error() string  { return "Gmail: " + e.Code }
func failure(code string) error { return &Error{Code: code} }
func Diagnostic(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	return "network_error"
}
func client(transport http.RoundTripper) *http.Client {
	return &http.Client{Transport: transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func request(ctx context.Context, t http.RoundTripper, method, target string, body io.Reader, token platform.Secret, out any) error {
	return requestLimit(ctx, t, method, target, body, token, out, 256<<10)
}
func requestLimit(ctx context.Context, t http.RoundTripper, method, target string, body io.Reader, token platform.Secret, out any, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return failure("invalid_request")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token.Reveal() != "" {
		req.Header.Set("Authorization", "Bearer "+token.Reveal())
	}
	res, err := client(t).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return failure("network_error")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return failure("network_error")
	}
	if int64(len(b)) > limit {
		return failure("too_large")
	}
	if res.StatusCode != http.StatusOK {
		code := "query_failed"
		switch res.StatusCode {
		case 401:
			code = "reauthorization_required"
		case 403:
			code = "permission_denied"
			var envelope struct {
				Error struct {
					Errors []struct {
						Reason string `json:"reason"`
					} `json:"errors"`
				} `json:"error"`
			}
			_ = json.Unmarshal(b, &envelope)
			for _, e := range envelope.Error.Errors {
				switch e.Reason {
				case "insufficientPermissions":
					code = "scope_required"
				case "domainPolicy":
					code = "admin_policy"
				case "rateLimitExceeded", "userRateLimitExceeded", "dailyLimitExceeded":
					code = "quota_exceeded"
				}
			}
		case 404:
			code = "message_unavailable"
		case 400:
			code = "invalid_query_or_cursor"
		case 429:
			code = "rate_limited"
		case 500, 502, 503, 504:
			code = "temporarily_unavailable"
		}
		if method == "POST" {
			var e struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(b, &e)
			if e.Error == "invalid_grant" {
				code = "reauthorization_required"
			}
			if e.Error == "invalid_client" {
				code = "application_rejected"
			}
		}
		wait := time.Duration(0)
		if seconds, e := strconv.Atoi(res.Header.Get("Retry-After")); e == nil && seconds > 0 {
			if seconds > 3600 {
				seconds = 3600
			}
			wait = time.Duration(seconds) * time.Second
		} else if until, e := http.ParseTime(res.Header.Get("Retry-After")); e == nil {
			wait = time.Until(until)
		}
		return &Error{Code: code, Status: res.StatusCode, RetryAfter: wait}
	}
	if out != nil && (len(strings.TrimSpace(string(b))) == 0 || !strings.HasPrefix(strings.TrimSpace(string(b)), "{") || json.Unmarshal(b, out) != nil) {
		return failure("invalid_response")
	}
	return nil
}
func Profile(ctx context.Context, t http.RoundTripper, token platform.Secret) (string, error) {
	var p struct {
		Email string `json:"emailAddress"`
	}
	err := get(ctx, t, token, "profile", url.Values{"fields": {"emailAddress"}}, &p)
	if err != nil {
		return "", err
	}
	if !validEmail(p.Email) {
		return "", failure("invalid_response")
	}
	return p.Email, nil
}
func validEmail(s string) bool {
	return len(s) > 3 && len(s) <= 254 && strings.Count(s, "@") == 1 && !strings.ContainsAny(s, "\r\n\t <>\"")
}

type Metadata struct {
	ID           string   `json:"id"`
	ThreadID     string   `json:"threadId"`
	LabelIDs     []string `json:"labelIds"`
	InternalDate string   `json:"internalDate"`
	Payload      struct {
		Headers []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"headers"`
	} `json:"payload"`
}
type MetadataPage struct {
	Account  platform.AccountIdentity `json:"account"`
	Email    string                   `json:"email"`
	Messages []Metadata               `json:"messages"`
	Count    int                      `json:"count"`
	Complete bool                     `json:"complete"`
	Scope    string                   `json:"scope"`
}

// InboxMetadata performs one page (at most three messages). It exposes neither
// page tokens nor any general URL/query input before the full reader milestone.
func InboxMetadata(ctx context.Context, t http.RoundTripper, account platform.AccountIdentity, email string, credential platform.AccessCredential, limit int) (json.RawMessage, error) {
	if credential.Kind != "oauth" || credential.Token.Reveal() == "" || !ValidSubject(account.ID) || account.Provider != "gmail" || account.Instance != Origin || limit < 1 || limit > 3 {
		return nil, failure("invalid_request")
	}
	actual, err := Profile(ctx, t, credential.Token)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(actual, email) {
		return nil, failure("identity_mismatch")
	}
	var list struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
		Next string `json:"nextPageToken"`
	}
	q := url.Values{"labelIds": {"INBOX"}, "maxResults": {fmt.Sprint(limit)}, "fields": {"messages/id,nextPageToken"}}
	if err = request(ctx, t, "GET", Origin+"/gmail/v1/users/me/messages?"+q.Encode(), nil, credential.Token, &list); err != nil {
		return nil, err
	}
	if len(list.Messages) > limit {
		return nil, failure("invalid_response")
	}
	page := MetadataPage{Account: account, Email: actual, Messages: []Metadata{}, Scope: "INBOX", Complete: list.Next == ""}
	seen := map[string]bool{}
	for _, msg := range list.Messages {
		if !validMessageID(msg.ID) || seen[msg.ID] {
			return nil, failure("invalid_response")
		}
		seen[msg.ID] = true
		var m Metadata
		q := url.Values{"format": {"metadata"}, "metadataHeaders": {"Subject", "From", "To", "Date"}, "fields": {"id,threadId,labelIds,internalDate,payload/headers"}}
		if err = request(ctx, t, "GET", Origin+"/gmail/v1/users/me/messages/"+msg.ID+"?"+q.Encode(), nil, credential.Token, &m); err != nil {
			return nil, err
		}
		if m.ID != msg.ID || !validMessageID(m.ThreadID) {
			return nil, failure("invalid_response")
		}
		page.Messages = append(page.Messages, m)
	}
	page.Count = len(page.Messages)
	return json.Marshal(page)
}
func validMessageID(s string) bool {
	return len(s) > 0 && len(s) <= 64 && strings.Trim(s, "0123456789abcdefABCDEF") == ""
}
func ValidSubject(s platform.ExternalID) bool {
	return s.Namespace == "google:sub" && len(s.Value) > 0 && len(s.Value) <= 255 && !strings.ContainsAny(s.Value, "\r\n\t ")
}
