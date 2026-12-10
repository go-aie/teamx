const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
(async()=>{
 const [endpoint,raw,nativeDir,out,mode]=process.argv.slice(2),source=JSON.parse(raw);
 fs.mkdirSync(out,{recursive:false,mode:0o700});
 const browser=await chromium.launch({headless:true});
 const report={status:'failed',mode,platform:'synthetic Scion',model:'controlled backend'};
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[],creates=[];
  page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(20000);
  page.on('request',r=>{if(r.url().endsWith('/v1/collaboration/create'))creates.push(r.postDataJSON());});
  await page.goto(endpoint);
  await page.locator(`[data-room-key*='${source.room_instance}'] .room-choice`).click();
  await page.locator('#collaboration-open').click();
  await page.locator('#collaboration-create-advanced summary').click();
  await page.locator('#collaboration-create-form > details > summary').first().click();
  await page.locator('#collaboration-mode').selectOption('single');
  await page.locator('#collaboration-name').fill('协作链路验收 '+mode);
  await page.locator('#collaboration-repo').fill('fixture');await page.locator('#collaboration-find-repositories').click();
  await page.locator('#collaboration-repositories button').filter({hasText:'fixture/repo'}).click();
  await page.locator('#collaboration-root').fill('1');
  const previewResponse=page.waitForResponse(r=>r.url().endsWith('/v1/collaboration/preview'));
  await page.locator('#collaboration-preview').click();await page.locator('#collaboration-first-task').waitFor();
  const preview=await (await previewResponse).json();
  assert.equal(preview.task_readiness,'ready');assert.equal(preview.repository_readiness.status,mode==='empty'?'blocked':'ready');
  if(mode==='empty')assert.equal(preview.repository_readiness.blocker.reason,'repository_empty');
  const directory=await page.request.get(endpoint+'/v1/spaces').then(r=>r.json());
  const roomsURL=endpoint+'/s/'+directory.default_space_id+'/v1/rooms';
  const catalog=()=>page.request.get(roomsURL).then(r=>r.json());
  const before=await catalog();
  const read=name=>fs.existsSync(path.join(nativeDir,name))?fs.readFileSync(path.join(nativeDir,name),'utf8'):'';
  const clones=read('clones'),claims=read('task-calls');
  let lost=false;
  await page.route('**/v1/collaboration/create',async route=>{
   const response=await route.fetch();
   if(response.ok()&&!lost){lost=true;await route.abort('failed');}else await route.fulfill({response});
  });
  if(mode==='empty'){
   const failure=page.waitForResponse(r=>r.url().endsWith('/v1/collaboration/create'));
   await page.locator('#collaboration-create-submit').click();
   const response=await failure;assert.equal(response.status(),409);
   assert.equal((await response.json()).reason,'repository_empty');
   await page.locator('#collaboration-create-retry').waitFor();
   assert.equal((await catalog()).rooms.length,before.rooms.length);
   assert.equal(read('clones'),clones);assert.equal(read('task-calls'),claims);
   report.empty_created_no_room_workspace_or_claim=true;
   await page.screenshot({animations:'disabled',path:path.join(out,'blocked-desktop.png')});
   // An explicit test-only action establishes the synthetic baseline. Neither
   // the application nor its fixture silently initializes an empty repository.
   fs.writeFileSync(path.join(nativeDir,'mode'),'ok',{mode:0o600});
   await page.locator('#collaboration-create-retry').click();
  }else await page.locator('#collaboration-create-submit').click();
  for(let i=0;i<20;i++){
   if(await page.locator('#collaboration-create-dialog').evaluate(n=>!n.open))break;
   if(await page.locator('#collaboration-create-retry').isVisible())await page.locator('#collaboration-create-retry').click();
   await page.waitForTimeout(300);
  }
  assert.equal(lost,true);
  await page.locator('#collaboration-detail').waitFor({state:'visible'});
  await page.waitForFunction(()=>document.querySelector('#collaboration-status')?.textContent.includes('执行中'));assert.match(await page.locator('#collaboration-status').textContent(),/执行中/);
  await page.waitForFunction(()=>document.querySelector('#collaboration-title')?.textContent==='Fixture task');
  const after=await catalog();assert.equal(after.rooms.length,before.rooms.length+1);
  assert.equal(new Set(creates.map(q=>q.create_id)).size,1);
  assert.ok(creates.length>=2);for(const q of creates)assert.deepEqual(q,creates[0]);
  await page.screenshot({animations:'disabled',path:path.join(out,'recovered-desktop.png')});
  await page.setViewportSize({width:390,height:844});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  await page.screenshot({animations:'disabled',path:path.join(out,'recovered-phone.png')});
  if(!await page.locator('#collaboration-stop-task').isVisible())await page.locator('#collaboration-task-controls summary').click();await page.locator('#collaboration-stop-task').click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-status')?.textContent.includes('已归档'));
  assert.deepEqual(errors,[]);
  Object.assign(report,{status:'passed',response_lost:true,same_create_id_and_input:true,rooms_added:1,stop_settled:true});
 }finally{
  fs.writeFileSync(path.join(out,'report.json'),JSON.stringify(report,null,2),{mode:0o600});await browser.close();
 }
 console.log(JSON.stringify(report));
})().catch(e=>{console.error(e);process.exit(1)});
