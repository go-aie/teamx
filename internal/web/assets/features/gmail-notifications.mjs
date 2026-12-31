import { transientReadFailure } from "../read-state.mjs";
import {createGmailLabelFilter,createGmailLabelRefresh,gmailLabelFilterSummary} from "./gmail-label-filter.mjs";
// Gmail owns its fixed INBOX semantics and recovery copy. The common polling
// editor retains writes, observation, versions and replacement fences.
export function createGmailNotificationPresentation({document,settingsUI,config,view,edited,loadAccountQuery,current=()=>true}) {
 const description=document.createElement("details"),descriptionLabel=document.createElement("summary"),descriptionText=document.createElement("p");
 description.className="notification-help gmail-notification-help";descriptionLabel.textContent="接收说明";descriptionText.className="quiet";
 descriptionText.textContent="接收收件箱（INBOX）的新增邮件，包括已读邮件；不会修改 Gmail 邮件的已读状态。正文以受限文本保存，附件不下载。";description.append(descriptionLabel,descriptionText);
 const advanced=document.createElement("div"),label=document.createElement("label"),field=document.createElement("span"),start=document.createElement("input"),toggle=document.createElement("button"),locked=document.createElement("div"),lockedValue=document.createElement("span"),lockedLabel=document.createElement("small"),help=document.createElement("p");
 start.id="gmail-notification-start";start.type="text";start.placeholder="YYYY-MM-DD HH:mm:ss";start.className="field-control";start.autocomplete="off";start.spellcheck=false;
 label.id="gmail-notification-start-label";label.textContent="开始接收时间";label.htmlFor=start.id;field.className="date-time-field";
 toggle.id=start.id+"-toggle";toggle.type="button";toggle.className="date-time-toggle";toggle.setAttribute("aria-label","选择 Gmail 接收起始时间");
 const icon=document.createElementNS("http://www.w3.org/2000/svg","svg"),rect=document.createElementNS("http://www.w3.org/2000/svg","rect"),path=document.createElementNS("http://www.w3.org/2000/svg","path");
 icon.setAttribute("viewBox","0 0 24 24");icon.setAttribute("aria-hidden","true");for(const [key,value] of Object.entries({x:"4",y:"5",width:"16",height:"15",rx:"2"}))rect.setAttribute(key,value);path.setAttribute("d","M8 3v4m8-4v4M4 10h16");icon.append(rect,path);toggle.append(icon);
 locked.id="gmail-notification-start-locked";locked.className="notification-backfill-locked";locked.hidden=true;locked.setAttribute("aria-labelledby",label.id);lockedLabel.textContent="已锁定";locked.append(lockedValue,lockedLabel);
 help.id="gmail-notification-start-help";help.className="quiet";start.setAttribute("aria-describedby",help.id);locked.setAttribute("aria-describedby",help.id);
 field.append(start,toggle);advanced.append(label,field,locked);start.addEventListener("input",edited);
 const diagnostics=document.createElement("dl"),attention=document.createElement("p");diagnostics.id="gmail-notification-diagnostics";diagnostics.className="notification-sync-list";diagnostics.setAttribute("role","status");
 attention.id="gmail-notification-attention";attention.className="quiet";attention.setAttribute("role","status");
 const errors={credential_unavailable:"账号需要重新授权，请在平台设置中处理。",reauthorization_required:"Google 授权已失效，请在平台设置中重新授权。",permission_denied:"Google 拒绝读取，请核对 Gmail 只读权限。",capacity:"容量已满，采集进度保留；请处理 Inbox 积压。",rate_limited:"Google 限流，稍后自动重试。",quota_exceeded:"Google 配额受限，稍后重试。",invalid_response:"Google 返回的结果无法核验，进度保留。",binding_changed:"账号或成员已变化，请核对原订阅。"};
 const filterElement=document.createElement("details"),filterHeading=document.createElement("summary"),filterTitle=document.createElement("span"),filterSummary=document.createElement("span"),refresh=createGmailLabelRefresh(document);
 filterElement.className="gmail-notification-filter";filterElement.id="gmail-notification-filter";filterTitle.textContent="邮件筛选";filterSummary.className="quiet";filterSummary.id="gmail-label-filter-summary";filterHeading.append(filterTitle,filterSummary);refresh.id="gmail-label-refresh";refresh.classList.add("gmail-label-refresh");
 const editor=createGmailLabelFilter({document,value:config.label_filter,onChange(){filterSummary.textContent=editor.summary();edited();}});
 editor.toolbar.append(refresh);filterHeading.append(editor.toolbar);
 filterElement.append(filterHeading,editor.element);
 let releaseTime=null,currentView=view,disposed=false,loaded=false,loading=false,busy=false,requestID=0;
 async function load(){
  if(disposed || !current() || loading || busy)return;
  const id=++requestID;loading=true;refresh.dataset.unavailable="true";refresh.disabled=true;editor.setDirectory(undefined,{pending:true});
  try{
   const result=await loadAccountQuery("gmail-labels");
   if(disposed || !current() || id!==requestID)return;
   if(result.complete!==true || !Array.isArray(result.labels))throw Error("标签目录不完整，请重试。");
   loaded=true;editor.setDirectory(result.labels);
  }catch(error){
   if(disposed || !current() || id!==requestID)return;
   const code=error.code;
   const errors={reauthorization_required:"账号需要重新授权，请在平台设置中处理。",permission_denied:"Google 拒绝读取，请核对 Gmail 只读权限。",scope_required:"请核对 Gmail 只读权限。",rate_limited:"Google 限流，请稍后刷新标签。",quota_exceeded:"Google 配额受限，请稍后刷新标签。"};
   editor.setDirectory(transientReadFailure(error) ? undefined : null,{error:(errors[code] || "标签读取失败，请重试。")+" 本次无法核验标签；已选规则保留。"});
  }finally{if(!disposed && current() && id===requestID){loading=false;refresh.dataset.unavailable="false";refresh.disabled=busy;filterSummary.textContent=editor.summary();}}
 }
 filterElement.addEventListener("toggle",()=>{if(filterElement.open && !loaded)void load();});refresh.addEventListener("click",()=>void load());
 function update(v,{dirty=false}={}){
  if(!dirty)editor.setValue((v?.config || config).label_filter);
  filterSummary.textContent=editor.summary();
  currentView=v;
  const fixed=!!v?.subscription_id;
  field.hidden=fixed;locked.hidden=!fixed;label.htmlFor=fixed ? "" : start.id;
  start.disabled=fixed;start.dataset.fixed=String(fixed);toggle.dataset.fixed=String(fixed);toggle.disabled=fixed;
  lockedValue.textContent=v?.baseline ? settingsUI.formatDate(v.baseline) : "接收起点已固定";
  help.textContent=fixed ? "接收起点已固定，暂停或恢复不会改变此时间。" : "留空表示从开启时刻开始。首次开启后固定接收起点。";
  const gap=v?.gap,issues=[],rows=[];
  if(v?.progress)issues.push(v.config?.enabled ? "正在初始化或恢复扫描，尚未完成可靠同步。" : "初始化或恢复扫描尚未完成（接收已暂停）。");
  if(v?.error_code)issues.push(errors[v.error_code] || "查询暂未完成，进度保留；请查看账号并稍后同步。");
  if(gap?.uncovered_before)issues.push("保留边界之前的历史缺口未覆盖。");
  attention.textContent=issues.join(" ");attention.hidden=!issues.length;
  if(v?.last_full)rows.push(["完整同步",settingsUI.formatDate(v.last_full)]);
  if(v?.retry_at)rows.push(["下次重试",settingsUI.formatDate(v.retry_at)]);
  if(gap)rows.push(["历史记录",gap.recovering ? "已失效，正在从保留边界恢复扫描。" : "历史缺口的恢复扫描已完成。"]);
  if(gap?.uncovered_before)rows.push(["未覆盖范围","保留边界之前的历史缺口未覆盖。"]);
  if(v?.skipped?.message_unavailable)rows.push(["跳过邮件",`${v.skipped.message_unavailable} 封邮件读取时已不可用。`]);
  if(v?.skipped?.label_filtered)rows.push(["标签过滤",`累计因标签过滤跳过 ${v.skipped.label_filtered} 封。`]);
  if(!rows.length)rows.push(["同步进度",v?.subscription_id ? "尚未完成首次同步。" : "尚未开启接收。"]);
  diagnostics.replaceChildren(...rows.map(([name,value])=>{const row=document.createElement("div"),term=document.createElement("dt"),detail=document.createElement("dd");term.textContent=name;detail.textContent=value;detail.className="quiet";row.append(term,detail);return row;}));
 }
 update(view);
 return {label:"收件箱新邮件",element:description,filterElement,advanced,help,diagnostics,attention,update,setDisabled(value){busy=value;refresh.disabled=busy || loading;editor.setDisabled(busy);},mount(){releaseTime=settingsUI.registerTimeInput(start.id);settingsUI.fillTimeInput(start.id,config.backfill_start);},dispose(){disposed=true;requestID++;releaseTime?.();},config(){
  const filter={version:2,label_filter:editor.value()};
  if(currentView?.subscription_id)return filter;
  return start.value ? {...filter,backfill_start:settingsUI.readTimeInput(start.id),backfill_seconds:0} : {...filter,backfill_seconds:0};
 }};
}

export function gmailNotificationDescription(config){return `${config.enabled ? "" : "已暂停 · "}${gmailLabelFilterSummary(config.label_filter)} · 每 ${config.interval_seconds} 秒检查`;}
