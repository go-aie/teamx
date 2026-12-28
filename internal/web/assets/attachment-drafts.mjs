import { spaceURL } from "./space-context.mjs";
import { randomUUID } from "./random-id.mjs";

const validID = id => /^(?:img|file)_[a-f0-9]{32}$/.test(id);
const fields = ["id", "kind", "name", "size", "mime_type", "width", "height", "expires_at", "uploaded"];
// Only identities and display metadata cross a page reload. Never persist bytes or URLs.
export function savedAttachments(items) {
  return (Array.isArray(items) ? items : []).filter(item => item && validID(item.id)).slice(0, 4)
    .map(item => Object.fromEntries(fields.filter(key => item[key] !== undefined).map(key => [key, item[key]])));
}
export function attachmentURL(info, operator, id, seq) {
  const query = new URLSearchParams({ room_id: info.room_id, room_instance: info.room_instance,
    service_epoch: info.service_epoch, caller_id: operator, attachment_id: id });
  if (seq) query.set("seq", seq);
  return spaceURL(`/v1/attachments/content?${query}`);
}
export function clipboardFiles(data) {
  const items = Array.from(data?.items || []).filter(item => item.kind === "file").map(item => item.getAsFile()).filter(Boolean);
  // Chromium may create separate File wrappers with different lastModified
  // values for the same clipboard entry. Match mirrored representations by
  // stable metadata and count, preserving distinct entries within either list.
  const mirrored = new Map();
  const key = file => JSON.stringify([file.name, file.size, file.type]);
  for (const file of items) mirrored.set(key(file), (mirrored.get(key(file)) || 0) + 1);
  const extra = Array.from(data?.files || []).filter(file => {
    const count = mirrored.get(key(file)) || 0;
    if (!count) return true;
    mirrored.set(key(file), count - 1);
    return false;
  });
  return [...items, ...extra];
}
export const isFile = item => item.kind === "file" || item.id?.startsWith("file_");
export function attachmentSummary(items) {
  const label = items.some(isFile) ? "附件" : "图片";
  return items.length === 1 ? `[${label}]` : `[${label} ×${items.length}]`;
}

export async function uploadAttachment(fetcher, info, operator, item, file, signal) {
  const query = new URLSearchParams({ room_id: info.room_id, room_instance: info.room_instance,
    service_epoch: info.service_epoch, caller_id: operator, attachment_id: item.id });
  const form = new FormData(); form.append("file", file, file.name);
  const response = await fetcher(`/v1/attachments/upload?${query}`, {method:"POST", body:form, signal, cache:"no-store"});
  const result = await response.json();
  if (!response.ok) {
    throw Object.assign(new Error(result.message || result.error || `附件上传失败 (${response.status})`), {code:result.code});
  }
  return result;
}

// A controller is owned by one installation/Room/operator draft. Async work only
// mutates that owner; selecting another conversation does not cancel its upload.
export function createAttachmentDraft({ draft, info, operator, upload, states, changed,
  urls = URL, timer = setTimeout, clearTimer = clearTimeout, now = () => Date.now() }) {
  draft.attachments = savedAttachments(draft.attachments);
  const local = new Map(draft.attachments.map(item => [item.id, {status:item.uploaded ? "checking" : "reselect"}]));
  let identity = {...info}, checking = null, disposed = false, expiryTimer = null;
  const items = () => draft.attachments.map(item => ({...item, ...local.get(item.id)}));
  function notify() {
    if (disposed) return;
    clearTimer(expiryTimer);
    const expires = draft.attachments.filter(item => local.get(item.id)?.status === "ready" && item.expires_at)
      .map(item => Date.parse(item.expires_at)).filter(value => Number.isFinite(value) && value > now());
    if (expires.length) expiryTimer = timer(() => { expiryTimer = null; void restore(); }, Math.max(1, Math.min(...expires) - now()));
    changed();
  }
  function release(id) {
    const data = local.get(id);
    data?.controller?.abort();
    if (data?.url) urls.revokeObjectURL(data.url);
    local.delete(id);
  }
  function remove(id) {
    if (draft.pending) return;
    release(id); draft.attachments = draft.attachments.filter(item => item.id !== id); notify();
  }
  async function retry(id) {
    if (disposed || draft.pending) return;
    const item = draft.attachments.find(item => item.id === id), data = local.get(id);
    if (!item || !data || data.status === "uploading" || data.status === "confirm-file") return;
    if (!data.file) return restore(true);
    const controller = data.controller = new AbortController();
    data.status = "uploading"; data.error = ""; data.imageRejected = false; notify();
    const timeout = timer(() => controller.abort(), 60000);
    try {
      const result = await upload({...identity}, operator, item, data.file, controller.signal);
      if (disposed || local.get(id) !== data) return;
      if (result.attachment?.id !== id) throw new Error("附件上传回执不匹配，请重试。");
      Object.assign(item, savedAttachments([{...result.attachment, uploaded:true, expires_at:result.expires_at}])[0]);
      data.status = "ready";
    } catch (error) {
      if (disposed || local.get(id) !== data) return;
      data.status = "failed";
      // Pixel and format checks run on the server. Never reinterpret a lost receipt.
      data.imageRejected = !isFile(item) && error.code === "request";
      data.error = error.name === "AbortError" ? "上传中断，请重试" : `上传失败：${error.message}`;
    } finally {
      clearTimer(timeout);
      if (local.get(id) === data) { data.controller = null; notify(); }
    }
  }
  function queue(file, kind, error = "", index = draft.attachments.length) {
    const id = (kind === "file" ? "file_" : "img_") + randomUUID().replaceAll("-", "");
    draft.attachments[index] = {id, kind, name:file.name, size:file.size, mime_type:file.type, uploaded:false};
    const url = kind === "image" && !error ? urls.createObjectURL(file) : null;
    local.set(id, {file, url, error, status:error ? "confirm-file" : "new"});
    if (!error) void retry(id);
  }
  function addFiles(files, limits) {
    if (disposed || draft.pending) return [];
    const errors = [], max = limits.max_attachments ?? limits.max_images;
    for (const file of files) {
      if (draft.attachments.length >= max) { errors.push(`每条消息最多 ${max} 个附件。`); break; }
      const image = file.type ? limits.mime_types.includes(file.type)
        : limits.remote_materials ? limits.mime_types.includes("image/png") && /\.png$/i.test(file.name)
        : /\.(png|jpe?g|webp)$/i.test(file.name);
      if (limits.remote_materials && !image && !/\.txt$/i.test(file.name)) {
        errors.push(limits.max_images ? "当前私信仅支持 PNG 图片和 UTF-8 TXT 文件。" : "当前私信仅支持 UTF-8 TXT 文件。"); continue;
      }
      if (!file.size) { errors.push(`${file.name} 是空文件。`); continue; }
      if (!image) {
        if (!limits.file_bytes) { errors.push("当前会话仅支持 PNG、JPEG 或 WebP 图片。"); continue; }
        if (file.size > limits.file_bytes) { errors.push(`${file.name} 超过单个文件上限 ${formatBytes(limits.file_bytes)}。`); continue; }
        queue(file, "file");
        continue;
      }
      const images = draft.attachments.filter(item => !isFile(item) && local.get(item.id)?.status !== "confirm-file");
      let error = "";
      if (file.size > limits.image_bytes) error = `单张图片不能超过 ${formatBytes(limits.image_bytes)}。`;
      else if (images.length >= limits.max_images) error = `每条消息最多 ${limits.max_images} 张图片。`;
      else if (images.reduce((sum, item) => sum + item.size, 0) + file.size > limits.total_bytes) {
        error = `图片总大小不能超过 ${formatBytes(limits.total_bytes)}。`;
      }
      if (error && limits.remote_materials) { errors.push(error); continue; }
      if (error && (!limits.file_bytes || file.size > limits.file_bytes)) {
        const fileLimit = limits.file_bytes ? `作为文件添加也不能超过 ${formatBytes(limits.file_bytes)}。` : "";
        errors.push(`${file.name}：${error}${fileLimit}`); continue;
      }
      queue(file, "image", error);
    }
    notify(); return errors;
  }
  function canAddAsFile(id, limits) {
    const data = local.get(id);
    return !limits?.remote_materials && !disposed && !draft.pending && data?.file?.size <= limits?.file_bytes &&
      (data.status === "confirm-file" || data.imageRejected);
  }
  function asFile(id, limits) {
    if (!canAddAsFile(id, limits)) return;
    // Changing kind needs a new upload ID, but must keep the user's selection order.
    const file = local.get(id).file, index = draft.attachments.findIndex(item => item.id === id);
    release(id);
    queue(file, "file", "", index);
  }
  async function restore(force = false) {
    if (disposed || checking) return checking;
    const pending = draft.attachments.filter(item => (force && item.uploaded) || local.get(item.id)?.status === "checking" ||
      local.get(item.id)?.status === "ready" && item.expires_at && Date.parse(item.expires_at) <= now());
    if (!pending.length) return;
    const currentIdentity = identity;
    for (const item of pending) if (local.get(item.id)?.status !== "uploading") local.get(item.id).status = "checking";
    notify();
    checking = (async () => {
      try {
        const result = await states(currentIdentity, operator, pending.map(item => item.id));
        if (disposed || currentIdentity !== identity) return;
        for (const item of pending) {
          const data = local.get(item.id);
          if (!data || data.status !== "checking") continue;
          const found = result.attachments.find(value => value.id === item.id);
          if (found?.status === "available" && found.attachment?.id === item.id) {
            delete item.expires_at;
            Object.assign(item, savedAttachments([{...found.attachment, uploaded:true, expires_at:found.expires_at}])[0]);
            data.status = "ready"; data.error = "";
          } else {
            data.status = data.file ? "failed" : "reselect";
            data.error = found?.status === "expired" ? "附件已过期，请移除或重新选择" : "附件缺失或不可用，请移除或重新选择";
          }
        }
      } catch (error) {
        for (const item of pending) {
          const data = local.get(item.id);
          if (currentIdentity === identity && data?.status === "checking") { data.status = "failed"; data.error = `附件状态未确认：${error.message}`; }
        }
      } finally { checking = null; notify(); if (!disposed && currentIdentity !== identity) void restore(); }
    })();
    return checking;
  }
  function activate(next) {
    if (next.service_epoch !== identity.service_epoch) {
      identity = {...next};
      for (const data of local.values()) if (data.status === "ready") data.status = "checking";
    }
    void restore();
  }
  function clear() {
    for (const id of local.keys()) release(id);
    draft.attachments = []; notify();
  }
  function blockReason(limits) {
    const list = items();
    if (list.some(item => item.status === "uploading")) return "附件正在上传，完成后可发送。";
    if (list.some(item => item.status === "checking")) return "正在确认附件状态，请稍候。";
    if (list.some(item => item.status === "confirm-file")) return "请将超限图片作为文件添加，或移除后再发送。";
    if (list.some(item => item.status !== "ready")) return "请重试、移除失败附件，或重新选择附件后再发送。";
    if (limits && (list.length > limits.max_attachments || list.some(item => isFile(item) && (!limits.file_bytes || item.size > limits.file_bytes)))) return "草稿附件超过当前限制，请移除部分附件。";
    const images = list.filter(item => !isFile(item));
    if (limits && (images.length > limits.max_images || images.some(item => item.size > limits.image_bytes) ||
      images.reduce((sum, item) => sum + item.size, 0) > limits.total_bytes)) return "草稿图片超过当前限制，请移除部分图片。";
    return "";
  }
  return {items, addFiles, canAddAsFile, asFile, remove, retry, restore, activate, clear, blockReason,
    dispose() { disposed = true; clearTimer(expiryTimer); for (const id of local.keys()) release(id); }};
}
export const formatBytes = value => value < 1024 ? `${value} B` : value < 1048576 ? `${Number((value/1024).toFixed(1))} KiB` : `${Number((value / 1048576).toFixed(2))} MiB`;
