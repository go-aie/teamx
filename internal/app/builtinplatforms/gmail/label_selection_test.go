package gmail

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func TestLabelSelectionStrictNativeContractAndPureSubmission(t *testing.T) {
	id := strings.Repeat("a", 32)
	cfg := native.DefaultConfig(id)
	cfg.Target = notification.Target{Mode: "inbox", AgentID: "a", MembershipID: "member-a"}
	in := platforms.SelectionInput{Provider: "gmail", Kind: labelSelectionKind, PlatformID: id, PlatformVersion: 2, Context: platforms.SelectionValue(labelSelectionContext{Version: 1, SourceID: native.MessagesSourceID, BaseConfig: cfg})}
	draft := platforms.SelectionDraft{Native: platforms.SelectionValue(labelSelectionDraft{Version: 1, LabelFilter: native.LabelFilter{IncludeAny: []string{"opaque-work"}, ExcludeAny: []string{"CATEGORY_SOCIAL"}}})}
	s := labelSelection()
	if !s.ValidInput(in) || !s.ValidDraft(in, draft) {
		t.Fatal("normal contract rejected")
	}
	for _, change := range []func(*platforms.SelectionInput){func(v *platforms.SelectionInput) {
		v.Context = platforms.SelectionValue(map[string]any{"version": 1, "unexpected": true})
	}, func(v *platforms.SelectionInput) { v.Kind = "account" }, func(v *platforms.SelectionInput) { v.Provider = "gitlab" }} {
		bad := in
		change(&bad)
		if s.ValidInput(bad) {
			t.Fatal("invalid input accepted")
		}
	}
	for _, raw := range []any{map[string]any{"version": 1, "label_filter": map[string]any{"include_any": []string{"INBOX"}}}, map[string]any{"version": 1, "label_filter": map[string]any{"include_any": []string{"same"}, "exclude_any": []string{"same"}}}, map[string]any{"version": 2, "label_filter": map[string]any{}}, map[string]any{"version": 1, "enabled": true, "label_filter": map[string]any{}}} {
		if s.ValidDraft(in, platforms.SelectionDraft{Native: platforms.SelectionValue(raw)}) {
			t.Fatal("invalid native draft")
		}
	}
	e := platforms.SelectionEvidence{Input: in, Draft: draft, Status: "completed", Account: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "gmail", Instance: native.Origin}, ID: platform.ExternalID{Namespace: "google:sub", Value: "sub-one"}}}
	result, err := labelSelectionConfig(e, cfg.Target)
	if err != nil || result.Version != 0 || result.SubscriptionID != "" || result.Config.(native.Config).Enabled != cfg.Enabled || len(result.Config.(native.Config).LabelFilter.IncludeAny) != 1 {
		t.Fatal(result, err)
	}
	frozen := result.Config.(native.Config)
	if validLabelSelectionReceipt(e, cfg.Target, frozen, "completed") {
		t.Fatal("first-use receipt omitted server baseline")
	}
	frozen.BackfillStart = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	if !validLabelSelectionReceipt(e, cfg.Target, frozen, "completed") {
		t.Fatal("server baseline rejected")
	}
	frozen.LabelFilter.ExcludeAny = []string{"IMPORTANT"}
	if validLabelSelectionReceipt(e, cfg.Target, frozen, "completed") {
		t.Fatal("receipt did not match confirmed filter")
	}
	// Submit validates the local IDs only, even with the provider unavailable.
	_, err = s.Bind(platforms.ConnectionRuntime{})(t.Context(), platforms.SelectionAccess{Target: cfg.Target, Read: func(context.Context, string, url.Values, http.Header, int64) (platforms.SelectionHTTPResponse, error) {
		panic("unreachable")
	}}, platforms.SelectionQuery{Input: in, Draft: draft, Submit: true})
	if err != nil {
		t.Fatal(err)
	}
}
