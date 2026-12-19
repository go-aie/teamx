import {dependencyGraph,layoutGraph} from './collaboration-graph.mjs';
import {stageLabel,taskListSummary,taskRefLabel,matchesFilter,taskVisual,createStageBadge,updateStageBadge,taskWorker,createTaskWorkerLabel} from './collaboration-presentation.mjs';
import {createCanvasToolIcon} from '../icons.mjs';

export function createTopology({document,window,onSelect,onOpenWorker,nodeID}) {
 let host,signature='',graph,layout,viewport,canvas,status,zoom=1,position={left:0,top:0},selected='',structureSignature='',headingTitle;
 let assignments=[],members=[],connected=false,filterContext={};
 let hovered='',focused='';
 // CSS reserves the same three rows for every status. Measure one card without
 // canvas zoom so a font change moves cards and their edges together.
 const cardSize=window.ResizeObserver&&new window.ResizeObserver(([entry])=>{
  const card=entry.target;
  if(!canvas?.contains(card)||!card.offsetHeight||card.offsetHeight===layout.nodes[0].height)return;
  layout=layoutGraph(graph,{height:card.offsetHeight,gapY:32});
  draw();apply();
 });
 const pointers=new Map();let gesture,moved=false,deferred;
 const el=(tag,text,cls)=>{const n=document.createElement(tag);if(text!==undefined)n.textContent=text;if(cls)n.className=cls;return n;};
 function remember(){if(viewport?.getClientRects().length)position={left:viewport.scrollLeft,top:viewport.scrollTop};}
 function apply(){if(!canvas)return;canvas.style.width=layout.width*zoom+'px';canvas.style.height=layout.height*zoom+'px';const content=canvas.firstChild;content.style.transform=`scale(${zoom})`;status.textContent=Math.round(zoom*100)+'%';status.parentElement.setAttribute('aria-label','缩放与视图，当前 '+status.textContent);viewport.scrollLeft=position.left;viewport.scrollTop=position.top;}
 function scale(value){remember();const old=zoom;zoom=Math.max(.5,Math.min(2,value));position={left:(position.left+viewport.clientWidth/2)*zoom/old-viewport.clientWidth/2,top:(position.top+viewport.clientHeight/2)*zoom/old-viewport.clientHeight/2};apply();remember();}
 function fit(){zoom=Math.max(.5,Math.min(1,(viewport.clientWidth-16)/layout.width,(viewport.clientHeight-16)/layout.height));position={left:0,top:0};apply();}
 function reset(){zoom=1;position={left:0,top:0};apply();}
 function emphasizeEdges(){for(const path of canvas?.querySelectorAll('svg > path')||[])path.dataset.emphasized=String([selected,hovered,focused].includes(path.dataset.from));}
 function draw(){
  const content=canvas.firstChild||el('div',undefined,'collaboration-graph-content');content.style.width=layout.width+'px';content.style.height=layout.height+'px';
  const ns='http://www.w3.org/2000/svg',svg=document.createElementNS(ns,'svg');svg.setAttribute('width',layout.width);svg.setAttribute('height',layout.height);svg.setAttribute('aria-hidden','true');
  const defs=document.createElementNS(ns,'defs'),arrowSize=12;
  // Anchor at the arrow's base: a heavier shaft must not show through its tip.
  // Marker size stays independent of line weight, including hover/selection.
  for(const state of ['pending','satisfied','active','cycle']){const marker=document.createElementNS(ns,'marker');marker.id='collaboration-arrow-'+state;marker.dataset.state=state;for(const [k,v]of Object.entries({viewBox:'0 0 10 10',refX:0,refY:5,markerWidth:arrowSize,markerHeight:arrowSize,markerUnits:'userSpaceOnUse',orient:'auto-start-reverse'}))marker.setAttribute(k,v);const arrow=document.createElementNS(ns,'path');arrow.setAttribute('d','M 0 0 L 10 5 L 0 10 z');marker.append(arrow);defs.append(marker);}svg.append(defs);
  const byKey=new Map(layout.nodes.map(n=>[n.key,n]));
  for(const edge of graph.edges){
   const a=byKey.get(edge.from),b=byKey.get(edge.to),path=document.createElementNS(ns,'path'),x=a.x+a.width,y=a.y+a.height/2,shaftX=b.x-3-arrowSize,ty=b.y+b.height/2,tailX=shaftX-6;
   // Completion satisfies this predecessor; it does not imply the successor
   // is ready. Stale observations never advertise a satisfied/active path.
   const satisfied=taskVisual(a.progress).tone==='success'&&!a.progress?.freshness?.stale;
   const state=a.cyclic&&a.component===b.component?'cycle':!satisfied?'pending':taskVisual(b.progress).tone==='active'&&!b.progress?.freshness?.stale?'active':'satisfied';
   path.dataset.state=state;path.dataset.from=a.key;path.dataset.to=b.key;
   // Finish with a short horizontal shaft ending at the arrow's base.
   // The arrow extends beyond it, stopping 3px before the card border.
   const curve=a===b?`M ${x} ${y} C ${x+44} ${y-80},${tailX-44} ${y-80},${tailX} ${ty}`:`M ${x} ${y} C ${x+24} ${y},${tailX-24} ${ty},${tailX} ${ty}`;
   path.setAttribute('d',curve+` L ${shaftX} ${ty}`);path.setAttribute('marker-end',`url(#collaboration-arrow-${state})`);if(state==='cycle')path.classList.add('cycle');svg.append(path);
  }
  if(content.firstChild)content.firstChild.remove();content.insertBefore(svg,content.firstChild);
  const cards=new Map([...content.querySelectorAll('div.collaboration-graph-node')].map(b=>[b.dataset.taskKey,b]));
  for(const n of layout.nodes){
   let b=cards.get(n.key);
   if(!b){
    b=el('div',undefined,'collaboration-graph-node');b.id=nodeID(n.task.ref);b.dataset.taskKey=n.key;
    const open=el('button',undefined,'collaboration-graph-open');open.type='button';open.id=b.id+'-open';open.dataset.taskKey=n.key;
    const name=el('span',undefined,'collaboration-graph-title'),meta=el('span',undefined,'collaboration-task-meta'),notes=el('span',undefined,'collaboration-graph-notes');
    meta.append(createStageBadge(document,n.progress));b.append(open,name,meta,notes);b.card={open,name,meta,notes};
    b.addEventListener('keydown',()=>{moved=false;});open.addEventListener('click',e=>{if(moved){e.preventDefault();return;}selected=b.dataset.taskKey;remember();onSelect(b.taskRef);});content.append(b);
   }
   b.taskRef=n.task.ref;b.dataset.stage=n.progress?.stage||'unknown';b.dataset.dimmed=String(!matchesFilter(n.progress,host.dataset.filter,filterContext));b.dataset.selected=String(selected===n.key);b.dataset.tone=taskVisual(n.progress).tone;
   b.style.cssText=`left:${n.x}px;top:${n.y}px;width:${n.width}px`;
   const {open,name,meta,notes}=b.card;
   open.setAttribute('aria-pressed',String(selected===n.key));
   const fullTitle=`#${n.task.ref.native_id}\u00a0${n.task.title||`任务 #${n.task.ref.native_id}`}`;name.textContent=fullTitle;name.title=fullTitle;
   updateStageBadge(meta.firstChild,n.progress);
   const worker=taskWorker(n.progress,assignments,members),workerSignature=JSON.stringify([worker?.agentID,worker?.member?.membership_id,worker?.name,worker?.label,connected]);
   if(b.workerSignature!==workerSignature){
    if(meta.children[1])meta.children[1].remove();
    const label=createTaskWorkerLabel(document,worker,{id:b.id+'-worker',disabled:!connected,onOpen:(member,opener)=>{if(!moved){remember();const current=members.find(m=>m.agent_id===member.agent_id&&m.membership_id===member.membership_id);if(current)onOpenWorker?.(current,opener);}}});
    if(label)meta.append(label);b.workerSignature=workerSignature;
   }
   const summary=taskListSummary(n.progress,n.incoming),dependency=n.incoming.map(k=>taskRefLabel(byKey.get(k).task.ref,n.task.ref));
   open.setAttribute('aria-label',[fullTitle,stageLabel(n.progress),worker?'执行者：'+worker.name:'',summary,n.cyclic?'依赖环，需核对':'',dependency.length?'前置：'+dependency.join('、'):'',...n.external].filter(Boolean).join(' · '));
   notes.replaceChildren();
   if(n.cyclic)notes.append(el('span','依赖环，需核对','collaboration-graph-warning'));
   for(const message of n.external)notes.append(el('span',message,'collaboration-graph-dependencies'));
   if(summary)notes.append(el('span',summary,'collaboration-graph-reason'));
   notes.title=[n.cyclic?'依赖环，需核对':'',...n.external,summary].filter(Boolean).join('；');
   b.title=[fullTitle,stageLabel(n.progress),worker?'执行者：'+worker.name:'',notes.title,n.task.parent?`所属：${n.task.parent.scope} · #${n.task.parent.native_id}`:''].filter(Boolean).join('\n');
  }
  if(!canvas.firstChild){
  const nodeKey=target=>target?.closest?.('.collaboration-graph-node')?.dataset.taskKey||'';
  content.addEventListener('pointerover',e=>{hovered=nodeKey(e.target);emphasizeEdges();});
  content.addEventListener('pointerout',e=>{hovered=content.contains(e.relatedTarget)?nodeKey(e.relatedTarget):'';emphasizeEdges();});
  content.addEventListener('focusin',e=>{focused=nodeKey(e.target);emphasizeEdges();});
  content.addEventListener('focusout',e=>{focused=content.contains(e.relatedTarget)?nodeKey(e.relatedTarget):'';emphasizeEdges();});
  canvas.append(content);
  }
  emphasizeEdges();
 }
 function render(container,data){
  // Keep the owned viewport until a pan/pinch ends; source updates must not
  // discard pointer capture or reset an in-progress gesture.
  if(pointers.size){deferred={container,data};return;}
  deferred=null;const {tasks,progress,root,filter}=data;
  const zoomOpen=!!viewport?.isConnected&&host===container&&!!host.querySelector('.collaboration-graph-zoom-menu')?.open;
  host=container;host.dataset.filter=filter;
  filterContext={operator:data.operator,operations:data.operations||[]};
  assignments=data.assignments||[];members=data.members||[];connected=!!data.connected;
  const next=JSON.stringify([tasks,progress,root,filter,filterContext,assignments,members.map(m=>[m.agent_id,m.membership_id,m.agent_name]),connected]);if(signature===next&&viewport?.isConnected){for(const b of viewport.querySelectorAll('div.collaboration-graph-node'))b.dataset.selected=String(b.dataset.taskKey===selected);for(const b of viewport.querySelectorAll('button.collaboration-graph-open'))b.setAttribute('aria-pressed',String(b.dataset.taskKey===selected));emphasizeEdges();return;}
  remember();signature=next;
  const nextGraph=dependencyGraph(tasks,progress,root,256,filter==='all'||filter==='cancelled'),nextStructure=JSON.stringify([nextGraph.nodes.map(n=>[n.key,n.incoming,n.outgoing,n.external]),nextGraph.diagnostics,root]);
  if(structureSignature===nextStructure&&viewport?.isConnected){
   graph=nextGraph;const facts=new Map(graph.nodes.map(n=>[n.key,n]));layout.nodes=layout.nodes.map(n=>({...n,...facts.get(n.key)}));
   headingTitle.textContent=graph.root?.title||'任务依赖';
   draw();apply();return;
  }
  cardSize?.disconnect();
  structureSignature=nextStructure;pointers.clear();gesture={};graph=nextGraph;layout=layoutGraph(graph,{height:108,gapY:32});host.replaceChildren();canvas=null;

  const heading=el('div',undefined,'collaboration-graph-heading'),title=el('h3',graph.root?.title||'任务依赖');
  headingTitle=title;
  const help=el('details',undefined,'collaboration-graph-help'),helpSummary=el('summary','说明');helpSummary.title='依赖图说明';help.append(helpSummary,el('p','箭头从前置指向后继；虚线表示前置尚未确认完成，浅绿实线表示前置已完成，蓝色实线突出通向执行中任务的已完成前置；前置已完成不代表后继已经就绪。悬停、聚焦或选中任务可突出后继连线。同列上下按依赖关系排布，不表示执行优先级。每个节点依次显示标题、状态和必要说明；图标与文字共同表达状态，动态标记表示正在运行或处理。长标题和说明可悬停查看全文，或打开任务详情。就绪且有并发名额时执行；筛选仅淡化节点，保留依赖上下文。可拖动、双指缩放，或用方向键平移。缩放范围 50%–200%，大图可滚动查看。'));heading.append(title,help);host.append(heading);
  for(const message of graph.diagnostics)host.append(el('p',message+'；可切换列表核对。','collaboration-graph-warning'));
  if(!graph.nodes.length){host.append(el('p','当前没有可绘制的执行任务，请使用列表核对来源。'));return;}
  const controls=el('div',undefined,'collaboration-graph-controls');controls.setAttribute('role','group');controls.setAttribute('aria-label','依赖图画布控制');
  for(const [id,label,action]of [['out','缩小',()=>scale(zoom/1.2)],['in','放大',()=>scale(zoom*1.2)],['fit','适应视图',fit]]){const b=el('button',undefined,'icon-button');b.type='button';b.id='collaboration-graph-'+id;b.title=label;b.setAttribute('aria-label',label);b.append(createCanvasToolIcon(document,id));b.addEventListener('click',action);controls.append(b);}
  const zoomMenu=el('details',undefined,'collaboration-graph-zoom-menu'),zoomSummary=el('summary');zoomMenu.open=zoomOpen;zoomSummary.title='缩放与视图';zoomSummary.setAttribute('aria-label','缩放与视图');status=el('span',undefined,'collaboration-graph-scale');zoomSummary.append(status);zoomMenu.append(zoomSummary);
  const zoomOptions=el('div',undefined,'collaboration-graph-zoom-options');for(const [id,label,action]of [['actual','恢复 100%',()=>scale(1)],['reset','重置视图',reset]]){const b=el('button',label);b.type='button';b.id='collaboration-graph-'+id;b.addEventListener('click',()=>{action();zoomMenu.open=false;zoomSummary.focus();});zoomOptions.append(b);}zoomMenu.append(zoomOptions);controls.insertBefore(zoomMenu,controls.children[1]);
  const workspace=el('div',undefined,'collaboration-graph-workspace');host.append(workspace);
  viewport=el('div',undefined,'collaboration-graph-viewport');viewport.id='collaboration-graph-viewport';viewport.tabIndex=0;viewport.setAttribute('aria-label','任务依赖画布，可滚动、拖动或用方向键平移；按 Tab 访问任务');
  canvas=el('div',undefined,'collaboration-graph-canvas');viewport.append(canvas);workspace.append(viewport,controls);draw();apply();
  const first=canvas.querySelector('.collaboration-graph-node');
  if(first)cardSize?.observe(first);
  workspace.addEventListener('pointerdown',e=>{if(!zoomMenu.contains(e.target))zoomMenu.open=false;if(!help.contains(e.target))help.open=false;});
  heading.addEventListener('keydown',e=>{if(e.key==='Escape'&&help.open){e.preventDefault();e.stopPropagation();help.open=false;helpSummary.focus();}});
  controls.addEventListener('keydown',e=>{if(e.key==='Escape'&&zoomMenu.open){e.preventDefault();e.stopPropagation();zoomMenu.open=false;zoomSummary.focus();}});
  controls.addEventListener('focusout',e=>{if(!controls.contains(e.relatedTarget))zoomMenu.open=false;});
  help.addEventListener('focusout',e=>{if(!help.contains(e.relatedTarget))help.open=false;});
  viewport.addEventListener('scroll',remember);
  viewport.addEventListener('click',e=>{
   if(moved||e.target.closest('.collaboration-graph-node'))return;
   selected='';for(const b of canvas.querySelectorAll('div.collaboration-graph-node'))b.dataset.selected='false';for(const b of canvas.querySelectorAll('button.collaboration-graph-open'))b.setAttribute('aria-pressed','false');
   emphasizeEdges();viewport.focus({preventScroll:true});
  });
  viewport.addEventListener('wheel',e=>{if(e.ctrlKey){e.preventDefault();scale(zoom*Math.exp(-e.deltaY*.01));}},{passive:false});
  viewport.addEventListener('pointerdown',e=>{if(e.button!==0)return;moved=false;pointers.set(e.pointerId,{x:e.clientX,y:e.clientY});gesture={x:e.clientX,y:e.clientY,left:viewport.scrollLeft,top:viewport.scrollTop};if(pointers.size===2){const [a,b]=[...pointers.values()];gesture={distance:Math.hypot(a.x-b.x,a.y-b.y),zoom};}if(!e.target.closest('button'))viewport.setPointerCapture(e.pointerId);});
  viewport.addEventListener('pointermove',e=>{if(!pointers.has(e.pointerId))return;pointers.set(e.pointerId,{x:e.clientX,y:e.clientY});if(pointers.size===2&&gesture.distance){const [a,b]=[...pointers.values()];scale(gesture.zoom*Math.hypot(a.x-b.x,a.y-b.y)/gesture.distance);moved=true;}else if(pointers.size===1&&gesture.x!==undefined){const dx=e.clientX-gesture.x,dy=e.clientY-gesture.y;if(Math.abs(dx)+Math.abs(dy)>6){moved=true;viewport.scrollLeft=gesture.left-dx;viewport.scrollTop=gesture.top-dy;}}});
  for(const type of ['pointerup','pointercancel','lostpointercapture'])viewport.addEventListener(type,e=>{pointers.delete(e.pointerId);gesture={};if(!pointers.size&&deferred)window.requestAnimationFrame(()=>{const next=deferred;if(next)render(next.container,next.data);});});
 }
 return {render,resetRoom(){cardSize?.disconnect();remember();pointers.clear();deferred=null;viewport=null;canvas=null;signature='';structureSignature='';position={left:0,top:0};zoom=1;selected='';},snapshot(){remember();return {zoom,position:{...position},selected};},restore(saved){cardSize?.disconnect();pointers.clear();deferred=null;viewport=null;canvas=null;signature='';structureSignature='';zoom=saved?.zoom||1;position=saved?.position||{left:0,top:0};selected=saved?.selected||'';}};
}
