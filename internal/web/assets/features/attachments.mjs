import { createAttachmentDraft, attachmentURL, clipboardFiles, uploadAttachment, formatBytes, attachmentSummary, isFile } from "../attachment-drafts.mjs";
import { openImagePreview } from "../markdown.mjs";
import { createNavigationIcon } from "../icons.mjs";

export function createAttachments({ env, runtime, changed, persist, closeMenu }) {
  const { document, window } = env, { state, $, rpc } = runtime;
  const models = new WeakMap(), capabilities = new Map();
  let active = null, pickerOwner = null, rendered = "";
  const identityKey = info => JSON.stringify([state.installationID, info, state.operator]);
  const editable = () => !!active && !!state.info && state.connected && !state.draft.pending && !runtime.discussionBusy();
  const capability = () => active && capabilities.get(active.key);
  function model(draft, info, operator) {
    if (!models.has(draft)) models.set(draft, createAttachmentDraft({draft, info, operator,
      upload:(...args) => uploadAttachment(env.fetch, ...args),
      states:(info, operator, ids) => rpc("/v1/attachments/state", {ids, caller:{kind:"human", id:operator}}, info),
      changed:() => { persist(info, operator, draft); if (state.draft === draft) { render(); changed(); } },
      urls:window.URL || URL, timer:env.setTimeout, clearTimer:env.clearTimeout }));
    return models.get(draft);
  }
  async function loadCapabilities(context, force = false) {
    if (!force && capabilities.has(context.key)) return;
    const entry = {loading:true}; capabilities.set(context.key, entry); render();
    try {
      const query = new URLSearchParams({...context.info, caller_id:context.operator});
      const result = await env.request(`/v1/info?${query}`);
      if (result.room_instance !== context.info.room_instance || result.service_epoch !== context.info.service_epoch || !result.attachments) throw new Error("附件功能不可用");
      entry.limits = result.attachments;
    } catch { entry.error = "附件暂不可用，点击重试。"; }
    finally { entry.loading = false; if (active === context) { render(); changed(); } }
  }
  function activate(textOnly = false) {
    closeMenu(); rendered = ""; runtime.notice("attachment-error", "");
    active = state.info && !textOnly ? {draft:state.draft, info:{...state.info}, operator:state.operator, key:identityKey(state.info)} : null;
    if (active) {
      active.model = model(active.draft, active.info, active.operator);
      active.model.activate(active.info);
      void loadCapabilities(active);
    }
    render();
  }
  const blockReason = () => active?.model.blockReason(capability()?.limits) || "";
  function updateScrollControls() {
    const list = $("attachment-drafts"), left = list.scrollLeft || 0;
    const overflow = Math.max(0, (list.scrollWidth || 0) - list.clientWidth);
    $("attachment-scroll-prev").hidden = left <= 1;
    $("attachment-scroll-next").hidden = overflow <= 1 || left >= overflow - 1;
  }
  function fileLabel(item, href) {
    const box = document.createElement(href ? "a" : "div");
    box.className = "attachment-file";
    box.title = item.name;
    if (href) {
      box.href = href; box.download = item.name;
      box.setAttribute("aria-label", `下载文件 ${item.name}，${formatBytes(item.size)}`);
    }
    const name = document.createElement("span"), size = document.createElement("small");
    name.textContent = item.name; name.dir = "auto";
    const extension = /\.([a-z0-9]{1,10})$/i.exec(item.name)?.[1];
    size.textContent = (extension ? extension.toUpperCase() + " · " : "") + formatBytes(item.size);
    box.append(name, size);
    if (href) box.append(createNavigationIcon(document, "download"));
    return box;
  }
  function render() {
    const cap = capability();
    $("add-files").disabled = !editable() || !!cap?.loading;
    const remote = cap?.limits?.remote_materials;
    const formats = cap?.limits?.max_images ? "PNG 或 UTF-8 TXT" : "UTF-8 TXT";
    $("attachment-hint").textContent = cap?.error || (remote ? `每条可发一个 ${formats} 文件` : "");
    $("attachment-hint").hidden = !$("attachment-hint").textContent;
    const list = active?.model.items() || [];
    $("attachment-status").textContent = state.draft.pending && blockReason()
      ? "该次发送的附件不可修改。请先核对历史，使用原请求重试或放弃重试。" : blockReason();
    if (remote && list.length && !$("attachment-status").textContent && !state.draft.pending) {
      $("attachment-status").textContent = "发送后，附件内容将提供给所选设备和模型服务。";
    }
    $("attachment-status").hidden = !$("attachment-status").textContent;
    $("attachment-drafts").hidden = !list.length;
    $("attachment-strip").hidden = !list.length;
    const key = JSON.stringify([active?.key, cap?.limits?.file_bytes, !!state.draft.pending, list.map(item => [item.id,item.status,item.url,item.error,item.name])]);
    if (key === rendered) return;
    rendered = key;
    const owner = active;
    $("attachment-drafts").replaceChildren(...list.map(item => {
      const node = document.createElement("div"); node.className = "attachment-draft"; node.dataset.status = item.status;
      const offerFile = owner.model.canAddAsFile(item.id, cap?.limits);
      if (isFile(item) || offerFile) {
        node.classList.add("attachment-draft-file");
        node.append(fileLabel(item));
      } else {
        const src = item.url || (item.uploaded && item.status === "ready" ? attachmentURL(owner.info, owner.operator, item.id) : "");
        const preview = document.createElement("button"); preview.type = "button"; preview.className = "attachment-draft-preview";
        preview.title = item.name; preview.setAttribute("aria-label", `放大查看图片 ${item.name}`); preview.disabled = !src;
        const image = document.createElement("img"); image.alt = item.name;
        if (src) image.src = src;
        else image.hidden = true;
        const fallback = document.createElement("span"); fallback.className = "attachment-draft-fallback";
        fallback.textContent = "预览不可用"; fallback.hidden = !!src;
        image.addEventListener("error", () => { image.hidden = true; fallback.hidden = false; });
        preview.append(image, fallback);
        preview.addEventListener("click", () => { if (active === owner && src) openImagePreview(document, src, item.name); });
        node.append(preview);
      }
      const status = document.createElement("span"); status.className = "attachment-draft-status";
      status.textContent = item.status === "ready" ? "" : item.error || ({uploading:"上传中…", checking:"正在确认…", reselect:"请重新选择附件"}[item.status] || "等待上传");
      status.hidden = !status.textContent;
      node.append(status);
      if (offerFile) {
        const button = document.createElement("button"); button.type = "button"; button.className = "attachment-retry";
        button.textContent = "作为文件添加";
        button.addEventListener("click", () => {
          if (active === owner && editable()) owner.model.asFile(item.id, capability()?.limits);
        });
        node.append(button);
      }
      if (["failed", "reselect"].includes(item.status) && !state.draft.pending) {
        const retry = document.createElement("button"); retry.type = "button"; retry.className = "attachment-retry"; retry.textContent = item.file || item.uploaded ? "重试" : "重新选择";
        retry.addEventListener("click", () => {
          if (active !== owner || !editable()) return;
          if (item.file || item.uploaded) void owner.model.retry(item.id);
          else choose(item.id);
        }); node.append(retry);
      }
      const remove = document.createElement("button"); remove.type = "button"; remove.className = "attachment-remove";
      remove.dataset.tooltip = isFile(item) ? "移除文件" : "移除图片";
      remove.append(createNavigationIcon(document, "close")); remove.setAttribute("aria-label", `移除${isFile(item) ? "文件" : "图片"} ${item.name}`); remove.disabled = !!state.draft.pending;
      remove.addEventListener("click", () => { if (active === owner && editable()) { owner.model.remove(item.id); $("message-input").focus(); } });
      node.append(remove); return node;
    }));
    updateScrollControls();
  }
  function choose(replaceID = null) {
    if (!editable()) return;
    if (!capability()?.limits) { void loadCapabilities(active, true); return; }
    pickerOwner = {context:active, replaceID};
    const limits = capability().limits;
    $("attachment-input").accept = limits.remote_materials ? [...limits.mime_types, ".txt"].join(",") : limits.file_bytes ? "" : limits.mime_types.join(",");
    $("attachment-input").value = "";
    closeMenu();
    // Keep this click synchronous with the user's gesture, including mobile Safari.
    $("attachment-input").click();
  }
  function addFiles(files, context = active) {
    const limits = context && capabilities.get(context.key)?.limits;
    if (!files.length || !context || context.draft.pending || !limits) return;
    const before = context.model.items().length;
    const errors = context.model.addFiles(files, limits);
    if (state.draft === context.draft) {
      runtime.notice("attachment-error", errors.join(" ")); render(); changed();
      if (context.model.items().length > before) {
        const list = $("attachment-drafts"); list.scrollLeft = list.scrollWidth;
        updateScrollControls();
      }
    }
  }
  function mount() {
    const list = $("attachment-drafts");
    list.addEventListener("scroll", updateScrollControls);
    window.addEventListener("resize", updateScrollControls);
    if (window.ResizeObserver) new window.ResizeObserver(updateScrollControls).observe(list);
    for (const [id, direction] of [["attachment-scroll-prev", -1], ["attachment-scroll-next", 1]]) {
      $(id).addEventListener("click", () => list.scrollBy({left:direction * Math.max(106, list.clientWidth * .8),
        behavior:window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth"}));
    }
    $("add-files").addEventListener("click", () => choose());
    const compose = $("compose");
    compose.addEventListener("dragover", event => {
      if (!Array.from(event.dataTransfer?.types || []).includes("Files")) return;
      event.preventDefault();
      const enabled = editable() && !!capability()?.limits;
      event.dataTransfer.dropEffect = enabled ? "copy" : "none";
      compose.classList.toggle("drop-ready", enabled);
    });
    compose.addEventListener("dragleave", event => {
      if (!compose.contains(event.relatedTarget)) compose.classList.remove("drop-ready");
    });
    compose.addEventListener("drop", event => {
      compose.classList.remove("drop-ready");
      if (!event.dataTransfer?.files?.length) return;
      event.preventDefault();
      if (editable()) addFiles(Array.from(event.dataTransfer.files));
    });
    $("attachment-input").addEventListener("change", () => {
      const picked = pickerOwner; pickerOwner = null;
      const files = Array.from($("attachment-input").files || []); $("attachment-input").value = "";
      if (!picked || !files.length || picked.context.draft.pending) return;
      if (picked.replaceID) picked.context.model.remove(picked.replaceID);
      // The OS selector may hide the page; its change event can precede network
      // reconciliation on return. Retain the File in its original draft anyway.
      addFiles(files, picked.context);
      if (state.draft === picked.context.draft) $("compose-more").focus();
    });
    $("attachment-input").addEventListener("cancel", () => { pickerOwner = null; $("compose-more").focus(); });
    $("message-input").addEventListener("paste", event => {
      if (!editable() || !capability()?.limits) return;
      const files = clipboardFiles(event.clipboardData);
      if (!files.length) return;
      event.preventDefault();
      const text = event.clipboardData.getData("text/plain");
      if (text) {
        const input = $("message-input"); input.setRangeText(text, input.selectionStart, input.selectionEnd, "end");
        input.dispatchEvent(new window.Event("input", {bubbles:true}));
      }
      addFiles(files);
    });
  }
  function renderMessage(container, message) {
    if (!message.attachments?.length) return;
    const group = document.createElement("div"); group.className = "room-message-attachments"; container.append(group);
    const summary = document.createElement("span"); summary.className = "sr-only";
    summary.textContent = attachmentSummary(message.attachments); group.append(summary);
    for (const attachment of message.attachments) {
      const src = attachmentURL(state.info, state.operator, attachment.id, message.seq);
      if (isFile(attachment)) { group.append(fileLabel(attachment, src)); continue; }
      const button = document.createElement("button"); button.type = "button"; button.className = "attachment-preview";
      button.setAttribute("aria-label", `放大查看图片 ${attachment.name}`);
      const img = document.createElement("img"); img.className = "message-image"; img.alt = attachment.name;
      img.loading = "lazy"; img.decoding = "async"; img.referrerPolicy = "no-referrer"; img.src = src;
      button.append(img); group.append(button);
      button.addEventListener("click", () => openImagePreview(container.ownerDocument, src, attachment.name));
      img.addEventListener("error", () => { button.replaceChildren(); button.className = "attachment-error"; button.textContent = "图片加载失败，点击重试"; }, {once:true});
    }
  }
  return {mount, activate, render, renderMessage, blockReason,
    clear:draft => models.get(draft)?.clear(), release:draft => models.get(draft)?.dispose()};
}
