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
    if (!$("connection-form").hidden && connectionsUI.connectionIsScion()) connectionsUI.showPlatformList();
    connection.dispose(); releaseTime();
    // Attention is a shared control and must survive removal of this panel.
    if ($("notification-attention").parentElement === $("scion-attention-slot")) $("notification-body-attention").append($("notification-attention"));
    const ws = workspaceUI.workspaceView;
    if (ws) {
      ws.scionRevision = (ws.scionRevision || 0) + 1;
      delete ws.scion; delete ws.scionDrafts; delete ws.scionSources;
      if (ws.notificationChannel === "workitems") $("notification-detail").close();
    }
    $("platform-connection-settings").replaceChildren();
    $("platform-notification-settings").replaceChildren();
    $("platform-connection-settings").hidden = true;
    connection = notifications = releaseTime = null;
  }
  return {
    connection: connectionAPI,
    get notifications() { return notifications; },
    reconcile(selected, scope) {
      if (identity !== scope) dispose();
      identity = scope;
      if (selected === !!connection) return;
      if (!selected) { dispose(); return; }
      $("platform-connection-settings").insertAdjacentHTML("beforeend", scionConnectionHTML);
      $("platform-notification-settings").insertAdjacentHTML("beforeend", scionNotificationsHTML);
      releaseTime = settingsUI.registerTimeInput("scion-backfill-start");
      connection = createScionConnection(context);
      notifications = createScionNotifications({...context,
        render: notificationsUI.renderGitLabEvents,
        scopeKey: notificationsUI.notificationScopeKey,
        sameTarget: notificationsUI.sameNotificationTarget,
        beginWrite: notificationsUI.beginNotificationWrite,
      });
      connection.mount(); notifications.mount();
    },
  };
}
