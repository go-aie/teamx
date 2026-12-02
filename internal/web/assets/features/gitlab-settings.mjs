import {createGitLabConnection} from "./gitlab-connection.mjs";
import {createGitLabNotifications} from "./gitlab-notifications.mjs";
import {gitlabConnectionHTML, gitlabNotificationsHTML} from "./gitlab-settings-dom.mjs";

export function createGitLabSettings(context) {
  const {runtime, connectionsUI, settingsUI, workspaceUI} = context;
  const {$} = runtime;
  let connection = null, notifications = null, releaseTime = null, identity;
  const connectionAPI = {};
  for (const name of ["readAuthorization", "restoreAuthorization", "resetApplicationEditor", "setGitLabScopes", "discoverGitLabSetup", "renderGitLabAccount", "cancelGitLabAuth", "beginGitLabApplicationEdit", "beginGitLabAuth", "clearGitLabConfirmation", "gitlabSetupFeedback", "startGitLabAuth", "renderGitLabSave", "configureGitLabPlatform", "renderForm", "resetForm", "clearSecret", "dismissConfirmation", "hasApplicationDraft"]) {
    connectionAPI[name] = (...args) => connection?.[name](...args);
  }
  function dispose() {
    if (!connection) return;
    notifications.dispose();
    if (!$("connection-form").hidden && !connectionsUI.connectionIsLark() && !connectionsUI.connectionIsScion()) connectionsUI.showPlatformList();
    connection.dispose(); releaseTime();
    if ($("notification-attention").parentElement === $("gitlab-attention-slot")) $("notification-body-attention").append($("notification-attention"));
    const ws = workspaceUI.workspaceView;
    if (ws) {
      ws.gitlabRevision = (ws.gitlabRevision || 0) + 1;
      if (ws.gitlabPlatforms?.some(v => v.platform_id === ws.notificationToggle)) ws.notificationToggle=null;
      for (const key of ["gitlab", "gitlabDraft", "gitlabPlatforms", "gitlabProjectDirectory", "events", "todos"]) delete ws[key];
      ws.gitlabSending = false; ws.gitlabConnected = false; ws.gitlabDirty = false;
      for (const [key, draft] of ws.notificationDrafts || []) if (draft.config?.events || draft.config?.todos) ws.notificationDrafts.delete(key);
      if (["gitlab", "events", "todos"].includes(ws.notificationChannel)) $("notification-detail").close();
    }
    for (const id of Object.keys(gitlabConnectionHTML)) $(id+"-slot").replaceChildren();
    $("gitlab-notification-settings-slot").replaceChildren();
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
      for (const [id, html] of Object.entries(gitlabConnectionHTML)) $(id+"-slot").insertAdjacentHTML("beforeend", html);
      $("gitlab-notification-settings-slot").insertAdjacentHTML("beforeend", gitlabNotificationsHTML);
      releaseTime = settingsUI.registerTimeInput("gitlab-backfill-start");
      connection = createGitLabConnection(context);
      notifications = createGitLabNotifications(context);
      connection.mount(); notifications.mount();
    },
  };
}
