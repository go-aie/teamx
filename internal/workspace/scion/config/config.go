// Package config validates Scion repository configuration without executing a backend.
package config

import (
	"errors"
	"net/url"
	"strings"

	"github.com/go-aie/teamx/internal/workspace"
)

// Normalize accepts canonical HTTPS repository names, without Git suffix rules.
func Normalize(s workspace.Source) (workspace.Source, error) {
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || len(s.URL) > 4096 {
		return s, errors.New("invalid Scion repository URL")
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(u.Path, "/")
	if !validName(strings.TrimPrefix(u.Path, "/")) || s.Branch != "" && !validName(s.Branch) {
		return s, errors.New("invalid Scion repository or branch")
	}
	s.URL = u.String()
	return s, nil
}
func validName(s string) bool {
	if s == "" || len(s) > 2048 {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, "-") {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-", c)) {
				return false
			}
		}
	}
	return true
}
