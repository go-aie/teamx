package room

import "context"

// These handlers cover only the existing selection contract. Platform files own
// field validation, candidate paging and object evidence; Room owns the gate,
// identity/version fences and the immutable receipt. Remote methods return with
// mu in the same state as on entry (candidates locked, submit unlocked).
type platformSelectionHandler struct {
	validInput       func(platformSelectionInput) bool
	validDraft       func(platformSelectionInput, platformSelectionDraft) bool
	validResult      func(platformSelection) bool
	prepareLocked    func(*roomManager, context.Context, *platformSelection, platformMemberRequest) error
	candidatesLocked func(*roomManager, context.Context, platformSelectionRequest, platformSelection, platformMemberRequest) (any, error)
	submit           func(*roomManager, context.Context, platformSelectionRequest, platformSelection, platformMemberRequest) (platformSelection, error)
}

func selectionHandler(in platformSelectionInput) (platformSelectionHandler, bool) {
	switch selectionProvider(in) {
	case "lark":
		return platformSelectionHandler{
			validInput:       validLarkSelectionInput,
			validDraft:       validLarkSelectionDraft,
			validResult:      validLarkSelectionResult,
			prepareLocked:    (*roomManager).prepareLarkSelectionLocked,
			candidatesLocked: (*roomManager).larkSelectionCandidatesLocked,
			submit:           (*roomManager).submitLarkGroupSelection,
		}, true
	case "gitlab":
		return platformSelectionHandler{
			validInput:       validGitLabSelectionInput,
			validDraft:       validGitLabSelectionDraft,
			validResult:      validGitLabSelectionResult,
			prepareLocked:    (*roomManager).prepareAccountSelectionLocked,
			candidatesLocked: (*roomManager).gitlabSelectionCandidatesLocked,
			submit:           (*roomManager).submitGitLabProjectSelection,
		}, true
	case "scion":
		return platformSelectionHandler{
			validInput:       validScionSelectionInput,
			validDraft:       validScionSelectionDraft,
			validResult:      validScionSelectionResult,
			prepareLocked:    (*roomManager).prepareAccountSelectionLocked,
			candidatesLocked: (*roomManager).scionSelectionCandidatesLocked,
			submit:           (*roomManager).submitScionRepositorySelection,
		}, true
	}
	return platformSelectionHandler{}, false
}

// Empty provider is the persisted Feishu selection contract.
func selectionProvider(in platformSelectionInput) string {
	if in.Provider == "" {
		return "lark"
	}
	return in.Provider
}

func (m *roomManager) prepareAccountSelectionLocked(ctx context.Context, s *platformSelection, member platformMemberRequest) error {
	if s.Input.Kind == "account" {
		return nil
	}
	a, err := m.platformMemberAccountLocked(ctx, member)
	if err == nil && a.Identity.Provider != selectionProvider(s.Input) {
		err = ErrRequest
	}
	if err == nil {
		s.Account = a.Identity
	}
	return err
}
