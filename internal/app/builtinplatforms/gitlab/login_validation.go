package gitlab

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
	"slices"
)

func validateLogin(file registry.Snapshot, plan platforms.OAuthLoginPlan, owner string, disconnect bool, source registry.OAuthApplicationSource) ([]registry.Record, error) {
	if plan.ImportID == "" && plan.Application.Source != "" && !disconnect {
		if err := source.Check(plan.Application); err != nil {
			return nil, err
		}
	} else if plan.ImportID == "" {
		if !slices.ContainsFunc(file.OAuthApplications, func(a registry.OAuthApplication) bool {
			return a.ID == plan.Application.ID && a.ClientID == plan.Application.ClientID && a.ClientSecret == plan.Application.ClientSecret && a.RedirectURI == plan.Application.RedirectURI && a.OwnerID == plan.Application.OwnerID && a.Origin == plan.Application.Origin && slices.Equal(a.Scopes, plan.Application.Scopes)
		}) {
			return nil, registry.ErrConflict
		}
	} else if !slices.ContainsFunc(file.OAuthClientImports, func(a registry.OAuthClientImport) bool {
		return a.ID == plan.ImportID && a.ActorID == owner && a.ClientID == plan.Application.ClientID && a.ClientSecret == plan.Application.ClientSecret && a.RedirectURI == plan.Application.RedirectURI && slices.Equal(a.Scopes, plan.Application.Scopes) && a.ReplacesApplicationID == plan.PreviousApplication.ID
	}) {
		return nil, registry.ErrConflict
	}
	if plan.PreviousApplication.ID != "" && !slices.ContainsFunc(file.OAuthApplications, func(a registry.OAuthApplication) bool {
		return a.ID == plan.PreviousApplication.ID && a.ClientID == plan.PreviousApplication.ClientID && a.ClientSecret == plan.PreviousApplication.ClientSecret && a.OwnerID == plan.PreviousApplication.OwnerID && a.RedirectURI == plan.PreviousApplication.RedirectURI && slices.Equal(a.Scopes, plan.PreviousApplication.Scopes)
	}) {
		return nil, registry.ErrConflict
	}
	current, err := authImpact(file, plan.Input.ID, plan.Application, plan.PreviousApplication.ID != "")
	if plan.Input.Name != "" && len(plan.Records) > 0 && plan.Records[0].CredentialID != "" && plan.PreviousApplication.ID == "" {
		credentialID := plan.Records[0].CredentialID
		current = nil
		for _, c := range file.Platforms {
			if c.CredentialID == credentialID {
				current = append(current, c)
			}
		}
	}

	return current, err
}
