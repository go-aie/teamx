// Current execution presentation is separate from retained turn diagnostics.
export const isSessionRecovering = member => member?.status === "recovering" || member?.execution?.notice?.code === "session_recovering";
export const isExecutionPending = member => !!member?.remote?.pending || isSessionRecovering(member) || ["status_delayed", "session_cleanup", "session_capacity", "device_wait"].includes(member?.execution?.notice?.code);
export const isWorkBlocked = member => !isExecutionPending(member) && !member?.execution?.active && !member?.execution?.paused &&
  member?.execution?.work_continuation?.state === "blocked" && !["paused", "waiting_for_stop_settlement"].includes(member.execution.work_continuation.reason);
export const memberExecutionFailed = member => !isExecutionPending(member) && (!!member?.execution?.error || isWorkBlocked(member));
export function memberExecutionDiagnostic(member) {
  const work = member?.execution?.work_continuation;
  return [...new Set([member?.execution?.error, work?.state === "blocked" && !["paused", "waiting_for_stop_settlement"].includes(work.reason) && work.reason].filter(Boolean))].join("\n");
}
export function memberExecutionMessage(member, formatDate) {
  if (member?.remote?.pending) return "还未确认原操作已退出。请保持原设备连接并保留会话数据，核对结果后再继续。";
  if (["session_capacity", "device_wait"].includes(member?.execution?.notice?.code)) return member.execution.notice.message;
  if (isSessionRecovering(member)) {
    let message = member?.execution?.notice?.message || "正在恢复助理，恢复后将自动继续。";
    const next = member?.execution?.session_recovery?.next_at;
    if (formatDate && next && Date.parse(next) > 0) message = message.replace(next.replace(/\.\d+/, ""), formatDate(next));
    return message;
  }
  const work = member?.execution?.work_continuation;
  if (work && !member.execution.active) {
    if (work.reason === "work_resume_exhausted") return "本次处理的自动续办次数已用完，可启用后重试或停止本次处理。";
    if (work.reason === "waiting_for_stop_settlement") return "正在停止本次处理，等待原执行结清。";
    if (work.state !== "blocked" && formatDate && work.next_at && Date.parse(work.next_at) > Date.now()) return `本次处理将在 ${formatDate(work.next_at)} 自动续办，输入材料已保留。`;
    return work.state === "blocked" ? member.execution.notice?.message || "本次处理受阻，输入材料已保留。请查看诊断详情，处理原因后重试。" : "本次处理已保留，等待续办。";
  }
  let message = member?.execution?.notice?.message || (member?.execution?.error ? "助理本次未能完成工作。对话和任务记录已保留，可查看诊断详情。" : "");
  const next = member?.execution?.inbox_recovery?.next_at;
  if (formatDate && next && Date.parse(next) > 0) message = message.replace(next.replace(/\.\d+/, ""), formatDate(next));
  return message;
}
