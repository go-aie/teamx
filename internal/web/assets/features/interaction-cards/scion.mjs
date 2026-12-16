import {createSelectionCard} from "./selection.mjs";
import {createConnectionCard,updateConnectionCard} from "./connection.mjs";
import {scionPATURL} from "../scion-authorization.mjs";
import {connectionResult,selectionResult,accountChoice} from "./results.mjs";
import {accountLabel,chooseAccount,accountRows} from "./controls.mjs";
import {createScionAccountLogin,createScionLoginFields} from "../scion-account-login.mjs";
import {scionWorkspaceHelp,scionWorkspaceStatus,canRetryScionWorkspace} from "../scion-workspace.mjs";
export function createScionCards(context) {
  const {env,runtime,actions,scope,connectionsUI}=context,{document,request}=env,{state}=runtime;
  const scionLogin=createScionAccountLogin({env,runtime,connectionsUI,current:generation=>generation===undefined ? scope.generation() : scope.current(generation),
    onSaved:continueAccount,renderCard:card=>card.update({data:card.op})});
  const spec={label:"Scion 连接",platform:"Scion",authorizationStage:"登录 Scion",failureHint:"可在完整设置中核对账号。",settings:()=>actions.openSettings(),
    update:(card,op)=>updateConnectionCard({scope,spec},card,op),
    result(op){
      const result=connectionResult(op,"Scion ");
      if(op.status!=="completed"){
        result.details=op.error_code==="connection_conflict" ? "账号可能已连接，请先在完整设置中核对已有连接。" :
          op.connection.status==="connected" ? "已保存的连接会保留。" :
          op.connection.status==="applied" ? "连接已保存，账号核验未确认。" : "本次登录已结束。";
      }
      return result;
    },
    presentation(card,op,{terminal,continuation}){
      const e=card.fields,waiting=op.status==="waiting" && op.target_available;
      card.heading.textContent=op.name==="Scion" ? "连接 Scion" : op.name+" · Scion";
      card.qr.hidden=card.link.hidden=card.steps.hidden=true;
      card.steps.textContent="";
      e.panel.hidden=card.login.hidden=!waiting;
      card.login.disabled=e.pat.disabled=e.origin.disabled=scope.busy(op.operation_id) || scope.observationFailed();
      if(!waiting || card.observedVersion!==op.version)card.clearSensitive();
      card.observedVersion=op.version;
      if(op.origin)e.origin.value=op.origin;
      e.originLabel.hidden=!!op.origin;
      e.impact.hidden=!op.origin;e.impact.textContent=op.origin || "";
      e.updateLink();
      if(terminal){
        if(op.status==="unknown"){
          const effect=op.connection.status==="applied" ? "连接已保存，账号核验未确认。" : "登录结果未确认。";
          card.hint.textContent=effect+"请先在完整设置中核对账号，避免重复登录。"+(continuation?.mode==="inbox" ? card.hint.textContent : "");
        }
      }else if(op.target_available){
        const next=continuation?.mode==="inbox" ? "完成后助理会继续处理。" : "完成后可发消息请助理继续。";
        card.hint.textContent=op.status==="cancelling" ? "正在取消登录，已保存的连接会保留。" :
          (waiting ? (op.error_code==="credential_rejected" ? "登录失败，请核对 PAT 后重新填写。" : "请在卡片中填写 PAT，勿发到聊天中。") : "可关闭页面，登录进度会保留。")+next;
      }
    }
  };
  function connection(op){
    const card=createConnectionCard({...context,spec},op),id=op.operation_id,generation=scope.generation();
    const e=card.fields=createScionLoginFields(document,id,submit);
    card.el.insertBefore(e.panel,card.link.parentElement);
    const login=card.login=document.createElement("button");
    login.type="button";login.className="primary";login.textContent="登录并继续";
    card.link.parentElement.insertBefore(login,card.cancel);
    login.addEventListener("click",submit);
    card.clearSensitive=()=>{e.pat.value="";};
    const dispose=card.dispose;
    card.dispose=()=>{card.disposed=true;card.clearSensitive();dispose();};
    async function submit(){
      if(card.disposed || !scope.current(generation) || login.hidden || login.disabled || scope.busy(id))return;
      const url=scionPATURL(e.origin.value.trim()),version=card.op.version;
      if(!url || !e.pat.value.trim()){
        card.clearSensitive();card.feedback.textContent="请填写有效的 HTTPS 实例地址和 PAT。";return;
      }
      scope.begin(id);
      try{
        const pending=request("/v1/platforms/interactions/login",{...actions.identity(card.op),version,origin:new URL(url).origin,pat:e.pat.value.trim()},undefined,15000);
        card.clearSensitive();
        const receipt=await pending;
        if(scope.current(generation)){actions.accept(receipt);void actions.reconcile();}
      }catch(error){
        card.clearSensitive();
        if(!scope.current(generation))return;
        const current=await actions.readOperation(id);
        if(scope.current(generation) && (!current || current.version===version))scope.setError(id,
          connectionsUI.connectionValidationErrors[error.code] || "登录未确认，请核对原卡片进度。不会自动重发 PAT。");
      }finally{
        if(scope.current(generation))scope.end(id);
      }
    }
    return card;
  }
  async function continueAccount(card,saved,flow) {
    const generation=scope.generation(),id=card.op.operation_id,version=flow.selectionVersion,draft=flow.selectionDraft;
    try {
      const current=await actions.readOperation(id);
      if(!scope.current(generation))return;
      if(scope.observationFailed() || !current || current.status!=="waiting" || !current.target_available || current.version!==version || card.editVersion!==version || JSON.stringify(card.draft)!==draft)throw Object.assign(Error("changed selection"),{code:"conflict"});
      await card.candidateRead;await card.reloadCandidates();
      if(!scope.current(generation) || card.disposed)return;
      if(card.editVersion!==version || JSON.stringify(card.draft)!==draft || card.op.status!=="waiting" || !card.op.target_available || card.rows.get(saved.id)?.version!==saved.version)throw Object.assign(Error("changed selection"),{code:"conflict"});
      card.draft={platform_id:saved.id,platform_version:saved.version,name:saved.name};card.dirty=true;
      await card.submitDraft();
    }catch(error){if(scope.current(generation) && !card.disposed)scope.setError(id,error.code==="conflict" ? "连接已保存，但原选择或账号已变化；请刷新账号并核对后提交。" : "连接已保存，原选择暂未确认；请核对卡片后继续。");}
  }
  function selection(op) {
    const account=op.input.kind==="account";
    const spec={controlType:"radio",
      build(card,{input,update,load,submit}) {
        if(account) {
          const login=document.createElement("button");login.type="button";login.dataset.scionLogin="true";login.textContent="登录 Scion";login.className="text-button";login.hidden=true;
          card.actions.insertBefore(login,card.submit);
          const loginChoices=document.createElement("div");loginChoices.className="platform-connect-actions";loginChoices.hidden=true;card.el.append(loginChoices);
          Object.assign(card,{login,loginChoices,reloadCandidates:()=>load(false),submitDraft:submit});
          scionLogin.attach(card);
          login.addEventListener("click",()=>card.scionLogin?.open ? scionLogin.start(card) : scionLogin.open(card,card.loginConnections?.length===1 && !card.rows.size ? card.loginConnections[0] : null));
          card.clearSensitive=()=>{card.scionLogin.pat.value="";};
          return;
        }
        card.query=input("筛选仓库名称、简介或组织/仓库前缀");
        const workspaceOption=document.createElement("div"),workspaceLabel=document.createElement("label"),workspaceCheck=document.createElement("input"),workspaceHelp=document.createElement("p"),workspaceStatus=document.createElement("p"),workspaceRetry=document.createElement("button");
        workspaceOption.hidden=true;workspaceLabel.className="workspace-check";workspaceCheck.type="checkbox";workspaceCheck.setAttribute("aria-label","同时设为工作仓库");const workspaceTitle=document.createElement("span");workspaceTitle.textContent="同时设为工作仓库";workspaceLabel.append(workspaceCheck,workspaceTitle);workspaceHelp.className="quiet";workspaceHelp.id=`scion-workspace-help-${op.operation_id}`;workspaceCheck.setAttribute("aria-describedby",workspaceHelp.id);workspaceOption.append(workspaceLabel,workspaceHelp);workspaceStatus.className="quiet interaction-workspace-status";workspaceStatus.setAttribute("role","status");workspaceRetry.type="button";workspaceRetry.className="text-button interaction-workspace-action";workspaceRetry.textContent="重试工作仓库";workspaceRetry.hidden=true;
        card.fields.append(workspaceOption);card.el.append(workspaceStatus,workspaceRetry);Object.assign(card,{workspaceOption,workspaceCheck,workspaceHelp,workspaceStatus,workspaceRetry});
        workspaceCheck.addEventListener("change",()=>{if(!card.op.workspace_offer || card.op.status!=="waiting")return;card.draft.workspace={enabled:workspaceCheck.checked,workspace_version:card.op.workspace_offer.workspace_version};card.dirty=true;});
        workspaceRetry.addEventListener("click",async()=>{
          const id=card.op.operation_id,generation=scope.generation();if(scope.busy(id) || !canRetryScionWorkspace(card.op.workspace))return;scope.begin(id);card.workspaceError="";update();
          try {await request("/v1/platform/scion/workspace/retry",{service_epoch:state.catalog?.service_epoch,room_id:card.op.room_id,room_instance:card.op.room_instance,caller:{kind:"human",id:state.operator},operation_id:card.op.workspace.operation_id});}
          catch(error){if(scope.current(generation))card.workspaceError=error.code==="conflict" ? "工作区或连接已变化，请到工作目录中核对仓库设置。" : "重试结果待确认，请刷新后核对。";}
          finally{if(scope.current(generation)){scope.end(id);void actions.reconcile();}}
        });
      },
      describe(card,op){card.heading.textContent=account ? "选择 Scion 账号" : "选择 Scion 仓库";card.selected.textContent=account ? card.draft.platform_id ? `已选连接：${card.draft.name || card.draft.platform_id}` : `请选择${op.input.origin ? ` ${op.input.origin} 的` : ""}已核验 Scion 账号；没有账号请打开完整设置登录` : card.draft.repository ? `已选仓库：${card.draft.repository.name}` : "请选择一个仓库";},
      checked:(card,id)=>account ? card.draft.platform_id===id : card.draft.repository?.name===id,
      searchHidden:()=>account,
      update(card,{active,busy,waiting}) {
        const op=card.op;
        if(!account) {
          card.workspaceOption.hidden=!active || !op.workspace_offer;
          card.workspaceCheck.checked=card.draft.workspace?.enabled ?? true;card.workspaceCheck.disabled=!active || busy;
          card.workspaceHelp.textContent=op.workspace_offer ? scionWorkspaceHelp(op.workspace_offer.members) : "";
          card.workspaceStatus.textContent=scionWorkspaceStatus(op.workspace);card.workspaceStatus.hidden=!op.workspace;
          card.workspaceRetry.hidden=!canRetryScionWorkspace(op.workspace);card.workspaceRetry.disabled=busy;
        } else {
          card.login.hidden=!active;
          card.login.disabled=busy || card.searchBusy;
          card.login.textContent=card.loginConnections?.length===1 && !card.rows.size ? "重新登录 Scion" : "登录 Scion";
          card.login.className=!card.rows.size ? "primary" : "text-button";
          card.submit.className=!card.rows.size ? "text-button" : "primary";
          card.loginChoices.hidden=!active || !card.loginConnections?.length || card.loginConnections.length===1 && !card.rows.size;
          for(const button of card.loginChoices.children)button.disabled=!active || busy || card.searchBusy;
          {
            card.submit.disabled ||= card.searchBusy || !card.candidatesReady || !card.draft.platform_id || card.rows.get(card.draft.platform_id)?.version!==card.draft.platform_version;
            if(waiting && card.candidatesReady && !card.rows.size) {
              card.status.textContent=card.loginConnections?.length ? "Scion 登录已失效，请重新登录" : "尚未登录 Scion";
              card.selected.textContent="登录并保存连接后，将继续本次接入。";
            } else if(waiting && !card.candidatesReady) {
              card.status.textContent=card.searchBusy ? "正在读取 Scion 账号…" : "Scion 账号状态暂未确认";
            }
          }
          {
            const hasChoices=card.candidatesReady && card.rows.size>0;
            card.search.hidden=!active || !card.loaded || card.searchBusy || card.candidatesReady && !hasChoices;
            card.search.textContent=card.candidatesReady ? "刷新账号" : "重试读取账号";
            card.submit.hidden=!waiting || !hasChoices;
            card.cancel.hidden=!waiting || !hasChoices && op.target_available;
            card.reload.hidden ||= !hasChoices;
          }
          if(active)card.hint.textContent="可直接填写 PAT 登录并继续接入，也可打开完整设置。";
          card.feedback.textContent=scope.error(op.operation_id) || card.scionLogin?.error || card.feedback.textContent;
          scionLogin.render(card);
        }
        if(card.workspaceError)card.feedback.textContent=card.workspaceError;
      },
      busy:card=>account && scionLogin.busy(card),
      canSubmit:card=>!account || !(card.searchBusy || !card.candidatesReady || !card.draft.platform_id || card.rows.get(card.draft.platform_id)?.version!==card.draft.platform_version),
      beforeSubmit(card){if(!account && card.op.workspace_offer && !card.draft.workspace){card.draft.workspace={enabled:card.workspaceCheck.checked,workspace_version:card.op.workspace_offer.workspace_version};card.dirty=true;}},
      pageToken:(card,append)=>append ? card.pageToken : card.repositoryToken || "",nextPage:r=>r.next_page_token || "",
      reading(card){if(account)card.submit.disabled=true;},
      async read(_,{identity,query,pageToken}){const [data,platforms]=await Promise.all([request("/v1/platforms/selection-interactions/candidates",{...identity,query,page_token:pageToken},undefined,35000),account ? runtime.platformRead.read() : null]);return account ? {accounts:data,platforms} : data;},
      rows(r){if(account)return accountRows(r.accounts);const rows=r.repositories;if(!Array.isArray(rows) || rows.some(r=>typeof r.name!=="string" || !Number.isSafeInteger(r.created_at_ms) || r.created_at_ms<=0 || typeof r.description!=="string"))throw Error("invalid repositories");return rows;},
      id:item=>account ? item.id : item.name,
      label:item=>account ? `${accountLabel(item)}${item.account?.instance ? ` · ${item.account.instance}` : ""}` : `${item.name}${item.description ? ` · ${item.description}` : ""}`,
      choose(card,item){if(account)chooseAccount(card,item);else card.draft.repository={name:item.name,created_at_ms:item.created_at_ms};},
      loaded(card,result,{pageToken}) {if(!account){card.repositoryToken=pageToken;return;}
        card.scionManaged=result.platforms.scion_managed_program===true;
        card.loginConnections=(result.platforms.platforms || []).filter(c=>c.provider==="scion" && c.validation?.status!=="valid" && (!card.op.input.origin || c.url===card.op.input.origin));
        card.loginChoices.replaceChildren(...card.loginConnections.map(connection=>{
          const button=document.createElement("button");button.type="button";button.className="text-button";
          button.textContent=`重新登录 · ${connection.name}${connection.validation?.username ? ` · ${connection.validation.username}` : ""} · ${connection.url}`;
          button.addEventListener("click",()=>scionLogin.open(card,connection));return button;
        }));
        if(!card.rows.size && !card.scionLogin.open && !card.scionLogin.flow && card.loginConnections.length<=1)scionLogin.open(card,card.loginConnections[0] || null,{focus:false});
      },
      feedback:(r,rows)=>account ? "" : `${rows.length ? "" : "没有匹配的仓库。"}${r.truncated ? `列表尚未读全，${r.next_page_token ? "可加载更多或" : "请"}输入组织/仓库前缀缩小范围。` : ""}`,
      result:op=>selectionResult(op,"Scion ",account ? "账号" : "仓库",account ? accountChoice(op) : op.draft?.repository?.name || ""),
      refresh:(card,load)=>account && card.op.status==="waiting" && card.op.target_available ? load() : undefined,
      dispose:card=>{if(account)scionLogin.detach(card);}
    };
    return createSelectionCard({...context,spec},op);
  }
  return {factories:[["scion","connect","scion_login",connection],...["account","repositories"].map(kind=>["scion","selection",kind,selection])],pending:scionLogin.pending,read:scionLogin.read};
}
