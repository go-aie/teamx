import { spaceURL } from "../space-context.mjs";
// Lark application setup, account discovery and authorization lifecycle.
import {imageUploadStatus} from "./lark-capabilities.mjs";
export function createLarkConnection({ env, runtime, connectionsUI, settingsUI, onboardingUI }) {
  const { document, window, Option, setTimeout, clearTimeout, request } = env;
  const { $, setSelectOptions } = runtime;

  let disposed = false, capabilityTimer = null;
  const reads = new Set();
  async function read(path, body, timeout) {
    const controller = new AbortController(); reads.add(controller);
    try { return await request(path, body, undefined, timeout, controller.signal); }
    finally { reads.delete(controller); }
  }

  function renderForm() {
    const selected=["feishu","lark"].includes($("connection-provider").value);
    $("connection-profile-row").hidden=!selected;
    for(const id of ["connection-executable","connection-profile"]){
      $(id).setAttribute("aria-required",String(selected));$(id).setAttribute("aria-invalid","false");
    }
  }

  function resetForm(item) {
    setSelectOptions("connection-profile",[new Option("", item?.cli_profile?.profile || "")],item?.cli_profile?.profile || "");
    $("connection-executable").value=item?.cli_profile?.executable || "";
    $("connection-advanced").open=false;$("connection-capabilities").hidden=true;$("connection-capability-details").open=false;
    $("connection-setup-new").checked=true;$("connection-setup-existing").checked=false;
    $("connection-setup-copy").textContent="复制命令";$("connection-setup-copy-status").textContent="";
  }

  function outsideControls(event) {
    if (!disposed && $("connection-account-manage").open && !event.target.closest?.("#connection-account-manage")) $("connection-account-manage").open=false;
  }

  function dispose() {
    if(disposed)return;
    disposed=true;
    for(const release of listeners.splice(0))release();
    clearTimeout(capabilityTimer);capabilityView=null;
    for(const controller of reads)controller.abort();
    document.removeEventListener("pointerdown",outsideControls);
    clearLarkAuthView();closeLarkControls();
    $("connection-application-permissions").removeAttribute("href");
    $("connection-setup-command").textContent="";
    const p=connectionsUI.platforms;
    p.formVersion++;p.discovery=null;p.detecting=false;p.profilePending=null;p.profileStarting=null;p.auth=null;p.profileDiscoveryError=null;
    resetLarkSetup();
    // Unmount is local cleanup. Preserve the persisted operation reference and
    // the shared sending gate until any in-flight write actually finishes.
  }

  const returnKey="teamx.lark-authorization";
  function clearSavedAuthorization() {try{runtime.storage?.removeItem(returnKey);}catch{}}
  function saveAuthorization(auth) {
    const ref={installation_id:runtime.state.installationID || "",operator:runtime.state.operator,service_epoch:runtime.state.catalog?.service_epoch,
      session_id:auth.session_id,platform_id:connectionsUI.platforms.selected?.id || "",action:auth.action,profile:auth.profile,stage:auth.stage};
    try{runtime.storage?.setItem(returnKey,JSON.stringify(ref));}catch{}
  }
  async function restoreAuthorization() {
    let ref;try{ref=JSON.parse(runtime.storage?.getItem(returnKey) || "null");}catch{}
    if(disposed || !ref)return;
    const state=runtime.state;
    const validProfile=ref.profile && ref.profile.version===1 && typeof ref.profile.profile==="string" && typeof ref.profile.executable==="string" && ["feishu","lark"].includes(ref.profile.brand);
    if(ref.installation_id!==(state.installationID || "") || ref.operator!==state.operator || typeof ref.session_id!=="string" || !["setup","login","logout"].includes(ref.action) || ref.action!=="setup" && !validProfile) {clearSavedAuthorization();return;}
    await settingsUI.openSettings("platforms");
    if(disposed)return;
    const item=connectionsUI.platforms.items.find(item=>item.id===ref.platform_id);
    if(ref.service_epoch!==state.catalog?.service_epoch) {
      clearSavedAuthorization();
      connectionsUI.showAuthorizationNotice("服务已重启，原飞书授权会话已结束。请核对连接状态；不会自动重新授权。");return;
    }
    await connectionsUI.editPlatform(item,{discover:!!item});
    if(disposed)return;
    if(!item) {
      $("connection-provider").value=ref.profile?.brand || "feishu";
      connectionsUI.connectionAuthFields();
      if(ref.profile) {
        $("connection-executable").value=ref.profile.executable;
        await detectLarkPlatform({profile:ref.profile.profile,exact:true});
      }
    }
    if(disposed)return;
    connectionsUI.platforms.auth={session_id:ref.session_id,action:ref.action,profile:ref.profile,stage:ref.stage,owner:connectionsUI.connectionPayload({}),affected:[]};
    renderLarkAccount();await refreshAuthorization();
  }

  function connectionBrand() { return $("connection-provider").value === "lark" ? "lark" : "feishu"; }

  function connectionOrigin() { return connectionBrand() === "lark" ? "https://open.larksuite.com" : "https://open.feishu.cn"; }

  function clearLarkAuthView() {
    $("connection-login-panel").hidden = true;
    $("connection-login-link").href = ""; $("connection-login-qr").src = "";
    $("connection-login-cancel").hidden = true;
  }

  // Setup results belong to this form only. A discovered application is not a verified user.
  function resetLarkSetup() { connectionsUI.platforms.profileSetupResult = null; connectionsUI.platforms.profileSetupUncertain = false; connectionsUI.platforms.larkAccountVerified = null; }

  function rememberLarkSetup(result) {
    connectionsUI.platforms.profileSetupResult = result;
    connectionsUI.platforms.profileSetupUncertain = true;
  }

  function larkSetupFailure(result) {
    const authorization = result.stage === "authorization";
    const outcome = result.status === "cancelled" ? "已取消" : result.status === "expired" ? "已过期" : "失败";
    if (authorization && result.configuration_found) {
      const reason = result.error_code === "permission_denied" ? "读取权限不足，请检查后继续授权。" : `授权${outcome}，请继续授权。`;
      return `应用已配置。${reason}`;
    }
    const reason = {configuration_unconfirmed:"结果未确认，请重新检测。",configuration_changed:"本机配置已变化，请核对后重新检测。",identity_mismatch:"应用或品牌不符，请核对后重新检测。",setup_brand_unverified:"Lark 网页配置尚未验证，请使用「修复连接」。"}[result.error_code];
    if (reason) return `${result.configuration_found ? "已发现本机配置。" : ""}${reason}`;
    return `${authorization ? "账号授权" : "应用配置"}${outcome}。${result.configuration_found ? "已发现本机配置" : "尚未确认本机配置"}，请重新检测。`;
  }

  function renderLarkSetupCommand() {
    const existing = $("connection-setup-existing").checked;
    const executable = $("connection-executable").value || "lark-cli";
    const profile = connectionsUI.platforms.discovery?.setup_profile || `teamx-${connectionBrand()}`;
    const command = `'${executable.replaceAll("'", "'\\''")}' config init${existing ? "" : " --new"} --brand ${connectionBrand()} --name ${profile}`;
    $("connection-setup-hint").textContent = existing
      ? "准备好已有开放平台应用的 App ID 和 App Secret，执行命令后按提示完成配置。"
      : "执行命令后，按提示在浏览器中创建并配置应用。";
    if ($("connection-setup-command").textContent !== command) {
      $("connection-setup-command").textContent = command;
      $("connection-setup-copy").textContent = "复制命令";
      $("connection-setup-copy-status").textContent = "";
    }
  }

  function closeLarkControls() {
    $("connection-application-picker").hidden = true;
    $("connection-application-change").setAttribute("aria-expanded", "false");
    $("connection-account-manage").open = false;
  }

  function larkApplicationLabel(option) {
    const setup = connectionsUI.platforms.profileSetupResult;
    if (option && setup?.cli_profile?.profile === option.name) return setup.app_name || setup.app_id || option.name;
    return option?.appId || option?.name || "尚未选择应用";
  }

  function renderLarkAccount() {
    if(disposed)return;
    settingsUI.renderSettingsNavigation();
    const option = connectionsUI.platforms.discovery?.profiles.find(p => p.name === $("connection-profile").value);
    const active = !!connectionsUI.platforms.auth || !!connectionsUI.platforms.profileStarting, pending = !!connectionsUI.platforms.profilePending;
    const setup = connectionsUI.platforms.profileSetupResult, hasProfiles = !!connectionsUI.platforms.discovery?.profiles.length;
    const blocked = !!setup && setup.stage !== "authorization" && setup.status !== "succeeded";
    const incomplete = !!setup && setup.status !== "succeeded";
    const application = (connectionsUI.platforms.auth || connectionsUI.platforms.profileStarting)?.stage === "application";
    const v = connectionsUI.platforms.selected?.validation;
    const same = !!connectionsUI.platforms.selected && JSON.stringify(larkProfileDraft()) === JSON.stringify(connectionsUI.platforms.selected.cli_profile);
    const expired = !!option?.user && ["expired", "error", "no_token"].includes(option.tokenStatus);
    const changedUser = same && v?.status === "valid" && !!option?.user && option.user !== v.username;
    const flowVerified = setup?.status === "succeeded" && setup.username === option?.user;
    const loginVerified = connectionsUI.platforms.larkAccountVerified?.username === option?.user && JSON.stringify(connectionsUI.platforms.larkAccountVerified?.profile) === JSON.stringify(larkProfileDraft());
    const verified = !expired && !changedUser && (same ? v?.status === "valid" : flowVerified || loginVerified);
    const needsAuth = !option?.user || expired || setup?.stage === "authorization" && incomplete;
    const needsRepair = !!connectionsUI.platforms.profileDiscoveryError || !!connectionsUI.platforms.profileSetupUncertain || expired || same && v?.status === "failed" || connectionBrand() === "lark" && !hasProfiles && !!connectionsUI.platforms.discovery;
    if (active || pending || connectionsUI.platforms.detecting) closeLarkControls();

    $("connection-application").hidden = !hasProfiles && !setup?.configuration_found && !active;
    $("connection-application-name").textContent = application ? "正在配置…" : setup?.configuration_found && active ? setup.app_name || setup.app_id : option ? larkApplicationLabel(option) : setup?.app_name || setup?.app_id || (connectionsUI.platforms.selected ? "原应用不可用，请重新选择" : "尚未选择应用");
    $("connection-application-change").textContent = option ? "更换…" : "选择…";
    $("connection-application-change").disabled = active || pending || connectionsUI.platforms.detecting;
    $("connection-profile-choice").hidden = !hasProfiles;
    $("connection-setup-other").hidden = connectionBrand() !== "feishu";
    $("connection-setup-other").disabled = active || pending || connectionsUI.platforms.detecting || connectionsUI.platforms.profileSetupUncertain;
    $("connection-account-section").hidden = !option && !active && !connectionsUI.platforms.detecting && !connectionsUI.platforms.profileDiscoveryError;
    $("connection-account-manage").hidden = !option?.user || active || pending || connectionsUI.platforms.detecting || blocked;
    $("connection-reauthorize").hidden = needsAuth;
    $("connection-account-reverify").hidden = !connectionsUI.platforms.selected || !same;
    $("connection-account-reverify").disabled = active || pending || connectionsUI.platforms.detecting;
    $("connection-logout").hidden = !option?.user || active || blocked || connectionsUI.platforms.detecting;
    $("connection-login").hidden = !option || !needsAuth || active || blocked || connectionsUI.platforms.detecting;
    $("connection-login").textContent = setup?.stage === "authorization" && incomplete ? "继续账号授权" : expired ? "重新授权" : `登录${connectionBrand() === "lark" ? "Lark" : "飞书"}`;
    for (const id of ["connection-profile", "connection-executable", "connection-detect", "connection-login", "connection-logout", "connection-reauthorize"]) $(id).disabled = active || pending || connectionsUI.platforms.detecting;
    const managed = managedProgram();
    $("connection-executable").disabled ||= managed;
    for (const id of ["connection-executable-label", "connection-executable", "connection-cli-hint"]) $(id).hidden = managed;
    $("connection-name").disabled = active || pending;
    $("connection-provider").disabled = active || pending || !!connectionsUI.platforms.selected || onboardingUI.onboarding.active && !!onboardingUI.onboarding.pending;
    $("connection-save").disabled = active || pending || incomplete || connectionsUI.platforms.detecting || !!connectionsUI.platforms.selected && (!$("connection-name").value.trim() || !connectionsUI.connectionDirty()) && !onboardingUI.onboarding.active;
    $("connection-save").textContent = onboardingUI.onboarding.active ? $("onboarding-only").checked ? "连接并核验" : "连接并启用" : connectionsUI.platforms.selected ? "保存更改" : "保存连接";
    $("connection-save").hidden = !connectionsUI.platforms.selected && (!option?.user || active || incomplete);
    $("connection-actions").hidden = !connectionsUI.platforms.selected && $("connection-save").hidden;
    $("connection-verify").hidden = true;
    $("connection-notes").hidden = true;
    $("connection-validation").hidden = true;
    $("connection-delete").disabled = active || pending || !!connectionsUI.platforms.selected?.references?.length;
    $("connection-delete").title=connectionsUI.platforms.selected?.references?.length ? "请先在相关会话中移除此连接的使用设置。" : "";
    $("connection-login-cancel").hidden = !connectionsUI.platforms.auth;
    $("connection-login-cancel").textContent = connectionsUI.platforms.auth?.action === "setup" ? "取消本次连接" : "取消本次登录";
    $("connection-guided").hidden = active || pending || connectionsUI.platforms.detecting || !connectionsUI.platforms.discovery || hasProfiles || !!setup;
    $("connection-guided-hint").textContent = connectionBrand() === "lark" ? "Lark 网页配置尚未验证，请展开「修复连接」配置本机应用。" : "通过官方页面创建新应用或连接已有应用，无需手动填写凭据。";
    $("connection-setup-start").hidden = connectionBrand() !== "feishu";
    $("connection-setup-start").textContent = "配置并连接";
    $("connection-setup-start").disabled = active || pending || connectionsUI.platforms.detecting || connectionsUI.platforms.profileSetupUncertain;
    $("connection-recheck").hidden = active || pending || !connectionsUI.platforms.profileSetupUncertain;
    $("connection-recheck").disabled = connectionsUI.platforms.detecting;
    $("connection-advanced").hidden = active || pending || connectionsUI.platforms.detecting || !needsRepair;
    if (!needsRepair) $("connection-advanced").open = false;
    $("connection-setup").hidden = managed || hasProfiles && !blocked;
    $("connection-detect").textContent = connectionsUI.platforms.detecting ? "正在检测…" : "重新检测";
    renderLarkSetupCommand();

    renderLarkCapabilities(!!option?.user && !expired && !changedUser && !incomplete && !active && !pending && !connectionsUI.platforms.detecting && (!same || v?.status === "valid"));
    connectionsUI.renderPlatformReferences();

    const checkFailed = capabilityView?.key === capabilityKey() && !!capabilityView.errorCode;
    const account = $("connection-account"), status = $("connection-account-state");
    status.hidden = true; status.textContent = ""; status.dataset.kind = "status";
    if (active) {
      account.textContent = application ? connectionsUI.platforms.auth?.qrURL ? "等待你完成应用配置…" : "正在准备应用配置页面…" : (connectionsUI.platforms.auth || connectionsUI.platforms.profileStarting).action === "logout" ? "正在退出登录…" : connectionsUI.platforms.auth?.qrURL ? "等待你完成账号授权…" : "正在准备账号授权…";
    } else if (connectionsUI.platforms.detecting) account.textContent = "正在检测…";
    else if (!connectionsUI.platforms.discovery) account.textContent = "检测失败，请展开「修复连接」检查本机工具。";
    else if (blocked) account.textContent = "应用配置待核对";
    else if (setup?.stage === "authorization" && incomplete) account.textContent = "账号授权未完成";
    else {
      account.textContent = option?.user || "尚未登录";
      if (option?.user) {
        status.hidden = false;
        status.textContent = expired ? "需要重新授权" : changedUser ? "账号已变化" : checkFailed ? "检查未通过" : verified ? "已验证" : same && v?.status === "failed" ? "验证失败" : "已登录，待验证";
        status.dataset.kind = expired || changedUser || checkFailed || same && v?.status === "failed" ? "error" : verified ? "success" : "status";
      }
    }
  }

  const capabilityNames = {"chat.read":"会话读取","message.read":"消息读取","document.read":"文档读取","notification.private":"私聊通知","notification.group":"群通知","token.renew":"自动续期","sender.name":"发送者姓名","people.search":"人员搜索","image.upload":"图片上传权限","message.reply":"普通回复","message.send":"指定群发送","message.send_self":"本人投递"};
  const capabilityReasons = {application_scopes_missing:"需管理员补权",user_scopes_missing:"需补全授权",account_pinning_unavailable:"需重新核验账号",refresh_token_missing:"无法自动续期",refresh_token_expired:"续期已过期",check_missing:"待核验",check_expired:"检查已过期"};
  let capabilityView = null;

  function capabilityKey() {return JSON.stringify([connectionsUI.platforms.formVersion,connectionsUI.platforms.selected?.id,connectionsUI.platforms.selected?.version,larkProfileDraft()]);}

  function renderLarkCapabilities(available) {
    $("connection-capabilities").hidden = !available;
    if (!available) return;
    const key = capabilityKey();
    if (capabilityView?.key !== key) {
      capabilityView = {key,loading:true};
      void checkLarkCapabilities(key);
    }
    const view = capabilityView, check = view.check;
    const capabilities = check?.capabilities || [], gaps = capabilities.filter(c=>c.state!=="ready");
    const blocked = gaps.filter(c=>c.state==="blocked"), unsupported = gaps.some(c=>c.state==="unsupported");
    const status = $("connection-capability-status");
    status.textContent = view.loading ? "正在检查账号权限…" : view.errorCode ? connectionsUI.connectionValidationErrors[view.errorCode] || "账号权限检查失败，请重新检查。" : !capabilities.length ? "账号权限暂未确认" : !gaps.length ? "账号权限已就绪" : blocked.length ? `${blocked.length} 项权限待处理` : unsupported ? "部分能力当前不可用" : "部分权限待核验";
    status.dataset.kind = !view.loading && (view.errorCode || blocked.length) ? "error" : !view.loading && capabilities.length && !gaps.length ? "success" : "status";
    $("connection-capability-list").replaceChildren(...capabilities.map(c=>{
      const row=document.createElement("li"),name=document.createElement("span"),value=document.createElement("span");
      name.textContent=capabilityNames[c.name] || c.name;
      value.textContent=c.state==="ready" ? "已就绪" : c.state==="unsupported" ? "当前服务不支持" : capabilityReasons[c.reason_code] || "待核验";
      if(c.name==="image.upload")value.textContent=`${imageUploadStatus(c)}；发送图文还需成员工具许可和目标权限`;
      value.dataset.kind=c.state==="ready" ? "success" : c.state==="blocked" ? "error" : "status";
      row.append(name,value);return row;
    }));
    $("connection-capability-details").hidden = view.loading || !capabilities.length;
    $("connection-authorize").hidden = view.errorCode !== "credential_rejected" && !check?.capabilities?.some(c=>c.next_action === "authorize_user");
    $("connection-capability-check").hidden = view.loading;
    const app = $("connection-application-permissions"), namespace = check?.account?.id?.namespace || "";
    const appID = namespace.startsWith("lark:open_id:") ? namespace.slice("lark:open_id:".length) : "";
    app.hidden = !check?.capabilities?.some(c=>c.next_action === "configure_application") || !/^cli_[a-zA-Z0-9_]+$/.test(appID);
    if (!app.hidden) app.href = `${connectionOrigin()}/app/${encodeURIComponent(appID)}/auth`;
    else app.removeAttribute("href");
  }

  async function checkLarkCapabilities(key = capabilityKey()) {
    const view = capabilityView = {key,loading:true};
    try {
      const check = await read("/v1/platforms/lark/permissions",connectionsUI.connectionPayload({cli_profile:larkProfileDraft()}),65000);
      if (disposed || capabilityView !== view || key !== capabilityKey()) return;
      view.check = check;
      clearTimeout(capabilityTimer);capabilityTimer=setTimeout(()=>{if(!disposed && capabilityView === view && key === capabilityKey()){view.check=null;renderLarkAccount();}},60000);
      void runtime.observe("configuration");
    } catch (error) { if (disposed || capabilityView !== view || key !== capabilityKey()) return; view.check = null; view.errorCode = error.code || "query_failed"; }
    finally { if (!disposed && capabilityView === view && key === capabilityKey()) { view.loading=false;renderLarkAccount(); } }
  }

  async function detectLarkPlatform({profile, exact = false, preserveSetup = false} = {}) {
    if (disposed || !connectionsUI.connectionIsProfile() || connectionsUI.platforms.auth || connectionsUI.platforms.profileStarting) return;
    clearLarkConfirmation();
    const version = ++connectionsUI.platforms.formVersion, brand = connectionBrand();
    const executableChoice = discoveryExecutable();
    const selected = profile ?? connectionsUI.platforms.profileSetupResult?.cli_profile?.profile ?? $("connection-profile").value;
    exact ||= !!connectionsUI.platforms.profileSetupUncertain;
    connectionsUI.platforms.detecting = true; connectionsUI.platforms.profileDiscoveryError = null; connectionsUI.platforms.discovery = null; renderLarkAccount();
    try {
      const data = await read("/v1/platforms/lark/discover", connectionsUI.connectionPayload({ ...executableChoice, brand }), 40000);
      if (disposed || version !== connectionsUI.platforms.formVersion) return;
      connectionsUI.platforms.discovery = data;
      $("connection-executable").value = data.executable;
      const labels = data.profiles.map(p => larkApplicationLabel(p));
      const options = data.profiles.map((p, i) => new Option(labels.filter(label => label === labels[i]).length > 1 ? `${labels[i]} · 配置 ${p.name}` : labels[i], p.name));
      if (exact || data.profiles.length !== 1 || selected && !data.profiles.some(p => p.name === selected)) options.unshift(new Option("选择应用配置", ""));
      setSelectOptions("connection-profile", options, data.profiles.some(p => p.name === selected) ? selected : selected || exact ? "" : data.profiles.length === 1 ? data.profiles[0].name : "");
      $("connection-profile-choice").hidden = !data.profiles.length;
      if (!preserveSetup) resetLarkSetup();
      connectionsUI.connectionFeedback();
    } catch (error) {
      if (disposed || version !== connectionsUI.platforms.formVersion) return;
      connectionsUI.platforms.profileDiscoveryError = error.code || "query_failed";
      $("connection-advanced").open = true;
      connectionsUI.connectionFeedback(connectionsUI.connectionValidationErrors[error.code] || "账号检测失败，请核对 CLI 配置或网络后重试。", "error");
    } finally {
      if (!disposed && version === connectionsUI.platforms.formVersion) { connectionsUI.platforms.detecting = false; renderLarkAccount(); }
    }
  }

  async function cancelLarkAuth(keepalive = false) {
    if(disposed)return;
    clearLarkConfirmation();
    const auth = connectionsUI.platforms.auth;
    clearLarkAuthView(); connectionsUI.platforms.formVersion++;
    const version = connectionsUI.platforms.formVersion;
    if (!auth) return;
    clearSavedAuthorization();
    // Detach the original local flow. Cancellation is never a logout/revocation.
    connectionsUI.platforms.auth = null;
    if (auth.action === "setup") connectionsUI.platforms.profileSetupUncertain = true;
    let result;
    try {
      const body = {...auth.owner, session_id: auth.session_id};
      if (keepalive) await globalThis.fetch(spaceURL("/v1/platforms/lark/cancel"), {method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(body),credentials:"same-origin",keepalive:true});
      else result = await request("/v1/platforms/lark/cancel", body);
      if (disposed || version !== connectionsUI.platforms.formVersion) return;
      if (result && auth.action === "setup") rememberLarkSetup(result);
    }
    catch { if (!disposed && version === connectionsUI.platforms.formVersion) connectionsUI.connectionFeedback("取消结果未确认，请重新检测。", "error"); }
    if (!disposed && version === connectionsUI.platforms.formVersion) renderLarkAccount();
    return result;
  }

  function larkAuthButton(action) {return action === "logout" ? "connection-logout" : "connection-login";}

  function clearLarkConfirmation() {
    const pending = connectionsUI.platforms.profilePending;
    connectionsUI.platforms.profilePending = null;
    if (pending) renderLarkAccount();
  }

  async function startLarkAuth(action) {
    if (disposed || connectionsUI.platforms.sending || connectionsUI.platforms.auth || connectionsUI.platforms.profilePending || connectionsUI.platforms.profileStarting || connectionsUI.platforms.detecting || !connectionsUI.platforms.discovery) return;
    const profile = larkProfileDraft();
    if (!profile.profile) return;
    const affected = connectionsUI.platforms.items.filter(c => c.provider === "lark" && c.cli_profile?.profile === profile.profile);
    const pending = {action,profile,version:connectionsUI.platforms.formVersion,
      affected:affected.map(c => ({id:c.id,version:c.version,referenced_rooms:(c.references || []).map(({room_id,room_instance}) => ({room_id,room_instance}))})),
      title:action === "logout" ? "退出登录将暂停以上房间的通知。" : "授权会暂停相关通知，原账号验证后自动恢复。",
      confirmLabel:action === "logout" ? "确认退出" : "继续授权",
      description:`申请当前功能所需的完整权限，具体发送仍需成员许可与指令。共用此应用配置的 CLI 和其他工具也会受影响。${action === "logout" ? "退出登录不等于取消应用的全部授权。" : ""}`};
    if (action === "logout" || affected.length) {
      connectionsUI.platforms.profilePending = pending;
      connectionsUI.connectionFeedback();renderLarkAccount();$("connection-auth-confirm").focus();
      return;
    }
    await beginLarkAuth(pending);
  }

  async function startLarkSetup() {
    if (disposed || !connectionsUI.connectionIsProfile() || connectionBrand() !== "feishu" || connectionsUI.platforms.sending || connectionsUI.platforms.auth || connectionsUI.platforms.profileStarting || connectionsUI.platforms.profilePending || connectionsUI.platforms.detecting || !connectionsUI.platforms.discovery || connectionsUI.platforms.profileSetupUncertain) return;
    if (!$("connection-name").value.trim()) {connectionsUI.connectionInputError("connection-name", "请输入连接名称。");return;}
    resetLarkSetup();
    await beginLarkAuth({action:"setup",stage:"application",version:connectionsUI.platforms.formVersion});
  }

  async function beginLarkAuth(pending) {
    const {action,profile,version,affected} = pending;
    if (disposed || !connectionsUI.connectionIsProfile() || connectionsUI.platforms.sending || connectionsUI.platforms.auth || connectionsUI.platforms.profileStarting || version !== connectionsUI.platforms.formVersion) return;
    connectionsUI.platforms.profileStarting = pending;
    clearLarkConfirmation();
    connectionsUI.platforms.sending = true; $("connection-fields").disabled = true; $("connection-back").disabled = true; $("close-settings").disabled = true;
    renderLarkAccount();
    connectionsUI.connectionFeedback(action === "setup" ? "正在准备配置页面…" : action === "logout" ? "正在退出登录…" : "正在发起授权…");
    const owner = connectionsUI.connectionPayload({});
    try {
      if(onboardingUI.onboarding.active && ["login","setup"].includes(action))await onboardingUI.prepareOnboarding();
      if(disposed || version !== connectionsUI.platforms.formVersion)return;
      const payload = action === "setup" ? {...discoveryExecutable(),brand:connectionBrand()} : {cli_profile:profile,affected};
      const result = await request(`/v1/platforms/lark/${action}`, {...owner,...payload}, undefined, 40000);
      if (disposed || version !== connectionsUI.platforms.formVersion) {
        if(!disposed)void request("/v1/platforms/lark/cancel", {...owner,session_id:result.session_id}).catch(() => {});
        return;
      }
      for (const c of result.platforms || []) connectionsUI.updatePlatformItem(c);
      connectionsUI.platforms.auth = {session_id:result.session_id,action,profile,affected,owner,stage:result.stage};
      saveAuthorization(connectionsUI.platforms.auth);
      connectionsUI.platforms.profileStarting = null;
      $("connection-account").textContent = action === "logout" ? "正在退出登录…" : "正在准备授权页面…";
      await refreshAuthorization();
    } catch (error) {
      if (disposed || version !== connectionsUI.platforms.formVersion) return;
      if (action === "setup") {
        connectionsUI.platforms.profileSetupUncertain = true;
        connectionsUI.connectionFeedback(connectionsUI.connectionValidationErrors[error.code] || (error.code === "busy" ? "已有操作正在处理，请稍后重新检测。" : error.code === "setup_brand_unverified" ? "此品牌的网页配置尚未验证，请展开「修复连接」检查本机应用。" : "配置结果未确认，请先重新检测。"), "error");
        return;
      }
      connectionsUI.connectionFeedback(connectionsUI.connectionValidationErrors[error.code] || (error.code === "conflict" ? "连接或引用范围已变化，请返回列表重新加载。" : error.code === "busy" ? "操作尚未结束，请稍后重新检测。" : "授权结果未确认，请重新检测。"), "error");
    } finally {
      connectionsUI.platforms.profileStarting = null;
      connectionsUI.platforms.sending = false; settingsUI.renderSettingsNavigation(); $("connection-fields").disabled = false; $("connection-back").disabled = false; $("close-settings").disabled = false;
      renderLarkAccount();
    }
  }

  const refreshAuthorization = () => runtime.observe("authorization:lark");
  async function readAuthorization({ current = () => true, onFailure = () => {} } = {}) {
    const auth = connectionsUI.platforms.auth;
    if (disposed || !auth) return;
    let finished = false, version = connectionsUI.platforms.formVersion;
    try {
      const result = await read("/v1/platforms/lark/status", {...auth.owner,session_id:auth.session_id});
      if (disposed || !current() || connectionsUI.platforms.auth !== auth || version !== connectionsUI.platforms.formVersion) return;
      if (auth.action === "setup" && (result.configuration_found || !["starting", "waiting"].includes(result.status))) rememberLarkSetup(result);
      if (result.status === "starting" || result.status === "waiting") {
        const application = result.stage === "application";
        // Remove the preceding stage's link and QR, including during OAuth startup.
        if (auth.stage !== result.stage || !result.verification_url || !result.qrcode_url) {clearLarkAuthView();auth.qrURL = null;}
        auth.stage = result.stage;
        $("connection-login-hint").textContent = application ? "创建或选择应用，完成后自动继续授权。" : "打开页面或扫码授权账号。";
        $("connection-login-link").textContent = application ? "打开配置页面 ↗" : "打开授权页面 ↗";
        $("connection-login-qr").alt = application ? "飞书应用配置二维码" : "飞书 / Lark 账号授权二维码";
        if (result.verification_url && result.qrcode_url) {
          $("connection-login-link").href = result.verification_url;
          if (auth.qrURL !== result.qrcode_url) { $("connection-login-qr").src = result.qrcode_url; auth.qrURL = result.qrcode_url; }
          $("connection-login-panel").hidden = false;
        }
        renderLarkAccount();
        connectionsUI.connectionFeedback();

        return;
      }
      clearSavedAuthorization();clearLarkAuthView(); connectionsUI.platforms.auth = null; finished = true;
      for (const item of result.platforms || []) connectionsUI.updatePlatformItem(item);
      void runtime.observe("configuration");
      const setup = auth.action === "setup";
      const detecting = detectLarkPlatform(setup ? {profile:result.cli_profile?.profile || "",exact:true,preserveSetup:true} : {preserveSetup:!!connectionsUI.platforms.profileSetupResult}); version = connectionsUI.platforms.formVersion;
      await detecting;
      if (disposed || version !== connectionsUI.platforms.formVersion) return;
      if (result.status === "succeeded") {
        if (auth.action === "logout") {resetLarkSetup();renderLarkAccount();}
        if (setup && (!result.cli_profile || $("connection-profile").value !== result.cli_profile.profile || !connectionsUI.platforms.discovery)) {
          connectionsUI.connectionFeedback("应用配置未确认，连接未保存。请重新检测。", "error");return;
        }
        if ((setup || connectionsUI.platforms.profileSetupResult) && connectionsUI.platforms.discovery?.profiles.find(p => p.name === $("connection-profile").value)?.user !== result.username) {
          rememberLarkSetup({...connectionsUI.platforms.profileSetupResult,status:"failed",stage:"application",error_code:"identity_mismatch"});renderLarkAccount();
          connectionsUI.connectionFeedback("账号与核验结果不符，连接未保存。请重新检测。", "error");return;
        }
        if (setup) {connectionsUI.platforms.profileSetupUncertain = false;$("connection-advanced").open = false;renderLarkAccount();}
        else if (auth.action === "login" && connectionsUI.platforms.profileSetupResult) {connectionsUI.platforms.profileSetupResult = {...connectionsUI.platforms.profileSetupResult,status:"succeeded",username:result.username};connectionsUI.platforms.profileSetupUncertain = false;renderLarkAccount();}
        if (auth.action === "login" && connectionsUI.platforms.discovery?.profiles.find(p => p.name === auth.profile.profile)?.user === result.username) {
          connectionsUI.platforms.larkAccountVerified = {profile:auth.profile,username:result.username};renderLarkAccount();
        }
        const savedProfile = connectionsUI.platforms.selected && JSON.stringify(auth.profile) === JSON.stringify(connectionsUI.platforms.selected.cli_profile);
        if (auth.action === "login" && savedProfile && connectionsUI.platforms.selected.validation.status !== "valid") {
          if (result.followup?.connection_view === "pending") {
            connectionsUI.connectionFeedback("账号授权已完成。" + connectionsUI.authorizationFollowupFeedback(result.followup).message, "status");return;
          }
          connectionsUI.connectionFeedback("账号已授权，连接验证结果未确认，请重新验证。", "error");return;
        }
        const sharedCount = (auth.affected || []).filter(c => c.id !== connectionsUI.platforms.selected?.id).length;
        const message = auth.action === "logout" ? "已退出登录。" : savedProfile ? "账号已验证。" : "账号已验证，请保存连接。";
        const shared = auth.action !== "logout" && sharedCount ? `已核对 ${sharedCount} 个共享连接；本人投递需在对应成员中重新核验。` : "";
        const renewal = result.renewal_unavailable ? "登录无法自动续期，请联系应用管理员。" : "";
        const detail = auth.action === "logout" ? "退出登录不等于取消应用的全部授权。如需完全取消，请前往飞书 / Lark 授权管理页。" : result.renewal_unavailable ? () => `登录将于 ${settingsUI.formatDate(result.expires_at)} 到期。请应用管理员在开发者后台开启「刷新 user_access_token」并发布新版本，再重新授权。` : "";
        const followup=connectionsUI.authorizationFollowupFeedback(result.followup);
        connectionsUI.connectionFeedback(message + shared + renewal + followup.message, result.renewal_unavailable || followup.pending ? "status" : "success", detail);
      } else connectionsUI.connectionFeedback(setup ? larkSetupFailure(result) : result.status === "cancelled" ? "登录已取消，请重新检测。" : connectionsUI.connectionValidationErrors[result.error_code] || "认证失败或已过期，请重新发起。", "error");
    } catch (error) {
      if (finished) { if (!disposed && version === connectionsUI.platforms.formVersion) connectionsUI.connectionFeedback("授权已完成，验证结果未确认。请重新验证。", "error"); return; }
      if (disposed || !current() || connectionsUI.platforms.auth !== auth) return;
      if (["identity","conflict"].includes(error.code)) {
        clearSavedAuthorization();clearLarkAuthView();connectionsUI.platforms.auth=null;renderLarkAccount();
        connectionsUI.connectionFeedback("原授权会话已结束或不属于当前账号，请核对连接列表；不会自动重新授权。", "status");return;
      }
      connectionsUI.connectionFeedback("授权状态暂不可读，正在核对原操作；不会重新发起或取消授权。", "error"); onFailure(error);

    }
  }

  function managedProgram() { return connectionsUI.platforms.managedProfileProgram || connectionsUI.platforms.discovery?.managed_program || connectionsUI.platforms.discovery?.managed_storage; }
  function discoveryExecutable() { return managedProgram() ? {} : {executable:$("connection-executable").value.trim()}; }
  function larkProfileDraft() {
    const profile=$("connection-profile").value.trim(), brand=connectionBrand();
    if (managedProgram()) {
      const original=connectionsUI.platforms.discovery?.profiles.find(p=>p.name===profile)?.cli_profile || connectionsUI.platforms.selected?.cli_profile;
      if (original?.profile===profile && original.brand===brand) return {...original};
    }
    return {version:1, executable:$("connection-executable").value.trim(), profile, brand, cli_version:"1.0.99"};
  }

  function saveProfile(payload,item) {
    const profileName = $("connection-profile").value.trim();
    if (!profileName || !connectionsUI.platforms.discovery?.profiles.some(p => p.name === profileName)) { connectionsUI.connectionFeedback("连接未保存：请先选择或连接应用。", "error"); return false; }
    if (!/^[A-Za-z0-9_.-]{1,128}$/.test(profileName) || profileName === "." || profileName === "..") {
      connectionsUI.connectionInputError("connection-profile", "连接未保存：应用配置名称无效，请点击「重新检测」。", "error"); return false;
    }
    const executable = $("connection-executable").value.trim();
    if (!executable.startsWith("/") || /[\x00\r\n]/.test(executable)) {
      connectionsUI.connectionInputError("connection-executable", "连接未保存：请填写 lark-cli 可执行文件的绝对路径，例如 /opt/homebrew/bin/lark-cli。"); return false;
    }
    const profile = larkProfileDraft();
    if (!item || JSON.stringify(profile) !== JSON.stringify(item.cli_profile)) payload.cli_profile = profile;
    return true;
  }

  const listeners = [];
  function on(element,type,handler) {
    const active = (...args) => { if(!disposed)return handler(...args); };
    element.addEventListener(type,active);
    listeners.push(()=>element.removeEventListener(type,active));
  }

  function mount() {
    on($("connection-profile"),"change", () => {clearLarkConfirmation();resetLarkSetup();closeLarkControls();connectionsUI.connectionFeedback();renderLarkAccount();$("connection-application-change").focus();});

    on($("connection-detect"),"click", detectLarkPlatform);

    on($("connection-recheck"),"click", detectLarkPlatform);

    on($("connection-setup-start"),"click", startLarkSetup);

    on($("connection-setup-other"),"click", startLarkSetup);

    on($("connection-application-change"),"click", () => {
      if (connectionsUI.platforms.auth || connectionsUI.platforms.profileStarting || connectionsUI.platforms.profilePending || connectionsUI.platforms.detecting || connectionsUI.platforms.sending) return;
      const open = $("connection-application-picker").hidden;
      $("connection-application-picker").hidden = !open;
      $("connection-application-change").setAttribute("aria-expanded", String(open));
      $("connection-account-manage").open = false;
      if (open) $("connection-profile").focus();
    });

    on($("connection-application-dismiss"),"click", () => {closeLarkControls();$("connection-application-change").focus();});

    on($("connection-application-picker"),"keydown", event => {if(event.key === "Escape") {event.preventDefault();event.stopPropagation();closeLarkControls();$("connection-application-change").focus();}});

    on($("connection-account-manage"),"toggle", () => {if ($("connection-account-manage").open) {$("connection-application-picker").hidden = true;$("connection-application-change").setAttribute("aria-expanded", "false");}});

    on($("connection-account-manage"),"keydown", event => {if (event.key === "Escape") {event.preventDefault();event.stopPropagation();$("connection-account-manage").open = false;$("connection-account-manage").querySelector("summary").focus();}});

    document.addEventListener("pointerdown", outsideControls);

    on($("connection-reauthorize"),"click", () => startLarkAuth("login"));

    on($("connection-account-reverify"),"click", () => {closeLarkControls();return connectionsUI.connectionAction("verify");});

    for (const id of ["connection-setup-new", "connection-setup-existing"]) on($(id),"change", renderLarkSetupCommand);

    on($("connection-setup-copy"),"click", async () => {
      const command = $("connection-setup-command").textContent, version = connectionsUI.platforms.formVersion;
      try {
        if (!window.navigator?.clipboard?.writeText) throw new Error("Clipboard unavailable");
        await window.navigator.clipboard.writeText(command);
        if (disposed || version !== connectionsUI.platforms.formVersion || command !== $("connection-setup-command").textContent) return;
        $("connection-setup-copy").textContent = "已复制";
        $("connection-setup-copy-status").textContent = "";
      } catch {
        if (disposed || version !== connectionsUI.platforms.formVersion || command !== $("connection-setup-command").textContent) return;
        $("connection-setup-copy-status").textContent = "无法自动复制，请选中上方命令复制。";
      }
    });

    on($("connection-executable"),"change", detectLarkPlatform);

    on($("connection-login"),"click", () => startLarkAuth("login"));

    on($("connection-authorize"),"click",()=>startLarkAuth("login"));
    on($("connection-capability-check"),"click",()=>{void checkLarkCapabilities();renderLarkAccount();});

    on($("connection-logout"),"click", () => startLarkAuth("logout"));

    on($("connection-login-cancel"),"click", async () => {
      const setup = connectionsUI.platforms.auth?.action === "setup";
      const cancelVersion = connectionsUI.platforms.formVersion + 1;
      const result = await cancelLarkAuth();
      if (disposed || cancelVersion !== connectionsUI.platforms.formVersion) return;
      const detecting = detectLarkPlatform(setup ? {profile:result?.cli_profile?.profile || "",exact:true,preserveSetup:true} : {}), version = connectionsUI.platforms.formVersion;
      await detecting;
      if (disposed || version !== connectionsUI.platforms.formVersion) return;
      if (setup && result?.status === "succeeded") {
        const option = connectionsUI.platforms.discovery?.profiles.find(p => p.name === $("connection-profile").value);
        if (!result.cli_profile || option?.name !== result.cli_profile.profile || option?.user !== result.username) {
          rememberLarkSetup({...result,status:"failed",stage:"application",error_code:"identity_mismatch"});renderLarkAccount();
          connectionsUI.connectionFeedback("流程已结束，核验结果未确认。请重新检测。", "error");return;
        }
        connectionsUI.platforms.profileSetupUncertain = false;$("connection-advanced").open = false;renderLarkAccount();
        connectionsUI.connectionFeedback("取消前授权已完成，请核对账号并保存连接。", "success");return;
      }
      connectionsUI.connectionFeedback(setup ? result ? larkSetupFailure(result) : "取消结果未确认，请重新检测。" : "已请求取消，请重新检测。", setup ? "error" : "status", "取消只停止等待，不撤销已完成的应用配置或账号授权。");
    });
  }

  return {
    dispose, renderForm, resetForm, saveProfile,
    restoreAuthorization,
    readAuthorization,
    mount,
    connectionOrigin,
    renderLarkAccount,
    detectLarkPlatform,
    cancelLarkAuth,
    beginLarkAuth,
    clearLarkConfirmation,
    larkAuthButton,
    clearLarkAuthView,
    resetLarkSetup,
    closeLarkControls,
    larkProfileDraft,
    connectionBrand
  };
}
