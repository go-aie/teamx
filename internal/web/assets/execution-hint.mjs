import { agentName, compactAgentName } from "./agent-names.mjs";
import { renderAvatar } from "./avatars.mjs";
import { createNavigationIcon,createStateIcon,updateStateIcon } from "./icons.mjs";
import { captureReturnView } from "./view-return.mjs";

// A compact overview of runtime activity. Execution control stays with members.
export function createExecutionHint({env, runtime, stopRequests, onOpen, onStop, avatarOptions = () => ({})}) {
  const {document, window, ResizeObserver} = env;
  const {state, $, currentView} = runtime;
  const hint = $("execution-hint"), inline = $("execution-text"), phase = $("execution-phase");
  const stack = $("execution-avatars"), toggle = $("execution-toggle"), panel = $("execution-popover"), list = $("execution-list");
  const phaseIcon = createStateIcon(document);
  const groups = new Map(), inlineRows = new Map();
  const empty = document.createElement("p"); empty.className = "execution-empty"; empty.textContent = "当前没有活动"; list.append(empty);
  let model = [], version, opened = false, stackSignature = "";
  const titles = {attention:"需要核对", paused:"已暂停", running:"处理中", waiting:"等待执行", recovering:"恢复中"};
  const markFor = group => group === "attention" ? "alert" : group === "paused" ? "pause" : "wait";
  function description({group, reason}, compact = false) {
    if (group === "paused") return compact ? "已暂停，待启用" : "已暂停，启用后处理新消息";
    if (group === "recovering") return "正在恢复，将自动重试";
    if (group === "attention") {
      if (!reason || reason.length > 14) return "需要核对，查看详情";
      return compact ? reason : reason + "，查看详情";
    }
    return titles[group];
  }

  function close(focus = false) {
    opened = false; panel.hidePopover?.(); panel.hidden = true;
    toggle.setAttribute("aria-expanded", "false");
    if (focus) (toggle.hidden ? inlineRows.values().next().value?.button || $("message-input") : toggle).focus({preventScroll:true});
  }

  function position() {
    if (!opened) return;
    const anchor = hint.getBoundingClientRect(), width = Math.min(340, window.innerWidth - 24);
    panel.style.setProperty("width", `${width}px`);
    panel.style.setProperty("left", `${Math.max(12, Math.min(anchor.left, window.innerWidth - width - 12))}px`);
    const above = Math.max(0, anchor.top - 20), below = Math.max(0, window.innerHeight - anchor.bottom - 20);
    const upward = above >= Math.min(280, below);
    panel.style.setProperty("max-height", `${Math.min(420, upward ? above : below)}px`);
    const height = panel.getBoundingClientRect().height;
    panel.style.setProperty("top", `${upward ? Math.max(12, anchor.top - height - 8) : anchor.bottom + 8}px`);
  }

  function open(focus = true) {
    if (!state.connected || !state.info) return;
    opened = true; hint.hidden = false; panel.hidden = false; panel.showPopover?.();
    toggle.setAttribute("aria-expanded", "true");
    layout(); position();
    if (focus) $("execution-close").focus({preventScroll:true});
  }

  function inspect(row, fromList) {
    if (!currentView(row.version) || !state.members.some(m => m.agent_id === row.member.agent_id && m.membership_id === row.member.membership_id)) return;
    let returnTo = null;
    if (fromList) {
      const view = captureReturnView(env, runtime, {opener:row.button, scroll:["execution-list"]});
      const scrollTop = list.scrollTop;
      returnTo = {label:"返回 Agent 活动", current:() => currentView(row.version) && view.current(), restore:() => {
        open(false); list.scrollTop = scrollTop; view.restore($("execution-close"));
      }};
      close();
    }
    onOpen(row.member, fromList ? toggle : row.button, returnTo, row.tab);
  }

  function makeRow(member, fromList) {
    const row = {member, fromList, version:runtime.viewVersion};
    row.root = document.createElement("div"); row.root.className = "execution-row";
    row.button = document.createElement("button"); row.button.type = "button";
    row.button.className = fromList ? "execution-person" : "execution-member";
    row.name = document.createElement("span"); row.name.className = "execution-name";
    row.status = document.createElement("span"); row.status.className = "execution-person-state";
    row.avatar = document.createElement("span"); row.avatar.setAttribute("aria-hidden", "true");
    row.button.append(row.avatar);
    row.icon = createStateIcon(document);
    if (fromList) row.button.append(row.icon);
    row.button.append(row.name, row.status, createNavigationIcon(document));
    row.button.dataset.activityMember = member.membership_id;
    row.button.addEventListener("click", () => inspect(row, fromList));
    row.stop = document.createElement("button"); row.stop.type = "button"; row.stop.className = "execution-stop";
    row.stop.dataset.stopMember = member.membership_id;
    const square = document.createElement("span"); square.setAttribute("aria-hidden", "true"); row.stop.append(square);
    row.stop.addEventListener("click", () => { if (currentView(row.version)) return onStop(row.member); });
    row.feedback = document.createElement("span"); row.feedback.className = "execution-feedback";
    row.root.append(row.button, row.stop, row.feedback);
    return row;
  }

  function updateRow(row, item) {
    const {member, group} = item, request = stopRequests.get(member.membership_id);
    row.member = member;
    row.tab = group === "attention" || group === "paused" ? "profile" : "activity";
    const name = compactAgentName(member, state.members), full = agentName(member);
    renderAvatar(document, row.avatar, {kind:"agent", id:member.agent_id, name:full, roomID:state.info?.room_id, ...avatarOptions()});
    const stopping = member.execution?.stopping || ["requesting", "settling"].includes(request?.phase);
    const moving = group === "running" && !member.execution?.paused && request?.phase !== "error";
    updateStateIcon(row.icon, {mark:moving ? "run" : markFor(group), moving});
    row.name.textContent = name;
    row.status.textContent = stopping ? "正在停止…" : row.fromList ? item.reason || "" : "";
    row.status.hidden = !row.status.textContent;
    const destination = row.tab === "profile" ? "档案" : "活动";
    row.button.title = `查看 ${full} 的${destination}` + (item.reason ? `，${item.reason}` : "");
    row.button.setAttribute("aria-label", `查看 ${name} 的${destination}，${stopping ? "正在停止" : item.reason || description(item)}`);
    row.stop.setAttribute("aria-label", `停止 ${name}`); row.stop.dataset.tooltip = `停止 ${full} 当前回合`;
    row.stop.hidden = !member.execution?.active || !member.execution.execution_id;
    row.stop.disabled = !!stopping;
    row.feedback.textContent = request?.phase === "error" ? "停止未确认" : "";
    row.feedback.hidden = !row.feedback.textContent;
    row.feedback.title = request?.error || member.execution?.error || "";
    row.root.classList.toggle("execution-row-attention", group === "attention" || request?.phase === "error");
  }

  function renderStack(count) {
    const signature = JSON.stringify([runtime.viewVersion,count,avatarOptions(),model.map(({member}) =>
      [member.agent_id,member.membership_id,agentName(member),compactAgentName(member,state.members)])]);
    if (signature === stackSignature) return;
    stackSignature = signature;
    const avatars = model.slice(0,count).map(({member}) => {
      const avatar = document.createElement("span");
      renderAvatar(document, avatar, {kind:"agent", id:member.agent_id, name:agentName(member), roomID:state.info?.room_id, ...avatarOptions()});
      avatar.title = compactAgentName(member,state.members);
      avatar.dataset.avatarMember = member.membership_id;
      return avatar;
    });
    if (model.length > avatars.length) {
      const overflow = document.createElement("span"); overflow.className = "execution-avatar-overflow";
      overflow.textContent = `+${model.length - avatars.length}`;
      overflow.title = model.slice(count).map(({member}) => compactAgentName(member,state.members)).join("、");
      avatars.push(overflow);
    }
    stack.replaceChildren(...avatars);
  }

  // Update in place so polling preserves focus, scroll and pending stop controls.
  function reconcile(items, rows, parent, fromList) {
    const keep = new Set();
    items.forEach((item, index) => {
      const m = item.member, key = JSON.stringify([runtime.viewVersion,m.agent_id,m.membership_id,m.execution?.execution_id]);
      keep.add(key);
      let row = rows.get(key);
      if (!row) { row = makeRow(m, fromList); rows.set(key, row); }
      updateRow(row, item);
      if (parent.children[index] !== row.root) parent.insertBefore(row.root, parent.children[index] || null);
    });
    for (const [key,row] of rows) if (!keep.has(key)) { row.root.remove(); rows.delete(key); }
  }

  function layout() {
    const primary = model.filter(item => item.group === model[0]?.group);
    const group = primary[0]?.group;
    const width = hint.clientWidth || hint.getBoundingClientRect().width;
    const baseline = model.length === 1 ? description(primary[0], width < 300) : titles[group] || "当前没有活动";
    phase.textContent = baseline;
    phase.insertBefore(phaseIcon, phase.firstChild);
    hint.insertBefore(phase, inline);
    inline.hidden = false;
    toggle.hidden = false;
    stack.hidden = true;
    const counts = [...groups].filter(([,g]) => g.count).map(([key,g]) => `${g.count} ${titles[key]}`);
    // Natural widths, including long custom names, decide when to aggregate.
    const needed = (phase.scrollWidth || 80) + (inline.scrollWidth || primary.length * 160) + (opened ? (toggle.scrollWidth || 24) + 8 : 0) + 16;
    // Keep a single alert directly actionable even on a phone. Truncate the name first.
    const summary = model.length > 1 || group !== "attention" && group !== "paused" && width > 0 && needed > width;
    inline.hidden = summary;
    toggle.hidden = !(summary || opened);
    stack.hidden = !summary;
    const hasError = model.some(({member}) => stopRequests.get(member.membership_id)?.phase === "error");
    let main = model.length > 1 ? `${primary.length} 个${baseline}` : baseline;
    if (hasError) main = width < 420 ? "停止未确认" : `${main} · 停止未确认`;
    phase.textContent = main;
    if (summary) toggle.insertBefore(phase, stack.nextSibling);
    else {
      const single = inlineRows.values().next().value;
      if (single) {
        phase.textContent = hasError ? main : single.status.textContent || main;
        single.status.hidden = true;
        single.button.insertBefore(phase, single.status);
      }
    }
    const moving = primary.some(({member,group}) => group === "running" && !member.execution?.paused && stopRequests.get(member.membership_id)?.phase !== "error");
    updateStateIcon(phaseIcon, {mark:moving ? "run" : hasError ? "alert" : markFor(group), moving});
    phase.insertBefore(phaseIcon, phase.firstChild);
    // Grow gradually with the actual chat width, leaving space around the entry.
    const limit = Math.min(6,Math.max(3,3 + Math.floor((width - 360) / 60)));
    let visible = Math.min(model.length,limit);
    renderStack(visible);
    // Status and arrow take priority, including longer warning text and +N.
    while (summary && visible > 1 && toggle.getBoundingClientRect().width > width) renderStack(--visible);
    toggle.setAttribute("aria-label", `${opened ? "收起" : "查看"} Agent 活动，共 ${model.length} 个${counts.length ? "，" + counts.join("，") : ""}${hasError ? "，停止未确认" : ""}`);
    toggle.title = toggle.getAttribute("aria-label");
    hint.title = counts.join(" · ");
    position();
  }

  function render(next) {
    if (version !== runtime.viewVersion || !state.connected) { close(); version = runtime.viewVersion; }
    model = [];
    empty.hidden = !!next.length;
    const focused = panel.contains(document.activeElement) ? document.activeElement : null;
    for (const [key,title] of Object.entries(titles)) {
      let group = groups.get(key);
      if (!group) {
        const root = document.createElement("section"), heading = document.createElement("h3"), body = document.createElement("div");
        root.append(heading,body); list.append(root); group = {root,heading,body,rows:new Map(),count:0}; groups.set(key,group);
      }
      const items = next.filter(item => item.group === key);
      model.push(...items);
      group.count = items.length; group.root.hidden = !items.length;
      group.heading.textContent = `${title} · ${items.length}`;
      reconcile(items, group.rows, group.body, true);
    }
    const primary = model.filter(item => item.group === model[0]?.group);
    reconcile(primary, inlineRows, inline, false);
    if (focused && !panel.contains(focused)) $("execution-close").focus({preventScroll:true});
    else if (focused?.disabled) focused.parentElement?.children[0]?.focus({preventScroll:true});
    hint.hidden = !model.length && !opened;
    hint.dataset.phase = model[0]?.group || "stopped";
    layout();
  }

  function mount() {
    toggle.addEventListener("click", () => {
      if (opened) { close(true); render(model); }
      else open();
    });
    $("execution-close").addEventListener("click", () => { close(true); render(model); });
    const escape = event => {
      if (opened && event.key === "Escape") { event.preventDefault(); event.stopPropagation(); close(true); render(model); }
    };
    panel.addEventListener("keydown", escape);
    document.addEventListener("keydown", escape, true);
    document.addEventListener("pointerdown", event => {
      if (opened && !panel.contains(event.target) && !toggle.contains(event.target)) { close(); render(model); }
    });
    document.addEventListener("focusin", event => {
      if (opened && !panel.contains(event.target) && !toggle.contains(event.target)) { close(); render(model); }
    });
    window.addEventListener("resize", layout);
    document.addEventListener("scroll", event => { if (!panel.contains(event.target)) position(); }, true);
    if (typeof ResizeObserver !== "undefined") new ResizeObserver(layout).observe(hint);
  }

  return {mount, render, reset:() => { close(); render([]); }};
}
