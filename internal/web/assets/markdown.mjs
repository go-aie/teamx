import { spaceURL } from "./space-context.mjs";
import { Marked, Renderer, Tokenizer } from "./vendor/marked.mjs";
import { createImageToolIcon, createNavigationIcon } from "./icons.mjs";
import { mentionRanges, memberMentionRanges } from "./client.mjs";
import { workspaceFilePath, workspaceFileTarget } from "./workspace-file-path.mjs";
import { parseRoomLink } from "./room-links.mjs";

function escapeHTML(text, preserveEntities = false) {
  return text.replace(preserveEntities ? /&(?!(?:#\d+|#x[\da-f]+|\w+);)/gi : /&/g, "&amp;")
    .replace(/</g, "&lt;").replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;").replace(/'/g, "&#39;");
}

// General message links are absolute web links. Authenticated attachments
// use a separate, strictly constructed same-origin URL below.
function webLink(href, label, title, shareOrigin) {
  if (!/^https?:\/\//i.test(href) || /[\u0000-\u0020\u007f]/.test(href)) return label;
  try {
    const url = new URL(href);
    if (!url.hostname || shareOrigin && (url.origin === shareOrigin || !label.replace(/<[^>]*>/g, "").trim())) return label;
    const tooltip = title ? ` title="${escapeHTML(title)}"` : "";
    return `<a href="${escapeHTML(url.href)}" target="_blank" rel="noopener noreferrer"${tooltip}>${label}</a>`;
  } catch { return label; }
}

function linkAttribute(text) {
  const entities = { amp: "&", quot: '"', apos: "'", lt: "<", gt: ">" };
  return text.replace(/&(amp|quot|apos|lt|gt|#\d{1,7}|#x[\da-f]{1,6});/gi, (raw, entity) => {
    if (!entity.startsWith("#")) return entities[entity.toLowerCase()];
    const value = entity[1].toLowerCase() === "x" ? parseInt(entity.slice(2), 16) : Number(entity.slice(1));
    return value > 0 && value <= 0x10ffff && !(value >= 0xd800 && value <= 0xdfff) ? String.fromCodePoint(value) : "\uFFFD";
  });
}

function imageHTML({ href, text, title, width, height }, options) {
  if (options.shareOrigin) return '<span class="quiet">图片未分享</span>';
  if (options.workspaceDocument) {
    const current = options.workspaceDocument.path;
    const target = workspaceFileTarget(linkAttribute(href), current.split("/").slice(0,-1).join("/"), current);
    if (target && !target.fragment) return `<button type="button" class="workspace-image-load" data-file-path="${escapeHTML(target.path)}" data-image-alt="${escapeHTML(text || "图片")}">加载图片：${escapeHTML(text || "图片")}</button>`;
    return webLink(href, escapeHTML(text || "图片"), title);
  }
  const candidate = options.attachmentURL?.(href);
  const src = typeof candidate === "string" && candidate.startsWith(spaceURL("/v1/platform/attachments?")) && !/[\\\u0000-\u0020\u007f]/.test(candidate) ? candidate : null;
  if (!src) return webLink(href, escapeHTML(text || "图片"), title);
  width = Number.isInteger(width) && width > 0 && width <= 8192 ? width : undefined;
  height = Number.isInteger(height) && height > 0 && height <= 8192 ? height : undefined;
  const size = (width ? ` width="${width}"` : "") + (height ? ` height="${height}"` : "");
  const img = `<img class="message-image" src="${escapeHTML(src)}" alt="${escapeHTML(text || "图片")}"${title ? ` title="${escapeHTML(title)}"` : ""}${size} loading="lazy" decoding="async" referrerpolicy="no-referrer">`;
  return `<button class="attachment-preview" type="button" aria-label="放大查看图片" title="放大查看图片">${img}</button>`;
}

const imagePreviews = new WeakMap();

export function openImagePreview(doc, src, alt) {
  let preview = imagePreviews.get(doc);
  if (!preview) {
    const dialog = doc.createElement("dialog"); dialog.className = "message-image-dialog";
    dialog.setAttribute("aria-label", "图片预览");
    const toolbar = doc.createElement("div"); toolbar.className = "message-image-toolbar";
    toolbar.setAttribute("role", "toolbar"); toolbar.setAttribute("aria-label", "图片操作");
    const controls = doc.createElement("div"); controls.className = "message-image-controls";
    const tool = (action, label) => {
      const button = doc.createElement("button"); button.type = "button";
      button.dataset.imageAction = action;
      button.setAttribute("aria-label", label); button.dataset.tooltip = "";
      if (action === "original") button.textContent = "1:1";
      else button.append(createImageToolIcon(doc, action));
      return button;
    };
    const zoomOut = tool("zoomOut", "缩小（−）"), zoomIn = tool("zoomIn", "放大（+）");
    const scale = doc.createElement("output"); scale.className = "message-image-scale";
    scale.setAttribute("aria-label", "缩放比例"); scale.setAttribute("aria-live", "polite");
    const original = tool("original", "原始大小（1）"), fit = tool("fit", "适应窗口（0）"), rotate = tool("rotate", "旋转（R）");
    const divider = doc.createElement("span"); divider.className = "message-image-divider"; divider.setAttribute("aria-hidden", "true");
    const download = doc.createElement("a"); download.className = "message-image-download";
    download.setAttribute("aria-label", "下载图片"); download.dataset.tooltip = "";
    download.download = "image"; download.referrerPolicy = "no-referrer";
    download.append(createImageToolIcon(doc, "download"));
    const close = doc.createElement("button"); close.type = "button";
    close.setAttribute("aria-label", "关闭图片预览"); close.dataset.tooltip = "";
    close.append(createNavigationIcon(doc, "close"));
    controls.append(zoomOut, scale, zoomIn, original, fit, divider, rotate, download);
    toolbar.append(controls, close);
    const stage = doc.createElement("div"); stage.className = "message-image-stage";
    const canvas = doc.createElement("div"); canvas.className = "message-image-canvas";
    const image = doc.createElement("img"); image.referrerPolicy = "no-referrer"; image.draggable = false;
    const error = doc.createElement("p"); error.hidden = true; error.setAttribute("role", "status");
    canvas.append(image); stage.append(canvas, error); dialog.append(toolbar, stage); doc.body.append(dialog);
    let zoom = null, angle = 0, ready = false, drag = null, dragged = false;
    const buttons = [zoomOut, zoomIn, original, fit, rotate];
    function sizeDialog() {
      if (!ready) return;
      const viewportWidth = doc.documentElement.clientWidth, viewportHeight = doc.defaultView.innerHeight;
      const margin = viewportWidth <= 360 ? 8 : viewportWidth <= 640 ? 24 : 32;
      const maxWidth = Math.min(1800, viewportWidth - margin), maxHeight = viewportHeight - margin;
      const rotated = angle % 180 !== 0;
      const width = rotated ? image.naturalHeight : image.naturalWidth, height = rotated ? image.naturalWidth : image.naturalHeight;
      const chromeHeight = toolbar.offsetHeight + 34;
      const fit = Math.min(1, Math.max(1, maxWidth - 34) / width, Math.max(1, maxHeight - chromeHeight) / height);
      // Size the window from the fitted image, independently of manual zoom.
      // Give desktop previews a comfortable minimum canvas, while compact
      // screens retain smaller bounds. Small images still render at most 100%.
      const minWidth = viewportWidth <= 640 ? 440 : 720, minHeight = viewportWidth <= 640 ? 240 : 480;
      dialog.style.width = `${Math.min(maxWidth, Math.max(minWidth, width * fit + 34))}px`;
      dialog.style.height = `${Math.min(maxHeight, Math.max(minHeight, height * fit + chromeHeight))}px`;
    }
    function update() {
      for (const button of buttons) button.disabled = !ready;
      download.hidden = !ready;
      if (!ready) { scale.textContent = "—"; return; }
      const rotated = angle % 180 !== 0;
      const width = rotated ? image.naturalHeight : image.naturalWidth, height = rotated ? image.naturalWidth : image.naturalHeight;
      const availableWidth = Math.max(1, stage.clientWidth - 32), availableHeight = Math.max(1, stage.clientHeight - 32);
      const value = zoom ?? Math.min(1, availableWidth / width, availableHeight / height);
      scale.textContent = `${Math.round(value * 100)}%`;
      canvas.style.width = `${width * value}px`; canvas.style.height = `${height * value}px`;
      image.style.width = `${image.naturalWidth * value}px`;
      image.style.transform = `translate(-50%, -50%) rotate(${angle}deg)`;
      stage.classList.toggle("pannable", width * value > availableWidth || height * value > availableHeight);
      zoomOut.disabled = value <= .05; zoomIn.disabled = value >= 5;
      fit.setAttribute("aria-pressed", String(zoom === null));
      original.setAttribute("aria-pressed", String(zoom === 1));
      return value;
    }
    function resize(value) {
      if (!ready) return;
      zoom = value === null ? null : Math.max(.05, Math.min(5, value)); update();
      stage.scrollLeft = Math.max(0, (stage.scrollWidth - stage.clientWidth) / 2);
      stage.scrollTop = Math.max(0, (stage.scrollHeight - stage.clientHeight) / 2);
    }
    zoomOut.addEventListener("click", () => resize(update() / 1.25));
    zoomIn.addEventListener("click", () => resize(update() * 1.25));
    original.addEventListener("click", () => resize(1)); fit.addEventListener("click", () => resize(null));
    rotate.addEventListener("click", () => { if (ready) { angle = (angle + 90) % 360; sizeDialog(); resize(zoom); } });
    stage.addEventListener("dblclick", () => resize(zoom === 1 ? null : 1));
    dialog.addEventListener("keydown", event => {
      if (event.ctrlKey || event.metaKey || event.altKey) return;
      const action = {"+":zoomIn, "=":zoomIn, "-":zoomOut, "0":fit, "1":original, r:rotate, R:rotate}[event.key];
      if (action && ready) { event.preventDefault(); action.click(); }
    });
    stage.addEventListener("pointerdown", event => {
      if (event.pointerType !== "mouse" || event.button !== 0 || !stage.classList.contains("pannable")) return;
      event.preventDefault(); stage.setPointerCapture(event.pointerId);
      dragged = false;
      drag = {id:event.pointerId, x:event.clientX, y:event.clientY, left:stage.scrollLeft, top:stage.scrollTop};
      stage.classList.add("dragging");
    });
    stage.addEventListener("pointermove", event => {
      if (!drag || event.pointerId !== drag.id) return;
      if (Math.abs(event.clientX - drag.x) + Math.abs(event.clientY - drag.y) > 3) dragged = true;
      stage.scrollLeft = drag.left - event.clientX + drag.x; stage.scrollTop = drag.top - event.clientY + drag.y;
    });
    const stopDrag = () => { drag = null; stage.classList.remove("dragging"); };
    stage.addEventListener("pointerup", stopDrag); stage.addEventListener("pointercancel", stopDrag); stage.addEventListener("lostpointercapture", stopDrag);
    doc.defaultView?.addEventListener("resize", () => { if (dialog.open) { sizeDialog(); update(); } });
    close.addEventListener("click", () => dialog.close());
    dialog.addEventListener("cancel", event => { event.preventDefault(); dialog.close(); });
    dialog.addEventListener("click", event => {
      if (dragged) { dragged = false; return; }
      if (event.target === dialog || event.target === stage) dialog.close();
    });
    dialog.addEventListener("close", () => {
      ready = false; dragged = false; stopDrag(); image.removeAttribute("src"); image.alt = "";
      download.removeAttribute("href"); canvas.hidden = true; error.hidden = true; update();
    });
    image.addEventListener("load", () => {
      if (!dialog.open) return;
      ready = true; canvas.hidden = false; error.hidden = true; sizeDialog(); resize(zoom);
    });
    image.addEventListener("error", () => {
      if (!dialog.open) return;
      ready = false; canvas.hidden = true; error.hidden = false;
      error.textContent = "图片加载失败，请关闭后重试。"; update();
    });
    preview = {dialog, show(src, alt) {
      ready = false; zoom = null; angle = 0;
      dialog.style.width = ""; dialog.style.height = "";
      canvas.hidden = true; error.hidden = false; error.textContent = "正在加载图片…";
      image.alt = alt || "图片"; download.href = src; image.src = src; update();
      if (!dialog.open) dialog.showModal();
    }}; imagePreviews.set(doc, preview);
  }
  preview.src = src;
  preview.show(src, alt);
  return () => { if (preview.src === src && preview.dialog.open) preview.dialog.close(); };
}

function makeMarkdown(options = {}) {
  return new Marked({
    gfm: true,
    breaks: true,
    tokenizer: {
      inlineText(src) {
        const token = Tokenizer.prototype.inlineText.call(this, src);
        // Raw HTML bodies remain untrusted source text. Reserve `escaped`
        // for HTML produced internally by Marked (loose lists and tasks).
        if (token) token.escaped = false;
        return token;
      },
      url(src) {
        const token = Tokenizer.prototype.url.call(this, src);
        if (!token || !/^https?:\/\//i.test(token.href)) return token;
        // Bare links use Chinese prose punctuation as boundaries. Leave the
        // suffix to the lexer so its formatting, mentions and links still work.
        // Explicit links and <autolinks> bypass this rule; Chinese letters and
        // percent-encoded punctuation remain valid parts of a URL.
        const boundary = token.raw.search(/[。，！？、；：（）《》【】“”‘’]/u);
        return boundary < 0 ? token : Tokenizer.prototype.url.call(this, token.raw.slice(0, boundary));
      },
    },
    renderer: {
      checkbox(token) {
        if (options.shareOrigin) return token.checked ? "☑" : "☐";
        return Renderer.prototype.checkbox.call(this, token);
      },
      blockquote(token) {
        // Quoted material never borrows the native message's file source.
        const fileLinks = options.workspaceFiles, shared = options.shareLinks;
        options.shareLinks = null;
        options.workspaceFiles = false;
        try { return Renderer.prototype.blockquote.call(this, token); }
        finally { options.workspaceFiles = fileLinks; options.shareLinks = shared; }
      },
      html({ text }) {
        // Only attribute-free formatting tags are accepted from message HTML.
        // Links, images and all other markup still use the guarded renderers.
        return /^<\/?(?:strong|b|em|i|del|s)>$|^<br\s*\/?>$/i.test(text) ? text : escapeHTML(text);
      },
      text(token) {
        return token.tokens ? this.parser.parseInline(token.tokens) : token.escaped ? token.text : escapeHTML(token.text, true);
      },
      link({ href, tokens, title }) {
        const literal = list => list.map(token=>token.type==="roomMention" ? {type:"text",raw:token.raw,text:options.roomMentionTokens[token.index].raw} : token.tokens ? {...token,tokens:literal(token.tokens)} : token);
        const label = this.parser.parseInline(options.roomMentionTokens ? literal(tokens) : tokens);
        if (options.shareLinks?.has(href)) {
          return `<span class="shared-file-ref" data-marker="${escapeHTML(href)}">${label}</span>`;
        }
        if (options.openRoom && parseRoomLink(href)) return `<a href="${escapeHTML(href)}" class="room-receipt-link">${label}</a>`;
        if (options.openCalendar && /^#calendar\/task\/task_[a-f0-9]{32}$/.test(href)) return `<a href="${href}" class="calendar-receipt-link">${label}</a>`;
        if (options.workspaceDocument) {
          const current = options.workspaceDocument.path;
          const target = workspaceFileTarget(linkAttribute(href), current.split("/").slice(0,-1).join("/"), current);
          if (target) return `<button type="button" class="workspace-file-link" data-file-path="${escapeHTML(target.path)}" data-file-fragment="${escapeHTML(target.fragment)}">${label}</button>`;
        }
        const path = options.workspaceFiles && workspaceFilePath(linkAttribute(href));
        if (path) return `<button type="button" class="workspace-file-link" data-file-path="${escapeHTML(path)}"${title ? ` title="${escapeHTML(title)}"` : ""}>${label}</button>`;
        return webLink(href, label, title, options.shareOrigin);
      },
      image({ href, text, title }) {
        return imageHTML({ href, text, title }, options);
      },
      table(token) {
        return `<div class="table-wrap">${Renderer.prototype.table.call(this, token)}</div>`;
      },
    },
    extensions: [{
      name: "inlineHTMLLink", level: "inline",
      start(src) { return src.search(/<a\s/i); },
      tokenizer(src) {
        if (this.lexer.state.inLink) return;
        // Compatibility for simple historical HTML links only. Never forward
        // source attributes or interpret nested HTML in the label.
        const match = /^<a((?:\s+(?:href|title|target|rel)\s*=\s*(?:"[^"]*"|'[^']*'))+)\s*>([^<>\r\n]*)<\/a\s*>/i.exec(src);
        if (!match) return;
        const attrs = new Map();
        for (const attr of match[1].matchAll(/(href|title|target|rel)\s*=\s*(?:"([^"]*)"|'([^']*)')/gi)) {
          const name = attr[1].toLowerCase();
          if (attrs.has(name)) return;
          attrs.set(name, linkAttribute(attr[2] ?? attr[3]));
        }
        const href = attrs.get("href");
        if (!/^https?:\/\//i.test(href || "")) return;
        return { type: "inlineHTMLLink", raw: match[0], href, text: match[2], title: attrs.get("title") };
      },
      renderer({ href, text, title }) { return webLink(href, escapeHTML(text, true), title, options.shareOrigin); },
    }, {
      name: "inlineHTMLCode", level: "inline",
      start(src) { return src.search(/<code>/i); },
      tokenizer(src) {
        const match = /^<code>([\s\S]*?)<\/code>/i.exec(src);
        if (match) return { type: "inlineHTMLCode", raw: match[0], text: match[1] };
      },
      renderer({ text }) { return `<code>${escapeHTML(text, true)}</code>`; },
    }, ...(options.roomMentionTokens ? [{
      name:"roomMention",level:"inline",start:src=>src.indexOf(options.roomMentionPrefix),
      tokenizer(src){
        if(!src.startsWith(options.roomMentionPrefix))return;
        const match=/^(\d+)\uE001/.exec(src.slice(options.roomMentionPrefix.length));
        if(match && options.roomMentionTokens[Number(match[1])])return {type:"roomMention",raw:options.roomMentionPrefix+match[0],index:Number(match[1])};
      },
      renderer(token){const item=options.roomMentionTokens[token.index];return `<mark class="${item.self ? "mention" : "mention-member"}">${escapeHTML("@"+item.label)}</mark>`;}
    }] : []), ...(options.nativeTokens || []).map((adapter, index) => ({
      name:`nativeToken${index}`, level:adapter.level, start:adapter.start,
      tokenizer(src) {
        // Native annotations cannot rewrite link labels or destinations.
        if (this.lexer.state.inLink) return;
        const token = adapter.tokenize(src, text => this.lexer.tokenizer.link(text));
        if (!token || !token.raw || !src.startsWith(token.raw) || !["image","annotation"].includes(token.kind)) return;
        return {...token,type:`nativeToken${index}`};
      },
      renderer(token) {
        if (token.kind === "image") return imageHTML(token, options);
        return `<span class="message-annotation" title="${escapeHTML(token.title || "")}">${escapeHTML(token.text || "")}</span>`;
      },
    }))],
  });
}

const markdown = makeMarkdown();

// Text-only previews share the message lexer, including native image/mention
// tokens. Walking tokens never renders HTML or resolves attachment URLs.
export function markdownPreview(text, options) {
  const source = options?.prepareText ? options.prepareText(text) : text;
  const walk = tokens => tokens.map(token => {
    const lineEnd = token.raw?.endsWith("\n") ? " " : "";
    if (token.kind === "image" || token.type === "image") return "[图片]" + lineEnd;
    if (token.kind === "annotation") return (token.text || "") + lineEnd;
    if (["space", "br", "hr"].includes(token.type)) return " ";
    if (token.type === "link" && token.text === token.href) return "[链接]";
    if (token.type === "list") return token.items.map(item => walk(item.tokens)).join(" ") + " ";
    if (token.type === "table") return [...token.header, ...token.rows.flat()].map(cell => walk(cell.tokens)).join(" ") + " ";
    if (token.type === "html" && /^<\/?(?:strong|b|em|i|del|s)>$|^<br\s*\/?>$/i.test(token.text)) return token.text.startsWith("<br") ? " " : "";
    const value = token.tokens ? walk(token.tokens) : linkAttribute(token.text || "");
    return value + (["paragraph", "heading", "blockquote", "code"].includes(token.type) ? " " : "");
  }).join("");
  return walk((options ? makeMarkdown(options) : markdown).lexer(source)).replace(/\s+/g, " ").trim();
}

export function markdownHTML(text, options) {
  if (!options) return markdown.parse(text);
  let prefix="\uE000TEAMX_MENTION_";
  while(text.includes(prefix))prefix+="x";
  const tokens=[], parts=[];let end=0;
  for(const at of options.mentions || []){
    if(!Number.isSafeInteger(at.start)||!Number.isSafeInteger(at.end)||at.start<end||at.end<=at.start+1||at.end>text.length||text[at.start]!=="@"||!at.id)continue;
    const raw=text.slice(at.start,at.end),label=options.mentionLabel?.(at) || at.agent_name || raw.slice(1);
    parts.push(text.slice(end,at.start),`${prefix}${tokens.length}\uE001`);
    tokens.push({raw,label,self:at.kind==="human" && at.id===options.operatorID});end=at.end;
  }
  parts.push(text.slice(end));
  const source=parts.join("");
  let html=makeMarkdown({...options,roomMentionPrefix:prefix,roomMentionTokens:tokens.length ? tokens : undefined}).parse(options.prepareText ? options.prepareText(source) : source);
  for(const [index,item] of tokens.entries()){
    const token=`${prefix}${index}\uE001`;
    html=html.replaceAll(token,escapeHTML(item.raw)).replaceAll(encodeURIComponent(token),escapeHTML(encodeURIComponent(item.raw)));
  }
  return html;
}

export function renderMessageBody(container, text, operator, options) {
  // HTML comes solely from the configured renderer, with a small formatting
  // allowlist and protocol-checked links. Mentions are added to text nodes afterwards.
  options={...options,operatorID:operator};
  container.innerHTML = markdownHTML(text, options);
  const doc = container.ownerDocument;
  if (options.openRoom) for (const link of container.querySelectorAll("a.room-receipt-link")) link.addEventListener("click", event => {
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || event.button > 0) return;
    event.preventDefault(); options.openRoom(parseRoomLink(link.getAttribute("href")));
  });
  if (options.openWorkspaceFile) for (const link of container.querySelectorAll("button.workspace-file-link")) link.addEventListener("click", event => {
    event.preventDefault(); options.openWorkspaceFile(link.dataset.filePath, link);
  });
  if (options?.openCalendar) for (const link of container.querySelectorAll("a.calendar-receipt-link")) link.addEventListener("click", event => {
    event.preventDefault(); options.openCalendar(link.getAttribute("href").slice("#calendar/task/".length));
  });
  if (options) {
    for (const img of container.querySelectorAll("img.message-image")) {
      const preview = img.closest("button.attachment-preview");
      if (preview) preview.addEventListener("click", event => {
        event.preventDefault(); event.stopPropagation();
        // Template-cloned messages acquire the live document when inserted.
        openImagePreview(container.ownerDocument, img.src, img.alt);
      });
      img.addEventListener("error", () => {
        const fallback = container.ownerDocument.createElement("button"); fallback.type = "button";
        fallback.textContent = "图片加载失败，点击重试";
        fallback.className = "attachment-error";
        fallback.addEventListener("click", () => openImagePreview(container.ownerDocument, img.src, img.alt));
        if (preview) preview.replaceWith(fallback);
        else img.replaceWith(fallback);
      }, { once: true });
    }
  }
  const walker = doc.createTreeWalker(container, 4 /* SHOW_TEXT */);
  const nodes = [];
  while (walker.nextNode()) {
    const node = walker.currentNode;
    if (!node.parentElement.closest("a, code, pre, mark")) nodes.push(node);
  }
  for (const node of nodes) {
    const ranges = [...mentionRanges(node.data, options?.operatorNames || operator).map(at => ({...at, self:true})),
      ...memberMentionRanges(node.data, options?.memberNames || [])].sort((a,b) => a.start-b.start || b.end-a.end);
    if (!ranges.length) continue;
    const fragment = doc.createDocumentFragment();
    let end = 0;
    for (const range of ranges) {
      if (range.start < end) continue;
      fragment.append(doc.createTextNode(node.data.slice(end, range.start)));
      const mark = doc.createElement("mark");
      mark.className = range.self ? "mention" : "mention-member";
      const label = range.self ? options.mentionLabel?.({ kind: "human", id: operator }) : null;
      mark.textContent = label ? "@" + label : node.data.slice(range.start, range.end);
      fragment.append(mark);
      end = range.end;
    }
    fragment.append(doc.createTextNode(node.data.slice(end)));
    node.replaceWith(fragment);
  }
}
