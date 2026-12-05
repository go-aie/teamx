function senderName(from) {
 const match=/^(.+?)\s*<[^<>\s]+@[^<>\s]+>$/.exec(from.trim());
 if(!match)return from || "未知发件人";
 const name=match[1].trim();
 return name.startsWith('"') && name.endsWith('"') ? name.slice(1,-1).replace(/\\(.)/g,"$1") : name;
}

function bodyText(item) {
 const text=item.text || "";
 // Only the adapter's saved envelope is redundant with the structured heading.
 // Keep unfamiliar/historical bodies intact and never rewrite stored evidence.
 if(item.structured===false || typeof item.sender?.name!=="string" || typeof item.conversation?.name!=="string")return text;
 return text.replace(/^Gmail · [^\n]*\n发件人：[^\n]*\n/,"");
}

export const gmailMessages = {
 provider:"gmail",avatarLabel:"GM",
 present(source,item,metadata){return {
  title:`${metadata?.label || "Gmail"} · 新邮件`,
  heading:`${senderName(item.sender?.name || "")} · ${item.conversation?.name || "无主题"}`,
  bodyText:bodyText(item),
  context:null,
  openOriginal:item.conversation?.url ? {label:"在 Gmail 打开原邮件 ↗",url:item.conversation.url} : null,
 };},
 participant(person){return person.name || person.id?.value || "未知发件人";},
};
