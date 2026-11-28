import {createConnectionCard,updateConnectionCard} from "./connection.mjs";
import {createSelectionCard} from "./selection.mjs";
import {connectionResult,selectionResult,accountChoice} from "./results.mjs";
import {selectField,accountLabel,chooseAccount,accountRows} from "./controls.mjs";
export function createGitLabCards(context) {
  const {env,runtime,actions,scope,settingsUI,connectionsUI,gitlabUI,authorization}=context,{document,request}=env,{$}=runtime;
  const active=op=>!scope.observationFailed() && op.target_available && ["waiting","running"].includes(op.status);
  const connectionSpec={label:"GitLab 连接",platform:"GitLab",applicationLabel:"前往 GitLab 管理应用 ↗",applicationStage:"检查 GitLab 应用",authorizationStage:"授权 GitLab 账号",
    settings:card=>card.op.setup ? openGitLabInteractionSettings(card) : actions.openSettings(),
    authorize:card=>card.op.setup ? openGitLabInteractionSettings(card) : authorization.authorize(authorization.context(card.op)),result:op=>connectionResult(op,"GitLab "),presentation};
  connectionSpec.update=(card,op)=>updateConnectionCard({scope,spec:connectionSpec},card,op);
  function presentation(card,op,{terminal,continuation}) {
    if(active(op))card.hint.textContent=`请在 ${op.origin} 授权${op.account_username ? `账号 ${op.account_username}` : "指定账号"}。${continuation?.mode==="inbox" ? "结果已订阅，将经 Inbox 等待 Agent 接续。" : "完成后可发消息请 Agent 继续。"}`;
    card.applicationLink.hidden=true;card.applicationLink.removeAttribute("href");
    if(op.setup && active(op)) {
      const setup=op.setup;
      try{const u=new URL(setup.applications_url);if(u.protocol==="https:" && u.origin===new URL(op.origin).origin && u.pathname==="/-/user_settings/applications"){card.applicationLink.href=u.href;card.applicationLink.hidden=false;}}catch{}
      card.hint.textContent=`实例：${setup.origin}。官方应用管理：${setup.applications_url}。回调地址：${setup.redirect_uri || "请先配置服务地址"}。所需 scopes：${setup.scopes.join("、")}。请在完整设置填写应用凭据并授权；关闭设置后仍可继续原操作。${setup.applications.some(a=>!a.compatible) ? "已有应用不兼容，请在完整设置核对回调和权限。" : ""}${continuation?.mode==="inbox" ? "结果已订阅，将经 Inbox 接续。" : "完成后可主动继续。"}`;
    }
    const activeLink=active(op) && !terminal && op.status!=="cancelling";
    card.link.hidden=!activeLink;card.link.textContent=op.setup ? "配置 GitLab 应用" : "授权 GitLab 账号 ↗";
    if(activeLink)card.link.href="#";else card.link.removeAttribute("href");
    card.link.setAttribute("aria-disabled",scope.busy(op.operation_id) ? "true" : "false");
    card.qr.hidden=true;card.qr.removeAttribute("src");
  }
  async function openGitLabInteractionSettings(card) {
    const generation=scope.generation(),op=card.op,id=op.operation_id;
    if(!op.setup || !active(op) || scope.busy(id))return;
    scope.begin(id);
    try {
      await settingsUI.openSettings("platforms");
      if(!scope.current(generation))return;
      await connectionsUI.editPlatform(null,{fromSource:true});
      if(!scope.current(generation))return;
      connectionsUI.platforms.connectOperation=authorization.context(op);
      $("connection-name").value=op.name;$("connection-url").value=op.origin;
      gitlabUI.setGitLabScopes(["api"]);
      await gitlabUI.discoverGitLabSetup();
      gitlabUI.renderGitLabAccount();
    } finally {if(scope.current(generation))scope.end(id);}
  }


  function selection(op) {
    const account=op.input.kind==="account";
    const spec={controlType:"radio",
      build(card,{input}){if(!account){card.query=input("搜索项目");card.mode=selectField(document,card.fields,"项目活动筛选",[["","保留现有筛选"],["all","全部活动"],["note","评论"],["merge_request.opened","合并请求创建"],["merge_request.merged","合并请求合并"],["merge_request.closed","合并请求关闭"],["push","推送"]],value=>{if(value)card.draft.events_filter={types:value==="all" ? [] : [value]};else delete card.draft.events_filter;card.dirty=true;});}},
      loadDraft(card,op){if(card.mode){const filter=op.draft.events_filter,types=filter?.types || [];card.mode.value=filter ? types.length===0 ? "all" : types.length===1 ? types[0] : "" : "";}},
      describe(card,op){card.heading.textContent=account ? "选择 GitLab 账号" : "选择关注的项目";card.selected.textContent=account ? card.draft.platform_id ? `已选连接：${card.draft.name || card.draft.platform_id}` : `请选择 ${op.input.origin} 的已核验账号` : card.draft.project_id ? `已选项目：${card.draft.project_path} · #${card.draft.project_id}${card.draft.events_filter ? `；筛选：${card.draft.events_filter.types?.join("、") || "全部活动"}` : ""}` : "请选择一个项目";},
      checked:(card,id)=>account ? card.draft.platform_id===id : card.draft.project_id===id,searchHidden:()=>account,
      pageToken:(card,append)=>append ? card.pageToken : "",nextPage:r=>r.next_page ? String(r.next_page) : "",
      read:(_,{identity,query,pageToken})=>request("/v1/platforms/selection-interactions/candidates",{...identity,query,page_token:pageToken},undefined,35000),
      rows(r){if(account)return accountRows(r);const rows=r.projects;if(!Array.isArray(rows) || rows.some(p=>!Number.isSafeInteger(p.id) || p.id<=0 || typeof p.path_with_namespace!=="string"))throw Error("invalid projects");return rows;},
      id:item=>item.id,label:item=>account ? accountLabel(item) : `${item.name} · ${item.path_with_namespace} · #${item.id}`,
      choose(card,item){if(account)chooseAccount(card,item);else {card.draft.project_id=item.id;card.draft.project_path=item.path_with_namespace;}},
      feedback:(_,rows)=>rows.length ? "" : account ? "没有已核验账号，请先连接指定账号。" : "暂无候选；可调整搜索，结果只代表当前账号可见项目。",
      result(op){const d=op.draft || {};return account ? selectionResult(op,"GitLab ","账号",accountChoice(op)) : selectionResult(op,"GitLab ","项目",d.project_path || (d.project_id ? `#${d.project_id}` : ""),{evidence:d.project_id ? `项目 ID：${d.project_id}${d.events_filter ? `；活动筛选：${d.events_filter.types?.join("、") || "全部活动"}` : ""}` : ""});}
    };
    return createSelectionCard({...context,spec},op);
  }
  return [["gitlab","connect","gitlab_authorization",op=>createConnectionCard({...context,spec:connectionSpec},op)],...["account","projects"].map(kind=>["gitlab","selection",kind,selection])];
}
