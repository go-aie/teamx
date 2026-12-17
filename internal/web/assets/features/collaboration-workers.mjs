import {createCopyIcon} from "../icons.mjs";

export function createWorkerSettings({env, runtime, formatDate}) {
  const {request, document, window, setTimeout, clearTimeout} = env;
  const {$, state} = runtime;
  const expanded = new Set();
  let generation = 0, timer, pending;
  const feedback = text => { $("worker-feedback").textContent = text; };
  let countdown, deadline;

  function copyButton(key, label) {
    const button = $("worker-copy-"+key);
    button.append(createCopyIcon(document));
    let resetTimer;
    function reset() {
      clearTimeout(resetTimer);
      button.dataset.copied = "false";
      button.title = "复制"+label;
      button.setAttribute("aria-label",button.title);
    }
    button.addEventListener("click",async()=>{
      const id = pending?.ID;
      if (!pending?.Code || env.performance.now() >= deadline) return;
      try {
        await window.navigator.clipboard.writeText(key==="code" ? pending.Code : $("worker-command").textContent);
        if (pending?.ID !== id || !pending.Code) return;
        clearTimeout(resetTimer);
        button.dataset.copied = "true";
        button.title = "已复制";
        button.setAttribute("aria-label",label+"已复制");
        resetTimer = setTimeout(reset,1500);
      } catch {
        if (pending?.ID === id && pending.Code) feedback("复制失败，请手动复制"+label+"。");
      }
    });
    return reset;
  }
  const resetCommand = copyButton("command","命令");
  const resetCode = copyButton("code","配对码");

  function showExpired() {
    $("worker-code").replaceChildren();
    $("worker-pair").hidden = true;
    $("worker-expired-message").textContent = pending.Code ? "配对码已失效" : "配对确认已超时";
    $("worker-expired").hidden = false;
  }

  function tick() {
    const remaining = deadline - env.performance.now();
    const seconds = Math.ceil(remaining/1000);
    if (!Number.isFinite(seconds) || seconds <= 0) return showExpired();
    const display = $("worker-expiry");
    display.dataset.urgent = String(seconds < 300);
    const duration = [Math.floor(seconds/60),seconds%60].map(n=>String(n).padStart(2,"0")).join(":");
    display.textContent = pending.Code ? duration+" 后失效" : "请在 "+duration+" 内确认";
    countdown = setTimeout(tick,remaining-(seconds-1)*1000);
  }

  function identity() {
    return {service_epoch:state.catalog.service_epoch, caller:{kind:"human", id:state.operator}};
  }

  function busy(value) {
    $("worker-list").inert = value;
    for (const name of ["add","create","back","confirm","cancel","regenerate","dismiss"]) $("worker-"+name).disabled = value;
  }

  function clear() {
    expanded.clear(); busy(false);
    clearTimeout(countdown); resetCommand(); resetCode();
    generation++; clearTimeout(timer); pending = null;
    $("worker-setup").hidden = $("worker-pair").hidden = $("worker-expired").hidden = true;
    $("worker-code").replaceChildren();
    $("worker-add").hidden = !state.workerManagement;
    $("worker-disabled").hidden = state.workerManagement;
    $("worker-local").hidden = true;
    $("worker-local").open = $("worker-identity").open = false;
    $("worker-list").hidden = false;
    for (const key of ["list","scope","host","fingerprint","feedback"]) $("worker-"+key).textContent = "";
  }

  function render({devices, pending:pair, origin, now}) {
    if (pair) $("worker-expired").hidden = true;
    if (pending && !pair) {
      if (devices.some(d=>d.ID===pending.Device)) {
        $("worker-expired").hidden = true;
        feedback("设备已绑定。");
      } else if (Date.parse(now) >= Date.parse(pending.Expires) || env.performance.now() >= deadline) {
        showExpired();
      } else feedback("配对已结束。");
    }
    if (pending?.Code !== pair?.Code) {
      const groups = pair?.Code?.match(/.{1,4}/g) || [];
      $("worker-code").replaceChildren(...groups.map(group=>node("span",group)));
    }
    clearTimeout(countdown);
    if (pending?.ID !== pair?.ID) {
      $("worker-identity").open = false;
      resetCommand(); resetCode();
    }
    pending = pair;
    const address = origin || window.location.origin;
    const local = address.startsWith("http://");
    $("worker-local").hidden = !local;
    $("worker-pair").hidden = !pair;
    if (pair) $("worker-setup").hidden = true;
    $("worker-add").hidden = !!pair || !$("worker-setup").hidden || !$("worker-expired").hidden;
    if (pair) {
      const {Scope:s, Hello:h} = pair;
      $("worker-scope").textContent = `账号 ${s.Account}\n空间 ${s.Space}`;
      $("worker-expiry").title = formatDate(pair.Expires);
      $("worker-instructions").hidden = $("worker-warning").hidden = !pair.Code;
      $("worker-run").textContent = local ? "1. 在本机终端运行" : "1. 在要添加的电脑上运行";
      $("worker-command").textContent = "teamx-worker connect " + address;
      $("worker-review").hidden = $("worker-confirm").hidden = !pair.Device;
      $("worker-host").textContent = `${h.Host} · ${h.OS}/${h.Arch} · 并发 ${h.MaxWorkers}`;
      $("worker-fingerprint").textContent = pair.Device;
      $("worker-cancel").textContent = pair.Device ? "拒绝" : "取消配对";
      // Use the server clock for expiry and local elapsed time between polls.
      deadline = env.performance.now() + (Date.parse(pair.Expires) - (now ? Date.parse(now) : Date.now()));
      tick();
    }
    const list = $("worker-list");
    list.replaceChildren();
    list.hidden = $("worker-add").hidden;
    if (list.hidden) return;
    if (!devices.length) list.textContent = "尚未绑定设备。";
    for (const d of devices) list.append(deviceRow(d));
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
    el.addEventListener("click", run);
    return el;
  }

  function deviceRow(d) {
    const row = node("article"), actions = node("div"), details = node("div");
    const name = d.Name || d.Host || d.ID.slice(0,12);
    const hints = [];
    if (!d.Online) hints.push(d.LastSync.startsWith("0001") ? "暂无在线记录。" : "上次在线 "+formatDate(d.LastSync)+"。");
    if (d.Revoked) hints.push("已解除绑定。请在原设备核对进程和执行结果，结清前保留占用。");
    else {
      if (!d.Authorized) hints.push("授权失效，请核对后续期。");
      else if (!d.Online) hints.push("请在原设备重新运行连接命令。");
      else if (!d.Ready) hints.push("预检尚未通过。请在设备上运行 teamx-worker doctor 后重连。");
      if (d.Paused) hints.push("已暂停派工。上线并通过预检后可恢复。");
    }
    row.append(node("strong", name+" · "+(d.Online ? "在线" : "离线")),
      node("small", `${d.OS || "未知系统"}/${d.Arch || "—"} · Codex · 占用 ${d.Used<0?"—":d.Used}/${d.Limit || "—"}`));
    if (hints.length) row.append(node("small", hints.join(" ")));
    const scope = d.Scope;
    const range = `账号 ${scope.Account} · 空间 ${scope.Space}。${scope.PerCollaboration ? "按协作授权仓库。" : "仅限仓库 "+scope.Repository+"。"}`;
    details.append(node("p","运行账号与主机 "+(d.Host || "等待首次连接")),node("small","设备指纹"),node("code",d.ID),
      node("p","设备登录的 Codex · TeamX 指定模型 "+d.Model+" · 并发上限 "+(d.Limit || "待核对")),
      node("p",range),node("p","授权到期时间 "+formatDate(d.Expires)));
    if (d.Used<0) details.append(node("p","暂时无法核对占用，请检查协作记录。"));
    for (const task of d.Tasks || []) details.append(node("small",task));
    const toggle = button("详情",()=>{
      if (details.hidden) expanded.add(d.ID);
      else expanded.delete(d.ID);
      showDetails();
    });
    function showDetails() {
      details.hidden = !expanded.has(d.ID);
      toggle.textContent = details.hidden ? "详情" : "收起";
      toggle.setAttribute("aria-expanded",String(!details.hidden));
    }
    showDetails();
    actions.append(toggle);
    row.append(actions,details);
    if (d.Revoked) return row;

    const submit = (action, fields) => load({action,device:d.ID,...fields});
    function review(action) {
      // Keep the reviewed scope, expiry and affected assignments stable while editing.
      clearTimeout(timer); generation++; feedback("");
      $("worker-add").disabled = true;
      for (const item of $("worker-list").children) item.inert = item !== row;
      actions.hidden = true;
      details.hidden = action==="rename";
      const panel = node("div"), cancel = button("取消",()=>void load());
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
        panel.append(node("p","沿用以上范围，续期至 "+formatDate(d.RenewUntil)+"。"),
          button("确认续期",()=>void submit(action,{previous:d.Expires,expires:d.RenewUntil})));
      } else {
        const impact = d.Used<0 ? "无法核对全部任务。" : d.Used ? "以上 "+d.Used+" 项任务仍需核对，结清前保留占用。" : "当前没有已绑定任务。";
        panel.append(node("p",impact+"解除后旧凭据立即失效，设备上的进程可能仍在运行。"),
          button("确认解除绑定",()=>void submit(action,{impact:d.Impact})));
      }
      panel.append(cancel); row.append(panel);
    }
    const pause = button(d.Paused ? "恢复派工" : "暂停派工",()=>void submit(d.Paused ? "resume" : "pause"));
    pause.disabled = d.Paused && !d.Ready;
    actions.append(button("重命名",()=>review("rename")),button("续期",()=>review("renew")),pause,
      button("解除绑定",()=>review("revoke")));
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
        pause:"已暂停新派工，已绑定的任务继续执行。",resume:"已恢复派工。",renew:"已续期。",rename:"设备已重命名。"})[change.action] || "");
      render(data);
      if (addDevice && !pending) setup();
    } catch (err) {
      if (g===generation) feedback(err.message+" 将自动刷新设备状态。");
    } finally {
      if (g===generation) { busy(false); timer=setTimeout(()=>load(),pending ? 1500 : 5000); }
    }
  }

  function setup() {
    clearTimeout(timer);
    generation++;
    feedback("");
    $("worker-list").hidden = true;
    $("worker-add").hidden = true;
    $("worker-local").open = false;
    $("worker-setup").hidden = false;
  }

  $("worker-add").addEventListener("click",setup);
  for (const id of ["worker-back","worker-dismiss"]) $(id).addEventListener("click",()=>{clear();void load();});
  for (const id of ["worker-create","worker-regenerate"]) $(id).addEventListener("click",()=>void load({action:"create"}));
  $("worker-confirm").addEventListener("click",()=>void load({action:"confirm",id:pending.ID,device:pending.Device}));
  $("worker-cancel").addEventListener("click",()=>void load({action:"cancel",id:pending.ID}));
  return {load,clear};
}
