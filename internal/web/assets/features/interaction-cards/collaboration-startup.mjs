import {codeBlockerLabel} from "../collaboration-presentation.mjs";

// A business-specific card on the shared conversation timeline. It confirms
// human intent; the existing backend launch owns all execution and recovery.
export function createCollaborationStartupCard({env,runtime,actions,scope},initial) {
 const {document,request}=env,{state}=runtime;
 const node=(tag,text)=>{const n=document.createElement(tag);if(text!==undefined)n.textContent=text;return n;};
 const element=node('section');element.className='platform-connect-interaction collaboration-startup-card';
 const title=node('h3','开始协作开发'),summary=node('p'),flow=node('p'),permission=node('p'),blocker=node('p');blocker.setAttribute('role','status');
 const mergeOptions=node('fieldset');mergeOptions.className='collaboration-startup-merge';mergeOptions.append(node('legend','子任务合入方式'));
 const mergeInputs=[];
 for(const [value,label,hint] of [['auto','自动合入（默认）','子任务完成后直接合入 Epic'],['lead_review','评审后合入','Lead 评审通过后合入 Epic']]){
  const row=node('label'),input=node('input'),copy=node('span');input.type='radio';input.name=`${(initial.data||initial).operation_id}-subtask-merge-mode`;input.value=value;
  copy.append(node('span',label),node('small',hint));row.append(input,copy);mergeOptions.append(row);mergeInputs.push(input);
 }
 const mergeHint=node('p');mergeOptions.append(mergeHint);
 const settings=node('details');settings.append(node('summary','调整设置'));
 function field(label,control){const row=node('label',label);control.className='field-control';row.append(control);settings.append(row);return control;}
 const mode=field('交付方式',node('select'));
 for(const [value,label] of [['code','代码开发：Review 与合入'],['task_branch','仅发布任务分支'],['non_code','非代码任务']]){const o=node('option',label);o.value=value;mode.append(o);}
 const target=field('最终目标分支',node('input'));target.type='text';target.maxLength=256;
 const integration=field('最终集成和验证任务',node('select'));
 const parallel=field('最多同时执行几项任务',node('input'));parallel.type='number';parallel.min='1';parallel.max='31';
 const controls=node('div');controls.className='platform-connect-actions';
 const start=node('button','开始协作'),cancel=node('button','取消'),open=node('button','进入协作');
 for(const b of [start,cancel,open])b.type='button';start.className='primary';cancel.className=open.className='text-button';
 const feedback=node('p');feedback.setAttribute('role','status');
 controls.append(start,cancel,open);element.append(title,summary,flow,permission,mergeOptions,settings,blocker,controls,feedback);
 let op=initial,version=0,disposed=false;
 const selectedMergeMode=()=>mergeInputs.find(input=>input.checked)?.value;
 function describe(){
  const code=mode.value==='code',mergeMode=selectedMergeMode();target.parentElement.hidden=!code;mergeOptions.hidden=!code;
  flow.textContent=code?`开发与测试 → 提交代码 → Review → ${mergeMode==='auto'?'自动合入':'Lead 评审后合入'}专属 Epic 分支 → 核验后完成`:mode.value==='task_branch'?'发布任务分支并核验交付；不合入目标分支。':'按任务要求调查、分析并交付结果；不强制创建 Review 或合入。';
  mergeHint.textContent=op.schema===1?'此旧启动卡片保留评审后合入；最终集成仍由 Lead 集中验证。':'子任务合入 Epic 分支；最终集成仍由 Lead 集中验证。';
  const policy=op.selection.code_policy,authorization=policy?.authorization||op.preflight?.summary?.authorization;
  const authorized=authorization?.merge_final && target.value===(policy?.target?.name||op.preflight?.summary?.target?.name);
  permission.textContent=code?`最终目标：${target.value||'请填写目标分支'}；${authorized?'合入已授权':'合入前由你确认'}。最多同时执行 ${parallel.value||3} 项任务。不含部署。`:'交付范围由本次任务和保存的授权限定。';
  // Saved previews may predate automatic launch admission; confirmation checks current capabilities.
  const missing=(op.preflight?.missing||[]).filter(reason=>reason!=='automatic_subtask_merge_unavailable');
  blocker.textContent=op.blocker||(op.status==='waiting'&&code&&missing.length?'完整代码流程暂不可启动：'+missing.map(codeBlockerLabel).join('；'):'');
 }
 for(const control of [mode,target,parallel,...mergeInputs])control.addEventListener('input',()=>{scope.clearError?.(op.operation_id);feedback.textContent='';describe();});
 function update(view){
  op=view.data||view;
  if(version!==op.version){
   version=op.version;mode.value=op.selection.delivery_mode||'code';target.value=op.selection.target_branch||op.selection.code_policy?.target?.name||'';parallel.value=String(op.selection.max_parallel_workers||3);
   const mergeMode=op.schema===1?'lead_review':op.selection.subtask_merge_mode||op.selection.code_policy?.subtask_merge_mode||(mode.value!=='code'?'lead_review':'');
   for(const input of mergeInputs)input.checked=input.value===mergeMode;
   integration.replaceChildren();const empty=node('option','请选择最终集成和验证任务');empty.value='';integration.append(empty);
   for(const t of op.tasks||[]){if(t.kind==='epic')continue;const o=node('option',`#${t.ref.native_id} ${t.title}`);o.value=t.ref.native_id;integration.append(o);}
   integration.value=op.selection.integration?.native_id||'';
  }
  const waiting=op.status==='waiting',busy=scope.busy(op.operation_id),terminal=['completed','cancelled'].includes(op.status);
  title.textContent=op.status==='completed'?'协作已启动':op.status==='cancelled'?'已取消协作启动':waiting?'开始协作开发':'协作启动待核对';
  const root=(op.tasks||[]).find(t=>t.ref.native_id===op.selection.root.native_id);
  summary.textContent=`${op.selection.root.scope} · #${op.selection.root.native_id}${root?' · '+root.title:''}`;
  for(const control of [mode,target,integration,parallel,...mergeInputs])control.disabled=!waiting||busy;
  if(op.initial.code_policy){mode.disabled=true;target.disabled=true;for(const input of mergeInputs)input.disabled=true;}
  if(op.schema===1)for(const input of mergeInputs)input.disabled=true;
  settings.hidden=terminal;start.hidden=terminal;cancel.hidden=!waiting;open.hidden=!op.launch?.room;
  start.disabled=busy||scope.observationFailed();cancel.disabled=busy;start.textContent=busy?'正在核对并启动…':waiting?'开始协作':'核对并继续原启动';
  feedback.textContent=scope.error(op.operation_id)||'';describe();
 }
 async function submit(cancelling){
  if(scope.busy(op.operation_id))return;
  if(!cancelling && mode.value==='code' && !selectedMergeMode()){feedback.textContent='子任务合入方式不可用，请刷新后核对原启动卡片。';return;}
  if(!cancelling && (!integration.value||!parallel.reportValidity())){feedback.textContent='请选择最终集成和验证任务，并核对并行数量。';settings.open=true;return;}
  const generation=scope.generation(),id=op.operation_id;
  const selected=(op.tasks||[]).find(t=>t.ref.native_id===integration.value);
  const payload={...actions.identity(op),service_epoch:state.catalog.service_epoch,version:op.version,...(!cancelling?{delivery_mode:mode.value,target_branch:mode.value==='code'?target.value.trim():'',...(mode.value==='code'&&op.schema===2?{subtask_merge_mode:selectedMergeMode()}:{}),integration:selected?.ref,max_parallel_workers:Number(parallel.value)}:{})};
  scope.begin(id);
  try {
   const receipt=await request('/v1/collaboration/startup-'+(cancelling?'cancel':'confirm'),payload,undefined,55000);
   if(!scope.current(generation)||disposed)return;actions.accept(receipt);
   if(receipt.status==='completed')await runtime.refresh();
  }catch(error){if(scope.current(generation)&&!disposed)scope.setError(id,error.code==='code_policy_unsupported'?`完整代码流程暂不可启动：${error.codePreflight?.missing?.length?error.codePreflight.missing.map(codeBlockerLabel).join('；'):'请核对上方缺少的能力'}。尚未开始协作。`:error.message||'启动结果待核对，请继续原操作。');}
  finally{if(scope.current(generation)&&!disposed){scope.end(id);void actions.reconcile();}}
 }
 start.addEventListener('click',()=>void submit(false));cancel.addEventListener('click',()=>void submit(true));
 open.addEventListener('click',()=>actions.openCollaboration(op.launch?.room));
 update(initial);
 return {element,update,focus(){start.focus();},dispose(){disposed=true;element.remove();}};
}
