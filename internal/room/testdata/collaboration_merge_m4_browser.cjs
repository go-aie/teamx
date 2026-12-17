const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [input,endpoint,phase]=process.argv.slice(2),q=JSON.parse(fs.readFileSync(input)),browser=await chromium.launch({headless:true});
 try{
  const context=await browser.newContext({viewport:{width:1440,height:1000}});
  const login=await context.request.post(endpoint+'/v1/access/login',{headers:{Origin:endpoint},data:{token:fs.readFileSync(q.token_file,'utf8')}});assert.equal(login.status(),200);
  const page=await context.newPage(),errors=[],writes=[];
  page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(180000);
  page.on('request',r=>{if(['/v1/collaboration/startup-confirm','/v1/collaboration/operation'].some(path=>new URL(r.url()).pathname.endsWith(path)))writes.push(r.postDataJSON());});
  await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
  const selectRoom=async instance=>{
   const close=page.locator('#collaboration-close');if(await close.isVisible())await close.click();
   const choice=page.locator(`[data-room-key*='${instance}'] .room-choice`);
   if(!await choice.isVisible()&&await page.locator('#mobile-back-to-rooms').isVisible())await page.locator('#mobile-back-to-rooms').click();
   await choice.click();
  };
  const source=()=>selectRoom(q.source.room_instance);
  const workflow=()=>selectRoom(JSON.parse(fs.readFileSync(q.output+'/created-room.json')).room_instance);
  const openCollaboration=async()=>{
   if(await page.locator('#collaboration-open').isVisible())await page.locator('#collaboration-open').click();
   else{await page.locator('#room-menu-label').click();await page.locator('#conversation-open-collaboration').click();}
   await page.locator('#collaboration-page').waitFor();
  };
  if(phase==='startup')await source();else await workflow();
  if(phase==='startup'){
   const card=page.locator('.collaboration-startup-card').last();await card.waitFor();
   const choices=card.getByRole('group',{name:'子任务合入方式'});
   const auto=choices.getByRole('radio',{name:/自动合入/}),reviewed=choices.getByRole('radio',{name:/评审后合入/});
   assert.equal(await auto.isChecked(),q.merge_mode==='auto');assert.match(await card.innerText(),/main.*由你确认/);
   for(const width of [1440,390]){
    await page.setViewportSize({width,height:1000});await reviewed.focus();await page.keyboard.press('ArrowRight');assert.equal(await auto.isChecked(),true);await page.keyboard.press('ArrowLeft');assert.equal(await reviewed.isChecked(),true);
    await (q.merge_mode==='auto'?auto:reviewed).check();
    assert.equal(await card.evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
    await page.screenshot({path:q.output+`/startup-${width}.png`});
   }
   await page.reload();await source();assert.equal(await auto.isChecked(),q.merge_mode==='auto');
   if(q.codex_worker)await require('./collaboration_codex_startup.cjs').selectCodex(card,q.remote_worker,q.selected_devices);
   await card.getByRole('button',{name:'开始协作',exact:true}).click();
   const until=Date.now()+150000;
   while(!q.codex_worker&&Date.now()<until){
    if(await card.getByRole('button',{name:'进入协作',exact:true}).isVisible())break;
    const start=card.getByRole('button',{name:/^(开始协作|核对并继续原启动)$/});if(await start.isVisible()&&await start.isEnabled())await start.click();
    await page.waitForTimeout(1000);
   }
   await card.getByRole('button',{name:'进入协作',exact:true}).waitFor();
   assert.ok(writes.length>=1);assert.ok(writes.every(w=>w.operation_id===writes[0].operation_id&&w.subtask_merge_mode===q.merge_mode));
   if(q.codex_worker){
    assert.equal(writes.length,1);
    assert.equal(writes[0].worker_backend,q.remote_worker?'remote':'codex');
    assert.equal(writes[0].max_parallel_workers,q.multi_device?2:1);
    if(q.multi_device)assert.deepEqual(writes[0].devices.sort(),q.selected_devices.sort());
   }
  }else if(phase==='pause'||phase==='continue'){
   await openCollaboration();
   await page.locator('#collaboration-control-summary').click();
   const response=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/v1/collaboration/control')&&r.request().method()==='POST');
   await page.locator('#collaboration-'+phase).click();
   const saved=await response;
   writes.push(saved.request().postDataJSON());
   assert.equal(writes[0].action,phase);
   assert.ok(saved.ok(),`control failed with HTTP ${saved.status()}`);
   await page.locator(phase==='pause'?'#collaboration-continue':'#collaboration-pause').waitFor({state:'attached'});
  }else if(phase==='answer'){
   await openCollaboration();
   await page.locator('#collaboration-list').getByRole('button',{name:new RegExp('^#'+q.tasks[1]+'\\s')}).click();
   const question=page.locator('#collaboration-questions .collaboration-question').filter({hasText:'BETA'});
   await question.locator('textarea').fill('BETA');
   await question.getByRole('button',{name:'保存并返回提问者'}).click();
   await question.getByText('已保存答复',{exact:true}).waitFor();
  }else if(phase==='resume'){
   const restored=JSON.parse(fs.readFileSync(q.output+'/resume-view.json')),room=JSON.parse(fs.readFileSync(q.output+'/created-room.json'));
   await selectRoom(room.room_instance);await openCollaboration();
   for(const e of restored.executions.filter(e=>e.paused&&!['completed','released'].includes(e.phase))){
    const n=e.assignment.task.native_id;await page.locator('#collaboration-list').getByRole('button',{name:new RegExp('^#'+n+'\\s')}).click();
    const reconcile=page.locator('#collaboration-reconcile');
    if(await reconcile.isVisible()){await reconcile.click();await page.getByRole('button',{name:'继续任务',exact:true}).waitFor();}
    const resume=page.getByRole('button',{name:'继续任务',exact:true});if(await resume.isVisible()){await resume.click();await resume.waitFor({state:'hidden'});}
   }
  }else{
   const kind=phase==='approval'?'native_approval':phase==='reconcile'?'operator_reconcile':'final_authorization';
   // Bind the browser to the original durable notification. A preliminary
   // projection can briefly be attached to the launch message before its
   // notice receipt arrives; it is not the mentioned notification under test.
   let operationFile=q.output+`/${phase}-operation.json`;
   if(!fs.existsSync(operationFile)&&phase==='approval'){
    const inputs=fs.readdirSync(q.output).filter(n=>/^approval-before-\d+\.json$/.test(n)).sort((a,b)=>fs.statSync(q.output+'/'+b).mtimeMs-fs.statSync(q.output+'/'+a).mtimeMs);
    if(inputs.length)operationFile=q.output+'/'+inputs[0];
   }
   if(!fs.existsSync(operationFile)&&['authorize-loss','authorized'].includes(phase))operationFile=q.output+'/authorization-before.json';
   const expected=fs.existsSync(operationFile)?JSON.parse(fs.readFileSync(operationFile)):null;
   assert.ok(expected?.operation_id && expected.notice_seq);
   // A Room reply can carry the same operation on a later message. Follow
   // its exact operation ID into the task before inspecting the full card.
   const timeline=page.locator(`[id^="message-"] [data-kind="${kind}"]:has([id="${expected.operation_id}-assignment"])`).last();
   const openTask=async()=>{
    await openCollaboration();
    await page.locator('#collaboration-list').getByRole('button',{name:new RegExp('^#'+expected.task_ref.native_id+'\\s')}).click();
   };
   if(q.service_reviewed)await openTask();
   else{
    await timeline.waitFor();
    if(kind!=='final_authorization')await timeline.getByRole('link',{name:`#${expected.task_ref.native_id} 查看并处理`,exact:true}).click();
   }
   const card=!q.service_reviewed&&kind==='final_authorization'?timeline:page.locator(`.collaboration-operation-card[data-kind="${kind}"]:has([id="${expected.operation_id}-heading"])`).first();
   await card.waitFor();
   assert.equal(await card.getAttribute('data-status'),phase==='authorized'?'resolved':'pending');
   if(!q.service_reviewed){
    if(phase!=='reconcile')await card.locator('details:not([open]) > summary').click();
    const review=card.getByRole('link',{name:phase==='reconcile'?'查看任务':'查看 Review 详情',exact:true});await review.waitFor();
    for(const width of [1440,390]){
     await page.setViewportSize({width,height:1000});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);await page.screenshot({path:q.output+`/${phase}-${width}.png`});
    }
    // Actual internal historical object locator from the mentioned source card.
    const href=await review.getAttribute('href');assert.ok(href.includes(phase==='reconcile'?'assignment':'review'));
    const detail=await context.newPage();await detail.goto(new URL(href,endpoint).href);await detail.locator('#app-loading').waitFor({state:'hidden'});
    await detail.locator(phase==='reconcile'?'#collaboration-detail':'#collaboration-viewer-heading').waitFor();await detail.screenshot({path:q.output+`/${phase}-review.png`});await detail.close();
   }
   if(phase==='authorize-loss'){
    await card.getByRole('button',{name:'暂不授权',exact:true}).click();await card.getByText(/已选择暂不授权/).waitFor();
    await page.reload();await workflow();
    if(q.service_reviewed)await openTask();
    await card.getByText(/已选择暂不授权/).waitFor();
    let lost=false,finishLoss,failLoss;const lostResponse=new Promise((resolve,reject)=>{finishLoss=resolve;failLoss=reject;});
    await page.route('**/v1/collaboration/operation',async route=>{
     if(route.request().postDataJSON()?.action==='authorize_final'&&!lost){
      try{const response=await route.fetch();assert.equal(response.status(),200);lost=true;await route.abort('failed');finishLoss();}catch(e){failLoss(e);}
     }else await route.continue();
    });
    const authorize=card.getByRole('button',{name:/授权本次协作合入/});await authorize.focus();await page.keyboard.press('Enter');
    await lostResponse;
    await page.waitForFunction(()=>[...document.querySelectorAll(".collaboration-operation-card[data-kind='final_authorization']")].some(n=>n.textContent.includes('重试原操作')||n.dataset.status==='resolved'));
    assert.equal(lost,true);assert.equal(writes.filter(w=>w.action==='authorize_final').length,1);
    if(!q.service_reviewed&&q.recovery_mode==='normal'){
     // Prove normal final authorization wakes the real Lead without another
     // human prompt/control. Restart after completion still loses the original
     // HTTP response, while the auto journey separately crashes live owners.
     const room=JSON.parse(fs.readFileSync(q.output+'/created-room.json'));
     await selectRoom(room.room_instance);await openCollaboration();
     await page.waitForFunction(()=>document.querySelector('#collaboration-summary')?.textContent.includes('已完成 3/3'));
     await workflow();
    }

   }else if(phase==='reconcile'){
    await card.getByRole('button',{name:'核对原操作',exact:true}).click();
    await page.locator(".collaboration-operation-card[data-kind='operator_reconcile'][data-status='resolved']").waitFor();
   }else if(phase==='authorized'){
    assert.equal(await card.getByRole('button',{name:/授权本次协作合入/}).isDisabled(),true);
   }else assert.equal(writes.length,0,'viewing cannot approve platform Review');
  }
  assert.deepEqual(errors,[]);fs.writeFileSync(q.output+`/${phase}-browser.json`,JSON.stringify({status:'passed',errors,writes},null,2));
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
