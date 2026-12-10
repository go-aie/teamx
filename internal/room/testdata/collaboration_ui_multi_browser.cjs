const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),source=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[],requests=[],reads=[],readResponses=[];
  page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(25000);
  page.on('request',r=>{if(r.url().includes('/v1/read'))reads.push({url:r.url(),body:r.postDataJSON()});if(r.url().includes('/v1/collaboration/'))requests.push({path:new URL(r.url()).pathname,body:r.postDataJSON()});});
  page.on('response',async r=>{if(r.url().includes('/v1/read'))readResponses.push({status:r.status(),body:await r.text()});if(r.url().includes('/v1/collaboration/')&&r.status()>=400)console.log(r.status(),r.url(),await r.text());});
  const screenshots=process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR;
  async function shot(name){if(screenshots){fs.mkdirSync(screenshots,{recursive:true});await page.screenshot({path:screenshots+'/'+name+'.png'});}}
  await page.addInitScript(()=>{window.observedUpdates=[];const Original=window.EventSource;window.EventSource=class extends Original{constructor(...args){super(...args);for(const kind of ['hello','invalidate','resync'])this.addEventListener(kind,e=>{window.observedUpdates.push(JSON.parse(e.data));if(window.observedUpdates.length>100)window.observedUpdates.shift();});}}});
  async function openCollaboration(expectedTask=false){await page.waitForFunction(task=>{const b=document.querySelector('#collaboration-open');return b&&!b.disabled&&(!task||b.getAttribute('aria-label')==='协作');},expectedTask);if(page.viewportSize().width<=640){await page.locator('#room-menu-label').click();await page.locator('#conversation-open-collaboration').click();}else await page.locator('#collaboration-open').click();}
  await page.goto(endpoint);
  await page.locator(`[data-room-key*='${source.room_instance}'] .room-choice`).click();
  await openCollaboration();
 await page.locator('#collaboration-create-advanced summary').click();
 await page.locator('#collaboration-create-form > details > summary').first().click();
  await page.locator('#collaboration-name').fill('C4b 多任务浏览器');
  await page.locator('#collaboration-url').fill('https://scion.invalid/fixture/repo/issues/1');
  await page.locator('#collaboration-parallel').fill('2');
  await page.locator('#collaboration-preview').click();await page.locator('#collaboration-integration').selectOption('4');
  assert.equal(await page.locator('#collaboration-mode').inputValue(),'dispatch');
  let lostDispatch=false;
  await page.route('**/v1/collaboration/control',async route=>{const data=route.request().postDataJSON();if(data.action==='dispatch'&&!lostDispatch){const response=await route.fetch();assert.equal(response.status(),200);lostDispatch=true;await route.abort('failed');}else await route.continue();});
  await page.locator('#collaboration-create-submit').click();
  for(let i=0;i<20;i++){
   if(await page.locator('#collaboration-create-dialog').evaluate(n=>!n.open))break;
   if(await page.locator('#collaboration-create-retry').isVisible()){try{await page.locator('#collaboration-create-retry').click({timeout:1000});}catch(e){if(await page.locator('#collaboration-create-dialog').evaluate(n=>n.open))throw e;}}
   await page.waitForTimeout(250);
  }
  await page.locator('#collaboration-list').waitFor({state:'visible'});
  const dispatch=requests.find(r=>r.path.endsWith('/control')&&r.body.action==='dispatch').body;
  const base={service_epoch:dispatch.service_epoch,caller:dispatch.caller,room_id:dispatch.room_id,room_instance:dispatch.room_instance};
  let n=0;
  async function call(action,payload={}){const r=await page.request.post(endpoint+'/v1/collaboration/'+action,{headers:{Origin:endpoint},data:{...base,...payload}});assert.equal(r.status(),200,action+': '+await r.text());return r.json();}
  const view=()=>call('view');
  async function until(predicate){let last;for(let i=0;i<180;i++){last=await view();if(predicate(last))return last;await page.waitForTimeout(100);}throw new Error('view timeout: '+JSON.stringify(last));}
  const current=(v,id)=>v.assignments.filter(a=>a.task.native_id===id).at(-1);
  const run=(v,a)=>v.executions?.find(e=>e.assignment.id===a?.id);
  async function control(action,extra={}){const v=await view();return call('control',{action,operation_id:'browser-control-'+(++n),expected_revision:v.control.revision,...extra});}
  let v=await until(v=>v.assignments.length===2&&v.executions?.length===2&&v.executions.every(e=>e.phase==='running')&&v.questions?.length===1);
  const original2=current(v,'2');assert.notEqual(original2.worker.membership_id,current(v,'3').worker.membership_id);
  await page.locator('#collaboration-task-2').getByText('后端实现',{exact:false}).waitFor();
  await page.waitForFunction(()=>document.querySelector('#collaboration-task-4')?.textContent.includes('#2')&&document.querySelector('#collaboration-task-4')?.textContent.includes('等待依赖'));
  assert.match(await page.locator('#collaboration-summary').textContent(),/已完成 0\/3/);
  assert.equal(lostDispatch,true);
  await page.waitForFunction(()=>document.querySelector('#collaboration-occupancy')?.textContent.includes('占用执行名额 2/2')&&document.querySelector('#collaboration-attention')?.textContent.includes('1'));
  await shot('multi-desktop');console.log('created, original dispatch receipt recovered, two parallel workers, native dependencies visible');

  // Both the main header and task list use actual published questions. With
  // the lead paused, one click opens the original source and a second answers.
  await page.locator('#collaboration-close').click();await page.locator('#collaboration-attention').click();
  await page.locator('#collaboration-questions').getByText('权限不足时，隐藏按钮还是保留并提示？',{exact:true}).waitFor().catch(async e=>{await shot('question-failure');console.log('QUESTION_UI',await page.locator('#collaboration-page').innerText(),'QUESTION_VIEW',JSON.stringify((await view()).questions));throw e;});
  const answer=page.locator('#collaboration-questions textarea');await answer.fill('保留按钮并提示');
  await page.waitForFunction(()=>{const b=document.querySelector('#collaboration-questions button');return b&&!b.disabled});await answer.focus();await page.keyboard.press('Tab');assert.match(await page.evaluate(()=>document.activeElement.textContent),/保存并返回/);
  let lostAnswer=false;
  await page.route('**/v1/collaboration/reply',async route=>{const response=await route.fetch();if(!lostAnswer){lostAnswer=true;assert.equal(response.status(),200);await route.abort('failed');}else await route.fulfill({response});});
  await page.keyboard.press('Enter');await page.locator('#collaboration-retry').waitFor();await page.locator('#collaboration-retry').click();await page.locator('#collaboration-retry').waitFor({state:'detached'});
  await page.locator('#collaboration-questions').getByText(base.caller.id+'：保留按钮并提示',{exact:false}).waitFor();
  v=await view();assert.equal(v.questions[0].question.answers.length,1);
  assert.equal(new Set(requests.filter(r=>r.path.endsWith('/reply')).map(r=>r.body.operation_id)).size,1);
  console.log('original question answered using keyboard while lead paused; lost answer response replayed once');

  // Drafts, original recipients and late inspector responses survive switching.
  await page.locator('#collaboration-input').fill('前端专属草稿');await page.locator('#collaboration-back').click();
  await page.locator('#collaboration-task-2').click();await page.locator('#collaboration-input').fill('后端专属草稿');
  await page.locator('#collaboration-back').click();await page.locator('#collaboration-task-3').click();assert.equal(await page.locator('#collaboration-input').inputValue(),'前端专属草稿');
  let releaseLate;const late=new Promise(resolve=>releaseLate=resolve);let captured=false;
  await page.route('**/v1/collaboration/view',async route=>{const data=route.request().postDataJSON();if(data.assignment_id===current(v,'2').id&&!captured){captured=true;const response=await route.fetch();await late;await route.fulfill({response});}else await route.continue();});
  await page.locator('#collaboration-back').click();await page.locator('#collaboration-task-2').click();
  await page.waitForTimeout(150);await page.locator('#collaboration-back').click();await page.locator('#collaboration-task-3').click();releaseLate();await page.waitForTimeout(300);
  assert.match(await page.locator('#collaboration-title').textContent(),/前端/);assert.equal(await page.locator('#collaboration-input').inputValue(),'前端专属草稿');
  await page.unroute('**/v1/collaboration/view');
  await page.locator('#collaboration-input').fill('仅前端执行者的补充');await page.locator('#collaboration-send').click();
  await page.locator('#collaboration-messages').getByText('仅前端执行者的补充',{exact:false}).waitFor();
  assert.equal(await page.locator('#messages').getByText('仅前端执行者的补充',{exact:false}).count(),0);
  await page.locator('#collaboration-back').click();await page.locator('#collaboration-task-2').click();
  assert.equal(await page.locator('#collaboration-messages').getByText('仅前端执行者的补充',{exact:false}).count(),0);
  assert.equal(await page.locator('#collaboration-input').inputValue(),'后端专属草稿');
  await page.locator('#collaboration-activity').click();await page.locator('#activity-dialog').waitFor({state:'visible'});await page.locator('#close-activity').click();
  assert.equal(await page.locator('#collaboration-input').inputValue(),'后端专属草稿');

  // 100 actual private checkpoint commits share the existing UI update path.
  const publicCount=await page.locator('#messages .message').count();
  for(let i=0;i<100;i++)await call('checkpoint',{assignment_id:original2.id,operation_id:'browser-tick-'+i,checkpoint:{stage:'test',progress:'内部业务进展 '+i}});
  await page.waitForFunction(()=>document.querySelector('#collaboration-progress')?.textContent==='内部业务进展 99');
  assert.equal(await page.locator('#messages .message').count(),publicCount);
  await call('checkpoint',{assignment_id:original2.id,operation_id:'browser-no-approval',waiting:'缺少工具权限；当前后端没有可交互审批入口',checkpoint:{stage:'blocked',progress:'需要恢复原工具权限'}});
  if(!await page.locator('#collaboration-evidence').isVisible())await page.locator('#collaboration-diagnostics summary').click();await page.locator('#collaboration-evidence').getByText('缺少工具权限',{exact:false}).waitFor();
  assert.equal(await page.locator('#collaboration-detail button').filter({hasText:/批准|同意授权/}).count(),0);
  console.log('task drafts/targets, late-response fencing, private records and 100 quiet updates passed');

  // Changing the persisted limit below occupied slots does not evict workers.
  await page.locator('#collaboration-back').click();if(!await page.locator('#collaboration-dispatch-toggle').isVisible())await page.locator('#collaboration-control-summary').click();await page.locator('#collaboration-dispatch-toggle').click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-dispatch-toggle')?.textContent==='继续派发');
  if(!await page.locator('#collaboration-parallel-summary').isVisible())await page.locator('#collaboration-control-summary').click();if(!await page.locator('#collaboration-limit').isVisible())await page.locator('#collaboration-parallel-summary').click();await page.locator('#collaboration-limit').fill('1');await page.locator('#collaboration-save-limit').click();
  v=await view();assert.equal(v.control.max_parallel_workers,1);assert.equal(v.assignments.filter(a=>a.phase!=='archived').length,2);
  await page.reload();await openCollaboration();await page.locator('#collaboration-info-summary').click();await page.locator('#collaboration-scope').getByText('并发上限 1',{exact:false}).waitFor();await page.locator('#collaboration-info-summary').click();
  if(!await page.locator('#collaboration-parallel-summary').isVisible())await page.locator('#collaboration-control-summary').click();if(!await page.locator('#collaboration-limit').isVisible())await page.locator('#collaboration-parallel-summary').click();await page.locator('#collaboration-limit').fill('2');await page.locator('#collaboration-save-limit').click();await page.locator('#collaboration-control-summary').click();await page.locator('#collaboration-dispatch-toggle').click();
  v=await until(v=>!v.control.dispatch_paused&&v.control.max_parallel_workers===2);

  // Make eight additional, fully settled original identities through managed
  // stop/resume operations. Histories remain folded and publicly quiet.
  for(let i=0;i<8;i++){
   v=await view();const old=current(v,'2');
   if(i===0){
    await page.locator('#collaboration-task-2').click();
    if(!await page.locator('#collaboration-stop-task').isVisible())await page.locator('#collaboration-task-controls summary').click();const stopped=page.locator('#collaboration-stop-task').click();
    await page.waitForFunction(()=>document.querySelector('#collaboration-status')?.textContent.includes('停止处理中'));
    await shot('stopping-settlement');await stopped;
    await page.waitForFunction(()=>document.querySelector('#collaboration-status')?.textContent.includes('已归档'));
    assert.equal(await page.locator('#collaboration-send').isDisabled(),true);
    assert.match(await page.locator('#collaboration-target').textContent(),/原执行已结束/);
    // An explicit lead target keeps its own draft; the retired worker draft is retained.
    await page.locator('#collaboration-target').selectOption(v.scope.lead.membership_id);
    assert.equal(await page.locator('#collaboration-input').inputValue(),'');
    await page.locator('#collaboration-back').click();
   }else await control('stop_task',{assignment_id:old.id});
   await control('continue_task',{task:old.task});
   v=await until(v=>current(v,'2')?.id!==old.id&&run(v,current(v,'2'))?.phase==='running');
  }
  assert.ok(v.assignments.length>=10);
  await page.locator('#collaboration-members-tab').click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-list summary')?.textContent.includes('8'));
  assert.equal(await page.locator('#collaboration-list details').evaluate(n=>n.open),false);
  await page.locator('#collaboration-list summary').click();await page.locator('#collaboration-member-'+original2.id).click();
  assert.match(await page.locator('#collaboration-status').textContent(),/已归档/);
  await page.locator('#collaboration-back').click();await page.locator('#collaboration-tasks-tab').click();
  assert.equal(await page.locator('#messages .message').count(),publicCount);
  console.log('persisted parallel limit, stop settlement, explicit stale-target selection and ten participant identities passed');

  // Phone navigation retains task draft and exact target; reconnect restores
  // the original question and answer without asking again.
  await page.setViewportSize({width:390,height:844});await page.locator('#collaboration-task-3').click();
  await page.locator('#collaboration-input').fill('手机前端草稿');await page.locator('#collaboration-activity').click();await page.locator('#close-activity').click();
  assert.equal(await page.locator('#collaboration-input').inputValue(),'手机前端草稿');
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);await shot('multi-phone-answer');
  await page.context().setOffline(true);await page.waitForTimeout(500);assert.match(await page.locator('#collaboration-freshness').textContent(),/中断|同步/);
  await page.context().setOffline(false);await page.reload();await page.locator('#app-loading').waitFor({state:'hidden'});await page.locator(`[data-room-key*='${base.room_instance}'] .room-choice`).click();await openCollaboration();await page.locator('#collaboration-task-3').click();
  assert.equal(await page.locator('#collaboration-input').inputValue(),'手机前端草稿');await page.locator('#collaboration-questions').getByText(base.caller.id+'：保留按钮并提示',{exact:false}).waitFor();
  await page.locator('#collaboration-back').click();await page.setViewportSize({width:1440,height:1000});

  const commits={2:'c1'+'b'.repeat(64),3:'c1'+'c'.repeat(64),4:'c1'+'d'.repeat(64)};
  async function deliver(id){v=await view();const a=current(v,id),e=run(v,a);await call('delivery',{assignment_id:a.id,operation_id:'browser-delivery-'+id,delivery:{base:e.baseline,branch:'task/'+id,commit:commits[id],changes:['result-'+id+'.go'],verification_refs:['fixture: go test ./component-'+id+' — exit 0'],...(e.dependencies?{dependencies:e.dependencies}:{}),unverified:[]}});let status;for(let attempt=0;attempt<3;attempt++){status=await call('status',{assignment_id:a.id});const response=await page.request.post(endpoint+'/v1/collaboration/acceptance',{headers:{Origin:endpoint},data:{...base,assignment_id:a.id,operation_id:'browser-accept-'+id,expected_revision:status.revision,acceptance:{delivery_id:status.delivery_id,delivery_digest:status.delivery_digest,decision:'accepted',summary:'Controlled browser fixture review of the exact delivery',checks:[{commit:commits[id],description:'Controlled fixture evidence review',result:'passed',source:'manual',executor:base.caller.id,evidence:['fixture://component-'+id],required:true}],resolutions:[]}}});const result=await response.json();if(response.status()===200)break;assert.equal(result.reason,'execution_revision_conflict');assert.equal(result.outcome,'not_applied');assert.ok(attempt<2,JSON.stringify(result));}await call('finish',{assignment_id:a.id,operation_id:'browser-finish-'+id,action:'close_completed',delivery_id:status.delivery_id,acceptance_id:'browser-accept-'+id});}
  await deliver('2');
  v=await until(v=>current(v,'2').phase==='archived');assert.equal(current(v,'4'),undefined);
  await deliver('3');v=await until(v=>run(v,current(v,'4'))?.phase==='running');
  assert.deepEqual(run(v,current(v,'4')).dependencies.map(d=>d.commit).sort(),[commits[2],commits[3]].sort());
  await page.locator('#collaboration-task-4').click();await page.locator('#collaboration-dependencies').getByText(commits[2],{exact:false}).waitFor();
  assert.match(await page.locator('#collaboration-final').textContent(),/尚未完成/);
  await deliver('4');await page.locator('#collaboration-back').click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-final')?.textContent.includes('任务与集成交付已完成')).catch(async e=>{console.log('FINAL_UI',await page.locator('#collaboration-final').textContent(),'VIEW',JSON.stringify(await view()));throw e;});
  assert.match(await page.locator('#collaboration-final').textContent(),/目标分支合入／部署未执行/);await shot('final-delivery');await page.locator('#collaboration-delivery-open').click();await page.locator('#collaboration-final').waitFor({state:'visible'});await shot('final-delivery-info');await page.keyboard.press('Escape');await page.locator('#collaboration-close').click();try{await page.locator('#messages').getByText('协作集成交付完成',{exact:false}).waitFor();}catch(e){await shot('summary-failure');console.log('UPDATES',JSON.stringify(await page.evaluate(()=>window.observedUpdates)),'READ RESPONSES',JSON.stringify(readResponses.slice(-5)));console.log('MAIN',await page.locator('#messages').textContent(),'READS',JSON.stringify(reads.slice(-4)));if(reads.length){const last=reads.at(-1);console.log('DIRECT READ',await page.request.post(last.url,{headers:{Origin:endpoint},data:{...last.body,mode:'latest',latest:50,after:undefined,snapshot_seq:undefined}}).then(r=>r.text()));}throw e;}assert.equal(await page.locator('#messages .message').count(),publicCount+1);await shot('final-summary-main');await openCollaboration();
  await page.locator('#collaboration-task-4').click();assert.match(await page.locator('#collaboration-delivery').textContent(),new RegExp(commits[4]));assert.match(await page.locator('#collaboration-delivery').textContent(),/未验项/);
  // Explicit projection contrasts: pending review, unknown ownership and stale
  // source observations must suppress the success presentation.
  for(const contrast of ['review','unknown','stale','unverified']){
   console.log('projection contrast',contrast);
   // Each artificial source snapshot owns a fresh page. Navigating a page
   // with an intercepted in-flight refresh can cancel/handle that route.
   const sample=await browser.newPage({viewport:{width:1440,height:1000}});
   sample.setDefaultTimeout(25000);sample.on('pageerror',e=>errors.push(e.message));
   try{
    await sample.route('**/v1/collaboration/view',async route=>{
     const response=await route.fetch(),body=await response.json();
     body.tasks.find(t=>t.ref.native_id==='4').title='集成验证 · '+contrast;
     if(contrast==='review'){body.tasks.find(t=>t.ref.native_id==='4').review_pending=true;body.executions.at(-1).phase='submitted';}
     if(contrast==='unknown')body.executions.at(-1).phase='claim_unknown';
     if(contrast==='stale')body.stale=true;
     if(contrast==='unverified')body.executions.at(-1).delivery.unverified=['尚待独立集成检查'];
     const p=body.progress.tasks.find(p=>p.task_ref.native_id==='4');
     p.stage=contrast==='review'?'native_review':contrast==='unknown'?'unknown':contrast==='unverified'?'needs_verification':'completed';
     if(contrast!=='stale'){body.progress.counts.completed--;body.progress.counts[p.stage]=1;}else body.progress.freshness.stale=true;
     await route.fulfill({response,json:body});
    });
    await sample.goto(endpoint);await sample.locator('#app-loading').waitFor({state:'hidden'});
    await sample.locator(`[data-room-key*='${base.room_instance}'] .room-choice`).click();
    await sample.waitForFunction(()=>document.querySelector('#collaboration-open')?.getAttribute('aria-label')==='协作');
    await sample.locator('#collaboration-open').click();
    await sample.locator('#collaboration-task-4').getByText(contrast,{exact:false}).waitFor();
    assert.match(await sample.locator('#collaboration-final').textContent(),/尚未完成/);assert.equal(await sample.locator('#collaboration-delivery-open').isVisible(),false);if(contrast==='stale')assert.equal(await sample.locator('#collaboration-source-warning').isVisible(),true);
   }finally{await sample.unrouteAll({behavior:'wait'});await sample.close();}
  }
  assert.deepEqual(errors,[]);
  console.log('C4b: native dependency versions, final delivery evidence, review/unknown/stale contrasts, phone, keyboard, reentry and reconnect passed');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
