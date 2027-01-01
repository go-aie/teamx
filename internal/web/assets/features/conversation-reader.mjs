import { transientReadFailure } from "../read-state.mjs";
import { mountSharedFile } from "./conversation-share-files.mjs";
import { mountSharedTasks } from "./conversation-share-tasks.mjs";
import { addCodeCopy, dayDivider, messageRow, referenceLabel, retainScroll, revealRow } from "./message-row.mjs";
import { createNavigationIcon } from "../icons.mjs";
import { renderMessageBody } from "../markdown.mjs";
import { createDateFormatter, formatLocalMinute } from "../time.mjs";

function renderText(body, message, bindFile) {
  const doc = body.ownerDocument;
  const text = message.text;
  const shareLinks = new Map(message.links?.map(item => [item.marker, item]));
  renderMessageBody(body, text, "", {shareOrigin:doc.location.origin, shareLinks});
  for (const slot of body.querySelectorAll(".shared-file-ref")) bindFile(slot, shareLinks.get(slot.dataset.marker));
  for (const kind of message.attachments || []) {
    const note = doc.createElement("p");
    note.className = "quiet";
    note.textContent = kind === "image" ? "图片未分享" : "文件未分享";
    body.append(note);
  }
  // Capture the visible wording before code controls add their own labels.
  const excerpt = body.textContent.replace(/\s+/g, " ").trim().slice(0, 160);
  addCodeCopy(body);
  return excerpt;
}

// The host supplies read(query, signal) and owns authentication, revalidation
// and navigation. Call load() for a new snapshot, clear() before rechecking
// access, and fail(status) on denial. Only a nonempty preview can be confirmed.
export function mountConversationReader(root, {read, readFile, initialPosition, preview = false, enterSpace, login, changed = () => {}, onError, onTaskOpen, navigationChanged}) {
  const document = root.ownerDocument;
  const formatDate = createDateFormatter();
  const reader = document.createElement("section");
  reader.className = "conversation-reader";
  reader.innerHTML = `
    <header class="reader-header">
      ${preview ? "" : `<div class="room-header">
        <div class="room-title"><h1></h1></div>
        <span class="reader-badge">只读</span>
        <div class="room-actions"></div>
      </div>
      <div class="reader-entry-error" role="alert" hidden></div>`}
      <div class="reader-range quiet${preview ? "" : " panel-toolbar"}"></div>
      ${preview ? `<div class="reader-task-count quiet"></div>
      <div class="reader-actions">
        <button type="button" class="text-button button-compact" id="share-start" hidden>回到开头</button>
        <button type="button" class="text-button button-compact" id="share-refresh">刷新预览</button>
      </div>
      <span class="reader-refresh-error quiet" role="status" hidden>刷新失败，仍显示上次预览。请刷新成功后再生成链接。</span>
      <div class="reader-warning quiet" hidden>
        <p class="reader-scope"></p>
      </div>` : ""}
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
  const title = find(".room-title h1"), range = find(".reader-range"), warning = find(".reader-warning");
  const start = find("#share-start");
  const empty = find(".empty"), retry = find(".empty button"), wrap = find(".timeline-wrap");
  const timeline = find(".timeline"), messages = find(".reader-messages"), back = find(".timeline-jump");
  const jump = find(".reader-new");
  const [older, newer] = timeline.querySelectorAll(".history-control button");
  let snapshot, view, bookmark, pending, destroyed = false;
  const files = readFile && mountSharedFile(root, {timeline, read:readFile, preview, denied:onError || fail, navigationChanged});
  let selected = new Map(), checkingFiles = false;
  function bindFile(slot, link) {
    const label = document.createElement("span");
    label.append(...slot.childNodes);
    function update() {
      const file = link.file || selected.get(link.candidate);
      if (file && files) {
        const button = document.createElement("button");
        button.type = "button";
        button.className = "shared-file-link";
        button.disabled = checkingFiles;
        button.title = file.name;
        button.append(label);
        if (!label.textContent.trim()) button.textContent = file.name;
        button.onclick = () => openFile(file, button);
        slot.replaceChildren(button);
      } else {
        const note = document.createElement("span");
        note.className = "quiet";
        note.textContent = "（文件未分享）";
        slot.replaceChildren(label, note);
      }
    }
    if (preview) slot.refreshFile = update;
    update();
  }
  function openFile(file, opener) {
    snapshot?.tasks?.close();
    void files.open(file, opener);
  }
  function selectFiles(items, checking = false) {
    files?.close();
    checkingFiles = checking;
    selected = new Map(items.map(item => [item.candidate_id,item]));
    for (const list of new Set([view?.list,bookmark?.view.list])) {
      for (const slot of list?.querySelectorAll(".shared-file-ref") || []) slot.refreshFile?.();
    }
  }
  if (preview) {
    start.addEventListener("click", () => follow(1, start));
    find("#share-refresh").addEventListener("click", () => request({}, null, true));
  }
  let enter;
  if (!preview && enterSpace) {
    enter = document.createElement("button");
    enter.type = "button";
    enter.className = "text-button button-compact";
    enter.setAttribute("aria-label", "进入我的空间");
    const label = document.createTextNode("我的空间");
    const error = find(".reader-entry-error");
    enter.append(createNavigationIcon(document, "home"), label);
    enter.addEventListener("click", async () => {
      enter.disabled = true;
      error.hidden = true;
      const preparing = () => { label.textContent = "准备中…"; };
      const slow = setTimeout(preparing, 350);
      try {
        const message = await enterSpace(preparing);
        if (message) {
          error.textContent = message;
          error.hidden = false;
        }
      } finally {
        clearTimeout(slow);
        label.textContent = "我的空间";
        enter.disabled = false;
      }
    });
    find(".room-actions").append(enter);
  }

  function status(text, canRetry = false, signIn = false) {
    empty.classList.remove("loading");
    wrap.hidden = true;
    empty.hidden = false;
    find(".empty h2").textContent = text;
    retry.hidden = !canRetry;
    retry.textContent = signIn ? "登录后查看" : "重试";
    retry.onclick = signIn ? login : () => {
      // Keep the centered error and its button in place while retrying.
      reset();
      return request({});
    };
  }

  function setPending(controller) {
    pending = controller;
    retry.disabled = older.disabled = newer.disabled = !!controller;
    if (start) {
      start.disabled = find("#share-refresh").disabled = !!controller;
      back.disabled = !!controller && !!snapshot?.stale;
    }
    timeline.setAttribute("aria-busy", String(!!controller));
  }

  function cancel() {
    files?.close();
    pending?.abort();
    setPending(null);
  }

  function reset() {
    cancel();
    discardSnapshot();
  }

  function discardSnapshot() {
    selected.clear();
    snapshot?.tasks?.destroy();
    snapshot = view = bookmark = null;
    messages.replaceChildren();
    back.hidden = jump.hidden = true;
    if (preview) {
      start.hidden = warning.hidden = find(".reader-refresh-error").hidden = true;
      find(".reader-task-count").replaceChildren();
    } else {
      title.textContent = "会话分享";
      title.removeAttribute("title");
    }
    range.replaceChildren();
    if (enter) { enter.hidden = true; find(".reader-entry-error").hidden = true; }
    changed();
  }

  function clear() {
    reset();
    status("正在读取会话…");
    empty.classList.add("loading");
  }

  function fail(code, reason) {
    reset();
    if (code === 401 && login) status("请重新登录后查看此分享。", true, true);
    else if (code === 401) status("请重新登录后查看。", true);
    else if (code === 404) status("此分享已不可用，请联系分享者。", true);
    else if (preview && reason === "share_tasks_too_large") status("任务内容超过分享上限，可取消「包含任务与进展」后仅分享讨论。", true);
    else if (preview && reason === "share_tasks_unavailable") status("暂时无法读取任务，请稍后重试或取消「包含任务与进展」。", true);
    else if (preview && code === 409) status("预览已失效，请重新预览。", true);
    else status("暂时无法读取会话，请重试。", true);
  }

  function showHeader(page) {
    if (enter) enter.hidden = false;
    const live = page.mode === "live";
    const count = `共 ${page.through} 条消息`;
    const lines = [];
    if (preview) {
      lines.push(count, "截至 " + formatLocalMinute(page.as_of));
      start.hidden = page.through < 2;
      warning.hidden = !page.through && !page.include_tasks;
      let scope = "仅分享选中的消息" + (page.include_tasks ? "和任务进展" : "") + "，不含聊天附件和后续消息。";
      if (live) {
        scope = "之后你和成员发送的消息也会分享，直到到期或停止。聊天附件不分享。";
        if (page.include_tasks) scope += "现有任务的负责人、依赖、状态和交付进展也会更新。新增任务和文字修改不会分享。";
      }
      find(".reader-scope").textContent = scope;
    } else {
      title.textContent = title.title = page.title;
      lines.push(count, live ? "持续更新" : "截至 " + formatLocalMinute(page.as_of));
      if (page.expires_at) lines.push(`${formatLocalMinute(page.expires_at)} 到期`);
    }
    for (const line of lines) {
      const part = document.createElement("span");
      part.textContent = line;
      range.append(part);
    }
    if (page.include_tasks) {
      if (preview && !page.tasks?.tasks?.length) throw new Error("Missing task preview");
      const toolbar = preview ? find(".reader-task-count") : range;
      snapshot.tasks = mountSharedTasks(root, {toolbar, timeline, onOpenChange:open => { if (open) files?.close(); onTaskOpen?.(open); }, navigationChanged});
      if (preview) {
        snapshot.tasks.update(page.tasks);
        const count = document.createElement("span");
        count.textContent = "共 " + page.tasks.tasks.length + " 项（含分组和集成步骤）";
        toolbar.append(count);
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
    reveal(target.element, opener);
  }

  function reveal(row, opener) {
    if (opener !== start) return revealRow(row, requestAnimationFrame);
    // Centering a long first message would skip its opening lines.
    timeline.scrollTop = 0;
    timeline.focus({preventScroll:true});
  }

  function remember(opener) {
    // Keep a single return point even across a chain of references.
    if (bookmark) return;
    bookmark = {view, opener, top:opener.getBoundingClientRect().top, scroll:timeline.scrollTop};
    back.hidden = false;
  }

  function goBack() {
    if (!bookmark || back.disabled) return;
    cancel();
    const {view:original, opener, top, scroll} = bookmark;
    bookmark = null;
    view = original;
    showView();
    if (preview) changed(snapshot);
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
    else if (query.around) reveal(view.rows.get(query.around).element, opener);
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
        name, at, formatDate,
        avatar:{kind, name, id:name, appearance:message.avatar, direct:!!message.avatar?.icon,
          defaultAssistant:message.avatar?.color === "assistant"},
        renderBody:body => { excerpt = renderText(body, message, bindFile); },
        follow:visibleReply && (event => follow(reply_to, event.currentTarget)),
      });
      row.classList.add("message-history");
      row.dataset.number = number;
      if (preview && snapshot.seqs) {
        const box = document.createElement("input");
        box.type = "checkbox";
        box.className = "share-message";
        box.setAttribute("aria-label", "选择消息 " + number + " · " + name);
        box.value = snapshot.seqs[number - 1];
        row.prepend(box);
        if (visibleReply) {
          row.dataset.reply = snapshot.seqs[reply_to - 1];
          const excluded = document.createElement("div");
          excluded.className = "message-reference excluded-reply";
          excluded.textContent = "引用内容未分享";
          row.querySelector(".message-content").prepend(excluded);
        }
      }
      row.classList.toggle("own", kind === "human");
      if (visibleReply) {
        const ref = row.querySelector("button.message-reference");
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
        range.firstChild.textContent = `共 ${last} 条消息`;
        if (followTail) timeline.scrollTop = timeline.scrollHeight;
        jump.hidden = followTail;
      }
    } catch (error) {
      if (pending === controller) throw error;
    } finally {
      if (pending === controller) setPending(null);
    }
  }

  function readingPosition(page) {
    if (!view || (!view.newer && atBottom()) || !page.through ||
        page.boundary?.restart_id !== snapshot.boundary?.restart_id ||
        page.boundary?.cleared_through !== snapshot.boundary?.cleared_through) return;
    const top = timeline.getBoundingClientRect().top;
    const row = [...messages.querySelectorAll(".message")].find(el => el.getBoundingClientRect().bottom > top);
    if (!row || Number(row.dataset.number) > page.through) return;
    return {number:Number(row.dataset.number), offset:row.getBoundingClientRect().top - top};
  }

  async function request(query, opener, refresh = false) {
    if (destroyed || pending) return;
    // The old preview stays readable, but cannot authorize a new link.
    if (refresh && snapshot) {
      snapshot.stale = true;
      changed(snapshot);
    }
    const controller = new AbortController();
    setPending(controller);
    try {
      const params = !refresh && snapshot ? {...query, through:snapshot.through} : {};
      if (!refresh && snapshot?.boundary) params.boundary = snapshot.boundary;
      let page = await read(params, controller.signal);
      if (pending !== controller) return;
      let position;
      if (refresh && snapshot || !snapshot && initialPosition) {
        position = snapshot ? readingPosition(page) : initialPosition(page.eligible_seqs || []);
        // A fresh preview starts at the tail. Only read another page if the
        // previous reading position is outside it, using the new boundary.
        if (position && page.messages[0]?.number > position.number) {
          const around = await read({around:position.number, through:page.through, boundary:page.boundary}, controller.signal);
          if (pending !== controller) return;
          page = {...page, messages:around.messages, has_older:around.has_older, has_newer:around.has_newer};
        }
        if (snapshot) {
          files?.close();
          discardSnapshot();
        }
      }
      if (!snapshot) {
        snapshot = {seqs:page.eligible_seqs, hasFiles:page.has_files, fileLimit:page.file_scan_limit, title:page.title, through:page.through, live:!preview && page.mode === "live",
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
      if (position) {
        const anchor = view.rows.get(position.number)?.element;
        if (anchor) timeline.scrollTop += anchor.getBoundingClientRect().top - timeline.getBoundingClientRect().top - position.offset;
      }
      changed(snapshot);
    } catch (error) {
      if (pending !== controller) return;
      if (refresh && snapshot?.stale && transientReadFailure(error)) {
        find(".reader-refresh-error").hidden = false;
      } else (onError || fail)(error?.status, error?.code);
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
    load, clear, fail, cancel, catchUp, openFile, selectFiles,
    get boundary() { return !snapshot?.stale && (snapshot?.through || snapshot?.tasks) ? snapshot.boundary : undefined; },
    get taskLayer() { return files?.layer || snapshot?.tasks?.layer; },
    destroy() { destroyed = true; clear(); reader.remove(); },
  };
}
