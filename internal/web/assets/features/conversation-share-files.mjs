import { compactViewport } from "../client.mjs";
import { retainDiscussion } from "./conversation-share-tasks.mjs";
import { createNavigationIcon, createPathIcon, expandIconPath } from "../icons.mjs";
import { documentContent, documentControls, downloadDetail, fileMetadata } from "./document-reader.mjs";

// Both hosts supply a credentialed byte reader. No source paths, document
// resolvers or workspace controls are installed here.
export function mountSharedFile(host, {timeline, read, preview, denied, navigationChanged}) {
  const doc = host.ownerDocument, win = doc.defaultView;
  const panel = doc.createElement("dialog");
  panel.className = "shared-file";
  panel.setAttribute("aria-label", "交付文件");
  panel.innerHTML = `
    <header>
      <div class="auxiliary-header">
        <h2></h2>
        <button type="button" class="icon-button"></button>
        <button type="button" class="icon-button"></button>
      </div>
      <div class="panel-toolbar">
        <span class="quiet file-metadata" role="status"></span>
        <button type="button" class="icon-button" hidden></button>
        <a class="icon-button" hidden referrerpolicy="no-referrer"></a>
      </div>
    </header>
    <article class="files-body" tabindex="0"></article>`;
  const [full, back, source] = panel.querySelectorAll("button");
  const name = panel.querySelector("h2"), download = panel.querySelector("a");
  const body = panel.querySelector("article"), meta = panel.querySelector(".quiet");
  let current, url, opener, toggleSource, expanded = false, downloadOnly = false;
  const controls = documentControls(doc, source, download, () => toggleSource?.());
  const resize = new win.ResizeObserver(() => { if (current) layout(); });

  function layout() {
    const narrow = host.clientWidth < 840 || compactViewport(win);
    full.hidden = narrow || downloadOnly;
    full.setAttribute("aria-expanded", String(expanded));
    full.setAttribute("aria-label", expanded ? "还原" : "展开");
    full.replaceChildren(createPathIcon(doc, expandIconPath(expanded)));
    back.setAttribute("aria-label", narrow ? "返回" : "关闭文件");
    back.replaceChildren(createNavigationIcon(doc, narrow ? "left" : "close"));
    back.classList.toggle("back-button", narrow);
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
    toggleSource = null;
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
    const target = {href:url, name:file.name};
    body.replaceChildren();
    if (downloadOnly) {
      body.append(downloadDetail(doc, target));
    } else if (file.kind === "image") {
      controls(false, target);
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
        controls(raw, target);
        body.replaceChildren(documentContent(doc, {text, sourceMode:raw, shareOrigin:doc.location.origin}));
        body.scrollTop = scroll[Number(raw)];
      }
      if (!raw) {
        source.hidden = false;
        toggleSource = () => {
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
    downloadOnly = file.kind === "download";
    name.textContent = name.title = file.name;
    meta.textContent = fileMetadata(file);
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
