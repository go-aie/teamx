import {spaceURL} from '../../space-context.mjs';
import {collaborationViewURL} from '../../collaboration-links.mjs';
import {safeReviewURL} from '../collaboration-viewer.mjs';
import {stageLabel,reasonLabel,taskListSummary,nextLabel,mergeModeLabel,completionBasisLabel,acceptanceLabel,nativeApproverLabel} from '../collaboration-presentation.mjs';

// Cards project original facts; writes recheck identity, object basis and controls.
// Actions preserve original intent and refresh facts through the existing owners.
export function createCollaborationOperationCard({env,runtime,scope,actions,timeline=false,readOnly=false},initial) {
 const {document,window,request}=env;
 const node=(tag,text,cls)=>{const e=document.createElement(tag);if(text!==undefined)e.textContent=text;if(cls)e.className=cls;return e;};
 const element=node('section',undefined,'collaboration-operation-card');
 element.setAttribute('aria-label','协作处理事项');
 let signature="",current=initial,busy=false,error="",pending=null,disposed=false,detailsOpen=false;
 function objectURL(op,kind,objectID='') {
  let location=window.location;try{if(location.pathname==='/')location={href:new URL(spaceURL('/'),location.href).href};}catch{}
  return collaborationViewURL(location,{installation_id:runtime.state.installationID,room_id:op.room_id,room_instance:op.room_instance,assignment_id:op.assignment_id,kind,object_id:objectID});
 }
 function reviewURL(op) {
  const ref=op.basis?.review?.review,display=op.review_links?.find(v=>['provider','instance','scope','native_id'].every(k=>v.review?.[k]===ref?.[k])&&['provider','instance','repository_id'].every(k=>v.review?.repository?.[k]===ref?.repository?.[k]));
  return ref&&display?.url&&safeReviewURL(display.url,ref);
 }
 async function submit(action) {
  const op=current.data||current;if(busy||!op.write_available||scope?.observationFailed?.())return;
  if(!pending) {
   const id=window.crypto?.randomUUID?.()||globalThis.crypto?.randomUUID?.()||('action-'+Date.now()+'-'+Math.random().toString(36).slice(2));
   pending={...op.source,service_epoch:runtime.state.catalog?.service_epoch,caller:{kind:'human',id:runtime.state.operator},collaboration:{room_id:op.room_id,room_instance:op.room_instance},assignment_id:op.assignment_id,operation_id:op.operation_id,notice_key:op.notice_key,notice_seq:op.notice_seq,action_id:id,action,basis:op.basis};
  }
  const generation=scope?.generation?.();busy=true;error='';signature='';update(current);
  try {
   await request('/v1/collaboration/operation',pending,undefined,55000);
   if(disposed||scope?.current&&!scope.current(generation))return;
   pending=null;error='';await actions?.reconcile?.();await runtime.refresh?.();
  } catch(e) {
   if(disposed||scope?.current&&!scope.current(generation))return;
   error=e.message||'处理结果待核对，请重试原操作。';
   if(e.code==='collaboration_operation_stale'||e.reason==='collaboration_operation_stale'){pending=null;await actions?.reconcile?.();}
  } finally {busy=false;if(!disposed){signature='';update(current);}}
 }
 function render(view) {
  const op=view.data||view,p=op.progress;
  element.replaceChildren();element.dataset.kind=op.kind;element.dataset.status=op.status;
  const inline=timeline && op.kind!=='final_authorization';
  const authorization=op.kind==='final_authorization';
  element.className=inline?'collaboration-operation-links':timeline?'platform-connect-interaction collaboration-operation-card':'collaboration-operation-card';
  if(inline) {
   element.setAttribute('aria-label','协作事项入口');
   const links=node('div',undefined,'collaboration-actions'),href=objectURL(op,'assignment');
   if(href){const a=node('a',`#${op.task_ref.native_id} 查看并处理`,'text-button');a.href=href;a.id=op.operation_id+'-assignment';links.append(a);}
   const review=reviewURL(op);
   if(review){const a=node('a','打开平台 Review','text-button');a.href=review;a.target='_blank';a.rel='noopener noreferrer';links.append(a);}
   element.append(links);return;
  }
  const loss=op.kind==='operator_reconcile'&&p?.reasons?.find(r=>['execution_authority_ended','execution_authority_lost'].includes(r.code));
  const checking=authorization&&op.status==='stale'&&p?.stage==='checking_authority';
  const scopeFailure=op.kind==='operator_reconcile'&&!op.basis?.original_operation_id&&p?.reasons?.some(r=>r.code==='task_facts_require_reconciliation');
  const postMergeCheck=op.kind==='operator_reconcile'&&p?.reasons?.find(r=>r.code==='post_merge_verification_failed');
  const title=postMergeCheck?'核对合入结果':scopeFailure?'核对任务状态':loss?'任务执行权':{final_authorization:'最终合入授权',native_approval:'平台批准',operator_reconcile:'核对原操作'}[op.kind]||'协作处理事项';
  const status=checking?'正在自动核对任务状态，暂不可授权':({pending:'待处理',resolved:op.kind==='final_authorization'?'已授权':'已解决',stale:'版本或观察已变化，请核对当前事实',stopped:'已停止',paused:'已暂停'}[op.status]||'状态待核对');
  const heading=node('h3',title);heading.id=op.operation_id+'-heading';heading.tabIndex=-1;
  const review=op.basis?.review,commit=review?.head?.id||p?.delivery?.commit;
  const facts=[`#${op.task_ref.native_id}`,status];
  if(authorization&&review?.review?.native_id)facts.push('PR #'+review.review.native_id);
  if(authorization&&commit)facts.push(/^[a-f0-9]{12,}$/i.test(commit)?commit.slice(0,8):commit);
  element.append(heading,node('p',facts.join(' · '),'muted'));
  const details=node('details');details.open=detailsOpen;
  details.append(node('summary','查看详情'));
  details.addEventListener('toggle',()=>{detailsOpen=details.open;});
  if(authorization) {
   details.append(node('p','最终合入方式：手动确认'));
   const decision=p?.delivery?.acceptance;
   details.append(node('p','独立核验：'+(op.acceptance_id?(decision==='accepted'?'通过':acceptanceLabel(decision)):'暂无当前版本结论')));
   const checks=op.author_checks||[];
   if(checks.length) {
    const failed=checks.filter(c=>c.result==='failed').length;
    const pending=checks.filter(c=>c.result!=='passed'&&c.result!=='failed').length;
    const issues=[failed&&failed+' 项失败',pending&&pending+' 项待核对'].filter(Boolean);
    (issues.length?element:details).append(node('p','作者自测：'+(issues.join('，')||'通过')));
   }
   for(const text of op.unverified||[])element.append(node('p','作者提交时未验：'+text));
  } else {
   details.append(node('p',`${stageLabel(p)} · ${mergeModeLabel(p?.code?.merge_mode)}`));
   const handler=op.handler==='platform_account'?`${nativeApproverLabel(p)}；${op.human_id} 协调处理`:op.handler==='original_user'?`原用户 ${op.human_id}`:`操作员核对原请求${op.basis?.original_operation_id?' '+op.basis.original_operation_id:''}`;
   details.append(node('p','处理人：'+handler),node('p','目标：'+op.target.name),node('p',taskListSummary(p)),node('p',nextLabel(p)));
   if(op.kind==='native_approval' && op.status==='pending')element.append(node('p','需要平台有权账号批准；请在原平台处理，或协调有权限的人。'));
   if(loss)element.append(node('p',reasonLabel(loss)+'。已有工作已保留。'));
   else if(postMergeCheck&&op.status==='pending')element.append(node('p',reasonLabel(postMergeCheck)+'。请打开任务并点击「核对合入结果」。'));
   else if(scopeFailure&&op.status==='pending')element.append(node('p','任务状态未能确认，请打开任务并点击「核对执行权」。'));
   else if(op.kind==='operator_reconcile' && op.status==='pending'){
    const cause=p?.reasons?.find(r=>['merge_check_failed','merge_permission_denied','merge_ownership_lost','merge_candidate_changed','code_merge_rejected'].includes(r.code));
    element.append(node('p',cause?reasonLabel(cause)+'。请核对原操作记录。':'原操作结果尚未确认，当前任务无法安全继续。请核对原请求，不会重新执行写入。'));
   }
   details.append(node('p',op.acceptance_id?'独立技术结论：'+acceptanceLabel(p?.delivery?.acceptance):'暂无当前版本的独立技术结论'));
   const basis=completionBasisLabel(p?.code);if(basis)details.append(node('p',basis));
   for(const c of op.author_checks||[])details.append(node('p',`作者自测：${c.description} · ${{passed:'通过',failed:'失败',pending:'待检查'}[c.result]||c.result}\n${(c.evidence||[]).join('；')}`));
   for(const text of op.unverified||[])details.append(node('p','未验项：'+text));
  }
  const links=node('div',undefined,'collaboration-actions');element.append(links);
  const detailLinks=node('div',undefined,'collaboration-actions');details.append(detailLinks);
  const platformURL=reviewURL(op);
  for(const [kind,id,label] of [['assignment','','查看任务'],['delivery',op.basis?.delivery_id,'查看变更'],['review',op.review_request_id,'查看 Review 详情'],['acceptance',op.acceptance_id,'查看核验结果']]) {
   if(kind!=='assignment'&&!id)continue;
   if(authorization&&kind==='review'&&platformURL)continue;
   const href=objectURL(op,kind,id);if(!href)continue;
   const a=node('a',label,'text-button');a.href=href;a.id=op.operation_id+'-'+kind;(kind==='assignment'?links:detailLinks).append(a);
  }
  if(platformURL){const a=node('a','打开平台 Review','text-button');a.href=platformURL;a.target='_blank';a.rel='noopener noreferrer';links.append(a);}
  else if(op.kind==='native_approval')details.append(node('p','此评审来源没有可用网页；请查看 Review 详情并沿原平台入口处理。','muted'));
  if(!readOnly&&op.kind!=='native_approval') {
   const buttons=authorization?node('div',undefined,'platform-connect-actions'):links;
   if(authorization)element.append(buttons);
   const controls=op.kind==='final_authorization'?[[`授权本次协作合入 ${op.target.name}`,'authorize_final'],['暂不授权','defer']]:[[loss?'核对执行权':'核对原操作','reconcile']];
   for(const [label,action] of controls){const button=node('button',busy?'正在处理…':pending?.action===action?'重试原操作':label,action==='authorize_final'?'primary':action==='defer'?'text-button':'secondary-button');button.type='button';button.id=op.operation_id+'-'+action;button.disabled=busy||!op.write_available||op.status!=='pending'||!!scope?.observationFailed?.()||!!pending&&pending.action!==action;button.title=op.unavailable;button.addEventListener('click',()=>void submit(action));buttons.append(button);}
   if(op.deferred&&op.status==='pending')element.append(node('p','已选择暂不授权；本次协作继续等待授权。'));

  }
  element.append(details);
  const feedback=node('p',scope?.observationFailed?.()?'当前状态读取失败，保留上次只读记录。':error||(checking?'':op.unavailable),'muted');feedback.setAttribute('role','status');element.append(feedback);
 }
 function update(view) {
  current=view;const next=JSON.stringify([view,runtime.state.installationID,scope?.observationFailed?.(),busy,error]);if(next===signature)return;signature=next;
  const focused=document.activeElement,hadFocus=element.contains?.(focused),id=focused?.id;
  render(view);
  if(hadFocus)([...element.querySelectorAll('[id]')].find(e=>e.id===id)||element.querySelector('h3'))?.focus?.({preventScroll:true});
 }
 update(initial);
 return {element,update,dispose(){disposed=true;pending=null;element.remove();}};
}
