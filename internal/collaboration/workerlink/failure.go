package workerlink

import (
	"context"
	"errors"
	"strings"
)

// WorkExit is produced only after native work has been released and joined.
// Supplemental attests that the preceding work step completed, the exact
// additional result was recorded and the next work step was not released.
type WorkExit struct {
	Work, Call, Body string
	Supplemental     bool
}

const WorkInterrupted = "member_work_interrupted"

func (*WorkExit) Error() string { return WorkInterrupted }
func (x WorkExit) valid() bool {
	return x.Work != "" && len(x.Work) <= 128 && len(x.Call) == 26 && validDigest(x.Body)
}

var (
	ErrMemberHistoryMissing = errors.New("member_history_missing")
	ErrMemberWorkPending    = errors.New("member_work_pending")
	ErrSnapshotFormat       = errors.New("snapshot format rejected")
	ErrSnapshotDownload     = errors.New("download source snapshot")
	ErrWorkspacePreparation = errors.New("prepare device workspace")
)

// Only these codes may cross the device boundary or appear in task progress.
// Never include paths, model output or arbitrary subprocess errors.
func FailureCode(diagnostic string) string {
	for code := range strings.SplitSeq(diagnostic, "\n") {
		switch code {
		case "remote Codex turn failed; inspect original device and operation":
			return "worker_turn_failed"
		case WorkInterrupted, "member_history_missing", "member_work_pending", "worker_snapshot_format", "worker_snapshot_download", "worker_snapshot_invalid", "worker_workspace_failed", "worker_authorization_failed", "worker_turn_timeout", "worker_turn_failed":
			return code
		}
	}
	return ""
}

func TurnFailure(err error) string {
	if code := FailureCode(err.Error()); code != "" {
		// A diagnostic line (including a mixed cleanup failure) cannot
		// certify a bound resume stopped before opening the native thread.
		if code == WorkInterrupted {
			if x, ok := err.(*WorkExit); !ok || !x.valid() {
				return "worker_turn_failed"
			}
		}
		if code == ErrMemberHistoryMissing.Error() && err != ErrMemberHistoryMissing {
			return "worker_turn_failed"
		}
		return code
	}
	switch {
	case errors.Is(err, ErrSnapshotFormat):
		return "worker_snapshot_format"
	case errors.Is(err, ErrAuthorization):
		return "worker_authorization_failed"
	case errors.Is(err, context.DeadlineExceeded):
		return "worker_turn_timeout"
	case errors.Is(err, ErrSnapshotDownload):
		if errors.Is(err, ErrSource) {
			return "worker_snapshot_invalid"
		}
		return "worker_snapshot_download"
	case errors.Is(err, ErrWorkspacePreparation):
		return "worker_workspace_failed"
	default:
		return "worker_turn_failed"
	}
}
