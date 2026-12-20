package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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

// Older servers reserved the first turn and bound input before checking the
// deployment quota. Only this exact pre-open failure, with the original,
// untouched input root and no backend artifacts, proves nothing was launched.
// Preserve both the failed attempt and the work ID for ordinary continuation.
func legacySessionAdmissionFailure(opts SessionOptions, a AgentSnapshot) bool {
	const failure = "room commit or unread page already pending: deployment Session capacity exhausted; close an idle Session or increase administrator limits"
	t := a.Turn
	if t == nil || t.Status != "failed" || t.Error != failure || t.StopIntent != stopIntentNone ||
		t.EndKind != "" || a.TurnNumber != 1 || t.Number != 1 || t.StartReadThrough != 0 ||
		t.WorkID == "" || t.WorkGeneration != initialSessionGeneration(opts) ||
		a.MemberIdentity != opts.MemberIdentity || a.InputStateRef != "input-state.json" || a.validate() != nil {
		return false
	}
	dir := filepath.Dir(opts.StatePath)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 3 {
		return false
	}
	for _, entry := range files {
		if !entry.Type().IsRegular() {
			return false
		}
		switch entry.Name() {
		case "agent.json", "collaboration.json", "continuation.json":
		default:
			return false
		}
	}
	var state memberScheduling
	if readSnapshot(filepath.Join(dir, "collaboration.json"), &state, maxPrivateFileBytes) != nil ||
		state.Version != schedulingVersion || state.MemberIdentity != opts.MemberIdentity ||
		state.Used != 1 || state.SessionStartUsed != 0 || state.SessionGeneration != t.WorkGeneration ||
		state.UserStop != nil || state.SessionRecovery != nil || state.InboxRecovery != nil || state.RecoveryAttempted {
		return false
	}
	var work workContinuation
	return readSnapshot(filepath.Join(dir, "continuation.json"), &work, workContinuationBytes) == nil &&
		work.validate(opts.MemberIdentity) == nil && work.WorkID == t.WorkID && work.CurrentExecution == workExecution(t) &&
		work.Origin.Execution == work.CurrentExecution && work.Origin.Room.Through == t.SnapshotSeq &&
		work.Closure == nil && len(work.Pages) == 0 && work.AutoResumeAttempts == 0 && work.RetryGrants == 0
}
