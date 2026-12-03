// Recovery observes the original interaction coordinator. Opening Settings does
// not create operations, authorize an account or re-enable member tools.
export function createGmailSettings({env,runtime,interactionsUI,settingsUI,connectionsUI}) {
  const {document}=env,{$}=runtime;
  let element=null,identity,releaseDetails=null;
  function dispose(){releaseDetails?.();releaseDetails=null;element?.remove();element=null;}
  return {reconcile(selected,scope){
    if(identity!==scope){dispose();identity=scope;}
    if(!selected){dispose();return;}
    if(element)return;
    element=document.createElement("section");element.className="gmail-settings";
    const heading=document.createElement("strong"),description=document.createElement("p"),button=document.createElement("button"),feedback=document.createElement("p");
    heading.textContent="Gmail";description.textContent="个人 Gmail 账号与只读工具。可为当前成员独立开启 INBOX 新邮件通知。应用配置和账号授权均可从原接入卡片恢复。";
    button.type="button";button.className="text-button";button.textContent="查看当前会话的 Gmail 连接";feedback.setAttribute("role","status");
    button.addEventListener("click",async()=>{
      const frozen=identity;button.disabled=true;
      try{const found=await interactionsUI.revealProvider("gmail");if(identity!==frozen)return;if(found)await settingsUI.closeSettings();else feedback.textContent="当前会话没有 Gmail 接入卡片。可切回发起接入的原会话，或请当前助理复用已有 Gmail 连接。";}
      finally{if(identity===frozen)button.disabled=false;}
    });
    releaseDetails=connectionsUI.registerConnectionDetails("gmail",item=>{
      connectionsUI.showPlatformList();
      heading.textContent=item.name || "Gmail";
      const status=item.authorization_status==="active" ? "已连接" : "需要重新授权";
      description.textContent=`${item.validation?.username ? item.validation.username+" · " : ""}${status}。当前提供搜索、邮件和会话正文只读工具；可为当前成员独立开启 INBOX 新邮件通知。通过原接入卡片可重新授权或停止本地使用。`;
      element.scrollIntoView?.({block:"center"});button.focus();
    });
    element.append(heading,description,button,feedback);$("platforms-list-view").insertBefore(element,$("platforms-list-view").firstChild);
  }};
}
