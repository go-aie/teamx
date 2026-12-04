import {imageUploadStatus} from "./lark-capabilities.mjs";
import {createLarkConnection} from "./lark-connection.mjs";
import {createLarkNotifications} from "./lark-notifications.mjs";
import {larkConnectionHTML, larkNotificationsHTML} from "./lark-settings-dom.mjs";

export function createLarkSettings(context) {
  const {runtime, connectionsUI, settingsUI, workspaceUI} = context;
  const {$} = runtime;
  let connection=null, notifications=null, releaseTime=null, identity;
  const connectionAPI={imageUploadStatus,
 supports:item=>(item?.provider || item)==="lark",
 isSelected:()=>["feishu","lark"].includes($("connection-provider").value),
 provider:()=>"lark",
 options:()=>[new context.env.Option("飞书","feishu"),new context.env.Option("Lark","lark")],
 optionProvider:value=>value==="feishu" ? "lark" : value,
 optionValue:item=>item?.cli_profile?.brand || "feishu",
 namePlaceholder:()=>"我的飞书",
 label:item=>item?.cli_profile?.brand==="lark" ? "Lark" : "飞书",
 detail:item=>`${item?.cli_profile?.brand==="lark" ? "Lark" : "飞书"}${item.validation.username ? ` · ${item.validation.username}` : ""}`,
 saveError:()=>"连接未保存：请检查连接名称及自动检测的 CLI 配置。",
 acceptCapabilities:data=>{connectionsUI.platforms.managedProfileProgram=data.lark_managed_program===true;},
 resetName:()=>{const field=$("connection-name");if(!field.value.trim() || ["飞书","Lark"].includes(field.value))field.value=connectionAPI.isSelected() ? $("connection-provider").value==="lark" ? "Lark" : "飞书" : "";},
 pending:()=>connectionsUI.platforms.profilePending,
 active:()=>connectionsUI.platforms.profileStarting || connectionsUI.platforms.auth,
 busy:()=>!!(connectionsUI.platforms.auth || connectionsUI.platforms.profilePending || connectionsUI.platforms.detecting),
 setupIncomplete:()=>!!connectionsUI.platforms.profileSetupResult && connectionsUI.platforms.profileSetupResult.status!=="succeeded",
 profileChanged:item=>item?.provider==="lark" && JSON.stringify(connection?.larkProfileDraft())!==JSON.stringify(item.cli_profile),
 };
  for(const name of ["restoreAuthorization","readAuthorization","connectionOrigin","renderLarkAccount","detectLarkPlatform","cancelLarkAuth","beginLarkAuth","clearLarkConfirmation","larkAuthButton","clearLarkAuthView","resetLarkSetup","closeLarkControls","larkProfileDraft","connectionBrand","renderForm","resetForm","saveProfile"]) {
    connectionAPI[name]=(...args)=>connection?.[name](...args);
  }
  function dispose() {
    if(!connection)return;
    notifications.dispose();
    if(!$("connection-form").hidden && connectionsUI.connectionIsProfile())connectionsUI.showPlatformList();
    connection.dispose();releaseTime();
    if($("notification-attention").parentElement===$("lark-attention-slot"))$("notification-body-attention").append($("notification-attention"));
    const ws=workspaceUI.workspaceView;
    if(ws){
      ws.messagesRevision=(ws.messagesRevision || 0)+1;
      if(ws.rangeSources?.some(v=>v.config.platform_id===ws.notificationToggle))ws.notificationToggle=null;
      for(const key of ["messages","rangeSources","rangeDefaults","rangeChatDirectories","rangeSelectedChats","rangeRestore","rangeFilled"])delete ws[key];
      ws.messagesSending=false;ws.messagesConnected=false;ws.rangeDirty=false;
      for(const [key,draft] of ws.notificationDrafts || [])if(draft.view?.provider==="lark")ws.notificationDrafts.delete(key);
      if(ws.notificationChannel==="messages")$("notification-detail").close();
    }
    $("lark-connection-settings-slot").replaceChildren();
    $("lark-notification-settings-slot").replaceChildren();
    connection=notifications=releaseTime=null;
  }
  return {
    connection:connectionAPI,
    get notifications(){return notifications;},
    reconcile(selected,scope){
      if(identity!==scope)dispose();
      identity=scope;
      if(selected===!!connection)return;
      if(!selected){dispose();return;}
      $("lark-connection-settings-slot").insertAdjacentHTML("beforeend",larkConnectionHTML);
      $("lark-notification-settings-slot").insertAdjacentHTML("beforeend",larkNotificationsHTML);
      releaseTime=settingsUI.registerTimeInput("lark-backfill-start");
      connection=createLarkConnection(context);notifications=createLarkNotifications(context);
      connection.mount();notifications.mount();
    },
  };
}

export const legacySelectionProvider = "lark";
export function resetPreservationDetail(capabilities) { return capabilities.native_lark_login_preserved === true ? "系统保存的飞书登录会保留。" : ""; }
