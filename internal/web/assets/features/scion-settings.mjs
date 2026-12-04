import {createScionConnection} from "./scion-connection.mjs";
import {createScionNotifications} from "./scion-notifications.mjs";
import {scionConnectionHTML, scionNotificationsHTML} from "./scion-settings-dom.mjs";

// A static contribution in the existing platform assembly. The capability
// snapshot selects it; connection and subscription state keep their old owners.
export function createScionSettings(context) {
  const {runtime, connectionsUI, notificationsUI, settingsUI, workspaceUI} = context;
  const {$} = runtime;
  let connection = null, notifications = null, releaseTime = null, identity;
  const connectionAPI = {};
  for (const name of ["readAuthorization", "detectScionPlatform", "cancelScionAuth", "logoutScion", "clearScionConfirmation", "scionProfileDraft", "renderForm", "resetForm", "saveProfile", "clearSecret", "dismissConfirmation", "connectionOrigin"]) {
    connectionAPI[name] = (...args) => connection?.[name](...args);
  }
  function dispose() {
    if (!connection) return;
    notifications.stop();
    for(const option of $("workspace-kind").querySelectorAll('option[value="scion"]'))option.remove();
    if (!$("connection-form").hidden && connectionsUI.connectionIsRepository()) connectionsUI.showPlatformList();
    connection.dispose(); releaseTime();
    // Attention is a shared control and must survive removal of this panel.
    if ($("notification-attention").parentElement === $("scion-attention-slot")) $("notification-body-attention").append($("notification-attention"));
    const ws = workspaceUI.workspaceView;
    if (ws) {
      ws.repositoryRevision = (ws.repositoryRevision || 0) + 1;
      delete ws.repositorySource; delete ws.repositoryDrafts; delete ws.repositorySources;
      if (ws.notificationChannel === "workitems") $("notification-detail").close();
    }
    $("platform-connection-settings").replaceChildren();
    $("platform-notification-settings").replaceChildren();
    $("platform-connection-settings").hidden = true;
    connection = notifications = releaseTime = null;
  }
  const supports = item => (typeof item === "string" ? item : item?.provider) === "scion";
  const coordination = {
    supports, channel:"workitems", option:()=>new context.env.Option("Scion","scion"),
    isSelected:()=>supports($("connection-provider").value),
    separateNotifications:supports,
    onboardingHint:"Issue 通知请在成员平台设置中配置；",
    backend:kind=>kind==="scion" ? {kind:"scion",provider:"scion",suffix:"",bindingRequired:true,requireVerified:true,bindingLabel:"绑定 Scion 连接（必需）",emptyConnections:"Scion 已验证",permissionHint:"选择同类型连接，应用时核实仓库访问权限；Scion 会核实分支存在。",credentialLabel:b=>`Scion 连接已配置 · ${b.project}`} : null,
    capabilities:data=>{connectionsUI.platforms.managedRepositoryProgram=data.scion_managed_program===true;},
  };
  Object.assign(connectionAPI, coordination);
  for(const [name,native] of Object.entries({detect:"detectScionPlatform",cancel:"cancelScionAuth",logout:"logoutScion",clearConfirmation:"clearScionConfirmation",profileDraft:"scionProfileDraft"}))connectionAPI[name]=(...args)=>connection?.[native](...args);
  return {
    coordination,
    connection: connectionAPI,
    get notifications() { return notifications; },
    reconcile(selected, scope) {
      if (identity !== scope) dispose();
      identity = scope;
      if (selected === !!connection) return;
      if (!selected) { dispose(); return; }
      $("platform-connection-settings").insertAdjacentHTML("beforeend", scionConnectionHTML);
      $("platform-notification-settings").insertAdjacentHTML("beforeend", scionNotificationsHTML);
      $("workspace-kind").append(new context.env.Option("Scion","scion"));
      releaseTime = settingsUI.registerTimeInput("scion-backfill-start");
      connection = createScionConnection(context);
      notifications = createScionNotifications({...context,
        render: notificationsUI.renderNotifications,
        scopeKey: notificationsUI.notificationScopeKey,
        sameTarget: notificationsUI.sameNotificationTarget,
        beginWrite: notificationsUI.beginNotificationWrite,
      });
      connection.mount(); notifications.mount();
    },
  };
}
