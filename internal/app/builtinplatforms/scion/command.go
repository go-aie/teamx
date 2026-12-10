package scion

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Bind both business commands and Prepare's version/whoami to the same backend.
// ManagedProgram controls program selection, never execution backend selection.
func isolateExecution(e platforms.ConnectionEnvironment, d tool.Definition) (tool.Definition, error) {
	if !e.RequireIsolation {
		return d, nil
	}
	if e.CommandExecution == nil || e.TempRoot == "" {
		return d, &platformtools.Diagnostic{Field: "tool", Message: "isolated Scion execution is unavailable on this deployment"}
	}
	d.TempRoot = e.TempRoot
	d.Execute = func(ctx context.Context, r command.Request) command.Result {
		if ca := environmentValue(e, "TEAMX_SCION_TLS_CA_FILE"); ca != "" {
			r.Environment = append(r.Environment, "TEAMX_SCION_ISOLATED=1", "SCION_TLS_CA_FILE="+ca)
		}
		// Values originate in the selected account's pinned credential snapshot.
		for _, entry := range r.Environment {
			if value, ok := strings.CutPrefix(entry, "SCION_CREDENTIALS_FILE="); ok {
				r.ReadPaths = append(r.ReadPaths, filepath.Dir(value))
				r.WritePaths = append(r.WritePaths, filepath.Dir(value))
			}
			if value, ok := strings.CutPrefix(entry, "SCION_ENDPOINT="); ok {
				r.Endpoints = []string{value}
			}
		}
		return e.CommandExecution(ctx, r)
	}
	return d, nil
}
