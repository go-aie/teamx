import { compactViewport } from "../client.mjs";
import { createTaskSets } from "./task-sets.mjs";
import { createListIcon, createFolderIcon, createSettingsIcon } from "../icons.mjs";

// One registry drives desktop shortcuts and the complete conversation menu.
export function createConversationTools({ env, runtime, sharingUI, roomsUI, layoutUI, filesUI, calendarUI, environmentUI, collaborationUI, membersUI }) {
  const { document, window } = env, { $, state } = runtime;
  const sets = createTaskSets({env,runtime,roomsUI,layoutUI,focusTasks});
  const tools = [
    {key:"tasks", label:"任务", shortcut:"conversation-tasks", action:"conversation-open-tasks",
      open:()=>inCollaboration()?collaborationUI.open():sets.open(), active:()=>inCollaboration()?collaborationUI.isOpen:sets.active},
    {key:"files", label:"文件", shortcut:"conversation-files", action:"conversation-open-files", open:opener=>filesUI.open(opener), active:()=>filesUI.isOpen},
    {key:"calendar", label:"日历", shortcut:"conversation-calendar", action:"conversation-open-calendar", open:()=>calendarUI.open(), active:()=>calendarUI.visible()},
    {key:"environment", label:"电脑", shortcut:"conversation-environment", action:"conversation-open-environment", open:opener=>environmentUI.open(opener), active:()=>environmentUI.isOpen},
    {key:"share", action:"conversation-open-share", open:opener=>sharingUI.open(roomsUI.selectedEntry(), opener)},
    {key:"settings", label:"设置", shortcut:"conversation-details", action:"conversation-open-details", open:()=>layoutUI.toggleDetails(), active:()=>layoutUI.membersPanelOpen()},
  ];
  const preferences = new Map();
  let key = "", pinned = {}, storage;
  try { storage = env.localStorage; } catch { /* Preferences also work in memory. */ }

  const inCollaboration = () => !!roomsUI.selectedEntry()?.collaboration;
  // Only store explicit choices. The task default follows the selected conversation.
  const isPinned = kind => pinned[kind] ?? (kind === "files" || kind === "settings" || kind === "tasks" && inCollaboration());
  const available = tool => tool.key === "share" ? sharingUI.available() : (!roomsUI.remoteConversation?.() || tool.key === "settings") && (tool.key !== "calendar" || roomsUI.isDirect()) &&
    (tool.key !== "tasks" || state.managed && (!inCollaboration() || !roomsUI.isDirect())) &&
    (tool.key !== "environment" || !state.deploymentManaged);
  const enabledTools = () => tools.filter(tool => available(tool) && !$(tool.action).disabled);
  function load() {
    const next = JSON.stringify(["teamx.conversation-tools", state.installationID || "", state.operator]);
    if (next === key) return;
    key = next;
    let saved = preferences.get(key);
    try { saved ??= JSON.parse(storage?.getItem(key) || "null"); } catch { /* Ignore malformed preferences. */ }
    pinned = Object.fromEntries(tools.filter(tool => typeof saved?.[tool.key] === "boolean").map(tool => [tool.key, saved[tool.key]]));
    // Legacy records stored both keys. Dropping collaboration makes unpinning durable.
    if (saved && Object.hasOwn(saved, "collaboration")) {
      pinned.tasks = saved.tasks !== false || saved.collaboration !== false;
      save();
    } else preferences.set(key, pinned);
  }
  function save() {
    preferences.set(key, pinned);
    try { storage?.setItem(key, JSON.stringify(pinned)); } catch { /* Keep this page's preference. */ }
  }
  let taskOpener;
  function focusTasks() {
    (taskOpener && !taskOpener.hidden ? taskOpener : $("room-menu-label")).focus({preventScroll:true});
  }
  function close(focus = false) {
    $("conversation-menu").hidden = true; $("room-menu-label").setAttribute("aria-expanded", "false");
    if (focus) $("room-menu-label").focus({preventScroll:true});
    runtime.navigationChanged();
  }
  function render() {
    sets.syncIdentity();
    sharingUI.render();
    load();
    const mobile = compactViewport(window);
    const collaboration = inCollaboration();
    for (const tool of tools) {
      if (!tool.shortcut) {
        $(`conversation-tool-${tool.key}`).hidden = !available(tool);
        continue;
      }
      if (tool.key === "tasks") {
        const pending = collaboration && collaborationUI.attentionCount;
        tool.label = pending ? `任务 · ${pending} 项待处理` : "任务";
        $(tool.shortcut).dataset.pending = pending ? String(pending) : "";
        for (const id of [tool.shortcut, tool.action]) {
          $(id).setAttribute("aria-controls", collaboration ? "collaboration-page" : "task-sets");
        }
      }
      const enabled = available(tool), shortcut = $(tool.shortcut), action = $(tool.action), pin = $(`conversation-pin-${tool.key}`);
      const fixed = isPinned(tool.key);
      shortcut.hidden = mobile || !enabled || !fixed;
      shortcut.disabled = !state.info || tool.key === "tasks" && collaboration && !state.catalogConnected;
      shortcut.setAttribute("aria-expanded", String(tool.active()));
      shortcut.setAttribute("aria-label", tool.label);
      $(`conversation-tool-${tool.key}`).hidden = !enabled;
      action.disabled = shortcut.disabled; action.setAttribute("aria-expanded", String(tool.active()));
      action.setAttribute("aria-label", tool.label); action.title = tool.label;
      if(tool.key === "tasks") action.querySelector("span").textContent = tool.label;
      pin.hidden = mobile; pin.setAttribute("aria-checked", String(fixed));
      const pinName = tool.key === "tasks" ? "任务" : tool.label;
      const label = `${fixed ? "取消固定" : "固定"}${pinName}`;
      pin.setAttribute("aria-label", label);
    }
  }
  function openMenu(last = false) {
    render(); $("conversation-menu").hidden = false; $("room-menu-label").setAttribute("aria-expanded", "true");
    const items = enabledTools();
    if (items.length) $(items[last ? items.length - 1 : 0].action).focus({preventScroll:true});
    runtime.navigationChanged();
  }
  function activate(tool, opener, toggle = false) {
    if (!available(tool) || $(tool.action).disabled) return;
    if (tool.key !== "tasks" && !sets.canLeave()) return;
    membersUI.clearActivitySourceReturn();
    close();
    if (opener === $(tool.action)) opener = $("room-menu-label");
    if (tool.key === "tasks") {
      taskOpener = opener;
      if (tool.active()) inCollaboration() ? collaborationUI.close() : sets.close();
      else void tool.open();
    }
    else if (toggle && tool.key === "files" && tool.active()) { filesUI.close({focus:false}); opener.focus({preventScroll:true}); }
    else if (toggle && tool.key === "calendar" && tool.active()) calendarUI.backToChat();
    else if (toggle && tool.key === "environment" && tool.active()) environmentUI.close();
    else void tool.open(opener);
    render();
  }
  function mount() {
    // Use the registry order for both surfaces and their keyboard navigation.
    for (const tool of tools) {
      if (tool.shortcut) $("conversation-actions").insertBefore($(tool.shortcut), $("room-menu-label"));
      $("conversation-menu").append($(`conversation-tool-${tool.key}`));
    }
    for (const [kind, createIcon] of [["tasks", createListIcon], ["files", createFolderIcon], ["settings", createSettingsIcon]]) {
      const tool = tools.find(tool => tool.key === kind);
      for (const id of [tool.shortcut, tool.action]) $(id).insertBefore(createIcon(document), $(id).firstChild);
    }
    for (const tool of tools) {
      $(tool.action).addEventListener("click", () => activate(tool, $(tool.action)));
      if (!tool.shortcut) continue;
      $(tool.shortcut).addEventListener("click", () => activate(tool, $(tool.shortcut), true));
      $(`conversation-pin-${tool.key}`).addEventListener("click", () => {
        load(); pinned = {...pinned, [tool.key]:!isPinned(tool.key)}; save();
        render();
      });
    }
    $("room-menu-label").addEventListener("click", () => $("conversation-menu").hidden ? openMenu() : close(true));
    $("room-menu-label").addEventListener("keydown", event => {
      if (!["ArrowDown", "ArrowUp"].includes(event.key)) return;
      event.preventDefault(); openMenu(event.key === "ArrowUp");
    });
    $("conversation-menu").addEventListener("keydown", event => {
      const items = enabledTools(), active = document.activeElement;
      const index = items.findIndex(tool => active === $(tool.action) || active === $(`conversation-pin-${tool.key}`));
      const next = {ArrowDown:(index+1)%items.length, ArrowUp:(index+items.length-1)%items.length, Home:0, End:items.length-1}[event.key];
      if (items.length && next !== undefined) { event.preventDefault(); $(items[next].action).focus(); }
      if (index >= 0 && ["ArrowLeft", "ArrowRight"].includes(event.key)) {
        event.preventDefault();
        $(event.key === "ArrowRight" && items[index].shortcut && !compactViewport(window) ? `conversation-pin-${items[index].key}` : items[index].action).focus();
      }
      if (["Escape", "Tab"].includes(event.key)) { event.preventDefault(); event.stopPropagation(); close(true); }
    });
    document.addEventListener("pointerdown", event => {
      if (!$("conversation-menu").hidden && !$("conversation-menu").contains(event.target) && !$("room-menu-label").contains(event.target)) close();
    });
    document.addEventListener("keydown", event => {
      if (event.key !== "Escape" || event.defaultPrevented || $("conversation-menu").hidden) return;
      event.preventDefault(); close(true);
    });
    window.addEventListener("resize", () => { close(); render(); });
    window.addEventListener("storage", event => {
      if (event.key !== key && event.key !== null) return;
      preferences.delete(key); key = ""; render();
    });
    render();
  }
  return { mount, render, close, focusTasks, taskSets:sets };
}
