import {test} from 'node:test';
import assert from 'node:assert/strict';
import {launch,settle} from './web_app_harness.mjs';
import {fixture} from './web_member_platform_fixture.mjs';
import {createPlatformInteractions} from '../assets/features/platform-interactions.mjs';
import {stageLabel,taskListSummary,codeHandlerLabel,nextLabel,matchesFilter,deliveryOverview,codePolicySummary,codeReceiptRows,taskVisual} from '../assets/features/collaboration-presentation.mjs';
import {createCollaborationOperationCard} from '../assets/features/interaction-cards/collaboration-operation.mjs';

const task={provider:'scion',instance:'https://reviews.invalid',scope:'scope/repo',native_id:'2'};
const progress=(action,owner='external')=>({task_ref:task,assignment_id:'assignment',stage:'awaiting_review',code:{merge_mode:'auto'},next:{action,owner},reasons:[],freshness:{stale:false}});
const operation=(kind='native_approval')=>({operation_id:'op',kind,status:'pending',source_member:{agent_id:'a',membership_id:'member-a'},source_author:{kind:'human',id:'tester'},source_seq:1,created_at:'2026-12-11T01:00:00Z',room_id:'C',room_instance:'collaboration-instance',assignment_id:'assignment',task_ref:task,human_id:'tester',handler:'platform_account',needs_human:true,write_available:false,unavailable:'此操作尚未接通；请使用原业务入口处理。',target:{name:'main'},progress:progress('await_native_approval'),basis:{delivery_id:'original-delivery'},review_request_id:'original-review'});
const text=el=>[el.textContent,...el.children.map(text)].join('\n');

test('code stages and handlers use next facts, without claiming a running Lead from worker runtime',()=>{
 for(const [action,owner,label] of [['await_native_checks','external','等待平台检查'],['await_native_approval','external','等待平台批准'],['authorize_final_merge','operator','等待原用户授权最终合入'],['verify_delivery','lead','等待 lead 评审'],['automatic_merge','service','等待自动合入']]) {
  const p=progress(action,owner);p.runtime_state='running';assert.equal(stageLabel(p),label);assert.match(codeHandlerLabel(p),/自动合入.*处理者/);assert.match(nextLabel(p),/下一步/);
 }
 assert.match(codeHandlerLabel(progress('await_native_approval')),/批准者尚未确定/);
 assert.equal(taskVisual(progress('await_native_checks')).tone,'neutral');
 assert.equal(taskVisual(progress('automatic_merge','service')).tone,'active');
});

test('automatic completion keeps author report and backend facts separate from independent technical review',()=>{
 const p={...progress('none','none'),stage:'completed',delivery:{id:'d',commit:'v',acceptance:'automatic_completed'},code:{merge_mode:'auto',completion:{basis:{kind:'automatic'},result_verified:true}}};
 const e={assignment:{id:'assignment'},delivery_id:'d',delivery:{commit:'v',unverified:[]},acceptances:[]};
 assert.equal(stageLabel(p),'按策略完成');assert.match(deliveryOverview(e,p).decision,/作者自测与后端结果事实核对/);assert.match(deliveryOverview(e,p).independent,/暂无.*独立/);
 assert.match(codeReceiptRows(p.code).map(r=>r.join('：')).join('\n'),/未进行 Lead 独立评审/);
 assert.match(codePolicySummary({version:2,subtask_merge_mode:'auto',bindings:{},epic:{name:'epic'},target:{name:'main'}}).join('\n'),/自动合入.*最终集成固定由 Lead/);
});

test('needs me excludes normal checks and automatic work, and respects the actual coordinating human',()=>{
 const p=progress('await_native_checks');assert.equal(matchesFilter(p,'mine',{operator:'tester'}),false);
 assert.equal(matchesFilter(progress('automatic_merge','service'),'mine',{operator:'tester'}),false);
 const op=operation();assert.equal(matchesFilter(p,'mine',{operator:'tester',operations:[op]}),true);
 assert.equal(matchesFilter(p,'mine',{operator:'another',operations:[op]}),false);
 assert.equal(matchesFilter(p,'mine',{operator:'tester',operations:[{...op,status:'stale',needs_human:false}]}),false);
});

test('operation factory renders actual kind, exact links, expired facts and disabled write controls with no request',async()=>{
 const ui=await launch(fixture()),writes=[];
 const env={document:ui.document,window:{location:{href:'https://teamx.invalid/s/'+'a'.repeat(32)+'/'}},request:(...args)=>writes.push(args)};
 const runtime={state:{installationID:'install'}};
 for(const kind of ['final_authorization','native_approval','operator_reconcile']) {
  const op=operation(kind);op.handler=kind==='native_approval'?'platform_account':kind==='final_authorization'?'original_user':'operator';
  const card=createCollaborationOperationCard({env,runtime},op);
  assert.match(text(card.element),/原业务入口/);
  for(const button of card.element.querySelectorAll('button'))assert.equal(button.disabled,true);
  const review=card.element.querySelectorAll('a').find(a=>a.textContent==='查看 Review 详情');assert.match(review.href,/collaboration-instance\/assignment\/review\/original-review$/);
  if(kind==='final_authorization')assert.match(text(card.element),/最终合入方式：手动确认/);
  if(kind==='final_authorization'){
   card.update({...op,status:'stale',needs_human:false,progress:{...op.progress,stage:'checking_authority'}});
   assert.match(text(card.element),/正在自动核对任务状态/);
   assert.doesNotMatch(text(card.element),/版本或观察已变化|原业务入口/);
   for(const button of card.element.querySelectorAll('button'))assert.equal(button.disabled,true);
   card.update({...op,write_available:true,unavailable:''});
   assert.equal(card.element.querySelectorAll('button')[0].disabled,false);
  }
  if(kind==='native_approval')assert.match(text(card.element),/批准者尚未确定/);
  if(kind==='operator_reconcile'){
   for(const [code,label] of [['task_facts_require_reconciliation','核对执行权'],['merge_check_failed','尚未发出合入请求'],['code_merge_rejected','已被拒绝']]){
    card.update({...op,progress:{...progress('reconcile','operator'),reasons:[{code}]}});
    assert.ok(text(card.element).includes(label));
    assert.doesNotMatch(text(card.element),/原操作结果尚未确认/);
   }
  }
  card.update({data:{...op,status:'stale',needs_human:false}});assert.match(text(card.element),/版本或观察已变化/);card.dispose();
 }
 assert.deepEqual(writes,[]);
});

test('interaction aggregation routes operation kinds independently of startup, preserves cards and fences source ownership',async()=>{
 const ui=await launch(fixture()),hosts=new Map();let operations=[operation()];
 const state={managed:true,operator:'tester',installationID:'install',platformGuidance:[],catalog:{service_epoch:'m'},info:{room_id:'R',room_instance:'source',service_epoch:'r'}};
 const runtime={state,notice(){},supersede(){},observe:async()=>{},$:ui.el};
 const env={document:ui.document,window:ui.window,request:async()=>({interactions:[],collaboration_operations:structuredClone(operations)})};
 const conversationUI={capturePosition(){},restorePosition(){},renderInteractionMessages(entries){for(const e of entries)if(!hosts.has(e.id))hosts.set(e.id,ui.document.createElement('div'));for(const [id]of hosts)if(!entries.some(e=>e.id===id))hosts.delete(id);return hosts;}};
 const cards=createPlatformInteractions({env,runtime,conversationUI,settingsUI:{},roomsUI:{},cardFactories:()=>[]});
 await cards.refreshPlatformInteractions();const first=hosts.get('op').children[0];assert.match(text(first),/#2 查看并处理/);assert.equal(first.className,'collaboration-operation-links');assert.doesNotMatch(text(first),/开始协作|平台批准|批准者|独立技术结论/);
 operations[0].status='stale';await cards.refreshPlatformInteractions();assert.equal(hosts.get('op').children[0],first);assert.equal(first.dataset.status,'stale');
 state.operator='another';await cards.refreshPlatformInteractions();assert.equal(hosts.size,0);
 cards.resetPlatformInteractions();await settle();
});

test('authorization card binds exact source and display, retries original intent after response loss',async()=>{
 const ui=await launch(fixture()),requests=[];let calls=0,reconciled=0;
 const op={...operation('final_authorization'),handler:'original_user',source:{room_id:'C',room_instance:'collaboration-instance'},notice_key:'op',notice_seq:8,write_available:true,unavailable:'',basis:{delivery_id:'d',delivery_digest:'digest',progress:{execution_revision:7}}};
 const env={document:ui.document,window:ui.window,request:async(path,payload)=>{requests.push([path,structuredClone(payload)]);if(++calls===1)throw Error('response lost');return {};}};
 const runtime={state:{operator:'tester',installationID:'install',catalog:{service_epoch:'m'}},refresh:async()=>{}};
 const card=createCollaborationOperationCard({env,runtime,actions:{reconcile:async()=>reconciled++}},op);
 const button=()=>card.element.querySelectorAll('button').find(b=>/授权本次|重试原/.test(b.textContent));
 await button().emit('click');await settle();assert.match(text(card.element),/response lost/);await button().emit('click');await settle();
 assert.equal(requests.length,2);assert.deepEqual(requests[0],requests[1]);
 const [path,payload]=requests[0];assert.equal(path,'/v1/collaboration/operation');assert.equal(payload.action,'authorize_final');assert.equal(payload.room_instance,'collaboration-instance');assert.equal(payload.collaboration.room_instance,'collaboration-instance');assert.equal(payload.notice_seq,8);assert.equal(payload.basis.delivery_digest,'digest');assert.equal(reconciled,1);
 card.update({...op,status:'resolved',write_available:false});assert.equal(card.element.querySelectorAll('button').every(b=>b.disabled),true);card.dispose();
});

test('defer saves display intent and stale authorization requires a refreshed user click',async()=>{
 const ui=await launch(fixture()),requests=[];let generation=1;
 const op={...operation('final_authorization'),handler:'original_user',source:{room_id:'C',room_instance:'collaboration-instance'},notice_key:'op',notice_seq:8,write_available:true,unavailable:''};
 const scope={generation:()=>generation,current:g=>g===generation,observationFailed:()=>false};
 const env={document:ui.document,window:ui.window,request:async(path,payload)=>{requests.push(payload);throw {code:'collaboration_operation_stale',message:'stale display'};}};
 const runtime={state:{operator:'tester',catalog:{service_epoch:'m'}}};let reads=0;
 const card=createCollaborationOperationCard({env,runtime,scope,actions:{reconcile:async()=>reads++}},op);
 card.element.querySelectorAll('button').find(b=>b.textContent==='暂不授权').emit('click');await settle();assert.equal(requests[0].action,'defer');assert.equal(reads,1);
 card.update({...op,status:'stale',write_available:false});assert.equal(card.element.querySelectorAll('button').every(b=>b.disabled),true);
 card.update({...op,deferred:true});assert.match(text(card.element),/继续等待授权/);card.dispose();generation++;
});

test('final authorization joins a verified Lead reminder, or keeps the fallback if that message is absent',async()=>{
 for(const [loaded,reply_to] of [[true,undefined],[true,16],[false,undefined]]){
  const api=fixture(),op={...operation('final_authorization'),source_seq:17,notice_seq:17,companion_seq:19,display_seq:20,basis:{review:{review:{native_id:'45'},head:{id:'c14836fc01234567'}}}};
  const lead={seq:19,author:{kind:'agent',id:'a'},author_membership_id:'member-a',reply_to,text:'@tester 请确认最终合入',created_at:op.created_at};
  const fallback={seq:20,type:'event',author:{kind:'system',id:'collaboration'},event:{event_type:'collaboration_attention_fallback',source_seq:17},text:'@tester 需要你授权',created_at:op.created_at};
  api.hook=path=>path==='/v1/read'?{messages:loaded?[lead,fallback]:[fallback],snapshot_seq:20,cleared_through:0,has_more:false}:path==='/v1/platforms/interactions/list'?{interactions:[],collaboration_operations:[op]}:undefined;
  const ui=await launch(api);await settle();
  const row=id=>ui.el('messages').children.find(n=>n.id==='message-'+id);
  assert.equal(row(20).hidden,loaded);
  const host=row(loaded?19:20).querySelector('.message-interactions');
  assert.equal(host.children.length,1);assert.match(text(host),/PR #45 · c14836fc/);
  if(loaded){
   const ref=row(19).querySelector('.message-reference');
   assert.equal(ref.textContent,'');
   if(reply_to)assert.equal(ref.hidden,true);
  }
 }
});

test('final authorization keeps evidence in linked views and flags incomplete checks above details',async()=>{
 const ui=await launch(fixture());
 const env={document:ui.document,window:ui.window},runtime={state:{operator:'tester',installationID:'install'}};
 const op={...operation('final_authorization'),handler:'original_user',human_id:'owner_private',acceptance_id:'verified',progress:{...progress('authorize_final_merge','operator'),delivery:{acceptance:'accepted',commit:'c12f0a1d12345678'}},author_checks:[{description:'long command',result:'passed',evidence:['full test log']}]};
 const card=createCollaborationOperationCard({env,runtime,timeline:true},op);
 assert.match(text(card.element),/c12f0a1d/);
 assert.doesNotMatch(text(card.element),/owner_private|下一步：|授权范围|long command|full test log/);
 const details=text(card.element.querySelectorAll('details')[0]);
 for(const label of ['独立核验：通过','作者自测：通过','查看变更','查看核验结果'])assert.ok(details.includes(label),label);
 card.update({...op,author_checks:[{result:'failed'},{result:'pending'}],unverified:['设备兼容性']});
 const visible=card.element.children.filter(el=>el.tag!=='details').map(text).join(' ');
 assert.match(visible,/1 项失败，1 项待核对/);
 assert.match(visible,/设备兼容性/);
 card.dispose();
});

test('final task displays target authorization independently of Lead verification',()=>{
 const p=progress('verify_delivery','lead');p.code.merge_mode='lead_review';
 for(const [merge_final,label] of [[true,'自动合入'],[false,'手动确认']]){
  const policy={authorization:{merge_final}};
  assert.ok(codeHandlerLabel(p,policy).includes('最终合入：'+label));
  assert.deepEqual(codeReceiptRows(p.code,policy)[0],['最终合入方式',label]);
 }
});
