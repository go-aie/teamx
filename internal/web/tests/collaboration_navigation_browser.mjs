// Production page and modules with synthetic read APIs; no installed service or provider writes.
import assert from 'node:assert/strict';
import {createServer} from 'node:http';
import {readFile,mkdir} from 'node:fs/promises';
import {createRequire} from 'node:module';
import {resolve,extname,sep} from 'node:path';
import {fileURLToPath} from 'node:url';
import {collaborationNavigationFixture} from './collaboration_navigation_fixture.mjs';
import {checkCollaborationStates,checkBuiltinIntegration} from './collaboration_state_browser_checks.mjs';

const {chromium}=createRequire(new URL('../../../packaging/verifier/package.json',import.meta.url))('playwright');
const assets=fileURLToPath(new URL('../assets/',import.meta.url)),output=resolve(process.argv[2]||'.local/acceptance/collaboration-navigation');
await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,'index.html'),'utf8')).replace('<script type="module" src="/ui/app.js"></script>','');
const errors=[];
let api;
const server=createServer(async(req,res)=>{
  try {
    const url=new URL(req.url,'http://fixture');
    if(url.pathname==='/v1/updates'){
      res.writeHead(200,{'Content-Type':'text/event-stream','Cache-Control':'no-store'});
      res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:'collaboration-navigation',service_epoch:api.epoch,connection_id:'one',global_versions:{settings:'1',catalog:'1',platforms:'1'}})}\n\n`);return;
    }
    if(url.pathname.startsWith('/v1/')){
      let raw='';for await(const part of req)raw+=part;
      let data;
      if(url.pathname==='/v1/access/session')data={login_enabled:false};
      else if(url.pathname==='/v1/info')data={room_id:'R',room_instance:'instance-R',service_epoch:api.runtimeEpoch};
      else if(url.pathname==='/v1/member/input-attention')data={version:0,platforms:[]};
      else if(url.pathname==='/v1/platforms/interactions/list')data={interactions:[],selections:[]};
      else try{data=await api.request(url.pathname+url.search,raw?JSON.parse(raw):undefined);}
      catch(error){if(error.message.startsWith('Unexpected ')){res.writeHead(404);res.end('{}');return;}throw error;}
      if(url.pathname==='/v1/ui'||url.pathname==='/v1/rooms')data={...data,installation_id:'collaboration-navigation',time_zone:'Asia/Shanghai',settings_version:1};
      res.writeHead(200,{'Content-Type':'application/json'});res.end(JSON.stringify(data));return;
    }
    if(url.pathname==='/'){res.writeHead(200,{'Content-Type':'text/html; charset=utf-8'});res.end(html);return;}
    if(url.pathname==='/favicon.ico'){res.writeHead(204);res.end();return;}
    const path=resolve(assets,url.pathname.replace(/^\/ui\//,''));assert.ok(path.startsWith(resolve(assets)+sep));
    res.writeHead(200,{'Content-Type':extname(path)==='.css'?'text/css':extname(path)==='.svg'?'image/svg+xml':'text/javascript'});res.end(await readFile(path));
  }catch(error){errors.push(error.stack);res.writeHead(500);res.end('{}');}
});
await new Promise(done=>server.listen(0,'127.0.0.1',done));
const browser=await chromium.launch({headless:true});
try {
  for(const [name,width,height] of [['desktop',1440,900],['phone-400',400,844],['phone',390,844],['small-phone',320,740]]){
    api=collaborationNavigationFixture();
    api.members[1].agent_id='worker-db52f094be0fd5b47cad01a3e843cd1d';
    api.view.assignments[0].worker.agent_id=api.members[1].agent_id;
    api.view.assignments.push(...Array.from({length:25},(_,i)=>({...api.view.assignments[0],id:`history-${i}`,phase:'archived'})));
    const context=await browser.newContext({viewport:{width,height},isMobile:width<640,hasTouch:width<640}),page=await context.newPage();
    page.setDefaultTimeout(10000);page.on('pageerror',error=>errors.push(error.stack));
    await page.goto(`http://127.0.0.1:${server.address().port}`);
    await page.evaluate(async()=>{window.navigationApp=await(await import('/ui/application.mjs')).createApp();});
    await page.waitForFunction(()=>document.getElementById('connection').textContent==='服务已连接');
    if(width<640)await page.getByRole('button',{name:/Review/}).first().click();
    assert.equal(await page.locator('#members .member-name').nth(1).textContent(),'worker-db52f094');
    if(width>=640){
      await page.locator('#conversation-details').click();
      await page.locator('#toggle-member-list').click();
      await page.screenshot({path:resolve(output,`${name}-worker-members.png`)});
    }
    await page.evaluate(()=>document.querySelectorAll('.member-summary')[1].click());
    await page.locator('#agent-tab-inbox').click();
    if(width<640){
      await page.locator('#close-activity').click();
      await page.locator('#activity-dialog').waitFor({state:'hidden'});
      if(await page.locator('#close-mobile-members').isVisible())await page.locator('#close-mobile-members').click();
    }
    const clickTool=async id=>{
      if(width>=640)await page.locator(id).click();
      else {await page.locator('#room-menu-label').click();const target={'#conversation-tasks':'#conversation-open-tasks','#conversation-files':'#conversation-open-files','#conversation-details':'#conversation-open-details'}[id];await page.locator(target).click();}
    };
    await clickTool('#conversation-tasks');
    if(width>=640)await page.locator('#collaboration-expand').click();
    const worker=page.locator('#collaboration-list .collaboration-task-worker');
    assert.equal(await worker.locator('.collaboration-worker-name').textContent(),'worker-db52f094');
    assert.equal(await worker.getAttribute('title'),'执行者：'+api.members[1].agent_id);
    const checkWorker=async key=>{
      assert.equal(await worker.locator('.avatar').getAttribute('data-avatar-tone'),await page.locator('#members .avatar').nth(1).getAttribute('data-avatar-tone'));
      assert.equal(await worker.evaluate(el=>!!el.parentElement.closest('button')),false,'worker and task are separate buttons');
      const id=await worker.getAttribute('id');
      await worker.focus();await page.keyboard.press(key);
      await page.locator('#activity-dialog').waitFor({state:'visible'});
      assert.equal(await page.locator('#close-activity').getAttribute('aria-label'),'返回协作');
      await page.locator('#close-activity').click();
      await page.locator('#collaboration-list').waitFor({state:'visible'});
      await page.waitForFunction(id=>document.activeElement?.id===id,id);
      await page.locator('#collaboration-tasks-tab').focus();
    };
    const checkMeta=async()=>{
      const boxes=await page.locator('#collaboration-list .collaboration-task-meta').evaluateAll(elements=>elements.map(el=>{
        const box=el.getBoundingClientRect(),parent=el.closest('.collaboration-task-row,.collaboration-graph-node').getBoundingClientRect();
        return {inside:box.left>=parent.left&&box.right<=parent.right,children:[...el.children].every(child=>{const r=child.getBoundingClientRect();return r.left>=parent.left&&r.right<=parent.right;})};
      }));
      assert.ok(boxes.length&&boxes.every(box=>box.inside&&box.children),JSON.stringify(boxes));
    };
    await checkWorker('Enter');await checkMeta();await page.screenshot({path:resolve(output,`${name}-worker-list.png`)});
    if(width>=640)await page.locator('.collaboration-task-row').screenshot({path:resolve(output,`${name}-worker-list-detail.png`)});
    await page.locator('#collaboration-topology-tab').click();
    assert.equal(await worker.locator('.collaboration-worker-name').textContent(),'worker-db52f094');
    await checkWorker('Space');await checkMeta();await page.screenshot({path:resolve(output,`${name}-worker-topology.png`)});
    if(width>=640)await page.locator('.collaboration-graph-node').screenshot({path:resolve(output,`${name}-worker-topology-detail.png`)});
    await page.locator('#collaboration-list-view').click();
    if(width>=640)await page.locator('#collaboration-expand').click();
    await page.locator('#collaboration-members-tab').click();
    await page.locator('#collaboration-member-history-summary').click();
    if(width>=640)await page.locator('#collaboration-expand').click();
    for(const exit of ['button','escape','browser']){
      // Lead remains visible while the list has a nonzero reading position.
      await page.locator('#collaboration-list').evaluate(el=>{el.scrollTop=8;});
      await page.locator('#collaboration-lead-activity').click();
      await page.locator('#activity-dialog').waitFor({state:'visible'});
      assert.equal(await page.locator('#close-activity').getAttribute('aria-label'),'返回协作');
      assert.equal(await page.locator('#conversation-details').getAttribute('aria-expanded'),'true');
      await page.locator('#agent-tab-profile').click();
      await page.locator('#agent-tab-policy').click();
      if(exit==='button')await page.locator('#close-activity').click();
      if(exit==='escape')await page.keyboard.press('Escape');
      if(exit==='browser')await page.evaluate(()=>history.back());
      await page.locator('#collaboration-page').waitFor({state:'visible'});
      await page.waitForFunction(()=>document.activeElement?.id==='collaboration-lead-activity');
      assert.equal(await page.locator('#activity-dialog').isVisible(),false);
      assert.equal(await page.locator('#collaboration-members-tab').getAttribute('aria-selected'),'true');
      assert.equal(await page.locator('#collaboration-list').evaluate(el=>el.scrollTop),8);
      assert.equal(await page.locator('#collaboration-member-history-summary').evaluate(el=>el.parentElement.open),true);
      assert.equal(await page.locator('#conversation-tasks').getAttribute('aria-expanded'),'true');
      if(width>=640)assert.equal(await page.locator('#collaboration-expand').getAttribute('aria-expanded'),'true');
      console.log(`${name}: ${exit} restores collaboration, focus, scroll and selection`);
    }
    await page.locator('#collaboration-lead-activity').click();
    await page.screenshot({path:resolve(output,`${name}-member-return.png`)});
    if(width>=640){
      await clickTool('#conversation-files');
      // Files hide the current detail; returning to it must not resurrect collaboration.
      await page.locator('#files-close').click();
      await page.locator('#activity-dialog').waitFor({state:'visible'});
      assert.notEqual(await page.locator('#close-activity').getAttribute('aria-label'),'返回协作');
      await page.locator('#close-activity').click();
      assert.equal(await page.locator('#collaboration-page').isVisible(),false);
      await clickTool('#conversation-tasks');
      console.log(`${name}: manual switches clear the source`);
    }else await page.locator('#close-activity').click();
    await page.locator('#collaboration-tasks-tab').click();
    await page.locator('#collaboration-task-2').click({position:{x:20,y:20}});
    await page.locator('#collaboration-input').fill('返回后继续编辑');
    await page.locator('#collaboration-details-toggle').click();
    await page.locator('#collaboration-activity').click();
    assert.equal(await page.locator('#close-activity').getAttribute('aria-label'),'返回协作');
    await page.locator('#close-activity').click();
    await page.locator('#collaboration-detail').waitFor({state:'visible'});
    assert.equal(await page.locator('#collaboration-input').inputValue(),'返回后继续编辑');
    await page.waitForFunction(()=>document.activeElement?.id==='collaboration-activity');
    console.log(`${name}: worker returns to task draft`);
    assert.equal(api.calls.filter(c=>c.path.startsWith('/v1/collaboration/')&&c.path!=='/v1/collaboration/view').length,0);

    const a=api.view.assignments[0],p=api.view.progress.tasks[0];
    const e={assignment:a,phase:'blocked',paused:false,control_revision:1,error:'lease_renewal_requires_reconciliation',renewal_failure:{reason:'outcome_unknown',outcome_unknown:true},checkpoint:{stage:'impl',progress:'正在实现创建与更新 API'},expires_at:'2026-12-11T07:18:43+08:00'};
    api.view.executions=[e];
    Object.assign(p,{stage:'unknown',runtime_state:'idle',reasons:[{code:'write_outcome_unknown'},{code:'execution_error'}],next:{owner:'operator',action:'reconcile',task_ref:a.task}});
    api.members[1].execution={active:false,paused:true};
    api.view.tasks[0].title='T2 串行：任务创建/更新 API';
    await page.locator('#collaboration-execution-details').evaluate(el=>{el.open=false;});
    const refresh=()=>page.evaluate(async()=>{await window.navigationApp.refresh();await window.navigationApp.reads.details();});
    await refresh();
    const checkBounds=async()=>{
      const boxes=await page.locator('#collaboration-task-controls > *,#collaboration-task-menu .collaboration-menu-body').evaluateAll(elements=>elements.filter(el=>el.getClientRects().length).map(el=>{const r=el.getBoundingClientRect(),host=el.closest('#collaboration-detail').getBoundingClientRect();return {left:r.left,right:r.right,hostLeft:host.left,hostRight:host.right};}));
      assert.ok(boxes.length&&boxes.every(r=>r.left>=r.hostLeft&&r.right<=r.hostRight),JSON.stringify(boxes));
    };
    assert.match(await page.locator('#collaboration-status').textContent(),/任务已暂停，需核对执行权/);
    assert.equal(await page.locator('#collaboration-task-controls > #collaboration-reconcile').isVisible(),true);
    assert.equal(await page.getByRole('button',{name:'暂停任务',exact:true}).count(),0);
    assert.equal(await page.locator('#collaboration-activity').isVisible(),false);
    await checkBounds();await page.screenshot({path:resolve(output,`${name}-recovery.png`)});
    await page.locator('#collaboration-task-menu-summary').click();
    assert.equal(await page.locator('#collaboration-stop-task').isVisible(),true);
    await checkBounds();await page.screenshot({path:resolve(output,`${name}-recovery-menu.png`)});
    await page.keyboard.press('Escape');
    assert.equal(await page.locator('#collaboration-detail').isVisible(),true);
    assert.equal(await page.locator('#collaboration-task-menu').evaluate(el=>el.open),false);
    await page.locator('#collaboration-details-toggle').click();
    assert.equal(await page.locator('#collaboration-evidence').isVisible(),true);
    assert.equal(await page.locator('#collaboration-activity').isVisible(),true);
    await page.screenshot({path:resolve(output,`${name}-recovery-details.png`)});
    await page.locator('#collaboration-details-toggle').click();

    const originalHook=api.hook;let finishReconcile;
    api.hook=(path,body)=>{
      if(path==='/v1/collaboration/reconcile')return new Promise(done=>{finishReconcile=done;});
      if(path==='/v1/collaboration/continue'){
        Object.assign(e,{phase:'running',paused:false});Object.assign(p,{stage:'executing',runtime_state:'running',reasons:[],next:{owner:'worker',action:'continue_execution'}});api.members[1].execution={active:true,paused:false};return {};
      }
      if(path==='/v1/collaboration/control'&&body.action==='stop_task'){a.phase='archived';api.view.control.stopped=[a.task];api.view.control.revision++;return {};}
      if(path==='/v1/collaboration/control'&&body.action==='continue_task'){
        delete api.view.control.stopped;api.view.control.revision++;
        Object.assign(api.view.tasks[0],{url:'https://example.invalid/tasks/2',title:'diamondcode_diamond_20261217_07 T2',body:'创建并测试并行分支 A。修改 `left.py` 和 `test_left.py`，保持其他文件不变。',acceptance:'运行单元测试，确认 `value()` 返回 9。'});
        api.view.worker_wait='Worker 设备离线，等待重新连接';
        api.view.worker_blocker='mac-1 设备离线';
        Object.assign(p,{stage:'not_started',assignment_id:'',reasons:[{code:'ready_unobserved'}],next:{owner:'external',action:'await_ready_observation'}});
        return {};
      }
      return originalHook(path,body);
    };
    await page.locator('#collaboration-reconcile').click();
    await page.getByRole('button',{name:'正在核对…',exact:true}).waitFor();
    assert.equal(await page.locator('#collaboration-reconcile').isDisabled(),true);
    Object.assign(e,{phase:'paused',paused:true,error:'',renewal_failure:null,control_revision:2});
    Object.assign(p,{stage:'unknown',reasons:[{code:'execution_blocked'},{code:'execution_paused'}],next:{owner:'operator',action:'reconcile'}});
    finishReconcile({});
    await page.getByRole('button',{name:'继续任务',exact:true}).waitFor();
    assert.equal(api.calls.filter(c=>c.path==='/v1/collaboration/continue').length,0);
    await page.screenshot({path:resolve(output,`${name}-recovery-confirmed.png`)});
    await page.locator('#collaboration-toggle-task').click();
    await page.waitForFunction(()=>document.getElementById('collaboration-status').textContent==='执行中');
    assert.deepEqual(api.calls.filter(c=>['/v1/collaboration/reconcile','/v1/collaboration/continue'].includes(c.path)).map(c=>[c.path,c.body.assignment_id,c.body.expected_revision]),[['/v1/collaboration/reconcile',a.id,1],['/v1/collaboration/continue',a.id,2]]);

    Object.assign(e,{phase:'released',paused:true});Object.assign(p,{stage:'stopped',runtime_state:'idle',reasons:[{code:'execution_released'}],next:{owner:'operator',action:'inspect_execution'}});
    api.members[1].execution={active:false,paused:true};await refresh();
    assert.equal(await page.getByRole('button',{name:'归档原执行',exact:true}).isVisible(),true);
    assert.equal(await page.getByRole('button',{name:'继续任务',exact:true}).count(),0);
    await page.screenshot({path:resolve(output,`${name}-recovery-released.png`)});
    await page.locator('#collaboration-stop-task').click();
    await page.getByRole('button',{name:'重新安排此任务',exact:true}).click();
    await page.locator('#collaboration-reasons').filter({hasText:'设备离线'}).waitFor();
    assert.equal(await page.locator('#collaboration-restart-task').count(),0);
    assert.equal(await page.locator('#collaboration-status').textContent(),'等待派发');
    for(const id of ['delivery-section','progress-details','records','diagnostics'])assert.equal(await page.locator('#collaboration-'+id).isVisible(),false,id);
    assert.equal(await page.locator('#collaboration-native').isVisible(),true);
    assert.equal(await page.locator('#collaboration-criteria').isVisible(),true);
    await page.getByRole('button',{name:'设备详情'}).click();
    assert.match(await page.locator('#collaboration-execution-meta').innerText(),/mac-1 设备离线/);
    assert.doesNotMatch(await page.locator('#collaboration-detail').innerText(),/回合状态未知|尚未交付|暂无业务进展|最近业务进展：未知/);
    assert.ok(await page.locator('#collaboration-detail').evaluate(el=>el.scrollWidth<=el.clientWidth));
    await page.screenshot({path:resolve(output,`${name}-task-wait.png`)});
    await page.locator('#collaboration-back').click();
    assert.equal(await page.locator('.collaboration-task-reason').textContent(),api.view.worker_wait);
    await page.locator('#collaboration-topology-tab').click();
    const note=page.locator('.collaboration-graph-reason');
    assert.equal(await note.textContent(),api.view.worker_wait);
    assert.ok(await note.evaluate(el=>el.parentElement.scrollWidth<=el.parentElement.clientWidth));
    await page.screenshot({path:resolve(output,`${name}-worker-offline.png`)});
    delete api.view.worker_wait;
    delete api.view.worker_blocker;
    await refresh();
    assert.equal(await note.textContent(),'正在确认任务是否可启动');
    await page.locator('#collaboration-list-view').click();
    await page.locator('#collaboration-task-2').click({position:{x:20,y:20}});
    console.log(`${name}: recovery, details, overflow and original-assignment continuation passed`);
    await page.locator('#collaboration-detail').waitFor({state:'visible'});
    await checkCollaborationStates({page,api,refresh,name,output,width});
    await checkBuiltinIntegration({page,api,refresh,name,output});
    await context.close();
  }
  assert.deepEqual(errors,[]);
} finally {await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
