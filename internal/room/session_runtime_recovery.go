package room

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

var legacyRuntimeInspectionFailure = regexp.MustCompile(`^DSH member paused; inspect backend failure before continuing\nexecution exit status [0-9]+$`)

func pendingRuntimeInspectionFailure(a AgentSnapshot) bool {
	if a.Turn == nil || a.Turn.Status != "failed" {
		return false
	}
	return legacyRuntimeInspectionFailure.MatchString(a.Turn.Error) ||
		strings.HasPrefix(a.Turn.Error, errors.Join(errBackendPaused, errBackendDisabled, errRuntimeInspectionFailed).Error()+"\n")
}

// Recognition outside the exact chain can only deny recovery. In particular,
// a joined network error must not route a prelaunch failure into generic rotation.
func runtimePreflightDiagnostic(a AgentSnapshot) bool {
	if a.Turn == nil || a.Turn.Status != "failed" || a.Turn.StopIntent == stopIntentUser || !strings.HasPrefix(a.Turn.Error, errBackendPaused.Error()+"\n") {
		return false
	}
	for _, diagnostic := range []string{"DSH installation changed after model validation", "agent installation changed after model validation", "execution runtime changed; legacy identity requires adaptation", "execution implementation or policy changed"} {
		if strings.Contains(a.Turn.Error, diagnostic) {
			return true
		}
	}
	return false
}

// Persisted diagnostics are evidence only when the whole known prelaunch chain
// matches. A cleanup suffix, arbitrary runtime text, or Stop cannot qualify.
func runtimePreflightFailure(a AgentSnapshot) bool {
	if a.Turn == nil || a.Turn.Status != "failed" || (a.Turn.StopIntent != stopIntentNone && a.Turn.StopIntent != "") {
		return false
	}
	for _, diagnostic := range []string{
		"DSH installation changed after model validation",
		"agent installation changed after model validation",
		"execution runtime changed; legacy identity requires adaptation",
	} {
		if a.Turn.Error == errBackendPaused.Error()+"\n"+diagnostic {
			return true
		}
	}
	old := errors.Join(errBackendPaused, errBackendDisabled, dsh.ErrRecoveryUnsupported, errors.New("execution implementation or policy changed")).Error()
	return a.Turn.Error == old
}

// The original generation and any pending target stay frozen. This permission
// only restores ordinary scheduling; it never requests retry or rotation.
func (s *service) checkRuntimePreflightRecovery(ctx context.Context, b dshBackend, opts SessionOptions, ref sessionReference, exists bool) error {
	frozen, err := b.restoreModelSnapshot(opts, ref)
	if err != nil {
		return err
	}
	opts.CLIPath, opts.CLIEnv = s.cliPath, s.toolEnv(opts.MemberIdentity)
	config, err := frozen.componentOptions(opts, ref)
	if err != nil {
		return err
	}
	if err := frozen.checkModelRuntime(ctx, config); err != nil {
		return err
	}
	if exists {
		config.ResumeFrozenInstructions = true
		if err := frozen.selectedFactory().CheckResumeConfig(launchOptions(config)); err != nil {
			return err
		}
	} else {
		if !ref.Pending {
			return dsh.ErrRecoveryUnsupported
		}
		authorized := s.workspaceOperationID != "" && ref.Directory == sessionGenerationForOperation(s.workspaceOperationID)
		if !authorized {
			rotation, err := s.store.loadRotation(opts.MemberIdentity)
			if err != nil {
				return err
			}
			authorized = rotation != nil && rotation.Phase == "completed" && rotation.To == ref.Directory
		}
		if !authorized {
			return errors.New("pending runtime target has no original operation authorization")
		}
	}
	return s.checkSessionRecovery(opts.MemberIdentity)
}
