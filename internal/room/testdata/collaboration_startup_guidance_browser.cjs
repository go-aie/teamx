const {chromium}=require('../../../packaging/verifier/node_modules/playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({hasTouch:true,viewport:{width:1440,height:1000}}),errors=[],writes=[];
  page.setDefaultTimeout(20000);page.on('pageerror',e=>errors.push(e.message));
  page.on('request',r=>{if(r.method()==='POST')writes.push({path:new URL(r.url()).pathname.replace(/^\/s\/[^/]+/,''),body:r.postDataJSON()});});
  const output=process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR;
  async function shot(name){if(output){fs.mkdirSync(output,{recursive:true});await page.screenshot({animations:'disabled',path:output+'/conversation-'+name+'.png'});}}
  let target,busyCatalogs=0,busyProjection=true,longNames=false;
  // Keep the real backend launch, but reproduce a catalog that reports a
  // pending operation alongside the target's already readable service.
  await page.route('**/v1/rooms',async route=>{
   const response=await route.fetch(),catalog=await response.json();
   if(target&&busyProjection){
    const room=catalog.rooms.find(r=>r.room_id===target.room_id&&r.room_instance===target.room_instance);
    assert.ok(room?.service);assert.equal(room.runtime_status,'ready');
    room.busy=true;busyCatalogs++;
   }
   if(target&&longNames)catalog.rooms.find(r=>r.room_id===target.room_id&&r.room_instance===target.room_instance).name='【新协作测试 7】Epic：团队协作看板（串并行混合交付） · 很长的协作名称与任务范围';
   if(target){
    // A more recent ended room still belongs below the active target.
    const previous=catalog.rooms.find(r=>r.collaboration?.source?.room_instance===fixture.room.room_instance&&r.room_instance!==target.room_instance);
    if(previous){previous.collaboration.control_status='ended';previous.created_at='2030-01-01T00:00:00Z';}
   }
   await route.fulfill({response,json:catalog});
  });
  for(const width of [1440,390,320]){
   busyProjection=true;
   await page.setViewportSize({width,height:width<640?844:1000});
   await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
   await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();
   const row=page.locator(`#platform-interaction-${fixture.operation_id}`),card=row.locator('.collaboration-startup-card');
   await card.waitFor({state:'visible'});
   assert.match(await row.locator('.message-text').innerText(),/请确认本次.*协作设置/);
   assert.equal(await page.locator(`#platform-interaction-${fixture.operation_id}`).count(),1);
   if(!target){
    const response=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/v1/collaboration/startup-confirm'));
    await card.getByRole('button',{name:'开始协作',exact:true}).click();
    const r=await response,receipt=await r.json();assert.equal(r.status(),200,JSON.stringify(receipt));assert.equal(receipt.status,'completed');
    target=receipt.launch.room;
    await page.reload();
   }
   await card.getByRole('heading',{name:'协作已启动',exact:true}).waitFor();
   assert.equal(await card.evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
   const related=page.locator('#conversation-open-tasks'),links=page.locator('#task-sets');
   assert.match(await related.getAttribute('aria-label'),/^任务$/);
   assert.equal(await links.isVisible(),false);
   assert.equal(await page.locator('#timeline #task-sets').count(),0);
   // The fixture has short history. Reveal only the control for a visual size
   // check; actual pagination/cancellation is covered by the history tests.
   const history=page.locator('#load-history');
   await history.evaluate(n=>{n.hidden=false;});await history.scrollIntoViewIfNeeded();
   const historyBox=await history.boundingBox(),style=await history.evaluate(n=>{const s=getComputedStyle(n);return {border:s.borderTopWidth,background:s.backgroundColor,arrow:getComputedStyle(n,'::before').content};});
   assert.ok(parseFloat(style.border)>0);assert.notEqual(style.background,'rgba(0, 0, 0, 0)');assert.notEqual(style.arrow,'none');
   await history.evaluate(n=>{n.disabled=true;n.textContent='加载中…';});
   const loadingBox=await history.boundingBox();assert.equal(loadingBox.width,historyBox.width);assert.equal(loadingBox.height,historyBox.height);
   await history.evaluate(n=>{n.disabled=false;n.textContent='加载更早消息';});
   await shot('history-'+width);await history.evaluate(n=>{n.hidden=true;});
   await page.locator('#room-menu-label').click();
   if(width>=640){
    await page.locator('#conversation-menu').evaluate(menu=>Promise.all(menu.getAnimations().map(a=>a.finished)));
    const before=await related.boundingBox();
    await related.hover();
    assert.deepEqual(await related.boundingBox(),before);
   }
   const [summary]=await Promise.all([
    page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/v1/collaboration/attention')&&r.request().postDataJSON()?.room_instance===target.room_instance),
    width<640 ? related.tap() : related.click(),
   ]);
   assert.equal(await links.isVisible(),true);
   assert.equal(summary.status(),200);
   const rows=links.locator('.task-directory-row');
   assert.equal(await rows.count(),2);
   assert.equal(await rows.last().getAttribute('data-status'),'ended');
   assert.equal(JSON.parse(await rows.first().locator('.collaboration-task').getAttribute('data-directory'))[2],target.room_instance);
   const bounds=await links.boundingBox();assert.ok(bounds.x>=0&&bounds.x+bounds.width<=width);
   assert.equal(await links.evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
   if(width<640){const title=await links.locator('h2').boundingBox();assert.ok(Math.abs(title.x+title.width/2-width/2)<2);}
   await shot('related-'+width);await page.keyboard.press('Escape');
   assert.equal(await links.isVisible(),false);assert.equal(await page.locator('#room-menu-label').evaluate(n=>document.activeElement===n),true);
   const before=writes.length;
   await card.getByRole('button',{name:'进入协作',exact:true}).click();
   try{await page.waitForFunction(instance=>document.querySelector('.room-choice[aria-current="true"]')?.parentElement.dataset.roomKey.includes(instance),target.room_instance);}catch(error){
    console.error(JSON.stringify({width,target,errors,writes:writes.slice(before),ui:await page.locator('#workspace').innerText()}));throw error;
   }
   assert.equal(await page.locator('#room-link-error').isVisible(),false);
   // Busy operations still fence chat reads. Once the operation settles, the
   // selected target must resume normally, including after a page reload.
   busyProjection=false;await page.reload();
   await page.waitForFunction(name=>document.querySelector('#room-name')?.textContent===name,target.name);
   assert.equal(writes.slice(before).some(r=>r.path==='/v1/rooms/open'),false,'ready Room navigation must not reopen it');
  }
  assert.equal(writes.filter(r=>r.path==='/v1/collaboration/startup-confirm').length,1);
  assert.ok(busyCatalogs>=3,'all viewports must navigate from the busy catalog');
  // Long names remain readable in the directory and use the same exact target.
  longNames=true;await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
  await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();
  await page.locator('#room-menu-label').click();await page.locator('#conversation-open-tasks').click();
  const linked=page.locator('#task-sets .task-directory-row').filter({hasText:'【新协作测试 7】'});await linked.waitFor();
  assert.equal(await page.locator('#task-sets').evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
  await shot('related-long-320');await linked.getByRole('button',{name:'进入协作',exact:true}).click();
  await page.waitForFunction(instance=>document.querySelector('.room-choice[aria-current="true"]')?.parentElement.dataset.roomKey.includes(instance),target.room_instance);
  assert.equal(await page.locator('#room-link-error').isVisible(),false);
  assert.equal(writes.some(r=>r.path==='/v1/send'),false);assert.deepEqual(errors,[]);
  console.log('Startup card and task directory navigate the same exact Room; history button size, header title centering, directory bounds, long names and desktop/390px/320px ready-busy navigation passed with no duplicate source send/open. Synthetic platform/runtime fixture with catalog projections.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
