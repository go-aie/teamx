import { createPathIcon, createRefreshIcon } from "../icons.mjs";

// Value-only editor shared by Gmail entry points. Its owner loads the directory,
// fences asynchronous work and saves; this component holds no account identity.
const categories=new Map([["CATEGORY_PERSONAL","主要"],["CATEGORY_PROMOTIONS","推广"],["CATEGORY_SOCIAL","社交"],["CATEGORY_UPDATES","动态"],["CATEGORY_FORUMS","论坛"]]);
const statuses=new Map([["IMPORTANT","重要"],["STARRED","星标"],["UNREAD","未读"]]);
const copy=value=>({include_any:[...(value?.include_any || [])],exclude_any:[...(value?.exclude_any || [])]});
const selectable=label=>label.type==="user" || categories.has(label.id) || statuses.has(label.id);
const name=label=>label.type==="system" ? categories.get(label.id) || statuses.get(label.id) || label.name : label.name;
export function gmailLabelFilterSummary(value,labels=[]) {
 const parts=[],directory=new Map(labels.map(label=>[label.id,label]));
 for(const [key,title] of [["include_any","包含"],["exclude_any","排除"]]){
  const ids=value?.[key] || [];
  const names=ids.every(id=>directory.has(id)) ? ids.map(id=>name(directory.get(id))).join("、") : "";
  if(ids.length)parts.push(ids.length<=2 && names && names.length<=24 ? title+names : `${title} ${ids.length} 个标签`);
 }
 return parts.join(" · ") || "全部收件箱新邮件";
}

export function createGmailLabelRefresh(document) {
 return createGmailLabelAction(document,"刷新标签",createRefreshIcon(document));
}

function createGmailLabelAction(document,label,icon) {
 const button=document.createElement("button");
 button.type="button";button.className="icon-button gmail-label-action";button.setAttribute("aria-label",label);
 icon.classList.add("navigation-icon");button.append(icon);
 // Actions in a disclosure heading must not toggle it or submit the form.
 button.addEventListener("click",event=>{event.preventDefault();event.stopPropagation();});
 return button;
}

export function createGmailLabelFilter({document,value,onChange}) {
 const node=(tag,text,cls)=>{const el=document.createElement(tag);if(text)el.textContent=text;if(cls)el.className=cls;return el;};
 const element=node("div",null,"gmail-label-filter"),toolbar=node("div",null,"gmail-label-toolbar"),clear=createGmailLabelAction(document,"清空过滤",createPathIcon(document,"m16 3 5 5a2 2 0 0 1 0 2.8L10.8 21H7l-5-5a2 2 0 0 1 0-2.8L13.2 3a2 2 0 0 1 2.8 0ZM7.5 8.5l8 8M10.8 21H22")),notice=node("p",null,"quiet"),warning=node("p",null,"gmail-label-warning"),groups=node("div",null,"gmail-label-groups");
 clear.type="button";toolbar.append(clear);warning.setAttribute("role","status");notice.setAttribute("role","status");
 element.append(toolbar,groups,notice,warning);
 let draft=copy(value),labels=null,loading=false,failure="",disabled=false;
 const sections=[["include_any","只接收","留空表示全部收件箱新邮件。"],["exclude_any","排除","命中任一排除标签时不接收。"]].map(([key,title,help])=>{
  const field=node("div",null,"gmail-label-section"),heading=node("div",null,"gmail-label-section-heading"),selected=node("div",null,"gmail-label-selected"),picker=node("details",null,"gmail-label-picker choice-picker"),summary=node("summary"),search=node("input"),options=node("div",null,"gmail-label-options");
  field.dataset.filterGroup=key;field.setAttribute("role","group");field.setAttribute("aria-label",title+"标签");heading.append(node("span",title,"gmail-label-section-title"),node("p",help,"quiet"));
  search.type="search";search.className="field-control";search.placeholder="搜索标签名称";search.setAttribute("aria-label",title+"：搜索标签名称");search.autocomplete="off";
  picker.append(summary,selected,search,options);field.append(heading,picker);groups.append(field);
  search.addEventListener("input",()=>{options.scrollTop=0;render();});
  // Searching inside a settings form must not implicitly submit its draft.
  search.addEventListener("keydown",event=>{if(event.key==="Enter")event.preventDefault();});
  summary.addEventListener("click",event=>{if(disabled)event.preventDefault();});
  picker.addEventListener("toggle",()=>{if(picker.open)for(const section of sections)if(section.picker!==picker)section.picker.open=false;});
  picker.addEventListener("keydown",event=>{if(event.key==="Escape" && picker.open){event.preventDefault();event.stopPropagation();picker.open=false;summary.focus();}});
  return {key,selected,picker,summary,search,options};
 });
 function changed(focus){render();if(focus)Array.from(element.querySelectorAll("input")).find(input=>input.dataset.labelId===focus.id && input.dataset.filterGroup===focus.key)?.focus();onChange(copy(draft));}
 function choice(label,key,selected){
  const row=node("label",null,"gmail-label-choice"),input=node("input"),text=node("span");input.type="checkbox";input.checked=selected;input.dataset.labelId=label.id;input.dataset.filterGroup=key;
  text.textContent=label.unavailable ? `标签不可用：${label.id}` : name(label);row.title=label.id;row.append(input,text);
  input.dataset.unavailable=String(!selected && (loading || !!failure || !labels || draft[key].length>=100 || draft[key==="include_any" ? "exclude_any" : "include_any"].includes(label.id)));input.disabled=disabled || input.dataset.unavailable==="true";
  input.addEventListener("change",()=>{if(input.disabled)return;draft[key]=input.checked ? [...draft[key],label.id] : draft[key].filter(id=>id!==label.id);changed({id:label.id,key});});return row;
 }
 function render(){
  const directory=new Map((labels || []).map(label=>[label.id,label]));
  clear.dataset.unavailable=String(!(draft.include_any.length || draft.exclude_any.length));clear.disabled=disabled || clear.dataset.unavailable==="true";
  notice.textContent=loading && !labels ? "正在读取标签…" : failure || (!labels ? "展开后读取当前账号标签。" : "仅筛选收件箱新邮件，不影响已接收的邮件。");
  const verified=labels && !loading && !failure;
  const missing=verified && draft.exclude_any.some(id=>!directory.has(id));warning.textContent=missing ? "排除标签已失效，相关邮件可能被接收，请检查规则。" : "";warning.hidden=!missing;
  for(const {key,selected,summary,search,options} of sections){
   search.dataset.unavailable=String(!verified);search.disabled=disabled || !verified;summary.setAttribute("aria-disabled",String(disabled));
   summary.textContent=draft[key].length ? `已选 ${draft[key].length} 个标签 · 编辑` : "选择标签";
   selected.replaceChildren(...draft[key].map(id=>{
    const label=directory.get(id),display=label ? name(label) : verified ? `标签不可用：${id}` : id,button=node("button",null,"gmail-label-chip");
    button.type="button";button.title=display+"（"+id+"）";button.setAttribute("aria-label",`移除${key==="include_any" ? "只接收" : "排除"}标签：${display}`);button.disabled=disabled;
    const title=node("span",display),remove=node("span","×");remove.setAttribute("aria-hidden","true");button.append(title,remove);
    button.addEventListener("click",()=>{if(button.disabled)return;draft[key]=draft[key].filter(value=>value!==id);changed();summary.focus();});return button;
   }));
   const query=search.value.toLocaleLowerCase(),available=(labels || []).filter(selectable).filter(label=>!draft[key].includes(label.id) && (label.name.toLocaleLowerCase().includes(query) || name(label).toLocaleLowerCase().includes(query)));
   const scroll=options.scrollTop;
   const rows=draft[key].map(id=>choice(directory.get(id) || {id,name:id,unavailable:!!verified},key,true));
   for(const [title,match] of [["分类",label=>label.type==="system" && categories.has(label.id)],["状态",label=>label.type==="system" && statuses.has(label.id)],["自定义",label=>label.type==="user"]]){
    const matches=available.filter(match).sort((a,b)=>name(a).localeCompare(name(b))),group=node("div");group.append(node("p",title,"gmail-label-group-title"));
    group.append(...matches.slice(0,100).map(label=>choice(label,key,false)));
    if(matches.length>100)group.append(node("p",`显示前 100 个，共 ${matches.length} 个；请搜索缩小范围。`,"quiet"));
    if(!matches.length && title==="自定义" && labels && !labels.some(label=>label.type==="user"))group.append(node("p","没有自定义标签。","quiet"));
    if(matches.length || group.children.length>1)rows.push(group);
   }
   if(labels && !available.length)rows.push(node("p",query ? "没有匹配的标签。" : "没有其他可选标签。","quiet"));
   options.replaceChildren(...rows);options.scrollTop=scroll;
  }
 }
 clear.addEventListener("click",()=>{if(!clear.disabled){draft=copy();changed();}});
 render();
 return {element,toolbar,value:()=>copy(draft),summary:()=>gmailLabelFilterSummary(draft,labels || []),setValue(value){if(JSON.stringify(draft)!==JSON.stringify(copy(value))){draft=copy(value);render();}},setDirectory(value=labels,{pending=false,error=""}={}){labels=value;loading=pending;failure=error;render();},setDisabled(value){if(disabled!==value){disabled=value;render();}}};
}
