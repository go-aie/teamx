import { transientReadFailure } from "../read-state.mjs";
// Lark notification form, chat directory and view lifecycle.
export function createLarkNotifications({env, runtime, workspaceUI, roomsUI, settingsUI, connectionsUI, onboardingUI, notificationsUI}) {
  const {document, Option, setTimeout, clearTimeout, request} = env;
  const {state, $, notice, setSelectOptions} = runtime;
  const {activeNotificationTarget, notificationTarget, sameNotificationTarget, backfillDraft,
    fillBackfill, renderBackfill, notificationSyncSummary, notificationWritePending,
    beginNotificationWrite, notificationContextCurrent, notificationRequestTarget, notificationTargetErrors} = notificationsUI;
  const renderNotifications = () => notificationsUI.renderNotifications();
  let disposed = false;
  function rangeConfigKey(c = {}) {return JSON.stringify({enabled:!!c.enabled,platform_id:c.platform_id || "",target:notificationTarget(c),private:{enabled:!!c.private?.enabled,scope:c.private?.scope || "all",chat_ids:[...(c.private?.chat_ids || [])].sort()},groups:{enabled:!!c.groups?.enabled,scope:c.groups?.scope || "specified",chat_ids:[...(c.groups?.chat_ids || [])].sort(),message_mode:c.groups?.message_mode || "mentions",at_me:!!c.groups?.at_me,at_all:!!c.groups?.at_all},interval_seconds:c.interval_seconds || 10,backfill_seconds:c.backfill_seconds || 0,backfill_start:c.backfill_start ? new Date(c.backfill_start).toISOString() : ""});}

  function rangeMessagesDraft() {
    const ws=workspaceUI.workspaceView,privateIDs=larkChatIDs("private").sort(),groups=larkChatIDs("groups").sort();
    return {enabled:$("lark-enabled").checked,platform_id:$("lark-connection").value,target:structuredClone(activeNotificationTarget(ws)),
      private:{enabled:$("lark-private-enabled").checked,scope:larkAllChats() ? "all" : "specified",chat_ids:privateIDs},
      groups:{enabled:$("lark-groups-enabled").checked,scope:$("lark-groups-scope").checked ? "all" : "specified",chat_ids:groups,message_mode:$("lark-group-mode").value || "mentions",at_me:$("lark-group").checked,at_all:$("lark-all").checked},
      interval_seconds:Number($("lark-interval").value),...backfillDraft("lark")};
  }

  function selectLarkPlatform(ws,id) {
    stopRangeChatSearch();
    ws.messages=structuredClone(ws.rangeSources?.find(s=>s.config.platform_id===id && sameNotificationTarget(s.config.target,activeNotificationTarget(ws))) || {provider:"lark",channel:"messages",available:true,subscription_id:"",subscription_version:0,status:"disabled",config:{...(ws.rangeDefaults || {private:{enabled:true,scope:"all",chat_ids:[]},groups:{enabled:false,scope:"specified",chat_ids:[],message_mode:"mentions",at_me:true,at_all:false},interval_seconds:10,backfill_seconds:0}),enabled:false,platform_id:id,target:structuredClone(activeNotificationTarget(ws))},lark:{chats:[]}});
    ws.rangeDirty=false;ws.rangeFilled=null;ws.rangeSelectedChats={private:[],groups:[]};ws.messagesFeedback="";ws.messagesError="";ws.messagesRevision=(ws.messagesRevision || 0)+1;
  }

  function larkAllChats() { return $("lark-scope").checked; }

  function larkChatIDs(kind) {
    const selected=workspaceUI.workspaceView?.rangeSelectedChats;
    return [...new Set(kind ? selected?.[kind] || [] : [...(selected?.private || []),...(selected?.groups || [])])];
  }

  function larkChatType(chat) { return chat?.chat_mode==="p2p" || chat?.mode==="p2p" ? "私聊" : "群聊"; }

  function larkChatLabel(chat, id) { return chat?.name || `未命名${chat ? larkChatType(chat) : "会话"} · ${id}`; }

  function larkChatElement(kind, name) { return $(`lark-${kind}-chat-${name}`); }

  function larkChatDirectory(ws, connection, kind) {
    const key=JSON.stringify([state.catalog?.service_epoch,ws.notificationScope,connection?.id,connection?.version,connection?.validation?.account]);
    ws.rangeChatDirectories ||= {};
    if(ws.rangeChatDirectories[kind]?.key!==key){
      const previous=ws.rangeChatDirectories[kind];
      clearTimeout(previous?.timer);previous?.controller?.abort();
      previous?.labels?.controller.abort();
      ws.rangeChatDirectories[kind]={key,query:"",type:kind==="private" ? "p2p" : "group",known:new Map(),chats:new Map(),labels:{requested:new Set(),controller:new AbortController()},loaded:false,loading:false,hasMore:false,token:"",error:"",pages:0,warnings:[]};
      larkChatElement(kind,"search").value="";
    }
    return ws.rangeChatDirectories[kind];
  }

  function selectLarkChat(kind, id, selected) {
    const ids=larkChatIDs(kind);
    if(selected && !ids.includes(id)){
      if(larkChatIDs().length>=32){notice(`lark-${kind}-chat-selection-error`,"最多选择 32 个会话，请先移除已选会话。");return;}
      ids.push(id);
    }
    if(workspaceUI.workspaceView)workspaceUI.workspaceView.rangeSelectedChats[kind]=selected ? ids : ids.filter(x=>x!==id);
    for(const type of ["private","groups"])notice(`lark-${type}-chat-selection-error`,"");
    if(workspaceUI.workspaceView)workspaceUI.workspaceView.rangeDirty=true;
    renderRangeMessages();
  }

  function larkChatPickerActive(kind) {
    return $("notification-detail").open && $(`lark-${kind}-settings`).open && !larkChatElement(kind,"selection").hidden && larkChatElement(kind,"picker").open;
  }

  function renderLarkChatPicker(ws, connection, kind) {
    const dir=larkChatDirectory(ws,connection,kind), ids=larkChatIDs(kind),noun=kind==="private" ? "人员" : "群聊";
    const ready=connection?.validation?.status==="valid",busy=$("lark-fields").disabled,blocked=!ready || busy;
    const needsPlatform=!$("lark-connection").value,hidden=kind==="private" ? larkAllChats() : $("lark-groups-scope").checked;
    $(kind==="private" ? "lark-scope" : "lark-groups-scope").disabled=blocked;
    larkChatElement(kind,"selection").hidden=hidden;
    larkChatElement(kind,"picker-summary").setAttribute("aria-disabled",String(blocked));
    larkChatElement(kind,"picker-hint").textContent=needsPlatform ? "请先选择平台，再选择会话。" : !connection ? "所选平台不可用，请重新选择。" : !ready ? "请先在「管理平台」中验证所选连接，再选择会话。" : "";
    larkChatElement(kind,"picker-hint").hidden=ready;
    larkChatElement(kind,"search").disabled=blocked;
    if(blocked || hidden){
      larkChatElement(kind,"picker").open=false;
      if(dir.loading || dir.timer)stopRangeChatSearch(kind);
    }
    const known=new Map((ws.messages?.config.platform_id===connection?.id ? ws.messages?.lark?.chats || [] : []).map(chat=>[chat.chat_id,chat]));
    for(const [id,chat] of dir.known)known.set(id,chat);
    if(ready && !busy && !hidden && $("notification-detail").open)for(const id of ids){
      if(!known.get(id)?.name && !dir.labels.requested.has(id))void loadLarkChatLabel(ws,connection,kind,dir,id);
    }
    larkChatElement(kind,"selected").replaceChildren(...ids.map(id=>{
      const chat=known.get(id),label=larkChatLabel(chat,id),button=document.createElement("button");
      button.type="button";button.textContent=`${label} ×`;button.title=id;button.setAttribute("aria-label",`移除${noun}：${label}`);
      button.disabled=blocked;
      button.addEventListener("click",()=>{if(ws===workspaceUI.workspaceView && !$("lark-fields").disabled && !button.disabled)selectLarkChat(kind,id,false);});return button;
    }));
    larkChatElement(kind,"picker-summary").textContent=!ready ? needsPlatform ? "请先选择平台" : "请先验证平台" : ids.length ? `已选 ${ids.length} ${kind==="private" ? "人" : "个群聊"} · 编辑` : `选择${noun}`;
    const query=dir.query,chats=[...dir.chats.values()];
    if(!query)chats.sort((a,b)=>(a.name || a.chat_id).localeCompare(b.name || b.chat_id,"zh-CN"));
    larkChatElement(kind,"options").replaceChildren(...chats.map(chat=>{
      const label=document.createElement("label"),input=document.createElement("input"),text=document.createElement("span");
      label.className="lark-chat-option";input.type="checkbox";input.value=chat.chat_id;input.checked=ids.includes(chat.chat_id);input.disabled=blocked || dir.loading || !input.checked && larkChatIDs().length>=32;
      text.textContent=larkChatLabel(chat,chat.chat_id);label.title=chat.chat_id;
      label.append(input,text);input.addEventListener("change",()=>{
        if(ws!==workspaceUI.workspaceView || ws.rangeChatDirectories?.[kind]!==dir || $("lark-fields").disabled || input.disabled)return;
        selectLarkChat(kind,chat.chat_id,input.checked);
      });return label;
    }));
    const warningText=dir.warnings.map(w=>{
      const name={group:"群聊",user:"人员私聊",bot:"机器人私聊"}[w.source] || "部分会话";
      if(w.code==="refine_query")return `${name}结果较多，请输入更完整的名称`;
      if(w.code==="permission_denied")return `${name}搜索权限不足，请补充授权；也可清空关键词浏览会话列表`;
      return `${name}搜索暂不可用，可重试`;
    }).join("；");
    const summary=dir.loading && !dir.loaded ? (query ? "正在搜索…" : `正在加载…已有 ${chats.length} 个结果`) : !dir.loaded ? (query ? "等待搜索…" : `输入${kind==="private" ? "联系人姓名" : "群名"}可远程搜索。`) : query ? `已找到 ${chats.length} 个结果${dir.hasMore ? "，可加载更多" : ""}${!chats.length ? (dir.warnings.length ? " · 当前未返回匹配会话" : " · 无匹配会话") : ""}` : `已加载 ${chats.length} 个结果${dir.hasMore ? "，可加载更多或输入名称搜索" : ""}${!chats.length ? " · 暂无会话" : ""}`;
    larkChatElement(kind,"picker-status").textContent=!ready ? "请先选择并验证飞书连接。" : dir.error || `${summary}${warningText ? `；${warningText}` : ""}`;
    larkChatElement(kind,"more").hidden=!dir.hasMore;larkChatElement(kind,"more").disabled=blocked || dir.loading || dir.chats.size>=10000 || dir.pages>=100;
    larkChatElement(kind,"refresh").textContent=query ? "重新搜索" : "刷新列表";
    larkChatElement(kind,"refresh").disabled=blocked || dir.loading || !!dir.timer;
  }

  async function loadLarkChatLabel(ws,connection,kind,dir,id) {
    const epoch=state.catalog?.service_epoch;
    dir.labels.requested.add(id);
    try{
      const page=await request("/v1/platform/lark/chats",{service_epoch:epoch,...ws.room,caller:{kind:"human",id:ws.operator},platform_id:connection.id,platform_version:connection.version,chat_id:id},undefined,40000,dir.labels.controller.signal);
      const current=ws.rangeChatDirectories?.[kind];
      if(ws!==workspaceUI.workspaceView || epoch!==state.catalog?.service_epoch || disposed || current?.labels!==dir.labels || $("lark-connection").value!==connection.id || dir.labels.controller.signal.aborted)return;
      const chat=page.chats?.find(chat=>chat.chat_id===id);
      if(chat?.name){current.known.set(id,chat);renderRangeMessages();}
    }catch{
      // Metadata failure keeps the exact saved selection and its ID fallback.
    }
  }

  async function loadLarkChats(kind, reset=false) {
    if(disposed)return;
    const ws=workspaceUI.workspaceView,epoch=state.catalog?.service_epoch,connection=ws?.larkPlatforms?.find(x=>x.id===$("lark-connection").value);
    if(!ws || !epoch || connection?.validation?.status!=="valid" || $("lark-fields").disabled || disposed || !larkChatPickerActive(kind))return;
    const dir=larkChatDirectory(ws,connection,kind);
    if(dir.loading || !reset && dir.loaded && !dir.hasMore)return;
    const token=reset ? "" : dir.token;
    if([...dir.query].length>50){dir.error="搜索名称最多 50 个字符。";renderRangeMessages();return;}
    clearTimeout(dir.timer);dir.timer=null;dir.controller=new AbortController();
    dir.loading=true;dir.error="";renderRangeMessages();
    try{
      const page=await request("/v1/platform/lark/chats",{service_epoch:epoch,...ws.room,caller:{kind:"human",id:ws.operator},platform_id:connection.id,platform_version:connection.version,page_token:token,query:dir.query,type:dir.type},undefined,40000,dir.controller.signal);
      if(ws!==workspaceUI.workspaceView || epoch!==state.catalog?.service_epoch || ws.rangeChatDirectories?.[kind]!==dir || disposed || !larkChatPickerActive(kind))return;
      if(!Array.isArray(page.chats) || typeof page.has_more!=="boolean" || page.has_more && (!page.page_token || page.page_token===token))throw Error("invalid page");
      if(reset)clearResults(dir,kind);
      for(const chat of page.chats){
        const mode=chat.chat_mode || chat.mode;
        if(kind==="private" ? mode!=="p2p" : !["group","topic"].includes(mode))continue;
        dir.chats.set(chat.chat_id,chat);dir.known.set(chat.chat_id,{...chat,name:chat.name || dir.known.get(chat.chat_id)?.name});
      }
      for(const warning of page.search_warnings || [])if(!dir.warnings.some(w=>w.source===warning.source && w.code===warning.code))dir.warnings.push(warning);
      dir.loaded=true;dir.hasMore=page.has_more;dir.token=page.page_token || "";dir.pages++;
      if(dir.hasMore && (dir.chats.size>=10000 || dir.pages>=100))dir.error="已达会话列表加载上限，请输入更完整的名称搜索。";
    }catch(e){
      if(!disposed && ws===workspaceUI.workspaceView && ws.rangeChatDirectories?.[kind]===dir && !dir.controller.signal.aborted){
        if(!transientReadFailure(e))clearResults(dir,kind);
        const errors={conflict:"连接已变化，请刷新通知设置并核对连接。",identity_mismatch:"飞书登录账号已变化，请重新验证连接后刷新会话列表。",permission_denied:"读取会话的权限不足，请检查授权并重新验证连接。",credential:"飞书连接未验证或登录已失效，请重新验证连接。",cursor_expired:"会话列表已变化，请刷新会话列表后继续选择。"};
        dir.error=errors[e.code] || "会话列表读取失败，已选会话保留；可刷新列表重试。";
      }
    }finally{
      dir.loading=false;
      if(!disposed && ws===workspaceUI.workspaceView && ws.rangeChatDirectories?.[kind]===dir)renderRangeMessages();
    }
  }

  function clearResults(dir,kind) {
    // Retain only selected labels across queries and refreshed pages.
    const selected=new Set(larkChatIDs(kind));
    dir.chats=new Map();
    dir.known=new Map([...dir.known].filter(([id])=>selected.has(id)));
    dir.warnings=[];dir.pages=0;dir.loaded=dir.hasMore=false;dir.token="";
  }

  function resetLarkChatSearch(ws,kind,dir,query) {
    clearTimeout(dir.timer);dir.controller?.abort();
    const next={key:dir.key,query,type:dir.type,known:dir.known,labels:dir.labels,loading:false,error:""};
    clearResults(next,kind);
    return ws.rangeChatDirectories[kind]=next;
  }

  function queueLarkChatSearch(kind,composing=false,delay=300) {
    const ws=workspaceUI.workspaceView;if(!ws || larkChatElement(kind,"search").disabled)return;
    const connection=ws.larkPlatforms?.find(x=>x.id===$("lark-connection").value);
    let dir=larkChatDirectory(ws,connection,kind);
    const query=larkChatElement(kind,"search").value.trim();
    if(query!==dir.query)dir=resetLarkChatSearch(ws,kind,dir,query);
    clearTimeout(dir.timer);dir.timer=null;
    if([...query].length>50)dir.error="搜索名称最多 50 个字符。";
    else if(!composing && !dir.loaded && !dir.loading && larkChatPickerActive(kind)){
      dir.timer=setTimeout(()=>{dir.timer=null;if(!disposed && ws===workspaceUI.workspaceView && ws.rangeChatDirectories?.[kind]===dir)void loadLarkChats(kind);},query ? delay : 0);
    }
    renderRangeMessages();
  }

  function stopRangeChatSearch(kind) {
    const ws=workspaceUI.workspaceView;if(!ws)return;
    for(const type of kind ? [kind] : ["private","groups"]){
      const dir=ws.rangeChatDirectories?.[type];if(!dir)continue;
      if(ws.larkChatComposing)ws.larkChatComposing[type]=false;
      clearTimeout(dir.timer);dir.controller?.abort();
      const labels=kind ? dir.labels : {requested:new Set(),controller:new AbortController()};
      if(!kind)dir.labels.controller.abort();
      ws.rangeChatDirectories[type]={...dir,labels,loading:false,timer:null,controller:null};
    }
  }

  function renderRangeMessages() {
    if(disposed)return;
    const ws=workspaceUI.workspaceView,data=ws?.messages;
    $("lark-fields").disabled=!data || notificationWritePending(ws) || !!ws?.messagesSending || !!ws?.notificationToggle || roomsUI.managementBusy();
    $("lark-save").disabled=true;$("lark-sync").disabled=true;
    if(!data) return;
    const fresh=!!ws.rangeRestore || ws.rangeFilled !== data.config.platform_id+":"+data.subscription_id+":"+data.subscription_version && !ws.rangeDirty;
    const c=ws.rangeRestore || (fresh ? data.config : rangeMessagesDraft());
    const platforms=ws.larkPlatforms || [];
    const options=[new Option("请选择连接", ""), ...platforms.map(x=>new Option(`${x.name} · ${x.validation?.username || "待验证"}`,x.id))];
    if(c.platform_id && !platforms.some(x=>x.id===c.platform_id))options.push(new Option("原连接暂不可用",c.platform_id));
    setSelectOptions("lark-connection", options, c.platform_id || "");$("lark-connection").hidden=true;
    const target=JSON.stringify(activeNotificationTarget(ws));
    setSelectOptions("lark-target",[new Option("固定接收者",target)],target);$("lark-target").disabled=true;
    if(fresh){
      $("lark-scope").checked=c.private?.scope==="all";$("lark-groups-scope").checked=c.groups?.scope==="all";$("lark-enabled").checked=!!c.enabled;
      $("lark-private-enabled").checked=!!c.private?.enabled;$("lark-groups-enabled").checked=!!c.groups?.enabled;
      ws.rangeSelectedChats={private:[...(c.private?.chat_ids || [])],groups:[...(c.groups?.chat_ids || [])]};
      $("lark-group").checked=!!c.groups?.at_me;$("lark-group-mode").value=c.groups?.message_mode || "mentions";$("lark-all").checked=!!c.groups?.at_all;
      $("lark-interval").value=c.interval_seconds || 10;fillBackfill("lark",c);
      ws.rangeFilled=data.config.platform_id+":"+data.subscription_id+":"+data.subscription_version;
      ws.rangeRestore=null;
    }
    ws.larkSelectionPlatform=c.platform_id;
    $("lark-groups-scope-option").hidden=ws.rangeDefaults?.groups?.scope!=="all" && !data.lark?.search;
    $("lark-group-mode-all").disabled=false;
    const groupAll=$("lark-group-mode").value==="all";
    $("lark-group-cost-warning").hidden=!$("lark-groups-enabled").checked || !$("lark-groups-scope").checked || !groupAll;
    $("lark-group").disabled=groupAll;$("lark-all").disabled=groupAll;$("lark-group-mentions").hidden=groupAll;
    $("lark-scope-help").hidden=!larkAllChats();
    const draft=rangeMessagesDraft(), dirty=rangeConfigKey(draft)!==rangeConfigKey(data.config) || !data.subscription_id && !!draft.platform_id, connection=platforms.find(x=>x.id===draft.platform_id);
    const scopeError=draft.enabled && !draft.private.enabled && !draft.groups.enabled ? "请选择至少一种接收内容。" : draft.private.enabled && draft.private.scope==="specified" && !draft.private.chat_ids.length ? "请至少选择一个人员私聊，或关闭人员私聊接收。" : draft.groups.enabled && draft.groups.scope!=="all" && !draft.groups.chat_ids.length ? "请至少选择一个群聊，或关闭群聊接收。" : "";
    const backfillError=renderBackfill("lark",!!data.subscription_id && (!!data.lark?.baseline || data.status!=="disabled"),data.lark?.baseline || data.config.backfill_start);
    const valid=!backfillError && (!draft.enabled || connection?.validation?.status==="valid") && draft.target.mode==="inbox" && (!draft.enabled || draft.private.enabled || draft.groups.enabled) && (!draft.private.enabled || draft.private.scope==="all" || draft.private.chat_ids.length>0) && (!draft.groups.enabled || draft.groups.scope==="all" || draft.groups.chat_ids.length>0) && draft.interval_seconds>=3 && draft.interval_seconds<=3600;
    $("lark-save").disabled=notificationWritePending(ws)||!ws.messagesConnected||!!ws.messagesSending||roomsUI.managementBusy()||!valid||!dirty;
    $("lark-sync").disabled=notificationWritePending(ws)||!ws.messagesConnected||!!ws.messagesSending||roomsUI.managementBusy()||dirty||!data.config.enabled;
    $("lark-save").textContent=ws.messagesSending==="configure" ? "保存中…" : "保存设置";
    $("lark-sync").textContent=ws.messagesSending==="sync" ? "请求中…" : "立即同步";
    $("lark-state").textContent=!ws.messagesConnected ? "状态不可读" : dirty ? "待保存" : !data.config.enabled ? "通知已暂停" : data.error_code ? "需处理" : data.status==="disabled" ? "采集未启动" : "";
    notice("lark-account",connection?.validation?.status==="valid" ? `接收账号：${connection.validation.username}` : draft.platform_id ? "请先核验此平台账号。" : "请从上方选择平台详情。");
    for(const kind of ["private","groups"])renderLarkChatPicker(ws,connection,kind);
    $("lark-feedback").textContent=ws.messagesSending ? "正在处理…" : ws.messagesFeedback || (dirty ? "有未保存的更改" : "");
    const errors={...connectionsUI.connectionValidationErrors,...notificationTargetErrors,capacity:"来源容量已满，进度保留；释放容量后显式同步。",binding_changed:"连接身份已变化；旧订阅保留，请核对原账号。",identity_mismatch:"账号已变化，进度保留；请核对原账号并重新验证连接。",credential_unavailable:"登录凭据不可用，进度保留；请验证连接，原账号下已开启的通知会自动恢复。",credential_rejected:"登录已失效，进度保留；请在原 profile 完成用户授权并验证连接，原账号下已开启的通知会自动恢复。",permission_denied:"读取权限不足，进度保留；请检查用户授权范围并验证连接，原账号下已开启的通知会自动恢复。",cursor_expired:"游标已过期，将在同一时间窗重扫。",query_failed:"读取失败，将退避重试。"};
    notice("lark-error",ws.messagesError || scopeError || (!ws.messagesConnected ? "通知状态暂不可读。" : errors[data.delivery_error_code] || errors[data.error_code] || data.error_code || ""));
    const d=data.lark || {}, date=x=>settingsUI.formatDate(x);
    const diagnostics=[notificationSyncSummary(data)];
    if(d.excluded_items>0)diagnostics.push(`本人自聊历史已排除 ${d.excluded_items}`);
    if(!d.search && data.subscription_id && data.config.private?.enabled && data.config.private?.scope==="all" && !d.directory_complete)diagnostics.push(d.directory_scanning ? `会话目录加载中（${d.directory_pages || 0} 页）` : "会话目录尚未加载完整");
    if(!d.search)for(const [count,label] of [[d.failed_chats,"读取受阻"],[d.unlisted_chats,"不在最新目录"],[d.gap_chats,"积压超过 24 小时"],[d.unchecked,"待检查会话"]])if(count>0)diagnostics.push(`${label} ${count}`);
    $("lark-diagnostics").textContent=diagnostics.join(" · ");
    const branches=d.search?.branches || [];
    $("lark-branch-status").hidden=!d.search;
    $("lark-branch-status").replaceChildren(...branches.map(b=>{
      const li=document.createElement("li"),name={private:"人员私聊",groups:"群聊消息",own:"群内本人上下文"}[b.kind] || b.kind;
      const progress=b.completed ? `已检查至 ${date(b.completed*1000)}` : "等待完成首个时间窗";
      const stage=b.stage==="page" ? `当前页 ${b.page_done}/${b.page_items}` : b.stage==="search" ? "正在查询" : "等待检查";
      li.textContent=`${name} · ${progress} · ${stage}${b.start ? ` · 当前范围 ${date(b.start*1000)} 至 ${date(b.end*1000)}` : ""}${b.last_success ? ` · 最近完成 ${date(b.last_success)}` : ""}${b.error_code ? ` · 读取受阻：${errors[b.error_code] || b.error_code}` : ""}${b.retry_at ? ` · 重试 ${date(b.retry_at)}` : ""}`;return li;
    }));
    const chats=(d.chats || []).filter(x=>x.relationship==="self" || x.relationship==="pending" || x.error_code || x.scan || !x.completed);
    $("lark-chat-status").hidden=!chats.length;
    $("lark-chat-status").replaceChildren(...chats.map(x=>{const li=document.createElement("li");li.textContent=`${x.name || x.chat_id} · ${x.relationship==="self" ? "本人自聊，已排除自动接收与处理" : x.relationship==="pending" ? `会话关系待核验${x.error_code ? `（${x.error_code}）` : ""}` : x.error_code ? `读取受阻 ${x.error_code}${x.retry_at ? `，重试 ${date(x.retry_at)}` : ""}` : x.scan ? `检查中（${x.scan.pages} 页）` : "待检查"}`;return li;}));
    onboardingUI.renderMemberPlatformAddition();
  }

  async function changeRangeMessages(action) {
    if(disposed)return;
    const ws=workspaceUI.workspaceView;if(!ws?.messages || ws.messagesSending || $(action==="configure"?"lark-save":"lark-sync").disabled)return;
    const payload={service_epoch:state.catalog.service_epoch,caller:{kind:"human",id:ws.operator},...ws.room,provider:"lark",channel:"messages",subscription_id:ws.messages.subscription_id,subscription_version:ws.messages.subscription_version};
    const scope=ws.notificationScope;
    if(action==="configure")payload.config=rangeMessagesDraft();
    else payload.target=notificationRequestTarget(activeNotificationTarget(ws));
    if(action==="configure" && ws.notificationAddition?.key===scope && await onboardingUI.captureMemberPlatformDraft(payload.config))return;
    beginNotificationWrite(ws,scope);
    ws.messagesRevision=(ws.messagesRevision||0)+1;ws.messagesSending=action;ws.messagesError="";
    const revision=ws.messagesRevision;
    const current=()=>!disposed && notificationContextCurrent(ws,scope,payload.service_epoch) && ws.messagesRevision===revision;
    renderRangeMessages();
    try{
      const data=await request(`/v1/platform/notifications/${action}`,payload);
      if(!current())return;ws.notificationObservationConflict=null;if(data.config.platform_id!==ws.notificationPlatformID || !sameNotificationTarget(data.config.target,activeNotificationTarget(ws)))throw Error("Notification scope mismatch");const replaced=ws.messages.subscription_id && ws.messages.subscription_id!==data.subscription_id;ws.messages=data;ws.rangeSources=[...(ws.rangeSources || []).filter(s=>s.config.platform_id!==data.config.platform_id || !sameNotificationTarget(s.config.target,data.config.target)),data];ws.messagesConnected=true;ws.rangeDirty=false;ws.rangeFilled=null;ws.messagesFeedback=action==="sync" ? "已发起同步，结果将自动更新。" : replaced ? "已为新连接开启订阅，旧订阅已暂停。" : "设置已保存。";
    }catch(e){if(current()){if(e.code==="conflict" && action==="configure")ws.notificationObservationConflict=scope;ws.messagesError=e.code==="conflict"?"设置或账号已变化，草稿已保留；点击刷新读取最新配置并核对后重新编辑。":"结果未确认，请刷新状态；不会自动重发。";}}
    finally{ws.notificationWrites?.delete(scope);if(current()){ws.messagesRevision++;ws.messagesSending=false;renderNotifications();}else if(ws===workspaceUI.workspaceView)renderNotifications();}
  }

  function select(ws,id,cached) {
    selectLarkPlatform(ws,id);
    if(cached){
      ws.messages=structuredClone(cached.view);ws.rangeRestore=structuredClone(cached.config);ws.rangeChatDirectories=cached.directories;ws.rangeDirty=true;ws.notificationObservationConflict=cached.conflict ? ws.notificationScope : null;
      for(const kind of ["private","groups"])larkChatElement(kind,"search").value=cached.directories?.[kind]?.query || "";
    }
  }
  const listeners = [];
  function on(element,type,handler) {
    const active = (...args) => { if(!disposed)return handler(...args); };
    element.addEventListener(type,active);
    listeners.push(()=>element.removeEventListener(type,active));
  }

  function mount() {
    for(const id of ["enabled","connection","target","private-enabled","groups-enabled","scope","groups-scope","group","group-mode","all","interval","backfill","backfill-start"]) on($("lark-"+id),"change",()=>{
      if(id==="connection" && workspaceUI.workspaceView)selectLarkPlatform(workspaceUI.workspaceView,$("lark-connection").value);
      else if(workspaceUI.workspaceView)workspaceUI.workspaceView.rangeDirty=true;renderRangeMessages();
      if(id==="scope" && larkChatPickerActive("private"))void loadLarkChats("private");
    });

    for(const kind of ["private","groups"]){
      on(larkChatElement(kind,"picker-summary"),"click",event=>{if(larkChatElement(kind,"search").disabled)event.preventDefault();});
      on(larkChatElement(kind,"picker"),"toggle",()=>{
        if(larkChatElement(kind,"search").disabled)larkChatElement(kind,"picker").open=false;
        if(!larkChatElement(kind,"picker").open)stopRangeChatSearch(kind);
        else {queueLarkChatSearch(kind,false,0);void loadLarkChats(kind);}
      });
      on($(`lark-${kind}-settings`),"toggle",()=>{
        if(!$(`lark-${kind}-settings`).open){larkChatElement(kind,"picker").open=false;stopRangeChatSearch(kind);}
      });
      on(larkChatElement(kind,"search"),"compositionstart",()=>{if(workspaceUI.workspaceView)(workspaceUI.workspaceView.larkChatComposing ||= {})[kind]=true;queueLarkChatSearch(kind,true);});
      on(larkChatElement(kind,"search"),"compositionend",()=>{if(workspaceUI.workspaceView)(workspaceUI.workspaceView.larkChatComposing ||= {})[kind]=false;queueLarkChatSearch(kind);});
      on(larkChatElement(kind,"search"),"input",event=>queueLarkChatSearch(kind,event.isComposing || workspaceUI.workspaceView?.larkChatComposing?.[kind]));
      on(larkChatElement(kind,"more"),"click",()=>loadLarkChats(kind));
      on(larkChatElement(kind,"refresh"),"click",()=>loadLarkChats(kind,true));
    }

    on($("lark-backfill-start"),"input",()=>{if(workspaceUI.workspaceView)workspaceUI.workspaceView.rangeDirty=true;renderRangeMessages();});

    on($("lark-save"),"click",()=>changeRangeMessages("configure"));

    on($("lark-sync"),"click",()=>changeRangeMessages("sync"));

    on($("lark-manage-platforms"),"click",async()=>{await settingsUI.openSettings("platforms");});

  }
  function dispose() { stopRangeChatSearch(); disposed = true; for(const release of listeners.splice(0))release(); }
  return {
 channel:"messages",supports:item=>(item?.provider || item)==="lark",
 acceptList(ws,data){ws.rangeDefaults=data.lark_defaults;ws.rangeSources=(ws.allSubscriptions || []).filter(v=>v.provider==="lark" && v.channel==="messages");},

    mount, dispose, stop:stopRangeChatSearch, select, render:renderRangeMessages,
    configKey:rangeConfigKey, draft:rangeMessagesDraft, change:changeRangeMessages,
    setEnabled: enabled => { $("lark-enabled").checked=!!enabled; },
    attentionSlot: () => $("lark-attention-slot"),
    manageButton: () => $("lark-manage-platforms"),
    setAdditionMode: active => { for(const id of ["lark-save","lark-sync-status","lark-feedback"])$(id).hidden=active; },
    saveDisabled: () => $("lark-save").disabled,
    show: visible => { $("notification-panel-messages").hidden=!visible; },
  };
}
