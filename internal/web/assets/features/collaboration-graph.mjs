import {taskKey} from './collaboration-presentation.mjs';

// Bounded, deterministic dependency projection. Parentage is deliberately not an edge.
export function dependencyGraph(tasks, progress=[], root, limit=256) {
 const facts=new Map(progress.map(p=>[taskKey(p.task_ref),p])), nodes=[], byKey=new Map(), diagnostics=[];
 for(const task of tasks){const key=taskKey(task.ref);if(byKey.has(key)){diagnostics.push('同一完整任务身份重复，已合并显示');continue;}const n={key,task,progress:facts.get(key),incoming:[],outgoing:[],external:[]};byKey.set(key,n);if(!n.progress?.container&&task.kind!=='epic')nodes.push(n);}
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
   const message=`${local===from?'范围外后继':'外部／未知前置'}：${label}${other?'（范围容器不是执行任务）':'（不在当前可见任务范围）'}`;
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

export function layoutGraph(graph,{width=252,height=148,gapX=68,gapY=24}={}) {
 const rows=new Map();const nodes=graph.nodes.map(n=>{const row=rows.get(n.layer)||0;rows.set(n.layer,row+1);return {...n,x:24+n.layer*(width+gapX),y:24+row*(height+gapY),width,height};});
 return {nodes,width:Math.max(320,...nodes.map(n=>n.x+n.width+24)),height:Math.max(240,...nodes.map(n=>n.y+n.height+24))};
}
