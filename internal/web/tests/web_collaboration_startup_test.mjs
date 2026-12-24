import {test} from 'node:test';
import assert from 'node:assert/strict';
import {launch,settle} from './web_app_harness.mjs';
import {fixture} from './web_member_platform_fixture.mjs';
import {createCollaborationStartupCard} from '../assets/features/interaction-cards/collaboration-startup.mjs';
import {interactionView} from '../assets/features/interaction-view.mjs';

const ref=id=>({provider:'scion',instance:'https://scion.example',scope:'org/repo',native_id:id});
const operation=()=>({schema:2,operation_id:'launch-one',room_id:'source',room_instance:'instance',agent_id:'agent',membership_id:'member',source_seq:7,source_author:{kind:'human',id:'tester'},created_at:'2026-12-11T01:00:00Z',version:1,status:'waiting',
 initial:{source_seq:7,root:ref('1')},selection:{delivery_mode:'code',subtask_merge_mode:'auto',root:ref('1'),integration:ref('2'),target_branch:'main',max_parallel_workers:3},tasks:[{ref:ref('1'),kind:'epic',title:'Epic'},{ref:ref('2'),kind:'task',title:'Final'}],preflight:{missing:['target_protection_unsupported']}});

async function harness(request,op=operation()){
 const ui=await launch(fixture()),busy=new Set(),errors=new Map(),accepted=[],opened=[];
 let generation=0;
 const scope={generation:()=>generation,current:g=>g===generation,busy:id=>busy.has(id),observationFailed:()=>false,error:id=>errors.get(id),begin:id=>busy.add(id),end:id=>busy.delete(id),clearError:id=>errors.delete(id),setError:(id,e)=>errors.set(id,e)};
 const context={env:{document:ui.document,request},runtime:{state:{catalog:{service_epoch:'manager'}},refresh:async()=>{}},scope,actions:{identity:op=>({room_id:op.room_id,room_instance:op.room_instance,service_epoch:'runtime',caller:{kind:'human',id:'tester'},operation_id:op.operation_id}),accept:receipt=>accepted.push(receipt),reconcile:async()=>{},openCollaboration:r=>opened.push(r)}};
 const card=createCollaborationStartupCard(context,op),element=card.element;
 const settings=element.children.find(n=>n.tag==='details'),controls=element.children.find(n=>n.className==='platform-connect-actions');
 const fields=settings.children.filter(n=>n.tag==='label').map(n=>n.children[0]);
 const [,controlsRow,hint]=settings.children.find(n=>n.className==='startup-parallel').children;
 const [,slider,maximum,parallel]=controlsRow.children;
 fields.push(parallel);parallel.reportValidity=()=>true;
 const mergeOptions=element.children.find(n=>n.tag==='fieldset'),radios=mergeOptions.children.filter(n=>n.tag==='label').map(n=>n.children[0]);
 const choose=async value=>{for(const input of radios)input.checked=input.value===value;await radios.find(input=>input.checked).emit('input');};
 const finalHint=element.children.filter(n=>n.tag==='fieldset')[1].children.at(-1);
 const [recipients,permission,availability,blocker]=element.children.slice(element.children.indexOf(settings)+1);
 return {card,element,settings,fields,slider,maximum,hint,controlsRow,mergeOptions,finalHint,recipients,permission,availability,blocker,radios,choose,start:controls.children[0],cancel:controls.children[1],open:controls.children[2],accepted,opened,errors,leave:()=>generation++};
}

test('startup card shows delivery decisions and submits the original version under human manager identity',async()=>{
 const calls=[];let resolve;
 const h=await harness((path,body)=>{calls.push({path,body});return new Promise(r=>resolve=r);});
 assert.equal(interactionView(operation()).operationType,'collaboration');
 assert.match(h.mergeOptions.children.at(-1).textContent,/自动合入 Epic/);assert.match(h.finalHint.textContent,/由你确认合入 main/);
 assert.match(h.blocker.textContent,/暂不可启动/);
 await h.start.emit('click');await h.start.emit('click');assert.equal(calls.length,1,'double-click must not start twice');
 assert.equal(calls[0].path,'/v1/collaboration/startup-confirm');
 assert.deepEqual(calls[0].body,{room_id:'source',room_instance:'instance',service_epoch:'manager',caller:{kind:'human',id:'tester'},operation_id:'launch-one',version:1,delivery_mode:'code',target_branch:'main',subtask_merge_mode:'auto',merge_final:false,integration:ref('2'),max_parallel_workers:3});
 resolve({...operation(),version:3,status:'completed',launch:{room:{room_id:'result',room_instance:'result-instance'}}});await settle();
 h.card.update(h.accepted[0]);assert.equal(h.start.hidden,true);assert.equal(h.open.hidden,false);await h.open.emit('click');assert.equal(h.opened[0].room_id,'result');
});

test('adjusting delivery scope is an explicit human choice and cannot retain a hidden target',async()=>{
 const calls=[];const h=await harness(async(path,body)=>{calls.push({path,body});throw Error('original operation unavailable');});
 h.fields[0].value='non_code';await h.fields[0].emit('input');assert.equal(h.fields[1].parentElement.hidden,true);assert.equal(h.blocker.textContent,'');
 await h.start.emit('click');await settle();assert.equal(calls[0].body.delivery_mode,'non_code');assert.equal(calls[0].body.target_branch,'');
 assert.match(h.errors.get('launch-one'),/original operation unavailable/);
});

test('timeout keeps the original startup available for reconciliation until a terminal receipt arrives',async()=>{
 const h=await harness(async()=>{throw Object.assign(Error('请求超时，请稍后重试。'),{code:'request_timeout'});});
 await h.start.emit('click');await settle();
 const pending={...operation(),version:2,status:'accepted'};
 h.card.update(pending);
 assert.match(h.element.children.at(-1).textContent,/启动结果待核对/);
 assert.equal(h.start.textContent,'核对并继续原启动');
 h.card.update({...pending,status:'completed',version:3});
 assert.equal(h.errors.size,0);
 assert.equal(h.element.children.at(-1).textContent,'');
});

test('missing integration keeps the startup card pending and opens its actual choice',async()=>{
 let writes=0;const h=await harness(async()=>{writes++;});h.fields[2].value='';
 await h.start.emit('click');await settle();assert.equal(writes,0);assert.equal(h.settings.open,true);
});

test('cancellation and late receipts preserve the original operation without touching the next conversation',async()=>{
 let resolve;const calls=[];const h=await harness((path,body)=>{calls.push({path,body});return new Promise(r=>resolve=r);});
 await h.cancel.emit('click');assert.equal(calls[0].path,'/v1/collaboration/startup-cancel');assert.equal(calls[0].body.operation_id,'launch-one');
 h.leave();resolve({...operation(),status:'cancelled',version:2});await settle();assert.equal(h.accepted.length,0);
});

test('the resolved default is visible outside settings; polling preserves an explicit choice on the same ID',async()=>{
 const calls=[],h=await harness(async(path,body)=>{calls.push(body);throw Error('reply lost');});
 assert.equal(h.settings.open,false);assert.equal(h.mergeOptions.hidden,false);
 assert.equal(h.radios.find(input=>input.value==='auto').checked,true);assert.equal(h.radios.find(input=>input.value==='lead_review').checked,false);
 assert.equal(h.mergeOptions.children[0].textContent,'子任务合入');
 assert.equal(h.mergeOptions.children[1].children[1].textContent,'自动合入');
 await h.choose('lead_review');h.card.update(operation());assert.equal(h.radios.find(input=>input.value==='lead_review').checked,true);
 await h.start.emit('click');await settle();await h.start.emit('click');await settle();
 assert.equal(calls.length,2);assert.deepEqual(calls[0],calls[1]);assert.equal(calls[0].subtask_merge_mode,'lead_review');
 assert.equal(calls[0].operation_id,'launch-one');assert.equal(calls[0].version,1);
});

test('saved auto selection ignores the retired preview gate and still reports an actual server refusal',async()=>{
 const op=operation();op.initial.subtask_merge_mode=op.selection.subtask_merge_mode='auto';
 op.preflight={summary:{subtask_merge_mode:'auto'},missing:['automatic_subtask_merge_unavailable']};
 const h=await harness(async()=>{throw Object.assign(Error('The selected code workflow cannot launch.'),{code:'code_policy_unsupported',codePreflight:op.preflight});},op);
 assert.equal(h.radios.find(input=>input.value==='auto').checked,true);assert.match(h.mergeOptions.children.at(-1).textContent,/自动合入/);
 assert.equal(h.blocker.textContent,'');
 await h.start.emit('click');await settle();assert.match(h.errors.get(op.operation_id),/自动合入暂不可用.*尚未开始协作/);
 await h.choose('lead_review');assert.equal(h.blocker.textContent,'');assert.equal(h.errors.has(op.operation_id),false);
});

test('a changed choice uses the returned preflight reasons instead of the original strict-mode report',async()=>{
 const h=await harness(async()=>{throw Object.assign(Error('workflow unsupported'),{code:'code_policy_unsupported',codePreflight:{missing:['automatic_subtask_merge_unavailable','new_platform_gate']}});});
 await h.choose('auto');await h.start.emit('click');await settle();
 assert.match(h.errors.get('launch-one'),/自动合入暂不可用.*new_platform_gate/);
 assert.doesNotMatch(h.errors.get('launch-one'),/原子保护/);
});

test('legacy cards keep strict semantics and omit the new confirmation field',async()=>{
 const op=operation();op.schema=1;delete op.selection.subtask_merge_mode;
 const calls=[],h=await harness(async(_,body)=>{calls.push(body);return {...op,version:2,status:'accepted'};},op);
 assert.equal(h.radios.find(input=>input.value==='lead_review').checked,true);assert.equal(h.radios.every(input=>input.disabled),true);
 assert.match(h.mergeOptions.children.at(-1).textContent,/旧启动卡片.*评审后合入/);
 await h.start.emit('click');await settle();assert.equal('subtask_merge_mode' in calls[0],false);
 h.card.update(h.accepted[0]);await h.start.emit('click');await settle();assert.equal(calls[1].operation_id,op.operation_id);
 assert.equal('subtask_merge_mode' in calls[1],false);
});

test('accepted mode is frozen across retry and completed summaries still describe the saved choice',async()=>{
 const op=operation();op.status='accepted';op.selection.subtask_merge_mode='auto';
 const calls=[],h=await harness(async(_,body)=>{calls.push(body);return {...op,status:'completed',version:2};},op);
 assert.equal(h.radios.every(input=>input.disabled),true);assert.equal(h.radios.find(input=>input.value==='auto').checked,true);
 await h.start.emit('click');await settle();assert.equal(calls[0].subtask_merge_mode,'auto');assert.equal(calls[0].operation_id,op.operation_id);
 h.card.update(h.accepted[0]);assert.equal(h.radios.find(input=>input.value==='auto').checked,true);assert.equal(h.start.hidden,true);
});

test('full policies keep their mode and show existing final authorization for the accurate target',async()=>{
 const op=operation();op.selection.target_branch='release';
 op.selection.subtask_merge_mode='lead_review';
 op.initial.code_policy=op.selection.code_policy={version:2,subtask_merge_mode:'lead_review',target:{name:'release'},authorization:{merge_final:true}};
 const h=await harness(async()=>{},op);
 assert.equal(h.radios.every(input=>input.disabled),true);assert.equal(h.fields[0].disabled,true);assert.equal(h.fields[1].disabled,true);
 assert.match(h.finalHint.textContent,/合入已授权.*release/);assert.doesNotMatch(h.finalHint.textContent,/由你确认/);
});

test('a preview alone cannot preselect an automatic final grant',async()=>{
 const op=operation();op.preflight.summary={target:{name:'main'},authorization:{merge_final:true}};
 const h=await harness(async()=>{},op);assert.match(h.finalHint.textContent,/由你确认合入 main/);
 h.fields[1].value='release';await h.fields[1].emit('input');assert.match(h.finalHint.textContent,/由你确认合入 release/);
});

for(const mode of ['non_code','task_branch'])test(`${mode} hides merge options and sends no code strategy`,async()=>{
 const calls=[],h=await harness(async(_,body)=>{calls.push(body);throw Error('fixture');});
 await h.choose('auto');h.fields[0].value=mode;await h.fields[0].emit('input');assert.equal(h.mergeOptions.hidden,true);
 await h.start.emit('click');await settle();assert.equal('subtask_merge_mode' in calls[0],false);assert.equal(calls[0].target_branch,'');
});

test('missing saved schema-2 mode cannot silently become the default on confirmation',async()=>{
 const op=operation();delete op.selection.subtask_merge_mode;let writes=0;
 const h=await harness(async()=>{writes++;},op);await h.start.emit('click');await settle();
 assert.equal(writes,0);assert.match(h.element.children.at(-1).textContent,/合入方式不可用/);
});

test('switching a new task branch launch to code defaults to auto',async()=>{
 const op=operation();op.selection.delivery_mode='task_branch';delete op.selection.subtask_merge_mode;
 const h=await harness(async()=>{},op);
 h.fields[0].value='code';await h.fields[0].emit('input');
 assert.equal(h.radios.find(input=>input.value==='auto').checked,true);
});

test('final authorization survives polling and freezes on acceptance independently of subtask review',async()=>{
 const calls=[],op=operation(),h=await harness(async(_,body)=>{calls.push(body);throw Error('fixture');},op);
 const group=h.element.children.filter(n=>n.tag==='fieldset')[1];
 const [manual,automatic]=group.children.filter(n=>n.tag==='label').map(n=>n.children[0]);
 assert.equal(manual.checked,true);
 automatic.checked=true;manual.checked=false;await automatic.emit('input');
 await h.choose('lead_review');h.card.update(op);
 assert.equal(automatic.checked,true);assert.match(h.finalHint.textContent,/启动即授权自动合入.*main/);
 await h.start.emit('click');await settle();
 assert.equal(calls[0].merge_final,true);assert.equal(calls[0].subtask_merge_mode,'lead_review');
 op.version++;op.status='accepted';op.selection.subtask_merge_mode='lead_review';
 op.selection.code_policy={target:{name:'main'},authorization:{merge_final:true}};
 h.card.update(op);
 assert.ok(automatic.disabled&&automatic.checked&&manual.disabled);
 await h.start.emit('click');await settle();assert.equal(calls[1].merge_final,true);
});

test('local Codex is opt-in, keeps one slot and survives polling without leaking into branch delivery',async()=>{
 const op={...operation(),codex_model:'test-model',codex_host:'worker@mac'},calls=[];
 const h=await harness(async(_,body)=>{calls.push(body);throw Error('本机 Codex 预检失败，尚未派发任务。');},op);
 const [mode,,,backend,parallel]=h.fields;
 assert.equal(backend.value,'dsh');
 backend.value='codex';await backend.emit('input');h.card.update(op);
 assert.equal(parallel.value,'1');assert.equal(parallel.disabled,true);
 assert.match(h.permission.textContent,/TeamX 服务机.*worker@mac.*test-model.*不含部署/);
 await h.start.emit('click');await settle();
 assert.equal(calls[0].worker_backend,'codex');assert.equal(calls[0].max_parallel_workers,1);
 assert.match(h.errors.get(op.operation_id),/尚未派发/);
 mode.value='task_branch';await mode.emit('input');
 assert.equal(backend.parentElement.hidden,true);assert.equal(parallel.value,'3');assert.equal(parallel.disabled,false);
 await h.start.emit('click');await settle();assert.equal(calls[1].worker_backend,'dsh');
 h.card.update({...op,version:2,status:'accepted',worker_backend:'codex',launch:{failed_stage:'lead_preparation',effects:{dispatch:'not_started'}},selection:{...op.selection,max_parallel_workers:1}});
 assert.equal(backend.value,'codex');assert.equal(backend.disabled,true);
 assert.match(h.blocker.textContent,/准备 Lead.*尚未派发/);
});

test('remote Codex freezes explicit destinations and Lead review, DSH sends no device list',async()=>{
 const devices=['a','b','c'].map(id=>({id,host:'owner@mac-'+id,model:'test-model',online:true,available:1,max_workers:1}));
 devices[0].choice={model:devices[0].model,effort:'high'};
 const op={...operation(),devices},calls=[];
 const h=await harness(async(_,body)=>{calls.push(body);return op;},op);
 const [,,,backend,parallel]=h.fields;
 const [a,b,c]=h.settings.children.find(n=>n.tag==='fieldset').children.slice(1).map(n=>n.children[0]);
 backend.value='remote';await backend.emit('input');
 const {hint,controlsRow,slider,maximum}=h;
 assert.equal(hint.textContent,'请先选择执行设备');
 assert.ok(!hint.hidden&&controlsRow.hidden);
 await h.start.emit('click');assert.equal(calls.length,0);
 a.checked=true;await a.emit('input');
 assert.ok(hint.hidden&&!controlsRow.hidden&&slider.disabled);
 assert.equal(parallel.value,'1');assert.equal(parallel.disabled,true);
 assert.ok(h.radios.every(input=>input.parentElement.hidden));
 devices[0].online=false;h.card.update(op);assert.equal(h.availability.hidden,false);
 devices[0].online=true;h.card.update(op);assert.equal(h.availability.hidden,true);
 b.checked=true;await b.emit('input');assert.equal(slider.disabled,false);
 assert.equal(parallel.disabled,false);assert.equal(parallel.max,'2');
 assert.equal(maximum.textContent,'2');assert.equal(slider.max,'2');
 slider.value='2';await slider.emit('input');assert.equal(parallel.value,'2');
 devices[2].online=false;h.card.update(op);
 assert.ok(c.disabled);assert.equal(parallel.value,'2');
 assert.match(h.recipients.textContent,/owner@mac-a.*owner@mac-b/);
 assert.match(h.permission.textContent,/源码和任务正文.*协作工具.*仅限本次协作.*不含部署/);
 assert.doesNotMatch(h.permission.textContent,/owner@mac|scion.example|test-model/);
 assert.doesNotMatch(h.recipients.textContent,/owner@mac-c/);
 await h.start.emit('click');await settle();
 assert.deepEqual(calls[0].device_choices,{a:devices[0].choice});
 assert.match(h.recipients.textContent,/推理强度配置 high/);
 assert.equal(calls[0].max_parallel_workers,2);assert.equal(calls[0].worker_backend,'remote');assert.deepEqual(calls[0].devices,['a','b']);
 assert.equal(calls[0].subtask_merge_mode,'lead_review');
 b.checked=false;await b.emit('input');assert.equal(parallel.value,'1');assert.ok(slider.disabled);
 devices[0].choice.effort='medium';h.card.update(op);assert.equal(a.checked,false);assert.ok(!hint.hidden&&controlsRow.hidden);
 backend.value='dsh';await backend.emit('input');
 assert.ok(hint.hidden);assert.equal(maximum.textContent,'31');assert.equal(slider.value,'3');
 await h.start.emit('click');await settle();
 assert.equal(h.recipients.textContent,'');assert.equal(h.permission.textContent,'本次授权不含部署。');
 assert.equal(calls[1].devices,undefined);assert.equal(calls[1].max_parallel_workers,3);
});

test('built-in card names the frozen package and independent repository, with human final authorization',async()=>{
 const op=operation(),calls=[];
 const repo={provider:'fixture',instance:'https://code.example',repository_id:'team/code'};
 const policy={version:3,publication:{version:4,digest:'b'.repeat(64)},bindings:{repository_binding:{repository:repo}},authorization:{merge_final:false}};
 op.initial.code_policy=op.selection.code_policy=policy;
 op.selection.root={provider:'builtin',instance:'space',scope:'set',native_id:'/set'};
 op.tasks[0].ref=op.selection.root;
 op.tasks[1].ref=op.selection.integration={...op.selection.root,native_id:'final'};
 const h=await harness(async(path,body)=>{calls.push({path,body});return {...op,status:'completed',version:2};},op);
 const summary=h.element.children.find(n=>n.tag==='p').textContent;
 assert.match(summary,/共 1 项任务。由「Final」负责最终验证/);
 assert.match(summary,/内置任务.*Epic.*v4.*bbbbbbbbbbbb/);
 assert.match(summary,/https:\/\/code.example\/team\/code/);
 assert.ok(h.settings.children.some(n=>n.textContent==='下载确认版本'));
 assert.ok(h.fields[0].disabled&&h.fields[1].disabled);
 const final=h.element.children.filter(n=>n.tag==='fieldset')[1].children.filter(n=>n.tag==='label').map(n=>n.children[0]);
 assert.equal(final[1].disabled,false);
 final[0].checked=false;final[1].checked=true;
 await h.start.emit('click');
 assert.equal(calls[0].body.merge_final,true);
 assert.equal(calls[0].body.target_branch,'main');
});
