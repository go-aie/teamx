package dsh

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResumeFrozenInstructionsPreservesSessionAndNewGeneration(t *testing.T) {
	opts := fixtureOptions(t)
	opts.Instructions = "Original frozen Session guidance."
	original := openFixture(t, opts)
	if err := original.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(opts.StateDir, "backend.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	opts.Instructions = "Updated guidance for newly created Sessions."
	// The ordinary API remains strict. Neither a failed preflight nor Resume
	// may silently choose older instructions or consume close evidence.
	if err := CheckResumeConfig(opts); !errors.Is(err, ErrRecoveryUnsupported) {
		t.Fatal("strict preflight accepted changed instructions", err)
	}
	if s, err := Resume(t.Context(), opts); s != nil || !errors.Is(err, ErrRecoveryUnsupported) {
		t.Fatal("strict Resume accepted changed instructions", err)
	}
	opts.ResumeFrozenInstructions = true
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal("frozen preflight", err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("preflight or rejected Resume consumed original evidence")
	}
	resumed, err := Resume(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close(context.Background())
	if resumed.id != original.id || resumed.opts.Instructions != original.opts.Instructions {
		t.Fatal("did not restore the original Session and instructions")
	}
	if err := resumed.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err := recoveryReference(opts.StateDir)
	if err != nil || current.ConfigSHA256 != original.reference.ConfigSHA256 {
		t.Fatal("resume changed the original configuration digest", err)
	}
	// Even with the recovery option set, Open must use today's supplied text.
	fresh := opts
	fresh.StateDir = filepath.Join(t.TempDir(), "new-generation")
	next := openFixture(t, fresh)
	if next.id == original.id || next.opts.Instructions != opts.Instructions {
		t.Fatal("new generation borrowed frozen instructions")
	}
	if err := next.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestResumeFrozenInstructionsRejectsChangedContractsAndInvalidEvidence(t *testing.T) {
	for _, kind := range []string{"missing", "modified", "oversized", "input-limit", "symlink", "model", "credential", "input-bridge", "subagents", "capability", "mcp", "workspace", "binary", "unsettled"} {
		t.Run(kind, func(t *testing.T) {
			opts := fixtureOptions(t)
			opts.Instructions = "Trusted original guidance."
			original := openFixture(t, opts)
			if err := original.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			opts.ResumeFrozenInstructions, opts.Instructions = true, "New guide text must not hide an incompatible contract."
			path := filepath.Join(opts.StateDir, "backend.json")
			guide := filepath.Join(opts.StateDir, "home", "AGENTS.md")
			var err error
			switch kind {
			case "missing":
				err = os.Remove(guide)
			case "modified":
				err = os.WriteFile(guide, []byte("untrusted replacement text"), 0600)
			case "oversized":
				err = os.WriteFile(guide, []byte(strings.Repeat("x", (1<<20)+1)), 0600)
			case "input-limit":
				opts.Limits.InputBytes, opts.Instructions = 8, "new"
			case "symlink":
				other := filepath.Join(t.TempDir(), "guide")
				if err = os.WriteFile(other, []byte("Trusted original guidance."), 0600); err == nil {
					err = os.Remove(guide)
				}
				if err == nil {
					err = os.Symlink(other, guide)
				}
			case "model":
				opts.Model.ModelID = "other-model"
			case "credential":
				opts.Credential = &Credential{Ref: "different-credential", Value: "synthetic-value"}
			case "input-bridge":
				opts.InputBridge = true
			case "subagents":
				opts.DisableSubagents = true
			case "capability":
				opts.CapabilityDigest = strings.Repeat("a", 64)
			case "mcp":
				opts.MCPServers = []MCPHTTPServer{{Type: "http", Name: "different", URL: "http://127.0.0.1:1/mcp"}}
			case "workspace":
				opts.Workspace = t.TempDir()
			case "binary":
				opts.BinaryPath = "/bin/sh"
			case "unsettled":
				ref, loadErr := recoveryReference(opts.StateDir)
				if loadErr != nil {
					t.Fatal(loadErr)
				}
				ref.Stopped = false
				err = atomicJSON(opts.StateDir, "backend.json", ref)
			}
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := CheckResumeConfig(opts); !errors.Is(err, ErrRecoveryUnsupported) {
				t.Fatal("preflight accepted invalid frozen recovery", err)
			}
			if s, err := Resume(t.Context(), opts); s != nil || !errors.Is(err, ErrRecoveryUnsupported) {
				t.Fatal("Resume accepted invalid frozen recovery", err)
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("rejected recovery rewrote original evidence")
			}
			if _, err := os.Stat(filepath.Join(opts.Workspace, "session-resume.called")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("rejected recovery launched a native resume")
			}
		})
	}
}
