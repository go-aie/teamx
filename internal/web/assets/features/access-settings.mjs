import { spaceURL } from "../space-context.mjs";
import { assessPassword } from "../password-policy.mjs";

// Personal access settings and local accounts share the password editor and confirmation.
export function createAccessSettings({env, runtime}) {
  const {window, document, request, setTimeout, clearTimeout} = env;
  const {$, state} = runtime;
  let current, account, generation = 0;
  let saving = false, generating = false, editingToken = false, pending = null;
  let localLoginEnabled = false;
  let copyTimer = null;
  const feedback = (message, error = false) => {
    $("access-settings-feedback").textContent = message;
    $("access-settings-feedback").dataset.state = error ? "error" : "";
  };
  const busy = () => saving || generating || !!pending;

  function showToken(show) {
    $("access-new-token").type = show ? "text" : "password";
    const label = show ? "隐藏密码" : "显示密码";
    $("access-token-toggle").setAttribute("aria-pressed", String(show));
    $("access-token-toggle").setAttribute("aria-label", label);
    $("access-token-toggle").title = label;
  }

  function resetCopied() {
    if (copyTimer !== null) clearTimeout(copyTimer);
    copyTimer = null;
    $("access-token-copy").dataset.copied = "false";
    $("access-token-copy").setAttribute("aria-label", "复制密码");
    $("access-token-copy").title = "复制密码";
  }

  const modes = ["local", "lan", "proxy"];
  const modeFrom = data => data?.access_mode || (data?.remote_enabled ? "proxy" : "local");
  const selectedMode = () => modes.find(mode => $("access-mode-" + mode).checked) || "local";
  function selectMode(mode) {
    for (const candidate of modes) $("access-mode-" + candidate).checked = candidate === mode;
  }

  function changed() {
    if (account) return editingToken && !!$("access-new-token").value;
    return !!current && ($("access-login-enabled").checked !== current.login_enabled ||
      selectedMode() !== modeFrom(current) ||
      (selectedMode() === "proxy" && $("access-public-url").value.trim() !== current.public_base_url) ||
      (selectedMode() === "lan" && $("access-port").value !== (current.port || "8088")) ||
      ($("access-login-enabled").checked && !!$("access-new-token").value));
  }

  function candidateAssessment() {
    return assessPassword($("access-new-token").value, current?.password_policy);
  }

  function renderPasswordHint() {
    const token = $("access-new-token"), visible = !$("access-token-fields").hidden;
    const assessment = visible && token.value ? candidateAssessment() : null;
    const hint = $("access-token-hint");
    if (account && !current.password_policy && !assessment?.issue) {
      hint.textContent = "12–256 个字符。保存时将检查密码强度。";
      hint.dataset.strength = "";
    } else {
      hint.textContent = assessment ? assessment.message : "至少 12 个字符，修改后需重新登录。";
      hint.dataset.strength = assessment?.level || "";
    }
    token.setAttribute("aria-invalid", String(!!assessment?.issue));
    token.setCustomValidity?.(assessment?.issue ? assessment.message : "");
    return assessment;
  }

  function renderConnection() {
    const mode = selectedMode();
    $("access-login-enabled").disabled = busy() || current?.login_required || mode !== "local" || current?.remote_active;
    for (const candidate of modes) $("access-mode-" + candidate).disabled = busy();
    $("access-login-hint").textContent = current?.login_required ? "后台服务需要登录验证。" : mode !== "local" ? "此访问方式需要登录验证。" : current?.remote_active ? "切换为仅本机并重启后，才能关闭登录验证。" : "打开 TeamX 时需要输入访问密码。";
    $("access-connection-fields").hidden = mode === "local";
    $("access-lan-fields").hidden = mode !== "lan";
    $("access-proxy-fields").hidden = mode !== "proxy";
    $("access-port").disabled = busy() || mode !== "lan";
    $("access-port").required = mode === "lan";
    const port = $("access-port").value;
    const validPort = /^\d+$/.test(port) && Number(port) >= 1 && Number(port) <= 65535;
    const addresses = validPort ? (current?.lan_hosts || []).filter(host => !host.includes(":")).map(host => `http://${host}:${Number(port)}`) : [];
    $("access-lan-addresses").value = addresses.join("\n");
    $("access-lan-addresses").rows = Math.max(1, Math.min(4, addresses.length));
    $("access-lan-copy").disabled = busy() || !addresses.length;
    const lanReady = current?.active_mode === "lan" && !current?.restart_required && modeFrom(current) === "lan" && port === current?.port;
    $("access-lan-address-label").textContent = lanReady ? "访问地址" : "访问地址（待生效）";
    $("access-lan-status").textContent = !validPort ? "请输入有效端口。" : !addresses.length ? "未检测到局域网 IP，请连接局域网后重启 TeamX。" : lanReady ? "同一局域网内的设备可使用此地址登录。" : "保存并重启 TeamX 后可访问。";
    $("access-public-url").disabled = busy() || mode !== "proxy";
    $("access-public-url").required = mode === "proxy";
  }

  function render() {
    if (!account) renderConnection();
    const enabled = !!account || $("access-login-enabled").checked;
    $("access-settings-form").hidden = !current?.writable;
    $("access-settings-footer").hidden = !!account && !editingToken && $("access-settings-login").hidden;
    $("access-settings-save").hidden = !!account && !editingToken;
    $("access-token-summary").hidden = !enabled || !current?.login_enabled || editingToken;
    $("access-token-fields").hidden = !enabled || (!!current?.login_enabled && !editingToken);
    $("access-token-edit-cancel").hidden = !current?.login_enabled;
    $("access-draft-hint").hidden = !changed();
    for (const id of ["access-token-change", "access-token-edit-cancel", "access-token-generate", "access-token-toggle", "access-token-copy"]) $(id).disabled = busy();
    $("access-new-token").disabled = busy() || $("access-token-fields").hidden;
    $("access-new-token").required = !$("access-token-fields").hidden;
    const assessment = renderPasswordHint();
    $("access-settings-save").disabled = busy() || !current?.writable || !changed() || !!assessment?.issue;
    $("access-settings-save").textContent = saving ? "保存中…" : "保存更改";
    for (const id of ["access-current-token", "access-confirm-submit", "access-confirm-cancel", "access-confirm-close"]) $(id).disabled = saving;
  }

  function closeConfirmation(restoreFocus = true) {
    const action = pending;
    pending = null;
    $("access-current-token").value = "";
    $("access-confirm-feedback").textContent = "";
    $("access-confirm-dialog").close();
    if (restoreFocus) {
      render();
      action?.opener?.focus();
    }
    runtime.navigationChanged?.();
  }

  function clear() {
    feedback("");
    generation++;
    closeConfirmation(false);
    editingToken = false;
    $("access-new-token").value = "";
    showToken(false); resetCopied();
  }

  function showRestart(data) {
    const command = data.restart_command || "";
    $("access-restart").hidden = !data.restart_required;
    $("access-restart-hint").textContent = command
      ? "访问设置将在重启 TeamX 后生效。请在运行 TeamX 的主机上执行以下命令。"
      : "请手动重启 TeamX，使已保存的访问设置生效。";
    $("access-restart-actions").hidden = !command;
    $("access-restart-command").textContent = command;
    $("access-restart-result").textContent = "";
  }

  function showAccessSettings(data) {
    current = data;
    localLoginEnabled = !!data.login_enabled;
    $("access-login-enabled").checked = localLoginEnabled;
    selectMode(modeFrom(data));
    $("access-port").value = data.port || "8088";
    $("access-public-url").value = data.public_base_url || "";
    showRestart(data);
  }

  async function load() {
    clear(); const version = generation;
    account = state.localAccount;
    const local = !!account;
    const action = local ? "/v1/access/password" : "/v1/access/settings";
    for (const id of ["access-settings-form", "access-confirm-form"]) $(id).action = action;
    for (const id of ["access-username", "access-confirm-username"]) $(id).value = account || "TeamX";
    $("access-settings-title").textContent = local ? "账号与安全" : "访问与安全";
    $("access-login-account").hidden = !local;
    $("login-account-name").textContent = account || "";
    $("access-password-label").hidden = !local;
    $("access-password-status").textContent = local ? "已设置" : "已设置访问密码";
    $("access-password-impact").hidden = !local;
    $("access-modes").hidden = local;
    $("access-login-control").hidden = local;
    $("access-login-hint").hidden = local;
    $("access-connection-fields").hidden = true;
    $("access-settings-login").hidden = true;
    $("access-restart").hidden = true;
    if (local) {
      current = {login_enabled:true, writable:true};
      render();
      return;
    }
    try {
      const data = await request("/v1/access/settings");
      if (version !== generation) return;
      showAccessSettings(data);
      render();
    } catch { if(version === generation) feedback("读取失败，请重新打开设置。"); }
  }

  async function generateToken() {
    if (busy()) return;
    const version = generation;
    resetCopied();
    generating = true; render();
    try {
      const result = account
        ? await request("/v1/access/password/generate", {})
        : await request("/v1/access/settings/generate", {caller:{kind:"human",id:state.operator}});
      if (version !== generation) return;
      if (account) current.password_policy = result.password_policy;
      $("access-new-token").value = result.token;
      feedback("已生成新密码，请复制后保存。");
    } catch {
      if (version === generation) feedback("未能生成密码，请重试或手动填写。", true);
    } finally {
      generating = false; render();
    }
  }

  function confirmSave(body) {
    const closing = body.login_enabled === false, replacing = !!account || !!body.token;
    $("access-confirm-title").textContent = closing ? "关闭登录验证" : replacing ? "修改密码" : "保存访问设置";
    const impact = account ? "修改后，你正在运行的空间将重启，所有设备都需要重新登录。"
      : closing ? "关闭后，本机打开 TeamX 将无需登录。"
      : replacing ? "修改后，所有浏览器需重新登录。" : "";
    $("access-confirm-message").textContent = impact ? impact + "请输入当前密码确认。" : "请输入当前密码，确认本次访问设置更改。";
    $("access-confirm-submit").textContent = closing ? "确认关闭" : replacing ? "确认修改" : "确认保存";
    $("access-confirm-feedback").textContent = "";
    pending = {body, opener:document?.activeElement};
    render(); $("access-confirm-dialog").showModal(); $("access-current-token").focus();
    runtime.navigationChanged?.();
  }

  function passwordError(error) {
    if (error.code === "incorrect_password") {
      $("access-confirm-feedback").textContent = "当前密码不正确，请重新输入。";
    } else if (error.status === 429) {
      $("access-confirm-feedback").textContent = "尝试过于频繁，请一分钟后再试。";
    } else if (error.code === "password_unchanged" || error.status === 400) {
      closeConfirmation(false);
      feedback(error.code === "password_unchanged" ? "新密码不能与当前密码相同。" : error.message, true);
    } else {
      // After a lost response the password may already have changed. Do not retry the draft.
      clear();
      $("access-settings-login").hidden = false;
      feedback(error.code === "credential_changed_settlement_pending"
        ? "密码已修改，旧任务尚未结束。请联系管理员核对服务状态，再用新密码登录。"
        : "无法确认修改结果，请重新登录核对。", true);
    }
  }

  async function save(body, proof) {
    const version = generation;
    saving = true; render();
    try {
      if (account) {
        await request("/v1/access/password", {...body, current_password:proof});
        if (version !== generation) return;
        clear();
        window.location.replace("/access");
        return;
      }
      const data = await request("/v1/access/settings", proof ? {...body, current_token:proof} : body);
      if(version !== generation) return;
      clear();
      showAccessSettings(data);
      feedback(data.login_enabled ? "已保存，请重新登录。" : "已保存，本机访问免登录。");
      $("access-settings-login").hidden = !data.login_enabled;
      $("access-logout").hidden = !data.login_enabled;
      $("user-menu-divider").hidden = !data.login_enabled;
    } catch(error) {
      if(version !== generation) return;
      if (account) return passwordError(error);
      const message = error.code === "current_token_required" ? "当前密码不正确，请重新输入。" : error.code === "conflict" ? "设置已更改，请关闭后重新打开核对。" : error.message;
      if (pending) $("access-confirm-feedback").textContent = message;
      else feedback(message);
    } finally {
      $("access-current-token").value = "";
      saving = false; render();
      if (pending) $("access-current-token").focus();
      else if (account && editingToken) $("access-new-token").focus();
    }
  }

  function mount() {
    $("access-login-enabled").addEventListener("change", () => {
      if (selectedMode() === "local") localLoginEnabled = $("access-login-enabled").checked;
      feedback(""); render();
      if ($("access-login-enabled").checked && !current?.login_enabled && !$("access-new-token").value) void generateToken();
    });
    for (const mode of modes) $("access-mode-" + mode).addEventListener("change", () => {
      selectMode(mode);
      $("access-login-enabled").checked = mode !== "local" || localLoginEnabled || !!current?.login_required || !!current?.remote_active;
      feedback(""); render();
      if ($("access-login-enabled").checked && !current?.login_enabled && !$("access-new-token").value) void generateToken();
    });
    for (const id of ["access-new-token", "access-public-url", "access-port"]) {
      const update = () => {if (id === "access-new-token") resetCopied(); feedback(""); render();};
      for (const event of ["input", "change"]) $(id).addEventListener(event, update);
    }
    $("access-token-change").addEventListener("click", () => {editingToken = true; void generateToken();});
    $("access-token-edit-cancel").addEventListener("click", () => {
      clear();
      render();
      $("access-token-change").focus();
    });
    $("access-token-generate").addEventListener("click", generateToken);
    $("access-token-toggle").addEventListener("click", () => showToken($("access-new-token").type !== "text"));
    $("access-token-copy").addEventListener("click", async () => {
      const token = $("access-new-token").value, version = generation;
      resetCopied();
      try {
        if (!token) { feedback("请先生成或填写新密码。"); return; }
        await window.navigator.clipboard.writeText(token);
        if (version !== generation || token !== $("access-new-token").value) return;
        $("access-token-copy").dataset.copied = "true";
        $("access-token-copy").setAttribute("aria-label", "密码已复制");
        $("access-token-copy").title = "已复制";
        copyTimer = setTimeout(resetCopied, 1500);
        feedback("密码已复制。");
      } catch {
        if (version !== generation || token !== $("access-new-token").value) return;
        showToken(true); $("access-new-token").focus(); $("access-new-token").select?.(); feedback("请手动复制选中的密码。");
      }
    });
    $("access-restart-copy").addEventListener("click", async () => {
      const command = current?.restart_command, version = generation;
      if (!command) return;
      const result = $("access-restart-result");
      result.textContent = "";
      try {
        await window.navigator.clipboard.writeText(command);
        if (version === generation) result.textContent = "命令已复制。";
      } catch {
        if (version === generation) result.textContent = "请手动复制命令。";
      }
    });
    $("access-lan-copy").addEventListener("click", async () => {
      const addresses = $("access-lan-addresses").value;
      if (!addresses) return;
      try { await window.navigator.clipboard.writeText(addresses); feedback("访问地址已复制。"); }
      catch { $("access-lan-addresses").focus(); $("access-lan-addresses").select(); feedback("请手动复制选中的访问地址。"); }
    });
    $("access-settings-form").addEventListener("submit", async event => {
      event.preventDefault(); if(busy() || !current || !changed()) return;
      if ((account || $("access-login-enabled").checked) && $("access-new-token").value && candidateAssessment().issue) {
        renderPasswordHint(); $("access-new-token").focus(); return;
      }
      if (account) {
        confirmSave({user_id:state.operator, new_password:$("access-new-token").value});
        return;
      }
      const body = {caller:{kind:"human",id:state.operator}, expected_version:current.version, login_enabled:$("access-login-enabled").checked,
        access_mode:selectedMode(), remote_enabled:selectedMode() !== "local", port:selectedMode() === "lan" ? $("access-port").value : "", public_base_url:selectedMode() === "proxy" ? $("access-public-url").value.trim() : "", token:$("access-login-enabled").checked ? $("access-new-token").value : ""};
      if (current.login_enabled) confirmSave(body);
      else await save(body);
    });
    $("access-confirm-form").addEventListener("submit", async event => {
      event.preventDefault(); if(saving || !pending) return;
      const token = $("access-current-token").value;
      if (!token) { $("access-confirm-feedback").textContent = "请输入当前密码。"; $("access-current-token").focus(); return; }
      $("access-current-token").value = "";
      await save(pending.body, token);
    });
    const cancel = () => {if (!saving) closeConfirmation();};
    $("access-confirm-cancel").addEventListener("click", cancel);
    $("access-confirm-close").addEventListener("click", cancel);
    $("access-confirm-dialog").addEventListener("cancel", event => {event.preventDefault(); cancel();});
    $("access-confirm-dialog").addEventListener("close", () => {if (!$("access-confirm-dialog").open && pending && !saving) cancel();});
    $("access-settings-login").addEventListener("click", () => {clear();window.location.assign(account ? "/access" : spaceURL("/access"));});
    window.addEventListener("pagehide", clear);
  }
  return {mount, load, clear, get saving(){return busy();}};
}
