const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),room=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
 const context=await browser.newContext({viewport:{width:1440,height:1000},hasTouch:true}),page=await context.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(15000);
 const output=process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR;
 async function shot(name){if(output){fs.mkdirSync(output,{recursive:true});await page.screenshot({animations:'disabled',path:output+'/p4-'+name+'.png'});}}
 await page.goto(endpoint);await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();await page.locator('#collaboration-open').click();
 await page.locator('#collaboration-task-2').waitFor().catch(async e=>{console.log(await page.locator('#collaboration-page').innerText(),errors);throw e;});const stage=await page.locator('#collaboration-task-2 .collaboration-stage').textContent();
 await page.locator('#collaboration-topology-tab').click();await page.locator('#graph-collaboration-task-2').waitFor();
 assert.equal(await page.locator('#collaboration-tasks-tab').getAttribute('aria-selected'),'true');
 await page.locator('#collaboration-members-tab').click();assert.equal(await page.locator('#collaboration-task-tools').isVisible(),false);
 await page.locator('#collaboration-tasks-tab').click();await page.locator('#graph-collaboration-task-2').waitFor();
 assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');
 await page.locator('#collaboration-topology-tab').focus();await page.keyboard.press('ArrowLeft');await page.locator('#collaboration-task-2').waitFor();
 await page.keyboard.press('ArrowRight');await page.locator('#graph-collaboration-task-2').waitFor();
 assert.equal(await page.locator('.collaboration-graph-node').count(),3);assert.equal(await page.locator('#graph-collaboration-task-2 .collaboration-stage').textContent(),stage);
 assert.equal(await page.locator('.collaboration-graph-content svg > path').count(),1);
 await page.locator('#member-resizer').focus();await page.keyboard.press('Home');await page.waitForFunction(()=>Math.round(document.querySelector('#collaboration-page').getBoundingClientRect().width)===400);
 await shot('400');
 const graph=page.locator('.collaboration-graph-viewport');
 await page.getByRole('button',{name:'放大',exact:true}).click();const zoom=await page.locator('.collaboration-graph-scale').textContent();
 assert.equal(await page.locator('#collaboration-graph-in svg').count(),1);
 await graph.evaluate(n=>n.scrollLeft=90);const left=await graph.evaluate(n=>n.scrollLeft);
 await page.locator('#graph-collaboration-task-2').focus();await page.keyboard.press('Enter');await page.locator('#collaboration-detail').waitFor({state:'visible'});
 await page.locator('#collaboration-input').fill('拓扑任务草稿');await page.locator('#collaboration-activity').click();await page.locator('#activity-dialog').waitFor({state:'visible'});await page.locator('#close-activity').click();await page.locator('#collaboration-detail').waitFor({state:'visible'});await page.keyboard.press('Escape');
 assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');assert.equal(await page.locator('.collaboration-graph-scale').textContent(),zoom);
 assert.equal(await graph.evaluate(n=>n.scrollLeft),left);assert.equal(await page.evaluate(()=>document.activeElement.id),'graph-collaboration-task-2');
 await page.keyboard.press('Enter');assert.equal(await page.locator('#collaboration-input').inputValue(),'拓扑任务草稿');await page.locator('#collaboration-back').click();
 await page.locator('#collaboration-filter').selectOption('acceptance');assert.equal(await page.locator('.collaboration-graph-node').count(),3);assert.equal(await page.locator('.collaboration-graph-node[data-dimmed=true]').count(),3);await page.locator('#collaboration-filter').selectOption('all');
 await page.locator('#collaboration-expand').click();await shot('expanded');await page.keyboard.press('Escape');
 await page.setViewportSize({width:390,height:844});await page.getByRole('button',{name:'适应视图',exact:true}).click();await shot('phone');assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 const toolbar=await page.locator('.collaboration-graph-controls').boundingBox(),workspace=await page.locator('.collaboration-graph-workspace').boundingBox();
 assert.ok(toolbar.x>=workspace.x&&toolbar.x+toolbar.width<=workspace.x+workspace.width&&toolbar.y+toolbar.height<=workspace.y+workspace.height);
 // Real touch events exercise one-finger pan and two-finger zoom on the canvas.
 const cdp=await context.newCDPSession(page),touchBox=await graph.boundingBox();
 await page.locator('.collaboration-graph-zoom-menu > summary').click();await page.getByRole('button',{name:'恢复 100%',exact:true}).click();assert.equal(await page.locator('.collaboration-graph-scale').textContent(),'100%');
 await page.locator('.collaboration-graph-zoom-menu > summary').click();await page.keyboard.press('Escape');assert.equal(await page.locator('.collaboration-graph-zoom-menu').evaluate(n=>n.open),false);assert.equal(await graph.isVisible(),true);
 await page.locator('.collaboration-graph-zoom-menu > summary').click();await page.getByRole('button',{name:'重置视图',exact:true}).click();
 const tx=touchBox.x+touchBox.width/2,ty=touchBox.y+100;
 await cdp.send('Input.dispatchTouchEvent',{type:'touchStart',touchPoints:[{x:tx,y:ty,id:1}]});
 await cdp.send('Input.dispatchTouchEvent',{type:'touchMove',touchPoints:[{x:tx-60,y:ty,id:1}]});
 await cdp.send('Input.dispatchTouchEvent',{type:'touchEnd',touchPoints:[]});assert.ok(await graph.evaluate(n=>n.scrollLeft)>0);
 await cdp.send('Input.dispatchTouchEvent',{type:'touchStart',touchPoints:[{x:tx-30,y:ty,id:1},{x:tx+30,y:ty,id:2}]});
 await cdp.send('Input.dispatchTouchEvent',{type:'touchMove',touchPoints:[{x:tx-60,y:ty,id:1},{x:tx+60,y:ty,id:2}]});
 await cdp.send('Input.dispatchTouchEvent',{type:'touchEnd',touchPoints:[]});
 assert.notEqual(await page.locator('.collaboration-graph-scale').textContent(),'100%');
 await page.setViewportSize({width:1440,height:1000});
 const roomZoom=await page.locator('.collaboration-graph-scale').textContent();
 await page.locator('#collaboration-close').click();
 await page.locator(`[data-room-key]:not([data-room-key*='${room.room_instance}']) .room-choice`).first().click();
 await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();await page.locator('#collaboration-open').click();
 assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');assert.equal(await page.locator('.collaboration-graph-scale').textContent(),roomZoom);
 // Additional read-only observation fixtures cover malformed and capacity graphs;
 // no source/execution writes are made by these samples.
 let sample='anomaly';
 await page.route('**/v1/collaboration/view',async route=>{
  const response=await route.fetch(),body=await response.json(),r=body.scope.root,ref=id=>({...r,native_id:String(id)});
  const count=sample==='capacity'?256:8;
  body.tasks=Array.from({length:count},(_,i)=>({ref:ref(i+10),title:('长标题验证 '+i+' ').repeat(8),kind:'task',parent:r,relations:i?[{kind:'blocked_by',target:ref(10)}]:[]}));
  if(sample==='anomaly'){body.tasks[0].relations=[{kind:'blocked_by',target:ref(11)},{kind:'blocked_by',unresolved:'unknown-id'},{kind:'blocked_by',target:{...ref(99),scope:'external'}}];body.tasks[2].relations=[{kind:'blocked_by',target:ref(12)}];}
  body.progress.tasks=body.tasks.map((t,i)=>({task_ref:t.ref,stage:i?'waiting_dependencies':'awaiting_acceptance',runtime_state:'idle',reasons:[],next:{owner:'lead',action:'verify_delivery'}}));
  await route.fulfill({response,json:body});
 });
 async function reloadGraph(){await page.locator('#collaboration-close').click();await page.locator('#collaboration-open').click();await page.locator('.collaboration-graph-node').first().waitFor();}
 await reloadGraph();await page.getByText('依赖环／自依赖：',{exact:false}).first().waitFor();assert.match(await page.locator('#collaboration-list').textContent(),/外部／未知前置/);await shot('anomaly');
 sample='capacity';await reloadGraph();await page.waitForFunction(()=>document.querySelectorAll('.collaboration-graph-node').length===256);
 await page.waitForFunction(()=>{const n=document.querySelector('.collaboration-graph-content');return n?.isConnected&&n.offsetWidth>0&&n.offsetHeight>0&&document.querySelectorAll('.collaboration-graph-node').length===256;});
 await page.getByRole('button',{name:'适应视图',exact:true}).click();assert.equal(await page.locator('.collaboration-graph-scale').textContent(),'50%');
 const box=await graph.boundingBox();await page.mouse.move(box.x+15,box.y+60);await page.mouse.down();await page.mouse.move(box.x+15,box.y+10,{steps:6});await page.mouse.up();assert.ok(await graph.evaluate(n=>n.scrollTop)>0);
 const before=await page.locator('.collaboration-graph-scale').textContent();await page.mouse.wheel(0,100);assert.equal(await page.locator('.collaboration-graph-scale').textContent(),before);await shot('256');
 await page.locator('#collaboration-list-view').click();assert.equal(await page.locator('#collaboration-list button.collaboration-task').count(),256);
 assert.deepEqual(errors,[]);console.log('P4: actual Room HTTP graph/list stage parity, 400px/expanded/390px, keyboard detail/draft/focus/zoom/pan return, filter context; read-only anomaly/256-node browser samples passed.');
 }finally{for(const c of browser.contexts())for(const p of c.pages())await p.unrouteAll({behavior:'wait'});await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
