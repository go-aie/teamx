package gmail

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
)

const MaxBodyBytes = 256 << 10
const MaxOutputBytes = 1 << 20
const MaxResponseBytes = 4 << 20

// Reader keeps only a process-local continuation key, never credentials or mail.
// Restart deliberately expires outstanding cursors; the query can be restarted.
type Reader struct{ seal cipher.AEAD }

func NewReader() *Reader {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	seal, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return &Reader{seal: seal}
}

type ReadRequest struct {
	Operation string `json:"operation"`
	Query     string `json:"query,omitempty"`
	ID        string `json:"id,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

func (q ReadRequest) Valid() bool {
	if len(q.Cursor) > 16384 || q.Limit < 0 || q.Limit > 100 {
		return false
	}
	switch q.Operation {
	case "search":
		return strings.TrimSpace(q.Query) != "" && len(q.Query) <= 4096 && q.ID == ""
	case "message":
		return validMessageID(q.ID) && q.Query == "" && q.Cursor == "" && q.Limit == 0
	case "thread":
		return validMessageID(q.ID) && q.Query == ""
	}
	return false
}

type MessageID struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
}
type SearchPage struct {
	Account            platform.AccountIdentity `json:"account"`
	Email              string                   `json:"email"`
	Messages           []MessageID              `json:"messages"`
	Count              int                      `json:"count"`
	ResultSizeEstimate *uint64                  `json:"resultSizeEstimate,omitempty"`
	Complete           bool                     `json:"complete"`
	Next               string                   `json:"next,omitempty"`
}
type MessagePage struct {
	Account  platform.AccountIdentity `json:"account"`
	Email    string                   `json:"email"`
	Messages []Message                `json:"messages"`
	Count    int                      `json:"count"`
	Complete bool                     `json:"complete"`
	Reasons  []string                 `json:"reasons,omitempty"`
	Next     string                   `json:"next,omitempty"`
}
type continuation struct {
	Expires  int64  `json:"expires"`
	Page     string `json:"page,omitempty"`
	Offset   int    `json:"offset,omitempty"`
	Snapshot string `json:"snapshot,omitempty"`
}

func binding(a platform.AccountSnapshot, access platform.AccessContext, q ReadRequest) []byte {
	// Authorization includes grant generation; normal token refresh is not identity change.
	q.Cursor = ""
	b, _ := json.Marshal(struct {
		Account platform.AccountSnapshot
		Access  platform.AccessContext
		Request ReadRequest
	}{a, access, q})
	sum := sha256.Sum256(b)
	return sum[:]
}
func (r *Reader) cursor(c continuation, scope []byte) string {
	c.Expires = time.Now().Add(15 * time.Minute).Unix()
	b, _ := json.Marshal(c)
	nonce := make([]byte, r.seal.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(r.seal.Seal(nonce, nonce, b, scope))
}
func (r *Reader) open(s string, scope []byte) (continuation, error) {
	var c continuation
	b, e := base64.RawURLEncoding.DecodeString(s)
	if e != nil || len(b) < r.seal.NonceSize() {
		return c, failure("cursor_expired_or_mismatch")
	}
	n := r.seal.NonceSize()
	b, e = r.seal.Open(nil, b[:n], b[n:], scope)
	if e != nil || json.Unmarshal(b, &c) != nil || c.Expires <= time.Now().Unix() {
		return c, failure("cursor_expired_or_mismatch")
	}
	return c, nil
}
func get(ctx context.Context, t http.RoundTripper, token platform.Secret, path string, q url.Values, out any) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = requestLimit(ctx, t, "GET", Origin+"/gmail/v1/users/me/"+path+"?"+q.Encode(), nil, token, out, MaxResponseBytes)
		code := Diagnostic(err)
		if err == nil || (code != "rate_limited" && code != "temporarily_unavailable" && code != "network_error") {
			return err
		}
		if attempt == 2 {
			break
		}
		delay := time.Duration(attempt+1) * 150 * time.Millisecond
		var remote *Error
		if errors.As(err, &remote) && remote.RetryAfter > delay {
			delay = remote.RetryAfter
		}
		// A long server cooldown is returned to the caller instead of occupying a lease.
		if delay > 2*time.Second {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}
func CheckAccount(ctx context.Context, t http.RoundTripper, a platform.AccountSnapshot, c platform.AccessCredential) error {
	if c.Kind != "oauth" || c.Token.Reveal() == "" || !ValidSubject(a.Identity.ID) || a.Identity.Provider != "gmail" || a.Identity.Instance != Origin || !validEmail(a.Username) {
		return failure("invalid_request")
	}
	actual, e := Profile(ctx, t, c.Token)
	if e != nil {
		return e
	}
	if !strings.EqualFold(actual, a.Username) {
		return failure("identity_mismatch")
	}
	return nil
}
func boundedJSON(v any) (json.RawMessage, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	if len(b) > MaxOutputBytes {
		return nil, failure("output_limit")
	}
	return b, nil
}
func (r *Reader) Read(ctx context.Context, t http.RoundTripper, a platform.AccountSnapshot, c platform.AccessCredential, access platform.AccessContext, q ReadRequest) (json.RawMessage, error) {
	if !q.Valid() || !access.Valid() || access.Account != a.Identity || access.PlatformID != a.PlatformID || access.Generation != a.Generation || access.PlatformVersion != a.PlatformVersion || access.CredentialVersion != a.CredentialVersion {
		return nil, failure("invalid_request")
	}
	if q.Limit == 0 && q.Operation != "message" {
		q.Limit = 25
	}
	scope := binding(a, access, q)
	var cursor continuation
	var err error
	if q.Cursor != "" {
		cursor, err = r.open(q.Cursor, scope)
		if err != nil {
			return nil, err
		}
	}
	if err = CheckAccount(ctx, t, a, c); err != nil {
		return nil, err
	}
	if q.Operation == "search" {
		var list struct {
			Messages []MessageID `json:"messages"`
			Next     string      `json:"nextPageToken"`
			Estimate *uint64     `json:"resultSizeEstimate"`
		}
		query := url.Values{"q": {q.Query}, "maxResults": {fmt.Sprint(q.Limit)}, "fields": {"messages(id,threadId),nextPageToken,resultSizeEstimate"}}
		if cursor.Page != "" {
			query.Set("pageToken", cursor.Page)
		}
		if err = get(ctx, t, c.Token, "messages", query, &list); err != nil {
			return nil, err
		}
		if len(list.Messages) > q.Limit || len(list.Next) > 8192 || (cursor.Page != "" && list.Next == cursor.Page) {
			return nil, failure("invalid_response")
		}
		seen := map[string]bool{}
		for _, m := range list.Messages {
			if !validMessageID(m.ID) || !validMessageID(m.ThreadID) || seen[m.ID] {
				return nil, failure("invalid_response")
			}
			seen[m.ID] = true
		}
		if list.Messages == nil {
			list.Messages = []MessageID{}
		}
		page := SearchPage{Account: a.Identity, Email: a.Username, Messages: list.Messages, Count: len(list.Messages), ResultSizeEstimate: list.Estimate, Complete: list.Next == ""}
		if list.Next != "" {
			page.Next = r.cursor(continuation{Page: list.Next}, scope)
		}
		return boundedJSON(page)
	}
	var messages []nativeMessage
	snapshot := ""
	query := url.Values{"format": {"full"}, "fields": {"id,threadId,historyId,labelIds,internalDate,snippet,payload"}}
	if q.Operation == "message" {
		var m nativeMessage
		if err = get(ctx, t, c.Token, "messages/"+q.ID, query, &m); err != nil {
			return nil, err
		}
		if m.ID != q.ID {
			return nil, failure("invalid_response")
		}
		messages = []nativeMessage{m}
	} else {
		var thread struct {
			ID       string          `json:"id"`
			History  string          `json:"historyId"`
			Messages []nativeMessage `json:"messages"`
		}
		query.Set("fields", "id,historyId,messages(id,threadId,historyId,labelIds,internalDate,snippet,payload)")
		if err = get(ctx, t, c.Token, "threads/"+q.ID, query, &thread); err != nil {
			return nil, err
		}
		if thread.ID != q.ID || len(thread.Messages) == 0 {
			return nil, failure("invalid_response")
		}
		seen := map[string]bool{}
		for _, m := range thread.Messages {
			if m.ThreadID != q.ID || seen[m.ID] {
				return nil, failure("invalid_response")
			}
			seen[m.ID] = true
		}
		// Hash the full bounded response, including ordered IDs and content versions.
		b, _ := json.Marshal(thread)
		sum := sha256.Sum256(b)
		snapshot = hex.EncodeToString(sum[:])
		messages = thread.Messages
		if q.Cursor != "" && (cursor.Snapshot != snapshot || cursor.Offset < 1 || cursor.Offset >= len(messages)) {
			return nil, failure("snapshot_changed")
		}
	}
	page := MessagePage{Account: a.Identity, Email: a.Username, Messages: []Message{}, Complete: true}
	offset := cursor.Offset
	for offset < len(messages) && (q.Operation == "message" || len(page.Messages) < q.Limit) {
		msg, e := normalize(messages[offset])
		if e != nil {
			return nil, e
		}
		msg.Target = Target(a.Identity, "message", msg.ID)
		page.Messages = append(page.Messages, msg)
		// JSON escaping may expand body text; keep a page below the public bound.
		b, _ := json.Marshal(page)
		if len(b) > MaxOutputBytes-24576 {
			page.Messages = page.Messages[:len(page.Messages)-1]
			if len(page.Messages) == 0 {
				return nil, failure("output_limit")
			}
			break
		}
		offset++
		if !msg.Complete {
			page.Complete = false
			for _, reason := range msg.Reasons {
				page.Reasons = appendUnique(page.Reasons, reason)
			}
		}
	}
	page.Count = len(page.Messages)
	if offset < len(messages) {
		page.Complete = false
		page.Next = r.cursor(continuation{Snapshot: snapshot, Offset: offset}, scope)
	}
	return boundedJSON(page)
}
func IsUnauthorized(err error) bool { var e *Error; return errors.As(err, &e) && e.Status == 401 }

func RecoveryHint(err error) string {
	switch Diagnostic(err) {
	case "reauthorization_required", "scope_required", "identity_mismatch":
		return "Inspect this exact Gmail connection in Settings and restore its connection card to reauthorize the same account."
	case "admin_policy", "permission_denied":
		return "Google denied this read. Check this account's permissions or administrator policy; do not switch accounts automatically."
	case "cursor_expired_or_mismatch", "invalid_query_or_cursor":
		return "Restart the same search/thread without a cursor; keep the same account, entry, query and limit."
	case "snapshot_changed":
		return "Thread content changed. Read the thread again without its old cursor."
	case "too_large", "output_limit":
		return "The bounded response is too large. Narrow the search or read individual message IDs; no complete content was returned."
	case "message_unavailable":
		return "This message/thread is missing or inaccessible on the bound account."
	case "rate_limited", "quota_exceeded", "temporarily_unavailable", "network_error", "timeout":
		return "Retry later within the same requested scope; account and member settings were preserved."
	default:
		return "Inspect the exact Gmail connection and tool help; no account or settings were changed."
	}
}
