const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const output=process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR;
 const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[];
 page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(15000);
 async function shot(name){if(output){fs.mkdirSync(output,{recursive:true});await page.screenshot({animations:'disabled',path:output+'/refinement-'+name+'.png'});}}
 const shortcuts=()=>page.locator('#conversation-actions > .conversation-shortcut').evaluateAll(nodes=>nodes.filter(n=>!n.hidden).map(n=>n.getAttribute('aria-label')));
 const menuOrder=()=>page.locator('#conversation-menu > .conversation-menu-row').evaluateAll(nodes=>nodes.filter(n=>!n.hidden).map(n=>n.querySelector('.conversation-menu-action').getAttribute('aria-label')));
 async function choose(room){await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();}
 try{
  // Allow CSS/module iteration against the same controlled Room backend without
  // recompiling embedded Go assets. Only the explicitly supplied UI root is read.
  if(process.env.TEAMX_REFINEMENT_ASSETS_DIR){
   const assets=path.resolve(process.env.TEAMX_REFINEMENT_ASSETS_DIR);
   await page.route('**/ui/**',async route=>{
    const name=path.resolve(assets,new URL(route.request().url()).pathname.slice('/ui/'.length));
    if(!name.startsWith(assets+path.sep))throw Error('UI path outside fixture root');
    const contentType=name.endsWith('.css')?'text/css':/\.(?:mjs|js)$/.test(name)?'text/javascript':name.endsWith('.svg')?'image/svg+xml':'application/octet-stream';
    await route.fulfill({contentType,body:fs.readFileSync(name)});
   });
  }
  await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
  await choose(fixture.direct);await page.locator('#conversation-calendar').waitFor({state:'visible'});
  assert.deepEqual(await shortcuts(),['文件','日历','电脑','设置']);
  assert.deepEqual(await menuOrder(),await shortcuts());
  await choose(fixture.room);await page.locator('#collaboration-open').waitFor({state:'visible'});
  assert.deepEqual(await shortcuts(),['协作','文件','电脑','设置']);assert.deepEqual(await menuOrder(),await shortcuts());
  await page.locator('#room-menu-label').focus();await page.keyboard.press('ArrowDown');assert.equal(await page.evaluate(()=>document.activeElement.id),'conversation-open-collaboration');
  await page.keyboard.press('End');assert.equal(await page.evaluate(()=>document.activeElement.id),'conversation-open-details');
  await page.locator('#conversation-pin-files').click();assert.deepEqual(await shortcuts(),['协作','电脑','设置']);assert.deepEqual(await menuOrder(),['协作','文件','电脑','设置']);
  await page.locator('#conversation-pin-files').click();await shot('entry-order');await page.keyboard.press('Escape');
  await page.locator('#collaboration-open').click();await page.locator('#collaboration-task-4').waitFor();
  await page.waitForFunction(()=>document.querySelector('#collaboration-task-2 .collaboration-stage')?.textContent==='执行中');
  const waiting=page.locator('#collaboration-task-4');
  assert.equal(await waiting.locator('.collaboration-stage').textContent(),'等待依赖');
  assert.equal(await waiting.locator('.collaboration-task-reason').textContent(),'等待前置任务 #2、#3 完成');
  assert.equal(await waiting.locator('.collaboration-task-meta').count(),0);assert.doesNotMatch(await waiting.textContent(),/继续执行|尚未安排执行者/);
  for(const width of [null,400,390,320]){
   if(width===400){await page.locator('#member-resizer').focus();await page.keyboard.press('Home');await page.waitForFunction(()=>Math.round(document.querySelector('#collaboration-page').getBoundingClientRect().width)===400);}
   if(width&&width<400)await page.setViewportSize({width,height:844});
   const label=width||'desktop';
   assert.equal(await page.locator('.collaboration-header #collaboration-info').count(),0);
   const row=await page.locator('.collaboration-progress-row').boundingBox(),actions=await page.locator('.collaboration-summary-actions').boundingBox();
   assert.ok(actions.y>=row.y&&actions.y+actions.height<=row.y+row.height+1);
   const summary=await page.locator('.collaboration-summary-item').evaluateAll(nodes=>nodes.map(n=>({whiteSpace:getComputedStyle(n).whiteSpace,height:n.getBoundingClientRect().height,lineHeight:parseFloat(getComputedStyle(n).lineHeight)||parseFloat(getComputedStyle(n).fontSize)*1.5})));
   assert.ok(summary.length>=3);for(const item of summary){assert.equal(item.whiteSpace,'nowrap');assert.ok(item.height<=item.lineHeight+1);}
   const heading=await waiting.locator('.collaboration-task-heading').boundingBox(),badge=await waiting.locator('.collaboration-stage').boundingBox();
   assert.ok(badge.x>=heading.x&&badge.x+badge.width<=heading.x+heading.width+1);
   for(const [id,name]of [['collaboration-list-view','列表'],['collaboration-topology-tab','依赖图']]){const button=page.locator('#'+id);assert.equal(await button.getAttribute('aria-label'),name);assert.equal(await button.locator('svg').count(),1);assert.equal(await button.textContent(),'');}
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);await shot(label+'-list');
   await page.locator('#collaboration-info-summary').click();await page.locator('#collaboration-occupancy').waitFor({state:'visible'});
   const panel=await page.locator('#collaboration-page').boundingBox(),info=await page.locator('#collaboration-info .collaboration-menu-body').boundingBox();
   assert.ok(info.x>=panel.x&&info.x+info.width<=panel.x+panel.width+1);await shot(label+'-info');await page.keyboard.press('Escape');
   assert.equal(await page.locator('#collaboration-page').isVisible(),true);
   await page.locator('#collaboration-filter').click();
   if(await page.evaluate(()=>CSS.supports('appearance','base-select'))){
    const options=await page.locator('#collaboration-filter option').evaluateAll(nodes=>nodes.map(n=>{const range=document.createRange();range.selectNodeContents(n);return {whiteSpace:getComputedStyle(n).whiteSpace,height:range.getBoundingClientRect().height,lineHeight:parseFloat(getComputedStyle(n).lineHeight),width:n.getBoundingClientRect().width,scroll:n.scrollWidth,client:n.clientWidth};}));
    for(const option of options){assert.equal(option.whiteSpace,'nowrap');assert.ok(option.height<=option.lineHeight+1,JSON.stringify(option));assert.ok(option.scroll<=option.client+1,JSON.stringify(option));}
   }
   await shot(label+'-filter');await page.keyboard.press('Escape');assert.equal(await page.locator('#collaboration-page').isVisible(),true);
  }
  await waiting.click();await page.locator('#collaboration-detail').waitFor({state:'visible'});
  assert.match(await page.locator('#collaboration-next').textContent(),/下一步（前置任务 #2）：执行者 · 继续执行/);
  await shot('dependency-next');await page.locator('#collaboration-back').click();
  await page.locator('#collaboration-topology-tab').focus();await page.keyboard.press(' ');await page.locator('.collaboration-graph-node').first().waitFor();
  assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');await shot('phone-graph');
  assert.deepEqual(errors,[]);console.log('Incremental refinement passed: shared entry/menu/keyboard order, pinning, progress-row menus, icon views, single-line picker, adjacent task status and exact dependency-next target; desktop/400/390/320px.');
 }catch(e){await shot('failure');console.log((await page.locator('#collaboration-page').innerText()).slice(0,2500));throw e;}
 finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
