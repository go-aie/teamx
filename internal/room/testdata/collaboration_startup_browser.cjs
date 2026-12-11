const {chromium}=require('../../../packaging/verifier/node_modules/playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const errors=[],writes=[];
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}});page.setDefaultTimeout(20000);page.on('pageerror',e=>errors.push(e.message));
  page.on('request',r=>{if(new URL(r.url()).pathname.includes('/v1/collaboration/startup-'))writes.push({path:new URL(r.url()).pathname,body:r.postDataJSON()});});
  await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
  await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();
  const card=page.locator('.collaboration-startup-card'),choices=card.getByRole('group',{name:'子任务合入方式'});
  const reviewed=choices.getByRole('radio',{name:/评审后合入/}),automatic=choices.getByRole('radio',{name:/自动合入/});
  await card.waitFor({state:'visible'});
  assert.equal(await card.locator('details').getAttribute('open'),null);
  assert.equal(await choices.isVisible(),true);assert.match(await card.innerText(),/main.*由你确认/);
  const legacy=fixture.variant==='legacy',originalMode=fixture.variant==='explicit_auto'?'auto':'lead_review';
  assert.equal(await automatic.isChecked(),originalMode==='auto');
  if(legacy){assert.equal(await automatic.isDisabled(),true);assert.equal(await reviewed.isDisabled(),true);assert.match(await choices.innerText(),/旧启动卡片.*评审后合入/);}
  for(const width of [1440,390]){
   await page.setViewportSize({width,height:width<640?844:1000});
   if(!legacy){
    await reviewed.focus();await page.keyboard.press('ArrowRight');assert.equal(await automatic.isChecked(),true);
    await page.keyboard.press('ArrowLeft');assert.equal(await reviewed.isChecked(),true);
    await automatic.check();
   }
   assert.equal(await card.evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
   const box=await card.boundingBox();assert.ok(box.x>=0 && box.x+box.width<=width+1,JSON.stringify(box));
   if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({path:path.join(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,`startup-${fixture.variant}-${width}.png`)});}
  }
  const confirm=async()=>{
   const result=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/v1/collaboration/startup-confirm'));
   await card.getByRole('button',{name:'开始协作',exact:true}).click();
   const response=await result;assert.equal(response.status(),409);
   const report=await response.json();assert.equal(report.code,'code_policy_unsupported');assert.equal(report.outcome,'not_applied');
   if(!legacy)assert.ok(report.code_preflight.missing.includes('automatic_subtask_merge_unavailable'));
   await page.waitForFunction(expected=>[...document.querySelectorAll('.collaboration-startup-card [role="status"]')].some(n=>n.textContent.includes(expected)),legacy?'尚未开始协作':'自动合入暂不可用');
   await card.getByRole('button',{name:'开始协作',exact:true}).waitFor({state:'visible'});
   assert.equal(await card.getByRole('button',{name:'进入协作',exact:true}).isVisible(),false);
  };
  await confirm();await confirm();
  assert.equal(writes.length,2);assert.deepEqual(writes[0],writes[1]);assert.equal(writes[0].body.operation_id,fixture.operation_id);
  if(legacy)assert.equal('subtask_merge_mode' in writes[0].body,false);else assert.equal(writes[0].body.subtask_merge_mode,'auto');
  await page.reload();await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();await card.waitFor({state:'visible'});
  assert.equal(await automatic.isChecked(),originalMode==='auto','reload must restore the saved intent, not an unaccepted edit');
  assert.equal(await card.locator('details').getAttribute('open'),null);
  if(!legacy){
   await card.locator('summary').click();
   for(const mode of ['non_code','task_branch']){
    await card.getByLabel('交付方式').selectOption(mode);assert.equal(await choices.isVisible(),false);
   }
   await card.getByLabel('交付方式').selectOption('code');assert.equal(await choices.isVisible(),true);
  }
  await card.getByRole('button',{name:'取消',exact:true}).click();await page.waitForFunction(()=>document.querySelector('.collaboration-startup-card h3')?.textContent==='已取消协作启动');
  assert.equal(writes.length,3);assert.ok(writes[2].path.endsWith('/startup-cancel'));assert.equal('subtask_merge_mode' in writes[2].body,false);
  await page.reload();await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();await card.waitFor({state:'visible'});
  assert.equal(await card.locator('h3').innerText(),'已取消协作启动');assert.equal(await card.getByRole('button',{name:'开始协作',exact:true}).isVisible(),false);
  assert.deepEqual(errors,[]);console.log(`Startup ${fixture.variant}: actual HTTP preflight refusal, stable ID/version retry, saved selection reload, cancellation, desktop/390px and native keyboard choices passed. Synthetic provider facts; no native writes.`);
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
