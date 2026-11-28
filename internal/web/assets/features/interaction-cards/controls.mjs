// Small DOM controls, without platform data or workflow modes.
export function selectField(document,fields,label,options,onChange) {
  const host=document.createElement("label"),title=document.createElement("span"),select=document.createElement("select");
  title.textContent=label;select.className="field-control";select.setAttribute("aria-label",label);
  for(const [value,text] of options){const option=document.createElement("option");option.value=value;option.textContent=text;select.append(option);}
  host.append(title,select);fields.append(host);select.addEventListener("change",()=>onChange(select.value));return select;
}
export const accountLabel=item=>`${item.name}${item.username ? ` · ${item.username}` : ""}${item.id ? ` · ${item.account?.id?.value || item.id}` : ""}`;
export function chooseAccount(card,item) {card.draft.platform_id=item.id;card.draft.platform_version=item.version;card.draft.name=item.id ? item.name : card.name?.value || "";if(item.id && card.name)card.name.value=item.name;}
export function accountRows(rows) {if(!Array.isArray(rows))throw Error("invalid accounts");return rows;}
