import {collaborationViewURL,savedCollaborationObject} from '../collaboration-links.mjs';
import {acceptanceLabel} from './collaboration-presentation.mjs';

const resultLabel={passed:'通过',failed:'失败',pending:'待核验'};
const sourceLabel={author_report:'作者报告',independent_execution:'独立执行',manual:'人工外部记录'};
const resolutionLabel={verified:'已验证',out_of_scope:'不属本次范围',review_pending:'等待评审'};
const kindLabel={assignment:'任务详情',delivery:'交付与变更',review:'Review 详情',acceptance:'核验结果'};
const sameReview=(a,b)=>a&&b&&['provider','instance','scope','native_id'].every(k=>a[k]===b[k])&&['provider','instance','repository_id'].every(k=>a.repository?.[k]===b.repository?.[k]);
export function safeReviewURL(value,ref) {
  try {const u=new URL(value),base=new URL(ref.instance);return ['http:','https:'].includes(u.protocol)&&u.origin===base.origin&&!u.username&&!u.password&&!u.search&&!u.hash&&!/[\\\r\n\t]/.test(value)?u.href:'';}catch{return '';}
}

// A read-only module usable by task details and future interaction cards. It
// consumes saved public objects and display links, and owns no business state.
export function renderCollaborationViewer({document,location,context,execution,memberAvailable=true,reviewLinks=[],target,onNavigate}) {
  const node=(tag,text,cls)=>{const el=document.createElement(tag);if(text!==undefined)el.textContent=text;if(cls)el.className=cls;return el;};
  const root=node('section',undefined,'collaboration-viewer collaboration-detail-section');
  root.setAttribute('aria-label','Review、变更与核验');
  const link=(kind,id,label)=>{
    const t={...context,kind,object_id:id||''},a=node('a',label,'text-button');a.href=collaborationViewURL(location,t);a.id='collaboration-viewer-link-'+kind+'-'+encodeURIComponent(id||'task');
    a.addEventListener('click',event=>{if(event.ctrlKey||event.metaKey||event.shiftKey||event.altKey)return;event.preventDefault();onNavigate(t);});return a;
  };
  const links=node('div',undefined,'collaboration-actions');root.append(links);
  if(target)links.append(link('assignment','','返回任务详情'));
  else {
    if(execution?.delivery_id)links.append(link('delivery',execution.delivery_id,'查看变更'));
    const review=execution?.code_reviews?.filter(r=>r.snapshot).at(-1);
    if(review)links.append(link('review',review.request_id,'查看 Review 详情'));
    if(execution?.current_acceptance_id)links.append(link('acceptance',execution.current_acceptance_id,'查看核验结果'));
  }
  const copy=node('button','复制查看链接','text-button');copy.type='button';copy.id='collaboration-viewer-copy';links.append(copy);
  const feedback=node('p',undefined,'muted');feedback.setAttribute('role','status');root.append(feedback);
  copy.addEventListener('click',async()=>{
    const href=collaborationViewURL(location,target||{...context,kind:'assignment',object_id:''});
    try {await globalThis.navigator.clipboard.writeText(href);feedback.textContent='查看链接已复制';}
    catch {feedback.replaceChildren(node('span','可复制此查看链接：'));const input=node('input');input.id='collaboration-viewer-copy-value';input.type='text';input.readOnly=true;input.value=href;input.className='field-control';input.setAttribute('aria-label','查看链接');feedback.append(input);input.focus();input.select?.();}
  });
  if(!memberAvailable)root.append(node('p','执行者已不在当前成员中；已保存的原执行记录仍可查看。','muted'));
  if(!execution&&!target)root.append(node('p','原执行记录暂不可用。','muted'));
  function snapshot(s) {
    if(!s){root.append(node('p','尚无已保存的 Review 快照。'));return;}
    root.append(node('p',`Review #${s.review.native_id} · ${s.review.provider} · ${s.review.scope}`),node('p',`作者版本：${s.head.id}\n目标：${s.target.branch.name}\n目标输入版本：${s.target.version.id}\nReview 版本：${s.token}\n已保存状态：${s.state}`,'collaboration-text'));
    const display=reviewLinks.find(v=>sameReview(v.review,s.review)),href=display?.url&&safeReviewURL(display.url,s.review);
    if(href){const a=node('a','在评审平台打开 Review #'+s.review.native_id,'text-button');a.href=href;a.target='_blank';a.rel='noopener noreferrer';root.append(a,node('p','平台页面显示该 Review 的当前状态；本页保留原版本快照。','muted'));}
    else root.append(node('p',({review_source_mismatch:'Review 与所选评审来源不匹配，网页入口不可用。',review_web_unsafe:'评审网页地址未通过安全检查。'})[display?.unavailable]||'此评审来源没有可用网页；可在此查看已保存的 Review 详情。','muted'));
  }
  if(target) {
    const result=savedCollaborationObject(execution,target),heading=node('h3',`${result.historical?'历史 ':''}${kindLabel[target.kind]}`);heading.id='collaboration-viewer-heading';heading.tabIndex=-1;root.append(heading,node('p',`原执行：${context.assignment_id} · 记录：${target.object_id}`,'muted'));
    if(result.error){root.append(node('p',result.error,'collaboration-text'));return root;}
    root.append(node('p','只读记录；查看不会批准、授权或触发合入。','muted'));
    const r=result.record;
    if(target.kind==='review') {root.append(node('p','原请求：'+r.request_id+' · '+r.state));snapshot(r.snapshot);}
    if(target.kind==='delivery') {
      const d=r.delivery;
      root.append(node('p',`分支：${d.branch}\n提交：${d.commit}\n基线：${d.base}\n变更：\n${(d.changes||[]).join('\n')}\n说明：${(d.notes||[]).join('\n')}\n作者验证记录：${(d.verification_refs||[]).join('；')||'未提供'}\n原未验项：${(d.unverified||[]).join('；')||'未列出'}`,'collaboration-text'));for(const c of d.author_checks||[])root.append(node('p',`作者自测（作者报告）：${c.description} · ${resultLabel[c.result]||c.result}\n准确版本：${c.commit}\n证据：${(c.evidence||[]).join('；')}`,'collaboration-text'));if(d.review_snapshot)snapshot(d.review_snapshot);
    }
    if(target.kind==='acceptance') {
      root.append(node('p',`${r.summary}\n结论：${acceptanceLabel(r.decision)}\n评审者：${r.reviewer}\n交付：${r.delivery_id}\n核验阶段：${({author:'作者版本',merge_result:'合入结果'})[r.subject?.stage]||'技术验收'}`,'collaboration-text'));
      links.append(link('delivery',r.delivery_id,'查看原交付'));
      for(const c of r.checks||[])root.append(node('p',`${c.description} · ${resultLabel[c.result]||c.result}\n版本：${c.commit}\n来源：${sourceLabel[c.source]||c.source} · 执行者：${c.executor}\n证据：${(c.evidence||[]).join('；')}`,'collaboration-text'));
      for(const x of r.resolutions||[])root.append(node('p',`原未验项：${x.original}\n处理：${resolutionLabel[x.outcome]||x.outcome} · ${x.reason}\n证据：${(x.evidence||[]).join('；')}`,'collaboration-text'));
      if(r.subject){root.append(node('p','准确核验版本：'+r.subject.version.id));snapshot(r.subject.snapshot);}
    }
  }else if(execution) {
    const history=node('details'),summary=node('summary','查看历史 Review、交付与核验');history.id='collaboration-viewer-history';history.append(summary);
    const records=node('div',undefined,'collaboration-viewer-history');history.append(records);
    for(const r of execution.code_reviews||[])records.append(link('review',r.request_id,`Review #${r.snapshot?.review.native_id||'待确认'} · ${r.snapshot?.head.id||r.request_id}`));
    for(const d of execution.delivery_versions||[])records.append(link('delivery',d.id,`交付 ${d.id} · ${d.delivery.commit}`));
    for(const a of execution.acceptances||[])records.append(link('acceptance',a.id,`核验 ${a.id} · ${a.summary}`));
    root.append(history);
  }
  return root;
}
