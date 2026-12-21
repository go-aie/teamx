const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[];
  page.setDefaultTimeout(20000);page.on('pageerror',e=>errors.push(e.message));
  page.on('response',async r=>{if(r.status()>=400&&/collaboration|rooms\/open/.test(r.url()))console.log('HTTP',r.status(),r.url(),await r.text());});
  const output=process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR;
  async function shot(name){if(output){fs.mkdirSync(output,{recursive:true});await page.screenshot({animations:'disabled',path:output+'/p3-'+name+'.png'});}}

  async function choose(id){await page.locator('#app-loading').waitFor({state:'hidden'});if(page.viewportSize().width<=640&&await page.locator('#room-rail').evaluate(n=>n.inert)&&await page.locator('#mobile-back-to-rooms').isVisible())await page.locator('#mobile-back-to-rooms').click();await page.locator(`[data-room-key*='${id.room_instance}'] .room-choice`).click().catch(async e=>{await shot('failure');console.log('PAGE',await page.locator('body').innerText());throw e;});}
  async function related(){
   const mobile=page.viewportSize().width<=640;
   if(mobile)await page.locator('#room-menu-label').click();
   await page.locator(mobile?'#conversation-open-tasks':'#conversation-tasks').click();
   await dialog.getByRole('button',{name:'新增'}).click();
   await dialog.getByRole('button',{name:'新建任务集'}).waitFor();
   if(mobile)await shot('tasks-menu-390');
   await page.keyboard.press("Escape");
   await dialog.getByRole('button',{name:'进入协作',exact:true}).click();
  }
  async function privateEntry(){
   await page.waitForFunction(instance=>document.querySelector('.room-choice[aria-current="true"]')?.parentElement.dataset.roomKey.includes(instance)&&!document.querySelector('#conversation-tool-tasks').hidden&&!document.querySelector('#conversation-tasks').disabled,fixture.source.room_instance);
   if(page.viewportSize().width>640)await page.locator('#conversation-tasks').waitFor();
   assert.equal(await page.locator('#conversation-tasks').getAttribute('aria-controls'),'task-sets');
   assert.equal(await page.locator('#conversation-tasks svg').count(),1);
   assert.equal(await page.locator('#conversation-tasks').isVisible(),page.viewportSize().width>640);
   await page.keyboard.press('Escape');
   await page.locator('#room-menu-label').click();assert.equal(await page.locator('#conversation-tool-tasks').isVisible(),true);
   await page.keyboard.press('Escape');
  }
  async function open(){await page.waitForFunction(instance=>{const b=document.querySelector('#conversation-tasks'),selected=document.querySelector('.room-choice[aria-current="true"]')?.parentElement.dataset.roomKey;return selected?.includes(instance)&&!document.querySelector('#conversation-tool-tasks').hidden&&b?.getAttribute('aria-controls')==='collaboration-page'&&!b.disabled;},fixture.collaboration.room_instance).catch(async e=>{await shot('open-failure');console.log('OPEN_PAGE',await page.locator('body').innerText(),'BUTTON',await page.locator('#conversation-tasks').evaluate(n=>n.outerHTML));throw e;});if(page.viewportSize().width<=640){await page.locator('#room-menu-label').click();await page.locator('#conversation-open-tasks').click();}else await page.locator('#conversation-tasks').click();}
  await require('./collaboration_browser_launch.cjs').sourceEntry(page,endpoint,fixture);await privateEntry();await shot('private-desktop');
  // Keep the real Scion Room, source and view. Only the additional draft,
  // historical row and attention response are synthetic directory facts.
  const dialog=page.locator('#task-sets'),directory=dialog.locator('.task-directory-row');
  const composer=page.locator('#message-input'),add=page.locator('#task-sets-add');
  await composer.fill('保留未发送的草稿');
  await page.locator('#conversation-tasks').click();await add.waitFor();
  const settled=()=>page.locator('#workspace').evaluate(n=>Promise.all(n.getAnimations().map(a=>a.finished)));
  await settled();
  const size=await dialog.locator('header').boundingBox();
  assert.ok(await composer.isEditable()&&await composer.isVisible());
  assert.equal(await page.locator('#conversation-tasks').getAttribute('aria-expanded'),'true');
  await shot('tasks-default');
  const handle=page.locator('#member-resizer');
  await handle.press('Home');
  await page.waitForFunction(()=>Math.round(document.querySelector('#task-sets').getBoundingClientRect().width)===400);
  const before=await add.boundingBox();await add.hover();assert.deepEqual(await add.boundingBox(),before);
  await add.press('ArrowDown');
  const menu=page.locator('#task-sets-menu'),menuBounds=await menu.boundingBox();
  assert.ok(menuBounds.x>=1040&&menuBounds.x+menuBounds.width<=1440);
  await shot('tasks-menu-400');
  await page.keyboard.press('Escape');assert.ok(await add.evaluate(n=>n===document.activeElement));
  const grip=await handle.boundingBox();
  await page.mouse.move(grip.x+grip.width/2,grip.y+20);await page.mouse.down();
  await page.mouse.move(grip.x+grip.width/2-80,grip.y+20);await page.mouse.up();
  const width=async()=>Math.round((await dialog.boundingBox()).width);
  assert.equal(await width(),480);await shot('tasks-drag');
  await page.locator('#task-sets-expand').click();assert.ok(await width()>size.width);await shot('tasks-expanded');
  await page.locator('#task-sets-expand').click();assert.equal(await width(),480);
  await add.click();await composer.click();assert.ok(await menu.isHidden());
  await add.click();await menu.getByText('新建任务集').click();
  const name=dialog.getByLabel('任务集名称');
  await name.fill('保留未保存的修改');
  for(const target of ['#conversation-files',`[data-room-key*='${fixture.collaboration.room_instance}'] .room-choice`]){
    page.once('dialog',d=>d.dismiss());await page.locator(target).click();
    assert.equal(await name.inputValue(),'保留未保存的修改');
  }
  page.once('dialog',d=>d.accept());await page.goBack();await add.waitFor();
  assert.ok(await add.evaluate(n=>n===document.activeElement));
  for(const tool of ['files','calendar']){
    await page.locator('#conversation-'+tool).click();
    await settled();
    const header=await page.locator('#'+tool+'-page > header').boundingBox();
    assert.equal(header.height,size.height);assert.equal(header.width,size.width);
    assert.ok(await dialog.isHidden());await shot(tool+'-default');
  }
  await page.locator('#conversation-tasks').click();await add.waitFor();
  await settled();assert.equal(await width(),480);
  assert.equal(await composer.inputValue(),'保留未发送的草稿');
  await page.locator('#task-sets-close').click();
  assert.equal(await page.evaluate(()=>document.activeElement.id),'conversation-tasks');
  await composer.fill('');
  const tasks='**/v1/collaboration/tasksets',catalog='**/v1/rooms',summary='**/v1/collaboration/attention';
  const drafts=Array.from({length:12},(_,i)=>({task_set:'draft-'+i,title:fixture.collaboration_name,version:1,count:2}));
  let summaries=0,denied=false;
  const views=[];
  const track=request=>{if(request.url().endsWith('/v1/collaboration/view'))views.push(request.postDataJSON().room_instance);};
  page.on('request',track);
  await page.route(tasks,r=>r.fulfill(denied?{status:403,json:{code:'identity'}}:{json:drafts}));
  await page.route(catalog,async r=>{
    const response=await r.fetch(),json=await response.json();
    const current=json.rooms.find(x=>x.room_instance===fixture.collaboration.room_instance);
    json.rooms.push({...current,room_id:'history',room_instance:'historic',name:'历史协作'.repeat(20),service:null,
      collaboration:{...current.collaboration,control_status:'ended'}});
    await r.fulfill({response,json});
  });
  await page.route(summary,r=>{summaries++;return r.fulfill({json:{attention:'answer',total:5}});});
  await page.setViewportSize({width:360,height:800});
  await page.locator('#room-menu-label').click();await page.locator('#conversation-open-tasks').click();
  const active=directory.filter({hasText:'待你答复'});
  await directory.first().waitFor();
  await page.evaluate(()=>new Promise(done=>requestAnimationFrame(()=>requestAnimationFrame(()=>done()))));
  assert.equal(summaries,0);
  await directory.nth(drafts.length).scrollIntoViewIfNeeded();
  await active.waitFor();
  assert.equal(summaries,1);
  assert.deepEqual(views,[]);
  assert.match(await active.innerText(),/Scion/);
  assert.equal(await directory.count(),drafts.length+2);
  await dialog.getByText('历史与归档').click();
  await dialog.getByRole('button',{name:'查看协作记录'}).waitFor();
  assert.ok(await dialog.locator('#task-sets-body').evaluate(n=>n.scrollWidth<=n.clientWidth+1));
  await shot('tasks-360');
  // Supply the same summary on both projections without writing a delivery.
  const commit='b'.repeat(40);
  async function withSummary(route){
    const response=await route.fetch(),body=await response.json();
    const progress=body.progress.tasks||body.progress;
    progress.find(p=>p.assignment_id).delivery={commit,acceptance:'accepted'};
    await route.fulfill({response,json:body});
  }
  await page.route('**/v1/collaboration/view',withSummary);
  const read=page.waitForResponse(r=>r.url().endsWith('/v1/collaboration/view'));
  await active.locator('button.collaboration-task').press('Enter');
  const response=await read,view=await response.json();
  assert.equal(response.request().postDataJSON().task_source.room_instance,fixture.source.room_instance);
  assert.equal(view.room_instance,fixture.collaboration.room_instance);
  assert.deepEqual(views,[fixture.collaboration.room_instance]);
  page.off('request',track);
  assert.equal(view.assignments.length,1);
  await dialog.locator('#task-set-list .collaboration-task').first().waitFor();
  assert.equal(await dialog.getByText('编辑',{exact:true}).count(),0);
  const assignment=view.assignments[0];
  const assigned=dialog.locator('#task-set-list .collaboration-task');
  const visible=view.progress.filter(p=>!p.container&&p.stage!=='cancelled');
  const key=ref=>JSON.stringify([ref.provider,ref.instance,ref.scope,ref.native_id]);
  assert.deepEqual(await assigned.evaluateAll(rows=>rows.map(b=>b.dataset.taskKey)),visible.map(p=>key(p.task_ref)));
  const index=visible.findIndex(p=>key(p.task_ref)===key(assignment.task));
  assert.ok(index>=0);
  const {listFacts,graphFacts}=require('./task_panel.cjs');
  const sourceRows=await listFacts(dialog.locator('#task-set-list'));
  const observed=await dialog.getByText(/来源更新时间：/).innerText();
  assert.match(sourceRows[index][2],/执行者：.+/);
  assert.equal(await dialog.locator('button.collaboration-task-worker').count(),0);
  await dialog.getByRole('radio',{name:'依赖图'}).click();
  const sourceGraph=await graphFacts(dialog.locator('#task-set-topology'));
  await dialog.getByRole('radio',{name:'列表'}).click();
  await assigned.nth(index).click();
  const material=await dialog.locator('#task-set-material').innerText();
  assert.ok(material.includes(commit));
  assert.equal(await dialog.locator('textarea,input,button.collaboration-task-worker').count(),0);
  assert.equal(view.executions,undefined);
  assert.equal(view.operations,undefined);
  const record=dialog.getByRole('link',{name:/查看执行记录/});
  assert.ok((await record.getAttribute('href')).endsWith('/'+[view.room_id,view.room_instance,assignment.id,'assignment'].map(encodeURIComponent).join('/')));
  await dialog.getByRole('button',{name:'返回任务列表'}).click();
  // A later observation must replace the time shown in the source panel.
  const later=new Date(Date.parse(view.freshness.observed_at)+60000).toISOString();
  const label=await page.evaluate(at=>'来源更新时间：'+new Date(at).toLocaleString(),later);
  assert.ok(!observed.includes(label));
  await page.route('**/v1/collaboration/view',r=>r.fulfill({json:{...view,freshness:{...view.freshness,observed_at:later}}}),{times:1});
  await dialog.getByRole('button',{name:'刷新'}).click();
  await dialog.getByText(label).waitFor();
  await page.route('**/v1/collaboration/view',r=>r.fulfill({status:403,json:{code:'identity'}}));
  await dialog.getByRole('button',{name:'刷新'}).click();
  await dialog.getByText(/协作进展暂不可用/).waitFor();
  assert.equal(await dialog.locator('#task-set-list').count(),0);
  denied=true;
  await dialog.getByRole('button',{name:'返回列表'}).click();
  await dialog.getByText(/内置任务集未加载/).waitFor();
  await active.waitFor();
  assert.equal(await directory.count(),2);
  await page.locator('#task-sets-close').click();
  denied=false;
  await page.route(catalog,r=>r.fulfill({status:503,json:{code:'unavailable'}}));
  await page.locator('#room-menu-label').click();
  await page.locator('#conversation-open-tasks').click();
  await dialog.getByText(/协作状态暂不可读/).waitFor();
  assert.equal(await directory.count(),drafts.length);
  await page.keyboard.press('Escape');
  assert.equal(await page.evaluate(()=>document.activeElement.id),'room-menu-label');
  for(const path of [catalog,tasks,summary,'**/v1/collaboration/view'])await page.unroute(path);
  await page.setViewportSize({width:1440,height:1000});
  await page.reload();await choose(fixture.source);await privateEntry();
  await page.setViewportSize({width:390,height:844});await privateEntry();await shot('private-phone');
  await page.context().setOffline(true);await page.waitForTimeout(200);await page.context().setOffline(false);await page.reload();await choose(fixture.source);await privateEntry();
  await page.route('**/v1/collaboration/view',withSummary);
  await related();await page.locator('#conversation').waitFor({state:'visible'});await open();
  await page.locator('#collaboration-list button.collaboration-task').first().waitFor();
  const list=page.locator('#collaboration-list');
  assert.ok(observed.endsWith(await page.locator('#collaboration-freshness').textContent()),observed);
  assert.deepEqual(await listFacts(list),sourceRows);
  await page.locator('#collaboration-topology-tab').click();
  assert.deepEqual(await graphFacts(list),sourceGraph);
  await page.locator('#collaboration-list-view').click();
  await list.locator('button.collaboration-task').nth(index).click();
  assert.equal(await page.locator('#collaboration-material').innerText(),material);
  await page.locator('#collaboration-back').click();
  await page.unroute('**/v1/collaboration/view',withSummary);
  assert.equal(await page.locator('#collaboration-close').isVisible(),true);
  await page.setViewportSize({width:1440,height:1000});
  await page.locator('#collaboration-tasks-tab').focus();await page.keyboard.press('ArrowRight');
  assert.equal(await page.locator('#collaboration-members-tab').getAttribute('aria-selected'),'true');
  await page.keyboard.press('ArrowLeft');assert.equal(await page.locator('#collaboration-tasks-tab').getAttribute('aria-selected'),'true');
  await page.locator('#member-resizer').focus();await page.keyboard.press('Home');
  await page.waitForFunction(()=>Math.round(document.querySelector('#collaboration-page').getBoundingClientRect().width)===400);
  const bounds=await page.locator('#collaboration-page').boundingBox();assert.equal(Math.round(bounds.width),400);
  const header=await page.locator('#collaboration-page header').boundingBox();assert.ok(header.height<=80);await shot('list-400');
  assert.equal(await page.locator('#collaboration-title').textContent(),'协作');
  assert.equal(await page.locator('#collaboration-occupancy').isVisible(),false);
  assert.equal(await page.locator('#collaboration-source-warning').isVisible(),false);
  assert.equal(await page.locator('#collaboration-overview').evaluate(n=>n.getBoundingClientRect().height<160),true);
  await page.locator('#collaboration-info-summary').click();await page.locator('#collaboration-occupancy').waitFor({state:'visible'});await shot('info-400');
  const info=await page.locator('#collaboration-info .collaboration-menu-body').boundingBox();assert.ok(info.x>=bounds.x&&info.x+info.width<=bounds.x+bounds.width);
  await page.keyboard.press('Escape');assert.equal(await page.locator('#collaboration-page').isVisible(),true);assert.equal(await page.locator('#collaboration-info').evaluate(n=>n.open),false);
  await page.locator('#collaboration-control-summary').click();assert.equal(await page.locator('#collaboration-limit').isVisible(),false);
  await page.locator('#collaboration-parallel-summary').click();await page.locator('#collaboration-limit').waitFor({state:'visible'});await shot('controls-400');
  await page.keyboard.press('Escape');assert.equal(await page.locator('#collaboration-page').isVisible(),true);
  await page.locator('#collaboration-control-summary').focus();await page.keyboard.press('Enter');
  await page.locator('#collaboration-info-summary').focus();await page.keyboard.press('Enter');
  assert.equal(await page.locator('#collaboration-controls > details').evaluate(n=>n.open),false);
  await page.keyboard.press('Escape');assert.equal(await page.locator('#collaboration-page').isVisible(),true);
  await page.locator('#collaboration-expand').click();assert.equal(await page.locator('#collaboration-expand').getAttribute('aria-expanded'),'true');
  await page.waitForFunction(()=>document.querySelector('#collaboration-page').getBoundingClientRect().width>1000);const expanded=await page.locator('#collaboration-page').boundingBox();assert.ok(expanded.width>bounds.width+200);await shot('expanded');
  // The header Back button navigates to its named parent without restoring
  // panel size. Escape still exits the expanded layer before leaving a detail.
  for(const parent of ['tasks','topology','members']){
   await page.locator('#collaboration-'+(parent==='members'?'members':'tasks')+'-tab').click();
   if(parent==='members')await page.locator('#collaboration-member-history-summary').click();
   else await page.locator(parent==='topology'?'#collaboration-topology-tab':'#collaboration-list-view').click();
   const item=page.locator(parent==='topology'?'button.collaboration-graph-open':'#collaboration-list button.collaboration-task').first();
   const itemID=await item.getAttribute('id');
   await item.focus();await page.keyboard.press('Enter');await page.locator('#collaboration-detail').waitFor({state:'visible'});
   const backLabel=parent==='members'?'返回成员列表':parent==='topology'?'返回任务依赖图':'返回任务列表';
   assert.equal(await page.locator('#collaboration-back').getAttribute('aria-label'),backLabel);
   await page.locator('#collaboration-back').click();
   await page.locator('#collaboration-list').waitFor({state:'visible'});
   assert.equal(await page.locator('#collaboration-detail').isVisible(),false);
   assert.equal(await page.locator('#collaboration-expand').getAttribute('aria-expanded'),'true');
   await page.waitForFunction(id=>document.activeElement?.id===id,itemID).catch(async e=>{console.log('BACK_FOCUS',parent,itemID,await page.evaluate(()=>document.activeElement?.id));throw e;});
  }
  await page.locator('#collaboration-tasks-tab').click();await page.locator('#collaboration-list-view').click();
  await page.locator('#collaboration-list button.collaboration-task').first().click();
  await page.keyboard.press('Escape');
  assert.equal(await page.locator('#collaboration-expand').getAttribute('aria-expanded'),'false');
  assert.equal(await page.locator('#collaboration-detail').isVisible(),true);
  await page.locator('#collaboration-back').click();
  await page.locator('#collaboration-list').waitFor({state:'visible'});
  await page.locator('#collaboration-expand').click();
  await page.keyboard.press('Escape');assert.equal(await page.locator('#collaboration-expand').getAttribute('aria-expanded'),'false');
  // Only descriptive content is supplied at the HTTP projection seam. No execution fact is invented.
  const text='任务要求与受限 Markdown';
  await page.route('**/v1/collaboration/view',async route=>{const response=await route.fetch(),body=await response.json();for(const t of body.tasks||[])if(t.kind!=='epic'){t.title='长任务标题 · '.repeat(12);t.body='## '+text+'\n\n**验收**：验证准确版本。\n\n[安全链接](https://example.invalid/check) [危险链接](javascript:alert(1))\n\n<script>window.p3Unsafe=true</script>\n\n```go\n'+('long_code_without_wrap_'.repeat(30))+'\n```\n\n| 检查 | 结果 |\n|---|---|\n| 版本 | 通过 |';}await route.fulfill({response,json:body});});
  await page.locator('#collaboration-close').click();await open();await page.locator('#collaboration-list button.collaboration-task').first().click();
  await page.locator('#collaboration-requirement h2').getByText(text).waitFor();
  assert.equal(await page.locator('#collaboration-controls').isVisible(),false);
  assert.equal(await page.locator('#collaboration-back').isVisible(),true);assert.equal(await page.locator('#collaboration-close').isVisible(),true);
  assert.equal(await page.locator('#collaboration-requirement script').count(),0);assert.equal(await page.locator('#collaboration-requirement a[href^="javascript:"]').count(),0);
  assert.equal(await page.evaluate(()=>window.p3Unsafe),undefined);assert.equal(await page.locator('#collaboration-requirement strong').textContent(),'验收');
  const title=await page.locator('#collaboration-title').boundingBox(),close=await page.locator('#collaboration-close').boundingBox();assert.ok(title.x+title.width<=close.x);
  await page.locator('#collaboration-input').fill('保留原目标与草稿');const target=await page.locator('#collaboration-target').inputValue();
  await page.locator('#collaboration-input').focus();
  await page.locator('#collaboration-input').evaluate(n=>{window.p3Input=n;n.dispatchEvent(new CompositionEvent('compositionstart',{bubbles:true}));});
  await page.evaluate(()=>window.dispatchEvent(new Event('online')));await page.waitForTimeout(400);
  assert.equal(await page.locator('#collaboration-input').evaluate(n=>n===window.p3Input),true);
  await page.locator('#collaboration-input').evaluate(n=>n.dispatchEvent(new CompositionEvent('compositionend',{bubbles:true})));
  assert.equal(await page.locator('#collaboration-input').inputValue(),'保留原目标与草稿');assert.equal(await page.locator('#collaboration-target').inputValue(),target);
  await page.locator('#collaboration-detail').evaluate(n=>n.scrollTop=0);await shot('detail-400');
  await page.setViewportSize({width:390,height:844});
  assert.equal(await page.locator('#collaboration-close').isVisible(),false);assert.equal(await page.locator('#collaboration-back').isVisible(),true);
  assert.equal(await page.locator('#collaboration-expand').isVisible(),false);assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  const detail=await page.locator('#collaboration-detail').evaluate(n=>({width:n.clientWidth,scroll:n.scrollWidth}));assert.equal(detail.scroll,detail.width);
  await shot('detail-phone');await page.keyboard.press('Escape');
  await page.locator('#collaboration-list').waitFor({state:'visible'});assert.equal(await page.locator('#collaboration-close').isVisible(),true);
  await page.locator('#collaboration-info-summary').click();await shot('info-phone');
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  await page.locator('#collaboration-title').click();assert.equal(await page.locator('#collaboration-info').evaluate(n=>n.open),false);
  await page.locator('#collaboration-list button.collaboration-task').first().focus();await page.keyboard.press('Enter');
  assert.equal(await page.locator('#collaboration-input').inputValue(),'保留原目标与草稿');
  await page.locator('#collaboration-back').click();await page.locator('#collaboration-close').click();
  await choose(fixture.source);await privateEntry();await related();await open();
  assert.equal(await page.locator('#collaboration-page').isVisible(),true);
  // Both entry surfaces toggle, and a stored topology preference must draw a
  // graph on reentry and a full page reload.
  await page.setViewportSize({width:1440,height:1000});
  if(await page.locator('#collaboration-detail').isVisible())await page.locator('#collaboration-back').click();
  await page.locator('#collaboration-tasks-tab').click();await page.locator('#collaboration-topology-tab').click();
  await page.locator('.collaboration-graph-node').first().waitFor();
  await page.locator('#conversation-tasks').click();assert.equal(await page.locator('#collaboration-page').isVisible(),false);
  assert.equal(await page.locator('#conversation-tasks').getAttribute('aria-expanded'),'false');
  await page.locator('#conversation-tasks').click();await page.locator('.collaboration-graph-node').first().waitFor();
  await page.locator('#room-menu-label').click();await page.locator('#conversation-open-tasks').click();assert.equal(await page.locator('#collaboration-page').isVisible(),false);
  assert.equal(await page.evaluate(()=>document.activeElement.id),'room-menu-label');
  await page.locator('#room-menu-label').click();await page.locator('#conversation-open-tasks').click();await page.locator('.collaboration-graph-node').first().waitFor();
  await page.reload();await choose(fixture.collaboration);await open();
  await page.locator('.collaboration-graph-node').first().waitFor();assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');
  assert.equal(await page.locator('#collaboration-list button.collaboration-task').count(),0);
  await page.locator('#collaboration-members-tab').click();await page.locator('#collaboration-tasks-tab').click();await page.locator('.collaboration-graph-node').first().waitFor();
  await shot('toggle-topology-reentry');assert.deepEqual(errors,[]);
  console.log('P3: actual private source + original launch replay + source link; private desktop/phone/reload/reconnect visibility, 400px/expanded/mobile layout, tabs/keyboard, Markdown safety, draft/target/IME and navigation passed (controlled model/native service).');
 }finally{for(const context of browser.contexts())for(const page of context.pages())await page.unrouteAll({behavior:'wait'});await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
