const {chromium}=require('playwright'),assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path');
(async()=>{
 const [endpoint,encoded,out]=process.argv.slice(2),input=JSON.parse(encoded),browser=await chromium.launch({headless:true});
 let debugPage;const observed=[];
 try{
  if(out)fs.mkdirSync(out,{recursive:true});
  const context=await browser.newContext({viewport:{width:1440,height:1050}}),page=await context.newPage(),errors=[];
  debugPage=page;page.on('response',async response=>{if(!response.url().includes('/v1/platform/notifications?'))return;try{const data=await response.json();observed.push((data.subscriptions||[]).map(v=>({id:v.subscription_id,workspace:v.workspace})));}catch{}});page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(15000);
  await context.addInitScript(room=>sessionStorage.setItem('teamx.selected-room',JSON.stringify(room)),{room_id:input.room_id,room_instance:input.room_instance});
  await page.goto(endpoint);
  await require('./conversation_details.cjs').toggleConversationDetails(page);
  if(!await page.locator('#agent-tab-platforms').isVisible())await page.locator('.member-summary').first().click();await page.locator('#agent-tab-platforms').click();await page.locator('#member-notification-add-toggle').click();
  const option=page.locator(`#member-notification-add-options [data-platform-id="${input.platform_id}"]`);await option.hover();await option.locator('[data-action="settings"]').click();
  await page.locator('#scion-repository-summary').click();await page.locator('#scion-repository-options input[value="Owner/repo"]').check();
  await page.locator('#scion-workspace-option').waitFor();assert.equal(await page.locator('#scion-workspace-enabled').isChecked(),true);assert.match(await page.locator('#scion-workspace-help').textContent(),/所有 Agent/);
  if(out)await page.screenshot({path:path.join(out,'manual-workspace-desktop.png')});
  await page.setViewportSize({width:390,height:844});
  // A viewport-mode change returns auxiliary panels to the conversation. Open
  // the same member detail through the mobile navigation before submitting.
  await page.locator('#room-menu-label').click();await page.locator('#conversation-open-details').click();if(!await page.locator('#agent-tab-platforms').isVisible())await page.locator('.member-summary').first().click();await page.locator('#agent-tab-platforms').click();if(!await option.isVisible())await page.locator('#member-notification-add-toggle').click();await option.hover();await option.locator('[data-action="settings"]').click();
  await page.locator('#scion-workspace-option').waitFor();assert.equal(await page.locator('#scion-workspace-enabled').isChecked(),true);assert.equal(await page.locator('#scion-repository-summary').textContent(),'Owner/repo');assert.equal(await page.locator('#notification-detail').evaluate(e=>e.scrollWidth>e.clientWidth+1),false);
  if(out)await page.screenshot({path:path.join(out,'manual-workspace-mobile.png')});
  let response;
  try{[response]=await Promise.all([page.waitForResponse(r=>r.url().endsWith('/v1/platform/notifications/configure')),page.locator('#scion-save').click()]);}
  catch(error){if(out)await page.screenshot({path:path.join(out,'manual-workspace-error.png')});throw Error(error.message+'; disabled='+await page.locator('#scion-save').isDisabled()+'; error='+await page.locator('#scion-error').textContent()+'; page_errors='+JSON.stringify(errors));}
  assert.equal(response.status(),200,await response.text());const result=await response.json();assert.ok(result.workspace?.operation_id);
  await page.waitForFunction(async({endpoint,input,operation})=>{
   const catalog=await fetch(endpoint+'/v1/rooms').then(r=>r.json());
   const q=new URLSearchParams({service_epoch:catalog.service_epoch,caller_id:catalog.operator,room_id:input.room_id,room_instance:input.room_instance,operation_id:operation});
   const status=await fetch(endpoint+'/v1/workspace?'+q).then(r=>r.json());
   if(status.operation?.status==='failed')throw Error(JSON.stringify(status.operation));
   const room=catalog.rooms.find(r=>r.room_id===input.room_id && r.room_instance===input.room_instance);return status.operation?.status==='completed' && !!room?.service && !room.busy && room.runtime_status==='ready';
  },{endpoint,input,operation:result.workspace.operation_id});
  await page.setViewportSize({width:1440,height:1050});await page.reload();
  // Workspace switches fence and close old detail views. Re-enter through the
  // current member after the catalog and workspace observations reconcile.
  const deadline=Date.now()+15000;let opened=false,lastError;
  while(Date.now()<deadline && !opened){
   try{
    if(!await page.locator('#agent-tab-platforms').isVisible())await page.locator('.member-summary:not(:disabled)').first().click({timeout:1000});
    await page.locator('#agent-tab-platforms').click({timeout:1000});
    await page.getByRole('button',{name:'编辑 Scion 的通知设置',exact:true}).click({timeout:1000});
    await page.waitForFunction(()=>document.getElementById('notification-detail').open && !document.getElementById('notification-panel-workitems').hidden && document.getElementById('scion-workspace-status').textContent==='已设为工作仓库。',undefined,{timeout:1500});opened=true;
   }catch(error){lastError=error;}
  }
  if(!opened)throw lastError;
  assert.equal(await page.locator('#scion-workspace-option').isVisible(),false);
  if(out)await page.screenshot({path:path.join(out,'manual-workspace-completed.png')});
  assert.deepEqual(errors,[]);console.log(JSON.stringify({browser:'Chromium',real_teamx:true,native_fixture:true,manual:true,default_checked:true,desktop:true,mobile:true,workspace_completed:true,reload:true,page_errors:errors}));
 }catch(error){if(debugPage)console.error('workspace_text='+await debugPage.locator('#scion-workspace-status').textContent()+'; observations='+JSON.stringify(observed));if(out && debugPage)await debugPage.screenshot({path:path.join(out,'manual-workspace-navigation-error.png')});throw error;}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
