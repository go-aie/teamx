import { createTopology } from "./collaboration-topology.mjs";
import { bindTaskViews, createTaskRow, createTaskWorkerLabel, matchesFilter,
  summaryLabel, taskHeading, taskDescription, taskKey, sameTask, taskWorker, taskVisual, createStageBadge, nextLabel, acceptanceLabel, taskRefLabel } from "./collaboration-presentation.mjs";

// The old dialog stored a raw string, the Room stored JSON. Migrate on first
// open, when the operator and the preferred legacy source are both known.
export function createTaskViewPreference(storage,state) {
  const memory=new Map();
  const key=name=>JSON.stringify([name,state.installationID,state.operator]);
  function read(name){
    try {
      const raw=storage?.getItem(key(name));
      const mode=name==="teamx.collaboration.task-view"?JSON.parse(raw):raw;
      if(mode==="tasks"||mode==="topology")return mode;
    } catch {}
  }
  function set(mode){
    const id=key("teamx.tasks.view");
    memory.set(id,mode);
    try {storage?.setItem(id,mode);} catch {}
    return mode;
  }
  function get(room){
    const saved=memory.get(key("teamx.tasks.view"))||read("teamx.tasks.view");
    if(saved)return saved;
    const dialog="teamx.task-sets.view",collaboration="teamx.collaboration.task-view";
    return set(read(room?collaboration:dialog)||read(room?dialog:collaboration)||"tasks");
  }
  return {get,set};
}

export function scopedTasks(tasks,progress) {
  if(!progress)return tasks;
  const native=new Map(tasks.map(t=>[taskKey(t.ref),t]));
  return progress.map(({task_ref:ref})=>native.get(taskKey(ref))||{ref,title:"任务来源待同步"});
}

export function renderTaskSummary(document,summary,parts) {
  summary.replaceChildren(...parts.map((part,i)=>{
    const span=document.createElement("span");
    span.className="collaboration-summary-item";
    span.textContent=part+(i<parts.length-1?" · ":"");
    return span;
  }));
}

export function renderTaskOverview(document,{heading,goal,summary,observation,warning},
  {title,body,caption,progress,disconnected,stale,observedAt,status,canComplete=true,complete=progress?.freshness?.complete}) {
  heading.textContent=title;
  heading.title=title;
  if(goal){goal.textContent=body||"";goal.hidden=!body;}
  const text=progress?.total!=null?summaryLabel(progress,canComplete&&!disconnected&&!stale):"任务状态待同步";
  const parts=[caption,(!caption||progress)&&text].filter(Boolean).join(" · ").split(" · ");
  renderTaskSummary(document,summary,parts);
  if(!observation)return;
  const f=progress?.freshness,at=f?.observed_at||observedAt;
  const message=[disconnected?"连接中断／正在同步":"",f?.error?"任务来源读取失败":
    stale||f?.stale?"来源状态陈旧／等待核对":"",!complete?"范围待同步":""].filter(Boolean).join(" · ");
  observation.dataset.warning=String(!!message);
  observation.textContent=[status,message,"来源更新时间："+(at&&!at.startsWith("0001")?new Date(at).toLocaleString():"尚未取得")].filter(Boolean).join(" · ");
  if(warning){warning.textContent=message;warning.hidden=!message;}
}

const common=[["active","有效任务"],["all","全部任务"],["cancelled","已取消"],["dependencies","等待依赖"]];
const execution=[["executing","执行中"],["acceptance","待验收"],["blocked","异常／配置"]];
const managed=[["mine","需要我处理"],["attention","需处理"],["questions","待你答复"]];

export const taskFilters={
  room:{options:[...common,...execution,...managed],initial:"active"},
  execution:{options:[...common,...execution],initial:"active"},
  draft:{options:common,initial:"all",helpText:"箭头从前置指向后继。绿色实线表示前置已完成，虚线表示尚未完成或待核对。取消不会解除阻塞。可拖动、双指缩放或用方向键平移，打开节点查看详情。"},
  source:{options:[["all","全部任务"]],initial:"all",helpText:"箭头从前置指向后继，仅表示平台依赖关系。节点显示平台原始状态。可拖动、双指缩放或用方向键平移。"}
};

export function createTaskPanel({document,window,preference,prefix,room=false,filters,
  list,graph=list,listButton,graphButton,filter,id,onSelect,onOpenWorker,onChange}) {
  let mode,filterName;
  const {options,initial,helpText}=filters;
  filter.hidden=options.length===1;
  for(const [value,label] of options){
    const option=document.createElement("option");
    option.value=value;option.textContent=label;filter.append(option);
  }
  const update=bindTaskViews(document,listButton,graphButton,name=>{
    mode=preference.set(name);update(mode);onChange();
  });
  filter.addEventListener("change",()=>{filterName=filter.value;onChange();});
  function mark(key){
    for(const b of list.querySelectorAll("button.collaboration-task"))b.setAttribute("aria-pressed",String(b.dataset.taskKey===key));
  }
  const topology=createTopology({document,window,prefix,nodeID:ref=>"graph-"+id(ref),onOpenWorker,
    describe:(p,incoming)=>p?.description||taskDescription(p,incoming),onSelect:ref=>{mark(taskKey(ref));onSelect(ref);},onClear:()=>mark(""),
    helpText});
  function restore(saved){
    mode=preference.get(room);update(mode);
    filter.value=filterName=options.some(([name])=>name===saved?.filter)?saved.filter:initial;
    topology.restore(saved?.topology);
  }
  function render(data){
    const showGraph=mode==="topology";
    if(graph!==list){list.hidden=showGraph;graph.hidden=!showGraph;}
    if(showGraph){
      graph.classList.add("collaboration-topology");
      topology.render(graph,{...data,filter:filterName});
      return;
    }
    list.classList.remove("collaboration-topology");list.replaceChildren();
    const facts=new Map(data.progress.map(p=>[taskKey(p.task_ref),p]));
    let visible=0;
    for(const task of data.tasks){
      const ref=task.ref,key=taskKey(ref),p=facts.get(key),title=task.title||"任务 #"+ref.native_id;
      if(!data.containerRows&&(p?.container||task.kind==="epic")){
        if(data.hideRootHeading&&sameTask(ref,data.root))continue;
        const heading=document.createElement("h3");heading.textContent=ref.provider==="builtin"&&sameTask(ref,data.root)?title:"#"+ref.native_id+" "+title;
        list.append(heading);continue;
      }
      if(!matchesFilter(p,filterName,data))continue;
      const worker=p?.description?.worker||taskWorker(p,data.assignments,data.members),rowID=id(ref);
      const workerName=createTaskWorkerLabel(document,worker,{id:rowID+"-worker",disabled:!data.connected,onOpen:onOpenWorker});
      const row=createTaskRow(document,{id:rowID,key,selected:topology.selected===key,fullTitle:taskHeading(ref,title),p,parent:task.parent,
        worker,workerName,description:p?.description,onSelect:()=>{topology.select(key);mark(key);onSelect(ref);}});
      list.append(row);visible++;
    }
    if(!visible){
      const empty=document.createElement("p");
      empty.textContent=data.emptyText||"没有符合筛选的任务。";
      list.append(empty);
    }
  }
  function focusTask(ref){
    const host=mode==="tasks"?list:graph;
    const buttons=host.querySelectorAll(mode==="tasks"?"button.collaboration-task":"button.collaboration-graph-open");
    const key=taskKey(ref);
    const target=Array.from(buttons).find(b=>b.dataset.taskKey===key);
    (target||(mode==="tasks"?listButton:graphButton)).focus({preventScroll:true});
  }
  return {render,restore,focusTask,get mode(){return mode;},
    get backLabel(){return mode==="tasks"?"返回任务列表":"返回任务依赖图";},
    snapshot:()=>({filter:filterName,topology:topology.snapshot()}),reset:topology.resetRoom};
}

// Hosts keep their own controls and evidence. Only the task package host can
// resolve relative files, so it also supplies the Markdown renderer.
export function renderTaskDetail(document,slots,{task,p,worker,description=p?.description||taskDescription(p),
  visual=taskVisual(p),historical,hideNext,delivery,prerequisites,markdown,prefix}) {
  const {heading,status,member,reasons,next,material}=slots;
  heading.textContent=task.title||"任务 #"+task.ref.native_id;
  heading.title=heading.textContent;
  const badge=historical?document.createElement("span"):createStageBadge(document,p,{...description,visual});
  if(historical){badge.className="collaboration-stage";badge.textContent=historical;}
  status.replaceChildren(badge);
  status.dataset.tone=historical?"neutral":visual.tone;
  member.textContent=worker?"执行者 · "+worker:"";
  member.hidden=!worker;
  reasons.textContent=description.summary||"";
  reasons.hidden=!reasons.textContent;
  if(next){
    next.textContent=historical||hideNext||p?.workerWait||!p?.next||p.next.owner==="none"||p.next.action==="none"?"":nextLabel(p);
    next.hidden=!next.textContent;
  }

  const body=task.body?.trim(),design=task.design_doc?.trim(),criteria=task.acceptance?.trim();
  const signature=JSON.stringify([taskKey(task.ref),body,design,criteria,prerequisites,delivery]);
  if(material.dataset.signature===signature)return;
  material.dataset.signature=signature;
  material.replaceChildren();
  function section(id,title,text){
    if(!text)return;
    const block=document.createElement("div"),label=document.createElement("h4");
    block.id=prefix+"-"+id;label.textContent=title;
    block.append(label,markdown(text,id));material.append(block);
  }
  section("body","任务要求",body);
  section("design","设计说明",design);
  if(prerequisites.length){
    const deps=document.createElement("p");
    deps.textContent="前置任务 · "+prerequisites.join("、");
    material.append(deps);
  }
  if(criteria!==body)section("criteria","验收标准",criteria);
  if(delivery){
    const line=document.createElement("p");
    line.textContent=["交付",delivery.commit,delivery.acceptance==="automatic_completed"?"按策略完成":acceptanceLabel(delivery.acceptance)].filter(Boolean).join(" · ");
    material.append(line);
  }
  material.hidden=!material.children.length;
}

export function prerequisiteLabels(task,tasks) {
  if(task.depends_on)return task.depends_on;
  const labels=new Map();
  function add(ref){
    const local=task.ref.provider==="builtin"&&sameTask(ref,{...task.ref,native_id:ref.native_id});
    labels.set(taskKey(ref),local?ref.native_id:taskRefLabel(ref,task.ref));
  }
  for(const r of task.relations||[])if(r.kind==="blocked_by"){
    if(r.target)add(r.target);
    else labels.set(r.unresolved,r.unresolved?"来源未知 · #"+r.unresolved:"未知");
  }
  for(const t of tasks)if(t.relations?.some(r=>r.kind==="blocks"&&sameTask(r.target,task.ref)))add(t.ref);
  return [...labels.values()];
}
