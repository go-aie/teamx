import {placeMemberPopover} from "../member-model-picker.mjs";
import {createCopyIcon, createMoreIcon} from "../icons.mjs";

export function createWorkerSettings({env, runtime, formatDate}) {
  const {request, document, window, setTimeout, clearTimeout} = env;
  const {$, state} = runtime;
  const expanded = new Set(), identities = new Set();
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

  copy.append(createCopyIcon(document));
  let resetTimer;
  function resetCommand() {
    clearTimeout(resetTimer);
    copy.dataset.copied = "false";
    copy.title = "复制命令";
    copy.setAttribute("aria-label",copy.title);
  }
  copy.addEventListener("click",async()=>{
    const id = pending?.ID;
    if (!id || pending.Device || env.performance.now() >= deadline) return;
    try {
      await window.navigator.clipboard.writeText($("worker-command").textContent);
      if (pending?.ID !== id || pending.Device) return;
      clearTimeout(resetTimer);
      copy.dataset.copied = "true";
      copy.title = "已复制";
      copy.setAttribute("aria-label","命令已复制");
      resetTimer = setTimeout(resetCommand,1500);
    } catch {
      if (pending?.ID === id && !pending.Device) feedback("复制失败，请手动复制命令。");
    }
  });

  function showPairing(active) {
    $("worker-pair").hidden = $("worker-back").hidden = !active;
    $("worker-title").textContent = active ? "添加协作设备" : "协作设备";
  }

  function showExpired() {
    clearCode();
    showPairing(false);
    $("worker-install").hidden = true;
    $("worker-expired-message").textContent = "配对申请已过期";
    $("worker-expired").hidden = false;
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
    $("worker-list").inert = value;
    for (const name of ["add","back","match","confirm","cancel","regenerate","dismiss"]) $("worker-"+name).disabled = value;
  }

  function clear() {
    expanded.clear(); identities.clear(); busy(false); clearTimeout(feedbackTimer);
    clearTimeout(countdown); resetCommand();
    generation++; clearTimeout(timer); pending = null;
    showPairing(false);
    $("worker-install").open = false;
    $("worker-install").hidden = $("worker-expired").hidden = true;
    clearCode();
    $("worker-add").hidden = !state.workerManagement;
    $("worker-disabled").hidden = state.workerManagement;
    $("worker-local").hidden = true;
    $("worker-local").open = $("worker-identity").open = $("worker-device-details").open = false;
    $("worker-list").hidden = false;
    for (const key of ["list","scope","host","fingerprint","feedback"]) $("worker-"+key).textContent = "";
  }

  function render({devices, pending:pair, origin, now}) {
    if (pair) $("worker-expired").hidden = true;
    if (pending && !pair) {
      if (devices.some(d=>d.ID===pending.Device)) {
        $("worker-expired").hidden = true;
        feedback("设备已绑定。",true);
      } else if (Date.parse(now) >= Date.parse(pending.Expires) || env.performance.now() >= deadline) {
        showExpired();
      } else feedback("配对已结束。如需重试，请重新添加设备。");
    }
    if (pending?.ID !== pair?.ID || pair?.Device) clearCode();
    if (pending?.ID === pair?.ID && !pending?.Device && pair?.Device) feedback("");
    clearTimeout(countdown);
    if (pending?.ID !== pair?.ID) {
      $("worker-install").open = false;
      $("worker-local").open = $("worker-identity").open = $("worker-device-details").open = false;
      resetCommand();
    }
    pending = pair;
    const address = origin || window.location.origin;
    const local = address.startsWith("http://");
    $("worker-local").hidden = !local;
    showPairing(!!pair);
    $("worker-install").hidden = pair ? !!pair.Device : devices.length > 0 || !$("worker-expired").hidden;
    $("worker-add").hidden = !!pair || !$("worker-expired").hidden;
    if (pair) {
      const {Scope:s, Hello:h} = pair;
      $("worker-scope").textContent = `账号 ${s.Account}\n空间 ${s.Space}`;
      $("worker-expiry").title = formatDate(pair.Expires);
      $("worker-instructions").hidden = $("worker-warning").hidden = $("worker-match").hidden = !!pair.Device;
      $("worker-run").textContent = local ? "在本机终端运行命令" : "在要添加的电脑上运行命令";
      $("worker-command").textContent = "teamx-worker connect " + address + " --pair " + pair.ID;
      $("worker-review").hidden = $("worker-device-details").hidden = $("worker-confirm").hidden = !pair.Device;
      $("worker-host").textContent = `${h.Host} · ${systemLabel(h)} · 并发 ${h.MaxWorkers}`;
      $("worker-fingerprint").textContent = pair.Device;
      $("worker-cancel").hidden = !pair.Device;
      // Use the server clock for expiry and local elapsed time between polls.
      deadline = env.performance.now() + (Date.parse(pair.Expires) - (now ? Date.parse(now) : Date.now()));
      tick();
    }
    const list = $("worker-list");
    // Keep keyboard focus and the open menu stable across background polls.
    if (!pair && list.querySelectorAll(".worker-menu:popover-open").length) return;
    const focused = document.activeElement?.dataset?.workerMore;
    list.replaceChildren();
    list.hidden = $("worker-add").hidden;
    if (list.hidden) return;
    if (!devices.length) list.textContent = "尚未绑定设备。";
    for (const d of devices) list.append(deviceRow(d,Date.parse(now)));
    if (focused) list.querySelector(`[data-worker-more="${focused}"]`)?.focus({preventScroll:true});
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

  function deviceMenu(name, id, menu) {
    const more = button("");
    more.className = "icon-button";
    more.dataset.workerMore = id;
    more.title = "更多操作";
    more.setAttribute("aria-label",name+"的更多操作");
    more.setAttribute("aria-haspopup","menu");
    more.setAttribute("aria-expanded","false");
    more.append(createMoreIcon(document));
    menu.className = "worker-menu menu-surface";
    menu.id = "worker-menu-"+id;
    menu.setAttribute("popover","auto");
    menu.setAttribute("role","menu");
    menu.setAttribute("aria-label",name+"的操作");
    more.setAttribute("popovertarget",menu.id);
    for (const item of menu.children) {
      item.className = "text-button";
      item.setAttribute("role","menuitem");
      item.tabIndex = -1;
    }
    const items = ()=>Array.from(menu.children).filter(item=>!item.disabled);
    const position = ()=>placeMemberPopover(window,menu,more,176);
    more.addEventListener("keydown",event=>{
      if (!["ArrowDown","ArrowUp"].includes(event.key)) return;
      event.preventDefault();
      menu.showPopover();
      items().at(event.key==="ArrowUp" ? -1 : 0).focus({preventScroll:true});
    });
    menu.addEventListener("toggle",event=>{
      const open = event.newState==="open";
      more.setAttribute("aria-expanded",String(open));
      if (open) {
        position();
        window.addEventListener("resize",position);
        if (!menu.contains(document.activeElement)) items()[0].focus({preventScroll:true});
      } else window.removeEventListener("resize",position);
    });
    menu.addEventListener("click",()=>{
      menu.hidePopover();
      more.focus({preventScroll:true});
    },true);
    menu.addEventListener("keydown",event=>{
      const options = items(), index = options.indexOf(document.activeElement);
      const next = {ArrowDown:(index+1)%options.length,ArrowUp:(index+options.length-1)%options.length,Home:0,End:options.length-1}[event.key];
      if (next!==undefined) { event.preventDefault(); options[next].focus(); }
      if (event.key==="Escape" || event.key==="Tab") {
        event.preventDefault(); event.stopPropagation(); menu.hidePopover(); more.focus();
      }
    });
    return more;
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
      field("执行模型",d.Model+"（TeamX 指定）");
      field("Codex 账号","使用设备上已登录的账号");
      field("并发上限",String(d.Limit || "待核对"));
      field("授权到期",formatDate(d.Expires));
    }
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
    identity.open = mode!=="renew" && identities.has(d.ID);
    identity.addEventListener("toggle",()=>{
      if (!identity.isConnected || mode!=="details") return;
      if (identity.open) identities.add(d.ID);
      else identities.delete(d.ID);
    });
    facts.append(fields,identity);
    return facts;
  }

  function deviceRow(d, now) {
    const row = node("article"), actions = node("div"), details = node("div"), menu = node("div");
    const name = d.Name || d.Host || d.ID.slice(0,12);
    const info = node("div"), dot = node("span");
    dot.className = "worker-status";
    dot.dataset.online = String(d.Online);
    dot.title = d.Online ? "在线" : "离线";
    dot.setAttribute("role","img");
    dot.setAttribute("aria-label",dot.title);
    actions.className = "worker-actions";
    info.className = "worker-summary";
    const usage = d.Used<0 ? "名额使用情况未知" : `已用名额 ${d.Used}/${d.Limit || "—"}`;
    info.append(node("small",systemLabel(d)+(d.Ready ? " · Codex 已就绪 · " : " · Codex · ")+usage));
    const minutes = Math.ceil((Date.parse(d.Expires)-now)/60000);
    const renewSoon = !d.Authorized || minutes<=60;
    function warning(text) {
      const hint = node("small",text);
      hint.className = "worker-warning";
      info.append(hint);
    }
    if (d.Revoked) warning("已解除绑定。请在原设备核对进程和执行结果，结清前保留占用。");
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
        info.append(node("small",last+"，请在设备上重新运行连接命令。"));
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
    row.append(dot,node("strong",name),actions,info);
    const toggle = button("详情",()=>{
      if (details.hidden) expanded.add(d.ID);
      else { expanded.delete(d.ID); identities.delete(d.ID); }
      showDetails();
    });
    function showDetails() {
      details.hidden = !expanded.has(d.ID);
      details.replaceChildren();
      if (!details.hidden) details.append(deviceFacts(d,"details"));
      toggle.textContent = details.hidden ? "查看详情" : "收起详情";
      toggle.setAttribute("aria-expanded",String(!details.hidden));
    }
    showDetails();
    details.className = "worker-details";
    row.append(details);
    menu.append(toggle);

    const submit = (action, fields) => load({action,device:d.ID,...fields});
    function review(action) {
      // Keep the reviewed scope, expiry and affected assignments stable while editing.
      clearTimeout(timer); generation++; feedback("");
      $("worker-add").disabled = true;
      for (const item of $("worker-list").children) item.inert = item !== row;
      actions.hidden = true;
      details.hidden = true;
      details.replaceChildren();
      const panel = node("div"), cancel = button("取消",()=>void load());
      panel.className = "worker-review-actions";
      if (action==="rename") {
        const input = node("input");
        input.value = name;
        input.maxLength = 48;
        input.setAttribute("aria-label","设备名称");
        panel.append(input,button("保存",()=>void submit(action,{name:input.value.trim()})),cancel);
        row.append(panel); input.select();
        return;
      }
      if (action==="renew") {
        info.hidden = true;
        panel.className += " worker-renewal";
        const confirm = button("确认续期",()=>void submit(action,{previous:d.Expires,expires:d.RenewUntil}));
        confirm.className = "primary";
        panel.append(deviceFacts(d,"renew"),confirm);
      } else {
        const impact = d.Used<0 ? "无法核对全部任务。" : d.Used ? "以上 "+d.Used+" 项任务仍需核对，结清前保留占用。" : "当前没有已绑定任务。";
        panel.append(deviceFacts(d,"revoke"),node("p",impact+"解除后旧凭据立即失效，设备上的进程可能仍在运行。"),
          button("确认解除绑定",()=>void submit(action,{impact:d.Impact})));
      }
      panel.append(cancel); row.append(panel); cancel.focus();
    }
    if (!d.Revoked) {
      const pause = button(d.Paused ? "恢复接收任务" : "暂停接收任务",()=>void submit(d.Paused ? "resume" : "pause"));
      pause.disabled = d.Paused && (!d.Authorized || !d.Ready);
      const renew = ()=>review("renew");
      const revoke = button("解除绑定",()=>review("revoke"));
      revoke.dataset.danger = "true";
      menu.append(button("重命名",()=>review("rename")),pause,button("续期",renew),revoke);
      if (renewSoon) actions.append(button("续期",renew));
    }
    actions.append(deviceMenu(name,d.ID,menu),menu);
    return row;
  }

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
      render(data);
      if (addDevice && !pending) return load({action:"create"});
    } catch (err) {
      if (g===generation) feedback(change?.action==="match" && err.status===400 ? err.message : err.message+" 将自动刷新设备状态。");
    } finally {
      if (g===generation) { busy(false); timer=setTimeout(()=>load(),pending ? 1500 : 5000); }
    }
  }

  function match() {
    if (!pending || pending.Device || $("worker-match").disabled) return;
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
  $("worker-dismiss").addEventListener("click",()=>{clear();void load();});
  for (const id of ["worker-add","worker-regenerate"]) $(id).addEventListener("click",()=>void load({action:"create"}));
  $("worker-confirm").addEventListener("click",()=>void load({action:"confirm",id:pending.ID,device:pending.Device}));
  for (const id of ["worker-back","worker-cancel"]) $(id).addEventListener("click",()=>void load({action:"cancel",id:pending.ID}));
  return {load,clear};
}
