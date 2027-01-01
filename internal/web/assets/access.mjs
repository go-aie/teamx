import "./tooltips.mjs";
import {parseCollaborationLink} from "./collaboration-links.mjs";
import { installSessionController, observeAuthentication, beforeAuthenticatedRequest, temporaryAuthentication, authenticationMessage } from "./session.mjs";
import { spaceURL, spaceStorage, mountSpacePicker, enterPersonalSpace, personalSpaceError } from "./space-context.mjs";
import { mountSpaceReset } from "./space-reset.mjs";
import { randomUUID } from "./random-id.mjs";
import { parseRoomLink } from "./room-links.mjs";
import { fillModelParameters, readModelParameters, syncModelProtocol, modelDraftFields, snapshotModelFields, restoreModelFields, setModelKeyVisible, bindModelKeyField, bindModelRouting, modelAddress } from "./model-form.mjs";
const $ = id => document.getElementById(id);
// Restore only header geometry within this history entry. Forms and actions
// stay hidden until the current session has been checked.
function accessLayout(layout) {
  $("access-header").setAttribute("data-layout", layout);
  if (globalThis.history && history.state?.accessLayout !== layout) {
    try { history.replaceState({...history.state, accessLayout:layout}, ""); } catch { /* Optional layout hint. */ }
  }
}
if (globalThis.history?.state?.accessLayout) accessLayout(history.state.accessLayout);

function returnToApp(path = spaceURL("/")) {
  const hash=location.hash || "";
  location.replace(path + (hash.startsWith("#platform-connection=") || hash==="#platform-settings" || parseRoomLink(hash) || parseCollaborationLink(hash) ? hash : ""));
}
let runtimeEpoch = "";
let version = 0, requestID, polling = false, configuredKey = false, active = true;
let setupRead = 0, submitting = false;
let operator, draftKey, draftReady=false, loginEnabled=true;
let lastSetupError, localAccount = false, settingDefaultModel = false;
let modelDefaults, modelRouting, prefill = {}, editingPreset = false, presetFields;
const setupFields = {protocol:"protocol",base_url:"base-url",model_id:"model-id",auto_profile:"auto-profile",api_key:"api-key",input_modalities:"input-modalities",context_window:"context-window",max_tokens:"max-tokens",reasoning_effort:"reasoning-effort","compat.supports_developer_role":"developer-role"};
const advancedFields = new Set(["protocol", "input-modalities", "context-window", "max-tokens", "reasoning-effort", "developer-role"]);
const syncRouting = bindModelRouting($, Option, () => modelRouting, {
  original: () => modelDefaults && prefill,
  onPreset() {
    if (lastSetupError) { clearSetupErrors(); feedback(""); }
    syncPresetOptions(); renderPreset(); saveDraft();
  },
});
let storage; try { storage=spaceStorage(sessionStorage); } catch {}
function saveDraft() {
  if (!draftKey || !draftReady) return;
  try { storage?.setItem(draftKey,JSON.stringify({version,request_id:requestID,fields:snapshotModelFields($)})); } catch {}
}
function restoreDraft(versionKnown = true) {
  let draft; try { draft=JSON.parse(storage?.getItem(draftKey)); } catch { return; }
  if (!draft || !Number.isSafeInteger(draft.version)) return;
  if (versionKnown && draft.version !== version) {
    $("reload-model-draft").hidden=false;
    feedback("模型配置已更新。请保留需要的修改，放弃旧草稿后重新填写。");
  }
  version=draft.version; restoreModelFields($,draft.fields,syncRouting);
  if (typeof draft.request_id === "string") requestID=draft.request_id;
}
async function request(path, data) {
  beforeAuthenticatedRequest(path, data);
  const response = await fetch(spaceURL(path), {method: data ? "POST" : "GET", cache: "no-store", credentials: "same-origin", headers: data ? {"Content-Type":"application/json", "Accept":"application/json"} : {"Accept":"application/json"}, body: data ? JSON.stringify(data) : undefined});
  const result = await response.json();
  observeAuthentication(response.status, result, path);
  if (!response.ok) {const error = new Error(temporaryAuthentication(result.code || result.error) ? authenticationMessage : response.status === 401 ? "访问密码不正确或登录已过期，请重新输入。" : response.status === 429 ? "尝试过于频繁，请稍后重试。" : result.message || "请求未完成，请稍后重试。"); error.status = response.status; error.field = result.field; error.code = result.code; throw error; }
  return result;
}
function feedback(message, kind = "status") {
  $("feedback").setAttribute("data-state", kind);
  $("feedback").setAttribute("role", kind === "error" ? "alert" : "status");
  $("feedback").textContent = message;
}
function clearSetupErrors() {
  lastSetupError = undefined;
  for (const id of Object.values(setupFields)) {
    $(id).removeAttribute("aria-invalid");
    $(`${id}-error`).hidden = true; $(`${id}-error`).textContent = "";
  }
}
function showSetupError(error) {
  showSetupForm();
  $("setup-help").hidden = false;
  const signature = JSON.stringify([error.field, error.message]);
  const reveal = signature !== lastSetupError;
  clearSetupErrors(); lastSetupError = signature;
  feedback(error.message || "模型验证失败，请检查设置后重试。", "error");
  const id = setupFields[error.field];
  if (id) {
    if (id === "base-url" || id === "model-id") editPreset();
    if (advancedFields.has(id)) $("model-advanced").open = true;
    if (id === "api-key" && $("key-input").hidden) { $("replace-key").checked = true; keyState(); }
    $(id).setAttribute("aria-invalid", "true");
    $(`${id}-error`).textContent = error.message; $(`${id}-error`).hidden = false;
  }
  if (reveal) {
    const target = id ? $(id) : $("feedback");
    target.focus({preventScroll:true}); target.scrollIntoView({block:"center"});
  }
}
const setKeyReuse = bindModelKeyField($);
function keyState() {
  const sameAddress = modelAddress($("base-url").value) === modelAddress(prefill.base_url);
  const canReuse = configuredKey && sameAddress && $("protocol").value === (prefill.protocol || "openai-completions");
  $("replace-key-label").hidden = !canReuse;
  const firstLoginSetup = settingDefaultModel && loginEnabled;
  const keyHint = firstLoginSetup ? "密钥保存在运行 TeamX 的设备上，下次登录免填。" : undefined;
  setKeyReuse(!!canReuse && !$("replace-key").checked, modelDefaults, keyHint);
  const needsConnectionInfo = !$("base-url-field").hidden || !$("model-id-field").hidden;
  $("setup-intro").hidden = !!modelRouting?.display_name || (!needsConnectionInfo && firstLoginSetup);
  if ($("setup-intro").hidden) return;
  if (needsConnectionInfo) {
    $("setup-intro").textContent = "请填写模型服务商提供的连接信息。";
  } else {
    $("setup-intro").textContent = $("key-input").hidden ? "确认模型信息，验证后即可开始对话。" : "填写 API Key，验证后即可开始对话。";
  }
}
// A preset's advanced options belong to its gateway, model and protocol.
function syncPresetOptions() {
  if (presetFields) {
    const matches = modelAddress($("base-url").value) === modelAddress(presetFields["base-url"]) &&
      $("model-id").value.trim() === presetFields["model-id"] && $("protocol").value === presetFields.protocol;
    if (matches !== presetFields.active) {
      for (const id of advancedFields) {
        if (id === "protocol" || !presetFields[id]) continue;
        const field = $(id);
        if (field.value === (matches ? "" : presetFields[id])) field.value = matches ? presetFields[id] : "";
      }
      presetFields.active = matches;
    }
  }
  syncModelProtocol($);
}
function renderPreset() {
  const defaults = editingPreset ? null : modelDefaults;
  const address = defaults?.base_url && defaults.base_url === $("base-url").value;
  const model = !modelRouting?.display_name && defaults?.model_id && defaults.model_id === $("model-id").value;
  $("edit-preset").hidden = !address && !model;
  $("edit-preset").setAttribute("aria-label", model && address ? "修改模型和接口地址" : model ? "修改模型" : "修改接口地址");
  $("preset-address-row").hidden = !address;
  $("preset-model-row").hidden = !model;
  $("preset-address").textContent = address ? defaults.base_url : "";
  $("preset-model").textContent = model ? defaults.model_id : "";
  $("base-url-field").hidden = !!address;
  $("model-id-field").hidden = !!model;
  keyState();
}
function editPreset() {
  editingPreset = true;
  renderPreset();
}
$("edit-preset").addEventListener("click", () => {
  const first = $("base-url-field").hidden ? $("base-url") : $("model-id");
  editPreset();
  first.focus();
});
function busy(value) {
  for (const el of $("model-form").elements) el.disabled = value;
  $("model-form").setAttribute("aria-busy", String(value));
  $("reload-model-draft").disabled = value;
  $("save-model").disabled = value || !$("reload-model-draft").hidden;
  $("setup-external").disabled = value;
  $("save-model").textContent = value ? "正在提交…" : "验证并开始使用";
}
function showSetupForm() {
  $("setup-title").hidden = false;
  $("model").setAttribute("aria-labelledby", "setup-title");
  document.title = `TeamX · ${$("setup-title").textContent}`;
  $("setup-editor").hidden = false; $("setup-progress").hidden = true;
  $("check-setup-operation").hidden = true;
  $("setup-help").hidden = true;
}
function showSetupProgress(phase) {
  if (navigator.onLine === false) phase = "unknown";
  const entering = $("setup-progress").hidden;
  busy(true); clearSetupErrors(); feedback("");
  $("external-setup").hidden = true;
  $("setup-title").hidden = true;
  $("model").setAttribute("aria-labelledby", "setup-progress-title");
  $("setup-editor").hidden = true; $("setup-progress").hidden = false;
  $("setup-progress").setAttribute("data-state", phase);
  $("setup-summary-model").textContent = $("model-id").value || "所选模型";
  let address = "服务商默认地址";
  if ($("base-url").value) {
    try { const url = new URL($("base-url").value); address = /^https?:$/.test(url.protocol) ? url.origin + url.pathname : "接口地址待确认"; }
    catch { address = "接口地址待确认"; }
  }
  $("setup-summary-address").textContent = address;
  const [title, hint] = phase === "preparing"
    ? ["正在准备助理…", "模型已保存，即将进入对话。"]
    : phase === "unknown"
      ? ["暂时无法确认结果", "正在自动检查，连接恢复后会继续更新。"]
      : ["正在验证模型…", "验证可能需要约 90 秒，完成后将自动进入对话。"];
  document.title = `TeamX · ${title}`;
  if ($("setup-progress-title").textContent !== title) $("setup-progress-title").textContent = title;
  if ($("setup-progress-hint").textContent !== hint) $("setup-progress-hint").textContent = hint;
  $("check-setup-operation").hidden = phase !== "unknown";
  $("setup-help").hidden = phase !== "unknown";
  if (entering) { $("setup-progress").focus({preventScroll:true}); $("model").scrollIntoView({block:"start"}); }
}
function reconcileSetup(state) {
  if (!state.setup_required) { returnToApp(); return true; }
  const operation = state.operation;
  const pending = operation && ["validating", "saved"].includes(operation.status);
  const wasUnconfirmed = !!requestID;
  // Only an authenticated read can settle an uncertain submission. The setup
  // endpoint holds one operation and rejects another while it is running.
  requestID = pending ? operation.operation_id || requestID : undefined;
  saveDraft();
  if (pending) { showSetupProgress(operation.status === "saved" ? "preparing" : "validating"); return false; }
  modelRouting = state.model_routing;
  syncRouting(); renderPreset();
  $("external-setup").hidden = !state.external_available;
  busy(false); showSetupForm();
  if (operation?.status === "failed") showSetupError(operation);
  else if (operation) { clearSetupErrors(); feedback(operation.message || "正在验证模型，稍后将自动进入对话。"); }
  else if (!lastSetupError) feedback(wasUnconfirmed ? "上次提交未被受理，请重新填写密钥后重试。" : "");
  return !pending;
}
// Only a login started from this tab's personal entry carries intent through
// SSO. A session check, including one resumed from another tab, is read-only.
const loginParams = new URL(location.search, location.origin).searchParams;
const shareLogin = location.pathname === "/access" && loginParams.get("return_to") === "share";
const personalLogin = "teamx.personal-login";
let enteringSpace = false, gatewayAttempt;
function resumedPersonalLogin() {
  try {
    const until = Number(sessionStorage.getItem(personalLogin));
    sessionStorage.removeItem(personalLogin);
    return location.search === "?sso=ok" && until > Date.now();
  } catch { return false; }
}
async function personalSpace(enter) {
  accessLayout("personal");
  if (enteringSpace) return;
  enteringSpace = true;
  $("login").hidden = true; $("logout").hidden = false; $("model").hidden = true;
  $("personal-space").hidden = false; $("enter-space").disabled = true;
  document.title = "TeamX · 我的空间";
  try {
    if (!enter) return;
    const space = await enterPersonalSpace(request, () => feedback("正在准备你的空间…"));
    returnToApp(`/s/${space.id}/`);
  } catch (error) {
    if (error.status === 401) { location.replace("/access"); return; }
    feedback(personalSpaceError(error), "error");
  } finally {
    enteringSpace = false; $("enter-space").disabled = false;
  }
}
$("enter-space").addEventListener("click", () => personalSpace(true));

async function prepareGateway(state) {
  if (gatewayAttempt?.epoch !== state.runtime_epoch) {
    feedback("正在获取你的 AI Gateway Key…");
    gatewayAttempt = {epoch:state.runtime_epoch, result:request("/v1/setup/gateway", {
      caller:{kind:"human", id:operator}, runtime_epoch:state.runtime_epoch
    }).catch(() => null)};
  }
  return gatewayAttempt.result;
}
async function showSession() {
  if (submitting || enteringSpace || document.prerendering) return;
  const generation = ++setupRead;
  try {
    const session=await request("/v1/access/session");
    if (generation !== setupRead) return;
    if (shareLogin) { location.replace("/share#resume"); return; }
    const enter = resumedPersonalLogin();
    if (sessionController?.restore(session)) return;
    if (session.deployment_managed && location.pathname === "/access") {
      await personalSpace(enter);
      return;
    }
    accessLayout("setup");
    operator=session.operator;
    await mountSpacePicker({switchOnlyIn:$("access-header")});
    mountSpaceReset();
    loginEnabled=session.login_enabled !== false;
    const nextKey=JSON.stringify(["teamx.setup-draft",session.installation_id || location.origin,operator]);
    if (draftKey !== nextKey) {
      editingPreset=false; requestID=undefined; draftReady=false;
      modelRouting=undefined; $("model-route").hidden=true; $("auto-profile-field").hidden=true; $("reload-model-draft").hidden=true;
    }
    draftKey=nextKey;
  } catch (error) {
    if (generation !== setupRead) return;
    if (error.status === 503 && temporaryAuthentication(error.code) || !error.status) { feedback(authenticationMessage); return; }
    if (error.status !== 401 && requestID) { showSetupProgress("unknown"); void poll(); return; }
    accessLayout("login");
    document.title = "TeamX · 登录";
    const entering = $("login").hidden || $("login-form").hidden;
    $("space-menu")?.hidePopover();
    $("personal-space").hidden=true; $("login").hidden=false; $("logout").hidden=true; $("model").hidden=true; $("api-key").value="";
    try {
      const method=await request("/v1/access/method");
      if (generation !== setupRead) return;
      const sso=method.method === "external";
      if (method.provider === "local" && !localAccount) {
        localAccount = true;
        $("login-name-label").hidden = false;
        const username = $("login-username");
        username.className = "field-control";
        username.readOnly = false;
        username.value = username.defaultValue = "";
        username.placeholder = "输入账号名";
        username.autocapitalize = "none";
        username.spellcheck = false;
        username.maxLength = 64;
        username.removeAttribute("tabindex");
        username.removeAttribute("aria-hidden");
        $("login-password-label").textContent = "密码";
        $("token").placeholder = "输入或粘贴密码";
        $("token-help").textContent = "使用初始密码或原有令牌时，账号名可留空。";
        showPassword(false);
      }
      $("sso-login-form").hidden=!sso; $("login-form").hidden=sso;
      const providerName = method.display_name || (method.provider === "opencsg" ? "OpenCSG" : "");
      $("sso-login-submit").textContent = providerName ? `使用 ${providerName} 登录` : "使用账号登录";
      if (shareLogin) feedback("登录后将返回分享会话，无需设置模型。");
      if (sso) {
        const result = loginParams.get("sso");
        if (result === "session_capacity_reached") { $("login-feedback").textContent="登录会话容量已满，请退出其他设备的登录后重试，或联系部署管理员。"; $("login-feedback").hidden=false; }
        if (result === "session_storage_unavailable") { $("login-feedback").textContent="暂时无法保存登录，请稍后重试或联系部署管理员。"; $("login-feedback").hidden=false; }
        if (result === "failed") { $("login-feedback").textContent="登录未完成或当前账号未获准使用，请重试或联系部署管理员。"; $("login-feedback").hidden=false; }
        return;
      }
    } catch { /* Retain the existing token flow on older personal servers. */ }
    if (generation !== setupRead) return;
    $("sso-login-form").hidden=true; $("login-form").hidden=false;
    if (entering || !document.activeElement || document.activeElement === document.body) $(localAccount ? "login-username" : "token").focus({preventScroll:true});
    return;
  }
  $("login").hidden = true; $("logout").hidden = !loginEnabled;
  let state;
  try { state = await request("/v1/setup"); }
  catch (error) {
    if (generation !== setupRead) return;
    restoreDraft(false); keyState();
    $("auto-profile-field").hidden = true;
    if (requestID) {
      $("model").hidden = false; document.title = "TeamX · 设置模型"; draftReady = true;
      showSetupProgress("unknown"); void poll(); return;
    }
    throw error;
  }
  if (generation !== setupRead) return;
  if (!state.setup_required) { returnToApp(); return; }
  if (state.migration) {$("model").hidden=true;$("retry-migration").hidden=false;$("retry-migration").disabled=state.migration.running;feedback(`${state.message} 已处理 ${state.migration.completed} / ${state.migration.total}。`);return;}
  if (state.gateway_available && !state.operation && !state.credential_configured && !requestID && !draftReady) {
    const prepared = await prepareGateway(state);
    if (generation !== setupRead) return;
    state = prepared || await request("/v1/setup");
    if (generation !== setupRead) return;
    if (!state.setup_required) { returnToApp(); return; }
  }
  $("model").hidden = false;
  settingDefaultModel = !state.external_available && state.writable && !state.credential_configured;
  $("setup-title").textContent = state.external_available ? "配置内置 Agent" : settingDefaultModel ? "设置默认模型" : "设置模型";
  version = state.version;
  runtimeEpoch = state.runtime_epoch || "";
  modelDefaults = state.model_defaults;
  modelRouting = state.model_routing;
  prefill = state.model || {};
  fillModelParameters($, prefill, syncRouting);
  presetFields = modelDefaults?.base_url && modelDefaults.model_id ? {...snapshotModelFields($), active:true} : undefined;
  configuredKey = state.credential_configured;
  restoreDraft(); draftReady=true; syncPresetOptions(); renderPreset();
  if (state.writable === false) {showSetupForm();busy(true); $("setup-help").hidden = false; $("save-model").textContent = "需要迁移或部署机修复"; feedback(state.message); return;}
  const draftFeedback = $("feedback").textContent;
  if (!reconcileSetup(state)) void poll();
  else if (!state.operation && !$("reload-model-draft").hidden) feedback(draftFeedback);
  else if (state.gateway_available && gatewayAttempt?.epoch === state.runtime_epoch && !state.operation) {
    feedback("无法自动获取你的 AI Gateway Key。请手动填写，或重新登录后再试。", "error");
  }
}
async function poll() {
  if (polling) return;
  polling = true;
  try {
    while (active) {
      await new Promise(resolve => setTimeout(resolve, 700));
      if (!active) break;
      if (document.hidden || navigator.onLine === false) continue;
      const generation = setupRead;
      try {
        const state = await request("/v1/setup");
        if (generation !== setupRead) continue;
        if (reconcileSetup(state)) return;
      } catch (error) {
        if (generation !== setupRead) continue;
        if (error.status === 401) {location.replace(spaceURL("/access")); return;}
        showSetupProgress("unknown");
      }
    }
  } finally { polling = false; }
}
for (const id of ["base-url", "model-id", "protocol"]) {
  for (const event of ["input", "change"]) $(id).addEventListener(event, syncPresetOptions);
}
for (const id of modelDraftFields) { $(id).addEventListener("input",saveDraft); $(id).addEventListener("change",saveDraft); }
for (const id of [...modelDraftFields, "api-key", "replace-key"]) for (const event of ["input", "change"]) $(id).addEventListener(event, () => { if (lastSetupError) {clearSetupErrors(); feedback("");} });
$("reload-model-draft").addEventListener("click",async()=>{
  if (requestID || $("reload-model-draft").disabled) return;
  try {storage?.removeItem(draftKey);} catch {}
  editingPreset=false;requestID=undefined;$("reload-model-draft").hidden=true;$("api-key").value="";
  feedback("已放弃旧草稿，请按当前配置重新填写。");await showSession();
});
$("check-setup-operation").addEventListener("click",async()=>{
  if (submitting || $("check-setup-operation").disabled) return;
  $("check-setup-operation").disabled = true;
  try { await showSession(); } catch { showSetupProgress("unknown"); }
  finally { $("check-setup-operation").disabled = false; }
});
$("replace-key").addEventListener("change", keyState);
$("retry-migration").addEventListener("click", async()=>{ $("retry-migration").disabled=true;try{await request("/v1/models/migration/retry",{caller:{kind:"human",id:operator}});feedback("迁移正在继续，完成后可刷新进入对话。");}catch(error){feedback(error.message);}finally{$("retry-migration").disabled=false;} });
$("base-url").addEventListener("input", keyState);
$("base-url").addEventListener("change", keyState);
$("protocol").addEventListener("change", keyState);
function showPassword(visible) {
  $("token").type = visible ? "text" : "password";
  const button = $("toggle-token");
  button.setAttribute("aria-pressed", String(visible));
  button.setAttribute("aria-label", visible ? "隐藏密码" : "显示密码");
}
$("toggle-token").addEventListener("click", () => showPassword($("token").type === "password"));
$("token").addEventListener("input", () => {
  $("token").removeAttribute("aria-invalid"); $("login-feedback").hidden = true;
});
$("sso-login-form").addEventListener("submit", async event => {
  event.preventDefault(); const button = $("sso-login-submit");
  if (button.disabled) return;
  button.disabled = true; $("login-feedback").hidden = true;
  try {
    const result = await request("/v1/access/sso/login" + (shareLogin ? "?return_to=share" : ""), {});
    if (!shareLogin) try { sessionStorage.setItem(personalLogin, String(Date.now() + 5 * 60 * 1000)); } catch {}
    location.assign(result.login_url);
  } catch (error) {
    $("login-feedback").textContent = error.status ? error.message : "暂时无法连接，请稍后重试。";
    $("login-feedback").hidden = false;
    button.disabled = false;
  }
});
$("login-form").addEventListener("submit", async event => {
  event.preventDefault(); const button = $("login-submit");
  if (button.disabled) return;
  button.disabled = true; button.textContent = "正在登录…";
  $("login-form").setAttribute("aria-busy", "true");
  $("login-feedback").hidden = true; $("token").removeAttribute("aria-invalid");
  try {
    const name = localAccount && $("login-username").value.trim();
    const password = $("token").value;
    $("token").value = ""; showPassword(false);
    const session = await request("/v1/access/login", name ? {name, password} : {token:password.trim()});
    if (shareLogin) { location.replace("/share#resume"); return; }
    // Local accounts can start in another user's old URL. Enter through the
    // authenticated default route, which also handles a still-starting Space.
    if (session.deployment_managed) {
      if (!sessionController?.restore(session)) await personalSpace(true);
      return;
    }
    feedback(""); await showSession();
  } catch (error) {
    if ($("login").hidden) feedback(error.message);
    else {
      $("login-feedback").textContent = error.status ? error.message : "暂时无法连接，请稍后重试。";
      $("login-feedback").hidden = false;
      if (error.status === 401 && localAccount) $("login-feedback").textContent = "账号名或密码不正确。自定义密码登录时请填写账号名。";
      if (error.status === 401) $("token").setAttribute("aria-invalid", "true");
      $("token").focus();
    }
  } finally {
    button.disabled = false; button.textContent = "登录";
    $("login-form").setAttribute("aria-busy", "false");
  }
});
$("setup-external").addEventListener("click", async () => {
  if (submitting || requestID || $("setup-external").disabled) return;
  ++setupRead; submitting = true; busy(true);
  $("api-key").value = "";
  feedback("正在准备设备配对…");
  try {
    await request("/v1/setup/external", {caller:{kind:"human",id:operator}, runtime_epoch:runtimeEpoch, expected_version:version});
    try { storage?.removeItem(draftKey); } catch {}
    draftReady = false;
    void poll();
  } catch (error) {
    busy(false);
    feedback(error.message || "暂时无法确认设置结果，请刷新页面核对。", "error");
  } finally { submitting = false; }
});
$("model-form").addEventListener("submit", async event => {
  event.preventDefault();
  if (requestID || $("save-model").disabled) return;
  if (!syncRouting()) { $("auto-profile").focus(); return; }
  ++setupRead; submitting=true; $("check-setup-operation").disabled=true;
  clearSetupErrors();
  const data = {request_id:requestID ||= randomUUID(), expected_version:version, runtime_epoch:runtimeEpoch, ...readModelParameters($)};
  saveDraft();
  if (!$("key-input").hidden) data.api_key = $("api-key").value;
  $("api-key").value = ""; setModelKeyVisible($, false); busy(true);
  feedback(""); $("check-setup-operation").hidden = true;
  try {
    const operation = await request("/v1/setup/model", data);
    if (!reconcileSetup({setup_required:true, operation})) void poll();
  } catch (error) {
    // Authored 400 diagnostics reject the input before an operation is admitted.
    // Show them immediately even if a later status read would be offline.
    if (error.status === 400 && error.code === "request") {
      requestID = undefined; saveDraft(); busy(false); $("check-setup-operation").hidden = true;
      showSetupError(error); return;
    }
    // A lost HTTP response may still have admitted the operation. Reconcile
    // before accepting a fresh submission, without retaining the key.
    try { const state = await request("/v1/setup"); if (reconcileSetup(state)) {if (state.setup_required) showSetupError(error); return;} }
    catch { showSetupProgress("unknown"); }
    void poll();
  } finally { data.api_key = ""; submitting=false; $("check-setup-operation").disabled=false; }
});
$("logout").addEventListener("click", async () => {$("api-key").value = ""; try {await request("/v1/access/logout", {}); location.replace(spaceURL("/access"));} catch(error) {feedback(error.message);} });
addEventListener("pagehide", () => {saveDraft();active = false; $("api-key").value = ""; setModelKeyVisible($, false); $("token").value = ""; showPassword(false);});
function resume() { if (!document.hidden && navigator.onLine !== false) {active=true;void showSession().catch(error=>feedback(error.message));} }
document.addEventListener("prerenderingchange",resume);
addEventListener("pageshow",resume); addEventListener("online",resume);
addEventListener("offline",()=>{ if (requestID) showSetupProgress("unknown"); });
document.addEventListener("visibilitychange",() => { if(document.hidden) saveDraft(); else resume(); });
showSession().catch(error => feedback(error.message));

let recoveryStorage; try { recoveryStorage = globalThis.sessionStorage; } catch {}
const sessionController = installSessionController({ read: () => request("/v1/access/session"), renew: () => request("/v1/access/session/renew", {}),
  readOnStart:false, document, location, storage:recoveryStorage, beforeLogin:saveDraft,
  changed: unavailable => { if (unavailable) feedback(authenticationMessage); else void showSession(); } });
addEventListener("pagehide", () => sessionController.stop(), {once:true});
addEventListener("pageshow", () => sessionController.start());
