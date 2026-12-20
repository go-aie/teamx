const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const output=process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR;
 const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[];
 page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(15000);
 async function shot(name){if(output){fs.mkdirSync(output,{recursive:true});await page.screenshot({animations:'disabled',path:output+'/refinement-'+name+'.png'});}}
 const shortcuts=()=>page.locator('#conversation-actions > .conversation-shortcut').evaluateAll(nodes=>nodes.filter(n=>!n.hidden).map(n=>n.getAttribute('aria-label')));
 const menuOrder=()=>page.locator('#conversation-menu > .conversation-menu-row').evaluateAll(nodes=>nodes.filter(n=>!n.hidden).map(n=>n.querySelector('.conversation-menu-action').getAttribute('aria-label')));
 async function choose(room){await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();}
 try{
  // Allow CSS/module iteration against the same controlled Room backend without
  // recompiling embedded Go assets. Only the explicitly supplied UI root is read.
  if(process.env.TEAMX_REFINEMENT_ASSETS_DIR){
   const assets=path.resolve(process.env.TEAMX_REFINEMENT_ASSETS_DIR);
   await page.route('**/ui/**',async route=>{
    const name=path.resolve(assets,new URL(route.request().url()).pathname.slice('/ui/'.length));
    if(!name.startsWith(assets+path.sep))throw Error('UI path outside fixture root');
    const contentType=name.endsWith('.css')?'text/css':/\.(?:mjs|js)$/.test(name)?'text/javascript':name.endsWith('.svg')?'image/svg+xml':'application/octet-stream';
    await route.fulfill({contentType,body:fs.readFileSync(name)});
   });
  }
  await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
  await choose(fixture.direct);await page.waitForFunction(()=>!document.querySelector("#message-input").disabled);await page.locator('#conversation-calendar').waitFor({state:'visible'});
  assert.deepEqual(await shortcuts(),['任务','文件','日历','电脑','设置']);
  assert.deepEqual(await menuOrder(),['任务','文件','日历','电脑','设置']);
  await choose(fixture.room);await page.locator('#conversation-tasks[aria-controls=collaboration-page]').waitFor({state:'visible'});
  assert.deepEqual(await shortcuts(),['任务','文件','电脑','设置']);assert.deepEqual(await menuOrder(),await shortcuts());
  await page.locator('#room-menu-label').focus();await page.keyboard.press('ArrowDown');assert.equal(await page.evaluate(()=>document.activeElement.id),'conversation-open-tasks');
  await page.keyboard.press('End');assert.equal(await page.evaluate(()=>document.activeElement.id),'conversation-open-details');
  await page.locator('#conversation-pin-files').click();assert.deepEqual(await shortcuts(),['任务','电脑','设置']);assert.deepEqual(await menuOrder(),['任务','文件','电脑','设置']);
  await page.locator('#conversation-pin-files').click();await shot('entry-order');await page.keyboard.press('Escape');
  await page.locator('#conversation-tasks').click();await page.locator('#collaboration-task-4').waitFor();
  await page.waitForFunction(()=>document.querySelector('#collaboration-task-2-row .collaboration-stage')?.textContent==='执行中');
  const waiting=page.locator('#collaboration-task-4-row');
  assert.equal(await waiting.locator('.collaboration-stage').textContent(),'等待依赖');
  assert.equal(await waiting.locator('.collaboration-task-reason').textContent(),'等待 #2、#3 完成');
  assert.equal(await waiting.locator('.collaboration-task-worker').count(),0);assert.doesNotMatch(await waiting.textContent(),/继续执行|尚未安排执行者/);
  assert.equal(await page.locator('#collaboration-list .collaboration-task-worker').count(),2);
  for(const width of [null,400,390,320]){
   if(width===400){await page.locator('#member-resizer').focus();await page.keyboard.press('Home');await page.waitForFunction(()=>Math.round(document.querySelector('#collaboration-page').getBoundingClientRect().width)===400);}
   if(width&&width<400)await page.setViewportSize({width,height:844});
   const label=width||'desktop';
   assert.equal(await page.locator('.collaboration-header #collaboration-info').count(),0);
   const row=await page.locator('.collaboration-progress-row').boundingBox(),actions=await page.locator('.collaboration-summary-actions').boundingBox();
   assert.ok(actions.y>=row.y&&actions.y+actions.height<=row.y+row.height+1);
   const summary=await page.locator('.collaboration-summary-item').evaluateAll(nodes=>nodes.map(n=>({whiteSpace:getComputedStyle(n).whiteSpace,height:n.getBoundingClientRect().height,lineHeight:parseFloat(getComputedStyle(n).lineHeight)||parseFloat(getComputedStyle(n).fontSize)*1.5})));
   assert.ok(summary.length>=3);for(const item of summary){assert.equal(item.whiteSpace,'nowrap');assert.ok(item.height<=item.lineHeight+1);}
   const [heading,badge,taskTitle,reason]=await waiting.evaluate(row=>['heading','stage','title','reason'].map(part=>{
    const selector=part==='stage'?'.collaboration-stage':'.collaboration-task-'+part;
    return row.querySelector(selector).getBoundingClientRect().toJSON();
   }));
   assert.ok(badge.x>=heading.x&&badge.x+badge.width<=heading.x+heading.width+1);
   const panelWidth=await page.locator('#collaboration-page').evaluate(n=>n.clientWidth);
   if(panelWidth<=460)assert.ok(badge.y>=taskTitle.y+taskTitle.height-1,'narrow rows show the title before the status');
   else assert.ok(badge.x>=taskTitle.x+taskTitle.width-1,'wide rows align the status to the right of the title');
   assert.ok(reason.y>=badge.y+badge.height-1);
   assert.equal(await waiting.evaluate(n=>getComputedStyle(n,'::before').content),'none');
   for(const [id,name]of [['collaboration-list-view','列表'],['collaboration-topology-tab','依赖图']]){const button=page.locator('#'+id);assert.equal(await button.getAttribute('aria-label'),name);assert.equal(await button.locator('svg').count(),1);assert.equal(await button.textContent(),'');}
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);await shot(label+'-list');
   await page.locator('#collaboration-info-summary').click();await page.locator('#collaboration-occupancy').waitFor({state:'visible'});
   const panel=await page.locator('#collaboration-page').boundingBox(),info=await page.locator('#collaboration-info .collaboration-menu-body').boundingBox();
   assert.ok(info.x>=panel.x&&info.x+info.width<=panel.x+panel.width+1);await shot(label+'-info');await page.keyboard.press('Escape');
   assert.equal(await page.locator('#collaboration-page').isVisible(),true);
   await page.locator('#collaboration-filter').click();
   if(await page.evaluate(()=>CSS.supports('appearance','base-select'))){
    const options=await page.locator('#collaboration-filter option').evaluateAll(nodes=>nodes.map(n=>{const range=document.createRange();range.selectNodeContents(n);return {whiteSpace:getComputedStyle(n).whiteSpace,height:range.getBoundingClientRect().height,lineHeight:parseFloat(getComputedStyle(n).lineHeight),width:n.getBoundingClientRect().width,scroll:n.scrollWidth,client:n.clientWidth};}));
    for(const option of options){assert.equal(option.whiteSpace,'nowrap');assert.ok(option.height<=option.lineHeight+1,JSON.stringify(option));assert.ok(option.scroll<=option.client+1,JSON.stringify(option));}
   }
   await shot(label+'-filter');await page.keyboard.press('Escape');assert.equal(await page.locator('#collaboration-page').isVisible(),true);
  }
  await waiting.click();await page.locator('#collaboration-detail').waitFor({state:'visible'});
  assert.match(await page.locator('#collaboration-next').textContent(),/下一步（前置任务 #2）：执行者 · worker-[a-z0-9]+ · 继续执行/);
  await shot('dependency-next');await page.locator('#collaboration-back').click();
  await page.locator('#collaboration-topology-tab').focus();await page.keyboard.press(' ');await page.locator('.collaboration-graph-node').first().waitFor();
  assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');await shot('phone-graph');
  assert.equal(await page.locator('#graph-collaboration-task-4 .collaboration-graph-reason').count(),0);
  assert.equal(await page.locator('.collaboration-graph-node .collaboration-graph-dependencies').count(),0);
  assert.match(await page.locator('#graph-collaboration-task-4-open').getAttribute('aria-label'),/前置：#2、#3/);
  // Read-only projection samples cover completed and uncertain executions.
  // These UI samples do not complete tasks or change the controlled backend.
  let detailSample=false;
  const commit='c15dcb8eed0177581f05c969d8b646c93719397c75';
  await page.route('**/v1/collaboration/view',async route=>{
   const response=await route.fetch(),body=await response.json();
   for(const p of body.progress.tasks){
    if(p.task_ref.native_id==='2'){p.stage='completed';p.runtime_state='retired';p.reasons=[];p.next={owner:'none',action:'none'};}
    if(p.task_ref.native_id==='3'){p.stage='unknown';p.reasons=[{code:'execution_blocked'},{code:'execution_error'}];p.next={owner:'operator',action:'reconcile'};}
    if(p.task_ref.native_id==='4')p.reasons=p.reasons.filter(r=>r.code!=='dependency_incomplete'||r.task_ref?.native_id!=='2');
   }
   body.progress.counts={};for(const p of body.progress.tasks)if(!p.container)body.progress.counts[p.stage]=(body.progress.counts[p.stage]||0)+1;
   if(detailSample){
    const a=body.assignments.find(a=>a.task.native_id==='2'),e=body.executions.find(e=>e.assignment.id===a.id),p=body.progress.tasks.find(p=>p.task_ref.native_id==='2');
    const t=body.tasks.find(t=>t.ref.native_id==='2');t.body='定义 tasks 表字段（id、title、status、owner、due_at），编写迁移脚本与基础校验。';t.acceptance='验收：迁移可在空库执行成功；字段约束与索引符合规格。';
    a.phase='archived';a.worker.membership_id='retired-detail-worker';e.assignment=a;e.phase='completed';
    e.delivery_id='detail-delivery';e.current_acceptance_id='';e.baseline='a'.repeat(40);e.accepted_by='agent:collaboration-lead/raw-membership';
    e.checkpoint={progress:'已完成 tasks 表字段、迁移与基础校验。'+('长业务进展报告 without_newline '.repeat(30))};
    e.delivery={branch:'task/2-task-model-migrations',commit,changes:['taskboard/migrate.py','taskboard/schema.py','tests/test_migrate.py','docs/'+('long_path_'.repeat(35))+'.md'],verification_refs:['python3 -m unittest discover -s tests -p test_*.py; author reports 44 tests passed. '+('long_verification_evidence '.repeat(50))],unverified:['Python 3.10–3.13 尚未在本次环境验证；当前报告仅覆盖 Python 3.14.3。','另一个任务分支仍使用旧索引，需要后续核对。'+('original_limitation_'.repeat(40))],notes:['定义任务数据模型，新增迁移与基础校验；交付已发布到任务分支。','完整作者说明：'+('long_author_notes '.repeat(60))]};
    e.verification={commit};e.acceptances=[{id:'old-review',delivery_id:'old-delivery',decision:'accepted',summary:'旧版本的独立核验记录',checks:[{commit:'old',source:'independent_execution',result:'passed'}]}];
    p.assignment_id=a.id;p.delivery={id:e.delivery_id,commit,version_verified:true,acceptance:'legacy_completed'};
   }
   await route.fulfill({response,json:body});
  });
  await page.setViewportSize({width:1440,height:1000});
  await page.locator('#collaboration-close').click();await page.locator('#conversation-tasks').click();
  await page.locator('#collaboration-list-view').click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-task-2')?.dataset.stage==='completed');
  assert.equal(await page.locator('#collaboration-task-2-row .collaboration-task-meta').count(),1);
  assert.equal(await page.locator('#collaboration-task-2-row .collaboration-stage').textContent(),'已完成');
  assert.equal(await page.locator('#collaboration-task-3-row .collaboration-stage').textContent(),'状态待核实');
  assert.equal(await page.locator('#collaboration-task-3-row .collaboration-task-reason').textContent(),'当前执行出现错误');
  assert.equal(await waiting.locator('.collaboration-task-reason').textContent(),'等待 #3 完成');
  assert.doesNotMatch(await page.locator('#collaboration-list').textContent(),/下一步|执行者：执行者/);
  await shot('shared-summary-list');
  await page.locator('#collaboration-task-3').click();
  assert.equal(await page.getByRole('button',{name:'核对执行权',exact:true}).isVisible(),true);
  assert.match(await page.locator('#collaboration-reasons').textContent(),/原执行权或写入结果尚未确认/);
  assert.match(await page.locator('#collaboration-full-reasons').textContent(),/执行受阻\n当前执行出现错误/);
  await page.locator('#collaboration-back').click();await page.locator('#collaboration-topology-tab').click();
  assert.equal(await page.locator('#graph-collaboration-task-3 .collaboration-graph-reason').textContent(),'当前执行出现错误');
  assert.equal(await page.locator('#graph-collaboration-task-4 .collaboration-graph-reason').count(),0);
  assert.equal(await page.locator('#graph-collaboration-task-2 .collaboration-graph-reason').count(),0);
  assert.equal(await page.locator('.collaboration-graph-node .collaboration-graph-dependencies').count(),0);
  await page.locator('#collaboration-expand').click();await page.getByRole('button',{name:'适应视图',exact:true}).click();await shot('shared-summary-graph');
  await page.setViewportSize({width:390,height:844});await page.getByRole('button',{name:'适应视图',exact:true}).click();
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);await shot('shared-summary-phone');
  detailSample=true;
  await page.setViewportSize({width:1440,height:1000});
  await page.locator('#collaboration-list-view').click();await page.locator('#collaboration-task-2').click();
  await page.waitForFunction(()=>document.querySelector('#collaboration-delivery-summary')?.textContent.startsWith('定义任务数据模型'));
  assert.equal(await page.locator('#collaboration-status').textContent(),'已完成');
  assert.match(await page.locator('#collaboration-execution-meta').textContent(),/已归档/);
  assert.equal(await page.locator('#collaboration-next').isVisible(),false);
  assert.equal(await page.locator('#collaboration-activity').count(),0);
  assert.equal(await page.locator('#collaboration-activity-unavailable').textContent(),'执行者已归档，执行活动不可用');
  assert.equal(await page.locator('#collaboration-delivery-report').evaluate(n=>n.open),false);
  assert.equal(await page.locator('#collaboration-verification-report').evaluate(n=>n.open),false);
  assert.equal(await page.locator('#collaboration-progress-details').evaluate(n=>n.open),false);
  assert.equal(await page.locator('#collaboration-records').evaluate(n=>n.open),false);
  assert.match(await page.locator('#collaboration-delivery-facts').textContent(),/已核实准确版本/);
  assert.match(await page.locator('#collaboration-delivery-facts').textContent(),/已提供 1 条报告/);
  assert.match(await page.locator('#collaboration-delivery-facts').textContent(),/暂无当前版本的独立核验记录/);
  assert.equal(await page.locator('#collaboration-limitations').isVisible(),true);
  assert.match(await page.locator('#collaboration-limitations-list').textContent(),/Python 3.10–3.13/);
  assert.match(await page.locator('#collaboration-operation-scope').textContent(),/目标分支合入／部署未执行/);
  assert.equal(await page.locator('#collaboration-copy-commit').textContent(),commit.slice(0,12));
  await page.evaluate(()=>Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async value=>{window.copiedTaskVersion=value;}}}));
  await page.locator('#collaboration-copy-commit').click();assert.equal(await page.evaluate(()=>window.copiedTaskVersion),commit);
  for(const width of [1440,390,320]){
   await page.setViewportSize({width,height:width===1440?1000:844});
   await page.locator('#collaboration-detail').evaluate(n=>n.scrollTop=0);
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
   assert.equal(await page.locator('.collaboration-detail-content').evaluate(n=>n.clientWidth<=880&&n.scrollWidth<=n.clientWidth),true);
   await shot('task-detail-'+width);
  }
  await page.locator('#collaboration-limitations-open').click();
  assert.equal(await page.locator('#collaboration-delivery-report').evaluate(n=>n.open),true);
  assert.match(await page.locator('#collaboration-delivery').textContent(),/original_limitation_/);
  assert.equal(await page.locator('#collaboration-delivery').evaluate(n=>n.scrollWidth<=n.clientWidth),true);
  await page.evaluate(()=>window.dispatchEvent(new Event('online')));
  await page.waitForFunction(value=>document.querySelector('#collaboration-copy-commit')?.textContent===value,commit.slice(0,12));
  assert.equal(await page.locator('#collaboration-delivery-report').evaluate(n=>n.open),true,'refresh retains disclosure state');
  await page.locator('#collaboration-verification-report > summary').click();
  assert.match(await page.locator('#collaboration-author-verification').textContent(),/long_verification_evidence/);
  assert.equal(await page.locator('#collaboration-author-verification').evaluate(n=>n.scrollWidth<=n.clientWidth),true);
  await shot('task-detail-expanded-reports');
  assert.deepEqual(errors,[]);console.log('Incremental refinement passed: shared entry/menu/keyboard order, pinning, progress-row menus, icon views, single-line picker, adjacent task status and exact dependency-next target; desktop/400/390/320px.');
 }catch(e){await shot('failure');console.log((await page.locator('#collaboration-page').innerText()).slice(0,2500));throw e;}
 finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
