// Gmail owns its fixed INBOX semantics and recovery copy. The common polling
// editor retains writes, observation, versions and replacement fences.
export function createGmailNotificationPresentation({document,settingsUI,config,view,edited}) {
 const fragment=document.createElement("div"),description=document.createElement("p"),label=document.createElement("label"),start=document.createElement("input"),diagnostics=document.createElement("p");
 fragment.className="gmail-notifications";description.textContent="接收 INBOX 新增邮件，包含已读邮件；不会把 Gmail 邮件标为已读。正文以受限文本保存，附件不下载。";
 label.textContent="接收起点（留空表示从现在开始）";start.type="text";start.placeholder="YYYY-MM-DD HH:mm:ss";start.className="field-control";start.id="gmail-notification-start";start.max=settingsUI.systemTime.local(Date.now());
 let releaseTime=null;
 const toggle=document.createElement("button");toggle.id=start.id+"-toggle";toggle.type="button";toggle.className="text-button";toggle.textContent="选择时间";label.append(start,toggle);diagnostics.className="quiet";diagnostics.setAttribute("role","status");diagnostics.id="gmail-notification-diagnostics";
 fragment.append(description,label,diagnostics);start.addEventListener("input",edited);
 const errors={credential_unavailable:"账号需要重新授权，请回到原 Gmail 接入卡片。",reauthorization_required:"Google 授权已失效，请回到原接入卡片重新授权。",permission_denied:"Google 拒绝读取，请核对 Gmail 只读权限。",capacity:"容量已满，采集进度保留；请处理 Inbox 积压。",rate_limited:"Google 限流，稍后自动重试。",quota_exceeded:"Google 配额受限，稍后重试。",invalid_response:"Google 返回的结果无法核验，进度保留。",binding_changed:"账号或成员已变化，请核对原订阅。"};
 function update(v){
  start.disabled=!!v?.subscription_id;start.dataset.fixed=v?.subscription_id ? "true" : "false";toggle.dataset.fixed=start.dataset.fixed;toggle.disabled=start.disabled;
  const gap=v?.gap,parts=[];
  if(v?.baseline)parts.push(`接收起点：${settingsUI.formatDate(v.baseline)}（已固定）`);
  if(v?.progress)parts.push(v.config?.enabled ? "正在初始化或恢复扫描，尚未完成可靠同步" : "初始化或恢复扫描尚未完成（接收已暂停）");
  if(v?.last_full)parts.push(`最近完整同步：${settingsUI.formatDate(v.last_full)}`);
  if(v?.retry_at)parts.push(`下次重试：${settingsUI.formatDate(v.retry_at)}`);
  if(gap)parts.push(gap.recovering ? "历史记录已失效，正在从保留边界恢复扫描。" : "历史缺口的恢复扫描已完成。");
  if(gap?.uncovered_before)parts.push("保留边界之前的缺口未覆盖；如需更早邮件，请明确选择新的接收起点。");
  if(v?.skipped?.message_unavailable)parts.push(`有 ${v.skipped.message_unavailable} 封邮件读取时已不可用。`);
  if(v?.error_code)parts.push(errors[v.error_code] || "查询暂未完成，进度保留；可查看账号并稍后同步。");
  diagnostics.textContent=parts.join(" · ");
 }
 update(view);
 return {element:fragment,update,mount(){releaseTime=settingsUI.registerTimeInput(start.id);settingsUI.fillTimeInput(start.id,config.backfill_start);},dispose(){releaseTime?.();},config(){
  if(view?.subscription_id)return {};
  return start.value ? {backfill_start:settingsUI.readTimeInput(start.id),backfill_seconds:0} : {backfill_seconds:0};
 }};
}

export function gmailNotificationDescription(config){return `${config.enabled ? "" : "已暂停 · "}INBOX 新邮件 · 每 ${config.interval_seconds} 秒检查`;}
