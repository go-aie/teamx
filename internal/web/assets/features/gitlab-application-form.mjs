import {createCopyIcon} from "../icons.mjs";

// Shared application controls for platform settings and conversation cards.
export function createGitLabApplicationForm({env,root,prefix="gitlab"}) {
  const {document,window,setTimeout}=env,controls={};
  function element(tag,name,text="",className="") {
    const node=document.createElement(tag);node.id=`${prefix}-${name}`;node.textContent=text;node.className=className;controls[name]=node;return node;
  }
  function input(name,label,type="text") {
    const host=document.createElement("div"),title=document.createElement("label"),field=element("input",name,"","field-control");
    title.textContent=label;title.htmlFor=field.id;field.type=type;field.autocomplete=type==="password" ? "new-password" : "off";field.spellcheck=false;host.append(title,field);return host;
  }
  const heading=element("header","setup-heading","","gitlab-setup-heading"),title=element("h4","setup-title","配置 GitLab 应用");
  const link=element("a","applications-link","前往 GitLab 创建应用 ↗");link.target="_blank";link.rel="noopener noreferrer";link.referrerPolicy="no-referrer";
  heading.append(title,link);
  const hint=element("p","initial-hint","创建应用时勾选 Confidential，并开通下方所选权限。创建后将 Application ID 和 Secret 填入此处。","quiet");
  const callback=input("redirect-uri","回调地址"),copy=element("button","copy-redirect","","text-button field-action-icon copy-icon-button"),callbackControl=document.createElement("div");
  controls["redirect-uri"].readOnly=true;copy.type="button";copy.dataset.tooltip="复制回调地址";copy.setAttribute("aria-label","复制 GitLab 回调地址");copy.append(createCopyIcon(document));
  callback.className="gitlab-callback-field";callbackControl.className="field-action-input";callbackControl.append(controls["redirect-uri"],copy);callback.append(callbackControl);
  copy.addEventListener("click",async()=>{try{await window.navigator.clipboard.writeText(controls["redirect-uri"].value);copy.dataset.copied="true";copy.dataset.tooltip="已复制";copy.setAttribute("aria-label","回调地址已复制");}catch{controls["redirect-uri"].focus();controls["redirect-uri"].select?.();copy.dataset.tooltip="请手动复制选中的回调地址";}setTimeout(()=>{copy.dataset.copied="false";copy.dataset.tooltip="复制回调地址";copy.setAttribute("aria-label","复制 GitLab 回调地址");},1500);});
  const fields=element("div","client-fields","","gitlab-client-fields");fields.append(input("client-id","Application ID"),input("client-secret","Secret","password"));
  const scopes=element("fieldset","scopes","","gitlab-scopes"),legend=document.createElement("legend");legend.textContent="权限";scopes.append(legend);
  for(const [name,scope,description,required] of [["api","api","API 读写，用于通知、查询、评论等，必需。",true],["write-repository","write_repository","通过 HTTPS 拉取、推送代码，可选。",false]]) {
    const label=document.createElement("label"),check=element("input",`scope-${name}`),code=document.createElement("code");label.className="gitlab-scope-option";label.title=description;check.type="checkbox";check.checked=true;check.disabled=required;check.setAttribute("aria-label",required ? `${scope}（必需）` : scope);code.textContent=scope;label.append(check,code);scopes.append(label);
  }
  const actions=element("div","setup-actions","","gitlab-setup-actions"),submit=element("button","import","连接 GitLab","primary"),cancel=element("button","edit-cancel","取消修改","text-button"),feedback=element("p","setup-feedback","","gitlab-setup-feedback");
  submit.type=cancel.type="button";cancel.hidden=feedback.hidden=true;feedback.setAttribute("role","status");feedback.setAttribute("aria-live","polite");actions.append(submit,cancel,feedback);
  root.append(heading,hint,callback,scopes,fields,actions);
  return controls;
}

// Both hosts use the same import/reuse rules and the same secure endpoint.
export async function ensureGitLabApplication({request,payload,prepared,clientID,secret,replacing,existingAccount=false}) {
  if(["application_selection_required","application_incompatible"].includes(prepared.status))throw Object.assign(Error("请先选择兼容应用或修正已有应用配置。"),{code:"application_input"});
  const reusable=!existingAccount && !secret && ["ready","owner_verification_required"].includes(prepared.status) && (prepared.status==="ready" || clientID===prepared.client_id) && payload.scopes.join(" ")===(prepared.scopes || []).join(" ");
  if(reusable)return prepared;
  if(!clientID || !secret)throw Object.assign(Error(!clientID ? "请填写 Application ID。" : "请填写 Secret。"),{code:"application_input"});
  return request("/v1/platforms/gitlab/initialize",{...payload,...(replacing ? {client_import_id:replacing} : {}),client:{client_id:clientID,client_secret:secret,redirect_uri:prepared.redirect_uri,scopes:payload.scopes}},undefined,50000);
}
