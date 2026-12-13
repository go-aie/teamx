import {renderBrowserSetup, macChecks, macStatus, changeMac, authorizeMac} from "./local-computer.mjs";
import { randomUUID } from "../random-id.mjs";

// Connection settings read local state. Only explicit validate/save actions
// contact the Computer; credentials are never written to browser storage.
export function createComputerSettings({env, runtime, onLocalChange}) {
  const {request, setTimeout, clearTimeout} = env;
  const {$, state} = runtime;
  let current, saving = false, generation = 0, timer = null, operation = null, unconfirmed = false;
  const feedback = message => { $("computer-feedback").textContent = message; };
  const active = () => $("settings-dialog").open && !$("computer-settings").hidden;
  const epoch = () => state.managed ? state.catalog?.service_epoch : state.info?.service_epoch;
  const pending = op => op && !["completed", "failed"].includes(op.status);
  const docker = () => $("computer-runtime-mode").value === "docker";
  const disabling = () => current?.can_disable && !$("computer-enabled").checked;
  const storageKey = () => `teamx.computer.operation.${current?.installation_id}`;
  const remember = id => { try { runtime.storage?.setItem(storageKey(), id); } catch { /* Optional storage. */ } };
  const forget = () => { try { runtime.storage?.removeItem(storageKey()); } catch { /* Optional storage. */ } };
  let detail = "";
  function showDetail(kind) {
    detail = kind;
    $("computer-heading").hidden = !!kind;
    $("mac-access").hidden = !current?.local || kind === "computer";
    $("mac-manage").hidden = kind === "mac";
    $("mac-detail").hidden = $("mac-options").hidden = kind !== "mac";
    $("computer-agent").hidden = kind === "mac";
    $("computer-manage").hidden = kind === "computer";
    $("computer-detail").hidden = kind !== "computer";
    if (kind === "mac" && current.local.enabled && !current.local.browser_only) void checkPermissions();
    if (kind === "mac") renderMac();
    if (kind) $(kind+"-back").focus();
  }
  function back() {
    if (!detail) return false;
    if (saving) return true;
    const previous = detail;
    if (previous === "computer") {
      $("computer-credential").value = "";
      $("computer-advanced").open = false;
      if (current) fill();
      if (!unconfirmed) feedback("");
    } else {
      $("mac-retention").open = false;
      $("mac-feedback").textContent = "";
    }
    showDetail("");
    render();
    scheduleRefresh();
    $(previous+"-manage").focus();
    return true;
  }
  function clear() {
    showDetail("");
    $("computer-advanced").open = false;
    missingPermissions = false;
    $("mac-retention").open = false;
    $("mac-feedback").textContent = "";
    feedback("");
    generation++; clearTimeout(timer); timer = null;
    $("computer-credential").value = "";
  }
  let macSaving = false, recovering = false, checkID = 0, missingPermissions = false;
  async function checkPermissions() {
    const data = current, id = ++checkID;
    const status = $("mac-check-status"), button = $("mac-reauthorize");
    const valid = () => id === checkID && active() && !$("mac-options").hidden &&
      current?.installation_id === data.installation_id && current.local?.version === data.local.version;
    $("mac-permission-list").hidden = true;
    status.textContent = "正在检查系统权限…";
    button.hidden = true;
    try {
      const result = await changeMac(request, state.operator, data, "permissions");
      if (!valid()) return;
      if (!macChecks.every(([key]) => typeof result[key] === "boolean")) throw new Error();
      status.textContent = "";
      for (const [key] of macChecks) {
        const item = $("mac-check-" + key);
        item.textContent = result[key] ? "已授权" : "未授权";
        item.dataset.granted = String(result[key]);
      }
      $("mac-permission-list").hidden = false;
      missingPermissions = macChecks.some(([key]) => !result[key]);
      button.textContent = "重新授权";
      button.hidden = !missingPermissions;
      renderMac();
    } catch {
      if (!valid()) return;
      status.textContent = "无法检查系统权限，请确认 Mac 已解锁。";
      button.textContent = "重新检查";
      button.hidden = false;
    }
  }
  function repairPermissions() {
    const data = current;
    authorizeMac({request, runtime, data, repair:true,
      active: () => active() && !$("mac-options").hidden && current?.installation_id === data.installation_id &&
        epoch() === data.service_epoch && current.local?.version === data.local.version,
      done(local) {
        if (!local) return void load({fillForm:false});
        void checkPermissions();
      }
    });
  }
  function renderMac() {
    const local = current?.local;
    $("mac-access").hidden = !local || detail === "computer";
    if (!local) return;
    const status = $("mac-status");
    const ready = local.available && !local.reason && !local.outcome_unknown && !missingPermissions && !recovering;
    if (ready) {
      status.textContent = local.name + " · 已启用";
      status.dataset.state = "ready";
    } else if (recovering) {
      status.textContent = local.name + " · 等待在 Mac 上确认恢复";
      status.dataset.state = "warning";
    } else if (missingPermissions && local.available && !local.outcome_unknown) {
      status.textContent = local.name + " · 桌面权限不足，请重新授权。";
      status.dataset.state = "warning";
    } else {
      status.textContent = local.reason === "disabled" && !local.outcome_unknown
        ? local.name + " · 访问已关闭" : macStatus(local);
      status.dataset.state = local.outcome_unknown ? "warning" : local.available ? "ready" : local.reason === "disabled" ? "" : "warning";
    }
    const reason = local.outcome_unknown ? "recovery_required" : local.reason;
    const state = {disabled:"未启用",stopped:"已停止",recovery_required:"待核对",locked:"已锁定",
      browser_waiting:"仅浏览器",browser_install:"待安装",browser_update:"待更新",browser_reload:"待重新加载",browser_paused:"已接手",busy:"使用中",
      confirming:"待确认",browser_confirming:"待确认",confirm_or_running:"操作中",browser_running:"操作中",
      accessibility:"需要授权",screen_recording:"需要授权"}[reason];
    // Global settings have no member turn. A held desktop lock appears as busy.
    const running = ["busy","confirm_or_running","browser_running"].includes(reason);
    const stopped = ["stopped","recovery_required"].includes(reason);
    const shortcut = !detail && !recovering && (stopped || local.enabled && running);
    $("mac-state").hidden = shortcut;
    $("mac-state").textContent = recovering ? "恢复中" : state || (local.available ? (missingPermissions ? "需要授权" : "已启用") : "需检查");
    $("mac-summary").textContent = shortcut ? local.name + " · " + (reason === "busy" ? "使用中" : state) :
      reason === "disabled" ? "让私聊助理在你在场时操作这台 Mac" :
      reason === "browser_waiting" ? local.name + (local.browser_connected ? " · Chrome 已连接" : " · 等待 Chrome 连接") :
      !reason && local.available && !missingPermissions && !recovering ? local.name + " · 桌面操作每回合确认" : status.textContent;
    $("mac-enable").hidden = local.enabled && !local.browser_only;
    if (!$("mac-enable").hidden) $("mac-reauthorize").hidden = true;
    $("mac-enable").disabled = macSaving;
    $("mac-revoke").hidden = !local.enabled;
    $("mac-browser").hidden = !local.browser;
    renderBrowserSetup(local, $("mac-install_browser"), $("mac-browser-state"));
    const connected = !!local.browser_connected && !local.browser_update;
    $("mac-browser-connection").hidden = !connected;
    $("mac-browser-connection").dataset.state = "ready";
    $("mac-browser-duration-row").hidden = !connected;
    $("mac-browser-duration").disabled = macSaving;
    if (!macSaving) $("mac-browser-duration").value = local.browser_duration || "30";
    $("mac-install_browser").disabled = macSaving;
    $("mac-enable_browser").hidden = local.enabled || !local.browser_connected || !!local.browser_update;
    $("mac-enable_browser").disabled = macSaving;
    $("mac-permissions").hidden = !local.enabled || !!local.browser_only;
    $("mac-stop").hidden = !local.enabled || (detail === "mac" ? local.reason === "stopped" : !shortcut || stopped);
    $("mac-recover").hidden = detail === "mac" ? !["stopped","recovery_required"].includes(local.reason) : !shortcut || !stopped;
    $("mac-recover").textContent = detail === "mac" ? "在 Mac 上核对并恢复" : "恢复访问";
    for (const id of ["mac-toggle","mac-recover","mac-reauthorize"]) $(id).disabled = macSaving;
  }
  async function macAction(action) {
    if (!current?.local || macSaving && action !== "stop") return;
    const snapshot = current;
    if (action !== "stop") macSaving = true;
    if (action === "recover") recovering = true;
    renderMac();
    const note = $("mac-feedback");
    note.textContent = !detail || action === "recover" ? "" : "正在处理…";
    try {
      const local = await changeMac(request, state.operator, snapshot, action);
      if (current !== snapshot) {
        note.textContent = "";
        if (active()) await load({fillForm:false});
        return;
      }
      current.local = local;
      if (action === "disable" && detail === "mac") {
        renderMac();
        $("mac-enable").focus();
      }
      void onLocalChange?.();
      note.textContent = "";
    } catch (err) {
      if (current !== snapshot && !active()) return;
      note.textContent = err.code === "conflict" ? "设置已变化，请核对最新状态。" : "操作未确认。请检查目标 Mac、系统验证和随包应用，核对状态后再操作。";
      await load({fillForm:false});
    } finally {
      if (action === "recover") recovering = false;
      if (action !== "stop") macSaving = false;
      scheduleRefresh();
      renderMac();
    }
  }
  function render() {
    renderMac();
    const busy = saving || pending(operation) || unconfirmed;
    for (const id of ["computer-enabled", "computer-runtime-mode", "computer-endpoint", "computer-credential", "computer-max-screens", "computer-test", "computer-save", "computer-docker-cpus", "computer-docker-memory"]) $(id).disabled = busy || !current;
    if (current?.can_disable && !saving && !unconfirmed) { $("computer-enabled").disabled=false; $("computer-save").disabled=!disabling(); }
    $("computer-manual-fields").hidden=docker();
    $("computer-docker-hint").hidden=!docker();
    $("computer-docker-limits").hidden=!docker();
    for(const id of ["computer-docker-cpus","computer-docker-memory"]) $(id).disabled ||= !docker() || !!current?.docker_created;
    for(const id of ["computer-endpoint","computer-credential"]) $(id).disabled ||= docker();
    $("computer-test").textContent=docker() ? "检查环境" : "测试连接";
    $("computer-state").textContent = !current ? "读取中" : unconfirmed ? "待核对" : pending(operation) ? "应用中" :
      current.message ? "需检查" : {disabled:"未启用",ready:"已连接",recovering:"恢复中",applying:"应用中"}[current.status] || "待确认";
    $("computer-summary").textContent = current?.message || (current?.enabled ?
      (current.runtime_mode === "docker" ? "本机 Docker" : "手动连接") + " · " + (current.enabled_members || 0) + " 个 Agent 使用" :
      "各 Agent 的桌面和浏览器登录状态相互独立");
    $("computer-back").disabled = saving;
    $("computer-manage").disabled = !current || saving;
    $("computer-cancel").disabled = saving;
    $("computer-refresh").disabled = saving;
    $("computer-refresh").hidden = detail !== "computer" && !busy && !!current && operation?.status !== "failed";
    $("computer-progress").hidden = detail !== "computer" && operation?.status === "completed";
    const warning = current?.message || current?.status === "recovering";
    $("computer-status").dataset.state = warning ? "warning" : current?.status === "ready" ? "ready" : "";
    $("computer-credential").placeholder = current?.runtime_mode === "docker" && !docker() ? "输入手动连接的 Runtime 管理密钥" : current?.has_credential ? "已保存，留空保留原密钥" : "输入 Runtime 管理密钥";
    $("computer-status").textContent = current ? (current.message || {disabled:"已停用",ready:"连接已就绪",recovering:"正在恢复连接",applying:"正在应用设置"}[current.status] || "连接状态待确认") : "正在读取配置…";
    $("computer-counts").textContent = current && (current.enabled || current.enabled_members || current.running_screens) ? `已启用成员 ${current.enabled_members || 0} · 最近核验运行屏幕 ${current.running_screens || 0}` : "";
    $("computer-impact").textContent = docker() ? "停用时会等待当前操作结束，再停止容器，保留登录状态和数据。" : current?.enabled ? "更换电脑或停用时，会先等待现有操作结清并停止屏幕；登录状态和文件会保留。" : "电脑缺省关闭。保存停用的连接信息无需启动电脑服务。";
    $("computer-progress").textContent = operation ? `${operation.status === "completed" ? "已完成" : operation.status === "failed" ? "未应用" : "应用中"}：${operation.message || ({runtime_check:"检查本机 Docker",runtime_image:"准备固定镜像，首次可能需要下载",runtime_volumes:"准备电脑数据",runtime_create:"创建电脑容器",runtime_connect:"准备电脑连接",runtime_start:"启动电脑容器",runtime_prepare:"准备镜像与电脑容器",runtime_ready:"等待电脑服务就绪",runtime_stop:"停止托管电脑容器",runtime_abort:"停止未通过核验的候选电脑",validate:"核验连接",settle:"等待结清",stop:"停止原电脑屏幕",members:"更新成员会话",commit:"保存配置"}[operation.stage] || "处理中")}` : "";
    $("computer-save").textContent = saving ? "保存中…" : disabling() ? "关闭电脑" : "保存并应用";
  }
  function fill() {
    $("computer-enabled").checked = !!current.enabled;
    $("computer-endpoint").value = current.endpoint;
    $("computer-max-screens").value = String(current.max_screens);
    $("computer-runtime-mode").value=current.suggested_runtime_mode || current.runtime_mode || "manual";
    $("computer-docker-cpus").value=String(current.docker_cpus || 4);
    $("computer-docker-memory").value=String(current.docker_memory_gib || 6);
    if(current.can_disable) $("computer-enabled").checked=true;
  }
  function scheduleRefresh() {
    clearTimeout(timer);
    if (!active()) return;
    const updating = () => pending(operation) || current?.status === "recovering";
    const watchingMac = () => !detail && current?.local?.enabled ||
      detail === "mac" && !macSaving && current?.local?.browser_installed;
    if (updating() || watchingMac()) timer = setTimeout(() => {
      if (active() && (updating() || watchingMac())) void load({fillForm:false});
    }, updating() ? 1500 : 3000);
  }
  async function load({fillForm = true} = {}) {
    const version = ++generation, serviceEpoch = epoch();
    clearTimeout(timer); timer = null;
    try {
      const data = await request("/v1/computer");
      if (version !== generation || serviceEpoch !== epoch() || data.service_epoch !== serviceEpoch) return;
      const priorVersion = current?.version;
      if (current?.installation_id !== data.installation_id || current?.local?.version !== data.local?.version) {
        missingPermissions = false;
        if (detail === "mac") showDetail("");
      }
      current = data;
      operation = data.operations.find(pending) || data.operations.at(-1) || null;
      unconfirmed = false;
      let savedID;
      try { savedID = runtime.storage?.getItem(storageKey()); } catch { /* Optional storage. */ }
      if (savedID && !data.operations.some(op => op.id === savedID)) {
        try { const receipt = await request(`/v1/computer/operations/${encodeURIComponent(savedID)}`); if (version !== generation || serviceEpoch !== epoch()) return; operation = receipt; }
        catch (error) {
          if (version !== generation || serviceEpoch !== epoch()) return;
          if (error.code === "operation_not_found") { forget(); feedback("原操作未受理或记录已过期，请核对当前配置后明确保存。"); }
          else { unconfirmed = true; feedback("原保存操作暂未确认，请刷新进度后核对配置。"); }
        }
      }
      if (operation && !pending(operation)) forget();
      if (fillForm || priorVersion && priorVersion !== data.version) fill();
      render();
      scheduleRefresh();
    } catch (error) {
      if (version === generation) {
        if (!current) $("computer-state").textContent = "读取失败";
        feedback(error.message);
        $("computer-refresh").hidden = false;
      }
    }
  }
  function input() {
    return {
      service_epoch:current.service_epoch,
      ...(current.room_id ? {room_id:current.room_id, room_instance:current.room_instance} : {}),
      installation_id:current.installation_id,
      caller:{kind:"human", id:state.operator},
      expected_version:current.version,
      enabled:$("computer-enabled").checked,
      provider:current.provider,
      runtime_mode:$("computer-runtime-mode").value || "manual",
      docker_cpus:Number($("computer-docker-cpus").value || 4),
      docker_memory_gib:Number($("computer-docker-memory").value || 6),
      endpoint:docker() ? "" : $("computer-endpoint").value.trim(),
      max_screens:Number($("computer-max-screens").value),
      credential_action:!docker() && $("computer-credential").value ? "replace" : "keep",
      credential:docker() ? "" : $("computer-credential").value,
    };
  }
  async function submit(validate = false) {
    if (saving || !current || pending(operation) && !disabling() || unconfirmed) return;
    const body = input(), version = generation, serviceEpoch = epoch();
    if (!validate) { body.request_id = randomUUID(env.crypto).replaceAll("-", ""); remember(body.request_id); }
    saving = true; feedback(""); render();
    try {
      const result = await request(validate ? docker() ? "/v1/computer/check" : "/v1/computer/validate" : "/v1/computer/save", body);
      if (version !== generation || serviceEpoch !== epoch()) return;
      if (validate) feedback(docker() ? `Docker 环境可用${result.emulated ? "，amd64 镜像将使用架构模拟，启动后继续核验" : ""}。` : `连接核验通过，当前运行 ${result.running_screens} 个屏幕。`);
      else { operation = result; feedback("设置已受理，可刷新查询应用进度。"); }
    } catch (error) {
      if (version !== generation || serviceEpoch !== epoch()) return;
      if (!validate) {
        unconfirmed = !["conflict", "busy", "request", "identity"].includes(error.code);
        if (!unconfirmed) forget();
      }
      feedback(error.code === "conflict" ? "配置已在其他页面修改，请刷新后核对再保存。" : validate ? error.message : "保存结果待确认，请刷新进度核对原操作。" );
    } finally {
      body.credential = ""; if (!validate) $("computer-credential").value = ""; saving = false; render();
      if (!validate && version === generation && serviceEpoch === epoch()) await load({fillForm:false});
    }
  }
  function mount() {
    $("mac-manage").addEventListener("click", () => {
      if (current?.local) { showDetail("mac"); scheduleRefresh(); }
    });
    $("mac-enable").addEventListener("click", () => {
      if (!current?.local) return;
      const data = current;
      authorizeMac({request, runtime, data,
        active: () => active() && current?.installation_id === data.installation_id && epoch() === data.service_epoch,
        done(local) {
          $("mac-feedback").textContent = local ? "请在私聊成员档案中选择「我的 Mac」。" : "请核对最新的本机访问状态。";
          if (local && current === data) {
            missingPermissions = false;
            current.local = local;
            renderMac();
            if (!local.browser_only && detail === "mac") void checkPermissions();
          } else void load({fillForm:false});
          void onLocalChange?.();
        }
      });
    });
    $("mac-browser-duration").addEventListener("change", event => macAction("browser_duration_" + event.target.value));
    $("mac-reauthorize").addEventListener("click", repairPermissions);
    $("mac-back").addEventListener("click", back);
    $("computer-back").addEventListener("click", back);
    $("computer-manage").addEventListener("click", () => { showDetail("computer"); render(); });
    $("computer-cancel").addEventListener("click", back);
    $("mac-toggle")?.addEventListener("click", () => macAction("disable"));
    for (const action of ["stop","recover","install_browser","enable_browser"]) $("mac-"+action)?.addEventListener("click", () => macAction(action));
    $("computer-form").addEventListener("submit", event => { event.preventDefault(); return submit(); });
    $("computer-test").addEventListener("click", () => submit(true));
    $("computer-refresh").addEventListener("click", () => {
      feedback("");
      return load();
    });
    $("computer-runtime-mode").addEventListener("change",()=>{ $("computer-credential").value="";if(!docker() && current?.runtime_mode==="docker" && $("computer-endpoint").value===current.endpoint) $("computer-endpoint").value="";render(); });
    $("computer-enabled").addEventListener("change",render);
  }
  return {mount,load,clear,back,get saving(){return saving;}};
}
