const {chromium}=require('../../../packaging/verifier/node_modules/playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const errors=[],writes=[];
 try{
 for(const width of [1440,390]){
  const page=await browser.newPage({viewport:{width,height:900}});page.setDefaultTimeout(15000);
  page.on('pageerror',e=>errors.push(e.message));
  page.on('request',r=>{const path=new URL(r.url()).pathname;if(path.includes('/v1/collaboration/')&&!path.endsWith('/view'))writes.push(path);});
  await page.goto(endpoint);
  await page.locator(`[data-room-key*='${fixture.room_instance}'] .room-choice`).click();
  await page.waitForFunction(()=>document.querySelector('#connection').textContent==='服务已连接');
  if(width<640){await page.locator('#room-menu-label').click();await page.locator('#conversation-open-collaboration').click();}
  else await page.locator('#collaboration-open').click();
  await page.locator('#collaboration-task-'+fixture.task_native_id).click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-object-view')?.textContent.includes('查看 Review 详情')).catch(async error=>{console.log('DETAIL',await page.locator('#collaboration-detail').innerText());throw error;});
  await page.locator('#collaboration-object-view').getByRole('link',{name:'查看 Review 详情',exact:true}).click();
  await page.locator('#collaboration-viewer-heading').waitFor();
  assert.match(await page.locator('#collaboration-object-view').innerText(),/new-author-version/);
  assert.equal(await page.locator('#collaboration-task-content').isVisible(),false);
  const external=page.locator('#collaboration-object-view a[target="_blank"]');
  assert.equal(await external.getAttribute('href'),'https://scion.invalid/src/fixture/repo/reviews/23');
  assert.equal(await external.getAttribute('rel'),'noopener noreferrer');
  await page.getByRole('link',{name:'返回任务详情',exact:true}).click();
  await page.waitForFunction(()=>document.activeElement?.id==='collaboration-viewer-link-review-review-current');
  await page.locator('#collaboration-viewer-history summary').click();
  const history=page.getByRole('link',{name:'核验 acceptance-old · original independent report',exact:true});
  await history.focus();await page.keyboard.press('Enter');
  const box=page.locator('#collaboration-object-view');
  await page.waitForFunction(()=>document.activeElement?.id==='collaboration-viewer-heading');
  assert.match(await box.innerText(),/original-check.log/);assert.match(await box.innerText(),/失败/);assert.doesNotMatch(await box.innerText(),/new-author-version/);
  const saved=await box.getByRole('link',{name:'查看原交付',exact:true}).getAttribute('href');
  assert.ok(saved.includes(fixture.room_instance)&&saved.includes(fixture.assignment_id));
  assert.match(new URL(saved).pathname,/^\/s\/[a-f0-9]{32}\/$/);
  assert.ok(!saved.includes('original-review-version'));
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+`/review-view-${width}.png`});}
  const fresh=await browser.newPage({viewport:{width,height:900}});fresh.setDefaultTimeout(15000);
  fresh.on('pageerror',e=>errors.push(e.message));fresh.on('request',r=>{const path=new URL(r.url()).pathname;if(path.includes('/v1/collaboration/')&&!path.endsWith('/view'))writes.push(path);});
  await fresh.goto(saved);await fresh.waitForFunction(()=>document.querySelector('#collaboration-viewer-heading')?.textContent==='历史 交付与变更');
  assert.match(await fresh.locator('#collaboration-object-view').innerText(),/only-old-author-version.go/);await fresh.close();
  await page.goto(saved);
  await page.waitForFunction(()=>document.querySelector('#collaboration-viewer-heading')?.textContent==='历史 交付与变更');
  assert.match(await box.innerText(),/only-old-author-version.go/);assert.doesNotMatch(await box.innerText(),/new-author-version/);
  await page.reload();await page.waitForFunction(()=>document.querySelector('#collaboration-viewer-heading')?.textContent==='历史 交付与变更');
  // Reopen the reusable URL after refresh, then verify a missing object never
  // substitutes the current Review or dispatches a repair operation.
  await page.goto(saved);await page.waitForFunction(()=>document.querySelector('#collaboration-viewer-heading')?.textContent==='历史 交付与变更');
  const missing=saved.replace('/delivery/delivery-old','/review/missing-original');
  await page.goto(missing);await page.getByText('原 Review 快照已不可用或未保留；不会跳到最新 Review。',{exact:true}).waitFor();
  assert.doesNotMatch(await box.innerText(),/new-author-version/);
  await page.keyboard.press('Escape');assert.equal(await page.locator('#collaboration-task-content').isVisible(),true);
  await page.close();
 }
 assert.deepEqual(errors,[]);assert.deepEqual(writes,[]);
 console.log('M3a.1: real Room view, saved Review/delivery/acceptance history, source URL, exact deep link/re-entry, stale object, keyboard and 1440/390px passed; no collaboration writes.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
