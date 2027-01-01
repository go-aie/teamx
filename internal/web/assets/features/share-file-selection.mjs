import { fileSize } from "./document-reader.mjs";
import { retainDiscussion } from "./conversation-share-tasks.mjs";
import { formatLocalMinute } from "../time.mjs";

const reasons = {
  workspace_source_changed:"成员或工作区已变更", reference_unavailable:"原消息缺少工作区信息",
  workspace_source_unavailable:"无法核对原工作区", file_not_allowed:"无法访问此文件",
  file_not_found:"找不到原文件", file_too_large:"超过 16 MiB", image_limit_exceeded:"图片超出预览限制",
  preview_type_unavailable:"暂不支持此格式", file_changed:"文件已变化"
};
const label = file => file.author + " · " + file.path;
const total = files => fileSize(files.reduce((size, file) => size + file.size, 0));

function fileInfo(doc, file, extra = []) {
  const info = doc.createElement("span"), detail = doc.createElement("small");
  info.className = "share-file-info";
  detail.textContent = [file.author, ...extra].filter(Boolean).join(" · ");
  if (file.mtime) {
    const modified = doc.createElement("time");
    modified.dateTime = file.mtime;
    modified.textContent = "修改于 " + formatLocalMinute(file.mtime);
    detail.append(modified);
  }
  info.append(file.path, detail);
  return info;
}

export function showDeliveredFiles(list, files) {
  const doc = list.ownerDocument;
  list.replaceChildren();
  for (const file of files) {
    const row = doc.createElement("div"), size = doc.createElement("span");
    size.className = "quiet";
    size.textContent = fileSize(file.size);
    row.append(fileInfo(doc, file), size);
    list.append(row);
  }
}

export function createFileSelection({$, post, options, reader, refresh}) {
  const host = $("share-files"), doc = host.ownerDocument;
  const include = $("share-include-files"), list = $("share-file-list"), note = $("share-file-note");
  let snapshot, pending, digest, previous = [], recheck = [];
  const rows = new Map(), selected = new Map();
  const chosen = () => [...selected.values()];
  const valid = () => !pending && (!selected.size || !!digest);
  function payload() {
    return {file_ids:[...selected.keys()], files_digest:digest || "", reviewed_files:!!previous.length};
  }
  function omitted(files) {
    const kept = new Set(chosen().map(file => file.source));
    return files.filter(file => !kept.has(file.source));
  }
  function describe(file) {
    const old = previous.find(item => item.source === file.source);
    const changed = old && (file.mtime !== old.mtime || file.size !== old.size || file.version && file.version !== old.version);
    return fileInfo(doc, file, ["分享中的消息 " + file.messages.map(n => "#" + n).join("、"),
      file.reason ? reasons[file.reason] || "暂不可用" : fileSize(file.size),
      old && (changed ? "版本已变化" : "原链接已包含")]);
  }
  function listCandidates(files = []) {
    rows.clear();
    list.replaceChildren();
    for (const file of files) {
      const row = doc.createElement("div"), tag = doc.createElement("label"), box = doc.createElement("input");
      const id = file.candidate_id, open = doc.createElement("button");
      const item = {file, box, open};
      rows.set(id, item);
      box.type = "checkbox";
      box.value = id;
      box.onchange = () => {
        if (box.checked) selected.set(id, {...item.file, version:undefined});
        else selected.delete(id);
        void check(false);
      };
      tag.append(box, describe(file));
      open.className = "text-button button-compact";
      open.type = "button";
      open.onclick = () => reader().openFile(item.file, open);
      row.append(tag, open);
      list.append(row);
    }
  }
  function show(hint = "") {
    retainDiscussion($("share-preview").querySelector(".timeline"), () => render(hint));
    refresh(valid());
  }
  function render(hint) {
    host.hidden = false;
    const count = selected.size;
    if (!hint && rows.size && recheck.length && !previous.length) hint = "请重新勾选文件";
    $("share-file-count").textContent = count ? "已选 " + count + " 项 · " + total(chosen()) : hint;
    $("share-file-progress").hidden = !pending;
    list.hidden = !include.checked || !rows.size;
    for (const [id, {file, box, open}] of rows) {
      box.checked = selected.has(id);
      box.disabled = !box.checked && !!file.reason;
      open.hidden = !selected.get(id)?.version || !digest && !pending;
      open.disabled = !digest;
      open.textContent = open.hidden ? "" : file.kind === "download" ? "下载核对" : "预览";
    }
    // Keep previously verified links in place during a new check, but never
    // let an old digest authorize a preview of the new selection.
    reader().selectFiles(digest || pending ? chosen().filter(file => file.version) : [], !!pending);
  }
  function cancelCheck() {
    pending?.abort();
    pending = digest = null;
    list.inert = false;
  }
  function reset() {
    cancelCheck();
    snapshot = null;
    previous = recheck = [];
    selected.clear();
    host.hidden = true;
    include.checked = false;
    listCandidates();
    note.textContent = "";
  }
  function update(next, old, messageCount) {
    const samePreview = next && next === snapshot;
    // Clearing every message also discards the draft file choices. Files
    // already published are still accounted for separately in confirmation.
    if (samePreview && !messageCount) recheck = [];
    else if (selected.size) recheck = chosen();
    selected.clear();
    cancelCheck();
    snapshot = next;
    previous = old || [];
    note.textContent = "";
    if (!next || !next.hasFiles && !next.fileLimit && !previous.length && !recheck.length) {
      host.hidden = true;
      listCandidates();
      return;
    }
    include.disabled = !messageCount || !next.hasFiles;
    include.checked = !include.disabled && (samePreview ? include.checked : !!(previous.length || recheck.length));
    if (include.checked) return void check(true);
    listCandidates();
    if (messageCount && next.fileLimit) note.textContent = "会话过长或文件链接过多，无法完整列出文件。本次只能分享消息和已选任务。";
    else if (messageCount && previous.length) note.textContent = "请重新选择要保留的文件，未选的文件将从新链接移除。";
    show(messageCount ? "" : "请先选择消息");
  }
  async function check(listFiles) {
    cancelCheck();
    if (!include.checked || !listFiles && !selected.size) {
      selected.clear();
      if (!include.checked) listCandidates();
      note.textContent = "";
      show();
      return;
    }
    const controller = pending = new AbortController();
    // A change in message scope renumbers references. Leave the old rows in
    // place until the new list arrives, without allowing stale selections.
    list.inert = listFiles;
    show();
    let hint = "";
    try {
      const result = await post("preview", {...options(), boundary:snapshot.boundary, list_files:listFiles,
        file_ids:[...selected.keys()]}, controller.signal);
      if (pending !== controller) return;
      if (listFiles) {
        listCandidates(result.candidates);
        if (!rows.size) {
          include.checked = false;
          include.disabled = true;
          hint = "所选消息没有交付文件";
        }
      } else {
        const verified = new Map(result.candidates?.map(f => [f.candidate_id,f]));
        for (const [id, before] of selected) {
          const file = verified.get(id);
          if (!file || before.version && file.version !== before.version) {
            note.textContent = before.path + " 已变化，请取消该项后重新选择。";
            return;
          }
        }
        for (const [id,file] of verified) {
          const item = rows.get(id);
          item.file = file;
          item.box.nextElementSibling.replaceWith(describe(file));
          selected.set(id,file);
        }
      }
      digest = result.files_digest;
      note.textContent = selected.size && !digest ? "选中项无法分享，请取消该项或刷新预览。" : "";
      const removed = omitted(previous);
      if (removed.length) {
        const available = new Set([...rows.values()].filter(item => !item.file.reason).map(item => item.file.source));
        const missing = removed.filter(old => !available.has(old.source));
        note.textContent += " 请重新选择要保留的文件，未选的文件将从新链接移除。" +
          (missing.length ? " 已不可用　" + missing.map(label).join("、") : "");
      }
    } catch (error) {
      if (pending !== controller) return;
      if (listFiles) listCandidates();
      note.textContent = error.status === 413 ? "最多选择 10 项、合计 32 MiB，请减少所选文件或停止其他分享。" :
        "无法核对文件，请刷新预览或取消选择。";
    } finally {
      if (pending === controller) {
        pending = null;
        list.inert = false;
        show(hint);
      }
    }
  }
  function confirmation() {
    const removed = omitted(previous);
    const lines = [];
    const skipped = omitted(recheck).filter(old => !removed.some(item => item.source === old.source));
    if (skipped.length) lines.push("本次未包含之前选择的文件", ...skipped.map(label));
    if (removed.length) lines.push("新链接将移除以下 " + removed.length + " 份文件", ...removed.map(label));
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
