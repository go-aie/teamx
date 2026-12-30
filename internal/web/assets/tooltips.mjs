// Icon controls reuse their accessible names. Use data-tooltip for shorter text
// or a shortcut, and leave native titles on content such as paths and dates.
const actions = ":is(.icon-button,.add-button,.back-button,[data-tooltip]):not([title])";
const tip = document.createElement("div");
tip.className = "action-tooltip";
tip.setAttribute("popover", "manual");
tip.setAttribute("aria-hidden", "true");

let active, timer;
const labels = new MutationObserver(render);
const size = new ResizeObserver(render);

function dismiss() {
  if (!active) return;
  clearTimeout(timer);
  labels.disconnect();
  size.disconnect();
  tip.remove();
  active = null;
}

function render() {
  if (!active) return;
  const text = active.dataset.tooltip || active.getAttribute("aria-label");
  const rect = active.getBoundingClientRect();
  if (!text || !rect.width || !rect.height || !active.matches(actions)) return dismiss();
  if (tip.textContent !== text) tip.textContent = text;
  if (!tip.isConnected) {
    (active.closest("dialog") || document.body).append(tip);
    tip.showPopover?.();
    labels.observe(active, {attributeFilter:["aria-label", "data-tooltip", "title"]});
    size.observe(active);
  }
  const gap = 8, {width, height} = tip.getBoundingClientRect();
  const maxX = document.documentElement.clientWidth - width - gap;
  const maxY = document.documentElement.clientHeight - height - gap;
  let x = rect.left + (rect.width - width) / 2;
  let y = rect.bottom + gap <= maxY ? rect.bottom + gap : rect.top - height - gap;
  // Keep the search and new conversation buttons below the header clear.
  if (active.closest(".rooms-collapsed .room-rail") || active.id === "toggle-rooms") {
    x = rect.left >= width + 2 * gap ? rect.left - width - gap : rect.right + gap;
    y = rect.top + (rect.height - height) / 2;
  }
  tip.style.left = Math.max(gap, Math.min(x, maxX)) + "px";
  tip.style.top = Math.max(gap, Math.min(y, maxY)) + "px";
}

function enter(event) {
  if (event.pointerType === "touch") return;
  const action = event.target.closest(actions);
  if (!action || action === active) return;
  if (event.type === "focusin" && !action.matches(":focus-visible")) return;
  dismiss();
  active = action;
  timer = setTimeout(render, 300);
}

function leave(event) {
  if (active?.contains(event.target) && !active.contains(event.relatedTarget)) dismiss();
}

document.addEventListener("pointerover", enter);
document.addEventListener("pointerout", leave);
document.addEventListener("focusin", enter);
document.addEventListener("focusout", leave);
document.addEventListener("keydown", event => { if (event.key === "Escape") dismiss(); }, true);
document.addEventListener("scroll", event => { if (active && event.target.contains(active)) dismiss(); }, true);
document.addEventListener("pointerdown", dismiss, true);
document.addEventListener("click", dismiss, true);
window.addEventListener("resize", dismiss);
window.addEventListener("blur", dismiss);
