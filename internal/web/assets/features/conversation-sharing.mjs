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
  const dialog = $("share-dialog"), confirm = $("share-confirm"), all = $("share-all");
  let snapshot, chosen, lastBoundary;
  // Omission means the complete preview. An empty array explicitly excludes all messages.
  const selectedSeqs = () => snapshot && chosen?.size !== snapshot.through ? snapshot.seqs.filter(seq => chosen.has(seq)) : undefined;
  const withMessages = () => ({...options(), message_seqs:selectedSeqs()});
  const options = () => ({audience:"authenticated_link", mode:$("share-mode").value, include_tasks:$("share-tasks").checked});
  const enabled = () => spaceCapabilities().conversation_sharing === true;
  const manageable = room => !!room?.share && state.managed;
  const available = (room = roomsUI.selectedEntry()) => state.managed && !!room &&
    (manageable(room) || enabled() && room.status === "ready");
  let target, roomName, current, reader, opener, pending, lastHint, busy = false;
  const post = (path, data, signal) => request("/v1/rooms/share/" + path, {...target, ...data}, undefined, 30000, signal);

  const selection = createFileSelection({$, post, options:withMessages, reader:() => reader, refresh:updateAction});

  function updateAction() {
    $("share-apply").disabled = busy || !reader?.boundary || !selection.valid() ||
      !chosen?.size && !snapshot?.tasks;
  }

  function syncChecks() {
    const total = snapshot?.seqs?.length || 0;
    const count = chosen?.size || 0;
    const live = options().mode === "live";
    all.checked = count === total;
    all.disabled = !total || live;
    all.indeterminate = count > 0 && count < total;
    $("share-selection").hidden = !total;
    $("share-count").textContent = "已选 " + count + " 条";
    $("share-mode").querySelector("option[value=live]").disabled = !all.checked;
    for (const box of $("share-preview").querySelectorAll("input.share-message")) {
      box.checked = chosen.has(Number(box.value));
      box.disabled = live;
      const row = box.parentElement;
      row.classList.toggle("missing-reply", !!row.dataset.reply && !chosen.has(Number(row.dataset.reply)));
    }
    updateAction();
  }

  function changeMessages() {
    syncChecks();
    // File references are numbered within the selected messages. A different
    // selection requires fresh candidates and a new confirmation digest.
    selection.update(snapshot, current.grant?.files, chosen.size);
  }

  function positionPreview() {
    if (!dialog.classList.contains("selecting")) return;
    const rect = $("conversation").getBoundingClientRect();
    const fits = rect.width >= 500 && rect.left >= 0 && rect.right <= window.innerWidth;
    const left = fits ? rect.left : 0;
    dialog.style.setProperty("--share-left", left + "px");
    dialog.style.setProperty("--share-width", (fits ? rect.width : window.innerWidth) + "px");
  }

  function initialPosition(seqs) {
    if (target.room_instance !== state.info?.room_instance) return;
    const timeline = $("timeline");
    if (timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight < 8) return;
    const top = timeline.getBoundingClientRect().top;
    for (const row of $("messages").querySelectorAll(".message[id]")) {
      const rect = row.getBoundingClientRect();
      if (rect.bottom <= top) continue;
      const index = seqs.indexOf(Number(row.id.slice(8)));
      if (index >= 0) return {number:index + 1, offset:rect.top - top};
    }
  }

  function feedback(text = "") {
    $("share-feedback").textContent = text;
    $("share-feedback").hidden = !text;
  }
  function reset() {
    if (confirm.open) confirm.close();
    dialog.classList.remove("selecting");
    snapshot = chosen = lastBoundary = null;
    selection.reset();
    $("share-delivered-list").replaceChildren();
    $("share-state").hidden = true;
    reader?.destroy();
    reader = null;
    $("share-link").value = "";
    $("share-copy").textContent = "复制链接";
    $("share-copy-note").textContent = "";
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
    const action = replacing ? "重新选择内容" : "选择分享内容";
    title(action);
    feedback(replacing && !current.expired && !current.invalidated ? "创建新链接后，原链接立即失效。" : message);
    $("share-tasks").checked = !$("share-task-option").hidden && (!replacing || !!current.grant.include_tasks);
    $("share-mode").value = current.grant?.mode || "snapshot";
    $("share-days").value = String(current.grant?.valid_days || 7);
    $("share-apply").textContent = replacing ? "创建新链接" : "创建分享链接";
    $("share-options").hidden = $("share-preview").hidden = false;
    dialog.classList.add("selecting");
    positionPreview();
    reader = mountConversationReader($("share-preview"), {
      preview:true, initialPosition, readFile:selection.read, navigationChanged:runtime.navigationChanged,
      read:(query, signal) => post("preview", {...options(), ...query}, signal),
      changed:next => {
        $("share-files").inert = !!next?.stale;
        if (next?.stale) {
          $("share-apply").disabled = true;
          return;
        }
        if (next && snapshot !== next) {
          title(action, next.title);
          const ids = next.seqs || [];
          const before = current?.grant;
          const same = lastBoundary && lastBoundary.cleared_through === next.boundary.cleared_through &&
            lastBoundary.restart_id === next.boundary.restart_id;
          if (options().mode === "live") chosen = new Set(ids);
          else if (same) chosen = new Set(ids.filter(seq => chosen.has(seq)));
          else if (lastBoundary) chosen = new Set();
          else if (before?.mode === "snapshot" && !current.invalidated) {
            const prior = new Set(before.message_seqs);
            chosen = new Set(ids.filter(seq => before.message_seqs ? prior.has(seq) : seq <= before.through_seq));
          } else chosen = new Set(ids);
          lastBoundary = next.boundary;
        }
        const changed = snapshot !== next;
        snapshot = next;
        syncChecks();
        if (changed) selection.update(next, current?.grant?.files, chosen?.size);
      }
    });
    void reader.load();
  }
  function display(result, message = "", created = false) {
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
    title(created ? "分享链接已创建" : "分享会话");
    $("share-details").open = !created;

    $("share-name-label").hidden = $("share-name").hidden = grant.title === roomName;
    $("share-name").textContent = grant.title;
    const inactive = view.expired ? "已到期" : view.auth_changed || view.invalidated ? "已失效" : !enabled() ? "已暂停" : "";
    $("share-audience").hidden = !!inactive;
    $("share-audience").textContent = "持有链接并登录本站的用户可查看，链接可转发。" +
      (grant.mode === "live" ? "后续消息也会分享。" : "");
    $("share-state").hidden = created;
    $("share-state").textContent = inactive || "已分享";
    $("share-state").classList.toggle("active", !inactive);
    const files = grant.files || [];
    const content = [grant.message_seqs ? grant.message_seqs.length + " 条消息" : "全部可分享消息",
      grant.include_tasks && "任务与进展"].filter(Boolean).join("、");
    $("share-range").textContent = files.length ? content + "和 " + files.length + " 份文件" : content;
    $("share-cutoff-label").textContent = grant.mode === "live" ? "更新方式" : "消息截至";
    $("share-cutoff").textContent = grant.mode === "live" ? "持续更新" : format(grant.as_of);
    $("share-delivered").hidden = !files.length;
    showDeliveredFiles($("share-delivered-list"), files);
    $("share-end").textContent = format(grant.expires_at);
    $("share-replace").hidden = !enabled();
    $("share-replace").textContent = inactive ? "重新分享" : "重新选择内容";
    const hasLink = validShareFragment(fragment);
    $("share-help").hidden = hasLink;
    $("share-help").textContent = enabled() ? inactive ? "原链接已失效，可以重新创建分享。" :
      "无法再次复制此链接。创建新链接后，原链接将立即失效。" :
      "本站已关闭分享。重新启用后，未到期的链接可恢复访问。";
    if (hasLink) {
      const url = window.location.origin + "/share#" + fragment;
      $("share-result").hidden = false;
      $("share-link").value = url;
      $("share-open").href = url;
      $("share-copy-note").textContent = format(grant.expires_at) + " 到期";
      if (created) void copyLink();
    }
  }

  async function copyLink() {
    const input = $("share-link"), url = input.value;
    if (!url) return;
    try {
      await window.navigator.clipboard.writeText(url);
      if (url === input.value) {
        $("share-copy").textContent = "✓ 已复制";
        $("share-copy-note").textContent = format(current.grant.expires_at) + " 到期";
      }
    } catch {
      if (url !== input.value) return;
      input.focus();
      input.select();
      $("share-copy").textContent = "复制链接";
      $("share-copy-note").textContent = "请手动复制选中的链接。";
    }
  }

  function stopped() {
    current = pending = null;
    dialog.close();
  }

  async function inspect(message = "") {
    const identity = target;
    current = null;
    reset();
    if (!lastHint && !pending && enabled()) {
      dialog.classList.add("selecting");
      positionPreview();
    }
    feedback("正在核对分享状态…");
    try {
      const view = await post(enabled() ? "link" : "state");
      if (target !== identity) return;
      if (pending) {
        if (view.request_id === pending.request_id) {
          if (pending.action === "stop") return stopped();
          message = "已确认分享生效，请复制链接。";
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

  function review() {
    if ($("share-apply").disabled || !current || confirm.open) return;
    const replacement = current.grant && !current.expired && !current.invalidated && !current.auth_changed;
    $("share-confirm-title").textContent = replacement ? "创建新链接" : "创建分享链接";
    const files = selection.payload().file_ids.length;
    $("share-file-warning").hidden = !files;
    $("share-file-live").hidden = options().mode !== "live";
    $("share-confirm-range").textContent = [chosen.size + " 条消息", options().include_tasks && "任务与进展",
      files && files + " 份文件", options().mode === "live" && "持续分享后续消息"].filter(Boolean).join(" · ");
    $("share-changes").textContent = [replacement && "原链接将立即失效。", selection.confirmation()].filter(Boolean).join("\n");
    showExpiry(reader.boundary);
    confirm.showModal();
    runtime.navigationChanged();
  }

  async function apply(stop) {
    if (busy || !current || !stop && (!reader?.boundary || !selection.valid())) return;
    const identity = target, view = current;
    if (stop && !await confirmAction({title:"停止分享？", message:"原链接将失效。会话和正在进行的工作不受影响。", confirmLabel:"停止分享"})) return;
    if (!stop && (!confirm.open || $("share-apply").disabled)) return;
    if (identity !== target || view !== current) return;
    const action = stop ? "stop" : current.grant ? "replace" : "create";
    pending = {action, request_id:randomUUID(), expected_revision:current.revision};
    if (current.grant) pending.share_id = current.grant.share_id;
    if (!stop) Object.assign(pending, withMessages(), selection.payload(), {valid_days:Number($("share-days").value), boundary:reader.boundary});
    busy = true;
    if (stop) {
      reset();
      feedback("正在停止分享…");
    } else {
      $("share-create").disabled = $("share-days").disabled = true;
      $("share-create").textContent = "正在创建…";
    }
    try {
      const result = await post("apply", pending);
      if (stop) return stopped();
      pending = null;
      if (validShareFragment(result.fragment)) display(result, "", true);
      else await inspect("已确认分享生效，请复制链接。");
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
      $("share-create").disabled = $("share-days").disabled = false;
      $("share-create").textContent = "创建并复制";
      updateAction();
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
    title("分享会话");
    dialog.showModal();
    void inspect();
    runtime.navigationChanged();
  }
  function render() {
    const room = roomsUI.selectedEntry();
    $("share-status").hidden = !manageable(room) || !room.share.active || room.share.mode !== "live";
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
    addDialogClose({document, dialog:confirm, header:$("share-confirm-header"), canClose:() => !busy});
    confirm.addEventListener("close", () => runtime.navigationChanged());
    window.addEventListener("resize", positionPreview);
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
    all.addEventListener("change", () => {
      chosen = new Set(all.checked ? snapshot.seqs : []);
      changeMessages();
    });
    $("share-preview").addEventListener("click", event => {
      if (event.target.closest("a,button,input,summary,pre") || window.getSelection()?.toString()) return;
      event.target.closest(".message")?.querySelector(".share-message")?.click();
    });
    $("share-preview").addEventListener("change", event => {
      const box = event.target;
      if (!box.classList.contains("share-message")) return;
      if (box.checked) chosen.add(Number(box.value));
      else chosen.delete(Number(box.value));
      changeMessages();
    });
    $("share-cancel").addEventListener("click", close);
    $("share-apply").addEventListener("click", review);
    $("share-create").addEventListener("click", () => apply(false));
    $("share-replace").addEventListener("click", () => preview());
    $("share-stop").addEventListener("click", () => apply(true));
    $("share-copy").addEventListener("click", copyLink);
  }
  return {mount, render, open, close, available, manageable, closeReview:() => { if (!busy) confirm.close(); }, get taskLayer() { return reader?.taskLayer; }};
}
