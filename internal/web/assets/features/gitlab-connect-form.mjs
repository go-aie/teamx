import {createGitLabApplicationForm,ensureGitLabApplication} from "./gitlab-application-form.mjs";

// A card owns only live controls and nonsecret application references. Connection
// identity, authorization and completion remain owned by the durable operation.
export function createGitLabConnectForm({env,runtime,actions,scope,authorization,card,renderCard}) {
  const {document,window,request}=env,{state}=runtime,prefix=`gitlab-${card.op.operation_id}`;
  const panel=document.createElement("div");panel.className="gitlab-connect-form";
  const instance=document.createElement("label"),caption=document.createElement("span"),origin=document.createElement("input"),confirm=document.createElement("button");
  origin.id=`${prefix}-origin`;
  caption.textContent="GitLab 实例地址";origin.type="url";origin.className="field-control";origin.placeholder="https://gitlab.example.com";origin.maxLength=4096;origin.setAttribute("aria-label",caption.textContent);instance.append(caption,origin);
  confirm.id=`${prefix}-confirm-instance`;confirm.type="button";confirm.className="primary";confirm.textContent="确认实例";
  const instanceSummary=document.createElement("div"),instanceAddress=document.createElement("span"),editInstance=document.createElement("button");
  instanceSummary.className="gitlab-instance-summary";editInstance.id=`${prefix}-edit-instance`;editInstance.type="button";editInstance.className="text-button button-compact";editInstance.setAttribute("aria-controls",origin.id);instanceSummary.append(instanceAddress,editInstance);
  const choiceLabel=document.createElement("label"),choice=document.createElement("select");choiceLabel.textContent="选择 GitLab 应用";choice.className="field-control";choice.setAttribute("aria-label","选择 GitLab 应用");choiceLabel.append(choice);choiceLabel.hidden=true;
  const application=document.createElement("section");application.className="gitlab-setup";
  const fields=createGitLabApplicationForm({env,root:application,prefix});fields["scope-write-repository"].checked=false;fields.import.textContent="授权并连接";fields.import.className="primary";
  const retry=document.createElement("button");retry.type="button";retry.className="text-button";retry.textContent="重新检查应用";retry.hidden=true;
  panel.append(instanceSummary,instance,choiceLabel,application,retry);
  const actionRow=card.link.parentElement;
  actionRow.insertBefore(confirm,card.link);actionRow.insertBefore(fields.import,card.link);
  let observedOrigin,prepared=null,loadKey="",reading=false,disposed=false,editingOrigin=false,editVersion=0,importID="",message="";
  const active=()=>!disposed && !scope.observationFailed() && card.op.target_available && ["waiting","running"].includes(card.op.status) && !!card.op.setup;
  const scopes=()=>["api",...(fields["scope-write-repository"].checked ? ["write_repository"] : [])];
  const draftOrigin=()=>origin.value.trim().replace(/\/$/,"");
  const changed=()=>draftOrigin()!==(card.op.origin || "");
  const key=()=>JSON.stringify([card.op.origin,choice.value,scopes()]);
  const payload=()=>({service_epoch:state.catalog.service_epoch,caller:{kind:"human",id:state.operator},origin:card.op.origin,scopes:scopes(),...(choice.value ? {application_id:choice.value} : {})});
  function current(ref,version) {return active() && authorization.isCurrent(ref) && version===editVersion && card.op.origin===ref.origin;}
  function clearSensitive(){fields["client-secret"].value="";}
  function update(){if(!disposed)renderCard();}
  function errorText(error) {return error.code==="application_input" ? error.message : error.code==="request" ? "请核对 HTTPS 实例地址、应用凭据和回调地址。" : error.code==="conflict" ? "配置或连接进度已变化，请核对最新状态后继续。" : "结果暂未确认，请重新检查原操作后继续。";}
  function render() {
    panel.hidden=!active();
    confirm.hidden=fields.import.hidden=!active();
    if(!active()){clearSensitive();return;}
    if(observedOrigin!==(card.op.origin || "")) {
      observedOrigin=card.op.origin || "";origin.value=observedOrigin;prepared=null;loadKey="";importID="";choice.value="";message="";editVersion++;reading=false;clearSensitive();
      editingOrigin=!observedOrigin;
    }
    const managed=card.op.setup.managed_application===true,busy=scope.busy(card.op.operation_id),dirty=changed(),ready=prepared?.status==="ready";
    origin.readOnly=managed;origin.disabled=busy;instance.hidden=!editingOrigin || managed;
    instanceSummary.hidden=!observedOrigin;
    try{instanceAddress.textContent=`实例：${new URL(observedOrigin).host}`;}catch{instanceAddress.textContent=observedOrigin;}
    editInstance.hidden=managed;editInstance.disabled=busy;editInstance.textContent=editingOrigin ? "取消修改" : "修改";editInstance.setAttribute("aria-label",editingOrigin ? "取消修改实例" : "修改实例");editInstance.setAttribute("aria-expanded",String(editingOrigin));
    confirm.hidden=managed || !editingOrigin;confirm.disabled=busy || !draftOrigin();
    application.hidden=!observedOrigin || dirty || editingOrigin;
    fields.import.hidden=application.hidden;
    if(dirty)clearSensitive();
    const configuring=!!prepared && !managed && !["ready","application_selection_required","application_incompatible"].includes(prepared.status);
    fields["setup-heading"].hidden=!configuring;fields["client-fields"].hidden=!configuring;fields.scopes.hidden=!configuring;
    fields["redirect-uri"].parentElement.parentElement.hidden=!configuring;
    fields["initial-hint"].textContent=reading ? "正在检查应用…" : managed ? ready ? "使用管理员配置的应用，授权本人的账号即可。" : "此实例暂未配置可用应用，请联系管理员。" : ready ? "已有可用应用，授权账号即可连接。" : prepared?.status==="application_selection_required" ? "请选择一个应用，然后授权账号。" : prepared?.status==="application_incompatible" ? "已有应用的回调或权限不匹配，请在平台设置中修正后重新检查。" : "创建应用时勾选 Confidential，并开通下方所选权限。创建后将 ID 和 Secret 填入此处。";
    fields["initial-hint"].hidden=false;
    for(const name of ["client-id","client-secret","scope-write-repository"])fields[name].disabled=busy || reading;
    fields.import.disabled=busy || reading || !prepared || ["application_selection_required","application_incompatible"].includes(prepared.status) || managed && !ready;
    fields["setup-feedback"].textContent=message;fields["setup-feedback"].hidden=!message;
    fields["setup-actions"].hidden=!message;
    choiceLabel.hidden=application.hidden || prepared?.status!=="application_selection_required";choice.disabled=busy || reading;
    retry.hidden=!message && prepared?.status!=="application_incompatible";retry.disabled=busy || reading;
    if(!dirty && observedOrigin && !busy && key()!==loadKey)void load();
  }
  async function load() {
    if(!active() || changed() || !card.op.origin)return;
    const ref=authorization.context(card.op),version=editVersion,source=payload(),lookup=key();loadKey=lookup;reading=true;message="";update();
    try {
      const result=await request("/v1/platforms/gitlab/prepare",source,undefined,50000);
      if(!current(ref,version) || lookup!==key())return;
      prepared=result;fields["redirect-uri"].value=result.redirect_uri || "";
      const link=fields["applications-link"];link.removeAttribute("href");
      try{const target=new URL(result.applications_url);if(target.protocol==="https:" && target.origin===new URL(ref.origin).origin && target.pathname==="/-/user_settings/applications")link.href=target.href;}catch{}
      link.hidden=!link.getAttribute("href");
      if(!fields["client-id"].value)fields["client-id"].value=result.client_id || "";
      if(result.status==="application_selection_required") {
        const placeholder=document.createElement("option");placeholder.value="";placeholder.textContent="选择兼容应用";
        choice.replaceChildren(placeholder,...(result.applications || []).filter(app=>app.callback_compatible && !app.missing_scopes?.length).map(app=>{const option=document.createElement("option");option.value=app.application_id;option.textContent=`Application ID · ${app.client_id}`;return option;}));
      }
    }catch(error){if(current(ref,version)){prepared=null;message=errorText(error);}}
    finally{if(current(ref,version) && lookup===key()){reading=false;update();}}
  }
  async function confirmInstance() {
    if(!active() || card.op.setup.managed_application || scope.busy(card.op.operation_id) || !draftOrigin())return;
    const ref=authorization.context(card.op),version=editVersion,identity=actions.identity(card.op),value=origin.value.trim();scope.begin(ref.operation_id);
    try {
      const receipt=await request("/v1/platforms/interactions/configure",{...identity,version:ref.version,origin:value},undefined,5000);
      if(current(ref,version)){editingOrigin=false;actions.accept(receipt);}
    }catch(error){if(current(ref,version)){message=errorText(error);scope.setError(ref.operation_id,message);}}
    finally{if(authorization.isCurrent(ref)){scope.end(ref.operation_id);void actions.reconcile();}}
  }
  async function submit() {
    if(!active() || changed() || reading || !prepared || fields.import.disabled || scope.busy(card.op.operation_id))return;
    const ref=authorization.context(card.op),version=editVersion,source=payload(),clientID=fields["client-id"].value.trim(),secret=fields["client-secret"].value;clearSensitive();
    let popup;try{popup=window.open?.("about:blank","_blank") || null;if(popup)popup.opener=null;}catch{popup=null;}
    scope.begin(ref.operation_id);message="";
    let candidate;
    try {
      candidate=await ensureGitLabApplication({request,payload:source,prepared,clientID,secret,replacing:importID || prepared.client_import_id});
      if(!current(ref,version)){popup?.close();return;}
      if(!["ready","owner_verification_required"].includes(candidate.status))throw Error("application not ready");
      importID=candidate.client_import_id || "";prepared=candidate;
    }catch(error){popup?.close();if(current(ref,version))message=errorText(error);candidate=null;}
    finally{if(authorization.isCurrent(ref))scope.end(ref.operation_id);}
    if(candidate && current(ref,version))await authorization.authorize(ref,candidate.client_import_id ? {client_import_id:candidate.client_import_id} : {application_id:candidate.application_id},popup);
    update();
  }
  origin.addEventListener("input",render);
  editInstance.addEventListener("click",()=>{if(scope.busy(card.op.operation_id))return;if(editingOrigin)origin.value=observedOrigin;editingOrigin=!editingOrigin;update();if(editingOrigin)origin.focus();});
  origin.addEventListener("keydown",event=>{if(event.key==="Enter" && !event.isComposing){event.preventDefault();void confirmInstance();}});
  confirm.addEventListener("click",confirmInstance);choice.addEventListener("change",()=>{clearSensitive();editVersion++;void load();});retry.addEventListener("click",load);
  fields["scope-write-repository"].addEventListener("change",()=>{clearSensitive();editVersion++;void load();});fields.import.addEventListener("click",submit);
  fields["client-secret"].addEventListener("keydown",event=>{if(event.key==="Enter" && !event.isComposing){event.preventDefault();void submit();}});
  return {element:panel,render,clearSensitive,dispose(){disposed=true;editVersion++;clearSensitive();panel.remove();}};
}
