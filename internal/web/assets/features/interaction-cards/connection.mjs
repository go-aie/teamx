import {renderResult} from "./shell.mjs";
export function createConnectionCard({env,actions,scope,conversationUI,spec},op) {
  const {document}=env;
  const el=document.createElement("section");el.className="platform-connect-interaction";el.dataset.interactionId=op.interaction.id;
  el.setAttribute("aria-label", spec.label);
  const heading=document.createElement("strong"), status=document.createElement("p"), steps=document.createElement("p"), account=document.createElement("p"), hint=document.createElement("p"), feedback=document.createElement("p");
  status.setAttribute("role","status");status.tabIndex=-1;steps.className="quiet";account.className="quiet";hint.className="quiet";feedback.setAttribute("role","status");
  const buttons=document.createElement("div");buttons.className="platform-connect-actions";
  const link=document.createElement("a");link.className="primary platform-connect-authorize";link.target="_blank";link.rel="noopener noreferrer";link.referrerPolicy="no-referrer";
  const qr=document.createElement("img");qr.className="platform-connect-qr";qr.alt=spec.qrAlt || "";
  qr.addEventListener("error",()=>{qr.hidden=true;});
  const cancel=document.createElement("button");cancel.type="button";cancel.className="text-button";cancel.textContent="取消连接";
  const settings=document.createElement("button");settings.type="button";settings.className="text-button";settings.textContent="完整设置";
  settings.addEventListener("click",()=>spec.settings(card));
  const applicationLink=document.createElement("a");
  {applicationLink.target="_blank";applicationLink.rel="noopener noreferrer";applicationLink.referrerPolicy="no-referrer";applicationLink.textContent=spec.applicationLabel || "";applicationLink.hidden=true;}
  buttons.append(link,cancel,settings);el.append(heading,status,steps,account,qr,buttons,hint,feedback);el.append(applicationLink);
  const card={el,op,heading,status,steps,account,hint,feedback,link,qr,cancel,settings,applicationLink};
  cancel.addEventListener("click",()=>actions.cancelConnection(card.op));
  link.addEventListener("click",event=>{
    event.preventDefault();
    if(!scope.busy(card.op.operation_id))void spec.authorize?.(card);
  });
  card.element=el;card.focus=()=>status.focus();
  card.update=view=>{card.op=view.data;spec.update(card,card.op);renderResult({document,conversationUI},card,card.op,spec.result);};
  card.dispose=()=>{card.link.removeAttribute("href");card.qr.removeAttribute("src");card.el.remove();};
  return card;
}

export function updateConnectionCard({scope,spec},card,op) {
  card.op=op;
  const terminal=["completed","cancelled","expired","failed","unknown"].includes(op.status);
  if(terminal && op.result_version>0)scope.clearError(op.operation_id);
  const success=op.status==="completed" && op.connection.status==="connected";
  const stages={application:spec.applicationStage,authorization:spec.authorizationStage,connection:"核验并保存连接",complete:"连接已保存"};
  const statuses={running:"正在",waiting:"等待你完成",cancelling:"正在取消",completed:"已连接",cancelled:"已取消",expired:"授权已过期",failed:"连接失败",unknown:"结果未确认"};
  card.heading.textContent=`${op.name} · ${spec.platform}${op.intent === "authorize" ? " · 补全授权" : ""}`;
  card.status.textContent=terminal || op.status==="cancelling" ? statuses[op.status] : `${statuses[op.status] || "正在"}${stages[op.stage] || "处理连接"}`;
  card.el.dataset.status=success ? "completed" : op.status;
  const stepName=step=>({pending:"待完成",applied:"已完成",reused:"已复用",connected:"已保存",failed:"失败",unknown:"未确认"}[step.status] || "未确认");
  card.steps.textContent=`应用${stepName(op.application)} · 账号授权${stepName(op.authorization)} · 连接${stepName(op.connection)}`;
  card.account.hidden=!op.account_id;card.account.textContent=op.account_id ? `已核验账号：${op.account_id}` : "";
  card.hint.textContent=!op.target_available ? "原 Agent 已移除或替换。可取消剩余操作，或通过完整设置查看连接。" : success ? "连接已保存。可发消息请 Agent 继续。" : terminal ? spec.failureHint || (op.error_code==="service_restarted" ? "服务已重启，请在完整设置中核对已发生的配置和授权。" : "已完成的应用配置和授权会保留，可请 Agent 核对进度，或进入完整设置处理。") : "请完成应用配置和账号授权；可能需要分两次操作。完成后可发消息请 Agent 继续。";
  const continuation=op.continuation;
  if(op.target_available && continuation && (continuation.mode==="inbox" || continuation.state==="handled" || continuation.state==="page_only")) {
    const reasons={member_paused:"Agent 已暂停",member_failed:"上次回合失败，需恢复处理",inbox_admission_blocked:"前方通知的来源核验受阻",budget_exhausted:"Agent 执行预算已用完",backend_blocked:"Agent Session 需要恢复",checkpoint_failed:"Agent 检查点需要恢复",session_rotating:"助理正在切换会话",session_recovering:"助理正在恢复",target_unavailable:"Agent 暂不可用",target_changed:"原 Agent 已移除或替换",inbox_capacity:"Inbox 容量不足",inbox_busy:"Inbox 正忙",inbox_delivery_unconfirmed:"交付结果待核实"};
    if(continuation.state==="page_only") card.hint.textContent="操作结果已保存，仅在页面提示，不会自动接续。";
    else if(continuation.state==="handled") card.hint.textContent="Agent 已核对此操作结果；后续需求以对话中的处理结果为准。";
    else if(terminal) card.hint.textContent=`${success ? "连接已保存" : "操作结果已保存"}，${continuation.state==="consumed" ? "Agent 已读取，等待接续处理" : "等待 Agent 接续"}。${continuation.blocked_reason ? `${reasons[continuation.blocked_reason] || "接续暂受阻"}。` : ""}${continuation.blocked_reason === "session_recovering" ? "恢复后将自动接续。" : "可发消息请 Agent 继续。"}`;
    else card.hint.textContent="请完成应用配置和账号授权；可能需要分两次操作。结果已订阅，完成后将经 Inbox 自动接续。";
  }
  spec.presentation(card,op,{terminal,continuation});
  card.cancel.hidden=terminal;
  card.cancel.disabled=scope.busy(op.operation_id) || op.status==="cancelling";
  card.feedback.textContent=scope.error(op.operation_id) || "";
}
