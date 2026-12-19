const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),room=JSON.parse(raw),browser=await chromium.launch({headless:true});
 try{
 const context=await browser.newContext({viewport:{width:1440,height:1000},hasTouch:true}),page=await context.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(15000);
 const output=process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR;
 async function shot(name){if(output){fs.mkdirSync(output,{recursive:true});await page.screenshot({animations:'disabled',path:output+'/p4-'+name+'.png'});}}
 await page.goto(endpoint);await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();await page.locator('#collaboration-open[aria-controls=collaboration-page]').click();
 await page.locator('#collaboration-task-2').waitFor().catch(async e=>{console.log(await page.locator('#collaboration-page').innerText(),errors);throw e;});const stage=await page.locator('#collaboration-task-2-row .collaboration-stage').textContent();
 await page.locator('#collaboration-topology-tab').click();await page.locator('#graph-collaboration-task-2').waitFor();
 assert.equal(await page.locator('#collaboration-tasks-tab').getAttribute('aria-selected'),'true');
 await page.locator('#collaboration-members-tab').click();assert.equal(await page.locator('#collaboration-task-tools').isVisible(),false);
 await page.locator('#collaboration-tasks-tab').click();await page.locator('#graph-collaboration-task-2').waitFor();
 assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');
 await page.locator('#collaboration-topology-tab').focus();await page.keyboard.press('ArrowLeft');await page.locator('#collaboration-task-2').waitFor();
 await page.keyboard.press('ArrowRight');await page.locator('#graph-collaboration-task-2').waitFor();
 assert.equal(await page.locator('.collaboration-graph-node').count(),3);assert.equal(await page.locator('#graph-collaboration-task-2 .collaboration-stage').textContent(),stage);
 assert.equal(await page.locator('.collaboration-graph-content > svg > path').count(),1);
 // An explicit refresh reads the source and retains the current task view.
 let releaseRefresh,refreshCalls=0;
 const heldRefresh=new Promise(resolve=>releaseRefresh=resolve);
 await page.route('**/v1/collaboration/refresh',async route=>{refreshCalls++;const response=await route.fetch();await heldRefresh;await route.fulfill({response});});
 const positions=await page.locator('.collaboration-graph-node').evaluateAll(nodes=>Object.fromEntries(nodes.map(n=>[n.dataset.taskKey,[n.style.left,n.style.top]])));
 await page.getByRole('button',{name:'刷新任务状态',exact:true}).click();
 await page.waitForFunction(()=>document.querySelector('#collaboration-refresh').getAttribute('aria-busy')==='true');
 assert.equal(await page.locator('#collaboration-refresh').isDisabled(),true);
 await page.locator('#collaboration-refresh').evaluate(n=>n.click());
 releaseRefresh();await page.waitForFunction(()=>document.querySelector('#collaboration-refresh').getAttribute('aria-busy')==='false');
 assert.equal(refreshCalls,1);assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');
 assert.deepEqual(await page.locator('.collaboration-graph-node').evaluateAll(nodes=>Object.fromEntries(nodes.map(n=>[n.dataset.taskKey,[n.style.left,n.style.top]]))),positions);
 await page.unroute('**/v1/collaboration/refresh');
 assert.equal(await page.locator('.collaboration-graph-node .collaboration-state-icon').count(),3);
 let failedRefreshCalls=0;
 await page.route('**/v1/collaboration/refresh',route=>{failedRefreshCalls++;return route.fulfill({status:503,json:{code:'unavailable',message:'来源暂不可用'}});});
 await page.locator('#collaboration-refresh').click();await page.getByText('刷新失败：来源暂不可用',{exact:true}).waitFor();
 await page.waitForFunction(()=>!document.querySelector('#collaboration-refresh').disabled);assert.equal(failedRefreshCalls,1);assert.equal(await page.locator('.collaboration-graph-node').count(),3);
 await page.unroute('**/v1/collaboration/refresh');await page.locator('#collaboration-refresh').click();await page.waitForFunction(()=>document.querySelector('#collaboration-refresh').getAttribute('aria-busy')==='false'&&document.querySelector('#collaboration-error').hidden);
 await page.locator('#member-resizer').focus();await page.keyboard.press('Home');await page.waitForFunction(()=>Math.round(document.querySelector('#collaboration-page').getBoundingClientRect().width)===400);
 await shot('400');
 const graph=page.locator('.collaboration-graph-viewport');
 await page.getByRole('button',{name:'放大',exact:true}).click();const zoom=await page.locator('.collaboration-graph-scale').textContent();
 assert.equal(await page.locator('#collaboration-graph-in svg').count(),1);
 await graph.evaluate(n=>n.scrollLeft=90);const left=await graph.evaluate(n=>n.scrollLeft);
 await page.locator('#graph-collaboration-task-2-open').focus();await page.keyboard.press('Enter');await page.locator('#collaboration-detail').waitFor({state:'visible'});
 await page.locator('#collaboration-input').fill('拓扑任务草稿');await page.locator('#collaboration-details-toggle').click();await page.locator('#collaboration-activity').click();await page.locator('#activity-dialog').waitFor({state:'visible'});await page.locator('#close-activity').click();await page.locator('#collaboration-detail').waitFor({state:'visible'});await page.keyboard.press('Escape');
 assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');assert.equal(await page.locator('.collaboration-graph-scale').textContent(),zoom);
 assert.equal(await graph.evaluate(n=>n.scrollLeft),left);assert.equal(await page.evaluate(()=>document.activeElement.id),'graph-collaboration-task-2-open');
 await page.keyboard.press('Enter');assert.equal(await page.locator('#collaboration-input').inputValue(),'拓扑任务草稿');await page.locator('#collaboration-back').click();
 assert.equal(await page.locator('#graph-collaboration-task-2-open').getAttribute('aria-pressed'),'true');
 await page.getByRole('button',{name:'适应视图',exact:true}).click();
 assert.equal(await page.locator('#graph-collaboration-task-2-open').getAttribute('aria-pressed'),'true','zoom controls retain the selected task');
 await graph.click({position:{x:8,y:8}});
 assert.equal(await page.locator('.collaboration-graph-node[data-selected=true]').count(),0);
 assert.equal(await page.evaluate(()=>document.activeElement.id),'collaboration-graph-viewport');
 assert.equal(await page.locator('#graph-collaboration-task-2').evaluate(n=>getComputedStyle(n).outlineStyle),'none');
 await page.locator('#collaboration-refresh').click();await page.waitForFunction(()=>document.querySelector('#collaboration-refresh').getAttribute('aria-busy')==='false');
 assert.equal(await page.locator('.collaboration-graph-node[data-selected=true]').count(),0,'source refresh does not restore a cleared selection');
 await page.locator('#collaboration-filter').selectOption('acceptance');assert.equal(await page.locator('.collaboration-graph-node').count(),3);assert.equal(await page.locator('.collaboration-graph-node[data-dimmed=true]').count(),3);await page.locator('#collaboration-filter').selectOption('all');
 await page.locator('#collaboration-expand').click();await shot('expanded');await page.keyboard.press('Escape');
 await page.setViewportSize({width:390,height:844});await page.getByRole('button',{name:'适应视图',exact:true}).click();await shot('phone');assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await page.locator('#graph-collaboration-task-2-open').tap({position:{x:20,y:20}});await page.locator('#collaboration-back').click();
 assert.equal(await page.locator('#graph-collaboration-task-2-open').getAttribute('aria-pressed'),'true');
 // Stay clear of node edges: Chromium adjusts touch targets toward nearby buttons.
 const blank=await graph.boundingBox();await graph.tap({position:{x:blank.width/2,y:blank.height-100}});
 await page.waitForFunction(()=>!document.querySelector('.collaboration-graph-node[data-selected=true]'));await shot('selection-cleared-phone');
 const toolbar=await page.locator('.collaboration-graph-controls').boundingBox(),workspace=await page.locator('.collaboration-graph-workspace').boundingBox();
 assert.ok(toolbar.x>=workspace.x&&toolbar.x+toolbar.width<=workspace.x+workspace.width&&toolbar.y+toolbar.height<=workspace.y+workspace.height);
 // Real touch events exercise one-finger pan and two-finger zoom on the canvas.
 const cdp=await context.newCDPSession(page),touchBox=await graph.boundingBox();
 await page.locator('.collaboration-graph-zoom-menu > summary').click();await page.getByRole('button',{name:'恢复 100%',exact:true}).click();assert.equal(await page.locator('.collaboration-graph-scale').textContent(),'100%');
 await page.locator('.collaboration-graph-zoom-menu > summary').click();await page.keyboard.press('Escape');assert.equal(await page.locator('.collaboration-graph-zoom-menu').evaluate(n=>n.open),false);assert.equal(await graph.isVisible(),true);
 await page.locator('.collaboration-graph-zoom-menu > summary').click();await page.getByRole('button',{name:'重置视图',exact:true}).click();
 const tx=touchBox.x+touchBox.width/2,ty=touchBox.y+100;
 await cdp.send('Input.dispatchTouchEvent',{type:'touchStart',touchPoints:[{x:tx,y:ty,id:1}]});
 await graph.evaluate(n=>window.collaborationGestureViewport=n);
 await page.locator('#collaboration-refresh').evaluate(n=>n.click());await page.waitForFunction(()=>document.querySelector('#collaboration-refresh').getAttribute('aria-busy')==='false');
 assert.equal(await graph.evaluate(n=>n===window.collaborationGestureViewport),true,'source refresh must retain an active touch viewport');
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
 await page.locator(`[data-room-key*='${room.room_instance}'] .room-choice`).click();await page.locator('#collaboration-open[aria-controls=collaboration-page]').click();
 assert.equal(await page.locator('#collaboration-topology-tab').getAttribute('aria-checked'),'true');assert.equal(await page.locator('.collaboration-graph-scale').textContent(),roomZoom);
 // Additional read-only observation fixtures cover malformed and capacity graphs;
 // no source/execution writes are made by these samples.
 let sample='anomaly';
 await page.route('**/v1/collaboration/view',async route=>{
  const response=await route.fetch(),body=await response.json(),r=body.scope.root,ref=id=>({...r,native_id:String(id)});
  const count=sample==='capacity'?256:8;
  body.tasks=Array.from({length:count},(_,i)=>({ref:ref(i+10),title:('长标题验证 '+i+' ').repeat(8),kind:'task',parent:r,relations:i?[{kind:'blocked_by',target:ref(10)}]:[]}));
  if(sample==='states')body.tasks[0].title='LongUnbrokenTaskTitle_'.repeat(15);
  if(sample==='anomaly'){body.tasks[0].relations=[{kind:'blocked_by',target:ref(11)},{kind:'blocked_by',unresolved:'unknown-id'},{kind:'blocked_by',target:{...ref(99),scope:'external'}}];body.tasks[2].relations=[{kind:'blocked_by',target:ref(12)}];}
  body.progress.tasks=body.tasks.map((t,i)=>({task_ref:t.ref,stage:sample==='states'?['executing','executing','completed','waiting_dependencies','awaiting_acceptance','unknown','stopped','finalizing'][i]:i?'waiting_dependencies':'awaiting_acceptance',runtime_state:sample==='states'&&i===0?'running':'queued',reasons:[],next:{owner:'lead',action:'verify_delivery'}}));
  if(sample==='states')body.progress.tasks[3].reasons=[{code:'dependency_incomplete',task_ref:ref(10)},{code:'dependency_incomplete',task_ref:ref(11)}];
  await route.fulfill({response,json:body});
 });
 async function reloadGraph(){await page.locator('#collaboration-close').click();await page.locator('#collaboration-open[aria-controls=collaboration-page]').click();await page.locator('.collaboration-graph-node').first().waitFor();}
 sample='states';await reloadGraph();await page.waitForFunction(()=>document.querySelector('[data-stage=finalizing]'));
 const active=page.locator('.collaboration-graph-node[data-stage=executing]').first(),queued=page.locator('.collaboration-graph-node[data-stage=executing]').nth(1);
 assert.equal(await active.locator('[data-moving=true]').count(),1);assert.equal(await queued.locator('[data-moving=true]').count(),0);
 await page.waitForFunction(()=>{
  const a=document.querySelector('.collaboration-graph-node[data-stage=executing]'),b=document.querySelector('.collaboration-graph-node[data-stage=completed]'),icon=a?.querySelector('.collaboration-state-icon');
  return a?.isConnected&&b?.isConnected&&icon&&getComputedStyle(a.querySelector('.collaboration-stage')).color!==getComputedStyle(b.querySelector('.collaboration-stage')).color&&getComputedStyle(a,'::before').content==='none'&&getComputedStyle(icon).position==='static'&&getComputedStyle(icon).animationName==='activity-spin';
 });
 await page.emulateMedia({reducedMotion:'reduce'});await page.waitForFunction(()=>{const n=document.querySelector('.collaboration-graph-node[data-stage=executing] .collaboration-state-icon');return n?.isConnected&&getComputedStyle(n).animationName==='none';});await page.emulateMedia({reducedMotion:'no-preference'});
 await page.locator('#collaboration-expand').click();await page.getByRole('button',{name:'适应视图',exact:true}).click();await shot('states-expanded');
 await page.waitForFunction(()=>{
  const nodes=[...document.querySelectorAll('.collaboration-graph-node')];
  return nodes.length===8&&nodes.every(n=>n.offsetHeight>=80&&n.offsetHeight<=124&&n.scrollHeight<=n.clientHeight);
 });
 const cardGeometry=await page.locator('.collaboration-graph-node').evaluateAll(nodes=>nodes.map(n=>{
  const title=n.querySelector('.collaboration-graph-title'),badge=n.querySelector('.collaboration-stage'),notes=n.querySelector('.collaboration-graph-notes'),top=n.getBoundingClientRect().top;
  return {height:n.offsetHeight,titleHeight:title.offsetHeight,lineHeight:parseFloat(getComputedStyle(title).lineHeight),badgeTop:badge.getBoundingClientRect().top-top,notesTop:notes.offsetHeight?notes.getBoundingClientRect().top-top:null,fullTitle:title.title,text:title.textContent,accessible:n.querySelector('.collaboration-graph-open').getAttribute('aria-label'),titleEnd:title.getBoundingClientRect().bottom-top,badgeEnd:badge.getBoundingClientRect().bottom-top};
 }));
 assert.ok(cardGeometry.some(n=>n.notesTop===null));
 assert.ok(cardGeometry.some(n=>n.notesTop!==null));
 assert.equal(new Set(cardGeometry.map(n=>n.height)).size,1,'notes must not shift cards or dependency edges');
 assert.equal(new Set(cardGeometry.map(n=>Math.round(n.badgeTop))).size,1,'all node statuses align below the reserved two-line title');
 for(const n of cardGeometry){assert.ok(n.titleHeight<=n.lineHeight*2+1);assert.equal(n.fullTitle,n.text);assert.ok(n.accessible.includes(n.text));assert.ok(n.badgeTop>=n.titleEnd);assert.ok(n.notesTop===null||n.notesTop>=n.badgeEnd);}
 const prefixLines=n=>{const range=document.createRange();range.setStart(n.firstChild,0);range.setEnd(n.firstChild,8);return range.getClientRects().length;};
 assert.equal(await page.locator('.collaboration-graph-title').first().evaluate(prefixLines),1,'the task number stays with the beginning of a long unbroken title');
 // Larger text grows each node; returning to normal restores the
 // compact size instead of retaining the previous measured minimum height.
 const fontURL=endpoint+'/ui/styles/collaboration-text-size-test.css';
 await page.route('**/ui/styles/collaboration-text-size-test.css',route=>route.fulfill({contentType:'text/css',body:'.collaboration-graph-node{font-size:18px}.collaboration-graph-node .collaboration-stage{font-size:18px}.collaboration-graph-notes{font-size:16px}'}));
 const fontStyle=await page.addStyleTag({url:fontURL});
 await page.setViewportSize({width:1438,height:1000});
 const cardsResized=({height,grow})=>{
  const nodes=[...document.querySelectorAll('.collaboration-graph-node')],edge=document.querySelector('.collaboration-graph-content > svg > path');
  const source=nodes.find(n=>n.dataset.taskKey===edge?.dataset.from);
  return source&&nodes.every(n=>(grow?n.offsetHeight>height:n.offsetHeight===height)&&n.scrollHeight<=n.clientHeight)&&
   Math.abs(edge.getPointAtLength(0).y-source.offsetTop-source.offsetHeight/2)<1;
 };
 await page.waitForFunction(cardsResized,{height:cardGeometry[0].height,grow:true});await shot('larger-text');
 await fontStyle.evaluate(n=>n.remove());await page.unroute('**/ui/styles/collaboration-text-size-test.css');await page.setViewportSize({width:1440,height:1000});
 await page.waitForFunction(cardsResized,{height:cardGeometry[0].height,grow:false});
 await page.locator('#collaboration-list-view').click();assert.equal(await page.locator('.collaboration-task[data-stage=completed][data-tone=success]').count(),1);assert.equal(await page.locator('.collaboration-task-row .collaboration-state-icon[data-moving=true]').count(),2);await shot('states-list');
 assert.equal(await page.locator('.collaboration-task-title').first().getAttribute('title'),await page.locator('.collaboration-task-title').first().textContent());
 assert.equal(await page.locator('.collaboration-task-title').first().evaluate(prefixLines),1);
 assert.equal(await page.locator('.collaboration-task-worker').count(),0);
 await page.setViewportSize({width:390,height:844});
 const narrow=await page.locator('.collaboration-task-row').first().evaluate(n=>{const title=n.querySelector('.collaboration-task-title'),badge=n.querySelector('.collaboration-stage');return {titleEnd:title.getBoundingClientRect().bottom,badgeTop:badge.getBoundingClientRect().top};});assert.ok(narrow.badgeTop>=narrow.titleEnd);
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);await shot('states-list-phone');
 await page.setViewportSize({width:1440,height:1000});
 await page.locator('#collaboration-topology-tab').click();await page.keyboard.press('Escape');
 sample='anomaly';
 await reloadGraph();await page.getByText('依赖环／自依赖：',{exact:false}).first().waitFor();assert.match(await page.locator('#collaboration-list').textContent(),/外部／未知前置/);await shot('anomaly');
 sample='capacity';await reloadGraph();await page.waitForFunction(()=>document.querySelectorAll('.collaboration-graph-node').length===256);
 await page.waitForFunction(()=>{const n=document.querySelector('.collaboration-graph-content');return n?.isConnected&&n.offsetWidth>0&&n.offsetHeight>0&&document.querySelectorAll('.collaboration-graph-node').length===256;});
 await page.getByRole('button',{name:'适应视图',exact:true}).click();assert.equal(await page.locator('.collaboration-graph-scale').textContent(),'50%');
 const box=await graph.boundingBox();await page.mouse.move(box.x+15,box.y+60);await page.mouse.down();await page.mouse.move(box.x+15,box.y+10,{steps:6});await page.mouse.up();assert.ok(await graph.evaluate(n=>n.scrollTop)>0);
 const before=await page.locator('.collaboration-graph-scale').textContent();await page.mouse.wheel(0,100);assert.equal(await page.locator('.collaboration-graph-scale').textContent(),before);await shot('256');
 await page.locator('#collaboration-list-view').click();assert.equal(await page.locator('#collaboration-list button.collaboration-task').count(),256);
 assert.deepEqual(errors,[]);console.log('P4: Room HTTP graph/list parity, explicit source refresh/dedup, active gesture refresh, state colors/animation/reduced motion, 400px/expanded/390px, detail/draft/focus/zoom/pan, filter context and anomaly/256-node samples passed.');
 }finally{for(const c of browser.contexts())for(const p of c.pages())await p.unrouteAll({behavior:'wait'});await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
