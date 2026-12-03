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
    } catch(error) {if(scope.current(generation))scope.setError(id,error.code==="conflict" ? "进度已变化，请读取原操作后继续。" : "操作结果待核对，请刷新进度；不会自动重发应用配置或授权。");}
    finally {if(scope.current(generation)){scope.end(id);void actions.reconcile();}}
  }
  const spec={label:"Gmail 连接",platform:"Gmail",applicationStage:"配置 Google 应用",authorizationStage:"授权 Gmail 账号",settings:()=>actions.openSettings(),authorize:card=>control(card,"native-authorize"),result:op=>connectionResult({...op,account_id:op.native_view?.email || ""},"Gmail "),presentation(card,op,{terminal}){
    const ready=op.native_view?.application_ready;
    card.heading.textContent="连接 Gmail";
    card.settings.hidden=false;
    card.link.textContent=terminal ? "重新授权 Gmail ↗" : "授权并连接 Gmail ↗";
    card.link.hidden=!ready || !active(op) || !!op.native_view?.next_operation_id;card.link.href="#";card.link.setAttribute("aria-disabled",scope.busy(op.operation_id) ? "true" : "false");
    card.qr.hidden=true;card.applicationLink.hidden=true;
    card.applicationFields.hidden=ready || !active(op);
    card.applicationInput.disabled=scope.busy(op.operation_id);
    card.account.hidden=!op.native_view?.email;card.account.textContent=op.native_view?.email ? `已核验邮箱：${op.native_view.email}` : "";
    const errors={authorization_failed:"授权未完成，请核对所选账号和 Gmail 只读权限后重试。",member_notifications_incomplete:"账号与工具已就绪，通知尚未完成配置；请助理核对当前成员通知设置。",member_tool_incomplete:"账号已连接，成员工具尚未启用；请助理核对当前成员工具设置。",identity_mismatch:"所选 Google 账号与指定账号不一致，请核对后重试。",invalid_identity:"Google 身份核验失败，请重新授权。",permission_denied:"未取得所需 Gmail 只读权限，请重新授权。",reauthorization_required:"账号授权已失效，请重新授权。",service_restarted:"服务已重启，原临时授权已结束；可重新点击授权。"};
    card.hint.textContent=errors[op.error_code] || (ready ? "点击前往 Google 选择账号并授权，完成后返回此会话。" : "首次需配置 Google Desktop 应用。应用配置一次后，日常使用直接点击 Google 授权。") ;
    if(terminal && op.native_view)card.hint.textContent=`工具：${op.native_view.tool_status==="enabled" ? "已开启" : "未开启"}；通知：${op.native_view.notifications==="enabled" ? "已开启" : "未开启"}。`+card.hint.textContent;
    card.hint.textContent+=" 当前支持搜索、邮件和会话正文读取；附件不会下载；INBOX 新邮件通知与工具可独立开关，不会标记邮件已读。";
    card.stop.hidden=!op.native_view?.email || !terminal || op.native_view?.tool_status==="unavailable";card.stop.disabled=scope.busy(op.operation_id);
  }};
  spec.update=(card,op)=>updateConnectionCard({scope,spec},card,op);
  function create(op) {
    const card=createConnectionCard({...context,spec},op);
    card.el.classList.add("gmail-connect");card.link.parentElement.classList.add("interaction-workspace-action");
    const fields=document.createElement("div"),label=document.createElement("label"),input=document.createElement("input"),explanation=document.createElement("p");
    fields.className="gmail-application";explanation.className="quiet";explanation.textContent="一次性应用配置：选择 Google Console 下载的 Desktop client JSON。文件仅提交到本机 TeamX，不发送给助理。";
    input.type="file";input.accept="application/json,.json";label.textContent="配置 Google 应用";label.append(input);fields.append(label,explanation);
    card.el.insertBefore(fields,card.link.parentElement);card.applicationFields=fields;card.applicationInput=input;
    input.addEventListener("change",async()=>{
      const file=input.files?.[0],generation=scope.generation();input.value="";
      if(!file)return;
      if(file.size>32768){scope.setError(card.op.operation_id,"应用文件过大，请选择 Google Desktop client JSON。");scope.end(card.op.operation_id);return;}
      try {const raw=JSON.parse(await file.text());if(!scope.current(generation))return;await control(card,"native-application",{client_json:raw});}catch{if(scope.current(generation)){scope.setError(card.op.operation_id,"无法读取应用文件，请选择 Google Desktop client JSON。");scope.end(card.op.operation_id);}}
    });
    const stop=document.createElement("button");stop.type="button";stop.className="text-button";stop.textContent="停止本地使用";
    stop.addEventListener("click",async()=>{if(await runtime.confirmAction({title:"停止在 TeamX 中使用 Gmail？",message:"将停止当前账号的本地访问。Google 端的授权不会因此撤销，可在 Google 账号设置中管理。",confirmLabel:"停止使用"}))await control(card,"native-stop");});
    card.link.parentElement.append(stop);card.stop=stop;
    card.clearSensitive=()=>{input.value="";};
    return card;
  }
  return [["gmail","connect","gmail_authorization",create]];
}
