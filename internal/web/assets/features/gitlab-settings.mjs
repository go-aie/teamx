import {createGitLabConnection} from "./gitlab-connection.mjs";
import {createGitLabNotifications} from "./gitlab-notifications.mjs";
import {gitlabConnectionHTML, gitlabNotificationsHTML} from "./gitlab-settings-dom.mjs";

export function createGitLabSettings(context) {
  const {runtime, connectionsUI, settingsUI, workspaceUI} = context;
  const {$} = runtime;
  let connection = null, notifications = null, releaseTime = null, identity;
  const sourceState={gitlabAuth:null,gitlabPending:null,gitlabSetup:null,gitlabSetupVersion:0,gitlabEditingImportID:null,gitlabApplicationID:""};
  const connectionAPI={};
  connectionAPI.clearConfirmation=(...args)=>connection?.clearGitLabConfirmation(...args);
  connectionAPI.cancel=(...args)=>connection?.cancelGitLabAuth(...args);
  connectionAPI.renderAccount=(...args)=>connection?.renderGitLabAccount(...args);
  connectionAPI.discover=(...args)=>connection?.discoverGitLabSetup(...args);
  connectionAPI.renderSave=(...args)=>connection?.renderGitLabSave(...args);
  connectionAPI.start=(...args)=>connection?.startGitLabAuth(...args);
  connectionAPI.editApplication=(...args)=>connection?.beginGitLabApplicationEdit(...args);
  connectionAPI.begin=(...args)=>connection?.beginGitLabAuth(...args);
  connectionAPI.configure=(...args)=>connection?.configureGitLabPlatform(...args);
  connectionAPI.setupFeedback=(...args)=>connection?.gitlabSetupFeedback(...args);
  connectionAPI.setScopes=(...args)=>connection?.setGitLabScopes(...args);
  connectionAPI.readAuthorization=(...args)=>connection?.readAuthorization(...args);
  connectionAPI.restoreAuthorization=(...args)=>connection?.restoreAuthorization(...args);
  connectionAPI.resetApplicationEditor=(...args)=>connection?.resetApplicationEditor(...args);
  connectionAPI.renderForm=(...args)=>connection?.renderForm(...args);
  connectionAPI.resetForm=(...args)=>connection?.resetForm(...args);
  connectionAPI.clearSecret=(...args)=>connection?.clearSecret(...args);
  connectionAPI.dismissConfirmation=(...args)=>connection?.dismissConfirmation(...args);
  connectionAPI.hasApplicationDraft=(...args)=>connection?.hasApplicationDraft(...args);
 Object.defineProperties(connectionAPI,{authorization:{enumerable:true,get:()=>sourceState.gitlabAuth},pending:{enumerable:true,get:()=>sourceState.gitlabPending},affected:{enumerable:true,get:()=>sourceState.gitlabSetup?.affected}});
 connectionAPI.isSelected=()=>$("connection-provider").value==="gitlab";
 connectionAPI.supports=item=>(typeof item==="string" ? item : item?.provider)==="gitlab";
 connectionAPI.option=()=>new context.env.Option("GitLab","gitlab");
 connectionAPI.resetApplicationSelection=()=>{sourceState.gitlabApplicationID=""};

 connectionAPI.provider="gitlab";
 connectionAPI.defaultReceptionText="我的待办（项目互动未开启）";
 connectionAPI.credentialUnavailable=()=>({reason:"通知因凭据问题暂停",action:"检查账号"});
 connectionAPI.backend=kind=>kind==="git" ? {kind:"git",provider:"gitlab",suffix:".git",bindingRequired:false,requireVerified:false,bindingLabel:"绑定 GitLab",emptyConnections:"GitLab",permissionHint:"选择同类型连接，应用时核实仓库访问权限。",credentialLabel:b=>`共享连接已配置 · 项目 ID ${b.project_id}（绑定时已核实）`} : null;
 connectionAPI.clearWorkspaceState=ws=>{for(const key of Object.keys(ws))if(/^(gitlab|events|todos)/.test(key))delete ws[key]};
connectionAPI.projectFromRepository=function(value) {
    // Match the server's HTTPS origin and project-path rules. Keep explicit ports
    // (including :443) so the derived origin exactly matches the repository host.
    const raw = value.trim(), parts = /^https:\/\/([^/?#]+)(\/[^?#]*)?$/.exec(raw);
    const invalid = () => new Error("请填写有效的仓库 HTTPS URL，以解析平台仓库；地址不能含用户名、密码、Token 或查询参数。");
    if (!parts || raw.length > 4096 || /[\s\\]/.test(raw)) throw invalid();
    let url;
    try { url = new URL(raw); } catch { throw invalid(); }
    if (!url.hostname || url.username || url.password) throw invalid();
    const path = (parts[2] || "").replace(/^\//, "").replace(/\/$/, "");
    const project=path.replace(/\.git$/, "");
    if (path.length > 2048 || !project.includes("/") || project.split("/").some(part =>
      !/^[A-Za-z0-9_.-]+$/.test(part) || part === "." || part === "..")) throw invalid();
    return { provider:"gitlab", url: `https://${parts[1].toLowerCase()}`, project };
  };
  function dispose() {
    if (!connection) return;
    notifications.dispose();
    if (!$("connection-form").hidden && !connectionsUI.connectionIsProfile() && !connectionsUI.connectionIsRepository()) connectionsUI.showPlatformList();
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
      connection = createGitLabConnection({...context,sourceState});
      notifications = createGitLabNotifications(context);
      connection.mount(); notifications.mount();
    },
  };
}
