import {prerequisiteLabels} from "../assets/features/task-panel.mjs";
import {taskSetGraph,sourceGraph,executionGraph} from "../assets/features/task-sets.mjs";
import test from 'node:test';
import assert from 'node:assert/strict';
import {dependencyGraph,layoutGraph} from '../assets/features/collaboration-graph.mjs';
import {taskKey} from '../assets/features/collaboration-presentation.mjs';
const ref=(id,scope='repo')=>({provider:'scion',instance:'https://example.invalid',scope,native_id:String(id)});
const task=(id,relations=[],scope='repo')=>({ref:ref(id,scope),title:'Task '+id,relations});
const dep=id=>({kind:'blocked_by',target:ref(id)});
test('normalizes reverse edges, complete identities, containers and parentage',()=>{
 const root={...task(0),kind:'epic'},a=task(1,[{kind:'blocks',target:ref(2)}]),b={...task(2,[dep(1)]),parent:ref(0)},other=task(1,[],'other');
 const g=dependencyGraph([root,a,b,other,a],[],root.ref);
 assert.equal(g.nodes.length,3);assert.equal(g.edges.length,1);assert.equal(g.root,root);
 assert.equal(g.nodes.find(n=>n.key===taskKey(b.ref)).layer,1);
 assert.equal(g.nodes.find(n=>n.key===taskKey(other.ref)).layer,0);
 assert.match(g.diagnostics.join(),/重复/);
});
test('unresolved and outside scope dependencies retain direction without guessing identity',()=>{
 const tasks=[task(2,[dep(1),{kind:'blocked_by',unresolved:'3'},{kind:'blocks',target:ref(8,'external')}])];
 const g=dependencyGraph(tasks);
 assert.deepEqual(prerequisiteLabels(tasks[0],tasks),['#1','来源未知 · #3']);
 assert.equal(g.edges.length,0);assert.equal(g.nodes[0].external.length,3);
 assert.match(g.nodes[0].external.join(),/未知前置.*范围外后继/);
});
test('cycles, self dependencies and their downstream remain visible with every edge',()=>{
 const g=dependencyGraph([task(1,[dep(2)]),task(2,[dep(1)]),task(3,[dep(2)]),task(4,[dep(4)])]);
 assert.equal(g.edges.length,4);assert.equal(g.nodes.filter(n=>n.cyclic).length,3);
 assert.equal(g.nodes.find(n=>n.task.ref.native_id==='3').layer,1);
 assert.equal(g.diagnostics.length,2);
});
test('eight tasks show serial and parallel dependency structure with shared progress',()=>{
 const tasks=[task(1),task(2,[dep(1)]),task(3,[dep(1)]),task(4,[dep(1)]),task(5,[dep(2),dep(3)]),task(6,[dep(4)]),task(7,[dep(5),dep(6)]),task(8,[dep(7)])];
 const progress=tasks.map((t,i)=>({task_ref:t.ref,stage:i?'waiting_dependencies':'awaiting_acceptance',assignment_id:i?'':'attempt-2',attempt:i?0:2}));
 const g=dependencyGraph(tasks,progress);assert.equal(g.nodes[0].progress,progress[0]);assert.deepEqual(g.nodes.map(n=>n.layer),[0,1,1,1,2,2,3,4]);
});

test('cancelled nodes are hidden by default while their unsatisfied dependency remains explicit',()=>{
 const tasks=[task(1),task(2,[dep(1)])],progress=[{task_ref:ref(1),stage:'cancelled'},{task_ref:ref(2),stage:'waiting_dependencies'}];
 const g=dependencyGraph(tasks,progress);
 assert.equal(g.nodes.length,1);assert.equal(g.edges.length,0);assert.match(g.nodes[0].external.join(),/前置.*#1.*已取消.*依赖仍需核对/);
 assert.equal(dependencyGraph(tasks,progress,undefined,256,true).nodes.length,2);
 assert.equal(dependencyGraph(tasks,[{...progress[0],stage:'unknown'},progress[1]]).nodes.length,2);
});
test('256 tasks: chain, wide fan-out and disconnected components have finite nonoverlapping positions',()=>{
 for(const shape of ['chain','wide','disconnected']){
  const tasks=Array.from({length:256},(_,i)=>task(i,i&&shape!=='disconnected'?[dep(shape==='chain'?i-1:0)]:[]));
  const g=dependencyGraph(tasks),l=layoutGraph(g);
  assert.equal(l.nodes.length,256);assert.ok(Number.isFinite(l.width*l.height));
  assert.equal(new Set(l.nodes.map(n=>`${n.x},${n.y}`)).size,256);
  assert.deepEqual(layoutGraph(dependencyGraph(tasks)),l);
 }
 assert.equal(dependencyGraph(Array.from({length:257},(_,i)=>task(i))).overflow,true);
});
test('reverse container relations are marked instead of silently disappearing',()=>{
 const root={...task(0,[{kind:'blocks',target:ref(1)}]),kind:'epic'};
 const g=dependencyGraph([root,task(1)]);
 assert.equal(g.edges.length,0);assert.match(g.nodes[0].external[0],/前置.*范围容器/);
});
test('same numbers across providers and instances remain separate nodes',()=>{
 const a=task(1),b={...task(1),ref:{...ref(1),instance:'https://another.invalid'}},c={...task(1),ref:{...ref(1),provider:'another'}};
 assert.equal(dependencyGraph([a,b,c]).nodes.length,3);
});

test('same-layer order reduces crossing branches and is independent of input order and runtime changes',()=>{
 const tasks=[task(1),task(2),task(3,[dep(2)]),task(4,[dep(1)]),task(10)];
 const coordinates=tasks=>Object.fromEntries(layoutGraph(dependencyGraph(tasks)).nodes.map(n=>[n.key,[n.x,n.y]]));
 const first=coordinates(tasks),byID=Object.fromEntries(layoutGraph(dependencyGraph(tasks)).nodes.map(n=>[n.task.ref.native_id,n]));
 assert.ok((byID['1'].y-byID['2'].y)*(byID['4'].y-byID['3'].y)>0,'two independent branches must not cross');
 assert.deepEqual(coordinates([...tasks].reverse()),first);
 const progress=tasks.map((t,i)=>({task_ref:t.ref,stage:i%2?'completed':'executing',runtime_state:'running'}));
 assert.deepEqual(Object.fromEntries(layoutGraph(dependencyGraph(tasks,progress)).nodes.map(n=>[n.key,[n.x,n.y]])),first);
 const disconnected=layoutGraph(dependencyGraph([task(10),task(2),task(1)]));
 assert.deepEqual([...disconnected.nodes].sort((a,b)=>a.y-b.y).map(n=>n.task.ref.native_id),['1','2','10']);
});

test('task sets keep definition edges, manual blockers and versioned identities separate',()=>{
 const v={task_set:'set',version:1,tasks:[
  {id:'a'},{id:'b',depends_on:['a']},{id:'c',depends_on:['a']},{id:'d',depends_on:['b','c']}
 ],results:{a:{state:'completed'},b:{state:'cancelled',reason:'撤销'}},ready:['c'],blocked_by:{d:['b','c']}};
 const {tasks,progress,filter}=taskSetGraph(v);
 const graph=dependencyGraph(tasks,progress,undefined,256,filter==='all');
 assert.deepEqual(graph.edges.map(e=>[e.from,e.to]),[[0,1],[0,2],[1,3],[2,3]].map(pair=>pair.map(i=>taskKey(tasks[i].ref))));
 assert.deepEqual(graph.nodes.map(({progress:{description:{label,summary}}})=>({label,summary})),[
  {label:'已完成',summary:''},{label:'已取消',summary:'撤销'},
  {label:'可开始',summary:''},{label:'等待依赖',summary:'等待 b、c'}
 ]);
 for(const change of [{version:2},{task_set:'other'}]){
  const other=taskSetGraph({...v,...change});
  assert.notEqual(taskKey(tasks[0].ref),taskKey(other.tasks[0].ref));
 }
 assert.equal(taskSetGraph({...v,ready:null}).progress[2].description.label,'待核对');
});


test('the same ordinary root retains native status before collaboration and waits for missing execution progress',()=>{
 const root=ref(1),tasks=[{...task(1),native_state:'closed'}, {...task(2,[dep(1)]),parent:root,native_state:'open'}];
 const source=sourceGraph({tasks,root});
 const g=dependencyGraph(source.tasks,source.progress,root);
 assert.deepEqual(g.nodes.map(n=>n.progress.description.label),['closed','open']);
 assert.ok(g.nodes.every(n=>!n.progress.stage&&!n.progress.assignment_id));
 assert.equal(g.edges.length,1);
 const execution=executionGraph({tasks,root});
 assert.deepEqual(execution.tasks.map(t=>t.ref),tasks.map(t=>t.ref));
 assert.equal(execution.progress[0].description.label,'执行进展待同步');
});
