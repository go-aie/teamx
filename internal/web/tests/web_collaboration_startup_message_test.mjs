import {test} from 'node:test';
import assert from 'node:assert/strict';
import {launch,settle} from './web_app_harness.mjs';
import {fixture} from './web_member_platform_fixture.mjs';
import {interactionView} from '../assets/features/interaction-view.mjs';

const ref=id=>({provider:'scion',instance:'https://scion.invalid',scope:'org/repo',native_id:id});
const target={room_id:'C',room_instance:'instance-C',name:'协作目标',status:'ready',runtime_status:'ready',service:{room_id:'C',room_instance:'instance-C',service_epoch:'target-runtime'}};
const startup=()=>({schema:2,operation_id:'startup',room_id:'R',room_instance:'instance-R',agent_id:'a',membership_id:'member-a',source_seq:1,source_author:{kind:'human',id:'tester'},created_at:'2026-11-11T01:00:01Z',version:3,status:'completed',message:'请确认本次协作设置。',initial:{source_seq:1,root:ref('1')},selection:{delivery_mode:'code',subtask_merge_mode:'auto',root:ref('1'),integration:ref('2'),target_branch:'main',max_parallel_workers:3},tasks:[],launch:{status:'dispatch_enabled',room:{room_id:target.room_id,room_instance:target.room_instance,status:'ready'},room_link:'#room/C/instance-C'}});

function apiWithStartup({missing=false}={}){
 const api=fixture(),original=api.request.bind(api);api.op=startup();
 api.request=async(path,body,...args)=>{
  if(path==='/v1/rooms'){
   const catalog=await original(path,body,...args);
   const rooms=catalog.rooms.map(room=>({...room,runtime_status:"ready"}));
   return {...catalog,rooms:missing?rooms:[...rooms,structuredClone(target)]};
  }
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

test('completed startup opens the current catalog room without another rooms/open request',async()=>{
 const api=apiWithStartup(),ui=await launch(api);await ui.select('Review');await settle();
 assert.equal(open(ui).disabled,false);await open(ui).emit('click');await settle();
 assert.equal(ui.el('room-name').textContent,target.name);
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'),false);
});

test('a removed startup target gives navigation feedback without opening or recreating a Room',async()=>{
 const api=apiWithStartup({missing:true}),ui=await launch(api);await ui.select('Review');await settle();
 await open(ui).emit('click');await settle();
 assert.match(ui.el('room-link-error').textContent,/不存在或暂不可用/);
 assert.equal(ui.el('room-name').textContent,'Review');
 assert.equal(api.calls.some(c=>c.path==='/v1/rooms/open'||c.path==='/v1/rooms/create'),false);
});
