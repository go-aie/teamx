package platforms_test

import (
	"encoding/json"
	"testing"

	gitlabplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	scionplatform "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
)

func TestSelectionCatalogCopiesAndChecksCapabilities(t *testing.T) {
	d := gitlabplatform.Definition()
	c, err := platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	d.Selection.ValidInput = nil
	first, _ := c.Selection("gitlab")
	first.ValidInput = nil
	definitions := c.Definitions()
	definitions[0].Selection.ValidInput = nil
	still, ok := c.Selection("gitlab")
	if !ok || still.ValidInput == nil {
		t.Fatal("caller mutated selection snapshot")
	}
	if _, ok := c.Selection("lark"); ok {
		t.Fatal("unselected provider acquired a codec")
	}
	for _, change := range []func(*platforms.Selection){
		func(s *platforms.Selection) { s.ValidInput = nil }, func(s *platforms.Selection) { s.ValidDraft = nil },
		func(s *platforms.Selection) { s.ValidResult = nil }, func(s *platforms.Selection) { s.Summary = nil },
		func(s *platforms.Selection) { s.Bind = nil }, func(s *platforms.Selection) { s.Timeout = 0 },
	} {
		_, err := platforms.NewCatalog(func() platforms.Definition { d := gitlabplatform.Definition(); change(d.Selection); return d })
		if err == nil {
			t.Fatal("incomplete selection accepted")
		}
	}
}

func TestSelectionNativeCodecsRejectUnknownAndMalformedEvidence(t *testing.T) {
	for _, tc := range []struct {
		factory platforms.Factory
		kind    string
		field   string
		valid   string
		bad     []string
	}{
		{gitlabplatform.Definition, "projects", "filter", `{"types":["note"]}`, []string{`{"types":["note"],"extra":1}`, `{"types":123}`, `[]`, `{"types":["unsupported"]}`}},
		{scionplatform.Definition, "repositories", "repository", `{"name":"Owner/repo","created_at_ms":100}`, []string{`{"name":"Owner/repo","created_at_ms":100,"extra":1}`, `{"name":"Owner/repo","created_at_ms":0}`, `"Owner/repo"`, `[]`}},
	} {
		d := tc.factory()
		h := d.Selection
		in := platforms.SelectionInput{Provider: d.Type.Provider, Kind: tc.kind}
		draft := func(raw string) platforms.SelectionDraft {
			b := json.RawMessage(raw)
			if tc.field == "filter" {
				return platforms.SelectionDraft{EventsFilter: &b}
			}
			return platforms.SelectionDraft{Repository: &b}
		}
		if !h.ValidDraft(in, draft(tc.valid)) {
			t.Fatal("valid native draft rejected", tc.field)
		}
		for _, raw := range tc.bad {
			if h.ValidDraft(in, draft(raw)) {
				t.Fatal("malformed native draft accepted", tc.field, raw)
			}
		}
	}
	for _, tc := range []struct {
		factory platforms.Factory
		kind    string
		raw     string
	}{
		{larkplatform.Definition, "groups", `{"chat_id":"oc_group","chat_mode":"group","extra":1}`},
		{gitlabplatform.Definition, "projects", `{"id":7,"path_with_namespace":"team/project","name":"Project","extra":1}`},
	} {
		d := tc.factory()
		s := platforms.SelectionEvidence{Input: platforms.SelectionInput{Provider: d.Type.Provider, Kind: tc.kind}, Status: "waiting"}
		raw := json.RawMessage(tc.raw)
		if tc.kind == "groups" {
			s.Chats = []json.RawMessage{raw}
		} else {
			s.Project = &raw
		}
		if d.Selection.ValidResult(s) {
			t.Fatal("unknown native result field accepted", tc.kind)
		}
		var fields map[string]any
		if json.Unmarshal(raw, &fields) != nil {
			t.Fatal("invalid fixture")
		}
		delete(fields, "extra")
		valid := platforms.SelectionValue(fields)
		if tc.kind == "groups" {
			s.Chats = []json.RawMessage{*valid}
		} else {
			s.Project = valid
		}
		if !d.Selection.ValidResult(s) {
			t.Fatal("valid native result fixture rejected", tc.kind)
		}
	}
	// Omitted capabilities remain valid; historical decoding does not require a
	// live native binding or silently select the standard product.
	_, err := platforms.NewCatalog(func() platforms.Definition {
		return platforms.Definition{Type: platform.TypeDefinition{Provider: "test"}}
	})
	if err != nil {
		t.Fatal(err)
	}
}
