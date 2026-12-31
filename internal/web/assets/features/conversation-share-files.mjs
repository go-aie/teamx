import { renderMessageBody } from "../markdown.mjs";
import { createDateFormatter } from "../time.mjs";
import { retainDiscussion } from "./conversation-share-tasks.mjs";

const date = createDateFormatter();
export const fileSize = n => n < 1024 ? n + " B" : n < 1048576 ? (n/1024).toFixed(1) + " KiB" : (n/1048576).toFixed(1) + " MiB";

// Both hosts supply a credentialed byte reader. No source paths, document
// resolvers or workspace controls are installed here.
export function mountSharedFile(host, {timeline, read, preview, denied, navigationChanged}) {
  const doc = host.ownerDocument, win = doc.defaultView;
  const panel = doc.createElement("dialog");
  panel.className = "shared-file";
  panel.setAttribute("aria-label", "交付文件");
  panel.innerHTML = `
    <header>
      <button type="button" class="text-button">返回</button>
      <h2></h2>
      <button type="button" class="text-button" hidden>源码</button>
      <button type="button" class="text-button">全屏</button>
      <a class="secondary-button button-compact" hidden referrerpolicy="no-referrer">下载</a>
    </header>
    <div class="quiet"></div>
    <article class="message-text" tabindex="0"></article>`;
  const [back, source, full] = panel.querySelectorAll("button");
  const name = panel.querySelector("h2"), download = panel.querySelector("a");
  const body = panel.querySelector("article"), meta = panel.querySelector(".quiet");
  let current, url, opener, expanded = false;
  const resize = new win.ResizeObserver(() => { if (current) layout(); });

  function layout() {
    const narrow = host.clientWidth < 840;
    full.hidden = narrow;
    full.textContent = expanded ? "退出全屏" : "全屏";
    if (panel.open && panel.matches(":modal") === (expanded || narrow)) return;
    retainDiscussion(timeline, () => {
      if (panel.open) panel.close();
      if (expanded || narrow) panel.showModal();
      else panel.show();
    });
  }

  function close() {
    if (!current) return;
    current.abort();
    current = null;
    resize.disconnect();
    retainDiscussion(timeline, () => {
      panel.close();
      panel.remove();
      host.classList.remove("shared-file-host");
    });
    source.onclick = null;
    source.hidden = download.hidden = true;
    download.removeAttribute("href");
    body.replaceChildren();
    name.title = name.textContent = meta.textContent = "";
    download.removeAttribute("download");
    if (url) win.URL.revokeObjectURL(url);
    url = null;
    opener?.focus({preventScroll:true});
    opener = null;
    navigationChanged?.();
  }

  function display(file, data) {
    let mime = "application/octet-stream";
    if (file.kind === "image") {
      const ext = file.name.split(".").at(-1).toLowerCase();
      mime = "image/" + (ext === "jpg" ? "jpeg" : ext);
    }
    url = win.URL.createObjectURL(new Blob([data], {type:mime}));
    download.href = url;
    download.download = file.name;
    download.hidden = false;
    body.replaceChildren();
    if (file.kind === "download") {
      body.textContent = "请下载后查看此文件。";
    } else if (file.kind === "image") {
      const image = doc.createElement("img"), zoom = doc.createElement("button");
      image.src = url;
      image.alt = file.name;
      zoom.type = "button";
      zoom.className = "shared-file-zoom";
      zoom.setAttribute("aria-label", "切换图片原始大小");
      zoom.onclick = () => zoom.classList.toggle("original");
      zoom.append(image);
      body.append(zoom);
    } else {
      const text = new TextDecoder("utf-8", {fatal:true}).decode(data);
      let raw = file.kind === "text";
      const scroll = [0,0];
      function render() {
        source.textContent = raw ? "预览" : "源码";
        if (raw) {
          const pre = doc.createElement("pre");
          pre.textContent = text;
          body.replaceChildren(pre);
        } else renderMessageBody(body, text, "", {shareOrigin:doc.location.origin});
        body.scrollTop = scroll[Number(raw)];
      }
      if (!raw) {
        source.hidden = false;
        source.onclick = () => {
          scroll[Number(raw)] = body.scrollTop;
          raw = !raw;
          render();
        };
      }
      render();
    }
    body.scrollTop = 0;
  }

  async function open(file, trigger) {
    close();
    const pending = current = new AbortController();
    opener = trigger;
    expanded = false;
    name.textContent = name.title = file.name;
    meta.textContent = [preview ? "待分享版本" : "分享时版本", date(file.mtime), fileSize(file.size)].join(" · ");
    body.textContent = "正在读取文件…";
    host.classList.add("shared-file-host");
    host.append(panel);
    layout();
    resize.observe(host);
    back.focus({preventScroll:true});
    navigationChanged?.();
    try {
      const data = await read(file, pending.signal);
      if (pending !== current) return;
      if (data.byteLength !== file.size) throw new Error();
      display(file, data);
    } catch (error) {
      if (pending !== current) return;
      if (!preview && [401,403,404].includes(error.status)) return denied(error.status);
      body.textContent = error.status === 409 ? "文件已变化，请重新预览。" : "文件暂不可用，请返回后重试。";
    }
  }
  full.onclick = () => { expanded = !expanded; layout(); };
  back.onclick = close;
  panel.addEventListener("cancel", event => { event.preventDefault(); close(); });
  panel.addEventListener("keydown", event => {
    if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); close(); }
  });
  return {open, close, get layer() { return current ? {id:"shared-file", close} : null; }};
}
