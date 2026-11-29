//go:build integration || e2e

package dsh

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
)

func TestExecutionCompatibilityResumesOriginalSession(t *testing.T) {
	opts := fixtureOptions(t)
	factory := &alternateExecution{native: nativeExecution{inspect: opts.inspect}, identity: agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("a", 64), CompatibilitySHA256: strings.Repeat("b", 64)}}
	opts.Execution = factory
	s := openFixture(t, opts)
	if _, err := s.Run(t.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	original, err := recoveryReference(opts.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	// Incompatible identities must not consume the durable close evidence.
	factory.identity.CompatibilitySHA256 = strings.Repeat("c", 64)
	if err := CheckResumeConfig(opts); !errors.Is(err, ErrRecoveryUnsupported) {
		t.Fatal("incompatible execution accepted", err)
	}
	if _, err := recoveryReference(opts.StateDir); err != nil {
		t.Fatal("preflight consumed close evidence", err)
	}
	factory.identity.CompatibilitySHA256 = original.Execution.CompatibilitySHA256
	factory.identity.RuntimeSHA256 = strings.Repeat("d", 64)
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal("library observation prevented resume", err)
	}
	resumed, err := Resume(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close(context.Background())
	if resumed.id != s.id {
		t.Fatal("compatibility allocated another session")
	}
	if err := CheckResume(opts.StateDir); !errors.Is(err, ErrLocked) {
		t.Fatal("active session lost directory lock", err)
	}
	if err := resumed.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err := recoveryReference(opts.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	if current.Execution.RuntimeSHA256 != factory.identity.RuntimeSHA256 || current.Execution.PolicySHA256 != original.Execution.PolicySHA256 {
		t.Fatal("resumed backend did not retain actual observation and original policy")
	}
}
