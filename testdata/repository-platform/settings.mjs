// Test-only fixed capability, statically included in the controlled resource
// fixture. Native state and HTTP writes retain their production owners.
export function createRepositorySettings(context) {
 const {runtime,env,workspaceUI,connectionsUI,notificationsUI}=context,{state,$}=runtime;
 const provider="controlled-repo",channel="updates";
 let mounted=false,identity;
 const supports=item=>(item?.provider || item)===provider;
 const isSelected=()=>$("connection-provider").value===provider;
 const current=()=>workspaceUI.workspaceView;
 const connection={supports,isSelected,channel,
  option:()=>new env.Option("受控仓库",provider),separateNotifications:supports,onboardingHint:"仓库通知在成员平台中设置；",
  connectionOrigin:()=>"https://accounts.invalid",
  profileDraft:()=>({version:1,brand:"controlled",profile:$("controlled-repo-profile")?.value || "alice",executable:"/controlled/controlled-repo",cli_version:"1"}),
  renderForm(){if(mounted)$("controlled-repo-connection").hidden=!isSelected();},
  resetForm(item){if(mounted)$("controlled-repo-profile").value=supports(item) ? item.cli_profile.profile : "alice";},
  saveProfile(payload){payload.cli_profile=connection.profileDraft();return true;},
  backend:kind=>kind===provider ? {kind:provider,provider,suffix:"",bindingRequired:true,requireVerified:true,bindingLabel:"受控仓库连接",emptyConnections:"受控仓库",permissionHint:"核验当前账号仓库。",credentialLabel:b=>b.project} : null,
 };
 const notices={
  select(ws,id,target){const config=ws.allSubscriptions?.find(v=>v.provider===provider && v.platform_id===id && notificationsUI.sameNotificationTarget(v.config.target,target));ws.repositorySource={key:ws.notificationScope,view:config || {subscription_id:"",subscription_version:0,config:{enabled:true,platform_id:id,target,repository:"alice/repo",object_types:["issue"],interval_seconds:3,backfill_seconds:0}},draft:config?.config};notices.show();},
  accept(){},stop(){},attentionSlot:()=>$("controlled-repo-attention"),
  show(){if(!mounted)return;const ws=current(),show=ws?.notificationChannel===channel && ws.allPlatforms?.some(p=>p.id===ws.notificationPlatformID && supports(p));$("controlled-repo-notifications").hidden=!show;if(show)$("controlled-repo-status").textContent=ws.repositorySource?.view?.workspace?.status || "仓库通知";},
  async change(action,{view,enabled,target}={}){const ws=current(),epoch=state.catalog?.service_epoch,scope=ws.notificationScope,source=view || ws.repositorySource.view;const next=await env.request(`/v1/platform/notifications/${action}`,{service_epoch:epoch,...ws.room,caller:{kind:"human",id:ws.operator},provider,channel,subscription_id:source.subscription_id,subscription_version:source.subscription_version,config:{...source.config,enabled:enabled ?? true,target:target || source.config.target}});if(current()===ws && state.catalog?.service_epoch===epoch && ws.notificationScope===scope){ws.repositorySource.view=next;notices.show();}return next;},
 };
 function dispose(){if(!mounted)return;$("controlled-repo-connection").remove();$("controlled-repo-notifications").remove();mounted=false;}
 return {connection,get notifications(){return mounted ? notices : null;},reconcile(selected,scope){if(identity!==scope)dispose();identity=scope;if(!selected){dispose();return;}if(mounted)return;
  $("platform-connection-settings").insertAdjacentHTML("beforeend",'<div id="controlled-repo-connection" hidden><label for="controlled-repo-profile">仓库账号</label><input id="controlled-repo-profile" value="alice"></div>');
  $("platform-notification-settings").insertAdjacentHTML("beforeend",'<section id="controlled-repo-notifications" hidden><div id="controlled-repo-attention"></div><p id="controlled-repo-status"></p><button id="controlled-repo-save" type="button">保存仓库通知</button></section>');mounted=true;$("controlled-repo-save").addEventListener("click",()=>notices.change("configure"));
 }};
}
