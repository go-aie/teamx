const {chromium}=require('../../../packaging/verifier/node_modules/playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),f=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const errors=[],writes=[],reads=[];
 try{
 for(const width of [1440,390]){
  const page=await browser.newPage({viewport:{width,height:1000}});page.setDefaultTimeout(12000);
  page.on('pageerror',e=>errors.push(e.message));
  page.on('response',async r=>{if(new URL(r.url()).pathname.endsWith('/v1/platforms/interactions/list'))try{reads.push({status:r.status(),data:await r.json()});}catch{}});
  page.on('request',r=>{const path=new URL(r.url()).pathname;if(path.includes('/v1/collaboration/')&&!path.endsWith('/view'))writes.push(path);});
  await page.goto(endpoint);
  await page.locator(`[data-room-key*='${f.source_instance}'] .room-choice`).click();
  // Query aggregation attaches to the original message even for direct launch
  // without a saved startup publisher. No new timeline message is manufactured.
  const source=page.locator(`#message-${f.source_seq} .collaboration-operation-card`);
  await source.waitFor().catch(async e=>{console.log('SOURCE DEBUG',JSON.stringify({reads,errors,body:await page.locator('body').innerText()}));throw e;});assert.match(await source.innerText(),/平台有权账号.*批准者尚未确定/);
  const review=source.getByRole('link',{name:'查看 Review 详情',exact:true});
  await review.focus();await page.keyboard.press('Enter');
  await page.locator('#collaboration-viewer-heading').waitFor();
  assert.match(await page.locator('#collaboration-object-view').innerText(),/new-author-version/);
  await page.getByRole('link',{name:'返回任务详情',exact:true}).click();
  const detail=page.locator('#collaboration-detail');
  assert.match(await detail.locator('#collaboration-status').innerText(),/等待平台批准/);
  const card=detail.locator('.collaboration-operation-card');assert.match(await card.innerText(),/评审后合入/);
  assert.equal(await card.locator('button:not([disabled])').count(),0);
  for(let step=0;step<3&&!await page.locator('#collaboration-filter').isVisible();step++)await page.locator('#collaboration-back').click();
  await page.locator('#collaboration-filter').selectOption('mine').catch(async e=>{console.log('LIST DEBUG',JSON.stringify(await page.evaluate(()=>({hash:location.hash,panels:['collaboration-page','collaboration-task-tools','collaboration-detail','collaboration-list','collaboration-overview'].map(id=>{const e=document.getElementById(id);return {id,hidden:e.hidden,display:getComputedStyle(e).display,rect:e.getBoundingClientRect().toJSON()}}),body:document.body.innerText}))));throw e;});
  const row=page.locator('#collaboration-task-2');await row.waitFor();
  assert.match(await row.getAttribute('aria-label'),/等待平台批准.*处理者：平台有权账号/);
  await page.locator('#collaboration-topology-tab').click();
  const graph=page.locator('#graph-collaboration-task-2');await graph.waitFor();
  assert.equal(await graph.getAttribute('data-dimmed'),'false');assert.match(await graph.innerText(),/等待平台批准/);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+`/operations-${width}.png`});}
  await page.reload();await page.locator(`[data-room-key*='${f.room_instance}'] .room-choice`).click();await page.waitForFunction(()=>document.querySelector('#connection').textContent==='服务已连接');
  if(width<640){await page.locator('#room-menu-label').click();await page.locator('#conversation-open-collaboration').click();}else await page.locator('#collaboration-open').click();
  await page.locator('#collaboration-topology-tab').waitFor();
  await page.close();
 }
 assert.deepEqual(errors,[]);assert.deepEqual(writes,[]);
 console.log('M3a.2: real source-query card, exact Review navigation, task detail, list/topology/mine filter, refresh, keyboard and 1440/390px passed; no collaboration writes.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
