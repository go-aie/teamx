package room

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestCodePublicationDiagnosticsRetainOutcome(t *testing.T) {
	for _, tc := range []struct {
		cause           error
		reason, outcome string
	}{{codeapi.ErrConflict, "code_publication_precondition", "not_applied"}, {codeapi.ErrOutcomeUnknown, "code_publication_unknown", "unknown"}} {
		w := httptest.NewRecorder()
		writeAPIError(w, collaborationDiagnostic(&collaboration.Diagnostic{Cause: tc.cause, Reason: tc.reason, Outcome: tc.outcome, OperationID: "original-publication", Field: "publish", Hint: "Preserve original intent."}))
		var failure apiError
		if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != http.StatusConflict || failure.Reason != tc.reason || failure.Outcome != tc.outcome || failure.OperationID != "original-publication" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
