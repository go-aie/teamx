export function connectionResult(op,platform,{brief=[op.name,op.account_username || op.account_id,op.origin]}={}) {
  const step=op.intent==="authorize" ? "补权" : "连接",success=op.status==="completed" && op.connection?.status==="connected";
  const summary=success ? `${platform}账号${step==="补权" ? "补权已完成" : "已连接"}` : `${platform}${step}${({cancelled:"已取消",expired:"已过期",failed:"失败"})[op.status] || "结果待确认"}`;
  const identity=brief.filter(Boolean).join(" · ");
  return {summary:summary+(success && identity ? ` · ${identity}` : ""),details:[op.name,op.origin,op.account_username || op.account_id,success ? "已核验并保存连接。" : "已发生的应用配置和授权保留，请通过设置核对。"].filter(Boolean).join(" · ")};
}
export function accountChoice(op) {const d=op.draft || {};return [d.name,op.account?.id?.value || d.platform_id,op.account?.instance || op.input.origin].filter(Boolean).join(" · ");}
export function selectionResult(op,platform,object,chosen,{brief=chosen,evidence=""}={}) {
  return {summary:op.status==="completed" ? `已选择 ${platform}${object}${brief ? ` · ${brief}` : ""}` : `${platform}${object}选择${({cancelled:"已取消",expired:"已过期",failed:"失败"})[op.status] || "结果待确认"}`,
    details:op.status==="completed" ? `${chosen || `${platform}${object}`}。${evidence ? `${evidence}。` : ""}选择已保存，实际配置结果以助理后续反馈为准。` : "本次选择未提交；已保存的连接等独立配置会保留，不会自动启动替代操作。"};
}
