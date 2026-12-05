import { spaceURL } from "../space-context.mjs";
import { markdownPreview } from "../markdown.mjs";

function prepareText(text) {
  return text.split("\n").map(line => line.startsWith("> ")
    ? "> " + line.slice(2).replace(/\\([\\*_\[\]<>`#\-+!|.:()~])/g, "$1") : line).join("\n");
}

const sizedImage = {
  level:"inline",
  start:src=>src.indexOf("!["),
  tokenize(src, imageToken) {
    if (!src.startsWith("![")) return;
    const token = imageToken(src);
    if (!token || token.type !== "image") return;
    const suffix = src.slice(token.raw.length).match(/^[ \t]*(?:\n[ \t]*)?\{((?:(?:width|height)=\d+[ \t]*){1,2})\}/);
    if (suffix) {
      const attrs = [...suffix[1].matchAll(/(width|height)=(\d+)/g)];
      if (new Set(attrs.map(attr => attr[1])).size === attrs.length && attrs.every(attr => +attr[2] > 0 && +attr[2] <= 8192)) {
        for (const [, name, value] of attrs) token[name] = +value;
        token.raw += suffix[0];
      }
    }
    return {...token, kind:"image"};
  },
};

export const gitlabMessages = {
  provider:"gitlab", avatarLabel:"GL",
  present(source, item, metadata) {
    if (!source.channel) return {title:"gitlab · 通知"};
    const context = item.context || item.conversation;
    const projectURL = source.instance && source.project ? `${source.instance}/${source.project}` : null;
    const label = context?.name || "会话名称未获取";
    const collapsedLabel = source.project && label.startsWith(source.project + " · ")
      ? source.project.split("/").at(-1) + label.slice(source.project.length) : label;
    return {
      title:`${metadata.label} · ${{events:"项目活动",todos:"我的待办"}[source.channel] || source.channel || "未知频道"}`,
      inlineIdentity:true,
      bodyPreview:() => markdownPreview(item.text || "", {prepareText, nativeTokens:[sizedImage]}),
      context:context && {label,collapsedLabel,layout:"summary"},
      openOriginal:context?.url ? {label:context.url === projectURL ? "在 GitLab 打开项目 ↗" : "在 GitLab 打开原内容 ↗",url:context.url} : null,
    };
  },
  markdownOptions(info, operator, source, locator) {
    if (!info || !["events","todos"].includes(source.channel)) return;
    return {
      prepareText, nativeTokens:[sizedImage],
      attachmentURL(href) {
        if (!Number.isSafeInteger(source.project_id) || source.project_id <= 0 || !/^https:\/\//.test(source.instance) || /[\u0000-\u0020\u007f\\]/.test(href)) return null;
        try {
          const origin = new URL(source.instance);
          const url = new URL(href, origin);
          if (origin.origin !== source.instance || url.origin !== origin.origin || url.username || url.password || url.search || url.hash || href.includes("?") || href.includes("#") || href.startsWith("//")) return null;
          const path = decodeURIComponent(url.pathname);
          const prefixes = ["/uploads/", `/-/project/${source.project_id}/uploads/`];
          if (source.project) prefixes.push(`/${source.project}/-/uploads/`, `/${source.project}/uploads/`);
          const prefix = prefixes.find(prefix => path.startsWith(prefix));
          if (!prefix) return null;
          const parts = path.slice(prefix.length).split("/");
          if (parts.length !== 2 || !/^[a-f0-9]{32}$/.test(parts[0]) || !parts[1] || [".", ".."].includes(parts[1]) || /[\\\u0000-\u001f\u007f]/.test(parts[1])) return null;
          const query = new URLSearchParams({ room_id: info.room_id, room_instance: info.room_instance, service_epoch: info.service_epoch, caller_id: operator, ...locator, path: url.href });
          return spaceURL(`/v1/platform/attachments?${query}`);
        } catch { return null; }
      },
    };
  },
};
