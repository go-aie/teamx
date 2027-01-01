import { deviceName } from "./collaboration-workers.mjs";
import { randomUUID } from "../random-id.mjs";
import { agentName } from "../agent-names.mjs";
import { prepareAvatarPicker, renderAvatar } from "../avatars.mjs";
import { createNavigationIcon } from "../icons.mjs";
import { compactViewport, mentionRanges } from "../client.mjs";
import { markdownPreview } from "../markdown.mjs";
import { parseRoomLink } from "../room-links.mjs";
import { addDialogClose } from "../dialogs.mjs";

const graphemes = Intl.Segmenter && new Intl.Segmenter();

function roomAvatarLines(name) {
  // Prefer whole words across separators and script changes. A long leading
  // word gets both lines so a date or suffix never displaces its prefix.
  const parts = name.match(/[a-z]+|[0-9]+|[^a-z0-9\s._/–—-]+/giu) || [name];
  const chars = part => graphemes ? Array.from(graphemes.segment(part), item => item.segment) : Array.from(part);
  const first = chars(parts[0]);
  const latin = /^[a-z0-9]/i.test(parts[0]);
  if (parts[1] && first.length <= (latin ? 5 : 3)) {
    const limit = /^[0-9]/.test(parts[1]) ? 8 : /^[a-z]/i.test(parts[1]) ? 5 : 4;
    return [first, chars(parts[1]).slice(0, limit)];
  }
  if (first.length <= (latin ? 5 : 2)) return [first];
  const split = Math.min(latin ? 4 : 3, Math.ceil(first.length / 2));
  return [first.slice(0, split), first.slice(split, split * 2)];
}

// Room catalog, selection, creation, deletion and default assistant recovery.
export function createRooms({ env, runtime, sharingUI, layoutUI, workspaceUI, conversationUI, settingsUI, membersUI, userMenuUI }) {
  const { document, window, Option, request, setTimeout, clearTimeout } = env;
  const { state, $, notice, setSelectOptions, currentView, refresh, discussionBusy, dismissOnBackdrop, storage } = runtime;

  let defaultAssistantRetrying = false, defaultAssistantError = "";
  let deletion = null;
  let readingScope = "";
  const readingSummaries = new Map();

  function acceptCatalog(catalog) {
    const scope = JSON.stringify([state.installationID, catalog.operator, catalog.service_epoch]);
    if (scope !== readingScope) { readingScope = scope; readingSummaries.clear(); }
    const keys = new Set();
    for (const room of catalog.rooms) {
      const key = JSON.stringify([room.room_id, room.room_instance]); keys.add(key);
      const previous = readingSummaries.get(key), next = room.human_read;
      const current = catalog.operator === state.operator && room.room_id === state.info?.room_id && room.room_instance === state.info?.room_instance;
      const boundary = current ? conversationUI.humanReadSummary?.() : null;
      const valid = next?.status === "ready" &&
        ["revision", "snapshot_seq", "cleared_through", "unread_count", "mention_count"].every(field => Number.isSafeInteger(next[field]) && next[field] >= 0) &&
        next.cleared_through <= next.snapshot_seq && next.mention_count <= next.unread_count &&
        next.revision >= Math.max(previous?.revision || 0, boundary?.revision || 0) &&
        next.snapshot_seq >= Math.max(previous?.snapshot_seq || 0, boundary?.snapshot_seq || 0, current ? state.lastSeq : 0) &&
        next.cleared_through >= Math.max(previous?.cleared_through || 0, boundary?.cleared_through || 0, current ? state.clearedThrough : 0);
      if (valid) readingSummaries.set(key, { ...next });
      else if (next || previous) room.human_read = { ...previous, status: "unavailable" };
    }
    for (const key of readingSummaries.keys()) if (!keys.has(key)) readingSummaries.delete(key);
  }

  const managementKey = "teamx.room-management";

  const selectionKey = "teamx.selected-room";

  let selectedRoom = null, selectionVersion = 0, selectionLoaded = false, awaitDefaultSelection = false;
  const recoveryAttempts = new Set();
  let openFailure = null;
  let revealedRoom = "", suppressedRoomClick = "", roomPress = null;
  const roomKey = room => JSON.stringify([room.room_id, room.room_instance]);
  const recoveryKey = room => JSON.stringify([state.installationID, state.catalog?.service_epoch, state.catalog?.operator, roomKey(room)]);

  // A failed direct conversation still has a committed, human-readable timeline.
  function failedDirect(room = selectedEntry()) {
    return !!room?.is_direct && room.status === "ready" && !room.service && room.runtime_status === "failed" && !hasDeletion(room);
  }

  function conversationAvailability() {
    const room = selectedEntry();
    if (!state.managed || !room || state.info && !failedDirect(room)) return null;
    const operation = state.management;
    const opening = operation?.kind === "open" && roomKey(operation.payload) === roomKey(room);
    const retry = state.catalogConnected && !state.catalog.busy && !state.catalog.write_error && !room.busy &&
      !state.managementSending && (!operation || opening) && room.status === "ready";
    if (opening && state.managementError) return { title: "会话打开结果待确认",
      message: "请稍后重试。", details: state.managementError, retry, pending: true };
    if (opening || room.runtime_status === "opening") return { title: "正在恢复会话…", message: "", retry: false };
    const error = openFailure?.key === recoveryKey(room) ? openFailure.error : room.runtime_error;
    if (error || room.runtime_status === "failed") return { title: "暂时无法继续对话",
      message: "历史消息已保留。", details: error, retry };
    if (room.status !== "ready") return { title: "会话暂不可用", message: "会话操作尚未完成，请核对左侧列表。", retry: false };
    if (room.runtime_status === "closed" && recoveryAttempts.has(recoveryKey(room))) return {
      title: "会话尚未打开", message: "历史消息已保留。", retry };
    return { title: "正在恢复会话…", message: "", retry: false };
  }

  function renderOpenDetails(prefix, error = "") {
    const details = $(prefix + "-details"), diagnostic = $(prefix + "-error");
    if (diagnostic.textContent !== error) {
      details.open = false;
      diagnostic.textContent = error;
    }
    details.hidden = !error;
  }

  function recoverSelection() {
    const room = selectedEntry();
    // Failed recovery requires an explicit retry. A normal lazy Room may open
    // once per service epoch, through the same receipt and settlement guards.
    if (state.suspended || !state.catalogConnected || state.catalog.busy || state.catalog.write_error ||
      state.management || state.managementSending || !room || room.status !== "ready" || room.busy ||
      room.service || room.runtime_status !== "closed" || room.runtime_error ||
      openFailure?.key === recoveryKey(room) || recoveryAttempts.has(recoveryKey(room))) return;
    recoveryAttempts.add(recoveryKey(room));
    startSelection(room);
  }

  function retrySelectedRoom() {
    if (!conversationAvailability()?.retry) return;
    if (state.management?.kind === "open") void runManagement();
    else startSelection(selectedEntry(), true);
  }

  function cancelRoomPress() {
    if (roomPress) clearTimeout(roomPress.timer);
    roomPress = null;
  }

  const actionMenu = $("room-action-menu"), shareAction = $("room-action-share"), deleteAction = $("room-action-delete");
  const actionRoom = key => state.catalog?.rooms.find(room => roomKey(room) === key);
  const actionRow = key => Array.from($("room-list").children).find(row => row.dataset.roomKey === key);
  const canShare = room => sharingUI.manageable(room) || !hasDeletion(room) && sharingUI.available(room);
  const canDelete = room => !isDefaultAssistant(room) && !hasDeletion(room);
  const deleteBlocked = room => !state.catalogConnected || !!state.catalog.busy || !!room.busy || !!state.management || !!state.catalog.write_error;

  function closeRoomActions() {
    cancelRoomPress();
    actionMenu.hidden = true;
    if (revealedRoom) actionRow(revealedRoom)?.children[1]?.setAttribute("aria-expanded", "false");
    revealedRoom = "";
  }

  function showRoomActions(key, focus = false) {
    const row = actionRow(key), more = row?.children[1], room = actionRoom(key);
    if (!room || !more || more.disabled || document.hidden || state.suspended) return false;
    if (revealedRoom && revealedRoom !== key) closeRoomActions();
    revealedRoom = key;
    more.setAttribute("aria-expanded", "true");
    shareAction.hidden = !canShare(room);
    deleteAction.hidden = !canDelete(room);
    deleteAction.disabled = deleteBlocked(room);
    actionMenu.setAttribute("aria-label", "会话操作「" + room.name + "」");
    actionMenu.hidden = false;
    const anchor = (more.getClientRects().length && !pressActions({}) ? more : row).getBoundingClientRect();
    const {width, height} = actionMenu.getBoundingClientRect();
    const left = Math.min(anchor.right - 32, window.innerWidth - width - 8);
    const top = anchor.bottom + height + 12 <= window.innerHeight ? anchor.bottom + 4 : anchor.top - height - 4;
    actionMenu.style.left = Math.max(8, left) + "px";
    actionMenu.style.top = Math.max(8, top) + "px";
    if (focus || document.activeElement === deleteAction && deleteAction.disabled) {
      (shareAction.hidden ? deleteAction : shareAction).focus({preventScroll:true});
    }
    return true;
  }

  const pressActions = event => event.pointerType === "touch" || event.pointerType === "pen" || window.innerWidth <= 640 ||
    window.matchMedia?.("(hover: none), (pointer: coarse)").matches;

  function bindRoomActions(button, more, key) {
    button.setAttribute("aria-keyshortcuts", "Shift+F10");
    button.addEventListener("pointerdown", event => {
      cancelRoomPress();
      if (!pressActions(event) || event.isPrimary === false || event.button !== 0 || more.disabled) return;
      const press = {key, pointerId:event.pointerId, x:event.clientX, y:event.clientY};
      press.timer = setTimeout(() => {
        if (roomPress === press && showRoomActions(key)) suppressedRoomClick = key;
      }, 500);
      roomPress = press;
    });
    button.addEventListener("contextmenu", event => {
      event.preventDefault(); cancelRoomPress();
      if (showRoomActions(key)) suppressedRoomClick = key;
    });
    button.addEventListener("keydown", event => {
      if (event.key !== "ContextMenu" && !(event.key === "F10" && event.shiftKey)) return;
      event.preventDefault(); suppressedRoomClick = "";
      showRoomActions(key, true);
    });
  }

  let conversationFilter = "all";
  const filterLabels = {all:"全部", direct:"私信", room:"房间"};
  const matchesFilter = room => conversationFilter === "all" || !!room.is_direct === (conversationFilter === "direct");

  const searchQuery = () => $("room-search").value.trim().toLowerCase();
  const matchesSearch = (room, query) => !query || room.name?.toLowerCase().includes(query);

  // A second double tap can arrive while the previous smooth scroll is in flight.
  let pendingUnreadTop = null;
  function scrollToNextUnread() {
    const nav = $("room-nav"), end = nav.scrollHeight - nav.clientHeight;
    if (end <= 0) return;
    const start = nav.querySelector(".room-nav-tools").getBoundingClientRect().bottom;
    const stops = [];
    // Use the displayed order, including the pinned assistant, filter and search.
    for (const badge of $("room-list").querySelectorAll(".room-unread")) {
      const row = badge.closest(".room-entry");
      const top = Math.round(nav.scrollTop + row.getBoundingClientRect().top - start);
      stops.push(Math.min(end, top));
      if (top >= end) break; // All remaining unread rows share the final screen.
    }
    const current = pendingUnreadTop ?? nav.scrollTop;
    const index = stops.findIndex(top => Math.abs(top - current) < 1);
    const top = stops[index + 1] ?? stops[0] ?? 0;
    pendingUnreadTop = top;
    nav.scrollTo({top, behavior:window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ? "instant" : "smooth"});
  }

  let searchOpen = false;
  function renderRoomSearch(mobile) {
    const search = $("room-search");
    // Keep an active phone query visible when switching to the desktop toolbar.
    if (mobile) searchOpen = false;
    else if (search.value) searchOpen = true;
    const open = mobile || searchOpen;
    $("room-search-panel").hidden = !open;
    $("room-nav-heading").hidden = open;
    $("close-room-search").hidden = mobile;
    search.placeholder = mobile || conversationFilter === "all" ? "搜索会话" : `搜索${filterLabels[conversationFilter]}`;
  }

  function renderConversationFilter() {
    const mobile = compactViewport(window);
    renderRoomSearch(mobile);
    let unread = 0, filteredUnread = 0;
    for (const room of state.catalog?.rooms || []) {
      const count = room.human_read?.unread_count || 0;
      unread += count;
      if (matchesFilter(room)) filteredUnread += count;
    }
    const badge = count => count > 99 ? "99+" : count > 0 ? String(count) : "";
    $("conversation-unread-total").textContent = badge(filteredUnread);
    $("conversation-unread-total").hidden = mobile || filteredUnread === 0;
    $("mobile-messages-unread").textContent = badge(unread);
    $("mobile-messages-unread").hidden = unread === 0;
    $("mobile-tab-messages").setAttribute("aria-label", `消息，${unread} 条未读消息`);
    $("conversation-filter-label").textContent = !mobile && conversationFilter === "all" ? "消息" : filterLabels[conversationFilter];
    const label = `筛选消息：${filterLabels[conversationFilter]}` + (mobile ? "" : `，${filteredUnread} 条未读消息`);
    $("conversation-filter").setAttribute("aria-label", label);
    $("conversation-filter").dataset.filtered = String(conversationFilter !== "all");
    for (const filter of Object.keys(filterLabels)) {
      $("conversation-filter-" + filter).setAttribute("aria-checked", String(conversationFilter === filter));
      $("conversation-filter-" + filter).setAttribute("aria-label", filterLabels[filter]);
    }
    return unread;
  }

  function closeFilterMenu() {
    $("conversation-filter-menu").hidden = true;
    $("conversation-filter").setAttribute("aria-expanded", "false");
    runtime.navigationChanged();
  }

  function setConversationFilter(filter) {
    closeRoomActions();
    pendingUnreadTop = null;
    conversationFilter = filter;
    closeFilterMenu();
    $("room-nav").scrollTop = 0;
    renderRooms();
    $("conversation-filter").focus();
  }

  function selectedEntry(catalog = state.catalog) {
    return catalog?.rooms.find(room => room.room_id === selectedRoom?.room_id && room.room_instance === selectedRoom?.room_instance);
  }

  // Returning only selects an existing readable conversation. It must not
  // start/retry a Room-opening operation as an ordinary list click may do.
  function restoreConversation({room_id, room_instance}) {
    const room = state.catalog?.rooms.find(room => room.room_id === room_id && room.room_instance === room_instance);
    if (!room || room.status !== "ready" || !room.service) return false;
    selectRoom(room); runtime.enterRoom();
    return true;
  }

  function isDirect(room = selectedEntry()) { return state.managed ? room?.is_direct === true : state.isDirect; }

  function conversationType(room = selectedEntry()) { return room?.is_direct || !state.managed && state.isDirect ? "私信" : "房间"; }

  function isDefaultAssistant(room = selectedEntry(), catalog = state.catalog) {
    const ref = catalog?.default_assistant;
    return !!room && ref?.status !== "deleted" && room.room_id === ref?.room_id && room.room_instance === ref?.room_instance;
  }

  function sourceDirect(agentID, catalog = state.catalog) {
    const source = selectedEntry(catalog)?.members?.find(member => member.id === agentID)?.source;
    return source && catalog.rooms.find(room => room.is_direct && room.status === "ready" &&
      room.room_id === source.room_id && room.room_instance === source.room_instance);
  }

  // Renaming or deleting a DM updates the catalog without changing the group's roster.
  function syncMemberSources(previous) {
    if (!selectedEntry(previous)?.members?.some(m => m.source) && !selectedEntry()?.members?.some(m => m.source)) return;
    const changed = state.members.some(({agent_id}) => {
      const before = sourceDirect(agent_id, previous), after = sourceDirect(agent_id);
      return before?.room_instance !== after?.room_instance || before?.name !== after?.name;
    });
    if (changed) {
      membersUI.renderMembers();
      conversationUI.renderMessages({animate:false});
    }
  }

  function avatarOptions(agentID, membershipID) {
    const room = selectedEntry();
    if (isDirect(room)) return {roomID:state.info?.room_id, direct:true, defaultAssistant:isDefaultAssistant(room), appearance:room?.avatar};
    // Never give an earlier membership the appearance of a replacement.
    if (membershipID && !state.members.some(m => m.agent_id === agentID && m.membership_id === membershipID)) return {};
    const direct = sourceDirect(agentID);
    return direct ? {roomID:direct.room_id, direct:true, defaultAssistant:isDefaultAssistant(direct), appearance:direct.avatar} : {};
  }

  function deletionOperation(room) {
    return state.management?.kind === "delete" && roomKey(state.management.payload) === roomKey(room) ? state.management : null;
  }

  const hasDeletion = room => room.status === "deleting" || !!room.deletion || !!deletionOperation(room);

  function selectRoom(room) {
    notice("room-link-error", "");
    const entry = room && (state.catalog?.rooms.find(entry => entry.room_id === room.room_id && entry.room_instance === room.room_instance) || room);
    if (entry && !matchesFilter(entry)) conversationFilter = "all";
    if (entry && !matchesSearch(entry, searchQuery())) {
      $("room-search").value = "";
      searchOpen = false;
    }
    selectedRoom = room ? { room_id: room.room_id, room_instance: room.room_instance } : null;
    selectionVersion++; awaitDefaultSelection = false;
    layoutUI.resetDirectNavigation();
    try {
      if (selectedRoom) storage?.setItem(selectionKey, JSON.stringify(selectedRoom));
      else storage?.removeItem(selectionKey);
    } catch { /* Keep this tab's selection in memory. */ }
    runtime.selectView(room?.service || null, state.catalog?.operator || state.operator);
    workspaceUI.selectWorkspace(room, state.catalog?.operator || state.operator);
  }

  function selectedTeam() {
    return state.teams.find(team => team.id === $("team").value);
  }

  function managementBusy() {
    const op = state.management;
    return !!(state.managed && (state.catalog?.busy || selectedEntry()?.busy ||
      op && op.kind !== "open" && op.payload.room_instance === selectedRoom?.room_instance));
  }

  function roomName() {
    return state.catalog?.rooms.find(room => room.room_instance === state.info?.room_instance)?.name || state.info?.room_id || "会话";
  }

  let presetChanged = false, presetEpoch;
  const hasPresets = () => !state.externalOnly && state.teams.length > 0;
  function renderTeams(teams) {
    const signature = JSON.stringify(teams);
    if (presetEpoch !== state.catalog.service_epoch || $("create-form").dataset.signature !== signature) {
      const previous = selectedTeam();
      $("create-form").dataset.signature = signature;
      state.teams = teams;
      const selected = teams.find(team => team.id === previous?.id);
      $("team").replaceChildren(new Option("选择预设团队", ""), ...teams.map(team => new Option(team.name, team.id)));
      if (previous && presetEpoch === state.catalog.service_epoch && JSON.stringify(previous) === JSON.stringify(selected)) $("team").value = previous.id;
      else if (previous) presetChanged = true;
      presetEpoch = state.catalog.service_epoch;
    }
    renderCreateSelection();
  }

  let createDirect = false, deviceRead = null, createAvatar;
  const deviceHints = new Map(), readDevices = new Set();
  const remoteSelected = () => createDirect && state.remoteDirect && $("direct-backend").value === "codex";
  const remoteConversation = () => !!selectedEntry()?.remote_codex;

  function unavailableDeviceHint(devices) {
    if (devices.some(d => d.Authorized && d.Online && !d.TextDM && d.Scope.PerCollaboration)) {
      return "已连接的设备需要升级 TeamX Worker。升级后用原地址和原目录重连，无需重新配对。";
    }
    if (devices.some(d => d.TextDM)) {
      return "请在「管理设备」检查授权、连接和预检状态，确认设备已恢复接单。";
    }
    return "请在「管理设备」添加设备，或升级已有设备的 TeamX Worker 后重连。";
  }

  async function loadDirectDevices() {
    const read = {epoch:state.catalog?.service_epoch}, select = $("direct-device");
    deviceRead = read;
    // Keep the last list and hint in place until the replacement is ready.
    const previous = select.value, previousChoice = deviceHints.get(previous)?.choice;
    renderCreateSelection();
    try {
      const {devices} = await request("/v1/collaboration/workers");
      if (read !== deviceRead) return;
      if (read.epoch !== state.catalog?.service_epoch) throw new Error("服务已切换，请刷新设备列表。");
      const bound = devices.filter(d => !d.Revoked);
      const names = bound.map(deviceName);
      const available = [], unavailable = [];
      deviceHints.clear();
      readDevices.clear();
      for (const d of bound) {
        const name = deviceName(d);
        const device = names.indexOf(name) === names.lastIndexOf(name) ? name : name + " · " + d.ID.slice(0, 8);
        for (const r of d.Runtimes || [d]) {
          const reason = !d.Authorized ? "授权已失效" :
            !d.Online ? "离线" : !d.TextDM ? (d.Scope.PerCollaboration ? "需升级 Worker" : "仅限指定仓库") :
            d.Paused ? "暂停接单" : r.Checking ? "正在预检" : r.Failure === "paused" ? "实例已暂停" :
            r.Failure === "login" ? "登录失效" : !r.Ready ? "预检未通过" : "";
          const claude = r.Backend === "claude";
          const label = r.Runtime ? device + (claude ? " · Claude Code · " : " · Codex · ") + r.Runtime : device;
          const key = r.Runtime ? d.ID + "/" + r.Runtime : d.ID;
          const option = new Option(reason ? label + " · " + reason : label, key);
          if (reason) {
            option.disabled = true;
            unavailable.push(option);
          } else {
            available.push(option);
            if (d.ReadDM) readDevices.add(key);
            const status = d.Used >= d.Limit ? "等待名额" : "预检通过";
            const service = [r.Runtime && (claude ? "OpenCSG" : "OpenAI"), r.Model].filter(Boolean).join(" · ");
            const hint = [r.Runtime && label, service, r.Effort && "推理强度配置 " + r.Effort, "在线", status].filter(Boolean).join(" · ");
            deviceHints.set(key, {device:d.ID, service, hint, choice:r.Choice, sends:r.SendDM});
          }
        }
      }
      const current = deviceHints.get(previous);
      const selected = current && current.choice?.backend === previousChoice?.backend && current.choice?.model === previousChoice?.model && current.choice?.effort === previousChoice?.effort ? previous : "";
      const placeholder = new Option(available.length ? "请选择设备和实例" : "暂无可用设备", "");
      setSelectOptions("direct-device", [placeholder, ...available, ...unavailable], selected);
      notice("direct-device-hint", available.length ? deviceHints.get(selected)?.hint || "" : unavailableDeviceHint(bound));
    } catch (err) {
      if (read !== deviceRead) return;
      deviceHints.clear();
      setSelectOptions("direct-device", [new Option("设备列表不可用", "")], "");
      notice("direct-device-hint", err.message);
    } finally {
      if (read === deviceRead) {
        deviceRead = null;
        renderCreateSelection();
      }
    }
  }

  let pickingAssistants = false, assistantRead = null, assistantRows = [];
  let assistantSnapshot = "", assistantError = "";
  const hasCustomAssistant = () => state.catalog?.rooms.some(r => r.is_direct && r.status === "ready" && !isDefaultAssistant(r));
  const pickedAssistants = () => assistantRows.filter(row => row.choice.source && row.input.checked).map(row => row.choice);

  function clearAssistantRows() {
    assistantRows = [];
    assistantSnapshot = assistantError = "";
    $("assistant-list").replaceChildren();
    $("selected-assistants").replaceChildren();
    $("assistant-search").value = "";
    $("assistant-no-results").hidden = true;
    $("assistant-picker").hidden = true;
  }

  function filterAssistants() {
    const query = $("assistant-search").value.trim().toLowerCase();
    for (const {choice, row} of assistantRows) row.hidden = !matchesSearch(choice, query);
    $("assistant-no-results").hidden = assistantRows.some(({row}) => !row.hidden);
    $("assistant-list").scrollTop = 0;
  }

  function changeAssistantSelection() {
    const selected = $("selected-assistants");
    selected.replaceChildren();
    for (const {choice, input, row, label} of assistantRows) {
      if (!choice.source || !input.checked) continue;
      const remove = document.createElement("button"), name = document.createElement("span");
      remove.type = "button";
      remove.setAttribute("aria-label", `取消选择${label}`);
      name.textContent = label;
      remove.append(name, createNavigationIcon(document, "close"));
      remove.addEventListener("click", () => {
        input.checked = false;
        changeAssistantSelection();
        (row.hidden ? $("assistant-search") : input).focus();
      });
      selected.append(remove);
    }
    renderCreateSelection();
  }

  // Only a matching source receipt and destination can carry a selection across a refresh.
  function assistantChoices(choices, type, onChange, previous = []) {
    const checked = new Set(previous.filter(r => r.input.checked).map(r => r.key));
    const rooms = new Map(state.catalog.rooms.map(room => [roomKey(room), room]));
    const labels = choices.map(choice => {
      if (!choices.some(other => other !== choice && other.name === choice.name)) return choice.name;
      const room = choice.source && rooms.get(roomKey(choice.source));
      const detail = isDefaultAssistant(room) ? "默认助理" : room?.created_at &&
        settingsUI.formatDate(room.created_at, {month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit",second:"2-digit"});
      return detail ? choice.name + " · " + detail : choice.name;
    });
    return choices.map((choice, index) => {
      const row = document.createElement("label"), input = document.createElement("input");
      const text = document.createElement("span"), name = document.createElement("strong");
      const key = JSON.stringify([choice.source, choice.destination]);
      input.type = type;
      if (type === "radio") input.name = "invite-assistant";
      input.disabled = !choice.source;
      input.checked = !!choice.source && checked.has(key);
      input.addEventListener("change", () => onChange(choice));
      const avatar = document.createElement("span");
      avatar.setAttribute("aria-hidden", "true");
      const room = choice.source && rooms.get(roomKey(choice.source));
      renderAvatar(document, avatar, {kind:"agent", direct:true, id:choice.source?.room_id,
        appearance:room?.avatar, defaultAssistant:isDefaultAssistant(room)});
      const label = labels[index];
      name.textContent = labels.indexOf(label) === labels.lastIndexOf(label) ? label : label + " · " + (index + 1);
      text.append(name);
      if (choice.issue) {
        const issue = document.createElement("small");
        issue.className = "assistant-issue";
        issue.textContent = [choice.destination, choice.issue].filter(Boolean).join(" · ");
        text.append(issue);
      }
      row.append(input, avatar, text);
      return {choice, input, row, label:name.textContent, key};
    });
  }

  async function loadAssistants() {
    const read = assistantRead = {epoch:state.catalog.service_epoch};
    if (pickingAssistants) notice("create-error", "");
    renderCreateSelection();
    try {
      const choices = await request("/v1/rooms/assistants");
      if (assistantRead !== read) return;
      if (read.epoch !== state.catalog?.service_epoch) throw new Error("服务已切换，请刷新助理列表。");
      const snapshot = JSON.stringify(choices);
      assistantError = "";
      if (snapshot === assistantSnapshot) return;
      const rows = assistantChoices(choices, "checkbox", changeAssistantSelection, assistantRows);
      const removed = assistantRows.filter(r => r.input.checked && !rows.some(next => next.key === r.key));
      assistantRows = rows;
      assistantSnapshot = snapshot;
      $("assistant-list").replaceChildren(...rows.map(r => r.row));
      $("assistant-search-panel").hidden = choices.length <= 6 && !$("assistant-search").value;
      $("assistant-picker").hidden = !choices.length && !$("assistant-search").value;
      filterAssistants();
      changeAssistantSelection();
      if (removed.length) notice("create-error", removed.map(r => r.label).join("、") + " 已不可用或设置已变化，已取消勾选，请重新核对。");
    } catch (error) {
      if (assistantRead === read) assistantError = "无法读取助理，请刷新。" + error.message;
    } finally {
      if (assistantRead === read) {
        assistantRead = null;
        renderCreateSelection();
      }
    }
  }

  function returnToAssistants() {
    pickingAssistants = true;
    void loadAssistants();
    $(hasPresets() ? "choose-team" : "assistant-count").focus();
  }

  function renderAssistantSelection(disabled) {
    const template = !createDirect && !pickingAssistants;
    $("create-assistant-fields").hidden = createDirect;
    $("create-assistant-fields").inert = !pickingAssistants;
    $("create-team-fields").hidden = createDirect || !template && !hasPresets();
    $("create-team-fields").inert = !template;
    $("choose-team").hidden = !hasPresets();
    $("choose-team").disabled = disabled;
    const firstUse = !hasCustomAssistant() || !!assistantSnapshot && !assistantRows.length;
    $("choose-team").textContent = firstUse ? "使用预设团队，体验多人协作" : "使用预设团队";
    $("create-first-assistant").hidden = !firstUse;
    $("create-first-assistant").disabled = disabled;
    if (createDirect) return [];
    const picked = pickedAssistants();
    $("selected-assistants").hidden = !picked.length;
    for (const button of $("selected-assistants").children) button.disabled = disabled;
    $("assistant-search").disabled = disabled || !pickingAssistants;
    $("assistant-refresh").disabled = disabled || !!assistantRead;
    $("assistant-refresh").setAttribute("aria-busy", String(!!assistantRead));
    let status = picked.length ? `已选 ${picked.length} 位助理` : "选择一位或多位助理";
    if (!assistantRows.length) status = !assistantSnapshot ? "正在读取助理…" : state.externalOnly
      ? "暂无助理。新建助理时可在「管理设备」中配对设备。" : "暂无助理，可先新建一位。";
    if (assistantError) status = assistantError;
    if ($("assistant-count").textContent !== status) $("assistant-count").textContent = status;
    for (const {input,choice} of assistantRows) input.disabled = disabled || !pickingAssistants || !choice.source;
    const delivery = $("assistant-delivery");
    delivery.hidden = !picked.length;
    const scope = picked.some(c => c.remote) ? "本房间仅支持文本。" : "";
    const recipients = new Map();
    for (const {input, choice, label} of assistantRows) {
      if (!input.checked || !choice.source) continue;
      if (!recipients.has(choice.destination)) recipients.set(choice.destination, []);
      recipients.get(choice.destination).push(label);
    }
    const destinations = [...recipients].map(([target, names]) => recipients.size === 1 ? target : `${target}（${names.join("、")}）`);
    const message = picked.length ? `${scope}房间正文、可见历史和角色指令将发送至${destinations.join("、")}。` : "";
    if (delivery.textContent !== message) delivery.textContent = message;
    return picked;
  }

  function updateDirectCreateButton() {
    const name = $("new-room-name");
    const hasRole = state.catalog?.agent_roles?.some(role => role.id === "assistant");
    const missingDevice = remoteSelected() ? !!deviceRead || !deviceHints.has($("direct-device").value) : state.externalOnly;
    $("create-room").disabled = name.disabled || !name.value.trim() || !hasRole || !!missingDevice;
  }

  function renderCreateSelection() {
    const team = selectedTeam();
    $("create-title").textContent = createDirect ? "新建助理" : "新建房间";
    $("create-room-description").hidden = createDirect;
    $("create-room-description").textContent = pickingAssistants ? "邀请助理一起讨论、分工协作。" : "选择适合这次讨论的预设团队。";
    $("close-create").setAttribute("aria-label", createDirect ? "关闭新建助理" : "关闭新建房间");
    const disabled = !state.catalogConnected || !!state.catalog?.write_error || discussionBusy() || !!state.management || state.managementSending;
    const picked = renderAssistantSelection(disabled);
    const template = !createDirect && !pickingAssistants;
    const remote = remoteSelected();
    $("create-direct-description").hidden = !createDirect || remote;
    $("create-execution").hidden = !createDirect || !state.remoteDirect;
    $("direct-options").hidden = $("direct-source").hidden = state.externalOnly;
    $("direct-remote").hidden = $("direct-device-notice").hidden = !remote;
    const device = $("direct-device");
    const selected = remote && deviceHints.get(device.value);
    const summary = remote && !state.externalOnly ? "私有设备 · " + device.selectedOptions[0].textContent : "";
    if ($("direct-summary").textContent !== summary) $("direct-summary").textContent = summary;
    const service = selected?.service ? "（" + selected.service + "）" : "";
    if ($("direct-service").textContent !== service) $("direct-service").textContent = service;
    const canRead = !!selected && readDevices.has(device.value);
    $("direct-reads-option").hidden = !canRead;
    if (!canRead) $("direct-reads").checked = false;
    const canSend = canRead && $("direct-reads").checked && selected.sends;
    $("direct-sends-option").hidden = !canSend;
    if (!canSend) $("direct-sends").checked = false;
    $("direct-sends").disabled = disabled || !!deviceRead;
    $("team").required = template;
    $("create-name-heading").classList.toggle("sr-only", createDirect);
    $("create-name-label").textContent = createDirect ? "助理名称" : "房间名称";
    $("create-name-optional").hidden = createDirect;
    $("new-room-name").required = createDirect;
    $("new-room-name").placeholder = createDirect ? "给助理起个名字" : pickingAssistants ? "讨论" : "默认使用团队名";
    const description = !state.catalogConnected ? "无法读取预设团队，请刷新。" : !hasPresets() ? "暂无可用的预设团队。"
      : presetChanged ? "原预设已变化或不可用，请重新选择。" : team?.description || "";
    if ($("team-description").textContent !== description) $("team-description").textContent = description;
    $("team-members").replaceChildren(...(team?.members || []).map(member => {
      const item = document.createElement("li"); item.textContent = member.name; return item;
    }));
    $("team").disabled = !template || disabled || !hasPresets();
    $("new-room-name").disabled = disabled;
    $("edit-avatar").disabled = $("avatar-picker").disabled = disabled;
    $("direct-manage").disabled = disabled;
    $("direct-backend").disabled = disabled || state.externalOnly;
    $("direct-refresh").setAttribute("aria-busy", String(!!deviceRead));
    $("direct-reads").disabled = $("direct-refresh").disabled = $("direct-device").disabled = disabled || !!deviceRead;
    if (createDirect) updateDirectCreateButton();
    else {
      const valid = pickingAssistants ? picked.length && !assistantRead && !assistantError : hasPresets() && team;
      $("create-room").disabled = disabled || !valid;
    }
    const confirmDelivery = remote || (pickingAssistants && picked.some(c => c.remote));
    $("create-room").textContent = state.managementSending ? "正在创建…" : confirmDelivery ? "确认并创建" : "创建并进入";
  }

  function saveManagement() {
    try {
      if (state.management) storage?.setItem(managementKey, JSON.stringify(state.management));
      else storage?.removeItem(managementKey);
    } catch { /* Retain deduplication IDs in memory. */ }
  }

  function seedCreated(operation, room) {
    conversationUI.drafts.seed(room, operation.operator, operation.opening || "");
    operation.room = room;
    saveManagement();
    if (state.info?.room_instance === room.room_instance) conversationUI.showDraft();
  }

  async function reconcileManagement(catalog, { current = () => true } = {}) {
    // Other tabs may delete a Room too. Clear this tab's saved drafts only after
    // the catalog confirms removal, and invalidate any old private-output read.
    for (const room of state.knownRooms || []) {
      if (!catalog.rooms.some(current => current.room_instance === room.room_instance)) forgetRoom(room);
    }
    state.knownRooms = catalog.rooms;
    if (openFailure && !catalog.rooms.some(room => !room.service && recoveryKey(room) === openFailure.key)) openFailure = null;
    const op = state.management;
    if (!op) return;
    if (op.kind === "delete") {
      const room = catalog.rooms.find(room => room.room_instance === op.payload.room_instance);
      if (room && isDefaultAssistant(room, catalog) && room.status !== "deleting") {
        state.management = null; state.managementError = "默认个人助理不可删除，可暂停或重新开始。"; saveManagement();
      } else if (!room) {
        forgetRoom(op.payload);
        if (deletion && roomKey(deletion.room) === roomKey(op.payload)) closeDeletion();
        state.management = null; state.managementError = ""; saveManagement();
      } else if (!room.busy && room.status === "deleting") {
        state.managementError = "";
      }
    } else if (op.kind === "create") {
      const room = catalog.rooms.find(room => room.create_id === op.payload.create_id);
      if (room?.status === "ready") seedCreated(op, room);
    } else if (op.kind === "open") {
      const query = new URLSearchParams({ service_epoch: catalog.service_epoch, caller_id: op.operator, open_id: op.payload.open_id });
      try {
        const receipt = await request(`/v1/rooms/open?${query}`);
        if (current()) finishOpen(op, receipt);
      } catch (error) {
        if (current() && state.management === op) state.managementError = `打开结果尚未确认，可查询或用原请求重试。${error.message}`;
      }
    }
  }

  function finishOpen(op, receipt) {
    if (state.management !== op || receipt.status === "running") return;
    openFailure = receipt.status === "failed" ? { key: recoveryKey(op.payload), error: receipt.error || "暂时无法打开会话，请重试。" } : null;
    state.managementError = "";
    if (receipt.status === "completed" && receipt.service && op.selectOnComplete !== false && op.selectionVersion === selectionVersion) {
      selectRoom({ ...op.room, ...receipt, service: receipt.service });
    } else if (receipt.status === "failed" && /^directory_/.test(receipt.error || "") && op.selectOnComplete !== false && op.selectionVersion === selectionVersion) {
      // Directory repair uses catalog identity even when no member service can
      // open. Keep the failed Room selected so its Workspace controls target it.
      selectRoom({ ...receipt, service: null });
    }
    state.management = null; saveManagement();
  }

  function forgetRoom(room) {
    if (selectedRoom?.room_instance === room.room_instance) selectRoom(null);
    if (state.info?.room_instance === room.room_instance) runtime.selectView(null, state.operator);
    runtime.forgetRoomView(room);
    conversationUI.drafts.remove(room, state.operator);
    try { storage?.removeItem(workspaceUI.workspaceKey(room, state.operator)); } catch { /* Storage is optional. */ }
    try { storage?.removeItem(JSON.stringify(["teamx.mentions", room.room_instance, state.operator])); } catch { /* Storage is optional. */ }
  }

  function roomListTime(room) {
    return room.last_message_at || room.created_at;
  }

  function roomListPreview(room) {
    const preview = room.last_message_preview;
    if (!preview) return room.last_message_at ? "已有消息" : room.is_direct ? "私信已创建" : "房间已创建";
    const author = preview.author;
    const sender = author?.kind === "system" && author.id === "collaboration" ? ""
      : author?.kind === "human" && author.id === state.catalog.operator ? "你"
      : author?.kind === "agent" ? room.is_direct ? "" : preview.agent_name || agentName(room.members?.find(member => member.id === author.id)) || author.id
      : author?.id || "";
    const source = preview.text || "";
    let text = markdownPreview(source) || source;
    // Catalog previews are plain text; resolve the same operator aliases as the
    // conversation body without changing stored messages or routing identities.
    for (const at of mentionRanges(text, [state.catalog.operator, state.operatorDisplayName]).reverse()) {
      text = text.slice(0, at.start) + "@" + userMenuUI.displayName() + text.slice(at.end);
    }
    text = text.replace(/\s+/g, " ").trim() || "[消息]";
    return sender ? `${sender}：${text}` : text;
  }

  function roomListAvatar(room) {
    const wrapper = document.createElement("span"); wrapper.className = "room-avatar";
    const image = document.createElement("span"); image.className = "room-avatar-image";
    image.setAttribute("aria-hidden", "true");
    renderAvatar(document, image, {kind:"agent", id:room.room_id,
      name:room.name, direct:!!room.is_direct, appearance:room.avatar, defaultAssistant:isDefaultAssistant(room)});
    if (!room.is_direct) {
      image.replaceChildren(...roomAvatarLines(room.name).map(line => {
        const label = document.createElement("span");
        label.textContent = line.join("");
        // Estimate the width in em without measuring every row during catalog updates.
        let width = 0;
        for (const char of line) {
          if (/[mw]/i.test(char)) width += 1;
          else if (/[a-z0-9]/.test(char)) width += 0.6;
          else if (/[A-Z]/.test(char)) width += 0.75;
          else width += 1;
        }
        label.style.fontSize = `${Math.min(11, 28 / width)}px`;
        return label;
      }));
    }
    wrapper.append(image);
    return wrapper;
  }

  function renderRoomList(catalog) {
    const query = searchQuery();
    const visibleRooms = catalog.rooms.filter(room => matchesFilter(room) && matchesSearch(room, query));
    $("rooms-empty").hidden = visibleRooms.length > 0;
    if (!visibleRooms.length) {
      const scope = conversationFilter === "all" ? "会话" : filterLabels[conversationFilter];
      $("rooms-empty").textContent = !catalog.rooms.length
        ? state.externalOnly ? "点击右上角 ＋ 新建助理，在「管理设备」中配对设备。" : "还没有会话。点击右上角 ＋，新建助理或房间。"
        : query ? `没有找到匹配的${scope}` : `暂无${scope}。点击右上角 ＋ 新建，或切换筛选查看其他会话。`;
    }
    const now = Date.now();
    const signature = JSON.stringify({ rooms: catalog.rooms, selected: selectedRoom, timeZone:settingsUI.systemTime.zone, timeError:settingsUI.systemTime.error, day:settingsUI.systemTime.day(now),
      operator:catalog.operator, operatorDisplayName:state.operatorDisplayName, displayName:userMenuUI.displayName(),
      defaultAssistant: catalog.default_assistant, filter:conversationFilter, query, busy: discussionBusy(), management: !!state.management, sending: state.managementSending, connected: state.catalogConnected });
    if ($("room-list").dataset.signature !== signature) {
      $("room-list").dataset.signature = signature;
      const rows = visibleRooms.sort((a,b) => Number(isDefaultAssistant(b)) - Number(isDefaultAssistant(a)) || new Date(roomListTime(b)) - new Date(roomListTime(a))).map(room => {
        const row = document.createElement("div"); row.className = "room-entry"; row.dataset.direct = String(!!room.is_direct);
        const key = roomKey(room); row.dataset.roomKey = key;
        const button = document.createElement("button"); button.type = "button"; button.className = "room-choice";
        button.setAttribute("aria-current", String(room.room_instance === selectedRoom?.room_instance));
        const name = document.createElement("strong"), updated = document.createElement("time");
        name.textContent = room.name;
        const avatar = roomListAvatar(room);
        row.dataset.defaultAssistant = String(isDefaultAssistant(room));
        const statusText = hasDeletion(room) ? (room.busy || state.managementSending ? "正在删除…" : room.status === "deleting" ? "删除未完成" : "删除结果待确认")
          : room.status === "creating" ? `创建待完成${room.error ? ` · ${room.error}` : " · 可重试原创建请求"}` : room.runtime_status === "opening" ? "正在打开…"
          : room.runtime_error || room.runtime_status === "failed" ? "暂时不可用"
          : room.busy ? "会话操作进行中…"
          : room.summary_status === "unavailable" ? "会话摘要暂不可用" : "";
        updated.className = "room-time";
        updated.textContent = settingsUI.systemTime.recent(roomListTime(room), now);
        updated.dateTime = roomListTime(room);
        updated.title = `${room.last_message_at ? "最后消息" : "创建于"}：${settingsUI.formatDate(roomListTime(room), {year:"numeric",month:"long",day:"numeric",hour:"2-digit",minute:"2-digit",second:"2-digit"})}`;
        const detailText = statusText || roomListPreview(room);
        button.append(name, updated);
        const detail = document.createElement("span"); detail.className = "room-detail";
        const preview = document.createElement("span"); preview.className = statusText ? "room-status" : "room-preview"; preview.textContent = detailText;
        button.append(detail, avatar);
        const labels = [`${conversationType(room)}：${room.name}${isDefaultAssistant(room) ? "，默认助理" : ""}`, updated.title, detailText];
        const reading = room.human_read;
        if (reading) {
          if (reading.unread_count > 0) {
            const count = document.createElement("span"); count.className = "room-unread";
            count.textContent = reading.unread_count > 99 ? "99+" : String(reading.unread_count);
            count.setAttribute("aria-label", `${reading.unread_count} 条未读消息`);
            avatar.append(count); labels.push(`${reading.unread_count} 条未读消息`);
          }
          if (!room.is_direct && reading.mention_count > 0) {
            const mention = document.createElement("span"); mention.className = "room-mention"; mention.textContent = "[有人@我]";
            mention.setAttribute("aria-label", `${reading.mention_count} 条未读消息提及你`);
            detail.append(mention); labels.push(`${reading.mention_count} 条未读消息提及你`);
          }
          if (reading.status === "unavailable") {
            const sync = document.createElement("span"); sync.className = "room-read-unavailable"; sync.textContent = "暂未同步";
            sync.title = "阅读状态暂未同步，保留上次计数"; detail.append(sync); labels.push(sync.title);
          }
        }
        detail.append(preview);
        button.setAttribute("aria-label", labels.join("，"));
        button.disabled = !state.catalogConnected || !failedDirect(room) && !hasDeletion(room) && (room.status !== "ready" || !!catalog.busy);
        if (hasDeletion(room)) button.setAttribute("aria-haspopup", "dialog");
        button.addEventListener("click", event => {
          if (suppressedRoomClick === key) { event.preventDefault(); suppressedRoomClick = ""; return; }
          closeRoomActions();
          if (hasDeletion(room)) startDeletion(room);
          else startSelection(room);
        });
        row.append(button);
        if (!canShare(room) && !canDelete(room)) return row;
        const more = document.createElement("button");
        more.type = "button";
        more.className = "room-more";
        more.setAttribute("aria-label", "会话操作「" + room.name + "」");
        more.setAttribute("aria-haspopup", "menu");
        more.setAttribute("aria-controls", actionMenu.id);
        more.setAttribute("aria-expanded", "false");
        more.disabled = !canShare(room) && deleteBlocked(room);
        more.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="4" cy="12" r="1.8"/><circle cx="12" cy="12" r="1.8"/><circle cx="20" cy="12" r="1.8"/></svg>';
        more.addEventListener("click", () => revealedRoom === key ? closeRoomActions() : showRoomActions(key, true));
        bindRoomActions(button, more, key);
        row.append(more);
        return row;
      });
      $("room-list").replaceChildren(...rows);
      if (revealedRoom && !showRoomActions(revealedRoom)) closeRoomActions();
    }
  }

  function renderRooms() {
    document.querySelector(".workspace").classList.toggle("managed", state.managed);
    layoutUI.renderPanels();
    $("open-general-settings").hidden = state.managed;
    $("open-general-settings").disabled = !state.connected;
    $("open-settings").disabled = state.managed ? !state.catalogConnected : !state.connected;
    membersUI.renderRosterControls();
    if (state.managed) $("add-form").hidden = true;
    if (!state.managed || !state.catalog) return;
    const catalog = state.catalog;
    renderDefaultAssistant();
    renderRoomList(catalog);
    $("new-room").disabled = !state.catalogConnected || discussionBusy() || !!state.management || state.managementSending || !!catalog.write_error;
    const operation = state.management;
    const deleting = operation?.kind === "delete";
    let text = state.managementError || catalog.write_error || "";
    const opening = !text && operation?.kind === "open" &&
      catalog.rooms.some(room => roomKey(room) === roomKey(operation.payload) && room.runtime_status === "opening");
    const pending = catalog.busy || state.managementSending || opening;
    if (workspaceUI.workspaceView?.data?.operation?.status === "running") text = `工作目录 · ${workspaceUI.workspaceStages[workspaceUI.workspaceView.data.operation.phase] || "正在应用"}`;
    else if (catalog.busy) text = "共享资源操作进行中…";
    else if (state.managementSending) text = "正在提交会话操作…";
    else if (opening) text = "正在打开会话…";
    else if (operation && !text) text = operation.room && operation.kind === "create"
      ? "会话已创建，点击进入。" : "操作结果尚未确认，请核对列表后重试。";
    // Keep a failed attempt on another conversation accessible without
    // repeating the selected conversation's recovery banner in the sidebar.
    const elsewhere = !operation && !text && openFailure && (!selectedRoom || openFailure.key !== recoveryKey(selectedRoom));
    renderOpenDetails("open", elsewhere ? openFailure.error : "");
    if (elsewhere) text = "暂时无法打开该会话，历史消息已保留。";
    if (deleting) text = "";
    notice("management-notice", text);
    $("management-feedback").hidden = deleting || !text && !operation;
    $("retry-management").hidden = !operation || deleting || !!pending;
    $("retry-management").disabled = !state.catalogConnected;
    $("retry-management").textContent = operation?.kind === "create" && operation.room ? `进入已创建${conversationType(operation.room)}` : operation?.kind === "delete" ? "重试删除" : "重试";
    $("dismiss-management").hidden = !operation || deleting || !!pending;
    renderDeletion();
  }

  async function runManagement() {
    const op = state.management;
    if (!op || state.managementSending || !state.catalogConnected || state.catalog.busy) return;
    if (op.kind === "delete" && state.catalog.rooms.find(room => roomKey(room) === roomKey(op.payload))?.busy) return;
    state.managementSending = true; state.managementError = "";
    renderRooms(); conversationUI.composerState(); membersUI.renderMembers(); renderCreateSelection();
    try {
      const manage = (path, payload) => request(path, { service_epoch: state.catalog.service_epoch,
        caller: { kind: "human", id: op.operator }, ...payload });
      if (op.kind === "create") {
        const room = op.room || await manage("/v1/rooms/create", op.payload);
        if (room.status !== "ready") throw new Error("会话创建尚未完成，请核查后重试。");
        seedCreated(op, room);
        op.kind = "open"; op.selectionVersion ??= selectionVersion; op.payload = { open_id: randomUUID(), room_id: room.room_id, room_instance: room.room_instance };
        saveManagement();
      }
      const result = await manage(op.kind === "delete" ? "/v1/rooms/delete" : "/v1/rooms/open", op.payload);
      if (op.kind === "open") finishOpen(op, result);
      $("create-dialog").close();
    } catch (error) {
      if (state.management === op) {
        state.managementError = op.kind === "delete" ? "" : error.field === "assistants" ? error.message + (error.code === "conflict" ? "请刷新助理列表后重新确认。" : "") : `操作未确认，会话和历史已保留。${error.message}`;
        if (op.kind === "create" && error.field === "assistants" && error.code === "conflict") assistantError = "助理列表需要刷新。";
        if (op.kind === "delete") {
          op.error = error.message; saveManagement();
          if (deletion && roomKey(deletion.room) === roomKey(op.payload)) {
            deletion.error = error.message;
            deletion.rejected = ["request", "identity", "conflict", "capacity"].includes(error.code);
          }
        }
        // A definitive rejection has no execution to recover. Other failures keep
        // the original ID, including a create interrupted after index publication.
        if (["request", "identity", "conflict", "capacity"].includes(error.code)) {
          if (op.kind === "open") {
            openFailure = { key: recoveryKey(op.payload), error: error.message };
            state.managementError = "";
          }
          state.management = null; saveManagement();
        }
      }
      if (op.kind !== "delete") notice("create-error", state.managementError || openFailure?.error || "");
    } finally {
      state.managementSending = false;
      await refresh(); renderRooms(); conversationUI.composerState(); renderCreateSelection();
    }
  }

  function canStartSelection(room) {
    if (state.catalogConnected && failedDirect(room)) return true;
    if (!state.catalogConnected || state.catalog.busy) return false;
    return !!room.service && room.runtime_status === "ready" || !(state.management || state.managementSending || room.busy);
  }

  function startSelection(room, retry = false) {
    if (!canStartSelection(room) || !layoutUI.canLeaveAuxiliary()) return false;
    if (!retry && failedDirect(room)) {
      selectRoom(room); runtime.enterRoom(); void refresh(); return true;
    }
    if (room.service && room.runtime_status === "ready") {
      if (state.management && state.management.kind !== "delete") {
        state.management.selectOnComplete = false; saveManagement();
      }
      selectRoom(room); runtime.enterRoom(); return true;
    }
    if (!room.service && /^directory_/.test(room.runtime_error || "")) {
      selectRoom(room); runtime.enterRoom(); void refresh(); return true;
    }
    selectionVersion++; awaitDefaultSelection = false;
    openFailure = null;
    // An explicit open also counts as this epoch's recovery attempt. A stale
    // catalog must not open it again between the receipt and the next read.
    recoveryAttempts.add(recoveryKey(room));
    state.management = { kind: "open", selectOnComplete: true, selectionVersion, operator: state.operator, payload: {
      open_id: randomUUID(), room_id: room.room_id, room_instance: room.room_instance } };
    saveManagement(); void runManagement();
    return true;
  }

  function openRoomLink(target) {
    if (!state.catalogConnected) return false;
    const room = target && state.catalog?.rooms.find(room => room.room_id === target.room_id && room.room_instance === target.room_instance);
    if (!room || room.status !== "ready" || hasDeletion(room)) {
      notice("room-link-error", "链接中的会话已不存在或暂不可用，请核对消息列表。"); return false;
    }
    // Use the sidebar's selection path: an existing ready service can be selected
    // while another operation is pending, without issuing a Room-open write.
    if (!startSelection(room)) {
      notice("room-link-error", "会话操作正在处理中，请稍后再次打开链接。"); return false;
    }
    notice("room-link-error", ""); return true;
  }

  let handledRoomHash = "";
  function restoreRoomLink() {
    const hash = window.location?.hash || "";
    if (!state.catalogConnected || hash === handledRoomHash) return;
    handledRoomHash = hash;
    const target = parseRoomLink(hash);
    if (target) {
      // Consume the entry route so later manual selections survive refresh.
      if (window.history?.replaceState) {
        window.history.replaceState(null, "", window.location.pathname + (window.location.search || ""));
        handledRoomHash = "";
      }
      openRoomLink(target);
    }
  }

  function closeDeletion() {
    const target = deletion?.room;
    if (deletion?.submitted && state.management?.kind === "delete" && roomKey(deletion.room) === roomKey(state.management.payload)) {
      state.management.background = true; saveManagement();
    }
    deletion = null;
    $("delete-dialog").close();
    const row = target && state.catalog?.rooms.some(room => roomKey(room) === roomKey(target))
      ? Array.from($("room-list").children).find(row => row.dataset.roomKey === roomKey(target)) : null;
    (row?.children[0] || $("room-nav")).focus({preventScroll:true});
  }

  function deletionConfirmation(room) {
    const action = room.collaboration ? "将先结束协作、结清责任，再永久删除" : "将永久删除";
    const context = room.is_direct ? "助理上下文" : "各成员的当前及历史上下文";
    const message = `${action}全部聊天记录、${context}和专属工作区文件。`;
    const hint = room.collaboration ? "远端任务和外部目录不会被删除。系统仅保留必要的删除记录。"
      : room.is_direct ? "其他房间中的成员设置和聊天记录不受影响。"
      : "其他房间和你指定的已有目录不受影响。";
    return { message, hint };
  }

  function renderDeletion() {
    const op = state.management;
    if (!deletion && op?.kind === "delete" && !op.background && op.operator === state.operator) {
      const room = state.catalog.rooms.find(room => roomKey(room) === roomKey(op.payload));
      if (room) startDeletion(room);
    }
    if (!deletion) return;
    const room = state.catalog.rooms.find(room => roomKey(room) === roomKey(deletion.room));
    if (deletion.submitted && !room && state.catalogConnected) { closeDeletion(); return; }
    const pending = deletion.submitted && (state.managementSending || room?.busy);
    const confirm = !deletion.submitted;
    const stale = deletion.operator !== state.operator || !room || confirm && deletion.epoch !== state.catalog.service_epoch;
    const error = deletion.error || room?.error || "";
    const failed = deletion.rejected || room?.status === "deleting" && !!room.error || !!room?.deletion;
    const ending = !!room?.collaboration && room.status === "ready" && !room?.deletion?.end_done;
    const confirmation = confirm && !stale ? deletionConfirmation(room) : null;
    $("delete-dialog").dataset.phase = confirm ? "confirm" : pending ? "running" : failed ? "failed" : "unknown";
    const type = confirm && deletion.room.collaboration ? "协作房间" : conversationType(deletion.room);
    $("delete-title").textContent = `${pending && ending ? "正在结束协作" : pending ? "正在删除" : "删除"}${type}「${deletion.room.name}」${confirm ? "？" : ""}`;
    $("delete-message").textContent = stale ? "会话或服务状态已变化，请关闭弹窗后重新选择会话。"
      : confirmation ? confirmation.message
      : pending && ending ? "正在结束协作、结清执行并释放责任，完成后继续删除数据…"
      : pending ? (room?.deletion_phase === "removing" ? "正在删除房间数据…" : "正在停止 Agent、等待会话结束并删除数据…")
      : room?.deletion?.end_done ? "协作已结束，删除尚未受理。核对问题后可重试删除。"
      : room?.deletion ? "协作结束尚未完成，需要处理后重试原操作。历史仍保留。"
      : failed ? "删除未完成，修复问题后可重试。" : "删除结果尚未确认，请核对会话状态后重试。";
    notice("delete-warning", confirmation ? "此操作无法撤销。" : "");
    notice("delete-hint", confirmation ? confirmation.hint : pending && !stale ? "转到后台后仍会继续删除，可从会话列表查看进度。" : "");
    $("delete-details").hidden = !error || confirm || !!pending;
    $("delete-error-detail").textContent = error;
    if (!error || confirm || pending) $("delete-details").open = false;
    $("delete-dismiss").textContent = confirm ? "取消" : pending ? "转到后台" : "稍后处理";
    $("delete-submit").hidden = !!pending;
    $("delete-submit").disabled = stale || !state.catalogConnected || !!state.catalog.busy || !!state.catalog.write_error ||
      !!state.management && (state.management.kind !== "delete" || roomKey(state.management.payload) !== roomKey(deletion.room));
    $("delete-submit").textContent = confirm ? "永久删除" : failed ? "重试删除" : "核对并重试";
  }

  function startDeletion(room) {
    if ($("delete-dialog").open) return;
    room = state.catalog?.rooms.find(current => roomKey(current) === roomKey(room));
    if (!room) return;
    if (isDefaultAssistant(room) && room.status !== "deleting") return;
    const op = deletionOperation(room);
    if (!state.catalogConnected || !hasDeletion(room) && (state.management || room.busy || state.catalog.busy || state.catalog.write_error)) return;
    deletion = { room, operator:state.operator, epoch:state.catalog.service_epoch, submitted:room.status === "deleting" || !!room.deletion || !!op, error:op?.error || "" };
    if (op) { op.background = false; saveManagement(); }
    renderDeletion(); $("delete-dialog").showModal(); $("delete-dismiss").focus();
  }

  function submitDeletion() {
    if (!deletion || $("delete-submit").disabled || $("delete-submit").hidden) return;
    const current = state.catalog?.rooms.find(room => roomKey(room) === roomKey(deletion.room));
    if (!current || deletion.operator !== state.operator || !deletion.submitted && deletion.epoch !== state.catalog.service_epoch ||
      !state.catalogConnected || current.busy || state.managementSending || state.catalog.busy || state.catalog.write_error ||
      isDefaultAssistant(current) && current.status !== "deleting") return;
    if (state.management && (state.management.kind !== "delete" || roomKey(state.management.payload) !== roomKey(current))) return;
    state.management = { kind:"delete", operator:state.operator, payload:{room_id:current.room_id, room_instance:current.room_instance} };
    deletion.submitted = true; deletion.error = ""; deletion.rejected = false;
    saveManagement(); void runManagement();
    $("delete-dismiss").focus();
  }

  function renderDefaultAssistant() {
    const record = state.catalog?.default_assistant, pending = record?.status === "pending", deleted = record?.status === "deleted";
    const text = pending ? record.error_code === "configuration_required"
      ? `个人助理初始化受阻：${record.error}。请运行 ${record.next_step || "teamx start init"} 完成配置并重启服务，再核对原初始化操作。`
      : record.error ? `个人助理初始化失败：${record.error}` : "个人助理正在初始化…"
      : deleted ? "默认助理此前已删除。恢复会创建新的独立会话，原消息、规则和订阅不会恢复。"
      : record?.status === "deleting" ? "默认助理的历史删除操作尚未完成，请在列表重试结清后再恢复。" : "";
    notice("default-assistant-notice", [text, pending || deleted ? defaultAssistantError : ""].filter(Boolean).join(" "));
    $("retry-default-assistant").hidden = !pending && !deleted;
    $("retry-default-assistant").disabled = defaultAssistantRetrying || !state.catalogConnected || !!state.catalog?.busy || !!state.catalog?.write_error;
    $("retry-default-assistant").textContent = deleted
      ? defaultAssistantRetrying ? "正在恢复助理…" : "恢复默认助理（新建会话）"
      : defaultAssistantRetrying ? "正在核对初始化…" : "核对并重试助理初始化";
  }

  let renameTarget = null, renameSending = false;

  function closeRename(focus = true) {
    renameTarget = null; $("rename-form").hidden = true; $("room-name-row").hidden = false;
    if (focus) $("rename-room").focus();
  }

  function showAvatarPicker(open) {
    $("avatar-picker").hidden = !open;
    $("edit-avatar").setAttribute("aria-expanded", String(open));
    if (open) $("avatar-icons").querySelector("input:checked").focus();
    else if ($("create-dialog").open) $("edit-avatar").focus();
  }

  function openCreate(direct) {
    if ($("new-room").disabled) return;
    $("direct-backend").value = state.externalOnly ? "codex" : "dsh";
    $("create-execution").open = direct && state.externalOnly;
    createDirect = direct; $("create-menu").hidden = true; $("new-room").setAttribute("aria-expanded", "false");
    notice("create-error", ""); $("new-room-name").value = "";
    $("edit-avatar").hidden = !direct;
    showAvatarPicker(false);
    if (direct) createAvatar = prepareAvatarPicker(document, $, state.catalog.rooms.filter(room => room.is_direct && !isDefaultAssistant(room)));
    pickingAssistants = !direct;
    $("team").value = "";
    presetChanged = false;
    if (direct) assistantRead = null;
    renderCreateSelection();
    if (!$("create-dialog").open) $("create-dialog").showModal();
    if (direct || !compactViewport(window)) $("new-room-name").focus();
    else $("assistant-count").focus();
    if (remoteSelected()) void loadDirectDevices();
    if (pickingAssistants) void loadAssistants();
  }

  function initializeSelection(catalog) {
    if (!selectionLoaded && !selectedEntry(catalog)) {
      const initial = catalog.rooms.find(room => room.status === "ready" && isDefaultAssistant(room, catalog)) || catalog.rooms.find(room => room.status === "ready");
      if (initial) selectRoom(initial);
      else if (selectedRoom) selectRoom(null);
    }
    if (!selectionLoaded) {
      awaitDefaultSelection = !selectedRoom && catalog.default_assistant?.status === "pending";
      if (compactViewport(window)) layoutUI.showMobileRooms();
    }
    selectionLoaded = true;
    if (awaitDefaultSelection && !selectedRoom && !state.management && !$("create-dialog").open && !layoutUI.mobileProfileOpen && catalog.default_assistant?.status === "completed") {
      const assistant = catalog.rooms.find(room => room.status === "ready" && isDefaultAssistant(room, catalog));
      if (assistant) {
        const homeOpen = compactViewport(window) && layoutUI.roomsPanelOpen();
        selectRoom(assistant);
        if (homeOpen) layoutUI.showMobileRooms();
      }
    }
  }

  function restoreManagement() {
    try {
      const saved = JSON.parse(storage?.getItem(managementKey));
      if (saved?.payload && saved.operator &&
        ((saved.kind === "create" && saved.payload.create_id) || (saved.kind === "open" && saved.payload.open_id) ||
          (saved.kind === "delete" && saved.payload.room_id && saved.payload.room_instance))) {
        state.management = saved;
        // Reconcile the original receipt after reload; never repeat the POST.
        if (saved.selectOnComplete !== false) saved.selectionVersion = selectionVersion;
      }
    } catch { /* Server polling remains authoritative; never replay on reload. */ }
  }

  function mount() {
    window.addEventListener("hashchange", restoreRoomLink);
    closeRoomActions();
    for (const action of [shareAction, deleteAction]) action.addEventListener("click", () => {
      const room = actionRoom(revealedRoom), row = actionRow(revealedRoom);
      closeRoomActions();
      if (!room || !row) return;
      if (action === shareAction && canShare(room)) sharingUI.open(room, row.children[0]);
      if (action === deleteAction && canDelete(room) && !deleteBlocked(room)) startDeletion(room);
    });
    actionMenu.addEventListener("keydown", event => {
      if (!["ArrowUp","ArrowDown","Home","End"].includes(event.key)) return;
      event.preventDefault();
      const items = [shareAction, deleteAction].filter(item => !item.hidden && !item.disabled);
      const index = items.indexOf(document.activeElement);
      const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1 :
        (index + (event.key === "ArrowUp" ? -1 : 1) + items.length) % items.length;
      items[next]?.focus();
    });
    $("delete-submit").addEventListener("click", submitDeletion);
    const dismissal = addDialogClose({document, dialog:$("delete-dialog"), header:$("delete-header"), onClose:closeDeletion});
    $("delete-dismiss").addEventListener("click", dismissal.close);
    $("delete-dialog").addEventListener("close", () => {
      if (!$("delete-dialog").open && deletion) closeDeletion();
    });
    document.addEventListener("pointerdown", event => {
      cancelRoomPress(); suppressedRoomClick = "";
      if (!actionMenu.contains(event.target) && event.target.closest?.(".room-entry")?.dataset.roomKey !== revealedRoom) closeRoomActions();
    }, true);
    document.addEventListener("pointermove", event => {
      if (!roomPress || roomPress.pointerId !== event.pointerId) return;
      if (Math.hypot(event.clientX - roomPress.x, event.clientY - roomPress.y) > 10) {
        suppressedRoomClick = roomPress.key; closeRoomActions();
      }
    }, {passive:true});
    for (const type of ["pointerup", "pointercancel"]) document.addEventListener(type, event => {
      if (roomPress?.pointerId === event.pointerId) cancelRoomPress();
    });
    document.addEventListener("keydown", event => {
      if (event.key !== "Escape" || !revealedRoom) return;
      const row = Array.from($("room-list").children).find(row => row.dataset.roomKey === revealedRoom);
      event.preventDefault(); event.stopPropagation?.(); closeRoomActions(); row?.children[0].focus();
    });
    document.addEventListener("focusin", event => {
      if (actionMenu.contains(event.target)) return;
      const key = event.target.closest?.(".room-entry")?.dataset.roomKey;
      if (revealedRoom && key !== revealedRoom || roomPress && key !== roomPress.key) closeRoomActions();
    });
    document.addEventListener("visibilitychange", () => { if (document.hidden) closeRoomActions(); });
    for (const type of ["blur", "pagehide", "resize", "popstate"]) window.addEventListener(type, closeRoomActions);
    $("room-nav").addEventListener("scroll", closeRoomActions, {passive:true});
    for (const type of ["scrollend", "pointerdown", "wheel", "keydown"]) {
      $("room-nav").addEventListener(type, () => { pendingUnreadTop = null; }, {passive:true});
    }

    try { selectedRoom = JSON.parse(storage?.getItem(selectionKey)); } catch { /* Tab storage is optional. */ }

    $("retry-default-assistant").addEventListener("click", async () => {
      if ($("retry-default-assistant").disabled) return;
      const epoch = state.catalog.service_epoch, record = state.catalog.default_assistant, restoring = record?.status === "deleted";
      if (restoring && !selectedEntry()) awaitDefaultSelection = true;
      defaultAssistantRetrying = true; defaultAssistantError = ""; renderDefaultAssistant();
      try {
        await request(`/v1/rooms/default-assistant/${restoring ? "restore" : "retry"}`, {service_epoch:epoch, caller:{kind:"human",id:state.operator},
          ...(restoring ? {room_id:record.room_id, room_instance:record.room_instance} : {})});
      } catch (error) {
        if (state.catalog?.service_epoch === epoch) defaultAssistantError = `${restoring ? "恢复" : "重试"}未确认，请核对默认助理状态。${error.message}`;
      } finally { defaultAssistantRetrying = false; await refresh(); renderDefaultAssistant(); }
    });

    $("rename-room").addEventListener("click", () => {
      if ($("rename-room").disabled) return;
      const room = state.catalog.rooms.find(room => room.room_instance === state.info?.room_instance);
      renameTarget = { room_id: room.room_id, room_instance: room.room_instance, expected_name: room.name,
        service_epoch: state.catalog.service_epoch, caller: { kind: "human", id: state.operator } };
      $("rename-room-name").value = room.name; notice("rename-error", "");
      $("room-name-row").hidden = true; $("rename-form").hidden = false;
      conversationUI.composerState(); $("rename-room-name").focus();
    });

    $("cancel-rename").addEventListener("click", () => closeRename());

    $("rename-form").addEventListener("keydown", event => {
      if (event.key === "Escape" && !event.isComposing) { event.preventDefault(); closeRename(); }
    });

    $("rename-form").addEventListener("submit", async (event) => {
      event.preventDefault();
      if (!renameTarget || $("save-room-name").disabled) return;
      const name = $("rename-room-name").value.trim();
      if (!name) { notice("rename-error", `请输入${conversationType()}名称。`); return; }
      if (new TextEncoder().encode(name).length > 256) { notice("rename-error", `${conversationType()}名称请控制在 256 字节内。`); return; }
      const target = renameTarget, version = runtime.viewVersion;
      renameSending = true; notice("rename-error", ""); conversationUI.composerState();
      try {
        await request("/v1/rooms/rename", { ...target, name });
        if (currentView(version) && renameTarget === target) closeRename();
      } catch (error) {
        if (currentView(version) && renameTarget === target) notice("rename-error", error.code === "conflict"
          ? "名称已在其他页面修改，请取消后重新编辑。"
          : "保存未确认，请取消并核对会话名称后再修改。");
      } finally {
        renameSending = false; await refresh(); conversationUI.composerState();
        if (currentView(version) && !renameTarget) $("rename-room").focus();
      }
    });

    const closeCreateMenu = () => {
      $("create-menu").hidden = true;
      $("new-room").setAttribute("aria-expanded", "false");
    };
    closeFilterMenu();
    const search = $("room-search");
    const searchButton = $("open-room-search");
    searchButton.dataset.tooltip = `搜索会话 (${/Mac/.test(window.navigator?.platform) ? "⌘K" : "Ctrl K"})`;
    const openSearch = () => {
      if (!layoutUI.roomsPanelOpen()) $("toggle-rooms").click();
      searchOpen = true;
      renderRoomSearch(false);
      search.focus();
      if (search.value) search.select();
    };
    const applySearch = () => {
      pendingUnreadTop = null;
      $("room-nav").scrollTop = 0;
      if (state.catalog) renderRoomList(state.catalog);
    };
    const closeSearch = () => {
      const mobile = compactViewport(window);
      searchOpen = false;
      if (search.value) {
        search.value = "";
        applySearch();
      } else if (mobile) search.blur();
      renderRoomSearch(mobile);
      if (!mobile) searchButton.focus();
    };
    searchButton.addEventListener("click", openSearch);
    $("close-room-search").addEventListener("click", closeSearch);
    search.addEventListener("input", applySearch);
    $("room-search-panel").addEventListener("keydown", event => {
      if (event.key !== "Escape" || event.isComposing) return;
      event.preventDefault(); event.stopPropagation();
      closeSearch();
    });
    document.addEventListener("keydown", event => {
      if (event.defaultPrevented || event.isComposing || event.altKey || event.shiftKey || !(event.metaKey || event.ctrlKey) || event.key?.toLowerCase() !== "k") return;
      if (!state.managed || compactViewport(window) || document.querySelector("dialog[open]")) return;
      event.preventDefault();
      openSearch();
    });
    const filterOptions = Object.keys(filterLabels).map(filter => $("conversation-filter-" + filter));
    const showFilterMenu = (last = false) => {
      closeCreateMenu();
      const menu = $("conversation-filter-menu");
      menu.hidden = false;
      const anchor = $("conversation-filter").getBoundingClientRect(), bounds = menu.getBoundingClientRect(), inset = 12;
      menu.style.setProperty("--filter-menu-left", `${Math.max(inset, Math.min(anchor.left, window.innerWidth - bounds.width - inset))}px`);
      menu.style.setProperty("--filter-menu-top", `${Math.max(inset, Math.min(anchor.bottom + 6, window.innerHeight - bounds.height - inset))}px`);
      $("conversation-filter").setAttribute("aria-expanded", "true");
      (last ? filterOptions.at(-1) : $("conversation-filter-" + conversationFilter)).focus();
      runtime.navigationChanged();
    };
    $("conversation-filter").addEventListener("click", () => {
      if ($("conversation-filter-menu").hidden) showFilterMenu();
      else closeFilterMenu();
    });
    $("conversation-filter").addEventListener("keydown", event => {
      if (!["ArrowDown", "ArrowUp"].includes(event.key)) return;
      event.preventDefault(); showFilterMenu(event.key === "ArrowUp");
    });
    for (const filter of Object.keys(filterLabels)) {
      $("conversation-filter-" + filter).addEventListener("click", () => setConversationFilter(filter));
    }
    $("conversation-filter-menu").addEventListener("keydown", event => {
      if (["Escape", "Tab"].includes(event.key)) {
        if (event.key === "Escape") { event.preventDefault(); event.stopPropagation?.(); }
        closeFilterMenu(); $("conversation-filter").focus();
      }
      if (["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) {
        event.preventDefault();
        const current = filterOptions.indexOf(document.activeElement);
        const index = event.key === "Home" ? 0 : event.key === "End" ? filterOptions.length - 1
          : (current + (event.key === "ArrowDown" ? 1 : -1) + filterOptions.length) % filterOptions.length;
        filterOptions[index].focus();
      }
    });
    for (const eventType of ["pointerdown", "focusin"]) document.addEventListener(eventType, event => {
      if (!$("conversation-filter-menu").hidden && !event.target.closest?.("#conversation-filter-menu, #conversation-filter")) closeFilterMenu();
    });
    window.addEventListener("resize", closeFilterMenu);
    window.addEventListener("scroll", closeFilterMenu);
    $("room-nav").addEventListener("scroll", closeFilterMenu);
    const showCreateMenu = (last = false) => {
      if ($("new-room").disabled) return;
      closeFilterMenu();
      const menu = $("create-menu");
      $("new-team-room-hint").textContent = hasPresets() ? "邀请助理，或使用预设团队" : "邀请助理一起讨论";
      menu.hidden = false;
      // The menu lives outside the scrolling rail so it can open over the workspace.
      const anchor = $("new-room").getBoundingClientRect();
      const bounds = menu.getBoundingClientRect(), inset = 12, gap = 8;
      const beside = anchor.right + gap + bounds.width <= window.innerWidth - inset;
      const left = beside ? anchor.right + gap : anchor.right - bounds.width;
      const top = beside ? anchor.top : anchor.bottom + 6;
      menu.style.setProperty("--create-menu-left", `${Math.max(inset, Math.min(left, window.innerWidth - bounds.width - inset))}px`);
      menu.style.setProperty("--create-menu-top", `${Math.max(inset, Math.min(top, window.innerHeight - bounds.height - inset))}px`);
      $("new-room").setAttribute("aria-expanded", "true");
      $(last ? "new-team-room" : "new-direct").focus();
    };
    window.addEventListener("resize", closeCreateMenu);
    window.addEventListener("scroll", closeCreateMenu);
    $("room-nav").addEventListener("scroll", closeCreateMenu);
    $("new-room").addEventListener("click", () => {
      if ($("new-room").disabled) return;
      if ($("create-menu").hidden) showCreateMenu();
      else closeCreateMenu();
    });
    $("new-room").addEventListener("keydown", event => {
      if (!["ArrowDown", "ArrowUp"].includes(event.key)) return;
      event.preventDefault(); showCreateMenu(event.key === "ArrowUp");
    });

    $("new-direct").addEventListener("click", () => openCreate(true));

    $("new-team-room").addEventListener("click", () => openCreate(false));

    $("create-menu").addEventListener("keydown", event => {
      if (event.key === "Escape") { event.preventDefault(); closeCreateMenu(); $("new-room").focus(); }
      if (event.key === "Tab") { closeCreateMenu(); $("new-room").focus(); }
      if (["ArrowDown", "ArrowUp"].includes(event.key)) { event.preventDefault(); $(document.activeElement === $("new-direct") ? "new-team-room" : "new-direct").focus(); }
      if (["Home", "End"].includes(event.key)) { event.preventDefault(); $(event.key === "Home" ? "new-direct" : "new-team-room").focus(); }
    });

    document.addEventListener("pointerdown", event => {
      if (!$("create-menu").hidden && !event.target.closest?.("#create-menu, #new-room")) closeCreateMenu();
    });
    document.addEventListener("focusin", event => {
      if (!$("create-menu").hidden && !event.target.closest?.("#create-menu, #new-room")) closeCreateMenu();
    });

    $("edit-avatar").addEventListener("click", () => showAvatarPicker($("avatar-picker").hidden));
    $("collapse-avatar-picker").addEventListener("click", () => showAvatarPicker(false));
    $("create-dialog").addEventListener("cancel", event => {
      if (!createDirect && !pickingAssistants) {
        event.preventDefault();
        return returnToAssistants();
      }
      if ($("avatar-picker").hidden) return;
      event.preventDefault();
      showAvatarPicker(false);
    });
    $("close-create").addEventListener("click", () => $("create-dialog").close());

    dismissOnBackdrop($("create-dialog"), () => $("create-dialog").close());

    $("create-dialog").addEventListener("close", () => {
      deviceRead = assistantRead = null;
      clearAssistantRows();
      membersUI.syncDirectDetail();
      $("new-room").focus();
    });
    $("direct-backend").addEventListener("change", () => {
      deviceRead = null;
      if (!remoteSelected()) return renderCreateSelection();
      setSelectOptions("direct-device", [new Option("正在读取设备…", "")], "");
      notice("direct-device-hint", "");
      void loadDirectDevices();
    });
    $("direct-refresh").addEventListener("click", loadDirectDevices);
    $("direct-reads").addEventListener("change", renderCreateSelection);
    $("direct-device").addEventListener("change", () => {
      $("direct-reads").checked = false;
      notice("direct-device-hint", deviceHints.get($("direct-device").value)?.hint || "");
      renderCreateSelection();
    });
    $("direct-manage").addEventListener("click", () => settingsUI.openSettings("workers", $("direct-manage")));
    $("settings-dialog").addEventListener("close", () => {
      if ($("create-dialog").open && remoteSelected()) void loadDirectDevices();
    });

    $("create-first-assistant").addEventListener("click", () => openCreate(true));
    $("choose-team").addEventListener("click", () => {
      if (!hasPresets()) return;
      pickingAssistants = false;
      notice("create-error", "");
      renderCreateSelection();
      $("team").focus();
    });
    $("choose-assistants").addEventListener("click", returnToAssistants);
    $("team-refresh").addEventListener("click", async () => {
      await runtime.observe("catalog");
      renderCreateSelection();
    });
    $("assistant-refresh").addEventListener("click", loadAssistants);
    $("assistant-search").addEventListener("input", filterAssistants);
    $("assistant-search").addEventListener("keydown", event => {
      if (event.key === "Enter" && !event.isComposing) event.preventDefault();
    });
    $("team").addEventListener("change", () => { presetChanged = false; renderCreateSelection(); });
    $("new-room-name").addEventListener("input", () => {
      if (createDirect) updateDirectCreateButton();
    });

    $("create-form").addEventListener("submit", (event) => {
      event.preventDefault();
      const team = selectedTeam();
      const name = $("new-room-name").value.trim();
      if ($("create-room").disabled || (createDirect ? !name : !pickingAssistants && !team)) return;
      if (new TextEncoder().encode(name).length > 256) { notice("create-error", `${$("create-name-label").textContent}请控制在 256 字节内。`); return; }
      if (!layoutUI.canLeaveAuxiliary()) return;
      const payload = {create_id:randomUUID(), name};
      let opening = "";
      if (createDirect) {
        payload.is_direct = true;
        payload.avatar = {...createAvatar};
        payload.agent_role_id = "assistant";
        if (remoteSelected()) {
          const key = $("direct-device").value;
          const {device, choice} = deviceHints.get(key);
          payload.member_device = device;
          if (choice) payload.member_choice = choice;
          if ($("direct-reads").checked && readDevices.has(key)) payload.member_reads = true;
          if (payload.member_reads && $("direct-sends").checked && deviceHints.get(key)?.sends) payload.member_sends = true;
        }
      } else if (pickingAssistants) {
        payload.assistants = pickedAssistants().map(choice => choice.source);
      } else {
        payload.team_id = team.id;
        opening = team.opening_message;
      }
      state.management = {kind:"create", selectOnComplete:true, selectionVersion, operator:state.operator, opening, payload};
      saveManagement(); void runManagement();
    });

    $("retry-management").addEventListener("click", () => { void runManagement(); });
    $("retry-room-open").addEventListener("click", retrySelectedRoom);

    $("dismiss-management").addEventListener("click", () => {
      if (state.catalog?.busy || state.managementSending) return;
      state.management = null; saveManagement(); state.managementError = ""; void refresh();
    });
  }

  return {
    mount,
    acceptCatalog,
    initializeSelection,
    recoverSelection,
    failedDirect, conversationAvailability, renderOpenDetails,
    restoreManagement,
    renderRooms,
    renderConversationFilter,
    scrollToNextUnread,
    isDirect, remoteConversation,
    avatarOptions, sourceDirect, syncMemberSources, assistantChoices, returnToAssistants,
    get viewingPresets() { return !createDirect && !pickingAssistants; },
    closeFilterMenu,
    selectedEntry,
    managementBusy,
    conversationType,
    roomName,
    closeRename,
    get renameSending() { return renameSending; },
    get renameTarget() { return renameTarget; },
    reconcileManagement,
    selectRoom,
    canStartSelection,
    startSelection,
    openRoomLink,
    restoreRoomLink,
    restoreConversation,
    get selectedRoom() { return selectedRoom; },
    renderTeams,
    renderCreateSelection,
  };
}
