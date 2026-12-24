import {test} from 'node:test';
import assert from 'node:assert/strict';
import {launch,settle} from './web_app_harness.mjs';
import {installHistory} from './navigation_history.mjs';
import {collaborationNavigationFixture} from './collaboration_navigation_fixture.mjs';

async function setup(width=1440) {
  const api=collaborationNavigationFixture(),observers=[];
  let history;
  const ui=await launch(api,new Map(),{
    MutationObserver:class {constructor(callback){observers.push(callback);}observe(){}},
    beforeStart({window,el}) {
      window.innerWidth=width;history=installHistory(window);
      for(const id of ['activity-dialog','collaboration-page'])for(const property of ['hidden','open']){
        const element=el(id);let value=element[property];
        Object.defineProperty(element,property,{get:()=>value,set(next){if(next===value)return;value=next;queueMicrotask(()=>observers.forEach(callback=>callback()));}});
      }
    },
  });
  ui.el('close-activity').click=()=>void ui.el('close-activity').emit('click');
  const click=async id=>{await ui.el(id).emit('click');await settle();};
  return {...ui,api,history,click,async open(){await click('conversation-open-tasks');}};
}

test('task rows and topology follow the current worker, member rename and reassignment',async()=>{
  const ui=await setup(),a=ui.api.view.assignments[0],p=ui.api.view.progress.tasks[0],member=ui.api.members[1];
  member.agent_id='worker-db52f094'+'0'.repeat(24);a.worker.agent_id=member.agent_id;
  await ui.refresh();await ui.open();
  const control=()=>ui.el('collaboration-list').querySelectorAll('button.collaboration-task-worker')[0]||null;
  const label=()=>control()?.children[1]||null;
  assert.equal(label().textContent,'worker-db52f094');
  assert.equal(control().title,'执行者：'+member.agent_id);
  const memberName=ui.el('members').children[1].querySelector('.member-name');
  assert.equal(memberName.textContent,label().textContent);assert.equal(memberName.title,member.agent_id);
  await ui.click('collaboration-topology-tab');assert.equal(label().textContent,'worker-db52f094');
  member.agent_name='搜索接口助手';await ui.refresh();await ui.reads.details();
  assert.equal(label().textContent,'搜索接口助手','topology refreshes when only the member name changes');
  const next={...a,id:'assignment-next',worker:{agent_id:'worker-8117b4b5'+'0'.repeat(24),membership_id:'member-next'}};
  ui.api.view.assignments.push(next);a.phase='archived';p.assignment_id=next.id;
  await ui.reads.details();assert.equal(label().textContent,'worker-8117b4b5');
  await ui.click('collaboration-list-view');assert.equal(label().textContent,'worker-8117b4b5');
  await ui.click('collaboration-task-2');assert.ok(ui.el('collaboration-execution-meta').textContent.includes(next.worker.agent_id));
  await ui.click('collaboration-back');
  p.stage='completed';await ui.reads.details();assert.equal(label(),null);
  await ui.click('collaboration-topology-tab');assert.equal(label(),null);
  p.stage='executing';p.assignment_id='missing';await ui.reads.details();assert.equal(label(),null,'never guesses a historical worker');
});

test('refresh keeps the original attempt and discards it when the same number belongs to another scope',async()=>{
  const ui=await setup(),v=ui.api.view,a=v.assignments[0],p=v.progress.tasks[0];
  Object.assign(v.tasks[0],{body:'任务正文',design_doc:'设计',acceptance:'准确验收'});
  await ui.open();await ui.click('collaboration-task-2');
  const material=ui.el('collaboration-material');
  const sections=material.children.map(n=>n.firstChild.textContent);
  assert.deepEqual(sections,['任务要求','设计说明','验收标准']);
  const first=material.firstChild;
  a.phase='archived';
  v.assignments.push({...a,id:'replacement',phase:'prepared'});
  p.assignment_id='replacement';p.delivery={commit:'replacement-version'};
  await ui.reads.details();
  assert.equal(material.firstChild,first);
  assert.equal(ui.el('collaboration-worker').hidden,true);
  assert.match(ui.el('collaboration-status').firstChild.textContent,/历史执行/);
  const request=ui.api.calls.filter(c=>c.path==='/v1/collaboration/view').at(-1).body;
  assert.equal(request.assignment_id,a.id);assert.deepEqual(request.task,a.task);
  const foreign={...a.task,scope:'other'};
  v.tasks[0].ref=foreign;p.task_ref=foreign;a.task=foreign;
  await ui.reads.details();
  assert.equal(ui.el('collaboration-detail').hidden,true);
  assert.equal(material.children.length,0);
  assert.match(ui.el('collaboration-error').textContent,/已不可见/);
  assert.equal(ui.api.calls.some(c=>c.path.startsWith('/v1/collaboration/')&&!c.path.endsWith('/view')),false);
});

for(const view of ['collaboration-list-view','collaboration-topology-tab'])test(`worker control opens exact member activity and returns to ${view}`,async()=>{
  const ui=await setup();await ui.open();await ui.click(view);
  const control=()=>ui.el('collaboration-list').querySelectorAll('button.collaboration-task-worker')[0];
  const before=control();assert.equal(before.disabled,false);
  assert.equal(before.children[0].dataset.avatarTone,ui.el('members').children[1].querySelector('.avatar').dataset.avatarTone);
  assert.match(before.getAttribute('aria-label'),/查看 b 的执行活动/);
  await before.emit('click');await settle();
  assert.equal(ui.selectedAgent().agent_id,'b');
  assert.equal(ui.el('close-activity').getAttribute('aria-label'),'返回协作');
  await ui.click('close-activity');assert.equal(ui.el('collaboration-list').hidden,false);
  assert.equal(ui.el(view).getAttribute('aria-checked'),'true');
  ui.api.members[1].membership_id='replacement';await ui.refresh();await ui.reads.details();
  assert.equal(control().disabled,true,'removed membership never opens its replacement');
});

for(const width of [1440,390])for(const exit of ['button','escape','browser'])test(`collaboration member returns to its source via ${exit} at ${width}px`,async()=>{
  const ui=await setup(width);
  // A retained settings view must not become the parent of this visit.
  await ui.el('members').children[1].querySelector('.member-summary').emit('click');
  await ui.click('agent-tab-inbox');
  await ui.open();await ui.click('collaboration-members-tab');await ui.click('collaboration-expand');
  ui.el('collaboration-list').scrollTop=57;ui.el('timeline').scrollTop=31;await ui.draft('未发送的讨论');
  const lead=ui.el('collaboration-lead-activity');lead.focus();await lead.emit('click');await settle();
  assert.equal(ui.selectedAgent().agent_id,'a');assert.equal(ui.el('collaboration-page').hidden,true);
  assert.equal(ui.el('close-activity').getAttribute('aria-label'),'返回协作');
  assert.equal(ui.el('close-activity').dataset.direction,'left');
  await ui.click('agent-tab-profile');await ui.click('agent-tab-policy');
  if(exit==='button')await ui.click('close-activity');
  if(exit==='escape'){await ui.el('activity-dialog').emit('keydown',{key:'Escape'});await settle();}
  if(exit==='browser'){ui.history.back();await settle();}
  assert.equal(ui.el('activity-dialog').open,false);
  assert.equal(ui.el('collaboration-page').hidden,false);
  assert.equal(ui.el('collaboration-members-tab').getAttribute('aria-selected'),'true');
  assert.equal(ui.el('collaboration-list').scrollTop,57);
  assert.equal(ui.el('collaboration-expand').getAttribute('aria-expanded'),'true');
  assert.equal(ui.el('timeline').scrollTop,31);assert.equal(ui.el('message-input').value,'未发送的讨论');
  assert.equal(ui.el('conversation-tasks').getAttribute('aria-expanded'),'true');
  ui.history.back();await settle();assert.equal(ui.el('activity-dialog').open,false,'old settings are not resurrected');
  assert.equal(ui.api.calls.filter(c=>c.path.startsWith('/v1/collaboration/')&&c.path!=='/v1/collaboration/view').length,0);
});

test('worker activity returns to the selected task, draft and dependency view',async()=>{
  const ui=await setup();await ui.open();await ui.click('collaboration-topology-tab');
  const node=ui.el('collaboration-list').querySelectorAll('button').find(el=>el.className==='collaboration-graph-open');
  await node.emit('click');await settle();
  ui.el('collaboration-detail').scrollTop=83;ui.el('collaboration-input').value='留给执行者的草稿';await ui.el('collaboration-input').emit('input');
  await ui.click('collaboration-details-toggle');await ui.click('collaboration-activity');assert.equal(ui.selectedAgent().agent_id,'b');
  await ui.click('close-activity');
  assert.equal(ui.el('collaboration-detail').hidden,false);assert.equal(ui.el('collaboration-detail').scrollTop,83);
  assert.equal(ui.el('collaboration-input').value,'留给执行者的草稿');assert.equal(ui.el('collaboration-title').textContent,'任务搜索接口');
  await ui.click('collaboration-back');assert.equal(ui.el('collaboration-topology-tab').getAttribute('aria-checked'),'true');
});

function renewalFailure(api) {
  const a=api.view.assignments[0],p=api.view.progress.tasks[0];
  const e={assignment:a,phase:'blocked',paused:false,control_revision:1,error:'lease_renewal_requires_reconciliation',renewal_failure:{reason:'outcome_unknown',outcome_unknown:true}};
  api.view.executions=[e];Object.assign(p,{stage:'unknown',runtime_state:'idle',reasons:[{code:'write_outcome_unknown'},{code:'execution_error'}],next:{owner:'operator',action:'reconcile',task_ref:a.task}});
  api.members[1].execution={active:false,paused:true};
  return {e,p};
}

test('renewal recovery is directly actionable and diagnostics expand without writing',async()=>{
  const ui=await setup();renewalFailure(ui.api);await ui.open();await ui.click('collaboration-task-2');
  const actions=ui.el('collaboration-task-controls'),buttons=()=>actions.querySelectorAll('button');
  assert.equal(ui.el('collaboration-reconcile').parentElement,actions);
  assert.equal(ui.el('collaboration-reconcile').className,'primary');
  assert.ok(ui.el('collaboration-status').children[0].children[1].textContent.includes('任务已暂停'));
  assert.match(ui.el('collaboration-reasons').textContent,/续约结果未确认/);
  assert.equal(ui.el('collaboration-next').textContent,'');
  assert.ok(!buttons().some(b=>b.textContent==='暂停任务'));
  assert.equal(ui.el('collaboration-stop-task').parentElement.parentElement.id,'collaboration-task-menu');
  assert.equal(ui.el('collaboration-task-menu-summary').getAttribute('aria-label'),'更多任务操作');
  assert.equal(ui.el('collaboration-execution-details').open,false);
  await ui.click('collaboration-details-toggle');
  assert.equal(ui.el('collaboration-execution-details').open,true);
  assert.match(ui.el('collaboration-evidence').textContent,/lease_renewal_requires_reconciliation/);
  await ui.reads.details();assert.equal(ui.el('collaboration-execution-details').open,true);
  await ui.click('collaboration-details-toggle');assert.equal(ui.el('collaboration-execution-details').open,false);
  ui.el('collaboration-task-menu').open=true;
  await ui.el('collaboration-page').emit('keydown',{key:'Escape'});await settle();
  assert.equal(ui.el('collaboration-task-menu').open,false);assert.equal(ui.el('collaboration-detail').hidden,false);
  assert.equal(ui.api.calls.filter(c=>c.path.startsWith('/v1/collaboration/')&&c.path!=='/v1/collaboration/view').length,0);
});

test('paused review keeps past notices read-only under execution details until a current grant is requested',async()=>{
  const ui=await setup(),{e,p}=renewalFailure(ui.api);
  Object.assign(e,{phase:'paused',paused:true,error:'',renewal_failure:null});
  Object.assign(p,{stage:'awaiting_review',code:{},reasons:[{code:'execution_paused'}],next:{owner:'operator',action:'continue_execution'}});
  const grant={assignment_id:e.assignment.id,task_ref:e.assignment.task,operation_id:'grant',kind:'final_authorization',target:{name:'main'},status:'stale',progress:p};
  ui.api.view.operations=[grant,{...grant,operation_id:'check',kind:'operator_reconcile'}];
  await ui.open();await ui.click('collaboration-task-2');
  const active=ui.el('collaboration-next-actions'),records=ui.el('collaboration-operation-records');
  assert.match(ui.el('collaboration-task-2').getAttribute('aria-label'),/已暂停，待继续.*待评审/);
  assert.equal(active.children.length,0);
  assert.equal(records.children.length,2);
  assert.equal(records.querySelectorAll('button').length,0);
  assert.equal(ui.el('collaboration-execution-details').open,false);
  assert.equal(ui.el('collaboration-toggle-task').textContent,'继续任务');
  Object.assign(e,{phase:'awaiting_review',paused:false});
  Object.assign(p,{stage:'accepted',reasons:[],next:{owner:'operator',action:'authorize_final_merge'}});
  Object.assign(grant,{status:'pending',needs_human:true,write_available:true});
  await ui.reads.details();
  assert.equal(active.children.length,1);
  assert.equal(active.children[0].dataset.kind,'final_authorization');
  assert.equal(records.children.length,1);
});

test('reconciliation shows progress then requires an explicit continue of the original assignment',async()=>{
  const ui=await setup(),{e,p}=renewalFailure(ui.api),oldHook=ui.api.hook;let resolve;
  ui.api.hook=(path,body)=>{
    if(path==='/v1/collaboration/reconcile')return new Promise(done=>{resolve=done;});
    if(path==='/v1/collaboration/continue'){e.paused=false;e.phase='running';p.stage='executing';p.next={owner:'worker',action:'continue_execution'};return {};}
    return oldHook(path,body);
  };
  await ui.open();await ui.click('collaboration-task-2');
  const pending=ui.el('collaboration-reconcile').emit('click');await settle();
  assert.equal(ui.el('collaboration-reconcile').textContent,'正在核对…');
  assert.equal(ui.el('collaboration-reconcile').disabled,true);
  await ui.el('collaboration-reconcile').emit('click');
  assert.equal(ui.api.calls.filter(c=>c.path==='/v1/collaboration/reconcile').length,1);
  Object.assign(ui.api.view,{remote:true,assignment_devices:{[e.assignment.id]:'Mac（已释放名额，继续时需原设备有空位）'}});
  Object.assign(e,{phase:'paused',paused:true,error:'',renewal_failure:null,control_revision:2});
  Object.assign(p,{stage:'unknown',reasons:[{code:'execution_blocked'},{code:'execution_paused'}],next:{owner:'operator',action:'reconcile'}});
  resolve({});await pending;await settle();
  assert.equal(ui.el('collaboration-toggle-task').textContent,'继续任务');
  assert.equal(ui.el('collaboration-toggle-task').parentElement,ui.el('collaboration-task-controls'));
  assert.match(ui.el('collaboration-execution-meta').textContent,/设备 Mac（已释放名额，继续时需原设备有空位）$/);
  assert.match(ui.el('collaboration-status').children[0].children[1].textContent,/执行权已确认/);
  assert.equal(ui.el('collaboration-status').dataset.tone,'neutral');
  assert.equal(ui.api.calls.filter(c=>c.path==='/v1/collaboration/continue').length,0);
  await ui.click('collaboration-toggle-task');
  const calls=ui.api.calls.filter(c=>['/v1/collaboration/reconcile','/v1/collaboration/continue'].includes(c.path));
  assert.deepEqual(calls.map(c=>[c.path,c.body.assignment_id,c.body.expected_revision]),[['/v1/collaboration/reconcile',e.assignment.id,1],['/v1/collaboration/continue',e.assignment.id,2]]);
});

test('lost execution rights lead through original execution archival before rearrangement',async()=>{
  const ui=await setup(),{e,p}=renewalFailure(ui.api),oldHook=ui.api.hook;
  ui.api.hook=(path,body)=>{
    if(path==='/v1/collaboration/reconcile'){Object.assign(e,{phase:'released',paused:true,error:'',renewal_failure:null});Object.assign(p,{stage:'stopped',reasons:[{code:'execution_released'}],next:{owner:'operator',action:'inspect_execution'}});return {};}
    if(path==='/v1/collaboration/control'&&body.action==='stop_task'){e.assignment.phase='archived';ui.api.view.control.stopped=[e.assignment.task];ui.api.view.control.revision++;return {};}
    if(path==='/v1/collaboration/control'&&body.action==='continue_task'){
      delete ui.api.view.control.stopped;
      ui.api.view.worker_wait='Worker 设备离线，等待重新连接';
      ui.api.view.worker_blocker='mac-1 设备离线';
      Object.assign(p,{stage:'waiting_dispatch',assignment_id:'',reasons:[],next:{owner:'none',action:'await_dispatch'}});
      return {};
    }
    return oldHook(path,body);
  };
  await ui.open();await ui.click('collaboration-task-2');await ui.click('collaboration-reconcile');
  assert.equal(ui.el('collaboration-stop-task').textContent,'归档原执行');
  assert.ok(!ui.el('collaboration-task-controls').querySelectorAll('button').some(b=>b.textContent==='继续任务'));
  await ui.click('collaboration-stop-task');assert.equal(ui.el('collaboration-restart-task').textContent,'重新安排此任务');
  await ui.click('collaboration-restart-task');
  assert.equal(ui.el('collaboration-reasons').textContent,'Worker 设备离线，等待重新连接');
  assert.equal(ui.el('collaboration-details-toggle').textContent,'设备详情');
  await ui.click('collaboration-details-toggle');
  assert.match(ui.el('collaboration-execution-meta').textContent,/mac-1 设备离线/);
  assert.ok(!ui.el('collaboration-task-controls').querySelectorAll('button').some(b=>b.textContent==='重新安排此任务'||b.textContent==='归档原执行'));
  assert.deepEqual(ui.api.calls.filter(c=>c.path==='/v1/collaboration/control').map(c=>[c.body.action,c.body.assignment_id,c.body.expected_revision]),[['stop_task',e.assignment.id,1],['continue_task',undefined,2]]);
});

test('a lost reconciliation response retries the exact original operation before offering continue',async()=>{
  const ui=await setup(),{e,p}=renewalFailure(ui.api),oldHook=ui.api.hook;let attempts=0;
  ui.api.hook=(path,body)=>{
    if(path==='/v1/collaboration/reconcile'){
      Object.assign(e,{phase:'paused',paused:true,error:'',renewal_failure:null,control_revision:2});
      Object.assign(p,{stage:'unknown',reasons:[{code:'execution_blocked'},{code:'execution_paused'}]});
      if(++attempts===1)throw Object.assign(new Error('response lost'),{code:'unavailable'});
      return {};
    }
    return oldHook(path,body);
  };
  await ui.open();await ui.click('collaboration-task-2');await ui.click('collaboration-reconcile');
  assert.equal(ui.el('collaboration-reconcile').textContent,'重试核对');
  assert.match(ui.el('collaboration-reasons').textContent,/重试原核对/);
  await ui.click('collaboration-reconcile');
  const calls=ui.api.calls.filter(c=>c.path==='/v1/collaboration/reconcile');
  assert.equal(calls.length,2);assert.deepEqual(calls[0].body,calls[1].body);
  assert.equal(ui.el('collaboration-toggle-task').textContent,'继续任务');
  assert.equal(ui.api.calls.filter(c=>c.path==='/v1/collaboration/continue').length,0);
});

test('a waiting task never gets a recovery action meant for its dependency',async()=>{
  const ui=await setup(),p=ui.api.view.progress.tasks[0],a=ui.api.view.assignments[0];
  ui.api.view.executions=[{assignment:a,phase:'running',control_revision:1}];
  p.stage='waiting_dependencies';p.next={owner:'operator',action:'reconcile',task_ref:{...a.task,native_id:'other'}};
  await ui.open();await ui.click('collaboration-task-2');
  assert.ok(!ui.el('collaboration-task-controls').querySelectorAll('button').some(b=>b.textContent==='核对执行权'));
  assert.match(ui.el('collaboration-next').textContent,/前置任务 #other/);
});

for(const entry of ['conversation-open-details','conversation-open-files','conversation-open-environment','conversation-open-tasks'])test(`manual ${entry} ends the temporary collaboration return`,async()=>{
  const ui=await setup();await ui.open();await ui.click('collaboration-members-tab');await ui.click('collaboration-lead-activity');
  await ui.click(entry);
  assert.notEqual(ui.el('close-activity').getAttribute('aria-label'),'返回协作');
  if(entry!=='conversation-open-tasks'){
    await ui.click('close-activity');assert.equal(ui.el('collaboration-page').hidden,true);
  }
});

for(const change of ['operator','epoch','runtime','collaboration'])test(`a ${change} change invalidates the collaboration return`,async()=>{
  const ui=await setup();await ui.open();await ui.click('collaboration-members-tab');await ui.click('collaboration-lead-activity');
  if(change==='epoch')ui.api.epoch='new-manager';
  else if(change==='runtime')ui.api.runtimeEpoch='new-runtime';
  else if(change==='collaboration')ui.api.collaboration=undefined;
  else {const request=ui.api.request;ui.api.request=async(path,...args)=>{const data=await request(path,...args);if(path==='/v1/rooms')data.operator='another-user';return data;};}
  await ui.refresh();await settle();await ui.click('close-activity');
  assert.equal(ui.el('collaboration-page').hidden,true);
});

test('ended code lease offers explicit archive without reclaim, takeover stays read-only',async()=>{
 for(const ended of [true,false]){
  const ui=await setup(),{e,p}=renewalFailure(ui.api);
  Object.assign(e,{error:'code_authority_requires_reconciliation',local_settled:true,paused:true,renewal_failure:{reason:'ownership_lost'}});
  Object.assign(p,{code:{},stage:'needs_check',reasons:[{code:ended?'execution_authority_ended':'execution_authority_lost'},{code:ended?'saved_review_unchanged':'saved_review_changed'}]});
  await ui.open();await ui.click('collaboration-task-2');
  assert.match(ui.el('collaboration-reasons').textContent,ended?/原 Review 和交付版本一致/:/版本或状态已变化/);
  const actions=ui.el('collaboration-task-controls');
  assert.equal(ui.el(ended?'collaboration-stop-task':'collaboration-reconcile').parentElement,actions);
  assert.equal(ui.el('collaboration-stop-task').textContent,ended?'归档原执行':'停止此任务');
  assert.ok(!actions.querySelectorAll('button').some(b=>b.textContent==='继续任务'));
  assert.equal(ui.api.calls.filter(c=>c.path==='/v1/collaboration/control').length,0);
 }
});

import {relatedRooms, taskDirectory, observeRelated, relatedStatus} from '../assets/features/collaboration-related.mjs';
import {executionGraph} from '../assets/features/task-sets.mjs';

test('conversation directory joins only exact bindings, keeps repeated roots and discards late attention',async()=>{
  const source={room_id:'source',room_instance:'now'};
  const root={provider:'scion',instance:'host',scope:'repo',native_id:'1'};
  const room=(room_instance,control_status='dispatch_enabled')=>({room_id:'run',room_instance,name:'same',status:'ready',collaboration:{source,root,control_status}});
  const ended=room('end','ended'),current=room('1'),other=room('2'),previous=room('old');
  previous.collaboration.source={...source,room_instance:'previous'};
  const rooms=relatedRooms(source,[ended,current,previous,other]);
  assert.deepEqual(rooms,[current,other,ended]);
  const item={title:'same',collaboration_room:{room_id:'run',room_instance:'1'}};
  const missing={...item,collaboration_room:{room_id:'other',room_instance:'2'}};
  assert.deepEqual(taskDirectory([item,missing],rooms),[{item,room:current},{item:missing,room:undefined},{room:other},{room:ended}]);
  const link={link_id:"saved",root};
  assert.deepEqual(taskDirectory([],rooms,[link],{saved:[ended,previous,current]}),
    [{link},{room:current,parent:"saved"},{room:ended,parent:"saved"},{room:other}]);
  assert.deepEqual(taskDirectory([],rooms,[],{saved:[ended,current]}),rooms.map(room=>({room})));
  let trigger,resolve;
  const calls=[],observed=[];
  class IntersectionObserver{
    constructor(fn){trigger=fn;}
    observe(row){observed.push(row);}
    disconnect(){}
    unobserve(){}
  }
  const rows=rooms.map(room=>({room,row:{dataset:{}},display(text){this.text=text;}}));
  const stop=observeRelated({window:{IntersectionObserver},state:{info:source,catalogConnected:true,catalog:{service_epoch:'epoch'}},rows,
    request:(path,q)=>new Promise(done=>{calls.push([path,q.room_instance]);resolve=done;})});
  assert.deepEqual(observed,rows.slice(0,2).map(r=>r.row));
  assert.equal(calls.length,0);
  trigger([{target:rows[1].row,isIntersecting:true}]);
  assert.deepEqual(calls,[['/v1/collaboration/attention','2']]);
  stop();resolve({attention:'answer'});await Promise.resolve();
  assert.equal(rows[1].text,'派发已开启');
  assert.equal(relatedStatus('dispatch_enabled',{total:2,attention:'answer'}).text,'待你答复');
  assert.equal(relatedStatus('dispatch_enabled',{total:2}).text,'已完成 0/2 项任务');
  const final={total:2,completed:2,integration:{stage:'executing'}};
  assert.equal(relatedStatus('dispatch_enabled',final).text,'任务 2/2 · 正在集成验证');
  assert.equal(relatedStatus('dispatch_enabled',{...final,attention:'final_authorization'}).text,'任务 2/2 · 等待你授权');
  const ref={...root,native_id:'2'},foreign={...ref,scope:'elsewhere'};
  const data=executionGraph({root,tasks:[{ref:foreign,title:'foreign'}],progress:[{task_ref:ref},{task_ref:foreign}]},
    {tasks:[{id:'2',title:'local'}]});
  assert.deepEqual(data.tasks.map(t=>t.title),['local','foreign']);
});
