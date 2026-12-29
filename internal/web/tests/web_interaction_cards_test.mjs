import {test} from 'node:test';
import assert from 'node:assert/strict';
import {launch,settle} from './web_app_harness.mjs';
import {fixture} from './web_member_platform_fixture.mjs';
import {createPlatformInteractions} from '../assets/features/platform-interactions.mjs';
import {createLarkCards} from '../assets/features/interaction-cards/lark.mjs';
import {createGitLabInteractionAuthorization} from '../assets/features/gitlab-authorization.mjs';

const operation=(id,kind)=>({operation_id:id,provider:'lark',agent_id:'a',membership_id:'member-a',source_seq:1,
  source_author:{kind:'human',id:'tester'},created_at:'2026-11-28T01:00:00Z',version:1,status:'waiting',target_available:true,
  interaction:{id,kind},application:{status:'pending'},authorization:{status:'pending'},connection:{status:'pending'}});

test('an additional registered card coexists with a platform card, updates in place and releases its own resources',async()=>{
  const ui=await launch(fixture()),hosts=new Map(),created=[],disposed=[],updates=[];
  const native=operation('native','lark_authorization'),extra=operation('extra','test_progress');
  let operations=[native,extra];
  const state={platformGuidance:[{provider:"lark",allowed:true}],managed:true,operator:'tester',installationID:'install',catalog:{service_epoch:'manager'},info:{room_id:'R',room_instance:'one',service_epoch:'runtime'}};
  const runtime={state,notice(){},$:ui.el,supersede(){},observe:async()=>{}};
  const env={document:ui.document,window:ui.window,request:async()=>({interactions:structuredClone(operations)})};
  const conversationUI={capturePosition(){},restorePosition(){},renderInteractionMessages(entries){
    for(const entry of entries)if(!hosts.has(entry.id))hosts.set(entry.id,ui.document.createElement('div'));
    for(const [id] of hosts)if(!entries.some(entry=>entry.id===id))hosts.delete(id);
    return hosts;
  }};
  const extraFactory=op=>{
    const element=ui.document.createElement('section');created.push(element);
    return {element,update(view){element.textContent=view.data.continuation?.state || view.data.status;updates.push(view.id);},dispose(){disposed.push(op.operation_id);element.remove();}};
  };
  const cards=createPlatformInteractions({env,runtime,conversationUI,settingsUI:{},roomsUI:{},cardFactories:context=>[
    ...createLarkCards(context),['lark','connect','test_progress',extraFactory]
  ]});
  await cards.refreshPlatformInteractions();
  const first=hosts.get('extra').children[0],nativeElement=hosts.get('native').children[0];
  assert.equal(created.length,1);assert.equal(first.textContent,'waiting');
  extra.continuation={state:'handled'};await cards.refreshPlatformInteractions();
  assert.equal(hosts.get('extra').children[0],first);assert.equal(first.textContent,'handled');
  assert.equal(hosts.get('native').children[0],nativeElement);
  assert.equal(updates.length,2);
  // Same ID with an unsupported kind must release the old active implementation.
  extra.interaction.kind='unsupported';await cards.refreshPlatformInteractions();
  assert.deepEqual(disposed,['extra']);assert.match(hosts.get('extra').children[0].textContent,/不支持此交互/);
  extra.interaction.kind='test_progress';await cards.refreshPlatformInteractions();assert.equal(created.length,2);
  // Changed operator/Room/Space installation ownership destroys prior editors.
  state.operator='another';state.installationID='new-space-install';state.info={...state.info,room_instance:'two'};
  operations=[];await cards.refreshPlatformInteractions();assert.deepEqual(disposed,['extra','extra']);assert.equal(hosts.size,0);
  operations=[{...extra,source_author:{kind:'human',id:'another'}}];await cards.refreshPlatformInteractions();
  assert.equal(created.length,3);cards.resetPlatformInteractions();assert.deepEqual(disposed,['extra','extra','extra']);
});

test('duplicate registration fails explicitly instead of replacing an existing implementation',()=>{
  const state={platformGuidance:[{provider:"sample",allowed:true}]};
  assert.throws(()=>createPlatformInteractions({env:{},runtime:{state},cardFactories:()=>[
    ['sample','connect','choice',()=>{}],['sample','connect','choice',()=>{}]
  ]}),/duplicate interaction factory/);
});

for(const change of ['version','membership','operator','service'])test(`GitLab explicit authorization context fences a late ${change} change`,async()=>{
  const op={...operation('gitlab','gitlab_authorization'),provider:'gitlab',origin:'https://gitlab.example',room_id:'R',room_instance:'one'};
  let generation=0,resolveRead,writeCount=0,navigated=0,closed=0;
  const errors=[],state={info:{room_id:'R',room_instance:'one',service_epoch:'runtime'}};
  const scope={generation:()=>generation,current:g=>g===generation,busy:()=>false,begin(){},end(){},setError:(_,e)=>errors.push(e)};
  const actions={readOperation:()=>new Promise(resolve=>resolveRead=resolve),identity:()=>({}),rememberAuthorization(){},reconcile:async()=>{}};
  const env={window:{},request:async()=>{writeCount++;return {authorization_url:'https://gitlab.example/oauth/authorize'};}};
  const authorization=createGitLabInteractionAuthorization({env,runtime:{state},scope,actions});
  const pending=authorization.authorize(authorization.context(op),{application_id:'exact-app'},{opener:{},location:{replace(){navigated++;}},close(){closed++;}});
  if(change==='version')op.version++;
  else if(change==='membership')op.membership_id='replacement';
  else if(change==='operator')generation++;
  else state.info={...state.info,service_epoch:'replacement'};
  resolveRead(op);await pending;await settle();
  assert.equal(writeCount,0);assert.equal(navigated,0);assert.equal(closed,1);
  assert.equal(errors.length,change==='version' || change==='membership' ? 1 : 0);
});

test('a late GitLab authorization receipt cannot navigate after leaving its owning scope',async()=>{
  const op={...operation('gitlab','gitlab_authorization'),provider:'gitlab',origin:'https://gitlab.example',room_id:'R',room_instance:'one'};
  let generation=0,resolveWrite,navigated=0,closed=0;
  const state={info:{room_id:'R',room_instance:'one',service_epoch:'runtime'}};
  const scope={generation:()=>generation,current:g=>g===generation,busy:()=>false,begin(){},end(){},setError(){assert.fail('a stale callback updated errors');}};
  const actions={readOperation:async()=>op,identity:()=>({}),rememberAuthorization(){},reconcile:async()=>{}};
  const env={window:{location:{assign(){navigated++;}}},request:()=>new Promise(resolve=>resolveWrite=resolve)};
  const authorization=createGitLabInteractionAuthorization({env,runtime:{state},scope,actions});
  const pending=authorization.authorize(authorization.context(op),{application_id:'exact-app'},{location:{replace(){navigated++;}},close(){closed++;}});
  await settle();assert.equal(typeof resolveWrite,'function');generation++;
  resolveWrite({authorization_url:'https://gitlab.example/oauth/authorize?state=old'});await pending;
  assert.equal(navigated,0);assert.equal(closed,1);
});

test('selected card factories stay lazy and disabled historical operations remain read only with explicit cancellation',async()=>{
 const ui=await launch(fixture()),hosts=new Map(),calls=[],created=[],disposed=[];
 let cancelFails=true;
 const state={managed:true,operator:'tester',installationID:'install',info:{room_id:'R',room_instance:'one',service_epoch:'runtime'}};
 const op={...operation('sample-op','progress'),provider:'sample',name:'Original operation'};
 const runtime={state,notice(){},$:ui.el,supersede(){},observe:async()=>{}};
 const env={document:ui.document,window:ui.window,request:async(path,body)=>{calls.push({path,body});if(path.endsWith('/cancel') && cancelFails)throw Error('receipt unavailable');return path.endsWith('/cancel') ? {...op,status:'cancelled',version:2} : {interactions:[structuredClone(op)]};}};
 const conversationUI={capturePosition(){},restorePosition(){},renderInteractionMessages(entries){for(const entry of entries)if(!hosts.has(entry.id))hosts.set(entry.id,ui.document.createElement('div'));return hosts;}};
 const cards=createPlatformInteractions({env,runtime,conversationUI,settingsUI:{},roomsUI:{},cardFactories:(_,providers)=>{
  if(!providers.some(p=>p.provider==='sample' && p.allowed))return [];
  created.push('factory');return [['sample','connect','progress',()=>{const element=ui.document.createElement('p');return {element,update(){element.textContent='Selected editable card';},dispose(){disposed.push('card');element.remove();}};}]];
 }});
 await cards.refreshPlatformInteractions();assert.equal(created.length,0,'unknown snapshot must not initialize candidates');
 state.platformGuidance=[{provider:'sample',allowed:true}];cards.renderPlatformInteractions();assert.equal(created.length,1);
 assert.equal(hosts.get(op.operation_id).children[0].textContent,'Selected editable card');
 const original=JSON.stringify(op);
 state.platformGuidance=[{provider:'sample',label:'Sample',allowed:false,reason:'Deployment unavailable'}];cards.renderPlatformInteractions();
 assert.equal(disposed.length,1);assert.equal(JSON.stringify(op),original,'projection must not rewrite the saved operation');
 const readonly=hosts.get(op.operation_id).children[0];
 assert.match(readonly.children[1].textContent,/Deployment unavailable.*Original operation/);
 assert.equal(readonly.children.filter(c=>c.tag==='button').length,1,'only cancellation remains');
 assert.equal(calls.some(c=>!c.path.endsWith('/list')),false,'disabling never cancels or submits automatically');
 await readonly.children[2].emit('click');await settle();
 assert.match(readonly.children[3].textContent,/取消结果未确认/);
 cancelFails=false;await readonly.children[2].emit('click');await settle();
 assert.equal(calls.find(c=>c.path.endsWith('/cancel')).body.operation_id,op.operation_id);
 assert.equal(calls.find(c=>c.path.endsWith('/cancel')).body.version,1);
 state.platformGuidance=[];cards.renderPlatformInteractions();
 assert.match(hosts.get(op.operation_id).children[0].textContent,/不支持此交互/,'uncompiled provider gets no business controls');
});

const draft={operation_id:"task-set.export",task_set:"export",agent_id:"a",membership_id:"member-a",
  source_author:{kind:"human",id:"tester"},source_seq:1,created_at:"2026-11-28T01:01:00Z",
  first_version:1,version:1,revision:1,title:"导出计划",count:2};

test("private drafts join paged history once, preserve both messages and respect clearing",async()=>{
  const api=fixture(),original=api.request.bind(api);
  let cleared=0,current=draft;
  const source={seq:1,author:draft.source_author,text:"请拆分",created_at:"2026-11-28T01:00:00Z"};
  const reply={seq:2,author:{kind:"agent",id:"a"},text:"补充说明",created_at:"2026-11-28T01:02:00Z"};
  api.request=async(path,body,...args)=>{
    if(path==="/v1/platforms/interactions/list")return {interactions:[],task_sets:[current]};
    if(path==="/v1/read")return {messages:body.snapshot_seq===1?[source]:body.after?[]:[reply],
      snapshot_seq:body.snapshot_seq||2,cleared_through:cleared,has_more:false};
    return original(path,body,...args);
  };
  const ui=await launch(api);await ui.select("Review");await settle();
  const rows=()=>ui.el("messages").children.filter(n=>n.id?.startsWith("message-")||n.id?.startsWith("platform-interaction-"));
  assert.deepEqual(rows().map(n=>n.id),["message-2"]);
  await ui.el("load-history").emit("click");await settle();
  await ui.reads.interactions();
  assert.deepEqual(rows().map(n=>n.id),["message-1","platform-interaction-task-set.export","message-2"]);
  for(const msg of [source,reply]){
    const row=ui.el("message-"+msg.seq);
    assert.equal(row.hidden,false);
    assert.equal(row.querySelector(".message-text").textContent,msg.text);
  }
  current={...draft,revision:2,version:2,count:3,changed_files:2};
  await ui.reads.interactions();
  assert.deepEqual(rows().map(n=>n.id),["message-1","platform-interaction-task-set.export","message-2"]);
  assert.match(rows()[1].querySelector(".message-interactions").querySelectorAll("p")[0].textContent,/创建时 v1 · 当前 v2 · 3 项任务 · 本版改动 2 个文件/);
  cleared=1;await ui.reads.messages();await ui.reads.interactions();
  assert.deepEqual(rows().map(n=>n.id),["message-2"]);
});

test("draft revisions survive delayed snapshots and disconnects, but never cross owners or revoked access",async()=>{
  const ui=await launch(fixture()),host=ui.document.createElement("div");
  const state={managed:true,operator:"tester",info:{room_id:"R",room_instance:"one"}};
  let read,entries;
  const conversationUI={capturePosition(){},restorePosition(){},renderInteractionMessages(rows){
    entries=rows;return new Map(rows.map(row=>[row.id,host]));
  }};
  const cards=createPlatformInteractions({env:{document:ui.document,request:()=>read()},
    runtime:{state,notice(){}},roomsUI:{canStartSelection:()=>!state.catalog.busy},conversationUI,cardFactories:()=>[]});
  const refresh=cards.refreshPlatformInteractions;
  const snapshot=v=>({interactions:[],task_sets:[v]});
  const summary=()=>host.children[0].querySelectorAll("p")[0].textContent;
  const buttons=()=>host.children[0].querySelectorAll("button");
  read=()=>snapshot({...draft,can_start_code:true});await refresh();
  assert.equal(buttons()[1].textContent,"准备代码协作");
  read=()=>{throw Error("offline");};await refresh();
  assert.equal(buttons()[1].disabled,true);
  let finish;
  read=()=>new Promise(resolve=>finish=resolve);
  const late=refresh();
  read=()=>snapshot({...draft,revision:2,has_results:true});await refresh();
  finish({interactions:[]});await late;
  assert.match(summary(),/手动执行/);
  read=()=>snapshot(draft);await refresh();assert.match(summary(),/手动执行/);
  read=()=>{throw Error("offline");};await refresh();assert.match(summary(),/暂未同步/);
  read=()=>snapshot({...draft,revision:3,archived:true});await refresh();
  assert.match(summary(),/已归档/);assert.doesNotMatch(summary(),/暂未同步/);
  assert.equal(buttons().length,1);
  const room={room_id:"C",room_instance:"bound"};
  read=()=>snapshot({...draft,revision:4,reserved:true,collaboration_room:room});await refresh();
  assert.match(summary(),/进展待核对/);
  state.catalogConnected=true;
  state.catalog={rooms:[{...room,status:"ready",collaboration:{source:state.info,root:{provider:"builtin",scope:draft.task_set}}}]};
  cards.syncTaskRooms();
  assert.deepEqual(Array.from(buttons(),b=>b.textContent),["查看进展","进入协作"]);
  state.catalog.busy=true;cards.syncTaskRooms();
  assert.equal(buttons()[1].disabled,true);
  state.catalog.busy=false;cards.syncTaskRooms();
  assert.equal(buttons()[1].disabled,false);
  state.catalog.rooms[0].room_instance="replacement";
  cards.syncTaskRooms();
  assert.deepEqual(Array.from(buttons(),b=>b.textContent),["查看计划"]);
  for(const [status,pattern] of [["unsaved",/未保存.*副本已保留.*恢复或放弃/],["unknown",/待核对.*副本已保留.*勿重复/],["unchanged",/未变化.*v1/]]){
    read=()=>snapshot({...draft,revision:5,edits:[{source_seq:7,status,version:1}]});
    await refresh();
    assert.equal(entries[1].sourceAttached,true);
    assert.equal(entries[1].sourceSeq,7);
    assert.equal(host.children.length,2);
    assert.match(host.children[1].textContent,pattern);
  }
  read=()=>new Promise(resolve=>finish=resolve);
  const previous=refresh();
  state.operator="another";cards.renderPlatformInteractions();
  assert.equal(host.children.length,0);
  finish(snapshot(draft));await previous;assert.deepEqual(entries,[]);
  read=()=>snapshot({...draft,source_author:{kind:"human",id:"another"}});await refresh();
  assert.equal(host.children.length,1);
  read=()=>{throw Object.assign(Error("denied"),{status:403});};await refresh();
  assert.deepEqual(entries,[]);assert.equal(host.children.length,0);
});

test('a member credential goes only to the answer endpoint and is cleared on hide, submit and cancellation',async()=>{
  const ui=await launch(fixture()),host=ui.document.createElement("div"),sent=[];
  const op={...operation("ask.1",""),kind:"credential",question:"Test Key",purpose:"For testing."};
  const state={managed:true,operator:"tester",info:{room_id:"R",room_instance:"one",service_epoch:"runtime"}};
  const runtime={state,notice(){},supersede(){},observe:async()=>{}};
  const env={document:ui.document,window:ui.window,request:async(path,body)=>{
    if(path==="/v1/platforms/interactions/list")return {interactions:[],asks:[structuredClone(op)]};
    sent.push({path,body});
    throw Error("fixture-only");
  }};
  const conversationUI={capturePosition(){},restorePosition(){},renderInteractionMessages:()=>new Map([[op.operation_id,host]])};
  const cards=createPlatformInteractions({env,runtime,conversationUI,cardFactories:()=>[]});
  await cards.refreshPlatformInteractions();
  const [input]=host.querySelectorAll("input"),[save,cancel]=host.querySelectorAll("button");
  assert.equal(input.type,"password");
  assert.equal(save.disabled,true);
  input.value="fixture-only";
  cards.clearSensitive();
  assert.equal(input.value,"");
  input.value="fixture-only";
  await cards.refreshPlatformInteractions();
  assert.equal(save.disabled,false);
  await save.emit("click");
  await settle();
  assert.equal(input.value,"");
  assert.deepEqual(sent,[{path:"/v1/ask/answer",body:{...state.info,caller:{kind:"human",id:"tester"},operation_id:op.operation_id,secret:"fixture-only"}}]);
  assert.equal(host.querySelectorAll("p").some(p=>p.textContent.includes("fixture-only")),false);
  input.value="another";
  await cancel.emit("click");
  assert.equal(input.value,"");
  assert.equal(sent[1].body.cancel,true);
  assert.equal("secret" in sent[1].body,false);
  // A terminal snapshot can arrive even when the submit response was lost.
  input.value="unsent";
  op.result={status:"configured"};
  await cards.refreshPlatformInteractions();
  assert.equal(input.value,"");
  assert.equal(host.querySelectorAll("input,button").length,0);
  assert.equal(host.querySelectorAll("span")[0].textContent,"Test Key");
  assert.match(host.querySelectorAll("strong")[0].textContent,/已保存/);
  assert.equal(sent.length,2);
});

test('reopened asks show the original questions and distinguish answers, cancellation and uncertainty',async()=>{
  const ui=await launch(fixture()),hosts=new Map();
  const cases=[
    ["confirm","answered",true,"已确认"],
    ["confirm","answered",false,"已拒绝"],
    ["single","answered","每周","已选择「每周」"],
    ["multiple","answered",["采购","新品"],"已选择「采购」、「新品」"],
    ["single","cancelled",undefined,"已取消"],
    ["confirm","expired",undefined,"已过期"],
    ["credential","unknown",undefined,"提交结果未确认"]
  ];
  const asks=cases.map(([kind,status,value],i)=>({...operation("ask."+i,""),kind,question:"问题"+i,result:{status,value}}));
  const state={managed:true,operator:"tester",info:{room_id:"R",room_instance:"one",service_epoch:"runtime"}};
  const env={document:ui.document,request:async()=>({interactions:[],asks})};
  const conversationUI={capturePosition(){},restorePosition(){},renderInteractionMessages(entries){
    for(const entry of entries)hosts.set(entry.id,ui.document.createElement("div"));
    return hosts;
  }};
  const cards=createPlatformInteractions({env,runtime:{state,notice(){}},conversationUI,cardFactories:()=>[]});
  await cards.refreshPlatformInteractions();
  for(const [i,op] of asks.entries()){
    const host=hosts.get(op.operation_id);
    assert.equal(host.querySelectorAll("input,button").length,0);
    assert.equal(host.querySelectorAll("span")[0].textContent,op.question);
    assert.ok(host.querySelectorAll("strong")[0].textContent.includes(cases[i][3]));
  }
});
