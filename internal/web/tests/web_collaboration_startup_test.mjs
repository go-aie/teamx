import {test} from 'node:test';
import assert from 'node:assert/strict';
import {launch,settle} from './web_app_harness.mjs';
import {fixture} from './web_member_platform_fixture.mjs';
import {createCollaborationStartupCard} from '../assets/features/interaction-cards/collaboration-startup.mjs';
import {interactionView} from '../assets/features/interaction-view.mjs';

const ref=id=>({provider:'scion',instance:'https://scion.example',scope:'org/repo',native_id:id});
const operation=()=>({schema:1,operation_id:'launch-one',room_id:'source',room_instance:'instance',agent_id:'agent',membership_id:'member',source_seq:7,source_author:{kind:'human',id:'tester'},created_at:'2026-12-11T01:00:00Z',version:1,status:'waiting',
 initial:{source_seq:7,root:ref('1')},selection:{delivery_mode:'code',root:ref('1'),integration:ref('2'),target_branch:'main',max_parallel_workers:3},tasks:[{ref:ref('1'),kind:'epic',title:'Epic'},{ref:ref('2'),kind:'task',title:'Final'}],preflight:{missing:['target_protection_unsupported']}});

async function harness(request){
 const ui=await launch(fixture()),busy=new Set(),errors=new Map(),accepted=[],opened=[];
 let generation=0;
 const scope={generation:()=>generation,current:g=>g===generation,busy:id=>busy.has(id),observationFailed:()=>false,error:id=>errors.get(id),begin:id=>busy.add(id),end:id=>busy.delete(id),setError:(id,e)=>errors.set(id,e)};
 const context={env:{document:ui.document,request},runtime:{state:{catalog:{service_epoch:'manager'}},refresh:async()=>{}},scope,actions:{identity:op=>({room_id:op.room_id,room_instance:op.room_instance,service_epoch:'runtime',caller:{kind:'human',id:'tester'},operation_id:op.operation_id}),accept:receipt=>accepted.push(receipt),reconcile:async()=>{},openCollaboration:r=>opened.push(r)}};
 const card=createCollaborationStartupCard(context,operation()),element=card.element;
 const settings=element.children.find(n=>n.tag==='details'),controls=element.children.find(n=>n.className==='platform-connect-actions');
 const fields=settings.children.filter(n=>n.tag==='label').map(n=>n.children[0]);fields[3].reportValidity=()=>true;
 return {card,element,settings,fields,start:controls.children[0],cancel:controls.children[1],open:controls.children[2],accepted,opened,errors,leave:()=>generation++};
}

test('startup card shows delivery decisions and submits the original version under human manager identity',async()=>{
 const calls=[];let resolve;
 const h=await harness((path,body)=>{calls.push({path,body});return new Promise(r=>resolve=r);});
 assert.equal(interactionView(operation()).operationType,'collaboration');
 assert.match(h.element.children[2].textContent,/Review.*专属 Epic/);assert.match(h.element.children[3].textContent,/main.*由你确认/);
 assert.match(h.element.children[5].textContent,/暂不可启动/);
 await h.start.emit('click');await h.start.emit('click');assert.equal(calls.length,1,'double-click must not start twice');
 assert.equal(calls[0].path,'/v1/collaboration/startup-confirm');
 assert.deepEqual(calls[0].body,{room_id:'source',room_instance:'instance',service_epoch:'manager',caller:{kind:'human',id:'tester'},operation_id:'launch-one',version:1,delivery_mode:'code',target_branch:'main',integration:ref('2'),max_parallel_workers:3});
 resolve({...operation(),version:3,status:'completed',launch:{room:{room_id:'result',room_instance:'result-instance'}}});await settle();
 h.card.update(h.accepted[0]);assert.equal(h.start.hidden,true);assert.equal(h.open.hidden,false);await h.open.emit('click');assert.equal(h.opened[0].room_id,'result');
});

test('adjusting delivery scope is an explicit human choice and cannot retain a hidden target',async()=>{
 const calls=[];const h=await harness(async(path,body)=>{calls.push({path,body});throw Error('original operation unavailable');});
 h.fields[0].value='non_code';await h.fields[0].emit('input');assert.equal(h.fields[1].parentElement.hidden,true);assert.equal(h.element.children[5].textContent,'');
 await h.start.emit('click');await settle();assert.equal(calls[0].body.delivery_mode,'non_code');assert.equal(calls[0].body.target_branch,'');
 assert.match(h.errors.get('launch-one'),/original operation unavailable/);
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
