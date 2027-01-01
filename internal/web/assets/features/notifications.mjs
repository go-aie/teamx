import {describeSelectedPollingNotification} from "../platform-contributions.mjs";
import { createPollingNotifications } from "./notification-polling.mjs";
import { agentName } from "../agent-names.mjs";
import { compactViewport } from "../client.mjs";
import { sameService } from "../client.mjs";
import { captureReturnView } from "../view-return.mjs";
import { renderAvatar } from "../avatars.mjs";
import { createNavigationIcon } from "../icons.mjs";
import { beginRead, transientReadFailure } from "../read-state.mjs";

// Member notification subscriptions, targets and configuration views.
export function createNotifications({ env, membersUI, workspaceUI, runtime, roomsUI, settingsUI, connectionsUI, onboardingUI, layoutUI, repositoryUI, sourceUI, profileUI }) {
  const { document, window, Option, setTimeout, clearTimeout, request } = env;
  const { state, $, notice, setSelectOptions } = runtime;

  const polling = createPollingNotifications({env,runtime,workspaceUI,settingsUI,onboardingUI,notificationsUI:{notificationPlatforms,notificationScopeKey,notificationWritePending,beginNotificationWrite,renderNotificationPlatforms,renderNotificationSource},roomsUI});

  const larkNotifications = () => profileUI.notifications;
  const rangeMessagesDraft = () => larkNotifications()?.draft();
  const rangeConfigKey = (...args) => larkNotifications()?.configKey(...args);
  const renderRangeMessages = () => larkNotifications()?.render();
  const stopRangeChatSearch = () => { for (const settings of profileUI.all()) settings.notifications?.stop(); };
  const changeRangeMessages = (...args) => larkNotifications()?.change(...args);

  const repositoryNotifications = () => repositoryUI.notifications;
  const sourceNotifications = () => sourceUI.notifications;
  const sourceConfigKey = (...args) => sourceNotifications()?.configKey(...args);
  const acceptSourceView = (...args) => sourceNotifications()?.accept(...args);
  const changeSourceSettings = (...args) => sourceNotifications()?.change(...args);

  function renderNotifications() {
    renderNotificationPlatforms(); sourceNotifications()?.render(); renderRangeMessages(); renderNotificationSource();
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
    if (messages && ws.messages && ws.rangeDirty) ws.notificationDrafts.set(ws.notificationScope, {config:rangeMessagesDraft(),view:structuredClone(ws.messages),conflict:ws.notificationObservationConflict===ws.notificationScope,directories:ws.rangeChatDirectories});
    else if (!messages && sourceNotifications()?.rememberDraft(ws)) {}
    else ws.notificationDrafts.delete(ws.notificationScope);
  }

  async function loadNotificationSubscriptions(catalog, ws, { current: valid = () => true, onFailure = () => {} } = {}) {
    if (ws !== workspaceUI.workspaceView) return;
    const revisions = {messages:ws.messagesRevision,source:sourceNotifications()?.coordinatorState(ws).revision,repository:ws.repositoryRevision};
    const read = ws.notificationsRead = (ws.notificationsRead || 0) + 1;
    const scope = ws.notificationScope, context = ws.notificationEpoch;
    const current = () => valid() && ws === workspaceUI.workspaceView && state.catalog?.service_epoch === catalog.service_epoch && read === ws.notificationsRead && context === ws.notificationEpoch;
    const finish = beginRead(env, ws, "notificationsReadState", () => { if (current()) renderNotifications(); });
    let failed = false;
    try {
      const params = new URLSearchParams({service_epoch:catalog.service_epoch,caller_id:ws.operator,...ws.room});
      const data = await request(`/v1/platform/notifications?${params}`);
      if (!valid() || ws !== workspaceUI.workspaceView || state.catalog?.service_epoch !== catalog.service_epoch || read !== ws.notificationsRead || context !== ws.notificationEpoch) return;
      ws.notificationsConnected = true;
      ws.allSubscriptions = data.subscriptions || [];
      ws.retiredSources = data.retired_subscriptions || [];
      for (const settings of profileUI.all()) settings.notifications?.acceptList(ws,data);
      if(revisions.repository===ws.repositoryRevision){ws.repositorySources=ws.allSubscriptions.filter(v=>repositoryUI.supports?.(v));for (const settings of repositoryUI.all()) settings.notifications?.accept(ws);}

      sourceNotifications()?.acceptList(ws,data,revisions.source,scope===ws.notificationScope);
      if (scope !== ws.notificationScope) return;
      const target = activeNotificationTarget(ws), id = ws.notificationPlatformID;
      if (!ws.notificationToggle && !ws.messagesSending && revisions.messages === ws.messagesRevision) {
        const next=ws.rangeSources?.find(v=>v.config.platform_id===id && sameNotificationTarget(v.config.target,target));
        if (next) { if(!ws.rangeDirty)ws.messages=next; ws.messagesConnected=true; }
      }

    } catch (error) {
      if (!valid() || ws !== workspaceUI.workspaceView || state.catalog?.service_epoch !== catalog.service_epoch || read !== ws.notificationsRead || context !== ws.notificationEpoch) return;
      failed = true; ws.notificationsConnected=false;
      if(scope===ws.notificationScope){sourceNotifications()?.readFailed(ws);ws.messagesConnected=false;}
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
    parts.push(...(sourceUI.supports(data) ? sourceNotifications()?.summary(data) || [] : []));
    if(data.gap)parts.push("部分历史消息可能缺失");
    return parts.join(" · ");
  }

  function notificationPlatforms(ws = workspaceUI.workspaceView) { return [...new Map([...(ws?.platforms || []), ...(ws?.larkPlatforms || []),...(ws?.allPlatforms || []).filter(p=>p.supports_notifications===true)].map(p=>[p.id,p])).values()]; }

  function notificationView(ws, item, target = activeNotificationTarget(ws)) {
    return polling.metadata(item) ? ws?.allSubscriptions?.find(v=>v.provider===item.provider && v.channel===polling.metadata(item).channel && v.platform_id===item.id && sameNotificationTarget(v.target,target)) : sourceUI.supports(item) ? sourceNotifications()?.views(ws).find(v => v.platform_id === item.id && sameNotificationTarget(v.config.target,target))
      : repositoryUI.supports?.(item) ? ws?.repositorySources?.find(v=>v.platform_id===item.id && sameNotificationTarget(v.config.target,target))
      : ws?.rangeSources?.find(v => v.config.platform_id === item.id && sameNotificationTarget(v.config.target,target));
  }

  function notificationConfigured(item, view) { return sourceUI.supports(item) ? !!sourceNotifications()?.configured(view) : !!view?.subscription_id; }

  function notificationIssue(ws, item, view) {
    const error = view?.target_error_code || (sourceUI.supports(item) ? sourceNotifications()?.issue(view) : view?.error_code || view?.delivery_error_code);
    return ws.notificationsReadState?.failed ? "通知状态暂不可读" : ws.notificationToggleError?.key === notificationScopeKey(view?.config.target,item.id) ? ws.notificationToggleError.message
      : error ? notificationTargetErrors[error] || sourceNotifications()?.errorMessage(error) || "通知需处理，请查看详情"
      : item.validation?.status !== "valid" ? "账号需要核验" : sourceUI.supports(item) && sourceNotifications()?.pending(view) ? "部分通知等待应用" : "";
  }

  function notificationDescription(config,provider) {
    const native=config && describeSelectedPollingNotification(provider,config);if(native)return native;
    if (!config) return "设置接收";
    if(config.schema && config.interval_seconds)return `${config.enabled ? "" : "已暂停 · "}账号更新 · 每 ${config.interval_seconds} 秒检查`;
    if(config.repository)return `${config.enabled ? "" : "已暂停 · "}${config.repository} · Issue 新建`;
    if(sourceUI.supports(provider))return sourceNotifications()?.description(config) || "设置接收";
    const content = [config.private?.enabled ? config.private.scope === "all" ? "全部人员私聊" : "指定私聊" : "", config.groups?.enabled ? `${config.groups.scope === "all" ? "全部群聊" : "指定群聊"} · ${config.groups.message_mode === "all" ? "全部消息" : [config.groups.at_me ? "@我" : "",config.groups.at_all ? "@所有人" : ""].filter(Boolean).join("、")}` : ""].filter(Boolean).join("、");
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
    if(arrow){arrow.type="button";arrow.className="notification-source-arrow";arrow.append(createNavigationIcon(document));arrow.setAttribute("aria-label",`${item.name} 通知详情`);arrow.dataset.tooltip="";}
    const open=opener=>membersUI.openMemberPlatform(opener,item,target);
    detail.addEventListener("click",()=>open(detail));if(arrow)arrow.addEventListener("click",()=>open(arrow));
    const toggle=document.createElement("input");toggle.type="checkbox";toggle.className="notification-switch";
    toggle.checked=ws.notificationToggle===item.id && sameNotificationTarget(ws.notificationToggleTarget,target) ? ws.notificationToggleEnabled : !!view.config.enabled;
    toggle.setAttribute("role","switch");toggle.setAttribute("aria-label",`${item.name} 接收通知`);
    toggle.disabled=notificationWritePending(ws,notificationScopeKey(target,item.id)) || !state.catalogConnected || !ws.notificationsConnected || !!ws.notificationToggle || !!sourceNotifications()?.coordinatorState(ws).sending || !!ws.messagesSending || roomsUI.managementBusy();
    toggle.addEventListener("change",()=>notificationConfigured(item,notificationView(ws,item,target)) ? togglePlatformNotification(ws,item,toggle.checked,target) : repositoryUI.supports?.(item) ? openNotificationSource(toggle,repositoryUI.forProvider(item.provider)?.connection.channel,item.id,target) : polling.metadata(item) ? openNotificationSource(toggle,"polling",item.id,target) : onboardingUI.initializeMemberNotifications(item,target,toggle.checked));
    const issue=document.createElement("p");issue.className="notification-source-issue";issue.setAttribute("role","status");issue.textContent=notificationIssue(ws,item,view);issue.hidden=!issue.textContent;
    row.append(detail,toggle,...(arrow ? [arrow] : []),issue);return row;
  }

  function renderNotificationPlatforms() {
    const ws=workspaceUI.workspaceView;
    membersUI.renderMemberPlatforms();
    renderSharedInbox();
    const orphanViews=[...(sourceNotifications()?.views(ws) || []),...(ws?.rangeSources || []),...(ws?.repositorySources || []),...(ws?.allSubscriptions || []).filter(v=>polling.metadata({provider:v.provider}))].filter(v=>v.config.target?.mode==="inbox" && !state.members.some(m=>sameNotificationTarget(memberNotificationTarget(m),v.config.target)));
    $("notification-orphans").hidden=!orphanViews.length;
    $("notification-orphan-items").replaceChildren(...orphanViews.map(v=>{
      const id=v.platform_id || v.config.platform_id;
      const item=notificationPlatforms(ws).find(p=>p.id===id) || {id,name:"原平台暂不可用",provider:v.provider || "",supports_notifications:repositoryUI.supports?.(v)};
      const row=notificationRow(ws,item,v.config.target);
      row.children[0].children[1].children[0].textContent=`${v.config.target.agent_id} · ${item.name}`;
      row.children[0].children[1].children[1].textContent="成员已移除 · 查看诊断";
      return row;
    }));
  }

  async function setNotificationPicker(open) {
    $("member-notification-add-picker").hidden=!open;
    $("member-notification-add-toggle").setAttribute("aria-expanded",String(open));
    membersUI.renderMemberPlatforms();
    if(open){
      $("member-notification-add-search").focus({preventScroll:true});
      // Reconcile through the shared reader and its Room/operator fences.
      // A saved account may be newer than this member panel's snapshot.
      await runtime.observe("platforms");
    }
  }

  async function togglePlatformNotification(ws, item, enabled, target=activeNotificationTarget(ws)) {
    if(ws!==workspaceUI.workspaceView || !ws.notificationsConnected || ws.notificationToggle || sourceNotifications()?.coordinatorState(ws).sending || ws.messagesSending || roomsUI.managementBusy())return;
    if(sourceUI.supports(item))return sourceNotifications()?.toggle(ws,item,enabled,target);
    const view=notificationView(ws,item,target);if(polling.metadata(item))return polling.toggle(ws,item,target,view,enabled);if(repositoryUI.supports?.(item))return repositoryUI.forProvider(item.provider)?.notifications?.change("configure",{view,enabled,target});if(!notificationConfigured(item,view) || notificationWritePending(ws,notificationScopeKey(target,item.id)))return;
    const epoch=state.catalog.service_epoch,scope=ws.notificationScope,key=notificationScopeKey(target,item.id);
    beginNotificationWrite(ws,key);
    const revisionKey="messagesRevision";ws[revisionKey]=(ws[revisionKey] || 0)+1;
    const revision=ws[revisionKey];
    // A confirmed local total-switch change can advance this draft only when
    // its submitted view exactly matches the draft's original observation.
    const ownDraftObservation=ws.messages?.subscription_id===view.subscription_id && ws.messages?.subscription_version===view.subscription_version && rangeConfigKey(ws.messages.config)===rangeConfigKey(view.config);
    const current=()=>notificationContextCurrent(ws,scope,epoch) && ws[revisionKey]===revision;
    ws.notificationToggle=item.id;ws.notificationToggleTarget=target;ws.notificationToggleEnabled=enabled;ws.notificationToggleError=null;renderNotifications();
    try {
      const body={service_epoch:epoch,caller:{kind:"human",id:ws.operator},...ws.room,config:{...structuredClone(view.config),enabled,target:notificationRequestTarget(target)}};
      Object.assign(body,{provider:profileUI.provider(),channel:profileUI.notifications.channel,subscription_id:view.subscription_id,subscription_version:view.subscription_version});
      const next=await request("/v1/platform/notifications/configure",body,undefined,50000);
      if(!current())return;
      if(!sameNotificationTarget(next.config.target,target) || next.config.platform_id!==item.id)throw Error("Notification scope mismatch");
      {
        ws.rangeSources=[...(ws.rangeSources || []).filter(v=>notificationScopeKey(v.config.target,v.config.platform_id)!==key),next];
        if(ws.messages?.config.platform_id===item.id && sameNotificationTarget(activeNotificationTarget(ws),target) && (!ws.rangeDirty || ownDraftObservation)){ws.messages=next;larkNotifications()?.setEnabled(next.config.enabled);}
      }
    }catch(error){
      if(current())ws.notificationToggleError={key,message:error.code==="request" ? "请先在详情完善接收设置" : error.code==="conflict" ? "设置已变化，请核对后重试" : "结果未确认，请刷新"};
    }finally{
      ws.notificationWrites?.delete(key);
      if(current()){ws[revisionKey]++;ws.notificationToggle=null;await connectionsUI.refreshPlatformState();renderNotifications();}
      else if(ws===workspaceUI.workspaceView)renderNotifications();
    }
  }

  let notificationFocus = null;

  function renderContextViews() {
    const loading = $("direct-settings-loading");
    const availability = roomsUI.conversationAvailability();
    loading.hidden = !layoutUI.membersPanelOpen() || (!availability && !roomsUI.isDirect()) || $("activity-dialog").open || $("notification-detail").open;
    loading.textContent = availability ? "会话恢复后即可查看设置。"
      : state.recovering ? "正在重新连接，设置就绪后会自动显示。" : "正在读取助理设置…";
    $("member-list-view").dataset.unavailable = String(!!availability);
    $("member-list-view").hidden = $("activity-dialog").open || $("notification-detail").open;
    $("member-list-view").inert = $("member-list-view").hidden || !layoutUI.membersPanelOpen();
    $("member-list-view").setAttribute("aria-hidden", String($("member-list-view").inert));
  }

  function renderNotificationSource() {
    const ws = workspaceUI.workspaceView, messages = ws?.notificationChannel === "messages", repositorySource=!!repositoryUI.channel && ws?.notificationChannel===repositoryUI.channel;
    const id = ws?.notificationPlatformID || (messages ? ws?.messages?.config.platform_id : sourceNotifications()?.coordinatorState(ws).draft?.platform_id);
    const item = (activeNotificationTarget(ws).mode==="shared_inbox" ? notificationPlatforms(ws) : membersUI.memberPlatformItems(ws)).find(p => p.id === id), view = item && notificationView(ws, item);
    const target=activeNotificationTarget(ws),member=state.members.find(m=>sameNotificationTarget(memberNotificationTarget(m),target));
    const name=target.mode==="shared_inbox" ? "共享项目" : member ? agentName(member) : target.agent_id || "";
    $("notification-title").textContent=`${name} · ${item?.name || membersUI.memberPlatformItems(ws).find(p=>p.id===id)?.name || "平台"} 设置`;
    let instance="";try{instance=sourceUI.supports(item) ? new URL(item.url).host : "";}catch{instance=item?.url || "";}
    $("notification-account").textContent=item ? [item.validation?.username ? `@${item.validation.username}` : "账号待核验",instance].filter(Boolean).join(" · ") : "";
    $("notification-account").title=item?.url || "";
    polling.render(item,target,view);
    const attentionSlot = ws?.notificationChannel==="polling" ? polling.attentionSlot() : repositorySource ? repositoryNotifications()?.attentionSlot() : (messages ? larkNotifications()?.attentionSlot() : sourceNotifications()?.attentionSlot());
    (attentionSlot || $("notification-body-attention")).append($("notification-attention"));
    if(target.mode==="shared_inbox")$("notification-attention").hidden=true; else membersUI.renderInputAttention(item,target,$("notification-attention"));
    const matches=repositorySource ? !!ws?.repositorySource && ws.repositorySource.key===ws.notificationScope : !!id && (messages ? ws?.messages?.config.platform_id : sourceNotifications()?.coordinatorState(ws).draft?.platform_id)===id && sameNotificationTarget(messages ? ws?.messages?.config.target : sourceNotifications()?.coordinatorState(ws).draft?.target,target);
    const connected=(ws?.notificationChannel==="polling" ? ws.notificationsConnected : matches && (repositorySource ? ws?.notificationsConnected : messages ? ws?.messagesConnected : sourceNotifications()?.coordinatorState(ws).connected) ) && !ws?.notificationHistory;
    const reading=ws?.notificationDetailReadState;
    const unavailable=!reading?.pending && !connected;
    $("notification-detail").setAttribute("aria-busy",String(!!reading?.pending));
    for (const settings of profileUI.all()) settings.notifications?.show(settings === profileUI.forProvider(item?.provider) && messages && connected);sourceNotifications()?.show(ws?.notificationChannel!=="polling" && !messages && !repositorySource && connected);for (const settings of repositoryUI.all()) settings.notifications?.show();
    notice("notification-notice",ws?.notificationHistory || (reading?.pending ? reading.slow ? "正在读取通知设置…" : "" : unavailable ? "通知状态暂不可读，请刷新。" : item && item.validation?.status!=="valid" ? "账号需要核验，请在管理平台中处理。" : ""));
    $("notification-reload").hidden=!unavailable || !!ws?.notificationHistory;
    const configured=item && notificationConfigured(item,view),enabled=configured ? !!view.config.enabled : messages ? !!ws?.messages?.config.enabled : !!sourceNotifications()?.coordinatorState(ws).draft?.enabled;
    const toolsOnly=ws?.notificationChannel==="tools",history=!!ws?.notificationHistory;
    if(toolsOnly || history || !connected)$("notification-attention").hidden=true;
    notice("notification-target-issue",!toolsOnly && !history && target.agent_id && !member ? "原成员已移除，通知仍关联原成员，不会转交其他助理。" : "");
    const status=!connected || toolsOnly || history ? "" : configured && !enabled ? "通知已暂停" : !configured ? "尚未开启通知" : "";
    notice("notification-enabled-state",status);
    notice("notification-toggle-error",ws?.notificationToggleError?.key===notificationScopeKey(target,id) ? ws.notificationToggleError.message : "");
    $("close-notification").setAttribute("aria-label","返回");
    if(history){$("notification-title").textContent="通知来源诊断";$("notification-account").textContent="";}
    if(toolsOnly){larkNotifications()?.show(false);sourceNotifications()?.show(false);notice("notification-notice","此平台暂无可调整的配置，工具启停请返回平台列表。");$("notification-reload").hidden=true;}

    onboardingUI.renderMemberPlatformAddition();renderContextViews();
  }

  async function openNotificationSource(opener, channel, platformID, target) {
    const ws=workspaceUI.workspaceView;if(!ws || !platformID || !["inbox","shared_inbox"].includes(target?.mode))return;
    if(!layoutUI.canLeaveAuxiliary())return;
    rememberNotificationOrigin(opener);
    const navigation=++notificationNavigation;
    const epoch=state.catalog?.service_epoch,opening=ws.notificationOpen=(ws.notificationOpen || 0)+1;
    rememberNotificationDraft(ws);
    const key=notificationScopeKey(target,platformID),same=ws.notificationScope===key;
    notificationFocus=opener;
    ws.notificationPlatformID=platformID;ws.notificationTarget=structuredClone(target);ws.notificationScope=key;ws.notificationChannel=channel==="polling" ? "polling" : channel===repositoryUI.channel ? repositoryUI.channel : channel==="messages" ? "messages" : channel==="tools" ? "tools" : (sourceNotifications()?.channel || "unavailable");ws.notificationPlatformID=platformID;ws.notificationHistory="";
    if(!same){
      stopRangeChatSearch();sourceNotifications()?.resetScope(ws);ws.messagesRevision=(ws.messagesRevision || 0)+1;
      ws.messagesSending=false;ws.notificationToggle=null;ws.notificationToggleError=null;ws.notificationObservationConflict=null;
      ws.messages=null;ws.messagesConnected=false;ws.rangeDirty=false;ws.messagesError="";ws.messagesFeedback="";ws.rangeChatDirectories=null;

    }
    $("activity-dialog").hidden=true;membersUI.activity.close();layoutUI.showNotificationDetail();
    if(!$("notification-detail").open)$("notification-detail").show();
    const finish=beginRead(env,ws,"notificationDetailReadState",()=>{
      if(notificationContextCurrent(ws,key,epoch) && opening===ws.notificationOpen && navigation===notificationNavigation)renderNotificationSource();
    });
    try {
      renderNotifications();
      await workspaceUI.loadWorkspacePlatforms();
      if(!notificationContextCurrent(ws,key,epoch) || opening!==ws.notificationOpen || navigation!==notificationNavigation)return;
      if(channel==="tools"){renderNotificationSource();return;}
      // Reused views observe current subscriptions; new native views obtain
      // their authoritative detail below, preserving the loading gate.
      if(channel==="polling" || channel==="messages" || channel===repositoryUI.channel || same && sourceNotifications()?.coordinatorState(ws).connected)await runtime.observe("notifications");
      if(!notificationContextCurrent(ws,key,epoch) || opening!==ws.notificationOpen || navigation!==notificationNavigation)return;
      if(channel==="polling"){renderNotificationSource();}
      else if(channel===repositoryUI.channel){repositoryNotifications()?.select(ws,platformID,target);}
      else if(channel==="messages"){
        if(!same)larkNotifications()?.select(ws,platformID,ws.notificationDrafts?.get(key));
        ws.messagesConnected=!!ws.notificationsConnected;
      }else if(!same || !sourceNotifications()?.coordinatorState(ws).connected){
        await sourceNotifications()?.select(ws,platformID,target,()=>navigation===notificationNavigation);
      }
      if(!notificationContextCurrent(ws,key,epoch) || opening!==ws.notificationOpen || navigation!==notificationNavigation)return;
      sourceNotifications()?.openChannel(channel);
      renderNotifications();$("notification-title").focus();
      if(compactViewport(window))$("notification-detail").scrollIntoView({block:"start"});
    } finally { finish(channel!=="tools" && !(["polling",repositoryUI.channel].includes(channel) ? ws.notificationsConnected : channel==="messages" ? ws.messagesConnected : sourceNotifications()?.coordinatorState(ws).connected)); }
  }

  async function openNotificationMessage(opener, source) {
    const ws=workspaceUI.workspaceView,epoch=state.catalog?.service_epoch,navigation=++notificationNavigation;if(!ws)return;
    const showHistory=message=>{
      if(ws!==workspaceUI.workspaceView || state.catalog?.service_epoch!==epoch || navigation!==notificationNavigation)return;
      if(!layoutUI.canLeaveAuxiliary())return;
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
      ws.rangeDirty=false;ws.rangeFilled=null;ws.rangeRestore=null;sourceNotifications()?.resetConflict(ws);
      ws.messagesError="";
    }
    await connectionsUI.refreshPlatformState();
    if(ws!==workspaceUI.workspaceView || ws.notificationScope!==scope || navigation!==notificationNavigation)return;
    if(ws.notificationsConnected)ws.notificationToggleError=null;
    if($("notification-detail").open && id)await openNotificationSource(notificationFocus,channel,id,target);
    renderNotifications();
  }

  function invalidateNavigation() { notificationNavigation++; stopRangeChatSearch(); repositoryNotifications()?.stop(); sourceNotifications()?.stop(); }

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
    $("shared-inbox-refresh").disabled=!!ws.sharedInboxBusy;
    $("shared-inbox-feedback").textContent=ws.sharedInboxError || (ws.sharedInboxBusy && (!view || ws.sharedInboxBusy==="saving") ? "正在处理…" : "");
    const selected=ws.sharedDraftMembers || new Set((view?.grants || []).filter(g=>["active","joining"].includes(g.status)).map(g=>g.membership_id));
    ws.sharedDraftMembers=selected;
    $("shared-inbox-members").replaceChildren(...state.members.map(member=>{
      const label=document.createElement("label"),input=document.createElement("input");label.className="workspace-check";input.type="checkbox";input.value=member.membership_id;input.checked=selected.has(member.membership_id);input.disabled=!!ws.sharedInboxBusy;
      input.addEventListener("change",()=>input.checked ? selected.add(member.membership_id) : selected.delete(member.membership_id));label.append(input,document.createTextNode(agentName(member)));return label;
    }));
    const active=(view?.grants || []).filter(g=>g.status==="active");
    $("shared-inbox-platforms").replaceChildren(...notificationPlatforms(ws).filter(item=>sourceUI.supports(item)).map(item=>{
      const button=document.createElement("button");button.type="button";button.className="text-button";button.textContent=`${item.name} · 选择项目`;button.disabled=!active.length || !!ws.sharedInboxBusy;
      button.addEventListener("click",()=>openNotificationSource(button,sourceNotifications()?.channel,item.id,{mode:"shared_inbox",inbox_id:"project"}));return button;
    }));
    const blocked=(view?.blocked_members || []).map(id=>{const m=state.members.find(m=>m.membership_id===id);return m ? agentName(m) : "待结清成员";});
    $("shared-inbox-status").textContent=!view ? "" : !active.length ? "请先选择接收成员；无接收成员时暂停采集。" : `保留 ${view.records} 条 · ${Math.ceil(view.bytes/1024)} KiB${blocked.length ? ` · 等待 ${blocked.join("、")} ${Object.values(view.blocked_reasons || {}).includes("evidence_unavailable") ? "恢复消费证据" : "阅读或过期跳过"}` : ""}${view.protections ? ` · ${view.protections} 页等待交付确认` : ""}${view.reclamation_reason==="retention" ? " · 保留期未到" : ["source_unknown","source_held"].includes(view.reclamation_reason) ? " · 等待来源释放证据" : ""}${view.capacity_full ? " · 容量已满，来源积压等待空间释放" : ""}`;
    $("shared-inbox-preview").replaceChildren(...(view?.entries || []).map(entry=>{const p=document.createElement("p");p.textContent=entry.item?.text || entry.text || "";return p;}));
  }
  async function loadSharedInbox(save=false) {
    const ws=workspaceUI.workspaceView;if(!ws || ws.sharedInboxBusy)return;
    const epoch=state.catalog?.service_epoch,room={...ws.room};ws.sharedInboxBusy=save ? "saving" : "reading";ws.sharedInboxError="";renderSharedInbox();
    const current=()=>ws===workspaceUI.workspaceView && epoch===state.catalog?.service_epoch;
    try {
      const query=new URLSearchParams({service_epoch:epoch,caller_id:ws.operator,...room});
      const body=save ? {service_epoch:epoch,caller:{kind:"human",id:ws.operator},...room,version:ws.sharedInbox?.version || 0,members:state.members.filter(m=>ws.sharedDraftMembers?.has(m.membership_id)).map(m=>({...room,agent_id:m.agent_id,membership_id:m.membership_id}))} : undefined;
      const view=await request(save ? "/v1/rooms/shared-inbox" : `/v1/rooms/shared-inbox?${query}`,body);
      if(current()){ws.sharedInbox=view;ws.sharedDraftMembers=new Set(view.grants.filter(g=>["active","joining"].includes(g.status)).map(g=>g.membership_id));}
    }catch(error){
      if(!current())return;
      if(!save && !transientReadFailure(error))ws.sharedInbox=ws.sharedDraftMembers=null;
      ws.sharedInboxError=error.code==="conflict" ? "接收设置已变化，请刷新后重试。" : error.code==="busy" ? "有读页正在等待确认，请结清后刷新。" : "共享收件箱暂不可用，请刷新重试。";
    }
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
      if(ws){ws.notificationOpen=(ws.notificationOpen || 0)+1;sourceNotifications()?.cancelSelect(ws);}
      if(ws?.notificationAddition){
        ws.notificationDrafts?.delete(ws.notificationAddition.key);sourceNotifications()?.clearDirty(ws);ws.rangeDirty=false;
        if(ws.notificationAddition.v)ws.notificationAddition.v.addition=null;
        sourceNotifications()?.discardDraft(ws);
        ws.rangeFilled=null;ws.rangeRestore=null;
      }else rememberNotificationDraft(ws);
      stopRangeChatSearch(); repositoryNotifications()?.stop(); sourceNotifications()?.stop();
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
    platformManageButton: channel => channel === "messages" ? larkNotifications()?.manageButton() || $("notification-title") : sourceNotifications()?.manageButton() || $("notification-title"),
    notificationTarget, activeNotificationTarget, notificationRequestTarget, notificationTargetQuery,
    notificationWritePending, notificationContextCurrent, notificationTargetErrors,
    backfillDraft, fillBackfill, renderBackfill, notificationSyncSummary,
    invalidateNavigation,
    currentSource,
    stopRangeChatSearch,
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
    renderNotifications,
    renderContextViews,
    openNotificationMessage,
    setNotificationPicker,
    notificationScopeKey,
    beginNotificationWrite,
    changeRangeMessages,
    changeSourceSettings
  };
}
