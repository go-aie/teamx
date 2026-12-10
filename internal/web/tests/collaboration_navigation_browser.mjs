// Production page and modules with synthetic read APIs; no installed service or provider writes.
import assert from 'node:assert/strict';
import {createServer} from 'node:http';
import {readFile,mkdir} from 'node:fs/promises';
import {createRequire} from 'node:module';
import {resolve,extname,sep} from 'node:path';
import {fileURLToPath} from 'node:url';
import {collaborationNavigationFixture} from './collaboration_navigation_fixture.mjs';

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
  for(const [name,width,height] of [['desktop',1440,900],['phone',390,844],['small-phone',320,740]]){
    api=collaborationNavigationFixture();
    api.view.assignments.push(...Array.from({length:25},(_,i)=>({...api.view.assignments[0],id:`history-${i}`,phase:'archived'})));
    const context=await browser.newContext({viewport:{width,height},isMobile:width<640,hasTouch:width<640}),page=await context.newPage();
    page.setDefaultTimeout(10000);page.on('pageerror',error=>errors.push(error.stack));
    await page.goto(`http://127.0.0.1:${server.address().port}`);
    await page.evaluate(async()=>{window.navigationApp=await(await import('/ui/application.mjs')).createApp();});
    await page.waitForFunction(()=>document.getElementById('connection').textContent==='服务已连接');
    if(width<640)await page.getByRole('button',{name:/Review/}).first().click();
    await page.evaluate(()=>document.querySelectorAll('.member-summary')[1].click());
    await page.locator('#agent-tab-inbox').click();
    if(width<640){
      await page.locator('#close-activity').click();
      await page.locator('#activity-dialog').waitFor({state:'hidden'});
      if(await page.locator('#close-mobile-members').isVisible())await page.locator('#close-mobile-members').click();
    }
    const clickTool=async id=>{
      if(width>=640)await page.locator(id).click();
      else {await page.locator('#room-menu-label').click();const target={'#collaboration-open':'#conversation-open-collaboration','#conversation-files':'#conversation-open-files','#conversation-details':'#conversation-open-details'}[id];await page.locator(target).click();}
    };
    await clickTool('#collaboration-open');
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
      assert.equal(await page.locator('#collaboration-open').getAttribute('aria-expanded'),'true');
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
      await clickTool('#collaboration-open');
      console.log(`${name}: manual switches clear the source`);
    }else await page.locator('#close-activity').click();
    await page.locator('#collaboration-tasks-tab').click();
    await page.locator('#collaboration-task-2').click();
    await page.locator('#collaboration-input').fill('返回后继续编辑');
    await page.locator('#collaboration-activity').click();
    assert.equal(await page.locator('#close-activity').getAttribute('aria-label'),'返回协作');
    await page.locator('#close-activity').click();
    await page.locator('#collaboration-detail').waitFor({state:'visible'});
    assert.equal(await page.locator('#collaboration-input').inputValue(),'返回后继续编辑');
    await page.waitForFunction(()=>document.activeElement?.id==='collaboration-activity');
    console.log(`${name}: worker returns to task draft`);
    assert.equal(api.calls.filter(c=>c.path.startsWith('/v1/collaboration/')&&c.path!=='/v1/collaboration/view').length,0);
    await context.close();
  }
  assert.deepEqual(errors,[]);
} finally {await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
