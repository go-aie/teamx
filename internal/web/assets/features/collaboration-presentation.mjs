// Presentation of the server's progress facts. No dispatch or completion rules live here.
import { agentName, compactAgentName } from '../agent-names.mjs';
import { renderAvatar } from '../avatars.mjs';
import {createListIcon,createTopologyIcon,createStateIcon,updateStateIcon} from '../icons.mjs';

export const taskKey = ref => JSON.stringify([ref?.provider, ref?.instance, ref?.scope, ref?.native_id]);
export const isIntegrationStep = ref => ref?.provider==='builtin' && ref.native_id==='/integration';
export const taskNumber = ref => isIntegrationStep(ref)?'最终集成':`#${ref.native_id}`;
export const taskHeading = (ref,title) => isIntegrationStep(ref)?(title||'最终集成与验证'):`#${ref.native_id}\u00a0${title||`任务 #${ref.native_id}`}`;
export const sameTask = (a,b) => !!a && !!b && taskKey(a) === taskKey(b);
export function taskWorker(p, assignments = [], members = []) {
 if (!['preparing','executing','submitting_delivery','reworking','supplemental_verification'].includes(p?.stage)) return null;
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
 checking_authority:'正在核对原执行权',checking_publication:'正在核对原发布结果',rework_pending:'返工请求待送达',submitting_delivery:'正在提交交付',awaiting_automatic_handoff:'等待自动交接',merged_awaiting_task_completion:'已合入，待任务收尾',source_completed_awaiting_settlement:'来源已完成，待本地结清',awaiting_review:'待评审',merge_pending:'合并排队，待确认',merged_awaiting_verification:'已合入，待结果核验',
 unknown:'状态待核实',cancelled:'已取消',container:'任务范围',waiting_dependencies:'等待依赖',waiting_dependency_verification:'等待依赖版本核验',waiting_dispatch:'等待派发',preparing:'准备中／执行已安排',executing:'执行中',needs_check:'需要核对',awaiting_acceptance:'已交付，待验收',accepted:'技术已接受，等待完成',ready_for_review:'技术已通过，等待提交评审',needs_verification:'待补充核验',changes_requested:'等待发起返工',supplemental_verification:'补充核验中',reworking:'返工中',native_review:'待原生评审',finalizing:'正在完成',stopping:'正在停止',completed:'已完成',native_completed:'原生已完成',stopped:'已停止',not_started:'未启动',
};
// The room-wide blocker only describes new work. Keep the original task
// stage, reasons and next action intact for controls and detailed evidence.
export function withWorkerWait(p,view) {
 if(!view?.worker_wait||p?.assignment_id)return p;
 const waiting=p?.stage==='waiting_dispatch'&&p.next?.action==='await_dispatch';
 const checking=p?.stage==='not_started'&&p.next?.action==='await_ready_observation'&&p.reasons?.some(r=>r.code==='ready_unobserved');
 return waiting||checking?{...p,workerWait:view.worker_wait}:p;
}
const awaitingContinue=p=>p?.next?.owner==='operator'&&p.next.action==='continue_execution';
const deliveryCheck=(stage,step)=>({
 stage,button:'核对原交付',message:step,
 description:`发布和 Review 回执已保存。${step}。核对后继续原任务，无需重新发布或写入 Review。`
});
const recoveryChecks={
 platform_access_denied:{stage:'平台身份或权限待核对',button:'核对执行权',message:'请先恢复原账号和所需权限',description:'平台身份或权限校验未通过。请先恢复原账号和所需权限，再核对执行权。已有记录已保留，请勿重复写入。'},
 delivery_workspace:deliveryCheck('交付工作区待核对','请保留本地改动，确认并恢复原提交和干净工作区'),
 delivery_candidate:deliveryCheck('交付版本待核对','请核对原发布分支、Review 和目标版本'),
 delivery_scope:deliveryCheck('任务范围待核对','请核对原任务范围和状态'),
 delivery_dependencies:deliveryCheck('交付依赖待核对','请核对原任务依赖及其版本'),
 delivery_authority:deliveryCheck('交付权限待核对','请核对原执行权和平台权限'),
 delivery_read_failed:deliveryCheck('交付检查待恢复','请确认原交付所需的读取服务已恢复'),
 completion_preflight_failed:{stage:'关单前检查待核对',button:'核对收尾条件',message:'代码已合入，关单前检查失败，尚未发出关单请求'},
 completion_inspection_failed:{stage:'关单回执待核对',button:'核对关单回执',message:'已收到关单确认，仍需核对原关单回执'},
 post_merge_verification_failed:{stage:'合入后核验待恢复',button:'核对合入结果',message:'平台曾确认关单，仍需核对关闭状态和合入结果'},
 local_cleanup_failed:{stage:'本地结清待核对',button:'核对本地结清',message:'平台已确认关单，原 Worker 尚未结清，仍保留占用'}
};
export function recoveryCheck(p) {
 if(p?.next?.action!=='reconcile'||p.next.owner!=='operator')return;
 const reason=p.reasons?.find(r=>Object.hasOwn(recoveryChecks,r.code));
 if(!reason)return;
 const check=recoveryChecks[reason.code];
 return check.description?check:{...check,description:check.message+'。核对不会重复合入或关单。'};
}
export const stageLabel = p => {
 if(awaitingContinue(p))return '已暂停，待继续';
 if(p?.workerWait)return stageLabels.waiting_dispatch;
 if(p?.next?.action==='reconcile'&&p.reasons?.some(r=>r.code==='authority_renewal_unconfirmed'))return '执行权续约待核对';
 if(p?.code) {
  const reasons=new Set((p.reasons||[]).map(r=>r.code));
  if(reasons.has('execution_authority_ended'))return '原执行权已结束';
  if(reasons.has('execution_authority_lost'))return '已失去执行权';
  if(p.next?.action==='automatic_merge'&&reasons.has('merge_check_timeout'))return '合入检查超时，将自动重试';
  if(p.next?.action==='automatic_merge'&&reasons.has('merge_check_retry'))return '合入检查暂不可用，将自动重试';
  if(p.next?.owner==='service'&&p.next?.action==='reconcile')return '正在核对原合入结果';
  if(p.next?.action==='reconcile'&&reasons.has('merge_check_failed'))return '合入检查待核对';
  if(p.next?.action==='reconcile'&&reasons.has('code_merge_rejected'))return '合入被拒绝，待核对';
  if(p.next?.action==='reconcile'&&reasons.has('merge_permission_denied'))return '合入权限待核对';
  if(p.next?.action==='reconcile'&&reasons.has('merge_ownership_lost'))return '合入执行权待核对';
  if(p.next?.action==='reconcile'&&reasons.has('merge_candidate_changed'))return '合入版本待核对';
  if(p.next?.action==='request_changes'&&reasons.has('merge_conflict'))return '合入冲突待处理';
  if(p.next?.action==='reconcile'&&reasons.has('handoff_check_failed'))return '自动交接待核对';
  const check=recoveryCheck(p);if(check)return check.stage;
  if(p.next?.action==='reconcile'&&reasons.has('execution_authority_unavailable')&&!reasons.has('write_outcome_unknown'))return '执行权待恢复';
  if(p.stage==='completed'&&p.delivery?.acceptance==='automatic_completed')return '按策略完成';
  if(!['completed','stopped','stopping','unknown'].includes(p.stage)) {
   const action=p.next?.action,codes=new Set((p.reasons||[]).map(r=>r.code));
   if(action==='request_changes'&&codes.has('native_checks_failed'))return '平台检查失败，待返工';
   if(action==='request_changes'&&codes.has('code_merge_rejected'))return '合入被拒绝，待处理';
   if(action==='request_changes'&&codes.has('automatic_basis_invalid'))return '作者自测或交付依据待补齐';
   if(action==='prepare_review')return 'Review 草稿待处理';
   if(action==='refresh_source'&&p.stage==='finalizing')return '已结清，等待任务状态刷新';
   if(action==='refresh_source')return codes.has('native_gate_unknown')?'平台门禁待核对':'评审事实待更新';
   const label={await_native_checks:'等待平台检查',await_native_approval:'等待平台批准',authorize_final_merge:'等待原用户授权最终合入',automatic_submit:'正在自动交接',automatic_merge:'等待自动合入',automatic_finish:'正在核对合入结果与收尾',verify_delivery:'等待 lead 评审'}[action];
   if(label)return label;
  }
  if(p.stage==='accepted')return '作者版本已通过，待受管合入';
  if(p.stage==='preparing')return '准备代码';
 }
 return stageLabels[p?.stage] || '状态待核实';
};
export const runtimeLabel = p => ({running:'当前回合运行中',queued:'当前回合排队中',idle:'当前回合空闲',retired:'执行者已退役',unknown:'回合状态未知'})[p?.runtime_state] || '尚未取得回合状态';

// Shared visual semantics for rows and graph nodes; the server still owns stages.
export function taskVisual(p) {
 const stage=p?.stage, codes=new Set((p?.reasons||[]).map(r=>r.code));
 const pending=p?.questions?.some(q=>!q.answered)||codes.has('human_answer_pending');
 let tone='neutral',mark='wait';
 if(awaitingContinue(p)){mark='pause';}
 else if(p?.code&&p.next?.owner==='service'&&!p?.freshness?.stale){tone='active';mark='wait';}
 else if(p?.code&&p.next?.action==='await_native_checks'){mark='wait';}
 else if(['completed','native_completed'].includes(stage)){tone='success';mark='check';}
 else if(stage==='unknown'||['needs_check'].includes(stage)||codes.has('execution_error')){tone='danger';mark='alert';}
 else if(['stopping','stopped','cancelled','not_started'].includes(stage)){mark=['stopped','cancelled'].includes(stage)?'stop':'wait';}
 else if(pending){tone='attention';mark='review';}
 else if(codes.has('execution_paused')||codes.has('dispatch_paused')){mark='pause';}
 else if(['checking_authority','checking_publication','rework_pending','preparing','executing','submitting_delivery','reworking','supplemental_verification','finalizing'].includes(stage)){tone='active';mark='run';}
 else if(['awaiting_acceptance','accepted','ready_for_review','needs_verification','changes_requested','native_review','awaiting_review','merge_pending','merged_awaiting_verification','merged_awaiting_task_completion','source_completed_awaiting_settlement'].includes(stage)||p?.next?.owner==='operator'){tone='attention';mark='review';}
 const working=['preparing','executing','submitting_delivery','reworking','supplemental_verification'].includes(stage);
 const moving=!pending&&!codes.has('execution_paused')&&!codes.has('execution_error')&&!p?.freshness?.stale&&
  ((tone==='active'&&working&&p?.runtime_state==='running')||['finalizing','stopping'].includes(stage));
 if(moving)mark='run';
 else if(working&&mark==='run')mark=p?.runtime_state==='queued'?'wait':'pause';
 return {tone,mark,moving,hint:stageLabel(p)+(working?' · '+runtimeLabel(p):'')};
}

export function updateStageBadge(badge,p,{label=stageLabel(p),visual=taskVisual(p),hint=visual.hint}={}) {
 badge.title=hint;updateStateIcon(badge.firstChild,visual);badge.children[1].textContent=label;return badge;
}
export function createStageBadge(document,p,options={}) {
 const badge=document.createElement('span');badge.className='collaboration-stage';
 const icon=createStateIcon(document);icon.classList.add('collaboration-state-icon');
 badge.append(icon,document.createElement('span'));return updateStageBadge(badge,p,options);
}
export const ownerLabel = value => ({lead:'负责人',worker:'执行者',operator:'操作员',service:'系统自动推进',external:'任务来源／外部',none:'无需操作'})[value] || '待核对';
const reasons = {
 worker_snapshot_format:'服务端不接受 Worker 请求的代码快照格式',
 worker_snapshot_download:'代码快照下载失败，请检查 Worker 与服务端的连接',
 worker_snapshot_invalid:'代码快照校验失败，请核对源文件和基线',
 worker_workspace_failed:'Worker 工作区准备失败，请核对原工作区和基线',
 worker_authorization_failed:'Worker 请求被拒绝，请核对设备授权和连接状态',
 worker_turn_timeout:'Worker 执行超时，请核对原执行结果',
 worker_turn_failed:'远程 Codex 回合失败，请核对原设备上的执行记录',
 code_merge_rejected:'原合入请求已被拒绝，请核对平台回执',
 merge_check_retry:'平台读取暂不可用，服务将重新检查原交付',merge_check_timeout:'合入前读取超时，服务将重新检查原交付',merge_observing:'原合入结果尚未确认，服务正在只读核对',
 execution_authority_ended:'平台已确认原任务租约结束',execution_authority_lost:'平台未确认原执行者仍持有任务，请核对当前归属和交接状态',
 saved_review_unchanged:'核对时，原 Review 和交付版本一致',saved_review_changed:'原 Review 的版本或状态已变化，请重新核对',saved_review_unverified:'保留了原 Review，尚未确认最新版本',
 merge_conflict:'平台已确认合入冲突，请根据冲突记录处理',merge_check_failed:'合入前检查失败，尚未发出合入请求',merge_permission_denied:'平台拒绝合入权限，请核对原账号',merge_ownership_lost:'原任务执行权已失效',merge_candidate_changed:'原合入版本已变化，请核对交付与目标',
 automatic_basis_invalid:'作者交付或策略依据不满足，需要正式返工补齐',
 ...Object.fromEntries(Object.entries(recoveryChecks).map(([code,check])=>[code,check.message])),
 task_completion_pending:'代码已合入，任务收尾与本地结清尚待确认',merge_result_verification_failed_or_pending:'结果核验存在失败或待验项，不能完成任务',merge_pending:'原合入请求排队或等待门禁，尚未确认合入',merge_result_verification_pending:'准确合入结果尚待独立核验',managed_merge_unavailable:'来源缺少受管合入所需的目标保护能力',
 review_draft:'原生 Review 为草稿，尚不可合入',native_checks_pending:'等待平台检查',native_checks_failed:'必需的平台检查失败，需要正式返工',native_approval_required:'等待有权平台账号批准，批准者以平台事实为准',native_gate_unknown:'平台门禁事实不足，需要补充只读观察',author_settlement_pending:'等待作者执行物理结清',final_authorization_required:'等待原用户授权最终目标合入',merge_not_authorized:'冻结授权未允许合入此目标',
 identity_conflict:'同一任务存在多个未归档责任，需要核对身份',task_observation_missing:'任务来源尚未取得',authority_renewal_unconfirmed:'执行权续约未确认',write_outcome_unknown:'原写入结果不确定，仅可核对原意图',finish_prewrite_failed:'完成前检查失败，可重试原完成或发起技术处理',completion_needs_reconciliation:'本地完成与原生状态需要核对',native_state_conflict:'原生状态与本地记录冲突',native_local_mismatch:'原生完成与本地执行记录不一致',native_not_completed:'原生任务尚未完成',no_usable_delivery:'回合已结束，尚无可用交付或明确后续',execution_blocked:'执行受阻',dependency_unresolved:'依赖未解析',dependency_outside_scope:'依赖在当前范围之外',dependency_incomplete:'依赖尚未完成',parallel_capacity:'等待空闲 Worker',ready_unobserved:'正在确认任务是否可启动',execution_error:'当前执行出现错误',execution_paused:'执行已暂停',dispatch_disabled:'尚未启用自动派发',dispatch_paused:'派发已暂停',collaboration_ended:'协作已结束',task_stopped:'本任务已显式停止',lead_tool_missing:'负责人平台工具未配置',lead_tool_disabled:'负责人平台工具已停用',lead_tool_unknown:'负责人工具配置待核对',lead_tool_unsupported:'当前平台能力不可用',lead_tool_account_mismatch:'负责人工具账号或版本不匹配',lead_tool_account_unavailable:'负责人工具账号不可用',task_facts_require_reconciliation:'任务状态待核对',handoff_check_failed:'自动交接检查多次失败，尚未执行交接写入',execution_authority_unavailable:'执行权不可用',human_answer_pending:'正式问题等待你答复',source_stale:'来源状态已陈旧',dependency_version_missing:'依赖缺少准确交付版本',dependency_version_unverified:'依赖版本尚未核验',execution_released:'原执行已停止',execution_rejected:'原执行未启动',
};
export const reasonLabel = r => (reasons[r.code] || '状态需要核对') + (r.task_ref ? ` · #${r.task_ref.native_id}` : '');
const actions={inspect_authority:'核对原执行权和任务范围',inspect_publication:'由服务核对原发布回执',deliver_rework:'由服务确认返工投递和启动',submit_delivery:'由服务发布准确版本、更新 Review 并保存交付',automatic_submit:'按策略交接并结清作者执行',automatic_merge:'按策略受管合入',automatic_finish:'核对准确合入结果并完成任务',merge:'继续受管合入',await_native_checks:'等待平台检查结果',await_native_approval:'等待有权平台账号批准',prepare_review:'核对草稿 Review 的受管处理入口',authorize_final_merge:'请求原用户授权最终目标合入',inspect_merge_authorization:'核对冻结的目标合入授权',finish:'通过原完成入口收尾任务',retry_original_finish:'继续原完成事务与结清',await_review_create:'等待创建 Review 的结果',await_transition:'等待原责任转换确认',await_managed_merge:'等待受管合入能力接通',verify_merge_result:'独立核验准确合入结果',inspect_conflicting_assignments:'核对冲突执行',refresh_source:'等待来源更新',reconcile:'核对原执行权与写入结果',await_settlement:'等待原执行结清',await_completion:'等待原完成事务',retry_finish_or_request_changes:'重试原完成或发起技术处理',inspect_native_task:'核对原生任务',inspect_execution:'查看执行记录',review:'等待原生评审',revise_delivery:'处理技术请求并修订交付',verify_delivery:'核验准确交付版本',finish_delivery:'通过原完成接口完成任务',submit_review:'提交原生评审',request_changes:'发起技术返工',prepare_execution:'准备执行',await_execution:'等待已安排执行',continue_execution:'继续执行',inspect_progress:'核对业务进展',resolve_dependency:'核对依赖身份',await_dependencies:'等待直接依赖完成',await_dispatch:'等待派发',verify_dependency_version:'核验依赖准确版本',await_ready_observation:'等待平台确认任务是否可启动',inspect_dispatch:'核对派发原因',configure_lead_tool:'配置负责人本次平台工具',continue_collaboration:'继续协作',continue_dispatch:'继续派发',enable_dispatch:'启用派发',continue_task:'继续本任务',none:'等待已有流程更新'};
const sameRepository = (a,b) => !!a && !!b && a.provider===b.provider && a.instance===b.instance && a.scope===b.scope;
export const taskRefLabel = (ref,relative) => sameRepository(ref,relative) ? `#${ref.native_id}` : [ref?.provider!==relative?.provider?ref?.provider:'',ref?.instance!==relative?.instance?ref?.instance:'',ref?.scope,`#${ref?.native_id||'未知'}`].filter(Boolean).join(' · ');
export function nativeApproverLabel(p) {
 const approvers=[...new Set((p?.code?.observation?.gates||[]).filter(g=>g.code==='native_approval_required').flatMap(g=>g.approvers||[]))];
 return approvers.length?'平台有权账号：'+approvers.join('、'):'平台有权账号（批准者尚未确定）';
}
export function handlerLabel(p) {
 const n=p?.next;
 if(n?.action==='await_native_approval')return nativeApproverLabel(p);
 if(n?.action==='await_native_checks')return '平台检查';
 if(n?.action==='authorize_final_merge')return '原用户';
 const member=n?.member?.agent_id;
 return ownerLabel(n?.owner)+(member?' · '+compactAgentName(n.member):'');
}
export const mergeModeLabel = mode => ({auto:'自动合入',lead_review:'评审后合入'})[mode] || '合入方式待核对';
const finalMergeLabel = policy => policy.authorization?.merge_final?'自动合入':'手动确认';
export const codeHandlerLabel = (p,finalPolicy) => p?.code?(finalPolicy?'最终合入：'+finalMergeLabel(finalPolicy):mergeModeLabel(p.code.merge_mode))+' · 处理者：'+handlerLabel(p):'';
export function completionBasisLabel(code) {
 const c=code?.completion;
 if(!c)return '';
 if(c.basis?.kind==='automatic')return c.result_verified?'作者自测；后端已核对准确合入结果，未进行 Lead 独立评审':'作者自测；合入结果事实尚待核对，未进行 Lead 独立评审';
 return c.basis?.kind==='reviewed'?'完成采用独立技术核验依据':'沿原评审与完成记录核对依据';
}
export const nextLabel = p => {
 const target=p?.next?.task_ref,other=target?.native_id && p?.task_ref && !sameTask(target,p.task_ref);
 const subject=other?`下一步（前置任务 ${taskRefLabel(target,p.task_ref)}）`:'下一步';
 return `${subject}：${handlerLabel(p)} · ${recoveryCheck(p)?.button || actions[p?.next?.action] || '核对当前状态'}`;
};
export function taskListSummary(p,visiblePredecessors) {
 if(p?.workerWait)return p.workerWait;
 const reasons=(p?.reasons||[]).filter(r=>r.code!=='source_stale'),dependencies=new Map();
 // Only the graph supplies incoming edges. Keep blockers without a matching edge.
 const shown=visiblePredecessors?reasons.filter(r=>r.code!=='dependency_incomplete' ||
  (r.task_ref?!visiblePredecessors.includes(taskKey(r.task_ref)):p.stage!=='waiting_dependencies')):reasons;
 for(const r of shown)if(r.code==='dependency_incomplete'&&r.task_ref)dependencies.set(taskKey(r.task_ref),r.task_ref);
 const parts=[];
 if(awaitingContinue(p)&&stageLabels[p.stage])parts.push('任务阶段：'+stageLabels[p.stage]);
 if(p?.stage==='waiting_dependencies'&&dependencies.size)parts.push(`等待 ${[...dependencies.values()].map(ref=>taskRefLabel(ref,p.task_ref)).join('、')} 完成`);
 for(const r of shown){
  if(awaitingContinue(p)&&r.code==='execution_paused')continue;
  if(r.code==='dependency_incomplete'&&r.task_ref&&p?.stage==='waiting_dependencies'&&dependencies.size)continue;
  if(['execution_error','execution_blocked','execution_authority_unavailable'].includes(r.code)&&reasons.some(other=>other.code==='authority_renewal_unconfirmed'&&taskKey(other.task_ref)===taskKey(r.task_ref)))continue;
  if(r.code==='execution_blocked'&&reasons.some(other=>['execution_error','task_facts_require_reconciliation'].includes(other.code)&&taskKey(other.task_ref)===taskKey(r.task_ref)))continue;
  const label=r.code==='human_answer_pending'?'等待你答复':reasonLabel(r);if(!parts.includes(label))parts.push(label);
 }
 // Rows and graph nodes explain the current state; steps and evidence live in detail.
 if(!parts.length&&!reasons.length&&p?.next?.owner==='lead'&&!['completed','native_completed','stopped'].includes(p?.stage)&&stageLabel(p)!=='等待 lead 评审')parts.push('等待 lead 处理');
 const summary=parts.slice(0,2).join('；')||(p?.next?.owner==='operator'?'需要你处理':'');
 return summary;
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
 return {record,versionVerified,independent,limitations,decision:current&&p.delivery.acceptance==='automatic_completed'?'按策略完成；作者自测与后端结果事实核对':record?acceptanceLabel(record.decision):e.accepted_by?'已记录技术接收，暂无当前验收记录':'暂无技术验收结论'};
}
export function matchesFilter(p,filter,{operator,operations=[]}={}) {
 if(filter==='all')return true;
 if(filter==='hasBlockers')return !!p?.description?.blocked;
 if(filter==='active')return p?.stage!=='cancelled';
 if(filter==='cancelled')return p?.stage==='cancelled';
 if(filter==='mine')return operations.some(o=>o.assignment_id===p?.assignment_id&&o.needs_human&&o.human_id===operator) || !!p?.questions?.some(q=>!q.answered);
 if(awaitingContinue(p)&&['executing','acceptance'].includes(filter))return false;
 if(filter==='executing')return ['checking_authority','checking_publication','rework_pending','executing','preparing','reworking','supplemental_verification'].includes(p?.stage);
 if(filter==='acceptance')return ['awaiting_automatic_handoff','awaiting_acceptance','accepted','needs_verification','changes_requested','ready_for_review','awaiting_review','merge_pending','merged_awaiting_verification','merged_awaiting_task_completion','source_completed_awaiting_settlement'].includes(p?.stage);
 if(filter==='dependencies')return ['waiting_dependencies','waiting_dependency_verification'].includes(p?.stage);
 const pending=p?.questions?.some(q=>!q.answered);
 if(filter==='questions')return !!pending;
 const attention=p?.next?.owner==='operator' || p?.reasons?.some(r=>r.impact==='needs_attention'||r.impact==='blocks_acceptance') || p?.stage==='unknown';
 return filter==='attention' ? !!(pending||attention||operations.some(o=>o.assignment_id===p?.assignment_id&&o.needs_human&&o.human_id===operator)) : !!attention;
}
export function integrationLabel(step,complete) {
 if(step.stage==='completed')return complete?'协作已完成':'集成结果待核对';
 const label=stageLabel(step);
 if(step.reasons?.some(r=>r.code==='execution_error')&&label===stageLabels[step.stage]&&['executing','needs_check','unknown'].includes(step.stage))return '集成执行失败，待核对';
 if(label===stageLabels.executing)return '正在集成验证';
 if(label===stageLabels.waiting_dependencies)return '待集成验证';
 return '最终集成 · '+label;
}
export function summaryLabel(progress,canComplete=true) {
 if(!progress)return '任务状态待同步';
 const counts=progress.counts||{},cancelled=progress.cancelled?[`已取消 ${progress.cancelled}`]:[];
 const step=progress.tasks?.find(p=>isIntegrationStep(p.task_ref));
 if(step||progress.tasks?.some(p=>p.code)) {
  const complete=canComplete&&progress.freshness.complete&&!progress.freshness.stale&&!progress.unclassified&&progress.total>0&&counts.completed===progress.total;
  const headline=step?[`任务 ${counts.completed||0}/${progress.total}`,integrationLabel(step,complete)]:[`已完成 ${counts.completed||0}/${progress.total}`];
  const labels=new Map();
  for(const p of progress.tasks)if(p!==step&&!p.container&&p.native&&!['completed','cancelled'].includes(p.stage)) {const label=stageLabel(p);labels.set(label,(labels.get(label)||0)+1);}
  return [...headline,...[...labels].map(([label,n])=>`${label} ${n}`),...cancelled,...(!progress.freshness.complete||progress.unclassified?['范围待同步']:[])].join(' · ');
 }
 return [`已完成 ${counts.completed||0}/${progress.total}`,...Object.entries(counts).filter(([stage,n])=>n&&stage!=='completed').map(([stage,n])=>`${stageLabels[stage]||'状态待核实'} ${n}`),...cancelled,...(!progress.freshness.complete||progress.unclassified?['范围待同步']:[])].join(' · ');
}

// Translate bounded server classifications, preserving unfamiliar blockers.
export const codeBlockerLabel = code => ({
 review_may_close_issues:'合入默认分支会自动关闭关联 Issue，请选择其他目标分支',
 review_permission_denied:'请核对评审账号的写入、合入和限权令牌签发权限',
 target_protection_unsupported:'尚缺合入目标的原子保护',
 safe_task_completion_unsupported:'尚缺合入后的安全任务收尾',
 managed_code_workflow_unavailable:'完整代码评审与合入流程尚未接通',
 automatic_subtask_merge_unavailable:'自动合入暂不可用，当前服务尚未开放，请核对运行版本',
})[code] || code;
const sourceLabel = b => [b?.provider,b?.instance,b?.repository_id||b?.scope].filter(Boolean).join(' · ');
export function codePolicySummary(policy,finalAuthorization) {
 if(!policy)return [];
 const b=policy.bindings;
 return [`任务：${sourceLabel(b?.task_binding)}`,`代码：${sourceLabel(b?.repository_binding?.repository)}`,`评审：${sourceLabel(b?.review_binding)}`,
  `任务合入：${policy.epic?.name} · 最终目标：${policy.target?.name}`,
  `子任务合入：${mergeModeLabel(policy.version===1?'lead_review':policy.subtask_merge_mode)} · 最终集成固定由 Lead 集中独立核验 · 保留版本化 Review 与来源历史`,
 ...(b?.task_binding?.provider==='builtin'?['任务由 TeamX 管理。合入后仍需核验实际结果并结清原任务。']:b?.task_binding?.provider==='scion'&&b?.review_binding?.provider==='scion'?['评审期间保留原责任，服务须持续续租；编码关闭。关闭缺少成功证据时等待人工核对，不重放或解锁依赖。']:[]),
  `Epic 合入：${policy.authorization?.merge_epic?'已授权':'等待用户授权'} · 最终合入：${finalMergeLabel(policy)}${finalAuthorization?'（已保存后续人类授权）':policy.authorization?.merge_final?'（启动时已授权）':'（等待用户授权）'} · 不含部署`];
}
export function codeReceiptRows(code,finalPolicy) {
 if(!code)return [];
 const rows=[],prep=code.preparation;
 if(finalPolicy)rows.push(['最终合入方式',finalMergeLabel(finalPolicy)]);
 else if(code.merge_mode)rows.push(['合入方式',mergeModeLabel(code.merge_mode)]);
 const basis=completionBasisLabel(code);if(basis)rows.push(['完成依据',basis]);
 if(prep)rows.push(['代码准备',`${prep.state==='prepared'?'已准备':prep.state} · ${prep.branch?.name} · 基线 ${prep.base?.id}`]);
 for(const v of code.publications||[])rows.push(['发布回执',`${v.request_id} · ${{published:'已发布',pending:'待确认',unknown:'结果未知',not_applied:'未写入'}[v.state]||v.state} · ${v.receipt?.head?.version?.id||v.expected_head?.id}`]);
 for(const v of code.reviews||[]){const s=v.snapshot;rows.push(['Review 回执',`${v.request_id} · ${{saved:'已保存',pending:'待确认',unknown:'结果未知',not_applied:'未写入'}[v.state]||v.state}${s?` · ${sourceLabel(s.review)} · #${s.review.native_id}\n作者 ${s.head.id}\n目标 ${s.target.branch.name} · 输入 ${s.target.version.id}\n评审版本 ${s.token}`:''}`]);}
 for(const v of code.transitions||[])rows.push(['交接回执',`${v.request_id} · ${{enter_review:'进入评审',resume_editing:'恢复编辑'}[v.action]||v.action} · ${{planned:'尚未发出',pending:'结果待核对',applied:'已确认',not_applied:'未生效'}[v.state]||v.state}${v.failure?` · ${v.failure.stage} / ${v.failure.reason}`:''}`]);
 for(const g of code.observation?.gates||[])rows.push(['平台门禁',`${reasonLabel({code:g.code})} · ${g.state}`]);
 if(code.observation)rows.push(['最近评审观察',`${code.observation.merge_allowed?'来源允许合入':'来源尚未放行合入'}${code.observation.block_reason?' · '+code.observation.block_reason:''} · 不替代授权与受管门禁`]);
 if(code.merge_check){
  const c=code.merge_check;
  rows.push(['合入检查',`第${c.attempts} 次 · ${c.failure.stage} / ${c.failure.reason}${c.retry_at?' · 下次检查 '+new Date(c.retry_at).toLocaleString():' · 待操作员核对'}`]);
 }
 for(const v of code.merges||[]){const r=v.receipt;rows.push(['合入回执',`${v.request_id} · ${{merged:'已合入',pending:r?'排队或等待门禁':'等待核对原请求',unknown:'结果未知',not_applied:'未写入',rejected:'已拒绝'}[v.state]||v.state}${v.failure?` · ${v.failure.stage} / ${v.failure.reason}`:''}${r?.rejection?` · ${r.rejection}`:''}${r?`\n作者 ${r.author_head?.id||'尚未取得'}\n实际目标输入 ${r.target_before?.id||'尚未取得'}\n结果 ${r.result?.id||'尚未取得'}`:''}`]);}
 if(code.completion)rows.push(['任务收尾回执',`${code.completion.request_id} · ${code.completion.source_completed?'已确认来源完成':({planned:'已保存意图',acknowledged:'已收到关闭回执，等待核对来源',pending:'结果待确认；缺少持久成功证据时等待人工核对，保留原请求，不重放或解锁依赖',not_applied:'未写入'})[code.completion.state]||code.completion.state} · 原合入 ${code.completion.merge_request_id}`]);
 if(code.final_authorization)rows.push(['最终目标授权',`${code.final_authorization.target.name} · ${code.final_authorization.by} · 原人类消息 #${code.final_authorization.source_seq}`]);
 rows.push(['作者执行结清',code.local_settled?'已物理结清':'尚未确认物理结清']);
 rows.push(['核验与完成','作者版本结论、合入结果核验、任务来源完成分别确认；负责人报告不等于后端自动测试证明。']);
 return rows;
}

export function bindTaskViews(document,list,graph,onChange) {
 const buttons={tasks:list,topology:graph};
 list.append(createListIcon(document));
 graph.append(createTopologyIcon(document));
 for(const [name,button] of Object.entries(buttons)){
  button.addEventListener('click',()=>onChange(name));
  button.addEventListener('keydown',event=>{
   if(!['ArrowLeft','ArrowRight','ArrowUp','ArrowDown','Home','End'].includes(event.key))return;
   event.preventDefault();
   const next=event.key==='Home'?'tasks':event.key==='End'?'topology':name==='tasks'?'topology':'tasks';
   onChange(next);
   buttons[next].focus();
  });
 }
 return current=>{
  for(const [name,button] of Object.entries(buttons)){
   button.setAttribute('aria-checked',String(current===name));
   button.tabIndex=current===name?0:-1;
  }
 };
}

export function taskDescription(p,incoming) {
 return {label:stageLabel(p),summary:taskListSummary(p,incoming)};
}

export function createTaskRow(document,{id,key,selected,fullTitle,p,onSelect,parent,worker,workerName,description=taskDescription(p)}) {
 const {label,summary}=description;
 const node=(tag,cls,text='')=>{
  const n=document.createElement(tag);n.className=cls;n.textContent=text;return n;
 };
 const row=node('div','collaboration-task-row'),b=node('button','collaboration-task');
 row.id=id+'-row';b.id=id;b.type='button';b.addEventListener('click',onSelect);
 b.dataset.taskKey=key;b.setAttribute('aria-pressed',String(selected));
 b.dataset.stage=p?.stage||'unknown';
 if(parent)row.dataset.parent=b.dataset.parent=taskKey(parent);
 row.dataset.tone=b.dataset.tone=taskVisual(p).tone;
 const heading=node('span','collaboration-task-heading'),name=node('span','collaboration-task-title',fullTitle);
 name.title=fullTitle;
 const meta=node('span','collaboration-task-meta');
 meta.append(createStageBadge(document,p,description));
 if(workerName)meta.append(workerName);
 heading.append(name,meta);row.append(b,heading);
 if(summary){const reason=node('span','collaboration-task-reason',summary);reason.title=summary;row.append(reason);}
 b.setAttribute('aria-label',[fullTitle,worker?'执行者：'+worker.name:'',label,summary].filter(Boolean).join(' · '));
 return row;
}
