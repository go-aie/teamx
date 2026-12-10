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
  return {...ui,api,history,click,async open(){await click('conversation-open-collaboration');}};
}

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
  assert.equal(ui.el('collaboration-open').getAttribute('aria-expanded'),'true');
  ui.history.back();await settle();assert.equal(ui.el('activity-dialog').open,false,'old settings are not resurrected');
  assert.equal(ui.api.calls.filter(c=>c.path.startsWith('/v1/collaboration/')&&c.path!=='/v1/collaboration/view').length,0);
});

test('worker activity returns to the selected task, draft and dependency view',async()=>{
  const ui=await setup();await ui.open();await ui.click('collaboration-topology-tab');
  const node=ui.el('collaboration-list').querySelectorAll('button').find(el=>el.className==='collaboration-graph-node');
  await node.emit('click');await settle();
  ui.el('collaboration-detail').scrollTop=83;ui.el('collaboration-input').value='留给执行者的草稿';await ui.el('collaboration-input').emit('input');
  await ui.click('collaboration-activity');assert.equal(ui.selectedAgent().agent_id,'b');
  await ui.click('close-activity');
  assert.equal(ui.el('collaboration-detail').hidden,false);assert.equal(ui.el('collaboration-detail').scrollTop,83);
  assert.equal(ui.el('collaboration-input').value,'留给执行者的草稿');assert.equal(ui.el('collaboration-title').textContent,'任务搜索接口');
  await ui.click('collaboration-back');assert.equal(ui.el('collaboration-topology-tab').getAttribute('aria-checked'),'true');
});

for(const entry of ['conversation-open-details','conversation-open-files','conversation-open-environment','conversation-open-collaboration'])test(`manual ${entry} ends the temporary collaboration return`,async()=>{
  const ui=await setup();await ui.open();await ui.click('collaboration-members-tab');await ui.click('collaboration-lead-activity');
  await ui.click(entry);
  assert.notEqual(ui.el('close-activity').getAttribute('aria-label'),'返回协作');
  if(entry!=='conversation-open-collaboration'){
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
