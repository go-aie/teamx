package room

import (
	"encoding/json"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func selectionValue(v any) *json.RawMessage { return platforms.SelectionValue(v) }
func selectionChats(chats []lark.Chat) []json.RawMessage {
	out := make([]json.RawMessage, len(chats))
	for i, c := range chats {
		out[i] = *selectionValue(c)
	}
	return out
}
func selectionChat(raw json.RawMessage) lark.Chat { var c lark.Chat; json.Unmarshal(raw, &c); return c }
func selectionProject(raw *json.RawMessage) gitlab.Project {
	var p gitlab.Project
	if raw != nil {
		json.Unmarshal(*raw, &p)
	}
	return p
}
func selectionFilter(raw *json.RawMessage) gitlab.EventsFilter {
	var f gitlab.EventsFilter
	if raw != nil {
		json.Unmarshal(*raw, &f)
	}
	return f
}
func selectionTestHandler(t *testing.T, in platformSelectionInput) platforms.Selection {
	t.Helper()
	h, ok := defaultPlatformCatalog().Selection(selectionProvider(in))
	if !ok {
		t.Fatal("missing test selection")
	}
	return h
}
func selectionTestValidInput(in platformSelectionInput) bool {
	h, ok := defaultPlatformCatalog().Selection(selectionProvider(in))
	return ok && h.ValidInput(in)
}
func selectionTestValidDraft(in platformSelectionInput, d platformSelectionDraft) bool {
	h, ok := defaultPlatformCatalog().Selection(selectionProvider(in))
	return ok && h.ValidDraft(in, d)
}
func selectionTestSummary(s platformSelection) string {
	h, ok := defaultPlatformCatalog().Selection(selectionProvider(s.Input))
	if ok {
		return h.Summary(s.evidence())
	}
	return platforms.SelectionOutcome(s.evidence(), "平台", "")
}
