package gmail

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/platform"
)

const MaxLabels = 10000
const LabelFields = "labels(id,name,type)"

type Label struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

func labelText(s string, max int) bool {
	return s != "" && len(s) <= max && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// ValidLabelQuery describes a local display-name search, never a mail query.
func ValidLabelQuery(s string) bool {
	return s == "" || labelText(s, 1024)
}

// DecodeLabels validates the entire directory before any local search. An
// invalid or oversized directory cannot masquerade as a complete partial list.
func DecodeLabels(raw []byte) ([]Label, error) {
	if len(raw) > MaxResponseBytes {
		return nil, failure("too_large")
	}
	var envelope struct {
		Labels *[]Label `json:"labels"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if !utf8.Valid(raw) || !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") || d.Decode(&envelope) != nil || d.Decode(new(any)) != io.EOF || envelope.Labels == nil {
		return nil, failure("invalid_response")
	}
	labels := *envelope.Labels
	if len(labels) > MaxLabels {
		return nil, failure("too_large")
	}
	seen := make(map[string]bool, len(labels))
	for _, label := range labels {
		if !labelText(label.ID, 256) || strings.TrimSpace(label.ID) != label.ID || !labelText(label.Name, 1024) || strings.TrimSpace(label.Name) == "" || (label.Type != "system" && label.Type != "user") || seen[label.ID] {
			return nil, failure("invalid_response")
		}
		seen[label.ID] = true
	}
	return labels, nil
}

// ReadLabels accepts no endpoint, method, headers, account selector or paging.
// The host supplies the credential from its original admitted-account lease.
func ReadLabels(ctx context.Context, t http.RoundTripper, c platform.AccessCredential) (json.RawMessage, error) {
	if c.Kind != "oauth" || c.Token.Reveal() == "" {
		return nil, failure("invalid_request")
	}
	var raw json.RawMessage
	if err := get(ctx, t, c.Token, "labels", url.Values{"fields": {LabelFields}}, &raw); err != nil {
		return nil, err
	}
	labels, err := DecodeLabels(raw)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(struct {
		Labels []Label `json:"labels"`
	}{labels})
	if err == nil && len(b) > MaxResponseBytes {
		return nil, failure("too_large")
	}
	return b, err
}
