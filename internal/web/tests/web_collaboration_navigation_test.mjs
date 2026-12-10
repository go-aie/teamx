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
  assert.equal(ui.el('collaboration-open').getAttribute('aria-expanded'),'true');
  ui.history.back();await settle();assert.equal(ui.el('activity-dialog').open,false,'old settings are not resurrected');
  assert.equal(ui.api.calls.filter(c=>c.path.startsWith('/v1/collaboration/')&&c.path!=='/v1/collaboration/view').length,0);
});

test('worker activity returns to the selected task, draft and dependency view',async()=>{
  const ui=await setup();await ui.open();await ui.click('collaboration-topology-tab');
  const node=ui.el('collaboration-list').querySelectorAll('button').find(el=>el.className==='collaboration-graph-open');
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
