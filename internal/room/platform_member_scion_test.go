package room

import (
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform/scion"
)

func TestScionMemberInputBoundaries(t *testing.T) {
	m := &roomManager{platformCatalog: defaultPlatformCatalog()}
	on := true
	repo := "Owner/repo"
	types := []string{"issue"}
	interval := 10
	valid := platformMemberInput{PlatformID: "dddddddddddddddddddddddddddddddd", PlatformVersion: 1, Enabled: &on, Scion: &platformMemberScionPatch{Repository: &repo, ObjectTypes: &types, IntervalSeconds: &interval}}
	if !validPlatformMemberInput("notifications", valid) || !validPlatformMemberProviderInput("scion", "notifications", valid) || valid.pureNotificationToggle() {
		t.Fatal(valid)
	}
	if validPlatformMemberInput("tool", valid) || validPlatformMemberProviderInput("lark", "notifications", valid) || validPlatformMemberProviderInput("gitlab", "notifications", valid) {
		t.Fatal("cross-provider fields accepted")
	}
	for _, seconds := range []int{3, 10, 60, 3600} {
		in := valid
		in.Scion = &platformMemberScionPatch{IntervalSeconds: &seconds}
		if !m.validSelectedMemberInput("scion", "notifications", in) {
			t.Fatal("valid Scion interval rejected", seconds)
		}
	}
	for _, raw := range []platformMemberScionPatch{{}, {ObjectTypes: &[]string{}}, {ObjectTypes: &[]string{"review"}}, {IntervalSeconds: new(int)}, {IntervalSeconds: new(int(2))}, {IntervalSeconds: new(int(3601))}, {BackfillSeconds: new(int(-1))}, {BackfillStart: new(time.Time)}} {
		in := valid
		in.Scion = &raw
		if m.validSelectedMemberInput("scion", "notifications", in) {
			t.Fatal("invalid Scion patch", raw)
		}
	}
	for _, p := range []platformMemberInput{{PlatformID: valid.PlatformID, PlatformVersion: 1, Enabled: &on, Actions: []string{"message.send"}}, {PlatformID: valid.PlatformID, PlatformVersion: 1, Enabled: &on, ProjectID: 1, ProjectPath: "Owner/repo"}, {PlatformID: valid.PlatformID, PlatformVersion: 1, Enabled: &on, AddChatIDs: []string{"oc_group"}}} {
		if validPlatformMemberProviderInput("scion", "notifications", p) || validPlatformMemberProviderInput("scion", "tool", p) {
			t.Fatal("Scion accepted foreign patch", p)
		}
	}
}

func TestScionSelectionOnlyExistingAccounts(t *testing.T) {
	if !selectionTestValidInput(platformSelectionInput{Provider: "scion", Kind: "account"}) || !selectionTestValidInput(platformSelectionInput{Provider: "scion", Kind: "account", Origin: "https://scion.example"}) {
		t.Fatal("existing account choice rejected")
	}
	for _, in := range []platformSelectionInput{{Provider: "scion", Kind: "groups"}, {Provider: "scion", Kind: "projects"}, {Provider: "scion", Kind: "account", Origin: "https://scion.example/path"}, {Provider: "scion", Kind: "account", Query: "guess"}} {
		if selectionTestValidInput(in) {
			t.Fatal(in)
		}
	}
}

func TestScionRepositorySelectionDraftBoundaries(t *testing.T) {
	in := platformSelectionInput{Provider: "scion", Kind: "repositories", PlatformID: "dddddddddddddddddddddddddddddddd", PlatformVersion: 1, Query: "Owner/"}
	draft := platformSelectionDraft{Repository: selectionValue(&scion.RepositoryEvidence{Name: "Owner/repo", Created: 100})}
	if !selectionTestValidInput(in) || !selectionTestValidDraft(in, draft) || !selectionTestValidDraft(in, platformSelectionDraft{}) {
		t.Fatal("repository selection rejected")
	}
	for _, other := range []platformSelectionInput{{Provider: "scion", Kind: "account"}, {Provider: "gitlab", Kind: "projects"}, {Kind: "groups"}} {
		if selectionTestValidDraft(other, draft) {
			t.Fatal("cross-provider repository accepted", other)
		}
	}
	for _, bad := range []platformSelectionDraft{{Repository: selectionValue(&scion.RepositoryEvidence{Name: "Owner/repo"})}, {Repository: draft.Repository, ProjectID: 1}, {Repository: draft.Repository, ChatIDs: []string{"oc_group"}}, {Repository: draft.Repository, Name: "unexpected"}} {
		if selectionTestValidDraft(in, bad) {
			t.Fatal("foreign or incomplete repository fields", bad)
		}
	}
}
