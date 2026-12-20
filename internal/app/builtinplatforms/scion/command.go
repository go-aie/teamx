package scion

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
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

// One operation owns the evidence, never the account or Space.
// Each request still receives a separate writable credential snapshot.
type operationVerification struct {
	mu  sync.Mutex
	key verificationKey
}
type verificationKey struct {
	program, native, origin string
	profile                 platform.CLIProfile
	identity                platform.AccountIdentity
	credentials             [sha256.Size]byte
}

func (v *operationVerification) check(ctx context.Context, account platform.AccountSnapshot, execution tool.Definition, path string, verify func() error) error {
	if v == nil {
		return verify()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return platform.ErrCredential
	}
	key := verificationKey{
		program: execution.Executable, native: workspaceEnvironmentValue(execution.ProcessEnvironment, "TEAMX_SCN_BIN"),
		origin: account.URL, profile: *account.CLIProfile, identity: account.Identity, credentials: sha256.Sum256(data),
	}
	// Parallel ancestry reads may share the same repository binding.
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if v.key == key {
		return nil
	}
	v.key = verificationKey{}
	if err := verify(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// whoami can refresh its private copy. In that case the next snapshot
	// from the managed profile must establish its own identity.
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		current, err := io.ReadAll(io.LimitReader(f, int64(len(data))+1))
		if err == nil && bytes.Equal(current, data) {
			v.key = key
		}
	}
	return nil
}
