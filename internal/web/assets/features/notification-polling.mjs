import {createSelectedPollingPresentation} from "../platform-contributions.mjs";
// Fixed enabled/interval settings contributed by the selected source. Native
// defaults and strict validation remain with that source, not this coordinator.
export function createPollingNotifications({env,runtime,workspaceUI,notificationsUI,roomsUI,settingsUI,onboardingUI}) {
 const {document,request}=env,{state,$}=runtime;
 let form=null,scope=null;
 const metadata=item=>{ const forms=state.platformGuidance?.find(p=>p.provider===item?.provider && p.allowed)?.notification_settings; return forms?.length===1 ? forms[0] : undefined; };
 function dispose(){
  // Return the shared member preference before removing this temporary form.
  const attention=scope?.controls?.attentionSlot?.firstChild;
  if(attention)$("notification-body-attention").append(attention);
  scope?.readController?.abort();scope?.presentation?.dispose?.();form?.remove();form=null;scope=null;
 }
 function current(s){return s===scope && s.platformVersion===notificationsUI.notificationPlatforms(s.ws).find(p=>p.id===s.item.id)?.version && s.room===JSON.stringify(s.ws.room) && s.ws===workspaceUI.workspaceView && state.catalog?.service_epoch===s.epoch && s.ws.notificationScope===s.key && s.ws.notificationChannel==="polling" && $("notification-detail").open;}
 function render(item,target,view){
  const meta=metadata(item),ws=workspaceUI.workspaceView;
  if(!meta || ws?.notificationChannel!=="polling" || !$("notification-detail").open){dispose();return;}
  const key=notificationsUI.notificationScopeKey(target,item.id);
  const optIn=!view?.subscription_id && onboardingUI.targetRoom(ws.room)?.assistant_group;
  if(scope?.key!==key || scope.ws!==ws || scope.epoch!==state.catalog.service_epoch || scope.platformVersion!==item.version || scope.room!==JSON.stringify(ws.room)){
   dispose();scope={ws,key,readController:new AbortController(),epoch:state.catalog.service_epoch,platformVersion:item.version,room:JSON.stringify(ws.room),item:structuredClone(item),target:structuredClone(target),view,meta};const s=scope;
   form=document.createElement("form");form.id="notification-polling";form.className="notification-polling-form notification-settings";
   const channel=document.createElement("details"),heading=document.createElement("summary"),disclosure=document.createElement("span"),body=document.createElement("div"),attentionSlot=document.createElement("div");
   const title=document.createElement("span"),enabledLabel=document.createElement("label"),enabled=document.createElement("input"),intervalLabel=document.createElement("label"),interval=document.createElement("input"),save=document.createElement("button"),sync=document.createElement("button"),feedback=document.createElement("p"),status=document.createElement("span");
   enabled.type="checkbox";enabled.id="notification-polling-enabled";enabledLabel.className="workspace-check";enabledLabel.append(enabled);
   interval.className="field-control";interval.type="number";interval.min=meta.min_interval;interval.max=meta.max_interval;interval.id="notification-polling-interval";interval.required=true;intervalLabel.textContent="检查间隔（秒）";intervalLabel.htmlFor=interval.id;
   const intervalRow=document.createElement("div");intervalRow.append(intervalLabel,interval);
   const cfg=view?.config || meta.config;enabled.checked=!optIn && !!cfg.enabled;interval.value=String(cfg.interval_seconds);
   channel.id="notification-polling-channel";channel.className="notification-channel";channel.open=enabled.checked;heading.className="notification-settings-heading";disclosure.className="notification-channel-disclosure";title.id="notification-polling-title";title.className="notification-channel-title";body.className="notification-channel-body";body.setAttribute("aria-labelledby",title.id);attentionSlot.id="notification-polling-attention-slot";
   save.className="primary";save.type="submit";save.id="notification-polling-save";save.textContent="保存设置";sync.className="text-button";sync.type="button";sync.id="notification-polling-sync";sync.textContent="立即同步";sync.disabled=!view?.subscription_id || !view.config.enabled;
   feedback.setAttribute("role","status");feedback.className="quiet";
   status.id="notification-polling-state";status.className="quiet";status.setAttribute("role","status");
   s.controls={enabled,interval,save,sync,feedback,status,attentionSlot};
   const edited=()=>{s.dirty=true;if(current(s))render(item,target,s.view);};enabled.addEventListener("change",edited);interval.addEventListener("input",edited);
   const actions=document.createElement("div");actions.className="notification-settings-actions form-actions";actions.append(save,feedback);
   s.presentation=createSelectedPollingPresentation(item.provider,{document,settingsUI,config:cfg,view,edited,current:()=>current(s),platformVersion:s.platformVersion,loadAccountQuery:async operation=>{
    if(!current(s) || !/^[a-z][a-z0-9-]*$/.test(operation))throw Error("设置作用域已变化，请重新打开。");
    const result=await request(`/v1/platform/${s.item.provider}/${operation}`,{service_epoch:s.epoch,caller:{kind:"human",id:s.ws.operator},...JSON.parse(s.room),platform_id:s.item.id,platform_version:s.platformVersion,target:structuredClone(s.target)},undefined,35000,s.readController.signal);
    if(!current(s))throw Error("设置作用域已变化，请重新打开。");
    if(result.platform_id!==s.item.id || result.platform_version!==s.platformVersion)throw Error("账号版本已变化，请重新打开设置。");
    return result;
   }});
   title.textContent=s.presentation?.label || meta.label;enabled.setAttribute("aria-label",`启用${title.textContent}`);disclosure.append(title,status);heading.append(enabledLabel,disclosure);channel.append(heading,body);if(s.presentation)body.append(s.presentation.element);if(s.presentation?.filterElement)body.append(s.presentation.filterElement);
   const advanced=document.createElement("details"),advancedLabel=document.createElement("summary"),rows=document.createElement("div"),diagnostics=document.createElement("details"),diagnosticsLabel=document.createElement("summary");
   advanced.id="notification-polling-advanced";advanced.className="notification-advanced";advancedLabel.textContent="高级设置";rows.className="notification-settings-row";
   if(s.presentation?.advanced)rows.append(s.presentation.advanced);rows.append(intervalRow);advanced.append(advancedLabel,rows);if(s.presentation?.help)advanced.append(s.presentation.help);
   diagnostics.id="notification-polling-diagnostics";diagnostics.className="gitlab-events-records";diagnosticsLabel.textContent="同步与诊断";diagnostics.append(diagnosticsLabel,sync);if(s.presentation?.diagnostics)diagnostics.append(s.presentation.diagnostics);
   form.append(channel);if(s.presentation?.attention)form.append(s.presentation.attention);form.append(attentionSlot,advanced,actions,diagnostics);$("notification-polling-settings").append(form);s.presentation?.mount?.();
   form.addEventListener("submit",event=>{event.preventDefault();if(save.disabled || form.reportValidity?.()===false)return;try{void change(s,"configure",{...structuredClone(s.view?.config || s.meta.config),platform_id:item.id,target:structuredClone(target),enabled:enabled.checked,interval_seconds:Number(interval.value),...s.presentation?.config()},feedback);}catch(error){feedback.textContent=error.message || "请核对接收起点。";}});
   sync.addEventListener("click",()=>void change(s,"sync",null,feedback));
  }
  if(scope && !scope.dirty){scope.view=view;const cfg=view?.config || meta.config;scope.controls.enabled.checked=!optIn && !!cfg.enabled;scope.controls.interval.value=String(cfg.interval_seconds);}
  scope.presentation?.update(view,{dirty:!!scope.dirty});
  scope.controls.status.textContent=[view?.status==="paused" ? "账号需要核验" : "",view?.pending ? `待投递 ${view.pending}` : "",view?.delivery_error_code ? "投递需要处理" : ""].filter(Boolean).join(" · ");
  scope.controls.status.hidden=!scope.controls.status.textContent;
  const conflict=scope.dirty && (scope.view?.subscription_id!==view?.subscription_id || scope.view?.subscription_version!==view?.subscription_version);
  if(conflict)scope.controls.feedback.textContent="设置已变化，请关闭后重新打开并核对。";
  const busy=conflict || notificationsUI.notificationWritePending(ws,key) || !ws.notificationsConnected || roomsUI.managementBusy();
  for(const control of form.querySelectorAll("input,button"))control.disabled=busy || control.dataset?.fixed==="true" || control.dataset?.unavailable==="true";
  scope.presentation?.setDisabled?.(busy);
  scope.controls.save.disabled=busy || optIn && !scope.controls.enabled.checked || !!view?.subscription_id && !scope.dirty;
  scope.controls.sync.disabled=busy || !view?.subscription_id || !view.config.enabled;
 }
 async function change(s,action,config,feedback){
  if(!current(s) || notificationsUI.notificationWritePending(s.ws,s.key) || (action==="sync" ? s.controls.sync.disabled : s.controls.save.disabled))return;
  notificationsUI.beginNotificationWrite(s.ws,s.key);
  s.presentation?.setDisabled?.(true);
  if(feedback)feedback.textContent="正在保存…";
  for(const control of form?.querySelectorAll("input,button") || [])control.disabled=true;
  notificationsUI.renderNotificationPlatforms();
  s.dirty=true;
  const body={service_epoch:s.epoch,caller:{kind:"human",id:s.ws.operator},...s.ws.room,provider:s.item.provider,channel:s.meta.channel,subscription_id:s.view?.subscription_id || "",subscription_version:s.view?.subscription_version || 0,...(config ? {config} : {target:s.target})};
  try{
   await request(`/v1/platform/notifications/${action}`,body,undefined,50000);
   if(current(s)) {s.ws.notificationWrites?.delete(s.key);dispose();await runtime.observe("notifications");notificationsUI.renderNotificationSource();}
  }catch(error){
   // Lost responses are reconciled by observation. Never replay this write.
   if(current(s) && feedback)feedback.textContent=error.message || "保存结果未确认，请刷新设置后核对。";
  }finally{
   s.ws.notificationWrites?.delete(s.key);
   if(current(s))notificationsUI.renderNotificationSource();
  }
 }
 async function toggle(ws,item,target,view,enabled){
  // Row switches use their frozen observation even when the detail is closed.
  const meta=metadata(item);if(!meta || !view)return;
  const epoch=state.catalog.service_epoch,key=notificationsUI.notificationScopeKey(target,item.id);
  if(notificationsUI.notificationWritePending(ws,key))return;
  notificationsUI.beginNotificationWrite(ws,key);
  try{await request("/v1/platform/notifications/configure",{service_epoch:epoch,caller:{kind:"human",id:ws.operator},...ws.room,provider:item.provider,channel:meta.channel,subscription_id:view.subscription_id,subscription_version:view.subscription_version,config:{...structuredClone(view.config),enabled}},undefined,50000);}
  catch(error){if(ws===workspaceUI.workspaceView && epoch===state.catalog?.service_epoch)ws.notificationToggleError={key,message:error.message || "保存结果未确认，请刷新核对。"};}
  finally{ws.notificationWrites?.delete(key);if(ws===workspaceUI.workspaceView && epoch===state.catalog?.service_epoch)await runtime.observe("notifications");}
 }
 return {metadata,render,dispose,toggle,attentionSlot:()=>scope?.controls.attentionSlot};
}
