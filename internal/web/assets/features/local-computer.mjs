const reasons = {
  browser_install:"请安装 Chrome 扩展并在私聊中选择仅浏览器。",
  browser_waiting:"等待网页任务。需要授权时，请在 Chrome 的「TeamX」扩展中确认。",
  browser_confirming:"等待浏览器授权",
  browser_closed:"上次浏览器授权未完成，请求已结束。",
  browser_paused:"你已接手。请在 Chrome 扩展中归还，归还后需重新读取页面。",
  browser_running:"工作页正在操作，可在扩展中接手或停止。",
  disabled:"访问已关闭。启用后请在私聊成员档案中选择这台 Mac。",
  invalid:"授权记录异常，已暂停访问。请检查这台 Mac 的 TeamX 配置。",
  locked:"请在目标 Mac 登录并解锁桌面，确认 TeamX 控件可用后重新发起。",
  busy:"桌面正被占用。请稍后重新发起，本次不会排队。",
  confirming:"等待在 Mac 上确认。拒绝或超时后本回合不再申请。",
  confirm_or_running:"正在操作。请勿同时使用键鼠。",
  declined:"上次请求已拒绝或超时。需要时请重新发起。",
  turn_closed:"本回合已停止，请核对操作结果。",
  accessibility:"请为 DSH Computer Use.app 开启辅助功能后重新发起。",
  screen_recording:"请为 DSH Computer Use.app 开启屏幕录制后重新发起。",
  device_unavailable:"请核对 Mac 安装包、应用签名和系统权限后重新发起。",
  stopped:"已停止接收新请求。请核对旧程序已退出、键鼠已释放及实际结果，再恢复。",
  recovery_required:"上次结果未知。请检查旧程序和键鼠状态，核对实际结果后在设置中恢复。请勿重复操作。"
};
export function macStatus(local) {
  if (!local) return "这台 Mac 暂不可用，可关闭或切换电脑。";
  const reason = local.outcome_unknown ? "recovery_required" : local.reason;
  return local.name + " · " + (reasons[reason] || (local.available ? "可申请使用，桌面操作每回合需在 Mac 上确认。" : "暂不可用"));
}

export function changeMac(request, operator, data, action, signal) {
  return request("/v1/computer/local", {
    caller:{kind:"human", id:operator}, service_epoch:data.service_epoch,
    installation_id:data.installation_id, expected_version:data.local.version, action,
    ...(data.room_id ? {room_id:data.room_id,room_instance:data.room_instance} : {})
  }, undefined, action.startsWith("request_") ? 135000 : action === "recover" ? 75000 : 45000, signal);
}

export const macChecks = [["accessibility", "辅助功能"], ["screen_recording", "屏幕录制"]];

// Only the explicit confirmation starts native prompts. A successful check
// alone never changes the installation grant or a member's selected target.
export function authorizeMac({request, runtime, data, active, done, repair = false}) {
  const {$, state} = runtime;
  const dialog = $("mac-authorization");
  if (dialog.open || !active()) return;
  const confirm = $("mac-auth-confirm"), cancel = $("mac-auth-cancel");
  const status = $("mac-auth-status"), help = $("mac-auth-help"), reveal = $("mac-auth-reveal");
  const controller = new AbortController();
  const valid = () => dialog.open && !controller.signal.aborted && active();
  const send = action => changeMac(request, state.operator, data, action, controller.signal);
  const checks = macChecks;
  let permissions;
  function show(result) {
    permissions = result;
    for (const [key] of checks) {
      const item = $("mac-"+key.replace("_","-"));
      item.dataset.granted = String(!!result?.[key]);
      item.textContent = !result ? "待检查" : result[key] ? "✓ 已授权" : "待授权";
    }
  }
  function close(event) {
    if (controller.signal.aborted || event?.type === "close" && dialog.open) return;
    controller.abort();
    confirm.removeEventListener("click", proceed);
    cancel.removeEventListener("click", close);
    reveal.removeEventListener("click", locate);
    dialog.removeEventListener("cancel", escape);
    dialog.removeEventListener("close", close);
    if (dialog.open) dialog.close();
  }
  function escape(event) {
    event.preventDefault();
    if (!cancel.disabled) close();
  }
  async function locate() {
    try { await send("reveal"); }
    catch { if (valid()) status.textContent = "无法显示应用，请检查目标 Mac 的 TeamX 安装。"; }
  }
  async function proceed() {
    if (!valid()) return close();
    confirm.disabled = true;
    help.hidden = true;
    try {
      if (!permissions) {
        status.textContent = "正在检查这台 Mac 的系统权限…";
        const result = await send("permissions");
        if (!valid()) return close();
        if (!checks.every(([key]) => typeof result[key] === "boolean")) throw new Error();
        show(result);
        const ready = checks.every(([key]) => result[key]);
        if (repair) {
          status.textContent = ready ? "系统权限已就绪。" : "请在目标 Mac 上按提示补充缺少的权限。";
          confirm.textContent = ready ? "完成" : "重新授权";
        } else {
          status.textContent = ready ? "权限已就绪，启用后可在私聊中使用。" : "点击下方按钮，在目标 Mac 上按提示授权。完成后将自动启用访问。";
          confirm.textContent = ready ? "启用本机访问" : "授权并启用";
        }
        confirm.disabled = false;
        return;
      }
      for (const [key, label] of checks) {
        if (permissions[key]) continue;
        status.textContent = "请在目标 Mac 上开启「"+label+"」，完成后会自动继续。";
        confirm.textContent = "等待授权…";
        const result = await send("request_"+key);
        if (!valid()) return close();
        show(result);
        if (!result[key]) throw new Error();
      }
      if (!checks.every(([key]) => permissions[key])) throw new Error();
      if (repair) {
        close();
        done(data.local);
        return;
      }
      help.hidden = true;
      cancel.disabled = true;
      confirm.textContent = "正在启用…";
      status.textContent = "正在核对两项权限并启用访问…";
      const local = await send("enable");
      if (!local.enabled) throw new Error();
      const apply = valid();
      close();
      if (apply) done(local);
    } catch (error) {
      if (!valid()) return close();
      if (error.code === "conflict" || cancel.disabled) {
        close();
        done(null);
        return;
      }
      show(null);
      status.textContent = "未确认系统权限。请检查目标 Mac 是否已解锁，核对授权后重新检查。";
      help.hidden = false;
      confirm.textContent = "重新检查";
      confirm.disabled = false;
    }
  }
  $("mac-auth-title").textContent = repair ? "重新授权桌面访问" : "启用我的电脑";
  $("mac-auth-device").textContent = data.local.name + " · 仅限本人在场时使用";
  show(null);
  help.open = false;
  cancel.disabled = false;
  confirm.textContent = "检查中…";
  confirm.addEventListener("click", proceed);
  cancel.addEventListener("click", close);
  reveal.addEventListener("click", locate);
  dialog.addEventListener("cancel", escape);
  dialog.addEventListener("close", close);
  dialog.showModal();
  void proceed();
}

export function renderBrowserSetup(local, button, status) {
  const {browser_installed:installed, browser_store:store, browser_connected:connected, browser_update:update} = local;
  button.hidden = !!connected && !update;
  button.textContent = update ? "更新 Chrome 扩展" : !installed ? "安装 Chrome 扩展" :
    store ? "重新注册扩展" : "打开扩展页";
  status.dataset.connected = String(!!connected && !update);
  const message = connected && !update ? (status.id === "member-browser-state" ? "Chrome 已连接" : "") :
    store ? (installed ? "等待连接。请在目标 Mac 的 Chrome 中启用「TeamX」。没有提示时，请退出并重新打开 Chrome。" : "") :
    update ? "更新后，在扩展页重新加载「TeamX」。" :
    !installed ? "点击后会在目标 Mac 上打开 Chrome 扩展页，并在访达中选中扩展文件夹。" :
    "开启「开发者模式」，把访达选中的 extension 文件夹拖入扩展页。";
  status.hidden = !message;
  if (status.dataset.message === message) return;
  status.dataset.message = message;
  status.textContent = message;
  if (installed && !connected && !update && !store) {
    const help = status.ownerDocument.createElement("details");
    const summary = status.ownerDocument.createElement("summary");
    summary.textContent = "仍未连接？";
    help.append(summary, "若扩展页未打开，请在 Chrome 中访问 chrome://extensions。已安装时，启用或重新加载「TeamX」。拖入无效时，点「加载未打包的扩展程序」，选择访达中选中的文件夹。");
    status.append(help);
  }
}

// The Room owns the source and retry receipt. A successful send only asks
// the Agent to retry. The live browser_confirming signal owns Chrome consent.
export function browserAuthorizationCard(document, message, readState, retry) {
  const element = document.createElement("section");
  element.id = "message-" + message.seq;
  element.className = "browser-authorization-card";
  const copy = document.createElement("div");
  const title = document.createElement("strong");
  title.textContent = "浏览器授权未完成";
  const detail = document.createElement("p");
  detail.textContent = "本次请求已结束，网页未打开。";
  copy.append(title, detail);
  const button = document.createElement("button");
  button.type = "button";
  button.className = "secondary-button button-compact";
  button.textContent = "重新申请授权";
  button.hidden = true;
  const feedback = document.createElement("span");
  feedback.setAttribute("role", "status");
  element.append(copy, button, feedback);
  let pending = false, sent = false, expired = false, error = "";

  function refresh() {
    const {latest, member, available, submitted} = readState();
    sent ||= submitted;
    button.hidden = !latest || !member || sent || expired;
    button.disabled = button.hidden || pending || !available || !!member?.execution?.active ||
      !!member?.browser_confirming || member?.status === "running";
    button.textContent = pending ? "正在申请…" : "重新申请授权";
    feedback.textContent = sent ? "已请求重试" : latest ? error : "";
    feedback.hidden = !feedback.textContent;
  }

  button.addEventListener("click", async () => {
    refresh();
    if (pending || button.hidden || button.disabled) return;
    pending = true;
    error = "";
    refresh();
    try {
      await retry();
      sent = true;
    } catch (e) {
      expired = ["conflict", "identity", "request"].includes(e.code);
      error = expired ? "此请求已失效，请查看最新消息。" : "未确认是否送达，可再次点击重试。";
    } finally {
      pending = false;
      refresh();
    }
  });
  return {element, refresh};
}
