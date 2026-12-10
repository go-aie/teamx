import {test} from 'node:test';
import assert from 'node:assert/strict';
import {sameTask,taskKey,stageLabel,matchesFilter,summaryLabel,nextLabel,reasonLabel,taskListSummary,taskVisual,deliveryOverview} from '../assets/features/collaboration-presentation.mjs';

test('equal native numbers in separate scopes never match task or dependency identity',()=>{
 const a={provider:'scion',instance:'https://example.invalid',scope:'a/repo',native_id:'3'};
 for(const b of [{...a,scope:'b/repo'},{...a,instance:'https://other.invalid'},{...a,provider:'other'}]){assert.equal(sameTask(a,b),false);assert.notEqual(taskKey(a),taskKey(b));}
 assert.equal(sameTask(a,{native_id:'3',scope:a.scope,instance:a.instance,provider:a.provider}),true);
 assert.equal(sameTask(undefined,undefined),false);
});

test('refinement: dependency summaries group blockers without attributing a worker action to the waiting task',()=>{
 const ref=id=>({provider:'scion',instance:'https://example.invalid',scope:'a/repo',native_id:id});
 const p={task_ref:ref('10'),stage:'waiting_dependencies',reasons:[{code:'dependency_incomplete',task_ref:ref('8')},{code:'dependency_incomplete',task_ref:ref('9')},{code:'dependency_incomplete',task_ref:ref('8')}],next:{owner:'worker',action:'continue_execution',task_ref:ref('8')}};
 assert.equal(taskListSummary(p),'等待 #8、#9 完成');
 assert.equal(nextLabel(p),'下一步（前置任务 #8）：执行者 · 继续执行');
 assert.equal(taskListSummary({...p,stage:'executing',reasons:[],next:{owner:'worker',action:'continue_execution',task_ref:p.task_ref}}),'');
 assert.match(nextLabel({...p,next:{...p.next,task_ref:{...ref('8'),scope:'b/repo'}}}),/前置任务 b\/repo · #8/);
 assert.match(nextLabel({...p,next:{...p.next,task_ref:{...ref('8'),instance:'https://other.invalid'}}}),/https:\/\/other.invalid/);
});

test('shared summaries retain reasons and distinct dependency identities while next steps remain in detail',()=>{
 const ref={provider:'scion',instance:'https://example.invalid',scope:'a/repo',native_id:'3'};
 const p={task_ref:{...ref,native_id:'10'},stage:'waiting_dependencies',reasons:[{code:'dependency_incomplete',task_ref:ref},{code:'dependency_incomplete',task_ref:{...ref,scope:'b/repo'}}],next:{owner:'operator',action:'configure_lead_tool',task_ref:ref}};
 assert.equal(taskListSummary(p),'等待 #3、b/repo · #3 完成');
 assert.match(nextLabel(p),/^下一步（前置任务 #3）：操作员/);
 assert.equal(taskListSummary({...p,stage:'executing',reasons:[{code:'human_answer_pending'}],next:{owner:'worker',action:'continue_execution',task_ref:p.task_ref}}),'等待你答复');
 assert.equal(taskListSummary({...p,stage:'executing',reasons:[{code:'execution_error'},{code:'source_stale'}],next:{owner:'lead',action:'inspect_progress',task_ref:p.task_ref}}),'当前执行出现错误');
 const error={...p,stage:'unknown',reasons:[{code:'execution_blocked'},{code:'execution_error'}],next:{owner:'operator',action:'reconcile'}};
 assert.equal(stageLabel(error),'状态待核实');
 assert.equal(taskListSummary(error),'当前执行出现错误');
 assert.equal(taskListSummary({...error,reasons:[{code:'execution_blocked'}]}),'执行受阻');
 assert.equal(taskListSummary({...error,reasons:[{code:'write_outcome_unknown'},{code:'execution_error'}]}),'原写入结果不确定，仅可核对原意图；当前执行出现错误');
 assert.equal(taskListSummary({...error,reasons:[]}),'需要你处理');
 assert.equal(taskListSummary({...error,reasons:[{code:'execution_blocked',task_ref:ref},{code:'execution_error',task_ref:{...ref,scope:'b/repo'}}]}),'执行受阻 · #3；当前执行出现错误 · #3');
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

test('shared state visuals animate actual work and processing, while waiting, stale facts and pauses stay static',()=>{
 const running={stage:'executing',runtime_state:'running'};
 assert.equal(taskVisual(running).moving,true);
 for(const p of [null,{...running,runtime_state:'queued'},{...running,runtime_state:'idle'},{...running,freshness:{stale:true}},{...running,reasons:[{code:'execution_paused'}]},{...running,reasons:[{code:'execution_error'}]},{...running,questions:[{answered:false}]},{stage:'waiting_dependencies',runtime_state:'running'},{stage:'awaiting_acceptance',runtime_state:'running'}])assert.equal(taskVisual(p).moving,false);
 assert.equal(taskVisual({stage:'waiting_dependencies'}).tone,'neutral');
 assert.equal(taskVisual({...running,questions:[{answered:false}]}).tone,'attention');
 assert.equal(taskVisual({stage:'unknown'}).tone,'danger');
 assert.equal(taskVisual({stage:'completed'}).tone,'success');
 assert.equal(taskVisual({stage:'native_completed'}).tone,'success');
 assert.equal(taskVisual({stage:'stopping'}).moving,true);
 assert.equal(taskVisual({stage:'finalizing',freshness:{stale:true}}).moving,false);
 assert.match(taskVisual({...running,runtime_state:'queued'}).hint,/排队/);
});

test('delivery summaries distinguish version lookup, author reports and current-version independent evidence',()=>{
 const d={commit:'current',verification_refs:['author says all tests pass'],unverified:['old Python was not exercised']};
 const e={assignment:{id:'attempt'},delivery:d,delivery_id:'delivery',current_acceptance_id:'review',acceptances:[{id:'review',delivery_id:'delivery',decision:'needs_verification',checks:[{commit:'current',source:'author_report',result:'passed'},{commit:'old',source:'independent_execution',result:'passed'},{commit:'current',source:'manual',result:'passed'},{commit:'current',source:'independent_execution',result:'pending'}]}]};
 const p={assignment_id:'attempt',delivery:{id:'delivery',commit:'current',acceptance:'needs_verification',version_verified:true}};
 assert.equal(deliveryOverview(e,p).versionVerified,true);
 assert.equal(deliveryOverview(e,p).independent,'1 项待核验（评审者报告）');
 assert.equal(deliveryOverview(e,p).decision,'需要补充核验');
 assert.equal(deliveryOverview({...e,current_acceptance_id:'missing'},p).independent,'暂无当前版本的独立核验记录');
 assert.equal(deliveryOverview({...e,delivery_id:'new'},p).independent,'暂无当前版本的独立核验记录');
 assert.equal(deliveryOverview(e,{...p,delivery:{...p.delivery,acceptance:'pending'}}).independent,'暂无当前版本的独立核验记录');
 assert.equal(deliveryOverview(e,{...p,assignment_id:'another'}).versionVerified,false);
 assert.equal(deliveryOverview(e,{...p,delivery:{commit:'old',version_verified:true}}).versionVerified,false);
 assert.equal(deliveryOverview({...e,verification:{commit:'current'}},null).versionVerified,true);
 assert.equal(deliveryOverview({...e,delivery:{...d,base:'new-base'},verification:{commit:'current',base:'old-base'}},null).versionVerified,false);
 assert.equal(deliveryOverview(null,p),null);
});

test('delivery limitations use only resolutions for the current delivery and exact original item',()=>{
 const e={assignment:{id:'attempt'},delivery:{commit:'sha',unverified:['missing test','limited scope']},delivery_id:'current',current_acceptance_id:'active',acceptances:[{id:'active',delivery_id:'current',decision:'accepted',resolutions:[{index:0,original:'different item',outcome:'verified'},{index:1,original:'limited scope',outcome:'out_of_scope',reason:'separate phase'}]}]};
 const p={assignment_id:'attempt',delivery:{id:'current',commit:'sha',acceptance:'accepted'}};
 const result=deliveryOverview(e,p);
 assert.equal(result.limitations[0].outcome,undefined);
 assert.equal(result.limitations[1].outcome,'out_of_scope');
 assert.equal(deliveryOverview({...e,delivery_id:'new'},p).limitations[1].outcome,undefined);
});
