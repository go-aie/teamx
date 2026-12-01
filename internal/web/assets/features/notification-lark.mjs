import { spaceURL } from "../space-context.mjs";

function participant(person) {
  if (!person) return "未知发送者";
  let name = person.name || (person.is_receiver ? "我" : person.type === "app" ? "机器人" : person.id?.value ? `飞书用户 · …${person.id.value.slice(-6)}` : "未知发送者");
  if (person.is_receiver && name !== "我") name += "（我）";
  return name;
}
const mention = {
  level:"inline", start:src=>src.indexOf("@"),
  tokenize(src) {
    const match = /^@([^@\r\n（）]{1,256})（((?:open_id|user_id|union_id|ID|ID类型未知): [^（）\r\n]+|身份未解析)）/.exec(src);
    if (match) return {raw:match[0],kind:"annotation",text:"@"+match[1],title:match[2]};
  },
};
const imageKey = {
  level:"block", start:src=>src.search(/^image_key: img_[A-Za-z0-9_-]{1,252}\r?$/m),
  tokenize(src) {
    const match = /^image_key: (img_[A-Za-z0-9_-]{1,252})\r?(?:\n|$)/.exec(src);
    if (match) return {raw:match[0],kind:"image",href:"lark-image:"+match[1],text:"飞书图片"};
  },
};
export const larkMessages = {
  provider:"lark", avatarLabel:"飞", participant,
  present(source, item, metadata) {
    const context = ["group","topic"].includes(item.conversation?.type) ? item.conversation : null;
    return {title:source.channel === "messages" ? `${metadata.label}消息` : `${metadata.label} · ${source.channel || "未知频道"}`,
      inlineIdentity:true, context:context && {label:context.name || "会话名称未获取",url:context.url,ariaLabel:`群聊：${context.name || "会话名称未获取"}`}};
  },
  markdownOptions(info, operator, source, locator) {
    if (source.channel !== "messages") return;
    const nativeTokens = [mention];
    if (!info || source.channel !== "messages" || !(source.message_id?.value || source.reference?.version === 2 && source.reference?.target?.type === "message")) return {nativeTokens};
    return {
      nativeTokens:[...nativeTokens,imageKey],
      attachmentURL(href) {
        if (!/^lark-image:img_[A-Za-z0-9_-]{1,252}$/.test(href)) return null;
        const query = new URLSearchParams({ room_id: info.room_id, room_instance: info.room_instance, service_epoch: info.service_epoch, caller_id: operator, ...locator, path: href });
        return spaceURL(`/v1/platform/attachments?${query}`);
      },
    };
  },
};
