import { spaceCapabilities } from "../space-context.mjs";
import { randomUUID } from "../random-id.mjs";
import { createNavigationIcon } from "../icons.mjs";
// Shared platform connection forms, validation and account selection.
export function createConnections({ env, settingsUI, runtime, repositoryUI, sourceUI, profileUI, onboardingUI, workspaceUI, notificationsUI, membersUI }) {
  const { document, window, Option, setTimeout, clearTimeout, request } = env;
  const { state, $, setSelectOptions, confirmAction } = runtime;

  // Application secrets live only in memory and are never retried automatically.
  const formContributions=new Map();
  const selectedForm=()=>formContributions.get($("connection-provider").value);
  const resetForms=()=>{for(const form of formContributions.values())form.reset();};
  const platforms = { items: [], selected: null, sending: false, generation: 0, formVersion: 0, discovery: null, detecting: false, auth: null, profilePending:null, profileStarting:null, repositoryDiscovery:null, repositoryAuth:null, repositoryPending:null, repositoryLogout:null };

  const connectionValidationErrors = { connection_save_failed:"账号授权已完成，连接未能保存。请核对连接列表后重新验证。", connection_unconfirmed:"连接保存结果未确认，请先核对列表，不要重复授权。", notification_settlement_pending:"旧通知任务或平台调用尚未退出，本次授权未保存。请稍后核对连接再重试。", login_failed:"PAT 登录失败，请核对实例、令牌及权限。", timeout:"操作超时，请刷新账号核对结果；不会自动重新登录。", cancelled:"操作已取消，请刷新账号核对状态。", credential_unavailable: "登录凭据不可用，请核对账号授权或服务凭据配置。", credential_rejected: "认证失败，请核对当前账号登录和权限。", identity_mismatch: "profile 账号或应用已变化，请核对后重新验证。", permission_denied: "当前用户权限不足，请检查授权。", application_scopes_unchecked:"应用权限暂未确认，请检查网络后重新检测。", identity_or_version_changed:"账号或连接版本已变化，请核对原账号后重试。", cli_version_mismatch: "CLI 版本不匹配，请使用对应工具已验收的固定版本。", cli_unavailable: "CLI 无法执行，请管理员检查服务程序及运行权限。", isolation_failed: "服务器隔离执行未通过，连接未验证。请管理员核对执行环境及此实例的端点授权后重新核验，无需重新登录。", invalid_cli_storage:"平台私有凭据目录异常，请管理员保留数据并检查。", query_failed: "连接失败，请检查地址或网络后重试验证。", invalid_response: "实例返回了无效的身份信息。" };

  // A selected contribution may expose one existing CLI-owned profile
  // reference. Secrets and native login stay in the platform adapter.
  let profileRow = null, profileInput = null, profileProvider = "", profileIdentity = "";
  const profileScope = () => JSON.stringify([state.catalog?.service_epoch,state.operator]);
  const profileSettings = () => state.platformGuidance?.find(p => p.provider === $("connection-provider").value && p.allowed)?.profile_settings;
  const connectionIsSource = () => !!sourceUI.isSelected();
  function clearProfileEditor() {
    profileRow?.remove(); profileRow = profileInput = null; profileProvider = profileIdentity = "";
  }
  function renderProfileEditor() {
    const settings = profileSettings(), provider = $("connection-provider").value;
    if (!settings) { clearProfileEditor(); return; }
    if (profileProvider !== provider) clearProfileEditor();
    if (!profileRow) {
      profileRow = document.createElement("div"); profileRow.className = "connection-field";
      const label = document.createElement("label"); label.textContent = settings.label; label.htmlFor = "connection-profile-reference";
      profileInput = document.createElement("input"); profileInput.id = label.htmlFor; profileInput.className = "field-control";
      profileInput.required = true; profileInput.maxLength = 128; profileInput.autocomplete = "off";
      profileInput.value = platforms.selected?.cli_profile?.profile || "";
      profileRow.append(label, profileInput); $("connection-fields").insertBefore(profileRow, $("onboarding-options")); profileProvider = provider; profileIdentity = profileScope();
    }
    $("connection-name").placeholder = state.platformGuidance.find(p => p.provider === provider)?.label || provider;
    $("connection-url").placeholder = "https://example.com";
    $("connection-save").textContent = "保存连接"; $("connection-save").hidden = false; $("connection-actions").hidden = false;
  }
  function profileDraft() {
    const settings = profileSettings();
    return settings ? {...settings.template, profile:profileInput?.value.trim() || ""} : null;
  }
  function reconcileProfileSettings() {
    if (profileProvider && !profileSettings()) showPlatformList();
  }

  let connectionFeedbackTimer=null;

  function connectionFeedback(message = "", kind = "status", detail = "") {
    clearTimeout(connectionFeedbackTimer);connectionFeedbackTimer=null;
    settingsUI.renderSettingsNavigation();
    const feedback = $("platforms-feedback");
    if (typeof message === "function") settingsUI.bindSystemTime(feedback, () => { feedback.textContent = message(); });
    else { feedback.refreshSystemTime = null; feedback.textContent = message; }
    feedback.dataset.kind = kind;
    feedback.setAttribute("role", kind === "error" ? "alert" : "status");
    const details = $("platforms-feedback-details"), explanation = $("platforms-feedback-detail");
    details.hidden = !detail; details.open = false;
    if (typeof detail === "function") settingsUI.bindSystemTime(explanation, () => { explanation.textContent = detail(); });
    else { explanation.refreshSystemTime = null; explanation.textContent = detail; }
    if(message && kind==="success" && !detail)connectionFeedbackTimer=setTimeout(()=>connectionFeedback(),5000);
  }

  const connectionInputs = ["connection-name", "connection-url"];

  function clearPlatformErrors() {
    for (const id of connectionInputs) $(id).setAttribute("aria-invalid", "false");
  }

  function connectionInputError(id, message) {
    $(id).setAttribute("aria-invalid", "true");
    connectionFeedback(message, "error");
    $(id).focus();
  }

  function connectionAuthFields() {
    resetForms();
    const isProfile = connectionIsProfile(), isRepository = connectionIsRepository();
    $("connection-provider-field").hidden = !!platforms.selected;
    $("connection-name-field").classList.toggle("connection-field-wide",!!platforms.selected);
    clearPlatformErrors();
    connectionFeedback();
    $("connection-validation").hidden=false;
    $("connection-notes").hidden = isRepository || !platforms.selected;
    if (isProfile || isRepository) $("connection-save").textContent = "保存连接";
    if (isProfile || isRepository) {$("connection-save").hidden=false;$("connection-actions").hidden=false;}
    profileUI.renderForm();
    $("connection-url-row").hidden = isProfile;
    $("connection-url").required = !isProfile;
    $("connection-name").placeholder = isProfile ? profileUI.namePlaceholder?.() || "连接名称" : "连接名称";
    $("connection-url").placeholder = "https://example.com";
    repositoryUI.renderForm();
    $("platform-connection-settings").hidden = !isRepository;
    sourceUI.renderForm();
    renderProfileEditor();
    selectedForm()?.render(platforms.selected);
  }

  function connectionIsProfile() {return !!profileUI.isSelected?.();}

  function connectionIsRepository() { return !!repositoryUI.isSelected?.(); }

  function renderPlatformReferences() {
    const item = platforms.selected;
    $("connection-delete-hint").hidden=!item?.references?.length;
    const pending = connectionIsProfile() ? platforms.profilePending : connectionIsRepository() ? platforms.repositoryPending : sourceUI.pending;
    const active = connectionIsProfile() ? platforms.profileStarting || platforms.auth : connectionIsRepository() ? platforms.repositoryLogout : sourceUI.authorization;
    const source=connectionIsSource();
    const flow = pending || active, affected = flow?.affected || (source ? sourceUI.affected : undefined);
    const groups = affected ? affected.map(a => {
      const connection = platforms.items.find(c => c.id === a.id);
      return { name: connection?.name || "其他共享连接", references: (a.referenced_rooms || []).map(ref => ({
        ...ref, ...connection?.references?.find(r => r.room_id === ref.room_id && r.room_instance === ref.room_instance),
      })) };
    }) : item ? [{ name: item.name, references: item.references || [] }] : [];
    if (flow && !groups.length) groups.push({name:"",references:[]});
    $("connection-auth-confirmation").hidden = !pending;
    $("connection-auth-confirmation-title").textContent = pending?.title || "";
    $("connection-auth-confirmation-description").textContent = pending?.description || "";
    $("connection-auth-confirmation-description").hidden = !pending?.description;
    $("connection-auth-confirm").textContent = pending?.confirmLabel || "继续登录";
    $("connection-auth-confirm").classList.toggle("danger-button",pending?.action === "logout");
    for (const id of ["connection-auth-confirm","connection-auth-dismiss"]) $(id).disabled = platforms.sending;
    const count = new Set(groups.flatMap(group => group.references.map(ref => JSON.stringify([ref.room_id, ref.room_instance])))).size;
    $("connection-references").hidden = !groups.length || !flow && count===0;
    $("connection-references").dataset.impact = String(!!flow);
    $("connection-references-title").textContent = `使用此连接的会话 · ${count}`;
    $("connection-reference-list").replaceChildren(...groups.map(group => {
      const section = document.createElement("div"); section.className = "connection-reference-group";
      if (groups.length > 1) { const title = document.createElement("h5"); title.textContent = group.name; section.append(title); }
      const list = document.createElement("ul");
      for (const ref of group.references) {
        const row = document.createElement("li"), name = document.createElement("span");
        name.textContent = ref.name || "房间信息待刷新"; row.append(name);
        if (ref.pending) { const status = document.createElement("small"); status.textContent = "待完成绑定"; row.append(status); }
        list.append(row);
      }
      if (!group.references.length) { const empty = document.createElement("li"); empty.className = "quiet"; empty.textContent = "暂无房间引用"; list.append(empty); }
      section.append(list); return section;
    }));
  }

  async function cancelPlatformAuth() {await repositoryUI.cancel();await sourceUI.cancel();await profileUI.cancelLarkAuth();}

  function updatePlatformItem(item) {
    runtime.platformRead.invalidate();
    platforms.generation++; // A confirmed mutation supersedes earlier list reads.
    const index = platforms.items.findIndex(c => c.id === item.id);
    if (index < 0) platforms.items.push(item); else platforms.items[index] = item;
    if (platforms.selected?.id === item.id) platforms.selected = item;
  }

  async function refreshPlatformState({ background = false, ...options } = {}) {
    const ws = workspaceUI.workspaceView, catalog = state.catalog, member = membersUI.memberToolsView;
    if (!ws || !catalog) return;
    await Promise.all([
      workspaceUI.loadWorkspacePlatforms({ background, ...options }),
      notificationsUI.loadNotificationSubscriptions(catalog, ws, options),
      member && membersUI.toolsCurrent(member) && (!background || !$("activity-dialog").hidden || $("notification-detail").open)
        ? membersUI.loadCLITools(member, { background, ...options }) : undefined,
    ]);
    if (ws === workspaceUI.workspaceView && catalog.service_epoch === state.catalog?.service_epoch &&
        (!member || membersUI.toolsCurrent(member))) notificationsUI.renderNotificationPlatforms();
  }

  function connectionPayload(extra) {
    return { service_epoch: state.catalog.service_epoch, caller: { kind: "human", id: state.operator }, ...extra };
  }

  function authorizationFollowupFeedback(followup) {
    const pending=followup?.notifications==="pending" || followup?.onboarding==="pending" || followup?.connection_view==="pending";
    const message=(followup?.connection_view==="pending" ? "连接已保存，显示状态尚未确认，请返回列表刷新。" : "")+(followup?.notifications==="restored" ? "原有通知已恢复。" : followup?.notifications==="pending" ? "部分通知尚未恢复，请在对应会话中同步。" : "")+
      (followup?.onboarding==="pending" ? "接入设置尚未完成，请继续原接入操作。" : followup?.onboarding==="completed" ? "接入设置已完成。" : "");
    return {pending,message};
  }

  function showAuthorizationNotice(message) {
    platforms.authorizationNotice=message;
    connectionFeedback(message,"status");
  }

  function renderPlatforms() {
    $("platforms-empty").hidden = platforms.items.length > 0;
    $("platforms-list").replaceChildren(...platforms.items.map(item => {
      const button = document.createElement("button"); button.type = "button"; button.className = "connection-row";button.dataset.platformId=item.id;
      const label = document.createElement("span"), name = document.createElement("strong"), detail = document.createElement("small"), status = document.createElement("span");
      name.textContent = item.name; detail.textContent = formContributions.get(item.provider)?.detail?.(item) || (profileUI.supports?.(item) ? profileUI.detail(item) : `${state.platformGuidance?.find(p => p.provider === item.provider)?.label || item.provider} · ${item.url}`);
      status.className = "connection-state";
      status.textContent = item.credential_kind === "oauth" && item.authorization_status !== "active" ? (item.authorization_status === "logged_out" ? "已退出" : "需要重新授权") : item.validation.status === "valid" ? "已验证" : item.validation.status === "failed" ? "验证失败" : "未验证";
      status.append(createNavigationIcon(document));
      label.append(name, detail); button.append(label, status);
      button.addEventListener("click", () => editPlatform(item)); return button;
    }));
  }

  async function loadPlatforms({ current = () => true, onFailure = () => {} } = {}) {
    if (profileProvider && (profileIdentity !== profileScope() || !profileSettings())) showPlatformList();
    const generation = ++platforms.generation;
    // Keep the current content while reading; only a failed read needs an action.
    $("platforms-list-view").setAttribute("aria-busy", "true");
    $("platforms-retry").disabled = true;
    $("platforms-retry").textContent = "重试中…";
    try {
      const data = await runtime.platformRead.read();
      if (!current() || generation !== platforms.generation) return;
      repositoryUI.capabilities?.(data); profileUI.acceptCapabilities?.(data); platforms.items = data.platforms; renderPlatforms();
      $("platforms-load-error").hidden = true;
      if (!$("platforms-list-view").hidden) connectionFeedback(platforms.authorizationNotice || "");
    } catch (error) {
      if (current() && generation === platforms.generation) {
        $("platforms-empty").hidden = true;
        $("platforms-load-error").hidden = false; onFailure(error);
      }
    } finally {
      if (current() && generation === platforms.generation) {
        $("platforms-list-view").setAttribute("aria-busy", "false");
        $("platforms-retry").disabled = false;
        $("platforms-retry").textContent = "重试";
      }
    }
  }

  function showPlatformList() {
    resetForms();
    clearProfileEditor();
    platforms.authorizationNotice=null;
    platforms.returnToSource = false;
    $("connection-name").readOnly=false;
    profileUI.clearLarkConfirmation();
    repositoryUI.clearConfirmation();
    repositoryUI.clearSecret();
    sourceUI.clearConfirmation();
    platforms.formVersion++; platforms.discovery = null; platforms.detecting = false; profileUI.clearLarkAuthView(); profileUI.resetLarkSetup(); profileUI.closeLarkControls(); platforms.profileDiscoveryError = null;
    onboardingUI.onboarding.active=false;
    platforms.selected = null; sourceUI.resetForm();
    settingsUI.showPlatforms();
    $("connection-form").hidden = true; $("platforms-list-view").hidden = !state.managed;
    $("platforms-load-error").hidden = true;
    connectionFeedback();onboardingUI.renderOnboarding();
  }

  function editPlatform(item = null, { fromSource = false, discover = true, fixed = null } = {}) {
    resetForms();
    clearProfileEditor();
    platforms.authorizationNotice=null;
    if ($("connection-form").hidden || fromSource) platforms.returnToSource = fromSource;
    $("connection-name").readOnly=false;
    if(!$("platforms-list-view").hidden){platforms.listReturn={scroll:$("settings-panels").scrollTop,id:item?.id};$("settings-panels").scrollTop=0;}
    settingsUI.showPlatforms();
    profileUI.clearLarkConfirmation();
    repositoryUI.clearConfirmation();
    repositoryUI.resetForm(item);
    sourceUI.clearConfirmation();
    platforms.formVersion++; platforms.discovery = null; platforms.detecting = false; profileUI.clearLarkAuthView(); profileUI.resetLarkSetup(); profileUI.closeLarkControls(); platforms.profileDiscoveryError = null;
    clearPlatformErrors();
    platforms.selected = item;onboardingUI.onboarding.active=false;onboardingUI.onboarding.fixed=fixed;sourceUI.resetApplicationSelection();
    onboardingUI.renderOnboarding();
    sourceUI.resetForm(item);
    $("connection-form").hidden = false; $("platforms-list-view").hidden = true;
    $("connection-title").textContent = item ? `${profileUI.supports?.(item) ? profileUI.label(item) : state.platformGuidance?.find(p=>p.provider===item.provider)?.label || item.provider}设置` : "添加平台";
    $("connection-name").value = item?.name || "";
    const providers=[...(sourceUI.option() ? [sourceUI.option()] : []),...(repositoryUI.options?.() || []),...(profileUI.options?.() || []),...[...formContributions].map(([provider,form])=>new Option(form.label,provider)),...(state.platformGuidance || []).filter(p => p.profile_settings).map(p => new Option(p.label,p.provider))].filter(option => spaceCapabilities()[profileUI.optionProvider?.(option.value) || option.value] !== false && state.platformGuidance?.some(p => p.provider === (profileUI.optionProvider?.(option.value) || option.value) && p.allowed));
    const provider=profileUI.supports?.(item) ? profileUI.optionValue(item) : item?.provider;
    const selected=provider ? providers.find(option=>option.value===provider)?.value : providers[0]?.value;
    setSelectOptions("connection-provider",providers,selected || "");
    $("connection-fields").hidden=!selected;
    if (!selected) {
      $("connection-fields").disabled=true;
      connectionFeedback(item ? "此平台在当前部署中暂不可用，请联系管理员。" : "此部署暂未开放可连接的平台，请联系管理员。", "error");
      return;
    }
    $("connection-provider").disabled = !!item;
    $("connection-url").value = item?.url || (connectionIsRepository() ? repositoryUI.connectionOrigin() : ""); $("connection-url").readOnly = !!item;
    profileUI.resetForm(item);
    $("connection-notes").hidden = !item;
    const v = item?.validation;
    $("connection-validation").textContent = v?.status === "valid" ? `已验证 · @${v.username}`
      : v?.status === "failed" ? connectionValidationErrors[v.error_code] || "验证失败。" : "尚未验证连接。";
    settingsUI.bindSystemTime($("connection-validation"), () => { $("connection-validation").title = [v?.user_id ? `账号 ID ${v.user_id}` : "", v?.checked_at ? `验证于 ${settingsUI.formatDate(v.checked_at)}` : ""].filter(Boolean).join(" · "); });
    renderPlatformReferences();
    $("connection-delete").disabled = !!item?.references?.length;
    for (const id of ["connection-delete", "connection-verify"]) $(id).hidden = !item;
    connectionFeedback(); connectionAuthFields();
    $("connection-fields").disabled = false; $("connection-name").focus();
    if(!connectionIsProfile() && !connectionIsRepository() && !connectionIsSource() && !selectedForm()){
      $("connection-save").disabled=!!item && !connectionDirty();$("connection-verify").disabled=false;
    }
    onboardingUI.renderOnboarding();
    if (!discover) { if(connectionIsSource()) sourceUI.renderAccount(); return; }
    if (connectionIsProfile()) return profileUI.detectLarkPlatform();
    if (connectionIsRepository()) return repositoryUI.detect();
    if (connectionIsSource()) {sourceUI.renderAccount();return sourceUI.discover();}
  }

  function connectionDirty() {
   const item=platforms.selected;
   return !item || (profileSettings() && JSON.stringify(profileDraft())!==JSON.stringify(item.cli_profile)) || $("connection-name").value.trim()!==item.name || (profileUI.supports?.(item) && JSON.stringify(profileUI.larkProfileDraft())!==JSON.stringify(item.cli_profile)) || (repositoryUI.supports?.(item) && JSON.stringify(repositoryUI.profileDraft())!==JSON.stringify(item.cli_profile));
  }

  async function returnFromPlatform() {
    if (platforms.sending || $("connection-back").disabled) return;
    if (platforms.returnToSource) { await settingsUI.closeSettings(); return; }
    if (platforms.auth || sourceUI.authorization || platforms.repositoryAuth) await cancelPlatformAuth();
    if (onboardingUI.onboarding.pending) await onboardingUI.onboardingAction("status",{discardUnconnected:true});
    showPlatformList(); await loadPlatforms();
    if(platforms.listReturn && $("settings-dialog").open && settingsUI.settingsTab==="platforms" && $("connection-form").hidden){
      const back=platforms.listReturn;
      ([...$("platforms-list").children].find(row=>row.dataset.platformId===back.id) || $("connection-new")).focus({preventScroll:true});
      $("settings-panels").scrollTop=back.scroll;
    }
    runtime.navigationChanged();
  }

  async function connectionAction(action) {
    const form=selectedForm();
    if(form && await form.submit?.(action)!==false)return;
    if (platforms.sending || platforms.auth || platforms.profilePending || sourceUI.authorization || sourceUI.pending || platforms.repositoryAuth || platforms.repositoryPending || platforms.detecting || !state.catalog) return;
    const item = platforms.selected;
    if (action==="save" && item && onboardingUI.onboarding.active) {
      onboardingUI.onboarding.busy=true;platforms.sending=true;$("connection-fields").disabled=true;$("close-settings").disabled=true;$("connection-back").disabled=true;onboardingUI.renderOnboarding();
      try {
        const version=platforms.formVersion,identity=onboardingUI.onboardingIdentity(),op=await onboardingUI.prepareOnboarding();
        const applied=await request("/v1/platforms/onboarding/apply",connectionPayload({operation_id:op.operation_id}),undefined,50000);
        if(onboardingUI.onboardingCurrent(version,identity)){onboardingUI.acceptOnboarding(applied);await loadPlatforms();await refreshPlatformState();}
      }
      catch(error) {onboardingUI.onboarding.error=error.code ? "启用结果未确认，请读取进度。" : error.message;onboardingUI.renderOnboarding();}
      finally {onboardingUI.onboarding.busy=false;platforms.sending=false;$("connection-fields").disabled=false;$("close-settings").disabled=false;$("connection-back").disabled=false;onboardingUI.renderOnboarding();}return;
    }
    if (connectionIsProfile() && profileUI.setupIncomplete?.()) {connectionFeedback("请先核对应用并完成授权，再保存连接。", "error");return;}
    if (action === "save" && item && !connectionDirty()) return;
    if (action === "save" && connectionIsSource() && !item) return sourceUI.start("login");
    if (action !== "save" && !item) return;
    if (action === "verify" && connectionDirty()) { connectionFeedback("请先保存更改，再验证连接。", "error"); return; }
    const version = platforms.formVersion, epoch = state.catalog.service_epoch, operator = state.operator;
    const responseCurrent = () => platforms.formVersion === version && state.catalog?.service_epoch === epoch && state.operator === operator;
    const stillCurrent = () => platforms.formVersion === version && state.catalog?.service_epoch === epoch && state.operator === operator && platforms.selected?.id === item?.id && platforms.selected?.version === item?.version && !platforms.sending;
    if (action === "delete") {
      if (!await confirmAction({title:`删除「${item.name}」连接？`,message:"删除后将无法通过此连接访问平台。",confirmLabel:"删除连接"}) || !stillCurrent()) return;
    }
    let payload = { id: item?.id || randomUUID().replaceAll("-", ""), version: item?.version || 0 };
    if (action === "save") {
      clearPlatformErrors();
      payload = { ...payload, name: $("connection-name").value.trim(), provider: connectionIsProfile() ? profileUI.provider() : $("connection-provider").value, url: connectionIsProfile() ? profileUI.connectionOrigin() : $("connection-url").value.trim() };
      if (profileSettings()) {
        const profile = profileDraft();
        if (!profile.profile) {profileInput.focus();return;}
        if (!item || JSON.stringify(profile)!==JSON.stringify(item.cli_profile)) payload.cli_profile=profile;
      }
      if (repositoryUI.supports?.(payload)) {
        if (!repositoryUI.saveProfile(payload, item)) return;
      }
      if (profileUI.supports?.(payload) && !profileUI.saveProfile(payload,item)) return;
    }
    if (payload.cli_profile && item?.references?.length) {
      if (!await confirmAction({title:`替换「${item.name}」账号配置？`,message:`影响会话：${item.references.map(ref=>ref.name).join("、")}。\n将等待正在执行的工具结束，替换后需重新验证连接并核对绑定。`,confirmLabel:"替换配置"}) || !stillCurrent()) return;
      payload.referenced_rooms=item.references.map(({room_id,room_instance})=>({room_id,room_instance}));
    }
    platforms.sending = true; $("connection-fields").disabled = true;
    $("connection-back").disabled = true; $("close-settings").disabled = true;
    connectionFeedback(action === "verify" ? "正在验证…" : action === "delete" ? "正在删除…" : "正在保存…");
    let savedResult = null;
    try {
      const op=action==="save" && onboardingUI.onboarding.active ? await onboardingUI.prepareOnboarding() : null;
      if (op) payload={...payload,id:op.platform_id,url:op.input.origin,onboarding_id:op.operation_id};
      let result = await request(`/v1/platforms/${action}`, connectionPayload(payload), undefined, 40000);
      if (!responseCurrent()) return;
      if (result.onboarding) onboardingUI.acceptOnboarding(result.onboarding);
      if (action === "delete") { runtime.platformRead.invalidate(); showPlatformList(); await loadPlatforms(); connectionFeedback("连接已删除。", "success"); }
      else if (action === "save") {
        savedResult = result;
        updatePlatformItem(result);
        if ((result.credential_kind === "cli_profile" || (profileUI.supports?.(result) || repositoryUI.supports?.(result))) && result.validation.status !== "valid") {
          connectionFeedback("连接已保存，正在验证账号…");
          result = await request("/v1/platforms/verify", connectionPayload({ id: result.id, version: result.version }), undefined, 40000);
          if (!responseCurrent()) return;
          savedResult = result; updatePlatformItem(result);
          if (result.validation.status !== "valid") {
            await editPlatform(result);
            connectionFeedback(`连接已保存，但验证失败：${connectionValidationErrors[result.validation.error_code] || "请核对账号授权后重试。"}`, "error");
            return;
          }
        }
        // Use the confirmed save response immediately; an earlier list read must
        // not replace it with an older version after returning to the list.
        platforms.generation++;
        let index = platforms.items.findIndex(item => item.id === result.id);
        if (index < 0) { index = platforms.items.length; platforms.items.push(result); }
        else platforms.items[index] = result;
        showPlatformList(); renderPlatforms();
        $("platforms-list-view").setAttribute("aria-busy", "false");
        connectionFeedback((result.credential_kind === "cli_profile" || (profileUI.supports?.(result) || repositoryUI.supports?.(result))) ? "连接已保存，账号验证成功。" : "名称已保存。", "success");
        $("platforms-list").children[index].focus();
      } else { updatePlatformItem(result); await editPlatform(result); connectionFeedback(result.validation.status === "valid" ? "连接验证成功。" : connectionValidationErrors[result.validation.error_code] || "验证失败。", result.validation.status === "valid" ? "success" : "error"); }
    } catch (error) {
      if (!responseCurrent()) return;
      // Reconcile only by explicit list refresh. Never resend a secret request.
      const errors = { conflict: "连接已变化，请返回列表重新加载后再编辑。", request: profileUI.supports?.(payload) ? "连接未保存：请检查连接名称及自动检测的 CLI 配置。" : "连接未保存：请检查连接名称、HTTPS 实例地址及认证来源。", identity: "服务身份已变化，请刷新页面后重试。", capacity: "平台数量已达上限。", busy: "操作尚未结束，请稍后返回列表核对。" };
      if (savedResult) { await editPlatform(savedResult); connectionFeedback("连接已保存，验证结果未确认。请重新验证。", "error"); }
      else connectionFeedback(errors[error.code] || "操作结果未确认，请返回列表核对。", "error");
    } finally {

      platforms.sending = false; settingsUI.renderSettingsNavigation(); if (connectionIsSource()) sourceUI.renderSave(); $("connection-fields").disabled = false;
      $("connection-back").disabled = false; $("close-settings").disabled = false;
      void refreshPlatformState();
    }
  }

  function clearSecrets() { sourceUI.clearSecret(); repositoryUI.clearSecret(); }

  function mount() {
    $("settings-dialog").addEventListener("close",resetForms);
    $("connection-auth-confirm").addEventListener("click",()=>{
      if (connectionIsRepository()) return repositoryUI.logout();
      if (connectionIsProfile()) { if (platforms.profilePending) return profileUI.beginLarkAuth(platforms.profilePending); }
      else if (sourceUI.pending?.action === "configure") return sourceUI.editApplication();
      else if (sourceUI.pending) return sourceUI.begin(sourceUI.pending);
    });

    $("connection-auth-dismiss").addEventListener("click",()=>{
      if (connectionIsRepository()) {repositoryUI.dismissConfirmation();}
      else if (connectionIsProfile()) {const action=platforms.profilePending?.action;profileUI.clearLarkConfirmation();$(profileUI.larkAuthButton(action)).focus();}
      else sourceUI.dismissConfirmation();
      connectionFeedback("已取消本次操作。");
    });

    $("connection-new").addEventListener("click",async()=>{
      if (onboardingUI.onboarding.pending && !onboardingUI.onboardingDone()) {onboardingUI.onboarding.error="请先继续上次接入，或停止剩余步骤。";onboardingUI.renderOnboarding();return;}
      onboardingUI.clearOnboarding();await editPlatform();await onboardingUI.startOnboardingOptions();
    });

    $("connection-name").addEventListener("input",()=>{if (connectionIsProfile()) profileUI.renderLarkAccount();else if (connectionIsRepository()) repositoryUI.renderAccount();else if (connectionIsSource()) sourceUI.renderSave();else if(selectedForm())selectedForm().refresh?.();else $("connection-save").disabled=!!platforms.selected && (!$("connection-name").value.trim() || !connectionDirty());});

    const accountMenus=()=>[...$("connection-form").querySelectorAll("details[open]")].filter(menu=>menu.classList.contains("connection-manage"));
    document.addEventListener("pointerdown",event=>{for(const menu of accountMenus())if(!menu.contains(event.target))menu.open=false;});
    $("connection-form").addEventListener("keydown",event=>{if(event.key==="Escape" && accountMenus().length){event.preventDefault();event.stopPropagation();const menus=accountMenus();for(const menu of menus)menu.open=false;menus[0].querySelector("summary").focus();}});
    $("connection-form").addEventListener("click",event=>{for(const menu of accountMenus())if(menu.contains(event.target) && event.target.closest?.("button,a"))menu.open=false;});

    $("connection-back").addEventListener("click", returnFromPlatform);

    $("platforms-retry").addEventListener("click", loadPlatforms);

    $("connection-provider").addEventListener("change", async () => {
      profileUI.resetLarkSetup(); profileUI.closeLarkControls(); platforms.profileDiscoveryError = null;
      sourceUI.resetForm();
      profileUI.clearLarkConfirmation();
      repositoryUI.clearConfirmation();
      if (platforms.repositoryAuth) await repositoryUI.cancel();
      repositoryUI.resetForm();
      platforms.formVersion++; platforms.discovery = null; platforms.detecting = false;
      profileUI.resetForm();
      if (!platforms.selected) {
        $("connection-url").value = connectionIsProfile() ? profileUI.connectionOrigin() : connectionIsRepository() ? repositoryUI.connectionOrigin() : "";
        profileUI.resetName?.();
      }
      connectionAuthFields();
      onboardingUI.renderOnboarding();
      if (connectionIsProfile()) return profileUI.detectLarkPlatform();
      if (connectionIsRepository()) return repositoryUI.detect();
      if (connectionIsSource()) {sourceUI.renderAccount();return sourceUI.discover();}
    });

    $("connection-url").addEventListener("change", () => { sourceUI.resetApplicationSelection();if(connectionIsRepository()) return repositoryUI.detect(); if (connectionIsSource()) return sourceUI.discover(); });

    // Leaving or freezing a browser page is not cancellation of Server work.
    window.addEventListener("pagehide", clearSecrets);

    $("connection-form").addEventListener("submit", event => {
      event.preventDefault();
      if (connectionIsSource() && (!platforms.selected || !connectionDirty() && sourceUI.hasApplicationDraft())) return sourceUI.configure();
      return connectionAction("save");
    });

    $("connection-verify").addEventListener("click", () => connectionAction("verify"));

    $("connection-delete").addEventListener("click", () => connectionAction("delete"));
  }

  return {
 sourceAuthorization:()=>sourceUI.authorization,
    registerConnectionForm(provider,form){if(formContributions.has(provider))throw Error(`duplicate connection form: ${provider}`);formContributions.set(provider,form);return ()=>{const active=$("connection-provider").value===provider && !$("connection-form").hidden;form.reset();formContributions.delete(provider);if(active)showPlatformList();};},
    hasConnectionForm:()=>!!selectedForm(),
    mount,
    reconcileProfileSettings,
    clearSecrets,
    platforms,
    connectionValidationErrors,
    editPlatform,
    returnFromPlatform,
    connectionIsProfile,
    connectionIsRepository,
    connectionPayload,
	 authorizationFollowupFeedback,
    showAuthorizationNotice,
    loadPlatforms,
    connectionFeedback,
    connectionAuthFields,
    renderPlatformReferences,
    updatePlatformItem,
    refreshPlatformState,
    connectionDirty,
    showPlatformList,
    connectionInputError,
    cancelPlatformAuth,
    connectionAction
  };
}
