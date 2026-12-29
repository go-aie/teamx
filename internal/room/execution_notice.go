package room

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
)

func (m *MemberAgent) recoveringSession() bool {
	if !m.enabled || m.fault || m.ModelGate != "" {
		return false
	}
	if r := m.rotation; r != nil && (r.Status == "waiting" || r.Status == "closing") {
		return r.Reason == "backend_recovery"
	}
	return (m.RecoveryPending || m.sessionRecovery != nil && m.sessionRecovery.Stage != "backend") &&
		(m.sessionRecovery == nil || !m.sessionRecovery.Blocked)
}

// Presentation of existing scheduling gates, not another recovery state machine.
// A startup fault pause is distinct from the durable user enable/pause intent.
func (m *MemberAgent) recoveryWaitNotice() *ExecutionNotice {
	if m.rotation != nil && (m.rotation.Status == "waiting" || m.rotation.Status == "closing") {
		return nil
	}
	if m.inputStatus != nil && m.inputStatus.Blocked != "" {
		return &ExecutionNotice{Code: "recovery_check_failed", Message: "恢复受阻，输入或操作结果尚未通过核验。记录已保留，请查看诊断详情。"}
	}
	if v := m.pendingContinuation(); v != nil && v.State == "blocked" {
		return &ExecutionNotice{Code: "recovery_check_failed", Message: "恢复受阻，本次处理需要检查。输入材料已保留，请查看诊断详情。"}
	}
	if m.CapabilityReady != nil && !m.CapabilityReady() {
		return &ExecutionNotice{Code: "session_recovering", Message: "正在等待运行环境或任务就绪，之后自动检查恢复。"}
	}
	if m.RecoveryPending && !m.recoveryArmed || m.ExecutionFrozen != nil && m.ExecutionFrozen.Load() {
		return &ExecutionNotice{Code: "session_recovering", Message: "正在等待服务就绪，之后自动检查恢复。"}
	}
	if r := m.sessionRecovery; r != nil && r.NextAt.After(m.now()) {
		message := "助理正在等待自动恢复，下次重试 " + r.NextAt.Format(time.RFC3339) + "。"
		if r.Stage == "admission" {
			message = "恢复暂未获准执行，下次检查 " + r.NextAt.Format(time.RFC3339) + "。"
		}
		return &ExecutionNotice{Code: "session_recovering", Message: message}
	}
	if v := m.pendingContinuation(); v != nil {
		if v.NextAt.After(m.now()) {
			return &ExecutionNotice{Code: "session_recovering", Message: "正在等待本次处理的续办时间，之后自动检查恢复。"}
		}
		if m.inboxPolling || m.inputStatus == nil {
			return &ExecutionNotice{Code: "session_recovering", Message: "正在核验输入和操作结果，完成后再恢复。"}
		}
	}
	return nil
}

func backendModelNotice(backend Backend, diagnostic string) *ExecutionNotice {
	classifier, ok := backend.(interface {
		diagnosticFacts(string) agent.FailureFacts
	})
	if !ok {
		return nil
	}
	kind := classifier.diagnosticFacts(diagnostic).Model
	var message string
	switch kind {
	case agent.ModelQuotaExhausted:
		message = "模型账号额度不足，请检查账号账单或更换模型连接。"
	case agent.ModelAuthentication:
		message = "模型连接验证失败，请在设置中检查模型凭据。"
	case agent.ModelRateLimited:
		message = "模型服务请求受限，请稍后重试。"
	case agent.ModelNotFound:
		message = "当前模型不可用，请在设置中检查或更换模型。"
	case agent.ModelContextWindowExceeded:
		message = "本轮处理因超出模型上下文窗口而中断。请检查模型的上下文窗口设置。"
	default:
		return nil
	}
	return &ExecutionNotice{Code: string(kind), Message: message}
}

// Safe authored messages are separate from the full error chain retained for
// diagnostics. Saved snapshots contain strings, so only known diagnostics are
// recognized; unrecognized text is never copied into the user-facing message.
func executionNotice(s MemberStatus, backend Backend) *ExecutionNotice {
	if s.Status == "status_delayed" {
		return &ExecutionNotice{Code: "status_delayed", Message: "状态读取延迟，正在重试。"}
	}
	if s.Status == "closing" || s.Rotation != nil && s.Rotation.Status == "closing" {
		return &ExecutionNotice{Code: "session_cleanup", Message: "正在清理原执行，完成后再检查恢复。"}
	}
	if s.Status == "recovering" {
		message := "正在恢复助理，恢复后将自动继续。"
		if r := s.SessionRecovery; r != nil && r.NextAt.After(time.Now()) {
			message = "助理正在等待自动恢复，下次重试 " + r.NextAt.Format(time.RFC3339) + "。"
		}
		return &ExecutionNotice{Code: "session_recovering", Message: message}
	}
	if r := s.Rotation; r != nil && r.Status == "failed" {
		return rotationNotice(r)
	}
	if pendingInputDelivery(s.Error) {
		return &ExecutionNotice{Code: "input_delivery_unconfirmed", Message: "上一回合的输入交付尚未核实，已保留输入并暂停续办。请查看诊断详情，单独启用无法补齐交付记录。"}
	}
	if r := s.SessionRecovery; r != nil && r.Blocked && !s.SessionResetRequired {
		return &ExecutionNotice{Code: "recovery_check_failed", Message: "助理恢复检查未通过，已保留对话和任务记录。请查看诊断详情。"}
	}
	if r := s.InputRecovery; r != nil && !s.Active && s.Error == "" {
		code, message := "inbox_recovery_waiting", fmt.Sprintf("收件箱还有 %d 条待交付输入。", r.Pending)
		switch {
		case s.Paused:
			message += "协作已暂停。"
		case s.Status == "budget_exhausted":
			code, message = "inbox_recovery_blocked", message+"回合预算已用尽。"
		case r.Blocked != "":
			code, message = "inbox_recovery_blocked", message+"恢复检查尚未通过，请先查看诊断。"
		case r.Attempts >= 3:
			code, message = "inbox_recovery_exhausted", message+"已停止自动恢复（3/3）；可继续读取收件箱。"
		default:
			message += fmt.Sprintf("等待恢复 %d/3，下次 %s。", min(r.Attempts+1, 3), r.NextAt.Format(time.RFC3339))
		}
		return &ExecutionNotice{Code: code, Message: message}
	}
	if notice := inboxRecoveryNotice(s); notice != nil {
		return notice
	}
	if s.Status == "work_blocked" {
		if w := s.WorkContinuation; w != nil && w.Reason == "remote_work_release_unknown" {
			return &ExecutionNotice{Code: "work_blocked", Message: "设备已确认接收消息，但无法核实中断前是否已开始工作。已暂停续办，请先核对原操作和回复记录。"}
		}
		return &ExecutionNotice{Code: "work_blocked", Message: "本次处理受阻，输入材料已保留。请查看诊断详情，处理原因后重试。"}
	}
	if s.Error == "" {
		return nil
	}
	modelNotice := backendModelNotice(backend, s.Error)
	code, message := "execution_failed", "助理本次未能完成工作，可重试。对话和任务记录已保留。"
	switch {
	case strings.Contains(s.Error, "Inbox output confirmation failed"):
		code, message = "inbox_confirmation_failed", "收件箱输出确认失败，未确认的输入仍保留。请查看诊断后继续。"
	case strings.Contains(s.Error, "Inbox read failed"):
		code, message = "inbox_read_failed", "收件箱正式读取失败，输入仍保留。请查看诊断后继续。"
	case strings.Contains(s.Error, "action outcomes require inspection"):
		code, message = "action_outcome_unknown", "有操作的执行结果尚未确认，助理已暂停以避免重复执行。对话和任务记录已保留。"
	case modelNotice != nil:
		return modelNotice
	case s.Status == "checkpoint_failed":
		code, message = "state_unavailable", "助理暂时无法保存运行状态，已停止执行。可查看诊断详情。"
	case s.SessionResetRequired:
		if t := s.currentFailedTurn(); t != nil && t.Error != s.Error {
			if notice := backendModelNotice(backend, t.Error); notice != nil && notice.Code == string(agent.ModelContextWindowExceeded) {
				return notice
			}
		}
		code, message = "session_unavailable", "助理暂时无法恢复。对话和任务记录已保留，可查看诊断详情。"
	}
	return &ExecutionNotice{Code: code, Message: message}
}

func (s MemberStatus) currentFailedTurn() *TurnRecord {
	if s.Active || s.Agent == nil {
		return nil
	}
	t := s.Agent.Turn
	if t == nil || t.Status != "failed" || t.Number != s.Agent.TurnNumber || t.StopIntent == stopIntentUser ||
		t.WorkGeneration != s.CurrentGeneration {
		return nil
	}
	if t.Error == s.Error {
		return t
	}
	// On restart a resume check can replace the live error. Only the same
	// blocked Work and execution can corroborate the saved turn's cause.
	w := s.WorkContinuation
	if s.SessionResetRequired && w != nil && w.State == "blocked" && w.WorkID != "" && w.WorkID == t.WorkID &&
		w.Execution == workExecution(t) && w.Reason == t.Error {
		return t
	}
	return nil
}

func (s *MemberStatus) describeContextOverflow(store *Store, id MemberIdentity, latest uint64) {
	if s.Notice == nil || s.Notice.Code != string(agent.ModelContextWindowExceeded) {
		return
	}
	t := s.currentFailedTurn()
	// The admission snapshot excludes replies from previous attempts. Use
	// only committed Room history visible in this member listing.
	if t == nil || s.Agent.MemberIdentity != id || t.SnapshotSeq >= latest {
		return
	}
	if seq := store.lastMemberReply(id); seq > t.SnapshotSeq && seq <= latest {
		s.Notice.Message = fmt.Sprintf("本轮已发送消息 #%d，后续处理因超出模型上下文窗口而中断。请检查模型的上下文窗口设置。", seq)
	}
}

// A retained turn diagnostic alone does not describe current admission.
func pendingInputDelivery(diagnostic string) bool {
	return strings.Contains(diagnostic, "input work delivery requires settlement: input_page_pending")
}

// A completed recovery rotation can precede the original work's retry
// deadline. Do not show its historical failure as a new admission error.
func (m *MemberAgent) awaitingReceiptRecovery(v *workContinuationView) bool {
	t := m.state.Turn
	return t != nil && t.Status == "failed" && t.WorkID == v.WorkID && workExecution(t) == v.Execution &&
		strings.Contains(t.Error, "input result receipt confirmation failed") && m.continuationRotated(v) &&
		v.State != "blocked" && m.enabled && !m.paused && !m.fault && m.ModelGate == "" && m.BackendBlocked == "" &&
		m.lastError == "" && (m.inputStatus == nil || m.inputStatus.Blocked == "") && (m.sessionRecovery == nil || !m.sessionRecovery.Blocked)
}

func rotationNotice(r *SessionRotation) *ExecutionNotice {
	if r.Status != "failed" {
		return &ExecutionNotice{Code: "session_rotating", Message: "正在切换会话，请等待当前操作完成。"}
	}
	message := "会话轮换未完成。请查看诊断详情，处理原因后点击「启用」续办原轮换。"
	switch {
	case r.Reason == "discussion_restart":
		message = "会话轮换未完成。请核对成员状态后重试原来的「重新开始讨论」操作。"
	case r.managed:
		message = "会话切换未完成。请在原模型或运行环境变更中继续处理。"
	case r.FailedStep == "session_reference":
		message = "新会话引用切换失败。请查看诊断详情，处理原因后点击「启用」续办原轮换。"
		if strings.Contains(r.Error, "execution compatibility changed") || strings.Contains(r.Error, "agent installation changed after model validation") {
			message = "旧会话已关闭，当前运行环境与模型验证记录不兼容。请恢复兼容的安装或重新验证模型，再点击「启用」续办原轮换。"
		}
	case r.FailedStep == "old_cleanup" || r.FailedStep == "platform_settlement":
		message = "会话轮换暂停，旧执行或平台操作尚未确认结清。请核对结果后点击「启用」续办。"
	case r.FailedStep == "intent_before_prepare" || r.FailedStep == "checkpoint" || r.FailedStep == "collaboration_baseline":
		message = "会话轮换状态保存失败。请检查存储并恢复服务后再试。"
	}
	return &ExecutionNotice{Code: "session_rotation_failed", Message: message}
}

func rotationDiagnostic(r *SessionRotation) error {
	notice := rotationNotice(r)
	cause := ErrBusy
	if r.Status == "failed" {
		cause = ErrConflict
	}
	return &requestDiagnostic{cause: cause, OperationID: r.OperationID, Reason: notice.Code, Message: notice.Message}
}
