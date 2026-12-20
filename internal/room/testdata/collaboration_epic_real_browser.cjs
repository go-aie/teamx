const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw,out,phase,question]=process.argv.slice(2),room=JSON.parse(raw);
 const browser=await chromium.launch({headless:true});
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}}),errors=[];
  page.on('response',async r=>{if(r.status()>=400)console.log(r.status(),r.url(),(await r.text()).slice(0,400))});
  page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(30000);
  await page.goto(endpoint);
  await page.locator('#app-loading').waitFor({state:'hidden'});
  await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();
  await page.locator('#conversation-tasks').click();
  await page.locator('#collaboration-list').waitFor({state:'visible'});
  if(phase==='delivery'){
   await page.waitForFunction(()=>document.querySelector('#collaboration-summary')?.textContent.includes('已完成 3/3'));
   await page.waitForFunction(()=>document.querySelector('#collaboration-final')?.textContent.startsWith('任务与集成交付已完成'));
   assert.match(await page.locator('#collaboration-final').textContent(),/目标分支合入／部署未执行/);
  }
  await page.screenshot({path:out+'/'+phase+'-desktop.png'});
  if(process.env.TEAMX_SCION_TEST_EPIC_LEAD==='1'){
   await page.locator('#collaboration-topology-tab').click();
   const nodes=page.locator('.collaboration-graph-node');await nodes.first().waitFor();
   assert.equal(await nodes.count(),3);
   assert.equal(await page.locator('.collaboration-graph-content svg > path').count(),2);
   const selected=nodes.first();const nodeID=await selected.getAttribute('id');
   await selected.focus();await page.keyboard.press('Enter');
   await page.locator('#collaboration-detail').waitFor({state:'visible'});
   await page.locator('#collaboration-back').click();
   assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');
   assert.equal(await page.evaluate(()=>document.activeElement.id),nodeID);
   await page.screenshot({path:out+'/'+phase+'-topology.png'});
   await page.locator('#collaboration-list-view').click();
  }
  if(phase==='question'){
   await page.locator('#collaboration-filter').selectOption('questions');
   await page.locator('#collaboration-list button.collaboration-task').click();
   await page.locator('#collaboration-questions').getByText(question,{exact:true}).waitFor();
   await page.locator('#collaboration-questions textarea').fill('Return BETA in uppercase.');
   const save=page.locator('#collaboration-questions button').filter({hasText:'保存并返回'});
   await save.click();
   await page.locator('#collaboration-questions').getByText('Return BETA in uppercase.',{exact:false}).waitFor();
   await page.screenshot({path:out+'/question-answered.png'});
  }
  await page.setViewportSize({width:390,height:844});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  await page.screenshot({path:out+'/'+phase+'-mobile.png'});
  assert.deepEqual(errors,[]);
  fs.writeFileSync(out+'/'+phase+'-browser.json',JSON.stringify({room,phase,status:'passed',errors},null,2));
 }catch(e){for(const page of browser.contexts().flatMap(c=>c.pages())){await page.screenshot({path:out+'/'+phase+'-failure.png'});console.log((await page.locator('body').innerText()).slice(0,4000))}throw e}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
