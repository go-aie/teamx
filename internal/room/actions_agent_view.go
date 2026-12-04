package room

import (
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"reflect"
)

// Native projections belong to the selected application. Unknown shapes retain
// the original complete receipt, including all recovery and policy feedback.
func projectSelectedActionTarget(catalog *platforms.Catalog, v actionTargetView) any {
	if app, ok := catalog.ReferenceApplication(v.Resolution.Account.Provider); ok && app.ProjectTarget != nil {
		if result := app.ProjectTarget(v); result != nil {
			return result
		}
	}
	return v
}
func projectSelectedActionReceipt(catalog *platforms.Catalog, r referenceActionReceipt, q referenceActionRequest) any {
	provider := ""
	if r.Result != nil {
		provider = r.Result.Account.Provider
	} else if r.Account != nil {
		provider = r.Account.Provider
	}
	if app, ok := catalog.ReferenceApplication(provider); ok && app.ProjectReceipt != nil {
		input, _ := json.Marshal(q.Input)
		var authority json.RawMessage
		if !reflect.DeepEqual(q.Authority, referenceActionAuthority{}) {
			authority, _ = json.Marshal(projectActionAuthority(q.Authority))
		}
		if result := app.ProjectReceipt(platforms.ActionReceiptProjection{ID: r.ID, Status: r.Status, Attempts: r.Attempts, TargetRef: r.TargetRef, Operation: q.Operation, Input: input, Authority: authority, Target: r.Target, Account: r.Account, Result: r.Result, HasPolicy: r.Policy != nil, UnitVersion: r.UnitVersion, PossibleDuplicate: r.PossibleDuplicate}); result != nil {
			return result
		}
	}
	return r
}
