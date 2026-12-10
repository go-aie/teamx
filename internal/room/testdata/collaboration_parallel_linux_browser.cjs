const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [base,out]=process.argv.slice(2),q=JSON.parse(process.env.TEAMX_R42_BROWSER);
 const browser=await chromium.launch({headless:true});
 try{
  const context=await browser.newContext({viewport:{width:1440,height:1000}});
  await context.addCookies([{name:q.cookie_name,value:q.cookie_value,url:base,httpOnly:true,sameSite:'Lax'}]);
  const page=await context.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(30000);
  const taskCount=q.completed||2;
  const waitRoom=()=>page.waitForFunction(name=>document.querySelector('#room-name')?.textContent===name&&document.querySelector('#conversation-loading')?.hidden===true,q.room.name);
  const waitView=async()=>{
   await page.evaluate(()=>delete window.__r42StableView);
   await page.waitForFunction(({name,count,completed})=>{
    const list=document.querySelector('#collaboration-list'),warning=document.querySelector('#collaboration-source-warning'),freshness=document.querySelector('#collaboration-freshness');
    const ready=document.querySelector('#room-name')?.textContent===name&&document.querySelector('#conversation-loading')?.hidden===true&&list&&!list.hidden&&warning?.hidden===true&&freshness?.dataset.warning==='false'&&list.querySelectorAll('.collaboration-task').length===count&&(!completed||document.querySelector('#collaboration-summary')?.textContent.includes('已完成 '+completed+'/'+completed));
    const signature=ready?list.textContent:null,previous=window.__r42StableView;
    if(!ready||previous?.signature!==signature){window.__r42StableView={signature,since:performance.now()};return false;}
    return performance.now()-previous.since>=300;
   },{name:q.room.name,count:taskCount,completed:q.completed});
  };
  const openCollaboration=async()=>{
   if(page.viewportSize().width<=640){await page.locator('#room-menu-label').click();await page.locator('#conversation-open-collaboration').click();}
   else await page.locator('#collaboration-open').click();
  };
  const enter=async()=>{
   await page.goto(base+'/s/'+q.space+'/');await page.locator('#app-loading').waitFor({state:'hidden'});
   await page.locator(`[data-room-key*='${q.room.room_instance}'] .room-choice`).click();
   await waitRoom();
   await openCollaboration();await page.locator('#collaboration-list').waitFor({state:'visible'});
   await waitView();
  };
  await enter();
  if(q.completed)await page.waitForFunction(n=>document.querySelector('#collaboration-summary')?.textContent.includes('已完成 '+n+'/'+n),q.completed);
  for(const [width,label]of [[1440,'desktop'],[390,'mobile']]){
   await page.setViewportSize({width,height:width===1440?1000:844});
   await waitView();
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
   await page.screenshot({path:out+'/'+q.phase+'-'+label+'.png'});
  }
  await page.locator('#collaboration-members-tab').click();
  const history=page.locator('#collaboration-member-history-summary');
  const archived=q.completed||2;
  assert.equal(await history.textContent(),'历史执行（'+archived+'）');
  await history.click();
  assert.equal(await history.locator('..').locator('.collaboration-task').count(),archived);
  await waitView();
  await page.screenshot({path:out+'/'+q.phase+'-archived-members.png'});
  await page.locator('#collaboration-tasks-tab').click();
  await page.reload();await page.locator('#app-loading').waitFor({state:'hidden'});
  await page.locator(`[data-room-key*='${q.room.room_instance}'] .room-choice`).click();await waitRoom();await openCollaboration();
  await page.locator('#collaboration-list').waitFor({state:'visible'});
  await waitView();
  if(q.completed)await page.waitForFunction(n=>document.querySelector('#collaboration-summary')?.textContent.includes('已完成 '+n+'/'+n),q.completed);
  await page.screenshot({path:out+'/'+q.phase+'-mobile-refreshed.png'});
  assert.deepEqual(errors,[]);fs.writeFileSync(out+'/'+q.phase+'-browser.json',JSON.stringify({status:'passed',space:q.space,room:q.room,completed:q.completed,archived,refresh:true,synchronized:true,room_loaded:true,task_count:taskCount,stable_snapshot:true,errors},null,2));
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
