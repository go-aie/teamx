import { spaceURL } from "../space-context.mjs";
import { markdownPreview } from "../markdown.mjs";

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
const previewResource = {
  level:"block", start:src=>src.search(/^(?:file_name:|(?:file|audio|video)_key:|\[(?:图片内容需通过附件读取|附件未读取|(?:file|image|audio|video|media) 消息；))/m),
  tokenize(src) {
    const file = /^file_name: ([^\r\n]+)\r?(?:\nfile_key: [^\r\n]+\r?)?(?:\n|$)/.exec(src);
    if (file) return {raw:file[0],kind:"annotation",text:`[文件：${file[1]}]`};
    const resource = /^(file|audio|video)_key: [^\r\n]+\r?(?:\n|$)/.exec(src);
    if (resource) return {raw:resource[0],kind:"annotation",text:`[${{file:"文件",audio:"音频",video:"视频"}[resource[1]]}]`};
    const hint = /^\[(?:图片内容需通过附件读取|附件未读取|(?:file|image|audio|video|media) 消息；附件未读取／类型不支持理解)\]\r?(?:\n|$)/.exec(src);
    if (hint) return {raw:hint[0],kind:"annotation",text:""};
  },
};
export const larkMessages = {
  provider:"lark", avatarLabel:"飞", participant,
  present(source, item, metadata) {
    const context = ["group","topic"].includes(item.conversation?.type) ? item.conversation : null;
    return {title:source.channel === "messages" ? `${metadata.label}消息` : `${metadata.label} · ${source.channel || "未知频道"}`,
      inlineIdentity:true,
      bodyPreview:() => markdownPreview(item.text || "", {nativeTokens:[mention,imageKey,previewResource]}) || (item.attachments?.some(a=>a.type==="image") ? "[图片]" : ""),
      context:context && {label:context.name || "会话名称未获取",url:context.url,layout:"summary",ariaLabel:`群聊：${context.name || "会话名称未获取"}`}};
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
