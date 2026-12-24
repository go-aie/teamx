import {codeBlockerLabel,isIntegrationStep,sameTask} from "../collaboration-presentation.mjs";

// A business-specific card on the shared conversation timeline. It confirms
// human intent; the existing backend launch owns all execution and recovery.
export function createCollaborationStartupCard({env,runtime,actions,scope},initial) {
 const {document,request}=env,{state}=runtime;
 const node=(tag,text)=>{const n=document.createElement(tag);if(text!==undefined)n.textContent=text;return n;};
 const element=node('section');element.className='platform-connect-interaction collaboration-startup-card';
 const title=node('h3','开始协作开发'),summary=node('p'),flow=node('p'),permission=node('p'),blocker=node('p');blocker.setAttribute('role','status');
 function mergeChoices(title,name,choices){
  const group=node('fieldset'),inputs=[],hint=node('p');
  group.className='collaboration-startup-merge';group.append(node('legend',title));
  for(const [value,label] of choices){
   const row=node('label'),input=node('input');
   input.type='radio';input.name=`${(initial.data||initial).operation_id}-${name}`;input.value=value;
   row.append(input,node('span',label));group.append(row);inputs.push(input);
  }
  group.append(hint);
  return {group,inputs,hint};
 }
 const {group:mergeOptions,inputs:mergeInputs,hint:mergeHint}=mergeChoices('子任务合入','subtask-merge',[
  ['auto','自动合入'],['lead_review','评审后合入']
 ]);
 const {group:finalOptions,inputs:finalInputs,hint:finalHint}=mergeChoices('最终合入','final-merge',[
  ['manual','手动确认'],['auto','自动合入']
 ]);
 const selectFinal=auto=>{finalInputs[0].checked=!auto;finalInputs[1].checked=!!auto;};
 const settings=node('details'),settingsTitle=node('summary','调整设置'),overview=node('span');
 settingsTitle.append(overview);settings.append(settingsTitle);
 function field(label,control,name=label){
  const row=node('label',label);control.className='field-control';control.setAttribute('aria-label',name);
  row.append(control);settings.append(row);return control;
 }
 const mode=field('交付方式',node('select'));
 for(const [value,label] of [['code','代码开发：Review 与合入'],['task_branch','仅发布任务分支'],['non_code','非代码任务']]){const o=node('option',label);o.value=value;mode.append(o);}
 const target=field('目标分支',node('input'),'最终目标分支');target.type='text';target.maxLength=256;
 const options=initial.data||initial,builtin=options.selection.root.provider==='builtin';
 const integration=builtin?null:field('集成验证',node('select'),'最终集成和验证任务');
 const backend=field('执行者',node('select'),'任务执行者');
 const publication=options.selection.code_policy?.publication;
 if(publication){
  const download=node('button','下载确认版本');
  download.type='button';download.className='text-button';
  download.addEventListener('click',async()=>{
   const generation=scope.generation();
   download.disabled=true;
   try{
    const file=await request('/v1/collaboration/tasksets',{...state.info,caller:{kind:'human',id:state.operator},action:'export',task_set:options.selection.root.scope,version:publication.version},undefined,55000);
    if(disposed||!scope.current(generation))return;
    const link=node('a'),url=URL.createObjectURL(new Blob([Uint8Array.from(atob(file.data),c=>c.charCodeAt(0))],{type:'application/zip'}));
    link.href=url;link.download='tasks-v'+publication.version+'.zip';link.click();env.window.setTimeout(()=>URL.revokeObjectURL(url),30000);
   }catch(e){feedback.textContent=e.message;}
   finally{download.disabled=false;}
  });
  settings.append(download);
 }
 const taskScope=node('div');
 if(!publication)settings.append(taskScope);
 const canAdd=state.workerManagement&&options.schema===2&&!options.selection.team_id;
 const hasRemote=canAdd||options.devices?.length;
 for(const [value,label] of [['dsh','DSH（默认）'],...(options.codex_model?[['codex','本机 Codex']]:[]),...(hasRemote?[['remote','远程 Codex']]:[])]){const o=node('option',label);o.value=value;backend.append(o);}
 const devices=node('fieldset'),choices=new Map();
 devices.className='collaboration-startup-devices';settings.append(devices);
 const legend=node('legend');legend.append(node('span','执行设备（可多选）'));
 const add=node('button','添加设备'),availability=node('p');
 add.type='button';add.className='text-button';legend.append(add);
 add.addEventListener('click',()=>actions.addWorker(add));

 const parallelRow=node('div'),parallelControls=node('div'),parallelHint=node('span','请先选择执行设备');
 parallelRow.className='startup-parallel';parallelControls.className='startup-parallel-controls';
 const slider=node('input'),parallel=node('input'),maximum=node('span');
 slider.type='range';slider.setAttribute('aria-label','调整并发上限');
 parallel.type='number';parallel.inputMode='numeric';parallel.required=true;parallel.className='field-control';parallel.setAttribute('aria-label','并发上限');
 parallel.min=slider.min='1';parallel.max=slider.max='31';
 parallelControls.append(node('span','1'),slider,maximum,parallel);
 parallelRow.append(node('span','并发上限'),parallelControls,parallelHint);settings.append(parallelRow);
 const recipients=node('p');recipients.className='collaboration-startup-recipients';
 const selectedDevices=()=> (op.devices||[]).filter(d=>choices.get(d.id)?.input.checked);
 const deviceModel=d=>d.model?`OpenAI ${d.model} · 推理强度配置 ${d.choice?.effort||'low'}`:'';
 const deviceLabel=d=>(d.name?d.name+' · ':'')+d.host+' · '+d.id.slice(0,10)+(d.runtime?' · Codex · '+d.runtime:'');
 const environment=node('p');settings.append(environment);
 let previousParallel;
 const remote=()=>mode.value==='code'&&backend.value==='remote';
 const usingCodex=()=>remote()||mode.value==='code'&&backend.value==='codex';
 const controls=node('div');controls.className='platform-connect-actions';
 const start=node('button','开始协作'),cancel=node('button','取消'),open=node('button','进入协作');
 for(const b of [start,cancel,open])b.type='button';start.className='primary';cancel.className=open.className='text-button';
 const feedback=node('p');feedback.setAttribute('role','status');
 controls.append(start,cancel,open);element.append(title,summary,flow,mergeOptions,finalOptions,settings,recipients,permission,availability,blocker,controls,feedback);
 let op=initial,version=0,disposed=false;
 const selectedMergeMode=()=>mergeInputs.find(input=>input.checked)?.value;
 function describe(){
  const code=mode.value==='code',mergeMode=remote()?'lead_review':selectedMergeMode();target.parentElement.hidden=!code;mergeOptions.hidden=finalOptions.hidden=!code;
  backend.parentElement.hidden=!(op.codex_model||hasRemote)||!code;
  if(!code)backend.value='dsh';

  add.hidden=!remote()||!canAdd||op.status!=='waiting';
  add.disabled=scope.busy(op.operation_id);
  devices.hidden=!remote();
  const selected=selectedDevices();
  const hosts=new Map(selected.map(d=>[d.device||d.id,d.max_workers||1]));
  const unavailable=selected.some(d=>!d.online||d.paused);
  const available=op.devices?.some(d=>d.online&&!d.paused&&d.available>0);
  availability.hidden=!remote()||op.status!=='waiting'||(!unavailable&&!!available);
  availability.textContent=unavailable?'已选设备离线或暂停，请调整设备选择。':op.devices?.length?'当前没有空闲设备，请核对设备状态或添加设备。':'还没有可选设备。添加后请返回勾选。';
  for(const d of op.devices||[]){
   const choice=choices.get(d.id);
   choice.label.textContent=deviceLabel(d);
   choice.input.disabled=op.status!=='waiting'||scope.busy(op.operation_id)||((!d.online||d.paused)&&!choice.input.checked);
   choice.hint.textContent=[d.online?'在线':'',d.reason,`可用 ${d.available}/${d.max_workers||1}`,deviceModel(d)].filter(Boolean).join(' · ');
  }
  if(remote()&&!op.initial.code_policy)for(const input of mergeInputs)input.checked=input.value==='lead_review';
  const fixed=remote()||!!op.initial.code_policy||op.schema===1||op.status!=='waiting';
  for(const input of mergeInputs){
   input.disabled=fixed||scope.busy(op.operation_id);
   input.parentElement.hidden=fixed;
  }
  if(usingCodex()){
   const limit=remote()?Math.min(31,[...hosts.values()].reduce((n,count)=>n+count,0)||1):1;
   const reduced=limit<Number(parallel.max);
   parallel.max=String(limit);
   if(previousParallel===undefined){
    previousParallel=parallel.value;
    if(op.status==='waiting')parallel.value='1';
   }
   if(limit===1||(reduced&&Number(parallel.value)>limit))parallel.value=String(limit);
  }else if(previousParallel!==undefined){parallel.value=previousParallel;previousParallel=undefined;parallel.max='31';}
  const needsDevice=remote()&&!selected.length;
  parallelControls.hidden=needsDevice;parallelHint.hidden=!needsDevice;
  slider.disabled=parallel.disabled=parallel.max==='1'||op.status!=='waiting'||scope.busy(op.operation_id);
  slider.max=maximum.textContent=parallel.max;
  if(parallel.value)slider.value=parallel.value;
  const executor=remote()?`远程 Codex · ${hosts.size} 台设备`:usingCodex()?'本机 Codex':code&&hasRemote?'DSH（可选远程 Codex）':code&&op.codex_model?'DSH（可选本机 Codex）':'DSH';
  overview.textContent=needsDevice?' · 远程 Codex · 待选择执行设备':` · ${executor} · 并发 ${parallel.value||'待填写'}`;
  environment.hidden=!usingCodex();
  recipients.textContent=remote()&&selected.length?'接收设备 · '+selected.map(d=>[deviceLabel(d),deviceModel(d)].filter(Boolean).join(' · ')).join('、'):'';
  environment.textContent=remote()?'名额跨 Room 共享 · 仅文本 · 沙箱禁网。未交付修改仅保存在原设备。'
   :usingCodex()?'仅文本 · 沙箱禁网 · 无第三方 MCP、插件或额外可写目录。工作时可只读访问系统 Command Line Tools 的 Python 框架。启动前通过一次只读模型请求检查登录和线程恢复。':'';
  flow.textContent=code?'':mode.value==='task_branch'?'发布任务分支并核验交付，不合入目标分支。':'按任务要求调查、分析并交付结果，不强制创建 Review 或合入。';
  const branchLabel=builtin?'协作分支':'Epic';
  mergeHint.textContent=op.schema===1?'旧启动卡片保留 Lead 评审后合入 Epic':!mergeMode?'合入方式不可用':mergeMode==='auto'?`子任务完成后自动合入 ${branchLabel}`:`Lead 评审通过后合入 ${branchLabel}`;
  const branch=target.value.trim(),destination=branch||'目标分支';
  const granted=op.selection.code_policy?.authorization?.merge_final;
  finalHint.textContent=finalInputs[1].checked
   ?`${granted?'合入已授权':'启动即授权自动合入'}，Lead 核验通过后自动合入 ${destination}`
   :`Lead 核验通过后，由你确认合入 ${destination}`;
  let notice='';
  if(remote())notice=selected.length
   ?'开始协作即授权所选设备接收源码和任务正文，并调用协作工具。授权仅限本次协作，不含部署。'
   :'请勾选允许接收源码和任务正文的设备。本次授权不含部署。';
  else if(usingCodex())notice=`TeamX 服务机 ${op.codex_host||"账号或主机待核对"} · 受管模型 ${op.codex_model}。本次授权不含部署。`;
  else notice=code?'本次授权不含部署。':'交付范围由本次任务和保存的授权限定。';
  permission.textContent=(code&&!branch?'请填写目标分支。':'')+notice;
  // Saved previews may predate automatic launch admission; confirmation checks current capabilities.
  const missing=(op.preflight?.missing||[]).filter(reason=>reason!=='automatic_subtask_merge_unavailable');
  const stage=({room_creation:'创建协作 Room',workspace_verification:'核对仓库',workspace_reservation:'预留工作区',workspace_preparation:'准备工作区',epic_preparation:'准备 Epic 分支',lead_preparation:'准备 Lead',dispatch:'启用派发'})[op.launch?.failed_stage];
  const progress=op.status==='accepted'&&stage?`${stage}时遇到问题。${op.launch.effects?.dispatch==='not_started'?'尚未派发任务。':'请核对原派发记录。'}`:'';
  blocker.textContent=progress+(op.blocker||(op.status==='waiting'&&code&&missing.length?'完整代码流程暂不可启动：'+missing.map(codeBlockerLabel).join('；'):''));
 }
 for(const control of [mode,target])control.addEventListener('input',()=>selectFinal(false));
 for(const control of [mode,target,parallel,slider,backend,...mergeInputs,...finalInputs])control.addEventListener('input',()=>{
  if(control===slider)parallel.value=slider.value;
  scope.clearError?.(op.operation_id);feedback.textContent='';describe();
 });
 function update(view){
  op=view.data||view;
  const changed=version!==op.version;
  for(const d of op.devices||[]){
   const choice=choices.get(d.id);
   if(!choice)continue;
   if(op.status==='waiting'&&(choice.model!==d.model||choice.effort!==d.choice?.effort))choice.input.checked=false;
   choice.model=d.model;choice.effort=d.choice?.effort;
  }
  if(changed||JSON.stringify([...choices.keys()])!==JSON.stringify((op.devices||[]).map(d=>d.id))){
   const checked=new Set(changed?[]:selectedDevices().map(d=>d.id));
   choices.clear();devices.replaceChildren(legend);
   for(const d of op.devices||[]){
    const row=node('label'),input=node('input'),copy=node('span'),hint=node('small');
    input.type='checkbox';input.value=d.id;input.checked=op.worker_backend==='remote'||checked.has(d.id);
    input.addEventListener('input',()=>{feedback.textContent='';describe();});
    const label=node('span');copy.append(label,hint);row.append(input,copy);devices.append(row);
    choices.set(d.id,{input,hint,label,model:d.model,effort:d.choice?.effort});
   }
  }
  if(changed){
   previousParallel=undefined;backend.value=op.worker_backend||'dsh';version=op.version;mode.value=op.selection.delivery_mode||'code';target.value=op.selection.target_branch||op.selection.code_policy?.target?.name||'';parallel.value=String(op.selection.max_parallel_workers||3);
   const mergeMode=op.schema===1?'lead_review':op.selection.subtask_merge_mode||op.selection.code_policy?.subtask_merge_mode||(mode.value!=='code'?'auto':'');
   for(const input of mergeInputs)input.checked=input.value===mergeMode;
   selectFinal(op.selection.code_policy?.authorization?.merge_final);
   if(!publication){
    taskScope.replaceChildren();
    for(const task of op.tasks||[]){
     const item=node('p',`#${task.ref.native_id} ${task.title}`);
     taskScope.append(item);
    }
   }
   if(integration){
    integration.replaceChildren();const empty=node('option','请选择最终集成和验证任务');empty.value='';integration.append(empty);
    for(const t of op.tasks||[]){if(t.kind==='epic')continue;const o=node('option',`#${t.ref.native_id} ${t.title}`);o.value=t.ref.native_id;integration.append(o);}
    integration.value=op.selection.integration?.native_id||'';
   }
  }
  const waiting=op.status==='waiting',busy=scope.busy(op.operation_id),terminal=['completed','cancelled'].includes(op.status);
  if(terminal)scope.clearError(op.operation_id);
  title.textContent=op.status==='completed'?'协作已启动':op.status==='cancelled'?'已取消协作启动':waiting?'开始协作开发':'协作启动待核对';
  const root=(op.tasks||[]).find(t=>t.ref.native_id===op.selection.root.native_id);
  const repo=op.selection.code_policy?.bindings?.repository_binding?.repository;
  summary.textContent=publication?`内置任务 · ${root?.title||op.selection.root.scope} · v${publication.version} · ${publication.digest.slice(0,12)}\n仓库 ${repo.instance}/${repo.repository_id}`:`${op.selection.root.scope} · #${op.selection.root.native_id}${root?' · '+root.title:''}`;
  const final=builtin&&op.tasks?.find(t=>sameTask(t.ref,op.selection.integration));
  if(builtin){
   const tasks=(op.tasks||[]).filter(t=>!sameTask(t.ref,op.selection.root)&&!isIntegrationStep(t.ref));
   const plan=isIntegrationStep(final?.ref)?'各项完成后，TeamX 将汇集成果并做最终验证。':final?`由「${final.title}」负责最终验证。`:waiting?'旧卡缺少最终任务，请取消后重新准备。':'';
   summary.textContent+=`\n共 ${tasks.length} 项任务。${plan}`;
  }
  if(!publication&&op.account_binding){
   summary.textContent+='\n'+[op.selection.root.instance,op.account_name,`纳入 ${op.tasks.length} 项（含根任务）`].filter(Boolean).join(' · ');
  }
  for(const control of [mode,target,integration,backend].filter(Boolean))control.disabled=!waiting||busy;
  for(const input of finalInputs)input.disabled=!waiting||busy||op.schema!==2||!!op.initial.code_policy&&!publication;
  if(op.initial.code_policy){mode.disabled=true;target.disabled=true;}
  settings.hidden=terminal;start.hidden=terminal;cancel.hidden=!waiting;open.hidden=!op.launch?.room;
  start.disabled=busy||scope.observationFailed()||builtin&&waiting&&!final;cancel.disabled=busy;start.textContent=busy?(remote()?'正在核对远程设备与协作环境…':usingCodex()?'正在核对本机 Codex 与协作环境…':'正在核对并启动…'):waiting?'开始协作':'核对并继续原启动';
  feedback.textContent=scope.error(op.operation_id)||'';describe();
 }
 async function submit(cancelling){
  if(scope.busy(op.operation_id))return;
  if(!cancelling&&remote()&&(!selectedDevices().length||selectedDevices().some(d=>!d.online||d.paused)||selectedMergeMode()!=='lead_review')){feedback.textContent='请确认至少一台在线且未暂停的设备和 Lead 评审后合入。';settings.open=true;return;}
  if(!cancelling && mode.value==='code' && !selectedMergeMode()){feedback.textContent='子任务合入方式不可用，请刷新后核对原启动卡片。';return;}
  if(!cancelling && mode.value==='code' && finalInputs[1].checked && !target.value.trim()){feedback.textContent='自动合入需要明确最终目标分支。';settings.open=true;target.focus();return;}
  if(!cancelling && (integration&&!integration.value||!parallel.reportValidity())){feedback.textContent=integration?'请选择集成验证任务，并核对并发上限。':'请核对并发上限。';settings.open=true;return;}
  const generation=scope.generation(),id=op.operation_id;
  const selected=integration?(op.tasks||[]).find(t=>t.ref.native_id===integration.value):null;
  const deviceChoices=Object.fromEntries(selectedDevices().filter(d=>d.choice).map(d=>[d.id,d.choice]));
  const payload={...actions.identity(op),service_epoch:state.catalog.service_epoch,version:op.version,...(!cancelling?{...(op.codex_model||hasRemote?{worker_backend:backend.value}:{}),...(remote()?{devices:selectedDevices().map(d=>d.id),...(Object.keys(deviceChoices).length?{device_choices:deviceChoices}:{})}:{}),delivery_mode:mode.value,target_branch:mode.value==='code'?target.value.trim():'',...(mode.value==='code'&&op.schema===2?{subtask_merge_mode:selectedMergeMode(),merge_final:finalInputs[1].checked}:{}),...(selected?{integration:selected.ref}:{}),max_parallel_workers:Number(parallel.value)}:{})};
  scope.begin(id);
  try {
   const receipt=await request('/v1/collaboration/startup-'+(cancelling?'cancel':'confirm'),payload,undefined,usingCodex()?95000:55000);
   if(!scope.current(generation)||disposed)return;actions.accept(receipt);
  }catch(error){
   if(!scope.current(generation)||disposed)return;
   const uncertain=error instanceof SyntaxError||error instanceof TypeError||error.code==='request_timeout'||[502,503,504].includes(error.status);
   let message=error.message;
   if(error.code==='code_policy_unsupported'){
    const missing=error.codePreflight?.missing;
    message=`完整代码流程暂不可启动：${missing?.length?missing.map(codeBlockerLabel).join('；'):'请核对上方缺少的能力'}。尚未开始协作。`;
   }else if(uncertain||!message){
    message=cancelling?'取消结果待核对，请查看原卡片进度。':'启动结果待核对，请查看原卡片进度。';
   }
   scope.setError(id,message);
  }finally{
   if(scope.current(generation)&&!disposed){
    // Re-read the original operation before allowing another confirmation.
    try{await actions.reconcile();}
    finally{if(scope.current(generation))scope.end(id);}
   }
  }
  // A recovered receipt can also point to a Room missing from the old catalog.
  if(scope.current(generation)&&!disposed&&op.status==='completed')await runtime.refresh();
 }
 start.addEventListener('click',()=>void submit(false));cancel.addEventListener('click',()=>void submit(true));
 open.addEventListener('click',()=>actions.openCollaboration(op.launch?.room));
 update(initial);
 return {element,update,focus(){start.focus();},dispose(){disposed=true;element.remove();}};
}
