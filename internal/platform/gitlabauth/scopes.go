package gitlabauth

import "slices"

// sourceLoginScopes limits imported grants to the implemented API and optional
// Git-over-HTTP capabilities; never silently expands an existing grant.
func ValidLoginScopes(scopes []string) bool {
	return slices.Equal(scopes, []string{"api"}) || slices.Equal(scopes, []string{"api", "write_repository"})
}
