import { agentName } from "../agent-names.mjs";
import { randomUUID } from "../random-id.mjs";
// Durable platform onboarding and member platform additions.
export function createOnboarding({ env, runtime, connectionsUI, profileUI, settingsUI, roomsUI, workspaceUI, notificationsUI, membersUI, sourceUI, repositoryUI }) {
  const { document, Option, request } = env;
  const { state, $, notice, refresh, setSelectOptions, storage } = runtime;

  // Authentication and settings use the same durable P5 operation. Only its ID
  // and non-secret prepare request are kept in this tab, never OAuth URLs/tokens.
  const onboarding = {active:false, operation:null, pending:null, members:[], fixed:null, busy:false, error:"", notices:new Set(),owner:null};

  const onboardingErrors={cli_unavailable:"平台程序暂不可用，请管理员检查服务程序。",cli_version_mismatch:"平台程序版本不兼容，请管理员安装兼容版本。",invalid_cli_storage:"平台私有凭据目录异常，请管理员保留数据并检查。",identity_mismatch:"原账号或应用已变化，请核对连接。",permission_denied:"当前用户权限不足，请检查授权。",credential_unavailable:"登录凭据不可用，请核对当前账号授权。",credential_rejected:"认证失败，请核对当前账号授权。",network_error:"平台网络暂不可用，请稍后重新检查。",timeout:"检查超时，请重新读取进度。",apply_interrupted:"上次步骤未完成，请重新检查后继续。",user_authorization_required:"请补全当前平台连接的用户授权，再继续尚未提交的工具设置。",submission_unconfirmed:"请核对当前成员工具设置；不会重放本次保存。",account_unavailable:"请先完成登录或核验账号，再读取进度。",account_changed:"账号已变化，请停止本次接入并核对平台。",target_changed:"原会话或成员已变化，请重新选择目标发起接入。",settings_changed:"设置已被修改；请核对当前选择，再发起新的接入。",executable_unavailable:"程序缺失，启用意图已保存；安装后会重新检查。",legacy_tool_choice_unknown:"原工具选择未确认，已保留。请在成员工具设置中明确启用。",cancelled:"剩余步骤已停止，已保存的设置保留。",busy:"正在处理，请稍后读取进度。",binding_changed:"绑定已变化，请核对当前平台与成员。"};

  function memberName(room, member) {
    return member?.agent_name || agentName(room?.members?.find(m=>m.id===member?.agent_id)) || agentName(member);
  }

  function onboardingStorageKey() { return `teamx.platform-onboarding:${state.operator}`; }

  function onboardingDone(op = onboarding.operation) {
    return !!op && (op.cancelled || op.connection.status === "connected" && [op.notifications,op.tool].every(s => ["applied","preserved","skipped"].includes(s.status)));
  }

  function saveOnboarding() {
    try { if (onboarding.pending) storage?.setItem(onboardingStorageKey(),JSON.stringify(onboarding.pending)); else storage?.removeItem(onboardingStorageKey()); } catch { /* The current tab still retains the operation. */ }
  }

  function acceptOnboarding(op) {
    if(op.operation_id!==onboarding.operation?.operation_id)$("onboarding-result-details").open=false;
    onboarding.owner=state.operator;onboarding.operation=op; onboarding.error="";
    onboarding.pending={operation_id:op.operation_id}; saveOnboarding(); renderOnboarding();
  }

  function onboardingIdentity() { return {epoch:state.catalog?.service_epoch,operator:state.operator}; }

  function onboardingCurrent(version, identity) { return version===connectionsUI.platforms.formVersion && identity.epoch===state.catalog?.service_epoch && identity.operator===state.operator; }

  // Roster edits may be unavailable even though the Room type is known.
  function targetRoom(identity) {
    return state.catalog?.rooms.find(r=>r.room_id===identity?.room_id && r.room_instance===identity?.room_instance && r.status==="ready" && typeof r.assistant_group==="boolean");
  }

  function onboardingRoom() { return state.catalog?.rooms.find(r=>r.room_instance===$("onboarding-room").value); }

  function onboardingMember() { return onboarding.members.find(m=>m.membership_id===$("onboarding-member").value); }

  function onboardingProvider() { return connectionsUI.connectionIsProfile() ? profileUI.provider() : $("connection-provider").value; }

  function onboardingOrigin() {
    if(connectionsUI.connectionIsProfile())return profileUI.connectionOrigin();
    const value=$("connection-url").value.trim();
    try {
      const url=new URL(value);
      if(url.protocol!=="https:" || url.username || url.password || url.pathname!=="/" || value.includes("?") || value.includes("#") || /[\s\\]/.test(value))throw Error("invalid origin");
      return value.replace(url.host,url.host.toLowerCase()).replace(/\/$/,"");
    } catch {throw Error("请输入不含账号、密码、路径或查询参数的 HTTPS 实例地址。");}
  }

  function renderOnboarding() {
    if (connectionsUI.hasConnectionForm?.() || state.platformGuidance?.find(p=>p.provider===onboardingProvider())?.profile_settings) onboarding.active=false;
    const active=onboarding.active, fixed=!!onboarding.pending, only=$("onboarding-only").checked, provider=onboardingProvider();
    $("onboarding-options").hidden=!active || !onboarding.fixed || fixed && !!onboarding.operation?.input.only_platform;
    $("onboarding-targets").hidden=only || !!onboarding.fixed?.membership_id || onboarding.members.length===1;
    $("onboarding-room").parentElement?.classList.toggle("onboarding-room-fixed", !!onboarding.fixed);
    $("onboarding-member-field").hidden=!!onboarding.fixed?.membership_id || onboarding.members.length===1;
    $("onboarding-only-option").hidden=!onboarding.fixed;
    $("onboarding-enable-options").hidden=only;
    $("onboarding-notification-details").hidden=repositoryUI.separateNotifications?.(provider) || !$("onboarding-notifications").checked;
    $("onboarding-notifications").disabled=repositoryUI.separateNotifications?.(provider) || fixed;
    for (const id of ["onboarding-room","onboarding-member","onboarding-only","onboarding-tool","onboarding-backfill","onboarding-backfill-start"]) $(id).disabled=fixed || !!onboarding.fixed && (id==="onboarding-room" || id==="onboarding-member" && !!onboarding.fixed.membership_id);
    $("onboarding-backfill-custom").hidden=$("onboarding-backfill").value!=="custom";
    $("onboarding-backfill-start").max=settingsUI.systemTime.local(Date.now());
    const member=onboardingMember(), room=onboardingRoom();
    const content=sourceUI.supports(provider) ? sourceUI.defaultReceptionText : "全部人员私聊（群聊未开启）";
    $("onboarding-summary").textContent=only ? "仅连接并核验账号；不创建通知或成员工具设置。" : `为「${memberName(room,member) || "所选成员"}」接入后，${repositoryUI.separateNotifications?.(provider) ? repositoryUI.onboardingHint : $("onboarding-notifications").checked ? `接收${content} → ${room?.name || "所选会话"} 的成员 Inbox；` : room?.assistant_group ? "通知不变；" : "通知关闭；"}${$("onboarding-tool").checked ? "启用对应平台工具。" : room?.assistant_group ? "工具不变。" : "工具关闭。"}已有设置保留，范围可在通知详情中调整。`;
    if(active && fixed){$("connection-provider").disabled=true;$("connection-url").readOnly=true;}
    const op=onboarding.operation;
    const done=onboardingDone(op);
    const waitingForAccount=active && op?.connection.status==="waiting" && !op.cancelled && !onboarding.error && [op.notifications,op.tool].every(step=>["pending","skipped"].includes(step.status));
    const samePlatform=$("connection-form").hidden || (connectionsUI.platforms.selected ? connectionsUI.platforms.selected.id===op?.platform_id : active);
    $("onboarding-result").hidden=(!onboarding.pending && !op) || done && !onboarding.error || waitingForAccount || !samePlatform;
    $("onboarding-result-target").textContent=op ? op.input.only_platform ? "仅添加平台" : `${state.catalog?.rooms.find(r=>r.room_instance===op.input.room_instance)?.name || op.input.room_id} · ${memberName(state.catalog?.rooms.find(r=>r.room_instance===op.input.room_instance),op.input)}` : "正在恢复上次接入记录…";
    const item=connectionsUI.platforms.items.find(p=>p.id===op?.platform_id);
    const providerName= state.platformGuidance?.find(p=>p.provider===(op?.input.provider || onboarding.pending?.prepare?.provider))?.label || "平台";
    const name=item?.name || providerName;
    const unfinished=op ? [["通知设置",op.notifications],["工具设置",op.tool]].filter(([,step])=>!["applied","preserved","skipped"].includes(step.status)).map(([label])=>label) : [];
    $("onboarding-result-summary").textContent=onboarding.busy ? `正在确认 ${name} 接入状态…` : onboarding.error || !op ? `${name} 接入结果待确认。` : op.connection.status!=="connected" ? `${name} 接入尚未完成。` : `${name} 已连接，${unfinished.join("、")}尚未完成。`;
    $("onboarding-result-account").textContent=op ? `${item?.name || "平台"}${item?.validation?.username ? ` · @${item.validation.username}` : ""}` : "";
    const status={waiting:"等待账号核验",connected:"账号已连接",pending:"等待应用",applied:"已保存",preserved:"保留原设置",skipped:"本次不修改",failed:"未完成",unknown:"保存结果待核对",not_applied:"尚未保存"};

    $("onboarding-steps").replaceChildren(...(op ? [["账号",op.connection],["通知",op.notifications],["工具",op.tool]].map(([title,step])=>{
      const row=document.createElement("div"),dt=document.createElement("dt"),dd=document.createElement("dd");dt.textContent=title;
      dd.textContent=`${status[step.status] || step.status}${step.error_code ? ` · ${onboardingErrors[step.error_code] || "暂不可用，请核对平台、权限及当前设置后重试。"}` : ""}`;row.append(dt,dd);return row;
    }) : []));
    notice("onboarding-result-error",onboarding.error);
    $("onboarding-resume").hidden=done && !onboarding.error || !!op && !onboarding.error;
    $("onboarding-prepare-retry").hidden=!onboarding.pending?.prepare || !!op;
    $("onboarding-continue-login").hidden=!op || done || !!onboarding.error || op.connection.status==="connected";
    $("onboarding-apply").hidden=!op || done || !!onboarding.error || op.connection.status!=="connected" || op.tool.status==="unknown" && ["applied","preserved","skipped"].includes(op.notifications.status);
    $("onboarding-cancel").hidden=!onboarding.pending || done;
    $("onboarding-notification-settings").hidden=!op || done || op.connection.status!=="connected" || op.input.only_platform || ![2,3].includes(op.schema) || !(sourceUI.supports(op.input.provider)||profileUI.supports?.(op.input.provider));
    for (const id of ["onboarding-prepare-retry","onboarding-resume","onboarding-continue-login","onboarding-apply","onboarding-cancel","onboarding-notification-settings"]) $(id).disabled=onboarding.busy || connectionsUI.platforms.sending || !!sourceUI.authorization || !!connectionsUI.platforms.auth || !!connectionsUI.platforms.repositoryAuth;
  }

  async function loadOnboardingMembers(preferred = "") {
    const version=connectionsUI.platforms.formVersion, identity=onboardingIdentity(), room=onboardingRoom();
    $("onboarding-notifications").checked=room?.assistant_group===false;
    onboarding.notices.clear();
    onboarding.members=[];setSelectOptions("onboarding-member",[new Option("正在读取成员…","")],"");
    notice("onboarding-target-error","");$("onboarding-target-retry").hidden=true;
    if (!targetRoom(room)) {
      setSelectOptions("onboarding-member",[new Option("先选择会话","")],"");
      if(onboarding.fixed) {
        notice("onboarding-target-error","请刷新会话并重新选择成员，或仅添加平台。");
        $("onboarding-target-retry").hidden=false;
      }
      renderOnboarding();return;
    }
    try {
      const q=new URLSearchParams({service_epoch:identity.epoch,caller_id:identity.operator,room_id:room.room_id,room_instance:room.room_instance});
      const data=await request(`/v1/platforms/onboarding/targets?${q}`);
      if (!onboardingCurrent(version,identity) || room.room_instance!==onboardingRoom()?.room_instance) return;
      onboarding.members=data.members;
      const options=data.members.map(m=>new Option(memberName(room,m),m.membership_id));
      const selected=data.members.some(m=>m.membership_id===preferred) ? preferred : data.members.length===1 && !preferred ? data.members[0].membership_id : "";
      if (!selected) options.unshift(new Option(data.members.length ? "选择 Agent" : "此会话没有适用的 Agent",""));
      setSelectOptions("onboarding-member",options,selected);
      if (preferred && !selected) notice("onboarding-target-error","原成员已变化，请重新打开成员详情。");
    } catch { if (!onboardingCurrent(version,identity) || room.room_instance!==onboardingRoom()?.room_instance) return;
      notice("onboarding-target-error","成员读取失败，请重试。也可在详情选择仅添加平台。");$("onboarding-target-retry").hidden=false;
    }
    renderOnboarding();
  }

  async function startOnboardingOptions(fixed = null) {
    onboarding.active=true;onboarding.fixed=fixed;onboarding.notices=new Set();
    const rooms=(state.catalog?.rooms || []).filter(r=>r.status==="ready" && !r.busy);
    const preferred=fixed?.room_instance || roomsUI.selectedRoom?.room_instance;
    const selected=rooms.find(r=>r.room_instance===preferred)?.room_instance || (!fixed && rooms.length===1 ? rooms[0].room_instance : "");
    const options=rooms.map(r=>new Option(r.name,r.room_instance));if (!selected) options.unshift(new Option("选择会话",""));
    setSelectOptions("onboarding-room",options,selected);
    $("onboarding-only").checked=!fixed;$("onboarding-details").open=false;
    $("onboarding-notifications").checked=true;$("onboarding-tool").checked=true;$("onboarding-backfill").value="0";settingsUI.fillTimeInput("onboarding-backfill-start","");
    renderOnboarding();
    if (fixed) await loadOnboardingMembers(fixed.membership_id || "");
  }

  function onboardingSpec() {
    const only=$("onboarding-only").checked, member=onboardingMember(), room=onboardingRoom();
    if (!only && (!member || !targetRoom(room) || member.room_id!==room.room_id || member.room_instance!==room.room_instance ||
        onboarding.fixed && (onboarding.fixed.membership_id && (member.membership_id!==onboarding.fixed.membership_id || member.agent_id!==onboarding.fixed.agent_id) || room.room_instance!==onboarding.fixed.room_instance))) {
      notice("onboarding-target-error","请选择有效的会话和使用成员，再连接并启用。");throw Error("请选择 Agent。");
    }
    let spec={provider:onboardingProvider(),origin:onboardingOrigin(),...(connectionsUI.platforms.selected ? {platform_id:connectionsUI.platforms.selected.id} : {}),...(only ? {only_platform:true} : {room_id:room.room_id,room_instance:room.room_instance,agent_id:member.agent_id,membership_id:member.membership_id})};
    if (!only) {
      spec.preserve_existing=true;
      for (const name of ["notifications","tool"]) {
        const checked=$("onboarding-"+name).checked;
        if (room.assistant_group && !checked) spec["skip_"+name]=true;
        else if (onboarding.notices.has(name) || !checked) spec[name]=checked;
      }
      if (!spec.skip_notifications && onboarding.notices.has("backfill") && !repositoryUI.separateNotifications?.(spec.provider)) {
        const mode=$("onboarding-backfill").value;
        const backfill={backfill_seconds:mode==="custom" ? 0 : Number(mode),...(mode==="custom" ? {backfill_start:settingsUI.readTimeInput("onboarding-backfill-start")} : {})};
        if (mode==="custom" && !backfill.backfill_start) throw Error("请选择有效的开始接收时间。");
        spec.backfill={seconds:backfill.backfill_seconds,...(backfill.backfill_start ? {start:backfill.backfill_start} : {})};
      }
    }
    return spec;
  }

  async function prepareOnboarding() {
    if (!onboarding.active) return null;
    if (onboarding.pending) {
      if (onboarding.operation) {if(onboarding.operation.cancelled)throw Error("此接入已停止，请新建接入。");return onboarding.operation;}
      if (!onboarding.pending.prepare) throw Error("请先读取接入进度。");
    }
    const pending=onboarding.pending || {operation_id:randomUUID().replaceAll("-",""),prepare:onboardingSpec()};
    onboarding.owner=state.operator;onboarding.pending=pending;saveOnboarding();renderOnboarding();
    const version=connectionsUI.platforms.formVersion,identity=onboardingIdentity();
    let op;
    try {op=await request("/v1/platforms/onboarding/prepare",connectionsUI.connectionPayload({operation_id:pending.operation_id,...pending.prepare}));}
    catch(error) {if(onboardingCurrent(version,identity) && ["request","identity"].includes(error.code)) {onboarding.pending=null;saveOnboarding();renderOnboarding();}throw error;}
    if (!onboardingCurrent(version,identity)) throw Error("页面目标已变化，请读取接入进度。");
    acceptOnboarding(op);return op;
  }

  async function onboardingAction(action, {discardUnconnected = false} = {}) {
    if (!onboarding.pending || onboarding.busy || connectionsUI.platforms.sending || sourceUI.authorization || connectionsUI.platforms.auth || connectionsUI.platforms.repositoryAuth) return;
    const version=connectionsUI.platforms.formVersion,identity=onboardingIdentity(),id=onboarding.pending.operation_id;
    onboarding.busy=true;onboarding.error="";renderOnboarding();
    try {
      const op=await request(`/v1/platforms/onboarding/${action}`,connectionsUI.connectionPayload({operation_id:id}),undefined,50000);
      if (!onboardingCurrent(version,identity) || id!==onboarding.pending?.operation_id) return;
      acceptOnboarding(op);
      // Leaving an account login also abandons its unused setup record. Read the
      // server receipt first so a late login or partial apply remains recoverable.
      if (discardUnconnected && !op.cancelled && op.connection.status==="waiting" &&
          !connectionsUI.platforms.items.some(item=>item.id===op.platform_id) &&
          [op.notifications,op.tool].every(step=>["pending","skipped"].includes(step.status))) {
        const cancelled=await request("/v1/platforms/onboarding/cancel",connectionsUI.connectionPayload({operation_id:id}));
        if (!onboardingCurrent(version,identity) || id!==onboarding.pending?.operation_id) return;
        acceptOnboarding(cancelled);
        if (cancelled.cancelled && cancelled.connection.status==="waiting") clearOnboarding();
      }
      if (action==="apply") {await connectionsUI.loadPlatforms();await connectionsUI.refreshPlatformState();}
      if(action!=="status" && onboardingDone(op))connectionsUI.connectionFeedback(op.cancelled ? "已停止接入。" : op.input.only_platform ? "已连接。" : "已完成接入。","success");
    } catch(error) { if (onboardingCurrent(version,identity)) onboarding.error=error.code==="identity" ? "接入记录或操作人不匹配，请核对当前服务与账号。" : "接入结果未确认；请读取进度后再继续，不会重新登录或重放远端动作。"; }
    finally {onboarding.busy=false;renderOnboarding();}
  }

  function restoreOnboarding() {
    if(onboarding.owner!==state.operator){onboarding.pending=null;onboarding.operation=null;onboarding.active=false;onboarding.owner=state.operator;}
    if (!onboarding.pending) {try {const p=JSON.parse(storage?.getItem(onboardingStorageKey()));if (/^[a-f0-9]{32}$/.test(p?.operation_id)) onboarding.pending=p;}catch { /* Ignore an invalid tab record. */ }}
    renderOnboarding();if(onboarding.pending) return onboardingAction("status",{discardUnconnected:true});
  }

  function clearOnboarding() {onboarding.pending=null;onboarding.operation=null;onboarding.active=false;onboarding.error="";$("onboarding-result-details").open=false;saveOnboarding();renderOnboarding();}

  async function addPlatformForMember(fixed = null) {
    await settingsUI.openSettings("platforms");
    if (onboarding.pending && !onboardingDone()) {onboarding.error="请先继续上次接入，或停止其剩余步骤后重新添加。";renderOnboarding();return;}
    clearOnboarding();await connectionsUI.editPlatform(null,{fromSource:true,fixed});await startOnboardingOptions(fixed);
  }

  function memberPlatformAddition(v,item) {
    const room=targetRoom(v?.identity);
    if(!room || !v?.member || v.member.remote || v.member.runner?.device || !state.platformGuidance?.some(p=>p.provider===item.provider && p.allowed))return null;
    const tool=!!v.cli?.catalog?.some(d=>d.provider===item.provider);
    const separate=repositoryUI.separateNotifications?.(item.provider) && item.supports_notifications===true;
    const canNotify=item.supports_notifications!==false && !!(sourceUI.supports(item)||profileUI.supports?.(item)||notificationsUI.pollingSettings?.(item)||separate);
    if(!tool && !canNotify)return null;
    return {item,canNotify,canUseTool:tool,group:room.assistant_group,notifications:canNotify && !separate && !room.assistant_group,tool};
  }

  function memberPlatformAdditionBusy(v,item) {
    return !v || !membersUI.toolsCurrent(v) || !v.cliConnected || !workspaceUI.workspaceView?.notificationsConnected || workspaceUI.workspaceView?.platformsLoading || workspaceUI.workspaceView?.platformsConnected===false || onboarding.busy || !!workspaceUI.workspaceView?.memberToolBusy || item.validation?.status!=="valid" || !!onboarding.pending && !onboardingDone();
  }

  async function openMemberPlatformAddition(opener,item) {
    const ws=workspaceUI.workspaceView,v=membersUI.memberToolsView;if(memberPlatformAdditionBusy(v,item))return;
    const a=memberPlatformAddition(v,item);
    if(!a)return;
    if(notificationsUI.pollingSettings?.(item) || !a.group && item.supports_notifications===false || repositoryUI.separateNotifications?.(item.provider) && item.supports_notifications===true)return membersUI.openMemberPlatform(opener,item,notificationsUI.memberNotificationTarget(v.member));
    v.addition=a;
    const key=notificationsUI.notificationScopeKey(notificationsUI.memberNotificationTarget(v.member),item.id);
    $("member-platform-add-notifications").checked=a.notifications;$("member-platform-add-tool").checked=a.tool;
    ws.notificationAddition={key,v};
    if(a.canNotify)$(`${item.provider}-advanced-settings`).open=true;
    await membersUI.openMemberPlatform(opener,item,notificationsUI.memberNotificationTarget(v.member));
    if(ws!==workspaceUI.workspaceView || !membersUI.toolsCurrent(v) || a!==v.addition || ws.notificationAddition?.key!==key || !$("notification-detail").open)return;
    if(sourceUI.supports(item)){sourceUI.notifications?.prepareAddition(ws);}
    else if(profileUI.supports?.(item) && ws.messagesConnected && !ws.messages?.subscription_id){
      profileUI.notifications?.setEnabled(true);ws.rangeDirty=true;
    }
    notificationsUI.renderNotifications();
  }

  function renderMemberPlatformAddition() {
    const ws=workspaceUI.workspaceView,v=membersUI.memberToolsView,op=onboarding.operation;
    const a=ws?.notificationAddition?.v===v && ws.notificationAddition.key===ws.notificationScope ? v?.addition : null;
    const own=op && op.input.room_instance===ws?.room.room_instance && op.input.agent_id===v?.member.agent_id && op.input.membership_id===v?.member.membership_id;
    $("member-platform-add-selection").hidden=!a;$("member-platform-add-actions").hidden=!a;
    sourceUI.notifications?.setAdditionMode(!!a);
    profileUI.notifications?.setAdditionMode(!!a);
    if(a){
      const {canNotify:notifications,canUseTool:tool}=a;
      $("member-platform-add-submit").textContent=a.group ? a.notifications || !tool ? "保存设置" : "启用工具" : "添加并启用";
      $("notification-title").textContent=`添加 ${a.item.name}`;
      $("notification-enabled-state").hidden=true;
      if(!notifications)$("notification-notice").hidden=true;
      $("member-platform-add-notifications").disabled=!notifications || onboarding.busy;
      $("member-platform-add-tool").disabled=!tool || onboarding.busy;
      $("member-platform-add-cancel").disabled=onboarding.busy;
      if(a.error)notice("notification-notice",a.error);
      if(!a.notifications){$("notification-panel-messages").hidden=true;sourceUI.notifications?.show(false);}
      const invalid=a.group && !a.notifications && !a.tool || a.notifications && (profileUI.supports?.(a.item) ? (!profileUI.notifications || profileUI.notifications.saveDisabled()) : !sourceUI.notifications || sourceUI.notifications.saveDisabled());
      $("member-platform-add-submit").disabled=memberPlatformAdditionBusy(v,a.item) || !!invalid;
    }
    const status={applied:"已保存",preserved:"保留原设置",skipped:"本次不修改",pending:"等待应用",failed:"未完成",unknown:"保存结果待核对",not_applied:"尚未保存"};
    if(own && op.tool.status==="preserved" && v.cliConnected) {
      const bound=v.cli.bindings?.some(b=>b.membership_id===v.member.membership_id && b.agent_id===v.member.agent_id && b.platform_id===op.platform_id);
      status.toolPreserved=bound ? "保留原设置（已启用）" : "保留原设置（未启用）";
    }
    const failureMessage=onboardingErrors[op?.tool.error_code] || onboardingErrors[op?.notifications.error_code];
    $("member-platform-add-result").textContent=own ? `通知：${status[op.notifications.status]}；工具：${status.toolPreserved || status[op.tool.status]}。${onboarding.error || (failureMessage || ( op.tool.status==="unknown" ? "请核对当前成员工具设置；不会重放本次保存。" : op.notifications.status==="failed" || op.tool.status==="failed" ? "已成功部分保留，请读取进度后继续未完成步骤。" : ""))}` : onboarding.pending && !onboardingDone() ? `有未完成的接入，请读取进度后继续。${onboarding.error}` : onboarding.error;
    $("member-platform-add-resume").hidden=!onboarding.pending || onboardingDone();
    const canApply=own && !(op.tool.status==="unknown" && ["applied","preserved","skipped"].includes(op.notifications.status)) && (op.connection.status==="connected" || op.connection.status==="waiting" && membersUI.memberPlatformItems().some(p=>p.id===op.platform_id && p.validation?.status==="valid"));
    $("member-platform-add-retry").hidden=!onboarding.pending || onboardingDone() || !!op && !canApply;
    $("member-platform-add-resume").disabled=$("member-platform-add-retry").disabled=onboarding.busy;
  }

  async function runMemberOnboarding(v,spec) {
    if(!membersUI.toolsCurrent(v) || !v.cliConnected || workspaceUI.workspaceView?.memberToolBusy || onboarding.busy)return;
    if(onboarding.pending && !onboardingDone()){onboarding.error="请先读取并完成上次接入，或在全局设置停止剩余步骤。";renderMemberPlatformAddition();return;}
    clearOnboarding();
    const identity=onboardingIdentity(),ws=workspaceUI.workspaceView;
    onboarding.pending={operation_id:randomUUID().replaceAll("-",""),prepare:spec};onboarding.owner=state.operator;saveOnboarding();onboarding.busy=true;membersUI.renderMemberPlatforms();
    const id=onboarding.pending.operation_id;let preparing=true;
    const current=()=>identity.epoch===state.catalog?.service_epoch && identity.operator===state.operator && onboarding.pending?.operation_id===id;
    try {
      let op=await request("/v1/platforms/onboarding/prepare",{service_epoch:identity.epoch,caller:{kind:"human",id:identity.operator},operation_id:id,...spec});
      if(!current())return;acceptOnboarding(op);preparing=false;
      op=await request("/v1/platforms/onboarding/apply",{service_epoch:identity.epoch,caller:{kind:"human",id:identity.operator},operation_id:id},undefined,50000);
      if(!current())return;acceptOnboarding(op);
      if(op.notifications.status==="applied"){
        const key=notificationsUI.notificationScopeKey({mode:"inbox",agent_id:spec.agent_id,membership_id:spec.membership_id},spec.platform_id);
        ws.notificationDrafts?.delete(key);
        if(ws.notificationScope===key){sourceUI.notifications?.clearDirty(ws);ws.rangeDirty=false;ws.rangeFilled=null;}
      }
      if(onboardingDone(op) && membersUI.toolsCurrent(v))v.addition=null;
    }catch(error){if(current()){
      if(preparing && ["request","identity"].includes(error.code)){onboarding.pending=null;saveOnboarding();onboarding.error="接入未准备，请核对成员、平台与通知范围后重试。";}
      else onboarding.error="接入结果未确认，请读取进度；不会自动重发。";
    }}
    finally{
      onboarding.busy=false;
      if(ws===workspaceUI.workspaceView && identity.epoch===state.catalog?.service_epoch)await connectionsUI.refreshPlatformState();
    }
  }

  async function initializeMemberNotifications(item,target,enabled=true) {
    const v=membersUI.memberToolsView;
    if(!v || !membersUI.toolsCurrent(v) || !notificationsUI.sameNotificationTarget(notificationsUI.memberNotificationTarget(v.member),target))return;
    return runMemberOnboarding(v,{...workspaceUI.workspaceView.room,agent_id:target.agent_id,membership_id:target.membership_id,platform_id:item.id,provider:item.provider,origin:item.url,notifications:enabled,skip_tool:true});
  }

  async function addMemberPlatform(v,a) {
    if(!a || memberPlatformAdditionBusy(v,a.item) || targetRoom(v.identity)?.assistant_group!==a.group)return;
    if((a.group || a.item.supports_notifications===false || notificationsUI.pollingSettings?.(a.item)) && !a.notifications) {
      if(!a.tool)return;
      a.error="";
      const enabled=await membersUI.changeMemberTool(v,a.item,true);
      if(!membersUI.toolsCurrent(v))return;
      if(enabled){
        if(v.addition===a)$("notification-detail").close();
        notificationsUI.setNotificationPicker(false);
      }else if(v.cliResult?.error && v.addition===a){
        a.error=v.cliResult.message;notificationsUI.renderNotifications();
      }
      return;
    }
    const ws=workspaceUI.workspaceView,addition=ws.notificationAddition,custom=addition?.v===v;
    const spec={...ws.room,agent_id:v.member.agent_id,membership_id:v.member.membership_id,platform_id:a.item.id,provider:a.item.provider,origin:a.item.url,preserve_existing:true,notifications:a.notifications,...(a.group && !a.tool ? {skip_tool:true} : {tool:a.tool})};
    if(a.config && a.notifications)spec[a.item.provider]=a.config;
    a.error="";
    await runMemberOnboarding(v,spec);
    if(custom && ws===workspaceUI.workspaceView && membersUI.toolsCurrent(v) && ws.notificationAddition===addition){
      if(onboarding.pending)$("notification-detail").close();
      else {a.error=onboarding.error;notificationsUI.renderNotifications();}
    }
    if(onboardingDone() && membersUI.toolsCurrent(v))notificationsUI.setNotificationPicker(false);
  }

  async function captureMemberPlatformDraft(config) {
    const ws=workspaceUI.workspaceView,a=ws?.notificationAddition,v=membersUI.memberToolsView;
    if(!a || a.key!==ws.notificationScope || a.v!==v || !membersUI.toolsCurrent(v) || !v.addition || v.addition.item.id!==config.platform_id)return false;
    const addition=v.addition;addition.config=structuredClone(config);
    await addMemberPlatform(v,addition);return true;
  }

  function mount() {
    $("notification-add-platform").addEventListener("click",()=> { notificationsUI.setNotificationPicker(false); const member=membersUI.selectedAgent();if(!member || !workspaceUI.workspaceView)return; return addPlatformForMember({...workspaceUI.workspaceView.room,agent_id:member.agent_id,membership_id:member.membership_id}); });

    $("onboarding-room").addEventListener("change",()=>loadOnboardingMembers());

    $("onboarding-target-retry").addEventListener("click",async()=>{
      const fixed=onboarding.fixed;
      if(!targetRoom(onboardingRoom()) && fixed){
        await refresh();
        if(onboarding.fixed===fixed && !onboarding.pending)await startOnboardingOptions(fixed);
      }else await loadOnboardingMembers(fixed?.membership_id || "");
    });

    $("onboarding-member").addEventListener("change",renderOnboarding);

    for (const name of ["only","notifications","tool","backfill","backfill-start"]) $("onboarding-"+name).addEventListener("change",()=>{onboarding.notices.add(name.startsWith("backfill") ? "backfill" : name);renderOnboarding();if(sourceUI.supports(onboardingProvider()))sourceUI.renderAccount();else if(connectionsUI.connectionIsProfile())profileUI.renderLarkAccount();});

    for (const [id,action] of [["onboarding-resume","status"],["onboarding-apply","apply"],["onboarding-cancel","cancel"]]) $(id).addEventListener("click",()=>onboardingAction(action));

    $("onboarding-continue-login").addEventListener("click",async()=>{
      const op=onboarding.operation;if(!op || op.cancelled)return;
      const item=connectionsUI.platforms.items.find(p=>p.id===op.platform_id);
      await connectionsUI.editPlatform(item || null);
      if(onboarding.operation!==op)return;
      if(!item){$("connection-provider").value=profileUI.supports?.(op.input.provider) ? profileUI.optionValue({url:op.input.origin}) : op.input.provider;$("connection-url").value=op.input.origin;connectionsUI.connectionAuthFields();}
      onboarding.active=true;onboarding.fixed=op.input;
      setSelectOptions("onboarding-room",[new Option(state.catalog?.rooms.find(r=>r.room_instance===op.input.room_instance)?.name || op.input.room_id || "仅添加平台",op.input.room_instance || "")],op.input.room_instance || "");
      onboarding.members=op.input.only_platform ? [] : [op.input];setSelectOptions("onboarding-member",[new Option(memberName(onboardingRoom(),op.input) || "",op.input.membership_id || "")],op.input.membership_id || "");
      $("onboarding-only").checked=!!op.input.only_platform;$("onboarding-notifications").checked=!op.input.skip_notifications && op.input.notifications!==false;$("onboarding-tool").checked=!op.input.skip_tool && op.input.tool!==false;
      renderOnboarding();
      if(connectionsUI.connectionIsProfile())await profileUI.detectLarkPlatform();else if(connectionsUI.connectionIsRepository())await repositoryUI.detect();else await sourceUI.discover();
    });

    $("onboarding-prepare-retry").addEventListener("click",async()=>{
      if(onboarding.busy || !onboarding.pending?.prepare)return;
      onboarding.busy=true;onboarding.active=true;renderOnboarding();
      try {await prepareOnboarding();}catch(error){onboarding.error=error.code ? "准备结果未确认，请读取进度后再继续。" : error.message;}
      finally{onboarding.busy=false;renderOnboarding();}
    });

    $("onboarding-notification-settings").addEventListener("click",async()=>{
      const op=onboarding.operation,room=state.catalog?.rooms.find(r=>r.room_id===op?.input.room_id && r.room_instance===op?.input.room_instance);
      if(!room || op.schema!==2 || op.input.only_platform){onboarding.error="接入结果缺少有效的成员定位，请检查原会话和成员。";renderOnboarding();return;}
      await settingsUI.closeSettings();
      if(state.info?.room_id!==room.room_id || state.info?.room_instance!==room.room_instance){roomsUI.selectRoom(room);await refresh();}
      if(state.info?.room_instance!==room.room_instance)return;
      const member=state.members.find(m=>m.agent_id===op.input.agent_id && m.membership_id===op.input.membership_id);
      if(!member){await settingsUI.openSettings("platforms");onboarding.error="原接收成员已移除或替换，账号连接已保留。";renderOnboarding();return;}
      if(!$("activity-dialog").open || membersUI.selectedAgent()?.membership_id!==member.membership_id)membersUI.openMemberActivity(member,$("onboarding-notification-settings"));
      await notificationsUI.openNotificationSource($("member-notification-add-toggle"),profileUI.supports?.(op.input.provider) ? "messages" : sourceUI.notifications?.channel,op.platform_id,notificationsUI.memberNotificationTarget(member));
    });

    for(const [id,key] of [["member-platform-add-notifications","notifications"],["member-platform-add-tool","tool"]])$(id).addEventListener("change",()=>{
      if(membersUI.memberToolsView?.addition)membersUI.memberToolsView.addition[key]=$(id).checked;notificationsUI.renderNotifications();
    });

    $("member-platform-add-cancel").addEventListener("click",()=>$("notification-detail").close());

    $("member-platform-add-submit").addEventListener("click",()=>{
      const v=membersUI.memberToolsView,a=v?.addition;if(!a || $("member-platform-add-submit").disabled)return;
      if(a.notifications)return profileUI.supports?.(a.item) ? notificationsUI.changeRangeMessages("configure") : notificationsUI.changeSourceSettings("configure");
      return addMemberPlatform(v,a);
    });

    $("member-platform-add-resume").addEventListener("click",async()=>{await onboardingAction("status");renderMemberPlatformAddition();});

    $("member-platform-add-retry").addEventListener("click",async()=>{
      if(!onboarding.operation && onboarding.pending?.prepare){
        if(onboarding.busy)return;
        const pending=onboarding.pending,identity=onboardingIdentity();onboarding.busy=true;renderMemberPlatformAddition();
        const current=()=>onboarding.pending===pending && state.catalog?.service_epoch===identity.epoch && state.operator===identity.operator;
        try{const op=await request("/v1/platforms/onboarding/prepare",connectionsUI.connectionPayload({...pending.prepare,operation_id:pending.operation_id}));if(current())acceptOnboarding(op);}catch{if(current())onboarding.error="准备结果未确认，请读取进度。";}finally{onboarding.busy=false;renderMemberPlatformAddition();}return;
      }
      await onboardingAction("apply");renderMemberPlatformAddition();
    });

    $("inbox-add-platform").addEventListener("click",async()=>{
      const ws=workspaceUI.workspaceView,target=notificationsUI.memberNotificationTarget();if(!ws || !target)return;
      await membersUI.selectAgentTab("platforms");
      if(ws!==workspaceUI.workspaceView || !notificationsUI.sameNotificationTarget(target,notificationsUI.memberNotificationTarget()))return;
      membersUI.renderMemberPlatforms();notificationsUI.setNotificationPicker(true);
    });
  }

  return {
    mount,
    onboarding,
    targetRoom,
    memberPlatformAdditionBusy,
    openMemberPlatformAddition,
    addMemberPlatform,
    memberPlatformAddition,
    renderMemberPlatformAddition,
    captureMemberPlatformDraft,
    initializeMemberNotifications,
    restoreOnboarding,
    prepareOnboarding,
    renderOnboarding,
    onboardingIdentity,
    onboardingCurrent,
    acceptOnboarding,
    onboardingAction,
    onboardingDone,
    clearOnboarding,
    startOnboardingOptions
  };
}
