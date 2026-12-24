import assert from 'node:assert/strict';
import {resolve} from 'node:path';

// Exercise the screenshot's dependency structure through the production UI.
export async function checkCollaborationStates({page,api,refresh,name,output,width}) {
  const ref=id=>({...api.view.scope.root,native_id:String(id)});
  const titles=['T1 串行：定义任务数据模型与迁移','P1 并行：任务列表查询接口','P2 并行：任务关键字搜索接口','T2 串行：任务创建/更新 API','T3 并行：任务看板前端页面','T4 串行：前后端集成联调','T5 并行：API 文档与使用示例','T6 串行：验收测试与发布'];
  const dependencies=[[],[12],[12],[12],[13],[13,14,15],[13,14,15],[17,18]];
  api.view.tasks=titles.map((title,i)=>({ref:ref(i+12),title,state:i<3||i===4?'completed':'open',relations:dependencies[i].map(id=>({kind:'blocked_by',target:ref(id)}))}));
  api.view.assignments=[{...api.view.assignments[0],task:ref(15),phase:'prepared'}];
  api.view.executions=[];api.view.scope.root=ref(12);
  api.view.progress.tasks=api.view.tasks.map((t,i)=>({task_ref:t.ref,stage:i<3||i===4?'completed':i===3?'executing':'waiting_dependencies',runtime_state:i===3?'running':'idle',assignment_id:i===3?api.view.assignments[0].id:undefined,reasons:i>=5?(i===7?[17,18]:[15]).map(id=>({code:'dependency_incomplete',task_ref:ref(id)})):[],next:{owner:'worker',action:'await_dependencies'}}));
  api.view.progress.total=8;api.view.progress.counts={completed:4,executing:1,waiting_dependencies:3};
  const states=api.view.progress.tasks;
  const graphNode=id=>page.locator('#graph-collaboration-task-'+id);
  const row=id=>page.locator('#collaboration-task-'+id+'-row');
  const surface=locator=>locator.evaluate(el=>{const s=getComputedStyle(el);return {background:s.backgroundColor,border:s.borderTopColor,tone:el.dataset.tone};});
  const checkMeta=async selector=>{
    const result=await page.locator(selector).evaluateAll(nodes=>nodes.map(n=>{
      const meta=n.querySelector('.collaboration-task-meta'),r=n.getBoundingClientRect();
      return {first:meta.firstElementChild.classList.contains('collaboration-stage'),inside:[...meta.children].every(child=>{const c=child.getBoundingClientRect();return c.left>=r.left&&c.right<=r.right;})};
    }));
    assert.ok(result.length&&result.every(r=>r.first&&r.inside),JSON.stringify(result));
  };
  await page.locator('#collaboration-back').click();await refresh();
  if(width>=640&&await page.locator('#collaboration-expand').getAttribute('aria-expanded')!=='true')await page.locator('#collaboration-expand').click();
  await checkMeta('.collaboration-task-row');
  const activeRow=await surface(row(15)),neutralRow=await surface(row(17));
  assert.notEqual(activeRow.background,neutralRow.background);
  assert.equal(await row(15).evaluate(el=>getComputedStyle(el,'::before').width),'3px');
  assert.equal((await surface(row(12))).background,neutralRow.background,'completed rows keep a neutral surface');
  assert.match(await row(15).locator('.collaboration-task-worker').textContent(),/worker-/);
  await page.screenshot({path:resolve(output,`${name}-states-list.png`)});
  await page.locator('#collaboration-topology-tab').click();
  await page.getByRole('button',{name:'适应视图',exact:true}).click();
  await checkMeta('.collaboration-graph-node');
  const edgeInfo=()=>page.locator('.collaboration-graph-content > svg > path').evaluateAll(paths=>paths.map(p=>{
    const marker=document.querySelector(p.getAttribute('marker-end').slice(4,-1));
    const s=getComputedStyle(p);
    return {from:JSON.parse(p.dataset.from).at(-1),to:JSON.parse(p.dataset.to).at(-1),state:p.dataset.state,color:s.stroke,arrow:getComputedStyle(marker.firstChild).fill,dash:s.strokeDasharray,animation:s.animationName};
  }));
  // Task keys contain the full identity, ending in the native task number.
  const edges=await edgeInfo();
  assert.equal(edges.find(e=>e.from==='12'&&e.to==='15').state,'active');
  assert.equal(edges.find(e=>e.from==='12'&&e.to==='13').state,'satisfied');
  assert.ok(edges.filter(e=>e.from==='15').every(e=>e.state==='pending'&&e.dash!=='none'));
  assert.ok(edges.every(e=>e.color===e.arrow&&e.animation==='none'),'arrows match lines; dependency lines never animate');
  const checkArrows=async()=>{
    const geometry=await page.locator('.collaboration-graph-content > svg > path').evaluateAll(paths=>paths.map(p=>{
      const marker=document.querySelector(p.getAttribute('marker-end').slice(4,-1)),matrix=p.getScreenCTM(),scale=Math.hypot(matrix.a,matrix.b);
      const length=p.getTotalLength(),end=p.getPointAtLength(length),behind=p.getPointAtLength(length-5);
      const target=[...document.querySelectorAll('.collaboration-graph-node')].find(n=>n.dataset.taskKey===p.dataset.to);
      const weight=marker.markerUnits.baseVal===SVGMarkerElement.SVG_MARKERUNITS_STROKEWIDTH?parseFloat(getComputedStyle(p).strokeWidth):1;
      const width=marker.markerWidth.baseVal.value*weight,height=marker.markerHeight.baseVal.value*weight;
      const arrow=marker.firstChild.getBBox(),offset=(arrow.x+arrow.width-marker.refX.baseVal.value)/marker.viewBox.baseVal.width*width;
      const tip=new DOMPoint(end.x+offset,end.y).matrixTransform(matrix),box=target.getBoundingClientRect();
      return {centerError:Math.abs(tip.y-box.top-box.height/2)/scale,width,height,offset,dy:end.y-behind.y,dx:end.x-behind.x,gap:(box.left-tip.x)/scale,ratio:height/parseFloat(getComputedStyle(p).strokeWidth),cap:getComputedStyle(p).strokeLinecap};
    }));
    assert.equal(new Set(geometry.map(g=>`${g.width},${g.height}`)).size,1,'arrows keep equal sizes across line weights and states');
    assert.ok(geometry.every(g=>Math.abs(g.dy)<.01&&g.dx>4.9),'curves approach every arrow horizontally');
    assert.ok(geometry.every(g=>g.offset>=g.width&&g.cap==='butt'),'shafts stop at arrow bases and cannot protrude through tips');
    assert.ok(geometry.every(g=>g.ratio>4),'arrowheads stay distinct from emphasized line weights');
    assert.ok(geometry.every(g=>g.centerError<1),'arrows stay centered as notes appear and disappear');
    assert.ok(geometry.every(g=>g.gap>2&&g.gap<4),'arrow tips leave a small gap before the card border');
  };
  await checkArrows();
  assert.notEqual((await surface(graphNode(15))).border,(await surface(graphNode(17))).border);
  assert.notEqual((await surface(graphNode(12))).background,(await surface(graphNode(17))).background);
  assert.equal(await graphNode(15).locator('[data-moving=true]').count(),1);
  await page.emulateMedia({reducedMotion:'reduce'});
  assert.equal(await graphNode(15).locator('.collaboration-state-icon').evaluate(el=>getComputedStyle(el).animationName),'none');
  await page.emulateMedia({reducedMotion:'no-preference'});
  const positions=()=>page.locator('.collaboration-graph-node').evaluateAll(nodes=>nodes.map(n=>[n.id,n.style.left,n.style.top,n.offsetWidth,n.offsetHeight]));
  const paths=()=>page.locator('.collaboration-graph-content > svg > path').evaluateAll(edges=>edges.map(e=>e.getAttribute('d')));
  const before=await positions(),initialPaths=await paths();
  await page.locator('#graph-collaboration-task-15-open').focus();
  assert.equal(await page.locator('svg > path[data-emphasized=true]').count(),2,'keyboard focus reveals successors');
  await checkArrows();
  await page.locator('#collaboration-tasks-tab').focus();
  assert.equal(await page.locator('svg > path[data-emphasized=true]').count(),0);
  if(width>=640){
    await graphNode(15).hover();assert.equal(await page.locator('svg > path[data-emphasized=true]').count(),2);
    await page.locator('#collaboration-tasks-tab').hover();
  }
  await page.locator('#graph-collaboration-task-15-open').press('Enter');
  await page.locator('#collaboration-detail').waitFor({state:'visible'});await page.locator('#collaboration-back').click();
  await page.locator('#collaboration-tasks-tab').focus();
  assert.equal(await page.locator('svg > path[data-emphasized=true]').count(),2,'selection retains successors after focus leaves');
  await page.locator('.collaboration-graph-viewport').click({position:{x:8,y:8}});
  assert.equal(await page.locator('svg > path[data-emphasized=true]').count(),0,'clearing selection restores ordinary dependency lines');
  await page.screenshot({path:resolve(output,`${name}-states-topology.png`)});
  if(width>=640){
    for(let i=0;i<6;i++)await page.getByRole('button',{name:'放大',exact:true}).click();
    assert.equal(await page.locator('.collaboration-graph-scale').textContent(),'200%');await checkArrows();
    await graphNode(15).scrollIntoViewIfNeeded();
    await page.locator('.collaboration-graph-viewport').evaluate(n=>n.scrollLeft=0);
    await page.screenshot({path:resolve(output,`${name}-arrows-200.png`)});
    await page.locator('#graph-collaboration-task-12-open').evaluate(n=>n.focus({preventScroll:true}));await checkArrows();
    await page.screenshot({path:resolve(output,`${name}-arrows-200-emphasized.png`)});
    await page.locator('#collaboration-tasks-tab').focus();
    await page.getByRole('button',{name:'适应视图',exact:true}).click();
  }
  // Status, long text and current member names preserve focus and card dimensions as notes appear.
  await graphNode(15).evaluate(n=>{window.stableTaskNode=n;window.stableTaskIcon=n.querySelector('.collaboration-state-icon');window.stableTaskViewport=n.closest('.collaboration-graph-viewport');});
  await page.locator('#graph-collaboration-task-15-open').evaluate(n=>n.focus({preventScroll:true}));
  const currentWorker=api.members.find(m=>m.membership_id===api.view.assignments[0].worker.membership_id),originalWorkerName=currentWorker.agent_name;
  currentWorker.agent_name='负责接口实现的很长执行者名称'.repeat(5);
  states[3].code={merge_mode:'lead_review'};states[3].next={owner:'worker',action:'continue_execution',member:api.view.assignments[0].worker};
  api.view.tasks[3].title+='：这是更新后需要保留完整内容供详情查看的很长任务标题'.repeat(4);
  states[3].reasons=[{code:'human_answer_pending'},{code:'dependency_outside_scope'}];
  await refresh();
  assert.deepEqual(await positions(),before);
  assert.deepEqual(await paths(),initialPaths);
  await checkMeta('.collaboration-graph-node');
  assert.ok(await graphNode(15).evaluate(n=>{
    const stage=n.querySelector('.collaboration-stage'),worker=n.querySelector('.collaboration-task-worker');
    const a=stage.getBoundingClientRect(),b=worker.getBoundingClientRect();
    return a.left<b.left&&a.right<=b.left&&a.top>=b.top&&a.bottom<=b.bottom&&n.querySelector('.collaboration-graph-notes').textContent.length>0;
  }));
  assert.ok(await graphNode(15).evaluate(n=>n.scrollHeight<=n.clientHeight));
  await checkArrows();
  assert.equal(await page.locator('.collaboration-graph-node .collaboration-code-handler').count(),0);
  assert.ok(await graphNode(15).evaluate(n=>n===window.stableTaskNode&&n.querySelector('.collaboration-state-icon')===window.stableTaskIcon&&n.closest('.collaboration-graph-viewport')===window.stableTaskViewport));
  assert.equal(await page.evaluate(()=>document.activeElement.id),'graph-collaboration-task-15-open');
  assert.equal(await graphNode(15).locator('[data-moving=true]').count(),0,'waiting for a human never animates');
  states[3].reasons=[];currentWorker.agent_name=originalWorkerName;
  states[3].runtime_state='queued';await refresh();
  assert.equal(await graphNode(15).locator('[data-moving=true]').count(),0);
  states[0].freshness={stale:true};await refresh();
  assert.equal((await edgeInfo()).find(e=>e.from==='12'&&e.to==='15').state,'pending','stale completion cannot advertise a satisfied path');
  assert.deepEqual(await positions(),before,'state refresh preserves task positions');
  assert.deepEqual(await paths(),initialPaths);
  states[0].freshness={stale:false};states[3].stage='unknown';states[3].reasons=[{code:'execution_error'}];states[4].stage='awaiting_acceptance';await refresh();
  assert.deepEqual(await positions(),before,'removing the worker preserves card bounds');
  const graphDanger=await surface(graphNode(15)),graphAttention=await surface(graphNode(16));
  assert.equal(graphDanger.tone,'danger');assert.equal(graphAttention.tone,'attention');
  assert.notEqual(graphDanger.background,graphAttention.background);
  await page.screenshot({path:resolve(output,`${name}-states-attention-topology.png`)});
  await page.locator('#collaboration-list-view').click();await checkMeta('.collaboration-task-row');
  assert.equal((await surface(row(15))).tone,'danger');assert.equal((await surface(row(16))).tone,'attention');
  assert.notEqual((await surface(row(15))).background,(await surface(row(16))).background);
  await page.screenshot({path:resolve(output,`${name}-states-attention-list.png`)});
  console.log(`${name}: shared state surfaces, metadata order, dependency arrows, focus/hover, motion and stable positions passed`);
}

// Simulate the human view after all plan tasks have settled. The integration
// remains selectable for evidence but never changes the plan denominator.
export async function checkBuiltinIntegration({page,api,refresh,name,output}) {
  const ref=native_id=>({provider:'builtin',instance:'space',scope:'plan',native_id});
  const root=ref('/set'),integration=ref('/integration'),view=api.view;
  Object.assign(view.scope,{root,integration,code_policy:{version:3,target:{name:'main'},epic:{name:'work'},subtask_merge_mode:'auto'}});
  view.tasks=[{ref:root,kind:'epic',title:'导出报表'},...['接口','页面'].map(title=>({ref:ref(title),title,state:'completed'})),
    {ref:integration,title:'最终集成与验证',relations:['接口','页面'].map(id=>({kind:'blocked_by',target:ref(id)}))}];
  const assignment={...view.assignments[0],task:integration};
  view.assignments=[assignment];
  const step={task_ref:integration,assignment_id:assignment.id,native:{},code:{}};
  view.progress.tasks=[{task_ref:root,container:true,stage:'container'},...view.tasks.slice(1,3).map(t=>({task_ref:t.ref,stage:'completed',native:{},code:{}})),step];
  view.progress.total=2;view.progress.counts={completed:2};
  const summary=page.locator('#collaboration-summary');
  for(const [stage,action,reason,expected] of [
    ['executing','continue_execution','','正在集成验证'],
    ['accepted','authorize_final_merge','','最终集成 · 等待原用户授权最终合入'],
    ['reworking','revise_delivery','','最终集成 · 返工中'],
    ['needs_check','reconcile','execution_error','集成执行失败，待核对'],
    ['source_completed_awaiting_settlement','await_settlement','','最终集成 · 来源已完成，待本地结清'],
    ['completed','none','','协作已完成'],
  ]){
    Object.assign(step,{stage,next:{action,owner:reason?'operator':'worker'},reasons:reason?[{code:reason}]:[]});
    if(stage==='completed'){
      assignment.phase='archived';
      view.executions=[{assignment,delivery:{commit:'verified'}}];
      step.code.merges=[{state:'merged',receipt:{result:{id:'verified'}}}];
    }
    await refresh();
    assert.equal(await summary.textContent(),'任务 2/2 · '+expected);
    assert.ok(await summary.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    assert.equal(await page.locator('#collaboration-delivery-open').evaluate(el=>!el.hidden),stage==='completed');
    if(stage==='executing')await page.screenshot({path:resolve(output,name+'-integration.png')});
  }
  view.stale=true;
  await refresh();
  assert.equal(await summary.textContent(),'任务 2/2 · 集成结果待核对');
  console.log(name+': built-in integration stages passed');
}
