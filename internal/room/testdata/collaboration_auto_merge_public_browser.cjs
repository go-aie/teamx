const assert=require('node:assert/strict');
const fs=require('node:fs');
function isCollaborationWrite(url) {
 const path=new URL(url).pathname.replace(/^\/s\/[a-f0-9]{32}(?=\/)/,'');
 return ['/v1/collaboration/startup-confirm','/v1/collaboration/operation'].includes(path);
}
module.exports={isCollaborationWrite};
if(require.main===module)(async()=>{
 const {chromium}=require('playwright');
 const [input,endpoint,phase]=process.argv.slice(2),q=JSON.parse(fs.readFileSync(input));
 const browser=await chromium.launch({headless:true});
 let page,passed=false;const errors=[],writes=[];
 try{
  const context=await browser.newContext({viewport:{width:1440,height:1000}});
  const login=await context.request.post(endpoint+'/v1/access/login',{headers:{Origin:endpoint},data:{token:fs.readFileSync(q.token_file,'utf8')}});assert.equal(login.status(),200);
  page=await context.newPage();page.setDefaultTimeout(180000);
  page.on('pageerror',e=>errors.push(e.message));
  page.on('request',r=>{if(r.method()==='POST'&&isCollaborationWrite(r.url()))writes.push(r.postDataJSON());});
  await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
  const room=phase==='startup'?q.source:JSON.parse(fs.readFileSync(q.output+'/created-room.json'));
  await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();
  if(phase==='startup'){
   const card=page.locator('.collaboration-startup-card').last();await card.waitFor();
   assert.ok((await card.innerText()).includes(q.diamond.target),'startup must name exact approved target');
   assert.equal(await card.getByLabel('最终目标分支',{exact:true}).inputValue(),q.diamond.target);
   const parallel=q.codex_worker?1:2;
   assert.equal(await card.getByLabel('最多同时执行几项任务',{exact:true}).inputValue(),String(parallel));
   if(q.codex_worker)await require('./collaboration_codex_startup.cjs').selectCodex(card);
   await card.getByRole('group',{name:'子任务合入方式'}).getByRole('radio',{name:/自动合入/}).check();
   await page.screenshot({path:q.output+'/startup-1440.png'});
   await card.getByRole('button',{name:'开始协作',exact:true}).click();
   await card.getByRole('button',{name:'进入协作',exact:true}).waitFor();
   assert.equal(writes.length,1,'no automatic startup recovery');
   assert.equal(writes[0].subtask_merge_mode,'auto');
   assert.equal(writes[0].max_parallel_workers,parallel);
   if(q.codex_worker)assert.equal(writes[0].worker_backend,'codex');
   assert.equal(writes[0].target_branch,q.diamond.target);
  }else{
   assert.equal(phase,'authorize');
   const op=JSON.parse(fs.readFileSync(q.output+'/authorize-operation.json'));
   assert.equal(String(op.task_ref.native_id),String(q.tasks[3]));
   assert.equal(op.target.name,q.diamond.target);
   if(await page.locator('#collaboration-open').isVisible())await page.locator('#collaboration-open').click();
   else{await page.locator('#room-menu-label').click();await page.locator('#conversation-open-collaboration').click();}
   await page.locator('#collaboration-page').waitFor();
   await page.locator('#collaboration-list').getByRole('button',{name:new RegExp('^#'+op.task_ref.native_id+'\\s')}).click();
   const card=page.locator(`.collaboration-operation-card[data-kind="final_authorization"]:has([id="${op.operation_id}-heading"])`).last();
   await card.waitFor();assert.equal(await card.getAttribute('data-status'),'pending');
   assert.ok((await card.innerText()).includes(q.diamond.target),'authorization must name approved target');
   for(const width of [1440,390]){
    await page.setViewportSize({width,height:1000});
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
    await page.screenshot({path:q.output+`/authorize-${width}.png`});
   }
   await page.setViewportSize({width:1440,height:1000});
   await card.getByRole('button',{name:/授权本次协作合入/}).click();
   await page.waitForFunction(id=>[...document.querySelectorAll('.collaboration-operation-card')].some(n=>n.querySelector(`[id="${id}-heading"]`)&&n.dataset.status==='resolved'),op.operation_id);
   assert.equal(writes.length,1);assert.equal(writes[0].action,'authorize_final');
   assert.equal(writes[0].operation_id,op.operation_id);
   assert.equal(writes[0].assignment_id,op.assignment_id);
   assert.equal(writes[0].notice_seq,op.notice_seq);
  }
  assert.deepEqual(errors,[]);
  passed=true;
 }finally{
  fs.writeFileSync(q.output+`/${phase}-browser.json`,JSON.stringify({status:passed?'passed':'failed',errors,writes},null,2),{mode:0o600});
  if(!passed&&page)try{await page.screenshot({path:q.output+`/${phase}-failed.png`,timeout:5000});}catch{}
  await browser.close();
 }
})().catch(e=>{console.error(e);process.exit(1)});
