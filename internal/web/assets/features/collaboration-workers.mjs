export function createWorkerSettings({env, runtime, roomsUI, formatDate}) {
  const {request, document, window, setTimeout, clearTimeout} = env;
  const {$, state} = runtime;
  const expanded = new Set();
  let generation = 0, timer, pending, accounts = [];
  const feedback = text => { $("worker-feedback").textContent = text; };
  const account = () => accounts.find(a => a.id === $("worker-platform").value);
  function identity() {
    const room = roomsUI.selectedEntry();
    return {service_epoch:state.catalog.service_epoch, caller:{kind:"human", id:state.operator},
      room_id:room?.room_id, room_instance:room?.room_instance};
  }

  function busy(value) {
    $("worker-list").inert = value;
    for (const name of ["add","create","back","confirm","cancel","search","project","platform"]) $("worker-"+name).disabled = value;
  }

  function clear() {
    expanded.clear(); busy(false);
    generation++; clearTimeout(timer); pending = null; accounts = [];
    $("worker-setup").hidden = $("worker-pair").hidden = true;
    $("worker-add").hidden = !state.workerManagement;
    $("worker-disabled").hidden = state.workerManagement;
    $("worker-local").hidden = true;
    for (const key of ["list","code","scope","host","fingerprint","platform","projects","feedback"]) $("worker-"+key).textContent = "";
    $("worker-project").value = "";
  }

  function render({devices, pending:pair, origin}) {
    if (pending && !pair) feedback(devices.some(d=>d.ID===pending.Device) ? "设备已绑定。" : "申请已结束。如需配对，请重新添加设备。");
    pending = pair;
    $("worker-local").hidden = !origin?.startsWith("http://");
    $("worker-pair").hidden = !pair;
    if (pair) $("worker-setup").hidden = true;
    $("worker-add").hidden = !!pair || !$("worker-setup").hidden;
    $("worker-code").textContent = pair?.Code || "";
    if (pair) {
      const {Scope:s, Hello:h} = pair;
      $("worker-scope").textContent = `账号 ${s.Account} · Space ${s.Space} · ${s.Repository} · 远程 Codex，允许传输源码、任务文本及调用模型和协作工具，授权 24 小时。`;
      $("worker-expiry").textContent = "申请到期时间 " + formatDate(pair.Expires);
      $("worker-instructions").hidden = !pair.Code;
      $("worker-command").textContent = "teamx-worker connect " + (origin || window.location.origin);
      $("worker-review").hidden = !pair.Device;
      $("worker-host").textContent = `${h.Host} · ${h.OS}/${h.Arch} · 并发 ${h.MaxWorkers}`;
      $("worker-fingerprint").textContent = pair.Device;
      $("worker-cancel").textContent = pair.Device ? "拒绝" : "取消配对";
    }
    const list = $("worker-list");
    list.replaceChildren();
    if (!devices.length && !pair && $("worker-setup").hidden) list.textContent = "尚未绑定设备。";
    for (const d of devices) list.append(deviceRow(d, !pair && $("worker-setup").hidden));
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

  function deviceRow(d, editable) {
    const row = node("article"), actions = node("div"), details = node("div");
    const name = d.Name || d.Host || d.ID.slice(0,12);
    const hints = [];
    if (!d.Online) hints.push(d.LastSync.startsWith("0001") ? "暂无在线记录。" : "上次在线 "+formatDate(d.LastSync)+"。");
    if (d.Revoked) hints.push("已解除绑定。请在原设备核对进程和执行结果，结清前保留占用。");
    else {
      if (!d.Authorized) hints.push("授权失效，请核对范围后续期。");
      else if (!d.Online) hints.push("请在原设备重新运行连接命令。");
      else if (!d.Ready) hints.push("预检尚未通过，请在设备运行 teamx-worker doctor 并重新连接。");
      if (d.Paused) hints.push("已暂停新派工。设备在线且通过预检后可恢复。");
    }
    row.append(node("strong", name+" · "+(d.Online ? "在线" : "离线")),
      node("small", `${d.OS || "未知系统"}/${d.Arch || "—"} · Codex · 占用 ${d.Used<0?"—":d.Used}/${d.Limit || "—"}`));
    if (hints.length) row.append(node("small", hints.join(" ")));
    const scope = d.Scope;
    const range = `账号 ${scope.Account} · Space ${scope.Space} · 仓库 ${scope.Repository}。允许远程 Codex 接收源码和任务文本，调用模型和协作工具。`;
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
    if (!editable || d.Revoked) return row;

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

  async function load(change,project) {
    if (!state.workerManagement) return;
    const g = ++generation;
    clearTimeout(timer);
    if (change) { busy(true); feedback("正在处理…"); }
    try {
      const data = await request("/v1/collaboration/workers", change && {...identity(),...change}, undefined, 55000);
      if (g!==generation) return;
      if (change) feedback(({revoke:"已解除绑定。请在原设备确认进程已退出，并核对未结清任务。",
        pause:"已暂停新派工，已绑定的任务继续执行。",resume:"已恢复派工。",renew:"已按原范围续期。",rename:"设备已重命名。"})[change.action] || "");
      render(data);
      if (project && !pending) await setup(project);
    } catch (err) {
      if (g===generation) feedback(err.message+" 将自动刷新设备状态。");
    } finally {
      if (g===generation) { busy(false); timer=setTimeout(()=>load(),pending ? 1500 : 5000); }
    }
  }

  async function setup(project) {
    clearTimeout(timer);
    $("worker-list").inert = true;
    const g=++generation;
    feedback("正在读取平台连接…");
    try {
      const options=await request("/v1/collaboration/options",identity());
      if (g!==generation) return;
      accounts=options.accounts;
      if (!accounts.length) throw Error("请先在设置中连接支持协作的仓库平台。");
      const select=$("worker-platform");
      select.replaceChildren();
      for (const a of accounts) {
        const item=document.createElement("option");
        item.value=a.id; item.textContent=a.name+" · "+a.url; select.append(item);
      }
      const workspace=project || options.workspace;
      if (workspace && accounts.some(a=>a.id===workspace.platform_id)) {
        select.value=workspace.platform_id;
        $("worker-project").value=workspace.project;
      }
      $("worker-add").hidden=true; $("worker-setup").hidden=false;
      feedback("");
    } catch (err) { if (g===generation) { feedback(err.message); timer=setTimeout(()=>load(),5000); } }
  }

  $("worker-add").addEventListener("click", ()=>setup());
  $("worker-back").addEventListener("click",()=>{clear();void load();});
  $("worker-platform").addEventListener("change",()=>{ $("worker-project").value=""; $("worker-projects").replaceChildren(); });
  $("worker-search").addEventListener("click",async()=>{
    const a=account(), g=generation, input=$("worker-project"), member=state.members[0];
    $("worker-search").disabled=true;
    feedback("正在查找仓库…");
    try {
      const page=await request("/v1/platform/"+encodeURIComponent(a.provider)+"/repositories",{...identity(),platform_id:a.id,platform_version:a.version,
        target:{mode:"inbox",agent_id:member?.agent_id,membership_id:member?.membership_id},query:input.value.trim()},undefined,35000);
      if (g!==generation || a!==account()) return;
      const choices=$("worker-projects"); choices.replaceChildren();
      for (const repo of page.repositories||[]) {
        const option=document.createElement("button");
        option.type="button"; option.textContent=repo.name;
        option.addEventListener("click",()=>{input.value=repo.name; choices.replaceChildren(); feedback("");});
        choices.append(option);
      }
      feedback(page.repositories?.length?(page.truncated?"结果不完整，请输入更具体的仓库名。":"请选择仓库。"):"没有匹配的仓库。");
    } catch(err) { if (g===generation && a===account()) feedback(err.message); }
    finally { if (g===generation) $("worker-search").disabled=false; }
  });
  $("worker-create").addEventListener("click",()=>{
    const a=account(), project=$("worker-project").value.trim();
    if (!project) return feedback("请填写仓库名。");
    $("worker-projects").replaceChildren();
    void load({action:"create",platform_id:a.id,platform_version:a.version,project});
  });
  $("worker-confirm").addEventListener("click",()=>void load({action:"confirm",id:pending.ID,device:pending.Device}));
  $("worker-cancel").addEventListener("click",()=>void load({action:"cancel",id:pending.ID}));
  return {load,clear};
}
