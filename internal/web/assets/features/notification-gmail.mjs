export const gmailMessages = {
 provider:"gmail",avatarLabel:"GM",
 present(source,item,metadata){return {title:`${metadata?.label || "Gmail"} · 新邮件`,context:item.conversation?.url ? {label:"在 Gmail 中查看",url:item.conversation.url} : null};},
 participant(person){return person.name || person.id?.value || "未知发件人";},
};
