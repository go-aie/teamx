import {describeSelectedPollingNotification} from "../platform-contributions.mjs";
import { createPollingNotifications } from "./notification-polling.mjs";
import { agentName } from "../agent-names.mjs";
import { compactViewport } from "../client.mjs";
import { sameService } from "../client.mjs";
import { captureReturnView } from "../view-return.mjs";
import { renderAvatar } from "../avatars.mjs";
import { createNavigationIcon } from "../icons.mjs";
import { beginRead } from "../read-state.mjs";

// Member notification subscriptions, targets and configuration views.
export function createNotifications({ env, membersUI, workspaceUI, runtime, roomsUI, settingsUI, connectionsUI, onboardingUI, layoutUI, scionUI, gitlabUI, larkUI }) {
  const { document, window, Option, setTimeout, clearTimeout, request } = env;
  const { state, $, notice, setSelectOptions } = runtime;

  const polling = createPollingNotifications({env,runtime,workspaceUI,settingsUI,notificationsUI:{notificationScopeKey,notificationWritePending,beginNotificationWrite,renderNotificationPlatforms,renderNotificationSource},roomsUI});

  const larkNotifications = () => larkUI.notifications;
  const larkMessagesDraft = () => larkNotifications()?.draft();
  const larkConfigKey = (...args) => larkNotifications()?.configKey(...args);
  const renderLarkMessages = () => larkNotifications()?.render();
  const stopLarkChatSearch = () => larkNotifications()?.stop();
  const changeLarkMessages = (...args) => larkNotifications()?.change(...args);

  const scionNotifications = () => scionUI.notifications;
  const gitlabNotifications = () => gitlabUI.notifications;
  const gitlabConfigKey = (...args) => gitlabNotifications()?.configKey(...args);
  const acceptGitLabView = (...args) => gitlabNotifications()?.accept(...args);
  const changeGitLabSettings = (...args) => gitlabNotifications()?.change(...args);

  function renderGitLabEvents() {
    renderNotificationPlatforms(); gitlabNotifications()?.render(); renderLarkMessages(); renderNotificationSource();
  }
  let notificationNavigation = 0;
  let notificationOrigin = null;

  function rememberNotificationOrigin(opener) {
    if ($("notification-detail").open) return;
    notificationOrigin = { view: captureReturnView(env, runtime, { opener }), panel: layoutUI.captureMemberPanel(),
      activityHidden: $("activity-dialog").hidden };
    const ws=workspaceUI.workspaceView;
    if(ws && $("activity-dialog").open && !$("activity-dialog").hidden && !ws.notificationReturn)
      ws.notificationReturn={info:{...state.info},member:{...membersUI.activityMember},tab:membersUI.agentTab,platformScroll:$("platforms-member-view").scrollTop,activityScroll:$("activity-dialog").scrollTop,bodyScroll:$("activity-body").scrollTop,policyScroll:$("policy-member-view").scrollTop,scroll:$("inbox-member-view").scrollTop,windowScroll:{left:window.scrollX,top:window.scrollY}};
  }

  const notificationTargetErrors = { no_recipients:"共享收件箱没有有效接收成员，新增采集已暂停。", target_unavailable: "投递目标暂不可用，通知保留在来源积压中。", target_removed: "接收成员已移除，旧积压保留原目标；同名新成员不会继承。", inbox_capacity: "成员收件箱容量已满，新通知保留在来源积压中。" };

  function notificationTarget(config) { const t = config?.target; if(t?.mode==="shared_inbox")return {mode:"shared_inbox",inbox_id:t.inbox_id}; return t?.mode === "inbox" ? { mode: "inbox", agent_id: t.agent_id, membership_id: t.membership_id } : {}; }

  function sameNotificationTarget(a, b) { return JSON.stringify(notificationTarget({target:a})) === JSON.stringify(notificationTarget({target:b})); }

  function memberNotificationTarget(member = membersUI.selectedAgent()) { return member ? {mode:"inbox",agent_id:member.agent_id,membership_id:member.membership_id} : null; }

  function activeNotificationTarget(ws = workspaceUI.workspaceView) { return ws?.notificationTarget || {}; }

  function notificationScopeKey(target, id = "") { return JSON.stringify([state.catalog?.service_epoch,state.info?.service_epoch,notificationTarget({target}), id]); }

  function notificationRequestTarget(target) { return ["inbox","shared_inbox"].includes(target?.mode) ? notificationTarget({target}) : {}; }

  function notificationTargetQuery(target) { if(target?.mode==="shared_inbox")return {target_mode:"shared_inbox",inbox_id:target.inbox_id}; return target?.mode === "inbox" ? {target_mode:"inbox",agent_id:target.agent_id,membership_id:target.membership_id} : {}; }

  function notificationWritePending(ws, key = ws?.notificationScope) { return !!ws?.notificationWrites?.has(key); }

  function beginNotificationWrite(ws, key) { (ws.notificationWrites ||= new Set()).add(key); }

  function notificationContextCurrent(ws, key, epoch) { return ws === workspaceUI.workspaceView && ws.notificationScope === key && state.catalog?.service_epoch === epoch; }

  function rememberNotificationDraft(ws) {
    if (!ws?.notificationScope) return;
    ws.notificationDrafts ||= new Map();
    const messages = ws.notificationChannel === "messages";
    if (messages && ws.messages && ws.larkDirty) ws.notificationDrafts.set(ws.notificationScope, {config:larkMessagesDraft(),view:structuredClone(ws.messages),conflict:ws.notificationObservationConflict===ws.notificationScope,directories:ws.larkChatDirectories});
    else if (!messages && ws.gitlabDirty) ws.notificationDrafts.set(ws.notificationScope, {config:structuredClone(ws.gitlabDraft),view:structuredClone(ws.gitlab),conflict:ws.notificationObservationConflict===ws.notificationScope,emptyTypes:ws.eventsEmptyTypes});
    else ws.notificationDrafts.delete(ws.notificationScope);
  }

  async function loadNotificationSubscriptions(catalog, ws, { current: valid = () => true, onFailure = () => {} } = {}) {
    if (ws !== workspaceUI.workspaceView) return;
    const revisions = {messages:ws.messagesRevision,gitlab:ws.gitlabRevision,scion:ws.scionRevision};
    const read = ws.notificationsRead = (ws.notificationsRead || 0) + 1;
    const scope = ws.notificationScope, context = ws.notificationEpoch;
    const current = () => valid() && ws === workspaceUI.workspaceView && state.catalog?.service_epoch === catalog.service_epoch && read === ws.notificationsRead && context === ws.notificationEpoch;
    const finish = beginRead(env, ws, "notificationsReadState", () => { if (current()) renderGitLabEvents(); });
    let failed = false;
    try {
      const params = new URLSearchParams({service_epoch:catalog.service_epoch,caller_id:ws.operator,...ws.room});
      const data = await request(`/v1/platform/notifications?${params}`);
      if (!valid() || ws !== workspaceUI.workspaceView || state.catalog?.service_epoch !== catalog.service_epoch || read !== ws.notificationsRead || context !== ws.notificationEpoch) return;
      ws.notificationsConnected = true;
      ws.allSubscriptions = data.subscriptions || [];
      ws.retiredSources = data.retired_subscriptions || [];
      ws.larkDefaults = data.lark_defaults;
      if(revisions.scion===ws.scionRevision){ws.scionSources=ws.allSubscriptions.filter(v=>v.provider==="scion");scionNotifications()?.accept(ws);}
      ws.larkSources = ws.allSubscriptions.filter(v=>v.provider === "lark" && v.channel === "messages");
      ws.gitlabPlatforms = data.gitlab_platforms || [];
      if (scope !== ws.notificationScope) return;
      const target = activeNotificationTarget(ws), id = ws.notificationPlatformID;
      if (!ws.notificationToggle && !ws.messagesSending && revisions.messages === ws.messagesRevision) {
        const next=ws.larkSources.find(v=>v.config.platform_id===id && sameNotificationTarget(v.config.target,target));
        if (next) { if(!ws.larkDirty)ws.messages=next; ws.messagesConnected=true; }
      }
      if (!ws.notificationToggle && !ws.gitlabSending && revisions.gitlab === ws.gitlabRevision) {
        const next=ws.gitlabPlatforms.find(v=>v.platform_id===id && sameNotificationTarget(v.config.target,target));
        if(next)acceptGitLabView(ws,next);
      }
    } catch (error) {
      if (!valid() || ws !== workspaceUI.workspaceView || state.catalog?.service_epoch !== catalog.service_epoch || read !== ws.notificationsRead || context !== ws.notificationEpoch) return;
      failed = true; ws.notificationsConnected=false;
      if(scope===ws.notificationScope){ws.gitlabConnected=false;ws.messagesConnected=false;}
      onFailure(error);
    } finally { finish(failed); }
  }

  function notificationLocalTime(value) { return settingsUI.systemTime.local(value); }

  function backfillDraft(prefix) {
    const mode=$(`${prefix}-backfill`).value;
    let start=""; try { start=settingsUI.readTimeInput(`${prefix}-backfill-start`); } catch { /* renderBackfill reports the conversion error. */ }
    return {backfill_seconds:mode==="custom" ? 0 : Number(mode || 0),
      ...(mode==="custom" ? {backfill_start:start} : {})};
  }

  function fillBackfill(prefix, config) {
    $(`${prefix}-backfill`).value=config.backfill_start ? "custom" : String(config.backfill_seconds || 0);
    settingsUI.fillTimeInput(`${prefix}-backfill-start`,config.backfill_start);
  }

  function renderBackfill(prefix, locked, baseline, busy=false) {
    const mode=$(`${prefix}-backfill`).value, start=Date.parse(backfillDraft(prefix).backfill_start || "");
    $(`${prefix}-backfill`).disabled=locked || busy;$(`${prefix}-backfill-start`).disabled=locked || busy;
    $(`${prefix}-backfill`).hidden=locked;$(`${prefix}-backfill-locked`).hidden=!locked;
    $(`${prefix}-backfill-custom`).hidden=locked || mode!=="custom";
    $(`${prefix}-backfill-start`).max=notificationLocalTime(Date.now());
    const time=Date.parse(baseline || "");
    $(`${prefix}-backfill-value`).textContent=Number.isFinite(time) ? settingsUI.formatDate(time) : "首次接收时已确定";
    let conversionError=""; try { settingsUI.readTimeInput(`${prefix}-backfill-start`); } catch(error) { conversionError=error.message; }
    const error=settingsUI.systemTime.error || (mode==="custom" && conversionError) || (mode==="custom" && !Number.isFinite(start) ? "请选择要开始接收消息的日期和时间。" : mode==="custom" && start<=0 ? "请选择 1970 年之后的有效时间。" : mode==="custom" && start>Date.now() ? "起始时间不能晚于当前时间。" : "");
    $(`${prefix}-backfill-help`).textContent=locked ? `更早消息需新建${roomsUI.conversationType()}。` : "首次开启后固定接收起点。";
    notice(`${prefix}-backfill-error`,error);$(`${prefix}-backfill-start`).setAttribute("aria-invalid",String(!!error));
    return error;
  }

  function notificationSyncSummary(data) {
    const date=value=>settingsUI.formatDate(value);
    const parts=[data.last_check ? `最近检查 ${date(data.last_check)}` : data.subscription_id ? (data.config.enabled ? "等待首次检查" : "已暂停") : "尚未开始同步"];
    if(data.pending>0)parts.push(`待投递 ${data.pending}`);
    if(data.retry_at)parts.push(`下次重试 ${date(data.retry_at)}`);
    if(data.scan)parts.push(`历史检查中（第 ${data.scan.next_page} 页）`);
    if(data.gap)parts.push("部分历史消息可能缺失");
    return parts.join(" · ");
  }

  function notificationPlatforms(ws = workspaceUI.workspaceView) { return [...new Map([...(ws?.platforms || []), ...(ws?.larkPlatforms || []),...(ws?.allPlatforms || []).filter(p=>p.supports_notifications===true)].map(p=>[p.id,p])).values()]; }

  function notificationView(ws, item, target = activeNotificationTarget(ws)) {
    return polling.metadata(item) ? ws?.allSubscriptions?.find(v=>v.provider===item.provider && v.channel===polling.metadata(item).channel && v.platform_id===item.id && sameNotificationTarget(v.target,target)) : item.provider === "gitlab" ? ws?.gitlabPlatforms?.find(v => v.platform_id === item.id && sameNotificationTarget(v.config.target,target))
      : item.provider==="scion" ? ws?.scionSources?.find(v=>v.platform_id===item.id && sameNotificationTarget(v.config.target,target))
      : ws?.larkSources?.find(v => v.config.platform_id === item.id && sameNotificationTarget(v.config.target,target));
  }

  function notificationConfigured(item, view) { return item.provider === "gitlab" ? !!view?.version || !!view?.events?.subscription_id || !!view?.todos?.subscription_id : !!view?.subscription_id; }

  function notificationIssue(ws, item, view) {
    const error = view?.target_error_code || (item.provider === "gitlab" ? Object.values(view?.errors || {}).find(Boolean) || view?.events?.target_error_code || view?.todos?.target_error_code || view?.events?.error_code || view?.todos?.error_code || view?.events?.delivery_error_code || view?.todos?.delivery_error_code : view?.error_code || view?.delivery_error_code);
    return ws.notificationsReadState?.failed ? "通知状态暂不可读" : ws.notificationToggleError?.key === notificationScopeKey(view?.config.target,item.id) ? ws.notificationToggleError.message
      : error ? notificationTargetErrors[error] || gitlabNotifications()?.errorMessage(error) || "通知需处理，请查看详情"
      : item.validation?.status !== "valid" ? "账号需要核验" : item.provider === "gitlab" && Object.values(view?.pending || {}).some(Boolean) ? "部分通知等待应用" : "";
  }

  function notificationDescription(config,provider) {
    const native=config && describeSelectedPollingNotification(provider,config);if(native)return native;
    if (!config) return "设置接收";
    if(config.schema && config.interval_seconds)return `${config.enabled ? "" : "已暂停 · "}账号更新 · 每 ${config.interval_seconds} 秒检查`;
    if(config.repository)return `${config.enabled ? "" : "已暂停 · "}${config.repository} · Issue 新建`;
    const content = config.todos || config.events ? [config.todos?.enabled ? "我的待办" : "", config.events?.enabled ? "项目互动" : ""].filter(Boolean).join("、")
      : [config.private?.enabled ? config.private.scope === "all" ? "全部人员私聊" : "指定私聊" : "", config.groups?.enabled ? `${config.groups.scope === "all" ? "全部群聊" : "指定群聊"} · ${config.groups.message_mode === "all" ? "全部消息" : [config.groups.at_me ? "@我" : "",config.groups.at_all ? "@所有人" : ""].filter(Boolean).join("、")}` : ""].filter(Boolean).join("、");
    return `${config.enabled ? "" : "已暂停 · "}${content || "未选择内容"}`;
  }

  function notificationRow(ws, item, target, editable = false) {
    const view=notificationView(ws,item,target) || {config:{}}, row=document.createElement("div"), detail=document.createElement("button");
    row.className="notification-source-row";row.dataset.platformId=item.id;row.dataset.membershipId=target.membership_id || "";
    detail.type="button";detail.className="notification-source";detail.dataset.provider=item.provider;
    detail.setAttribute("aria-controls","notification-detail");detail.setAttribute("aria-label",`${item.name} 通知详情`);
    const avatar=document.createElement("span"),label=document.createElement("span"),title=document.createElement("strong"),summary=document.createElement("small"),arrow=editable ? null : document.createElement("button");
    renderAvatar(document,avatar,{kind:"integration",id:item.id,provider:item.provider});avatar.setAttribute("aria-hidden","true");
    label.className="notification-source-name";title.textContent=item.name;summary.textContent=notificationDescription(view.config,item.provider);label.append(title,summary);detail.append(avatar,label);
    if(arrow){arrow.type="button";arrow.className="notification-source-arrow";arrow.append(createNavigationIcon(document));arrow.setAttribute("aria-label",`${item.name} 通知详情`);arrow.title=`${item.name} 通知详情`;}
    const open=opener=>membersUI.openMemberPlatform(opener,item,target);
    detail.addEventListener("click",()=>open(detail));if(arrow)arrow.addEventListener("click",()=>open(arrow));
    const toggle=document.createElement("input");toggle.type="checkbox";toggle.className="notification-switch";
    toggle.checked=ws.notificationToggle===item.id && sameNotificationTarget(ws.notificationToggleTarget,target) ? ws.notificationToggleEnabled : !!view.config.enabled;
    toggle.setAttribute("role","switch");toggle.setAttribute("aria-label",`${item.name} 接收通知`);
    toggle.disabled=notificationWritePending(ws,notificationScopeKey(target,item.id)) || !state.catalogConnected || !ws.notificationsConnected || !!ws.notificationToggle || !!ws.gitlabSending || !!ws.messagesSending || roomsUI.managementBusy();
    toggle.addEventListener("change",()=>notificationConfigured(item,notificationView(ws,item,target)) ? togglePlatformNotification(ws,item,toggle.checked,target) : item.provider==="scion" ? openNotificationSource(toggle,"workitems",item.id,target) : polling.metadata(item) ? openNotificationSource(toggle,"polling",item.id,target) : onboardingUI.initializeMemberNotifications(item,target,toggle.checked));
    const issue=document.createElement("p");issue.className="notification-source-issue";issue.setAttribute("role","status");issue.textContent=notificationIssue(ws,item,view);issue.hidden=!issue.textContent;
    row.append(detail,toggle,...(arrow ? [arrow] : []),issue);return row;
  }

  function renderNotificationPlatforms() {
    const ws=workspaceUI.workspaceView;
    membersUI.renderMemberPlatforms();
    renderSharedInbox();
    const orphanViews=[...(ws?.gitlabPlatforms || []),...(ws?.larkSources || []),...(ws?.scionSources || []),...(ws?.allSubscriptions || []).filter(v=>polling.metadata({provider:v.provider}))].filter(v=>v.config.target?.mode==="inbox" && !state.members.some(m=>sameNotificationTarget(memberNotificationTarget(m),v.config.target)));
    $("notification-orphans").hidden=!orphanViews.length;
    $("notification-orphan-items").replaceChildren(...orphanViews.map(v=>{
      const id=v.platform_id || v.config.platform_id;
      const item=notificationPlatforms(ws).find(p=>p.id===id) || {id,name:"原平台暂不可用",provider:v.provider || "gitlab",supports_notifications:v.provider==="scion"};
      const row=notificationRow(ws,item,v.config.target);
      row.children[0].children[1].children[0].textContent=`${v.config.target.agent_id} · ${item.name}`;
      row.children[0].children[1].children[1].textContent="成员已移除 · 查看诊断";
      return row;
    }));
  }

  function setNotificationPicker(open) {
    $("member-notification-add-picker").hidden=!open;
    $("member-notification-add-toggle").setAttribute("aria-expanded",String(open));
    membersUI.renderMemberPlatforms();
    if(open)$("member-notification-add-search").focus({preventScroll:true});
  }

  async function togglePlatformNotification(ws, item, enabled, target=activeNotificationTarget(ws)) {
    if(ws!==workspaceUI.workspaceView || !ws.notificationsConnected || ws.notificationToggle || ws.gitlabSending || ws.messagesSending || roomsUI.managementBusy())return;
    const view=notificationView(ws,item,target);if(polling.metadata(item))return polling.toggle(ws,item,target,view,enabled);if(item.provider==="scion")return scionNotifications()?.change("configure",{view,enabled,target});if(!notificationConfigured(item,view) || notificationWritePending(ws,notificationScopeKey(target,item.id)))return;
    const epoch=state.catalog.service_epoch,scope=ws.notificationScope,gitlab=item.provider==="gitlab",key=notificationScopeKey(target,item.id);
    beginNotificationWrite(ws,key);
    const revisionKey=gitlab ? "gitlabRevision" : "messagesRevision";ws[revisionKey]=(ws[revisionKey] || 0)+1;
    const revision=ws[revisionKey];
    // A confirmed local total-switch change can advance this draft only when
    // its submitted view exactly matches the draft's original observation.
    const ownDraftObservation=gitlab
      ? ws.gitlab?.version===view.version && gitlabConfigKey(ws.gitlab.config)===gitlabConfigKey(view.config)
      : ws.messages?.subscription_id===view.subscription_id && ws.messages?.subscription_version===view.subscription_version && larkConfigKey(ws.messages.config)===larkConfigKey(view.config);
    const current=()=>notificationContextCurrent(ws,scope,epoch) && ws[revisionKey]===revision;
    ws.notificationToggle=item.id;ws.notificationToggleTarget=target;ws.notificationToggleEnabled=enabled;ws.notificationToggleError=null;renderGitLabEvents();
    try {
      const body={service_epoch:epoch,caller:{kind:"human",id:ws.operator},...ws.room,config:{...structuredClone(view.config),enabled,target:notificationRequestTarget(target)}};
      if(gitlab)Object.assign(body,{platform_id:item.id,version:view.version});
      else Object.assign(body,{provider:"lark",channel:"messages",subscription_id:view.subscription_id,subscription_version:view.subscription_version});
      const next=await request(gitlab ? "/v1/platform/gitlab/notifications/configure" : "/v1/platform/notifications/configure",body,undefined,50000);
      if(!current())return;
      if(!sameNotificationTarget(next.config.target,target) || next.config.platform_id!==item.id)throw Error("Notification scope mismatch");
      if(gitlab){
        ws.gitlabPlatforms=[...(ws.gitlabPlatforms || []).filter(v=>notificationScopeKey(v.config.target,v.platform_id)!==key),next];
        if(ws.gitlab?.config.platform_id===item.id && sameNotificationTarget(activeNotificationTarget(ws),target)){
          if(ws.gitlabDirty && ownDraftObservation){ws.gitlab=next;ws.gitlabDraft.enabled=next.config.enabled;}
          acceptGitLabView(ws,next);
        }
      } else {
        ws.larkSources=[...(ws.larkSources || []).filter(v=>notificationScopeKey(v.config.target,v.config.platform_id)!==key),next];
        if(ws.messages?.config.platform_id===item.id && sameNotificationTarget(activeNotificationTarget(ws),target) && (!ws.larkDirty || ownDraftObservation)){ws.messages=next;larkNotifications()?.setEnabled(next.config.enabled);}
      }
    }catch(error){
      if(current())ws.notificationToggleError={key,message:error.code==="request" ? "请先在详情完善接收设置" : error.code==="conflict" ? "设置已变化，请核对后重试" : "结果未确认，请刷新"};
    }finally{
      ws.notificationWrites?.delete(key);
      if(current()){ws[revisionKey]++;ws.notificationToggle=null;await connectionsUI.refreshPlatformState();renderGitLabEvents();}
      else if(ws===workspaceUI.workspaceView)renderGitLabEvents();
    }
  }

  let notificationFocus = null;

  function renderContextViews() {
    const loading = $("direct-settings-loading");
    const availability = roomsUI.conversationAvailability();
    loading.hidden = (!availability && !roomsUI.isDirect()) || $("activity-dialog").open || $("notification-detail").open;
    loading.textContent = availability ? `${availability.title} 请在会话中查看状态。`
      : state.recovering ? "正在重新连接，设置就绪后会自动显示。" : "正在读取助理设置…";
    $("member-list-view").dataset.unavailable = String(!!availability);
    $("member-list-view").hidden = $("activity-dialog").open || $("notification-detail").open;
    $("member-list-view").inert = $("member-list-view").hidden || !layoutUI.membersPanelOpen();
    $("member-list-view").setAttribute("aria-hidden", String($("member-list-view").inert));
  }

  function renderNotificationSource() {
    const ws = workspaceUI.workspaceView, messages = ws?.notificationChannel === "messages", workitems=ws?.notificationChannel==="workitems";
    const id = ws?.notificationPlatformID || (messages ? ws?.messages?.config.platform_id : ws?.gitlabDraft?.platform_id);
    const item = (activeNotificationTarget(ws).mode==="shared_inbox" ? notificationPlatforms(ws) : membersUI.memberPlatformItems(ws)).find(p => p.id === id), view = item && notificationView(ws, item);
    const target=activeNotificationTarget(ws),member=state.members.find(m=>sameNotificationTarget(memberNotificationTarget(m),target));
    const name=target.mode==="shared_inbox" ? "共享项目" : member ? agentName(member) : target.agent_id || "";
    $("notification-title").textContent=`${name} · ${item?.name || membersUI.memberPlatformItems(ws).find(p=>p.id===id)?.name || (messages ? "飞书" : "GitLab")} 设置`;
    let instance="";try{instance=item?.provider==="gitlab" ? new URL(item.url).host : "";}catch{instance=item?.url || "";}
    $("notification-account").textContent=item ? [item.validation?.username ? `@${item.validation.username}` : "账号待核验",instance].filter(Boolean).join(" · ") : "";
    $("notification-account").title=item?.url || "";
    const attentionSlot = workitems ? scionNotifications()?.attentionSlot() : (messages ? larkNotifications()?.attentionSlot() : gitlabNotifications()?.attentionSlot());
    (attentionSlot || $("notification-body-attention")).append($("notification-attention"));
    if(target.mode==="shared_inbox")$("notification-attention").hidden=true; else membersUI.renderInputAttention(item,target,$("notification-attention"));
    $("notification-destination").textContent=target.agent_id ? `接收助理：${name}${member ? "" : "（原成员已移除）"}` : "";
    const matches=workitems ? !!ws?.scion && ws.scion.key===ws.notificationScope : !!id && (messages ? ws?.messages?.config.platform_id : ws?.gitlabDraft?.platform_id)===id && sameNotificationTarget(messages ? ws?.messages?.config.target : ws?.gitlabDraft?.target,target);
    const connected=(ws?.notificationChannel==="polling" ? ws.notificationsConnected : matches && (workitems ? ws?.notificationsConnected : messages ? ws?.messagesConnected : ws?.gitlabConnected) ) && !ws?.notificationHistory;
    const reading=ws?.notificationDetailReadState;
    const unavailable=!reading?.pending && !connected;
    $("notification-detail").setAttribute("aria-busy",String(!!reading?.pending));
    larkNotifications()?.show(messages && connected);gitlabNotifications()?.show(ws?.notificationChannel!=="polling" && !messages && !workitems && connected);scionNotifications()?.show();
    notice("notification-notice",ws?.notificationHistory || (reading?.pending ? reading.slow ? "正在读取通知设置…" : "" : unavailable ? "通知状态暂不可读，请刷新。" : item && item.validation?.status!=="valid" ? "账号需要核验，请在管理平台中处理。" : ""));
    $("notification-reload").hidden=!unavailable || !!ws?.notificationHistory;
    const configured=item && notificationConfigured(item,view),enabled=configured ? !!view.config.enabled : messages ? !!ws?.messages?.config.enabled : !!ws?.gitlabDraft?.enabled;
    const toolsOnly=ws?.notificationChannel==="tools",history=!!ws?.notificationHistory;
    if(toolsOnly || history || !connected)$("notification-attention").hidden=true;
    $("notification-destination").hidden=toolsOnly || history;
    const status=!connected || toolsOnly || history ? "" : configured && !enabled ? "通知已暂停" : !configured ? "尚未开启通知" : "";
    notice("notification-enabled-state",status);
    notice("notification-toggle-error",ws?.notificationToggleError?.key===notificationScopeKey(target,id) ? ws.notificationToggleError.message : "");
    $("close-notification").setAttribute("aria-label","返回");$("close-notification").title="返回";
    if(history){$("notification-title").textContent="通知来源诊断";$("notification-account").textContent="";$("notification-destination").textContent="";}
    if(toolsOnly){larkNotifications()?.show(false);gitlabNotifications()?.show(false);notice("notification-notice","此平台暂无可调整的配置，工具启停请返回平台列表。");$("notification-reload").hidden=true;}

    polling.render(item,target,view);
    onboardingUI.renderMemberPlatformAddition();renderContextViews();
  }

  async function openNotificationSource(opener, channel, platformID, target) {
    const ws=workspaceUI.workspaceView;if(!ws || !platformID || !["inbox","shared_inbox"].includes(target?.mode))return;
    rememberNotificationOrigin(opener);
    const navigation=++notificationNavigation;
    const epoch=state.catalog?.service_epoch,opening=ws.notificationOpen=(ws.notificationOpen || 0)+1;
    rememberNotificationDraft(ws);
    const key=notificationScopeKey(target,platformID),same=ws.notificationScope===key;
    notificationFocus=opener;
    ws.notificationTarget=structuredClone(target);ws.notificationScope=key;ws.notificationChannel=channel==="polling" ? "polling" : channel==="workitems" ? "workitems" : channel==="messages" ? "messages" : channel==="tools" ? "tools" : "gitlab";ws.notificationPlatformID=platformID;ws.notificationHistory="";
    if(!same){
      stopLarkChatSearch();gitlabNotifications()?.stop();ws.gitlabRevision=(ws.gitlabRevision || 0)+1;ws.messagesRevision=(ws.messagesRevision || 0)+1;
      ws.gitlabSending=false;ws.messagesSending=false;ws.notificationToggle=null;ws.notificationToggleError=null;ws.notificationObservationConflict=null;
      ws.gitlab=null;ws.gitlabDraft=null;ws.events=null;ws.todos=null;ws.messages=null;ws.gitlabConnected=false;ws.messagesConnected=false;
      ws.gitlabDirty=false;ws.larkDirty=false;ws.eventsEmptyTypes=false;ws.gitlabBackfillEditing=false;ws.gitlabError="";ws.gitlabFeedback="";ws.messagesError="";ws.messagesFeedback="";ws.larkChatDirectories=null;ws.gitlabProjectDirectory=null;
    }
    $("activity-dialog").hidden=true;membersUI.activity.close();layoutUI.showNotificationDetail();
    if(!$("notification-detail").open)$("notification-detail").show();
    const finish=beginRead(env,ws,"notificationDetailReadState",()=>{
      if(notificationContextCurrent(ws,key,epoch) && opening===ws.notificationOpen && navigation===notificationNavigation)renderNotificationSource();
    });
    try {
      renderGitLabEvents();
      await workspaceUI.loadWorkspacePlatforms();
      if(!notificationContextCurrent(ws,key,epoch) || opening!==ws.notificationOpen || navigation!==notificationNavigation)return;
      if(channel==="tools"){renderNotificationSource();return;}
      // Lark entry and a reused GitLab view observe current subscriptions,
      // including switches within an already open dialog. A new GitLab view
      // obtains its authoritative detail below, preserving the loading gate.
      if(channel==="polling" || channel==="messages" || channel==="workitems" || same && ws.gitlabConnected)await runtime.observe("notifications");
      if(!notificationContextCurrent(ws,key,epoch) || opening!==ws.notificationOpen || navigation!==notificationNavigation)return;
      if(channel==="polling"){renderNotificationSource();}
      else if(channel==="workitems"){scionNotifications()?.select(ws,platformID,target);}
      else if(channel==="messages"){
        if(!same)larkNotifications()?.select(ws,platformID,ws.notificationDrafts?.get(key));
        ws.messagesConnected=!!ws.notificationsConnected;
      }else if(!same || !ws.gitlabConnected){
        await gitlabNotifications()?.select(ws,platformID,target,()=>navigation===notificationNavigation);
      }
      if(!notificationContextCurrent(ws,key,epoch) || opening!==ws.notificationOpen || navigation!==notificationNavigation)return;
      gitlabNotifications()?.openChannel(channel);
      renderGitLabEvents();$("notification-title").focus();
      if(compactViewport(window))$("notification-detail").scrollIntoView({block:"start"});
    } finally { finish(channel!=="tools" && !(["polling","workitems"].includes(channel) ? ws.notificationsConnected : channel==="messages" ? ws.messagesConnected : ws.gitlabConnected)); }
  }

  async function openNotificationMessage(opener, source) {
    const ws=workspaceUI.workspaceView,epoch=state.catalog?.service_epoch,navigation=++notificationNavigation;if(!ws)return;
    const showHistory=message=>{
      if(ws!==workspaceUI.workspaceView || state.catalog?.service_epoch!==epoch || navigation!==notificationNavigation)return;
      rememberNotificationOrigin(opener);
      ws.notificationHistory=message;ws.notificationPlatformID=source?.platform_id || "";notificationFocus=opener;
      $("activity-dialog").hidden=true;membersUI.activity.close();layoutUI.showNotificationDetail();
      $("notification-detail").show();renderNotificationSource();$("notification-title").focus();
    };
    if(!source?.subscription_id || !source?.provider || !source?.channel){showHistory("此历史消息缺少完整来源身份，无法唯一定位原配置。");return;}
    try{
      const params=new URLSearchParams({service_epoch:epoch,caller_id:ws.operator,...ws.room,provider:source.provider,channel:source.channel,subscription_id:source.subscription_id,...(source.platform_id ? {platform_id:source.platform_id} : {})});
      const data=await request(`/v1/platform/notifications?${params}`);
      if(ws!==workspaceUI.workspaceView || state.catalog?.service_epoch!==epoch || navigation!==notificationNavigation)return;
      const views=[...(data.subscriptions || []),...(data.retired_subscriptions || [])];
      const exact=views.filter(v=>v.subscription_id===source.subscription_id && v.provider===source.provider && v.channel===source.channel && (!source.platform_id || v.platform_id===source.platform_id));
      if(exact.length!==1){showHistory("无法唯一定位此消息的原订阅；请检查来源诊断。");return;}
      const original=exact[0];
      if(source.instance && (original.instance || original.account?.instance)!==source.instance){showHistory("原订阅的实例身份与消息不匹配，请检查历史来源。");return;}
      if(original.retired){showHistory(`此消息来自已退役订阅 ${original.subscription_id}；原目标和历史消息保持不变。${notificationSyncSummary(original)}`);return;}
      await openNotificationSource(opener,source.channel==="messages" ? "messages" : source.channel,original.platform_id,original.target || original.config.target);
    }catch{showHistory("原订阅暂不可读或身份不匹配，未打开其他成员的设置。");}
  }

  async function reloadNotifications() {
    const ws=workspaceUI.workspaceView,id=ws?.notificationPlatformID,channel=ws?.notificationChannel,target=structuredClone(activeNotificationTarget(ws)),scope=ws?.notificationScope,navigation=notificationNavigation;
    // Only this explicit read after a conflict discards the old draft and its
    // observation. Periodic refresh and scope navigation preserve both.
    if(ws?.notificationObservationConflict===scope){
      ws.notificationDrafts?.delete(scope);ws.notificationObservationConflict=null;
      ws.larkDirty=false;ws.larkFilled=null;ws.larkRestore=null;ws.gitlabDirty=false;ws.eventsEmptyTypes=false;
      ws.messagesError="";ws.gitlabError="";
    }
    await connectionsUI.refreshPlatformState();
    if(ws!==workspaceUI.workspaceView || ws.notificationScope!==scope || navigation!==notificationNavigation)return;
    if(ws.notificationsConnected)ws.notificationToggleError=null;
    if($("notification-detail").open && id)await openNotificationSource(notificationFocus,channel,id,target);
    renderGitLabEvents();
  }

  function invalidateNavigation() { notificationNavigation++; stopLarkChatSearch(); scionNotifications()?.stop(); gitlabNotifications()?.stop(); }

  function currentSource() {
    const target = activeNotificationTarget();
    return { target, platformID: workspaceUI.workspaceView?.notificationPlatformID,
      memberAvailable: state.members.some(member => member.membership_id === target.membership_id) };
  }

  function renderSharedInbox() {
    const ws=workspaceUI.workspaceView, panel=$("shared-inbox-settings");
    panel.hidden=roomsUI.isDirect(); if(!ws || !panel.open)return;
    const view=ws.sharedInbox;
    $("shared-inbox-save").disabled=!!ws.sharedInboxBusy || !view || !state.catalogConnected;
    $("shared-inbox-feedback").textContent=ws.sharedInboxError || (ws.sharedInboxBusy ? "正在处理…" : "");
    const selected=ws.sharedDraftMembers || new Set((view?.grants || []).filter(g=>["active","joining"].includes(g.status)).map(g=>g.membership_id));
    ws.sharedDraftMembers=selected;
    $("shared-inbox-members").replaceChildren(...state.members.map(member=>{
      const label=document.createElement("label"),input=document.createElement("input");label.className="workspace-check";input.type="checkbox";input.value=member.membership_id;input.checked=selected.has(member.membership_id);input.disabled=!!ws.sharedInboxBusy;
      input.addEventListener("change",()=>input.checked ? selected.add(member.membership_id) : selected.delete(member.membership_id));label.append(input,document.createTextNode(agentName(member)));return label;
    }));
    const active=(view?.grants || []).filter(g=>g.status==="active");
    $("shared-inbox-platforms").replaceChildren(...notificationPlatforms(ws).filter(item=>item.provider==="gitlab").map(item=>{
      const button=document.createElement("button");button.type="button";button.className="text-button";button.textContent=`${item.name} · 选择项目`;button.disabled=!active.length || !!ws.sharedInboxBusy;
      button.addEventListener("click",()=>openNotificationSource(button,"gitlab",item.id,{mode:"shared_inbox",inbox_id:"project"}));return button;
    }));
    const blocked=(view?.blocked_members || []).map(id=>{const m=state.members.find(m=>m.membership_id===id);return m ? agentName(m) : "待结清成员";});
    $("shared-inbox-status").textContent=!view ? "" : !active.length ? "请先选择接收成员；无接收成员时暂停采集。" : `保留 ${view.records} 条 · ${Math.ceil(view.bytes/1024)} KiB${blocked.length ? ` · 等待 ${blocked.join("、")} ${Object.values(view.blocked_reasons || {}).includes("evidence_unavailable") ? "恢复消费证据" : "阅读或过期跳过"}` : ""}${view.protections ? ` · ${view.protections} 页等待交付确认` : ""}${view.reclamation_reason==="retention" ? " · 保留期未到" : ["source_unknown","source_held"].includes(view.reclamation_reason) ? " · 等待来源释放证据" : ""}${view.capacity_full ? " · 容量已满，来源积压等待空间释放" : ""}`;
    $("shared-inbox-preview").replaceChildren(...(view?.entries || []).map(entry=>{const p=document.createElement("p");p.textContent=entry.item?.text || entry.text || "";return p;}));
  }
  async function loadSharedInbox(save=false) {
    const ws=workspaceUI.workspaceView;if(!ws || ws.sharedInboxBusy)return;
    const epoch=state.catalog?.service_epoch,room={...ws.room};ws.sharedInboxBusy=true;ws.sharedInboxError="";renderSharedInbox();
    const current=()=>ws===workspaceUI.workspaceView && epoch===state.catalog?.service_epoch;
    try {
      const query=new URLSearchParams({service_epoch:epoch,caller_id:ws.operator,...room});
      const body=save ? {service_epoch:epoch,caller:{kind:"human",id:ws.operator},...room,version:ws.sharedInbox?.version || 0,members:state.members.filter(m=>ws.sharedDraftMembers?.has(m.membership_id)).map(m=>({...room,agent_id:m.agent_id,membership_id:m.membership_id}))} : undefined;
      const view=await request(save ? "/v1/rooms/shared-inbox" : `/v1/rooms/shared-inbox?${query}`,body);
      if(current()){ws.sharedInbox=view;ws.sharedDraftMembers=new Set(view.grants.filter(g=>["active","joining"].includes(g.status)).map(g=>g.membership_id));}
    }catch(error){if(current())ws.sharedInboxError=error.code==="conflict" ? "接收设置已变化，请刷新后重试。" : error.code==="busy" ? "有读页正在等待确认，请结清后刷新。" : "共享收件箱暂不可用，请刷新重试。";}
    finally{if(current()){ws.sharedInboxBusy=false;renderSharedInbox();}}
  }
  function mount() {
    $("shared-inbox-settings").addEventListener("toggle",()=>{if($("shared-inbox-settings").open)void loadSharedInbox();});
    $("shared-inbox-refresh").addEventListener("click",()=>loadSharedInbox());
    $("shared-inbox-save").addEventListener("click",()=>loadSharedInbox(true));
    $("member-notification-add-toggle").addEventListener("click",()=>setNotificationPicker($("member-notification-add-picker").hidden));
    $("member-notification-add-search").addEventListener("input",membersUI.renderMemberPlatforms);
    $("member-notification-add-picker").addEventListener("keydown",event=>{
      if(event.key!=="Escape")return;
      event.preventDefault();event.stopPropagation?.();setNotificationPicker(false);$("member-notification-add-toggle").focus();
    });

    $("close-notification").addEventListener("click", () => $("notification-detail").close());

    $("notification-detail").addEventListener("close",()=>{
      if($("notification-detail").open)return;
      polling.dispose();
      const origin=notificationOrigin;notificationOrigin=null;
      notificationNavigation++;
      const ws=workspaceUI.workspaceView,back=ws?.notificationReturn;
      if(ws){ws.notificationOpen=(ws.notificationOpen || 0)+1;if(ws.gitlabSending==="select"){ws.gitlabRevision++;ws.gitlabSending=false;}}
      if(ws?.notificationAddition){
        ws.notificationDrafts?.delete(ws.notificationAddition.key);ws.gitlabDirty=false;ws.larkDirty=false;
        if(ws.notificationAddition.v)ws.notificationAddition.v.addition=null;
        gitlabNotifications()?.discardDraft(ws);
        ws.larkFilled=null;ws.larkRestore=null;
      }else rememberNotificationDraft(ws);
      stopLarkChatSearch(); scionNotifications()?.stop(); gitlabNotifications()?.stop();
      $("activity-dialog").hidden=false;
      if(ws){ws.notificationReturn=null;ws.notificationAddition=null;}
      if(back && sameService(state.info,back.info) && membersUI.selectedAgent()?.membership_id===back.member.membership_id && $("activity-dialog").open){
        (notificationFocus?.isConnected ? notificationFocus : $(`agent-tab-${membersUI.agentTab}`)).focus({preventScroll:true});
        $("platforms-member-view").scrollTop=back.platformScroll;
        if(back.tab==="activity" && membersUI.agentTab==="activity")void membersUI.activity.select({...membersUI.selectedAgent(),info:state.info}).then(()=>{if($("activity-dialog").open && membersUI.selectedAgent()?.membership_id===back.member.membership_id && membersUI.agentTab==="activity")$("activity-body").scrollTop=back.bodyScroll;});
        $("activity-dialog").scrollTop=back.activityScroll;$("activity-body").scrollTop=back.bodyScroll;$("policy-member-view").scrollTop=back.policyScroll;
        $("inbox-member-view").scrollTop=back.scroll;
        window.scrollTo?.(back.windowScroll);
      }else if(!$("activity-dialog").open && !$("workspace-dialog").open)(notificationFocus?.isConnected ? notificationFocus : $("room-menu-label")).focus();
      notificationFocus=null;onboardingUI.renderMemberPlatformAddition();renderContextViews();
      if(origin?.view.current()) {
        $("activity-dialog").hidden=origin.activityHidden;
        origin.panel();origin.view.restore($("room-menu-label"));
      }
    });

    $("notification-detail").addEventListener("keydown", event => {
      if (event.key === "Escape") {
        if (event.defaultPrevented || event.target?.closest?.("select:open")) return;
        event.preventDefault(); $("notification-detail").close();
      }
    });

    $("notification-reload").addEventListener("click",reloadNotifications);


    $("member-notification-list-reload").addEventListener("click",reloadNotifications);


  }

  return {
    mount,
    pollingSettings: item=>polling.metadata(item),
    platformManageButton: channel => channel === "messages" ? larkNotifications()?.manageButton() || $("notification-title") : gitlabNotifications()?.manageButton() || $("notification-title"),
    notificationTarget, activeNotificationTarget, notificationRequestTarget, notificationTargetQuery,
    notificationWritePending, notificationContextCurrent, notificationTargetErrors,
    backfillDraft, fillBackfill, renderBackfill, notificationSyncSummary,
    invalidateNavigation,
    currentSource,
    stopLarkChatSearch,
    loadNotificationSubscriptions,
    renderNotificationPlatforms,
    renderNotificationSource,
    notificationPlatforms,
    notificationConfigured,
    notificationView,
    memberNotificationTarget,
    notificationRow,
    notificationDescription,
    notificationIssue,
    sameNotificationTarget,
    openNotificationSource,
    renderGitLabEvents,
    renderContextViews,
    openNotificationMessage,
    setNotificationPicker,
    notificationScopeKey,
    beginNotificationWrite,
    changeLarkMessages,
    changeGitLabSettings
  };
}
