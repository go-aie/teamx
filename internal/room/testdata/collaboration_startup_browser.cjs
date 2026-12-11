const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const errors=[];
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}});page.setDefaultTimeout(20000);page.on('pageerror',e=>errors.push(e.message));
  const failures=[];page.on('response',async response=>{if(response.status()>=400)failures.push(`${response.status()} ${new URL(response.url()).pathname} ${(await response.text()).slice(0,500)}`);});
  await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'}).catch(async error=>{throw new Error(error.message+'\n'+errors.join('\n')+'\n'+failures.join('\n')+'\n'+await page.locator('#app-loading-status').innerText());});
  await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();
  const card=page.locator('.collaboration-startup-card');await card.waitFor({state:'visible'});
  assert.match(await card.innerText(),/Review.*专属 Epic/);assert.match(await card.innerText(),/main.*由你确认/);
  for(const width of [1440,390]){
   await page.setViewportSize({width,height:width<640?844:1000});
   await card.locator('summary').click();
   await card.getByLabel('最终目标分支').fill('main');
   assert.equal(await card.evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
   const box=await card.boundingBox();assert.ok(box.x>=0 && box.x+box.width<=width+1,JSON.stringify(box));
   if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({path:path.join(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,`startup-${width}.png`)});}
   await card.locator('summary').click();
  }
  await card.getByRole('button',{name:'开始协作',exact:true}).click();
  await page.waitForFunction(()=>[...document.querySelectorAll('.collaboration-startup-card [role="status"]')].some(n=>/code_policy_unsupported|原子保护|target_protection_unsupported/.test(n.textContent)));
  assert.equal(await card.getByRole('button',{name:'进入协作',exact:true}).isVisible(),false);
  await card.getByRole('button',{name:'取消',exact:true}).click();await page.waitForFunction(()=>document.querySelector('.collaboration-startup-card h3')?.textContent==='已取消协作启动');
  await page.reload();await page.locator('#app-loading').waitFor({state:'hidden'});await card.waitFor({state:'visible'});
  assert.equal(await card.locator('h3').innerText(),'已取消协作启动');assert.equal(await card.getByRole('button',{name:'开始协作',exact:true}).isVisible(),false);
  assert.deepEqual(errors,[]);console.log('Startup card: authenticated source timeline, human choices, real capability refusal, cancellation/reload, desktop and 390px wrapping passed. Synthetic provider responses; no native writes.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
