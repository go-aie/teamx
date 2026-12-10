const {chromium}=require('playwright');
const assert=require('node:assert/strict');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),source=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
 const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[];
 page.on('pageerror',e=>errors.push(e.message));page.on('response',async r=>{if(r.url().includes('/v1/collaboration/')&&r.status()>=400)console.log(r.status(),r.url(),await r.text());});page.setDefaultTimeout(20000);
 const requests=[];page.on('request',r=>{if(r.url().includes('/v1/collaboration/'))requests.push({path:new URL(r.url()).pathname,url:r.url(),body:r.postDataJSON()});});
 await page.goto(endpoint);
 await page.locator(`[data-room-key*='${source.room_instance}'] .room-choice`).click();
 await page.locator('#collaboration-open').click();
 assert.equal(await page.locator('#collaboration-team').inputValue(),'');
 assert.equal(await page.locator('#collaboration-lead').isVisible(),false);
 assert.equal(await page.locator('#collaboration-create-advanced').getAttribute('open'),null);
 async function shot(name){if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){await page.waitForFunction(()=>{const el=document.querySelector('#collaboration-create-dialog');return !el.open||getComputedStyle(el).opacity==='1';});const fs=require('node:fs');fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({animations:'disabled',path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+'/'+name+'.png'});}}
 await shot('create-desktop');
 await page.setViewportSize({width:390,height:844});await shot('create-phone');
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await page.setViewportSize({width:1440,height:1000});
 await page.locator('#collaboration-create-advanced summary').click();
 await page.locator('#collaboration-create-form > details > summary').first().click();
 await page.locator('#collaboration-mode').selectOption('single');
 await page.locator('#collaboration-name').fill('C4a 单任务浏览器');
 await page.locator('#collaboration-repo').fill('fixture');await page.locator('#collaboration-find-repositories').click();
 await page.locator('#collaboration-repositories button').filter({hasText:'fixture/repo'}).click().catch(async e=>{console.log('REPOSITORY_STATUS',await page.locator('#collaboration-repository-status').textContent());throw e;});await page.locator('#collaboration-root').fill('1');
 await page.locator('#collaboration-preview').click();await page.locator('#collaboration-first-task').waitFor();
 let lostCreate=false;
 await page.route('**/v1/collaboration/create',async route=>{const response=await route.fetch();if(!lostCreate){lostCreate=true;await route.abort('failed');}else await route.fulfill({response});});
 await page.locator('#collaboration-create-submit').click();
 // Workspace is asynchronous. Explicit reconciliation always uses the original intent.
 for(let i=0;i<10;i++){
  const done=await page.locator('#collaboration-create-dialog').evaluate(n=>!n.open);if(done)break;
  if(await page.locator('#collaboration-create-retry').isVisible()){try{await page.locator('#collaboration-create-retry').click({timeout:1000});}catch(e){if(await page.locator('#collaboration-create-dialog').evaluate(n=>n.open))throw e;}}
  await page.waitForTimeout(300);
 }
 await page.locator('#collaboration-detail').waitFor({state:'visible'});
 await page.waitForFunction(()=>document.querySelector('#collaboration-status')?.textContent.includes('执行中'));assert.match(await page.locator('#collaboration-status').textContent(),/执行中/);
 const start=requests.find(r=>r.path.endsWith('/start'));
 const checkpoint=await page.request.post(start.url.replace(/start$/,'checkpoint'),{headers:{Origin:endpoint},data:{...start.body,operation_id:'browser-progress',checkpoint:{stage:'test',progress:'浏览器验证业务进展'}}});
 assert.equal(checkpoint.status(),200);
 await page.waitForFunction(()=>document.querySelector('#collaboration-progress')?.textContent==='浏览器验证业务进展');
 assert.equal(lostCreate,true);
 const catalog=await page.request.get(start.url.replace(/collaboration\/start$/,'rooms')).then(r=>r.json());
 const created=catalog.rooms.filter(r=>r.name==='C4a 单任务浏览器');assert.equal(created.length,1);
 let lostSupplement=false;
 await page.route('**/v1/collaboration/message',async route=>{const response=await route.fetch();if(!lostSupplement){lostSupplement=true;await route.abort('failed');}else await route.fulfill({response});});
 await page.locator('#collaboration-input').fill('仅当前任务的补充');await page.locator('#collaboration-send').click();
 await page.locator('#collaboration-retry').waitFor();
 const sentBefore=requests.filter(r=>r.path.endsWith('/message')).length;
 await page.locator('#collaboration-input').fill('保留新编辑，不重发旧正文');await page.locator('#collaboration-send').click();
 assert.equal(requests.filter(r=>r.path.endsWith('/message')).length,sentBefore);
 await page.locator('#collaboration-retry').click();
 await page.locator('#collaboration-retry').waitFor({state:'detached'});
 assert.equal(await page.locator('#collaboration-input').inputValue(),'保留新编辑，不重发旧正文');
 await page.locator('#collaboration-messages').getByText('仅当前任务的补充',{exact:false}).waitFor();
 assert.equal(await page.locator('#messages').getByText('仅当前任务的补充',{exact:false}).count(),0);
 assert.match(await page.locator('#collaboration-messages').textContent(),/已保存／待读取/);
 await page.locator('#collaboration-input').fill('保留任务草稿');
 if(!await page.locator('#collaboration-toggle-task').isVisible())await page.locator('#collaboration-task-controls summary').click();await page.locator('#collaboration-toggle-task').click();
 await page.waitForFunction(()=>document.querySelector('#collaboration-toggle-task')?.textContent==='继续任务');
 if(!await page.locator('#collaboration-toggle-task').isVisible())await page.locator('#collaboration-task-controls summary').click();await page.locator('#collaboration-toggle-task').click();
 await page.waitForFunction(()=>document.querySelector('#collaboration-toggle-task')?.textContent==='暂停任务');
 await page.locator('#collaboration-activity').click();await page.locator('#activity-dialog').waitFor({state:'visible'});
 await page.locator('#close-activity').click();await page.locator('#collaboration-detail').waitFor({state:'visible'});
 assert.equal(await page.locator('#collaboration-input').inputValue(),'保留任务草稿');
 await page.locator('#collaboration-close').click();await page.locator('#collaboration-open').click();
 if(await page.locator('#collaboration-list').isVisible())await page.locator('#collaboration-list button.collaboration-task').first().click();
 assert.equal(await page.locator('#collaboration-input').inputValue(),'保留任务草稿');
 await page.context().setOffline(true);await page.waitForTimeout(500);
 await page.context().setOffline(false);await page.waitForTimeout(1500);
 await page.reload();await page.locator('#collaboration-open').click();if(await page.locator('#collaboration-list').isVisible())await page.locator('#collaboration-list button.collaboration-task').first().click();
 assert.equal(await page.locator('#collaboration-input').inputValue(),'保留任务草稿');
 if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){const fs=require('node:fs');fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({animations:'disabled',path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+'/single-task-desktop.png'});}
 await page.setViewportSize({width:390,height:844});
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){const fs=require('node:fs');fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({animations:'disabled',path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+'/single-task-phone.png'});}
 if(!await page.locator('#collaboration-stop-task').isVisible())await page.locator('#collaboration-task-controls summary').click();await page.locator('#collaboration-stop-task').click();
 await page.waitForFunction(()=>document.querySelector('#collaboration-status')?.textContent.includes('已归档')).catch(async e=>{throw new Error(e.message+'; UI: '+await page.locator('#collaboration-error').textContent()+'; status: '+await page.locator('#collaboration-status').textContent());});
 assert.equal(await page.locator('#collaboration-toggle-task').count(),0);
 const calls=requests.filter(r=>r.path.endsWith('/start'));assert.equal(new Set(calls.map(r=>r.body.operation_id)).size,1);
 assert.deepEqual(errors,[]);
 console.log('C4a: create, workspace, start, directed supplement, pause/continue, activity, re-entry, reconnect, phone and stop/archive passed');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
