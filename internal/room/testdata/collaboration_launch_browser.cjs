const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const conversation=require('./collaboration_browser_launch.cjs');
(async()=>{
 const [endpoint,raw,nativeDir,out,mode]=process.argv.slice(2),fixture=JSON.parse(raw);
 fs.mkdirSync(out,{recursive:false,mode:0o700});
 const browser=await chromium.launch({headless:true});
 const report={status:'failed',mode,platform:'synthetic Scion',model:'controlled backend'};
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[];
  page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(20000);
  await conversation.sourceEntry(page,endpoint,fixture);
  assert.equal(fixture.plan.task_readiness,'ready');
  assert.equal(fixture.plan.repository_readiness.status,'ready');
  if(mode==='empty'){assert.equal(fixture.empty_checked,true);report.empty_created_no_room_workspace_or_claim=true;}
  const launched=fixture.launched;
  await conversation.enter(page,launched);
  await page.locator('#collaboration-list button.collaboration-task').first().click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-status')?.textContent.includes('执行中'));
  await page.waitForFunction(()=>document.querySelector('#collaboration-title')?.textContent==='Fixture task');
  await page.screenshot({animations:'disabled',path:path.join(out,'recovered-desktop.png')});
  await page.setViewportSize({width:390,height:844});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  await page.screenshot({animations:'disabled',path:path.join(out,'recovered-phone.png')});
  if(!await page.locator('#collaboration-stop-task').isVisible())await page.locator('#collaboration-task-controls summary').click();await page.locator('#collaboration-stop-task').click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-execution-meta')?.textContent.includes('已归档'));
  assert.deepEqual(errors,[]);
  Object.assign(report,{status:'passed',response_discarded:true,same_launch_id_and_input:true,rooms_added:1,stop_settled:true});
 }finally{
  fs.writeFileSync(path.join(out,'report.json'),JSON.stringify(report,null,2),{mode:0o600});await browser.close();
 }
 console.log(JSON.stringify(report));
})().catch(e=>{console.error(e);process.exit(1)});
