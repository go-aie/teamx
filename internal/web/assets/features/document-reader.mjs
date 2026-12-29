import { createPathIcon } from "../icons.mjs";
import { markdownHTML, openImagePreview } from "../markdown.mjs";
import { workspaceHeadingID } from "../workspace-file-path.mjs";

// The host supplies native controls, navigation and authorized download targets.
export function documentControls(document, toggle, download, change) {
  const code = createPathIcon(document,"m7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16");
  const eye = createPathIcon(document,"M2 12s3-7 10-7 10 7 10 7-3 7-10 7S2 12 2 12Zm13 0a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z");
  toggle.addEventListener("click",change);
  toggle.addEventListener("keydown",event=>{
    if (!["ArrowLeft","ArrowRight"].includes(event.key)) return;
    event.preventDefault();
    if (!event.repeat) toggle.click();
  });
  download.append(createPathIcon(document,"M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5"));
  download.title = "下载文件";
  download.setAttribute("aria-label",download.title);
  let save;
  download.addEventListener("click",()=>save?.());
  return (sourceMode, target, html = false) => {
    save = target?.save;
    const label = sourceMode ? "查看预览" : "查看源码";
    toggle.setAttribute("aria-label",label);
    toggle.title = html ? label + "（预览不运行脚本或加载外部资源）" : label;
    toggle.replaceChildren(sourceMode ? eye : code);
    download.hidden = !target;
    if (target?.href) {
      download.href = target.href;
      download.download = target.name;
    } else download.removeAttribute("href");
  };
}

export function documentContent(document, {text = "", path, sourceMode, follow, bindImage}) {
  const content = document.createElement(sourceMode ? "pre" : "div");
  if (sourceMode) {
    content.className = "files-text";
    content.textContent = text;
    return content;
  }
  content.className = "message-text files-markdown";
  content.innerHTML = markdownHTML(text, path ? {workspaceDocument:{path}} : {});
  for (const link of content.querySelectorAll("button.workspace-file-link")) {
    link.addEventListener("click", () => follow(link.dataset.filePath,link.dataset.fileFragment,link));
  }
  let index = 0;
  for (const button of content.querySelectorAll("button.workspace-image-load")) bindImage(button,index++);
  return content;
}

export function scrollDocument(root, fragment, report) {
  if (!fragment) { root.scrollTop = 0; return; }
  // Embedded task sections may split one file into several Markdown blocks.
  const wanted = workspaceHeadingID(fragment), seen = new Map();
  for (const heading of root.querySelectorAll("h1,h2,h3,h4,h5,h6,[data-document-heading]")) {
    const id = workspaceHeadingID(heading.textContent), count = seen.get(id) || 0;
    seen.set(id,count+1);
    const anchor = count ? id+"-"+count : id;
    if (anchor === fragment || anchor === wanted) {
      heading.scrollIntoView({block:"start"});
      return;
    }
  }
  report("未找到文档中的锚点。");
}

export function showDocumentImage(document, button, item) {
  button.replaceChildren();
  if (item.url) {
    const image = document.createElement("img");
    image.src = item.url; image.alt = button.dataset.imageAlt; image.className = "message-image";
    image.loading = "lazy"; button.classList.add("attachment-preview"); button.append(image);
    button.setAttribute("aria-label","放大查看图片");
  } else {
    button.classList.remove("attachment-preview");
    button.removeAttribute("aria-label");
    button.textContent = item.error || (item.loading ? "正在加载图片…" : `加载图片：${button.dataset.imageAlt}`);
  }
}

// Loading policy, limits and URL lifetime belong to the source.
export function bindDocumentImage(document, button, resource, load) {
  let close;
  const click = () => {
    const url = resource()?.url;
    if (url) close = openImagePreview(document,url,button.dataset.imageAlt);
    else load();
  };
  button.addEventListener("click",click);
  return () => { close?.(); button.removeEventListener("click",click); };
}
