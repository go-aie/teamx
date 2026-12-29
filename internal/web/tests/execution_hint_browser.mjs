// Production page and modules with synthetic read APIs; no installed service or provider writes.
import assert from 'node:assert/strict';
import {createServer} from 'node:http';
import {readFile,mkdir} from 'node:fs/promises';
import {createRequire} from 'node:module';
import {resolve,extname,sep} from 'node:path';
import {fileURLToPath} from 'node:url';
import {collaborationNavigationFixture} from './collaboration_navigation_fixture.mjs';

const {chromium}=createRequire(new URL('../../../packaging/verifier/package.json',import.meta.url))('playwright');
const assets=fileURLToPath(new URL('../assets/',import.meta.url)),output=resolve(process.argv[2]||'.local/acceptance/execution-hint');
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
  for (const [name,width,height] of [['desktop',1440,900],['phone',390,844],['small-phone',320,740]]) {
    api=collaborationNavigationFixture();
    api.members.splice(0,2,...Array.from({length:6},(_,i)=>({
      agent_id:i ? 'worker-'+String(i).repeat(32) : 'collaboration-lead', membership_id:'member-'+i,
      status:i<3?'running':i<5?'waiting':'recovering', runner:{profile:'p'},
      execution:{active:i<3,paused:false,execution_id:i<3?i+1:undefined,agent:{turn_number:1}}
    })));
    api.view.scope.lead={agent_id:api.members[0].agent_id,membership_id:api.members[0].membership_id};
    api.view.assignments[0].worker={agent_id:api.members[1].agent_id,membership_id:api.members[1].membership_id};
    const original=api.hook;
    const activeTool={title:'go test',status:'in_progress',elapsedMs:124000};
    api.hook=(path,body)=>{
      if(path==='/v1/member/activity')return {member:api.members.find(m=>m.membership_id===body.membership_id),
        last_output:{result:{text:'此前的工作已完成'}},
        current_output:{elapsed_ms:660000,result:{activitySummary:true,events:[{seq:1,kind:'tool',tool:activeTool}]}}};
      if(path==='/v1/member/cancel'){
        const m=api.members.find(m=>m.membership_id===body.membership_id);
        assert.equal(body.execution_id,m.execution.execution_id);m.execution.stopping=true;
        return structuredClone(m.execution);
      }
      return original(path,body);
    };
    const context=await browser.newContext({viewport:{width,height},isMobile:width<640,hasTouch:width<640}),page=await context.newPage();
    page.setDefaultTimeout(10000);page.on('pageerror',error=>errors.push(error.stack));
    await page.goto(`http://127.0.0.1:${server.address().port}`);
    await page.evaluate(async()=>{window.activityApp=await(await import('/ui/application.mjs')).createApp();});
    await page.waitForFunction(()=>document.getElementById('connection').textContent==='服务已连接');
    if(width<640)await page.getByRole('button',{name:/Review/}).first().click();
    const toggle=page.locator('#execution-toggle'),panel=page.locator('#execution-popover');
    await toggle.waitFor({state:'visible'});
    assert.match(await page.locator('#execution-phase').textContent(),/3.*处理中/);
    const runningIcon=page.locator('#execution-phase .activity-state-icon');
    assert.equal(await runningIcon.getAttribute('data-moving'),'true');
    assert.equal(await runningIcon.evaluate(n=>getComputedStyle(n).animationName),'activity-spin');
    await page.emulateMedia({reducedMotion:'reduce'});
    assert.equal(await runningIcon.evaluate(n=>getComputedStyle(n).animationName),'none');
    await page.emulateMedia({reducedMotion:'no-preference'});
    const stack=page.locator('#execution-avatars');
    const initialVisible=width>=640?6:3;
    assert.equal(await stack.locator('.avatar').count(),initialVisible);
    assert.equal(await stack.locator('.execution-avatar-overflow').count(),initialVisible<6?1:0);
    if(initialVisible<6)assert.equal(await stack.locator('.execution-avatar-overflow').textContent(),`+${6-initialVisible}`);
    assert.equal(await stack.locator('.avatar').first().getAttribute('title'),'lead');
    assert.deepEqual(await stack.locator('.avatar').evaluateAll(nodes=>nodes.map(n=>n.dataset.avatarTone)),
      await page.locator('#members .avatar').evaluateAll((nodes,count)=>nodes.slice(0,count).map(n=>n.dataset.avatarTone),initialVisible));
    assert.ok(await stack.locator('.avatar').evaluateAll(nodes=>nodes.every((n,i)=>!i||n.getBoundingClientRect().left<nodes[i-1].getBoundingClientRect().right)));
    const checkBounds=async selector=>assert.ok(await page.locator(selector).evaluate(el=>{
      const r=el.getBoundingClientRect();return r.left>=0&&r.right<=innerWidth&&r.top>=0&&r.bottom<=innerHeight;
    }),`${name}: ${selector} within viewport`);
    await checkBounds('#execution-hint');
    await checkBounds('#execution-toggle');
    await page.locator('#execution-hint').screenshot({path:resolve(output,`${name}-wide-summary.png`)});
    await page.screenshot({path:resolve(output,`${name}-wide.png`)});
    // Opening the overview keeps the current task panel and chat geometry.
    if(width>=640)await page.locator('#conversation-tasks').click();
    await page.evaluate(()=>Promise.all(document.getAnimations().filter(a=>a.effect.getTiming().iterations!==Infinity).map(a=>a.finished.catch(()=>{}))));
    if(width>=640){
      await page.waitForFunction(()=>document.querySelectorAll('#execution-avatars .avatar').length<6);
      const visible=await stack.locator('.avatar').count();
      assert.ok(visible>=3&&visible<6);
      assert.equal(await stack.locator('.execution-avatar-overflow').textContent(),`+${6-visible}`);
      await checkBounds('#execution-toggle');
    }
    const before=await page.locator('#conversation').boundingBox();
    await toggle.click();await panel.waitFor({state:'visible'});await checkBounds('#execution-popover');
    assert.deepEqual(await page.locator('#conversation').boundingBox(),before);
    if(width>=640)assert.equal(await page.locator('#collaboration-page').isVisible(),true);
    assert.equal(await panel.locator('.execution-person').count(),6);
    assert.equal(await panel.locator('.execution-name').first().textContent(),'lead');
    await panel.evaluate(el=>Promise.all(el.getAnimations().map(animation=>animation.finished)));
    await page.locator('#execution-hint').screenshot({path:resolve(output,`${name}-summary.png`)});
    await page.screenshot({path:resolve(output,`${name}-expanded.png`)});
    const person=panel.locator('.execution-person').nth(1);
    await person.focus();await page.locator('#execution-list').evaluate(el=>el.scrollTop=30);
    const top=await page.locator('#execution-list').evaluate(el=>el.scrollTop);
    await person.press('Enter');await page.locator('#activity-dialog').waitFor({state:'visible'});
    await page.locator('#activity-summary').waitFor({state:'visible'});
    const tool=page.locator('#activity-timeline .activity-tool-summary');
    assert.match(await tool.innerText(),/go test\s*执行中/);
    assert.equal(await page.locator('#activity-timeline summary').count(),0);
    assert.ok(await tool.evaluate(el=>el.scrollWidth<=el.clientWidth));
    const spinner=page.locator('#activity-output .activity-state-icon:visible');
    assert.equal(await spinner.count(),1);
    assert.equal(await tool.locator('.activity-state-icon').evaluate(el=>getComputedStyle(el).animationName),'activity-spin');
    assert.match(await tool.innerText(),/2分/);
    assert.match(await page.locator('#activity-elapsed').innerText(),/11分/);
    assert.ok(await page.locator('#activity-previous').evaluate(el=>
      el.getBoundingClientRect().bottom<=document.getElementById('activity-output-title').getBoundingClientRect().top));
    await page.locator('#activity-previous summary').click();
    assert.equal(await page.locator('#activity-previous-text').innerText(),'此前的工作已完成');
    activeTool.status='completed';
    await page.evaluate(()=>window.activityApp.refresh());
    await page.locator('#activity-running .activity-state-icon').waitFor({state:'visible'});
    assert.equal(await spinner.count(),1);
    assert.match(await tool.innerText(),/已完成/);
    assert.ok(await page.locator('#activity-body').evaluate(el=>el.scrollWidth<=el.clientWidth));
    assert.equal(await page.locator('#close-activity').getAttribute('aria-label'),'返回 Agent 活动');
    await page.locator('#close-activity').click();await panel.waitFor({state:'visible'});
    assert.equal(await page.locator('#execution-list').evaluate(el=>el.scrollTop),top);
    assert.equal(await person.evaluate(el=>document.activeElement===el),true);
    const stop=panel.locator('.execution-stop').nth(1);
    await stop.click();await page.waitForFunction(()=>document.querySelectorAll('#execution-popover .execution-stop')[1].disabled);
    assert.match(await person.textContent(),/正在停止/);
    assert.equal(api.calls.filter(c=>c.path==='/v1/member/cancel').length,1);
    assert.equal(api.calls.find(c=>c.path==='/v1/member/cancel').body.membership_id,'member-1');
    await page.keyboard.press('Escape');await panel.waitFor({state:'hidden'});
    assert.equal(await toggle.evaluate(el=>document.activeElement===el),true);
    await toggle.click();await page.locator('#message-input').click();await panel.waitFor({state:'hidden'});
    // Multiple Agents always use a stack; a single Agent retains its short name.
    api.members.splice(2);await page.evaluate(()=>window.activityApp.refresh());
    assert.equal(await page.locator('#execution-text').isVisible(),false);
    assert.equal(await toggle.isVisible(),true);
    assert.equal(await stack.locator('.avatar').count(),2);
    assert.equal(await stack.locator('.execution-avatar-overflow').count(),0);
    await page.screenshot({path:resolve(output,`${name}-two-agents.png`)});
    api.members.splice(1);await page.evaluate(()=>window.activityApp.refresh());
    assert.equal(await page.locator('#execution-text').isVisible(),true);
    assert.equal(await toggle.isVisible(),false);
    assert.equal(await page.locator('#execution-text .execution-name').textContent(),'lead');
    assert.ok(await page.locator('#execution-text').evaluate(el=>{
      const avatar=el.querySelector('.avatar').getBoundingClientRect(),name=el.querySelector('.execution-name').getBoundingClientRect();
      const phase=el.querySelector('#execution-phase').getBoundingClientRect(),stop=el.querySelector('.execution-stop').getBoundingClientRect();
      return avatar.right<=name.left&&name.right<=phase.left&&phase.right<=stop.left;
    }),'single Agent: avatar, name, status and stop stay in order');
    assert.equal(await page.locator('#execution-text .avatar').getAttribute('data-avatar-tone'),await page.locator('#members .avatar').first().getAttribute('data-avatar-tone'));
    await page.screenshot({path:resolve(output,`${name}-single-agent.png`)});
    api.members[0].agent_name='这是一个很长的自定义成员名称'.repeat(10);
    await page.evaluate(()=>window.activityApp.refresh());await toggle.waitFor({state:'visible'});
    assert.equal(await page.locator('#execution-text').isVisible(),false);
    await checkBounds('#execution-toggle');
    for(const [status,label] of [['paused','已暂停'],['backend_blocked','模型额度不足']]){
      Object.assign(api.members[0],{status,agent_name:'个人助理',execution:{paused:true,active:false,
        ...(status==='paused'?{}:{session_reset_required:true,notice:{code:'model_quota_exhausted'}})}});
      await page.evaluate(()=>window.activityApp.refresh());
      const button=page.locator('#execution-text .execution-member');
      await button.waitFor();
      assert.ok((await button.innerText()).includes(label));
      await checkBounds('#execution-phase');
      assert.ok(await button.evaluate(b=>b.scrollWidth<=b.clientWidth+1));
      await page.locator('#execution-hint').screenshot({path:resolve(output,`${name}-${status}.png`)});
      await button.click();
      await page.locator('#agent-controls').waitFor();
      assert.equal(await page.locator('#agent-tab-profile').getAttribute('aria-selected'),'true');
      await page.locator('#close-activity').click();
      await page.locator('#activity-dialog').waitFor({state:'hidden'});
    }
    assert.equal(api.calls.some(c=>/^\/v1\/(send|member\/(pause|run))$/.test(c.path)),false);
    await context.close();
  }
  assert.deepEqual(errors,[]);process.stdout.write('execution hint browser checks passed\n');
} finally { await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done)); }
