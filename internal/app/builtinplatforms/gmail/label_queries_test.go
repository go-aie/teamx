package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/gmail"
)

func TestLabelsQueriesValidateAllBeforeLocalSearch(t *testing.T) {
	reads := 0
	access := platforms.SelectionAccess{Read: func(_ context.Context, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
		reads++
		if path != "labels" || !reflect.DeepEqual(q, url.Values{"fields": {native.LabelFields}}) || len(h) != 0 || limit != native.MaxResponseBytes {
			t.Fatal("unbounded label read")
		}
		return platforms.SelectionHTTPResponse{Data: []byte(`{"labels":[{"id":"a","name":"工作/Work","type":"user"},{"id":"INBOX","name":"INBOX","type":"system"}]}`)}, nil
	}}
	result, err := queryLabels(t.Context(), access, platforms.AccountQueryInput{Query: "wOrK"})
	page, ok := result.Candidates.(labelsPage)
	if err != nil || !ok || !page.Complete || len(page.Labels) != 1 || page.Labels[0].ID != "a" {
		t.Fatal(err, result)
	}
	for _, q := range []platforms.AccountQueryInput{{PageToken: "x"}, {Query: "bad\nquery"}, {Query: strings.Repeat("x", 1025)}, {Query: string([]byte{0xff})}} {
		if _, err = queryLabels(t.Context(), access, q); err == nil {
			t.Fatal("invalid query accepted")
		}
	}
	if reads != 1 {
		t.Fatal("invalid search made a remote request")
	}
	access.Read = func(context.Context, string, url.Values, http.Header, int64) (platforms.SelectionHTTPResponse, error) {
		return platforms.SelectionHTTPResponse{Data: []byte(`{"labels":[{"id":"a","name":"match","type":"user"},{"id":"b","name":"irrelevant","type":"invalid"}]}`)}, nil
	}
	if _, err = queryLabels(t.Context(), access, platforms.AccountQueryInput{Query: "match"}); err == nil {
		t.Fatal("search hid invalid remainder")
	}
	for _, raw := range []string{`null`, `{"query":"x","origin":"evil"}`, `{"page_token":"x"}`, `{"query":"bad\nquery"}`} {
		if _, err := decodeLabelsQuery(json.RawMessage(raw)); err == nil {
			t.Fatal("invalid human request")
		}
	}
}

func TestLabelsAccountHTTPRejectsNonProtocolRequestsBeforeNetwork(t *testing.T) {
	valid := url.Values{"fields": {native.LabelFields}}
	for _, tc := range []struct {
		origin, path string
		q            url.Values
		h            http.Header
		limit        int64
	}{
		{"https://evil.invalid", "labels", valid, nil, native.MaxResponseBytes},
		{native.Origin, "/labels", valid, nil, native.MaxResponseBytes},
		{native.Origin, "messages", valid, nil, native.MaxResponseBytes},
		{native.Origin, "labels", url.Values{"fields": {native.LabelFields}, "userId": {"other"}}, nil, native.MaxResponseBytes},
		{native.Origin, "labels", url.Values{"fields": {native.LabelFields, native.LabelFields}}, nil, native.MaxResponseBytes},
		{native.Origin, "labels", valid, http.Header{"Authorization": {"other"}}, native.MaxResponseBytes},
		{native.Origin, "labels", valid, nil, 1},
	} {
		if _, err := labelAccountHTTP(t.Context(), tc.origin, platform.AccessCredential{}, nil, tc.path, tc.q, tc.h, tc.limit); err == nil {
			t.Fatal("non-protocol request accepted")
		}
	}
	d := Declaration()
	if d.Queries == nil || d.Connection.Bind().AccountHTTP == nil || len(d.Queries.Operations) != 1 {
		t.Fatal("public declaration dropped labels")
	}
}

func TestLabelsUnavailableCredentialHasRecoveryDiagnostic(t *testing.T) {
	err := labelsDiagnostic(platform.ErrCredential)
	var read *platformtools.ReadError
	if !errors.As(err, &read) || read.Status != 401 || !strings.Contains(string(read.Body), "reauthorization_required") {
		t.Fatal("missing authorization recovery")
	}
}
