// Package gitlabauth owns GitLab OAuth protocol results without network or credential access.
package gitlabauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

type OAuthRefreshError struct{ Code, State string }

func (e *OAuthRefreshError) Error() string { return "GitLab OAuth refresh failed (" + e.Code + ")" }
func OAuthRefreshState(err error) string {
	var e *OAuthRefreshError
	if errors.As(err, &e) {
		return e.State
	}
	return "refresh_unknown"
}

type ReadAPI func(context.Context, string, url.Values, http.Header, int64) (APIResponse, error)
type APIResponse struct {
	Data   []byte
	Header http.Header
	Status int
	Bytes  int64
}
