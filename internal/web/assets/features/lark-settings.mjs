import {imageUploadStatus} from "./lark-capabilities.mjs";
import {createLarkConnection} from "./lark-connection.mjs";
import {createLarkNotifications} from "./lark-notifications.mjs";
import {larkConnectionHTML, larkNotificationsHTML} from "./lark-settings-dom.mjs";

export function createLarkSettings(context) {
  const {runtime, connectionsUI, settingsUI, workspaceUI} = context;
  const {$} = runtime;
  let connection=null, notifications=null, releaseTime=null, identity;
  const connectionAPI={imageUploadStatus};
  for(const name of ["restoreAuthorization","readAuthorization","connectionOrigin","renderLarkAccount","detectLarkPlatform","cancelLarkAuth","beginLarkAuth","clearLarkConfirmation","larkAuthButton","clearLarkAuthView","resetLarkSetup","closeLarkControls","larkProfileDraft","connectionBrand","renderForm","resetForm","saveProfile"]) {
    connectionAPI[name]=(...args)=>connection?.[name](...args);
  }
  function dispose() {
    if(!connection)return;
    notifications.dispose();
    if(!$("connection-form").hidden && connectionsUI.connectionIsLark())connectionsUI.showPlatformList();
    connection.dispose();releaseTime();
    if($("notification-attention").parentElement===$("lark-attention-slot"))$("notification-body-attention").append($("notification-attention"));
    const ws=workspaceUI.workspaceView;
    if(ws){
      ws.messagesRevision=(ws.messagesRevision || 0)+1;
      if(ws.larkSources?.some(v=>v.config.platform_id===ws.notificationToggle))ws.notificationToggle=null;
      for(const key of ["messages","larkSources","larkDefaults","larkChatDirectories","larkSelectedChats","larkRestore","larkFilled"])delete ws[key];
      ws.messagesSending=false;ws.messagesConnected=false;ws.larkDirty=false;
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
