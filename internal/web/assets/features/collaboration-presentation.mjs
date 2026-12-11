// Presentation of the server's progress facts. No dispatch or completion rules live here.
import { agentName, compactAgentName } from '../agent-names.mjs';
import { renderAvatar } from '../avatars.mjs';

export const taskKey = ref => JSON.stringify([ref?.provider, ref?.instance, ref?.scope, ref?.native_id]);
export const sameTask = (a,b) => !!a && !!b && taskKey(a) === taskKey(b);
export function taskWorker(p, assignments = [], members = []) {
 if (!['preparing','executing','reworking','supplemental_verification'].includes(p?.stage)) return null;
 const a=assignments.find(a=>a.id===p.assignment_id&&sameTask(a.task,p.task_ref)&&a.phase!=='archived');
 if (!a?.worker?.agent_id || !a.worker.membership_id) return null;
 const member=members.find(m=>m.agent_id===a.worker.agent_id&&m.membership_id===a.worker.membership_id);
 return {name:agentName(member||a.worker),label:compactAgentName(member||a.worker,members),agentID:a.worker.agent_id,member};
}
export function createTaskWorkerLabel(document, worker, {onOpen,id,disabled=false}={}) {
 if (!worker) return null;
 const label=document.createElement(onOpen?'button':'span');label.className='collaboration-task-worker';label.title='执行者：'+worker.name;
 if(id)label.id=id;
 const avatar=document.createElement('span');renderAvatar(document,avatar,{kind:'agent',id:worker.agentID,name:worker.name});avatar.setAttribute('aria-hidden','true');
 const name=document.createElement('span');name.className='collaboration-worker-name';name.textContent=worker.label;label.append(avatar,name);
 if(onOpen){
  label.type='button';label.disabled=disabled||!worker.member;label.setAttribute('aria-label',`查看 ${worker.name} 的执行活动`);
  label.addEventListener('click',event=>{event.stopPropagation();onOpen(worker.member,label);});
 }
 return label;
}
export const stageLabels = {
 merged_awaiting_task_completion:'已合入，待任务收尾',source_completed_awaiting_settlement:'来源已完成，待本地结清',awaiting_review:'待评审',merge_pending:'合并排队，待确认',merged_awaiting_verification:'已合入，待结果核验',
 unknown:'状态待核实',container:'任务范围',waiting_dependencies:'等待依赖',waiting_dependency_verification:'等待依赖版本核验',waiting_dispatch:'等待派发',preparing:'准备中／执行已安排',executing:'执行中',needs_check:'需要核对',awaiting_acceptance:'已交付，待验收',accepted:'技术已接受，等待完成',ready_for_review:'技术已通过，等待提交评审',needs_verification:'待补充核验',changes_requested:'等待发起返工',supplemental_verification:'补充核验中',reworking:'返工中',native_review:'待原生评审',finalizing:'正在完成',stopping:'正在停止',completed:'已完成',native_completed:'原生已完成',stopped:'已停止',not_started:'未启动',
};
export const stageLabel = p => p?.code&&p.stage==='accepted'?'作者版本已通过，待受管合入':p?.code&&p.stage==='preparing'?'准备代码':stageLabels[p?.stage] || '状态待核实';
export const runtimeLabel = p => ({running:'当前回合运行中',queued:'当前回合排队中',idle:'当前回合空闲',retired:'执行者已退役',unknown:'回合状态未知'})[p?.runtime_state] || '尚未取得回合状态';

// Shared visual semantics for rows and graph nodes; the server still owns stages.
export function taskVisual(p) {
 const stage=p?.stage, codes=new Set((p?.reasons||[]).map(r=>r.code));
 const pending=p?.questions?.some(q=>!q.answered)||codes.has('human_answer_pending');
 let tone='neutral',mark='wait';
 if(['completed','native_completed'].includes(stage)){tone='success';mark='check';}
 else if(stage==='unknown'||['needs_check'].includes(stage)||codes.has('execution_error')){tone='danger';mark='alert';}
 else if(['stopping','stopped','not_started'].includes(stage)){mark=stage==='stopped'?'stop':'wait';}
 else if(pending){tone='attention';mark='review';}
 else if(codes.has('execution_paused')||codes.has('dispatch_paused')){mark='pause';}
 else if(['preparing','executing','reworking','supplemental_verification','finalizing'].includes(stage)){tone='active';mark='run';}
 else if(['awaiting_acceptance','accepted','ready_for_review','needs_verification','changes_requested','native_review','awaiting_review','merge_pending','merged_awaiting_verification','merged_awaiting_task_completion','source_completed_awaiting_settlement'].includes(stage)||p?.next?.owner==='operator'){tone='attention';mark='review';}
 const working=['preparing','executing','reworking','supplemental_verification'].includes(stage);
 const moving=!pending&&!codes.has('execution_paused')&&!codes.has('execution_error')&&!p?.freshness?.stale&&
  ((tone==='active'&&working&&p?.runtime_state==='running')||['finalizing','stopping'].includes(stage));
 if(moving)mark='run';
 else if(working&&mark==='run')mark=p?.runtime_state==='queued'?'wait':'pause';
 return {tone,mark,moving,hint:stageLabel(p)+(working?' · '+runtimeLabel(p):'')};
}

export function createStageBadge(document,p,{label=stageLabel(p),visual=taskVisual(p)}={}) {
 const badge=document.createElement('span');badge.className='collaboration-stage';badge.title=visual.hint;
 const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
 for(const [name,value] of Object.entries({viewBox:'0 0 16 16','aria-hidden':'true',focusable:'false',class:'collaboration-state-icon'}))svg.setAttribute(name,value);
 const path=document.createElementNS('http://www.w3.org/2000/svg','path');
 const shapes={check:'m3 8 3 3 7-7',alert:'M8 2 1.5 14h13ZM8 6v3m0 2v.1',wait:'M8 2a6 6 0 1 0 0 12A6 6 0 0 0 8 2Zm0 3v3l2 1',pause:'M5 4v8m6-8v8',stop:'M4 4h8v8H4Z',review:'M3 3h10v8H8l-4 3v-3H3Zm3 3h4m-4 2h3',run:'M14 8a6 6 0 1 1-6-6'};
 path.setAttribute('d',shapes[visual.mark]);svg.append(path);
 svg.dataset.moving=String(visual.moving);const text=document.createElement('span');text.textContent=label;badge.append(svg,text);return badge;
}
export const ownerLabel = value => ({lead:'负责人',worker:'执行者',operator:'操作员',external:'任务来源／外部',none:'无需操作'})[value] || '待核对';
const reasons = {
 task_completion_pending:'代码已合入，任务收尾与本地结清尚待确认',merge_result_verification_failed_or_pending:'结果核验存在失败或待验项，不能完成任务',merge_pending:'原合入请求排队或等待门禁，尚未确认合入',merge_result_verification_pending:'准确合入结果尚待独立核验',managed_merge_unavailable:'受管合入尚不可用，等待来源能力与接通',
 identity_conflict:'同一任务存在多个未归档责任，需要核对身份',task_observation_missing:'任务来源尚未取得',write_outcome_unknown:'原写入结果不确定，仅可核对原意图',finish_prewrite_failed:'完成前检查失败，可重试原完成或发起技术处理',completion_needs_reconciliation:'本地完成与原生状态需要核对',native_state_conflict:'原生状态与本地记录冲突',native_local_mismatch:'原生完成与本地执行记录不一致',native_not_completed:'原生任务尚未完成',no_usable_delivery:'回合已结束，尚无可用交付或明确后续',execution_blocked:'执行受阻',dependency_unresolved:'依赖未解析',dependency_outside_scope:'依赖在当前范围之外',dependency_incomplete:'依赖尚未完成',parallel_capacity:'等待并发名额',ready_unobserved:'尚未取得当前原生就绪观察',execution_error:'当前执行出现错误',execution_paused:'执行已暂停',dispatch_disabled:'尚未启用自动派发',dispatch_paused:'派发已暂停',collaboration_ended:'协作已结束',task_stopped:'本任务已显式停止',lead_tool_missing:'负责人平台工具未配置',lead_tool_disabled:'负责人平台工具已停用',lead_tool_unknown:'负责人工具配置待核对',lead_tool_unsupported:'当前平台能力不可用',lead_tool_account_mismatch:'负责人工具账号或版本不匹配',lead_tool_account_unavailable:'负责人工具账号不可用',task_facts_require_reconciliation:'任务状态待核对',execution_authority_unavailable:'执行权不可用',human_answer_pending:'正式问题等待你答复',source_stale:'来源状态已陈旧',dependency_version_missing:'依赖缺少准确交付版本',dependency_version_unverified:'依赖版本尚未核验',execution_released:'原执行已停止',execution_rejected:'原执行未启动',
};
export const reasonLabel = r => (reasons[r.code] || '状态需要核对') + (r.task_ref ? ` · #${r.task_ref.native_id}` : '');
const actions={finish:'通过原完成入口收尾任务',retry_original_finish:'继续原完成事务与结清',await_transition:'等待原责任转换确认',await_managed_merge:'等待受管合入能力接通',verify_merge_result:'独立核验准确合入结果',inspect_conflicting_assignments:'核对冲突执行',refresh_source:'等待来源更新',reconcile:'核对原执行权与写入结果',await_settlement:'等待原执行结清',await_completion:'等待原完成事务',retry_finish_or_request_changes:'重试原完成或发起技术处理',inspect_native_task:'核对原生任务',inspect_execution:'查看执行记录',review:'等待原生评审',revise_delivery:'处理技术请求并修订交付',verify_delivery:'核验准确交付版本',finish_delivery:'通过原完成接口完成任务',submit_review:'提交原生评审',request_changes:'发起技术返工',prepare_execution:'准备执行',await_execution:'等待已安排执行',continue_execution:'继续执行',inspect_progress:'核对业务进展',resolve_dependency:'核对依赖身份',await_dependencies:'等待直接依赖完成',await_dispatch:'等待原调度派发',verify_dependency_version:'核验依赖准确版本',await_ready_observation:'等待原生就绪观察',inspect_dispatch:'核对派发原因',configure_lead_tool:'配置负责人本次平台工具',continue_collaboration:'继续协作',continue_dispatch:'继续派发',enable_dispatch:'启用派发',continue_task:'继续本任务',none:'等待已有流程更新'};
const sameRepository = (a,b) => !!a && !!b && a.provider===b.provider && a.instance===b.instance && a.scope===b.scope;
export const taskRefLabel = (ref,relative) => sameRepository(ref,relative) ? `#${ref.native_id}` : [ref?.provider!==relative?.provider?ref?.provider:'',ref?.instance!==relative?.instance?ref?.instance:'',ref?.scope,`#${ref?.native_id||'未知'}`].filter(Boolean).join(' · ');
export const nextLabel = p => {
 const target=p?.next?.task_ref,other=target?.native_id && p?.task_ref && !sameTask(target,p.task_ref);
 const subject=other?`下一步（前置任务 ${taskRefLabel(target,p.task_ref)}）`:'下一步';
 return `${subject}：${ownerLabel(p?.next?.owner)} · ${actions[p?.next?.action] || '核对当前状态'}`;
};
export function taskListSummary(p) {
 const reasons=(p?.reasons||[]).filter(r=>r.code!=='source_stale'),dependencies=new Map();
 for(const r of reasons)if(r.code==='dependency_incomplete'&&r.task_ref)dependencies.set(taskKey(r.task_ref),r.task_ref);
 const parts=[];
 if(p?.stage==='waiting_dependencies'&&dependencies.size)parts.push(`等待 ${[...dependencies.values()].map(ref=>taskRefLabel(ref,p.task_ref)).join('、')} 完成`);
 for(const r of reasons){
  if(r.code==='dependency_incomplete'&&r.task_ref&&p?.stage==='waiting_dependencies'&&dependencies.size)continue;
  if(r.code==='execution_blocked'&&reasons.some(other=>['execution_error','task_facts_require_reconciliation'].includes(other.code)&&taskKey(other.task_ref)===taskKey(r.task_ref)))continue;
  const label=r.code==='human_answer_pending'?'等待你答复':reasonLabel(r);if(!parts.includes(label))parts.push(label);
 }
 // Rows and graph nodes explain the current state; steps and evidence live in detail.
 return parts.slice(0,2).join('；')||(p?.next?.owner==='operator'?'需要你处理':'');
}
export const acceptanceLabel = decision => ({accepted:'技术接受',ready_for_review:'可提交原生评审',needs_verification:'需要补充核验',changes_requested:'需要返工'})[decision] || decision || '暂无结论';
// Summaries use the saved current delivery and its active acceptance only.
// A version lookup or an author's command report is not an independent test.
export function deliveryOverview(e,p) {
 const d=e?.delivery;if(!d)return null;
 const current=!!e.assignment?.id&&p?.assignment_id===e.assignment.id&&p?.delivery?.id===e.delivery_id&&p.delivery.commit===d.commit;
 const record=current&&e.current_acceptance_id&&e.delivery_id?(e.acceptances||[]).find(r=>r.id===e.current_acceptance_id&&r.delivery_id===e.delivery_id&&r.decision===p.delivery.acceptance):undefined;
 const versionVerified=!!d.commit&&(e.verification?.commit===d.commit&&e.verification.base===d.base||current&&p.delivery.version_verified===true);
 const checks=(record?.checks||[]).filter(c=>c.source==='independent_execution'&&c.commit===d.commit);
 const counts={passed:0,failed:0,pending:0};for(const c of checks)counts[c.result in counts?c.result:'pending']++;
 const independent=checks.length?Object.entries(counts).filter(([,n])=>n).map(([result,n])=>`${n} 项${{passed:'通过',failed:'失败',pending:'待核验'}[result]}`).join(' · ')+'（评审者报告）':'暂无当前版本的独立核验记录';
 const limitations=(d.unverified||[]).map((text,index)=>{
  const resolution=record?.resolutions?.find(r=>r.index===index&&r.original===text);
  return {text,outcome:resolution?.outcome,reason:resolution?.reason};
 });
 return {record,versionVerified,independent,limitations,decision:record?acceptanceLabel(record.decision):e.accepted_by?'已记录技术接收，暂无当前验收记录':'暂无技术验收结论'};
}
export function matchesFilter(p,filter) {
 if(filter==='all')return true;
 if(filter==='executing')return ['executing','preparing','reworking','supplemental_verification'].includes(p?.stage);
 if(filter==='acceptance')return ['awaiting_acceptance','accepted','needs_verification','changes_requested','ready_for_review','awaiting_review','merge_pending','merged_awaiting_verification','merged_awaiting_task_completion','source_completed_awaiting_settlement'].includes(p?.stage);
 if(filter==='dependencies')return ['waiting_dependencies','waiting_dependency_verification'].includes(p?.stage);
 const pending=p?.questions?.some(q=>!q.answered);
 if(filter==='questions')return !!pending;
 const attention=p?.next?.owner==='operator' || p?.reasons?.some(r=>r.impact==='needs_attention'||r.impact==='blocks_acceptance') || p?.stage==='unknown';
 return filter==='attention' ? !!(pending||attention) : !!attention;
}
export function summaryLabel(progress) {
 if(!progress)return '任务状态待同步';
 const counts=progress.counts||{};
 return [`已完成 ${counts.completed||0}/${progress.total}`,...Object.entries(counts).filter(([stage,n])=>n&&stage!=='completed').map(([stage,n])=>`${stageLabels[stage]||'状态待核实'} ${n}`),...(!progress.freshness.complete||progress.unclassified?['范围待同步']:[])].join(' · ');
}

// Translate bounded server classifications, preserving unfamiliar blockers.
export const codeBlockerLabel = code => ({
 target_protection_unsupported:'尚缺合入目标的原子保护',
 safe_task_completion_unsupported:'尚缺合入后的安全任务收尾',
 managed_code_workflow_unavailable:'完整代码评审与合入流程尚未接通',
})[code] || code;
const sourceLabel = b => [b?.provider,b?.instance,b?.repository_id||b?.scope].filter(Boolean).join(' · ');
export function codePolicySummary(policy,finalAuthorization) {
 if(!policy)return [];
 const b=policy.bindings;
 return [`任务：${sourceLabel(b?.task_binding)}`,`代码：${sourceLabel(b?.repository_binding?.repository)}`,`评审：${sourceLabel(b?.review_binding)}`,
  `任务合入：${policy.epic?.name} · 最终目标：${policy.target?.name}`,
  `强制版本化评审与独立核验 · 保留来源历史`,
 ...(b?.review_binding?.provider==='scion'?['评审期间保留原责任，服务须持续续租；编码关闭。关闭缺少成功证据时等待人工核对，不重放或解锁依赖。']:[]),
  `Epic 合入：${policy.authorization?.merge_epic?'已授权':'等待用户授权'} · 最终目标：${finalAuthorization?'已保存后续人类授权':policy.authorization?.merge_final?'已授权':'等待用户授权'} · 不含部署`];
}
export function codeReceiptRows(code) {
 if(!code)return [];
 const rows=[],prep=code.preparation;
 if(prep)rows.push(['代码准备',`${prep.state==='prepared'?'已准备':prep.state} · ${prep.branch?.name} · 基线 ${prep.base?.id}`]);
 for(const v of code.publications||[])rows.push(['发布回执',`${v.request_id} · ${{published:'已发布',pending:'待确认',unknown:'结果未知',not_applied:'未写入'}[v.state]||v.state} · ${v.receipt?.head?.version?.id||v.expected_head?.id}`]);
 for(const v of code.reviews||[]){const s=v.snapshot;rows.push(['Review 回执',`${v.request_id} · ${{saved:'已保存',pending:'待确认',unknown:'结果未知',not_applied:'未写入'}[v.state]||v.state}${s?` · ${sourceLabel(s.review)} · #${s.review.native_id}\n作者 ${s.head.id}\n目标 ${s.target.branch.name} · 输入 ${s.target.version.id}\n评审版本 ${s.token}`:''}`]);}
 if(code.observation)rows.push(['最近评审观察',`${code.observation.merge_allowed?'来源允许合入':'来源尚未放行合入'}${code.observation.block_reason?' · '+code.observation.block_reason:''} · 不替代授权与受管门禁`]);
 for(const v of code.merges||[]){const r=v.receipt;rows.push(['合入回执',`${v.request_id} · ${{merged:'已合入',pending:'排队或等待门禁',unknown:'结果未知',not_applied:'未写入',rejected:'已拒绝'}[v.state]||v.state}${r?`\n作者 ${r.author_head?.id||'尚未取得'}\n实际目标输入 ${r.target_before?.id||'尚未取得'}\n结果 ${r.result?.id||'尚未取得'}`:''}`]);}
 if(code.completion)rows.push(['任务收尾回执',`${code.completion.request_id} · ${code.completion.source_completed?'已确认来源完成':({planned:'已保存意图',pending:'结果待确认；缺少持久成功证据时等待人工核对，保留原请求，不重放或解锁依赖',not_applied:'未写入'})[code.completion.state]||code.completion.state} · 原合入 ${code.completion.merge_request_id}`]);
 if(code.final_authorization)rows.push(['最终目标授权',`${code.final_authorization.target.name} · ${code.final_authorization.by} · 原人类消息 #${code.final_authorization.source_seq}`]);
 rows.push(['作者执行结清',code.local_settled?'已物理结清':'尚未确认物理结清']);
 rows.push(['核验与完成','作者版本结论、合入结果核验、任务来源完成分别确认；负责人报告不等于后端自动测试证明。']);
 return rows;
}
