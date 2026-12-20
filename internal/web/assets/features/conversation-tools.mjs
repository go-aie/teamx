import { compactViewport } from "../client.mjs";
import { createTaskSets } from "./task-sets.mjs";
import { createListIcon, createFolderIcon, createSettingsIcon, createCollaborationIcon } from "../icons.mjs";

// One registry drives desktop shortcuts and the complete conversation menu.
export function createConversationTools({ env, runtime, roomsUI, layoutUI, filesUI, calendarUI, environmentUI, collaborationUI, membersUI }) {
  const { document, window } = env, { $, state } = runtime;
  const sets = createTaskSets({env,runtime,roomsUI});
  const tools = [
    {key:"collaboration", label:"协作", shortcut:"collaboration-open", action:"conversation-open-collaboration", open:()=>collaborationUI.open(), active:()=>collaborationUI.relatedCount?collaborationUI.relatedOpen:collaborationUI.isOpen},
    {key:"files", label:"文件", shortcut:"conversation-files", action:"conversation-open-files", open:opener=>filesUI.open(opener), active:()=>filesUI.isOpen},
    {key:"calendar", label:"日历", shortcut:"conversation-calendar", action:"conversation-open-calendar", open:()=>calendarUI.open(), active:()=>calendarUI.visible()},
    {key:"tasks", label:"任务集", shortcut:"conversation-tasks", action:"conversation-open-tasks", open:()=>sets.open(), active:()=>sets.active},
    {key:"environment", label:"电脑", shortcut:"conversation-environment", action:"conversation-open-environment", open:opener=>environmentUI.open(opener), active:()=>environmentUI.isOpen},
    {key:"settings", label:"设置", shortcut:"conversation-details", action:"conversation-open-details", open:()=>layoutUI.toggleDetails(), active:()=>layoutUI.membersPanelOpen()},
  ];
  const preferences = new Map();
  let key = "", pinned = {}, storage;
  try { storage = env.localStorage; } catch { /* Preferences also work in memory. */ }

  const available = tool => (tool.key !== "calendar" || roomsUI.isDirect()) &&
    (tool.key !== "tasks" || state.managed && !roomsUI.selectedEntry()?.collaboration) &&
    (tool.key !== "environment" || !state.deploymentManaged) &&
    (tool.key !== "collaboration" || state.managed && (collaborationUI.relatedCount || !!roomsUI.selectedEntry()?.collaboration && !roomsUI.isDirect()));
  const visibleTools = () => tools.filter(available);
  function load() {
    const next = JSON.stringify(["teamx.conversation-tools", state.installationID || "", state.operator]);
    if (next === key) return;
    key = next;
    let saved = preferences.get(key);
    try { saved ??= JSON.parse(storage?.getItem(key) || "null"); } catch { /* Ignore malformed preferences. */ }
    pinned = Object.fromEntries(tools.map(tool => [tool.key, typeof saved?.[tool.key] === "boolean" ? saved[tool.key] : tool.key !== "tasks"]));
    preferences.set(key, pinned);
  }
  function close(focus = false) {
    $("conversation-menu").hidden = true; $("room-menu-label").setAttribute("aria-expanded", "false");
    if (focus) $("room-menu-label").focus({preventScroll:true});
    runtime.navigationChanged();
  }
  function render() {
    sets.syncIdentity();
    load();
    const mobile = compactViewport(window);
    for (const tool of tools) {
      if (tool.key === "collaboration") {
        const count = collaborationUI.relatedCount;
        const pending = count ? 0 : collaborationUI.attentionCount;
        tool.label = count>1 ? `协作（${count}）` : pending ? `协作 · ${pending} 项待处理` : "协作";
        $(tool.shortcut).dataset.pending = pending ? String(pending) : "";
        for (const id of [tool.shortcut, tool.action]) {
          if(count===1) $(id).removeAttribute("aria-controls");
          else $(id).setAttribute("aria-controls", count ? "collaboration-links" : "collaboration-page");
        }
      }
      const enabled = available(tool), shortcut = $(tool.shortcut), action = $(tool.action), pin = $(`conversation-pin-${tool.key}`);
      shortcut.hidden = mobile || !enabled || !pinned[tool.key]; shortcut.disabled = !state.info || tool.key === "collaboration" && !state.catalogConnected;
      shortcut.setAttribute("aria-expanded", String(tool.active()));
      shortcut.setAttribute("aria-label", tool.label); shortcut.title = tool.key==="collaboration" && collaborationUI.relatedCount ? "协作" : tool.label;
      $(`conversation-tool-${tool.key}`).hidden = !enabled;
      action.disabled = shortcut.disabled; action.setAttribute("aria-expanded", String(tool.active()));
      action.setAttribute("aria-label", tool.label); action.title = tool.label;
      if(tool.key === "collaboration") action.querySelector("span").textContent = tool.label;
      pin.hidden = mobile; pin.setAttribute("aria-checked", String(pinned[tool.key]));
      const pinName = tool.key === "collaboration" ? "协作" : tool.label;
      if(tool.key==="collaboration" && collaborationUI.relatedCount===1){
        shortcut.removeAttribute("aria-expanded");action.removeAttribute("aria-expanded");
      }
      const label = `${pinned[tool.key] ? "取消固定" : "固定"}${pinName}`;
      pin.setAttribute("aria-label", label); pin.title = label;
    }
  }
  function openMenu(last = false) {
    collaborationUI.closeRelated();
    render(); $("conversation-menu").hidden = false; $("room-menu-label").setAttribute("aria-expanded", "true");
    const items = visibleTools(); $(items[last ? items.length - 1 : 0].action).focus({preventScroll:true});
    runtime.navigationChanged();
  }
  function activate(tool, opener, toggle = false) {
    if (!available(tool)) return;
    membersUI.clearActivitySourceReturn();
    close();
    if (tool.key === "collaboration" && collaborationUI.relatedCount) {
      if (tool.active()) collaborationUI.closeRelated(true);
      else collaborationUI.openRelated();
    }
    else if (tool.key === "collaboration" && tool.active()) { collaborationUI.close(false); (opener === $(tool.action) ? $("room-menu-label") : opener).focus({preventScroll:true}); }
    else if (toggle && tool.key === "files" && tool.active()) { filesUI.close({focus:false}); opener.focus({preventScroll:true}); }
    else if (toggle && tool.key === "calendar" && tool.active()) calendarUI.backToChat();
    else if (toggle && tool.key === "environment" && tool.active()) environmentUI.close();
    else void tool.open(opener);
    render();
  }
  function mount() {
    // Use the registry order for both surfaces and their keyboard navigation.
    for (const tool of tools) {
      $("conversation-actions").insertBefore($(tool.shortcut), $("room-menu-label"));
      $("conversation-menu").append($(`conversation-tool-${tool.key}`));
    }
    for (const [kind, createIcon] of [["tasks", createListIcon], ["files", createFolderIcon], ["settings", createSettingsIcon], ["collaboration", createCollaborationIcon]]) {
      const tool = tools.find(tool => tool.key === kind);
      for (const id of [tool.shortcut, tool.action]) $(id).insertBefore(createIcon(document), $(id).firstChild);
    }
    for (const tool of tools) {
      $(tool.shortcut).addEventListener("click", () => activate(tool, $(tool.shortcut), true));
      $(tool.action).addEventListener("click", () => activate(tool, $(tool.action)));
      $(`conversation-pin-${tool.key}`).addEventListener("click", () => {
        load(); pinned = {...pinned, [tool.key]:!pinned[tool.key]}; preferences.set(key, pinned);
        try { storage?.setItem(key, JSON.stringify(pinned)); } catch { /* Keep this page's preference. */ }
        render();
      });
    }
    $("room-menu-label").addEventListener("click", () => $("conversation-menu").hidden ? openMenu() : close(true));
    $("room-menu-label").addEventListener("keydown", event => {
      if (!["ArrowDown", "ArrowUp"].includes(event.key)) return;
      event.preventDefault(); openMenu(event.key === "ArrowUp");
    });
    $("conversation-menu").addEventListener("keydown", event => {
      const items = visibleTools(), active = document.activeElement;
      const index = items.findIndex(tool => active === $(tool.action) || active === $(`conversation-pin-${tool.key}`));
      const next = {ArrowDown:(index+1)%items.length, ArrowUp:(index+items.length-1)%items.length, Home:0, End:items.length-1}[event.key];
      if (next !== undefined) { event.preventDefault(); $(items[next].action).focus(); }
      if (index >= 0 && ["ArrowLeft", "ArrowRight"].includes(event.key)) {
        event.preventDefault();
        $(event.key === "ArrowRight" && !compactViewport(window) ? `conversation-pin-${items[index].key}` : items[index].action).focus();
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
  return { mount, render, close, taskSets:sets };
}
