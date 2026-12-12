const {chromium}=require('../../../packaging/verifier/node_modules/playwright');
const assert=require('node:assert/strict');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),fixture=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[],writes=[];
  page.setDefaultTimeout(20000);page.on('pageerror',e=>errors.push(e.message));
  page.on('request',r=>{if(r.method()==='POST')writes.push({path:new URL(r.url()).pathname.replace(/^\/s\/[^/]+/,''),body:r.postDataJSON()});});
  let target;
  for(const width of [1440,390]){
   await page.setViewportSize({width,height:width<640?844:1000});
   await page.goto(endpoint);await page.locator('#app-loading').waitFor({state:'hidden'});
   await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();
   const row=page.locator(`#platform-interaction-${fixture.operation_id}`),card=row.locator('.collaboration-startup-card');
   await card.waitFor({state:'visible'});
   assert.match(await row.locator('.message-text').innerText(),/请确认本次.*协作设置/);
   assert.equal(await page.locator(`#platform-interaction-${fixture.operation_id}`).count(),1);
   if(!target){
    const response=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/v1/collaboration/startup-confirm'));
    await card.getByRole('button',{name:'开始协作',exact:true}).click();
    const r=await response,receipt=await r.json();assert.equal(r.status(),200,JSON.stringify(receipt));assert.equal(receipt.status,'completed');
    target=receipt.launch.room;
   }
   await card.getByRole('heading',{name:'协作已启动',exact:true}).waitFor();
   assert.equal(await card.evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
   const before=writes.length;
   await card.getByRole('button',{name:'进入协作',exact:true}).click();
   try{await page.waitForFunction(instance=>document.querySelector('.room-choice[aria-current="true"]')?.parentElement.dataset.roomKey.includes(instance),target.room_instance);}catch(error){
    console.error(JSON.stringify({width,target,errors,writes:writes.slice(before),ui:await page.locator('#workspace').innerText()}));throw error;
   }
   await page.waitForFunction(name=>document.querySelector('#room-name')?.textContent===name,target.name);
   assert.equal(writes.slice(before).some(r=>r.path==='/v1/rooms/open'),false,'ready Room navigation must not reopen it');
  }
  assert.equal(writes.filter(r=>r.path==='/v1/collaboration/startup-confirm').length,1);
  assert.equal(writes.some(r=>r.path==='/v1/send'),false);assert.deepEqual(errors,[]);
  console.log('Startup guidance and card share one Agent reply; real HTTP confirmation, refresh, desktop/390px navigation and no duplicate source send/open passed. Synthetic platform/runtime fixture.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
