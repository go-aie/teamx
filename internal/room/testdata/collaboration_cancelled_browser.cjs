const {chromium}=require('playwright');
const assert=require('node:assert/strict');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),room=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
  const context=await browser.newContext({viewport:{width:1440,height:1000}}),page=await context.newPage(),errors=[],writes=[];
  page.on('pageerror',e=>errors.push(e.message));
  page.on('request',r=>{if(r.url().includes('/v1/collaboration/')&&!r.url().endsWith('/view'))writes.push(r.url());});
  await page.route('**/v1/collaboration/view',async route=>{
   const response=await route.fetch(),body=await response.json(),root=body.scope.root,ref=id=>({...root,native_id:String(id)});
   const cancelled=Array.from({length:10},(_,i)=>({ref:ref(100+i),title:'已取消的旧任务 '+i,kind:'task',state:'not_planned',parent:root,relations:[]}));
   const active=Array.from({length:9},(_,i)=>({ref:ref(200+i),title:'当前有效任务 '+i,kind:'task',state:'open',parent:root,relations:[]}));
   body.tasks=[{ref:root,title:'单个 Epic',kind:'epic'},...cancelled,...active];
   body.progress.tasks=body.tasks.map((t,i)=>({task_ref:t.ref,container:i===0,stage:i===0?'container':i<=10?'cancelled':i===11?'unknown':'waiting_dependencies',native:{state:t.state},reasons:[],next:{owner:'none',action:'none'}}));
   body.progress.total=9;body.progress.cancelled=10;body.progress.counts={unknown:1,waiting_dependencies:8};
   await route.fulfill({response,json:body});
  });
  await page.goto(endpoint);await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();await page.locator('#conversation-tasks').click();
  const filter=page.locator('#collaboration-filter'),rows=page.locator('#collaboration-list button.collaboration-task'),nodes=page.locator('.collaboration-graph-node');
  await page.waitForFunction(()=>document.querySelectorAll('#collaboration-list button.collaboration-task').length===9);
  assert.equal(await filter.inputValue(),'active');assert.equal(await rows.count(),9);
  assert.match(await page.locator('#collaboration-summary').textContent(),/已完成 0\/9.*状态待核实 1.*等待依赖 8.*已取消 10/);
  await page.locator('#collaboration-topology-tab').click();assert.equal(await nodes.count(),9);
  await filter.selectOption('all');assert.equal(await nodes.count(),19);
  assert.equal(await page.locator('.collaboration-graph-node[data-stage=cancelled][data-tone=neutral]').count(),10);
  await filter.selectOption('cancelled');assert.equal(await nodes.count(),19);assert.equal(await page.locator('.collaboration-graph-node[data-dimmed=true]').count(),9);
  await page.locator('#collaboration-list-view').click();assert.equal(await rows.count(),10);
  assert.equal(await page.locator('.collaboration-task[data-stage=cancelled][data-tone=neutral]').count(),10);
  await filter.selectOption('all');assert.equal(await rows.count(),19);
  await filter.selectOption('active');assert.equal(await rows.count(),9);
  await page.setViewportSize({width:390,height:844});await page.locator('#collaboration-topology-tab').click();
  await page.getByRole('button',{name:'适应视图',exact:true}).click();assert.equal(await nodes.count(),9);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  assert.deepEqual(writes,[]);assert.deepEqual(errors,[]);
  console.log('Cancelled tasks: effective 9 / cancelled 10, default list and graph, all/cancelled filters, neutral state, 390px and no business writes passed.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
