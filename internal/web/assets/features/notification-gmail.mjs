export const gmailMessages = {
 provider:"gmail",avatarLabel:"GM",
 present(source,item,metadata){return {title:`${metadata?.label || "Gmail"} · 新邮件`};},
 participant(person){return person.name || person.id?.value || "未知发件人";},
};
