import { fileSize } from "./conversation-share-files.mjs";
import { createDateFormatter } from "../time.mjs";

const date = createDateFormatter();
const reasons = {
  workspace_source_changed:"成员或工作区已变更", reference_unavailable:"原消息缺少工作区信息",
  workspace_source_unavailable:"无法核对原工作区", file_not_allowed:"无法访问此文件",
  file_not_found:"找不到原文件", file_too_large:"超过 16 MiB", image_limit_exceeded:"图片超出预览限制",
  preview_type_unavailable:"暂不支持此格式", file_changed:"文件已变化"
};
const label = file => file.author + " · " + file.path;
const total = files => fileSize(files.reduce((size, file) => size + file.size, 0));

export function fileSummary(files) {
  return files.map(file => label(file) + " · " + fileSize(file.size) + " · " + date(file.mtime)).join("\n");
}

export function createFileSelection({$, post, options, reader, refresh}) {
  const host = $("share-files"), doc = host.ownerDocument;
  const include = $("share-include-files"), list = $("share-file-list"), note = $("share-file-note");
  let snapshot, pending, digest, entries = [], previous = [], recheck = [];
  const selected = new Map();
  const chosen = () => [...selected.values()];
  const valid = () => !pending && (!selected.size || !!digest);
  function payload() {
    return {file_ids:[...selected.keys()], files_digest:digest || "", reviewed_files:!!previous.length};
  }
  function show() {
    const count = selected.size;
    $("share-file-count").textContent = count ? "（已选 " + count + " 项，共 " + total(chosen()) + "）" : "";
    list.hidden = !include.checked;
    const focus = list.contains(doc.activeElement) ? doc.activeElement.value : null;
    const scroll = host.scrollTop;
    list.replaceChildren();
    for (const file of entries) {
      const row = doc.createElement("div"), tag = doc.createElement("label"), box = doc.createElement("input");
      const text = doc.createElement("span"), detail = doc.createElement("small");
      const id = file.candidate_id, old = previous.find(item => item.source === file.source);
      box.type = "checkbox";
      box.value = id;
      box.checked = selected.has(id);
      box.disabled = !box.checked && !!file.reason;
      box.onchange = () => {
        if (box.checked) selected.set(id, {...file, version:undefined});
        else selected.delete(id);
        void check(false);
      };
      text.textContent = file.path;
      const changed = old && (file.mtime !== old.mtime || file.size !== old.size || file.version && file.version !== old.version);
      detail.textContent = [file.author, "消息 " + file.messages.map(n => "#" + n).join("、"),
        file.reason ? reasons[file.reason] || "暂不可用" : fileSize(file.size),
        old && (changed ? "版本已变化" : "原链接已包含"), file.version && date(file.mtime)].filter(Boolean).join(" · ");
      text.append(detail);
      tag.append(box, text);
      row.append(tag);
      if (box.checked && digest) {
        const open = doc.createElement("button");
        open.className = "text-button button-compact";
        open.type = "button";
        open.textContent = file.kind === "download" ? "下载核对" : "预览";
        open.onclick = () => reader().openFile(file, open);
        row.append(open);
      }
      list.append(row);
      if (focus === id) box.focus({preventScroll:true});
    }
    host.scrollTop = scroll;
    refresh(valid());
  }
  function reset() {
    pending?.abort();
    pending = snapshot = digest = null;
    previous = entries = recheck = [];
    selected.clear();
    host.hidden = true;
    include.checked = false;
    list.replaceChildren();
    note.textContent = "";
  }
  function update(next, old) {
    if (next === snapshot) return;
    const carried = selected.size ? chosen() : recheck;
    reset();
    recheck = carried;
    snapshot = next;
    if (!next) return;
    previous = old || [];
    host.hidden = !next.hasFiles && !next.fileLimit && !previous.length && !recheck.length;
    include.disabled = !next.hasFiles;
    include.checked = !!(previous.length || recheck.length) && !!next.hasFiles;
    if (next.fileLimit) note.textContent = "会话过长或文件链接过多，无法完整列出文件。本次只能分享消息和已选任务。";
    else if (previous.length) note.textContent = "换链前请重新选择文件。未选的文件将从新链接移除。";
    if (include.checked) void check(true);
    else show();
  }
  async function check(listFiles) {
    pending?.abort();
    pending = digest = null;
    reader().selectFiles([]);
    note.textContent = "";
    if (!include.checked || !listFiles && !selected.size) {
      selected.clear();
      show();
      return;
    }
    const controller = pending = new AbortController();
    note.textContent = "正在核对文件…";
    show();
    try {
      const result = await post("preview", {...options(), boundary:snapshot.boundary, list_files:listFiles,
        file_ids:[...selected.keys()]}, controller.signal);
      if (pending !== controller) return;
      if (listFiles) entries = result.candidates || [];
      else {
        const verified = new Map(result.candidates?.map(f => [f.candidate_id,f]));
        for (const [id, before] of selected) {
          const file = verified.get(id);
          if (!file || before.version && file.version !== before.version) {
            note.textContent = before.path + " 已变化，请取消该项后重新选择。";
            return;
          }
        }
        entries = entries.map(item => verified.get(item.candidate_id) || item);
        for (const [id,file] of verified) selected.set(id,file);
      }
      digest = result.files_digest;
      if (digest) reader().selectFiles(chosen());
      note.textContent = selected.size && !digest ? "选中项无法分享，请取消该项或刷新预览。" :
        "读者可下载所选副本，之后的修改不会同步。" + (options().mode === "live" ? "后续消息中的新文件不会自动分享。" : "");
      if (recheck.length) note.textContent += " 预览已刷新，请重新核对之前的选择。";
      if (previous.length) {
        const missing = previous.filter(old => !entries.some(f => f.source === old.source && !f.reason));
        note.textContent += " 换链时请重新选择，未选项将被移除。" + (missing.length ? " 已不可用　" + missing.map(label).join("、") : "");
      }
    } catch (error) {
      if (pending !== controller) return;
      note.textContent = error.status === 413 ? "最多选择 10 项、合计 32 MiB，请减少所选文件或停止其他分享。" :
        "无法核对文件，请刷新预览或取消选择。";
    } finally {
      if (pending === controller) { pending = null; show(); }
    }
  }
  function confirmation() {
    if (!previous.length && !selected.size && !recheck.length) return "";
    const removed = previous.filter(old => !chosen().some(f => f.source === old.source));
    const lines = [];
    const skipped = recheck.filter(old => !chosen().some(f => f.source === old.source) && !removed.some(item => item.source === old.source));
    if (skipped.length) lines.push("本次未包含之前选择的文件", ...skipped.map(label));
    if (selected.size) lines.push("共 " + selected.size + " 项，" + total(chosen()), fileSummary(chosen()),
      "请检查批注、修订记录等内容。修改或删除原件不会撤回已分享的副本。如需撤回，请停止分享。已下载的副本无法收回。");
    if (removed.length) lines.push("新链接将移除" + removed.length + " 项", ...removed.map(label));
    if (previous.length) lines.push("原链接将立即失效。");
    if (options().mode === "live" && selected.size) lines.push("后续消息中的新文件不会自动分享。");
    return lines.join("\n");
  }
  include.addEventListener("change", () => check(true));
  return {reset, update, valid, confirmation, payload,
    read(file, signal) {
      const {file_ids,files_digest} = payload();
      return post("file-preview", {...options(), boundary:snapshot.boundary, file_ids, files_digest, candidate_id:file.candidate_id}, signal);
    }
  };
}
