import { renderAvatar } from "../avatars.mjs";

// Only the supplied actions create interactive controls. Both the owner and
// the independent reader render display values, never a shared Room state.
export function messageRow(document, { name, avatar, at, formatDate, renderBody, openAuthor, reply, follow, interactions }) {
  const row = document.createElement("article");
  row.className = "message";
  const authorTag = openAuthor ? '<button class="author" type="button"></button>' : '<span class="author"></span>';
  const replyTag = reply ? '<button class="reply-button" type="button" aria-label="引用此消息" data-tooltip><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m9 5-6 6 6 6M3 11h11a6 6 0 0 1 6 6v2"/></svg><span>引用</span></button>' : "";
  // Only static markup goes here. Names and reference labels are plain text.
  row.innerHTML = `<div class="avatar"></div><div class="message-main">
    <div class="message-meta">${authorTag}<time></time>${replyTag}</div>
    <div class="message-content">${follow ? '<button class="message-reference text-button" type="button"></button>' : ''}<div class="message-text"></div>${interactions ? '<div class="message-interactions"></div>' : ''}</div>
  </div>`;
  const icon = row.querySelector(".avatar"), author = row.querySelector(".author");
  renderAvatar(document, icon, avatar);
  author.textContent = name;
  if (openAuthor) {
    for (const control of [author, icon]) {
      control.setAttribute("aria-label", `查看 ${name} 的详情`);
      control.setAttribute("aria-controls", "activity-dialog");
      control.addEventListener("click", () => openAuthor(control));
    }
    icon.setAttribute("role", "button");
    icon.setAttribute("tabindex", "0");
    icon.addEventListener("keydown", event => {
      if (event.key === "Enter" || event.key === " ") { event.preventDefault(); openAuthor(icon); }
    });
  }
  const time = row.querySelector("time");
  time.dateTime = at;
  time.textContent = formatDate(at, {hour:"2-digit",minute:"2-digit"});
  time.title = formatDate(at);
  if (reply) row.querySelector(".reply-button").addEventListener("click", reply);
  if (follow) row.querySelector(".message-reference").addEventListener("click", follow);
  renderBody(row.querySelector(".message-text"));
  return row;
}

export function addCodeCopy(body) {
  const doc = body.ownerDocument;
  for (const pre of body.querySelectorAll("pre")) {
    const copy = doc.createElement("button");
    copy.type = "button";
    copy.className = "text-button button-compact";
    copy.textContent = "复制代码";
    copy.addEventListener("click", async () => {
      try {
        await body.ownerDocument.defaultView.navigator.clipboard.writeText(pre.textContent);
        copy.textContent = "已复制";
      } catch {
        copy.textContent = "请手动复制";
      }
    });
    pre.before(copy);
  }
}

export function dayDivider(document, days, day, at, formatDate, error) {
  let divider = days.get(day);
  if (!divider) {
    divider = document.createElement("div");
    divider.className = "day-divider";
    days.set(day, divider);
  }
  divider.textContent = error ? formatDate(at)
    : `${formatDate(at, {month:"long",day:"numeric"})} ${formatDate(at, {weekday:"short"})}`;
  return divider;
}

export function referenceLabel(number, name, text) {
  return `↳ #${number} ${name}：${text}`;
}

export function revealRow(target, requestAnimationFrame) {
  target.scrollIntoView({block:"center"});
  target.tabIndex = -1;
  target.focus({preventScroll:true});
  target.classList.remove("flash");
  requestAnimationFrame(() => target.classList.add("flash"));
}

// Measure immediately before insertion so scrolling during a read is respected.
export function retainScroll(timeline, anchor) {
  const offset = anchor?.getBoundingClientRect().top;
  const height = timeline.scrollHeight, scroll = timeline.scrollTop;
  return () => {
    if (anchor) timeline.scrollTop += anchor.getBoundingClientRect().top - offset;
    else timeline.scrollTop = scroll + timeline.scrollHeight - height;
  };
}
