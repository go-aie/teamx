package room

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

// Preserve the original app sentinel through the public request diagnostic.
// The Runner alone knows whether rejection preceded its first save/native call.
func collaborationDiagnostic(err error) error {
	var d *collaboration.Diagnostic
	if !errors.As(err, &d) {
		return err
	}
	return &requestDiagnostic{cause: err, Reason: d.Reason, Field: d.Field,
		Message: "The collaboration operation cannot proceed under the current facts.",
		Hint:    d.Hint, Outcome: d.Outcome, OperationID: d.OperationID,
		MissingIndices:  d.MissingIndices,
		ExpectedVersion: d.ExpectedVersion, ActualVersion: d.ActualVersion}
}

func collaborationWorkerToolDiagnostic(reason string, worker MemberIdentity) error {
	// CheckTechnical also runs when resuming an already saved technical request.
	// Do not infer not_applied here; the original receipt remains authoritative.
	return &requestDiagnostic{cause: ErrConflict, Reason: "worker_" + strings.TrimPrefix(reason, "lead_"), Field: "membership_id",
		Message: "The original Assignment worker's selected platform tool is unavailable.",
		Hint:    fmt.Sprintf("The operator must inspect the original request receipt and explicitly repair this worker's member platform configuration: agent_id=%s membership_id=%s. This is the worker, not the lead. Technical writes cannot restore revoked tools or bypass original controls; preserve the original request ID/body on continuation.", worker.AgentID, worker.MembershipID)}
}
