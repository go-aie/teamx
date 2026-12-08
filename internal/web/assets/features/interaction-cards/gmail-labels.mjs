import {createSelectionCard} from "./selection.mjs";
import {createGmailLabelFilter,createGmailLabelAction,gmailLabelFilterSummary} from "../gmail-label-filter.mjs";

export function createGmailLabelCards(context) {
 const {env,scope,notificationsUI}=context,{document,request}=env;
 function create(op){
  const readController=new AbortController();
  let directory=[];
  const applicationText=op=>{
   if(op.status!=="completed")return ({cancelled:"邮件筛选选择已取消",expired:"邮件筛选选择已过期"})[op.status] || "请选择接收的邮件标签";
   const receipt=op.application;
   if(receipt?.state==="completed" && ["applied","preserved"].includes(receipt.result?.status))return "通知设置已保存";
   if(receipt?.state==="failed")return receipt.result?.error_code==="conflict" ? "通知设置已变化，请载入最新设置后重新确认" : "通知设置保存失败，请打开通知设置核对";
   if(receipt?.state==="unknown")return "通知设置保存结果未知，请核对原操作回执";
   return "选择已提交，正在保存通知设置";
  };
  const spec={submitLabel:"确认并保存",controlType:"checkbox",searchHidden:()=>true,nextPage:()=>"",pageToken:()=>"",rows:()=>[],id:()=>"",label:()=>"",checked:()=>false,
   build(card,{update,load,saveDraft}){
    card.editor=createGmailLabelFilter({document,value:op.draft.native.label_filter,onChange(value){card.draft.native={version:1,label_filter:value};card.dirty=true;update();}});
    const identity=document.createElement("p");identity.className="quiet";card.identity=identity;
    card.fields.append(identity,card.editor.element);
    const refresh=createGmailLabelAction(document,"刷新标签","M20 11a8 8 0 1 0-2.3 6.7M20 4v7h-7"),save=document.createElement("button");refresh.type=save.type="button";refresh.classList.add("gmail-label-refresh");save.className="text-button";save.textContent="保存草稿";refresh.addEventListener("click",()=>void load(false));save.addEventListener("click",()=>void saveDraft());const heading=document.createElement("div");heading.className="gmail-label-card-heading";card.editor.toolbar.append(refresh);heading.append(card.heading,card.editor.toolbar);card.el.insertBefore(heading,card.status);card.actions.insertBefore(save,card.submit);card.refreshLabels=refresh;card.saveDraft=save;
    card.settings.textContent="打开通知设置";
   },
   loadDraft(card,op){card.editor.setValue(op.draft.native.label_filter);},
   describe(card,op){card.heading.textContent="Gmail 通知 · 邮件筛选";const account=notificationsUI.notificationPlatforms().find(item=>item.id===op.input.platform_id && item.version===op.input.platform_version);card.identity.textContent=`账号：${account?.validation?.username || op.account?.id?.value || op.input.platform_id} · 接收成员：${op.agent_id}`;card.selected.textContent=card.editor.summary();},
   status:card=>applicationText(card.op),
   hint(card,fallback){const base=card.op.input.context.base_config;
    const intent=card.op.input.context.subscription_id ? base.enabled ? "保持当前接收开关。" : "保持暂停，不会开启通知。" : base.enabled ? "首次保存时开启通知，从保存时刻开始接收。" : "首次保存为暂停，不会开始接收。";
    if(card.op.status==="waiting")return `${intent}规则只影响尚未处理的新邮件，不重放历史。勾选先保存在本页；点击“保存草稿”可在重开后恢复。确认后由助理保存通知设置。`;
    if(card.op.status==="completed" && card.op.application?.state!=="completed")return `${applicationText(card.op)}。${fallback}`;
    return card.op.status==="completed" ? "这是原操作的保存回执；后续修改请打开通知设置。" : "本次选择没有更改通知设置。";
   },
   update(card,{active,busy,waiting}){
    const conflict=card.dirty && card.editVersion!==card.op.version,oversized=new TextEncoder().encode(JSON.stringify(card.draft.native)).length>16*1024;
    card.editor.setDisabled(!active || busy || conflict || scope.observationFailed());
    card.editor.toolbar.hidden=card.refreshLabels.hidden=card.saveDraft.hidden=!waiting;
    card.refreshLabels.disabled=!active || busy || card.searchBusy || scope.observationFailed();
    card.saveDraft.disabled=!active || busy || conflict || oversized || !card.dirty || scope.observationFailed();
    card.submit.disabled ||= conflict || oversized || scope.observationFailed();if(oversized)card.feedback.textContent="所选标签内容过多，请减少选择后再保存（最多 16 KiB）。";card.settings.disabled=!card.op.target_available;
   },
   openSettings(card){return notificationsUI.openNotificationSource(card.el,"polling",card.op.input.platform_id,{mode:"inbox",agent_id:card.op.agent_id,membership_id:card.op.membership_id});},
   reading(card){card.editor.setDirectory(null,{pending:true});},
   read(card,{identity}){return request("/v1/platforms/selection-interactions/candidates",identity,undefined,35000,readController.signal);},
   loaded(card,result){if(result.complete!==true || !Array.isArray(result.labels) || result.platform_id!==card.op.input.platform_id || result.platform_version!==card.op.input.platform_version)throw Error("incomplete directory");directory=result.labels;card.editor.setDirectory(result.labels);card.selected.textContent=card.editor.summary();},
   readFailed(card,error){directory=[];const message=({reauthorization_required:"账号需要重新授权，请在平台设置中处理。",permission_denied:"账号权限不足，请核对 Gmail 只读权限。",rate_limited:"Google 限流，请稍后刷新标签。",quota_exceeded:"Google 配额受限，请稍后刷新标签。"})[error.code] || "标签读取失败，请重试。";card.labelReadError=message+" 本次无法核验标签；已选规则保留。";card.editor.setDirectory(null,{error:card.labelReadError});},
   readError:card=>card.labelReadError,
   feedback:()=>"",
   dispose(){readController.abort();directory=[];},
   result(op){const filter=op.draft.native.label_filter;return {summary:applicationText(op)+" · "+gmailLabelFilterSummary(filter,directory),details:`包含任一：${filter.include_any?.join("、") || "全部收件箱新邮件"}；排除任一：${filter.exclude_any?.join("、") || "无"}。`,hideContinuation:true};},
  };
  return createSelectionCard({...context,spec},op);
 }
 return [["gmail","selection","gmail_notification_labels",create]];
}
