package taskapi_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestAuthorityObservationAdmissionIsBoundedAndActionSpecific(t *testing.T) {
	now := time.Now().UTC()
	grant := taskapi.AuthorityObservation{ClaimRef: "PRIVATE-HANDLE", Responsibility: taskapi.ResponsibilityHeld, Allowed: []taskapi.AuthorityAction{taskapi.EditCode}, ObservedAt: now, ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.ObserveAuthority, DueAt: now.Add(30 * time.Second)}}
	if !grant.Allows(taskapi.EditCode, now) || grant.Allows(taskapi.EnterReview, now) {
		t.Fatal("action-specific admission failed")
	}
	for name, change := range map[string]func(*taskapi.AuthorityObservation){
		"expired":  func(o *taskapi.AuthorityObservation) { o.ValidUntil = now },
		"zero":     func(o *taskapi.AuthorityObservation) { o.ValidUntil = time.Time{} },
		"unseen":   func(o *taskapi.AuthorityObservation) { o.ObservedAt = time.Time{} },
		"future":   func(o *taskapi.AuthorityObservation) { o.ObservedAt = now.Add(time.Second) },
		"lost":     func(o *taskapi.AuthorityObservation) { o.Responsibility = taskapi.ResponsibilityLost },
		"unknown":  func(o *taskapi.AuthorityObservation) { o.Responsibility = taskapi.ResponsibilityUnknown },
		"released": func(o *taskapi.AuthorityObservation) { o.Responsibility = taskapi.ResponsibilityEnded },
	} {
		t.Run(name, func(t *testing.T) {
			changed := grant
			change(&changed)
			if changed.Allows(taskapi.EditCode, now) {
				t.Fatal("invalid responsibility observation admitted work")
			}
		})
	}
	data, err := json.Marshal(grant)
	if err != nil || strings.Contains(string(data), "PRIVATE-HANDLE") {
		t.Fatalf("private reference leaked: %v", err)
	}
	for _, request := range []any{
		taskapi.AuthorityTransition{ClaimRef: grant.ClaimRef},
		taskapi.CompletionRequest{ClaimRef: grant.ClaimRef},
	} {
		data, err := json.Marshal(request)
		if err != nil || strings.Contains(string(data), "PRIVATE-HANDLE") {
			t.Fatalf("private request reference leaked: %v", err)
		}
	}
}
