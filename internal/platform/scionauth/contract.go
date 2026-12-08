// Package scionauth owns Scion connection values without credential or process access.
package scionauth

import (
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

const CLIVersion = "0.1.33"

func ValidProfile(p platform.CLIProfile) bool {
	// Saved profiles are credential evidence. Keep the previous release's
	// evidence readable; execution still probes the current pinned CLI version.
	return p.Version == 1 && p.Brand == "scion" && (p.CLIVersion == CLIVersion || p.CLIVersion == "0.1.13") && tool.OpaqueID(p.Profile) &&
		filepath.IsAbs(p.Executable) && filepath.Clean(p.Executable) == p.Executable && !strings.ContainsAny(p.Executable, "\x00\r\n")
}

// Discovery reads only TeamX-managed profiles, never the operator's global CLI
// login. Paths and credentials are private; the selected native account is public.
type ProfileOption struct {
	Profile  string `json:"profile"`
	Username string `json:"username"`
}
type Discovery struct {
	Executable  string          `json:"executable"`
	Profiles    []ProfileOption `json:"profiles"`
	Unavailable int             `json:"unavailable"`
}

// ResolveCLI accepts either the thin wrapper or native scn. Both report the
// same pinned version and run through TeamX's isolated process environment.
