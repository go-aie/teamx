import { mountSharedTasks } from "./conversation-share-tasks.mjs";
import { dayDivider, messageRow, referenceLabel, retainScroll, revealRow } from "./message-row.mjs";
import { renderMessageBody } from "../markdown.mjs";
import { createDateFormatter } from "../time.mjs";

function renderText(body, message) {
  const doc = body.ownerDocument;
  const text = message.text;
  renderMessageBody(body, text, "", {shareOrigin:doc.location.origin});
  for (const kind of message.attachments || []) {
    const note = doc.createElement("p");
    note.className = "quiet";
    note.textContent = kind === "image" ? "图片未分享" : "文件未分享";
    body.append(note);
  }
  // Capture the visible wording before code controls add their own labels.
  const excerpt = body.textContent.replace(/\s+/g, " ").trim().slice(0, 160);
  for (const pre of body.querySelectorAll("pre")) {
    const copy = doc.createElement("button");
    copy.type = "button";
    copy.className = "text-button button-compact";
    copy.textContent = "复制代码";
    copy.addEventListener("click", async () => {
      try {
        await doc.defaultView.navigator.clipboard.writeText(pre.textContent);
        copy.textContent = "已复制";
      } catch {
        copy.textContent = "请手动复制";
      }
    });
    pre.before(copy);
  }
  if (text.length > 1200 || text.split("\n").length > 24) {
    const details = doc.createElement("details"), summary = doc.createElement("summary");
    const summaryText = doc.createElement("span"), label = doc.createElement("span");
    summaryText.textContent = excerpt;
    label.textContent = "展开全文";
    summary.append(summaryText, label);
    details.className = "reader-long";
    details.addEventListener("toggle", () => { label.textContent = details.open ? "收起全文" : "展开全文"; });
    body.before(details);
    details.append(summary, body);
  }
  return excerpt;
}

// The host supplies read(query, signal) and owns authentication, revalidation
// and navigation. Call load() for a new snapshot, clear() before rechecking
// access, and fail(status) on denial. Only a nonempty preview can be confirmed.
export function mountConversationReader(root, {read, preview = false, enterSpace, login, changed = () => {}, onError, onTaskOpen, navigationChanged}) {
  const document = root.ownerDocument;
  const formatDate = createDateFormatter();
  const reader = document.createElement("section");
  reader.className = "conversation-reader";
  reader.innerHTML = `
    <header class="reader-header">
      <div class="reader-title"><h2></h2><span></span></div>
      <div class="reader-range quiet"></div>
      <p class="reader-warning quiet" hidden>持有链接的本站登录用户都能查看，链接可以转发。包含本次讨论中已保留的全部可分享消息。请核对分享内容中的敏感信息，已复制或截图的内容无法收回。</p>
    </header>
    <div class="empty" role="status" hidden><h2></h2><button class="secondary-button" type="button">重试</button></div>
    <div class="timeline-wrap" hidden>
      <div class="timeline" tabindex="0" aria-label="消息记录">
        <div class="history-control"><button type="button" class="secondary-button button-compact history-load">加载更早消息</button></div>
        <div class="reader-messages"></div>
        <div class="history-control"><button type="button" class="secondary-button button-compact">加载较新消息</button></div>
      </div>
      <div class="timeline-jumps">
        <button type="button" class="timeline-jump" hidden>返回原处</button>
        <button type="button" class="timeline-jump reader-new" hidden>有新消息</button>
      </div>
    </div>`;
  root.replaceChildren(reader);
  const find = selector => reader.querySelector(selector);
  const title = find("h2"), range = find(".reader-range"), warning = find(".reader-warning");
  const empty = find(".empty"), retry = find(".empty button"), wrap = find(".timeline-wrap");
  const timeline = find(".timeline"), messages = find(".reader-messages"), back = find(".timeline-jump");
  const jump = find(".reader-new");
  const [older, newer] = timeline.querySelectorAll(".history-control button");
  let snapshot, view, bookmark, pending, destroyed = false;
  find(".reader-title span").textContent = preview ? "预览分享内容" : "只读";
  let enter;
  if (!preview && enterSpace) {
    enter = document.createElement("button");
    enter.type = "button";
    enter.className = "text-button button-compact";
    enter.textContent = "进入我的空间";
    enter.addEventListener("click", enterSpace);
    find(".reader-title").append(enter);
  }

  function status(text, canRetry = false, signIn = false) {
    wrap.hidden = true;
    empty.hidden = false;
    find(".empty h2").textContent = text;
    retry.hidden = !canRetry;
    retry.textContent = signIn ? "登录后查看" : "重试";
    retry.onclick = signIn ? login : load;
  }

  function setPending(controller) {
    pending = controller;
    older.disabled = newer.disabled = !!controller;
    timeline.setAttribute("aria-busy", String(!!controller));
  }

  function cancel() {
    pending?.abort();
    setPending(null);
  }

  function clear() {
    cancel();
    snapshot?.tasks?.destroy();
    snapshot = view = bookmark = null;
    messages.replaceChildren();
    back.hidden = jump.hidden = warning.hidden = true;
    title.textContent = preview ? "会话预览" : "会话分享";
    title.removeAttribute("title");
    range.replaceChildren();
    if (enter) enter.hidden = true;
    status("正在读取会话…");
    changed();
  }

  function fail(code, reason) {
    clear();
    if (code === 401 && login) status("登录本站即可阅读，无需设置模型。", true, true);
    else if (code === 401) status("请重新登录后查看。", true);
    else if (code === 404) status("此分享已不可用，请联系分享者。", true);
    else if (preview && reason === "share_tasks_too_large") status("任务内容超过分享上限，可取消「包含任务与进展」后仅分享讨论。", true);
    else if (preview && reason === "share_tasks_unavailable") status("暂时无法读取任务，请稍后重试或取消「包含任务与进展」。", true);
    else if (preview && code === 409) status("预览已失效，请重新预览。", true);
    else status("暂时无法读取会话，请重试。", true);
  }

  function showHeader(page) {
    if (enter) enter.hidden = false;
    title.textContent = page.title;
    title.title = page.title;
    const scope = !preview && page.mode === "live" ? "持续更新" : "截至 " + formatDate(page.as_of);
    const lines = [`${scope} · 共 ${page.through} 条消息`];
    if (page.expires_at) lines.push(`${formatDate(page.expires_at)} 到期`);
    for (const line of lines) {
      const part = document.createElement("span");
      part.textContent = line;
      range.append(part);
    }
    warning.hidden = !preview || !page.through && !page.include_tasks;
    if (page.include_tasks) {
      if (preview && !page.tasks?.tasks?.length) throw new Error("Missing task preview");
      snapshot.tasks = mountSharedTasks(root, {toolbar:range, timeline, onOpenChange:onTaskOpen, navigationChanged});
      if (preview) {
        snapshot.tasks.update(page.tasks);
        const count = document.createElement("span");
        count.textContent = "共 " + page.tasks.tasks.length + " 项（含分组和集成步骤）";
        range.append(count);
      }
    }
  }

  function showView() {
    wrap.hidden = false;
    empty.hidden = true;
    if (messages.firstChild !== view.list) messages.replaceChildren(view.list);
    older.hidden = !view.older;
    newer.hidden = !view.newer;
    back.hidden = !bookmark;
  }

  function follow(number, opener) {
    if (pending) return;
    const target = view.rows.get(number);
    if (!target) return request({around:number}, opener);
    remember(opener);
    revealRow(target.element, requestAnimationFrame);
  }

  function remember(opener) {
    // Keep a single return point even across a chain of references.
    if (bookmark) return;
    bookmark = {view, opener, top:opener.getBoundingClientRect().top, scroll:timeline.scrollTop};
    back.hidden = false;
  }

  function goBack() {
    if (!bookmark) return;
    cancel();
    const {view:original, opener, top, scroll} = bookmark;
    bookmark = null;
    view = original;
    showView();
    timeline.scrollTop = scroll;
    timeline.scrollTop += opener.getBoundingClientRect().top - top;
    opener.focus({preventScroll:true});
  }

  function newView() {
    return {list:document.createElement("div"), rows:new Map(), days:new Map(), references:new Map()};
  }

  function appendPage(page, query, opener) {
    if (page.through !== snapshot.through || !page.messages.length ||
        query.before && page.messages.at(-1).number !== query.before - 1 ||
        query.after && page.messages[0].number !== query.after + 1) throw new Error("Invalid message page");
    if (query.around) remember(opener);
    if (!view || query.around) view = newView();
    const restore = query.before && retainScroll(timeline, view.rows.get(view.first).element);
    insertRows(view, page, query);
    showView();
    if (restore) restore();
    else if (query.around) revealRow(view.rows.get(query.around).element, requestAnimationFrame);
    else if (!query.after) timeline.scrollTop = timeline.scrollHeight;
  }

  function insertRows(view, page, query) {
    const fragment = document.createDocumentFragment();
    let day = query.after ? view.lastDay : "";
    for (const message of page.messages) {
      const {number, kind, name, at, reply_to, reply_unavailable} = message;
      const next = formatDate(at, {year:"numeric",month:"numeric",day:"numeric"});
      if (day !== next) {
        day = next;
        fragment.append(dayDivider(document, view.days, day, at, formatDate));
      }
      const visibleReply = !reply_unavailable && Number.isSafeInteger(reply_to) && reply_to > 0 && reply_to < number;
      let excerpt;
      const row = messageRow(document, {
        name, avatar:{kind, id:name, name}, at, formatDate,
        renderBody:body => { excerpt = renderText(body, message); },
        follow:visibleReply && (event => follow(reply_to, event.currentTarget)),
      });
      row.classList.add("message-history");
      row.dataset.number = number;
      row.classList.toggle("own", kind === "human");
      if (visibleReply) {
        const ref = row.querySelector(".message-reference");
        const target = view.rows.get(reply_to);
        if (target) ref.textContent = target.label;
        else {
          ref.textContent = `↳ 查看引用消息 #${reply_to}`;
          if (!view.references.has(reply_to)) view.references.set(reply_to, []);
          view.references.get(reply_to).push(ref);
        }
      } else if (reply_unavailable || reply_to) {
        const note = document.createElement("div");
        note.className = "message-reference";
        note.textContent = "引用内容未分享";
        row.querySelector(".message-content").prepend(note);
      }
      const label = referenceLabel(number, name, excerpt);
      for (const ref of view.references.get(number) || []) ref.textContent = label;
      view.references.delete(number);
      view.rows.set(number, {element:row, label});
      fragment.append(row);
    }
    if (!query.after) {
      view.first = page.messages[0].number;
      view.older = page.has_older;
    }
    if (!query.before) {
      view.last = page.messages.at(-1).number;
      view.lastDay = day;
      view.newer = page.has_newer;
    }
    if (query.before) view.list.prepend(fragment);
    else view.list.append(fragment);
  }

  function atBottom() {
    return timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight <= 2;
  }

  // A reference can temporarily replace the timeline. Append to the original
  // tail, leaving the reader's reference and return position intact.
  async function catchUp(through) {
    if (pending || !snapshot?.live || destroyed) return;
    const controller = new AbortController();
    setPending(controller);
    try {
      while (snapshot.through < through) {
        const after = snapshot.through;
        const page = await read({after, through}, controller.signal);
        if (pending !== controller) return;
        const last = page.messages.at(-1)?.number;
        if (page.through !== through || !last || last > through || page.has_newer !== (last < through) ||
            page.messages.some((message, i) => message.number !== after + i + 1)) throw new Error("Invalid update");
        const tail = bookmark?.view || view;
        const followTail = !bookmark && atBottom();
        if (!after) showView();
        insertRows(tail, page, {after});
        // A partial batch is a valid resume point, never acknowledge unseen rows.
        snapshot.through = last;
        tail.newer = false;
        range.firstChild.textContent = `持续更新 · 共 ${last} 条消息`;
        if (followTail) timeline.scrollTop = timeline.scrollHeight;
        jump.hidden = followTail;
      }
    } catch (error) {
      if (pending === controller) throw error;
    } finally {
      if (pending === controller) setPending(null);
    }
  }

  async function request(query, opener) {
    if (destroyed || pending) return;
    const controller = new AbortController();
    setPending(controller);
    try {
      const params = snapshot ? {...query, through:snapshot.through} : {};
      if (snapshot?.boundary) params.boundary = snapshot.boundary;
      const page = await read(params, controller.signal);
      if (pending !== controller) return;
      if (!snapshot) {
        snapshot = {through:page.through, live:!preview && page.mode === "live",
          expires:Date.parse(page.expires_at), boundary:preview ? page.boundary : undefined};
        showHeader(page);
        if (!page.through) {
          if (snapshot.tasks) {
            view = newView();
            status("暂无可分享的消息，可打开「任务与进展」查看任务。");
            changed(snapshot);
          } else status(preview ? "当前没有可分享的消息，无法生成链接。" : "暂无可查看的消息。");
          return;
        }
      }
      appendPage(page, query, opener);
      changed(snapshot);
    } catch (error) {
      if (pending === controller) (onError || fail)(error?.status, error?.code);
    } finally {
      if (pending === controller) setPending(null);
    }
  }

  function load() { clear(); return request({}); }
  older.addEventListener("click", () => request({before:view.first}));
  newer.addEventListener("click", () => request({after:view.last}));
  back.addEventListener("click", goBack);
  jump.addEventListener("click", () => {
    goBack();
    timeline.scrollTop = timeline.scrollHeight;
    jump.hidden = true;
    timeline.focus({preventScroll:true});
  });
  timeline.addEventListener("scroll", () => {
    if (!bookmark && atBottom()) jump.hidden = true;
  });
  reader.addEventListener("keydown", event => {
    if (event.key === "Escape" && bookmark) { event.preventDefault(); goBack(); }
  });
  clear();
  return {
    load, clear, fail, cancel, catchUp,
    get boundary() { return snapshot?.through || snapshot?.tasks ? snapshot.boundary : undefined; },
    get taskLayer() { return snapshot?.tasks?.layer; },
    destroy() { destroyed = true; clear(); reader.remove(); },
  };
}
