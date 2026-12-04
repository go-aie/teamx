package gitlab

import (
	"encoding/json"
	"testing"
)

func TestMemberFilterRawEnvelopeKeepsStrictNativeDecoding(t *testing.T) {
	for _, raw := range []string{
		`{"events_filter":{"types":["note"],"unexpected":true}}`,
		`{"todos_filter":{"reasons":["assigned"],"unexpected":true}}`,
		`{"events_filter":[]}`,
		`{"events_filter":{"types":["note"]},"Events_Filter":{"types":["push"],"unexpected":true}}`,
	} {
		if _, err := decodeMemberPatch(json.RawMessage(raw)); err == nil {
			t.Fatalf("accepted malformed native filter: %s", raw)
		}
	}
	if _, err := decodeMemberPatch(json.RawMessage(`{"platform_id":"common-envelope","events_filter":{"types":["note"]}}`)); err != nil {
		t.Fatal("common admission fields interfered with native decoding", err)
	}
}

func TestMemberFilterRetainsJSONFieldCaseHandling(t *testing.T) {
	if _, err := decodeMemberPatch(json.RawMessage(`{"Events_Filter":{"types":["note"]},"Todos_Filter":{"types":[]}}`)); err != nil {
		t.Fatal(err)
	}
}
