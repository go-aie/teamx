import { createFileSelection, showDeliveredFiles } from "./share-file-selection.mjs";
import { addDialogClose } from "../dialogs.mjs";
import { randomUUID } from "../random-id.mjs";
import { spaceCapabilities } from "../space-context.mjs";
import { validShareFragment } from "../share-links.mjs";
import { formatLocalMinute as format } from "../time.mjs";
import { mountConversationReader } from "./conversation-reader.mjs";

export function createConversationSharing({env, runtime, roomsUI}) {
  const {document, window, request} = env;
  const {$, state, confirmAction} = runtime;
  const dialog = $("share-dialog");
  const options = () => ({audience:"authenticated_link", mode:$("share-mode").value, include_tasks:$("share-tasks").checked});
  const enabled = () => spaceCapabilities().conversation_sharing === true;
  const manageable = room => !!room?.share && state.managed;
  const available = (room = roomsUI.selectedEntry()) => state.managed && !!room &&
    (manageable(room) || enabled() && room.status === "ready");
  let target, roomName, current, reader, opener, pending, lastHint, busy = false;
  const post = (path, data, signal) => request("/v1/rooms/share/" + path, {...target, ...data}, undefined, 30000, signal);

  const selection = createFileSelection({$, post, options, reader:() => reader,
    refresh:valid => { $("share-apply").disabled = busy || !reader?.boundary || !valid; }});

  function feedback(text = "") {
    $("share-feedback").textContent = text;
    $("share-feedback").hidden = !text;
  }
  function reset() {
    selection.reset();
    $("share-delivered-list").replaceChildren();
    $("share-state").hidden = true;
    reader?.destroy();
    reader = null;
    $("share-link").value = "";
    $("share-open").removeAttribute("href");
    for (const id of ["summary", "preview", "options", "result", "retry"]) $("share-" + id).hidden = true;
    feedback();
  }
  function close() {
    if (!busy) dialog.close();
  }
  function title(action, name = roomName) {
    $("share-title").textContent = action + " · " + name;
    $("share-title").title = name;
  }
  function showExpiry(boundary) {
    const days = Number($("share-days").value);
    $("share-expiry").textContent = boundary ? "预计 " +
      format(Date.parse(boundary.as_of) + days * 86400000) + " 到期。" : "";
  }
  function preview(message = "") {
    reset();
    const replacing = !!current.grant;
    const action = replacing ? "重新生成链接" : "分享会话";
    title(action);
    feedback(replacing ? "请核对预览。确认后，原链接立即失效。" : message);
    $("share-tasks").checked = !$("share-task-option").hidden && (!replacing || !!current.grant.include_tasks);
    $("share-mode").value = current.grant?.mode || "snapshot";
    $("share-days").value = String(current.grant?.valid_days || 7);
    $("share-apply").textContent = replacing ? "下一步" : "生成链接";
    $("share-options").hidden = $("share-preview").hidden = false;
    reader = mountConversationReader($("share-preview"), {
      preview:true, readFile:selection.read, navigationChanged:runtime.navigationChanged,
      read:(query, signal) => post("preview", {...options(), ...query}, signal),
      changed:snapshot => {
        $("share-files").inert = !!snapshot?.stale;
        if (snapshot?.stale) {
          $("share-apply").disabled = true;
          return;
        }
        if (snapshot) title(action, snapshot.title);
        showExpiry(snapshot?.boundary);
        selection.update(snapshot, current?.grant?.files);
        $("share-apply").disabled = busy || !snapshot?.boundary || !selection.valid();
      }
    });
    void reader.load();
  }
  function display(result, message = "") {
    reset();
    const {fragment, ...view} = result;
    current = view;
    const grant = view.grant;
    if (!grant) {
      if (enabled()) return preview(message);
      feedback(message || "当前已关闭分享。");
      return;
    }
    feedback(message);
    $("share-summary").hidden = false;
    title("管理分享");
    $("share-name-label").hidden = $("share-name").hidden = grant.title === roomName;
    $("share-name").textContent = grant.title;
    const inactive = view.expired ? "已到期" : view.auth_changed || view.invalidated ? "已失效" : !enabled() ? "已暂停" : "";
    $("share-state").hidden = false;
    $("share-state").textContent = inactive || "已分享";
    $("share-state").classList.toggle("active", !inactive);
    const files = grant.files || [];
    const content = grant.include_tasks ? "消息、任务与进展" : "消息";
    $("share-range").textContent = files.length ? content + "和 " + files.length + " 份文件" : content;
    $("share-cutoff-label").textContent = grant.mode === "live" ? "更新方式" : "消息截至";
    $("share-cutoff").textContent = grant.mode === "live" ? "持续更新" : format(grant.as_of);
    $("share-delivered").hidden = !files.length;
    showDeliveredFiles($("share-delivered-list"), files);
    $("share-end").textContent = format(grant.expires_at);
    $("share-replace").hidden = !enabled();
    const hasLink = validShareFragment(fragment);
    $("share-help").hidden = enabled() && hasLink;
    $("share-help").textContent = enabled() ? "链接仅在生成时显示。如需再次复制，请重新生成链接。" :
      "本站已关闭分享。重新启用后，未到期的链接可恢复访问。";
    if (hasLink) {
      const url = window.location.origin + "/share#" + fragment;
      $("share-result").hidden = false;
      $("share-link").value = url;
      $("share-open").href = url;
    }
  }

  function stopped() {
    current = pending = null;
    feedback("已停止分享。");
  }

  async function inspect(message = "") {
    const identity = target;
    current = null;
    reset();
    feedback("正在核对分享状态…");
    try {
      const view = await post("state");
      if (target !== identity) return;
      if (pending) {
        if (view.request_id === pending.request_id) {
          if (pending.action === "stop") return stopped();
          message = "分享已生效，但未收到链接。如需复制，请重新生成。";
        } else if (view.revision === pending.expected_revision) {
          feedback("尚未确认操作结果，请稍后再核对。");
          $("share-retry").hidden = false;
          return;
        } else message = "分享状态已变化，请核对最新结果。";
        pending = null;
      }
      display(view, message);
    } catch {
      if (target !== identity) return;
      feedback(pending ? "操作结果待确认，请稍后核对分享状态。" : "暂时无法核对分享状态，请重试。");
      $("share-retry").hidden = false;
    }
  }

  async function apply(stop) {
    if (busy || !current || !stop && (!reader?.boundary || !selection.valid())) return;
    const identity = target, view = current;
    if (stop && !await confirmAction({title:"停止分享？", message:"原链接将失效。会话和正在进行的工作不受影响。", confirmLabel:"停止分享"})) return;
    if (!stop) {
      const changes = selection.confirmation();
      const message = [current.grant && "重新生成后，原链接将立即失效。", changes].filter(Boolean).join("\n");
      if (message && !await confirmAction({title:current.grant ? "重新生成链接？" : "核对未包含的文件",
        message, confirmLabel:current.grant ? "确认重新生成" : "生成链接", danger:false})) return;
    }
    if (identity !== target || view !== current) return;
    const action = stop ? "stop" : current.grant ? "replace" : "create";
    pending = {action, request_id:randomUUID(), expected_revision:current.revision};
    if (current.grant) pending.share_id = current.grant.share_id;
    if (!stop) Object.assign(pending, options(), selection.payload(), {valid_days:Number($("share-days").value), boundary:reader.boundary});
    busy = true;
    reset();
    feedback(stop ? "正在停止分享…" : "正在生成链接…");
    try {
      const result = await post("apply", pending);
      if (stop) return stopped();
      pending = null;
      display(result, validShareFragment(result.fragment) ? "" : "分享已生效。如需取得链接，请重新生成。");
    } catch (error) {
      // A transport failure may follow a committed write. Never issue another
      // secret or report a successful stop from the client-side intent alone.
      if (error.status >= 400 && error.status < 500 || error.code === "share_copy_failed") {
        pending = null;
        const reason = error.code === "share_copy_failed" ? "无法保存文件副本，操作未生效。请检查存储空间后重试。" :
          error.code === "share_files_changed" ? "文件已变化，请重新预览。操作未生效。" :
          error.code === "share_files_too_large" ? "文件容量不足，请减少所选文件或停止其他分享。操作未生效。" :
          error.status === 409 ? "分享状态或预览已变化，操作未生效。请重新预览。" :
          error.status === 413 ? "分享内容超过容量上限，操作未生效。请减少分享内容或停止其他分享。" : "操作未生效，请核对分享状态。";
        await inspect(reason);
      } else await inspect();
    } finally {
      busy = false;
      runtime.changed("catalog");
    }
  }

  function open(room = roomsUI.selectedEntry(), button = $("room-menu-label")) {
    if (!available(room) || dialog.open) return;
    const {service_epoch, operator} = state.catalog;
    target = {service_epoch, caller:{kind:"human", id:operator}, room_id:room.room_id, room_instance:room.room_instance};
    $("share-scope").hidden = !!room.is_direct;
    $("share-task-option").hidden = !room.collaboration || !!room.is_direct;
    lastHint = room.share;
    opener = button;
    roomName = room.name;
    title(room.share ? "管理分享" : "分享会话");
    dialog.showModal();
    void inspect();
    runtime.navigationChanged();
  }
  function render() {
    const room = roomsUI.selectedEntry();
    $("conversation-open-share").querySelector("span").textContent = manageable(room) ? "管理分享" : "分享会话";
    $("share-status").hidden = !manageable(room);
    $("share-status").textContent = !room?.share?.active ? "管理分享" : room.share.mode === "live" ? "正在持续分享" : "已分享";
    if (!target || busy || !current) return;
    const entry = state.catalog?.rooms.find(item => item.room_id === target.room_id && item.room_instance === target.room_instance);
    if (!entry || target.service_epoch !== state.catalog.service_epoch || target.caller.id !== state.catalog.operator) return close();
    const removed = lastHint?.revision === current.revision && !entry.share;
    const changed = entry.share?.revision === current.revision && lastHint?.revision === current.revision &&
      entry.share.active !== lastHint.active;
    lastHint = entry.share;
    if (removed || changed || entry.share?.revision > current.revision) {
      void inspect("分享状态已变化，请核对最新结果。");
    }
  }
  function mount() {
    addDialogClose({document, dialog, header:$("share-header"), onClose:close});
    dialog.addEventListener("close", () => {
      reset();
      target = current = pending = null;
      opener?.focus({preventScroll:true});
      runtime.navigationChanged();
    });
    $("share-status").addEventListener("click", () => open(roomsUI.selectedEntry(), $("share-status")));
    $("share-tasks").addEventListener("change", () => reader?.load());
    $("share-mode").addEventListener("change", () => reader?.load());
    $("share-days").addEventListener("change", () => showExpiry(reader?.boundary));
    $("share-retry").addEventListener("click", () => inspect());
    $("share-apply").addEventListener("click", () => apply(false));
    $("share-replace").addEventListener("click", () => preview());
    $("share-stop").addEventListener("click", () => apply(true));
    $("share-copy").addEventListener("click", async () => {
      const input = $("share-link"), url = input.value;
      try {
        await window.navigator.clipboard.writeText(url);
        if (url === input.value) feedback("链接已复制。");
      } catch {
        if (url !== input.value) return;
        input.select();
        feedback("请手动复制选中的链接。");
      }
    });
  }
  return {mount, render, open, close, available, manageable, get taskLayer() { return reader?.taskLayer; }};
}
