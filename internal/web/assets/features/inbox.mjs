import { resolveAgentName } from "../agent-names.mjs";
import { isSessionRecovering, memberExecutionMessage } from "../member-execution.mjs";
import { createNavigationIcon } from "../icons.mjs";

// Member Inbox snapshots, pagination and retained reading position.
export function createInbox({ env, settingsUI, notificationsUI, runtime, membersUI, policyUI, platformMessages }) {
  const { document, window, renderMessageBody } = env;
  const { state, $, rpc } = runtime;

  let inboxView = null;
  let disclosureID = 0;
  const disclosures = new WeakMap();
  const entryKey = entry => JSON.stringify([entry.partition || "", entry.seq]);
  let menuOpened = false;

  function closeInboxMenu(restoreFocus = false) {
    if (!menuOpened) return;
    menuOpened = false;
    $("inbox-menu").hidePopover?.(); $("inbox-menu").hidden = true;
    $("inbox-more").setAttribute("aria-expanded", "false");
    if (restoreFocus) $("inbox-more").focus({preventScroll:true});
  }

  function inboxMenuItems() {
    return [$("inbox-menu-reload"), $("inbox-menu-latest"), $("inbox-toggle-all")]
      .filter(button => !button.disabled && window.getComputedStyle(button).display !== "none");
  }

  function positionInboxMenu() {
    if (!menuOpened) return;
    const menu = $("inbox-menu"), trigger = $("inbox-more");
    const anchor = trigger.getBoundingClientRect(), rect = menu.getBoundingClientRect();
    menu.style.setProperty("left", `${Math.max(12, Math.min(anchor.left, window.innerWidth - rect.width - 12))}px`);
    menu.style.setProperty("top", `${anchor.bottom + 6 + rect.height <= window.innerHeight - 12 ? anchor.bottom + 6 : Math.max(12, anchor.top - rect.height - 6)}px`);
  }

  function openInboxMenu(last = false) {
    if (!inboxCurrent(inboxView)) return;
    menuOpened = true; $("inbox-menu").hidden = false; $("inbox-menu").showPopover?.();
    $("inbox-more").setAttribute("aria-expanded", "true"); positionInboxMenu();
    (last ? inboxMenuItems().at(-1) : inboxMenuItems()[0])?.focus({preventScroll:true});
  }

  function createInboxDisclosure(section, view, entry, label, preview = "") {
    const key = entryKey(entry), disclosure = view.disclosure;
    const title = document.createElement("h3"); title.className = "inbox-sender";
    const button = document.createElement("button"); button.type = "button"; button.className = "inbox-entry-toggle";
    button.dataset.preview = String(!!preview);
    const text = document.createElement("span"); text.className = "inbox-entry-label"; text.textContent = label; text.title = label;
    button.append(createNavigationIcon(document), text); title.append(button);
    if (preview) {
      const summary = document.createElement("span"); summary.className = "inbox-entry-preview";
      summary.textContent = "：" + preview; summary.title = preview; button.append(summary);
    }
    const content = document.createElement("div"); content.className = "inbox-entry-content";
    content.id = `inbox-entry-content-${++disclosureID}`;
    button.setAttribute("aria-controls", content.id);
    const update = expanded => {
      button.setAttribute("aria-expanded", String(expanded));
      section.dataset.expanded = String(expanded);
      button.title = expanded ? "收起内容" : "展开内容";
      button.setAttribute("aria-label", `${button.title}：${label}${!expanded && preview ? "：" + preview : ""}`);
      content.hidden = !expanded;
    };
    const sync = () => update(disclosure.overrides.get(key) ?? disclosure.defaultExpanded);
    sync();
    disclosures.set(section, {button, sync});
    button.addEventListener("click", () => {
      const expanded = content.hidden;
      if (expanded === disclosure.defaultExpanded) disclosure.overrides.delete(key);
      else disclosure.overrides.set(key, expanded);
      update(expanded);
      renderInboxBulkControls(inboxView);
    });
    return {title, content};
  }

  function renderInboxBulkControls(view) {
    const rows = [...$("inbox-entries").children].map(row => disclosures.get(row)).filter(Boolean);
    const expanded = rows.filter(row => row.button.getAttribute("aria-expanded") === "true").length;
    const expandAll = rows.length > 0 && !expanded, label = expandAll ? "全部展开" : "全部收起";
    const description = `${expandAll ? "展开" : "收起"}全部通知，后续翻页沿用此状态`;
    $("inbox-toggle-all").textContent = label;
    for (const id of ["inbox-toggle-all", "inbox-toggle-all-inline"]) {
      const button = $(id);
      button.dataset.action = expandAll ? "expand" : "collapse";
      if (id === "inbox-toggle-all-inline") button.dataset.tooltip = label;
      else button.title = description;
      button.setAttribute("aria-label", description);
      button.disabled = !rows.length || !!view?.loading;
    }
  }

  function setInboxExpanded(expanded) {
    if (!inboxCurrent(inboxView) || inboxView.loading) return;
    inboxView.disclosure.defaultExpanded = expanded;
    inboxView.disclosure.overrides.clear();
    syncInboxDisclosures();
    renderInboxBulkControls(inboxView);
  }

  function syncInboxDisclosures() {
    for (const row of $("inbox-entries").children) disclosures.get(row)?.sync();
  }

  function inboxExternalLink(label, address) {
    let url;
    try { url = new URL(address); } catch { return null; }
    if (!["https:","http:"].includes(url.protocol) || url.username || url.password) return null;
    const link = document.createElement("a"); link.textContent = label; link.href = url.href;
    link.target = "_blank"; link.rel = "noopener noreferrer";
    return link;
  }

  function renderInboxTaskEvent(entry, view) {
    const section = document.createElement("section"); section.className = "activity-section";
    section.dataset.inboxSeq = String(entry.seq);
    const heading = document.createElement("header"); heading.className = "inbox-entry-header";
    const seq = document.createElement("span"); seq.className = "inbox-entry-seq"; seq.textContent = `#${entry.seq}`;
    const kind = document.createElement("span"); kind.className = "inbox-channel"; kind.textContent = "内部事件";
    const event = entry.task_event;
    const time = document.createElement("time"), date = new Date(event?.created_at || entry.received_at);
    if (Number.isFinite(date.getTime())) {
      time.dateTime = date.toISOString();
      settingsUI.bindSystemTime(time, () => { time.textContent = settingsUI.formatDate(date, {month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit"}); time.title = settingsUI.formatDate(date); });
    }
    heading.append(seq, kind, time); section.append(heading);
    const label = {operation_completed:"操作结果已保存", operation_failed:"操作失败", user_selection:"用户选择已保存"}[event?.event_type] || "无法识别的事件";
    const {title, content} = createInboxDisclosure(section, view, entry, label);
    section.append(title, content);
    const body = document.createElement("p"); body.className = "quiet";
    body.textContent = "供 Agent 接续处理；收到或消费此事件不代表原需求已完成。"; content.append(body);
    if (event) {
      const details = document.createElement("details"); details.className = "inbox-source-details";
      const summary = document.createElement("summary"); summary.textContent = "事件详情";
      const fields = document.createElement("dl"); fields.className = "inbox-source-fields";
      for (const [label, value] of [["操作", event.operation_id], ["结果版本", event.result_version], ["原请求", event.source_seq && `#${event.source_seq}`], ["结果引用", event.result_ref], ["事件", event.event_id]]) {
        const key = document.createElement("dt"), text = document.createElement("dd");
        key.textContent = label; text.textContent = value == null ? "" : String(value); fields.append(key, text);
      }
      details.append(summary, fields); content.append(details);
    }
    return section;
  }

  function inboxSourceDetails(entry) {
    const item = entry.item, source = entry.source || {};
    const details = document.createElement("details"); details.className = "inbox-source-details";
    const summary = document.createElement("summary"); summary.textContent = "来源详情";
    const metadata = document.createElement("dl"); metadata.className = "inbox-source-fields";
    const add = (label, value, namespace) => {
      if (!value) return;
      const key = document.createElement("dt"), text = document.createElement("dd");
      key.textContent = label; text.textContent = value;
      if (namespace) text.title = namespace;
      metadata.append(key,text);
      return text;
    };
    const id = (label, value) => add(label, value?.value, value?.namespace);
    const date = value => value && new Date(value).getTime() > 0 ? settingsUI.formatDate(value) : "";
    add("平台",item.provider); add("频道",item.channel); add("类型",item.type);
    if (platformMessages.present(item).unavailable) add("展示","平台展示适配未提供，保留已保存内容");
    add("实例",item.instance); id("来源租户",item.tenant); id("接收账号租户",item.receiver?.tenant);
    add("项目",item.project); add("项目 ID",item.project_id && String(item.project_id));
    add("会话",item.conversation?.name); id("会话 ID",item.conversation?.id);
    if (item.sender) add("发送者",platformMessages.participant(item,item.sender));
    if (entry.origin?.kind === "agent") add("代发",`Agent ${resolveAgentName(state.members,entry.origin.agent_id)} · ${entry.origin.status}`);
    if (entry.origin?.uncertain_send) add("发送状态","该会话有结果未确定的代发动作；仅作进展上下文");
    if (item.context_only) add("用途","进展上下文，不触发新的自动回复或待办");
    if (entry.automatic_admission) {
      const admission = entry.automatic_admission;
      const reasons = {self_excluded:"本人自聊历史，已排除；需要办理时请在会话中提出",relationship_pending:"会话关系待核验，暂不作为 Agent 输入"};
      add("自动处理",reasons[admission.reason_code] || (!admission.verified ? "来源证据待核验，暂不作为 Agent 输入" : admission.decision === "excluded" ? "已排除自动处理，历史记录保留" : "可自动处理"));
    }
    id("发送者 ID",item.sender?.id); id("接收账号 ID",item.receiver?.id);
    for (const [label,value] of [["消息时间",item.created_at],["接收时间",entry.received_at]]) {
      const element=add(label,date(value));
      if(element)settingsUI.bindSystemTime(element,()=>{element.textContent=date(value);});
    }
    id("消息 ID",item.message_id); id("回复消息",item.reply_to); id("根消息",item.root_id); id("话题 ID",item.thread_id);
    if (item.mentions?.length) add("提及",item.mentions.map(at => `${at.all ? "@所有人" : "@" + platformMessages.participant(item,at)}${at.id?.value ? `（${at.id.value}）` : ""}`).join("、"));
    if (item.attachments?.length) add("附件",item.attachments.map(a => `${a.type} · ${a.reference} · ${a.status === "not_read" ? "未读取" : a.status}`).join("\n"));
    const statuses = {not_checked:"尚未解析",resolved:"已核实",partial:"部分核实",unavailable:"暂不可读",unsupported:"暂不支持",mismatch:"来源不匹配"};
    add("来源状态",source.status && (statuses[source.status] || source.status));
    add("原因",source.reason || source.reason_code);
    add("来源引用",source.source_ref); add("来源版本",source.source_version && String(source.source_version));
    add("对象引用",source.object_ref); add("目标引用",source.target_ref);
    if (item.structured === false) add("结构化信息","历史通知，仅保留已知信息；缺失字段未补全");
    if(entry.notification_source){
      const settings=document.createElement("button");settings.type="button";settings.className="text-button";settings.textContent="查看通知来源设置";
      settings.addEventListener("click",()=>notificationsUI.openNotificationMessage(settings,entry.notification_source));details.append(settings);
    }
    details.append(summary,metadata); return details;
  }

  function inboxCurrent(view) {
    return view && inboxView === view && state.info?.room_id === view.info.room_id && state.info?.room_instance === view.info.room_instance && state.info?.service_epoch === view.info.service_epoch && membersUI.selectedAgent()?.agent_id === view.member.agent_id && membersUI.selectedAgent()?.membership_id === view.member.membership_id && membersUI.agentTab === "inbox" && $("activity-dialog").open;
  }

  function renderInboxStatus(view) {
    if (!inboxCurrent(view)) return;
    const status = view.status;
    const newer = view.page && (status?.history
      ? status.history.latest !== view.page.history?.latest
      : status?.latest_seq > view.page.snapshot_seq);
    let label = newer ? "收到新通知" : view.page ? "暂无通知" : "通知";
    if (status) {
      const summary = status.shared ? `私有 ${status.retained_entries} 条 · 共享 ${status.shared.records} 条（待阅读 ${status.shared.pending} 条）` : `保留 ${status.retained_entries} 条`;
      if (view.page?.entries.length) label = status.shared ? summary : `${status.retained_entries} 条`;
      $("inbox-status").title = `${summary}\n只读预览，不推进 Agent 消费进度。\n占用 ${status.bytes} / ${status.limits.bytes} 字节` +
        (status.history ? "" : ` · 最新序号 #${status.latest_seq} · 已清理至 #${status.expired_through}`);
    }
    $("inbox-status").textContent = label;
    $("inbox-latest").textContent = newer ? "有更新" : "最新";
    $("inbox-latest").dataset.newer = String(!!newer);
    $("inbox-latest").title = newer ? "有新记录，点击跳到最新" : "跳到最新记录";
    $("inbox-latest").setAttribute("aria-label", $("inbox-latest").title);
    $("inbox-notice").textContent = [view.error || view.syncError || view.notice || ((status?.expired_through || status?.history?.reclaimed) ? "旧通知正文已过期清理，跟进和动作记录继续保留。" : ""), status?.write_error && `写入受阻：${status.write_error}`].filter(Boolean).join(" · ");
    const member = membersUI.selectedAgent(), execution = member?.execution;
    const processing = isSessionRecovering(member) ? "" : execution?.paused ? "自动处理已暂停" : execution?.active ? "Agent 正在处理" :
      !member?.status || member.status === "idle" ? "" : `Agent ${membersUI.statusNames[member.status] || member.status}`;
    const through = Math.max(status?.consumed_through || 0, status?.expired_through || 0, status?.skipped_through || 0);
    const pending = status && (status.history ? status.history.pending > 0 : status.latest_seq > through);
    const capacity = status && (status.retained_entries >= status.limits.entries || status.bytes >= status.limits.bytes);
    $("inbox-runtime").textContent = [processing, memberExecutionMessage(member, settingsUI.formatDate), pending && "有输入等待处理或来源核验", capacity && "容量已满，来源积压等待空间释放后自动重试"].filter(Boolean).join(" · ");
  }

  function renderInboxPagination(view) {
    const entries = view.page?.entries || [];
    const label = view.page ? entries.length ? `第 ${view.pageNumber} 页` : "暂无通知" : "—";
    const history = view.page?.history;
    const hasNewer = history ? !!history.newer : view.end < view.page?.snapshot_seq;
    const hasOlder = history ? !!history.older : view.after > view.status?.expired_through;
    $("inbox-toolbar").dataset.empty = String(!entries.length);
    for (const suffix of ["", "-bottom"]) {
      $("inbox-pagination" + suffix).hidden = !entries.length || !(hasNewer || hasOlder);
      $("inbox-prev" + suffix).disabled = view.loading || !entries.length || !hasNewer;
      $("inbox-next" + suffix).disabled = view.loading || !entries.length || !hasOlder;
      $("inbox-page" + suffix).textContent = label;
      $("inbox-page" + suffix).title = !entries.length ? "" : history ? `本页 ${entries.length} 条通知` : `消息 #${entries[0].seq}–#${entries.at(-1).seq}`;
    }
    $("inbox-reload").disabled = $("inbox-latest").disabled = view.loading;
    $("inbox-menu-reload").disabled = $("inbox-menu-latest").disabled = view.loading;
    $("inbox-entries").setAttribute("aria-busy", String(view.loading));
    renderInboxBulkControls(view);
  }

  async function refreshMemberInbox({ current = () => true, onFailure = () => {} } = {}) {
    const view = inboxView;
    if (!inboxCurrent(view) || view.loading || view.refreshing || document.hidden || !document.hasFocus() || $("notification-detail").open) return;
    view.refreshing = true;
    try {
      const status = await rpc("/v1/member/inbox/status", view.member, view.info);
      if (!current() || !inboxCurrent(view) || view.loading) return;
      view.status = status; view.syncError = "";
      // A page touching reclaimed records cannot remain a readable old snapshot.
      if (!view.page) await loadMemberInbox("refresh", status);
      else if (status.history
        ? view.page.status.history?.retention !== status.history.retention
        : view.after < status.expired_through) await loadMemberInbox("relocate", status);
      else { renderInboxStatus(view); renderInboxPagination(view); }
    } catch (error) {
      if (current() && inboxCurrent(view) && !view.loading) { view.syncError = `同步失败：${error.message}。当前页已保留，可点击刷新重试。`; renderInboxStatus(view); onFailure(error); }
    } finally { view.refreshing = false; }
  }

  async function loadMemberInbox(action = "latest", knownStatus) {
    closeInboxMenu();
    const member = membersUI.selectedAgent();
    if (!member || membersUI.agentTab !== "inbox") return;
    const prior = inboxCurrent(inboxView) ? inboxView : null;
    if (prior?.loading) return;
    if (["prev", "next"].includes(action) && (!prior?.page || $("inbox-" + action).disabled)) return;
    const keepPosition = action === "refresh" || action === "relocate";
    const view = {member:{agent_id:member.agent_id,membership_id:member.membership_id}, info:{...state.info}, disclosure:prior?.disclosure || {defaultExpanded:true,overrides:new Map()}, page:prior?.page, pageNumber:prior?.pageNumber || 1, status:prior?.status, after:prior?.after, end:prior?.end, loading:true, notice:action === "latest" ? "" : prior?.notice};
    inboxView = view;
    if (!prior) {
      $("inbox-entries").replaceChildren();
      $("inbox-status").textContent = "正在读取…";
      $("inbox-status").title = "";
      $("inbox-notice").textContent = $("inbox-runtime").textContent = "";
      $("inbox-latest").dataset.newer = "false";
    }
    renderInboxPagination(view);
    try {
      let status = knownStatus || await rpc("/v1/member/inbox/status", view.member, view.info);
      if (!inboxCurrent(view)) return;
      let pageNumber = action === "latest" || !prior?.page ? 1 : prior.pageNumber;
      let data, after, end;
      if (status.history) {
        const nav = prior?.page?.history;
        const cursor = {prev:nav?.newer, next:nav?.older, refresh:nav?.self}[action];
        const read = (cursor) => rpc("/v1/member/inbox", {...view.member, ...(cursor && {history_cursor:cursor})}, view.info);
        if (action === "next") pageNumber++;
        if (action === "prev") pageNumber--;
        if (action === "relocate") {
          pageNumber = 1;
          view.notice = "当前记录已过期，已重新定位到保留记录。";
        }
        try {
          data = await read(cursor);
        } catch (error) {
          if (error.code !== "inbox_expired") throw error;
          data = await read();
          pageNumber = 1;
          view.notice = "当前记录已过期，已重新定位到保留记录。";
        }
        if (!inboxCurrent(view)) return;
        status = data.status;
      } else {
        let snapshot = action === "latest" || !prior?.page ? status.latest_seq : prior.page.snapshot_seq;
        if (action === "next") pageNumber++;
        if (action === "prev") pageNumber--;
        end = snapshot;
        if (action === "next") end = prior.after;
        if (action === "prev") end = Math.min(snapshot, prior.end + 25);
        if (keepPosition && prior?.page) end = prior.end;
        after = Math.max(status.expired_through, end - 25);
        if (keepPosition && prior?.page) after = prior.after;
        // Cleanup may race either the inspection or any short byte-limited page.
        // Retry once with a fresh boundary; repeated races remain a visible retry.
        for (let attempt = 0; attempt < 2; attempt++) {
          if (after < status.expired_through || end <= status.expired_through && status.latest_seq > status.expired_through || snapshot < status.expired_through) {
            view.notice = "当前记录已过期，已重新定位到保留记录。";
            snapshot = status.latest_seq;
            // A new browsing session starts at the latest retained page. Page
            // numbers are local navigation state, never a count of stored pages.
            pageNumber = 1;
            end = snapshot;
            after = Math.max(status.expired_through, end - 25);
          }
          if (action === "relocate") view.notice = "当前记录已过期，已重新定位到保留记录。";
          try {
            const entries = [];
            let cursor = after;
            do {
              const page = await rpc("/v1/member/inbox", {...view.member, after:cursor, snapshot_seq:snapshot, limit:Math.max(1, end - cursor)}, view.info);
              if (!inboxCurrent(view)) return;
              entries.push(...page.entries);
              data = {...page, entries};
              if (cursor < end && page.next_after <= cursor) throw new Error("分页未推进，请重试");
              cursor = page.next_after;
            } while (cursor < end);
            // The status in the preview may be newer than the initial inspection.
            status = data.status;
            if (after < status.expired_through) throw Object.assign(new Error("通知已过期"), {code:"inbox_expired"});
            break;
          } catch (error) {
            if (error.code !== "inbox_expired" || attempt) throw error;
            status = await rpc("/v1/member/inbox/status", view.member, view.info);
            if (!inboxCurrent(view)) return;
            view.notice = "当前记录已过期，已重新定位到保留记录。";
          }
        }
      }
      view.page = data; view.pageNumber = pageNumber; view.status = status; view.after = after; view.end = end; view.error = "";
      renderInboxEntries(view, prior, keepPosition);
      if (action === "latest" && !view.notice?.includes("重新定位")) view.notice = "";
    } catch(error) {
      if (inboxCurrent(view)) view.error = `读取失败：${error.message}` + (prior?.page ? "。当前页已保留，可点击刷新或重试翻页。" : "。请点击刷新重试。");
    } finally {
      if (inboxCurrent(view)) {
        view.loading = false;
        renderInboxStatus(view);
        renderInboxPagination(view);
        notificationsUI.renderNotificationPlatforms();
        if (prior && !keepPosition && !view.error) {
          ($("inbox-pagination").hidden ? $("inbox-member-view") : $("inbox-page")).focus({preventScroll:true});
        }
        runtime.wake("inbox");
      }
    }
  }

  function renderInboxEntries(view, prior, keepPosition = true) {
    const member = view.member;
    view.presentationKey = JSON.stringify(state.platformGuidance);
    const scrollTop = $("inbox-member-view").scrollTop;
    const previous = new Map((prior?.page?.entries || []).map((entry, i) => [entryKey(entry), {entry, node:$("inbox-entries").children[i]}]));
    const nodes = view.page.entries.map(entry => {
      const old = previous.get(entryKey(entry));
      if (old?.node && prior?.presentationKey === view.presentationKey && JSON.stringify(old.entry) === JSON.stringify(entry)) return old.node;
      if (entry.type === "task_event") {
        const section = renderInboxTaskEvent(entry, view);
        if (old?.node?.querySelector("details")?.open) section.querySelector("details").open = true;
        return section;
      }
      if (entry.type && entry.type !== "platform_notification") {
        const section = document.createElement("section"); section.dataset.inboxSeq = String(entry.seq);
        section.textContent = `#${entry.seq} · 无法识别的 Inbox 条目类型`; return section;
      }
      const section = document.createElement("section"); section.className = "activity-section";
      const item = entry.item;
      const source = item;
      const presentation = platformMessages.present(source,item);
      const provider = presentation.title;
      const heading = document.createElement("header"); heading.className = "inbox-entry-header";
      const seq = document.createElement("span"); seq.className = "inbox-entry-seq"; seq.textContent = `#${entry.seq}`;
      const channel = document.createElement("span"); channel.className = "inbox-channel"; channel.textContent = entry.shared ? `共享 · ${provider} · ${{pending:"待阅读",confirmed:"已确认",skipped:"已跳过"}[entry.consumption] || ""}` : provider;
      const time = document.createElement("time");
      const created = new Date(entry.item.created_at), received = new Date(entry.received_at);
      const date = created.getTime() > 0 ? created : received;
      if (Number.isFinite(date.getTime())) {
        time.dateTime = date.toISOString();
        settingsUI.bindSystemTime(time, () => {
          time.textContent = settingsUI.formatDate(date, {month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit"});
          time.title = `${created.getTime() > 0 ? "消息时间" : "接收时间"}：${settingsUI.formatDate(date)}`;
        });
      } else time.textContent = "时间未获取";
      heading.append(seq,channel,time); section.append(heading);
      const inlineIdentity = presentation.inlineIdentity, context = presentation.context;
      const identity = document.createElement("div"); identity.className = "inbox-message-heading";
      if (context?.layout) identity.dataset.contextLayout = context.layout;
      const label = (presentation.heading ?? presentation.sender) || context?.label || "通知内容";
      let preview = presentation.bodyPreview?.() || "";
      if (item.truncated) preview = preview.replace(/正文已截断，内容可能不完整$/, "").trim();
      const previewChars = Array.from(preview);
      if (previewChars.length > 240) preview = previewChars.slice(0,240).join("") + "…";
      const {title, content} = createInboxDisclosure(section, view, entry, label + (entry.origin?.kind === "agent" ? " · Agent 代发" : "") + (presentation.heading == null && item.action ? ` · ${item.action}` : ""), preview);
      (inlineIdentity ? identity : section).append(title);
      let chat;
      if (context) {
        chat = document.createElement(inlineIdentity ? "span" : "p"); chat.className = "inbox-chat";
        const label = context.label;
        chat.title = label;
        if(context.ariaLabel)chat.setAttribute("aria-label",context.ariaLabel);
        const link = inboxExternalLink(label, context.url);
        if (link) chat.append(link);
        else if (context.collapsedLabel && context.collapsedLabel !== label) {
          const full = document.createElement("span"), compact = document.createElement("span");
          full.className = "inbox-context-full"; full.textContent = label;
          compact.className = "inbox-context-compact"; compact.textContent = context.collapsedLabel;
          chat.append(full,compact);
        } else chat.textContent = label;
        if(inlineIdentity)identity.append(chat);
      }
      if(inlineIdentity && identity.children.length)section.append(identity);
      if (item.sender && item.changed) {
        const change = document.createElement("p"); change.className = "inbox-change quiet";
        change.textContent = "消息已变更 · 关联原消息，不自动重做已完成动作"; content.append(change);
      }
      const body = document.createElement("div"); body.className = "message-text";
      const options = platformMessages.markdownOptions(view.info, state.operator, source, { seq: entry.seq, ...(entry.partition && {partition:entry.partition}), agent_id: member.agent_id, membership_id: member.membership_id });
      renderMessageBody(body, presentation.bodyText ?? item.text, state.operator, {...options, operatorNames:[state.operator,state.operatorDisplayName].filter(Boolean)});
      if (item.metadata_truncated) {
        const notice = document.createElement("p"); notice.className = "inbox-change quiet";
        notice.textContent = "部分名称、提及或附件信息已截断"; body.append(notice);
      }
      content.append(body);
      if(!inlineIdentity && chat)content.append(chat);
      const original = presentation.openOriginal;
      const originalLink = original && inboxExternalLink(original.label, original.url);
      if (originalLink) {
        const action = document.createElement("p"); action.className = "inbox-original";
        action.append(originalLink); content.append(action);
      }
      content.append(inboxSourceDetails(entry)); section.append(content);
      section.dataset.inboxSeq = String(entry.seq);
      if (old?.node?.querySelector("details")?.open) section.querySelector("details").open = true;
      return section;
    });
    const container = $("inbox-entries");
    const unchanged = nodes.length === container.children.length && nodes.every((node, i) => node === container.children[i]);
    if (!unchanged) {
      const focused = document.activeElement;
      const focusedRow = [...container.children].find(row => row.contains?.(focused));
      const focusPath = [];
      for (let child = focused; focusedRow && child !== focusedRow; child = child.parentElement) focusPath.unshift([...child.parentElement.children].indexOf(child));
      // Keep retained nodes attached: replaceChildren would blur even reused nodes.
      const retained = new Set(nodes);
      for (const node of [...container.children]) if (!retained.has(node)) node.remove();
      for (let i = 0; i < nodes.length; i++) if (container.children[i] !== nodes[i]) container.insertBefore(nodes[i], container.children[i] || null);
      if (keepPosition && focusedRow && !focused.isConnected) {
        let replacement = nodes.find(row => row.dataset.inboxSeq === focusedRow.dataset.inboxSeq);
        for (const index of focusPath) replacement = replacement?.children[index];
        (replacement || $("inbox-page")).focus({preventScroll:true});
      }
    }
    $("inbox-member-view").scrollTop = keepPosition ? scrollTop : 0;
    syncInboxDisclosures();
    renderInboxBulkControls(view);
  }

  function renderSavedInbox() {
    if (inboxCurrent(inboxView) && inboxView.page) renderInboxEntries(inboxView,{...inboxView});
  }

  function reset() { closeInboxMenu(); inboxView = null; $("inbox-entries").replaceChildren(); renderInboxBulkControls(null); }

  function captureReadingView() {
    if (!inboxCurrent(inboxView) || !inboxView.page || inboxView.loading) return null;
    const saved = {...inboxView, refreshing: false, scrollTop: $("inbox-member-view").scrollTop};
    const nodes = [...$("inbox-entries").children];
    return () => {
      const member = membersUI.selectedAgent();
      if (state.info?.room_instance !== saved.info.room_instance || state.info?.room_id !== saved.info.room_id ||
        state.info?.service_epoch !== saved.info.service_epoch || member?.membership_id !== saved.member.membership_id) return;
      inboxView = saved;
      if (saved.presentationKey === JSON.stringify(state.platformGuidance)) $("inbox-entries").replaceChildren(...nodes);
      else renderInboxEntries(saved);
      syncInboxDisclosures();
      renderInboxStatus(saved); renderInboxPagination(saved);
    };
  }

  function mount() {
    $("inbox-menu").hidden = true;
    $("inbox-more").addEventListener("click", () => menuOpened ? closeInboxMenu(true) : openInboxMenu());
    $("inbox-more").addEventListener("keydown", event => {
      if (["ArrowDown", "ArrowUp"].includes(event.key)) { event.preventDefault(); openInboxMenu(event.key === "ArrowUp"); }
    });
    $("inbox-menu").addEventListener("keydown", event => {
      const options = inboxMenuItems(), current = options.indexOf(document.activeElement);
      const next = {ArrowDown:(current + 1) % options.length, ArrowUp:(current - 1 + options.length) % options.length, Home:0, End:options.length - 1}[event.key];
      if (next !== undefined) { event.preventDefault(); options[next]?.focus({preventScroll:true}); }
      if (event.key === "Tab") { event.preventDefault(); closeInboxMenu(true); }
    });
    window.addEventListener("keydown", event => {
      if (menuOpened && event.key === "Escape") { event.preventDefault(); event.stopPropagation(); closeInboxMenu(true); }
    }, true);
    const dismissOutside = event => {
      if (!$("inbox-menu").contains(event.target) && !$("inbox-more").contains(event.target)) closeInboxMenu();
    };
    document.addEventListener("pointerdown", dismissOutside);
    document.addEventListener("focusin", dismissOutside);
    document.addEventListener("scroll", event => { if (!$("inbox-menu").contains(event.target)) positionInboxMenu(); }, true);
    window.addEventListener("resize", () => closeInboxMenu(true));
    $("activity-dialog").addEventListener("close", () => closeInboxMenu());
    for (const tab of ["profile", "platforms", "policy", "activity"]) $("agent-tab-" + tab).addEventListener("click", () => closeInboxMenu());
    $("inbox-menu-reload").addEventListener("click", () => { closeInboxMenu(true); return loadMemberInbox("refresh"); });
    $("inbox-menu-latest").addEventListener("click", () => { closeInboxMenu(true); return loadMemberInbox("latest"); });
    $("inbox-reload").addEventListener("click", () => loadMemberInbox("refresh"));

    $("inbox-latest").addEventListener("click", () => loadMemberInbox("latest"));
    for (const id of ["inbox-toggle-all", "inbox-toggle-all-inline"]) {
      $(id).addEventListener("click", () => { closeInboxMenu(true); setInboxExpanded($(id).dataset.action === "expand"); });
    }

    $("inbox-followups").addEventListener("click", async () => {
      await membersUI.selectAgentTab("policy");
      if (!policyUI.policyCurrent(policyUI.policyView)) return;
      $("policy-followups").open = true;
      $("policy-followups-heading").focus({preventScroll:true});
      $("policy-followups").scrollIntoView({block:"start"});
      if (!policyUI.policyView.followupsLoading) await policyUI.loadPolicyFollowups(policyUI.policyView);
    });

    for (const suffix of ["", "-bottom"]) {
      $("inbox-prev" + suffix).addEventListener("click", () => loadMemberInbox("prev"));
      $("inbox-next" + suffix).addEventListener("click", () => loadMemberInbox("next"));
    }
  }

  return {
    mount,
    renderSavedInbox,
    reset,
    captureReadingView,
    get inboxView() { return inboxView; },
    inboxCurrent,
    loadMemberInbox,
    refreshMemberInbox
  };
}
