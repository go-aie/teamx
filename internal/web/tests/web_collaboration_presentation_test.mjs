import {test} from 'node:test';
import assert from 'node:assert/strict';
import {sameTask,taskKey,stageLabel,matchesFilter,summaryLabel,nextLabel,reasonLabel} from '../assets/features/collaboration-presentation.mjs';

test('equal native numbers in separate scopes never match task or dependency identity',()=>{
 const a={provider:'scion',instance:'https://example.invalid',scope:'a/repo',native_id:'3'};
 for(const b of [{...a,scope:'b/repo'},{...a,instance:'https://other.invalid'},{...a,provider:'other'}]){assert.equal(sameTask(a,b),false);assert.notEqual(taskKey(a),taskKey(b));}
 assert.equal(sameTask(a,{native_id:'3',scope:a.scope,instance:a.instance,provider:a.provider}),true);
 assert.equal(sameTask(undefined,undefined),false);
});
test('saved delivery, idle runtime and operator configuration remain distinct',()=>{
 const p={stage:'awaiting_acceptance',runtime_state:'idle',questions:[],reasons:[{code:'lead_tool_missing',owner:'operator',impact:'blocks_acceptance'}],next:{owner:'operator',action:'configure_lead_tool'}};
 assert.equal(stageLabel(p),'已交付，待验收');assert.match(nextLabel(p),/操作员.*配置负责人/);
 assert.equal(matchesFilter(p,'acceptance'),true);assert.equal(matchesFilter(p,'executing'),false);
 assert.equal(matchesFilter(p,'questions'),false);assert.equal(matchesFilter(p,'attention'),true);
 assert.match(reasonLabel(p.reasons[0]),/工具未配置/);
 const answered={...p,questions:[{answered:true}]};assert.equal(matchesFilter(answered,'questions'),false);
 assert.equal(matchesFilter({...answered,questions:[{answered:false}]},'questions'),true);
});
test('leaf summary preserves server categories and incomplete scope without inventing completion',()=>{
 const progress={total:8,counts:{awaiting_acceptance:1,waiting_dependencies:7},freshness:{complete:true}};
 assert.equal(summaryLabel(progress),'已完成 0/8 · 已交付，待验收 1 · 等待依赖 7');
 assert.match(summaryLabel({...progress,unclassified:1}),/范围待同步/);
 assert.match(summaryLabel({...progress,counts:{native_completed:8}}),/^已完成 0\/8 · 原生已完成 8/);
 assert.equal(stageLabel(null),'状态待核实');assert.equal(summaryLabel(null),'任务状态待同步');
});
