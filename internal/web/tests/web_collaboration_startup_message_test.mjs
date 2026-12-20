import {test} from 'node:test';
import assert from 'node:assert/strict';
import {launch,settle} from './web_app_harness.mjs';
import {fixture} from './web_member_platform_fixture.mjs';
import {interactionView} from '../assets/features/interaction-view.mjs';

const ref=id=>({provider:'scion',instance:'https://scion.invalid',scope:'org/repo',native_id:id});
const target={room_id:'C',room_instance:'instance-C',name:'协作目标',status:'ready',runtime_status:'ready',service:{room_id:'C',room_instance:'instance-C',service_epoch:'target-runtime'}};
const startup=()=>({schema:2,operation_id:'startup',room_id:'R',room_instance:'instance-R',agent_id:'a',membership_id:'member-a',source_seq:1,source_author:{kind:'human',id:'tester'},created_at:'2026-11-11T01:00:01Z',version:3,status:'completed',message:'请确认本次协作设置。',initial:{source_seq:1,root:ref('1')},selection:{delivery_mode:'code',subtask_merge_mode:'auto',root:ref('1'),integration:ref('2'),target_branch:'main',max_parallel_workers:3},tasks:[],launch:{status:'dispatch_enabled',room:{room_id:target.room_id,room_instance:target.room_instance,status:'ready'},room_link:'#room/C/instance-C'}});

function apiWithStartup({missing=false}={}){
 const api=fixture(),original=api.request.bind(api);api.op=startup();api.navigation={missing,target:{},busy:false,extraRooms:[]};
 api.request=async(path,body,...args)=>{
  if(path==='/v1/rooms'){
   const catalog=await original(path,body,...args);
   const rooms=catalog.rooms.map(room=>({...room,runtime_status:"ready"}));
   return {...catalog,busy:api.navigation.busy,rooms:api.navigation.missing?rooms:[...rooms,{...structuredClone(target),...api.navigation.target},...structuredClone(api.navigation.extraRooms)]};
  }
  if(path.startsWith('/v1/rooms/open?'))return {status:'running'};
  if(path==='/v1/read')return {messages:[{seq:1,author:{kind:'human',id:'tester'},text:'发起协作',created_at:'2026-11-11T01:00:00Z'}],snapshot_seq:1,cleared_through:0,has_more:false};
  if(path==='/v1/platforms/interactions/list'){
   api.calls.push({path,body:structuredClone(body)});
   return {interactions:[],collaborations:body.room_id==='R'?[structuredClone(api.op)]:[]};
  }
  return original(path,body,...args);
 };
 return api;
}
const row=ui=>ui.document.getElementById('platform-interaction-startup');
const open=ui=>row(ui).querySelector('.message-interactions').children[0].querySelectorAll('button').find(b=>b.textContent==='进入协作');

test('startup guidance shares the card timeline row, survives updates and keeps legacy cards empty',async()=>{
 const api=apiWithStartup(),ui=await launch(api);await ui.select('Review');await settle();
 assert.equal(row(ui).querySelector('.message-text').textContent,api.op.message);
 assert.equal(ui.el('messages').children.filter(n=>n.id==='platform-interaction-startup').length,1);
 const card=row(ui).querySelector('.message-interactions').children[0];
 api.op.version++;await ui.refresh();await settle();
 assert.equal(row(ui).querySelector('.message-interactions').children[0],card);
 assert.equal(api.calls.some(c=>c.path==='/v1/send'),false);
 delete api.op.message;await ui.refresh();await settle();
 assert.equal(row(ui).querySelector('.message-text').textContent,'');
 assert.equal(interactionView(api.op).message,'');
});

test('empty 502 after confirmation recovers the same Room without resubmitting or retaining the transport error',async()=>{
 const api=apiWithStartup({missing:true}),original=api.request;
 api.op={...startup(),version:1,status:'waiting',launch:null};
 let writes=0;
 api.request=async(path,body,...args)=>{
  if(path!=='/v1/collaboration/startup-confirm')return original(path,body,...args);
  writes++;
  api.navigation.missing=false;
  api.op=startup();
  return new Response(null,{status:502}).json();
 };
 const ui=await launch(api);await ui.select('Review');await settle();
 const card=row(ui).querySelector('.message-interactions').children[0];
 for(const input of card.querySelectorAll('input'))input.reportValidity=()=>true;
 await card.querySelectorAll('button').find(b=>b.textContent==='开始协作').emit('click');await settle();
 assert.equal(writes,1);
 assert.equal(open(ui).hidden,false);
 assert.equal(card.children.at(-1).textContent,'');
 await open(ui).emit('click');await settle();
 assert.equal(ui.el('room-name').textContent,target.name);
 assert.equal(writes,1);
});

test('completed startup opens the current catalog room without another rooms/open request',async()=>{
 const api=apiWithStartup(),ui=await launch(api);await ui.select('Review');await settle();
 assert.equal(open(ui).disabled,false);await open(ui).emit('click');await settle();
 assert.equal(ui.el('room-name').textContent,target.name);
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'),false);
});

test('completed startup enters a ready busy Room just like its sidebar entry and preserves the source draft',async()=>{
 const api=apiWithStartup(),ui=await launch(api);await ui.select('Review');await settle();
 await ui.draft('尚未发送的补充');api.navigation.target.busy=true;await ui.refresh();await settle();
 await open(ui).emit('click');await settle();
 assert.deepEqual(JSON.parse(ui.saved.get('teamx.selected-room')),{room_id:target.room_id,room_instance:target.room_instance});
 assert.equal(ui.el('room-link-error').hidden,true);
 api.navigation.target.busy=false;await ui.refresh();await settle();
 assert.equal(ui.el('room-name').textContent,target.name);
 await ui.select('Review');assert.equal(ui.el('message-input').value,'尚未发送的补充');
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'||c.path==='/v1/rooms/create'),false);
});

test('ready startup target remains reachable while another Room open awaits its receipt',async()=>{
 const api=apiWithStartup(),pending={kind:'open',operator:'tester',selectOnComplete:true,payload:{open_id:'pending-open',room_id:'R',room_instance:'instance-R'}};
 const saved=new Map([['teamx.room-management',JSON.stringify(pending)]]),ui=await launch(api,saved);
 await open(ui).emit('click');await settle();
 assert.equal(ui.el('room-name').textContent,target.name);
 assert.equal(ui.el('room-link-error').hidden,true);
 const retained=JSON.parse(saved.get('teamx.room-management'));
 assert.equal(retained.payload.open_id,pending.payload.open_id);
 assert.equal(retained.selectOnComplete,false);
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'||c.path==='/v1/rooms/create'),false);
});

for(const [label,navigation,error] of [
 ['busy lazy Room',{target:{service:null,runtime_status:'closed',busy:true}},/正在处理中/],
 ['busy catalog',{busy:true},/正在处理中/],
 ['deleting Room',{target:{status:'deleting'}},/不存在或暂不可用/],
 ['pending collaboration deletion',{target:{deletion:{operation_id:'delete-target',end_pending:true}}},/不存在或暂不可用/],
])test(`startup navigation still blocks a ${label}`,async()=>{
 const api=apiWithStartup(),ui=await launch(api);await ui.select('Review');await settle();
 Object.assign(api.navigation,navigation);await ui.refresh();await settle();
 await open(ui).emit('click');await settle();
 assert.equal(ui.el('room-name').textContent,'Review');
 assert.match(ui.el('room-link-error').textContent,error);
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'||c.path==='/v1/rooms/create'),false);
});

test('a removed startup target gives navigation feedback without opening or recreating a Room',async()=>{
 const api=apiWithStartup({missing:true}),ui=await launch(api);await ui.select('Review');await settle();
 await open(ui).emit('click');await settle();
 assert.match(ui.el('room-link-error').textContent,/不存在或暂不可用/);
 assert.equal(ui.el('room-name').textContent,'Review');
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'||c.path==='/v1/rooms/create'),false);
});

test('related collaborations disclose only exact source matches, preserve expansion on refresh and close on Escape or outside click',async()=>{
 const api=apiWithStartup(),source={room_id:'R',room_instance:'instance-R'};
 api.navigation.target.collaboration={source,root:ref('88'),control_status:'ended'};
 api.navigation.extraRooms=[
  {...target,room_id:'C2',room_instance:'instance-C2',name:'第二次协作',created_at:'2026-12-13T08:00:00Z',collaboration:{source,root:ref('139'),control_status:'paused'}},
  {...target,room_id:'C3',room_instance:'instance-C3',name:'旧会话的协作',collaboration:{source:{...source,room_instance:'previous-R'}}},
 ];
 const ui=await launch(api);await ui.select('Review');await settle();
 assert.equal(ui.el('collaboration-open').hidden,false);
 assert.equal(ui.el('collaboration-open').title,'协作');
 assert.equal(ui.el('collaboration-links').hidden,true);
 await ui.el('collaboration-open').emit('keydown',{key:'ArrowDown'});
 assert.equal(ui.el('collaboration-open').getAttribute('aria-expanded'),'true');
 assert.equal(ui.document.activeElement,ui.el('collaboration-links-list').children[0]);
 const rows=ui.el('collaboration-links-list').children;
 assert.deepEqual(rows[0].children[0].children.map(n=>n.textContent),['#139 ','第二次协作']);
 assert.equal(ui.el('collaboration-links-title').textContent,'协作房间（2）');
 assert.equal(ui.el('conversation-open-collaboration').getAttribute('aria-label'),'协作（2）');
 assert.equal(rows[0].children[1].textContent,'已暂停');
 assert.equal(rows[1].children[1].textContent,'已结束');
 await ui.el('collaboration-links').emit('keydown',{key:'End'});
 assert.equal(ui.document.activeElement,ui.el('collaboration-links-list').children[1]);
 await ui.refresh();await settle();
 assert.equal(ui.el('collaboration-links').hidden,false);
 await ui.document.emit('keydown',{key:'Escape'});
 assert.equal(ui.el('collaboration-links').hidden,true);
 assert.equal(ui.document.activeElement,ui.el('collaboration-open'));
 await ui.el('collaboration-open').emit('click');
 await ui.document.emit('pointerdown',{target:ui.el('messages')});
 assert.equal(ui.el('collaboration-links').hidden,true);
 delete api.navigation.target.collaboration;api.navigation.extraRooms=[];await ui.refresh();await settle();
 assert.equal(ui.el('collaboration-open').hidden,true);
 assert.equal(ui.el('collaboration-links').hidden,true);
});

test('related collaboration uses the same ready-busy navigation and retains the source draft',async()=>{
 const api=apiWithStartup();api.navigation.target.collaboration={source:{room_id:'R',room_instance:'instance-R'}};
 const ui=await launch(api);await ui.select('Review');await settle();await ui.draft('来源草稿');
 api.navigation.target.busy=true;await ui.refresh();await settle();
 await ui.el('collaboration-open').emit('click');
 await settle();
 assert.deepEqual(JSON.parse(ui.saved.get('teamx.selected-room')),{room_id:target.room_id,room_instance:target.room_instance});
 assert.equal(ui.el('collaboration-links').hidden,true);
 assert.equal(ui.el('collaboration-open').title,'协作');
 assert.equal(ui.el('room-link-error').hidden,true);
 api.navigation.target.busy=false;await ui.select('Review');
 assert.equal(ui.el('message-input').value,'来源草稿');
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'||c.path==='/v1/rooms/create'),false);
});

test('unpinned direct entry respects the busy fence and opens once selectable',async()=>{
 const api=apiWithStartup();
 Object.assign(api.navigation.target,{busy:true,service:null,runtime_status:'closed',collaboration:{source:{room_id:'R',room_instance:'instance-R'}}});
 const ui=await launch(api);await ui.select('Review');await settle();
 await ui.el('room-menu-label').emit('click');
 await ui.el('conversation-pin-collaboration').emit('click');
 assert.equal(ui.el('collaboration-open').hidden,true);
 await ui.el('conversation-open-collaboration').emit('click');
 assert.equal(ui.el('collaboration-links').hidden,true);
 assert.match(ui.el('room-link-error').textContent,/正在处理中/);
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'),false);
 api.navigation.target.busy=false;await ui.refresh();await settle();
 await ui.el('room-menu-label').emit('click');
 await ui.el('conversation-open-collaboration').emit('click');await settle();
 assert.equal(api.calls.filter(c=>c.path==='/v1/rooms/open').length,1);
});

test('picker reads attention only while open and ignores late responses from a previous opening',async()=>{
 const api=apiWithStartup(),source={room_id:'R',room_instance:'instance-R'};
 api.navigation.target.collaboration={source,root:ref('88'),control_status:'dispatch_enabled'};
 api.navigation.extraRooms=[{...target,room_id:'C2',room_instance:'instance-C2',name:'已结束的协作',created_at:'2030-01-01T00:00:00Z',collaboration:{source,root:ref('139'),control_status:'ended'}}];
 const original=api.request,reads=[];
 api.request=async(path,body,...rest)=>{
  if(path==='/v1/collaboration/attention')return new Promise(resolve=>reads.push({body,resolve}));
  return original(path,body,...rest);
 };
 const ui=await launch(api);await ui.select('Review');await settle();
 const trigger=ui.el('collaboration-open'),list=ui.el('collaboration-links-list');
 assert.equal(reads.length,0);
 await trigger.emit('click');await settle();
 assert.equal(reads.length,1);assert.equal(reads[0].body.room_instance,target.room_instance);
 assert.equal(list.children[0].dataset.linkedRoom,target.room_instance);
 await ui.document.emit('keydown',{key:'Escape'});
 await trigger.emit('click');await settle();
 reads[1].resolve({attention:'final_authorization',completed:3,total:4});await settle();
 reads[0].resolve({attention:'answer'});await settle();
 assert.equal(list.children[0].children[1].textContent,'等待你授权');
 await ui.document.emit('keydown',{key:'Escape'});
 await trigger.emit('click');await settle();
 reads[2].resolve({completed:3,total:4});await settle();
 assert.equal(list.children[0].children[1].textContent,'已完成 3/4 项任务');
 api.navigation.extraRooms=[];await ui.refresh();await settle();
 assert.equal(ui.el('collaboration-links').hidden,true);
 assert.equal(trigger.getAttribute('aria-controls'),null);
});
