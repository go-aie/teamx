package room

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCollaborationAuthorChecksInput(t *testing.T) {
	for _, shape := range []string{
		`"publication_id":"publication","review_request_id":"review",`,
		`"base":"base","branch":"task/one",`,
	} {
		body := `{"delivery":{` + shape + `"commit":"exact","changes":["one"],"verification_refs":["actual"],"author_checks":[{"commit":"exact","description":"actual check","result":"passed","required":true,"evidence":["actual evidence"]}]}}`
		var req collaborationExecutionRequest
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(req)
		if err != nil || !strings.Contains(string(raw), `"author_checks"`) || !strings.Contains(string(raw), `"actual evidence"`) {
			t.Fatal("author checks lost at transport boundary", string(raw), err)
		}
		for _, field := range []string{`"executor":"other",`, `"source":"independent_execution",`} {
			bad := strings.Replace(body, `"description":"actual check",`, field+`"description":"actual check",`, 1)
			if err := json.Unmarshal([]byte(bad), &req); err == nil {
				t.Fatal("caller supplied author identity/source")
			}
		}
	}
	for _, action := range []string{"merge", "request_changes"} {
		var req collaborationExecutionRequest
		body := `{"` + action + `":{"delivery_id":"delivery","basis":{"kind":"automatic","actor":"policy"}}}`
		if err := json.Unmarshal([]byte(body), &req); err == nil {
			t.Fatal("public input admitted a constructed policy basis", action)
		}
	}
}
