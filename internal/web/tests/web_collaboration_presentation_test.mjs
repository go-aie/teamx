import {test} from 'node:test';
import assert from 'node:assert/strict';
import {sameTask,taskKey,withWorkerWait,stageLabel,matchesFilter,summaryLabel,nextLabel,reasonLabel,taskListSummary,taskVisual,taskWorker,deliveryOverview,codeBlockerLabel,codePolicySummary,codeReceiptRows} from '../assets/features/collaboration-presentation.mjs';

test('room worker availability only explains unassigned work awaiting dispatch',()=>{
 const view={worker_wait:'Worker 设备离线，等待重新连接'};
 const p={stage:'not_started',reasons:[{code:'ready_unobserved'}],next:{action:'await_ready_observation'}};
 const paused={...p,reasons:[...p.reasons,{code:'dispatch_paused'}],next:{action:'continue_dispatch'}};
 assert.equal(withWorkerWait(paused,view),paused);
 const assigned={...p,assignment_id:'existing'};
 assert.equal(withWorkerWait(assigned,view),assigned);
 const capacity={stage:'waiting_dispatch',reasons:[{code:'parallel_capacity'}],next:{action:'await_dispatch'}};
 assert.equal(taskListSummary(withWorkerWait(capacity,view)),view.worker_wait);
 assert.equal(taskListSummary(withWorkerWait(capacity,{})),'等待空闲 Worker');
});

test('a rejected automatic merge asks for handling instead of claiming another automatic merge',()=>{
 const p={code:{merge_mode:'auto'},stage:'awaiting_review',next:{owner:'lead',action:'request_changes'},reasons:[{code:'code_merge_rejected'}]};
 assert.equal(stageLabel(p),'合入被拒绝，待处理');
 assert.equal(reasonLabel(p.reasons[0]),'原合入请求已被拒绝，请核对平台回执');
});

test('merge diagnostics distinguish authority, confirmed conflict and a failed prewrite check',()=>{
 const p={code:{merge_mode:'auto'},stage:'awaiting_review',next:{owner:'operator',action:'reconcile'}};
 for(const [code,label] of [['merge_permission_denied','合入权限待核对'],['merge_check_failed','合入检查待核对'],['code_merge_rejected','合入被拒绝，待核对']]){
  assert.equal(stageLabel({...p,reasons:[{code}]}),label);
  assert.doesNotMatch(reasonLabel({code}),/返工/);
 }
 assert.equal(stageLabel({...p,next:{owner:'lead',action:'request_changes'},reasons:[{code:'merge_conflict'}]}),'合入冲突待处理');
});

test('merge retry and read-only observation remain service owned',()=>{
 const p={code:{merge_mode:'auto',merge_check:{attempts:2,failure:{stage:'merge_authority_read',reason:'timeout'},retry_at:'2026-12-12T12:00:00Z'}},stage:'awaiting_review',next:{owner:'service',action:'automatic_merge'},reasons:[{code:'merge_check_timeout'}]};
 assert.equal(stageLabel(p),'合入检查超时，将自动重试');
 assert.equal(matchesFilter(p,'mine',{}),false);
 assert.match(codeReceiptRows(p.code).flat().join(' '),/第2 次.*merge_authority_read.*下次检查/);
 assert.equal(stageLabel({...p,stage:'merge_pending',next:{owner:'service',action:'reconcile'}}),'正在核对原合入结果');
});

test('task summary distinguishes snapshot format rejection and validation',()=>{
 const summary=code=>taskListSummary({stage:'needs_check',reasons:[{code}]});
 assert.match(summary('worker_snapshot_invalid'),/快照校验失败/);
 assert.match(summary('worker_snapshot_format'),/不接受.*快照格式/);
});

test('scope failures explain task state without claiming authority was lost',()=>{
 const p={stage:'unknown',reasons:[{code:'execution_blocked'},{code:'task_facts_require_reconciliation'}]};
 assert.equal(taskListSummary(p),'任务状态待核对');
 assert.equal(reasonLabel({code:'execution_authority_unavailable'}),'执行权不可用');
});

test('heartbeat uncertainty is distinct from an unknown business write',()=>{
 const p={stage:'unknown',next:{owner:'operator',action:'reconcile'},reasons:['authority_renewal_unconfirmed','execution_error','execution_authority_unavailable'].map(code=>({code}))};
 assert.equal(taskListSummary(p),'执行权续约未确认');
 assert.equal(stageLabel(p),'执行权续约待核对');
});

test('confirmed handoff with unavailable authority does not advertise normal review or an uncertain write',()=>{
 const p={code:{merge_mode:'auto'},stage:'needs_check',next:{owner:'operator',action:'reconcile'},reasons:[{code:'execution_authority_unavailable'}]};
 assert.equal(stageLabel(p),'执行权待恢复');
 const merged={...p,reasons:[{code:'post_merge_verification_failed'}]};
 assert.equal(stageLabel(merged),'合入后核验待恢复');
 assert.match(taskListSummary(merged),/平台曾确认关单/);
 for(const [code,button] of [['completion_preflight_failed','核对收尾条件'],['completion_inspection_failed','核对关单回执'],['post_merge_verification_failed','核对合入结果'],['local_cleanup_failed','核对本地结清']]){
  const task={...p,reasons:[{code}]};
  assert.ok(nextLabel(task).endsWith(button));
  assert.doesNotMatch(stageLabel(task),/执行权/);
  assert.doesNotMatch(taskListSummary(task),/状态需要核对/);
 }
 assert.equal(stageLabel({...p,stage:'unknown',reasons:[...p.reasons,{code:'write_outcome_unknown'}]}),'状态待核实');
});

test('worker labels require the current assignment, full task identity and exact membership',()=>{
 const task={provider:'scion',instance:'https://example.invalid',scope:'repo',native_id:'3'},worker={agent_id:'worker-db52f094'+'0'.repeat(24),membership_id:'original'};
 const a={id:'current',task,worker,phase:'prepared'},p={task_ref:task,stage:'executing',assignment_id:a.id};
 const replacement={...worker,membership_id:'replacement',agent_name:'后来成员'};
 assert.deepEqual(taskWorker(p,[a],[replacement]),{name:worker.agent_id,label:'worker-db52f094',agentID:worker.agent_id,member:undefined});
 for(const assignment of [{...a,id:'old'},{...a,phase:'archived'},{...a,task:{...task,scope:'other'}}])assert.equal(taskWorker(p,[assignment]),null);
 for(const stage of ['waiting_dependencies','completed','native_completed','stopped'])assert.equal(taskWorker({...p,stage},[a]),null);
});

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
 const incoming=[taskKey(ref('8')),taskKey(ref('9'))];
 assert.equal(taskListSummary(p,incoming),'');
 assert.equal(taskListSummary(p,incoming.slice(0,1)),'等待 #9 完成');
 assert.equal(taskListSummary({...p,reasons:[{code:'dependency_incomplete'}]},incoming),'');
 assert.equal(taskListSummary({...p,reasons:[...p.reasons,{code:'dependency_version_unverified'}]},incoming),'依赖版本尚未核验');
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
 const paused={...p,reasons:[{code:'execution_paused'}],next:{owner:'operator',action:'continue_execution'}};
 assert.equal(matchesFilter(paused,'acceptance'),false);
 assert.equal(matchesFilter(paused,'attention'),true);
 assert.equal(matchesFilter({...paused,stage:'executing'},'executing'),false);
 const resumed={...paused,stage:'executing',reasons:[],next:{owner:'worker',action:'continue_execution'}};
 assert.equal(matchesFilter(resumed,'executing'),true);
 assert.equal(stageLabel(resumed),'执行中');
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

test('cancelled tasks have their own summary and filter without claiming completion',()=>{
 const p={stage:'cancelled',native:{state:'not_planned'},next:{owner:'none',action:'none'},reasons:[]};
 assert.equal(stageLabel(p),'已取消');assert.equal(taskVisual(p).tone,'neutral');assert.equal(taskVisual(p).mark,'stop');
 assert.equal(matchesFilter(p,'active'),false);assert.equal(matchesFilter(p,'cancelled'),true);assert.equal(matchesFilter(p,'all'),true);
 assert.equal(matchesFilter(p,'attention'),false);assert.equal(matchesFilter({...p,stage:'unknown'},'active'),true);
 const progress={total:9,cancelled:10,counts:{unknown:1,waiting_dependencies:8},freshness:{complete:true}};
 assert.equal(summaryLabel(progress),'已完成 0/9 · 状态待核实 1 · 等待依赖 8 · 已取消 10');
 assert.equal(summaryLabel({...progress,tasks:[{...p,code:{merge_mode:'auto'}}]}),'已完成 0/9 · 已取消 10');
 const rows=codeReceiptRows({transitions:[{request_id:'original',action:'enter_review',state:'applied',failure:{stage:'execution_authority',reason:'ownership_lost'}}]});
 assert.match(rows.find(r=>r[0]==='交接回执')[1],/original.*已确认.*ownership_lost/);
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


test('code stages and next owners do not turn queues or author approval into completion',()=>{
 for(const stage of ['awaiting_review','merge_pending','merged_awaiting_verification','merged_awaiting_task_completion','source_completed_awaiting_settlement']){
  const p={stage,runtime_state:'idle',next:{owner:stage==='merge_pending'?'operator':'lead'}};
  assert.notEqual(stageLabel(p),'状态待核实');assert.equal(taskVisual(p).tone,'attention');
  assert.equal(taskVisual(p).moving,false);assert.equal(matchesFilter(p,'acceptance'),true);
 }
 assert.match(stageLabel({stage:'accepted',code:{}}),/作者版本.*待受管合入/);
 assert.equal(stageLabel({stage:'accepted'}),'技术已接受，等待完成');
 assert.match(nextLabel({next:{owner:'lead',action:'verify_merge_result'}}),/负责人.*准确合入结果/);
 assert.match(nextLabel({next:{owner:'external',action:'await_managed_merge'}}),/来源.*接通/);
 assert.match(reasonLabel({code:'merge_pending'}),/尚未确认合入/);
 assert.match(nextLabel({next:{owner:'lead',action:'merge'}}),/负责人.*受管合入/);
 assert.match(nextLabel({next:{owner:'external',action:'await_native_checks'}}),/平台检查/);
 assert.match(nextLabel({next:{owner:'external',action:'await_native_approval'}}),/有权平台账号批准/);
 assert.match(nextLabel({next:{owner:'operator',action:'authorize_final_merge'}}),/原用户.*最终目标/);
 assert.match(reasonLabel({code:'native_gate_unknown'}),/事实不足.*只读观察/);
 assert.match(reasonLabel({code:'native_approval_required'}),/批准者以平台事实为准/);
 assert.match(reasonLabel({code:'managed_merge_unavailable'}),/缺少.*目标保护/);
 assert.equal(codeBlockerLabel('future_blocker'),'future_blocker');
 assert.match(codeBlockerLabel('target_protection_unsupported'),/原子保护/);
 assert.match(codeBlockerLabel('safe_task_completion_unsupported'),/安全任务收尾/);
});

test('code receipt presentation keeps independent sources, full versions and result evidence separate',()=>{
 const repo={provider:'git',instance:'local',repository_id:'code/repo'};
 const snapshot={review:{provider:'review',instance:'remote',scope:'reviews',native_id:'opaque'},head:{id:'author-full-version'},target:{branch:{name:'epic'},version:{id:'observed-tip'}},token:'opaque-token'};
 const policy={bindings:{task_binding:{provider:'tasks',instance:'task-host',scope:'task/scope'},repository_binding:{repository:repo},review_binding:snapshot.review},epic:{name:'epic'},target:{name:'main'},authorization:{merge_epic:true}};
 const summary=codePolicySummary(policy).join('\n');
 for(const value of ['tasks','task/scope','code/repo','reviews','epic','main','等待用户授权','不含部署'])assert.ok(summary.includes(value),value);
 assert.match(codePolicySummary(policy,{id:'later-human-grant'}).join(' '),/已保存后续人类授权/);
 assert.deepEqual(codePolicySummary(null),[]);assert.deepEqual(codeReceiptRows(null),[]);
 const code={preparation:{state:'prepared',branch:{name:'task/one'},base:{id:'initial'}},reviews:[{request_id:'create-original',state:'saved',snapshot}],merges:[{request_id:'merge-original',state:'merged',receipt:{author_head:snapshot.head,target_before:{id:'actual-input'},result:{id:'actual-result'}}}],completion:{request_id:'finish-original',state:'applied',source_completed:true,merge_request_id:'merge-original'},final_authorization:{target:{name:'main'},by:'human',source_seq:31},local_settled:false};
 const text=codeReceiptRows(code).map(row=>row.join(': ')).join('\n');
 for(const value of ['initial','author-full-version','opaque-token','observed-tip','actual-input','actual-result','尚未确认物理结清','不等于后端自动测试','finish-original','已确认来源完成','原人类消息 #31'])assert.ok(text.includes(value),value);
 assert.match(text,/作者版本结论、合入结果核验、任务来源完成分别确认/);
 assert.match(codeReceiptRows({merges:[{request_id:'original',state:'pending'}]}).flat().join(' '),/等待核对原请求/);
});

test('retained Scion review and uncertain close explain maintenance and operator ownership',()=>{
 const policy={bindings:{task_binding:{provider:'scion'},review_binding:{provider:'scion'}},authorization:{}};
 const local=codePolicySummary({...policy,bindings:{...policy.bindings,task_binding:{provider:'builtin'}}}).join(' ');
 assert.match(local,/任务由 TeamX 管理/);
 assert.doesNotMatch(local,/续租/);
 assert.match(codePolicySummary(policy).join(' '),/服务须持续续租；编码关闭/);
 const pending=codeReceiptRows({completion:{request_id:'original-close',state:'pending',source_completed:false,merge_request_id:'original-merge'}}).flat().join(' ');
 assert.match(pending,/人工核对/);assert.match(pending,/不重放或解锁依赖/);
 assert.doesNotMatch(pending,/已确认来源完成/);
 const acknowledged=codeReceiptRows({completion:{request_id:'original-close',state:'acknowledged',source_completed:false,merge_request_id:'original-merge'}}).flat().join(' ');
 assert.match(acknowledged,/已收到关闭回执，等待核对来源/);
 assert.doesNotMatch(acknowledged,/人工核对|已确认来源完成/);
});

test('automatic handoff read failures do not imply a lost grant',()=>{
 const p={code:{merge_mode:'auto'},stage:'finalizing',next:{action:'reconcile'},reasons:[{code:'handoff_check_failed'}]};
 assert.equal(stageLabel(p),'自动交接待核对');
 assert.equal(reasonLabel(p.reasons[0]),'自动交接检查多次失败，尚未执行交接写入');
});

test('publication and rework recovery await service confirmation',()=>{
 for(const [stage,action,title] of [['checking_publication','inspect_publication','正在核对原发布结果'],['rework_pending','deliver_rework','返工请求待送达']]){
  const p={stage,code:{},next:{owner:'service',action},runtime_state:'running'};
  assert.equal(stageLabel(p),title);
  assert.equal(matchesFilter(p,'mine',{}),false);
  assert.equal(taskVisual(p).moving,false);
  assert.match(nextLabel(p),/服务/);
 }
});

test('live review creation stays with the service',()=>{
 const p={stage:'submitting_delivery',next:{owner:'service',action:'await_review_create'}};
 assert.equal(stageLabel(p),'正在提交交付');
 assert.match(nextLabel(p),/等待创建 Review 的结果/);
 assert.equal(matchesFilter(p,'mine',{}),false);
});

test('settled code task waits for a fresh task observation',()=>{
 const p={code:{},stage:'finalizing',next:{owner:'external',action:'refresh_source'}};
 assert.equal(stageLabel(p),'已结清，等待任务状态刷新');
 assert.equal(matchesFilter(p,'mine',{}),false);
 assert.equal(stageLabel({...p,stage:'awaiting_review'}),'评审事实待更新');
});

test('delivery authority inspection stays with the service',()=>{
 const p={stage:'checking_authority',next:{owner:'service',action:'inspect_authority'}};
 assert.equal(stageLabel(p),'正在核对原执行权');
 assert.match(nextLabel(p),/核对原执行权和任务范围/);
 assert.equal(matchesFilter(p,'mine',{}),false);
 assert.equal(matchesFilter(p,'executing',{}),true);
});

test('delivery conflict keeps the original inspection and confirmed writes visible',()=>{
 const p={stage:'needs_check',code:{},next:{owner:'operator',action:'reconcile',operation_id:'delivery'},reasons:[{code:'delivery_workspace'}]};
 assert.equal(stageLabel(p),'交付工作区待核对');
 assert.match(nextLabel(p),/核对原交付/);
 assert.match(reasonLabel(p.reasons[0]),/恢复原提交和干净工作区/);
});

test('platform denial requires account recovery before reconciliation',()=>{
 const p={stage:'needs_check',code:{},next:{owner:'operator',action:'reconcile'},reasons:[{code:'platform_access_denied'}]};
 assert.equal(stageLabel(p),'平台身份或权限待核对');
 assert.match(nextLabel(p),/核对执行权/);
 assert.match(reasonLabel(p.reasons[0]),/恢复原账号和所需权限/);
});

import {createTaskViewPreference} from '../assets/features/task-panel.mjs';

test('task view migrates the first entry’s valid preference and shares only the mode per account',()=>{
 const state={installationID:'one',operator:'alice'};
 const key=name=>JSON.stringify([name,state.installationID,state.operator]);
 const dialog=key('teamx.task-sets.view'),room=key('teamx.collaboration.task-view');
 for(const fromRoom of [false,true]){
  const values=new Map([[dialog,'topology'],[room,'"tasks"']]);
  const storage={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v)};
  const preference=createTaskViewPreference(storage,state);
  const expected=fromRoom?'tasks':'topology';
  assert.equal(preference.get(fromRoom),expected);
  assert.equal(createTaskViewPreference(storage,state).get(!fromRoom),expected);
  preference.set('topology');
  assert.equal(createTaskViewPreference(storage,state).get(true),'topology');
  state.operator='bob';assert.equal(preference.get(true),'tasks');
  state.operator='alice';state.installationID='two';assert.equal(preference.get(false),'tasks');
  state.installationID='one';assert.equal(preference.get(false),'topology');
 }
 const blocked=createTaskViewPreference({getItem:k=>k===room?'malformed':'topology',setItem(){throw Error();}},state);
 assert.equal(blocked.get(true),'topology');
 blocked.set('tasks');assert.equal(blocked.get(false),'tasks');
});
