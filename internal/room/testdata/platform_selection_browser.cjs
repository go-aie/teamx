// Real Chromium + TeamX HTTP, synthetic official Feishu CLI in the Go harness.
const {chromium}=require('playwright'),assert=require('node:assert/strict'),{mkdir}=require('node:fs/promises'),{join}=require('node:path');
(async()=>{
 const [endpoint,accountID,groupID,platformID,room]=process.argv.slice(2),browser=await chromium.launch({headless:true});
 const artifacts=process.env.TEAMX_SELECTION_BROWSER_ARTIFACTS;
 if(artifacts)await mkdir(artifacts,{recursive:true});
 try {
  const context=await browser.newContext({viewport:{width:1440,height:1100}}),page=await context.newPage(),errors=[];
  page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(12000);
  const catalog=await (await fetch(endpoint+'/v1/rooms')).json(),current=catalog.rooms.find(r=>r.room_instance===room);
  await context.addInitScript(selection=>sessionStorage.setItem('teamx.selected-room',JSON.stringify(selection)),{room_id:current.room_id,room_instance:room});
  await page.goto(endpoint);
  if(current.is_direct){
   await page.locator('#room-list [data-direct="true"] .room-choice[aria-current="true"]').waitFor();
   assert.equal(catalog.default_assistant.room_instance,room);
   await require('./conversation_details.cjs').toggleConversationDetails(page);
   assert.equal(await page.locator('#member-list-view').isVisible(),false);
   await page.locator('#agent-tab-platforms').waitFor();
  }
  const account=page.locator(`#messages [data-interaction-id="${accountID}"]`),group=page.locator(`#messages [data-interaction-id="${groupID}"]`);
  try {await account.waitFor();} catch(error) {console.error(JSON.stringify({operator:catalog.operator,current,body:await page.locator('body').innerText(),errors}));throw error;}await account.locator('.platform-selection-candidates label').first().waitFor();
  if(artifacts)await page.screenshot({path:join(artifacts,'forms.png'),fullPage:true,animations:'disabled'});
  assert.equal(await account.locator('.platform-selection-candidates label').count(),2);
  await account.locator('.platform-selection-candidates input').first().check();await account.getByRole('button',{name:'提交选择',exact:true}).click();
  await account.locator('.platform-interaction-result summary').waitFor();
  await group.locator('.platform-selection-fields input').fill('产品');
  const searched=page.waitForResponse(r=>r.url().endsWith('/v1/platforms/selection-interactions/candidates') && r.request().postDataJSON().operation_id===groupID && r.request().postDataJSON().query==='产品');
  await group.getByRole('button',{name:'搜索',exact:true}).click();await searched;
  await group.locator('.platform-selection-candidates input[value="oc_group_two"]').waitFor();
  await group.getByRole('button',{name:'加载更多',exact:true}).click();await group.locator('.platform-selection-candidates input[value="oc_group_three"]').waitFor();
  // Dirty input/focus/node identity survives a new real Room message and polling.
  const query=group.locator('.platform-selection-fields input');await query.fill('本地输入');await query.focus();
  await group.evaluate(el=>{window.originalSelectionCard=el;window.originalSelectionInput=el.querySelector('.platform-selection-fields input');});
  await page.evaluate(async({service,operator})=>{const response=await fetch('/v1/send',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({...service,caller:{kind:'human',id:operator},client_message_id:'selection-browser-new-message',text:'正在选择群聊'})});if(!response.ok)throw Error(await response.text());},{service:current.service,operator:catalog.operator});
  await page.locator('#messages').getByText('正在选择群聊',{exact:true}).waitFor();
  assert.equal(await group.evaluate(el=>el===window.originalSelectionCard && el.querySelector('.platform-selection-fields input')===window.originalSelectionInput && document.activeElement===window.originalSelectionInput),true);
  assert.equal(await query.inputValue(),'本地输入');
  await group.locator('.platform-selection-candidates input[value="oc_group_one"]').check();
  // Global settings show shared platforms and leave the conversation selection intact.
  await group.getByRole('button',{name:'完整设置',exact:true}).click();await page.locator("#platforms-list-view").waitFor({state:"visible"});assert.equal(await page.locator("#settings-dialog [data-interaction-id]").count(),0);await page.locator('#close-settings').click();
  if(current.is_direct){
   assert.equal(await page.locator('#member-list-view').isVisible(),false);
   assert.equal(await page.locator('#activity-dialog').evaluate(el=>el.open),true);
  }
  // Read a later message while another tab completes the tall group form.
  // The first tab must preserve that message's viewport position after collapse.
  const anchorSeq=await page.evaluate(async({service,operator})=>{
    const prefix=location.pathname.startsWith('/s/') ? location.pathname.replace(/\/$/,'') : '';
    let last;
    for(let i=0;i<16;i++) {
      const response=await fetch(prefix+'/v1/send',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({...service,caller:{kind:'human',id:operator},client_message_id:'card-scroll-'+i,text:`阅读位置样本 ${i} `+'保留阅读位置。'.repeat(50)})});
      if(!response.ok)throw Error(await response.text());last=await response.json();
    }
    return last.seq-12;
  },{service:current.service,operator:catalog.operator});
  await page.locator('#message-'+(anchorSeq+12)).waitFor();
  await page.evaluate(()=>Promise.all(document.getElementById('messages').getAnimations({subtree:true}).map(animation=>animation.finished.catch(()=>{}))));
  const anchor=page.locator('#message-'+anchorSeq);await anchor.waitFor();
  await anchor.evaluate(el=>{const root=document.getElementById('timeline');root.scrollTop+=el.getBoundingClientRect().top-root.getBoundingClientRect().top-24;});
  const anchorTop=await anchor.evaluate(el=>el.getBoundingClientRect().top);
  assert.ok(await page.locator("#timeline").evaluate(el=>el.scrollHeight-el.scrollTop-el.clientHeight)>90,"the reader is away from the bottom");
  const second=await context.newPage();await second.goto(endpoint);
  const other=second.locator(`#messages [data-interaction-id="${groupID}"]`);
  await other.locator('.platform-selection-candidates input[value="oc_group_two"]').check();
  await other.getByRole('button',{name:'提交选择',exact:true}).click();await other.locator('.platform-interaction-result summary').waitFor();
  await page.bringToFront();await group.locator('.platform-interaction-result summary').waitFor();
  await page.evaluate(()=>Promise.all(document.getElementById('messages').getAnimations({subtree:true}).map(animation=>animation.finished.catch(()=>{}))));
  const restoredTop=await anchor.evaluate(el=>el.getBoundingClientRect().top);
  assert.ok(Math.abs(restoredTop-anchorTop)<3,`collapsing an earlier card preserves the current message anchor: ${anchorTop} -> ${restoredTop}`);
  // A stale tab cannot replace the immutable submitted target.
  const stale=await page.evaluate(async({service,operator,id})=>{const r=await fetch('/v1/platforms/selection-interactions/submit',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({...service,caller:{kind:'human',id:operator},operation_id:id,version:1})});return r.status;},{service:current.service,operator:catalog.operator,id:groupID});assert.equal(stale,409);
  await page.reload();await group.locator('.platform-interaction-result summary').waitFor();
  assert.match(await group.textContent(),/已选 1 个群/);
  if(artifacts)await page.screenshot({path:join(artifacts,'selected.png'),fullPage:true,animations:'disabled'});
  await page.setViewportSize({width:390,height:844});
  if(artifacts)await page.screenshot({path:join(artifacts,'mobile.png'),fullPage:true,animations:'disabled'});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),true);
  await page.setViewportSize({width:320,height:844});await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);
  assert.equal(await group.evaluate(el=>el.scrollWidth<=el.clientWidth+1),true);
  assert.deepEqual(errors,[]);console.log('Chromium: account/group choices, pagination, stable input/focus, settings return, stale tab, refresh and mobile passed.');
 } finally {await browser.close();}
})().catch(error=>{console.error(error);process.exitCode=1;});
