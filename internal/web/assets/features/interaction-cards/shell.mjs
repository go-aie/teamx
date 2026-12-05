export function renderResult({document,conversationUI},card,op,resultFor) {
  const terminal=["completed","cancelled","expired","failed"].includes(op.status);
  if(!card.result) {
    const result=document.createElement("details"),summary=document.createElement("summary"),text=document.createElement("span"),toggle=document.createElement("span"),continuation=document.createElement("span"),details=document.createElement("p");
    result.className="platform-interaction-result";toggle.className="interaction-details-toggle";toggle.textContent="查看详情";
    continuation.className="interaction-result-continuation";summary.append(text,toggle,continuation);result.append(summary,details);card.el.append(result);
    result.addEventListener("click",()=>{card.resultPosition=conversationUI.capturePosition();});
    result.addEventListener("toggle",()=>{if(card.resultPosition){conversationUI.restorePosition(card.resultPosition);card.resultPosition=null;}toggle.textContent=result.open ? "收起详情" : "查看详情";});
    card.hint.classList.add("interaction-continuation");card.feedback.classList.add("interaction-feedback");
    card.result={element:result,text,details,continuation};
  }
  card.result.element.hidden=!terminal;card.el.classList.toggle("is-terminal",terminal);
  for(const child of card.resultContent || [])if(child.parentElement!==card.result.element)card.result.element.append(child);
  if(terminal) {
    const result=resultFor(op);card.result.text.textContent=result.summary;card.result.details.textContent=`${result.details} ${card.hint.textContent}`;
    card.result.continuation.hidden=!!result.hideContinuation;
    const next=op.continuation,reasons={member_paused:"助理已暂停",member_failed:"需恢复上次执行",session_rotating:"助理正在切换会话",session_recovering:"助理正在恢复",budget_exhausted:"执行预算已用完",backend_blocked:"会话需要恢复",checkpoint_failed:"检查点需要恢复"};
    card.result.continuation.textContent=next?.state==="handled" ? "助理已核对此结果，实际配置见对话"
      : next?.state==="page_only" || next?.mode!=="inbox" ? "结果已保存，可在对话中继续"
      : `${next.state==="consumed" ? "助理已读取，等待继续" : "等待助理继续"}${next.blocked_reason ? ` · ${reasons[next.blocked_reason] || "接续暂受阻"}` : ""}`;
    // The original form stays hidden; independent workspace progress remains below.
  }
}
