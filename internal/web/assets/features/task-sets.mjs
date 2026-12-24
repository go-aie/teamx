import { relatedRooms, roomKey, sameRoom, roomIdentity, readCollaboration, taskDirectory, relatedStatus, observeRelated } from "./collaboration-related.mjs";
import { collaborationViewURL } from "../collaboration-links.mjs";
import { spaceCacheCurrent, spaceURL } from "../space-context.mjs";
import { taskFilters, createTaskPanel, renderTaskOverview, renderTaskDetail, prerequisiteLabels, scopedTasks } from "./task-panel.mjs";
import { taskKey, isIntegrationStep, taskRefLabel, sameTask, taskWorker } from "./collaboration-presentation.mjs";
import { randomUUID } from "../random-id.mjs";
import { documentContent, documentControls, scrollDocument, bindDocumentImage, showDocumentImage } from "./document-reader.mjs";
import { canPlanTasks } from "./composer-actions.mjs";
import { sameService } from "../client.mjs";

const bytes = data => Uint8Array.from(atob(data), c=>c.charCodeAt(0));
function encode(data) {
  let text = "";
  for (let i=0; i<data.length; i+=32768) text += String.fromCharCode(...data.subarray(i,i+32768));
  return btoa(text);
}

// Display-only identities. Relations retain completed prerequisites, while
// blocked_by describes only the blockers remaining in this snapshot.
export function taskSetGraph(v) {
  const ref=native_id=>({provider:"task-set-view",instance:v.task_set,scope:v.version,native_id});
  const ready=new Set(v.ready),tasks=[],progress=[];
  for(const task of v.tasks){
    const task_ref=ref(task.id);
    tasks.push({ref:task_ref,title:task.title,relations:(task.depends_on||[]).map(id=>({kind:"blocked_by",target:ref(id)}))});
    const result=Object.hasOwn(v.results||{},task.id)?v.results[task.id]:null;
    const blockers=Object.hasOwn(v.blocked_by||{},task.id)?v.blocked_by[task.id]:null;
    let stage="unknown",label="待核对",summary="";
    if(result?.state==="completed"){stage="completed";label="已完成";}
    else if(result?.state==="cancelled"){stage="cancelled";label="已取消";summary=result.reason;}
    else if(!result&&blockers?.length){stage="waiting_dependencies";label="等待依赖";summary="等待 "+blockers.join("、");}
    else if(!result&&ready.has(task.id)){stage="ready";label="可开始";}
    progress.push({task_ref,stage,description:{label,summary,hint:label}});
  }
  return {tasks,progress,filter:"all"};
}

// Progress defines the selected scope, including tasks without a fresh observation.
export function executionGraph(view,verified){
  const progress=view.progress?.length?view.progress:(view.tasks||[]).map(t=>({task_ref:t.ref,description:{label:"执行进展待同步",hint:"执行进展待同步"}}));
  const local=new Map(verified?.tasks.map(t=>[taskKey({...view.root,native_id:t.id}),t]));
  const tasks=scopedTasks(view.tasks||[],progress).map(task=>{
    const ref=task.ref,definition=local.get(taskKey(ref));
    return {...task,...definition,ref,
      relations:task?.relations||definition?.depends_on?.map(native_id=>({kind:"blocked_by",target:{...ref,native_id}}))};
  });
  return {tasks,progress,root:view.root,assignments:view.assignments||[],emptyText:!progress.length?"执行进展待同步":""};
}

export function sourceGraph({tasks,root}){
  const progress=tasks.map(task=>{
    const label=task.native_state||"平台状态未知";
    return {task_ref:task.ref,description:{label,hint:"来源状态 · "+label}};
  });
  return {tasks,root,progress,hideRootHeading:true,emptyText:"此范围内没有可执行项。"};
}

// Task operations always use the source captured when the panel opened.
// A versioned package never resolves links against a member's working tree.
export function createTaskSets({env,runtime,roomsUI,layoutUI,focusTasks}) {
  const {document,window,request} = env, {$,state} = runtime;
  const rail=$("task-sets"), body=$("task-sets-body"), error=$("task-sets-error");
  let context, syncCatalog, scope, pending, dirty=false, release=[];
  const shortcuts=new Map(), history=[], images=new Set();
  const newer=$("task-sets-update");
  let interactionSync=true,readOperation,findDraft,revealStartup,syncDraft;
  let card, page, directoryReturn, focusAfterRun, revision=0;
  function clearImages(){
    for(const clear of images)clear();
    images.clear();
  }
  const identity=()=>JSON.stringify([spaceURL("/"),state.installationID,state.catalog?.service_epoch,state.catalog?.operator]);
  const current = s => s && scope===s && spaceCacheCurrent() && context===identity() && s.caller.id===state.operator && sameService(s,state.info);
  function reset() {
    revision++; history.length=0;disposeDocument();clearImages();
    syncCatalog=syncDraft=null;shortcuts.clear();
    newer.hidden=true;newer.replaceChildren();
    for (const close of release) close();
    release=[]; body.replaceChildren(); body.scrollTop=0; error.textContent=""; dirty=false;
  }
  const add=$("task-sets-add"),moreTrigger=$("task-sets-more"),menu=$("task-sets-menu");
  const refresh=$("task-sets-refresh"),previous=$("task-sets-back");
  let screen, popup;
  function label(control,text){
    control.title=text; control.setAttribute("aria-label",text);
  }
  function header(next){
    dismissMenu();
    screen=next;
    syncDraft?.();
    previous.hidden=!next.back;
    label(previous,next.backLabel||"返回列表");
    refresh.hidden=!next.refresh;
    label(refresh,next.refreshLabel||"刷新");
    $("task-sets-toolbar").hidden=!next.add;
    moreTrigger.hidden=!next.more;
    const items=next.add||next.more||[];
    for(const item of items)if(item.tagName==="BUTTON")item.className="conversation-menu-action";
    menu.replaceChildren(...items);
    runtime.navigationChanged();
  }
  function dismissMenu(focus=false){
    if(!popup)return;
    const {trigger}=popup;
    popup=null;menu.hidden=true;trigger.setAttribute("aria-expanded","false");
    if(focus)trigger.focus({preventScroll:true});
    runtime.navigationChanged();
  }
  function menuItems(){return [...menu.querySelectorAll("button,select")];}
  function toggleMenu(trigger,{last=false,keyboard=true}={}){
    if(pending)return;
    if(popup)return dismissMenu(true);
    trigger.parentElement.append(menu);
    popup={trigger};menu.hidden=false;trigger.setAttribute("aria-expanded","true");
    if(keyboard)menuItems().at(last?-1:0)?.focus();
    runtime.navigationChanged();
  }
  for(const trigger of [add,moreTrigger]){
    trigger.addEventListener("click",e=>toggleMenu(trigger,{keyboard:e.detail===0}));
    trigger.addEventListener("keydown",e=>{
      if(e.key==="Tab"&&e.shiftKey&&popup?.trigger===trigger)dismissMenu();
      if(!["ArrowDown","ArrowUp"].includes(e.key))return;
      e.preventDefault();
      const last=e.key==="ArrowUp";
      if(popup?.trigger===trigger)menuItems().at(last?-1:0)?.focus();
      else toggleMenu(trigger,{last});
    });
  }
  menu.addEventListener("keydown",e=>{
    const items=menuItems(),i=items.indexOf(e.target);
    if(e.key==="Tab"){
      if(e.target===items.at(e.shiftKey?0:-1))dismissMenu(true);
      return;
    }
    if(e.target.tagName==="SELECT")return;
    const next={Home:0,End:-1,ArrowUp:i-1,ArrowDown:(i+1)%items.length}[e.key];
    if(next!==undefined){e.preventDefault();items.at(next).focus();}
  });
  document.addEventListener("pointerdown",e=>{
    if(popup&&!menu.contains(e.target)&&!popup.trigger.contains(e.target))dismissMenu();
  });
  function canLeave(){
    return !dirty||window.confirm("放弃未保存的任务修改？");
  }
  function hide(){
    scope=null;card=null;pending=null;directoryReturn=null;focusAfterRun=null;
    rail.hidden=true;body.inert=false;body.removeAttribute("aria-busy");
    refresh.setAttribute("aria-busy","false");
    reset();header({});
  }
  function close(force=false){
    if(!scope||!force&&!canLeave())return;
    const restore=card?.restore || focusTasks;
    hide();layoutUI.closeAuxiliary("task-sets");
    if(!force)restore();
  }
  function back(){
    if(popup)return dismissMenu(true);
    if(!screen.back)return close();
    if((pending&&!pending.readingSource)||!canLeave())return;
    // A platform read can outlive the mobile page. Invalidate its response
    // before returning to the directory, without interrupting a pending write.
    if(pending){revision++;pending=null;refresh.setAttribute("aria-busy","false");}
    return screen.back();
  }
  $("task-sets-close").addEventListener("click",()=>close());
  $("task-sets-expand").addEventListener("click",()=>layoutUI.toggleAuxiliaryExpanded());
  previous.addEventListener("click",back);
  refresh.addEventListener("click",()=>run(screen.refresh));
  rail.addEventListener("keydown",event=>{
    if(event.key!=="Escape"||event.defaultPrevented||event.isComposing||event.target.matches("select:open")||document.querySelector("dialog:modal"))return;
    event.preventDefault();
    if(!event.repeat)back();
  });
  const toList=()=>run(list);
  function overviewHeader(options={}){
    header({name:"overview",...(card?{back:()=>close(),backLabel:"返回会话"}:{back:toList}),...options});
  }
  function el(tag,text="",style="") {
    const n=document.createElement(tag); n.className=style; n.textContent=text; return n;
  }
  function bar(...buttons) {
    const row=el("div","","task-bar"); row.append(...buttons); return row;
  }
  async function run(fn) {
    if (!fn || pending || !current(scope)) return;
    const s=scope,operation={};
    const initialFocus=document.activeElement;
    focusAfterRun=initialFocus;
    if(fn===screen.refresh){
      operation.overview=screen.snapshot?.();
      refresh.setAttribute("aria-busy","true");
    }
    error.textContent=""; pending=operation; body.inert=true; body.setAttribute("aria-busy","true");
    try { await fn(); }
    catch(e) { if (pending===operation&&current(s)) error.textContent=e.message || "读取失败，请重试。"; }
    finally {
      if (pending===operation) {
        pending=null; body.inert=false; body.removeAttribute("aria-busy");
        refresh.setAttribute("aria-busy","false");
        if(document.activeElement===document.body||document.activeElement===initialFocus){
          const target=focusAfterRun?.isConnected&&!focusAfterRun.hidden?focusAfterRun:previous.hidden?add:previous;
          target.focus({preventScroll:true});
        }
        focusAfterRun=null;
        runtime.navigationChanged();
      }
    }
  }
  function button(label,fn,style="secondary-button") {
    const b=el("button",label,style); b.type="button"; b.addEventListener("click",()=>{
      if(popup)dismissMenu(true);
      return run(()=>fn(b));
    }); return b;
  }
  const call=(action,data)=>query("tasksets",{action,...data});
  async function query(path,data={}) {
    const s=scope;
    if (!current(s)) throw Error("会话已变化，请重新打开「任务」。");
    const started=revision;
    let value;
    try { value=await request("/v1/collaboration/"+path,{...s,...data},undefined,55000); }
    catch(e){
      if(current(s)&&started===revision&&["file","files","image"].includes(data.action)&&
        (e.code==="identity"||[401,403,404].includes(e.status)))unavailable();
      throw e;
    }
    if (!current(s)||started!==revision) throw Error("会话已变化。");
    return value;
  }
  const read = v=>({task_set:v.task_set,version:v.version});
  const write = v=>({task_set:v.task_set,expected_revision:v.revision});

  const update = async (v,action,data={})=>detail(await call(action,{...write(v),...data}));
  function caption(v){
    if(v.collaboration_room)return "v"+v.version+" · 已冻结 · 协作进展待同步";
    if(v.reserved)return "v"+v.version+" · 启动待核对，请回原会话查看启动卡";
    const state=v.completed||v.cancelled?"手动执行":"草稿";
    return [state+" v"+v.version,state==="草稿"?v.count+" 项":"已完成 "+v.completed+"/"+v.count,v.cancelled?"已取消 "+v.cancelled:"",v.archived?"已归档":""].filter(Boolean).join(" · ");
  }
  function importButton(v) {
    const file=el("input"); file.type="file"; file.accept=".zip";
    const s=scope;
    let origin;
    file.addEventListener("change",()=>run(async()=>{
      const zip=file.files[0];
      if (!zip || !current(s) || origin!==screen) return;
      if (zip.size>37*1024*1024) throw Error("ZIP 文件过大。");
      const data=encode(new Uint8Array(await zip.arrayBuffer()));
      if (!current(s)||origin!==screen) return;
      if (v) {
        if (window.confirm(`用 ${zip.name} 整体替换 v${v.version} 的任务和附件？`)) await update(v,"update",{zip:data});
      } else {rememberAdd();await create({zip:data});}
    }));
    return button(v?"上传新版本":"导入 ZIP",()=>{origin=screen;file.click();});
  }
  const rooms=()=>state.catalogConnected?relatedRooms(scope,state.catalog?.rooms):[];
  const signature=()=>JSON.stringify([state.catalogConnected,rooms().map(r=>[roomIdentity(r),r.status,r.name,r.collaboration])]);
  function sourceName(room){
    const provider=room?.collaboration.root?.provider;
    return provider==="builtin"?"TeamX 内置":state.platformGuidance?.find(p=>p.provider===provider)?.label||"";
  }
  function shortcut(room,style="text-button"){
    const jump=button(room.collaboration.control_status==="ended"?"查看协作记录":"进入协作",()=>{
      if(rooms().some(r=>sameRoom(room,r))&&roomsUI.openRoomLink(room))close(true);
      else throw Error("协作暂不可用，请刷新后重试。");
    },style);
    shortcuts.set(jump,room);
    syncShortcut(jump,room);
    return jump;
  }
  function syncShortcut(jump,current){
    jump.disabled=!current||!roomsUI.canStartSelection(current);
    jump.title=jump.disabled?"会话暂不可用，请稍后再试。":current.name;
  }
  async function list(){
    const s=scope;
    syncCatalog=null;
    const [local,catalog,links]=await Promise.allSettled([call("list"),runtime.refreshCatalog(),query("task-link-options")]);
    if(!current(s))return;
    directory(local.status==="fulfilled"?local.value:null,catalog.status==="fulfilled"&&state.catalogConnected,links.value);
  }
  function directory(items,connected,links){
    const expanded=directoryReturn?.expanded??body.querySelector(".task-history")?.open,scroll=directoryReturn?.scroll??body.scrollTop;
    const focus=directoryReturn?.focus??document.activeElement?.dataset?.directory;
    directoryReturn=null;
    reset();
    const key=signature();
    syncCatalog=()=>{if(key!==signature())directory(items,state.catalogConnected,links);};
    const actions=[button("新建任务集",newPlan),importButton()];
    if(links?.enabled&&!links.accounts_unavailable)actions.push(button("关联已有任务",()=>linkForm(links.accounts)));
    header({name:"directory",add:actions,refresh:list});
    if(!items)body.append(el("p","内置任务集未加载，请刷新重试。","quiet"));
    if(!connected)body.append(el("p","协作状态暂不可读，请刷新重试。","quiet"));
    if(links?.accounts_unavailable)body.append(el("p","来源账号暂不可读，仍可解除关联。","quiet"));
    if(!links)body.append(el("p","外部关联未加载，请刷新重试。","quiet"));
    const rows=taskDirectory(items||[],connected?rooms():[],links?.links,links?.executions);
    const count=rows.filter(row=>!row.parent).length;
    const complete=items&&connected&&links;
    $("task-sets-count").textContent=complete ? `共 ${count} 个任务集` : `已加载 ${count} 个任务集`;
    if(!rows.length&&complete){
      const hint=canPlanTasks(state,roomsUI) ? "点输入框的「＋ → 规划任务」请助手生成草稿，或" : "";
      body.append(el("p",hint+"点右上角「＋」新建任务集或导入 ZIP。","quiet"));
    }
    const history=el("details","","task-history"),visible=[];
    history.append(el("summary","历史与归档"));history.open=!!expanded;
    for(const {item,room,link,parent} of rows){
      const row=el("div","","task-directory-row"),status=el("span","","quiet");
      if(link){
        const account=links.accounts.find(a=>a.id===link.platform_id);
        const open=button(link.root.scope+" #"+link.root.native_id,()=>{
          directoryReturn={expanded:history.open,scroll:body.scrollTop,focus:open.dataset.directory};
          return readLink(link,account);
        },"collaboration-task");
        open.dataset.directory=link.link_id;
        status.textContent=["查看当前范围",link.root.provider,account?.name,account?.username,link.root.instance,"已关联"].filter(Boolean).join(" · ");
        open.title=open.textContent;open.append(status);row.append(open);body.append(row);
        continue;
      }
      const root=room?.collaboration.root;
      const ended=room?.collaboration.control_status==="ended";
      if(parent)row.classList.add("task-execution");
      const title=parent
        ? [ended?"历史协作":"本次协作",room.created_at&&new Date(room.created_at).toLocaleString(),room.name].filter(Boolean).join(" · ")
        : item?.title||[room.name,root?.provider!=="builtin"&&root?.native_id?"#"+root.native_id:""].filter(Boolean).join(" ");
      const open=button(title,async()=>{
        const s=scope,saved={expanded:history.open,scroll:body.scrollTop,focus:open.dataset.directory};
        await get(item,room);
        if(!open.isConnected&&current(s))directoryReturn=saved;
      },"collaboration-task");
      open.dataset.directory=JSON.stringify([item?.task_set,room?.room_id,room?.room_instance]);
      open.title=title;open.append(status);row.append(open);
      if(room){
        const jump=shortcut(room,"text-button button-compact");
        jump.dataset.directory=open.dataset.directory+"-jump";row.append(jump);
        visible.push({row,room,display:text=>{status.textContent=[item?"TeamX 内置":sourceName(room),text].filter(Boolean).join(" · ");}});
      }else status.textContent="TeamX 内置 · "+caption(item);
      (item?.archived||ended&&!parent?history:body).append(row);
    }
    if(history.childElementCount>1)body.append(history);
    release.push(observeRelated({window,request,state,root:body,rows:visible}));
    body.scrollTop=scroll;
    if(focus){
      const opener=[...body.querySelectorAll("[data-directory]")].find(n=>n.dataset.directory===focus);
      if(pending)focusAfterRun=opener||add;
      else opener?.focus({preventScroll:true});
    }
  }
  function rememberAdd(){
    directoryReturn??={expanded:body.querySelector(".task-history")?.open,scroll:body.scrollTop,focus:"add"};
  }
  function linkForm(accounts,link="",selected=""){
    rememberAdd();
    reset();header({name:"link",back:toList});
    const form=el("div","","task-form");
    form.addEventListener("input",()=>{dirty=true;});
    body.append(el("h3","关联已有任务"),form);
    if(!accounts.length){
      form.append(el("p","请先在设置中连接支持任务链接的平台账号。","quiet"));
      return;
    }
    const input=el("input","","field-control"),select=el("select","","field-control");
    input.type="url";input.placeholder="粘贴任务链接";input.value=link;
    const urlLabel=el("label","任务链接"),accountLabel=el("label","来源账号");
    urlLabel.append(input);accountLabel.append(select);
    const choose=el("option","请选择账号");choose.value="";select.append(choose);
    for(const account of accounts){
      const option=el("option",accountLabelText(account));option.value=account.id;select.append(option);
    }
    select.value=selected||(accounts.length===1?accounts[0].id:"");
    const submit=button("查看任务范围",async()=>{
      const account=accounts.find(a=>a.id===select.value),task_url=input.value.trim();
      if(!task_url){focusAfterRun=input;throw Error("请填写任务链接。");}
      if(!account){focusAfterRun=select;throw Error("请选择读取任务的账号。");}
      const result=await query("task-link-preview",{task_url,platform_id:account.id,platform_version:account.version,binding:account.binding});
      showSource(result,account,()=>linkForm(accounts,task_url,account.id));
    },"primary");
    form.append(urlLabel,accountLabel,el("p","仅预览平台任务，不会保存关联或启动协作。","quiet"),bar(submit,button("取消",()=>{if(canLeave())return list();})));
    input.addEventListener("keydown",e=>{if(e.key==="Enter"&&!e.isComposing)submit.click();});
    focusAfterRun=input;
  }
  function accountLabelText(a){
    return [a.provider,a.name,a.username,a.instance].filter(Boolean).join(" · ");
  }
  function originalTask(url){
    const link=el("a","查看原任务 ↗");link.href=url;link.target="_blank";link.rel="noopener noreferrer";return link;
  }
  function unlinkButton(link){
    return button("解除关联",async()=>{
      if(!window.confirm("从本会话解除关联？平台任务和已有协作记录将保留。"))return;
      await query("task-link-remove",{link_id:link.link_id,expected_revision:link.revision});
      await list();
    },"text-button");
  }
  function linkHeader(link,account){
    overviewHeader({refreshLabel:"刷新来源",refresh:()=>readLink(link,account),more:[unlinkButton(link)]});
  }
  async function readLink(link,account){
    const sourceAccount=account||link.root;
    function placeholder(){
      reset();
      linkHeader(link,sourceAccount);
      body.append(el("h3",link.root.scope+" #"+link.root.native_id));
    }
    // Keep the current page stable during refresh. Drop all protected
    // material on failure, retaining only the saved reference for removal.
    const operation=pending;
    operation.readingSource=true;
    if(!operation.overview)placeholder();
    let result;
    try{result=await query("task-link-read",{link_id:link.link_id});}
    catch(e){
      if(operation!==pending)return;
      if(operation.overview)placeholder();
      if(!e.status)throw Error("未能读取平台任务，请检查网络后刷新来源。");
      throw e;
    }
    showSource(result,sourceAccount,null,link);
  }
  function showSource(source,account,edit,link){
    reset();
    const overview=el("div"),panel=el("div"),heading=el("h3"),summary=el("p","","quiet"),observation=el("p","","quiet"),goal=el("p");
    const root=source.tasks.find(t=>sameTask(t.ref,source.root)),items=source.tasks.filter(t=>t.kind!=="epic");
    const caption=[accountLabelText(account),source.root.scope+" #"+source.root.native_id,root.native_state,items.length+" 项任务"].filter(Boolean);
    if(items.length&&items.every(t=>["open","completed","not_planned","closed_unknown"].includes(t.state)))
      caption.push("平台已关闭 "+items.filter(t=>t.state!=="open").length+" 项");
    renderTaskOverview(document,{heading,summary,observation,goal},{title:root.title||"任务 #"+source.root.native_id,
      body:root.kind==="epic"?root.body:"",caption:caption.join(" · "),status:link?"已关联 · 平台当前范围":"只读预览 · 未保存关联",complete:true,observedAt:source.observed_at});
    let actions;
    if(link){
      linkHeader(link,account);actions=bar();
      if(source.can_start)actions.append(button("准备协作",()=>linkedStartup(link,account,source),"primary"));
    }else{
      header({name:"preview",back:()=>run(edit),backLabel:"返回关联表单"});
      const operation_id=randomUUID();
      const save=button("关联",async()=>{
        try{
          await query("task-link-save",{operation_id,root:source.root,task_url:source.task_url,platform_id:account.id,platform_version:account.version,binding:account.binding});
        }catch(e){
          if(save.isConnected&&(!e.status||e.outcome==="unknown"))throw Error("关联结果待核对。可再次点击「关联」核对原操作，或返回列表刷新。");
          if(save.isConnected&&([401,403,409].includes(e.status)||e.code==="identity"))edit();
          throw e;
        }
        await list();
      },"primary");
      actions=bar(save,button("取消",list));
      focusAfterRun=save;
    }
    const url=source.task_url||root.url;
    if(url)actions.append(originalTask(url));
    overview.append(actions,heading,summary,observation,goal);
    body.append(overview,panel);
    taskViews({overview,panel,observation,data:sourceGraph(source),filters:taskFilters.source});
  }
  async function get(item,target,resume){
    const s=scope;
    let v;
    if(item){
      try{v=await call("get",{task_set:item.task_set});}
      catch(e){
        if(current(s)&&(e.code==="identity"||[401,403,404].includes(e.status))){
          if(card?.id===item.task_set){
            card.unavailable();
            reset();
            overviewHeader();
            body.append(el("p","计划暂不可用，请返回会话核对访问权限。","quiet"));
          }else unavailable();
        }
        throw e;
      }
    }
    const room=rooms().find(r=>sameRoom(r,v?v.collaboration_room:target));
    if(!room){
      if(v){
        detail(v);
        return v;
      }
      return unavailable();
    }
    const targetRoom=()=>rooms().find(r=>sameRoom(r,room)&&r.status==="ready"&&sameTask(r.collaboration.root,room.collaboration.root));
    let invalidated=false;
    syncCatalog=()=>{if(!targetRoom()){invalidated=true;unavailable();}};
    let view;
    try{
      if(targetRoom())view=await readCollaboration(request,state,room,"view",{task_source:roomIdentity(s)});
    }catch{} // A failed target read must clear any previous execution details.
    if(!current(s))return;
    if(invalidated)return;
    if(!targetRoom()||!sameRoom(view,room)||!sameRoom(view?.source,s)||!sameTask(view?.root,room.collaboration.root)){
      if(v)return detail(v,targetRoom());
      return unavailable(targetRoom());
    }
    const verified=v&&view.publication&&view.root.provider==="builtin"&&view.root.scope===v.task_set&&
      view.publication.version===v.version&&view.publication.digest===v.digest;
    if(verified)detail(v,room,view,false,resume);
    else if(v)detail(v,room,null,true);
    else execution(room,view,resume);
    syncCatalog=()=>{
      const current=targetRoom();
      if(!current)unavailable();
      else if(current.collaboration.control_status!==view.control_status)
        error.textContent="协作状态已变化，请刷新查看。";
    };
  }
  function unavailable(room){
    reset();
    overviewHeader(room?{refresh:()=>get(null,room),refreshLabel:"刷新任务状态"}:{});
    if(room)body.append(bar(shortcut(room)));
    body.append(el("p","协作进展暂不可用，请返回目录核对访问权限。","quiet"));
    if(!pending&&rail.contains(document.activeElement))previous.focus({preventScroll:true});
    runtime.navigationChanged();
  }
  function renderOverview(overview,v,room,view){
    const heading=el("h3"),summary=el("p","","quiet"),observation=view&&el("p","","quiet");
    const root=view?.tasks?.find(t=>sameTask(t.ref,view.root));
    const goal=!v&&root?.kind==="epic"&&el("p");
    const local=!v?"本次协作 · 启动时纳入的任务":(view?"TeamX 内置 · v"+v.version+" · 已冻结":caption(v)+(v.all_cancelled?" · 全部取消":v.all_completed?" · 待整体验收":""));
    const progress=view&&{tasks:view.progress,counts:view.counts,total:view.total,cancelled:view.cancelled,
      unclassified:view.unclassified,freshness:view.freshness};
    renderTaskOverview(document,{heading,summary,observation,goal},{title:v?.title||root?.title||room.name,
      body:root?.body,caption:local,progress,canComplete:view?.control_status!=="pending",status:view&&relatedStatus(view.control_status).text});
    overview.append(heading,summary);
    if(observation)overview.append(observation);
    if(goal)overview.append(goal);
    return observation;
  }
  function execution(room,view,resume){
    reset();
    const overview=el("div"),panel=el("div");
    overviewHeader({refresh:()=>get(null,room),refreshLabel:"刷新任务状态"});
    const observation=renderOverview(overview,null,room,view);
    overview.append(bar(shortcut(room,"primary button-compact")));
    body.append(overview,panel);
    taskViews({overview,panel,room,view,observation,resume,data:executionGraph(view),filters:taskFilters.execution});
  }
  async function create(data,id=randomUUID()) {
    const s=scope;
    try { detail(await call("create",{operation_id:id,...data})); }
    catch(e) {
      if (!e.status && current(s)) {
        error.replaceChildren(el("span","保存结果待核对。"),button("用原请求重试",()=>create(data,id)));
        return;
      }
      throw e;
    }
  }
  function download(file,name) {
    const link=el("a"), url=URL.createObjectURL(new Blob([bytes(file.data)],{type:"application/octet-stream"}));
    link.href=url; link.download=name; link.click(); window.setTimeout(()=>URL.revokeObjectURL(url),30000);
  }
  function packageImage(v,button,cleanup){
    const item={};
    const unbind=bindDocumentImage(document,button,()=>item,()=>run(async()=>{
      const file=await call("image",{...read(v),path:button.dataset.filePath});
      item.url=URL.createObjectURL(new Blob([bytes(file.data)],{type:file.mime}));
      showDocumentImage(document,button,item);
      images.add(clear);
    }));
    function clear(){
      URL.revokeObjectURL(item.url);delete item.url;
      showDocumentImage(document,button,item);
      images.delete(clear);
    }
    cleanup.push(()=>{unbind();if(item.url)clear();});
  }
  function preview(v,path,text,cleanup=release){
    return documentContent(document,{text,path,
      bindImage:button=>packageImage(v,button,cleanup),
      follow:(target,fragment,link)=>run(async()=>{
        if(target===path){
          const root=link.closest("#task-set-material, .task-readme")||body;
          scrollDocument(fragment?root:body,fragment,message=>error.textContent=message);
          return;
        }
        await original(v,target,link,false,fragment);
      })});
  }

  // Keep the live overview/detail and version selector. For nested documents
  // retain only reading positions and re-read the exact package version on Back.
  function pushPage(opener){
    const saved={scroll:body.scrollTop,left:body.scrollLeft,screen};
    if(page){
      saved.doc={v:page.v,path:page.path,sourceMode:page.sourceMode};
      saved.link=[...body.querySelectorAll("button.workspace-file-link")].indexOf(opener);
      disposeDocument();
    }else{
      saved.nodes=[...body.children];saved.opener=opener;
    }
    clearImages();
    history.push(saved);
    body.replaceChildren();body.scrollTop=body.scrollLeft=0;
  }
  function disposeDocument(){
    if(page)for(const close of page.cleanup.splice(0))close();
    page=null;
  }
  async function previousPage(){
    const saved=history.at(-1);
    dirty=false;
    if(saved.doc){
      const {v,path,sourceMode}=saved.doc;
      const file=await call("file",{...read(v),path});
      disposeDocument();
      history.pop();
      showDocument(v,path,file,sourceMode);
      focusAfterRun=body.querySelectorAll("button.workspace-file-link")[saved.link]||focusAfterRun;
    }else{
      disposeDocument();
      history.pop();
      body.replaceChildren(...saved.nodes);
      header(saved.screen);focusAfterRun=saved.opener;
    }
    body.scrollTop=saved.scroll;body.scrollLeft=saved.left;
  }
  async function original(v,path,opener,sourceMode=true,fragment=""){
    const file=await call("file",{...read(v),path});
    if(!path.endsWith(".md"))return download(file,path.split("/").pop());
    pushPage(opener);
    showDocument(v,path,file,sourceMode);
    if(fragment)scrollDocument(body,fragment,message=>error.textContent=message);
  }
  function showDocument(v,path,file,sourceMode){
    const text=new TextDecoder().decode(bytes(file.data));
    header({name:"document",back:()=>run(previousPage),
      backLabel:history.at(-1).doc?"返回上个文档":history.length>1?"返回文件列表":"返回详情"});
    const modes=el("div","","files-view-mode"),rendered=el("button","预览","text-button"),raw=el("button","源码","text-button");
    modes.setAttribute("role","group");modes.setAttribute("aria-label","文件显示方式");
    modes.append(rendered,raw);
    const save=el("button","下载","text-button");save.type="button";
    const controls=documentControls(rendered,raw,save,value=>{
      if(!pending&&content.isConnected&&page.sourceMode!==value){error.textContent="";display(value);}
    });
    const content=el("div");
    page={v,path,cleanup:[]};
    body.replaceChildren(bar(modes,save),el("p",path+" · v"+v.version,"quiet"),content);
    function display(value){
      for(const close of page.cleanup.splice(0))close();
      page.sourceMode=value;controls(value,{save:()=>run(()=>download(file,path.split("/").pop()))});
      content.replaceChildren(value?documentContent(document,{text,sourceMode:true}):preview(v,path,text,page.cleanup));
      body.scrollTop=0;
    }
    display(sourceMode);focusAfterRun=previous;
  }
  function documentView(v) {
    const section=el("div","","task-readme");
    for (const [title,text] of [["",v.body],["设计说明",v.design_doc],["验收标准",v.acceptance]]) {
      if (!text) continue;
      if (title) {
        const heading=el("strong",title);
        heading.dataset.documentHeading="";
        section.append(heading);
      }
      section.append(preview(v,"README.md",text));
    }
    return section;
  }
  function requestMessages(){
    const source=el("select","","field-control"),empty=el("option","请选择明确要求启动协作的消息");
    empty.value="";source.append(empty);
    for(const message of [...state.messages.values()].sort((a,b)=>b.seq-a.seq)){
      if(message.author.kind!=="human"||message.author.id!==state.operator||message.plan_tasks||message.event||message.directed)continue;
      const option=el("option",message.text.slice(0,120));option.value=message.seq;source.append(option);
    }
    return source;
  }
  function linkedStartup(link,account,source){
    reset();
    header({name:"linked-startup",back:()=>run(()=>readLink(link,account)),backLabel:"返回当前范围"});
    const messages=requestMessages();
    const row=el("label","启动请求");row.append(messages);
    body.append(el("h3","准备协作"),el("p",accountLabelText(account)+" · "+link.root.scope+" #"+link.root.native_id),
      el("p","如果此前只要求查看或关联，请先在会话中发送启动请求。生成卡片后，还需在会话中确认。","quiet"),row);
    focusAfterRun=messages;
    const operations=new Map();
    body.append(bar(button("生成启动卡",async()=>{
      if(!messages.value)throw Error("请选择你发出的启动请求。");
      const source_seq=Number(messages.value);
      if(!operations.has(source_seq))operations.set(source_seq,randomUUID());
      await query("task-link-startup",{link_id:link.link_id,expected_revision:link.revision,source_seq,
        operation_id:operations.get(source_seq),binding:source.binding,platform_version:source.platform_version});
      close(true);await runtime.refresh();
    },"primary")));
  }
  function startup(v) {
    editorHeader("准备代码协作",v);
    const source=requestMessages(),repo=el("input","","field-control"),target=el("input","","field-control");
    repo.type="url";repo.placeholder="仓库 URL";target.placeholder="留空使用仓库默认分支";
    body.append(el("h3",v.title+" · v"+v.version),
      el("p","如果此前只要求建稿，请先在会话中发送启动请求。生成卡片后，还需在会话中确认。","quiet"));
    focusAfterRun=source;
    for(const [label,input] of [["启动请求",source],["代码仓库",repo],["目标分支",target]]){
      const row=el("label",label);row.append(input);body.append(row);
    }
    let attempt;
    screen.startup=button("生成启动卡",async()=>{
      if(!interactionSync)return;
      if(!source.value||!repo.value.trim())throw Error("请选择你发出的启动请求并填写仓库地址。");
      const s=scope;
      const input={source_seq:Number(source.value),task_set:v.task_set,task_version:v.version,repository_url:repo.value.trim(),target_branch:target.value.trim()};
      if(attempt){
        const receipt=await readOperation(attempt.operation_id);
        if(!current(s)||!interactionSync)return;
        if(receipt){close(true);await runtime.refresh();return;}
      }else attempt={...s,service_epoch:state.catalog.service_epoch,operation_id:randomUUID(),input};
      try{
        await request("/v1/collaboration/startup",attempt,undefined,55000);
      }catch(e){
        if(!current(s))return;
        if(e.outcome==="not_applied"||e.status>=400&&e.status<500){
          attempt=null;
          screen.pendingStartup=null;
          source.disabled=repo.disabled=target.disabled=false;
          screen.startup.textContent="生成启动卡";
          throw e;
        }
        // A missing response does not mean the card was never published.
        source.disabled=repo.disabled=target.disabled=true;
        screen.pendingStartup=attempt.operation_id;
        screen.startup.textContent="核对并重试原请求";
        const receipt=await readOperation(attempt.operation_id);
        if(!receipt)throw Error("启动卡生成结果待核对。请保留原参数重试。");
      }
      if(current(s)){close(true);await runtime.refresh();}
    },"primary");
    syncDraft();
    body.append(bar(screen.startup));
  }
  function detail(v,room,view,separate=false,resume) {
    reset();
    const actions=bar(),copyID=randomUUID();
    const more=[button("复制为草稿",async()=>detail(await call("copy",{...read(v),operation_id:copyID})))];
    if(room)actions.append(shortcut(room,"primary button-compact"));
    const prepare=v.can_start_code && button("准备代码协作",()=>startup(v),"primary button-compact");
    const links=el("span");
    if(prepare)actions.append(prepare,links);
    if (!v.reserved && !v.archived && !v.completed && !v.cancelled) {
      actions.append(button("编辑",()=>edit(v),"secondary-button button-compact"));more.push(importButton(v));
    }
    const overview=el("div"), panel=el("div");
    const captionVersion=card?.id===v.task_set && card.firstVersion!==v.version && el("p","","quiet");
    if(captionVersion)overview.append(captionVersion);
    // The interaction feed only signals changes. Keep the open version, its
    // document stack and any editor text until the reader chooses to switch.
    let seen=null,targets;
    syncDraft=()=>{
      const draft=findDraft?.(v.task_set);
      const latest=draft?.data.version;
      const stale=latest>v.version;
      if(seen!==latest){
        seen=latest;
        newer.hidden=!stale;
        if(stale)newer.replaceChildren(el("span","已发布 v"+latest+"，当前仍为 v"+v.version+"。"),
          button("查看新版",()=>{if(canLeave())return get(v);},"text-button"));
        if(captionVersion)captionVersion.textContent="创建时 v"+card.firstVersion+" · "+(stale?"正在查看":"当前")+" v"+v.version;
      }
      if(!prepare)return;
      const pendingCards=draft&&latest===v.version?draft.startups:[];
      const key=JSON.stringify(pendingCards.map(s=>s.operation_id));
      if(key!==targets){
        targets=key;
        links.replaceChildren(...pendingCards.map(s=>button("查看启动卡"+(pendingCards.length>1?" · 请求 #"+s.source_seq:""),()=>{
          close(true);return revealStartup(s);
        },"secondary-button button-compact")));
      }
      prepare.hidden=!!pendingCards.length;
      prepare.disabled=!interactionSync || stale || draft?.data.revision>v.revision;
      // The SSE receipt may arrive after the immediate recovery read.
      // Only the original operation can resolve a missing response.
      if(screen.pendingStartup){
        if(interactionSync && pendingCards.some(s=>s.operation_id===screen.pendingStartup)){
          close(true);
          return;
        }
        screen.startup.disabled=!interactionSync;
      }else if(screen.startup && screen.startup!==prepare){
        screen.startup.disabled=prepare.disabled || prepare.hidden;
      }
    };
    const observation=renderOverview(overview,v,room,view);
    if(actions.childElementCount)overview.append(actions);
    if(!view&&v.collaboration_room&&!separate)overview.append(el("p","暂时无法读取关联协作，请返回目录刷新或核对权限。","quiet"));
    if(separate)overview.append(el("p","无法核实冻结版本，请分别核对定义和协作记录。","quiet"),
      button("单独查看协作进展",()=>get(null,room)));
    more.push(el("hr"));
    const version=v.version>1?el("select","","field-control"):null;
    if(version){
      version.setAttribute("aria-label","定义版本");
      for(let i=v.version;i>0;i--){const option=el("option","v"+i);option.value=i;version.append(option);}
      const versions=el("label","定义版本");versions.append(version);more.push(versions);
    }
    const selected=()=>({task_set:v.task_set,version:Number(version?.value??v.version)});
    more.push(button("查看原文",()=>files(selected(),moreTrigger)),button("导出 ZIP",async()=>{
      const item=selected();download(await call("export",read(item)),`tasks-v${item.version}.zip`);
    }));
    if (!v.reserved && !v.archived)more.push(el("hr"),button("归档",()=>{if(window.confirm("归档后只能查看或复制。确定归档？"))return update(v,"archive");}));
    overviewHeader({more,startup:prepare,refresh:()=>get(v),refreshLabel:room?"刷新任务状态":"刷新"});
    overview.append(documentView(v));
    body.append(overview,panel);
    const data=view?executionGraph(view,v):taskSetGraph(v);
    if(!view&&v.reserved)for(const p of data.progress){
      p.stage="unknown";p.description={label:"已冻结",summary:"执行状态待核对"};
    }
    taskViews({v,overview,panel,room,view,observation,resume,data,filters:view?taskFilters.execution:taskFilters.draft});
  }
  function taskViews({v,overview,panel,room,view,observation,resume,data,filters}){
    const views=el("div","","collaboration-page"), list=el("div"), graph=el("div","","collaboration-topology");
    list.id="task-set-list"; graph.id="task-set-topology";
    const controls=el("div","","collaboration-view-switch");
    controls.setAttribute("role","radiogroup");controls.setAttribute("aria-label","任务视图");
    function radio(label,target){
      const b=el("button","","icon-button");
      b.type="button";b.title=label;b.setAttribute("aria-label",label);
      b.setAttribute("role","radio");b.setAttribute("aria-controls",target.id);
      controls.append(b);return b;
    }
    const filter=el("select","","field-control");
    filter.setAttribute("aria-label","筛选任务");
    views.append(bar(controls,filter),list,graph);overview.append(views);
    const id=ref=>"task-set-"+encodeURIComponent(taskKey(ref));
    const browser=createTaskPanel({document,window,prefix:"task-set",preference:runtime.taskViewPreference,
      list,graph,listButton:radio("列表",list),graphButton:radio("依赖图",graph),filter,id,filters,
      onSelect:openTask,onChange:()=>browser.render(data)});
    release.push(browser.reset);
    const restoring=resume&&sameRoom(room,resume.room)&&v?.version===resume.version&&
      data.tasks.some(t=>sameTask(t.ref,resume.ref)&&t.kind!=="epic")&&
      data.progress.some(p=>sameTask(p.task_ref,resume.ref)&&!p.container);
    const key=JSON.stringify([v?.task_set,v?.version,room?.room_instance,data.root]);
    screen.snapshot=()=>({key,view:browser.snapshot(),scroll:body.scrollTop});
    const saved=pending?.overview;
    browser.restore(restoring?resume.snapshot:saved?.key===key?saved.view:null);
    browser.render(data);
    if(saved?.key===key)body.scrollTop=saved.scroll;
    if(restoring)openTask(resume.ref);
    else if(resume){resume=null;error.textContent="原任务已不可见或定义版本已变化，请重新选择。";}

    function openTask(ref){
      const i=data.tasks.findIndex(t=>sameTask(t.ref,ref)),task=v&&!view?v.tasks[i]:data.tasks[i],p=data.progress[i];
      const scroll=resume?.scroll??body.scrollTop,detailScroll=resume?.detailScroll||0;
      resume=null;
      const parent=screen,firstRelease=release.length;
      header({name:"task",backLabel:browser.backLabel,back:()=>{
        for(const close of release.splice(firstRelease))close();
        panel.replaceChildren();overview.hidden=false;body.scrollTop=scroll;
        header(parent);browser.focusTask(ref);
      },refreshLabel:"刷新任务状态",refresh:view?()=>get(v,room,{room,version:v?.version,ref,snapshot:browser.snapshot(),scroll,detailScroll:body.scrollTop}):null});
      overview.hidden=true;
      const heading=el("h3"),status=el("div"),member=el("p","","quiet"),reasons=el("p"),next=el("p","","quiet"),material=el("div");
      panel.className="collaboration-page task-detail";material.id="task-set-material";
      panel.append(heading,bar(el("span",isIntegrationStep(ref)?"集成步骤":ref.native_id,"quiet"),status,member),reasons,next,material);
      renderTaskDetail(document,{heading,status,member,reasons,next,material},{
        task:{...task,ref},p,worker:taskWorker(p,data.assignments)?.name,delivery:p.delivery,
        prerequisites:prerequisiteLabels(task,data.tasks),prefix:"task-set",
        markdown:text=>{
          if(task.file)return preview(v,task.file,text);
          return documentContent(document,{text});
        }
      });
      if(observation){
        if(task.native_state&&view)panel.append(el("p","来源状态 · "+task.native_state,"quiet"));
        if(!task.file&&task.parent)panel.append(el("p","父任务 · "+taskRefLabel(task.parent,ref),"quiet"));
        panel.append(observation.cloneNode(true));
      }
      if(view){
        const jump=shortcut(room),actions=bar(jump);
        release.push(()=>shortcuts.delete(jump));
        if(p.assignment_id&&data.assignments.some(a=>a.id===p.assignment_id&&sameTask(a.task,ref))){
          const link=el("a","查看执行记录 ↗");
          link.href=collaborationViewURL(new URL(spaceURL("/"),window.location.href),{installation_id:state.installationID,...roomIdentity(room),assignment_id:p.assignment_id});
          link.target="_blank";link.rel="noopener";if(link.getAttribute("href"))actions.append(link);
        }
        if(task.url)actions.append(originalTask(task.url));
        panel.append(actions);
      }else if(task.url)panel.append(originalTask(task.url));
      if(!pending)previous.focus({preventScroll:true});
      if(!task.file){body.scrollTop=detailScroll;return;}
      const commands=bar(button("原文",opener=>original(v,task.file,opener),"text-button"));
      if(!Object.hasOwn(v.results||{},task.id)&&!v.reserved&&!v.archived) {
        if(p.stage==="ready")commands.append(button("标记完成",()=>{if(window.confirm("确认完成后将锁定任务定义。继续？"))return update(v,"complete",{task:task.id});},"primary"));
        commands.append(button("取消任务",()=>{
          const reason=window.prompt("取消后依赖此项的任务会继续阻塞，任务定义将锁定。请输入原因。");
          if(reason!==null)return update(v,"cancel",{task:task.id,reason});
        },"text-button"));
      }
      panel.append(commands);body.scrollTop=detailScroll;
    }
  }
  async function files(v,opener) {
    const entries=await call("files",read(v));
    pushPage(opener);
    header({name:"files",backLabel:"返回当前详情",back:()=>run(previousPage)});
    body.append(el("span","任务包 · v"+v.version));
    for(const f of entries)body.append(button(f.name,link=>f.name.startsWith("assets/")?download(f,f.name.split("/").pop()):original(v,f.name,link),"collaboration-task"));
    focusAfterRun=previous;
  }
  function editorHeader(title,v) {
    if(v)pushPage(focusAfterRun);
    else {rememberAdd();reset();}
    header({name:"editor",backLabel:v?"返回详情":"返回列表",back:v?()=>run(previousPage):toList});
    body.append(el("strong",title));
  }
  body.addEventListener("input",()=>{if(screen.name==="editor")dirty=true;});
  function newPlan() {
    editorHeader("新建任务集");
    const operation=randomUUID(), fields=el("div","","task-form"), rows=new Map();
    function field(parent,label,tag="input") {
      const line=el("label",label), input=el(tag,"","field-control");
      line.append(input);parent.append(line);
      return input;
    }
    const title=field(fields,"任务集名称"), bodyText=field(fields,"目标与约束（可选）","textarea");
    focusAfterRun=title;
    let number=0;
    function add() {
      const key="task-"+(++number), row=el("section"), dependencies=el("div","","task-deps");
      const name=field(row,"任务 "+number), work=field(row,"工作内容","textarea");
      work.placeholder="支持 Markdown，可用 ## 验收标准 补充验收要求。";
      for(const [id,previous] of rows) {
        const label=el("label"), check=el("input"), text=el("span");
        check.type="checkbox"; check.value=id;
        const sync=()=>{text.textContent=previous.name.value||previous.label;};
        previous.name.addEventListener("input",sync); sync();
        label.append(check,text); dependencies.append(label);
      }
      if(rows.size)row.append(el("span","前置任务（可多选）","quiet"),dependencies);
      row.append(button("移除",()=>{
        rows.delete(key);row.remove();dirty=true;
        for(const other of rows.values())other.dependencies.querySelector('input[value="'+key+'"]')?.parentNode.remove();
      },"text-button"));
      fields.append(row); rows.set(key,{name,work,dependencies,label:"任务 "+number});
      return name;
    }
    add();
    body.append(fields,bar(button("添加任务",()=>{dirty=true;add().focus();}),button("保存草稿",async()=>{
      const tasks=Array.from(rows,([key,r])=>({key,title:r.name.value,body:r.work.value,
        depends_on:Array.from(r.dependencies.querySelectorAll("input:checked"),c=>c.value)}));
      if(!title.value.trim()||!tasks.length||tasks.some(t=>!t.title.trim()||!t.body.trim()))
        throw Error("请填写任务集名称，并为每项任务填写名称和工作内容。");
      await create({task_plan:{title:title.value,body:bodyText.value,tasks}},operation);
    },"primary")));
  }
  async function edit(v) {
    const entries=await call("files",read(v));
    editorHeader("编辑 v"+v.version,v);
    body.append(el("p","用 Markdown 编写。任务 id 在本集合内唯一，depends_on 填前置任务的 id。","quiet"));
    const fields=el("div"), editors=new Map();
    let number=0;
    function add(file) {
      const block=el("div"), editor=el("textarea","","field-control");
      editor.setAttribute("aria-label",file.name); editor.spellcheck=false;
      editor.value=file.text??new TextDecoder().decode(bytes(file.data));
      const initial=editor.value;
      editors.set(file.name,()=>({name:file.name,data:file.data&&initial===editor.value?file.data:encode(new TextEncoder().encode(editor.value))}));
      const heading=bar(el("strong",file.name));
      if(file.name!=="README.md")heading.append(button("移除",()=>{block.remove();editors.delete(file.name);dirty=true;},"text-button"));
      block.append(heading,editor); fields.append(block);
      return editor;
    }
    function appendTask(){
      do{number++;}while(editors.has(`tasks/new-${number}.md`));
      return add({name:`tasks/new-${number}.md`,text:`---\nid: task-${number}\ntitle: \ndepends_on: []\n---\n\n`});
    }
    const assets=entries.filter(f=>f.name.startsWith("assets/"));
    for(const f of entries)if(!f.name.startsWith("assets/"))add(f);
    // A dropped update response can hide a committed version. Keep the
    // editor until a read proves that the exact requested bytes are current.
    let uncertain=false;
    const save=button("保存草稿",async()=>{
      const files=[...assets,...Array.from(editors.values(),read=>read())];
      if(!uncertain){
        try{return await update(v,"update",{files});}
        catch(e){
          if(e.outcome==="not_applied" || e.status>=400&&e.status<500)throw e;
          uncertain=true;
          save.textContent="核对保存结果";
        }
      }
      const latest=await call("get",{task_set:v.task_set});
      if(latest.revision===v.revision){
        uncertain=false;
        save.textContent="保存草稿";
        throw Error("尚未看到新版，已保留编辑内容。可再次保存。");
      }
      const published=new Map((await call("files",read(latest))).map(f=>[f.name,f.data]));
      if(published.size===files.length && files.every(f=>published.get(f.name)===f.data))return detail(latest);
      throw Error("当前版本与编辑内容不同，已保留修改。请先比较，未再次提交。");
    },"primary");
    body.append(fields,bar(button("添加任务",()=>{dirty=true;appendTask().focus();}),save));
  }
  return {
    hide,close,canLeave,
    setInteractionSync(synced,read,lookup,reveal){
      readOperation=read;
      interactionSync=synced;
      findDraft=lookup;revealStartup=reveal;
      if(current(scope))syncDraft?.();
    },
    navigationLayer(){
      const menuAtEntry=popup,owner=scope;
      return {id:JSON.stringify(["task-sets",screen.name,history.length,!!popup]),close:back,
        valid:()=>scope===owner&&(!menuAtEntry||popup===menuAtEntry)};
    },
    get active(){return !!scope;},
    syncIdentity(){
      if(!scope)return;
      if(!current(scope)||roomsUI.selectedEntry()?.collaboration)return close(true);
      // A record link opens a separate tab. Hiding this page suspends the
      // catalog but does not revoke the task selection.
      if(document.hidden&&!state.catalogConnected&&window.navigator?.onLine!==false)return;
      syncCatalog?.();
      if(shortcuts.size){
        const targets=new Map(rooms().map(r=>[roomKey(r),r]));
        for(const [jump,room] of shortcuts)syncShortcut(jump,targets.get(roomKey(room)));
      }
    },
    open(origin){
      if(pending || !canLeave())return;
      if(scope)hide();
      card=origin;
      context=identity();
      scope={...state.info,caller:{kind:"human",id:state.operator}};
      rail.hidden=false;
      const load=origin?()=>get({task_set:origin.id}):list;
      if(origin)overviewHeader({refresh:load});
      else header({name:"directory",refresh:list});
      layoutUI.openAuxiliary("task-sets");
      refresh.focus({preventScroll:true});
      return run(async()=>{
        const plan=await load();
        if(origin?.prepare&&card===origin&&interactionSync&&plan?.can_start_code&&plan.version===origin.firstVersion&&!screen.startup?.hidden&&!screen.startup?.disabled)
          startup(plan);
      });
    }
  };
}
