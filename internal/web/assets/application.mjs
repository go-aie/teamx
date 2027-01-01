import { createRefreshIcon } from "./icons.mjs";
import {createSelectedPlatformCards, createSelectedPlatformMessages, createSelectedPlatformSettings} from "./platform-contributions.mjs";
import { installSessionController, authenticationMessage } from "./session.mjs";
import { spaceURL, spaceStorage, observeSpaceReset } from "./space-context.mjs";
import { createBrowserLifecycle } from "./features/browser-lifecycle.mjs";
import { createBrowserNavigation } from "./features/browser-navigation.mjs";
import { dismissOnBackdrop } from "./dialogs.mjs";
import { request, sameService, compactViewport } from "./client.mjs";
import { renderMessageBody } from "./markdown.mjs";
import { createSettings } from "./features/settings.mjs";
import { createTaskViewPreference } from "./features/task-panel.mjs";
import { createCollaboration } from "./features/collaboration.mjs";
import { createRooms } from "./features/rooms.mjs";
import { createConversationSharing } from "./features/conversation-sharing.mjs";
import { createConversationTools } from "./features/conversation-tools.mjs";
import { createFiles } from "./features/files.mjs";
import { createEnvironment } from "./features/environment.mjs";
import { createLayout } from "./features/layout.mjs";
import { createWorkspace } from "./features/workspace.mjs";
import { createNotifications } from "./features/notifications.mjs";
import { createMembers } from "./features/members.mjs";
import { createPolicy } from "./features/policy.mjs";
import { createInbox } from "./features/inbox.mjs";
import { createCalendar } from "./features/calendar.mjs";
import { createDateTimePicker } from "./date-time-picker.mjs";
import { createConversation } from "./features/conversation.mjs";
import { createPlatformInteractions } from "./features/platform-interactions.mjs";
import { createConnections } from "./features/connections.mjs";
import { createOnboarding } from "./features/onboarding.mjs";
import { createConfirmation } from "./confirmation.mjs";
import { createUserMenu } from "./features/user-menu.mjs";
import { createSharedRead, createUpdateScheduler, createUpdateConnection } from "./updates.mjs";
import { createRoomViewCache, roomViewCacheLimits } from "./room-view-cache.mjs";

// Browser services can be replaced per instance; feature state never lives in
// module globals. Tests import this same module graph and supply a bounded DOM.
function browserEnvironment(overrides) {
  const env = { request, renderMessageBody };
  Object.defineProperties(env, Object.getOwnPropertyDescriptors(overrides));
  for (const key of ["document", "window", "sessionStorage", "localStorage", "fetch", "Option", "requestAnimationFrame", "performance", "setTimeout", "clearTimeout", "EventSource", "ResizeObserver", "MutationObserver"]) {
    if (!(key in env)) Object.defineProperty(env, key, { get: () => key === "sessionStorage" || key === "localStorage" ? spaceStorage(globalThis[key]) : key === "fetch" ? (path,options) => globalThis.fetch(spaceURL(path),options) : globalThis[key] });
  }
  return env;
}

// Factories keep peer handles for callbacks. Install all APIs before mounting
// events, and preserve getters so a replaced local view is read live.
function install(target, feature) {
  Object.defineProperties(target, Object.getOwnPropertyDescriptors(feature));
  Object.freeze(target);
}

export async function createApp(overrides = {}) {
  const env = browserEnvironment(overrides);
  const { document, window, setTimeout, clearTimeout } = env;
  const request = env.request;
  const settingsUI = {};
  const roomsUI = {};
  const collaborationUI = {};
  const layoutUI = {};
  const filesUI = {};
  const environmentUI = {};
  const conversationToolsUI = {};
  const sharingUI = {};
  const workspaceUI = {};
  const notificationsUI = {};
  const membersUI = {};
  const policyUI = {};
  const inboxUI = {};
  const conversationUI = {};
 const calendarUI = {};
  const interactionsUI = {};
  const connectionsUI = {};
  const onboardingUI = {};
  const sourceUI = {};
  const profileUI = {};
  const repositoryUI = {};
  const userMenuUI = {};

  const $ = (id) => document.getElementById(id);
  let initialViewPending = true;
  $("workspace").setAttribute("aria-busy", "true");
  $("workspace").inert = true;
  function finishInitialView() {
    if (!initialViewPending) return;
    initialViewPending = false;
    $("workspace").removeAttribute("aria-busy");
    $("workspace").inert = false;
    $("app-loading").hidden = true;
    conversationUI.conversationVisibilityChanged();
  }
  function initialViewFailed() {
    if (!initialViewPending) return;
    $("app-loading-status").textContent = "暂时无法加载会话，请检查网络后重试。";
    $("app-loading-retry").hidden = false;
    $("app-loading-retry").disabled = false;
  }
  const dateTimeUI = createDateTimePicker({env});
  const confirmAction = env.confirmAction || createConfirmation(document);

  const state = { info: null, operator: "operator", messages: new Map(), lastSeq: 0, oldest: 0,
    clearedThrough: 0,
    messagePreview: false, messagesReady: false, membersReady: false, messagesLoading: false,
    members: [], profiles: [], teams: [], connected: false, managed: false, catalog: null, catalogConnected: false,
    isDirect: false, management: null, managementSending: false, managementError: "", draft: {}, restart: null };

  let refreshTask = null, refreshResult = null, recoveryTask = null, syncFailureSince = null, updateConnection;
  const scheduler = createUpdateScheduler(env), resources = {};
  state.suspended = document.hidden || window.navigator?.onLine === false;
  state.recovering = false;
  let serverIdentity = null;
  const confirmedGlobalVersions = {};
  const roomViews = createRoomViewCache();
  function navigationHome() {
    return {id:"home", restore:() => layoutUI.showMobileRooms()};
  }
  function navigationRoot() {
    if (!compactViewport(window) || !state.managed) return navigationHome();
    if (layoutUI.mobileProfileOpen) return {id:"profile", restore:layoutUI.showMobileProfile};
    if (layoutUI.roomsPanelOpen()) return navigationHome();
    const selected = roomsUI.selectedEntry();
    if (!selected) return navigationHome();
    const {room_id, room_instance} = selected, epoch = selected.service?.service_epoch;
    const entry = () => state.catalog?.rooms.find(room => room.room_id === room_id && room.room_instance === room_instance);
    return {id:JSON.stringify(["conversation", room_id, room_instance, epoch]), conversation:true,
      valid:() => entry()?.status === "ready" && !!entry()?.service && entry()?.service?.service_epoch === epoch,
      restore:() => roomsUI.restoreConversation({room_id, room_instance})};
  }
  const navigation = createBrowserNavigation({ env, root:navigationRoot, home:navigationHome,
    scope:() => JSON.stringify([state.installationID, state.operator, state.catalog?.service_epoch, compactViewport(window)]), layers: () => {
    const layers = [];
    if (compactViewport(window)) {
      if (layoutUI.membersPanelOpen?.()) layers.push({ id:"members", close:layoutUI.closeMobilePanels });
    }
    const tasks = conversationToolsUI.taskSets;
    if (tasks?.active) layers.push(tasks.navigationLayer());
    if (collaborationUI.isOpen) layers.push({id:collaborationUI.navigationID,close:collaborationUI.back});
    if (filesUI.isOpen) layers.push({id:filesUI.navigationID, close:filesUI.back});
    if (calendarUI.visible?.()) layers.push({id:calendarUI.navigationID, close:calendarUI.back});
    if (environmentUI.isOpen) layers.push({id:"environment", close:environmentUI.back});
    if (!$("conversation-menu").hidden) layers.push({id:"conversation-menu", close:conversationToolsUI.close});
    if ($("compose-menu").open) layers.push({id:"compose-menu", close:conversationUI.closeComposerMenu});
    if (!$("conversation-filter-menu").hidden) layers.push({ id:"conversation-filter", close:roomsUI.closeFilterMenu });
    for (const [id, button] of [["calendar-mode-sheet","calendar-mode-close"], ["activity-dialog","close-activity"], ["notification-detail","close-notification"],
      ["workspace-dialog","close-workspace"], ["create-dialog","close-create"], ["settings-dialog","close-settings"], ["access-confirm-dialog","access-confirm-cancel"]]) {
      if ($(id)?.open && !$(id).hidden) {
        const member = id === "activity-dialog" ? membersUI.activityMember : null;
        layers.push({id:id === "activity-dialog" ? membersUI.navigationID : id,
          valid:() => !member || state.members.some(current => current.membership_id === member.membership_id),
          close:() => id === "settings-dialog" ? settingsUI.backSettings() : $(button)?.click?.()});
      }
      if (id === "create-dialog" && $(id).open && roomsUI.viewingPresets) {
        layers.push({id:"room-presets", close:roomsUI.returnToAssistants});
      }
      if (id === "settings-dialog" && $(id).open) {
        if (settingsUI.settingsTab === "platforms" && !$("connection-form").hidden) layers.push({id:"connection-form",close:connectionsUI.returnFromPlatform});
        if (settingsUI.settingsTab === "models" && !$("model-edit-form").hidden) layers.push({id:"model-editor",close:settingsUI.returnFromModelEditor});
        if (settingsUI.settingsTab === "general" && !$("timezone-options").hidden) layers.push({id:"timezone-picker",close:settingsUI.backSettings});
      }
    }
    if ($("workspace-selector").open) layers.push({id:"workspace-selector",close:() => $("workspace-select-close").click()});
    if ($("directory-dialog").open) layers.push({id:"directory-dialog",close:() => $("directory-cancel").click()});
    if ($("share-dialog").open) {
      layers.push({id:"share-dialog", close:sharingUI.close});
      if (sharingUI.taskLayer) layers.push(sharingUI.taskLayer);
      if ($("share-confirm").open) layers.push({id:"share-confirm", close:sharingUI.closeReview});
    }
    if ($("confirmation-dialog").open) layers.push({id:"confirmation",close:() => $("confirmation-dialog").close()});
    if (dateTimeUI.isOpen) layers.push({id:"date-time-picker",close:() => dateTimeUI.close(true)});
    return layers;
  }});
  function suspend() {
    filesUI.suspend?.();
    environmentUI.suspend?.();
    updateConnection?.stop(); scheduler.pause();
    if (!state.suspended) viewVersion++;
    state.suspended = true; state.connected = false; state.catalogConnected = false;
    collaborationUI.connectionChanged?.();
    interactionsUI.renderPlatformInteractions?.();
    conversationToolsUI.render?.();
    $("connection").textContent = window.navigator?.onLine === false ? "网络已断开 · 草稿已保留" : "页面已暂停刷新";
    $("connection").classList.add("offline");
    if (window.navigator?.onLine === false) notice("sync-error", "网络已断开，草稿已保留。");
    conversationUI.composerState();
  }
  function resume() {
    if (recoveryTask) return recoveryTask;
    state.suspended = false; state.recovering = true;
    scheduler.resume();
    state.connected = false; state.catalogConnected = false;
    $("connection").textContent = "正在核对连接与会话…";
    conversationUI.composerState();
    recoveryTask = Promise.resolve(refreshTask).then(() => refresh({ background: true })).finally(() => {
      state.recovering = false; recoveryTask = null; updateConnection?.start();
      environmentUI.resume?.();
    });
    return recoveryTask;
  }
  window.addEventListener("teamx:space-reset", () => {
    ++viewVersion; suspend(); scheduler.pause(); roomViews.clear?.();
    interactionsUI.resetPlatformInteractions();conversationToolsUI.taskSets.close(true);
  });
  const lifecycle = createBrowserLifecycle({ env, suspend, resume, save:() => conversationUI.saveDraft() });

  let storage;
  try { storage = env.sessionStorage; } catch { /* The UI also works without storage. */ }

  function setSelectOptions(id, options, value) {
    const select = $(id), selectedValue = value ?? select.value;
    const signature = JSON.stringify(options.map(option => [option.value, option.textContent, !!option.disabled]));
    const customizable = globalThis.CSS?.supports?.("appearance", "base-select") && select.classList.contains("field-control");
    if (select.dataset.options !== signature) {
      const content = [];
      // Keep long selected labels inside the text area of customizable native selects.
      if (customizable) {
        const button = document.createElement("button"); button.type = "button";
        button.append(document.createElement("selectedcontent")); content.push(button);
      }
      select.replaceChildren(...content,...options); select.dataset.options = signature;
    }
    select.value = selectedValue;
    if (customizable) {
      // Options populated while hidden do not always update selectedcontent in
      // the browser. Keep its visible label in sync without dispatching changes.
      const syncLabel = () => { const content=select.querySelector("selectedcontent"); if(content) content.textContent=select.selectedOptions[0]?.textContent || ""; };
      syncLabel();
      if (!select.dataset.captionBound) { select.addEventListener("change",syncLabel); select.dataset.captionBound="true"; }
    }
  }

  let viewVersion = 0;

  const platformRead = createSharedRead({
    scope: () => [state.installationID, state.catalog?.service_epoch, state.operator],
    read: () => {
      const query = new URLSearchParams({ service_epoch: state.catalog.service_epoch, caller_id: state.operator });
      return request(`/v1/platforms?${query}`);
    },
  });

  const currentView = (version) => version === viewVersion && !state.suspended;

  function rpc(path, data = {}, info = state.info, signal) {
    return request(path, { ...info, caller: { kind: "human", id: state.operator }, ...data }, undefined, 10000, signal);
  }

  // Keep the first failure's deadline across retries. Recovery, room reset
  // and actionable warnings all cancel the pending hint immediately.
  const retryNotices = new Map();
  function notice(id, text, { retrying = false } = {}) {
    const element = $(id);
    if (retrying) {
      if (retryNotices.has(id) || element.textContent) return;
      retryNotices.set(id, setTimeout(() => {
        element.classList.add("notice-retrying");
        element.textContent = text;
        element.hidden = false;
      }, 60_000));
      return;
    }
    if (retryNotices.has(id)) {
      clearTimeout(retryNotices.get(id));
      retryNotices.delete(id);
      element.classList.remove("notice-retrying");
    }
    element.textContent = text;
    element.hidden = !text;
  }

  function discussionBusy() {
    return workspaceUI.workspaceBusy() || roomsUI.managementBusy() || state.draft.restartStarting || state.restart?.status === "running" || !!state.draft.restartRequest;
  }

  function reconcileChildren(parent, children) {
    for (let i=0; i<children.length; i++) if (parent.children[i] !== children[i]) parent.insertBefore(children[i], parent.children[i] || null);
    const retained=new Set(children);
    for (const child of [...parent.children]) if (!retained.has(child)) child.remove();
  }

  function selectView(info, operator) {
    if (sameService(state.info, info) && state.operator === operator) return false;
    roomViews.scope([state.installationID, state.catalog?.service_epoch || serverIdentity?.[1], state.operator]);
    const previous = state.catalog?.rooms.find(room => sameService(room.service, state.info));
    if (state.info && state.messagesReady && state.membersReady && !state.messagePreview &&
      (!state.managed || previous?.status === "ready" && state.catalog.operator === state.operator)) {
      const messages = [...state.messages.values()].sort((a, b) => a.seq - b.seq).slice(-roomViewCacheLimits.messages);
      const position = conversationUI.capturePosition(new Set(messages.map(message => message.seq)));
      if (position) roomViews.put(state.info, { messages, members: state.members, lastSeq: state.lastSeq, clearedThrough: state.clearedThrough, timelineStart: state.timelineStart, position });
      else roomViews.forget(state.info);
    }
    roomViews.scope([state.installationID, state.catalog?.service_epoch || serverIdentity?.[1], operator]);
    const entry = state.catalog?.rooms.find(room => room.room_id === info?.room_id && room.room_instance === info?.room_instance);
    const cached = info && (!state.managed || entry?.status === "ready") ? roomViews.get(info, entry?.human_read?.cleared_through || 0) : null;
    filesUI.close?.({focus:false}); environmentUI.close?.({focus:false}); conversationToolsUI.close?.();
    conversationUI.saveDraft();
    roomsUI.closeRename(false);
    $("notification-detail").close();
    viewVersion++;
    interactionsUI.resetPlatformInteractions();
    membersUI.resetActivity();
    state.info = info; state.operator = operator; state.connected = false;
    state.messagesReady = state.membersReady = false; state.messagePreview = !!cached;
    state.messagesLoading = !!info;
    $("connection").textContent = cached ? "正在同步…" : "正在加载会话…";
    $("connection").classList.add("offline");
    syncFailureSince = null; notice("sync-error", "");
    notice("notification-next-step", "");
    state.draft = info ? conversationUI.drafts.get(info, operator) : {};
    state.messages.clear(); state.lastSeq = 0; state.clearedThrough = 0; state.restart = null; state.members = [];
    state.timelineStart = cached?.timelineStart;
    if (cached) {
      for (const message of cached.messages) state.messages.set(message.seq, message);
      state.lastSeq = cached.lastSeq; state.clearedThrough = cached.clearedThrough; state.members = cached.members;
    }
    calendarUI.reset?.();
 conversationUI.resetMessageNodes();
    conversationUI.resetReadingContext();
    conversationUI.resetRestartNotice();
    conversationUI.showDraft(); conversationUI.renderMessages({ animate: false }); membersUI.renderMembers();
    $("jump-latest").hidden = true;
    if (cached) conversationUI.restorePosition(cached.position);
    notice("restart-notice", "");
    return true;
  }

  // HTTP readers keep their original view and business guards. The scheduler
  // supplies an additional stream/write fence before any state is installed.
  function applyPlatformGuidance(views) {
    const snapshot=Array.isArray(views) ? views : [];
    platformSettings.reconcile(snapshot, serverIdentity);
    if (JSON.stringify(state.platformGuidance)===JSON.stringify(snapshot)) return;
    state.platformGuidance=snapshot;
    connectionsUI.reconcileProfileSettings();
    interactionsUI.renderPlatformInteractions?.();
    conversationUI.renderMessages();
    inboxUI.renderSavedInbox?.();
  }

  async function readSettings({ current = () => true } = {}) {
    const version = viewVersion;
    const config = await request("/v1/ui");
    if (!currentView(version) || !current() || !observeSpaceReset(config)) return;
    const identity = [config.installation_id || "", config.service_epoch];
    if (serverIdentity && identity.some((part, i) => part !== serverIdentity[i])) {
      conversationUI.saveDraft();
    }
    if (serverIdentity && serverIdentity[0] !== identity[0]) selectView(null, state.operator);
    state.installationID = config.installation_id || "";
    roomViews.scope([state.installationID, config.service_epoch, state.operator]);
    const mentionIdentityChanged = state.operatorDisplayName !== (config.operator_display_name || "");
    state.operatorDisplayName = config.operator_display_name || "";
    serverIdentity = identity;
    state.managed = !!config.managed;
    state.workerManagement = !!config.worker_management;
    state.externalOnly = !!config.external_only;
    state.remoteDirect = state.workerManagement && !!config.remote_direct;
    applyPlatformGuidance(config.platform_guidance);
    state.isDirect = config.is_direct === true;
    settingsUI.applyTimeZone(config);
    if (mentionIdentityChanged) { conversationUI.renderMessages(); membersUI.renderMembers(); }
    return config;
  }

  async function readCatalog({ current = () => true } = {}) {
    const version = viewVersion;
    if (!state.managed) return;
    const catalog = await request("/v1/rooms");
    if (!currentView(version) || !current()) return;
    roomsUI.acceptCatalog(catalog);
    const previous = state.catalog;
    state.catalog = catalog; state.catalogConnected = true;
    roomsUI.syncMemberSources(previous);
    collaborationUI.syncEntry?.();
    filesUI.syncIdentity?.();
    environmentUI.syncIdentity?.();
    roomViews.scope([state.installationID, catalog.service_epoch, catalog.operator]);
    roomViews.reconcile(catalog.rooms);
    const currentRoom = catalog.rooms.find(room => room.room_id === state.info?.room_id && room.room_instance === state.info?.room_instance);
    if (state.messagePreview && currentRoom?.human_read?.cleared_through > state.clearedThrough &&
      conversationUI.applyClear(currentRoom.human_read.cleared_through)) conversationUI.renderMessages();
    settingsUI.applyTimeZone(catalog);
    await roomsUI.reconcileManagement(catalog, { current });
    if (!current()) return;
    interactionsUI.restoreAuthorizationSelection(catalog);
    roomsUI.initializeSelection(catalog);
    collaborationUI.syncEntry?.();
    const room = roomsUI.selectedEntry(catalog);
    if (room?.service) selectView(room.service, catalog.operator);
    else if (roomsUI.failedDirect(room)) selectView(workspaceUI.workspaceObservation(), catalog.operator);
    else if (state.info && !workspaceUI.workspaceObservation()) selectView(null, catalog.operator);
    roomsUI.renderTeams(catalog.teams || []); roomsUI.renderRooms();
    interactionsUI.syncTaskRooms();
    if (!state.info) state.operator = catalog.operator;
    return catalog;
  }

  async function readWorkspace(options) {
    if (state.managed && state.catalog) {
      await workspaceUI.syncWorkspace(state.catalog, options);
      filesUI.observeWorkspace?.(workspaceUI.workspaceView?.data || {});
    }
  }

  function readConfiguration(options) {
    return connectionsUI.refreshPlatformState({ background: true, ...options });
  }

  async function readMembers({ current = () => true } = {}) {
    const version = viewVersion, info = state.info;
    if (!chatReadable()) return;
    const members = await rpc("/v1/member/list", {}, info);
    if (!currentView(version) || !current()) return;
    state.restart = members.discussion_restart || null;
    if (state.draft.restartRequest && state.draft.restartRequest.id === state.restart?.id) {
      state.draft.restartRequest = null; state.draft.restartError = ""; conversationUI.saveDraft();
    }
    calendarUI.sync?.();
 const nextMembers = members.members.map(member=>({...member,agent_name:member.agent_name || (roomsUI.isDirect() ? roomsUI.roomName() : roomsUI.selectedEntry()?.members?.find(m=>m.id===member.agent_id)?.agent_name) || member.agent_id}));
    const names = list=>JSON.stringify(list.map(m=>[m.agent_id,m.membership_id,m.agent_name]));
    const changed = names(state.members) !== names(nextMembers);
    state.members = nextMembers;
    state.membersReady = true;
    environmentUI.syncIdentity?.();
    if (changed) conversationUI.renderMessages();
    membersUI.renderMembers();
    notice("sync-error", members.write_error ? `${roomsUI.conversationType()}写入暂停：${members.write_error}` : "");
    // A timed-out member inspection is a successful list read with an
    // incomplete status. Reuse the ordinary resource interval for a fresh read.
    if (members.members.some(member => member.status === "status_delayed")) resources.members?.invalidate();
    return members;
  }

  function chatReadable() {
    if (!state.info || state.suspended) return false;
    if (!state.managed) return true;
    const room = roomsUI.selectedEntry();
    return state.catalogConnected && !state.catalog?.busy && !room?.busy && !!room?.service &&
      !!workspaceUI.workspaceView?.connected && !workspaceUI.workspaceBusy();
  }

  async function readMessages({ current = () => true, observation = false } = {}) {
    const version = viewVersion, info = state.info;
    if (!observation && !chatReadable()) return;
    const preview = state.messagePreview, initial = preview || state.messages.size === 0;
    const stick = !preview && initial || conversationUI.nearBottom(), scrollTop = $("timeline").scrollTop;
    const after = state.lastSeq;
    const read = await conversationUI.readPages(initial ? { mode: "latest", latest: 50 } : { mode: "range", after }, info);
    if (!currentView(version) || !current() || read.clearedThrough < state.clearedThrough || read.snapshot < state.lastSeq) return;
    const position = preview ? conversationUI.capturePosition() : null;
    const cleared = conversationUI.applyClear(read.clearedThrough);
    state.timelineStart = read.timelineStart;
    state.messagePreview = false; state.messagesReady = !observation; state.messagesLoading = false;
    if (preview) conversationUI.replaceMessages(read.messages);
    if (read.messages.length || cleared || initial) {
      if (!preview) for (const message of read.messages) state.messages.set(message.seq, message);
      conversationUI.renderMessages({ animate: !initial });
      if (preview && position) conversationUI.restorePosition(position);
      else if (stick && (read.messages.length || cleared)) conversationUI.bottom();
      else { $("timeline").scrollTop = scrollTop; if (read.messages.length) $("jump-latest").hidden = false; }
    }
    state.lastSeq = read.snapshot;
    conversationUI.renderMentionNotice();
    if (!observation) conversationUI.messagesRead(read, { after, stick });
    return read;
  }

  function readChat(options) {
    return Promise.all([readMembers(options), readMessages(options)]);
  }

  function readDetails(options) {
    return Promise.all([collaborationUI.refresh(options),interactionsUI.refreshPlatformInteractions(options), membersUI.activity.refresh(options),
      policyUI.refreshMemberPolicy(options), inboxUI.refreshMemberInbox(options)]);
  }

  async function sync(round, reuse = {}) {
    let version = viewVersion;
    try {
      let config = reuse.settings ? { managed: state.managed } : await resources.settings.refresh();
      if (!config) return;
      round.settings = true;
      version = viewVersion;
      if (state.managed) {
        const catalog = reuse.catalog ? state.catalog : await resources.catalog.refresh();
        if (!catalog) return;
        round.catalog = true;
        version = viewVersion;
        const room = roomsUI.selectedEntry(catalog);
        config = { ...room?.service, operator: catalog.operator };
        await resources.workspace.refresh();
        if (!currentView(version)) return;
        round.configuration = refreshConfiguration({ reusePlatforms: reuse.platforms });
        const workspaceObservation = workspaceUI.workspaceObservation();
        if (workspaceObservation) {
          selectView(workspaceObservation, catalog.operator); version = viewVersion;
          $("room-name").textContent = roomsUI.roomName();
          await resources.messages.refresh();
          if (!currentView(version)) return;
          syncFailureSince = null; state.connected = false;
          $("connection").textContent = roomsUI.failedDirect(room) ? "仅可查看历史消息" : workspaceUI.workspaceView?.data?.directory_error
            ? "工作目录不可用 · 可查看历史并修复目录" : "Workspace 设置待完成 · 可查看历史";
          membersUI.activity.close(); $("activity-dialog").close(); membersUI.renderMembers();
          round.viewReady = true;
          return;
        }
        if (catalog.busy || room?.busy) {
          state.connected = false; version = ++viewVersion;
          membersUI.activity.close(); $("activity-dialog").close();
          $("connection").textContent = "会话操作进行中";
          membersUI.renderMembers(); round.viewReady = true; return;
        }
        if (!room?.service) {
          syncFailureSince = null;
          selectView(null, catalog.operator);
          version = viewVersion;
          $("room-name").textContent = room?.name || "选择或新建会话";
          document.title = `${$("room-name").textContent} · TeamX`;
          $("connection").textContent = room ? (room.runtime_error ? "暂时不可用" : `点击${roomsUI.conversationType(room)}打开`) : "已连接 · 尚未选择会话";
          notice("sync-error", ""); round.viewReady = true; return;
        }
        await syncChat(config);
      } else {
        selectView({ room_id: config.room_id, room_instance: config.room_instance, service_epoch: config.service_epoch }, config.operator);
        version = viewVersion;
        await syncChat(config);
      }
      round.viewReady = state.messagesReady && state.membersReady;
    } catch (error) {
      if (!currentView(version)) return;
      syncFailureSince ??= env.performance.now();
      // Failed observations stay dirty in their resource scheduler. Busy reads
      // retain the last view and never replay mutations.
      if (error.code === "busy" && env.performance.now() - syncFailureSince < 4500) return;
      state.connected = false;
      const message = error.code === "busy" ? "服务繁忙，正在重试同步；已有消息和草稿已保留。"
        : window.navigator?.onLine === false ? "网络已断开，草稿已保留。"
        : error.code === "identity" ? "会话身份已变化，正在重新核对；已有消息和草稿已保留。"
        : "暂时无法同步，正在重连；已有消息和草稿已保留。";
      $("connection").textContent = message;
      $("connection").classList.add("offline");
      notice("sync-error", message);
      $("members").dataset.signature = ""; membersUI.renderMembers();
      initialViewFailed();
    } finally {
      userMenuUI.render(); conversationUI.composerState(); roomsUI.renderCreateSelection(); roomsUI.renderRooms();
      if (currentView(version) && round.viewReady) finishInitialView();
    }
  }

  async function syncChat(config) {
    const version = viewVersion;
    conversationUI.resetReadingContext();
    void resources.human_read.refresh().catch(() => {});
    if (!state.managed) { membersUI.renderProfiles(config.profiles || []); roomsUI.renderRooms(); }
    $("room-name").textContent = roomsUI.roomName();
    if (!chatReadable()) {
      state.connected = false;
      $("connection").textContent = "工作目录状态暂时无法核对";
      return;
    }
    const [members, messages] = await Promise.all([resources.members.refresh(), resources.messages.refresh()]);
    if (!currentView(version) || !members || !messages || !state.membersReady || !state.messagesReady) return;
    state.connected = !updateConnection || updateConnection.connected;
    membersUI.renderMembers();
    refreshDetails();
    syncFailureSince = null;
    $("connection").textContent = "服务已连接";
    $("connection").classList.remove("offline");
    conversationUI.composerState();
  }

  function refresh({ background = false, reuse } = {}) {
    if (state.suspended || document.hidden || window.navigator?.onLine === false) return Promise.resolve();
    if (!refreshTask) {
      const round = {};
      refreshTask = sync(round, reuse).then(() => round).finally(() => {
        refreshTask = null; updateConnection?.ensure(); roomsUI.restoreRoomLink(); void collaborationUI.restoreLink(); roomsUI.recoverSelection();
      });
      refreshResult = refreshTask.then(() => round.configuration);
    }
    return background ? refreshTask : refreshResult;
  }

  function enterRoom() {
    collaborationUI.syncEntry?.();
    if (state.suspended) return;
    roomsUI.renderRooms(); conversationUI.composerState();
    if (!updateConnection) { void refresh(); return; }
    // hello owns the entry read. Opening the subscription first closes the
    // message race without reading the entire page twice.
    if (!updateConnection.ensure({ roomOnly: true }) && chatReadable()) {
      // Returning from the phone's Room list keeps the same live subscription,
      // but starts a new reading visit and catches up its visible messages.
      void resources.messages.refresh().catch(() => {});
    }
  }

  async function reconcileStream({ roomOnly = false, globalVersions, current = () => true } = {}) {
    await refreshTask;
    if (!current()) return;
    const reusable = topic => roomOnly && state.managed && state.catalogConnected &&
      state.catalog?.service_epoch === serverIdentity?.[1] && state.operator === state.catalog.operator &&
      typeof globalVersions?.[topic] === "string" && globalVersions[topic] === confirmedGlobalVersions[topic];
    const reuse = Object.fromEntries(["settings", "catalog", "platforms"].map(topic => [topic, reusable(topic)]));
    // The platform projection also contains Room references and display names.
    reuse.platforms &&= reuse.catalog;
    const round = await refresh({ background: true, reuse });
    if (!current() || !round) return;
    for (const topic of ["settings", "catalog"]) {
      if (round[topic]) confirmedGlobalVersions[topic] = globalVersions?.[topic];
    }
    // Configuration is independent of chat readiness. Confirm its reuse token
    // only after the authoritative shared read has actually succeeded.
    void Promise.resolve(round.configuration).then(results => {
      if (current() && results?.[0]?.status === "fulfilled" && platformRead.value) {
        confirmedGlobalVersions.platforms = globalVersions?.platforms;
      }
    });
  }

  const runtime = {
    $,
    notice,
    state,
    storage,
    taskViewPreference: createTaskViewPreference(storage, state),
    selectView,
    forgetRoomView: room => roomViews.forget(room),
    enterRoom,
    navigationChanged: navigation.sync,
    replaceNavigationURL: navigation.replaceURL,
    refreshCatalog: () => resources.catalog.refresh(),
    conversationToolsChanged: () => conversationToolsUI.render?.(),
    conversationVisibilityChanged: () => {
      conversationUI.conversationVisibilityChanged();
    },
    discussionBusy,
    setSelectOptions,
    refresh,
    platformRead,
    observe: (topic, { cached = false } = {}) => topic === "configuration"
      ? refreshConfiguration({ reusePlatforms: cached, reuseNotifications: cached && !!workspaceUI.workspaceView?.notificationsConnected })
      : resources[topic]?.refresh().catch(() => {}),
    changed: topic => resources[topic]?.invalidate(),
    wake: topic => resources[topic]?.wake(),
    supersede: topic => resources[topic]?.supersede(),
    rpc,
    reconcileChildren,
    get viewVersion() { return viewVersion; },
    currentView,
    dismissOnBackdrop,
    confirmAction
  };

  install(calendarUI,createCalendar({env,runtime,roomsUI,conversationUI,settingsUI,dateTimeUI,layoutUI}));
  install(userMenuUI, createUserMenu({ env, runtime, conversationUI, roomsUI, membersUI, settingsUI }));
  install(settingsUI, createSettings({
    env, runtime, connectionsUI, conversationUI, roomsUI, workspaceUI, policyUI, notificationsUI, onboardingUI, membersUI, dateTimeUI
  }));
  install(sharingUI, createConversationSharing({env, runtime, roomsUI}));
  install(roomsUI, createRooms({
    env, runtime, sharingUI, layoutUI, workspaceUI, conversationUI, settingsUI, membersUI, userMenuUI
  }));
  install(layoutUI, createLayout({
    env, roomsUI, conversationUI, runtime, notificationsUI, membersUI, settingsUI, userMenuUI, filesUI, calendarUI, environmentUI, conversationToolsUI, collaborationUI
  }));
  install(collaborationUI,createCollaboration({env,runtime,roomsUI,layoutUI,membersUI,conversationToolsUI}));
  install(filesUI, createFiles({env, runtime, layoutUI, membersUI, conversationToolsUI}));
  install(environmentUI, createEnvironment({env, runtime, layoutUI, conversationToolsUI}));
  install(conversationToolsUI, createConversationTools({env,runtime,sharingUI,roomsUI,layoutUI,filesUI,calendarUI,environmentUI,collaborationUI,membersUI}));
  install(workspaceUI, createWorkspace({
    env, runtime, notificationsUI, membersUI, roomsUI, conversationUI, settingsUI, connectionsUI, repositoryUI, sourceUI, profileUI
  }));
  install(notificationsUI, createNotifications({
    env, membersUI, workspaceUI, runtime, roomsUI, settingsUI, connectionsUI, onboardingUI, layoutUI, repositoryUI, sourceUI, profileUI
  }));
  install(membersUI, createMembers({onMemberChange:()=>interactionsUI.clearSensitive(),repositoryUI,sourceUI,
    env, runtime, notificationsUI, workspaceUI, onboardingUI, inboxUI, roomsUI, layoutUI, policyUI, conversationUI, connectionsUI, settingsUI, userMenuUI, profileUI
  }));
  install(policyUI, createPolicy({
    env, membersUI, runtime, settingsUI, conversationUI
  }));
  const platformMessages = createSelectedPlatformMessages(() => state.platformGuidance, env.platformMessageContributions);
  install(inboxUI, createInbox({
    env, settingsUI, notificationsUI, runtime, membersUI, policyUI, platformMessages
  }));
  install(conversationUI, createConversation({
    calendarUI, filesUI, platformMessages,
    env, runtime, roomsUI, membersUI, settingsUI, onTimelineChanged:() => interactionsUI.renderPlatformInteractions(), workspaceUI, layoutUI, userMenuUI
  }));
  let repositoryCards=null;
  install(interactionsUI, createPlatformInteractions({
    env, runtime, conversationUI, settingsUI, roomsUI, taskSets:conversationToolsUI.taskSets,
    cardFactories(context, providers){
      const selected=createSelectedPlatformCards({...context,notificationsUI},providers,connectionsUI);
      repositoryCards=selected.scion;
      return selected.factories;
    }
  }));
  install(connectionsUI, createConnections({
    env, settingsUI, runtime, repositoryUI, sourceUI, profileUI, onboardingUI, workspaceUI, notificationsUI, membersUI
  }));
  install(onboardingUI, createOnboarding({
    env, runtime, connectionsUI, profileUI, settingsUI, roomsUI, workspaceUI, notificationsUI, membersUI, sourceUI, repositoryUI
  }));
  const platformSettings = createSelectedPlatformSettings({
    env, runtime, interactionsUI, connectionsUI, settingsUI, onboardingUI, notificationsUI, workspaceUI, roomsUI
  });
  install(profileUI, platformSettings.role("profile"));
  install(sourceUI, {
    ...platformSettings.source.connection,
 get authorization(){return platformSettings.source.connection.authorization},
 get pending(){return platformSettings.source.connection.pending},
 get affected(){return platformSettings.source.connection.affected},
    get notifications() { return platformSettings.source.notifications; }
  });
  install(repositoryUI, platformSettings.role("repository"));

  const globalScope = () => []; // Service changes fence all readers in the stream owner.
  const roomScope = () => [...globalScope(), viewVersion, state.info];
  const memberIdentityScope = () => [...roomScope(), membersUI.selectedAgent()?.agent_id, membersUI.selectedAgent()?.membership_id];
  const memberScope = () => [...memberIdentityScope(), membersUI.agentTab];
  const memberToolsScope = () => [...memberIdentityScope(), membersUI.memberToolsView?.generation];
  const active = () => !state.suspended && !document.hidden && window.navigator?.onLine !== false;
  const detail = tab => !layoutUI.auxiliaryOpen && active() && $("activity-dialog").open && membersUI.agentTab === tab && !!membersUI.selectedAgent();
  const notificationVisible = () => !layoutUI.auxiliaryOpen && active() && !!state.catalog && !!workspaceUI.workspaceView &&
    (layoutUI.membersPanelOpen() || detail("platforms") || $("notification-detail").open);
  // Both categories share one reader and one throttle. A summary remains
  // pending until a read starts; diagnostics cannot make a hidden inspector
  // read the full subscription merely because the summary sidebar is open.
  let notificationSummaryPending = true;
  const notificationDiagnosticsVisible = () => active() && $("notification-detail").open &&
    !!workspaceUI.workspaceView && [sourceUI.notifications?.channel,"messages","workitems"].filter(Boolean).includes(workspaceUI.workspaceView.notificationChannel) &&
    !workspaceUI.workspaceView.notificationHistory;
  function readError(topic, error) {
    if (topic === "messages") state.messagesReady = false;
    if (topic === "members") state.membersReady = false;
    if (error.code === "identity" && ["settings", "catalog", "workspace", "members", "messages"].includes(topic)) updateConnection?.reconnect();
    if (["settings", "catalog", "workspace", "members", "messages"].includes(topic)) {
      initialViewFailed();
      syncFailureSince ??= env.performance.now();
      if (error.code === "busy" && env.performance.now() - syncFailureSince < 4500) return;
      if (["settings", "catalog"].includes(topic)) {
        state.catalogConnected = false;
        interactionsUI.syncTaskRooms();
        conversationToolsUI.render?.();
      }
      state.connected = false;
      $("connection").textContent = "暂时无法同步，正在核对；已有消息和草稿已保留。";
      $("connection").classList.add("offline"); conversationUI.composerState();
    }
  }
  function register(topic, read, enabled = active, scope = roomScope, interval) {
    resources[topic] = scheduler.resource(topic.split(":")[0], { scope, enabled, read, interval,
      onError: error => readError(topic, error) });
  }
  const observeChat = () => {
    if (roomsUI.failedDirect() && state.info) resources.messages.invalidate();
    if (chatReadable()) {
      for (const topic of ["members", "messages", "human_read", "interactions", "collaboration"]) resources[topic].invalidate();
    }
    conversationUI.composerState();
  };
  register("settings", async options => {
    const before = JSON.stringify(serverIdentity), result = await readSettings(options);
    if (updateConnection && !refreshTask && before !== JSON.stringify(serverIdentity)) updateConnection.ensure();
    return result;
  }, active, globalScope);
  register("catalog", async options => {
    const before = viewVersion, wasChatReadable = chatReadable(), result = await readCatalog(options);
    if (result && updateConnection && !refreshTask) {
      updateConnection.ensure();
      if (before !== viewVersion || !workspaceUI.workspaceView?.connected || !state.connected || !wasChatReadable && chatReadable()) {
        resources.workspace.invalidate(); observeChat();
      }
      roomsUI.recoverSelection();
    }
    return result;
  }, () => active() && state.managed, globalScope);
  register("workspace", async options => {
    await readWorkspace(options);
    if (options.current()) {
      if (!chatReadable()) { state.connected = false; conversationUI.composerState(); }
      else if (!state.connected && !refreshTask) observeChat();
    }
  }, () => active() && !!state.catalog, roomScope);
  register("messages", async options => {
    const result = await readMessages({ ...options, observation: !!workspaceUI.workspaceObservation() });
    if (result && options.current() && !refreshTask && !state.connected && !state.recovering && chatReadable()) resources.members.invalidate();
    return result;
  },
    () => active() && (!!state.info && (!!workspaceUI.workspaceObservation() || chatReadable())));
  register("members", async options => {
    const result = await readMembers(options);
    if (result && options.current() && state.messagesReady && state.membersReady && !state.recovering && chatReadable() && (!updateConnection || updateConnection.connected)) {
      state.connected = true; $("connection").textContent = "服务已连接"; $("connection").classList.remove("offline");
      conversationUI.composerState();
      membersUI.syncDirectDetail();
      finishInitialView();
    }
    return result;
  }, () => active() && chatReadable());
  register("collaboration",collaborationUI.refresh,()=>active() && !!roomsUI.selectedEntry()?.collaboration);
  register("calendar",calendarUI.refresh,()=>active() && chatReadable());
  register("human_read", conversationUI.pollHumanRead, () => active() && chatReadable());
  register("interactions", interactionsUI.refreshPlatformInteractions, () => active() && chatReadable());
  register("activity", membersUI.activity.read, () => detail("activity"), memberScope);
  register("inbox", inboxUI.refreshMemberInbox, () => detail("inbox") && !inboxUI.inboxView?.loading, memberScope);
  register("policy", policyUI.refreshMemberPolicy, () => detail("policy") && !policyUI.policyView?.loading && !policyUI.policyView?.saving && !policyUI.policyView?.needsRefresh && !policyUI.policyEditor, memberScope);
  resources.notifications = scheduler.resource("notifications", {
    scope: roomScope, enabled: notificationVisible,
    needed: () => notificationSummaryPending || notificationDiagnosticsVisible(),
    read: async options => {
      const summary = notificationSummaryPending;
      notificationSummaryPending = false;
      try { return await notificationsUI.loadNotificationSubscriptions(state.catalog, workspaceUI.workspaceView, options); }
      catch (error) { if (options.current()) notificationSummaryPending ||= summary; throw error; }
    },
    onError: error => readError("notifications", error),
  });
  register("tools", options => membersUI.loadCLITools(membersUI.memberToolsView, { background: true, ...options }),
    () => !layoutUI.auxiliaryOpen && active() && !!membersUI.memberToolsView && membersUI.toolsCurrent(membersUI.memberToolsView) &&
      ($("activity-dialog").open || $("notification-detail").open), memberToolsScope);
  register("platforms", async options => {
    platformRead.invalidate();
    await Promise.all([workspaceUI.loadWorkspacePlatforms({ background: true, ...options }),
      $("settings-dialog").open && settingsUI.settingsTab === "platforms" ? connectionsUI.loadPlatforms(options) : undefined]);
    if (options.current()) {
      if (Array.isArray(platformRead.value?.platform_guidance)) applyPlatformGuidance(platformRead.value.platform_guidance);
      notificationsUI.renderNotificationPlatforms();
      await interactionsUI.refreshEditableCards();
    }
  }, () => active() && !!state.catalog, globalScope);
  register("models", settingsUI.readModels, () => active() && settingsUI.modelsNeedRead(), globalScope);
  for (const [provider, feature, readState] of platformSettings.authorizationReaders) {
    register(`authorization:${provider}`, feature.readAuthorization, () => active() && !!readState(),
      () => [...globalScope(), readState()?.session_id, connectionsUI.platforms.formVersion]);
  }
  const repositoryCardTopic = platformSettings.repositoryAuthorizationKey || "repository-card";
  register(`authorization:${repositoryCardTopic}`,options=>repositoryCards?.read(options),()=>active() && chatReadable() && !!repositoryCards?.pending(),roomScope);
  function refreshDetails() {
    for (const topic of ["activity", "inbox", "policy", "collaboration"])
      if (resources[topic]) void resources[topic].refresh().catch(() => {});
    void resources.interactions.refresh().catch(() => {});
  }
  function refreshConfiguration({ reusePlatforms = false, reuseNotifications = false } = {}) {
    return Promise.allSettled([reusePlatforms ? workspaceUI.loadWorkspacePlatforms({ background: true, cached: true }) : resources.platforms.refresh(),
      reuseNotifications ? undefined : resources.notifications.refresh(), resources.tools.refresh(),
      resources.models.refresh(), ...[...platformSettings.authorizationReaders.map(([provider])=>provider),repositoryCardTopic].map(provider => resources[`authorization:${provider}`].refresh())]);
  }
  const streamIdentity = () => ({ installation_id: state.installationID,
    service_epoch: state.managed ? state.catalog?.service_epoch : serverIdentity?.[1],
    ...(state.info && !roomsUI.failedDirect() ? {room_id:state.info.room_id, room_instance:state.info.room_instance, room_service_epoch:state.info.service_epoch} : {}) });
  function streamStatus(connected) {
    if (state.authenticationUnavailable) { $("connection").textContent = authenticationMessage; return; }
    state.recovering = !connected;
    interactionsUI.renderPlatformInteractions();
    if (!connected) {
      state.messagesReady = state.membersReady = false;
      state.connected = false; $("connection").textContent = "实时同步已断开，正在重新核对…"; $("connection").classList.add("offline");
    } else if (state.connected && chatReadable()) {
      state.connected = true; $("connection").textContent = "服务已连接"; $("connection").classList.remove("offline");
    }
    conversationUI.composerState();
  }
  function invalidate(data) {
    const info = state.info;
    if (data.room_id && (!info || data.room_id !== info.room_id || data.room_instance !== info.room_instance || data.room_service_epoch !== info.service_epoch)) return;
    if (data.agent_id && (data.agent_id !== membersUI.selectedAgent()?.agent_id || data.membership_id !== membersUI.selectedAgent()?.membership_id)) {
      // Member status, subscription summaries and conversation cards cover the
      // whole Room; private inspectors only observe the selected membership.
      if (!["members", "notifications", "interactions"].includes(data.topic)) return;
    }
    delete confirmedGlobalVersions[data.topic];
    if (data.topic === "notifications" && data.kind !== "diagnostics") notificationSummaryPending = true;
    if (data.topic === "authorization") for (const provider of [...platformSettings.authorizationReaders.map(([provider])=>provider),repositoryCardTopic]) resources[`authorization:${provider}`].invalidate();
    else resources[data.topic]?.invalidate();
  }
  function wakeDetails() { for (const resource of Object.values(resources)) resource.wake(); }
  document.addEventListener("toggle", wakeDetails, true);
  document.addEventListener("close", wakeDetails, true);
  window.addEventListener("focus", wakeDetails);

  for (const button of document.querySelectorAll("[data-refresh-icon]")) button.replaceChildren(createRefreshIcon(document));
  dateTimeUI.mount();
  calendarUI.mount();
  collaborationUI.mount();
  settingsUI.mount();
  roomsUI.mount();
  layoutUI.mount();
  workspaceUI.mount();
  filesUI.mount();
  environmentUI.mount();
  sharingUI.mount();
  conversationToolsUI.mount();
  notificationsUI.mount();
  membersUI.mount();
  policyUI.mount();
  inboxUI.mount();
  conversationUI.mount();
  interactionsUI.mount();
  connectionsUI.mount();
  onboardingUI.mount();
  userMenuUI.mount();

  roomsUI.restoreManagement();
  $("app-loading-retry").addEventListener("click", () => {
    $("app-loading-retry").disabled = true;
    void refresh({ background:true });
  });

  let sessionController;
  if (!overrides.request) {
    let recoveryStorage; try { recoveryStorage = globalThis.sessionStorage; } catch {}
    sessionController = installSessionController({ read: async () => { const value = await request("/v1/access/session"); sessionController?.restore(value); return value; }, renew: () => request("/v1/access/session/renew", {}),
      document, location: window.location, storage: recoveryStorage,
      beforeLogin: () => {
        conversationUI.saveDraft?.();
        interactionsUI.resetPlatformInteractions();
        conversationToolsUI.taskSets.close(true);
      },
      changed: unavailable => {
        state.authenticationUnavailable = unavailable;
        interactionsUI.renderPlatformInteractions();
        if (unavailable) { $("connection").textContent = authenticationMessage; $("connection").classList.add("offline"); }
        else { void refresh({background:true}); }
        conversationUI.composerState();
      } });
    window.addEventListener("pagehide", () => sessionController.stop(), { once:true });
    window.addEventListener("pageshow", () => sessionController.start());
  }
  await refresh();
  updateConnection = createUpdateConnection({ env, identity: streamIdentity, reconcile: reconcileStream, invalidate,
    status: streamStatus, fence: () => scheduler.reset(), authenticate: () => request("/v1/access/session") });
  if (!state.suspended) updateConnection.start();

  if (window.location?.hash === "#platform-settings" && state.catalogConnected) {
    window.history?.replaceState(null,"",window.location.pathname+window.location.search);
    await settingsUI.openSettings("platforms");
  }

  if (state.catalogConnected) await sourceUI.restoreAuthorization();
  if (state.catalogConnected) await profileUI.restoreAuthorization();

  navigation.mount();
  lifecycle.mount();

  document.addEventListener("visibilitychange", conversationUI.updateMessageViewing);

  document.addEventListener("toggle", conversationUI.scheduleMessageViewing, true);

  document.addEventListener("close", conversationUI.scheduleMessageViewing, true);

  window.addEventListener("pagehide", conversationUI.leaveConversation);

  window.addEventListener("pagehide", conversationUI.saveDraft);

  return {
    refresh,
    reads: {
      settings: readSettings, catalog: readCatalog, workspace: readWorkspace,
      chat: readChat, messages: readMessages, members: readMembers,
      configuration: readConfiguration, details: readDetails,
      human_read: conversationUI.pollHumanRead,
      platforms: workspaceUI.loadWorkspacePlatforms,
      notifications: options => state.catalog && workspaceUI.workspaceView
        ? notificationsUI.loadNotificationSubscriptions(state.catalog, workspaceUI.workspaceView, options) : Promise.resolve(),
      tools: options => membersUI.memberToolsView && membersUI.toolsCurrent(membersUI.memberToolsView)
        ? membersUI.loadCLITools(membersUI.memberToolsView, { background: true, ...options }) : Promise.resolve(),
      interactions: interactionsUI.refreshPlatformInteractions,
      activity: membersUI.activity.read,
      inbox: inboxUI.refreshMemberInbox, policy: policyUI.refreshMemberPolicy,
    },
    openNotificationSource: notificationsUI.openNotificationSource,
    selectedAgent: membersUI.selectedAgent,
    notificationSource: notificationsUI.currentSource
  };
}
