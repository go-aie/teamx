import { transientReadFailure } from "../read-state.mjs";
// GitLab owns its combined configuration form; events and todos keep their
// independent saved states, progress, errors and pending application receipts.
export function createGitLabNotifications({env, runtime, workspaceUI, roomsUI, settingsUI, onboardingUI, notificationsUI, connectionsUI}) {
  const {document, Option, setTimeout, clearTimeout, request} = env;
  const {state, $, notice, setSelectOptions} = runtime;
  const {notificationTarget, activeNotificationTarget, notificationRequestTarget, notificationTargetQuery,
    notificationScopeKey, sameNotificationTarget, notificationConfigured, notificationWritePending, beginNotificationWrite,
    notificationContextCurrent, notificationTargetErrors, backfillDraft, fillBackfill, renderBackfill,
    notificationSyncSummary, loadNotificationSubscriptions, renderNotifications} = notificationsUI;
  const gitlabEventErrors = { credential_unavailable: "凭据不可用，请验证所选平台。", credential_rejected: "GitLab 拒绝访问，请检查权限和凭据。", binding_changed: "绑定已变化，请核对后保存设置。", project_identity_changed: "项目身份已变化，需要核查绑定。", capacity: "接收容量已满，进度未推进。", query_failed: "查询失败，将按退避计划重试。" };

  function gitlabConfig(config = {}) {
    const e = config.events || {}, t = todoConfig(config.todos || {});
    return { enabled: config.enabled ?? true, platform_id: config.platform_id || "", target: notificationTarget(config), interval_seconds: config.interval_seconds ?? 10,
      backfill_seconds: config.backfill_seconds || 0, ...(config.backfill_start ? {backfill_start: new Date(config.backfill_start).toISOString()} : {}),
      events: { enabled: !!e.enabled, project: e.project || "", etag_verified: !!e.etag_verified,
        filter: { types: [...(e.filter?.types || [])] } }, todos: t };
  }

  function gitlabDraft() { return workspaceUI.workspaceView?.gitlabDraft || gitlabConfig(); }

  function gitlabSettingsBusy(ws) { return !ws?.gitlabConnected || notificationWritePending(ws) || !!ws.gitlabSending || !!ws.notificationToggle || !!ws.gitlab?.applying || roomsUI.managementBusy(); }

  function gitlabConfigKey(config) {
    const c = gitlabConfig(config);
    return JSON.stringify([c.enabled, c.platform_id, c.target, c.interval_seconds, c.backfill_seconds, config.backfill_start === "" ? "custom" : c.backfill_start || "", gitlabEventConfigKey(c.events), todoConfigKey(c.todos)]);
  }

  function acceptGitLabView(ws, view, saved = false) {
    if(!notificationConfigured({provider:"gitlab"},view))view={...view,config:{...view.config,enabled:false}};
    ws.gitlabConnected = true;
    // A full-form draft retains the exact view it was based on. Background
    // reads and quick toggles cannot grant it a newer observation.
    if (!saved && ws.gitlabDirty && (ws.eventsEmptyTypes || gitlabConfigKey(ws.gitlabDraft)!==gitlabConfigKey(view.config))) {
      ws.gitlab={...ws.gitlab,applying:view.applying,pending:view.pending,errors:view.errors};
      return;
    }
    ws.gitlab = view;
    ws.events = view.events; ws.todos = view.todos; ws.eventsConnected = ws.todosConnected = true;
    ws.gitlabDraft = gitlabConfig(view.config); ws.gitlabDirty = false; ws.eventsEmptyTypes = false; ws.gitlabBackfillEditing = false;
  }

  function editGitLabConfig() {
    const ws = workspaceUI.workspaceView;
    ws.gitlabDirty = !!ws.eventsEmptyTypes || gitlabConfigKey(ws.gitlabDraft) !== gitlabConfigKey(ws.gitlab.config);
    ws.gitlabError = ""; ws.gitlabFeedback = "";
    renderNotifications();
  }

  function gitlabPlatformOptions(selected, placeholder) {
    const platforms = workspaceUI.workspaceView?.platforms || [];
    const options = [new Option(placeholder, ""), ...platforms.map(item => new Option(`${item.name} · ${item.validation?.username ? `@${item.validation.username}` : "待验证"}`, item.id))];
    if (selected && !platforms.some(item => item.id === selected)) options.push(new Option("原连接暂不可用", selected));
    return options;
  }

  const gitlabEventTypeIDs = ["opened", "merged", "closed", "note", "push"];

  const gitlabEventTypeInputs = () => gitlabEventTypeIDs.map(id => $(`gitlab-events-type-${id}`));

  function gitlabEventConfigKey(config) {
    const unique = values => [...new Set(values || [])].sort(), types = unique(config.filter?.types);
    return JSON.stringify({ project: config.project || "", enabled: config.enabled, etag_verified: !!config.etag_verified,
      types: types.length === gitlabEventTypeIDs.length ? [] : types });
  }

  function gitlabEventDraftState(data) {
    const root = gitlabDraft(), config = root.events, connection = workspaceUI.workspaceView?.platforms?.find(c => c.id === root.platform_id);
    const identityChanged = !!(config.enabled && data.subscription_id && data.recipient_id > 0 && todoVerified(connection) && (data.recipient_id !== connection.validation.user_id || data.instance !== connection.url));
    const targetChanged = root.platform_id !== workspaceUI.workspaceView?.gitlab?.config.platform_id || config.project !== data.config.project || identityChanged;
    const targetInvalid = config.enabled && (!todoVerified(connection) || !config.project);
    const count = workspaceUI.workspaceView?.eventsEmptyTypes ? 0 : config.filter.types.length || gitlabEventTypeIDs.length;
    return { config, count, dirty: !!workspaceUI.workspaceView?.eventsEmptyTypes || identityChanged || gitlabEventConfigKey(config) !== gitlabEventConfigKey(workspaceUI.workspaceView?.gitlab?.config.events || config), targetChanged, targetInvalid,
      invalid: targetInvalid || config.enabled && count === 0 };
  }

  let disposed = false, readGeneration = 0;
  const searches = new Set();
  function stop() {
    readGeneration++;
    for (const dir of searches) { clearTimeout(dir.timer); dir.controller?.abort(); dir.controller=null; dir.timer=null; dir.loading=false; }
    searches.clear();
    $("gitlab-project-picker").open=false;
  }

  function gitlabProjectDirectory(ws) {
    const connection=todoPlatform(ws);
    const key=JSON.stringify([state.catalog?.service_epoch,ws.notificationScope,connection?.id,connection?.version,connection?.validation]);
    if(ws.gitlabProjectDirectory?.key!==key){
      clearTimeout(ws.gitlabProjectDirectory?.timer);ws.gitlabProjectDirectory?.controller?.abort();searches.delete(ws.gitlabProjectDirectory);
      ws.gitlabProjectDirectory={key,search:"",projects:new Map(),loaded:false,loading:false,nextPage:0,error:""};
      $("gitlab-project-search").value="";
    }
    return ws.gitlabProjectDirectory;
  }

  function renderGitLabProjectPicker(ws) {
    const dir=gitlabProjectDirectory(ws),connection=todoPlatform(ws),ready=todoVerified(connection),busy=gitlabSettingsBusy(ws);
    const selected=ws.gitlabDraft.events.project;
    const needsPlatform=!ws.gitlabDraft.platform_id;
    $("gitlab-project-summary").textContent=ready ? selected || "选择项目" : needsPlatform ? "请先选择平台" : "请先验证平台";
    $("gitlab-project-hint").textContent=needsPlatform ? "请先在上方选择平台，再选择项目。" : !connection ? "所选平台不可用，请在上方重新选择。" : !ready ? "请先在「管理平台」中验证所选连接，再选择项目。" : "";
    $("gitlab-project-hint").hidden=ready;
    if(!ready)$("gitlab-project-picker").open=false;
    $("gitlab-project-summary").setAttribute("aria-disabled",String(!ready || busy));
    $("gitlab-project-search").disabled=!ready || busy;
    $("gitlab-project-options").replaceChildren(...[...dir.projects.values()].map(project=>{
      const label=document.createElement("label"),input=document.createElement("input"),text=document.createElement("span"),name=document.createElement("span"),path=document.createElement("small");
      label.className="gitlab-project-option";input.type="radio";input.name="gitlab-project";input.value=project.path_with_namespace;input.checked=selected===input.value;input.disabled=!ready || busy || dir.loading;
      name.textContent=project.name;path.textContent=project.path_with_namespace;text.append(name,path);label.append(input,text);
      input.addEventListener("change",()=>{
        if(input.disabled || ws!==workspaceUI.workspaceView || gitlabProjectDirectory(ws)!==dir || gitlabSettingsBusy(ws))return;
        ws.gitlabDraft.events.project=project.path_with_namespace;
        $("gitlab-project-picker").open=false;editGitLabConfig();$("gitlab-project-summary").focus();
      });return label;
    }));
    $("gitlab-project-status").textContent=!ready ? "请先选择并验证 GitLab 连接。" : dir.error || (!dir.loaded && (dir.loading || dir.timer) ? "正在搜索项目…" : !dir.loaded ? "展开后加载可访问的项目。" : !dir.projects.size ? "没有匹配的项目，请更换关键词。" : `已加载 ${dir.projects.size} 个项目${dir.nextPage ? " · 可加载更多" : ""}`);
    $("gitlab-project-more").hidden=!dir.nextPage;
    $("gitlab-project-more").disabled=!ready || busy || dir.loading || !!dir.timer;
    $("gitlab-project-refresh").disabled=!ready || busy || dir.loading || !!dir.timer;
  }

  async function loadGitLabProjects(reset=false) {
    const ws=workspaceUI.workspaceView,epoch=state.catalog?.service_epoch,connection=ws && todoPlatform(ws);
    if(!ws?.gitlabDraft || !epoch || !todoVerified(connection) || gitlabSettingsBusy(ws) || !$("gitlab-project-picker").open)return;
    const dir=gitlabProjectDirectory(ws);
    if(dir.loading || dir.timer || !reset && dir.loaded && !dir.nextPage)return;
    const number=!reset && dir.loaded ? dir.nextPage : 1;
    const generation=readGeneration,controller=dir.controller=new AbortController();
    searches.add(dir);
    const current=()=>!disposed && generation===readGeneration && ws===workspaceUI.workspaceView && epoch===state.catalog?.service_epoch && ws.gitlabProjectDirectory===dir;
    dir.loading=true;dir.error="";renderGitLabProjectPicker(ws);
    try{
      const page=await request("/v1/platform/gitlab/projects",{service_epoch:epoch,...ws.room,caller:{kind:"human",id:ws.operator},platform_id:connection.id,platform_version:connection.version,search:dir.search,page:number},undefined,45000,controller.signal);
      if(!current())return;
      if(!Array.isArray(page.projects) || !Number.isInteger(page.next_page) || page.next_page!==0 && page.next_page<=number || page.projects.some(p=>!Number.isSafeInteger(p.id) || p.id<=0 || typeof p.name!=="string" || typeof p.path_with_namespace!=="string"))throw Error("invalid page");
      if(reset)dir.projects.clear();
      for(const project of page.projects)dir.projects.set(project.id,project);
      dir.loaded=true;dir.nextPage=page.next_page;
    }catch(e){
      if(current()){
        if(!transientReadFailure(e)){dir.projects.clear();dir.nextPage=0;dir.loaded=false;}
        dir.error=e.code==="conflict" ? "连接已变化，请刷新通知设置后重试。" : e.code==="credential" ? "连接已失效，请重新验证后重试。" : "项目列表读取失败，可刷新列表重试；已选项目保留。";
      }
    }finally{
      if(dir.controller===controller){
        dir.loading=false;dir.controller=null;searches.delete(dir);
        if(current())renderGitLabProjectPicker(ws);
      }
    }
  }

  function render() {
    renderGitLabTodos();
    const ws = workspaceUI.workspaceView, data = ws?.events, config = ws?.gitlabDraft?.events;
    $("gitlab-events").hidden = !data || !data.available && !data.subscription_version;
    $("gitlab-events-fields").disabled = !config || gitlabSettingsBusy(ws);
    if (!data || !config) { renderGitLabSettings(); return; }
    renderGitLabProjectPicker(ws);
    $("gitlab-events-enabled").checked = config.enabled;
    for (const input of gitlabEventTypeInputs()) input.checked = !ws.eventsEmptyTypes && (!config.filter.types.length || config.filter.types.includes(input.value));
    const draft = gitlabEventDraftState(data);
    $("gitlab-events-all-types").checked = draft.count === gitlabEventTypeIDs.length;
    $("gitlab-events-all-types").indeterminate = draft.count > 0 && draft.count < gitlabEventTypeIDs.length;
    $("gitlab-events-feedback").textContent = draft.invalid ? draft.targetInvalid ? "请选择已验证连接和项目" : "请检查活动筛选" : "";
    $("gitlab-events-action-hint").textContent = draft.targetChanged && data.subscription_id ? "更换连接、账号或项目将新建订阅；旧进度与积压保留。" : "";
    notice("gitlab-events-error", gitlabApplyNotice(ws, "events") || notificationTargetErrors[data.delivery_error_code] || gitlabEventErrors[data.delivery_error_code] || gitlabEventErrors[data.error_code] || "");
    renderGitLabSettings();
  }

  function editGitLabEvents() {
    const ws = workspaceUI.workspaceView;
    if (!ws?.gitlabDraft || gitlabSettingsBusy(ws)) { renderNotifications(); return; }
    const types = gitlabEventTypeInputs().filter(input => input.checked).map(input => input.value);
    ws.eventsEmptyTypes = !types.length;
    Object.assign(ws.gitlabDraft.events, { enabled: $("gitlab-events-enabled").checked,
      filter: { types: types.length === gitlabEventTypeIDs.length ? [] : types } });
    editGitLabConfig();
  }

  const gitlabTodoReasons = ["mentioned", "assigned", "review_requested", "other"];

  const gitlabTodoTypes = ["merge_request", "work_item"];

  const gitlabTodoErrors = { ...gitlabEventErrors, credential_unavailable: "个人连接凭据不可用，请在平台中重新验证。", binding_changed: "账号身份已变化，请核对后显式保存。", scan_incomplete: "补查尚未完成，将按检查周期继续；完整同步时间尚未更新。" };

  function todoConfig(config) {
    return { enabled: !!config.enabled,
      filter: { reasons: [...(config.filter?.reasons ?? gitlabTodoReasons)], types: [...(config.filter?.types ?? gitlabTodoTypes)] } };
  }

  function todoConfigKey(config) {
    const c = todoConfig(config);
    c.filter.reasons.sort(); c.filter.types.sort();
    return JSON.stringify(c);
  }

  function todoPlatform(ws) { return ws?.platforms?.find(item => item.id === ws.gitlabDraft?.platform_id); }

  function todoVerified(connection) { return connection?.validation?.status === "valid" && connection.validation.user_id > 0; }

  function gitlabTodoDraftState(ws) {
    const data = ws.todos, config = ws.gitlabDraft.todos;
    const connection = todoPlatform(ws);
    const switching = data.subscription_id && todoVerified(connection) && (data.recipient_id !== connection.validation.user_id || data.instance !== connection.url);
    const dirty = todoConfigKey(config) !== todoConfigKey(ws.gitlab.config.todos) || !!switching && config.enabled;
    const unavailable = config.enabled && !todoVerified(connection);
    return { connection, switching, dirty, unavailable };
  }

  function fillGitLabTodos(config) {
    $("gitlab-todos-enabled").checked = config.enabled;
    for (const [group, values] of [["reason", gitlabTodoReasons], ["type", gitlabTodoTypes]]) {
      const selected = config.filter[group === "reason" ? "reasons" : "types"];
      for (const value of values) $(`gitlab-todos-${group}-${value}`).checked = selected.includes(value);
      const count = values.filter(value => selected.includes(value)).length;
      const all = $(`gitlab-todos-all-${group === "reason" ? "reasons" : "types"}`);
      all.checked = count === values.length;
      all.indeterminate = count > 0 && count < values.length;
    }
  }

  function renderGitLabTodos() {
    const ws = workspaceUI.workspaceView, data = ws?.todos, config = ws?.gitlabDraft?.todos;
    $("gitlab-todos-fields").disabled = !config || gitlabSettingsBusy(ws);
    if (!data || !config) { notice("gitlab-todos-error", ""); return; }
    fillGitLabTodos(config);
    const { switching, unavailable } = gitlabTodoDraftState(ws);
    $("gitlab-todos-feedback").textContent = unavailable ? "请检查接收账号的连接" : "";
    $("gitlab-todos-action-hint").textContent = switching && config.enabled ? "保存所选平台的通知设置，其他平台保留各自设置和进度。" : "";
    if (!config.filter.reasons.length || !config.filter.types.length) $("gitlab-todos-action-hint").textContent += " 当前过滤为空，不接收匹配项。";
    notice("gitlab-todos-error", gitlabApplyNotice(ws, "todos") || notificationTargetErrors[data.delivery_error_code] || gitlabTodoErrors[data.delivery_error_code] || gitlabTodoErrors[data.error_code] || "");
  }

  function editGitLabTodos() {
    const ws = workspaceUI.workspaceView;
    if (!ws?.gitlabDraft || gitlabSettingsBusy(ws)) { renderNotifications(); return; }
    Object.assign(ws.gitlabDraft.todos, { enabled: $("gitlab-todos-enabled").checked,
      filter: { reasons: gitlabTodoReasons.filter(value => $(`gitlab-todos-reason-${value}`).checked), types: gitlabTodoTypes.filter(value => $(`gitlab-todos-type-${value}`).checked) } });
    editGitLabConfig();
  }

  const gitlabChannels = ["events", "todos"];

  function gitlabApplyNotice(ws, channel) {
    const code = ws?.gitlab?.errors?.[channel];
    if (code === "sync_failed") return "同步未完成，请核对连接后重试同步。";
    return code ? "设置已保存，但此类消息尚未成功应用。核对连接与设置后，点击重试应用。" : ws?.gitlab?.pending?.[channel] ? "设置等待应用，请点击重试应用。" : "";
  }

  function gitlabChannelDirty(channel) {
    const ws = workspaceUI.workspaceView;
    if (!ws?.gitlabDraft) return false;
    return channel === "events" ? gitlabEventDraftState(ws.events).dirty : gitlabTodoDraftState(ws).dirty;
  }

  function gitlabNeedsApply(ws) {
    if (!ws?.gitlabDraft) return false;
    return gitlabChannels.some(channel => ws.gitlab.pending?.[channel] || gitlabChannelDirty(channel));
  }

  function renderGitLabSettings() {
    const ws = workspaceUI.workspaceView, shared = gitlabDraft();
    const busy = gitlabSettingsBusy(ws);
    $("gitlab-todos-settings").hidden=activeNotificationTarget(ws).mode==="shared_inbox";
    $("gitlab-shared-fields").disabled = busy;
    $("gitlab-interval").disabled = busy;
    $("gitlab-interval").value = shared.interval_seconds;
    if (!ws?.gitlabBackfillEditing) fillBackfill("gitlab",shared);
    const backfillLocked=!!ws?.gitlab?.backfill_locked || !!ws?.events?.subscription_id || !!ws?.todos?.subscription_id;
    const backfillError=renderBackfill("gitlab",backfillLocked,shared.backfill_start || ws?.events?.baseline || ws?.todos?.baseline,busy);
    if (!backfillLocked) $("gitlab-backfill-help").textContent="首次开启后固定接收起点。";
    const connectionID = shared.platform_id, options = gitlabPlatformOptions(connectionID, "请选择连接");
    setSelectOptions("gitlab-connection", options, connectionID);$("gitlab-connection").hidden=true;
    const connection = ws?.platforms?.find(item => item.id === connectionID);
    $("gitlab-connection").title = connection?.url || "";
    $("gitlab-notification-account").textContent = todoVerified(connection) ? `接收账号：@${connection.validation.username}（ID ${connection.validation.user_id}，已验证）`
      : ws?.platformsError || (connectionID ? "请先验证所选连接。" : "");
    $("gitlab-notification-account").hidden = !$("gitlab-notification-account").textContent;
    const target = JSON.stringify(activeNotificationTarget(ws));
    setSelectOptions("gitlab-target", [new Option("固定接收者",target)], target);$("gitlab-target").disabled=true;
    for (const channel of gitlabChannels) {
      $(`gitlab-${channel}-enabled`).disabled = busy;
      if (gitlabApplyNotice(ws, channel)) $(`gitlab-${channel}-settings`).open = true;
      const data = ws?.[channel], error = ws?.gitlab?.errors?.[channel] || data?.error_code || data?.delivery_error_code;
      $(`gitlab-${channel}-state`).textContent = !ws?.gitlabConnected ? "状态不可读" : ws.gitlab.pending?.[channel] ? "等待应用" : gitlabChannelDirty(channel) ? "待保存"
        : !shared[channel].enabled || !shared.enabled ? "" : error ? "需处理" : !data?.status || data.status==="disabled" ? "采集未启动" : "";
      $(`gitlab-${channel}-summary`).setAttribute("data-error", String(!!error));
      const errors = channel === "events" ? gitlabEventErrors : gitlabTodoErrors;
      const problem = gitlabApplyNotice(ws, channel) || notificationTargetErrors[data?.delivery_error_code] ||
        errors[data?.delivery_error_code] || errors[data?.error_code] || data?.delivery_error_code || data?.error_code || "";
      const status = $(`gitlab-${channel}-status`);
      status.textContent = !ws?.gitlabConnected || !data ? "状态暂不可读，请刷新。" :
        [notificationSyncSummary(data), problem].filter(Boolean).join(" · ");
      status.setAttribute("data-error", String(!!problem || !ws?.gitlabConnected));
    }
    const pending = gitlabNeedsApply(ws), dirty = !!ws?.gitlabDirty || !!shared.platform_id && !ws?.gitlab?.version && !ws?.events?.subscription_id && !ws?.todos?.subscription_id;
    const invalid = !!backfillError || !Number.isInteger(shared.interval_seconds) || shared.interval_seconds < 3 || shared.interval_seconds > 120 || !!ws?.gitlabDraft && (gitlabEventDraftState(ws.events).invalid || gitlabTodoDraftState(ws).unavailable);
    $("gitlab-save").disabled = busy || !(dirty || pending) || invalid;
    $("gitlab-save").textContent = ws?.gitlabSending === "configure" ? "保存中…" : !dirty && pending ? "重试应用" : "保存设置";
    const active = ws?.gitlab?.config.enabled !== false && (ws?.gitlab?.config.events.enabled || ws?.gitlab?.config.todos.enabled);
    $("gitlab-sync").hidden = false;
    $("gitlab-sync").disabled = busy || dirty || pending || invalid || !active;
    $("gitlab-sync").textContent = ws?.gitlabSending === "sync" ? "请求中…" : "立即同步";
    $("gitlab-feedback").textContent = ws?.gitlabError || (ws?.gitlabSending ? "正在处理 GitLab 通知设置…"
      : ws?.gitlab?.applying ? "正在应用 GitLab 通知设置…"
      : ws?.gitlab?.errors?.config === "settings_mismatch" ? "现有订阅设置不一致，请选择公共连接、投递位置和检查周期后保存。"
      : pending && !dirty ? "设置已保存，部分消息等待应用。请核对提示后重试应用。" : dirty ? invalid ? "请完善设置后保存。" : "有未保存的更改" : ws?.gitlabFeedback || "");
    onboardingUI.renderMemberPlatformAddition();
  }

  async function editGitLabShared(field) {
    if (disposed) return;
    const ws = workspaceUI.workspaceView;
    if (!ws?.gitlabDraft || $("gitlab-shared-fields").disabled) { renderNotifications(); return; }
    const draft = ws.gitlabDraft;
    if (field === "connection") {
      const id = $("gitlab-connection").value;
      if (id && ws.gitlabPlatforms) {
        const revision = ws.gitlabRevision = (ws.gitlabRevision || 0) + 1;
        const epoch = state.catalog.service_epoch;
        ws.gitlabSending = "select"; renderNotifications();
        try {
          const params = new URLSearchParams({service_epoch:epoch,caller_id:ws.operator,...ws.room,platform_id:id,...notificationTargetQuery(activeNotificationTarget(ws))});
          const view = await request(`/v1/platform/gitlab/notifications?${params}`);
          if (disposed || ws !== workspaceUI.workspaceView || state.catalog?.service_epoch !== epoch || ws.gitlabRevision !== revision) return;
          acceptGitLabView(ws, view, true); ws.gitlabError = ""; ws.gitlabFeedback = "";
        } catch {
          if (disposed || ws !== workspaceUI.workspaceView || ws.gitlabRevision !== revision) return;
          ws.gitlabError = "平台通知设置暂不可读，请重新选择。";
        } finally {
          if (!disposed && ws === workspaceUI.workspaceView && ws.gitlabRevision === revision) { ws.gitlabRevision++; ws.gitlabSending = false; renderNotifications(); }
        }
        return;
      }
      draft.platform_id = id;
    }
    else if (field === "interval") draft.interval_seconds = Number($("gitlab-interval").value);
    else return;
    editGitLabConfig();
    if(field==="connection" && $("gitlab-project-picker").open)void loadGitLabProjects();
  }

  function editGitLabBackfill() {
    const ws=workspaceUI.workspaceView;
    if (!ws?.gitlabDraft || $("gitlab-backfill").disabled || $("gitlab-shared-fields").disabled) return;
    ws.gitlabBackfillEditing=true;
    delete ws.gitlabDraft.backfill_start;
    Object.assign(ws.gitlabDraft,backfillDraft("gitlab"));
    editGitLabConfig();
  }

  async function changeGitLabSettings(action) {
    const ws = workspaceUI.workspaceView;
    if (!ws || $(action === "configure" ? "gitlab-save" : "gitlab-sync").disabled) return;
    const payload = { service_epoch: state.catalog.service_epoch, caller: { kind: "human", id: ws.operator }, ...ws.room, version: ws.gitlab.version };
    payload.platform_id = action === "configure" ? ws.gitlabDraft.platform_id : ws.gitlab.config.platform_id;
    const scope=ws.notificationScope;
    if(action === "sync") payload.target=notificationRequestTarget(activeNotificationTarget(ws));
    if (action === "configure") {
      payload.config = {...structuredClone(ws.gitlabDraft),target:notificationRequestTarget(activeNotificationTarget(ws))};
      if (ws.gitlab.config.platform_id !== payload.platform_id && ws.gitlabPlatforms) payload.version = ws.gitlabPlatforms.find(view => view.platform_id === payload.platform_id && sameNotificationTarget(view.config.target,activeNotificationTarget(ws)))?.version || 0;
    }
    if(action==="configure" && ws.notificationAddition?.key===scope && await onboardingUI.captureMemberPlatformDraft(payload.config))return;
    beginNotificationWrite(ws,scope);
    ws.gitlabRevision = (ws.gitlabRevision || 0) + 1; ws.gitlabSending = action; ws.gitlabError = "";
    const revision=ws.gitlabRevision;
    const current=()=>!disposed && notificationContextCurrent(ws,scope,payload.service_epoch) && ws.gitlabRevision===revision;
    renderNotifications();
    try {
      const view = await request(`/v1/platform/gitlab/notifications/${action}`, payload);
      if (!current()) return;
      if(view.config.platform_id!==payload.platform_id || !sameNotificationTarget(view.config.target,activeNotificationTarget(ws)))throw Error("Notification scope mismatch");
      ws.notificationObservationConflict=null;
      acceptGitLabView(ws, view, true);
      ws.gitlabPlatforms = [...(ws.gitlabPlatforms || []).filter(v => v.platform_id !== view.config.platform_id || !sameNotificationTarget(v.config.target,view.config.target)), {...view, platform_id:view.config.platform_id}];
      ws.gitlabFeedback = action === "sync" ? "已发起同步，结果将自动更新。" : "设置已保存。";
    } catch (error) {
      if (!current()) return;
      if(error.code==="conflict" && action==="configure")ws.notificationObservationConflict=scope;
      ws.gitlabError = error.code === "conflict" ? action === "sync" ? "配置或账号已变化，请核对最新状态。" : "设置版本已变化，草稿已保留；点击刷新读取最新配置后重新编辑。" : error.code === "request" ? "设置无效，请检查连接、项目和筛选。" : "结果未确认，请核对最新状态后重试；不会自动重发。";
      ws.gitlabSending = false; await loadNotificationSubscriptions(state.catalog, ws);
    } finally {
      ws.notificationWrites?.delete(scope);
      if (current()) { ws.gitlabRevision++; ws.gitlabSending = false; renderNotifications(); }
      else if(!disposed && ws===workspaceUI.workspaceView)renderNotifications();
    }
  }

  async function select(ws, platformID, target, valid) {
    const key=ws.notificationScope,epoch=state.catalog?.service_epoch;
    const revision=ws.gitlabRevision=(ws.gitlabRevision || 0)+1;
    ws.gitlabSending="select";renderNotifications();
    try{
      const params=new URLSearchParams({service_epoch:epoch,caller_id:ws.operator,...ws.room,platform_id:platformID,...notificationTargetQuery(target)});
      const view=await request(`/v1/platform/gitlab/notifications?${params}`);
      if(!notificationContextCurrent(ws,key,epoch) || revision!==ws.gitlabRevision || disposed || !valid())return;
      if(view.config.platform_id!==platformID || !sameNotificationTarget(view.config.target,target))throw Error("Notification scope mismatch");
      acceptGitLabView(ws,view,true);
      const cached=ws.notificationDrafts?.get(key);
      if(cached){acceptGitLabView(ws,structuredClone(cached.view),true);ws.gitlabDraft=structuredClone(cached.config);ws.eventsEmptyTypes=cached.emptyTypes;ws.gitlabDirty=!!cached.emptyTypes || gitlabConfigKey(ws.gitlabDraft)!==gitlabConfigKey(ws.gitlab.config);ws.notificationObservationConflict=cached.conflict ? key : null;fillBackfill("gitlab",ws.gitlabDraft);}
    }catch{
      if(!notificationContextCurrent(ws,key,epoch) || revision!==ws.gitlabRevision || disposed || !valid())return;
      ws.gitlabConnected=false;ws.gitlabError="平台通知设置暂不可读，请刷新。";
    }finally{if(!disposed && notificationContextCurrent(ws,key,epoch) && revision===ws.gitlabRevision){ws.gitlabSending=false;ws.gitlabRevision++;}}
  }
  function mount() {
    $("gitlab-project-summary").addEventListener("click",event=>{if(!todoVerified(workspaceUI.workspaceView && todoPlatform(workspaceUI.workspaceView)) || gitlabSettingsBusy(workspaceUI.workspaceView))event.preventDefault();});

    $("gitlab-project-picker").addEventListener("toggle",()=>{
      const ws=workspaceUI.workspaceView;
      if(!$("gitlab-project-picker").open)stop();
      else if(ws?.gitlabDraft){
        if(gitlabProjectDirectory(ws).loaded)renderGitLabProjectPicker(ws);
        else void loadGitLabProjects();
      }
    });

    $("gitlab-project-search").addEventListener("input",()=>{
      const ws=workspaceUI.workspaceView;if(!ws?.gitlabDraft)return;
      const old=gitlabProjectDirectory(ws),search=$("gitlab-project-search").value.trim();
      if(search===old.search)return;
      clearTimeout(old.timer);old.controller?.abort();searches.delete(old);
      const dir=ws.gitlabProjectDirectory={...old,search,projects:new Map(),loaded:false,loading:false,nextPage:0,error:""};
      searches.add(dir);
      dir.timer=setTimeout(()=>{dir.timer=null;if(!disposed && ws===workspaceUI.workspaceView && ws.gitlabProjectDirectory===dir)void loadGitLabProjects();},300);
      renderGitLabProjectPicker(ws);
    });

    $("gitlab-project-picker").addEventListener("keydown",event=>{if(event.key==="Escape" && $("gitlab-project-picker").open){event.preventDefault();$("gitlab-project-picker").open=false;$("gitlab-project-summary").focus();}});

    $("gitlab-project-more").addEventListener("click",()=>loadGitLabProjects());

    $("gitlab-project-refresh").addEventListener("click",()=>loadGitLabProjects(true));

    for (const id of ["gitlab-events-enabled", ...gitlabEventTypeIDs.map(id => `gitlab-events-type-${id}`)]) {
      for (const event of ["input", "change"]) $(id).addEventListener(event, editGitLabEvents);
    }

    $("gitlab-events-all-types").addEventListener("change", () => {
      for (const input of gitlabEventTypeInputs()) input.checked = $("gitlab-events-all-types").checked;
      editGitLabEvents();
    });

    for (const id of ["enabled", ...gitlabTodoReasons.map(value => `reason-${value}`), ...gitlabTodoTypes.map(value => `type-${value}`)]) {
      for (const event of ["input", "change"]) $(`gitlab-todos-${id}`).addEventListener(event, editGitLabTodos);
    }

    for (const [group, values] of [["reason", gitlabTodoReasons], ["type", gitlabTodoTypes]]) {
      const all = $(`gitlab-todos-all-${group === "reason" ? "reasons" : "types"}`);
      all.addEventListener("change", () => {
        for (const value of values) $(`gitlab-todos-${group}-${value}`).checked = all.checked;
        editGitLabTodos();
      });
    }

    for (const field of ["connection", "target", "interval"]) $(`gitlab-${field}`).addEventListener("change", () => editGitLabShared(field));

    $("gitlab-interval").addEventListener("input", () => editGitLabShared("interval"));

    $("gitlab-backfill").addEventListener("change",editGitLabBackfill);

    $("gitlab-backfill-start").addEventListener("change",editGitLabBackfill);

    $("gitlab-backfill-start").addEventListener("input",editGitLabBackfill);

    $("gitlab-save").addEventListener("click", () => changeGitLabSettings("configure"));

    $("gitlab-sync").addEventListener("click", () => changeGitLabSettings("sync"));

    $("gitlab-manage-platforms").addEventListener("click", () => settingsUI.openSettings("platforms"));
  }

  function coordinatorState(ws) {return {revision:ws?.gitlabRevision,sending:ws?.gitlabSending,connected:ws?.gitlabConnected,dirty:ws?.gitlabDirty,
    draft:ws?.gitlabDraft && {platform_id:ws.gitlabDraft.platform_id,target:ws.gitlabDraft.target,enabled:ws.gitlabDraft.enabled}};}
  function coordinatorRemember(ws) {if(ws.gitlabDirty){ws.notificationDrafts.set(ws.notificationScope,{config:structuredClone(ws.gitlabDraft),view:structuredClone(ws.gitlab),conflict:ws.notificationObservationConflict===ws.notificationScope,emptyTypes:ws.eventsEmptyTypes});return true};return false;}
  function coordinatorAcceptList(ws,data,revision,active) {
    ws.gitlabPlatforms=(data.gitlab_platforms || []).map(v=>({...v,provider:"gitlab"}));
    if(active && !ws.notificationToggle && !ws.gitlabSending && revision===ws.gitlabRevision){const next=ws.gitlabPlatforms.find(v=>v.platform_id===ws.notificationPlatformID && sameNotificationTarget(v.config.target,activeNotificationTarget(ws)));if(next)acceptGitLabView(ws,next)}
  }
  function coordinatorReset(ws) {
    stop();ws.gitlabRevision=(ws.gitlabRevision || 0)+1;ws.gitlabSending=false;
    ws.gitlab=null;ws.gitlabDraft=null;ws.events=null;ws.todos=null;ws.gitlabConnected=false;ws.gitlabDirty=false;ws.eventsEmptyTypes=false;ws.gitlabBackfillEditing=false;ws.gitlabError="";ws.gitlabFeedback="";ws.gitlabProjectDirectory=null;
  }
  function coordinatorError(view) {return Object.values(view?.errors || {}).find(Boolean) || view?.events?.target_error_code || view?.todos?.target_error_code || view?.events?.error_code || view?.todos?.error_code || view?.events?.delivery_error_code || view?.todos?.delivery_error_code;}
  function coordinatorDescription(config) {const content=[config.todos?.enabled ? "我的待办" : "",config.events?.enabled ? "项目互动" : ""].filter(Boolean).join("、");return `${config.enabled ? "" : "已暂停 · "}${content || "未选择内容"}`;}
  async function toggleGroupNotification(ws, item, enabled, target=activeNotificationTarget(ws)) {
    if(ws!==workspaceUI.workspaceView || !ws.notificationsConnected || ws.notificationToggle || ws.gitlabSending || ws.messagesSending || roomsUI.managementBusy())return;
    const view=(ws.gitlabPlatforms || []).find(v=>v.platform_id===item.id && sameNotificationTarget(v.config.target,target));
    if(!view || !notificationConfigured(item,view) || notificationWritePending(ws,notificationScopeKey(target,item.id)))return;
    const epoch=state.catalog.service_epoch,scope=ws.notificationScope,key=notificationScopeKey(target,item.id);
    beginNotificationWrite(ws,key);
    const revisionKey="gitlabRevision";ws[revisionKey]=(ws[revisionKey] || 0)+1;
    const revision=ws[revisionKey];
    // A confirmed local total-switch change can advance this draft only when
    // its submitted view exactly matches the draft's original observation.
    const ownDraftObservation=ws.gitlab?.version===view.version && gitlabConfigKey(ws.gitlab.config)===gitlabConfigKey(view.config);
    const current=()=>notificationContextCurrent(ws,scope,epoch) && ws[revisionKey]===revision;
    ws.notificationToggle=item.id;ws.notificationToggleTarget=target;ws.notificationToggleEnabled=enabled;ws.notificationToggleError=null;renderNotifications();
    try {
      const body={service_epoch:epoch,caller:{kind:"human",id:ws.operator},...ws.room,config:{...structuredClone(view.config),enabled,target:notificationRequestTarget(target)}};
      Object.assign(body,{platform_id:item.id,version:view.version});
      const next=await request("/v1/platform/gitlab/notifications/configure",body,undefined,50000);
      if(!current())return;
      if(!sameNotificationTarget(next.config.target,target) || next.config.platform_id!==item.id)throw Error("Notification scope mismatch");
      {
        ws.gitlabPlatforms=[...(ws.gitlabPlatforms || []).filter(v=>notificationScopeKey(v.config.target,v.platform_id)!==key),next];
        if(ws.gitlab?.config.platform_id===item.id && sameNotificationTarget(activeNotificationTarget(ws),target)){
          if(ws.gitlabDirty && ownDraftObservation){ws.gitlab=next;ws.gitlabDraft.enabled=next.config.enabled;}
          acceptGitLabView(ws,next);
        }
      }
    }catch(error){
      if(current())ws.notificationToggleError={key,message:error.code==="request" ? "请先在详情完善接收设置" : error.code==="conflict" ? "设置已变化，请核对后重试" : "结果未确认，请刷新"};
    }finally{
      ws.notificationWrites?.delete(key);
      if(current()){ws[revisionKey]++;ws.notificationToggle=null;await connectionsUI.refreshPlatformState();renderNotifications();}
      else if(ws===workspaceUI.workspaceView)renderNotifications();
    }
  }

  return {
    projectFocus:()=>$("gitlab-project-summary"),
    summary:data=>data.scan ? [`历史检查中（第 ${data.scan.next_page} 页）`] : [],
    channel:"gitlab",supports:item=>(typeof item==="string" ? item : item?.provider)==="gitlab",
    coordinatorState,rememberDraft:coordinatorRemember,acceptList:coordinatorAcceptList,resetScope:coordinatorReset,
    views:ws=>ws?.gitlabPlatforms || [],readFailed:ws=>{ws.gitlabConnected=false},
    configured:view=>!!view?.version || !!view?.events?.subscription_id || !!view?.todos?.subscription_id,
    issue:coordinatorError,pending:view=>Object.values(view?.pending || {}).some(Boolean),description:coordinatorDescription,
    toggle:toggleGroupNotification,
    resetConflict(ws){ws.gitlabDirty=false;ws.eventsEmptyTypes=false;ws.gitlabError=""},
    clearDirty(ws){ws.gitlabDirty=false},
    cancelSelect(ws){if(ws.gitlabSending==="select"){ws.gitlabRevision++;ws.gitlabSending=false}},
    prepareAddition(ws){if(ws.gitlabConnected&&!ws.gitlab?.version){ws.gitlabDraft.enabled=true;ws.gitlabDraft.todos.enabled=true;ws.gitlabDirty=true}},
    mount, render, select, stop,
    dispose() { stop(); disposed=true; },
    config: gitlabConfig, configKey: gitlabConfigKey, accept: acceptGitLabView, change: changeGitLabSettings,
    errorMessage: code => gitlabEventErrors[code],
    manageButton: () => $("gitlab-manage-platforms"),
    saveDisabled: () => $("gitlab-save").disabled,
    setAdditionMode(adding) { for (const id of ["save", "sync-status", "feedback"]) $("gitlab-"+id).hidden=adding; },
    attentionSlot: () => $("gitlab-attention-slot"),
    show(visible) { $("notification-panel-gitlab").hidden = !visible; $("gitlab-manage-platforms").disabled = !workspaceUI.workspaceView; },
    openChannel(channel) { if (["events", "todos"].includes(channel)) $(`gitlab-${channel}-settings`).open = true; },
    discardDraft(ws) { if (ws?.gitlab) { ws.gitlabDraft=gitlabConfig(ws.gitlab.config);ws.gitlabBackfillEditing=false;fillBackfill("gitlab",ws.gitlab.config); } },
  };
}
