import {randomUUID} from "../random-id.mjs";
import {pageSpaceID} from "../space-context.mjs";

// Settings hosts the existing interaction card. Its native operation remains
// the sole owner of OAuth, credentials, member intent and recovery.
export function createGmailSettings({env,runtime,interactionsUI,connectionsUI,onboardingUI}) {
  const {document,request}=env,{$,state}=runtime;
  let element=null,identity,releaseForm=null,releaseHost=null,generation=0,selected=null,pending=null,loaded=false,failed=false,operation=null,starting=false,confirmed="";
  let summary,controls,member,onlyAccount,start,feedback,host,accountRow,accountLabel,hostedCard;
  const key=()=>`teamx.native-connection:${JSON.stringify([pageSpaceID,state.installationID,state.operator,state.info?.room_id,state.info?.room_instance,"gmail"])}`;
  function targetRoom(){
    const room=onboardingUI.targetRoom(onboardingUI.onboarding.fixed || state.info);
    if(room && room.room_id===state.info?.room_id && room.room_instance===state.info.room_instance)return room;
  }
  function reset(){generation++;if(hostedCard && hostedCard.management?.parentElement===accountRow)hostedCard.el.append(hostedCard.management);hostedCard=null;releaseHost?.();releaseHost=null;if(element && !element.hidden){element.hidden=true;$("connection-name").readOnly=false;}}
  function dispose(){reset();releaseForm?.();releaseForm=null;element?.remove();element=null;}
  function update(){
    if(selected)selected=connectionsUI.platforms.items.find(item=>item.id===selected.id) || selected;
    const editing=!!selected,working=starting || !!pending || !!operation && !["completed","cancelled","expired","failed"].includes(operation.status);
    controls.hidden=!!operation;
    summary.hidden=!editing && !!operation && !failed;
    accountRow.hidden=summary.hidden;accountLabel.hidden=!editing;
    if(!state.info && !editing)summary.textContent="请先打开要使用 Gmail 的会话，再回到此处连接。";
    else if(!loaded)summary.textContent="正在读取 Gmail 连接进度…";
    else if(failed)summary.textContent="连接进度暂时无法读取，请重试核对原操作。";
    else if(!selected && !onlyAccount.checked && targetRoom()?.assistant_group)summary.textContent="连接后只启用所选成员的邮件工具，通知保持不变。";
    else summary.textContent=selected ? `${selected.authorization_status==="active" ? "已连接" : selected.authorization_status==="logged_out" ? "已停止本地使用" : "需要重新授权"} · ${selected.validation?.username || selected.name}` : "连接 Gmail 后，可在成员平台中分别开启邮件工具和新邮件通知。";
    const fixed=onboardingUI.onboarding.fixed;
    const unavailable=fixed?.membership_id && (!targetRoom() || member.value!==fixed.membership_id || !state.members.some(m=>m.membership_id===member.value && m.agent_id===fixed.agent_id));
    start.disabled=starting || !loaded || !state.info || !member.value || !!unavailable || !onlyAccount.checked && !targetRoom();
    if(unavailable)summary.textContent="请重新打开原会话并核对接入成员。";
    onlyAccount.disabled=starting || !!pending;
    member.disabled=onlyAccount.disabled || !!fixed?.membership_id;
    start.textContent=starting ? "正在准备…" : failed ? "重新读取进度" : pending ? "恢复本次连接" : selected ? "管理此连接" : "开始连接 Gmail";
    $("connection-name").readOnly=working;
    if(editing){
      $("connection-actions").hidden=false;$("connection-save").hidden=false;$("connection-save").textContent="保存更改";
      $("connection-save").disabled=working || failed || !$("connection-name").value.trim() || !connectionsUI.connectionDirty();
      $("connection-delete").disabled=working || failed || !!selected.references?.length;
      $("connection-delete").title=selected.references?.length ? "请先在相关会话中移除此连接的使用设置。" : "";
    }
  }
  async function read(){
    const version=generation;
    await interactionsUI.refreshPlatformInteractions();
    if(version!==generation || element.hidden)return;
    loaded=true;update();
  }
  function changed(op,unavailable,card){
    if(hostedCard && hostedCard!==card && hostedCard.management?.parentElement===accountRow)hostedCard.el.append(hostedCard.management);
    hostedCard=card;
    if(selected && card?.management && card.management.parentElement!==accountRow)accountRow.append(card.management);
    operation=op;failed=unavailable;
    if(op){pending=null;try{runtime.storage?.removeItem(key());}catch{}if(!selected)$("connection-name").value=op.name;}
    update();
    if(op?.status==="completed" && confirmed!==`${op.operation_id}:${op.version}`){confirmed=`${op.operation_id}:${op.version}`;void connectionsUI.loadPlatforms();}
  }
  async function begin(){
    update();if(start.disabled)return;
    if(failed){await read();return;}
    const target=state.members.find(m=>m.membership_id===member.value);
    if(!target || !state.info)return;
    if(!pending){
      const name=selected?.name || $("connection-name").value.trim() || "Gmail";
      pending={...state.info,caller:{kind:"human",id:state.operator},agent_id:target.agent_id,membership_id:target.membership_id,operation_id:randomUUID().replaceAll("-",""),input:{provider:"gmail",name,only_platform:onlyAccount.checked,...(selected ? {platform_id:selected.id,platform_version:selected.version} : {})}};
      try{runtime.storage?.setItem(key(),JSON.stringify(pending));}catch{}
    }
    const version=generation;starting=true;feedback.textContent="";update();
    try{
      if(pending.room_id!==state.info.room_id || pending.room_instance!==state.info.room_instance || pending.membership_id!==target.membership_id || pending.agent_id!==target.agent_id || pending.caller.id!==state.operator)throw Object.assign(Error(),{code:"identity"});
      pending={...pending,service_epoch:state.info.service_epoch};
      const receipt=await request("/v1/platforms/interactions/native-start",pending,undefined,10000);
      if(version!==generation)return;
      interactionsUI.acceptConnection(receipt);await read();
    }catch(error){if(version===generation)feedback.textContent=error.code==="identity" ? "会话、成员或连接版本已变化，请重新打开此连接核对。" : "接入结果待核对。可恢复本次连接，不会重复授权。";}
    finally{if(version===generation){starting=false;update();}}
  }
  function render(item){
    selected=item;operation=null;loaded=false;failed=false;starting=false;feedback.textContent="";
    element.classList.toggle("is-existing",!!item);
    try{pending=JSON.parse(runtime.storage?.getItem(key()) || "null");}catch{pending=null;}
    const members=state.members.filter(m=>!m.runner?.kind || m.runner.kind==="dsh");
    member.replaceChildren(...members.map(m=>{const option=document.createElement("option");option.value=m.membership_id;option.textContent=m.name || m.agent_id;return option;}));
    member.value=pending?.membership_id || onboardingUI.onboarding.fixed?.membership_id || members[0]?.membership_id || "";
    member.parentElement.hidden=!!item || members.length<2;
    onlyAccount.parentElement.hidden=!!item;
    onlyAccount.checked=pending?.input.only_platform ?? !(onboardingUI.onboarding.fixed?.membership_id && targetRoom()?.assistant_group);
    if(!item && !$("connection-name").value.trim())$("connection-name").value="Gmail";
    $("connection-name").placeholder="Gmail";
    for(const id of ["connection-url-row","connection-notes","connection-actions","onboarding-options"])$(id).hidden=true;
    $("connection-url").required=false;
    $("connection-verify").hidden=true;
    element.hidden=false;update();
    releaseHost=interactionsUI.mountConnection("gmail",host,item?.id || "",changed);
    if(state.info)void read();else{loaded=true;update();}
  }
  return {reconcile(selectedProvider,scope){
    if(identity!==scope){dispose();identity=scope;}
    if(!selectedProvider){dispose();return;}
    if(element)return;
    element=document.createElement("section");element.className="gmail-settings connection-field-wide";element.hidden=true;
    accountRow=document.createElement("div");accountRow.className="connection-identity-row";
    const accountCopy=document.createElement("div");accountCopy.className="connection-identity-copy";
    accountLabel=document.createElement("p");accountLabel.className="connection-section-label";accountLabel.textContent="账号";
    summary=document.createElement("p");summary.className="connection-account";accountCopy.append(accountLabel,summary);accountRow.append(accountCopy);
    controls=document.createElement("div");controls.className="gmail-settings-controls";
    const memberLabel=document.createElement("label");memberLabel.textContent="接入成员";member=document.createElement("select");member.className="field-control";memberLabel.append(member);
    const onlyLabel=document.createElement("label");onlyLabel.className="workspace-check";onlyAccount=document.createElement("input");onlyAccount.type="checkbox";onlyAccount.checked=true;const onlyText=document.createElement("span");onlyText.textContent="仅连接账号（不启用成员工具或通知）";onlyLabel.append(onlyAccount,onlyText);
    start=document.createElement("button");start.type="button";start.className="primary";start.addEventListener("click",()=>void begin());member.addEventListener("change",update);onlyAccount.addEventListener("change",update);
    controls.append(memberLabel,onlyLabel,start);
    feedback=document.createElement("p");feedback.setAttribute("role","status");host=document.createElement("div");host.className="gmail-settings-card";
    element.append(accountRow,controls,feedback,host);$("connection-fields").insertBefore(element,$("connection-references"));
    releaseForm=connectionsUI.registerConnectionForm("gmail",{label:"Gmail",render,reset,refresh:update,submit:action=>{
      if(!selected)return action==="save" ? begin() : undefined;
      if(starting || pending || failed || !loaded || operation && !["completed","cancelled","expired","failed"].includes(operation.status))return;
      return ["save","delete"].includes(action) ? false : undefined;
    },detail:item=>`Gmail · ${item.validation?.username || item.name}`});
  }};
}
