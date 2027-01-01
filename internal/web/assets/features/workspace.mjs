import { createMemberDirectories } from "./member-directories.mjs";
import { directoryErrors } from "./directory-picker.mjs";
import { resolveAgentName } from "../agent-names.mjs";
import { randomUUID } from "../random-id.mjs";
import { captureReturnView } from "../view-return.mjs";
import { beginRead } from "../read-state.mjs";
import { createWorkspaceSelector, workspaceDirectoryLabel } from "./workspace-selector.mjs";
import { bindDialogClose } from "../dialogs.mjs";
// Workspace configuration, platform choices and durable operation recovery.
export function createWorkspace({ env, runtime, notificationsUI, membersUI, roomsUI, conversationUI, settingsUI, connectionsUI, repositoryUI = {}, sourceUI = {}, profileUI = {} }) {
  const { document, window, Option, request, requestAnimationFrame } = env;
  const { state, $, notice, refresh, storage } = runtime;

  // Scoped to a Room instance and operator. Durable operation IDs can survive
  // service epochs; notification drafts are invalidated when the epoch changes.
  let workspaceView = null;
  let workspaceReturn = null;

  const directories = createMemberDirectories({ env, runtime, membersUI, workspaceView: () => workspaceView, isDirect:roomsUI.isDirect, busy: () => workspaceFormBusy() || roomsUI.managementBusy() || !!state.catalog?.busy, submit: change => submitWorkspace(false, change), changed:renderWorkspace });
  const selector = createWorkspaceSelector({env,runtime,directories:directories.composer,
    closeMenu:() => conversationUI.closeComposerMenu(false),opener:workspaceOpener,openSettings:openWorkspace,
    retry:() => submitWorkspace(true), refreshStatus:refresh, newOperation:resetWorkspacePending});

  const workspaceKey = (room, operator) => JSON.stringify(["teamx.workspace", room.room_instance, operator]);

  const workspaceStages = { waiting: "正在结清旧执行", preparing: "正在初始化目录与绑定", committing: "正在保存配置", sessions: "正在更新成员 Session", completed: "设置已生效" };

  const workspaceErrors = { interrupted: "服务曾中断，请核查后重试。", cleanup_failed: "旧执行未能结清，请先检查服务状态。", preparation_failed: "初始化失败，原配置和目录现场已保留，请检查仓库、认证或目标目录。", commit_unknown: "配置提交结果待核查，请重新打开服务后查看状态。", session_failed: "成员 Session 更新未完成，请核查后重试。", credential_missing: "凭据缺失，请检查服务端凭据或指定的环境变量。" };

  function workspaceBusy() {
    return !!workspaceView && (workspaceView.sending || !!workspaceView.pending ||
      !!workspaceView.data?.operation && workspaceView.data.operation.status !== "completed");
  }

  function workspaceCanRevise() {
    return workspaceView?.data?.operation?.status === "failed" && workspaceView.data.can_revise === true;
  }

  function workspaceFormBusy() {
    return workspaceView?.sending || !!workspaceView?.pending || workspaceBusy() && !workspaceCanRevise();
  }

  function saveWorkspacePending(ws) {
    try {
      if (ws.pending) storage?.setItem(ws.key, JSON.stringify(ws.pending));
      else storage?.removeItem(ws.key);
    } catch { /* The server still retains accepted operation IDs. */ }
  }

  function selectWorkspace(room, operator) {
    const key = room && workspaceKey(room, operator);
    const notificationEpoch=JSON.stringify([state.catalog?.service_epoch,room?.service?.service_epoch]);
    if (key === workspaceView?.key) {
      if(!workspaceView)return;
      if(workspaceView.notificationEpoch!==notificationEpoch){
        notificationsUI.invalidateNavigation();notificationsUI.stopRangeChatSearch();$("notification-detail").close();
        // Workspace operation recovery keeps its durable key; notification forms
        // and requests must start afresh across manager or Room service epochs.
        sourceUI.clearWorkspaceState?.(workspaceView);
        for(const field of Object.keys(workspaceView))if(field!=="platformsRead" && /^(notification|lark|repository|messages|memberSource|memberPlatform|memberTool|platforms|repositoryPlatforms)/.test(field))delete workspaceView[field];
        delete workspaceView.allSubscriptions;delete workspaceView.retiredSources;
        delete workspaceView.allPlatforms;membersUI.resetTools();
        workspaceView.notificationEpoch=notificationEpoch;
        if($("activity-dialog").open && membersUI.selectedAgent())void membersUI.openMemberTools(membersUI.selectedAgent());
      }
      return;
    }

    directories.picker.close();
    selector.close(false);
    conversationUI.closeComposerMenu(false);
    membersUI.resetTools();
    $("notification-detail").close();
    $("workspace-dialog").close();
    workspaceView = room ? { room: { room_id: room.room_id, room_instance: room.room_instance }, operator, key,
      notificationEpoch, data: null, sending: false, pending: null, closeOnComplete: null, error: "", formVersion: null, missing: false, connected: false } : null;
    if (!workspaceView) return;
    try {
      const pending = JSON.parse(storage?.getItem(key));
      if (/^[a-f0-9]{32}$/.test(pending?.operation_id)) {
        workspaceView.pending = { operation_id: pending.operation_id };
        workspaceView.closeOnComplete = pending.operation_id;
      }
    } catch { /* Never replay requests from storage. */ }
  }

  function workspaceObservation() {
    const ws = workspaceView;
    if (ws?.data?.observation && workspaceBusy()) return ws.data.observation;
    const room = roomsUI.selectedEntry();
    if (roomsUI.failedDirect(room)) {
      return {room_id:room.room_id, room_instance:room.room_instance, service_epoch:state.catalog.service_epoch};
    }
    if (ws?.data?.directory_error && !room?.service) {
      return { ...ws.room, service_epoch: state.catalog.service_epoch };
    }
    return null;
  }

  async function syncWorkspace(catalog, { current = () => true, onFailure = () => {} } = {}) {
    const room = roomsUI.selectedEntry(catalog);
    selectWorkspace(room, catalog.operator);
    const ws = workspaceView;
    if (!ws) { renderWorkspace(); return; }
    const context = ws.notificationEpoch;
    const valid = () => current() && ws === workspaceView && context === ws.notificationEpoch &&
      catalog.service_epoch === state.catalog?.service_epoch;
    let completed = false;
    const query = (operationID = "") => {
      const params = new URLSearchParams({ service_epoch: catalog.service_epoch, caller_id: ws.operator, ...ws.room });
      if (operationID) params.set("operation_id", operationID);
      return request(`/v1/workspace?${params}`);
    };
    try {
      let data = await query();
      if (!valid()) return;
      if (ws.pending && data.operation?.operation_id !== ws.pending.operation_id) {
        try { data = await query(ws.pending.operation_id); }
        catch (error) {
          if (error.code !== "operation_not_found") throw error;
          ws.missing = true;
          ws.error = "未查到原操作收据，无法确认凭据是否曾保存。不会自动重发；可重新选择连接并显式申请新操作。";
        }
      }
      if (!valid()) return;
      const operation = data.operation, previous = ws.data?.operation;
      completed = operation?.status === "completed" && (ws.closeOnComplete === operation.operation_id ||
        previous?.operation_id === operation.operation_id && previous.status === "running");
      ws.data = data; ws.connected = true;
      if (ws.queryFailed && !ws.missing) { ws.error = ""; ws.queryFailed = false; }
      if (ws.pending && ws.pending.operation_id === data.operation?.operation_id) {
        ws.pending = null; ws.missing = false; ws.error = ""; saveWorkspacePending(ws);
      }
    } catch (error) {
      if (!valid()) return;
      ws.queryFailed = true; ws.connected = false; ws.error = "暂时无法查询工作目录，正在重连；不会自动重发操作。";
      renderWorkspace(); onFailure(error);
    }
    if (!valid()) return;
    renderWorkspace();
    if (completed) completeWorkspace(ws);
  }

  function workspaceBackend(kind) {
    return repositoryUI.backend?.(kind) || sourceUI.backend?.(kind) || {kind:"git",provider:"",suffix:".git",bindingRequired:false,requireVerified:false,bindingLabel:"绑定平台连接",emptyConnections:"平台",permissionHint:"选择同类型连接，应用时核实仓库访问权限。",credentialLabel:()=>"平台连接已配置"};
  }

  function repositoryKinds() {
    const data = workspaceView?.data;
    return Array.isArray(data?.repository_kinds) ? data.repository_kinds : data?.managed_repositories === false ? [] : null;
  }

  function renderWorkspacePlatforms() {
    const ws = workspaceView;
    if (!ws) return;
    const options = [new Option("请选择已有连接", "")];
    if (ws.data?.workspace?.binding && !ws.data.workspace.binding.platform_id) options.push(new Option("保留当前旧认证（尚未迁移）", "keep"));
    const backend = workspaceBackend($("workspace-kind").value), provider=backend.provider;
    for (const item of ws.repositoryPlatforms || ws.platforms || []) {
      if (item.provider !== provider || backend.requireVerified && item.validation?.status !== "valid") continue;
      options.push(new Option(`${item.name} · ${item.validation.username || item.validation.account?.id?.value || ""} · ${item.url}`, item.id));
    }
    $("workspace-connection").replaceChildren(...options);
    $("workspace-connection").value = ws.selectedPlatform || "";
  }

  async function loadWorkspacePlatforms({ background = false, cached = false, current: valid = () => true, onFailure = () => {} } = {}) {
    const ws = workspaceView, epoch = state.catalog?.service_epoch, context = ws?.notificationEpoch;
    if (!ws || !epoch) return;
    const read = ws.platformsRead = (ws.platformsRead || 0) + 1;
    const current = () => valid() && ws === workspaceView && state.catalog?.service_epoch === epoch && context === ws.notificationEpoch && read === ws.platformsRead;
    ws.platformsLoading = true;
    const finish = beginRead(env, ws, "platformsReadState", () => { if (current()) renderWorkspace(); });
    let failed = false;
    try {
      const data = await runtime.platformRead.read({ cached });
      if (!current()) return;
      const changed = JSON.stringify(ws.allPlatforms) !== JSON.stringify(data.platforms);
      ws.platformsConnected = true;
      ws.allPlatforms = data.platforms;
      ws.repositoryPlatforms = data.platforms.filter(item => sourceUI.supports?.(item) || repositoryUI.supports?.(item));
      ws.repositoryPlatformsError = "";
      ws.platforms = data.platforms.filter(item => sourceUI.supports?.(item));
      ws.larkPlatforms = data.platforms.filter(item=>profileUI.supports?.(item));
      ws.platformsError = ws.platforms.length ? "" : "尚无平台，请先管理平台。";
      if (!background || changed) renderWorkspacePlatforms();
    } catch (error) { if (current()) { failed = true; ws.platformsConnected = false; ws.platformsError = "平台加载失败，请重新打开通知源重试。"; ws.repositoryPlatformsError = "平台加载失败，请重新打开工作目录设置重试。"; onFailure(error); } }
    finally { if (current()) ws.platformsLoading = false; finish(failed); }
  }

  function fillWorkspaceForm() {
    const ws = workspaceView;
    const operation = ws?.data?.operation;
    const unfinished = operation && ["running", "failed"].includes(operation.status);
    const formVersion = ws?.data && JSON.stringify([ws.data.workspace_version, unfinished ? operation.operation_id : ""]);
    if (!ws?.data || ws.formVersion === formVersion) return;
    const current = ws.data.workspace || {}, suggestion = ws.data.suggestions || {};
    const target = unfinished ? operation.target || current : current;
    ws.formVersion = formVersion;
    $("workspace-root").value = current.root || "workspaces";
    // Suggestions only prefill text. Their checkboxes remain off until selected.
    $("workspace-repository").checked = !!target.repository;
    const kinds = repositoryKinds();
    const preferred = target.repository?.kind || suggestion.repository?.kind || "git";
    $("workspace-kind").value = !kinds || kinds.includes(preferred) ? preferred : kinds[0] || preferred;
    $("workspace-repo-url").value = target.repository?.url || suggestion.repository?.url || "";
    $("workspace-branch").value = target.repository ? target.repository.branch || "" : suggestion.repository?.branch || "main";
    $("workspace-platform").checked = !!target.binding;
    ws.selectedPlatform = target.binding?.platform_id || (current.binding ? "keep" : "");
    renderWorkspacePlatforms();

  }

  function renderWorkspace() {
    notificationsUI.renderNotifications();
    const ws = workspaceView, data = ws?.data, current = data?.workspace, op = data?.operation;
    const entry = $("workspace-trigger"), shortcut = $("workspace-shortcut");
    entry.hidden = !state.managed || !ws || !!roomsUI.remoteConversation?.();
    entry.disabled = shortcut.disabled = !data || !ws.connected;
    $("workspace-select-settings").hidden = data?.managed_repositories === false;
    const {label,path,mode} = workspaceDirectoryLabel(current, data?.members, !roomsUI.isDirect());
    shortcut.hidden = entry.hidden || mode === "default";
    $("workspace-menu-label").textContent = $("workspace-label").textContent = label;
    entry.title = shortcut.title = `工作目录：${path}`;
    const status = ws?.pending ? "提交结果待确认" : op?.status === "running" ? workspaceStages[op.phase] || "正在应用"
      : op?.status === "failed" ? workspaceCanRevise() ? "初始化失败 · 可修改后重新应用" : "设置未完成 · 请核查后重试"
      : op?.status === "completed" ? "设置已生效" : "";
    const summary = !ws?.pending && op?.status === "completed" ? "" : status;
    $("workspace-summary").textContent = summary;
    $("workspace-summary").hidden = !summary || !state.managed || !ws;
    directories.render();
    selector.render();
    if (!$("workspace-dialog").open) return;
    fillWorkspaceForm();
    $("workspace-current").textContent = current ? `当前目录：${current.root} · 配置版本 ${data.workspace_version}` : "沿用原成员目录";
    $("workspace-paths").replaceChildren(...(data?.members || []).map(member => {
      const item = document.createElement("li"); item.textContent = `${resolveAgentName(state.members, member.agent_id, member.membership_id)} · ${member.directory_source === "external" ? "指定目录" : "默认目录"}：${member.effective_directory || member.workspace}（默认：${member.default_directory || member.workspace}）`; return item;
    }));
    const kinds = repositoryKinds();
    const repositories = kinds ? kinds.length > 0 : data?.managed_repositories !== false;
    for (const option of $("workspace-kind").options) {
      option.disabled = !!kinds && !kinds.includes(option.value);
      option.hidden = option.disabled;
    }
    $("workspace-repository-option").hidden = !repositories;
    const repo = !!current?.repository, binding = !!current?.binding;
    const backend = workspaceBackend($("workspace-kind").value);
    if (backend.bindingRequired) $("workspace-platform").checked = true;
    const git = repositories && $("workspace-repository").checked, bound = git && $("workspace-platform").checked;
    $("workspace-kind").disabled = repo;
    $("workspace-binding-label").textContent = backend.bindingLabel;
    $("workspace-fields").disabled = !data || !ws.connected || workspaceFormBusy() || roomsUI.managementBusy();
    $("workspace-root").readOnly = true;
    $("workspace-root-hint").textContent = repo ? "默认仓库目录已固定；指定目录不会被仓库初始化修改。" : git
      ? "首次关联会在新的受管仓库目录中分别 clone；旧目录文件保留。" : "TeamX 管理各成员的默认目录。可从聊天框的「＋ → 工作目录」切换目录。";
    $("workspace-repository").disabled = repo || !repositories;
    $("workspace-repo-url").readOnly = repo;
    $("workspace-branch").readOnly = repo;
    $("workspace-platform").disabled = binding || backend.bindingRequired;
    $("workspace-git-fields").hidden = !git;
    $("workspace-platform-fields").hidden = !bound;
    $("workspace-git-auth-hint").hidden = bound || !repositories;
    $("workspace-repo-url").required = git;
    $("workspace-repo-url").disabled = !git;
    $("workspace-connection").disabled = !bound;
    $("workspace-connection-feedback").textContent = !ws.allPlatforms && !ws.platformsReadState?.failed ? ws.platformsReadState?.slow ? "正在读取平台…" : "" : ws.repositoryPlatformsError || ($("workspace-connection").children.length <= 1 ? `尚无可选的 ${backend.emptyConnections} 连接，请先管理平台。` : backend.permissionHint);
    $("workspace-credential-status").hidden = !binding;
    $("workspace-credential-status").textContent = binding ? data.credential_status === "configured" ? current.binding.platform_id ? workspaceBackend(current.repository?.kind).credentialLabel(current.binding) : "旧凭据已配置（远端权限未验证）" : "凭据缺失，请检查平台或旧认证。" : "";
    $("workspace-status").textContent = status;
    notice("workspace-error", ws.error || (op?.status === "failed" ? workspaceErrors[op.error_code] || "操作未完成，请检查服务状态。" : ""));
    $("workspace-operation-detail").hidden = !op && !ws.pending;
    $("workspace-operation-target").textContent = op ? JSON.stringify({ operation_id: op.operation_id, status: op.status, phase: op.phase, target: op.target }, null, 2) : ws.pending?.operation_id || "";
    $("workspace-apply").disabled = !data || !ws.connected || workspaceFormBusy() || roomsUI.managementBusy() ||
      state.draft.sending || !!state.draft.pending || state.draft.restartStarting || !!state.draft.restartRequest || state.restart?.status === "running";
    $("workspace-apply").textContent = ws.sending ? "正在提交…" : workspaceCanRevise() ? "修改并重新应用" : git ? repo ? "应用绑定设置" : "绑定并初始化" : "应用";
    $("workspace-retry").hidden = op?.status !== "failed" || !!ws.pending;
    $("workspace-retry").disabled = ws.sending || !ws.connected || !!state.catalog?.busy;
    $("workspace-new").hidden = !ws.missing;
    $("workspace-refresh").hidden = !(ws.pending || ws.error || !ws.connected || op?.status === "running" || op?.status === "failed");
    $("workspace-refresh").disabled = ws.sending;
  }

  function platformProjectFromRepository(value, provider = sourceUI.provider || "") {
    if(sourceUI.supports?.(provider))return sourceUI.projectFromRepository(value);
    // Match the server's HTTPS origin and project-path rules. Keep explicit ports
    // (including :443) so the derived origin exactly matches the repository host.
    const raw = value.trim(), parts = /^https:\/\/([^/?#]+)(\/[^?#]*)?$/.exec(raw);
    const invalid = () => new Error("请填写有效的仓库 HTTPS URL，以解析平台仓库；地址不能含用户名、密码、Token 或查询参数。");
    if (!parts || raw.length > 4096 || /[\s\\]/.test(raw)) throw invalid();
    let url;
    try { url = new URL(raw); } catch { throw invalid(); }
    if (!url.hostname || url.username || url.password) throw invalid();
    const path = (parts[2] || "").replace(/^\//, "").replace(/\/$/, "");
    const project=path;
    if (path.length > 2048 || !project.includes("/") || project.split("/").some(part =>
      !/^[A-Za-z0-9_.-]+$/.test(part) || part === "." || part === "..")) throw invalid();
    return { provider, url: `https://${parts[1].toLowerCase()}`, project };
  }

  function workspaceTarget() {
    const old = workspaceView.data.workspace;
    const git = $("workspace-repository").checked;
    const target = { root: old?.root || "workspaces" };
    if (old?.member_directories) target.member_directories = { ...old.member_directories };
    if (git) {
      const kind = $("workspace-kind").value || "git", backend=workspaceBackend(kind);
      const kinds = repositoryKinds();
      if (kinds && !kinds.includes(kind)) throw new Error("当前部署不支持此仓库类型。");
      target.repository = old?.repository ? { ...old.repository } : { url: $("workspace-repo-url").value.trim() };
      if (!old?.repository) target.repository.kind = kind;
      if (!old?.repository && $("workspace-branch").value.trim()) target.repository.branch = $("workspace-branch").value.trim();
      if ($("workspace-platform").checked) {
        target.binding = platformProjectFromRepository(target.repository.url, backend.provider);
        if (!old?.repository) {
          target.repository.url = `${target.binding.url}/${target.binding.project}${backend.suffix}`;
          $("workspace-repo-url").value = target.repository.url;
        }
        const selected = $("workspace-connection").value;
        if (selected === "keep") {
          if (!old?.binding || old.binding.platform_id) throw new Error("请选择平台。");
          target.binding = { ...old.binding };
        } else {
          const connection = (workspaceView.repositoryPlatforms || workspaceView.platforms)?.find(item => item.id === selected);
          if (!connection || backend.requireVerified && connection.validation?.status !== "valid") throw new Error("请选择已验证的平台，或前往管理平台。");
          if (connection.provider !== target.binding.provider || connection.url !== target.binding.url) throw new Error("所选连接与仓库实例不一致。");
          target.binding.platform_id = connection.id;
        }
      }
    }
    // Reject embedded credentials before any non-sensitive request is retained.
    for (const value of [target.repository?.url, target.binding?.url].filter(Boolean)) {
      let url;
      try { url = new URL(value); } catch { throw new Error("请填写有效的 HTTPS 地址。"); }
      if (url.protocol !== "https:" || url.username || url.password || url.search || url.hash) throw new Error("请使用无用户名、密码、Token 或查询参数的 HTTPS 地址。");
    }
    return target;
  }

  function clearSubmittedDirectoryDraft(ws) {
    const submitted = ws.directorySubmitted;
    if (submitted && ws.directoryDrafts?.get(submitted.key) === submitted.draft) ws.directoryDrafts.delete(submitted.key);
    ws.directorySubmitted = null;
  }

  function completeWorkspace(ws) {
    const composer = ws.directorySubmitted?.key === "composer";
    clearSubmittedDirectoryDraft(ws);
    ws.closeOnComplete = null;
    if (ws !== workspaceView) return;
    directories.render();
    if (composer) selector.close();
    $("workspace-dialog").close();
  }

  async function submitWorkspace(retry = false, directoryChange = null) {
    const ws = workspaceView;
    if (!ws || ws.sending || !ws.connected || (retry ? !!ws.pending || !!state.catalog?.busy || ws.data?.operation?.status !== "failed" : directoryChange ? workspaceFormBusy() || roomsUI.managementBusy() : $("workspace-apply").disabled)) return;
    let payload;
    try {
      payload = { ...ws.room, service_epoch: state.catalog.service_epoch, caller: { kind: "human", id: ws.operator },
        operation_id: retry ? ws.data.operation.operation_id : randomUUID().replaceAll("-", "") };
      if (!retry) {
        payload.expected_version = directoryChange?.version ?? ws.data.workspace_version; payload.target = directoryChange?.target || workspaceTarget();
        if (workspaceCanRevise()) payload.replaces_operation_id = ws.data.operation.operation_id;
        if (!directoryChange && payload.target.binding?.platform_id) payload.platform_version = (ws.repositoryPlatforms || ws.platforms).find(item => item.id === payload.target.binding.platform_id).version;
      }
    } catch (error) { ws.error = error.message; renderWorkspace(); return; }
    if (directoryChange) ws.directorySubmitted = { key:directoryChange.draftKey, draft:ws.directoryDrafts.get(directoryChange.draftKey) };
    runtime.supersede("workspace");
    ws.pending = { operation_id: payload.operation_id }; ws.missing = false; saveWorkspacePending(ws);
    ws.closeOnComplete = payload.operation_id;
    ws.sending = true; ws.error = "";

    renderWorkspace(); conversationUI.composerState(); membersUI.renderMembers(); roomsUI.renderRooms();
    try {
      const op = await request(retry ? "/v1/workspace/retry" : "/v1/workspace/apply", payload);
      if (!op.unchanged) ws.data.operation = op;
      ws.pending = null; saveWorkspacePending(ws);
      if (op.unchanged) completeWorkspace(ws);
    } catch (error) {
      if (["request", "identity", "conflict", "capacity", "busy", ...Object.keys(directoryErrors)].includes(error.code)) {
        ws.closeOnComplete = null;
        ws.pending = null; saveWorkspacePending(ws);
        ws.error = directoryErrors[error.code] || (error.code === "conflict" ? "配置已变化，请查看最新状态后重新应用。" : "请求被拒绝，请核对配置、当前房间和服务状态；共享连接变化后请重新打开设置加载连接。");
      } else ws.error = "提交结果尚未确认，正在查询原操作；不会自动重发。";
    } finally {
      ws.sending = false;
      await refresh(); renderWorkspace(); conversationUI.composerState(); roomsUI.renderRooms();
    }
  }

  function workspaceOpener() {
    return $("workspace-shortcut").hidden ? $("compose-more") : $("workspace-shortcut");
  }

  async function openWorkspace() {
    if (!workspaceView) return;
    selector.close(false);
    conversationUI.closeComposerMenu(false);
    workspaceReturn = captureReturnView(env, runtime, { opener: document.activeElement === $("workspace-select-settings") ? workspaceOpener() : document.activeElement || workspaceOpener() });
    $("workspace-dialog").showModal(); renderWorkspace(); $("close-workspace").focus(); await loadWorkspacePlatforms();
  }

  function mount() {
    directories.mount();
    selector.mount();

    bindDialogClose({dialog:$("workspace-dialog"), button:$("close-workspace")});

    $("workspace-dialog").addEventListener("close", () => {
      if ($("notification-detail").open) (sourceUI.notifications?.projectFocus() || $("notification-title")).focus();
      else workspaceOpener().focus();
      const back = workspaceReturn; workspaceReturn = null;
      back?.restore(workspaceOpener());
    });

    $("workspace-kind").addEventListener("change", () => { if (workspaceView) workspaceView.selectedPlatform = ""; renderWorkspacePlatforms(); renderWorkspace(); });

    for (const id of ["workspace-repository", "workspace-platform"]) $(id).addEventListener("change", renderWorkspace);

    $("workspace-connection").addEventListener("change", () => { if (workspaceView) workspaceView.selectedPlatform = $("workspace-connection").value; });

    $("workspace-manage-platforms").addEventListener("click", async () => {
      await settingsUI.openSettings("platforms", $("workspace-manage-platforms"));
    });

    $("workspace-form").addEventListener("submit", event => { event.preventDefault(); return submitWorkspace(); });

    $("workspace-retry").addEventListener("click", () => submitWorkspace(true));

    $("workspace-refresh").addEventListener("click", async () => { await refresh(); await loadWorkspacePlatforms(); });

    $("workspace-new").addEventListener("click", resetWorkspacePending);
  }

  function resetWorkspacePending() {
    const ws = workspaceView;
    if (!ws?.missing || ws.sending) return;
    ws.pending = null; ws.missing = false; ws.error = "请核对目标后显式应用；原请求不会自动重发。";
    saveWorkspacePending(ws); renderWorkspace(); conversationUI.composerState(); roomsUI.renderRooms();
  }

  return {
    mount,
    renderWorkspace,
    renderMemberDirectory: directories.render,
    selectWorkspace,
    get workspaceView() { return workspaceView; },
    loadWorkspacePlatforms,
    workspaceBusy,
    workspaceObservation,
    workspaceKey,
    workspaceStages,
    syncWorkspace
  };
}
