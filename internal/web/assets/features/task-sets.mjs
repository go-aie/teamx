import { relatedRooms, roomKey, sameRoom, roomIdentity, readCollaboration, taskDirectory, relatedStatus, observeRelated } from "./collaboration-related.mjs";
import { collaborationViewURL } from "../collaboration-links.mjs";
import { spaceCacheCurrent, spaceURL } from "../space-context.mjs";
import { createTopology } from "./collaboration-topology.mjs";
import { bindTaskViews, createTaskRow, taskKey, taskRefLabel, sameTask, taskDescription, taskWorker, createTaskWorkerLabel, nextLabel, acceptanceLabel } from "./collaboration-presentation.mjs";
import { randomUUID } from "../random-id.mjs";
import { markdownHTML, openImagePreview } from "../markdown.mjs";
import { dismissOnBackdrop } from "../dialogs.mjs";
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
  const native=new Map(view.tasks.map(t=>[taskKey(t.ref),t]));
  const local=new Map(verified?.tasks.map(t=>[taskKey({...view.root,native_id:t.id}),t]));
  const tasks=view.progress.map(({task_ref:ref})=>{
    const task=native.get(taskKey(ref)),definition=local.get(taskKey(ref));
    return {title:"任务来源待同步",...task,...definition,ref,
      relations:task?.relations||definition?.depends_on?.map(native_id=>({kind:"blocked_by",target:{...ref,native_id}}))};
  });
  return {tasks,progress:view.progress,root:view.root,assignments:view.assignments,filter:"all"};
}

// Task operations always use the source captured when the dialog opened.
// A versioned package never resolves links against a member's working tree.
export function createTaskSets({env,runtime,roomsUI}) {
  const {document,window,request} = env, {$,state} = runtime;
  const dialog=$("task-sets"), body=$("task-sets-body"), error=$("task-sets-error");
  let context, syncCatalog, scope, pending, dirty=false, release=[];
  const shortcuts=new Map();
  const identity=()=>JSON.stringify([spaceURL("/"),state.installationID,state.catalog?.service_epoch,state.catalog?.operator]);
  const current = s => s && scope===s && spaceCacheCurrent() && context===identity() && s.caller.id===state.operator && sameService(s,state.info);
  function reset() {
    syncCatalog=null;shortcuts.clear();
    for (const close of release) close();
    release=[]; body.replaceChildren(); body.scrollTop=0; error.textContent=""; dirty=false;
  }
  function close(force=false) {
    if (!force && dirty && !window.confirm("放弃未保存的任务修改？")) return;
    scope=null; pending=null; body.inert=false; body.removeAttribute("aria-busy"); reset(); dialog.close();
    runtime.navigationChanged();
  }
  $("task-sets-close").addEventListener("click",()=>close());
  dialog.addEventListener("cancel",e=>{e.preventDefault(); close();});
  dismissOnBackdrop(dialog,()=>close());
  function el(tag,text="",style="") {
    const n=document.createElement(tag); n.className=style; n.textContent=text; return n;
  }
  function bar(...buttons) {
    const row=el("div","","task-bar"); row.append(...buttons); return row;
  }
  async function run(fn) {
    if (pending || !current(scope)) return;
    const s=scope;
    error.textContent=""; pending=s; body.inert=true; body.setAttribute("aria-busy","true");
    try { await fn(); }
    catch(e) { if (current(s)) error.textContent=e.message || "读取失败，请重试。"; }
    finally { if (pending===s) {pending=null; body.inert=false; body.removeAttribute("aria-busy");} }
  }
  function button(label,fn,style="secondary-button") {
    const b=el("button",label,style); b.type="button"; b.addEventListener("click",()=>run(fn)); return b;
  }
  async function call(action,data={}) {
    const s=scope;
    if (!current(s)) throw Error("会话已变化，请重新打开任务集。");
    const value=await request("/v1/collaboration/tasksets",{...s,action,...data},undefined,55000);
    if (!current(s)) throw Error("会话已变化。");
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
    file.addEventListener("change",()=>run(async()=>{
      const zip=file.files[0];
      if (!zip || !current(s)) return;
      if (zip.size>37*1024*1024) throw Error("ZIP 文件过大。");
      const data=encode(new Uint8Array(await zip.arrayBuffer()));
      if (!current(s)) return;
      if (v) {
        if (window.confirm(`用 ${zip.name} 整体替换 v${v.version} 的任务和附件？`)) await update(v,"update",{zip:data});
      } else await create({zip:data});
    }));
    return button(v?"上传新版本":"导入 ZIP",()=>file.click());
  }
  const rooms=()=>state.catalogConnected?relatedRooms(scope,state.catalog?.rooms):[];
  const signature=()=>JSON.stringify([state.catalogConnected,rooms().map(r=>[roomIdentity(r),r.status,r.name,r.collaboration])]);
  function sourceName(room){
    const provider=room?.collaboration.root?.provider;
    return provider==="builtin"?"TeamX 内置":state.platformGuidance?.find(p=>p.provider===provider)?.label||"";
  }
  function shortcut(room){
    const jump=button(room.collaboration.control_status==="ended"?"查看协作记录":"进入协作",()=>{
      if(rooms().some(r=>sameRoom(room,r))&&roomsUI.openRoomLink(room))close(true);
      else throw Error("协作暂不可用，请刷新后重试。");
    },"text-button");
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
    const [local,catalog]=await Promise.allSettled([call("list"),runtime.refreshCatalog()]);
    if(!current(s))return;
    directory(local.status==="fulfilled"?local.value:null,catalog.status==="fulfilled"&&state.catalogConnected);
  }
  function directory(items,connected){
    const expanded=body.querySelector(".task-history")?.open,scroll=body.scrollTop;
    const focus=document.activeElement?.dataset?.directory;
    reset();
    const key=signature();
    syncCatalog=()=>{if(key!==signature())directory(items,state.catalogConnected);};
    body.append(bar(button("新建任务集",newPlan,"primary"),importButton(),button("刷新",list,"text-button")));
    if(!items)body.append(el("p","内置任务集未加载，请刷新重试。","quiet"));
    if(!connected)body.append(el("p","协作目录未加载，请刷新重试。","quiet"));
    const rows=taskDirectory(items||[],connected?rooms():[]);
    if(!rows.length&&items&&connected)body.append(el("p","可以直接在会话里说『帮我拆一下任务』，也可以新建草稿或导入 ZIP。","quiet"));
    const history=el("details","","task-history"),visible=[];
    history.append(el("summary","历史与归档"));history.open=!!expanded;
    for(const {item,room} of rows){
      const row=el("div","","task-directory-row"),status=el("span","","quiet");
      const root=room?.collaboration.root;
      const title=item?.title||[room.name,root?.provider!=="builtin"&&root?.native_id?"#"+root.native_id:""].filter(Boolean).join(" ");
      const open=button(title,()=>get(item,room),"collaboration-task");
      open.dataset.directory=JSON.stringify([item?.task_set,room?.room_id,room?.room_instance]);
      open.append(status);row.append(open);
      if(room){
        const jump=shortcut(room);
        jump.dataset.directory=open.dataset.directory+"-jump";row.append(jump);
        visible.push({row,room,display:text=>{status.textContent=[item?"TeamX 内置":sourceName(room),text].filter(Boolean).join(" · ");}});
      }else status.textContent="TeamX 内置 · "+caption(item);
      (item?.archived||room?.collaboration.control_status==="ended"?history:body).append(row);
    }
    if(history.childElementCount>1)body.append(history);
    release.push(observeRelated({window,request,state,root:body,rows:visible}));
    if(focus){
      body.scrollTop=scroll;
      [...body.querySelectorAll("[data-directory]")].find(n=>n.dataset.directory===focus)?.focus({preventScroll:true});
    }
  }
  async function get(item,target){
    const s=scope;
    let v;
    if(item){
      try{v=await call("get",{task_set:item.task_set});}
      catch(e){
        if(current(s)&&[401,403,404].includes(e.status))unavailable();
        throw e;
      }
    }
    const room=rooms().find(r=>sameRoom(r,v?v.collaboration_room:target));
    if(!room){
      if(v)return detail(v);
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
    if(verified)detail(v,room,view);
    else if(v)detail(v,room,null,true);
    else execution(room,view);
    syncCatalog=()=>{
      const current=targetRoom();
      if(!current)unavailable();
      else if(current.collaboration.control_status!==view.control_status)
        error.textContent="协作状态已变化，请刷新查看。";
    };
  }
  function unavailable(room){
    reset();
    body.append(bar(button("返回列表",list,"text-button"),...(room?[button("刷新",()=>get(null,room)),shortcut(room)]:[])),
      el("p","协作进展暂不可用，请返回目录核对访问权限。","quiet"));
  }
  function freshness(view){
    const f=view.freshness,at=f?.observed_at;
    return el("p",[relatedStatus(view.control_status).text,f?.error?"来源读取失败":f?.stale?"来源状态陈旧":"",
      !f?.complete?"范围待同步":"",at&&!at.startsWith("0001")?"来源更新时间 "+new Date(at).toLocaleString():"尚未取得来源时间"].filter(Boolean).join(" · "),"quiet");
  }
  function execution(room,view){
    reset();
    const overview=el("div"),panel=el("div");
    overview.append(bar(button("返回列表",list,"text-button"),button("刷新",()=>get(null,room)),shortcut(room)),
      el("h3",room.name),freshness(view));
    body.append(overview,panel);
    taskViews(null,overview,panel,room,view);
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
  function preview(v,path,text) {
    const content=el("div","","message-text files-markdown");
    content.innerHTML=markdownHTML(text,{workspaceDocument:{path}});
    for (const link of content.querySelectorAll("button.workspace-file-link")) {
      link.addEventListener("click",()=>run(()=>original(v,link.dataset.filePath)));
    }
    for (const link of content.querySelectorAll("button.workspace-image-load")) {
      let url;
      link.addEventListener("click",()=>run(async()=>{
        if (url) {release.push(openImagePreview(document,url,link.dataset.imageAlt));return;}
        const file=await call("image",{...read(v),path:link.dataset.filePath});
        url=URL.createObjectURL(new Blob([bytes(file.data)],{type:file.mime}));
        release.push(()=>URL.revokeObjectURL(url));
        const img=el("img","","message-image"); img.alt=link.dataset.imageAlt; img.src=url; link.replaceChildren(img);
      }));
    }
    return content;
  }
  async function original(v,path) {
    const file=await call("file",{...read(v),path});
    if (!path.endsWith(".md")) {download(file,path.split("/").pop());return;}
    const text=new TextDecoder().decode(bytes(file.data));
    reset();
    const source=el("pre",text,"files-text");
    const rendered=preview(v,path,text); rendered.hidden=true;
    const toggle=button("预览",()=>{
      rendered.hidden=!rendered.hidden; source.hidden=!rendered.hidden;
      toggle.textContent=source.hidden?"源码":"预览";
    });
    body.append(bar(button("返回详情",()=>get(v),"text-button"),toggle,button("下载",()=>download(file,path.split("/").pop()))),
      el("p",path+" · v"+v.version,"quiet"),source,rendered);
  }
  function documentView(v,t,path) {
    const section=el("div");
    for (const [title,text] of [["",t.body],["设计说明",t.design_doc],["验收标准",t.acceptance]]) {
      if (!text) continue;
      if (title) section.append(el("strong",title));
      if(v)section.append(preview(v,path,text));
      else{
        const content=el("div","","message-text files-markdown");
        content.innerHTML=markdownHTML(text);
        section.append(content);
      }
    }
    return section;
  }
  function startup(v) {
    reset();
    const source=el("select","","field-control"),repo=el("input","","field-control"),target=el("input","","field-control");
    for(const message of [...state.messages.values()].sort((a,b)=>b.seq-a.seq)){
      if(message.author.kind!=="human"||message.author.id!==state.operator||message.event||message.directed)continue;
      const option=el("option",message.text.slice(0,120));option.value=message.seq;source.append(option);
    }
    repo.type="url";repo.placeholder="仓库 URL";target.placeholder="留空使用仓库默认分支";
    body.append(el("h3",v.title+" · v"+v.version));
    for(const [label,input] of [["原始请求",source],["代码仓库",repo],["目标分支",target]]){
      const row=el("label",label);row.append(input);body.append(row);
    }
    const id=randomUUID();
    body.append(bar(button("返回",()=>detail(v)),button("生成启动卡",async()=>{
      if(!source.value||!repo.value.trim())throw Error("请选择原会话中的请求并填写仓库地址。");
      const s=scope;
      await request("/v1/collaboration/startup",{...s,service_epoch:state.catalog.service_epoch,operation_id:id,input:{source_seq:Number(source.value),task_set:v.task_set,task_version:v.version,repository_url:repo.value.trim(),target_branch:target.value.trim()}},undefined,55000);
      if(current(s)){close(true);await runtime.refresh();}
    },"primary")));
  }
  function detail(v,room,view,separate=false) {
    reset();
    const actions=bar(button("返回列表",list,"text-button"),button("刷新",()=>get(v),"text-button"));
    const copyID=randomUUID();
    actions.append(button("复制为草稿",async()=>detail(await call("copy",{...read(v),operation_id:copyID}))));
    if (!v.reserved && !v.archived && !v.completed && !v.cancelled) actions.append(button("编辑",()=>edit(v)),importButton(v));
    if (!v.reserved && !v.archived) actions.append(button("归档",()=>{if(window.confirm("归档后只能查看或复制。确定归档？"))return update(v,"archive");},"text-button"));
    if(room)actions.append(shortcut(room));
    if(v.can_start_code)actions.append(button("准备代码协作",()=>startup(v),"primary"));
    const overview=el("div"), panel=el("div");
    overview.append(actions,el("h3",v.title),el("p",view?"TeamX 内置 · v"+v.version+" · 已冻结":caption(v)+(v.all_cancelled?" · 全部取消":v.all_completed?" · 待整体验收":""),"quiet"));
    if(view)overview.append(freshness(view));
    if(!view&&v.collaboration_room&&!separate)overview.append(el("p","暂时无法读取关联协作，请返回目录刷新或核对权限。","quiet"));
    if(separate)overview.append(el("p","无法核实冻结版本，请分别核对定义和协作记录。","quiet"),
      button("单独查看协作进展",()=>get(null,room)));
    const version=el("select","","field-control"); version.setAttribute("aria-label","定义版本");
    for(let i=v.version;i>0;i--){const option=el("option","v"+i);option.value=i;version.append(option);}
    const selected=()=>({task_set:v.task_set,version:Number(version.value)});
    overview.append(bar(version,button("查看原文",()=>files(selected())),button("导出 ZIP",async()=>{
      const item=selected();download(await call("export",read(item)),`tasks-v${item.version}.zip`);
    })),documentView(v,v,"README.md"));
    body.append(overview,panel);
    taskViews(v,overview,panel,room,view);
  }
  function taskViews(v,overview,panel,room,view){
    const data=view?executionGraph(view,v):taskSetGraph(v);
    if(!view&&v.reserved)for(const p of data.progress){
      p.stage="unknown";p.description={label:"已冻结",summary:"执行状态待核对"};
    }
    const preference=JSON.stringify(["teamx.task-sets.view",state.installationID,state.operator]);
    let mode="tasks";
    try {if(runtime.storage?.getItem(preference)==="topology")mode="topology";}catch{}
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
    const updateViews=bindTaskViews(document,radio("列表",list),radio("依赖图",graph),name=>{
      try {runtime.storage?.setItem(preference,name);}catch{}
      show(name);
    });
    views.append(controls,list,graph);overview.append(views);
    const id=ref=>"task-set-"+encodeURIComponent(taskKey(ref));
    const topology=createTopology({document,window,prefix:"task-set",nodeID:ref=>"graph-"+id(ref),
      describe:view?taskDescription:p=>p.description,onSelect:openTask,onClear:()=>selectRow(""),
      helpText:"箭头从前置指向后继。绿色实线表示前置已完成，虚线表示尚未完成或待核对。取消不会解除阻塞。可拖动、双指缩放或用方向键平移，打开节点查看详情。"});
    release.push(()=>topology.resetRoom());
    function show(name){
      mode=name;updateViews(mode);
      list.hidden=mode!=="tasks";graph.hidden=mode!=="topology";
      if(!graph.hidden)topology.render(graph,data);
    }
    for(const [i,task] of data.tasks.entries()){
      const p=data.progress[i],ref=p.task_ref,worker=taskWorker(p,data.assignments);
      list.append(createTaskRow(document,{id:id(ref),fullTitle:`#${ref.native_id} ${task.title}`,p,
        worker,workerName:createTaskWorkerLabel(document,worker),description:p.description,onSelect:()=>openTask(ref)}));
    }
    show(mode);

    function selectRow(selected){
      for(const b of list.querySelectorAll("button"))b.setAttribute("aria-pressed",String(b.id===selected));
    }
    function openTask(ref){
      const i=data.tasks.findIndex(t=>sameTask(t.ref,ref)),task=view?data.tasks[i]:v.tasks[i],p=data.progress[i];
      const description=p.description||taskDescription(p);
      const scroll=body.scrollTop,opener=$(mode==="tasks"?id(ref):"graph-"+id(ref)+"-open");
      if(mode==="tasks")topology.select(taskKey(ref));
      selectRow(id(ref));
      const back=el("button",mode==="tasks"?"返回任务列表":"返回任务依赖图","text-button");
      back.type="button";
      const firstRelease=release.length;
      back.addEventListener("click",()=>{
        for(const close of release.splice(firstRelease))close();
        panel.replaceChildren();overview.hidden=false;body.scrollTop=scroll;
        opener.focus({preventScroll:true});
      });
      overview.hidden=true;
      panel.append(back,el("h3",task.title),el("p",[ref.native_id,description.label,description.summary].filter(Boolean).join(" · "),"quiet"));
      if(view){
        const worker=taskWorker(p,data.assignments);
        if(worker)panel.append(el("p","执行者 · "+worker.name));
        panel.append(freshness(view),el("p",nextLabel(p)));
        if(p.delivery)panel.append(el("p","交付 · "+[p.delivery.commit,p.delivery.acceptance==="automatic_completed"?"按策略完成":acceptanceLabel(p.delivery.acceptance)].filter(Boolean).join(" · ")));
        const jump=shortcut(room),actions=bar(jump);
        release.push(()=>shortcuts.delete(jump));
        if(p.assignment_id&&data.assignments.some(a=>a.id===p.assignment_id&&sameTask(a.task,ref))){
          const link=el("a","查看执行记录 ↗");
          link.href=collaborationViewURL(new URL(spaceURL("/"),window.location.href),{installation_id:state.installationID,...roomIdentity(room),assignment_id:p.assignment_id});
          link.target="_blank";link.rel="noopener";if(link.getAttribute("href"))actions.append(link);
        }
        if(task.url){
          const link=el("a","查看原任务 ↗");link.href=task.url;link.target="_blank";link.rel="noopener noreferrer";actions.append(link);
        }
        panel.append(actions);
        if(task.native_state)panel.append(el("p","来源状态 · "+task.native_state,"quiet"));
        if(!task.file){
          const deps=(task.relations||[]).filter(r=>r.kind==="blocked_by").map(r=>r.target?taskRefLabel(r.target,ref):r.unresolved||"未知");
          if(deps.length)panel.append(el("p","前置任务 · "+deps.join("、"),"quiet"));
          if(task.parent)panel.append(el("p","父任务 · "+taskRefLabel(task.parent,ref),"quiet"));
          panel.append(documentView(null,task));
        }
      }
      if(task.depends_on?.length)panel.append(el("p","前置任务 · "+task.depends_on.join("、"),"quiet"));
      body.scrollTop=0;back.focus({preventScroll:true});
      if(!task.file)return;
      panel.append(documentView(v,task,task.file));
      const commands=bar(button("原文",()=>original(v,task.file),"text-button"));
      if(!Object.hasOwn(v.results||{},task.id)&&!v.reserved&&!v.archived) {
        if(p.stage==="ready")commands.append(button("标记完成",()=>{if(window.confirm("确认完成后将锁定任务定义。继续？"))return update(v,"complete",{task:task.id});},"primary"));
        commands.append(button("取消任务",()=>{
          const reason=window.prompt("取消后依赖此项的任务会继续阻塞，任务定义将锁定。请输入原因。");
          if(reason!==null)return update(v,"cancel",{task:task.id,reason});
        },"text-button"));
      }
      panel.append(commands);
    }
  }
  async function files(v) {
    const entries=await call("files",read(v));
    reset(); body.append(bar(button("返回当前详情",()=>get(v),"text-button"),el("span","任务包 · v"+v.version)));
    for(const f of entries)body.append(button(f.name,()=>f.name.startsWith("assets/")?download(f,f.name.split("/").pop()):original(v,f.name),"collaboration-task"));
  }
  function editorHeader(title,back) {
    reset();
    body.append(bar(button("返回",()=>{if(!dirty||window.confirm("放弃修改？"))return back();},"text-button"),el("strong",title)));
  }
  function newPlan() {
    editorHeader("新建任务集",list);
    const operation=randomUUID(), fields=el("div","","task-form"), rows=new Map();
    function field(parent,label,tag="input") {
      const line=el("label",label), input=el(tag,"","field-control");
      line.append(input);parent.append(line);
      return input;
    }
    const title=field(fields,"任务集名称"), bodyText=field(fields,"目标与约束（可选）","textarea");
    fields.addEventListener("input",()=>{dirty=true;});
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
    editorHeader("编辑 v"+v.version,()=>detail(v));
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
      editor.addEventListener("input",()=>{dirty=true;});
      block.append(heading,editor); fields.append(block);
      return editor;
    }
    function appendTask(){
      do{number++;}while(editors.has(`tasks/new-${number}.md`));
      return add({name:`tasks/new-${number}.md`,text:`---\nid: task-${number}\ntitle: \ndepends_on: []\n---\n\n`});
    }
    const assets=entries.filter(f=>f.name.startsWith("assets/"));
    for(const f of entries)if(!f.name.startsWith("assets/"))add(f);
    body.append(fields,bar(button("添加任务",()=>{dirty=true;appendTask().focus();}),button("保存草稿",async()=>{
      const files=[...assets,...Array.from(editors.values(),read=>read())];
      await update(v,"update",{files});
    },"primary")));
  }
  return {
    get active(){return dialog.open;},
    syncIdentity(){
      if(!scope)return;
      if(!current(scope))return close(true);
      // A record link opens a separate tab. Hiding this page suspends the
      // catalog but does not revoke the task selection.
      if(document.hidden&&!state.catalogConnected&&window.navigator?.onLine!==false)return;
      syncCatalog?.();
      if(shortcuts.size){
        const targets=new Map(rooms().map(r=>[roomKey(r),r]));
        for(const [jump,room] of shortcuts)syncShortcut(jump,targets.get(roomKey(room)));
      }
    },
    open(){
      context=identity();
      scope={...state.info,caller:{kind:"human",id:state.operator}};
      dialog.showModal();runtime.navigationChanged();return run(list);
    }
  };
}
