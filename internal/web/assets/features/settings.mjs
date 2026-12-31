import { createWorkerSettings } from "./collaboration-workers.mjs";
import { createModels } from "./models.mjs";
import { createAccessSettings } from "./access-settings.mjs";
import { createComputerSettings } from "./computer-settings.mjs";
import { compactViewport } from "../client.mjs";
import { spaceCapabilities } from "../space-context.mjs";
import { createSystemTime, createTimeInput } from "../time.mjs";
import { captureReturnView } from "../view-return.mjs";

// Service time zone, settings navigation and dialog lifecycle.
export function createSettings({ env, runtime, connectionsUI, conversationUI, roomsUI, workspaceUI, policyUI, notificationsUI, onboardingUI, membersUI, dateTimeUI }) {
  const { document, window, request, setTimeout } = env;
  const { state, $, notice, dismissOnBackdrop } = runtime;

  const models = createModels({env, runtime, openSettings:() => openSettings("models"), onMemberStatus:status => membersUI.renderMemberModelStatus(status)});
  const access = createAccessSettings({env, runtime});
  const computer = createComputerSettings({env, runtime, onLocalChange:models.refreshComputer});
  const workers = createWorkerSettings({env,runtime,formatDate});
  const settingsTabs = ["general", "models", "platforms", "workers", "computer", "security"];
  const availableSettingsTabs = () => settingsTabs.filter(tab => {
    if (tab === "general") return true;
    if (tab === "computer") return !state.deploymentManaged && spaceCapabilities().computer !== false;
    if (tab === "security") return !state.deploymentManaged || state.localAccount;
    return state.managed;
  });
  const systemTime = createSystemTime();

  const timeInputs = new Map(["onboarding-backfill-start", "policy-expires"].map(id => [id, createTimeInput(systemTime)]));

  const timezoneForm = {dirty:false, saving:false, message:""};

  let settingsTab = "general";
  let settingsReturn = null;

  const timezonePicker = {open:false, query:"", active:-1, candidates:[], shown:[]};

  let browserTimeZone = "";

  function formatDate(value, options) { return systemTime.format(value, options); }

  function bindSystemTime(element, render) {
    element.dataset.systemTime = ""; element.refreshSystemTime = render; render();
  }

  function fillTimeInput(id, value) { $(id).value = timeInputs.get(id).fill(value).replace("T", " "); dateTimeUI.validate($(id)); }

  function readTimeInput(id) {
    const inputError = dateTimeUI.validate($(id));
    if (inputError) throw new Error(inputError);
    if ($(id).validity?.badInput) throw new Error("请输入完整有效的时间；若系统时区已变更，请重新确认或修改。");
    return timeInputs.get(id).read($(id).value);
  }

  function timeZoneHasChanges() { return $("system-timezone").value.trim() !== systemTime.zone; }

  function canSaveTimeZone() {
    return !timezoneForm.saving && !!systemTime.epoch && !!$("system-timezone").value.trim() && timeZoneHasChanges();
  }

  function isTimeZoneDraftHint() { return ["有未保存的更改", "已填入浏览器时区，保存后生效。"].includes(timezoneForm.message); }

  function renderTimeZoneFeedback() {
    const draftHint = isTimeZoneDraftHint();
    $("timezone-draft-hint").hidden = !draftHint;
    $("timezone-draft-hint").textContent = draftHint ? "有未保存的更改" : "";
    $("timezone-feedback").textContent = draftHint ? "" : timezoneForm.message;
  }

  function renderTimeZone() {
    $("timezone-current").textContent = systemTime.error || `当前生效：${systemTime.zone}`;
    $("timezone-current").dataset.kind = systemTime.error ? "error" : "";
    if (!timezoneForm.dirty) $("system-timezone").value = systemTime.zone || "";
    $("system-timezone").disabled = timezoneForm.saving;
    $("timezone-picker-toggle").disabled = timezoneForm.saving;
    $("timezone-save").disabled = !canSaveTimeZone();
    $("timezone-save").textContent = timezoneForm.saving ? "保存中…" : "保存时区";
    $("timezone-browser").hidden = !browserTimeZone || browserTimeZone === systemTime.zone;
    $("timezone-browser").disabled = timezoneForm.saving;
    $("timezone-browser").textContent = `使用浏览器时区（${browserTimeZone}）`;
    if (!timeZoneHasChanges() && isTimeZoneDraftHint()) timezoneForm.message = "";
    renderTimeZoneFeedback();
    let supported = [];
    try { supported = Intl.supportedValuesOf("timeZone"); } catch { /* The server validates manually entered names too. */ }
    timezonePicker.candidates = [...new Set(["Asia/Shanghai", "UTC", systemTime.zone, browserTimeZone, ...supported])].filter(Boolean);
    if (timezoneForm.saving) timezonePicker.open = false;
    renderTimeZoneOptions(); renderSettingsNavigation();
    notice("timezone-error", systemTime.error);
  }

  function renderTimeZoneOptions() {
    const picker = timezonePicker, query = picker.query.trim().toLowerCase();
    picker.shown = picker.candidates.filter(zone => zone.toLowerCase().includes(query));
    if (picker.active >= picker.shown.length) picker.active = -1;
    $("timezone-options").hidden = !picker.open;
    for (const id of ["system-timezone", "timezone-picker-toggle"]) $(id).setAttribute("aria-expanded", String(picker.open));
    $("system-timezone").setAttribute("aria-activedescendant", picker.open && picker.active >= 0 ? `timezone-option-${picker.active}` : "");
    if (!picker.open) return;
    const nodes = picker.shown.map((zone,index) => {
      const option = document.createElement("button"); option.type = "button"; option.id = `timezone-option-${index}`;
      option.setAttribute("role", "option"); option.setAttribute("tabindex", "-1"); option.setAttribute("aria-selected", String(zone === $("system-timezone").value));
      option.dataset.active = String(index === picker.active); option.textContent = zone;
      option.addEventListener("click", () => chooseTimeZone(zone)); return option;
    });
    if (!nodes.length) { const empty=document.createElement("p"); empty.textContent="未找到候选时区，可输入完整 IANA 名称后保存验证。"; nodes.push(empty); }
    $("timezone-options").replaceChildren(...nodes);
  }

  function chooseTimeZone(zone) {
    $("system-timezone").value = zone; timezoneForm.dirty = true; timezoneForm.message = timeZoneHasChanges() ? "有未保存的更改" : "";
    timezonePicker.open = false; renderTimeZone(); $("system-timezone").focus();
  }

  function settingsNavigationBusy() {
    return computer.saving || access.saving || timezoneForm.saving || connectionsUI.platforms.sending || !!connectionsUI.platforms.auth || !!connectionsUI.sourceAuthorization() || !!connectionsUI.platforms.repositoryAuth ||
      !!connectionsUI.platforms.profileStarting || !!connectionsUI.platforms.repositoryStarting;
  }

  function renderSettingsNavigation() {
    const available = availableSettingsTabs();
    if (!available.includes(settingsTab)) settingsTab = "general";
    const compact = compactViewport(window);
    // Standalone rooms have no profile page to switch settings categories.
    const singlePage = compact && state.managed;
    $("settings-navigation").hidden = singlePage;
    $("settings-navigation").setAttribute("aria-orientation", compact ? "horizontal" : "vertical");
    $("settings-title").textContent = singlePage ? $(`settings-tab-${settingsTab}`).textContent : "设置";
    $("close-settings").setAttribute("aria-label", compact ? "返回" : "关闭设置");
    for (const panel of $("settings-panels").children) panel.setAttribute("role", singlePage ? "region" : "tabpanel");
    $("general-settings").hidden = settingsTab !== "general";
    $("model-settings").hidden = settingsTab !== "models";
    $("platform-settings").hidden = settingsTab !== "platforms";
    $("access-settings").hidden = settingsTab !== "security";
    $("workers-settings").hidden = settingsTab !== "workers";
    $("computer-settings").hidden = settingsTab !== "computer";
    for (const tab of settingsTabs) {
      const button = $(`settings-tab-${tab}`), selected = settingsTab === tab;
      $(`profile-${tab}`).hidden = button.hidden = !available.includes(tab);
      button.setAttribute("aria-selected", String(selected)); button.setAttribute("tabindex", selected ? "0" : "-1");
      button.disabled = settingsNavigationBusy();
    }
  }

  function selectSettingsTab(tab) {
    if (settingsNavigationBusy() || !availableSettingsTabs().includes(tab)) return;
    workers.clear(); models.clearKey(); access.clear(); computer.clear(); settingsTab = tab; timezonePicker.open = false; renderTimeZoneOptions(); renderSettingsNavigation();
    $("settings-panels").scrollTop = 0;
    if (tab === "models") void models.load();
    if (tab === "security") void access.load();
    if (tab === "workers") void workers.load();
    if (tab === "computer") void computer.load();
  }

  function applyTimeZone(data) {
    if (!systemTime.update(data)) return;
    dateTimeUI.close();
    if (Object.hasOwn(data, "storage")) {
      const paths = data.storage;
      const home = paths?.home || "", prefix = home.replace(/\/+$/, "") + "/";
      $("storage-settings").hidden = !home;
      $("storage-home").textContent = home;
      let external = false;
      for (const [id, key] of [["storage-data", "data_dir"], ["storage-teams", "teams_dir"]]) {
        const path = paths?.[key] || "", outside = !!home && !!path && path !== home && !path.startsWith(prefix);
        $(id).textContent = outside ? path : "";
        $(`${id}-row`).hidden = !outside;
        external ||= outside;
      }
      $("storage-external").hidden = !external;
    }
    for (const [id, input] of timeInputs) {
      if ($(id).validity?.badInput) { input.edit("", true); input.rebase(); }
      else $(id).value = input.rebase().replace("T", " ");
    }
    for (const id of timeInputs.keys()) if (id !== "policy-expires") $(id).max = systemTime.local(Date.now());
    renderTimeZone();
    const top = $("timeline").scrollTop;
    conversationUI.renderMessages(); $("timeline").scrollTop = top;
    for (const element of document.querySelectorAll("[data-system-time]")) element.refreshSystemTime?.();
    roomsUI.renderRooms(); workspaceUI.renderWorkspace();
    if (policyUI.policyEditor && ($("policy-expires").value || $("policy-expires").validity?.badInput)) {
      try { readTimeInput("policy-expires"); }
      catch (error) { $("policy-status").textContent = error.message; }
    }
  }

  async function openSettings(tab = settingsTab, opener = document.activeElement, addDevice) {
    notificationsUI.invalidateNavigation();
    if (state.managed ? !state.catalog : !state.info) return;
    if (!$("settings-dialog").open) {
      const member = opener?.closest?.("#activity-dialog") ? membersUI.selectedAgent() : null;
      settingsReturn = captureReturnView(env, runtime, { opener,
        valid: () => !member || state.members.some(current => current.membership_id === member.membership_id) });
    }
    connectionsUI.showPlatformList(); settingsTab = availableSettingsTabs().includes(tab) ? tab : "general";
    if (settingsTab === "security") void access.load();
    workers.clear();
    if (settingsTab === "workers") void workers.load(undefined,addDevice);
    if (settingsTab === "computer") void computer.load();
    timezonePicker.open = false; renderTimeZone(); $("settings-dialog").showModal();
    if ($("settings-navigation").hidden) $("settings-panels").scrollTop = 0;
    if (settingsTab === "models") void models.load();
    runtime.navigationChanged();
    if (state.managed) { await connectionsUI.loadPlatforms(); await onboardingUI.restoreOnboarding(); }
  }

  async function closeSettings() {
    if (access.saving || computer.saving) return;
    if ($("close-settings").disabled) return;
    access.clear();
    await connectionsUI.cancelPlatformAuth(); await onboardingUI.onboardingAction("status",{discardUnconnected:true}); $("settings-dialog").close();
  }

  async function backSettings() {
    if (timezonePicker.open) {
      timezonePicker.open = false; renderTimeZoneOptions(); $("timezone-picker-toggle").focus();
    } else if (settingsTab === "platforms" && !$("connection-form").hidden) await connectionsUI.returnFromPlatform();
    else if (settingsTab === "models" && !$("model-edit-form").hidden) models.returnFromEditor();
    else if (settingsTab === "workers" && workers.inDetail()) workers.back();
    else if (settingsTab !== "computer" || !computer.back()) await closeSettings();
  }

  function showPlatforms() { settingsTab = "platforms"; renderSettingsNavigation(); }

  // Platform forms borrow the existing time-zone/picker owner for their lifetime.
  function bindTimeInput(id) {
    const input = timeInputs.get(id);
    dateTimeUI.register($(id), {kind:"datetime", seconds:true, trigger:$(id+"-toggle"), zone:()=>systemTime.zone, label:id==="policy-expires"?"选择规则有效期":"选择接收起始时间",
      max:id==="policy-expires"?undefined:()=>systemTime.local(Date.now()),
      confirmUnchanged:()=>{try{readTimeInput(id);return false;}catch{return true;}}
    });
    const edit = () => input.edit($(id).value, $(id).validity?.badInput);
    $(id).addEventListener("input", edit); $(id).addEventListener("change", edit);
    return edit;
  }
  function registerTimeInput(id) {
    timeInputs.set(id, createTimeInput(systemTime));
    const element = $(id), edit = bindTimeInput(id);
    return () => {
      dateTimeUI.unregister(element);
      element.removeEventListener("input", edit); element.removeEventListener("change", edit);
      timeInputs.delete(id);
    };
  }

  function mount() {
    for (const id of timeInputs.keys()) bindTimeInput(id);

    models.mount();
    computer.mount();
    access.mount();
    $("worker-access").addEventListener("click", () => {
      selectSettingsTab("security");
      if (settingsTab === "security") $($("settings-navigation").hidden ? "close-settings" : "settings-tab-security").focus();
    });
    $("storage-copy").addEventListener("click", async () => {
      notice("storage-feedback", "");
      try {
        await window.navigator.clipboard.writeText($("storage-home").textContent);
        const button = $("storage-copy");
        button.dataset.copied = "true";
        setTimeout(() => { button.dataset.copied = "false"; }, 1500);
      } catch {
        notice("storage-feedback", "请选中路径手动复制。");
      }
    });
    try { browserTimeZone = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch { /* Detection is optional. */ }

    for (const tab of settingsTabs) {
      const button = $(`settings-tab-${tab}`);
      const profile = document.createElement("button");
      profile.type = "button";
      profile.id = `profile-${tab}`;
      profile.setAttribute("aria-haspopup", "dialog");
      profile.setAttribute("aria-controls", "settings-dialog");
      profile.append(button.querySelector("svg").cloneNode(true), button.querySelector("span").cloneNode(true));
      profile.addEventListener("click", () => openSettings(tab, profile));
      $("mobile-profile-links").append(profile);

      button.addEventListener("click", () => selectSettingsTab(tab));
      button.addEventListener("keydown", event => {
        if (!["ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key) || settingsNavigationBusy()) return;
        event.preventDefault();
        const tabs = availableSettingsTabs();
        const direction = ["ArrowUp", "ArrowLeft"].includes(event.key) ? -1 : 1;
        const next = event.key === "Home" ? tabs[0] : event.key === "End" ? tabs.at(-1) : tabs[(tabs.indexOf(tab) + direction + tabs.length) % tabs.length];
        selectSettingsTab(next); $(`settings-tab-${next}`).focus();
      });
    }

    $("system-timezone").addEventListener("input", () => {
      timezoneForm.dirty = true; timezoneForm.message = timeZoneHasChanges() ? "有未保存的更改" : ""; renderTimeZoneFeedback();
      $("timezone-save").disabled = !canSaveTimeZone();
      timezonePicker.open = true; timezonePicker.query = $("system-timezone").value; timezonePicker.active = -1; renderTimeZoneOptions();
    });

    $("system-timezone").addEventListener("click", () => {
      if (timezoneForm.saving || timezonePicker.open) return;
      timezonePicker.open = true; timezonePicker.query = ""; timezonePicker.active = -1; renderTimeZoneOptions();
    });

    $("timezone-picker-toggle").addEventListener("click", () => { timezonePicker.open = !timezonePicker.open; timezonePicker.query = ""; timezonePicker.active = -1; renderTimeZoneOptions(); });

    $("timezone-picker").addEventListener("keydown", event => {
      if (event.key !== "Escape" || !timezonePicker.open) return;
      event.preventDefault(); event.stopPropagation();
      timezonePicker.open = false; renderTimeZoneOptions();
      $("timezone-picker-toggle").focus();
    });

    $("system-timezone").addEventListener("keydown", event => {
      const picker = timezonePicker;
      if (event.key === "Escape" && picker.open) { event.preventDefault(); event.stopPropagation?.(); picker.open = false; renderTimeZoneOptions(); }
      else if (["ArrowDown", "ArrowUp"].includes(event.key)) {
        event.preventDefault(); if (!picker.open) { picker.open = true; picker.query = ""; }
        const count = picker.candidates.filter(zone => zone.toLowerCase().includes(picker.query.trim().toLowerCase())).length;
        picker.active = count ? (picker.active + (event.key === "ArrowDown" ? 1 : picker.active < 0 ? 0 : -1) + count) % count : -1;
        renderTimeZoneOptions(); if (picker.active >= 0) $(`timezone-option-${picker.active}`).scrollIntoView({block:"nearest"});
      } else if (event.key === "Enter" && picker.open && picker.active >= 0) { event.preventDefault(); chooseTimeZone(picker.shown[picker.active]); }
    });

    document.addEventListener("pointerdown", event => { if (timezonePicker.open && !event.target.closest?.("#timezone-picker")) { timezonePicker.open = false; renderTimeZoneOptions(); } });

    $("timezone-browser").addEventListener("click", () => { $("system-timezone").value = browserTimeZone; timezoneForm.dirty = true; timezoneForm.message = "已填入浏览器时区，保存后生效。"; renderTimeZone(); });

    $("timezone-form").addEventListener("submit", async event => {
      event.preventDefault();
      if (!canSaveTimeZone()) return;
      const identity = state.managed ? {service_epoch:systemTime.epoch} : {...state.info};
      const epoch = systemTime.epoch;
      timezoneForm.saving = true; timezoneForm.message = ""; renderTimeZone();
      try {
        const data = await request("/v1/settings/save", {...identity, caller:{kind:"human",id:state.operator}, expected_version:systemTime.version, time_zone:$("system-timezone").value.trim()});
        if (epoch !== systemTime.epoch) return;
        applyTimeZone({...data, service_epoch:epoch});
        timezoneForm.dirty = false;
        timezoneForm.message = `已保存，当前生效：${systemTime.zone}。适用于所有会话；Agent 从下一回合生效。`;
      } catch (error) {
        if (epoch !== systemTime.epoch) return;
        timezoneForm.message = `${error.code === "conflict" ? "设置已在其他页面或设备更改，草稿已保留，请核对当前值后重新保存。" : "保存失败，草稿已保留："}${error.message}`;
        if (error.code === "conflict") {
          try { const current = await request("/v1/settings"); if (current.service_epoch === epoch && systemTime.epoch === epoch) applyTimeZone(current); } catch { /* Keep the draft for explicit retry. */ }
        }
      } finally { timezoneForm.saving = false; renderTimeZone(); }
    });

    $("open-settings").addEventListener("click", () => openSettings());

    $("open-general-settings").addEventListener("click", () => openSettings());

    $("close-settings").addEventListener("click", () => compactViewport(window) ? backSettings() : closeSettings());

    dismissOnBackdrop($("settings-dialog"), closeSettings);

    $("settings-dialog").addEventListener("cancel", event => {
      event.preventDefault(); void backSettings();
    });

    $("settings-dialog").addEventListener("close", () => { workers.clear(); access.clear(); computer.clear(); models.clearKey(); timezonePicker.open = false; renderTimeZoneOptions(); void connectionsUI.cancelPlatformAuth(); connectionsUI.clearSecrets(); connectionsUI.platforms.formVersion++; connectionsUI.platforms.generation++;
      let fallback = $(state.managed ? "user-menu-toggle" : "open-general-settings");
      if ($("notification-detail").open) { fallback = notificationsUI.platformManageButton(workspaceUI.workspaceView?.notificationChannel); void connectionsUI.refreshPlatformState(); }
      else if($("activity-dialog").open){fallback=$("member-notification-add-toggle");void connectionsUI.refreshPlatformState();}
      else if($("workspace-dialog").open)fallback=$("workspace-manage-platforms");
      const back = settingsReturn; settingsReturn = null;
      if (!back?.restore(fallback)) fallback.focus({preventScroll:true});
    });
  }

  return {
    mount,
    registerTimeInput,
    openMemberModel: models.openMember,
    readModels: models.readModels,
    modelsNeedRead: () => settingsTab === "models" && $("settings-dialog").open || models.needsRead(),
    showMemberModelDetails: models.showMemberDetails,
    showPlatforms,
    systemTime,
    readTimeInput,
    fillTimeInput,
    formatDate,
    openSettings,
    renderSettingsNavigation,
    bindSystemTime,
    applyTimeZone,
    closeSettings,
    backSettings,
    returnFromModelEditor: models.returnFromEditor,
    get settingsTab() { return settingsTab; },
  };
}
