import {createGmailLabelCards} from "./gmail-labels.mjs";
import {createConnectionCard,updateConnectionCard} from "./connection.mjs";
import {connectionResult} from "./results.mjs";

// Transient client JSON is submitted once, then immediately discarded. The
// coordinator retains only the original non-secret operation reference.
export function createGmailCards(context) {
  const {env,runtime,actions,scope}=context,{document,window,request}=env;
  const active=op=>!scope.observationFailed() && op.target_available && !["cancelling","unknown"].includes(op.status);
  async function control(card,action,extra={}) {
    const op=card.op,generation=scope.generation(),id=op.operation_id;
    if(!active(op)||scope.busy(id))return;
    card.pendingAction=action;
    scope.begin(id);
    try {
      if(action==="native-authorize")actions.rememberAuthorization(op);
      const receipt=await request(`/v1/platforms/interactions/${action}`,{...actions.identity(op),version:op.version,...extra},undefined,10000);
      if(!scope.current(generation))return;
      actions.accept(receipt);
      if(action==="native-authorize") {
        actions.rememberAuthorization(receipt);
        const url=new URL(receipt.interaction.authorization_url);
        if(url.origin!=="https://accounts.google.com" || url.pathname!=="/o/oauth2/v2/auth")throw Error("invalid authorization URL");
        window.location.assign(url.href);
      }
    } catch(error) {if(scope.current(generation))scope.setError(id,error.field==="origin" ? "当前页面地址未通过授权校验，请使用配置的 TeamX 地址重新打开原会话。" : error.code==="identity" ? "当前会话或成员身份已变化，请刷新页面后恢复原操作。" : error.code==="conflict" ? "进度已变化，请读取原操作后继续。" : error.code==="busy" ? "已有授权操作进行中，请先完成或取消原授权。" : "操作结果待核对，请刷新进度；不会自动重发应用配置或授权。");}
    finally {if(scope.current(generation)){card.pendingAction=null;scope.end(id);void actions.reconcile();}}
  }
  const spec={label:"Gmail 连接",platform:"Gmail",applicationStage:"配置 Google 应用",authorizationStage:"授权 Gmail 账号",settings:()=>actions.openSettings(),authorize:card=>control(card,"native-authorize"),result:op=>{
    const email=op.native_view?.email || "",next=op.continuation;
    const partial=op.status==="failed" && op.connection.status==="connected" && ({member_tool_incomplete:"邮件工具尚未启用",member_notifications_incomplete:"通知配置未完成"})[op.error_code];
    const result=connectionResult({...op,status:partial ? "completed" : op.status,account_id:email},"Gmail ",{brief:[email,partial]});
    const toolStatus={enabled:"已开启",disabled:"未开启",pending:"待处理",unavailable:"不可用"}[op.native_view?.tool_status],notifications={enabled:"已开启",disabled:"未开启",unavailable:"不可用"}[op.native_view?.notifications];
    if(toolStatus)result.details+=` 邮件工具：${toolStatus}。`;
    if(notifications)result.details+=` 新邮件通知：${notifications}。`;
    return {...result,hideContinuation:op.status==="completed" && op.connection.status==="connected" && op.target_available && !op.error_code && !next?.blocked_reason && (!next || next.mode!=="inbox" || ["handled","page_only"].includes(next.state))};
  },presentation(card,op,{terminal}){
    const ready=op.native_view?.application_ready;
    const hosted=!!card.settingsHosted,managed=hosted && op.status==="completed" && op.connection.status==="connected" && op.native_view?.tool_status!=="unavailable";
    if(!hosted && card.management.parentElement!==card.el)card.el.insertBefore(card.management,card.hint);
    card.management.hidden=!managed;
    const buttons=card.link.parentElement,buttonHost=managed ? card.management : terminal && !hosted && card.result ? card.result.element : card.el;
    if(buttons.parentElement!==buttonHost){if(buttonHost===card.el)card.el.insertBefore(buttons,card.hint);else buttonHost.append(buttons);}
    buttons.classList.toggle("connection-manage-actions",managed);buttons.classList.toggle("menu-surface",managed);
    buttons.classList.toggle("interaction-workspace-action",hosted);
    const needsAuthorization=terminal && (op.native_view?.tool_status==="unavailable" || ["authorization_failed","identity_mismatch","invalid_identity","permission_denied","reauthorization_required","service_restarted"].includes(op.error_code));
    card.link.className=`${managed || terminal && !needsAuthorization ? "text-button" : "primary"} platform-connect-authorize`;
    card.resultContent=terminal && !hosted ? [card.permissions,buttons] : [];
    if(!terminal || hosted)if(card.permissions.parentElement!==card.el)card.el.append(card.permissions);
    card.heading.textContent="连接 Gmail";
    card.settings.hidden=hosted;
    card.settings.textContent="平台设置";
    card.cancel.textContent="取消本次连接";
    card.steps.hidden=true;
    if(!terminal && op.status!=="cancelling")card.status.textContent=card.pendingAction==="native-application" ? "正在导入应用配置…" : op.stage==="connection" ? "正在核验并保存连接…" : ready ? "第 2 步，共 2 步：授权 Gmail 账号" : "第 1 步，共 2 步：导入应用配置";
    card.link.textContent=card.pendingAction==="native-authorize" ? "正在打开 Google…" : terminal ? hosted ? "重新授权" : "重新授权 Gmail" : "前往 Google 授权";
    card.link.hidden=!ready || !active(op) || !!op.native_view?.next_operation_id;card.link.href="#";card.link.setAttribute("aria-disabled",scope.busy(op.operation_id) ? "true" : "false");
    card.qr.hidden=true;card.applicationLink.hidden=true;
    card.applicationFields.hidden=ready || !active(op);
    card.applicationInput.disabled=scope.busy(op.operation_id);
    card.importButton.disabled=scope.busy(op.operation_id);
    card.importButton.textContent=card.pendingAction==="native-application" ? "正在导入…" : "导入 Google 应用配置";
    card.account.hidden=!op.native_view?.email;card.account.textContent=op.native_view?.email ? `已核验邮箱：${op.native_view.email}` : "";
    const errors={authorization_failed:"授权未完成，请核对所选账号和 Gmail 只读权限后重试。",member_notifications_incomplete:"账号与工具已就绪，通知尚未完成配置；请助理核对当前成员通知设置。",member_tool_incomplete:"账号已连接，成员工具尚未启用；请助理核对当前成员工具设置。",identity_mismatch:"所选 Google 账号与指定账号不一致，请核对后重试。",invalid_identity:"Google 身份核验失败，请重新授权。",permission_denied:"未取得所需 Gmail 只读权限，请重新授权。",reauthorization_required:"账号授权已失效，请重新授权。",service_restarted:"服务已重启，原临时授权已结束；可重新点击授权。"};
    const sharedHint=card.hint.textContent;
    card.hint.textContent=errors[op.error_code] || (!op.target_available || terminal ? sharedHint : ready ? "应用配置已保存。请在运行 TeamX 的电脑上完成 Google 授权，完成后返回此会话。" : "");
    if(hosted && terminal && op.status==="completed" && op.target_available && !op.error_code)card.hint.textContent="";
    card.hint.classList.toggle("interaction-workspace-status",hosted);
    card.hint.hidden=!card.hint.textContent;
    card.stop.hidden=!op.native_view?.email || !terminal || op.native_view?.tool_status==="unavailable";card.stop.disabled=scope.busy(op.operation_id);
  }};
  spec.update=(card,op)=>updateConnectionCard({scope,spec},card,op);
  function create(op) {
    const card=createConnectionCard({...context,spec},op);
    card.el.classList.add("gmail-connect");
    const fields=document.createElement("div"),intro=document.createElement("p"),input=document.createElement("input"),explanation=document.createElement("p"),importActions=document.createElement("div"),importButton=document.createElement("button"),helpToggle=document.createElement("button"),help=document.createElement("div");
    fields.className="gmail-application";intro.textContent="首次连接需导入 Google 客户端 JSON 配置文件。配置保存后，日常使用无需重复导入。";
    explanation.className="quiet gmail-file-privacy";explanation.textContent="文件仅提交到你的 TeamX 服务，不会进入聊天或发送给助理。";
    input.type="file";input.accept="application/json,.json";input.hidden=true;input.setAttribute("aria-label","Google 客户端 JSON 配置文件");
    importActions.className="gmail-import-actions";importButton.type="button";importButton.className="primary";importButton.textContent="导入 Google 应用配置";
    importButton.addEventListener("click",()=>{if(active(card.op) && !scope.busy(card.op.operation_id))input.click();});
    helpToggle.type="button";helpToggle.className="text-button gmail-help-toggle";helpToggle.textContent="如何获取配置文件？";helpToggle.setAttribute("aria-expanded","false");
    help.id=`gmail-application-help-${op.operation_id}`;help.className="gmail-application-help";help.hidden=true;helpToggle.setAttribute("aria-controls",help.id);
    helpToggle.addEventListener("click",()=>{help.hidden=!help.hidden;helpToggle.setAttribute("aria-expanded",String(!help.hidden));});
    const externalLink=(label,url)=>{const link=document.createElement("a");link.textContent=label;link.href=url;link.target="_blank";link.rel="noopener noreferrer";link.referrerPolicy="no-referrer";return link;};
    const instructions=document.createElement("ol"),firstStep=document.createElement("li"),project=document.createElement("span"),accountNote=document.createElement("p");
    project.textContent="，选择或创建个人模式项目。";
    firstStep.append(externalLink("打开 Google 个人模式配置页面 ↗","https://console.cloud.google.com/auth/overview/personal?apis=ws,wsmcp,tasksmcp&clientType=desktop&isAgent=true"),project);instructions.append(firstStep);
    for(const text of ["点击“创建客户端（Create Client）”，下载 JSON 配置文件。","回到此卡片导入文件，再点击“前往 Google 授权”。"]){const step=document.createElement("li");step.textContent=text;instructions.append(step);}
    accountNote.textContent="个人模式仅供创建客户端的 Google 账号使用，请使用同一账号完成授权。";
    const manual=document.createElement("details"),manualLabel=document.createElement("summary"),manualSteps=document.createElement("ol");
    manualLabel.textContent="手动配置（备用）";
    for(const text of ["在 Google Cloud 控制台选择或创建项目，并启用 Gmail API。","在 Google Auth Platform 完成授权同意配置；若应用处于外部测试模式，将自己的邮箱加入测试用户。","在“客户端”中创建 OAuth 客户端，应用类型选择“桌面应用（Desktop app）”，然后下载 JSON 文件。","回到此卡片导入文件，再点击“前往 Google 授权”。"]){const step=document.createElement("li");step.textContent=text;manualSteps.append(step);}
    manual.append(manualLabel,manualSteps,externalLink("查看手动配置说明 ↗","https://developers.google.com/workspace/guides/create-credentials#desktop-app"));
    help.append(instructions,accountNote,externalLink("Google 个人模式说明 ↗","https://developers.google.com/workspace/guides/workspace-cli#personal-mode"),manual);
    importActions.append(importButton,helpToggle);fields.append(intro,input,importActions,help,explanation);
    card.el.insertBefore(fields,card.link.parentElement);card.applicationFields=fields;card.applicationInput=input;card.importButton=importButton;card.applicationHelp=help;card.helpToggle=helpToggle;
    const permissions=document.createElement("details"),permissionLabel=document.createElement("summary"),permissionText=document.createElement("p");
    permissions.className="gmail-permissions interaction-workspace-status";permissionLabel.textContent="权限与使用说明";
    permissionText.textContent="仅申请账号身份与 Gmail 只读权限，用于搜索及读取邮件和会话正文，不下载附件，不发送邮件，也不修改邮件已读状态。新邮件通知仅接收收件箱（INBOX）来信，与邮件工具可独立开关。";
    permissions.append(permissionLabel,permissionText);card.el.append(permissions);card.permissions=permissions;
    input.addEventListener("change",async()=>{
      const file=input.files?.[0],generation=scope.generation();input.value="";
      if(!file)return;
      if(file.size>32768){scope.setError(card.op.operation_id,"配置文件过大，请选择 Google 下载的客户端 JSON 文件。");scope.end(card.op.operation_id);return;}
      try {const raw=JSON.parse(await file.text());if(!scope.current(generation))return;await control(card,"native-application",{client_json:raw});}catch{if(scope.current(generation)){scope.setError(card.op.operation_id,"无法读取配置文件，请选择 Google 下载的客户端 JSON 文件。");scope.end(card.op.operation_id);}}
    });
    const stop=document.createElement("button");stop.type="button";stop.className="text-button";stop.textContent="停止本地使用";
    stop.addEventListener("click",async()=>{if(await runtime.confirmAction({title:"停止在 TeamX 中使用 Gmail？",message:"将停止当前账号的本地访问。Google 端的授权不会因此撤销，可在 Google 账号设置中管理。",confirmLabel:"停止使用"}))await control(card,"native-stop");});
    card.link.parentElement.append(stop);card.stop=stop;
    stop.classList.add("danger-text");
    const management=document.createElement("details"),managementLabel=document.createElement("summary");management.className="connection-manage interaction-workspace-action";managementLabel.textContent="管理…";management.append(managementLabel);management.hidden=true;card.el.insertBefore(management,card.link.parentElement);card.management=management;
    card.clearSensitive=()=>{input.value="";};
    return card;
  }
  return [["gmail","connect","gmail_authorization",create],...createGmailLabelCards(context)];
}
