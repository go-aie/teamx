// Real Chromium + TeamX HTTP and isolated synthetic Scion CLI credentials.
const {chromium}=require('playwright'),assert=require('node:assert/strict'),path=require('node:path');
(async()=>{
 const [endpoint,encoded,out]=process.argv.slice(2),input=JSON.parse(encoded),browser=await chromium.launch({headless:true});
 try{
  const context=await browser.newContext({viewport:{width:1440,height:1050}}),page=await context.newPage(),errors=[],writes=[],responses=[];
  const logins=[];
  context.on('request',r=>{if(r.url().endsWith('/interactions/login'))logins.push(r.postDataJSON().operation_id);});
  page.setDefaultTimeout(20000);page.on('pageerror',e=>errors.push(e.message));
  context.on('request',r=>{if(/selection-interactions\/(update|submit)$/.test(r.url()))writes.push(r.postDataJSON());});
  context.on('response',r=>{if(/\/platforms\/(scion\/|save|verify)/.test(r.url()))responses.push({path:new URL(r.url()).pathname,status:r.status()});});
  await context.addInitScript(({room,space})=>sessionStorage.setItem(space ? `teamx.space:${space}:teamx.selected-room` : 'teamx.selected-room',JSON.stringify(room)),{room:{room_id:input.room_id,room_instance:input.room_instance},space:input.space_id});
  await page.goto(endpoint+(input.space_id ? `/s/${input.space_id}/` : ''));
  const card=page.locator(`#messages [data-interaction-id="${input.operation_id}"]`),login=card.getByRole('button',{name:'登录并继续',exact:true}),pat=card.locator('.scion-card-login input[type="password"]');
  await pat.waitFor();await login.waitFor();
  const guidance=page.locator(`#platform-interaction-${input.operation_id} .message-text`);
  if(input.guidance){assert.equal(await guidance.locator('strong').textContent(),'Scion');assert.equal(await page.locator(`#platform-interaction-${input.operation_id} .message-content .scion-card-login`).count(),1);}

  assert.equal(await card.locator('.platform-selection-candidates input').count(),0);
  assert.deepEqual(await card.getByRole('button').allTextContents(),input.gate ? ['登录并继续','取消连接','完整设置'] : ['登录并继续','完整设置']);
  const origin=card.getByLabel('Scion 实例地址');
  if(input.enterOrigin)await origin.fill('https://scion.invalid');
  assert.equal(await card.getByRole('link',{name:'查看／创建 PAT ↗'}).getAttribute('href'),'https://scion.invalid/profile?tab=tokens');
  if(out)await page.screenshot({path:path.join(out,'empty-desktop.png'),fullPage:true});
  await page.setViewportSize({width:390,height:844});
  if(out)await page.screenshot({path:path.join(out,'empty-mobile.png'),fullPage:true});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),true);
  await page.setViewportSize({width:320,height:844});await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);assert.equal(await login.isVisible(),true);
  // A draft PAT is a live password control, never part of saved chat history.
  await pat.click();await pat.fill('unsubmitted-pat');assert.equal(await pat.inputValue(),'unsubmitted-pat');await page.reload();await pat.waitFor();
  await page.waitForFunction(()=>document.getElementById('connection')?.textContent==='服务已连接');
  assert.equal(await pat.inputValue(),'');
  if(input.guidance)assert.equal(await guidance.locator('strong').textContent(),'Scion');
  assert.equal(writes.length,0);
  await page.setViewportSize({width:1440,height:1050});
  await page.waitForFunction(()=>!document.getElementById('workspace').inert && !document.getElementById('conversation').inert);
  await pat.click();await pat.fill('draft-before-timezone');
  const originalClock=await card.locator('xpath=ancestor::article').locator('time').getAttribute('title');
  await pat.evaluate(el=>{window.livePAT=el;window.detachedPAT=false;window.patRemovals=[];const row=el.closest('article');window.patObserver=new MutationObserver(records=>{for(const r of records)for(const n of r.removedNodes)if(n===row || n.contains?.(el)){window.detachedPAT=true;window.patRemovals.push({tag:n.tagName,id:n.id,cls:n.className});}});window.patObserver.observe(document.getElementById('messages'),{childList:true,subtree:true});el.dispatchEvent(new CompositionEvent('compositionstart',{bubbles:true,data:'输入中'}));});
  await page.evaluate(async()=>{
    const prefix=location.pathname.startsWith('/s/') ? location.pathname.replace(/\/$/,'') : '';
    const settings=await (await fetch(prefix+'/v1/settings')).json(),rooms=await (await fetch(prefix+'/v1/rooms')).json();
    const response=await fetch(prefix+'/v1/settings/save',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({service_epoch:rooms.service_epoch,caller:{kind:'human',id:rooms.operator},expected_version:settings.settings_version,time_zone:settings.time_zone==='Pacific/Honolulu' ? 'Asia/Shanghai' : 'Pacific/Honolulu'})});
    if(!response.ok)throw Error(await response.text());
  });
  await page.waitForFunction(({id,clock})=>document.getElementById('platform-interaction-'+id).querySelector('time').title!==clock,{id:input.operation_id,clock:originalClock});
  const controlState=await pat.evaluate(el=>({same:el===window.livePAT,focused:document.activeElement===el,detached:window.detachedPAT,active:document.activeElement?.outerHTML.slice(0,120),removals:window.patRemovals}));
  assert.equal(controlState.same && controlState.focused && !controlState.detached,true,JSON.stringify(controlState));
  assert.equal(await pat.inputValue(),'draft-before-timezone');
  await pat.evaluate(el=>{el.dispatchEvent(new CompositionEvent('compositionend',{bubbles:true,data:'输入中'}));window.patObserver.disconnect();});
  if(input.enterOrigin)await origin.fill('https://scion.invalid');
  await pat.click();await pat.fill('alice-pat');assert.equal(await pat.inputValue(),'alice-pat');
  if(input.gate){
    const accepted=page.waitForResponse(r=>r.url().endsWith('/interactions/login'));
    await pat.press('Enter');
    const response=await accepted;
    assert.equal(response.status(),200);
    assert.equal(await pat.inputValue(),'');
    const url=page.url();
    await page.close();
    require('node:fs').writeFileSync(input.gate,'closed');
    const reopened=await context.newPage();
    reopened.on('pageerror',e=>errors.push(e.message));
    await reopened.goto(url);
    await reopened.locator(`#messages [data-interaction-id="${input.operation_id}"][data-status="completed"] .platform-interaction-result summary`).waitFor();
    assert.deepEqual(logins,[input.operation_id]);
    assert.deepEqual(writes,[]);
    assert.deepEqual(responses,[]);
    assert.deepEqual(errors,[]);
    if(out)await reopened.screenshot({path:path.join(out,'completed-desktop.png'),fullPage:true});
    console.log(JSON.stringify({login_requests:logins.length,selection_writes:writes.length,reopened:true}));
    return;
  }
  await pat.evaluate(el=>{window.originalPATControl=el;});await login.click();
  try{await card.locator('.platform-interaction-result summary').waitFor();}catch(error){
   console.error(JSON.stringify({card:await card.textContent(),same_control:await pat.evaluate(el=>el===window.originalPATControl),responses,writes,errors}));throw error;
  }
  assert.equal(await pat.inputValue(),'');
  if(input.guidance)assert.equal(await guidance.locator('strong').textContent(),'Scion');assert.equal(await page.locator('#settings-dialog').evaluate(el=>el.open),false);
  assert.equal(await pat.evaluate(el=>el===window.originalPATControl),true);
  assert.equal(writes.length,2);assert.equal(writes.every(w=>w.operation_id===input.operation_id),true);
  assert.equal(JSON.stringify(writes).includes('alice-pat'),false);
  await page.reload();await card.locator('.platform-interaction-result summary').waitFor();
  if(out)await page.screenshot({path:path.join(out,'completed-desktop.png'),fullPage:true});
  assert.deepEqual(errors,[]);console.log(JSON.stringify({status:'passed',relogin:input.relogin,page_errors:errors,selection_writes:writes.length}));
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
