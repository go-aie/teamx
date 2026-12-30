import { canPlanTasks, createComposerActions } from "./composer-actions.mjs";
import { createAttachments } from "./attachments.mjs";
import { agentName, resolveAgentName, messageDisplayText } from "../agent-names.mjs";
import { randomUUID } from "../random-id.mjs";
import { readPages as collectPages, createRoomDrafts, mentionRanges, compactViewport } from "../client.mjs";
import { createHumanRead } from "./human-read.mjs";
import { renderAvatar } from "../avatars.mjs";
import { createMentionPicker } from "../mention-picker.mjs";
import { createBrowserRetry } from "./local-computer.mjs";
import { roomEventDisplayText } from "../room-events.mjs";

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

// Messages, drafts, mentions and the send/restart lifecycle.
export function createConversation({ env, runtime, roomsUI, membersUI, settingsUI, onTimelineChanged = () => {}, workspaceUI, layoutUI, userMenuUI, calendarUI, filesUI, platformMessages }) {
  const { document, window, requestAnimationFrame, performance, setTimeout, ResizeObserver, renderMessageBody } = env;
  const { state, $, notice, rpc, currentView, refresh, discussionBusy, reconcileChildren, storage, confirmAction } = runtime;

  let historyTask = null, composing = false, compositionEnded = -Infinity;
  const drafts = createRoomDrafts(storage, () => state.installationID, draft => attachmentsUI.release(draft));
  const composerActions = createComposerActions({env, runtime, nearBottom, scrollToBottom:bottom});
  const attachmentsUI = createAttachments({env, runtime, closeMenu:composerActions.close, changed:composerState, persist:(info, operator, draft) => drafts.save(info, operator, draft)});
  const sendIcon = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  sendIcon.setAttribute("viewBox", "0 0 24 24");
  sendIcon.setAttribute("aria-hidden", "true");
  sendIcon.setAttribute("focusable", "false");
  const sendIconPath = document.createElementNS("http://www.w3.org/2000/svg", "path");
  sendIcon.append(sendIconPath);
  const mentionPicker = createMentionPicker({ document, input: $("message-input"), list: $("mention-options"), mirror: $("message-mirror"),
    members: () => state.members, operator: () => state.operator, enabled: () => !!state.info && !state.draft.pending && !discussionBusy(),
    draft: () => state.draft, changed: () => { saveDraft(); composerState(); } });

  let restartNoticeID = "", restartNoticeExpires = 0;

  let mentionMessages = [];
  const unreadCandidates = new Map();
  const humanRead = createHumanRead({ env, runtime, changed: renderReading, canConfirm: () => state.connected && !discussionBusy() });

  // Only this component owns the current visit. A new visit never restores its bookmark.
  let visit = null, viewingFramePending = false, viewingPaused = false, positioning = false, positioningID = 0;
  const newDivider = document.createElement("div");
  newDivider.className = "new-message-divider";
  newDivider.textContent = "以下为新消息";
  const ownMessage = message => message.author.kind === "human" && message.author.id === state.operator;
  const unreadMention = seq => !!humanRead.summary() && !humanRead.seen(seq);
  const readingKey = () => state.info ? JSON.stringify([state.installationID, state.info, state.operator]) : "";

  function leaveConversation() {
    cancelHistory();
    visit = null;
    viewingPaused = false;
    positioning = false;
    positioningID++;
    humanRead.reset({ force: true });
    newDivider.remove();
    notice("review-notice", "");
    unreadCandidates.clear();
  }

  function conversationVisibilityChanged() {
    // Manager-backed history has no Room service to read or confirm receipts.
    const outside = !state.info || roomsUI.failedDirect() || compactViewport(window) && layoutUI.roomsPanelOpen();
    if (outside) { if (visit) leaveConversation(); return; }
    if (!visit || visit.key !== readingKey()) {
      leaveConversation();
      visit = { key: readingKey(), entrySnapshot: null, dividerSeq: null, remainingSeqs: new Set(),
        observed: new Set(), loaded: false, opened: false, dividerEstablished: false, task: null, metadata: null };
    }
    if (visit.entrySnapshot === null) void initializeVisit(visit);
    // Details and dialogs pause observation but retain the same visit.
    scheduleMessageViewing();
  }

  function pollHumanRead(options) {
    conversationVisibilityChanged();
    if (!visit) return;
    if (visit.entrySnapshot === null) return initializeVisit(visit);
    return humanRead.poll(options);
  }

  async function initializeVisit(current) {
    if (current.task) return;
    current.task = humanRead.entryState();
    const result = await current.task;
    current.task = null;
    if (visit !== current || !result || result.cleared_through < state.clearedThrough) return;
    if (state.messagePreview && applyClear(result.cleared_through)) renderMessages();
    const { new_message_seqs, ...metadata } = result;
    current.metadata = metadata;
    current.entrySnapshot = result.snapshot_seq;
    current.dividerSeq = result.new_message_seqs[0] || null;
    current.dividerEstablished = current.dividerSeq !== null;
    current.remainingSeqs = new Set(new_message_seqs);
    // Messages can arrive while the independent entry request is in flight.
    for (const message of state.messages.values()) if (message.seq > result.snapshot_seq && !ownMessage(message)) {
      current.remainingSeqs.add(message.seq);
      if (!current.dividerEstablished) { current.dividerSeq = message.seq; current.dividerEstablished = true; }
    }
    for (const seq of current.observed) current.remainingSeqs.delete(seq);
    current.observed = null;
    renderReading();
    renderDivider();
    scheduleMessageViewing();
  }

  function readingActive() {
    if ($("workspace").inert || $("timeline-wrap").hidden || !visit || state.messagePreview || state.suspended || document.hidden || !document.hasFocus() ||
      !layoutUI.conversationVisible() || document.querySelector("dialog:modal")) return false;
    const root = $("timeline").getBoundingClientRect(), viewport = window.visualViewport;
    const top = viewport?.offsetTop || 0, left = viewport?.offsetLeft || 0;
    return Math.min(root.bottom, top + (viewport?.height ?? window.innerHeight)) > Math.max(root.top, top) &&
      Math.min(root.right, left + (viewport?.width ?? window.innerWidth)) > Math.max(root.left, left);
  }

  function confirmOpened() {
    if (!readingActive() || !state.connected || discussionBusy() || !visit.loaded || visit.entrySnapshot === null ||
      state.lastSeq < visit.entrySnapshot) return;
    if (!visit.opened) {
      humanRead.openThrough(visit.entrySnapshot);
      visit.opened = true;
    }
  }

  // Called only for a successful main message read, never for history or reading polls.
  function messagesRead(read, { after, stick }) {
    if (!visit) return;
    visit.loaded = true;
    if (visit.entrySnapshot !== null) for (const message of read.messages) {
      if (message.seq <= after || message.seq <= visit.entrySnapshot || ownMessage(message)) continue;
      visit.remainingSeqs.add(message.seq);
      if (!visit.dividerEstablished) { visit.dividerSeq = message.seq; visit.dividerEstablished = true; }
    }
    const alreadyOpened = visit.opened;
    confirmOpened();
    if (alreadyOpened && stick && readingActive() && state.connected && !discussionBusy()) humanRead.openThrough(read.snapshot);
    renderReading();
    renderDivider();
    scheduleMessageViewing();
  }

  function renderDivider() {
    const target = visit?.dividerSeq && (collaborationNoticeTargets.get(visit.dividerSeq) || messageNodes.get(visit.dividerSeq)?.element);
    if (target?.parentElement) target.parentElement.insertBefore(newDivider, target);
    else newDivider.remove();
  }
  const operatorNames = () => [state.operator, state.operatorDisplayName].filter(Boolean);
  const authorName = (author, message) => author.kind === "human" && author.id === state.operator ? userMenuUI.displayName()
    : author.kind === "agent" ? resolveAgentName(state.members,author.id,message?.author_membership_id,message?.agent_name || author.id) : author.id;
  const mentionLabel = at=>at.kind==="agent" ? resolveAgentName(state.members,at.id,at.membership_id,at.agent_name || at.id) : at.id===state.operator ? userMenuUI.displayName() : at.id;
  const displayText = message => message.type === "event" ? roomEventDisplayText(message) : messageDisplayText(message, mentionLabel);
  const messageOptions = message => ({ mentions:message.mentions, mentionLabel, ...(message.author.kind === "integration"
    ? platformMessages.markdownOptions(state.info, state.operator, message.source, { seq: message.seq })
    : { memberNames: state.members.map(m => m.agent_id), ...(roomsUI.isDirect() ? {openCalendar:taskID=>calendarUI?.openTask(taskID)} : {}) }),
    ...(message.author.kind === "agent" && !message.type && !message.event && !message.source ? {
      workspaceFiles:true, openWorkspaceFile:(path, opener)=>filesUI?.openMessage(message,path,opener),
    } : {}), openRoom:target=>roomsUI.openRoomLink(target), operatorNames: operatorNames() });

  function renderRestart() {
    const restart = state.restart;
    const stages = { pausing: "正在暂停成员并取消旧回合…", rotating: "正在结清旧执行并更换会话…",
      clearing: "正在清空公共消息…", resuming: "正在恢复协作…" };
    let text = state.draft.restartError;
    if (restart?.status === "running") text = stages[restart.phase] || "正在重新开始讨论…";
    else if (state.draft.restartRequest) text = "操作结果尚未确认。正在同步状态，可用原请求重试。";
    else if (state.draft.restartError) text = state.draft.restartError;
    else if (restart?.status === "failed") text = `重新开始未完成，成员保持暂停。部分会话可能已更换；处理失败原因后可重新执行。${restart.error}`;
    else if (restart?.status === "completed" && restart.id === restartNoticeID) {
      // Show success only for this tab's action, without renewing it on polls.
      if (!restartNoticeExpires) {
        restartNoticeExpires = Date.now() + 5000;
        setTimeout(renderRestart, 5000);
      }
      if (Date.now() < restartNoticeExpires) text = "已重新开始讨论：公共消息已清空，所有成员的私有会话已重置。" +
        (restart.paused_members?.length ? ` ${restart.paused_members.join("、")} 的回合预算已用尽，仍保持暂停。` : "可以发送新的开场消息。");
    }
    notice("restart-notice", text);
  }

  function nearBottom() {
    const el = $("timeline");
    return el.scrollHeight - el.scrollTop - el.clientHeight < 90;
  }

  function bottom() {
    const id = ++positioningID;
    positioning = true;
    $("timeline").scrollTop = $("timeline").scrollHeight;
    requestAnimationFrame(() => requestAnimationFrame(() => {
      if (id === positioningID) { positioning = false; scheduleMessageViewing(); }
    }));
    $("jump-latest").hidden = true;
  }

  function capturePosition(retained, atBottom = nearBottom()) {
    if (atBottom && ![...interactionNodes.values()].some(row=>row.element.contains(document.activeElement))) return { bottom: true };
    const root=$("timeline"), top=root.getBoundingClientRect().top;
    let element=messageNodes.get(messageOrder[firstVisible(top)])?.element;
    for(const row of interactionNodes.values()) {
      const rect=row.element.getBoundingClientRect();
      if(rect.bottom>top && (!element || rect.top<element.getBoundingClientRect().top))element=row.element;
    }
    if(!element)return null;
    const seq=Number(element.id.replace("message-",""));
    if(retained && (!seq || !retained.has(seq)))return null;
    return {rowID:element.id,seq:seq || undefined,offset:element.getBoundingClientRect().top-top,scrollTop:root.scrollTop};
  }

  // A panel resize must not pull a reader in the last few lines to the end.
  // Only follow the bottom when already pinned, and leave unread controls alone.
  function preserveReadingPosition(resize) {
    const root = $("timeline");
    const width = root.clientWidth;
    if (!width || !messageOrder.length) return resize();
    const position = capturePosition(null, root.scrollHeight - root.scrollTop - root.clientHeight <= 1);
    resize();
    if (!position || root.clientWidth === width) return;
    if (position.bottom) root.scrollTop = root.scrollHeight;
    else alignRow(position);
  }

  function alignRow(position, initialScrollTop) {
    const element = document.getElementById(position.rowID || `message-${position.seq}`);
    if (!element) return false;
    const root = $("timeline");
    if (initialScrollTop !== undefined) root.scrollTop = initialScrollTop;
    root.scrollTop += element.getBoundingClientRect().top - root.getBoundingClientRect().top - position.offset;
    return true;
  }

  function restorePosition(position) {
    if(!position)return;
    if(position.bottom){bottom();return;}
    if (alignRow(position, position.scrollTop)) $("jump-latest").hidden = false;
  }

  function unreadMentions() {
    const summary = humanRead.summary() || visit?.metadata;
    if (!summary) return null;
    const seqs = new Set(summary.unseen_mention_seqs);
    for (const message of mentionMessages) if (message.seq > summary.snapshot_seq) seqs.add(message.seq);
    return [...seqs].filter(seq => seq > state.clearedThrough && !humanRead.seen(seq)).sort((a,b) => a-b);
  }

  function reviewTarget() {
    const mentions = unreadMentions();
    return !mentions ? null : mentions[0] || (visit?.remainingSeqs.size ? Math.min(...visit.remainingSeqs) : null);
  }

  function renderMentionNotice() {
    const mentions = unreadMentions(), remaining = visit?.remainingSeqs.size || 0;
    const count = mentions?.length || 0, target = reviewTarget();
    const node = target && (collaborationNoticeTargets.get(target) || messageNodes.get(target)?.element);
    const root = $("timeline").getBoundingClientRect(), rect = node?.getBoundingClientRect();
    const direction = !rect || rect.top < root.top ? "↑" : rect.bottom > root.bottom ? "↓" : "";
    $("mention-notice").hidden = !visit || !mentions || !target;
    $("view-mention").textContent = count ? `${direction} 有人 @我 · ${count} 条`.trim() : `${direction} ${remaining} 条新消息`.trim();
    const message = state.messages.get(target);
    const description = count ? `查看最早未查看的提及${message ? `：${authorName(message.author, message)} 的消息` : ""}` : "查看本次尚未查看的新消息";
    $("view-mention").setAttribute("aria-label", count ? `${count} 条消息提及你，${description}` : `${remaining} 条新消息，${description}`);
    $("view-mention").title = description;
    document.title = `${count ? `(${count} 条 @你) ` : ""}${roomsUI.roomName()} · TeamX`;
  }

  // Reading-only sync must not rebuild the timeline or change its scroll state.
  function renderReading() {
    for (const message of mentionMessages) messageNodes.get(message.seq)?.element.classList.toggle("mentioned", unreadMention(message.seq));
    if (visit) for (const seq of visit.remainingSeqs) if (humanRead.seen(seq) || seq <= state.clearedThrough) visit.remainingSeqs.delete(seq);
    unreadCandidates.clear();
    for (const [seq, cached] of messageNodes) if (!ownMessage(state.messages.get(seq)) &&
      (visit?.entrySnapshot === null || visit?.remainingSeqs.has(seq) || cached.mentioned && !humanRead.seen(seq))) {
      unreadCandidates.set(seq, cached.element);
    }
    renderMentionNotice();
    scheduleMessageViewing();
  }

  function scheduleMessageViewing() {
    if (viewingFramePending) return;
    viewingFramePending = true;
    requestAnimationFrame(() => { viewingFramePending = false; updateMessageViewing(); });
  }

  function updateMessageViewing() {
    if (viewingPaused || positioning || !readingActive()) return;
    const root = $("timeline").getBoundingClientRect();
    const viewport = window.visualViewport;
    const viewportTop = viewport?.offsetTop || 0, viewportLeft = viewport?.offsetLeft || 0;
    const viewportHeight = viewport?.height ?? window.innerHeight, viewportWidth = viewport?.width ?? window.innerWidth;
    const top = Math.max(viewportTop, root.top), bottom = Math.min(viewportTop + viewportHeight, root.bottom);
    const left = Math.max(viewportLeft, root.left), right = Math.min(viewportLeft + viewportWidth, root.right);
    if (bottom <= top || right <= left) return;
    confirmOpened();
    let changed = false;
    // Messages form one continuous ordered timeline. Search its visible slice
    // rather than measuring thousands of off-screen nodes on every scroll.
    const candidates = messageOrder.length > 200 && !collaborationNoticeTargets.size
      ? visibleMessages(top, bottom).map(seq => [seq, unreadCandidates.get(seq)]).filter(([,el]) => el)
      : unreadCandidates;
    for (const [seq, original] of candidates) {
      const el = collaborationNoticeTargets.get(seq) || original;
      const rect = el.getBoundingClientRect();
      if (!rect || rect.height <= 0 || rect.width <= 0) continue;
      // Half a message must be visible; tall messages need half the viewport.
      const height = Math.min(bottom, rect.bottom) - Math.max(top, rect.top);
      const width = Math.min(right, rect.right) - Math.max(left, rect.left);
      if (height < Math.min(rect.height, root.height, viewportHeight) / 2 ||
        width < Math.min(rect.width, root.width, viewportWidth) / 2) continue;
      if (visit.observed) visit.observed.add(seq);
      visit.remainingSeqs.delete(seq);
      const message = state.messages.get(seq);
      if (message && mentionRanges(message.text, operatorNames()).length && state.connected && !discussionBusy()) humanRead.observe(seq);
      // Keep an unconfirmed mention eligible while the service is read-only/busy.
      if (!message || !mentionRanges(message.text, operatorNames()).length || humanRead.seen(seq)) unreadCandidates.delete(seq);
      el.classList.toggle("mentioned", !!message && mentionRanges(message.text, operatorNames()).length > 0 && unreadMention(seq));
      changed = true;
    }
    if (changed) renderMentionNotice();
  }

  function resetReadingContext() {
    humanRead.reset();
    conversationVisibilityChanged();
  }

  // Each read fixes a snapshot. All continuation pages keep that exact boundary.
  function readPages(params, info, signal) {
    return collectPages((page) => rpc("/v1/read", page, info, signal), params, signal);
  }

  const messageNodes = new Map(), dayNodes = new Map(), references = new Map(), interactionNodes = new Map(), collaborationNoticeTargets = new Map();
  let renderedKey = null, messageOrder = [];
  const renderingKey = () => JSON.stringify([state.members.map(m => [m.agent_id,m.membership_id,agentName(m)]),
    state.platformGuidance, operatorNames(), userMenuUI.displayName(), roomsUI.avatarOptions(), settingsUI.systemTime.zone, settingsUI.systemTime.error]);
  const messageDay = message => settingsUI.systemTime.day(new Date(message.created_at));
  function dayElement(message, day = messageDay(message)) {
    return dayDivider(document, dayNodes, day, message.created_at, settingsUI.formatDate, settingsUI.systemTime.error);
  }

  function rememberMessage(message, cached) {
    messageNodes.set(message.seq, cached);
    if (message.reply_to) {
      if (!references.has(message.reply_to)) references.set(message.reply_to, new Set());
      references.get(message.reply_to).add(message.seq);
    }
  }

  function renderReference(message, element) {
    const target = state.messages.get(message.reply_to);
    const ref = element.querySelector(".message-reference");
    const noticeTarget = collaborationNoticeTargets.get(message.reply_to);
    // A Lead reminder already hosts the notice it replies to.
    ref.hidden = noticeTarget === element;
    ref.textContent = ref.hidden ? "" : noticeTarget ? "↳ 协作事项" : target
      ? target.event?.event_type === "collaboration_action_required" ? `↳ 协作事项：${displayText(target)}` : referenceLabel(target.seq, authorName(target.author,target), displayText(target))
      : message.reply_to <= state.clearedThrough ? `↳ 引用消息 #${message.reply_to} · 已清空`
        : `↳ 引用消息 #${message.reply_to} · 加载更早消息可查看`;
  }

  function refreshReferences(seq) {
    for (const referring of references.get(seq) || []) {
      const cached = messageNodes.get(referring), message = state.messages.get(referring);
      if (cached && message) renderReference(message,cached.element);
    }
  }

  function trackMessage(message, cached) {
    if (ownMessage(message)) return;
    if (cached.mentioned) mentionMessages.push(message);
    if (visit?.entrySnapshot === null || visit?.remainingSeqs.has(message.seq) || cached.mentioned && !humanRead.seen(message.seq)) {
      unreadCandidates.set(message.seq, cached.element);
    }
  }

  const refreshBrowserRetry = createBrowserRetry(document, () => {
    const message = state.messages.get(messageOrder.at(-1));
    const event = message?.event;
    if (message?.type !== "event" || event?.event_type !== "browser_authorization_closed" ||
        !roomsUI.isDirect() || !state.info || state.messagePreview || !(event.source_seq > state.clearedThrough)) return;
    const member = state.members.find(m => m.membership_id === event.browser_membership_id);
    const element = messageNodes.get(message.seq)?.element;
    if (!element || !member || member.browser_confirming) return;
    return {
      element, seq:message.seq,
      available:state.connected && !state.authenticationUnavailable && !discussionBusy() &&
        !state.draft.pending && !state.draft.sending && !member.execution?.active && member.status !== "running"
    };
  }, async seq => {
    const version = runtime.viewVersion;
    try {
      await rpc("/v1/send", {browser_retry_seq:seq}, state.info);
    } finally {
      if (currentView(version)) void refresh();
    }
  });

  function hasMemberMention(member) {
    const matches = at => at.kind === "agent" && at.id === member.agent_id && at.membership_id === member.membership_id;
    if (state.draft?.mentions?.some(matches)) return true;
    // The member cursor and messages can arrive independently. Inspect only the loaded unread tail.
    for (let i = messageOrder.length - 1; i >= 0 && messageOrder[i] > member.read_through; i--) {
      if (state.messages.get(messageOrder[i])?.mentions?.some(matches)) return true;
    }
    return false;
  }

  function finishMessages() {
    membersUI.renderExecutionHint();
    refreshBrowserRetry();
    filesUI?.observeMessages();
    calendarUI?.renderLinks?.();
    const loading = state.messagesLoading && !state.messagePreview && state.messages.size === 0;
    $("conversation-loading").hidden = !loading;
    $("messages").setAttribute("aria-busy", String(loading));
    $("empty").hidden = loading || state.messages.size !== 0;
    $("load-history").hidden = !hasEarlierMessages();
    renderDivider(); renderReply(); renderMentionNotice();
    scheduleMessageViewing();
  }

  function hasEarlierMessages() {
    return state.oldest > Math.max(state.clearedThrough + 1, state.timelineStart || 0);
  }

  function renderMessageContent(container, message) {
    // Replacing the Markdown also removes structured attachment nodes.
    renderMessageBody(container, message.text, state.operator, messageOptions(message));
    attachmentsUI.renderMessage(container, message);
  }

  function messageElement(message, animate = true, interactionID = "") {
    if (message.type === "event" && ["collaboration_action_required", "collaboration_attention_fallback"].includes(message.event?.event_type)) {
      const event = document.createElement("div");
      event.id = `message-${message.seq}`;
      event.className = "message message-history collaboration-notice";
      event.title = settingsUI.formatDate(message.created_at);
      const text = document.createElement("div");
      text.className = "message-text";
      renderMessageContent(text, message);
      const host = document.createElement("div");
      host.className = "message-interactions";
      const content = document.createElement("div");
      content.className = "message-content";
      content.append(text, host);
      event.append(content);
      return event;
    }
    if (message.type === "event") {
      const event = document.createElement("div");
      event.id = `message-${message.seq}`;
      event.className = "room-event";
      event.textContent = roomEventDisplayText(message);
      event.title = settingsUI.formatDate(message.created_at);
      return event;
    }
    const integration = message.author.kind === "integration";
    const presentation = platformMessages.present(message.source || {provider:message.author.id});
    const name = authorName(message.author, message);
    const el = messageRow(document, {
      name:integration ? presentation.title : name, at:message.created_at, formatDate:settingsUI.formatDate,
      avatar:{kind:message.author.kind, id:message.author.id, label:presentation.avatarLabel,
        provider:message.source?.provider || message.author.id, ...roomsUI.avatarOptions(), name},
      renderBody:node => renderMessageContent(node, message),
      openAuthor:message.author.kind === "agent" && (opener => {
        const member = state.members.find(item => item.agent_id === message.author.id && (!message.author_membership_id || item.membership_id === message.author_membership_id));
        if (member) membersUI.openMemberActivity(member, opener, undefined, {fromConversation:true});
      }),
      reply:!interactionID && (() => beginReply(message)),
      follow:message.reply_to && (() => revealMessage(message.reply_to)),
      interactions:true,
    });
    el.id = interactionID ? `platform-interaction-${interactionID}` : `message-${message.seq}`;
    el.classList.toggle("message-history", !animate);
    el.classList.toggle("own", ownMessage(message));
    el.classList.toggle("integration", integration);
    el.classList.toggle("mentioned", unreadMention(message.seq) && mentionRanges(message.text, operatorNames()).length > 0 && !ownMessage(message));
    if (message.plan_tasks) {
      const label = document.createElement("span");
      label.className = "quiet";
      label.textContent = "规划任务";
      el.querySelector("time").after(label);
    }
    if (message.reply_to) renderReference(message, el);
    return el;
  }

  // Revalidate a preview without replacing unchanged message bodies or images.
  function replaceMessages(messages) {
    for (const message of messages) {
      if (JSON.stringify(state.messages.get(message.seq)) !== JSON.stringify(message)) messageNodes.delete(message.seq);
    }
    state.messages.clear();
    for (const message of messages) state.messages.set(message.seq, message);
    renderedKey = null;
  }

  function renderMessages({ animate = true } = {}) {
    humanRead.prune();
    // Ordinary polling after a long history load only constructs new messages.
    // Identity/time-zone changes still use the existing complete reconciliation.
    const key = renderingKey();
    if (renderedKey === key && messageNodes.size <= state.messages.size) {
      const added = [...state.messages.values()].filter(message => !messageNodes.has(message.seq)).sort((a,b) => a.seq-b.seq);
      const last = messageOrder.at(-1) || 0;
      if (!added.length || added[0].seq > last) {
        let day = last ? messageNodes.get(last).day : "";
        const fragment = document.createDocumentFragment();
        for (const message of added) {
          if (messageDay(message) !== day) { day = messageDay(message); fragment.append(dayElement(message)); }
          const cached = {element:messageElement(message, animate),memberNames:key,mentioned:mentionRanges(message.text,operatorNames()).length>0,day:messageDay(message)};
          rememberMessage(message,cached); trackMessage(message,cached); fragment.append(cached.element);
        }
        $("messages").append(fragment);
        messageOrder.push(...added.map(message => message.seq));
        onTimelineChanged();
        if (!state.oldest) state.oldest = added[0]?.seq || 0;
        finishMessages();
        return;
      }
    }
    unreadCandidates.clear(); mentionMessages = [];
    const nodes = [];
    const messages = [...state.messages.values()].sort((a, b) => a.seq - b.seq);
    const memberNamesKey = renderingKey();
    let day = "";
    for (const message of messages) {
      const date = new Date(message.created_at);
      const nextDay = settingsUI.systemTime.day(date);
      if (nextDay !== day) {
        day = nextDay;
        nodes.push(dayElement(message, day));
      }
      let cached=messageNodes.get(message.seq);
      if(!cached){cached={element:messageElement(message, animate),memberNames:memberNamesKey};rememberMessage(message,cached);}
      const el=cached.element;
      cached.mentioned = mentionRanges(message.text,operatorNames()).length > 0;
      cached.day = day;
      trackMessage(message, cached);
      if (message.type === "event") {
        el.title = settingsUI.formatDate(message.created_at);
        nodes.push(el);
        continue;
      }
      const own = ownMessage(message);
      el.classList.toggle("own", own);
      if (message.author.kind !== "integration") el.querySelector(".author").textContent = authorName(message.author,message);
      if(message.author.kind==="agent")for(const selector of [".avatar",".author"])el.querySelector(selector).setAttribute("aria-label",`查看 ${authorName(message.author,message)} 的详情`);
      if(message.author.kind==="agent" && cached.memberNames!==memberNamesKey)renderAvatar(document,el.querySelector(".avatar"),{kind:"agent",id:message.author.id,name:authorName(message.author,message),...roomsUI.avatarOptions()});
      if (cached.memberNames !== memberNamesKey) {
        if (message.author.kind === "integration") {
          const presentation = platformMessages.present(message.source || {provider:message.author.id});
          el.querySelector(".author").textContent = presentation.title;
          renderAvatar(document,el.querySelector(".avatar"),{kind:"integration",id:message.author.id,provider:message.source?.provider || message.author.id,label:presentation.avatarLabel});
        }
        renderMessageContent(el.querySelector(".message-text"), message);
        cached.memberNames = memberNamesKey;
      }
      el.classList.toggle("mentioned", unreadMention(message.seq) && cached.mentioned && !own);
      el.querySelector("time").textContent=settingsUI.formatDate(message.created_at,{hour:"2-digit",minute:"2-digit"});
      el.querySelector("time").title=settingsUI.formatDate(message.created_at);
      if (message.reply_to) renderReference(message,el);
      nodes.push(el);
    }
    for(const seq of messageNodes.keys())if(!state.messages.has(seq))messageNodes.delete(seq);
    // Keep interaction rows attached during complete message reconciliation.
    reconcileTimeline(interactionNodes.size ? timelineNodes(messages) : nodes);
    onTimelineChanged();
    state.oldest = messages[0]?.seq || 0;
    messageOrder = messages.map(message => message.seq);
    renderedKey = memberNamesKey;
    finishMessages();
  }

  function firstVisible(top) {
    const order=collaborationNoticeTargets.size ? messageOrder.filter(seq=>!messageNodes.get(seq).element.hidden) : messageOrder;
    let lo = 0, hi = order.length;
    while (lo < hi) {
      const mid = (lo + hi) >>> 1;
      if (messageNodes.get(order[mid]).element.getBoundingClientRect().bottom <= top) lo = mid + 1;
      else hi = mid;
    }
    return order===messageOrder ? lo : lo===order.length ? messageOrder.length : messageOrder.indexOf(order[lo]);
  }

  function visibleMessages(top, bottom) {
    const result = [];
    for (let i = firstVisible(top); i < messageOrder.length; i++) {
      const seq = messageOrder[i];
      if(messageNodes.get(seq).element.hidden)continue;
      if (messageNodes.get(seq).element.getBoundingClientRect().top >= bottom) break;
      result.push(seq);
    }
    return result;
  }

  // One cancellable task owns both manual history and automatic review loading.
  // A cancelled response can finish in the transport, but can never commit nodes.
  function cancelHistory(text = "") {
    if (historyTask) historyTask.controller.abort();
    historyTask = null;
    $("history-progress").hidden = true;
    $("load-history").disabled = false;
    $("load-history").textContent = "加载更早消息";
    $("view-mention").disabled = false;
    if (text) notice("review-notice", text);
  }

  const yieldHistory = task => new Promise(resolve => {
    const signal = task.controller.signal;
    const finish = () => { signal.removeEventListener("abort",finish); resolve(); };
    signal.addEventListener("abort",finish,{once:true});
    if (signal.aborted) finish(); else requestAnimationFrame(finish);
  });
  const validHistory = task => historyTask === task && !task.controller.signal.aborted && currentView(task.version) &&
    task.visit === visit && task.key === readingKey() && task.cleared === state.clearedThrough;

  function positionReview(seq) {
    const target = messageNodes.get(seq)?.element;
    if (!target || !visit || seq <= state.clearedThrough) return;
    const current = visit;
    const id = ++positioningID;
    positioning = true;
    target.scrollIntoView({block:"center", behavior:"instant"});
    target.tabIndex = -1; target.focus({preventScroll:true});
    target.classList.remove("flash");
    requestAnimationFrame(() => requestAnimationFrame(() => {
      if (id !== positioningID) return;
      positioning = false;
      if (visit === current && messageNodes.get(seq)?.element === target) {
        target.classList.add("flash"); scheduleMessageViewing();
      }
    }));
  }

  function locateReview() {
    const seq = reviewTarget();
    if (!seq || historyTask) return;
    notice("review-notice", "");
    if (messageNodes.has(seq)) { positionReview(seq); return; }
    return loadHistory(seq);
  }

  async function insertHistory(task, messages) {
    const key = renderingKey(), built = new Map();
    let start = performance.now();
    for (const message of messages) {
      if (!validHistory(task)) return false;
      if (!messageNodes.has(message.seq)) built.set(message.seq, {
        element:messageElement(message), memberNames:key, mentioned:mentionRanges(message.text,operatorNames()).length>0, day:messageDay(message) });
      if (performance.now() - start >= 6) {
        await yieldHistory(task); start = performance.now();
      }
    }
    if (!validHistory(task)) return false;
    if (key !== renderingKey()) throw new Error("会话显示设置已变化，请重试。");
    const added = messages.filter(message => !messageNodes.has(message.seq));
    if (!added.length) throw new Error("历史分页没有前进，请重试。");
    const timeline = $("timeline"), top = timeline.getBoundingClientRect().top;
    const anchor = messageNodes.get(messageOrder[firstVisible(top)])?.element;
    const restore = retainScroll(timeline, anchor);
    viewingPaused = true;
    try {
      // Reuse the boundary day's existing divider, moving it before the new
      // prefix only in this short synchronous commit. Never rebuild old nodes.
      const fragment = document.createDocumentFragment();
      let day = "";
      for (const message of added) {
        const cached = built.get(message.seq);
        if (cached.day !== day) { day = cached.day; fragment.append(dayElement(message, day)); }
        state.messages.set(message.seq,message); rememberMessage(message,cached);
        trackMessage(message,cached); fragment.append(cached.element);
      }
      for (const message of added) refreshReferences(message.seq);
      $("messages").insertBefore(fragment, $("messages").firstChild);
      messageOrder = [...added.map(message => message.seq), ...messageOrder];
      state.oldest = messageOrder[0];
      // Moving the fixed new-message divider can also change height above us.
      renderDivider();
      restore();
      onTimelineChanged();
      finishMessages();
    } finally {
      requestAnimationFrame(() => { viewingPaused = false; scheduleMessageViewing(); });
    }
    return true;
  }

  async function loadHistory(target = null, fixedTarget = false) {
    if (historyTask || !state.info || !hasEarlierMessages()) return;
    const task = {controller:new AbortController(), version:runtime.viewVersion, key:readingKey(), visit,
      cleared:state.clearedThrough, info:{...state.info}, loaded:0, target};
    historyTask = task;
    $("load-history").disabled = true; $("load-history").textContent = "加载中…";
    $("view-mention").disabled = true;
    $("history-progress").hidden = false;
    $("cancel-history").textContent = target ? "取消定位" : "取消加载";
    notice("review-notice", "");
    try {
      do {
        $("history-status").textContent = `正在加载更早消息 · 已加载 ${task.loaded} 条`;
        const oldest = state.oldest;
        // If the target lands at the first node of a batch, fetch just the
        // missing preceding context without expanding a snapshot beyond 50.
        const after = Math.max(task.cleared, target && messageNodes.has(target) ? target-6 : oldest-51);
        const params = state.timelineStart === undefined ? {mode:"range", after, snapshot_seq:oldest-1}
          : {mode:"latest", latest:50, snapshot_seq:oldest-1};
        const read = await readPages(params, task.info, task.controller.signal);
        if (!validHistory(task) || read.clearedThrough < state.clearedThrough) return;
        if (read.clearedThrough > task.cleared) {
          applyClear(read.clearedThrough);
          renderMessages();
          void refresh();
          return;
        }
        if (!await insertHistory(task,read.messages)) return;
        task.loaded += read.messages.length;
        // Yield between bounded snapshots so input, cancellation and live polling
        // can run while the retained timeline remains continuous.
        await yieldHistory(task);
        if (!validHistory(task)) return;
        if (target && !fixedTarget && reviewTarget() !== target) {
          target = reviewTarget();
          if (!target) return;
        }
      } while (target && hasEarlierMessages() &&
        (!messageNodes.has(target) || state.oldest > Math.max(task.cleared+1,target-5)));
      if (target && validHistory(task)) {
        if (!messageNodes.has(target)) throw new Error("目标消息已不可用，请重新选择。");
        positionReview(target);
      }
    } catch (error) {
      if (validHistory(task)) notice("review-notice", `历史加载失败，再次点击可继续。${error.message}`);
    } finally {
      if (historyTask === task) cancelHistory();
    }
  }

  function applyClear(through) {
    if (through <= state.clearedThrough) return false;
    state.clearedThrough = through;
    filesUI?.observeMessages();
    runtime.forgetRoomView(state.info);
    if (historyTask) cancelHistory("历史已清空，请重新选择回看目标。");
    if (visit) {
      for (const seq of visit.remainingSeqs) if (seq <= through) visit.remainingSeqs.delete(seq);
      if (visit.observed) for (const seq of visit.observed) if (seq <= through) visit.observed.delete(seq);
      if (visit.dividerSeq <= through) { visit.dividerSeq = null; newDivider.remove(); }
    }
    for (const seq of state.messages.keys()) if (seq <= through) {
      const replyTo = state.messages.get(seq).reply_to;
      if (replyTo) { references.get(replyTo)?.delete(seq); if (!references.get(replyTo)?.size) references.delete(replyTo); }
      state.messages.delete(seq); messageNodes.get(seq)?.element.remove(); messageNodes.delete(seq); unreadCandidates.delete(seq);
    }
    for (const target of references.keys()) if (target <= through) refreshReferences(target);
    messageOrder = messageOrder.filter(seq => seq > through);
    mentionMessages = mentionMessages.filter(message => message.seq > through);
    state.oldest = messageOrder[0] || 0;
    const firstDay = messageNodes.get(state.oldest)?.day;
    for (const [day, divider] of dayNodes) if (!firstDay || day < firstDay) { divider.remove(); dayNodes.delete(day); }
    if (state.draft.replyTo && state.draft.replyTo <= through) clearReply();
    return true;
  }

  function beginReply(message) {
    if(state.draft.pending || !state.connected || discussionBusy()) return;
    state.draft.replyTo=message.seq;
    state.draft.replyAuthor=message.author.id;
    state.draft.replyLabel=displayText(message);
    renderReply();saveDraft();$("message-input").focus();
  }

  function renderReply() {
    const seq=state.draft.replyTo, message=state.messages.get(seq);
    const author=message?.author.id || state.draft.replyAuthor;
    $("reply-context").hidden=!seq;
    $("reply-author").textContent=author ? `引用 ${author === state.operator ? "你" : message ? authorName(message.author,message) : author} 的消息` : "引用消息";
    $("reply-sequence").textContent=seq ? `#${seq}` : "";
    $("reply-label").textContent=seq ? (message ? displayText(message) : state.draft.replyLabel || "原消息未载入").replace(/\s+/g," ").trim() : "";
    $("reply-preview").title=message ? "定位原消息" : "加载更早消息后可定位原文";
    $("reply-preview").setAttribute("aria-label",`定位引用的消息 #${seq}`);
  }

  async function locateMessage(seq) {
    if (!Number.isSafeInteger(seq) || seq <= state.clearedThrough) {
      notice("review-notice", "对应消息已清理；任务详情中仍保留执行报告。"); return;
    }
    if (historyTask) cancelHistory();
    if (messageNodes.has(seq)) { revealMessage(seq); return; }
    await loadHistory(seq, true);
    if (!messageNodes.has(seq)) notice("review-notice", "对应消息已不可用，可返回日历查看保存的报告。");
  }

  function revealMessage(seq) {
    const target=collaborationNoticeTargets.get(seq) || messageNodes.get(seq)?.element;
    if (!target) { $("load-history").focus(); return; }
    revealRow(target, requestAnimationFrame);
  }

  function saveDraft() {
    if (!state.info) return;
    state.draft.text = $("message-input").value;
    state.draft.mentions = mentionPicker.boundMentions();
    state.draft.replyLabel = $("reply-label").textContent;
    drafts.save(state.info, state.operator, state.draft);
  }

  function showDraft() {
    mentionPicker.close();
    attachmentsUI.activate(roomsUI.remoteConversation?.() && !roomsUI.selectedEntry()?.member_materials);
    $("message-input").value = state.draft.text || "";
    mentionPicker.renderText();
    renderReply();
    notice("send-error", state.draft.pending ? "有一条尚未确认的消息，重试保留原会话和服务身份。请先核对历史。" : "");
  }

  let emptyConversationKey = "";

  // Keep welcome content stable across polling and composer updates. In
  // particular, never show temporary room copy while a direct read is pending.
  let platformSuggestionKey="";
  function renderEmptyConversation(direct) {
    const availability = roomsUI.conversationAvailability();
    const retry = $("retry-room-open");
    retry.hidden = !availability?.retry;
    retry.textContent = availability?.pending ? "重试确认" : "重新连接";
    const history = roomsUI.failedDirect() && state.messages.size > 0;
    $("room-recovery").hidden = !availability || !history && !availability.retry && !availability.details;
    $("room-recovery-detail").textContent = history && availability
      ? (availability.message ? availability.title + "，" + availability.message : availability.title) : "";
    roomsUI.renderOpenDetails("room-recovery", availability?.details);
    const suggestions = $("direct-suggestions");
    const hidden = !!availability || !direct || !state.info || state.messages.size > 0;
    if (suggestions.hidden !== hidden) suggestions.hidden = hidden;
    const providers = roomsUI.remoteConversation?.() ? [] : (state.platformGuidance || []).filter(p=>p.allowed && p.onboarding);
    $("platform-suggestions").hidden = !!availability || !state.managed || !state.info || state.messages.size > 0 || !providers.length;
    const capabilityKey=JSON.stringify(providers);
    if (platformSuggestionKey!==capabilityKey) {
      platformSuggestionKey=capabilityKey;
      $("platform-suggestion-actions").replaceChildren(...providers.map(p=>{
        const button=document.createElement("button");button.id=`onboard-${p.provider}`;button.type="button";button.className="secondary-button button-compact";button.textContent=p.onboarding.label;
        button.addEventListener("click",()=>{
          if (!(state.platformGuidance || []).some(current=>current.provider===p.provider && current.allowed && current.onboarding?.request===p.onboarding.request)) return;
          if (!state.managed || !state.info || !state.connected || $("message-input").readOnly || state.draft.pending || state.draft.sending || discussionBusy()) return;
          if ($("message-input").value.trim() || state.draft.attachments?.length || state.draft.replyTo) {
            notice("send-error", "输入框中还有未发送的内容，请先发送或清空后再接入平台。");$("message-input").focus();return;
          }
          $("message-input").value=p.onboarding.request;saveDraft();composerState();$("compose").requestSubmit();
        });return button;
      }));
      $("platform-suggestions-hint").textContent=providers.map(p=>`${p.label}：${p.summary}`).join(" ");
    }
    const key = JSON.stringify([direct, !!state.info, availability]);
    if (key === emptyConversationKey) return;
    emptyConversationKey = key;
    const icon = $("empty-conversation-icon");
    icon.hidden = direct || !state.info;
    if (!icon.hidden) icon.textContent = "#";
    $("empty").querySelector("h2").textContent = availability ? availability.title : !state.info ? "开始一个新任务"
      : direct ? "想先处理什么？" : roomsUI.selectedEntry()?.collaboration ? "与负责人沟通" : "从一条消息开始";
    $("empty").querySelector("p").textContent = availability ? availability.message : !state.info ? "从左侧新建私信与助理交流，或新建房间与团队协作。"
      : direct ? "告诉我你想处理的事，也可以粘贴一段内容。" : roomsUI.selectedEntry()?.collaboration ? "在主对话补充整体要求；针对执行者的补充请打开任务详情。" : "发送任务或想法，让房间里的 Agent 一起参与。";
  }

  function renderConversation() {
    const direct = roomsUI.isDirect(), type = roomsUI.conversationType(), name = roomsUI.roomName();
    renderEmptyConversation(direct);
    $("conversation").setAttribute("aria-label", `${type}消息`);
    $("member-rail").setAttribute("aria-label", direct ? "助理详情" : "房间详情");
    $("member-sidebar").setAttribute("aria-label", direct ? "助理详情" : "房间成员");
    $("policy-empty").textContent = `可以在${direct ? "私信" : "房间"}中告诉 Agent 今后应如何处理。`;
    const recipient = state.draft.planTasks ? (direct ? "描述要拆分的任务，或说明如何修改已有计划" : "描述要拆分的任务，或指明参考方案")
      : roomsUI.selectedEntry()?.collaboration ? "发给负责人：输入消息" : `发送给 ${name || (direct ? "个人助理" : "会话")}`;
    $("message-input").placeholder = recipient;
    $("message-input-label").textContent = recipient;
    $("rename-room").title = `修改${type}名称`;
    $("rename-form").setAttribute("aria-label", `修改${type}名称`);
    $("rename-room-name").setAttribute("aria-label", `${type}名称`);
    $("room-detail-name").textContent = name;
    $("room-title-count").textContent = `(${membersUI.participantCount()})`;
    $("room-title-count").hidden = direct || !state.info || !state.membersReady && !state.messagePreview && !state.members.length;
    $("room-details").hidden = direct;
    $("room-members-heading").hidden = direct;
    $("restart-discussion").title = direct ? "重新开始私信，清空消息并重置助理会话" : "重新开始房间讨论";
    membersUI.renderRosterControls();
    if (direct) $("add-form").hidden = true;
  }

  function draftBlocked(text) {
    // A planning request needs visible user text as its source, even with images.
    return (!text.trim() && (state.draft.planTasks || !state.draft.attachments?.length)) || !!attachmentsUI.blockReason();
  }

  function composerState() {
    refreshBrowserRetry();
    renderConversation();
    settingsUI.renderSettingsNavigation();
    const namedRoom = state.catalog?.rooms.find(room => room.room_instance === state.info?.room_instance);
    $("rename-room").setAttribute("aria-label", namedRoom ? `${namedRoom.name}，修改${roomsUI.conversationType()}名称` : $("room-name").textContent);
    $("rename-room").disabled = roomsUI.isDirect() || !state.managed || !state.catalogConnected || discussionBusy() || !!state.catalog?.write_error || namedRoom?.status !== "ready" || roomsUI.renameSending;
    $("save-room-name").disabled = $("rename-room").disabled || !roomsUI.renameTarget;
    $("rename-room-name").disabled = roomsUI.renameSending;
    $("save-room-name").textContent = roomsUI.renameSending ? "保存中…" : "保存";
    membersUI.renderExecutionHint();
    $("message-input").disabled = !state.info || roomsUI.failedDirect();
    $("message-input").readOnly = !!state.draft.pending || discussionBusy();
    mentionPicker.refresh();
    $("plan-tasks").hidden = !canPlanTasks(state, roomsUI) || !!state.draft.planTasks;
    $("plan-tasks").disabled = !state.info || !state.connected || !!state.draft.pending || discussionBusy();
    $("cancel-plan-tasks").hidden = !state.draft.planTasks;
    $("cancel-plan-tasks").disabled = !!state.draft.pending || discussionBusy();
    $("send").disabled = !!state.authenticationUnavailable || !state.connected || state.draft.sending || discussionBusy() ||
      !state.draft.pending && draftBlocked($("message-input").value);
    $("cancel-reply").disabled=!!state.draft.pending;
    $("discard-send").hidden = !state.draft.pending || state.draft.sending;
    $("restart-discussion").disabled = !!state.authenticationUnavailable || !state.connected || workspaceUI.workspaceBusy() || roomsUI.managementBusy() || state.draft.restartStarting || state.restart?.status === "running" || !!state.draft.pending || state.draft.sending;
    $("restart-discussion").textContent = state.draft.restartStarting || state.restart?.status === "running" ? "重新开始中…" : state.draft.restartRequest ? "核对并重试" : "重新开始";
    if (!state.managed) $("toggle-add").disabled = !state.connected || discussionBusy();
    $("add-member").disabled = !state.connected || !state.profiles.length || discussionBusy();
    $("compose-more").hidden = !!roomsUI.remoteConversation?.() && !roomsUI.selectedEntry()?.member_materials;
    renderRestart(); workspaceUI.renderWorkspace(); attachmentsUI.render(); composerActions.render(); syncComposerLayout();
  }

  function syncComposerLayout() {
    const input = $("message-input");
    const hasMessage = !!input.value.trim() || !!state.draft.attachments?.length || !!state.draft.pending || !!state.draft.sending;
    $("compose").classList.toggle("has-message", hasMessage);
    const sendLabel = state.draft.sending ? "发送中…" : state.draft.pending ? "重试发送" : "发送";
    $("send").setAttribute("aria-label", sendLabel);
    $("send").setAttribute("aria-busy", String(!!state.draft.sending));
    sendIconPath.setAttribute("d", state.draft.sending ? "M20 12a8 8 0 1 1-5-7.4"
      : state.draft.pending ? "M20 11a8 8 0 1 0-2.3 6.7M20 4v7h-7" : "M12 19V5M5 12l7-7 7 7");
    $("send").replaceChildren(sendIcon);
    const atBottom = nearBottom(), previousHeight = input.getBoundingClientRect().height;
    input.rows = 1;
    input.style.setProperty("height", "auto");
    input.style.setProperty("height", `${input.scrollHeight}px`);
    if (atBottom && input.getBoundingClientRect().height !== previousHeight) bottom();
    mentionPicker.renderText();
  }

  function clearReply() {
    state.draft.replyTo = 0;
    state.draft.replyAuthor = "";
    state.draft.replyLabel = "";
    renderReply();
    saveDraft();
  }

  function resetRestartNotice() { restartNoticeID = ""; restartNoticeExpires = 0; }

  function resetMessageNodes() {
    cancelHistory(); renderedKey = null; messageOrder = []; refreshBrowserRetry(); messageNodes.clear(); dayNodes.clear(); references.clear(); unreadCandidates.clear(); mentionMessages = [];
    for (const row of interactionNodes.values()) row.element.remove();
    interactionNodes.clear();
    collaborationNoticeTargets.clear();
  }

  // UTC strings retain nanoseconds so steps created in one millisecond sort exactly.
  function interactionInstant(value) {
    const date=new Date(value);
    if(!Number.isFinite(date.getTime()))return "";
    const fraction=(String(value).match(/\.(\d+)/)?.[1] || "").padEnd(9,"0").slice(0,9);
    return `${date.toISOString().slice(0,19)}.${fraction}Z`;
  }

  function reconcileTimeline(nodes) {
    // Remove obsolete dividers first. Otherwise positional reconciliation moves
    // every following live row ahead of them, detaching focused form controls.
    const retained=new Set(nodes),parent=$("messages");
    for(const child of [...parent.children])if(!retained.has(child))child.remove();
    reconcileChildren(parent,nodes);
  }

  function timelineNodes(messages) {
    const rows=[...interactionNodes.values()].filter(row=>interactionVisible(row.entry,messages))
      .sort((a,b)=>interactionInstant(a.entry.createdAt).localeCompare(interactionInstant(b.entry.createdAt)) || a.entry.id.localeCompare(b.entry.id));
    const merged=messages.map(message=>({element:messageNodes.get(message.seq)?.element,created_at:message.created_at,seq:message.seq}));
    for(const row of rows) {
      const entry=row.entry,time=interactionInstant(entry.createdAt);
      const index=merged.findIndex(item=>item.seq>entry.sourceSeq && interactionInstant(item.created_at)>=time);
      const item={element:row.element,created_at:entry.createdAt};
      if(index<0)merged.push(item);else merged.splice(index,0,item);
    }
    const nodes=[];let day="";
    const dividerTarget=visit?.dividerSeq && (collaborationNoticeTargets.get(visit.dividerSeq) || messageNodes.get(visit.dividerSeq)?.element);
    for(const item of merged) {
      if(messageDay(item)!==day){day=messageDay(item);nodes.push(dayElement(item,day));}
      if(item.element===dividerTarget)nodes.push(newDivider);
      if(item.element)nodes.push(item.element);
    }
    return nodes;
  }

  function interactionVisible(entry,messages) {
    const time=interactionInstant(entry.createdAt);
    return messages.length && entry.sourceSeq>state.clearedThrough && time &&
      (state.messages.has(entry.sourceSeq) || time>=interactionInstant(messages[0].created_at));
  }

  // Row metadata and saved guidance cross this boundary. Cards stay with the coordinator.
  function renderInteractionMessages(entries) {
    collaborationNoticeTargets.clear();
    const hosts=new Map(),visible=new Set(),messages=[...state.messages.values()].sort((a,b)=>a.seq-b.seq);
    for (const message of messages) if (["collaboration_action_required", "collaboration_attention_fallback"].includes(message.event?.event_type)) {
      const element=messageNodes.get(message.seq)?.element;
      if(element){element.hidden=false;element.querySelector(".message-text").hidden=false;}
    }
    if(!entries.length && !interactionNodes.size)return hosts;
    const key=renderingKey();
    for(const entry of entries) {
      if(!interactionVisible(entry,messages))continue;
      if(entry.sourceAttached) {
        // The backend selects the real Lead reply or necessary fallback. The
        // original notice remains an internal receipt, never a synthetic member.
        const companion=entry.companionSeq && state.messages.get(entry.companionSeq);
        const paired=companion?.author.kind==='agent' && companion.author.id===entry.agentID && companion.author_membership_id===entry.membershipID;
        const displaySeq=paired?entry.companionSeq:entry.sourceSeq;
        const original=messageNodes.get(displaySeq)?.element;
        const host=original?.querySelector(".message-interactions");
        if(host && entry.noticeSeq) {
          const anchor=(paired && companion.reply_to) || entry.replyToSeq || entry.noticeSeq;
          collaborationNoticeTargets.set(entry.noticeSeq,original);
          collaborationNoticeTargets.set(anchor,original);
          for(const message of messages) if(message.seq!==displaySeq && (message.seq===entry.noticeSeq || message.event?.event_type==="collaboration_attention_fallback" && (message.seq===entry.sourceSeq || message.event.source_seq===entry.noticeSeq || message.event.related_seqs?.includes(entry.noticeSeq)))) {
            messageNodes.get(message.seq).element.hidden=true;
            collaborationNoticeTargets.set(message.seq,original);
          }
          refreshReferences(anchor);
        }
        if(host)hosts.set(entry.id,host);
        continue;
      }
      const message={author:{kind:"agent",id:entry.agentID},author_membership_id:entry.membershipID,text:entry.message || "",created_at:entry.createdAt};
      let row=interactionNodes.get(entry.id);
      if(!row){row={element:messageElement(message,false,entry.id)};interactionNodes.set(entry.id,row);}
      row.entry=entry;
      if(row.message!==message.text || row.key!==key) {
        renderMessageBody(row.element.querySelector(".message-text"),message.text,state.operator,messageOptions(message));
        row.message=message.text;
      }
      if(row.key!==key) {
        row.element.querySelector(".author").textContent=authorName(message.author,message);
        renderAvatar(document,row.element.querySelector(".avatar"),{kind:"agent",id:entry.agentID,name:authorName(message.author,message),...roomsUI.avatarOptions()});
        const clock=row.element.querySelector("time");clock.textContent=settingsUI.formatDate(entry.createdAt,{hour:"2-digit",minute:"2-digit"});clock.title=settingsUI.formatDate(entry.createdAt);row.key=key;
      }
      visible.add(entry.id);hosts.set(entry.id,row.element.querySelector(".message-interactions"));
    }
    for(const [id,row] of interactionNodes)if(!visible.has(id)){row.element.remove();interactionNodes.delete(id);}
    reconcileTimeline(timelineNodes(messages));
    renderDivider();
    scheduleMessageViewing();
    return hosts;
  }

  function mount() {
    $("direct-suggestions").addEventListener("click", event => {
      const suggestion = event.target.closest?.("[data-suggestion]");
      if (!suggestion || !roomsUI.isDirect() || !state.info || $("message-input").readOnly || state.draft.pending) return;
      $("message-input").value = suggestion.dataset.suggestion; saveDraft(); composerState(); $("message-input").focus();
    });

    $("view-mention").addEventListener("click", () => locateReview());
    $("cancel-history").addEventListener("click", () => cancelHistory("已取消定位；再次点击可继续。"));

    $("restart-discussion").addEventListener("click", async () => {
      if ($("restart-discussion").disabled) return;
      const info = state.info, operator = state.operator, draft = state.draft, version = runtime.viewVersion;
      if (!draft.restartRequest && !await confirmAction({ title:roomsUI.isDirect() ? "重新开始私信？" : "重新开始房间讨论？", message:roomsUI.isDirect() ? "将停止助理当前的执行，清空消息并重置助理上下文。工作目录中的文件保留。" : "将停止所有 Agent 当前的执行，清空消息并重置 Agent 上下文。成员、角色和工作目录中的文件保留，回合预算不重置。", confirmLabel:"重新开始" })) return;
      if (!currentView(version) || state.draft !== draft || state.operator !== operator || $("restart-discussion").disabled) return;
      draft.restartRequest ||= { id: randomUUID().replaceAll("-", ""), info, previous_id: state.restart?.id || "" };
      restartNoticeID = draft.restartRequest.id; restartNoticeExpires = 0;
      draft.restartStarting = true; draft.restartError = ""; saveDraft();
      composerState(); membersUI.renderMembers(); roomsUI.renderCreateSelection(); roomsUI.renderRooms();
      try {
        const result = await rpc("/v1/discussion/restart", { restart_id: draft.restartRequest.id,
          previous_restart_id: draft.restartRequest.previous_id || "" }, draft.restartRequest.info);
        draft.restartRequest = null;
        if (currentView(version)) { state.restart = result; clearReply(); }
      } catch (error) {
        if (["request", "identity", "conflict", "busy"].includes(error.code)) draft.restartRequest = null;
        draft.restartError = `重新开始未确认，请同步状态或用原请求重试。${error.message}`;
      } finally {
        draft.restartStarting = false; drafts.save(info, operator, draft);
        await refresh(); composerState(); membersUI.renderMembers(); roomsUI.renderCreateSelection();
      }
    });

    function selectPlanning(enabled) {
      const action = $(enabled ? "plan-tasks" : "cancel-plan-tasks");
      if (action.hidden || action.disabled) return;
      composerActions.close();
      state.draft.planTasks = enabled;
      saveDraft();
      composerState();
      $("message-input").focus();
    }
    $("plan-tasks").addEventListener("click", () => selectPlanning(true));
    $("cancel-plan-tasks").addEventListener("click", () => selectPlanning(false));

    $("compose").addEventListener("submit", async (event) => {
      event.preventDefault();
      if (composing || state.draft.sending || discussionBusy() || !state.connected) return;
      const text = $("message-input").value;
      if (!state.draft.pending && draftBlocked(text)) return;
      if (!state.draft.pending && new TextEncoder().encode(text).length > 16384) {
        notice("send-error", "消息过长，请控制在 16 KiB 内。"); return;
      }
      const info = state.info, operator = state.operator, draft = state.draft, version = runtime.viewVersion;
      draft.pending ||= { text, plan_tasks:draft.planTasks === true, attachments:(draft.attachments || []).map(({id}) => ({id})), mentions:mentionPicker.boundMentions(), client_message_id: randomUUID(), reply_to: draft.replyTo, info:{...info}, operator };
      saveDraft(); draft.sending = true;
      composerState(); notice("send-error", "");
      try {
        const pending = draft.pending;
        const receipt = await rpc("/v1/send", { text: pending.text, client_message_id: pending.client_message_id,
          ...(pending.plan_tasks === true ? {plan_tasks:true} : {}), reply_to: pending.reply_to, ...(pending.attachments?.length ? {attachments:pending.attachments} : {}), mentions:pending.mentions || [], caller: { kind: "human", id: pending.operator } }, pending.info);
        draft.pending = null; draft.planTasks = false; attachmentsUI.clear(draft); draft.text = ""; draft.mentions=[]; draft.replyTo = 0; draft.replyLabel = ""; draft.replyAuthor = "";
        drafts.save(info, operator, draft);
        if (state.draft === draft) showDraft();
        if (currentView(version)) {
          $("send-success").textContent = `消息 #${receipt.seq} 已发送`;
          await refresh(); if (currentView(version)) bottom();
        }
      } catch (error) {
        if (currentView(version)) notice("send-error", error.code === "identity"
          ? "原发送身份已失效。请先核对本会话历史，再放弃重试；不会自动换用新身份发送。"
          : `未确认发送成功，重试保留原会话身份与消息 ID。${error.message}`);
      } finally {
        draft.sending = false;
        if (currentView(version)) { composerState(); $("message-input").focus(); }
      }
    });

    $("discard-send").addEventListener("click", () => {
      state.draft.pending = null; saveDraft(); composerState();
      notice("send-error", "已放弃重试。原消息可能已提交，请先查看消息记录，再决定是否重新发送。");
    });

    composerActions.mount();
    attachmentsUI.mount();
    mentionPicker.mount();
    if (typeof ResizeObserver !== "undefined") new ResizeObserver(mentionPicker.renderText).observe($("message-input"));
    $("message-input").addEventListener("input", () => { saveDraft(); composerState(); });
    window.addEventListener("resize", syncComposerLayout);

    $("message-input").addEventListener("compositionstart", () => { composing = true; });
    $("message-input").addEventListener("compositionend", () => { composing = false; compositionEnded = performance.now(); saveDraft(); });
    $("message-input").addEventListener("keydown", (event) => {
      if (composing || event.isComposing || event.keyCode === 229 || event.key === "Enter" && performance.now() - compositionEnded < 50) return;
      if (mentionPicker.keydown(event)) return;
      // IME confirmation (including browsers reporting keyCode 229) never sends.
      if (event.key !== "Enter" || event.isComposing || event.keyCode === 229 || event.altKey) return;
      if (event.ctrlKey || event.metaKey) {
        event.preventDefault();
        const input = $("message-input");
        if (input.disabled || input.readOnly) return;
        input.setRangeText("\n", input.selectionStart, input.selectionEnd, "end");
        saveDraft(); composerState();
      } else if (!event.shiftKey) {
        event.preventDefault();
        if (!event.repeat && !$("send").disabled) $("compose").requestSubmit();
      }
    });

    $("cancel-reply").addEventListener("click", () => { if (!state.draft.pending) { clearReply(); $("message-input").focus(); } });
    $("reply-preview").addEventListener("click", () => revealMessage(state.draft.replyTo));

    $("jump-latest").addEventListener("click", () => {
      bottom();
      confirmOpened();
      if (readingActive() && state.connected && !discussionBusy() && visit?.opened) humanRead.openThrough(state.lastSeq);
      scheduleMessageViewing();
    });

    $("timeline").addEventListener("scroll", () => {
      if (nearBottom()) {
        $("jump-latest").hidden = true;
        if (!positioning && visit?.opened && readingActive() && state.connected && !discussionBusy()) humanRead.openThrough(state.lastSeq);
      }
      renderMentionNotice();
      scheduleMessageViewing();
    });

    $("timeline").addEventListener("load", scheduleMessageViewing, true);

    window.addEventListener("resize", scheduleMessageViewing);

    window.visualViewport?.addEventListener("resize", scheduleMessageViewing);
    window.visualViewport?.addEventListener("scroll", scheduleMessageViewing);

    window.addEventListener("scroll", scheduleMessageViewing, { passive: true });

    window.addEventListener("focus", updateMessageViewing);

    if (typeof ResizeObserver !== "undefined") new ResizeObserver(scheduleMessageViewing).observe($("timeline"));

    $("load-history").addEventListener("click", () => loadHistory());
  }

  return {
    mount,
    resetRestartNotice,
    resetMessageNodes,
    renderInteractionMessages,
    locateMessage,
    renderMessages,
    hasMemberMention,
    replaceMessages,
    composerState,
    beginReply,
    nearBottom,
    capturePosition,
    preserveReadingPosition,
    restorePosition,
    saveDraft,
    resetReadingContext,
    pollHumanRead,
    conversationVisibilityChanged,
    leaveConversation,
    messagesRead,
    humanReadSummary: humanRead.summary,
    closeComposerMenu:(focus = true) => composerActions.close(focus),
    drafts,
    showDraft,
    readPages,
    applyClear,
    bottom,
    renderMentionNotice,
    updateMessageViewing,
    scheduleMessageViewing
  };
}
