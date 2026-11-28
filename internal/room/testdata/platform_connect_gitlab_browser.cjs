// Real Chromium + TeamX HTTP/CLI; simulated remote authorization only.
const {chromium}=require('playwright'),assert=require('node:assert/strict'),{mkdir}=require('node:fs/promises'),{join}=require('node:path');
(async()=>{
 const [endpoint,id,room,origin,firstApplication,samePage]=process.argv.slice(2),browser=await chromium.launch({headless:true}),artifacts=process.env.TEAMX_CONNECT_BROWSER_ARTIFACTS;
 if(artifacts)await mkdir(artifacts,{recursive:true});
 try {
  const context=await browser.newContext({viewport:{width:1440,height:1000}}),page=await context.newPage(),errors=[];
  page.on('pageerror',error=>errors.push(error.message));page.setDefaultTimeout(15000);
  await context.route(origin+'/oauth/authorize?**',route=>{
   const u=new URL(route.request().url()),callback=new URL(endpoint+'/v1/platforms/gitlab/callback');callback.searchParams.set('state',u.searchParams.get('state'));callback.searchParams.set('code','browser-fixture');
   return route.fulfill({contentType:'text/html',body:`<!doctype html><title>Simulated GitLab OAuth</title><a href="${callback.href.replaceAll('&','&amp;')}">Authorize fixture</a>`});
  });
  const catalog=await(await fetch(endpoint+'/v1/rooms')).json(),current=catalog.rooms.find(r=>r.room_instance===room);
  await context.addInitScript(selection=>sessionStorage.setItem('teamx.selected-room',JSON.stringify(selection)),{room_id:current.room_id,room_instance:room});
  await page.goto(endpoint);
  const card=page.locator(`#messages [data-interaction-id="${id}"]`),link=card.locator('.platform-connect-authorize');
  try {await card.waitFor();} catch(error) {console.error(JSON.stringify({body:await page.locator('body').innerText(),errors}));throw error;}
  const control=name=>card.locator(`[id="gitlab-${id}-${name}"]`);
  async function sameActionRow(primary) {
   const cancel=card.getByRole('button',{name:'取消连接',exact:true});
   assert.equal(await primary.evaluate((el,other)=>el.parentElement===document.querySelector(other).parentElement,`[data-interaction-id="${id}"] .platform-connect-actions button.text-button`),true);
   const [a,b]=await Promise.all([primary.boundingBox(),cancel.boundingBox()]);assert.ok(Math.abs(a.y-b.y)<2,'primary and cancel actions should share a row');
  }
  async function sharedFormStyle(root) {
   const field=root.locator('.gitlab-scopes'),labels=field.locator('label');
   assert.equal(await field.evaluate(el=>getComputedStyle(el).display),'flex');
   const [a,b]=await Promise.all([labels.nth(0).boundingBox(),labels.nth(1).boundingBox()]);assert.ok(Math.abs(a.y-b.y)<2);assert.ok(b.x-a.x-a.width<=24,'scope options should stay adjacent');
   const copy=root.locator('.copy-icon-button');assert.equal(await copy.locator('svg').count(),1);
   assert.equal(await copy.evaluate(el=>getComputedStyle(el).borderLeftWidth),'1px');
   assert.equal(await copy.evaluate(el=>getComputedStyle(el.parentElement).borderTopWidth),await page.locator('.access-token-input').evaluate(el=>getComputedStyle(el).borderTopWidth));
  }
  if(firstApplication==='true') {
   const instance=card.getByLabel('GitLab 实例地址');await instance.waitFor();assert.equal(await instance.inputValue(),'');
   await instance.fill(origin);await sameActionRow(card.getByRole('button',{name:'确认实例',exact:true}));await card.getByRole('button',{name:'确认实例',exact:true}).click();await control('client-id').waitFor();
   await page.reload();await control('client-id').waitFor();assert.equal(await instance.inputValue(),origin);assert.equal(await instance.isVisible(),false);
   assert.equal(await card.getByText('应用待完成 · 账号授权待完成 · 连接待完成',{exact:true}).isVisible(),false);
   await control('edit-instance').click();assert.equal(await instance.isVisible(),true);await instance.fill('https://other.example');await control('edit-instance').click();assert.equal(await instance.isVisible(),false);assert.equal(await instance.inputValue(),origin);await control('client-id').waitFor();
   await page.setViewportSize({width:390,height:844});await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);
   if(artifacts)await page.screenshot({path:join(artifacts,'personal-instance-mobile.png'),fullPage:true});
   await page.setViewportSize({width:320,height:844});await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);assert.equal(await card.evaluate(el=>el.scrollWidth<=el.clientWidth+1),true);
   await page.setViewportSize({width:1440,height:1100});
  } else await link.waitFor({state:'visible'});
  assert.match(await card.textContent(),/GitLab/);assert.equal(await card.locator('img').isVisible(),false);
  const guidance=page.locator(`#platform-interaction-${id} .message-text`);
  assert.equal(await guidance.locator('strong').textContent(),'GitLab');
  assert.equal(await page.locator(`#platform-interaction-${id} .message-content [data-interaction-id="${id}"]`).count(),1);
  await card.evaluate(el=>{window.originalGitlabCard=el;});
  await page.locator('#user-menu-toggle').click();await page.locator('#open-settings').click();await page.locator('#settings-tab-platforms').click();await page.locator("#platforms-list-view").waitFor({state:"visible"});assert.equal(await page.locator("#settings-dialog [data-interaction-id]").count(),0);
  if(firstApplication==='true') {
   await page.locator('#connection-new').click();await page.locator('#connection-url').fill(origin);await page.locator('#connection-name').fill('Fixture GitLab');
   await page.waitForFunction(()=>document.getElementById('gitlab-redirect-uri').value.includes('/v1/platforms/gitlab/callback'));
   await sharedFormStyle(page.locator('#gitlab-setup'));
   if(artifacts)await page.screenshot({path:join(artifacts,'shared-gitlab-settings.png'),fullPage:true});
  }
  await page.locator('#close-settings').click();
  assert.equal(await card.evaluate(el=>el===window.originalGitlabCard),true);
  if(firstApplication==='true') {
   assert.equal(await page.locator('#settings-dialog').isVisible(),false);
   assert.equal(await card.getByRole('button',{name:'完整设置',exact:true}).isVisible(),false);
   assert.equal(await control('applications-link').getAttribute('href'),origin+'/-/user_settings/applications');
   assert.equal(await control('redirect-uri').inputValue(),endpoint+'/v1/platforms/gitlab/callback');assert.equal(await control('scope-api').isChecked(),true);
   await control('client-id').fill('private-client-id');await control('client-secret').fill('private-client-secret');
   assert.equal(await control('scope-write-repository').isChecked(),false);
   await sameActionRow(control('import'));await sharedFormStyle(card);
   await page.evaluate(()=>{navigator.clipboard.writeText=async value=>{window.copiedGitlabCallback=value;};});await control('copy-redirect').click();
   assert.equal(await page.evaluate(()=>window.copiedGitlabCallback),endpoint+'/v1/platforms/gitlab/callback');assert.equal(await control('copy-redirect').getAttribute('data-copied'),'true');
   if(artifacts)await page.screenshot({path:join(artifacts,'inline-gitlab-setup.png'),fullPage:true});
   const popupWait=page.waitForEvent('popup');await control('import').click();const popup=await popupWait;await popup.getByText('Authorize fixture',{exact:true}).waitFor();
   assert.equal(await control('client-secret').inputValue(),'');assert.equal(await page.locator('#settings-dialog').isVisible(),false);
   await popup.getByText('Authorize fixture',{exact:true}).click();await popup.waitForURL(/\/gitlab\/complete(?:\?.*)?$/);await popup.close();
  } else if(samePage==='true') {
   await page.setViewportSize({width:390,height:844});
   await page.evaluate(()=>{window.open=()=>null;});
   await link.click();await page.getByText('Authorize fixture',{exact:true}).waitFor();
   await page.getByText('Authorize fixture',{exact:true}).click();await page.waitForURL(/\/gitlab\/complete(?:\?.*)?$/);
   assert.equal(await page.locator('meta[name=viewport]').count(),1);
   await page.getByText('返回 TeamX 查看结果',{exact:true}).click();
   await card.locator('.platform-interaction-result summary').waitFor();
   assert.equal(new URL(page.url()).hash,'');
   assert.equal(await page.evaluate(()=>sessionStorage.getItem('teamx.platform-return')),null);
  } else {
  const popupWait=page.waitForEvent('popup');await link.click();const popup=await popupWait;await popup.getByText('Authorize fixture',{exact:true}).waitFor();
  await page.reload();await link.waitFor({state:'visible'});
  // Multiple tabs in this context share the original HttpOnly binding.
  const secondWait=page.waitForEvent('popup');await link.click();const second=await secondWait;await second.getByText('Authorize fixture',{exact:true}).waitFor();await second.close();
  await popup.getByText('Authorize fixture',{exact:true}).click();await popup.waitForURL(/\/gitlab\/complete(?:\?.*)?$/);await popup.close();
  }
  await card.locator('.platform-interaction-result summary').waitFor();assert.equal(await link.isVisible(),false);
  await page.reload();await card.locator('.platform-interaction-result summary').waitFor();assert.equal(await guidance.locator('strong').textContent(),'GitLab');
  if(artifacts)await page.screenshot({path:join(artifacts,firstApplication==='true' ? 'first-application-connected.png' : 'gitlab-connected.png'),fullPage:true});
  await page.setViewportSize({width:390,height:844});await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);assert.equal(await card.isVisible(),true);
  if(artifacts)await page.screenshot({path:join(artifacts,firstApplication==='true' ? 'first-application-mobile.png' : 'gitlab-mobile.png'),fullPage:true});
  await page.setViewportSize({width:320,height:844});await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);
  assert.equal(await card.evaluate(el=>el.scrollWidth<=el.clientWidth+1),true);
  assert.deepEqual(errors,[]);console.log(samePage==='true' ? 'PASS: GitLab blocked popup, same-page OAuth, cookie callback, fixed completion link, original operation return, reference cleanup and reload at 390px. Remote OAuth simulated.' : firstApplication==='true' ? 'PASS: GitLab inline first application, shared controls, secure import, owner verification, original callback save, reload and mobile. Remote OAuth simulated.' : 'PASS: GitLab browser bridge, repeated click/tab, settings close, refresh, callback save, result and mobile. Remote OAuth simulated.');
 } finally {await browser.close();}
})().catch(error=>{console.error(error.message);process.exitCode=1;});
