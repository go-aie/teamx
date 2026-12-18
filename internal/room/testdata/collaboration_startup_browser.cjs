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
  if(fixture.worker){
   for(const id of ['user-menu-toggle','open-settings','settings-tab-workers'])await page.locator('#'+id).click();
   await page.getByRole('heading',{name:'已绑定的设备'}).waitFor();
   await page.getByRole('heading',{name:'还没有设备'}).waitFor();
   assert.match(await page.locator('#worker-list').innerText(),/点击右上角 ＋ 添加协作设备。/);
   assert.equal(await page.locator('#worker-local').isVisible(),false);
   await page.getByRole('button',{name:'添加设备',exact:true}).click();
   await page.locator('#worker-code').waitFor();
   assert.equal(await page.locator('#worker-list').isVisible(),false);
   assert.equal(await page.locator('#worker-local p').isVisible(),false);
   await page.locator('#worker-local summary').click();
   assert.match(await page.locator('#worker-local p').innerText(),/HTTPS/);

   assert.equal(await page.locator('#worker-scope').isVisible(),false);
   await page.locator('#worker-identity summary').click();
   assert.match(await page.locator('#worker-scope').innerText(),/账号 .+\n空间 .+/);
   await page.locator('#worker-back').click();
   await page.locator('#worker-pair').waitFor({state:'hidden'});
   await page.getByRole('heading',{name:'已绑定的设备'}).waitFor();
   await page.locator('#close-settings').click();
  }
  await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();
  const card=page.locator('.collaboration-startup-card'),choices=card.getByRole('group',{name:'子任务合入'});
  const reviewed=choices.locator('input[value=lead_review]'),automatic=choices.locator('input[value=auto]');
  await card.waitFor({state:'visible'});
  assert.equal(await card.locator('details').getAttribute('open'),null);
  assert.equal(await choices.isVisible(),true);assert.match(await card.innerText(),/由你确认合入 main/);
  const legacy=fixture.variant==='legacy',originalMode=legacy?'lead_review':'auto';
  const final=card.getByRole('group',{name:'最终合入'}),manual=final.getByRole('radio',{name:/手动确认/}),autoFinal=final.getByRole('radio',{name:/自动合入/});
  assert.equal(await manual.isChecked(),true);
  assert.equal(await autoFinal.isDisabled(),legacy);
  assert.equal(await automatic.isChecked(),originalMode==='auto');
  if(legacy){assert.equal(await choices.getByRole('radio').count(),0);assert.equal(await automatic.isDisabled(),true);assert.equal(await reviewed.isDisabled(),true);assert.match(await choices.innerText(),/旧启动卡片.*评审后合入/);}
  for(const width of [1440,390]){
   await page.setViewportSize({width,height:width<640?844:1000});
   if(!legacy){
    await reviewed.focus();await page.keyboard.press('ArrowRight');assert.equal(await automatic.isChecked(),true);
    await page.keyboard.press('ArrowLeft');assert.equal(await reviewed.isChecked(),true);
    await autoFinal.check();assert.equal(await reviewed.isChecked(),true);
    await automatic.check();assert.equal(await autoFinal.isChecked(),true);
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
   assert.ok(report.code_preflight.missing.length>0);assert.ok(!report.code_preflight.missing.includes('automatic_subtask_merge_unavailable'));
   await page.waitForFunction(expected=>[...document.querySelectorAll('.collaboration-startup-card [role="status"]')].some(n=>n.textContent.includes(expected)),'尚未开始协作');
   await card.getByRole('button',{name:'开始协作',exact:true}).waitFor({state:'visible'});
   assert.equal(await card.getByRole('button',{name:'进入协作',exact:true}).isVisible(),false);
  };
  await confirm();await confirm();
  assert.equal(writes.length,2);assert.deepEqual(writes[0],writes[1]);assert.equal(writes[0].body.operation_id,fixture.operation_id);
  assert.equal(writes[0].body.merge_final,legacy?undefined:true);
  if(legacy)assert.equal('subtask_merge_mode' in writes[0].body,false);else assert.equal(writes[0].body.subtask_merge_mode,'auto');
  await page.reload();await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();await card.waitFor({state:'visible'});
  assert.equal(await automatic.isChecked(),originalMode==='auto','reload must restore the saved intent, not an unaccepted edit');
  assert.equal(await card.locator('details').getAttribute('open'),null);
  assert.equal(await manual.isChecked(),true);
  if(!legacy){
   await autoFinal.check();
   await card.locator('summary').click();
   await card.getByLabel('最终目标分支').fill('release');
   assert.equal(await manual.isChecked(),true);
   assert.match(await final.innerText(),/合入 release/);
   for(const mode of ['non_code','task_branch']){
    await card.getByLabel('交付方式').selectOption(mode);assert.equal(await choices.isVisible(),false);assert.equal(await final.isVisible(),false);
   }
   await card.getByLabel('交付方式').selectOption('code');assert.equal(await choices.isVisible(),true);
  }
  if(fixture.worker){
   const backend=card.getByLabel('任务执行者');
   await backend.selectOption('remote');
   assert.match(await card.innerText(),/没有可选设备/);
   await card.getByRole('button',{name:'添加设备'}).click();
   await page.locator('#worker-code').waitFor({state:'visible'});
   assert.equal(await page.locator('#worker-pair').evaluate(el=>el.scrollWidth<=el.clientWidth+1),true);
   const command=await page.locator('#worker-command').textContent();
   const ID=command.split(' --pair ')[1];
   assert.match(ID,/^[A-Z2-7]{26}$/);
   assert.equal(command,'teamx-worker connect '+endpoint+' --pair '+ID);
   await page.context().grantPermissions(['clipboard-read','clipboard-write']);
   await page.getByRole('button',{name:'复制命令',exact:true}).click();
   await page.getByRole('button',{name:'命令已复制',exact:true}).waitFor();
   assert.equal(await page.evaluate(()=>navigator.clipboard.readText()),command);
   const worker=await require('../../../packaging/verifier/node_modules/playwright').request.newContext({extraHTTPHeaders:{Authorization:'Bearer '+require('crypto').randomUUID()}});
   const post=async(path,data)=>{const r=await worker.post(fixture.worker+path,{data});assert.equal(r.status(),200);return r.json();};
   const {Scope}=await post('pair',{Action:'preview',ID}),Hello={...fixture.hello,Scope};
   assert.equal(Scope.PerCollaboration,true);assert.equal(Scope.Repository,'');
   const {Code}=await post('pair',{Action:'submit',ID,Hello});
   const input=page.locator('#worker-code');
   const slots=page.locator('#worker-code-slots span');
   assert.equal(await slots.count(),8);
   await input.pressSequentially('abcd2');
   await input.press('Backspace');
   assert.equal((await slots.allTextContents()).join(''),'ABCD');
   await input.selectText();
   await page.evaluate(value=>navigator.clipboard.writeText(value),(Code.slice(0,4)+' - '+Code.slice(4)).toLowerCase());
   await input.press('ControlOrMeta+v');
   await input.press('A');
   assert.equal((await slots.allTextContents()).join(''),Code);
   await input.press('Enter');
   const confirm=page.getByRole('button',{name:'确认绑定',exact:true});
   await confirm.waitFor();
   assert.match(await page.locator('#worker-host').innerText(),/user@mac · macOS \(arm64\) · 并发 1/);
   const fingerprint=page.locator('#worker-fingerprint');
   assert.equal(await fingerprint.isVisible(),false);
   await page.locator('#worker-device-details summary').click();
   assert.match(await fingerprint.innerText(),/^[a-f0-9]{64}$/);
   const viewport=page.viewportSize();
   await page.setViewportSize({width:360,height:800});
   assert.equal(await page.locator('#worker-pair').evaluate(el=>el.scrollWidth<=el.clientWidth+1),true);
   await page.setViewportSize(viewport);
   await confirm.click();
   await page.locator('#worker-pair').waitFor({state:'hidden'});
   await page.getByRole('heading',{name:'已绑定的设备'}).waitFor();
   const row=page.locator('#worker-list .connection-row');
   await page.getByRole('img',{name:'离线',exact:true}).waitFor();
   await page.setViewportSize({width:1440,height:1000});
   await row.press('Enter');
   await page.getByRole('heading',{name:'设备详情'}).waitFor();
   const rename=page.getByRole('button',{name:/修改设备名称/});
   await rename.locator('.edit-icon').click();
   const nameInput=page.getByLabel('设备名称',{exact:true});
   await nameInput.fill('测试设备');
   await nameInput.press('Enter');
   await page.getByRole('button',{name:'测试设备，修改设备名称'}).waitFor();
   await page.getByRole('button',{name:'返回设备列表'}).click();
   assert.ok(await row.evaluate(el=>el===document.activeElement));
   await page.setViewportSize({width:360,height:800});
   await row.click();
   const details=page.locator('#worker-facts');
   await details.waitFor();
   assert.equal(await details.getByText('设备指纹',{exact:true}).isVisible(),false);
   await details.locator('summary').click();
   assert.match(await details.locator('code').last().innerText(),/^[a-f0-9]{64}$/);
   assert.ok(await page.locator('#worker-detail').evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   await details.getByRole('button',{name:'续期'}).click();
   const review=page.locator('#worker-review-actions.worker-renewal');
   assert.match(await review.innerText(),/原授权至[\s\S]*续期至[\s\S]*每次协作单独授权/);
   assert.doesNotMatch(await review.innerText(),/执行模型|账号 ID/);
   assert.ok(await review.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   await review.getByRole('button',{name:'取消'}).click();
   await details.waitFor();
   await page.getByRole('button',{name:'解除绑定',exact:true}).click();
   await page.getByRole('button',{name:'确认解除绑定'}).waitFor();
   await page.locator('#worker-review-actions').getByRole('button',{name:'取消'}).click();
   await details.waitFor();
   const Session='s'.repeat(26),{Revision}=await post('connect',{Session,Hello});
   await post('report',{Session,Revision,Report:fixture.report});
   await worker.dispose();
   await page.getByRole('button',{name:'暂停接收任务'}).click();
   await page.getByRole('button',{name:'恢复接收任务'}).click();
   await page.getByRole('button',{name:'暂停接收任务'}).waitFor();
   await page.locator('#close-settings').click();
   await row.waitFor();
   await page.setViewportSize(viewport);
   await page.locator('#close-settings').click();
   const device=card.getByRole('checkbox');
   await device.waitFor({state:'visible'});
   assert.equal(await device.isChecked(),false);
   assert.equal(await backend.inputValue(),'remote');
   assert.equal(await card.getByLabel('最终目标分支').inputValue(),'release');
   await card.getByRole('button',{name:'开始协作',exact:true}).click();
   assert.equal(writes.length,2);
   await device.check();
   assert.equal(await choices.getByRole('radio').count(),0);
   assert.match(await choices.innerText(),/Lead 评审通过后合入 Epic/);
   assert.ok(await card.evaluate(n=>n.scrollWidth<=n.clientWidth+1));
   const consent=/授权所选设备接收源码和任务正文，并调用协作工具。授权仅限本次协作，不含部署/;
   assert.match(await card.innerText(),consent);
   assert.equal((await card.innerText()).match(/user@mac/g)?.length,1);
   await card.locator('summary').click();
   assert.match(await card.locator('summary').innerText(),/远程 Codex · 1 台设备 · 并发 1/);
   assert.match(await card.innerText(),/接收设备 · 测试设备 · user@mac · [a-f0-9]{10}/);
   assert.match(await card.innerText(),consent);
  }
  await card.getByRole('button',{name:'取消',exact:true}).click();await page.waitForFunction(()=>document.querySelector('.collaboration-startup-card h3')?.textContent==='已取消协作启动');
  assert.equal(writes.length,3);assert.ok(writes[2].path.endsWith('/startup-cancel'));assert.equal('subtask_merge_mode' in writes[2].body,false);
  await page.reload();await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();await card.waitFor({state:'visible'});
  assert.equal(await card.locator('h3').innerText(),'已取消协作启动');assert.equal(await card.getByRole('button',{name:'开始协作',exact:true}).isVisible(),false);
  assert.deepEqual(errors,[]);console.log(`Startup ${fixture.variant}: actual HTTP preflight refusal, stable ID/version retry, saved selection reload, cancellation, desktop/390px and native keyboard choices passed. Synthetic provider facts; no native writes.`);
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
