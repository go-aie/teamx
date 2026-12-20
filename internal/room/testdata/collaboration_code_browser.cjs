const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[];
  page.setDefaultTimeout(20000);page.on('pageerror',e=>errors.push(e.message));
  const repo={provider:'git',instance:'local',repository_id:'code/repository'};
  const bindings={task_binding:{provider:'tasks',instance:'task-host',scope:'task/scope'},repository_binding:{repository:repo},review_binding:{provider:'reviews',instance:'review-host',scope:'review/scope'}};
  const snapshot={review:{...bindings.review_binding,repository:repo,native_id:'review-original'},head:{repository:repo,id:'author-full-version'},target:{branch:{repository:repo,name:'epic'},version:{repository:repo,id:'observed-target'}},token:'opaque-review-token'};
  let stage='awaiting_review',codeMode=true,automatic;
  const writes=[];
  page.on('request',r=>{
   const path=new URL(r.url()).pathname;
   if(path.includes('/v1/collaboration/')&&!path.endsWith('/view'))writes.push(path);
  });
  await page.route('**/v1/collaboration/view',async route=>{
   const response=await route.fetch(),view=await response.json();
   if(!codeMode||view.room_instance!==fixture.room.room_instance)return route.fulfill({response});
   const e=view.executions.find(e=>e.assignment.id===fixture.assignment),p=view.progress.tasks.find(p=>p.assignment_id===fixture.assignment);
   view.scope.code_policy={bindings,target:{name:'main'},epic:{name:'epic'},authorization:{merge_epic:true}};
   p.stage=stage;p.next={owner:stage==='merge_pending'?'operator':'lead',action:stage==='merge_pending'?'reconcile':'verify_merge_result'};
   p.code={bindings,preparation:{state:'prepared',branch:{name:'task/one'},base:{id:'initial-base'}},reviews:[{state:'saved',request_id:'review-request',snapshot}],merges:stage==='merged_awaiting_verification'?[{state:'merged',request_id:'merge-request',receipt:{author_head:snapshot.head,target_before:{id:'actual-target-input'},result:{id:'landed-result'}}}]:[],local_settled:false};
   if(stage==='merged_awaiting_task_completion')p.code.completion={request_id:'original-close',merge_request_id:'original-merge',state:'pending',source_completed:false};
   if(automatic){
    const {owner,action,reason}=automatic;
    p.next={owner,action};p.reasons=reason?[{code:reason,owner}]:[];
    p.code.merge_mode='auto';
    if(reason==='merge_check_timeout')p.code.merge_check={attempts:2,failure:{stage:'merge_review_read',reason:'timeout'},retry_at:new Date(Date.now()+20000).toISOString()};
   }
   view.progress.counts={[stage]:1};
   e.delivery={base:'initial-base',branch:'task/one',commit:snapshot.head.id,changes:['source.go'],unverified:[]};e.delivery_id='delivery';e.current_acceptance_id='author-conclusion';p.delivery={id:'delivery',commit:snapshot.head.id,acceptance:'accepted'};
   e.acceptances=[{id:'author-conclusion',decision:'accepted',reviewer:'lead/real-membership',delivery_id:'delivery',created_at:new Date().toISOString(),summary:'Actual author-version report',subject:{stage:'author',snapshot,version:snapshot.head}}];
   await route.fulfill({response,json:view});
  });
  await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
  await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();
  await page.locator('#conversation-tasks').click();
  await page.locator('#collaboration-info-summary').click();
  const policy=page.locator('#collaboration-code-policy');await policy.waitFor({state:'visible'});
  assert.match(await page.locator('#collaboration-code-availability').innerText(),/原子保护.*安全任务收尾/);
  for(const text of ['task/scope','code/repository','review/scope','最终目标：main','等待用户授权','不含部署'])assert.ok((await policy.innerText()).includes(text),text);
  await page.keyboard.press('Escape');
  const task=()=>page.locator('#collaboration-list button.collaboration-task').first();
  const row=()=>task().locator('..');
  for(const [owner,action,reason,label] of [
   ['service','automatic_merge','','等待自动合入'],
   ['service','automatic_merge','merge_check_timeout','合入检查超时，将自动重试'],
   ['service','reconcile','merge_observing','正在核对原合入结果'],
   ['operator','reconcile','merge_check_failed','合入检查待核对'],
   ['lead','request_changes','merge_conflict','合入冲突待处理'],
  ]){
   automatic={owner,action,reason};stage=reason==='merge_observing'?'merge_pending':'awaiting_review';
   await page.locator('#collaboration-close').click();await page.locator('#conversation-tasks').click();
   await row().getByText(label,{exact:true}).waitFor();
   assert.ok((await task().getAttribute('aria-label')).includes(label));
   if(owner==='service')assert.equal(await page.locator('#conversation-tasks').getAttribute('data-pending'),'');
  }
  automatic=undefined;
  for(const [next,label] of [['awaiting_review','待评审'],['merge_pending','合并排队，待确认'],['merged_awaiting_task_completion','已合入，待任务收尾'],['source_completed_awaiting_settlement','来源已完成，待本地结清'],['merged_awaiting_verification','已合入，待结果核验']]){
   stage=next;await page.locator('#collaboration-close').click();await page.locator('#conversation-tasks').click();
   await page.waitForFunction(s=>document.querySelector('#collaboration-list button.collaboration-task')?.dataset.stage===s,next);
   await row().getByText(label,{exact:true}).waitFor();
   assert.ok((await task().getAttribute('aria-label')).includes(label));
  }
  await task().click();await page.locator('#collaboration-code-records summary').click();
  for(const text of ['author-full-version','opaque-review-token','observed-target','actual-target-input','landed-result','尚未确认物理结清'])assert.ok((await page.locator('#collaboration-code-facts').innerText()).includes(text),text);
  await page.locator('#collaboration-verification-report > summary').click();
  await page.locator('#collaboration-acceptance-author-conclusion-summary').click();
  assert.match(await page.locator('#collaboration-acceptance-author-conclusion').innerText(),/作者版本核验 · 负责人报告/);
  for(const width of [400,390]){
   await page.setViewportSize({width,height:844});
   const panel=await page.locator('#collaboration-page').boundingBox();
   const facts=await page.locator('#collaboration-code-facts').boundingBox();
   assert.ok(facts.x>=panel.x&&facts.x+facts.width<=panel.x+panel.width+1);
   assert.equal(await page.locator('#collaboration-code-facts').evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
  }
  if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+'/code-receipts-phone.png'});}
  await page.setViewportSize({width:1440,height:1000});stage='merged_awaiting_task_completion';await page.locator('#collaboration-close').click();await page.locator('#conversation-tasks').click();
  if(!await page.locator('#collaboration-code-records').isVisible())await task().click();
  if(!await page.locator('#collaboration-code-records').evaluate(n=>n.open))await page.locator('#collaboration-code-records summary').click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-code-facts')?.textContent.includes('original-close'));
  const pendingText=await page.locator('#collaboration-code-facts').innerText();
  await page.setViewportSize({width:390,height:844});
  assert.match(pendingText,/人工核对/);assert.match(pendingText,/不重放或解锁依赖/);assert.doesNotMatch(pendingText,/已确认来源完成/);
  assert.equal(await page.locator('#collaboration-code-facts').evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
  codeMode=false;await page.setViewportSize({width:1440,height:1000});await page.locator('#collaboration-close').click();await page.locator('#conversation-tasks').click();
  await page.locator('#collaboration-back').click();await task().click();
  assert.equal(await page.locator('#collaboration-code-records').isVisible(),false);
  assert.deepEqual(writes,[]);
  assert.deepEqual(errors,[]);console.log('Code UI: distinct sources, stages, exact receipts, reported verification and mobile wrapping passed. Public response fixtures only; no native code writes.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
