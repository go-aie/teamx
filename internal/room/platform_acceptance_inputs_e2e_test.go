//go:build e2e

package room

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/platform/scion"
)

// These inputs belong only to operator-enabled acceptance tests. Validate them
// before opening a store, copying credentials or making any platform request.
func realAcceptanceOrigin(t *testing.T, key string) string {
	t.Helper()
	value := os.Getenv(key)
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		strings.ContainsAny(value, "\x00\r\n\t ") || strings.Contains(value, "#") {
		t.Fatalf("explicit HTTPS origin without credentials, path, query or fragment required in %s", key)
	}
	return value
}

func scionRealInputs(t *testing.T) (origin, repo, subject string) {
	t.Helper()
	origin = realAcceptanceOrigin(t, "TEAMX_SCION_ORIGIN")
	repo, subject = os.Getenv("TEAMX_SCION_REPO"), os.Getenv("TEAMX_SCION_SUBJECT")
	canonical, err := scion.NormalizeRepository(origin, repo)
	if err != nil || canonical != repo || strings.TrimSpace(subject) != subject || subject == "" ||
		strings.ContainsAny(subject, "\x00\r\n") || strings.EqualFold(subject, "anonymous") {
		t.Fatal("explicit canonical TEAMX_SCION_REPO and expected logged-in TEAMX_SCION_SUBJECT required")
	}
	return
}

func scionRealWorkspaceRequest(m *roomManager, room roomSummary, c managedPlatform, repo string) workspaceApplyRequest {
	req := scionWorkspaceRequest(m, room, c)
	req.Target.Repository.URL = c.URL + "/" + repo
	req.Target.Binding.Project = repo
	return req
}
