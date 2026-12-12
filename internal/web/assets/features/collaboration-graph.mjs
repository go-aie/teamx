import {taskKey} from './collaboration-presentation.mjs';

// Bounded, deterministic dependency projection. Parentage is deliberately not an edge.
export function dependencyGraph(tasks, progress=[], root, limit=256, includeCancelled=false) {
 const facts=new Map(progress.map(p=>[taskKey(p.task_ref),p])), nodes=[], byKey=new Map(), diagnostics=[];
 for(const task of tasks){const key=taskKey(task.ref);if(byKey.has(key)){diagnostics.push('同一完整任务身份重复，已合并显示');continue;}const n={key,task,progress:facts.get(key),incoming:[],outgoing:[],external:[]};byKey.set(key,n);if(!n.progress?.container&&task.kind!=='epic'&&(includeCancelled||n.progress?.stage!=='cancelled'))nodes.push(n);}
 if(nodes.length>limit)return {nodes:[],edges:[],diagnostics:['任务超过展示上限，请使用列表核对完整范围'],overflow:true};
 const visible=new Map(nodes.map(n=>[n.key,n])), edges=[], seen=new Set();
 for(const t of byKey.values())for(const r of t.task.relations||[]){
  if(!['blocked_by','blocks'].includes(r.kind))continue;
  const target=r.target&&byKey.get(taskKey(r.target)), reverse=r.kind==='blocks';
  const from=reverse?t:target,to=reverse?target:t;
  if(from&&to&&visible.has(from.key)&&visible.has(to.key)){
   const key=JSON.stringify([from.key,to.key]);if(seen.has(key))continue;seen.add(key);
   edges.push({from:from.key,to:to.key});from.outgoing.push(to.key);to.incoming.push(from.key);
  }else {
   const local=from&&visible.get(from.key)||to&&visible.get(to.key);if(!local)continue;
   const other=local===from?to:from, otherRef=other?.task.ref||r.target;
   const label=otherRef?`${otherRef.scope} · #${otherRef.native_id}`:r.unresolved||'未知编号';
   const message=`${local===from?'范围外后继':'外部／未知前置'}：${label}${other?.progress?.stage==='cancelled'?'（已取消，依赖仍需核对）':other?'（范围容器不是执行任务）':'（不在当前可见任务范围）'}`;
   if(!local.external.includes(message))local.external.push(message);
  }
 }
 // Strongly connected components retain every edge and isolate real cycles
 // from downstream nodes; the condensation graph can always be layered.
 let serial=0;const stack=[],components=[];
 function visit(n){n.index=n.low=serial++;stack.push(n);n.stacked=true;
  for(const key of n.outgoing){const v=visible.get(key);if(v.index===undefined){visit(v);n.low=Math.min(n.low,v.low);}else if(v.stacked)n.low=Math.min(n.low,v.index);}
  if(n.low===n.index){const group=[];let v;do{v=stack.pop();v.stacked=false;v.component=components.length;group.push(v);}while(v!==n);components.push(group);}
 }
 for(const n of nodes)if(n.index===undefined)visit(n);
 const layers=new Map();
 function layer(id){if(layers.has(id))return layers.get(id);let value=0;for(const n of components[id])for(const k of n.incoming){const p=visible.get(k);if(p.component!==id)value=Math.max(value,layer(p.component)+1);}layers.set(id,value);return value;}
 for(const group of components){const cyclic=group.length>1||group[0].outgoing.includes(group[0].key);for(const n of group){n.cyclic=cyclic;n.layer=layer(n.component);}if(cyclic)diagnostics.push('依赖环／自依赖：'+group.map(n=>'#'+n.task.ref.native_id).join('、'));}
 return {nodes,edges,diagnostics:[...new Set(diagnostics)],root:byKey.get(taskKey(root))?.task};
}

export function layoutGraph(graph,{width=252,height=120,gapX=68,gapY=24}={}) {
 const columns=new Map(),byKey=new Map(graph.nodes.map(n=>[n.key,n]));
 const natural=new Intl.Collator('en',{numeric:true}).compare;
 for(const n of graph.nodes){if(!columns.has(n.layer))columns.set(n.layer,[]);columns.get(n.layer).push(n);}
 const layers=[...columns.keys()].sort((a,b)=>a-b);
 for(const group of columns.values())group.sort((a,b)=>natural(a.key,b.key));
 const positions=()=>new Map([...columns.values()].flatMap(group=>group.map((n,i)=>[n.key,i])));
 // Count crossings for each pair of layers in O(E log V). Edges sharing an
 // endpoint are not crossings; cycles remain visible but do not order a column.
 function score(){
  const rows=positions(),pairs=new Map();let distance=0,crossings=0;
  for(const e of graph.edges){const a=byKey.get(e.from),b=byKey.get(e.to);if(a.layer===b.layer)continue;
   const pair=`${a.layer}:${b.layer}`;if(!pairs.has(pair))pairs.set(pair,[]);
   const x=rows.get(e.from),y=rows.get(e.to);pairs.get(pair).push([x,y]);distance+=Math.abs(x-y);
  }
  for(const edges of pairs.values()){
   edges.sort((a,b)=>a[0]-b[0]||a[1]-b[1]);const tree=new Array(graph.nodes.length+2).fill(0);let seen=0;
   for(let i=0;i<edges.length;){let end=i;while(end<edges.length&&edges[end][0]===edges[i][0])end++;
    for(let j=i;j<end;j++){let before=0;for(let k=edges[j][1]+1;k>0;k-=k&-k)before+=tree[k];crossings+=seen-before;}
    for(let j=i;j<end;j++){for(let k=edges[j][1]+1;k<tree.length;k+=k&-k)tree[k]++;seen++;}i=end;
   }
  }
  return [crossings,distance];
 }
 let best=new Map([...columns].map(([layer,group])=>[layer,[...group]])),bestScore=score();
 // Fixed sweeps depend only on identities and edges, never stage/runtime. A
 // refresh of task state therefore cannot move the user's target underneath them.
 for(let sweep=0;sweep<4;sweep++)for(const forward of [true,false]){
  for(const layer of forward?layers:[...layers].reverse()){
   const rows=positions(),group=columns.get(layer),ranks=new Map(group.map(n=>{
    const neighbors=(forward?n.incoming:n.outgoing).map(k=>byKey.get(k)).filter(v=>v.layer!==layer);
    return [n.key,neighbors.length?neighbors.reduce((sum,v)=>sum+rows.get(v.key),0)/neighbors.length:rows.get(n.key)];
   }));
   group.sort((a,b)=>ranks.get(a.key)-ranks.get(b.key)||rows.get(a.key)-rows.get(b.key)||natural(a.key,b.key));
  }
  const next=score();if(next[0]<bestScore[0]||next[0]===bestScore[0]&&next[1]<bestScore[1]){bestScore=next;best=new Map([...columns].map(([layer,group])=>[layer,[...group]]));}
 }
 const rows=new Map([...best.values()].flatMap(group=>group.map((n,i)=>[n.key,i])));
 const nodes=graph.nodes.map(n=>({...n,x:24+n.layer*(width+gapX),y:24+rows.get(n.key)*(height+gapY),width,height}));
 return {nodes,width:Math.max(320,...nodes.map(n=>n.x+n.width+24)),height:Math.max(240,...nodes.map(n=>n.y+n.height+24))};
}
