import {renderResult} from "./shell.mjs";
export function createSelectionCard({env,runtime,actions,scope,conversationUI,spec},op) {
  const {document,request}=env,{state}=runtime;
  const el=document.createElement("section");el.className="platform-connect-interaction platform-selection";el.dataset.interactionId=op.operation_id;
  const heading=document.createElement("strong"),status=document.createElement("p"),fields=document.createElement("div"),candidates=document.createElement("div"),feedback=document.createElement("p"),actionsElement=document.createElement("div"),hint=document.createElement("p");
  fields.className="platform-selection-fields";candidates.className="platform-selection-candidates";actionsElement.className="platform-connect-actions";status.setAttribute("role","status");status.tabIndex=-1;feedback.setAttribute("role","status");hint.className="quiet";
  const input=(label,type="text")=>{const host=document.createElement("label"),title=document.createElement("span"),field=document.createElement("input");title.textContent=label;field.type=type;field.className="field-control";host.append(title,field);fields.append(host);return field;};
  const search=document.createElement("button");search.type="button";search.textContent="搜索";search.className="text-button";
  const more=document.createElement("button");more.type="button";more.textContent="加载更多";more.className="text-button";more.hidden=true;
  const selected=document.createElement("p");selected.className="quiet";
  const submit=document.createElement("button");submit.type="button";submit.textContent=spec.submitLabel || "提交选择";submit.className="primary";
  const cancel=document.createElement("button");cancel.type="button";cancel.className="text-button";cancel.textContent="取消选择";
  const reload=document.createElement("button");reload.type="button";reload.className="text-button";reload.textContent="载入最新草稿";reload.hidden=true;
  const settings=document.createElement("button");settings.type="button";settings.className="text-button";settings.textContent="完整设置";settings.addEventListener("click",()=>spec.openSettings ? spec.openSettings(card) : actions.openSettings());
  actionsElement.append(submit,cancel,reload,settings);el.append(heading,status,fields,search,candidates,more,selected,actionsElement,hint,feedback);
  const card={el,element:el,op,heading,status,fields,candidates,feedback,actions:actionsElement,hint,name:null,query:null,search,more,selected,submit,cancel,reload,settings,dirty:false,editVersion:0,draft:null,rows:new Map(),searchGeneration:0,searchBusy:false,candidatesReady:false,queryValue:"",pageToken:"",loaded:false,disposed:false};
  spec.build(card,{input,document,update:()=>update(card.op),load,saveDraft,submit:submitDraft});
  search.addEventListener("click",()=>load(false));more.addEventListener("click",()=>load(true));
  card.query?.addEventListener("keydown",event=>{if(event.key==="Enter"){event.preventDefault();void load(false);}});
  reload.addEventListener("click",()=>{card.dirty=false;card.editVersion=0;update(card.op);void load(false);});
  submit.addEventListener("click",()=>submitDraft());cancel.addEventListener("click",()=>submitDraft(true));
  card.focus=()=>status.focus();
  card.update=view=>update(view.data);
  card.dispose=()=>{card.disposed=true;card.searchGeneration++;spec.dispose?.(card);card.el.remove();};
  card.refresh=()=>spec.refresh?.(card,()=>load(false));
  return card;

  function update(op) {
    card.op=op;const waiting=op.status==="waiting",busy=scope.busy(op.operation_id) || !!spec.busy?.(card);
    if(op.status!=="waiting" && op.result_version>0)scope.clearError(op.operation_id);
    if(!card.editVersion || (!card.dirty && card.editVersion!==op.version)) {
      card.draft=structuredClone(op.draft);card.editVersion=op.version;
      if(card.name && card.name.value!==(op.draft.name || ""))card.name.value=op.draft.name || "";
      if(!card.loaded && card.query)card.query.value=op.input.query || "";
      spec.loadDraft?.(card,op);
    }
    spec.describe(card,op);

    card.status.textContent=spec.status?.(card) || ({waiting:"请选择后提交",completed:"选择已保存",cancelled:"选择已取消",expired:"表单已过期"})[op.status] || "结果待核实";
    card.el.dataset.status=op.status;
    const active=waiting && op.target_available;
    for(const field of [card.name,card.query,card.mode,card.search,card.more,card.submit,card.cancel])if(field)field.disabled=!active || busy || card.searchBusy && (field===card.search || field===card.more);
    card.cancel.disabled=!waiting || scope.busy(op.operation_id);
    for(const [id,row] of card.rows){row.control.disabled=!active || busy;row.control.checked=spec.checked(card,id);}
    card.fields.hidden=!waiting || !card.fields.children.length;card.candidates.hidden=!waiting || !card.rows.size;card.search.hidden=spec.searchHidden(card) || !waiting;card.more.hidden=!waiting || !card.pageToken;
    card.submit.hidden=!waiting;card.cancel.hidden=!waiting;card.reload.hidden=!active || !(card.dirty && card.editVersion!==op.version);
    const continuation=op.continuation,reasons={member_paused:"Agent 已暂停",member_failed:"上次回合失败，需恢复处理",inbox_admission_blocked:"前方通知来源核验受阻",budget_exhausted:"执行预算已用完",backend_blocked:"Session 需要恢复",checkpoint_failed:"检查点需要恢复",session_rotating:"助理正在切换会话",session_recovering:"助理正在恢复",target_unavailable:"Agent 暂不可用",target_changed:"原 Agent 已替换",inbox_capacity:"Inbox 容量不足",inbox_busy:"Inbox 正忙",inbox_delivery_unconfirmed:"交付结果待核实"};
    card.hint.textContent=!op.target_available ? "原 Agent 已移除或替换，选择不会转交新成员。" : waiting ? "提交后由 Agent 核验并继续处理。可打开完整设置；关闭设置不会取消此选择。" : continuation?.state==="handled" ? "Agent 已核对选择；实际连接和关注结果以对话反馈为准。" : `选择结果已保存，${continuation?.mode==="inbox" ? "等待 Agent 接续" : "可发消息请 Agent 继续"}。${continuation?.blocked_reason ? `${reasons[continuation.blocked_reason] || "接续暂受阻"}。${continuation.blocked_reason === "session_recovering" ? "恢复后将自动接续。" : "可发消息主动继续。"}` : ""}`;
    if(op.target_available && continuation?.state==="page_only") card.hint.textContent="选择结果已保存，仅在页面提示，不会自动接续。";
    card.feedback.textContent=scope.error(op.operation_id) || (card.dirty && card.editVersion!==op.version ? "草稿已在其他位置更新。你的输入仍保留，请核对后载入最新草稿。" : waiting ? card.candidateFeedback || "" : "");
    card.hint.textContent=spec.hint?.(card,card.hint.textContent) || card.hint.textContent;
    spec.update?.(card,{active,busy,waiting});
    renderResult({document,conversationUI},card,op,spec.result);
    if(!card.loaded && active && !busy){card.loaded=true;void load(false);}
  }

  function load(append) {
    if(card.candidateRead)return card.candidateRead;
    const pending=readCandidates(append).finally(()=>{if(card.candidateRead===pending)card.candidateRead=null;});
    card.candidateRead=pending;return pending;
  }

  async function readCandidates(append) {
    const generation=scope.generation(),requestVersion=++card.searchGeneration,query=append ? card.queryValue : (card.query?.value || "");
    const pageToken=spec.pageToken(card,append);
    card.searchBusy=true;card.search.disabled=true;card.more.disabled=true;
    spec.reading?.(card);
    try {
      const result=await spec.read(card,{query,pageToken,identity:actions.identity(card.op)});
      if(!scope.current(generation) || card.disposed || requestVersion!==card.searchGeneration)return;
      card.queryValue=query;card.pageToken=spec.nextPage(result);
      if(!append){card.rows.clear();card.candidates.replaceChildren();spec.clear?.(card);}
      const rows=spec.rows(result);
      for(const item of rows){const id=spec.id(item);if(card.rows.has(id))continue;
        const row=document.createElement("label"),control=document.createElement("input"),text=document.createElement("span");control.type=spec.controlType;control.name=`selection-${card.op.operation_id}`;control.value=String(id);
        text.textContent=spec.label(item);spec.row?.(card,row,item);
        row.append(control,text);card.candidates.append(row);card.rows.set(id,{control,version:item.version});
        control.addEventListener("change",()=>{card.dirty=true;spec.choose(card,item,control.checked);update(card.op);});
      }
      card.candidatesReady=true;await spec.loaded?.(card,result,{pageToken});
      card.candidateFeedback=spec.feedback(result,rows);
    }catch(error){if(scope.current(generation) && !card.disposed){card.candidatesReady=false;spec.readFailed?.(card,error);card.candidateFeedback=spec.readError?.(card,error) || (error.code==="conflict" ? "账号或表单已变化，请 Agent 查询原选择，或在完整设置中核对。" : error.code==="permission_denied" || error.code==="forbidden" ? "当前账号权限不足，请核对账号授权或进入完整设置；未替换选择。" : "候选读取失败，请刷新账号、重试搜索或进入完整设置。");}}
    finally{if(scope.current(generation) && !card.disposed){card.searchBusy=false;update(card.op);}}
  }

  async function saveDraft() {
    const id=card.op.operation_id;if(!card.dirty || scope.busy(id) || card.op.status!=="waiting" || card.editVersion!==card.op.version)return;
    const generation=scope.generation();scope.begin(id);
    try{
      const receipt=await request("/v1/platforms/selection-interactions/update",{...actions.identity(card.op),version:card.editVersion,draft:structuredClone(card.draft)},undefined,5000);
      if(!scope.current(generation) || card.disposed)return;
      card.dirty=false;card.editVersion=receipt.version;actions.accept(receipt);
    }catch(error){if(scope.current(generation) && !card.disposed)scope.setError(id,"草稿保存结果未确认，请核对原卡片；未自动重试。");}
    finally{if(scope.current(generation) && !card.disposed){scope.end(id);void actions.reconcile();}}
  }

  async function submitDraft(cancel=false) {
    const id=card.op.operation_id;if(scope.busy(id))return;
    if(!cancel && spec.canSubmit && !spec.canSubmit(card))return;
    const generation=scope.generation(),identity=actions.identity(card.op);
    let version=card.editVersion;
    if(!cancel)spec.beforeSubmit?.(card);
    scope.begin(id);
    try {
      if(!cancel && card.dirty){const updated=await request("/v1/platforms/selection-interactions/update",{...identity,version,draft:structuredClone(card.draft)},undefined,5000);version=updated.version;if(!scope.current(generation) || card.disposed)return;card.editVersion=version;card.dirty=false;}
      const receipt=await request(`/v1/platforms/selection-interactions/${cancel ? "cancel" : "submit"}`,{...identity,version},undefined,40000);
      if(!scope.current(generation) || card.disposed)return;
      card.dirty=false;actions.accept(receipt);
      if(receipt.continuation?.room_seq > state.lastSeq) {
        runtime.changed("messages");
        void runtime.observe("messages");
      }
    }catch(error){if(scope.current(generation) && !card.disposed)scope.setError(id,error.code==="conflict" ? "草稿、账号或成员已变化；请核对最新草稿或请 Agent 查询原选择。" : error.code==="request" ? "选择无效，请核对账号和所选内容后提交。" : error.code==="permission_denied" || error.code==="forbidden" ? "当前账号权限不足，选择未提交。请核对账号及所选内容的访问权限后重试。" : "提交结果未确认，正在查询原选择。请核对结果后继续。");}
    finally{if(scope.current(generation) && !card.disposed){scope.end(id);void actions.reconcile();}}
  }
}
