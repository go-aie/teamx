import {captureReturnView} from "../view-return.mjs";
import {createCopyIcon, createNavigationIcon} from "../icons.mjs";

export function deviceName(d) {
  return d.Name || d.Host || d.ID.slice(0,12);
}

export function createWorkerSettings({env, runtime, formatDate}) {
  const {request, document, window, setTimeout, clearTimeout} = env;
  const {$, state} = runtime;
  let selected, listReturn;
  let generation = 0, timer, pending;
  let feedbackTimer;
  function feedback(text, temporary = false) {
    clearTimeout(feedbackTimer);
    $("worker-feedback").textContent = text;
    if (temporary) feedbackTimer = setTimeout(()=>feedback(""),3000);
  }
  function systemLabel(device) {
    const os = device.OS==="darwin" ? "macOS" : device.OS==="linux" ? "Linux" : device.OS;
    return os ? os+(device.Arch ? " ("+device.Arch+")" : "") : "未知系统";
  }
  let countdown, deadline;

  const code = $("worker-code"), copy = $("worker-copy-command");
  const slots = Array.from({length:8},()=>node("span",""));
  $("worker-code-slots").append(...slots);
  function drawCode() {
    const start = code.selectionStart, end = code.selectionEnd;
    slots.forEach((slot,i)=>{
      slot.textContent = code.value[i] || "";
      const active = i===Math.min(start,slots.length-1);
      slot.className = start===end ? (active ? "current" : "") : (i>=start && i<end ? "selected" : "");
    });
  }
  function clearCode() {
    code.value = "";
    drawCode();
  }
  function normalizeCode(value) {
    return value.replace(/[\s-]/g,"").toUpperCase();
  }
  code.addEventListener("beforeinput",event=>{
    if (event.inputType==="insertText" && !event.isComposing &&
        code.value.length===slots.length && code.selectionStart===code.selectionEnd) event.preventDefault();
  });
  function updateCode(event) {
    if (event.isComposing) return;
    const value = normalizeCode(code.value);
    if (value.length>slots.length) {
      clearCode();
      feedback("配对码只有 8 位，请重新输入。");
      return;
    }
    if (value!==code.value) {
      const cursor = normalizeCode(code.value.slice(0,code.selectionStart)).length;
      code.value = value;
      code.setSelectionRange(cursor,cursor);
    }
    feedback("");
    drawCode();
  }
  code.addEventListener("input",updateCode);
  code.addEventListener("compositionend",updateCode);
  for (const event of ["focus","selectionchange","keyup","click"]) code.addEventListener(event,drawCode);

  function bindCopy(copy, command, available, label = "复制命令") {
    copy.append(createCopyIcon(document));
    let resetTimer, revision = 0;
    function resetCommand() {
      revision++;
      clearTimeout(resetTimer);
      copy.dataset.copied = "false";
      copy.title = label;
      copy.setAttribute("aria-label",copy.title);
    }
    copy.addEventListener("click",async()=>{
      if (!available()) return;
      const version = revision, text = command.textContent;
      try {
        if (window.navigator.clipboard?.writeText) {
          await window.navigator.clipboard.writeText(text);
        } else {
          // LAN HTTP pages may lack the secure-context Clipboard API.
          const selection = window.getSelection();
          selection.selectAllChildren(command);
          if (!document.execCommand("copy")) throw new Error("Copy unavailable");
          selection.removeAllRanges();
        }
        if (version !== revision || !available()) return;
        clearTimeout(resetTimer);
        copy.dataset.copied = "true";
        copy.title = "已复制";
        copy.setAttribute("aria-label","命令已复制");
        resetTimer = setTimeout(resetCommand,1500);
      } catch {
        if (version === revision && available()) feedback("复制失败，请手动复制命令。");
      }
    });
    resetCommand();
    return resetCommand;
  }
  const resetCommand = bindCopy(copy, $("worker-command"), () =>
    pending?.ID && !pending.Device && env.performance.now() < deadline);

  const installCommand = $("worker-install-command");
  const resetInstall = bindCopy($("worker-copy-install"), installCommand, () => !!installCommand.textContent, "复制在线安装命令");
  bindCopy($("worker-copy-offline"), $("worker-offline-command"), () => $("worker-offline").open, "复制离线安装命令");
  function showInstaller(version) {
    const release = /^v\d+\.\d+\.\d+$/.test(version);
    const base = "https://github.com/go-aie/teamx/releases/" + (release ? `download/${version}` : "latest/download");
    const script = base + "/install-worker.sh";
    const command = `curl -fsSL ${script} | bash`;
    if (installCommand.textContent === command) return;
    resetInstall();
    installCommand.textContent = command;
    $("worker-install-local").hidden = release;
    $("worker-installer").href = script;
    for (const target of ["darwin-arm64","darwin-amd64","linux-arm64","linux-amd64"]) {
      $("worker-"+target).href = `${base}/teamx-worker-${target}.tar.gz`;
    }
  }

  const address = $("worker-address"), options = $("worker-address-options");
  let active = -1;
  function closeAddresses() {
    options.hidden = true;
    address.setAttribute("aria-expanded","false");
    address.removeAttribute("aria-activedescendant");
    active = -1;
  }
  function highlightAddress(index) {
    options.hidden = false;
    address.setAttribute("aria-expanded","true");
    active = index;
    const option = options.children[index];
    for (const item of options.children) item.dataset.active = String(item === option);
    address.setAttribute("aria-activedescendant",option.id);
    option.scrollIntoView({block:"nearest"});
  }
  function chooseAddress(value) {
    closeAddresses();
    $("worker-address-value").textContent = value;
    for (const item of options.children) item.setAttribute("aria-selected",String(item.value === value));
    $("worker-command").textContent = "teamx-worker connect " + value + " --pair " + pending.ID;
    resetCommand();
  }
  const selectedIndex = () => Array.from(options.children).findIndex(item=>item.value === $("worker-address-value").textContent);
  address.addEventListener("click",()=>{
    address.focus();
    if (options.hidden) highlightAddress(selectedIndex());
    else closeAddresses();
  });
  address.addEventListener("keydown",event=>{
    const key = event.key;
    if (key === "Tab") return closeAddresses();
    if (options.hidden && !["ArrowDown","ArrowUp","Home","End"].includes(key)) return;
    if (!["Escape","Enter"," ","ArrowDown","ArrowUp","Home","End"].includes(key)) return;
    event.preventDefault(); event.stopPropagation();
    if (key === "Escape") return closeAddresses();
    if (key === "Enter" || key === " ") return chooseAddress(options.children[active].value);
    const last = options.children.length - 1;
    const index = options.hidden ? selectedIndex() : active;
    highlightAddress(key === "Home" ? 0 : key === "End" ? last : Math.max(0,Math.min(last,index+(key === "ArrowDown" ? 1 : -1))));
  });
  document.addEventListener("pointerdown",event=>{
    if (!options.hidden && !$("worker-address-field").contains(event.target)) closeAddresses();
  });

  // A settings poll must not replace an open menu or reset the chosen address.
  function setupAddresses(origin, lanOrigins = [], currentLAN) {
    $("worker-address-field").hidden = lanOrigins.length < 2;
    $("worker-lan").hidden = !lanOrigins.length;
    $("worker-run").textContent = lanOrigins.length || origin.startsWith("https://") ? "在要添加的电脑上运行命令" : "在本机终端运行命令";
    options.replaceChildren(...lanOrigins.map((value,index)=>{
      const item = node("button",value);
      item.type = "button"; item.tabIndex = -1; item.value = value;
      item.id = "worker-address-option-" + index;
      item.setAttribute("role","option");
      item.addEventListener("click",()=>{ chooseAddress(value); address.focus(); });
      return item;
    }));
    chooseAddress(lanOrigins.includes(currentLAN) ? currentLAN : lanOrigins[0] || origin);
  }

  // Preparation and expiry survive polls that return no active request.
  let step = "list";
  function showStep(next) {
    if (next !== "pair") closeAddresses();
    const adding = next !== "list";
    const back = $("worker-back");
    back.hidden = !adding || next === "expired";
    back.title = next === "pair" ? "取消配对并返回准备设备" : "返回设备列表";
    back.setAttribute("aria-label",back.title);
    $("worker-title").textContent = adding ? "添加设备" : "已绑定的设备";
    $("worker-add").hidden = adding || !state.workerManagement;
    $("worker-list").hidden = adding || !!selected;
    for (const id of ["prepare","pair","expired"]) $("worker-"+id).hidden = next !== id;
    if (step === next) return;
    step = next;
    $("settings-panels").scrollTop = 0;
    if (next !== "prepare") {
      for (const id of ["install","offline","linux"]) $("worker-"+id).open = false;
    }
  }

  function showExpired() {
    clearCode();
    showStep("expired");
  }

  function tick() {
    const remaining = deadline - env.performance.now();
    const seconds = Math.ceil(remaining/1000);
    if (!Number.isFinite(seconds) || seconds <= 0) return showExpired();
    const display = $("worker-expiry");
    display.dataset.urgent = String(seconds < 60);
    const duration = [Math.floor(seconds/60),seconds%60].map(n=>String(n).padStart(2,"0")).join(":");
    display.textContent = !pending.Device ? duration+" 后失效" : "请在 "+duration+" 内确认";
    countdown = setTimeout(tick,remaining-(seconds-1)*1000);
  }

  function identity() {
    return {service_epoch:state.catalog.service_epoch, caller:{kind:"human", id:state.operator}};
  }

  function busy(value) {
    $("worker-list").inert = $("worker-detail").inert = value;
    $("worker-detail-back").disabled = value;
    for (const name of ["add","start","back","existing-open","to-list","match","confirm","cancel","regenerate","dismiss"]) $("worker-"+name).disabled = value;
  }

  function clear() {
    listReturn = undefined;
    closeDetail();
    busy(false); clearTimeout(feedbackTimer);
    clearTimeout(countdown); resetCommand();
    generation++; clearTimeout(timer); pending = null;
    showStep("list");
    clearCode();
    $("worker-disabled").hidden = state.workerManagement;
    $("worker-lan").hidden = $("worker-local").hidden = true;
    $("worker-local").open = $("worker-identity").open = $("worker-device-details").open = false;
    for (const key of ["list","scope","host","fingerprint","feedback"]) $("worker-"+key).textContent = "";
  }

  function showExistingDevice(pair,devices) {
    const device = pair.ExistingDevice && devices.find(d=>d.ID===pair.ExistingDevice && !d.Revoked);
    $("worker-existing").hidden = !device;
    $("worker-time").hidden = $("worker-identity").hidden = !!device;
    $("worker-instructions").hidden = $("worker-match").hidden = !!device || !!pair.Device;
    $("worker-expired-help").hidden = !devices.some(d=>!d.Revoked && !d.Authorized);
    if (!device) return;
    closeAddresses();
    const name = deviceName(device);
    $("worker-existing-name").textContent = device.Host && name!==device.Host ? name+" · "+device.Host : name;
    let message = "这台设备已绑定，原授权已过期。无需输入配对码，请为原设备续期后重连。";
    if (device.Authorized) {
      message = device.Online
        ? "这台设备已绑定，Worker 正在运行。无需重复启动或重新配对。"
        : "这台设备已绑定，授权仍有效。无需输入配对码，请在原设备查看连接状态。";
    }
    const status = $("worker-existing-message");
    if (status.textContent !== message) status.textContent = message;
    $("worker-existing-open").textContent = device.Authorized ? "查看原设备" : "为原设备续期";
  }

  function render({devices, pending:pair, origin, lan_origins, lan_origin, restart_required, now, server_version}, action, addDevice) {
    showInstaller(server_version);
    if (pair) showStep("pair");
    else if (addDevice) showStep("prepare");
    else if (action === "cancel") showStep("list");
    else if (pending) {
      if (pending.ExistingDevice) {
        showStep("list");
        feedback("配对申请已结束。已绑定的设备可在列表中查看或续期。",true);
      } else if (devices.some(d=>d.ID===pending.Device)) {
        showStep("list");
        feedback("设备已绑定。",true);
      } else if (Date.parse(now) >= Date.parse(pending.Expires) || env.performance.now() >= deadline) {
        showExpired();
      } else {
        showStep("list");
        feedback("配对已结束。如需重试，请重新添加设备。");
      }
    }
    const changed = pending?.ID !== pair?.ID;
    if (changed || pair?.Device || pair?.ExistingDevice) clearCode();
    if (!changed && (pair?.Device !== pending?.Device || pair?.ExistingDevice !== pending?.ExistingDevice)) feedback("");
    clearTimeout(countdown);
    if (changed) {
      $("worker-local").open = $("worker-identity").open = $("worker-device-details").open = false;
      resetCommand();
    }
    pending = pair;
    if (pair?.Device) closeAddresses();
    if (changed && pair && !pair.Device) setupAddresses(origin || window.location.origin, lan_origins, lan_origin);
    if (!pair || pair.Device) $("worker-lan").hidden = !lan_origin;
    $("worker-no-lan").hidden = lan_origins?.length !== 0;
    $("worker-restart").hidden = !restart_required;
    $("worker-local").hidden = !!restart_required || !!lan_origins || !(origin || window.location.origin).startsWith("http://") || !!state.deploymentManaged;
    if (pair) {
      const {Scope:s, Hello:h} = pair;
      $("worker-members-review").hidden = !state.remoteDirect || !pair.TextDM;
      $("worker-scope").textContent = `账号 ${s.Account}\n空间 ${s.Space}`;
      $("worker-expiry").title = formatDate(pair.Expires);
      showExistingDevice(pair,devices);
      $("worker-warning").hidden = !!pair.Device;
      $("worker-review").hidden = $("worker-device-details").hidden = $("worker-confirm").hidden = !pair.Device;
      $("worker-host").textContent = `${h.Host} · ${systemLabel(h)} · 并发 ${h.MaxWorkers}`;
      $("worker-fingerprint").textContent = pair.Device;
      $("worker-cancel").hidden = !pair.Device;
      // Use the server clock for expiry and local elapsed time between polls.
      deadline = env.performance.now() + (Date.parse(pair.Expires) - (now ? Date.parse(now) : Date.now()));
      if ($("worker-existing").hidden) tick();
    }
    const list = $("worker-list");
    const current = !pair && devices.find(d=>d.ID===selected?.ID);
    if (selected && !current) {
      listReturn = undefined;
      closeDetail();
    }
    const focused = document.activeElement?.dataset?.workerKey;
    list.replaceChildren();
    list.hidden = !!current || step !== "list";
    if (step !== "list") return;
    if (!devices.length) {
      const empty = node("div");
      empty.className = "platforms-empty";
      empty.append(node("h3","还没有设备"),node("p","点击右上角 ＋ 添加设备。"));
      list.append(empty);
    }
    for (const d of devices) list.append(deviceRow(d,Date.parse(now)));
    if (current) showDetail(current,Date.parse(now));
    if (focused) list.querySelector(`[data-worker-key="${focused}"]`)?.focus({preventScroll:true});
  }

  function node(tag, text) {
    const el = document.createElement(tag);
    if (text) el.textContent = text;
    return el;
  }

  function button(label, run) {
    const el = node("button", label);
    el.type = "button";
    el.className = "secondary-button";
    if (run) el.addEventListener("click", run);
    return el;
  }

  function reconnectCommand(d, id, available = ()=>true) {
    const row = node("div"), command = node("code",`teamx-worker connect ${d.Origin} --max-workers ${d.Limit}`);
    const copy = button("");
    copy.id = id;
    copy.className = "icon-button copy-icon-button";
    row.className = "worker-value";
    row.append(command,copy);
    bindCopy(copy,command,()=>selected===d && available());
    return row;
  }

  function concurrencyFields(fields, d) {
    const value = node("dd",String(d.Limit));
    const help = node("dd");
    help.id = "worker-limit-help";
    help.className = "worker-limit-help";
    const toggle = button("如何调整？",()=>setOpen(help.hidden));
    toggle.id = "worker-limit-toggle";
    toggle.className = "text-button";
    toggle.setAttribute("aria-controls",help.id);
    function setOpen(open) {
      help.hidden = !open;
      toggle.setAttribute("aria-expanded",String(open));
    }
    setOpen($("worker-facts").querySelector("#worker-limit-toggle")?.getAttribute("aria-expanded")==="true");
    value.append(toggle);
    help.append(node("div","所有 Room 共享此上限。先暂停接收任务，等任务结束后，在这台电脑上停止 Worker。"));
    if (d.Origin) {
      const row = reconnectCommand(d,"worker-limit-copy",()=>!help.hidden);
      help.append(row,node("div",`将末尾的 ${d.Limit} 改为所需并发数（1–31），运行命令后恢复接收任务。无需重新配对。`));
    } else {
      help.append(node("div","请沿用原连接地址，去掉 --pair 及配对标识，使用 --max-workers 指定并发数（1–31）。重连后恢复接收任务，无需重新配对。"));
    }
    fields.append(node("dt","并发上限"),value,help);
  }

  function runtimeStatus(r) {
    if (r.Checking) return "正在预检";
    if (r.Ready) return r.Backend==="claude" ? "本机预检通过" : "已登录";
    return {paused:"已暂停", login:"登录失效，请恢复原账号", network:"网络异常", runtime:"请检查安装"}[r.Failure] || "预检未通过";
  }

  function deviceFacts(d, mode) {
    const facts = node("div"), fields = node("dl");
    facts.className = "worker-facts";
    const field = (label,value)=>fields.append(node("dt",label),node("dd",value));
    const scope = d.Scope;
    if (mode==="renew") {
      field("原授权至",formatDate(d.Expires));
      field("续期至",formatDate(d.RenewUntil));
      if (d.Paused) field("接收任务","续期后仍保持暂停");
    } else {
      if (d.Name && d.Name!==d.Host) field("运行账号与主机",d.Host || "等待首次连接");
      field("系统",systemLabel(d));
      const source = (file,override) => override ? "Worker 实例配置" : file ? "config.toml 顶层" : "TeamX 默认";
      for (const r of d.Runtimes || [d]) {
        if (r.Runtime) {
          field(r.Backend==="claude" ? "Claude Code 实例" : "Codex 实例",r.Runtime+" · "+runtimeStatus(r));
          if (r.Backend==="claude") field("模型服务","OpenCSG · 仅文本成员");
          if (!r.Ready) continue;
        }
        field("新会话模型",r.Model ? r.Model+"（"+source(r.ModelFromFile,r.ModelOverride)+"）" : "待预检");
        if (r.Effort) field("推理强度配置",r.Effort+"（"+source(r.EffortFromFile,r.EffortOverride)+"）");
      }
      if (d.Runtimes) field("实例配置","在设备的 ~/.teamx-worker/config.toml 中修改或暂停实例，重启 Worker 生效。");
      else field("Codex 账号","使用设备上已登录的账号");
      if (mode==="details" && !d.Revoked && d.Limit && scope.Execution) concurrencyFields(fields,d);
      else field("并发上限",String(d.Limit || "待核对"));
      if (d.Used>=0) field("已用名额",String(d.Used));
      const expires = node("dd",formatDate(d.Expires));
      if (mode==="details" && !d.Revoked) {
        const renew = button("续期",()=>review("renew"));
        renew.className = "text-button";
        renew.id = "worker-detail-renew";
        expires.append(renew);
      }
      fields.append(node("dt","授权到期"),expires);
    }
    if (state.remoteDirect) field("文本私信",d.TextDM ? "支持" : scope.PerCollaboration ? "需升级 Worker 后重连" : "仅限指定仓库");
    field("仓库权限",scope.PerCollaboration ? "每次协作单独授权" : "仅限 "+scope.Repository);
    if (mode!=="renew") {
      if (d.Used<0) field("任务占用","暂时无法核对，请检查协作记录。");
      for (const task of d.Tasks || []) field("关联任务",task);
    }
    const identity = node("details"), ids = node("dl");
    const identifier = (label,value)=>{
      const entry = node("dd");
      entry.append(node("code",value));
      ids.append(node("dt",label),entry);
    };
    identifier("账号 ID",scope.Account);
    identifier("空间 ID",scope.Space);
    identifier("设备指纹",d.ID);
    identity.append(node("summary","账号、空间和设备指纹"),ids);
    facts.append(fields,identity);
    return facts;
  }

  function statusDot(d) {
    const dot = node("span");
    dot.className = "worker-status";
    dot.dataset.online = String(d.Online);
    dot.title = d.Online ? "在线" : "离线";
    dot.setAttribute("role","img");
    dot.setAttribute("aria-label",dot.title);
    return dot;
  }

  function deviceHints(info,d,minutes) {
    function warning(text) {
      const hint = node("small",text);
      hint.className = "worker-warning";
      info.append(hint);
    }
    if (d.Revoked) warning("已解除绑定。请在原设备核对进程和执行结果，确认本地执行已结束。");
    else {
      if (!d.Authorized) warning("设备授权已失效，请续期。");
      else if (Number.isFinite(minutes)) {
        const remaining = minutes>=60 ? Math.floor(minutes/60)+" 小时" : Math.max(1,minutes)+" 分钟";
        const expiry = node("small","授权剩余 "+remaining);
        expiry.title = formatDate(d.Expires);
        info.append(expiry);
      }
      if (!d.Online) {
        const last = d.LastSync.startsWith("0001") ? "暂无在线记录" : "上次在线 "+formatDate(d.LastSync);
        info.append(node("small",d.Authorized ? last+"。若 Worker 已退出，请重新运行连接命令。" : last));
      } else if (d.Runtimes) {
        if (!d.Runtimes.length) warning("没有启用实例，仅核对旧回执。");
        for (const r of d.Runtimes) info.append(node("small",(r.Backend==="claude" ? "Claude Code · " : "Codex · ")+r.Runtime+" · "+runtimeStatus(r)));
      } else if (d.Checking) {
        info.append(node("small","正在检查 Codex，请保持终端运行。"));
      } else if (d.Authorized && d.Failure==="login") {
        warning("请在设备上重新登录 ChatGPT，保持终端运行。");
        info.append(node("small","登录文件更新后，Worker 会在空闲时自动检查。"));
      } else if (d.Authorized && !d.Ready) {
        const reason = {
          network:"Codex 预检失败，请检查设备的网络和代理设置。",
          runtime:"Codex 预检失败，请检查设备上的 Codex 安装。",
        }[d.Failure];
        warning(reason || "Codex 预检失败，暂时无法接收新任务。");
        const help = node("small","请在设备上运行 ");
        help.append(node("code","teamx-worker doctor"),node("span"," 后重新连接。"));
        info.append(help);
      }
      if (d.Paused) warning("已暂停接收新任务。"+(d.Authorized && d.Ready ? "" : "授权有效、在线且通过预检后可恢复。"));
    }
  }

  function deviceRow(d,now) {
    const row = node("article"), info = node("span");
    const minutes = Math.ceil((Date.parse(d.Expires)-now)/60000);
    const usage = d.Used<0 ? "名额使用情况未知" : `已用名额 ${d.Used}/${d.Limit || "—"}`;
    info.append(node("strong",deviceName(d)),node("small",systemLabel(d)+(d.Runtimes ? " · " : d.Ready ? " · Codex 已就绪 · " : " · Codex · ")+usage));
    deviceHints(info,d,minutes);
    const open = button("",()=>openDetail(d,now));
    open.className = "connection-row";
    open.dataset.workerKey = d.ID;
    open.append(statusDot(d),info,createNavigationIcon(document));
    row.append(open);
    if (!d.Revoked && (!d.Authorized || minutes<=60)) {
      const renew = button("续期",()=>{ openDetail(d,now); review("renew"); });
      renew.dataset.workerKey = "renew-"+d.ID;
      row.append(renew);
    }
    return row;
  }

  function openDetail(d,now) {
    listReturn = captureReturnView(env,runtime,{opener:null});
    $("worker-list").hidden = $("worker-heading").hidden = true;
    $("worker-detail").hidden = $("worker-detail-heading").hidden = false;
    showDetail(d,now);
    $("settings-panels").scrollTop = 0;
    $("worker-detail-back").focus({preventScroll:true});
    runtime.navigationChanged();
  }

  function closeDetail() {
    selected = undefined;
    $("worker-facts").replaceChildren();
    $("worker-detail").hidden = $("worker-detail-heading").hidden = true;
    $("worker-list").hidden = $("worker-heading").hidden = false;
    $("worker-name-input").value = $("worker-name").textContent = "";
    for (const id of ["worker-facts","worker-review-actions","worker-status"]) $(id).replaceChildren();
  }

  function back() {
    if (step !== "list") {
      if ($("worker-back").disabled) return;
      if (step === "pair") void load({action:"cancel",id:pending.ID},true);
      else { clear(); void load(); $("worker-add").focus(); }
      return;
    }
    if (!selected || $("worker-detail-back").disabled) return;
    const id = selected.ID;
    const reviewing = !$("worker-name-form").hidden || !$("worker-review-actions").hidden;
    closeDetail();
    listReturn?.restore($("worker-list").querySelector(`[data-worker-key="${id}"]`) || $("worker-add"));
    listReturn = undefined;
    runtime.navigationChanged();
    if (reviewing) void load();
  }

  function showDetail(d,now) {
    selected = d;
    $("worker-name-form").hidden = $("worker-review-actions").hidden = true;
    $("worker-name-input").value = "";
    $("worker-review-actions").replaceChildren();
    $("worker-facts").inert = false;
    $("worker-name-row").hidden = $("worker-facts").hidden = false;
    $("worker-name").textContent = deviceName(d);
    $("worker-rename").disabled = d.Revoked;
    $("worker-rename").setAttribute("aria-label",d.Revoked ? deviceName(d) : deviceName(d)+"，修改设备名称");
    const status = $("worker-status");
    status.replaceChildren(statusDot(d),node("span",(d.Online ? "在线" : "离线")+(d.Ready && !d.Runtimes ? " · Codex 已就绪" : "")));
    deviceHints(status,d,Math.ceil((Date.parse(d.Expires)-now)/60000));
    if (!d.Online && d.Authorized && !d.Revoked && d.Origin && d.Limit && d.Scope.Execution) {
      status.append(reconnectCommand(d,"worker-reconnect-copy"));
    }
    const facts = $("worker-facts");
    const expanded = facts.querySelector("details")?.open;
    const focused = document.activeElement;
    const restore = facts.contains(focused) ? (focused.id ? "#"+focused.id : focused.tagName) : null;
    facts.replaceChildren(deviceFacts(d,"details"));
    if (expanded) facts.querySelector("details").open = true;
    if (restore) facts.querySelector(restore)?.focus({preventScroll:true});
    $("worker-actions").hidden = d.Revoked;
    $("worker-pause").textContent = d.Paused ? "恢复接收任务" : "暂停接收任务";
    $("worker-pause").disabled = d.Paused && (!d.Authorized || !d.Ready);
  }

  function submit(action,fields) {
    return load({action,device:selected.ID,...fields});
  }

  function review(action) {
    // Freeze the reviewed scope, expiry and affected assignments until submission.
    clearTimeout(timer); generation++; feedback("");
    const d = selected;
    $("worker-actions").hidden = true;
    if (action==="rename") {
      $("worker-facts").inert = true;
      $("worker-name-row").hidden = true;
      $("worker-name-form").hidden = false;
      $("worker-name-input").value = deviceName(d);
      $("worker-name-input").select();
      return;
    }
    $("worker-rename").disabled = true;
    $("worker-facts").hidden = true;
    const panel = $("worker-review-actions"), cancel = button("取消",()=>void load());
    panel.hidden = false;
    panel.className = action==="renew" ? "worker-renewal" : "";
    panel.replaceChildren(deviceFacts(d,action));
    if (action==="renew") {
      const confirm = button("确认续期",()=>void submit(action,{previous:d.Expires,expires:d.RenewUntil}));
      confirm.className = "primary";
      panel.append(confirm);
    } else {
      const impact = d.Used<0 ? "无法核对全部任务。" : d.Tasks?.length ? "以上 "+d.Tasks.length+" 项任务仍绑定此设备，解除后将无法在原设备上继续。" : "当前没有已绑定任务。";
      const confirm = button("确认解除绑定",()=>void submit(action,{impact:d.Impact}));
      confirm.className = "primary danger-button";
      panel.append(node("p",impact+"解除后旧凭据立即失效，设备上的进程可能仍在运行。"));
      if (d.TextDM || d.Scope.PerCollaboration) panel.append(node("p","已发送的私信无法收回。设备上的会话会保留，请在确认全部操作结清后再清理本地数据。"));
      panel.append(confirm);
    }
    panel.append(cancel);
    cancel.focus();
  }

  $("worker-detail-back").addEventListener("click",back);
  $("worker-rename").addEventListener("click",()=>review("rename"));
  $("worker-name-cancel").addEventListener("click",()=>void load());
  $("worker-name-form").addEventListener("submit",event=>{
    event.preventDefault();
    void submit("rename",{name:$("worker-name-input").value.trim()});
  });
  $("worker-pause").addEventListener("click",()=>void submit(selected.Paused ? "resume" : "pause"));
  $("worker-revoke").addEventListener("click",()=>review("revoke"));

  async function load(change,addDevice) {
    if (!state.workerManagement) return;
    const g = ++generation;
    clearTimeout(timer);
    if (change) { busy(true); feedback("正在处理…"); }
    try {
      const data = await request("/v1/collaboration/workers", change && {...identity(),...change}, undefined, 55000);
      if (g!==generation) return;
      if (change) feedback(({revoke:"已解除绑定。请在原设备确认进程已退出，并核对未结清任务。",
        pause:"已暂停接收新任务，已分配的任务继续执行。",resume:"已恢复接收任务。",renew:"已续期。",rename:"设备已重命名。"})[change.action] || "",change.action!=="revoke");
      render(data,change?.action,addDevice);
      return data;
    } catch (err) {
      if (g===generation) feedback(change?.action==="match" && err.status===400 ? err.message : err.message+" 将自动刷新设备状态。");
    } finally {
      if (g===generation) { busy(false); timer=setTimeout(()=>load(),pending ? 1500 : 5000); }
    }
  }

  function match() {
    if (!pending || $("worker-match").hidden || $("worker-match").disabled) return;
    const value = normalizeCode(code.value);
    if (!/^[A-HJ-NP-Z2-9]{8}$/.test(value)) {
      feedback("请输入终端显示的 8 位配对码。");
      code.focus();
      return;
    }
    void load({action:"match",id:pending.ID,code:value});
  }
  code.addEventListener("keydown",event=>{
    if (event.key==="Enter" && !event.isComposing) { event.preventDefault(); match(); }
  });
  $("worker-match").addEventListener("click",match);
  $("worker-add").addEventListener("click",()=>{ feedback(""); showStep("prepare"); $("worker-back").focus(); });
  $("worker-back").addEventListener("click",back);
  $("worker-dismiss").addEventListener("click",back);
  $("worker-to-list").addEventListener("click",()=>void load({action:"cancel",id:pending.ID}));
  $("worker-existing-open").addEventListener("click",async()=>{
    const device = pending.ExistingDevice;
    const data = await load({action:"cancel",id:pending.ID,device});
    if (!data || data.pending) return;
    const current = data.devices.find(d=>d.ID===device && !d.Revoked);
    if (!current) return;
    openDetail(current,Date.parse(data.now));
    if (!current.Authorized) review("renew");
  });
  for (const id of ["worker-start","worker-regenerate"]) $(id).addEventListener("click",()=>void load({action:"create"}));
  $("worker-confirm").addEventListener("click",()=>void load({action:"confirm",id:pending.ID,device:pending.Device}));
  $("worker-cancel").addEventListener("click",()=>void load({action:"cancel",id:pending.ID}));
  return {load,clear,back,inDetail:()=>!!selected || step !== "list"};
}
