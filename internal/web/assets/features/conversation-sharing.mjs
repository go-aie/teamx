import { addDialogClose } from "../dialogs.mjs";
import { randomUUID } from "../random-id.mjs";
import { spaceCapabilities } from "../space-context.mjs";
import { validShareFragment } from "../share-links.mjs";
import { createDateFormatter } from "../time.mjs";
import { mountConversationReader } from "./conversation-reader.mjs";

const format = createDateFormatter();

export function createConversationSharing({env, runtime, roomsUI}) {
  const {document, window, request} = env;
  const {$, state, confirmAction} = runtime;
  const dialog = $("share-dialog");
  const options = () => ({audience:"authenticated_link", mode:$("share-mode").value, include_tasks:$("share-tasks").checked});
  const enabled = () => spaceCapabilities().conversation_sharing === true;
  const manageable = room => !!room?.share && state.managed;
  const available = (room = roomsUI.selectedEntry()) => state.managed && !!room &&
    (manageable(room) || enabled() && room.status === "ready");
  let target, current, reader, opener, pending, lastHint, busy = false;
  const post = (path, data, signal) => request("/v1/rooms/share/" + path, {...target, ...data}, undefined, 30000, signal);

  function feedback(text = "") {
    $("share-feedback").textContent = text;
    $("share-feedback").hidden = !text;
  }
  function reset() {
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
  function showExpiry(boundary) {
    const days = Number($("share-days").value);
    const {mode, include_tasks} = options();
    let scope = mode === "live" ? "之后你和成员发送的消息也会分享，直到到期或停止。" : "仅分享本次预览的消息。";
    if (include_tasks) scope = mode === "live" ? scope + "这些任务的负责人、依赖、状态和交付进展也会更新。新增任务和文字修改不会分享。" : "消息和任务进展截至本次预览。";
    $("share-expiry").textContent = boundary ? scope + "预计 " +
      format(Date.parse(boundary.as_of) + days * 86400000) + " 到期。" : "";
  }
  function preview(message = "") {
    reset();
    const replacing = !!current.grant;
    feedback(replacing ? "重新生成后，原链接立即失效。请把新链接发给仍需查看的人。" : message);
    $("share-tasks").checked = !$("share-task-option").hidden && (!replacing || !!current.grant.include_tasks);
    $("share-mode").value = current.grant?.mode || "snapshot";
    $("share-days").value = String(current.grant?.valid_days || 7);
    $("share-apply").textContent = replacing ? "确认重新生成" : "生成链接";
    $("share-options").hidden = $("share-preview").hidden = false;
    reader = mountConversationReader($("share-preview"), {
      preview:true, navigationChanged:runtime.navigationChanged,
      read:(query, signal) => post("preview", {...options(), ...query}, signal),
      changed:snapshot => {
        showExpiry(snapshot?.boundary);
        $("share-apply").disabled = busy || !snapshot?.boundary;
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
    $("share-name").textContent = grant.title;
    const status = view.expired ? "已到期" : view.auth_changed || view.invalidated ? "已失效" : !enabled() ? "已暂停" : "已分享";
    const range = grant.mode === "live" ? "持续更新" : "截至 " + format(grant.as_of);
    $("share-range").textContent = status + " · " + range + (grant.include_tasks ? " · 包含任务与进展" : " · 仅消息") + " · " + format(grant.expires_at) + " 到期";
    $("share-replace").hidden = !enabled();
    $("share-help").textContent = enabled() ? "链接只在生成时显示一次。重新生成后，原链接将失效。" :
      "本站已关闭分享。重新启用后，未到期的链接可恢复访问。";
    if (validShareFragment(fragment)) {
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
    if (busy || !current || !stop && !reader?.boundary) return;
    const identity = target, view = current;
    if (stop && !await confirmAction({title:"停止分享？", message:"原链接将失效。会话和正在进行的工作不受影响。", confirmLabel:"停止分享"})) return;
    if (identity !== target || view !== current) return;
    const action = stop ? "stop" : current.grant ? "replace" : "create";
    pending = {action, request_id:randomUUID(), expected_revision:current.revision};
    if (current.grant) pending.share_id = current.grant.share_id;
    if (!stop) Object.assign(pending, options(), {valid_days:Number($("share-days").value), boundary:reader.boundary});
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
      if (error.status >= 400 && error.status < 500) {
        pending = null;
        const reason = error.status === 409 ? "分享状态或预览已变化，操作未生效。请重新预览。" :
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
    $("share-title").textContent = "分享会话 · " + room.name;
    dialog.showModal();
    void inspect();
    runtime.navigationChanged();
  }
  function render() {
    const room = roomsUI.selectedEntry();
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
    $("share-refresh").addEventListener("click", () => reader?.load());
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
