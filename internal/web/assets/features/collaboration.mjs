import {createCollaborationOperationCard} from "./interaction-cards/collaboration-operation.mjs";
import { dependencyGraph } from "./collaboration-graph.mjs";
import { createTopology } from "./collaboration-topology.mjs";
import { randomUUID } from "../random-id.mjs";
import { captureReturnView } from "../view-return.mjs";
import {spaceURL} from "../space-context.mjs";
import {collaborationLink,parseCollaborationLink} from '../collaboration-links.mjs';
import {renderCollaborationViewer} from './collaboration-viewer.mjs';
import { agentName, compactAgentName } from "../agent-names.mjs";
import { markdownHTML } from "../markdown.mjs";
import { createMoreIcon, createListIcon, createTopologyIcon } from "../icons.mjs";
import { taskKey, sameTask, withWorkerWait, recoveryCheck, stageLabel, runtimeLabel, reasonLabel, nextLabel, taskListSummary, codeHandlerLabel, matchesFilter, summaryLabel, taskVisual, createStageBadge, taskWorker, createTaskWorkerLabel, deliveryOverview, acceptanceLabel, codeBlockerLabel, codePolicySummary, codeReceiptRows } from "./collaboration-presentation.mjs";

// One inspector over managed operations. Pending writes retain their original
// identities and payloads; navigation never changes a saved recipient.
export function createCollaboration({env,runtime,roomsUI,layoutUI,membersUI,conversationToolsUI}) {
 const {document,request,window}=env, {$,state,storage}=runtime;
 let detailLoading=false;
 let sourceRefreshing=false;
 let opened=false,view=null,selected='',busy=false,generation=0,error='',listScroll=0;
 let historyOpen=false;
 let objectTarget=null,pendingLink=null,handledLink='',restoringLink=false,objectOpener='';
 let draftKey='',operation=null,creation=null,options=null,tab='tasks',taskView='tasks',filter='active',moreOpen=false,parallelOpen=false,parallelDraft='';
 const detailScroll=new Map(), roomViews=new Map();
 const topology=createTopology({document,window,onSelect:ref=>select(currentAssignment({ref})?.id||taskSelection(ref)),onOpenWorker:(member,opener)=>openActivity(member,'activity',opener),nodeID:ref=>'graph-'+taskDOM(ref)});
 let questionSignature='', composing=false;
 const room=()=>roomsUI.selectedEntry();
 const key=()=>JSON.stringify([state.installationID,state.operator,state.catalog?.service_epoch,room()?.room_instance]);
 const auth=()=>({service_epoch:state.catalog.service_epoch,caller:{kind:'human',id:state.operator}});
 const identity=()=>({room_id:room().room_id,room_instance:room().room_instance});
 const viewPath=()=>window.location?.pathname==='/'?spaceURL('/'):window.location?.pathname;
 const viewerLocation=()=>{try{return {href:new URL(viewPath(),window.location.href).href};}catch{return window.location;}};
 const call=(action,data={},id=identity())=>request('/v1/collaboration/'+action,{...auth(),...id,...data},undefined,55000);
 function remember(name,value){try{storage?.setItem(name,JSON.stringify(value));}catch{}}
 function recall(name){try{return JSON.parse(storage?.getItem(name)||'null');}catch{return null;}}
 const pendingKey=()=>JSON.stringify(['teamx.collaboration.intent',state.installationID,state.operator]);
 const assignment=()=>view?.assignments.find(a=>a.id===selected);
 const execution=(a=assignment())=>view?.executions?.find(e=>e.assignment.id===a?.id);
 const tasks=()=>{const native=view?.tasks||[];return view?.progress?.tasks?.map(p=>native.find(t=>sameTask(t.ref,p.task_ref))||{ref:p.task_ref,title:'任务来源待同步'})||native;};
 const selectedRef=()=>assignment()?.task||(selected.startsWith('task:')?JSON.parse(selected.slice(5)):null);
 const task=()=>tasks().find(t=>sameTask(t.ref,selectedRef()));
 const progress=t=>withWorkerWait(view?.progress?.tasks?.find(p=>sameTask(p.task_ref,t?.ref)),view);
 const taskSelection=ref=>'task:'+JSON.stringify(ref);
 const taskDOM=ref=>'collaboration-task-'+(tasks().filter(t=>t.ref.native_id===ref.native_id).length===1?ref.native_id:encodeURIComponent(taskKey(ref)));
 const currentAssignment=t=>view?.assignments.find(a=>a.id===progress(t)?.assignment_id);
 const title=t=>t?.title||`任务 #${t?.ref.native_id||'未知'}`;
 const workerLabel=a=>a?`${view.presets.find(p=>p.id===a.preset)?.name||a.preset} · #${a.task.native_id} · 执行 ${view.assignments.filter(v=>sameTask(v.task,a.task)).findIndex(v=>v.id===a.id)+1}`:'尚未安排';
 const recipientLabel=id=>id===view?.scope.lead.membership_id?'负责人':workerLabel(view?.assignments.find(a=>a.worker.membership_id===id));
 const authorLabel=author=>author.kind==='agent'?(author.id===view?.scope.lead.agent_id?'负责人':workerLabel(view?.assignments.find(a=>a.worker.agent_id===author.id))):author.id;
 const terminal=e=>['completed','released','rejected'].includes(e?.phase);
 const questions=(id)=> (view?.questions||[]).filter(q=>!id||q.assignment_id===id);
 const labels={waiting:'等待中',reserved:'名额已预留',finalizing:'正在核验与结清',prepared:'已准备',preparing:'准备中',retiring:'正在归档',archived:'已归档',running:'执行中',owned:'执行中',needs_attention:'待核对',delivery_ready:'交付待核验',submitted:'待评审',completed:'已完成',released:'已停止',rejected:'未启动',claiming:'认领中',claim_unknown:'认领待核实',ownership_lost:'执行权已丢失',stopping:'停止中',paused:'已暂停'};
 const status=(a,e)=>operation?.action==='control'&&operation.payload.action==='stop_task'&&operation.payload.assignment_id===a?.id&&a?.phase!=='archived'?'停止处理中（等待结清）':a?.phase==='retiring'?'正在停止／归档':!terminal(e)&&e?.paused?'已暂停':labels[e?.phase]||labels[a?.phase]||e?.phase||'尚未安排';
 const blocked=t=>(t.relations||[]).filter(r=>r.kind==='blocked_by'&&r.state!=='completed');
 function taskStatus(t){return stageLabel(progress(t));}
 function node(tag,text,cls){const n=document.createElement(tag);if(text!==undefined)n.textContent=text;if(cls)n.className=cls;return n;}
 function button(text,fn,id){const n=node('button',text,'secondary-button');n.type='button';if(id)n.id=id;n.addEventListener('click',fn);return n;}
 const taskMenu=()=>[...$('collaboration-task-controls').querySelectorAll('details')].find(menu=>menu.id==='collaboration-task-menu');
 function message(text){$('collaboration-error').textContent=text;$('collaboration-error').hidden=!text;}
 function saveDraft(){if(draftKey)remember(draftKey,$('collaboration-input').value);if(selected)detailScroll.set(JSON.stringify([view?.room_instance,selected]),$('collaboration-detail').scrollTop);}
 function targetChanged(){saveDraft();const a=assignment(),t=task();draftKey=JSON.stringify(['teamx.collaboration.draft',state.installationID,state.operator,room()?.room_instance,a?.id||taskKey(t?.ref),$('collaboration-target').value]);$('collaboration-input').value=recall(draftKey)||'';}
 function connectionChanged(){if(view)render();}
 let relatedCount=0,attentionCount=0,associated=[],observer,disclosure=0;
 const statuses={pending:'控制结果待确认',ended:'已结束',paused:'已暂停',dispatch_paused:'派发已暂停',dispatch_enabled:'派发已开启',dispatch_disabled:'尚未启用派发'};
 function showRelatedStatus(row,linked,{attention,total,completed=0}={}){
  const label={answer:'待你答复',final_authorization:'等待你授权',native_approval:'等待平台批准',operator_reconcile:'待你核对'}[attention];
  const status=linked.collaboration.control_status;
  row.dataset.status=label?'attention':status||'';
  const progress=total>0&&status==='dispatch_enabled'?`已完成 ${completed}/${total} 项任务`:'';
  row.children[1].textContent=label||progress||statuses[status]||'状态待同步';
 }
 function observeRelated(){
  observer?.disconnect();
  const token=++disclosure;
  const links=$('collaboration-links'),rows=[...$('collaboration-links-list').children];
  const load=async row=>{
   const linked=associated[rows.indexOf(row)];
   if(!linked||token!==disclosure)return;
   try{
    const summary=await call('attention',{},{room_id:linked.room_id,room_instance:linked.room_instance});
    if(token===disclosure)showRelatedStatus(row,linked,summary);
   }catch{ /* Keep the catalog status when saved progress is unavailable. */ }
  };
  if(window.IntersectionObserver)observer=new window.IntersectionObserver(entries=>{
   if(token!==disclosure)return;
   for(const entry of entries)if(entry.isIntersecting){observer.unobserve(entry.target);void load(entry.target);}
  },{root:links});
  rows.forEach((row,i)=>{
   const linked=associated[i];
   showRelatedStatus(row,linked);
   if(linked.status==='ready'&&!['ended','pending','paused'].includes(linked.collaboration.control_status)){
    if(observer)observer.observe(row);else void load(row);
   }
  });
 }
 function closeRelated(focus=false){
  if($('collaboration-links').hidden)return;
  $('collaboration-links').hidden=true;
  disclosure++;observer?.disconnect();observer=null;
  conversationToolsUI.render?.();
  runtime.navigationChanged();
  if(focus)($('collaboration-open').hidden?$('room-menu-label'):$('collaboration-open')).focus({preventScroll:true});
 }
 function openRelated(last=false){
  if(!relatedCount||!state.catalogConnected)return;
  if(relatedCount===1){roomsUI.openRoomLink(associated[0]);return;}
  conversationToolsUI.close?.();
  const links=$('collaboration-links');
  links.hidden=false;
  const trigger=$('collaboration-open').hidden?$('room-menu-label'):$('collaboration-open');
  const header=$('room-header').getBoundingClientRect(),anchor=trigger.getBoundingClientRect();
  links.style.setProperty('--picker-center',(anchor.left+anchor.width/2-header.left)+'px');
  links.scrollTop=0;
  observeRelated();
  conversationToolsUI.render?.();
  runtime.navigationChanged();
  const items=[...$('collaboration-links-list').children].filter(b=>!b.disabled);
  items[last?items.length-1:0]?.focus();
 }
 function syncEntry(){
  const r=room(),links=$('collaboration-links'),list=$('collaboration-links-list');
  associated=!r||r.collaboration?[]:(state.catalog?.rooms||[]).filter(linked=>{
   const source=linked.collaboration?.source;
   return source&&source.room_instance===r.room_instance&&source.room_id===r.room_id;
  })
   .sort((a,b)=>Number(a.collaboration.control_status==='ended')-Number(b.collaboration.control_status==='ended')||(Date.parse(b.created_at)||0)-(Date.parse(a.created_at)||0));
  relatedCount=associated.length;
  const sourceKey=JSON.stringify([key(),r?.room_id]);
  if(links.dataset.source!==sourceKey){closeRelated();links.dataset.source=sourceKey;}
  $('collaboration-links-title').textContent='协作房间（'+relatedCount+'）';
  const linkSignature=JSON.stringify([sourceKey,associated.map(l=>[l.room_id,l.room_instance,l.name,l.status,l.collaboration.root?.native_id,l.collaboration.control_status])]);
  if(links.dataset.signature!==linkSignature){
   const focused=document.activeElement?.dataset?.linkedRoom;
   list.replaceChildren(...associated.map(linked=>{
    const {root}=linked.collaboration;
    const row=button(undefined,()=>{closeRelated();roomsUI.openRoomLink(linked);});
    row.dataset.linkedRoom=linked.room_instance;
    const name=node('span',undefined,'linked-room-name');
    if(root?.native_id)name.append(node('span','#'+root.native_id+' ','linked-room-id'));
    name.append(node('span',linked.name));
    row.append(name,node('small'));
    return row;
   }));
   if(!links.hidden&&relatedCount>1)observeRelated();
   links.dataset.signature=linkSignature;
   if(focused&&!links.hidden)([...list.children].find(b=>b.dataset.linkedRoom===focused)||list.firstChild)?.focus({preventScroll:true});
  }
  associated.forEach((linked,i)=>{
   const row=list.children[i];
   row.disabled=!roomsUI.canStartSelection(linked);
   row.title=row.disabled?'会话操作正在处理中，请稍后再试。':linked.name;
  });
  if(relatedCount<2||!state.catalogConnected)closeRelated(true);
  if(view&&view.room_instance!==r?.room_instance){saveRoomView();if(window.location?.hash===handledLink&&!pendingLink)clearViewLink();saveDraft();close(false);objectTarget=null;view=null;selected='';draftKey='';questionSignature='';listScroll=0;tab='tasks';filter='active';moreOpen=false;parallelOpen=false;parallelDraft='';operation=null;topology.resetRoom();}
  if(!view||!r?.collaboration)attentionCount=0;
  conversationToolsUI.render?.();
 }
 function renderSummary(){
  const p=view.progress;
  const summary=summaryLabel(p).split(' · ');
  $('collaboration-summary').replaceChildren(...summary.map((part,index)=>node('span',part+(index<summary.length-1?' · ':''),'collaboration-summary-item')));
  $('collaboration-occupancy').textContent=p?`占用执行名额 ${p.occupied}/${view.max_parallel_workers} · 模型回合运行 ${p.running}${p.runtime_complete?'':'（部分状态未知）'}`:'执行名额与回合状态待同步';
  const count=p?.pending_answers||0,queued=(p?.tasks||[]).filter(t=>t.stage==='merge_pending'&&t.next?.owner==='operator'&&t.next?.action==='reconcile').length;
  const additional=new Set((view.operations||[]).filter(o=>o.needs_human&&o.human_id===state.operator&&o.kind!=='operator_reconcile').map(o=>o.assignment_id)).size;
  const items=Math.max(0,(p?.operator_items||0)-queued)+additional;
  if(attentionCount!==count+items){attentionCount=count+items;conversationToolsUI.render?.();}
  const capability=$('collaboration-code-availability');capability.textContent=view.code_workflow?.missing?.length?'完整代码评审与合入暂不可启动：'+view.code_workflow.missing.map(codeBlockerLabel).join('；')+'。当前所选来源的能力说明不替代启动核对。':'';capability.hidden=!capability.textContent;
  const integration=tasks().find(t=>sameTask(t.ref,view.scope.integration)),a=integration&&currentAssignment(integration),e=execution(a);
  const policy=$('collaboration-code-policy');policy.hidden=!view.scope.code_policy;policy.textContent=codePolicySummary(view.scope.code_policy,progress(integration)?.code?.final_authorization).join('\n');
  const sourceStale=view.stale||!p?.freshness.complete||!state.catalogConnected||!state.connected;
  const success=!sourceStale&&!view.control.pending&&view.status==='prepared'&&p.total>0&&p.counts.completed===p.total&&progress(integration)?.stage==='completed'&&e?.delivery;
  const result=progress(integration)?.code?.merges?.find(m=>m.state==='merged'&&m.receipt?.result)?.receipt.result.id;
  $('collaboration-final').textContent=success&&view.scope.code_policy?`任务及最终目标交付已完成 · ${view.scope.code_policy.target.name} · ${result||'准确结果见原回执'}\n结果核验：见具名负责人报告。任务来源完成与本地结清已由服务确认；不含部署。`:success?`任务与集成交付已完成 · ${e.delivery.branch} · ${e.delivery.commit}\n验证记录：${e.delivery.verification_refs?.join('；')||'见原记录'}\n原交付未验项：${e.delivery.unverified?.join('；')||'执行者未列出'}；处理结论见验收记录。\n操作范围：${view.scope.operation_scope.join('、')}。目标分支合入／部署未执行。`:`整体尚未完成${sourceStale?' · 来源待同步':' · 以任务阶段与集成交付为准'}`;
  $('collaboration-delivery-open').hidden=!success;
  $('collaboration-scope').textContent=`范围：${view.scope.root.scope} · #${view.scope.root.native_id} · 并发上限 ${view.max_parallel_workers}`+(view.codex_model?` · ${view.remote?"远程":"本机"} Codex（${view.codex_host||"服务机"} · 受管模型 ${view.codex_model}） · Lead 使用 DSH`:'')+(view.worker_blocker?' · '+view.worker_blocker:'');
 }
 function renderControls(){
  const controls=$('collaboration-controls');if(controls.contains(document.activeElement)&&document.activeElement?.tagName==='INPUT')return;controls.replaceChildren();
  const c=view.control,moreActions=[];
  const main=button(c.dispatch_paused?'继续派发':'暂停派发',()=>writeControl({action:c.dispatch_paused?'continue_dispatch':'pause_dispatch',expected_revision:c.revision}),'collaboration-dispatch-toggle');main.disabled=busy||detailLoading||c.ended||c.paused;
  if(!c.dispatch_enabled){const start=button('启用就绪任务派发',()=>writeControl({action:'dispatch',preset:view.presets[0]?.id,expected_revision:c.revision}),'collaboration-enable-dispatch');start.disabled=busy||detailLoading||c.ended;moreActions.push(start);}
  const more=node('details',undefined,'collaboration-menu');more.setAttribute('name','collaboration-summary');more.open=moreOpen;more.addEventListener('toggle',()=>{if(more.isConnected)moreOpen=more.open;});
  const summary=node('summary',undefined,'icon-button');summary.id='collaboration-control-summary';summary.title='协作操作';summary.setAttribute('aria-label','协作操作');
  summary.append(createMoreIcon(document));
  const body=node('div',undefined,'collaboration-menu-body collaboration-control-menu');more.append(summary,body);body.append(main,...moreActions);
  for(const [action,label] of [[c.paused?'continue':'pause',c.paused?'继续协作':'暂停协作'],['end','结束协作']]){const b=button(label,()=>writeControl({action,expected_revision:c.revision}),`collaboration-${action}`);b.disabled=busy||detailLoading||c.ended;body.append(b);}
  const parallelBox=node('details');parallelBox.hidden=!!view.codex_model&&!view.remote_parallel;parallelBox.open=parallelOpen;parallelBox.addEventListener('toggle',()=>{if(parallelBox.isConnected)parallelOpen=parallelBox.open;});parallelBox.append(Object.assign(node('summary','调整并发'),{id:'collaboration-parallel-summary'}));body.append(parallelBox);
  const parallel=field(`并发上限（当前 ${view.max_parallel_workers}，未结清 ${view.assignments.filter(a=>a.phase!=='archived').length}）`,'collaboration-limit','number',parallelDraft||String(view.max_parallel_workers));
  const input=parallel.querySelector('input');input.min='1';input.max='31';input.disabled=!c.dispatch_paused||c.ended;input.addEventListener('input',()=>{parallelDraft=input.value;});parallelBox.append(parallel);
  parallelBox.append(node('p','先暂停派发再调整。降低上限不会停止在途任务，后续任务等待空位。','muted'));
  const save=button('保存并发上限',async()=>{const n=Number(input.value);if(!input.reportValidity()||!Number.isInteger(n))return;if(await writeControl({action:'set_parallel',max_parallel_workers:n,expected_revision:c.revision})){parallelDraft='';parallelOpen=false;}},'collaboration-save-limit');save.disabled=busy||detailLoading||!c.dispatch_paused||c.ended;parallelBox.append(save);controls.append(more);
  if(c.pending)body.append(node('p','控制处理中：原执行尚未结清，请核对原操作回执。','muted'));
 }
 function writeControl(payload){closeMenus(true);return write('control',payload);}
 function renderList(){
  const list=$('collaboration-list');
  if(tab==='tasks'&&taskView==='topology'){list.classList.add('collaboration-topology');list.setAttribute('aria-labelledby','collaboration-tasks-tab collaboration-topology-tab');topology.render(list,{tasks:tasks(),progress:(view.progress?.tasks||[]).map(p=>withWorkerWait(p,view)),assignments:view.assignments,members:state.members,connected:state.connected,root:view.scope.root,filter,operator:state.operator,operations:view.operations||[]});return;}
  list.classList.remove('collaboration-topology');list.replaceChildren();
  list.setAttribute('aria-labelledby',`collaboration-${tab}-tab`);
  if(tab==='members'){
   const lead=state.members.find(m=>m.membership_id===view.scope.lead.membership_id);
   const leadButton=button(`负责人 · ${lead?compactAgentName(lead,state.members):view.scope.lead.agent_id}`,event=>openActivity(lead,'activity',event.currentTarget||event.target),'collaboration-lead-activity');leadButton.disabled=!lead||!state.connected;list.append(leadButton);
   const history=node('details');history.open=historyOpen;history.addEventListener('toggle',()=>{historyOpen=history.open;});history.append(Object.assign(node('summary',`历史执行（${view.assignments.filter(a=>a.phase==='archived').length}）`),{id:'collaboration-member-history-summary'}));
   for(const a of view.assignments){const t=tasks().find(t=>sameTask(t.ref,a.task));const b=button(`${title(t)} · ${workerLabel(a)} · ${status(a,execution(a))}`,()=>select(a.id),`collaboration-member-${a.id}`);b.className='collaboration-task';(a.phase==='archived'?history:list).append(b);}
   list.append(history);
  }else{
   let visible=0;
   for(const t of tasks()){
    const p=progress(t);
    if(p?.container){list.append(node('h3',`#${t.ref.native_id} ${title(t)}`));continue;}
    if(!matchesFilter(p,filter,{operator:state.operator,operations:view.operations||[]}))continue;
    const a=currentAssignment(t),b=button('',()=>select(a?.id||taskSelection(t.ref)),taskDOM(t.ref));b.className='collaboration-task';b.dataset.stage=p?.stage||'unknown';
    const row=node('div',undefined,'collaboration-task-row');row.id=taskDOM(t.ref)+'-row';row.append(b);
    if(t.parent)b.dataset.parent=taskKey(t.parent);
    if(t.parent)row.dataset.parent=b.dataset.parent;
    row.dataset.tone=b.dataset.tone=taskVisual(p).tone;
    const fullTitle=`#${t.ref.native_id}\u00a0${title(t)}`,heading=node('span',undefined,'collaboration-task-heading'),name=node('span',fullTitle,'collaboration-task-title');name.title=fullTitle;
    const worker=taskWorker(p,view.assignments,state.members),meta=node('span',undefined,'collaboration-task-meta'),workerName=createTaskWorkerLabel(document,worker,{id:taskDOM(t.ref)+'-worker',disabled:!state.connected,onOpen:(member,opener)=>openActivity(member,'activity',opener)});
    meta.append(createStageBadge(document,p));if(workerName)meta.append(workerName);heading.append(name,meta);row.append(heading);
    const summary=taskListSummary(p);if(summary){const reason=node('span',summary,'collaboration-task-reason');reason.title=summary;row.append(reason);}
    b.setAttribute('aria-label',[fullTitle,worker?'执行者：'+worker.name:'',stageLabel(p),summary].filter(Boolean).join(' · '));
    list.append(row);visible++;
   }
   if(!visible)list.append(node('p',tasks().length?'没有符合筛选的任务。':'正在核对任务来源，暂不推断就绪或完成状态。'));
  }
  list.scrollTop=listScroll;
 }
 function renderQuestions(a){
  const box=$('collaboration-questions'),signature=JSON.stringify([selected,questions(a?.id)]);
  for(const b of box.querySelectorAll('button'))b.disabled=busy||detailLoading||!state.connected;
  if(questionSignature===signature||box.contains(document.activeElement)&&document.activeElement?.tagName==='TEXTAREA')return;questionSignature=signature;box.replaceChildren();
  for(const item of questions(a?.id).filter(q=>q.assignment_id===a?.id)){
   const q=item.question,section=node('section');section.className='collaboration-question';section.append(node('h3',q.answers?.length?'已保存答复':'需要你确认'),node('p',q.text),node('p',`来源：${item.question_owner?.membership_id===view.scope?.lead?.membership_id?'负责人':workerLabel(view.assignments.find(a=>a.id===item.assignment_id))} · ${title(task())} · 原消息 #${q.room_seq}`,'muted'));
   if(q.answers?.length){section.append(node('p',q.answers.map(a=>`${a.message.author.id}：${a.message.text}`).join('\n')));}
   else{
    const name=JSON.stringify(['teamx.collaboration.answer',state.installationID,state.operator,room()?.room_instance,item.assignment_id,q.question_ref]);
    const input=node('textarea');input.id='collaboration-answer-'+q.question_ref;input.rows=3;input.className='field-control';input.setAttribute('aria-label','答复：'+q.text);input.value=recall(name)||'';input.addEventListener('input',()=>remember(name,input.value));
    const submit=button('保存并返回提问者',async()=>{if(!input.value.trim())return;const text=input.value;if(await write('reply',{assignment_id:item.assignment_id,question_owner:item.question_owner,object_ref:item.object_ref,unit_ref:item.unit_ref,question_ref:q.question_ref,text}))remember(name,'');},'collaboration-answer-submit-'+q.question_ref);submit.disabled=busy||detailLoading||!state.connected;section.append(input,submit,node('p','此处保存业务答复。工具或平台授权请使用执行活动中的原申请入口；技术评审和转述不会授予权限。','muted'));
   }
   box.append(section);
  }
 }
 function renderDetail(){
  const a=assignment(),e=execution(),t=task();
  const objectBox=$('collaboration-object-view');
  objectBox.hidden=!a&&!objectTarget;
  const viewerSignature=JSON.stringify([state.installationID,selected,e,view.review_links,objectTarget,state.members.map(m=>m.membership_id)]);
  if(objectBox.dataset.signature!==viewerSignature){objectBox.replaceChildren();objectBox.dataset.signature=viewerSignature;
  if(a||objectTarget)objectBox.append(renderCollaborationViewer({document,location:viewerLocation(),context:{installation_id:state.installationID,...identity(),assignment_id:selected},execution:e,memberAvailable:state.members.some(m=>m.membership_id===a?.worker.membership_id),reviewLinks:view.review_links,target:objectTarget,onNavigate:target=>{
   if(!objectTarget)objectOpener=document.activeElement?.id||'';
   objectTarget=target.kind==='assignment'?null:target;render();updateViewLink(target);runtime.navigationChanged();
   if(!objectTarget)focusObjectOpener();
   if(objectTarget){const heading=$('collaboration-viewer-heading');heading.focus({preventScroll:true});heading.scrollIntoView({block:'nearest'});}
  }}));}
  $('collaboration-task-content').hidden=!!objectTarget;
  $('collaboration-task-info').hidden=!!objectTarget;
  const p=progress(t),historical=a?.phase==='archived'&&p?.assignment_id!==a.id;
  const detail=$('collaboration-detail');
  if(detail.dataset.selection!==selected){
   detail.dataset.selection=selected;
   for(const box of detail.querySelectorAll('details'))box.open=false;
   const active=!historical&&!['completed','native_completed','stopped','not_started'].includes(p?.stage);
   $('collaboration-progress-details').open=active&&!e?.delivery;
   for(const id of ['execution-details','records','verification-report','dependency-details','delivery-report','code-records','diagnostics'])$('collaboration-'+id).open=false;
  }
  const member=state.members.find(m=>m.agent_id===a?.worker.agent_id&&m.membership_id===a?.worker.membership_id);
  const currentNext=!p?.next?.task_ref||sameTask(p.next.task_ref,t?.ref);
  const pendingReconcile=operation?.action==='reconcile'&&operation.payload.assignment_id===a?.id;
  // Legacy reconciliation saves a confirmed pause; its generic progress
  // projection still calls that phase blocked. Other blockers retain priority.
  const confirmedPause=e?.phase==='paused'&&e.paused&&!e.error&&!e.renewal_failure&&(p?.reasons||[]).every(r=>['execution_blocked','execution_paused','source_stale','dispatch_paused','dispatch_disabled','collaboration_ended','human_answer_pending'].includes(r.code));
  const needsReconcile=!historical&&e&&!terminal(e)&&a?.phase!=='archived'&&(pendingReconcile||e.error&&!['checking_authority','checking_publication'].includes(p?.stage)||!confirmedPause&&currentNext&&p?.next?.action==='reconcile');
  const paused=e?.paused||member?.execution?.paused||e?.phase==='paused'||e?.phase==='blocked'&&!member?.active;
  const continuing=!historical&&e?.paused&&!needsReconcile&&!terminal(e)&&a?.phase!=='archived';
  const released=!historical&&e?.phase==='released';
  const canRearrange=released&&a?.phase==='archived'&&!view.control.ended&&view.control.stopped?.some(ref=>sameTask(ref,a.task));
  const loss=needsReconcile&&!pendingReconcile&&p?.assignment_id===a?.id&&p?.next?.action==='reconcile'&&p?.reasons?.find(r=>['execution_authority_ended','execution_authority_lost'].includes(r.code));
  const check=needsReconcile&&p?.assignment_id===a?.id&&recoveryCheck(p);
  const archiveEnded=loss?.code==='execution_authority_ended'&&e.local_settled&&t?.state==='open'&&!p.native?.claimed&&!p.native?.handoff&&
    !view.control.ended&&!view.stale&&!p.freshness?.stale;
  let recoveryTitle='',recoveryDescription='';
  if(loss){
   recoveryTitle=stageLabel(p);
   const review=p.reasons.find(r=>r.code?.startsWith('saved_review_'));
   recoveryDescription=[reasonLabel(loss),review&&reasonLabel(review),archiveEnded?'归档会保留本次记录。归档后可另行安排任务。':'已暂停自动执行，不会重新认领任务。'].filter(Boolean).join('。');
  }else if(check&&!pendingReconcile){
   recoveryTitle=stageLabel(p);
   recoveryDescription=check.description;
  }else if(needsReconcile){
   const renewal=p?.reasons?.some(r=>r.code==='authority_renewal_unconfirmed');
   recoveryTitle=pendingReconcile&&!busy?'核对结果待确认':renewal?'执行权续约待核对':e.error==='task_facts_require_reconciliation'?'任务状态待核对':paused?'任务已暂停，需核对执行权':'执行结果待核对';
   recoveryDescription=pendingReconcile&&!busy?'核对请求尚未确认，请重试原核对。已有工作已保留。':renewal?'执行权续约未确认，请先核对执行权。已有工作已保留。':e.error==='task_facts_require_reconciliation'?'任务状态检查未通过，执行已暂停。已有代码和评审记录已保留。':e.renewal_failure?.reason==='ownership_lost'?'续约未获确认，请核对原执行权。已有工作已保留。':e.renewal_failure?.outcome_unknown?'续约结果未确认，已暂停执行。已有工作已保留。':e.renewal_failure?'续约失败，请先核对执行权。已有工作已保留。':'原执行权或写入结果尚未确认，请先核对。已有工作已保留。';
  }else if(continuing){
   recoveryTitle=confirmedPause?'执行权已确认，任务待继续':'任务已暂停';
   recoveryDescription=p?.stage==='awaiting_review'?'任务已交接评审，继续后将重新核对评审条件。':'已有工作已保留，可以继续任务。';
  }else if(released&&t?.state==='open'&&!view.control.ended&&(a?.phase!=='archived'||canRearrange)){
   recoveryTitle='原执行已结束';
   recoveryDescription=a?.phase==='archived'?'可以重新安排此任务。已有工作已保留。':'请先归档原执行，再重新安排任务。已有工作已保留。';
  }
  const stopping=operation?.action==='control'&&operation.payload.action==='stop_task'&&operation.payload.assignment_id===a?.id&&a?.phase!=='archived';
  const detailVisual=continuing?{tone:'neutral',mark:'pause',moving:false,hint:recoveryTitle}:taskVisual(p);
  const badge=historical?node('span','历史执行 · '+status(a,e),'collaboration-stage'):createStageBadge(document,p,{label:stopping?'停止处理中（等待结清）':recoveryTitle||stageLabel(p),visual:detailVisual});
  if(recoveryTitle)badge.title=recoveryTitle;
  $('collaboration-status').replaceChildren(badge);$('collaboration-status').dataset.tone=historical?'neutral':detailVisual.tone;
  const finalPolicy=sameTask(t?.ref,view.scope.integration)?view.scope.code_policy:null;
  const summary=taskListSummary(p);
  const deviceInfo=p?.workerWait&&view.worker_blocker!==summary?view.worker_blocker:'';
  const device=a&&view.remote?view.assignment_devices?.[a.id]||view.codex_host:'';
  $('collaboration-execution-meta').textContent=a?[
   historical?'历史执行':p?.runtime_state&&p.runtime_state!=='unknown'?runtimeLabel(p):'',
   !historical?codeHandlerLabel(p,finalPolicy):'',a.phase==='archived'?'已归档':'',
   workerLabel(a),member?agentName(member):a.worker.agent_id,
   device?`设备 ${device}`:''
  ].filter(Boolean).join(' · '):deviceInfo||'';
  $('collaboration-reasons').textContent=historical?'历史执行，当前状态见任务列表':recoveryDescription||[summary,p?.delivery?.repeats_assignment_id?'复核原交付，未产生新版本':''].filter(Boolean).join('\n');
  const extraReasons=historical?[]:(p?.reasons||[]).filter(r=>a||r.code!=='ready_unobserved').map(reasonLabel).filter(label=>recoveryDescription||!summary.split('；').includes(label));
  $('collaboration-full-reasons').textContent=extraReasons.join('\n');
  $('collaboration-next').textContent=historical||recoveryTitle||p?.workerWait||!p?.next||p.next.owner==='none'||p.next.action==='none'?'':nextLabel(p);
  const nextActions=$('collaboration-next-actions');nextActions.replaceChildren();
  if(!historical&&p?.next?.action==='configure_lead_tool'){
   const lead=state.members.find(m=>m.membership_id===p.next.member?.membership_id);
   const b=button('配置负责人工具',event=>openActivity(lead,'profile',event.currentTarget||event.target),'collaboration-configure-lead');b.disabled=!lead||!state.connected;nextActions.append(b);
  }
  const records=$('collaboration-operation-records');records.replaceChildren();
  for(const op of view.operations||[]){
   if(!a||op.assignment_id!==a.id)continue;
   const current=!historical&&op.status==='pending'&&op.needs_human&&(op.kind!=='operator_reconcile'||op.write_available);
   const card=createCollaborationOperationCard({env,runtime,readOnly:!current,scope:{generation:()=>JSON.stringify([key(),generation]),current:g=>g===JSON.stringify([key(),generation]),observationFailed:()=>!!view?.stale},actions:{reconcile:()=>refresh()}},op).element;
   (current?nextActions:records).append(card);
  }
  const criteria=t?.acceptance?.trim();
  $('collaboration-requirement-heading').textContent=!t?.body?.trim()&&criteria?'验收标准':'任务要求';
  $('collaboration-criteria').hidden=!criteria||criteria===t?.body?.trim()||!t?.body?.trim();
  for(const [id,text] of [['requirement',[t?.body?.trim()||criteria||'暂未获取任务要求',t?.design_doc&&'## 设计说明\n\n'+t.design_doc].filter(Boolean).join('\n\n')],['criteria-body',criteria||'']]){
   const box=$('collaboration-'+id);
   if(box.dataset.source!==text){box.innerHTML=markdownHTML(text);box.dataset.source=text;}
  }
  const progressText=e?.checkpoint?.progress||p?.native?.checkpoint?.progress||e?.waiting;
  $('collaboration-progress').textContent=progressText||'';
  $('collaboration-progress-details').hidden=!progressText||!!e?.delivery&&progressText===e.checkpoint?.progress;
  const renewalReason={timeout:'续期请求超时，结果待核对',cancelled:'续期请求中断，结果待核对',permission_denied:'续期权限被拒绝',ownership_lost:'原任务执行权已丢失',invalid_response:'续期响应无效，结果待核对',invalid_request:'续期参数未被接受',conflict:'续期发生冲突',outcome_unknown:'续期结果不确定',unavailable:'续期服务暂不可用'};
  const timeLabel=value=>value&&!String(value).startsWith('0001-')?new Date(value).toLocaleString():'';
  const last=timeLabel(e?.last_progress_at),expires=timeLabel(e?.expires_at);
  $('collaboration-evidence').textContent=[
   e?.renewal_failure?`认领续期：${renewalReason[e.renewal_failure.reason]||'结果待核对'}`:'',
   e?.waiting!==progressText?e?.waiting:'',last?'最近进展：'+last:'',
   e?.checkpoint?.stage?'阶段：'+e.checkpoint.stage:'',expires?'认领有效至：'+expires:'',
   e?.error?'错误代码：'+e.error:''
  ].filter(Boolean).join('\n');
  const observed=timeLabel(p?.native?.observed_at);
  const dependencies=$('collaboration-dependencies');
  const platformState=[t?.native_state||t?.state,t?.claimed?'已认领':t?.claimed===false?'未认领':'',observed?'更新于 '+observed:''].filter(Boolean).join(' · ');
  dependencies.replaceChildren();
  if(platformState)dependencies.append(node('p',platformState));
  if(p?.workerWait&&p.reasons?.some(r=>r.code==='ready_unobserved'))dependencies.append(node('p','平台尚未确认任务是否可启动。'));
  const dependency=dependencyGraph(tasks(),view.progress?.tasks||[],view.scope.root).nodes.find(n=>sameTask(n.task.ref,t?.ref));
  for(const key of dependency?.incoming||[]){
   const target=tasks().find(t=>taskKey(t.ref)===key);
   const b=button(`依赖：#${target.ref.native_id} ${title(target)} · ${taskStatus(target)}`,()=>select(currentAssignment(target)?.id||taskSelection(target.ref)));dependencies.append(b);
  }
  for(const message of dependency?.external||[])dependencies.append(node('p',message));
  if(dependency?.cyclic)dependencies.append(node('p','存在依赖环／自依赖，请核对原任务关系。'));
  if(t?.parent)dependencies.append(node('p',`所属任务：${t.parent.scope} · #${t.parent.native_id}（层级关系）`));
  for(const d of e?.dependencies||[])dependencies.append(node('p',`实际采用版本：#${d.task.native_id} · ${d.commit}`));
  const link=$('collaboration-native');link.hidden=!t?.url;if(t?.url){link.href=t.url;link.textContent=`${t.ref.provider==='scion'?'Scion':t.ref.provider} #${t.ref.native_id} ↗`;link.setAttribute('aria-label',`在 ${t.ref.provider} 查看任务 #${t.ref.native_id}（新窗口）`);}
  renderQuestions(a);
  const actions=$('collaboration-task-controls'),taskMenuOpen=!!taskMenu()?.open,secondary=[];actions.replaceChildren();
  const primary=b=>{b.className='primary';actions.append(b);return b;};
  if(e&&!terminal(e)&&a?.phase!=='archived'){
   if(archiveEnded){
    primary(button('归档原执行',()=>write('control',{action:'stop_task',assignment_id:a.id,expected_revision:view.control.revision}),'collaboration-stop-task'));
    secondary.push(button('核对执行权',()=>write('reconcile',{assignment_id:a.id,expected_revision:e.control_revision}),'collaboration-reconcile'));
   }else if(needsReconcile){
    const checking=busy&&pendingReconcile;
    const b=primary(button(checking?'正在核对…':pendingReconcile?'重试核对':check?.button||'核对执行权',()=>pendingReconcile?retryOperation():write('reconcile',{assignment_id:a.id,expected_revision:e.control_revision}),'collaboration-reconcile'));b.setAttribute('aria-busy',String(checking));
   }else if(continuing){
    const b=primary(button('继续任务',()=>write('continue',{assignment_id:a.id,expected_revision:e.control_revision}),'collaboration-toggle-task'));b.disabled=view.control.paused||view.control.ended;
   }
   if(!paused)secondary.push(button('暂停任务',()=>write('pause',{assignment_id:a.id,expected_revision:e.control_revision}),'collaboration-toggle-task'));
   if(!archiveEnded)secondary.push(button('停止此任务',()=>write('control',{action:'stop_task',assignment_id:a.id,expected_revision:view.control.revision}),'collaboration-stop-task'));
  }else if(canRearrange){
   primary(button('重新安排此任务',async()=>{
    if(!await write('control',{action:'continue_task',task:a.task,expected_revision:view.control.revision}))return;
    if(assignment()?.id!==a.id||view.control.stopped?.some(ref=>sameTask(ref,a.task)))return;
    const current=currentAssignment(t);
    if(current&&current.phase!=='archived')select(current.id);
    else if(!view.control.dispatch_enabled)await startTask(a.task);
    else select(taskSelection(a.task));
   },'collaboration-restart-task'));
  }else if(released&&a?.phase!=='archived'&&!view.control.ended&&t?.state==='open'){
   primary(button('归档原执行',()=>write('control',{action:'stop_task',assignment_id:a.id,expected_revision:view.control.revision}),'collaboration-stop-task'));
  }else if(!e&&a?.phase==='prepared')primary(button('启动执行',()=>write('start',{assignment_id:a.id,expected_revision:view.revision}),'collaboration-start-prepared'));
  else if(!a&&t?.state==='open'&&!view.control.dispatch_enabled){const b=primary(button('开始此任务',()=>startTask(t.ref),'collaboration-start-task'));b.disabled=view.stale||blocked(t).length>0||view.control.paused||view.control.dispatch_paused||view.control.ended||view.assignments.filter(a=>a.phase!=='archived').length>=view.max_parallel_workers;}
  const activity=$('collaboration-detail-activity');activity.replaceChildren();
  const activityButton=button('查看执行活动',event=>openActivity(member,'activity',event.currentTarget||event.target),'collaboration-activity');activityButton.disabled=!state.connected;if(a&&member&&!historical)activity.append(activityButton);
  const unavailable=$('collaboration-activity-unavailable');unavailable.hidden=!a||!!member&&state.connected&&!historical;unavailable.textContent=historical?'已结束的执行无法查看实时活动':!member?(a?.phase==='archived'?'执行者已归档，执行活动不可用':'执行者不在当前成员中，执行活动不可用'):'连接中断，恢复后可查看执行活动';
  const box=$('collaboration-execution-details');
  const detailLabel=a?'执行详情':deviceInfo?'设备详情':'状态详情';
  const detailsButton=button(detailLabel,()=>{
   box.open=!box.open;
   detailsButton.setAttribute('aria-expanded',String(box.open));
  },'collaboration-details-toggle');
  detailsButton.className='text-button';
  detailsButton.setAttribute('aria-controls',box.id);
  detailsButton.setAttribute('aria-expanded',String(box.open));
  box.hidden=!a&&!deviceInfo&&!extraReasons.length;
  if(!box.hidden)actions.append(detailsButton);
  if(secondary.length){
   const menu=node('details',undefined,'collaboration-menu collaboration-task-menu');menu.id='collaboration-task-menu';menu.open=!!taskMenuOpen;
   const summary=node('summary',undefined,'icon-button');summary.id='collaboration-task-menu-summary';summary.title='更多任务操作';summary.setAttribute('aria-label','更多任务操作');summary.append(createMoreIcon(document));
   const body=node('div',undefined,'collaboration-menu-body collaboration-control-menu');body.append(...secondary);menu.append(summary,body);actions.append(menu);
  }
  for(const b of actions.querySelectorAll('button'))if(b!==detailsButton)b.disabled||=busy||detailLoading||historical||!state.connected||!state.catalogConnected;
  $('collaboration-history').replaceChildren(...(p?.history||[]).map(h=>{
   const b=button(`执行 ${h.attempt} · ${h.archived?'已归档':labels[h.phase]||h.phase}${h.commit?' · '+h.commit:''}${h.error?' · '+h.error:''}`,()=>select(h.assignment_id));b.id='collaboration-history-'+h.assignment_id;b.disabled=h.assignment_id===a?.id;return b;
  }));
  const target=$('collaboration-target'),old=target.value;
  const recipients=[];
  if(a?.phase==='prepared'&&!terminal(e)&&e)recipients.push([a.worker.membership_id,`执行者 · ${member?agentName(member):a.worker.agent_id}`]);
  recipients.push([view.scope.lead.membership_id,'负责人']);
  const targetSignature=JSON.stringify([old,recipients]);
  if(target.dataset.signature!==targetSignature){
   target.replaceChildren(...recipients.map(([id,label])=>{const o=node('option',label);o.value=id;return o;}));
   if(recipients.some(([id])=>id===old))target.value=old;
   else if(old){const stale=node('option','原执行已结束，请明确选择接收者');stale.value=old;stale.disabled=true;target.prepend(stale);target.value=old;}
   target.dataset.signature=JSON.stringify([target.value,recipients]);
  }
  if(!draftKey)targetChanged();
  $('collaboration-send').disabled=busy||detailLoading||!state.connected||!t||target.selectedOptions[0]?.disabled;
  $('collaboration-records').hidden=!view.messages?.length;
  $('collaboration-messages').replaceChildren(...(view.messages||[]).map(m=>node('p',`${authorLabel(m.author)} → ${m.target_memberships.map(recipientLabel).join('、')} · #${m.seq} · ${m.read?'已确认读取':'已保存／待读取'}\n${m.text}`)));
  const deliveryState=deliveryOverview(e,p);renderDelivery(e,p,deliveryState);
  const code=p?.assignment_id===a?.id?p?.code:historical&&view.scope.code_policy&&e?{completion:e.code_completion,final_authorization:e.final_authorization,preparation:e.code_preparation,publications:e.publications,reviews:e.code_reviews,observation:e.code_review_observation,merges:e.code_merges,local_settled:e.local_settled}:null;
  $('collaboration-code-records').hidden=!code;
  $('collaboration-code-facts').replaceChildren(...codeReceiptRows(code,finalPolicy).map(([label,value])=>node('p',label+'：'+value)));
  const acceptance=$('collaboration-acceptances');acceptance.replaceChildren();
  for(const record of e?.acceptances||[]){
   const box=node('details');box.id='collaboration-acceptance-'+record.id;const heading=node('summary',`${record.id===deliveryState?.record?.id?'当前有效结论':'历史结论'} · ${acceptanceLabel(record.decision)}`);heading.id=box.id+'-summary';box.append(heading,node('p',record.summary),node('p',`${record.subject?.stage==='author'?'作者版本核验':record.subject?.stage==='merge_result'?'合入结果核验':'技术验收'} · 负责人报告\n评审者：${record.reviewer} · 交付 ${record.delivery_id} · ${new Date(record.created_at).toLocaleString()}`,'muted'));
   if(record.subject)box.append(node('p',`核验对象版本：${record.subject.version.id} · Review #${record.subject.snapshot.review.native_id} · 评审版本 ${record.subject.snapshot.token}`,'muted'));
   for(const check of record.checks||[])box.append(node('p',`${check.description} · ${{passed:'通过',failed:'失败',pending:'待核验'}[check.result]||check.result}\n${check.commit} · ${{author_report:'作者报告',independent_execution:'独立执行',manual:'人工外部记录'}[check.source]||check.source} · ${check.executor}\n${(check.evidence||[]).join('；')}`));
   for(const resolution of record.resolutions||[])box.append(node('p',`原未验项：${resolution.original}\n${{verified:'已验证',out_of_scope:'明确不属本次范围',review_pending:'等待评审'}[resolution.outcome]||resolution.outcome} · ${resolution.reason}\n${(resolution.evidence||[]).join('；')}`));
   acceptance.append(box);
  }
  for(const version of e?.delivery_versions||[])if(version.id!==e.delivery_id){const box=node('details');box.id='collaboration-version-'+version.id;box.append(node('summary','历史交付 · '+version.delivery.commit),node('p',[`分支：${version.delivery.branch}`,`变更：${version.delivery.changes?.join('、')||'见原交付'}`,`作者报告：${version.delivery.verification_refs?.join('；')||'未提供'}`,`原未验项：${version.delivery.unverified?.join('；')||'未列出'}`,`说明：${version.delivery.notes?.join('；')||'未列出'}`].join('\n')));$('collaboration-history').append(box);}
  for(const request of e?.technical_requests||[])acceptance.append(node('p',`${request.kind==='rework'?'返工请求':'补充核验请求'} · ${request.summary} · ${request.reviewer}`));
  if(p?.assignment_id===a?.id&&p?.delivery?.acceptance==='legacy_completed')acceptance.prepend(node('p','历史合同下已完成；没有新增验收记录。'));
  $('collaboration-diagnostics').hidden=!$('collaboration-history').children.length;
  $('collaboration-verification-report').hidden=!e?.delivery&&!acceptance.children.length;
  $('collaboration-dependency-details').hidden=!dependencies.children.length;
  $('collaboration-baseline').textContent=e?.baseline?`基线：${e.baseline}`:'尚无已核实基线';
 }
 function renderDelivery(e,p,overview){
  const d=e?.delivery,facts=$('collaboration-delivery-facts'),report=$('collaboration-delivery');facts.replaceChildren();report.replaceChildren();
  const preview=text=>text.length>180?text.slice(0,180)+'…':text;
  const field=(label,value)=>{const dd=node('dd');dd.append(typeof value==='string'?node('span',value):value);facts.append(node('dt',label),dd);};
  const part=(label,values,host=report)=>{const box=node('div',undefined,'collaboration-report-item');box.append(node('strong',label));for(const value of values)box.append(node('p',value));host.append(box);};
  const version=value=>{const copy=button(value.slice(0,12),async()=>{try{await window.navigator.clipboard.writeText(value);copy.textContent=value.slice(0,12)+' · 已复制';copy.setAttribute('aria-label','完整版本已复制');}catch{copy.textContent=value;copy.title='请手动复制完整版本';}},'collaboration-copy-commit');copy.className='collaboration-copy-version';copy.title=value;copy.setAttribute('aria-label','复制完整交付版本 '+value);return copy;};
  $('collaboration-delivery-section').hidden=!d;
  $('collaboration-delivery-summary').textContent=d?preview(d.notes?.[0]||e?.checkpoint?.progress||`已提交交付，变更 ${d.changes?.length||0} 个文件。`):'';
  for(const id of ['collaboration-delivery-report','collaboration-delivery-facts','collaboration-operation-scope'])$(id).hidden=!d;
  const limits=$('collaboration-limitations'),list=$('collaboration-limitations-list');list.replaceChildren();limits.hidden=!overview?.limitations.length;
  const author=$('collaboration-author-verification');author.replaceChildren();
  if(!d)return;
  field('发布分支',d.branch||'尚未提供');field('交付版本',d.commit?version(d.commit):'尚未提供');
  field('版本存在性',overview.versionVerified?'已核实准确版本':'待核验');
  field('作者验证',d.verification_refs?.length?`已提供 ${d.verification_refs.length} 条报告`:'未提供验证报告');
  field('独立核验',overview.independent);field('技术结论',overview.decision);
  $('collaboration-operation-scope').textContent=view.scope.code_policy?'代码操作按冻结授权推进；合入回执、结果核验与任务完成分别确认；不含部署。':`操作范围：${view.scope.operation_scope.map(value=>value==='publish-task-branch'?'发布任务分支':value).join('、')}；目标分支合入／部署未执行。`;
  part('准确版本',[d.commit||'尚未提供']);part('变更文件',d.changes?.length?d.changes:['未列出']);
  if(d.notes?.length)part('作者说明',d.notes);
  if(e?.checkpoint?.progress)part('最近进展报告',[e.checkpoint.progress]);
  part('技术接收原始标识',[e.accepted_by||'暂无记录']);
  if(d.dependencies?.length)part('交付采用依赖',d.dependencies.map(dep=>`#${dep.task.native_id} · ${dep.commit}`));
  part('未验项与限制',overview.limitations.length?overview.limitations.map(item=>[item.text,item.outcome?`处理结果：${{verified:'已验证',out_of_scope:'明确不属本次范围',review_pending:'等待评审'}[item.outcome]||item.outcome} · ${item.reason||''}`:'尚无处理记录'].join('\n')):['执行者未列出未验项']);
  for(const item of overview.limitations){const label=({verified:'已验证',out_of_scope:'不属本次范围',review_pending:'等待评审'})[item.outcome]||'待核对';list.append(node('li',label+' · '+preview(item.text)));}
  for(const c of d.author_checks||[])part('作者自测（作者报告）',[`${c.description} · ${{passed:'通过',failed:'失败',pending:'待检查'}[c.result]||c.result}${c.required?' · 必需检查':''}`,`准确版本：${c.commit}`,...(c.evidence||[])],author);
  part('验证记录（执行者报告）',d.verification_refs?.length?d.verification_refs:['未提供'],author);
 }
 function render(){
  if(!view)return;
  const refreshButton=$('collaboration-refresh');refreshButton.disabled=sourceRefreshing||busy||!state.connected;refreshButton.setAttribute('aria-busy',String(sourceRefreshing));
  renderSummary();if(!opened||composing)return;
  const focused=document.activeElement,focusID=focused?.id,selectionStart=focused?.selectionStart,selectionEnd=focused?.selectionEnd;
  const details=$('collaboration-detail').dataset.selection===selected?[...$('collaboration-detail').querySelectorAll('details')].filter(d=>d.id).map(d=>[d.id,d.open]):[];
  const scroll=$('collaboration-detail').scrollTop;if(!selected)listScroll=$('collaboration-list').scrollTop;
  $('collaboration-title').textContent=selected?title(task()):'协作';
  $('collaboration-title').title=$('collaboration-title').textContent;
  $('collaboration-freshness').dataset.warning=String(!state.connected||!state.catalogConnected||view.stale||!view.progress?.freshness.complete);
  $('collaboration-freshness').title=`沿原维护周期，每 ${view.refresh_seconds||10} 秒核对；来源与客户端连接分别观察。`;
  $('collaboration-freshness').textContent=(!state.connected||!state.catalogConnected?'连接中断／正在同步 · ':'')+(view.progress?.freshness.error?'任务来源读取失败 · ':view.stale?'来源状态陈旧／等待核对 · ':'')+(!view.progress?.freshness.complete?'范围待同步 · ':'')+`来源更新时间：${view.observed_at&&!view.observed_at.startsWith('0001')?new Date(view.observed_at).toLocaleTimeString():'尚未取得'}`;
  const warning=[!state.connected||!state.catalogConnected?'连接中断／正在同步':'',view.progress?.freshness.error?'任务来源读取失败':view.stale?'来源状态陈旧／等待核对':'',!view.progress?.freshness.complete?'范围待同步':''].filter(Boolean).join(' · ');
  $('collaboration-source-warning').textContent=warning;$('collaboration-source-warning').hidden=!warning;
  $('collaboration-list').hidden=!!selected;$('collaboration-detail').hidden=!selected;$('collaboration-back').hidden=!selected;$('collaboration-overview').hidden=!!selected;
  $('collaboration-info').hidden=!!selected;$('collaboration-controls').hidden=!!selected;
  for(const name of ['tasks','members']){const active=name==='tasks'?tab!=='members':tab==='members',b=$('collaboration-'+name+'-tab');b.setAttribute('aria-selected',String(active));b.tabIndex=active?0:-1;}
  for(const [name,id] of [['tasks','collaboration-list-view'],['topology','collaboration-topology-tab']]){const b=$(id);b.setAttribute('aria-checked',String(taskView===name));b.tabIndex=taskView===name?0:-1;}
  $('collaboration-task-tools').hidden=tab==='members';$('collaboration-filter').value=filter;
  const global=[view.control.ended?'协作已结束':view.control.paused?'协作已暂停':'',view.control.dispatch_paused?'派发已暂停':!view.control.dispatch_enabled?'尚未启用自动派发':'',view.control.pending?'控制结果待确认，等待原执行结清':''].filter(Boolean).join(' · ');
  $('collaboration-global-status').textContent=global;$('collaboration-global-status').hidden=!global;
  $('collaboration-back').title=tab==='members'?'返回成员列表':taskView==='topology'?'返回任务依赖图':'返回任务列表';$('collaboration-back').setAttribute('aria-label',$('collaboration-back').title);
  renderControls();if(selected)renderDetail();else renderList();
  message(error);
  if(operation){$('collaboration-error').hidden=false;const retry=button('核对并重试原操作',()=>retryOperation(),'collaboration-retry');retry.disabled=busy;$('collaboration-error').append(retry);}
  for(const [id,open] of details)if($(id))$(id).open=open;
  $('collaboration-detail').scrollTop=scroll;
  if(focusID&&document.activeElement!==focused){const next=$(focusID);if(next&&!next.disabled){next.focus({preventScroll:true});if(typeof selectionStart==='number'&&next.setSelectionRange&&next.type!=='number')next.setSelectionRange(selectionStart,selectionEnd);}}
 }
 async function refresh({current=()=>true,onFailure,force=false}={}){
  syncEntry();if(!room()?.collaboration||(busy||sourceRefreshing)&&!force)return;
  const k=key(),g=generation;
  try{const v=await call('view',assignment()?{assignment_id:selected}:selected?{task:task()?.ref}:{});if(k!==key()||g!==generation||!current())return;view=v;detailLoading=false;render();}
  catch(e){if(k===key()&&g===generation&&current()){error=`更新延迟：${e.message}`;message(error);onFailure?.(e);}}
 }
 async function refreshSource(){
  if(sourceRefreshing||busy||!state.connected)return;
  const k=key(),g=++generation;let updated=false;sourceRefreshing=true;error='';render();
  try{
   const v=await call('refresh',assignment()?{assignment_id:selected}:selected?{task:task()?.ref}:{});
   if(k===key()&&g===generation){view=v;detailLoading=false;updated=true;}
  }catch(e){if(k===key()&&g===generation)error=`刷新失败：${e.message}`;}
  finally{sourceRefreshing=false;render();if(!updated)void refresh();}
 }
 async function open(){
  syncEntry();
  if(!room()?.collaboration||roomsUI.isDirect())return;
  generation++;opened=true;detailLoading=true;selected='';objectTarget=null;draftKey='';error='';
  const saved=roomViews.get(key());if(saved){({selected,tab,taskView,filter,listScroll,historyOpen,objectTarget=null}=saved);topology.restore(saved.topology);draftKey='';}else{taskView=recall(JSON.stringify(['teamx.collaboration.task-view',state.installationID,state.operator]))==='topology'?'topology':'tasks';}tab=tab==='members'&&saved?'members':'tasks';questionSignature='';
  const savedOperation=recall(pendingKey())?.operation;operation=savedOperation?.payload.room_instance===room().room_instance?savedOperation:null;
  $('collaboration-page').hidden=false;layoutUI.openAuxiliary('collaboration');
  await refresh();if(!view)return;
  if(selected)$('collaboration-detail').scrollTop=detailScroll.get(JSON.stringify([view.room_instance,selected]))||0;
  ($('collaboration-back').hidden?$('collaboration-'+tab+'-tab'):$('collaboration-back')).focus({preventScroll:true});
  runtime.changed('collaboration');runtime.navigationChanged();
 }
 function closeMenus(focus=false){const control=$('collaboration-controls').firstElementChild,task=taskMenu(),menu=task?.open?task:$('collaboration-info').open?$('collaboration-info'):control?.open?control:null;if(!menu)return false;menu.open=false;moreOpen=false;if(focus)menu.querySelector('summary').focus();return true;}
 function select(id){while(closeMenus()){}saveDraft();if(!restoringLink)clearViewLink();objectTarget=null;questionSignature='';if(!selected)listScroll=$('collaboration-list').scrollTop;selected=id;draftKey='';detailLoading=true;generation++;error='';view.messages=[];$('collaboration-target').replaceChildren();render();$('collaboration-detail').scrollTop=detailScroll.get(JSON.stringify([view?.room_instance,id]))||0;void refresh();runtime.navigationChanged();$('collaboration-back').focus({preventScroll:true});}
 function back({restoreExpanded=true}={}){if(closeMenus(true))return;if(objectTarget){objectTarget=null;render();updateViewLink({kind:'assignment',object_id:''});focusObjectOpener();runtime.navigationChanged();return;}if(restoreExpanded&&layoutUI.auxiliaryExpanded){layoutUI.toggleAuxiliaryExpanded();return;}if(selected){const ref=task()?.ref,id=selected;saveDraft();selected='';draftKey='';detailLoading=false;generation++;clearViewLink();render();runtime.navigationChanged();($(tab==='members'?'collaboration-member-'+id:taskView==='topology'?'graph-'+taskDOM(ref)+'-open':taskDOM(ref))||$('collaboration-tasks-tab')).focus({preventScroll:true});}else close();}
 function saveRoomView(){if(!selected)listScroll=$('collaboration-list').scrollTop;if(view)roomViews.set(JSON.stringify([state.installationID,state.operator,state.catalog?.service_epoch,view.room_instance]),{selected,tab,taskView,filter,listScroll,historyOpen,objectTarget,topology:topology.snapshot()});}
 function hide(){while(closeMenus()){}saveRoomView();saveDraft();opened=false;$('collaboration-page').hidden=true;generation++;}
 function close(focus=true){hide();if(!pendingLink)clearViewLink();layoutUI.closeAuxiliary('collaboration');if(focus)($('collaboration-open').hidden?$('room-menu-label'):$('collaboration-open')).focus();}
 function openActivity(member,agentTab='activity',opener=document.activeElement){
  if(!member||!state.connected)return;
  saveDraft();
  const source=key(),expanded=layoutUI.auxiliaryExpanded,openerID=opener?.id;
  const origin=captureReturnView(env,runtime,{opener,valid:()=>source===key()&&!!room()?.collaboration,scroll:['collaboration-list','collaboration-detail']});
  membersUI.openMemberActivity(member,opener,agentTab,{returnTo:{label:'返回协作',current:origin.current,restore(){
   opened=true;$('collaboration-page').hidden=false;layoutUI.openAuxiliary('collaboration');
   if(expanded&&!layoutUI.auxiliaryExpanded)layoutUI.toggleAuxiliaryExpanded();
   render();origin.restore(document.getElementById(openerID)||$('collaboration-back'));
   runtime.navigationChanged();void refresh();
  }}});
 }
 async function retryOperation(){if(!operation)return;return write(operation.action,Object.fromEntries(Object.entries(operation.payload).filter(([k])=>!['caller','service_epoch','room_id','room_instance','operation_id'].includes(k))));}
 async function write(action,payload){
  if(busy)return;
  const menu=taskMenu();if(menu)menu.open=false;
  operation??=recall(pendingKey())?.operation;
  const intent={action,payload:{...auth(),...identity(),...payload,operation_id:randomUUID()}};
  const canonical=v=>v&&typeof v==='object'?(Array.isArray(v)?v.map(canonical):Object.fromEntries(Object.keys(v).sort().map(k=>[k,canonical(v[k])]))):v;
  const saved=operation&&Object.fromEntries(Object.entries(operation.payload).filter(([k])=>!['caller','service_epoch','room_id','room_instance','operation_id'].includes(k)));
  if(operation&&(operation.action!==action||operation.payload.room_instance!==room().room_instance||JSON.stringify(canonical(saved))!==JSON.stringify(canonical(payload)))){error='有一项操作结果待确认，请先核对并重试原操作。';render();return;}
  operation??=intent;remember(pendingKey(),{operation,creation});busy=true;error='操作处理中，等待原执行结清…';render();
  const writeKey=key();let succeeded=false;
  try{await request('/v1/collaboration/'+operation.action,{...operation.payload,service_epoch:state.catalog.service_epoch},undefined,55000);operation=null;remember(pendingKey(),{creation});succeeded=true;if(writeKey===key())error='';}
  catch(e){
   if(['identity','conflict','request','capacity','version_conflict'].includes(e.code)){operation=null;remember(pendingKey(),{creation});if(writeKey===key())error=`操作未接受，请核对当前状态后重试。${e.message}`;}
   else if(writeKey===key())error=`结果待确认，请核对并重试原操作。${e.message}`;
  }
  finally{try{if(writeKey===key()){await runtime.refresh();await refresh({force:true});}}finally{busy=false;if(writeKey===key())render();}}
  if(succeeded&&action==='message'&&writeKey===key()&&
   (payload.assignment_id?payload.assignment_id===selected:sameTask(payload.task,task()?.ref))){
   $('collaboration-records').open=true;
  }
  return succeeded;
 }
 async function startTask(ref){
  const preset=view.presets[0]?.id;
  await write('prepare',{task:ref,preset,expected_revision:view.revision});
  if(operation)return;
  const a=view.assignments.find(a=>sameTask(a.task,ref)&&a.phase==='prepared');if(a){select(a.id);await write('start',{assignment_id:a.id,expected_revision:view.revision});}
 }
 function field(label,id,type='text',value='') {const l=node('label',label);const i=node(type==='select'?'select':'input');i.id=id;i.className='field-control';if(type!=='select')i.type=type;i.value=value;l.append(i);return l;}
 function roles(){
  const team=state.catalog.teams.find(t=>t.id===$('collaboration-team').value);
  for(const id of ['lead','worker']){
   const select=$('collaboration-'+id);select.replaceChildren(...(team?.members||[]).map(m=>{const o=node('option',m.name);o.value=m.id;return o;}));
   select.closest('label').hidden=!team;
  }
  if(team?.members.length>1)$('collaboration-worker').selectedIndex=1;
 }
 let previewFacts=null,previewGeneration=0,repositoryGeneration=0;
 const createAccount=()=>options.accounts.find(a=>a.id===$('collaboration-account')?.value);
 function invalidatePreview(){previewGeneration++;previewFacts=null;$('collaboration-create-submit').disabled=true;$('collaboration-preview-result').replaceChildren();}
 function previewInput(){
  const a=createAccount(),link=$('collaboration-url').value.trim();
  return {platform_id:a.id,platform_version:a.version,...(link?{task_url:link}:{root:{provider:a.provider,instance:a.url,scope:$('collaboration-repo').value.trim(),native_id:$('collaboration-root').value.trim().replace(/^#/, '')}})};
 }
 async function findRepositories(){
  const a=createAccount(),query=$('collaboration-repo').value.trim(),g=++repositoryGeneration,k=key();
  const status=$('collaboration-repository-status'),choices=$('collaboration-repositories');
  status.textContent='正在查找仓库…';choices.replaceChildren();
  try{
   const page=await request('/v1/platform/'+encodeURIComponent(a.provider)+'/repositories',{...auth(),...identity(),platform_id:a.id,platform_version:a.version,target:{mode:'inbox',agent_id:state.members[0]?.agent_id,membership_id:state.members[0]?.membership_id},query},undefined,35000);
   if(g!==repositoryGeneration||k!==key()||createAccount()?.id!==a.id)return;
   for(const repo of page.repositories||[]){const b=button(repo.name,()=>{$('collaboration-repo').value=repo.name;choices.replaceChildren();invalidatePreview();$('collaboration-root').focus();});choices.append(b);}
   status.textContent=page.truncated?'结果尚未完整，请输入更具体的仓库名称。':page.repositories?.length?'选择本次任务所在的仓库。':'没有匹配的仓库，可填写准确的命名空间/名称。';
  }catch(e){if(g===repositoryGeneration&&k===key())status.textContent='无法查找：'+e.message;}
 }
 async function openCreate(){
  if(roomsUI.isDirect())return;
  const k=key();error='';
  if(recall(pendingKey())?.operation){window.alert('有一项协作操作结果待确认，请先回到原协作核对并重试。');return;}
  try{options=await call('options');if(k!==key())return;}catch(e){window.alert(e.message);return;}
  const form=$('collaboration-create-form');form.replaceChildren();previewFacts=null;previewGeneration++;repositoryGeneration++;
  if(!options.accounts.length||options.restricted){form.append(node('p','当前部署没有可用的协作任务来源或编码能力。请先在设置中连接支持的任务来源。'));$('collaboration-create-dialog').showModal();return;}
  const accountField=field('任务来源连接','collaboration-account','select');form.append(accountField);
  for(const a of options.accounts){const o=node('option',[a.name,a.url].filter(Boolean).join(' · '));o.value=a.id;$('collaboration-account').append(o);}
  if(options.workspace&&options.accounts.some(a=>a.id===options.workspace.platform_id))$('collaboration-account').value=options.workspace.platform_id;
  if(options.accounts.length===1){accountField.hidden=true;form.append(node('p','任务来源：'+options.accounts[0].name,'muted'));}
  form.append(field('Epic 或父任务链接','collaboration-url','url'));
  $('collaboration-url').placeholder='粘贴要开始的 Epic 或任务链接';
  const manual=node('details');manual.className='collaboration-create-options';manual.append(node('summary','按仓库和任务编号选择'));
  manual.append(field('仓库','collaboration-repo'),button('查找仓库',()=>void findRepositories(),'collaboration-find-repositories'));
  const repos=node('div');repos.id='collaboration-repositories';repos.className='collaboration-repository-results';manual.append(repos);
  const repoStatus=node('p',undefined,'muted');repoStatus.id='collaboration-repository-status';manual.append(repoStatus,field('Epic 或父任务编号','collaboration-root'));
  form.append(manual);
  if(options.workspace?.platform_id===$('collaboration-account').value)$('collaboration-repo').value=options.workspace.project;
  form.append(button('查看任务范围',()=>void previewCreate(),'collaboration-preview'));
  const previewBox=node('div');previewBox.id='collaboration-preview-result';form.append(previewBox);
  form.append(field('最多同时执行几项任务','collaboration-parallel','number',String(options.default_parallel)));
  $('collaboration-parallel').min='1';$('collaboration-parallel').max=String(options.max_parallel);
  form.append(node('p','负责人将启用本次所选平台工具以检查交付。按任务需要创建执行者，只发布任务分支，不合入目标分支或部署。','muted'));
  const advanced=node('details');advanced.className='collaboration-create-options';advanced.id='collaboration-create-advanced';advanced.append(node('summary','更多设置'));
  for(const [label,id,type,value]of [['协作名称（默认使用任务名称）','name','text',''],['任务分支范围','branches','text','task/*'],['启动方式','mode','select',''],['自定义团队（可选）','team','select',''],['负责人角色','lead','select',''],['工作角色','worker','select','']])advanced.append(field(label,'collaboration-'+id,type,value));
  form.append(advanced);
  const generic=node('option','通用负责人和执行者');generic.value='';$('collaboration-team').append(generic);
  for(const t of state.catalog.teams){const o=node('option',t.name);o.value=t.id;$('collaboration-team').append(o);}roles();$('collaboration-team').addEventListener('change',roles);
  for(const [value,label]of [['dispatch','按依赖自动开始任务'],['single','先执行一项任务']]){const o=node('option',label);o.value=value;$('collaboration-mode').append(o);}
  $('collaboration-mode').addEventListener('change',()=>{if($('collaboration-first-task'))$('collaboration-first-task').closest('label').hidden=$('collaboration-mode').value!=='single';});
  const submit=button('开始协作',()=>void submitCreate(),'collaboration-create-submit');submit.className='primary';submit.disabled=true;form.append(submit);
  for(const id of ['account','repo','root','url'])$('collaboration-'+id).addEventListener('input',invalidatePreview);
  $('collaboration-account').addEventListener('change',()=>{repositoryGeneration++;$('collaboration-repositories').replaceChildren();$('collaboration-repository-status').textContent='';$('collaboration-repo').value='';invalidatePreview();});
  creation=recall(pendingKey())?.creation||null;
  if(creation){previewBox.textContent='上次创建结果待确认，请继续原操作。';form.append(button('核对并继续原创建',()=>void completeCreate(),'collaboration-create-retry'));}
  $('collaboration-create-dialog').showModal();
 }
 async function previewCreate(){
  if(creation)return;
  const input=previewInput(),k=key(),g=++previewGeneration,b=$('collaboration-preview');b.disabled=true;previewFacts=null;$('collaboration-create-submit').disabled=true;
  try{
   const f=await call('preview',input);if(g!==previewGeneration||k!==key())return;previewFacts=f;
   const box=$('collaboration-preview-result'),root=f.tasks.find(t=>sameTask(t.ref,f.root));
   box.replaceChildren(node('h3',root?.title||'本次协作'),node('p',f.root.scope+' · #'+f.root.native_id));
   const leaf=f.tasks.filter(t=>t.kind!=='epic'&&!sameTask(t.ref,f.root)),list=node('ul');
   for(const t of leaf){const deps=blocked(t).map(r=>'#'+(r.target?.native_id||r.unresolved));list.append(node('li',`#${t.ref.native_id} ${t.title}${deps.length?' · 等待 '+deps.join('、'):t.state==='completed'?' · 已完成':' · 待执行'}`));}box.append(list);
   // Only recommend an unambiguous terminal task; multiple terminals require
   // an explicit choice instead of silently selecting the first open task.
   const depended=new Set(leaf.flatMap(t=>(t.relations||[]).filter(r=>r.kind==='blocked_by'&&r.target).map(r=>taskKey(r.target))));
   const terminals=leaf.filter(t=>!depended.has(taskKey(t.ref)));
   for(const [label,id]of [['本次执行任务','first-task'],['最终交付检查任务','integration']]){
    box.append(field(label,'collaboration-'+id,'select'));const select=$('collaboration-'+id);
    if(id==='integration'){const empty=node('option','请选择负责最终集成和验证的任务');empty.value='';select.append(empty);}
    for(const t of leaf){const o=node('option',`#${t.ref.native_id} ${t.title}`);o.value=t.ref.native_id;select.append(o);}
    if(id==='integration'&&terminals.length===1)select.value=terminals[0].ref.native_id;
    if(id==='first-task'){const ready=leaf.find(t=>t.state==='open'&&!blocked(t).length);if(ready)select.value=ready.ref.native_id;select.closest('label').hidden=$('collaboration-mode').value!=='single';}
   }
   const check=()=>{$('collaboration-create-submit').disabled=!$('collaboration-integration').value;};$('collaboration-integration').addEventListener('change',check);check();
   if(!leaf.length)box.append(node('p','此范围没有可执行的子任务，请先在任务来源中准备任务。'));
  }catch(e){if(g===previewGeneration&&k===key())$('collaboration-preview-result').textContent=`无法核对：${e.message}`;}finally{if(k===key())b.disabled=false;}
 }
 async function submitCreate(){
  if(busy||creation||!previewFacts||!$('collaboration-integration').value)return;if(!$('collaboration-parallel').reportValidity())return;
  const account=createAccount(),root=previewFacts.root,source=identity(),team=$('collaboration-team').value;
  creation={mode:$('collaboration-mode').value,source,sourceService:state.info,source_message_id:randomUUID(),create_id:randomUUID(),workspace_id:randomUUID().replaceAll('-',''),prepare_id:randomUUID(),start_id:randomUUID(),
   selection:{source,...(team?{team_id:team,lead_role:$('collaboration-lead').value,worker_roles:[$('collaboration-worker').value]}:{}),name:$('collaboration-name').value.trim(),root,integration:{...root,native_id:$('collaboration-integration').value},platform_id:account.id,platform_version:account.version,max_parallel_workers:Number($('collaboration-parallel').value),branch_scope:$('collaboration-branches').value.split(',').map(s=>s.trim()),operation_scope:['publish-task-branch']},task:{...root,native_id:$('collaboration-first-task').value}};
  remember(pendingKey(),{creation});await completeCreate();
 }
 async function completeCreate(){
  if(busy||!creation)return;busy=true;const c=creation;const box=$('collaboration-preview-result');
  try{
   if(!c.source_seq){const receipt=await runtime.rpc('/v1/send',{text:`发起协作开发：${c.selection.name||c.selection.root.scope}，任务根 #${c.selection.root.native_id}，范围 ${c.selection.branch_scope.join('、')}；${c.mode==='dispatch'?'按依赖自动派发就绪任务':'本次先执行 #'+c.task.native_id}。`,client_message_id:c.source_message_id},c.sourceService);c.source_seq=receipt.seq;remember(pendingKey(),{creation:c});}
   const r=await request('/v1/collaboration/create',{...auth(),create_id:c.create_id,...c.selection,source_seq:c.source_seq},undefined,55000);c.room={room_id:r.room_id,room_instance:r.room_instance};remember(pendingKey(),{creation:c});
   // Reuse Workspace's durable operation; a retry never allocates another clone intent.
   const q=new URLSearchParams({...auth(),...c.room,caller_id:state.operator});q.delete('caller');
   let ws=await request('/v1/workspace?'+q);
   if(ws.workspace_version===1&&!ws.operation){await request('/v1/workspace/apply',{...auth(),...c.room,operation_id:c.workspace_id,expected_version:1,platform_version:c.selection.platform_version,target:{root:'workspaces',repository:{kind:c.selection.root.provider,url:c.selection.root.instance+'/'+c.selection.root.scope},binding:{provider:c.selection.root.provider,url:c.selection.root.instance,project:c.selection.root.scope,platform_id:c.selection.platform_id}}},undefined,55000);}
   ws=await request('/v1/workspace?'+q);
   // A known, accepted Workspace operation is ordinary preparation. Observe
   // that same receipt instead of asking the user to retry normal progress.
   for(let i=0;i<40&&ws.operation?.status==='running';i++){
    box.textContent='正在准备工作区，完成后自动开始协作…';
    await new Promise(resolve=>window.setTimeout(resolve,750));
    if(creation!==c||!$('collaboration-create-dialog').open||room()?.room_instance!==c.source.room_instance)return;
    ws=await request('/v1/workspace?'+q);
   }
   if(ws.operation?.status!=='completed')throw new Error('工作区仍在准备。稍后点击“核对并继续原创建”。');
   const preparedControl=await call('prepare-lead',{operation_id:c.create_id},c.room);
   if(preparedControl.paused||preparedControl.dispatch_paused||preparedControl.ended||preparedControl.pending)throw new Error('协作已有人工暂停、结束或待核对的控制，请使用原协作控制入口处理。');
   let v=await call('view',{},c.room);
   let a;
   if(c.mode==='dispatch'){
    c.dispatch_revision=preparedControl.receipts?.[c.start_id]?.expected_revision??v.control.revision;remember(pendingKey(),{creation:c});
    await call('control',{action:'dispatch',preset:v.presets[0].id,operation_id:c.start_id,expected_revision:c.dispatch_revision},c.room);
   }else{
    a=v.assignments.find(a=>a.prepare_id===c.prepare_id);
    if(!a){v=await call('prepare',{task:c.task,preset:v.presets[0].id,operation_id:c.prepare_id,expected_revision:v.revision},c.room);a=v.assignments.find(a=>a.prepare_id===c.prepare_id);}
    c.start_revision??=v.revision;remember(pendingKey(),{creation:c});
    await call('start',{assignment_id:a.id,operation_id:c.start_id,expected_revision:c.start_revision},c.room);
   }
   creation=null;remember(pendingKey(),{});$('collaboration-create-dialog').close();await runtime.refresh();
   roomsUI.selectRoom(r);await runtime.refresh();busy=false;await open();if(view&&a)select(a.id);
  }catch(e){box.textContent=`结果待确认：${e.message}`;if(!$('collaboration-create-retry'))box.append(button('核对并继续原创建',()=>void completeCreate(),'collaboration-create-retry'));}
  finally{busy=false;render();}
 }
 function focusObjectOpener(){
  const opener=[...$('collaboration-object-view').querySelectorAll('a')].find(a=>a.id===objectOpener);
  const history=opener?.closest?.('details');
  if(history)history.open=true;
  (opener||$('collaboration-back')).focus({preventScroll:true});
  opener?.scrollIntoView?.({block:'nearest'});
 }
 function updateViewLink(target){
  const marker=JSON.stringify([key(),selected,objectTarget]);
  // Let the existing navigation owner create/return its history position first.
  // Updating the parent entry before pushState would reopen an old object on Back.
  runtime.navigationChanged();
  queueMicrotask(()=>{
   if(marker!==JSON.stringify([key(),selected,objectTarget]))return;
   const hash=collaborationLink({installation_id:state.installationID,...identity(),assignment_id:selected,...target});
   if(!hash||!window.location)return;
   handledLink=hash;const url=viewPath()+(window.location.search||'')+hash;
   if(runtime.replaceNavigationURL)runtime.replaceNavigationURL(url,()=>marker===JSON.stringify([key(),selected,objectTarget]));
   else window.history?.replaceState(window.history.state,'',url);
  });
 }
 function clearViewLink(){
  if(window.location?.hash===handledLink){
   const url=viewPath()+(window.location.search||'');
   if(runtime.replaceNavigationURL)runtime.replaceNavigationURL(url,()=>!selected&&!objectTarget);
   else window.history?.replaceState(window.history.state,'',url);
  }
  handledLink='';
 }
 async function restoreLink(){
  const hash=window.location?.hash||'';
  if(!state.catalogConnected||restoringLink)return;
  if(hash.startsWith('#collaboration/')&&hash!==handledLink){
   handledLink=hash;pendingLink=parseCollaborationLink(hash);
   if(!pendingLink){runtime.notice('room-link-error','协作查看链接无效。');return;}
  }
  if(!pendingLink)return;
  const target=pendingLink;
  const fail=text=>{pendingLink=null;runtime.notice('room-link-error',text);};
  if(target.installation_id!==state.installationID){fail('链接属于其他安装实例，无法在这里查看。');return;}
  const linked=state.catalog.rooms.find(r=>r.room_id===target.room_id&&r.room_instance===target.room_instance);
  if(!linked?.collaboration){fail('原协作已不存在、无权访问或暂不可用；不会打开同名新会话。');return;}
  if(room()?.room_id!==target.room_id||room()?.room_instance!==target.room_instance||state.info?.room_instance!==target.room_instance){
   if(!roomsUI.openRoomLink(target))pendingLink=null;
   return;
  }
  pendingLink=null;restoringLink=true;
  try {
   await open();
   if(room()?.room_instance!==target.room_instance||view?.room_instance!==target.room_instance)return;
   if(detailLoading){selected='';objectTarget=null;render();runtime.notice('room-link-error','当前无权读取或无法取得原协作记录，请恢复访问后重试原链接。');return;}
   if(!view.assignments.some(a=>a.id===target.assignment_id)){selected='';objectTarget=null;render();runtime.notice('room-link-error','原执行已不存在或不可用；不会替换为当前执行。');return;}
   select(target.assignment_id);objectTarget=target.kind==='assignment'?null:target;objectOpener='';render();updateViewLink(target);
   if(objectTarget){const heading=$('collaboration-viewer-heading');heading.focus({preventScroll:true});heading.scrollIntoView({block:'nearest'});}
  }finally{restoringLink=false;}
 }
 function mount(){
  closeRelated();
  $('collaboration-open').addEventListener('keydown',event=>{
   if(relatedCount<2||!['ArrowDown','ArrowUp'].includes(event.key))return;
   event.preventDefault();openRelated(event.key==='ArrowUp');
  });
  $('collaboration-links').addEventListener('keydown',event=>{
   const items=[...$('collaboration-links-list').children].filter(b=>!b.disabled),index=items.indexOf(document.activeElement);
   const next={ArrowDown:(index+1)%items.length,ArrowUp:(index+items.length-1)%items.length,Home:0,End:items.length-1}[event.key];
   if(next!==undefined){event.preventDefault();items[next]?.focus();}
  });
  const inRelated=target=>$('collaboration-links').contains(target)||$('collaboration-open').contains(target);
  document.addEventListener('focusin',event=>{if(!$('collaboration-links').hidden&&!inRelated(event.target))closeRelated();});
  document.addEventListener('pointerdown',event=>{if(!inRelated(event.target))closeRelated();});
  document.addEventListener('keydown',event=>{if(event.key==='Escape'&&!event.defaultPrevented&&!$('collaboration-links').hidden){event.preventDefault();closeRelated(true);}});
  window.addEventListener('resize',()=>closeRelated());
  window.addEventListener('hashchange',()=>void restoreLink());
  $('collaboration-list-view').append(createListIcon(document));$('collaboration-topology-tab').append(createTopologyIcon(document));
  $('collaboration-refresh').addEventListener('click',refreshSource);
  $('collaboration-limitations-open').addEventListener('click',()=>{const report=$('collaboration-delivery-report');report.open=true;report.querySelector('summary').focus({preventScroll:true});report.scrollIntoView({block:'nearest'});});
  for(const name of ['tasks','members']){
   const b=$('collaboration-'+name+'-tab');b.addEventListener('click',()=>{tab=name;listScroll=0;render();});
   b.addEventListener('keydown',event=>{if(!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return;event.preventDefault();const next=event.key==='Home'?'tasks':event.key==='End'?'members':name==='tasks'?'members':'tasks';tab=next;listScroll=0;render();$('collaboration-'+next+'-tab').focus();});
  }
  function switchView(name){taskView=name;tab='tasks';listScroll=0;remember(JSON.stringify(['teamx.collaboration.task-view',state.installationID,state.operator]),name);render();}
  for(const [name,id] of [['tasks','collaboration-list-view'],['topology','collaboration-topology-tab']]){
   $(id).addEventListener('click',()=>switchView(name));
   $(id).addEventListener('keydown',event=>{if(!['ArrowLeft','ArrowRight','ArrowUp','ArrowDown','Home','End'].includes(event.key))return;event.preventDefault();switchView(event.key==='Home'?'tasks':event.key==='End'?'topology':name==='tasks'?'topology':'tasks');$(taskView==='tasks'?'collaboration-list-view':'collaboration-topology-tab').focus();});
  }
  $('collaboration-delivery-open').addEventListener('click',()=>{$('collaboration-info').open=true;$('collaboration-info-summary').focus();});
  document.addEventListener('pointerdown',event=>{if(!opened)return;for(const menu of [$('collaboration-info'),$('collaboration-controls').firstElementChild,taskMenu()])if(menu?.open&&!menu.contains(event.target)){menu.open=false;if(menu!==$('collaboration-info'))moreOpen=false;}});
  $('collaboration-expand').addEventListener('click',()=>layoutUI.toggleAuxiliaryExpanded());
  $('collaboration-filter').addEventListener('change',()=>{filter=$('collaboration-filter').value;render();});
  const panel=$('collaboration-page'),dialog=$('collaboration-create-dialog');
  $('collaboration-create-close').addEventListener('click',()=>dialog.close());
  $('collaboration-close').addEventListener('click',()=>close());$('collaboration-back').addEventListener('click',()=>back({restoreExpanded:false}));
  $('collaboration-target').addEventListener('change',targetChanged);$('collaboration-input').addEventListener('input',saveDraft);
  $('collaboration-send').addEventListener('click',async()=>{if(!task()||!$('collaboration-input').value.trim())return;const sentKey=draftKey;const delivered=await write('message',{...(assignment()?{assignment_id:selected}:{task:task().ref}),target_membership:$('collaboration-target').value,text:$('collaboration-input').value});if(delivered&&sentKey===draftKey){$('collaboration-input').value='';saveDraft();}});
  panel.addEventListener('compositionstart',()=>{composing=true;});panel.addEventListener('compositionend',()=>{composing=false;saveDraft();render();});
  panel.addEventListener('keydown',e=>{
   if(e.key!=='Escape'||e.defaultPrevented||e.isComposing||composing)return;
   const picker=e.target.closest?.('select');
   if(picker&&window.CSS?.supports?.('selector(select:open)')&&picker.matches(':open')){e.stopPropagation();return;}
   e.preventDefault();back();
  });
 }
 return {openRelated,closeRelated,get attentionCount(){return attentionCount;},get relatedCount(){return relatedCount;},get relatedOpen(){return !$('collaboration-links').hidden;},restoreLink,mount,syncEntry,connectionChanged,refresh,open,hide,close,back,get isOpen(){return opened;},get navigationID(){return 'collaboration:'+selected+':'+(objectTarget?JSON.stringify(objectTarget):'');}};
}
