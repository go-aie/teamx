const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [inputPath,endpoint,phase]=process.argv.slice(2),q=JSON.parse(fs.readFileSync(inputPath)),browser=await chromium.launch({headless:true});
 try{
  const context=await browser.newContext({viewport:{width:1440,height:1000}});
  const login=await context.request.post(endpoint+'/v1/access/login',{headers:{Origin:endpoint},data:{token:fs.readFileSync(q.token_file,'utf8')}});assert.equal(login.status(),200);
  const page=await context.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(90000);
  await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
  if(phase==='create'){
   await page.locator(`[data-room-key*='${q.source.room_instance}'] .room-choice`).click();
   await page.locator('#collaboration-open').click();
   await page.locator('#collaboration-create-advanced summary').click();
   await page.locator('#collaboration-create-form > details > summary').first().click();
   const account=page.locator('#collaboration-account');
   if(await account.isVisible())await account.selectOption(q.account_id);
   else assert.equal(await account.inputValue(),q.account_id);
   await page.locator('#collaboration-name').fill(q.marker);await page.locator('#collaboration-repo').fill(q.repo);await page.locator('#collaboration-root').fill(String(q.epic));
   await page.locator('#collaboration-parallel').fill('2');await page.locator('#collaboration-branches').fill(q.branches.join(','));
   assert.equal(await page.locator('#collaboration-mode').inputValue(),'dispatch');
   await page.locator('#collaboration-preview').click();await page.locator('#collaboration-integration').selectOption(String(q.tasks[2]));
   await page.locator('#collaboration-create-submit').click();
   for(let i=0;i<120;i++){
    if(await page.locator('#collaboration-create-dialog').evaluate(n=>!n.open))break;
    const retry=page.locator('#collaboration-create-retry');if(await retry.isVisible())await retry.click();await page.waitForTimeout(500);
   }
   await page.locator('#collaboration-list').waitFor({state:'visible'});
   const catalog=await page.request.get(endpoint+'/v1/rooms').then(r=>r.json()),rooms=catalog.rooms.filter(r=>r.name===q.marker);assert.equal(rooms.length,1);
   fs.writeFileSync(q.output+'/created-room.json',JSON.stringify(rooms[0],null,2));
  }else{
   const room=JSON.parse(fs.readFileSync(q.output+'/created-room.json'));
   await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();await page.locator('#collaboration-open').click();
   await page.waitForFunction(code=>document.querySelector('#collaboration-final')?.textContent.startsWith(code?'任务及最终目标交付已完成':'任务与集成交付已完成'),phase==='code-delivery');
   assert.match(await page.locator('#collaboration-summary').textContent(),q.multi_device?/已完成 4\/4/:/已完成 3\/3/);
   if(phase==='code-delivery'){
    assert.match(await page.locator('#collaboration-final').textContent(),/main.*c1/s);
    assert.match(await page.locator('#collaboration-final').textContent(),/负责人报告.*不含部署/s);
    assert.equal(await page.locator('#collaboration-code-availability').isVisible(),false);
    await page.locator('#collaboration-list button.collaboration-task').first().click();
    await page.locator('#collaboration-code-records summary').click();
    assert.match(await page.locator('#collaboration-code-facts').innerText(),/c1/);
   }else assert.match(await page.locator('#collaboration-final').textContent(),/目标分支合入／部署未执行/);
  }
  await page.screenshot({path:q.output+'/'+phase+'-desktop.png'});await page.setViewportSize({width:390,height:844});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);await page.screenshot({path:q.output+'/'+phase+'-mobile.png'});
  assert.deepEqual(errors,[]);fs.writeFileSync(q.output+'/'+phase+'-browser.json',JSON.stringify({status:'passed',errors},null,2));
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
