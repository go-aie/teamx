export function createWorkerSettings({env, runtime, roomsUI, formatDate}) {
  const {request, document, window, setTimeout, clearTimeout} = env;
  const {$, state} = runtime;
  let generation = 0, timer, pending, accounts = [];
  const feedback = text => { $("worker-feedback").textContent = text; };
  const account = () => accounts.find(a => a.id === $("worker-platform").value);
  function identity() {
    const room = roomsUI.selectedEntry();
    return {service_epoch:state.catalog.service_epoch, caller:{kind:"human", id:state.operator},
      room_id:room?.room_id, room_instance:room?.room_instance};
  }

  function busy(value) {
    for (const name of ["add","create","back","confirm","cancel","search","project","platform"]) $("worker-"+name).disabled = value;
  }

  function clear() {
    busy(false);
    generation++; clearTimeout(timer); pending = null; accounts = [];
    $("worker-setup").hidden = $("worker-pair").hidden = true;
    $("worker-add").hidden = false;
    for (const key of ["list","code","scope","host","fingerprint","platform","projects","feedback"]) $("worker-"+key).textContent = "";
    $("worker-project").value = "";
  }

  function render({devices, pending:pair, origin}) {
    if (pending && !pair) feedback(devices.some(d=>d.ID===pending.Device) ? "设备已绑定。" : "申请已结束。如需配对，请重新添加设备。");
    pending = pair;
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
    for (const d of devices) {
      const row = document.createElement("article"), title = document.createElement("strong"), info = document.createElement("small");
      title.textContent = `${d.Host || d.ID.slice(0,12)} · ${d.Online ? "在线" : "离线"}`;
      const last = d.LastSync.startsWith("0001") ? "" : "上次在线 "+formatDate(d.LastSync)+"。";
      const hint = !d.Authorized ? "授权失效，请联系服务维护者。" : !d.Online ? last+"请在原设备重新运行连接命令。" :
        !d.Ready ? "预检尚未通过，请在设备运行 teamx-worker doctor。" : "";
      info.textContent = `${d.OS || "未知系统"}/${d.Arch || "—"} · Codex · 占用 ${d.Used<0?"—":d.Used}/${d.Limit || "—"}  ${hint}`;
      row.append(title,info); list.append(row);
    }
  }

  async function load(change) {
    const g = ++generation;
    clearTimeout(timer);
    if (change) { busy(true); feedback("正在处理…"); }
    try {
      const data = await request("/v1/workers", change && {...identity(),...change}, undefined, 55000);
      if (g!==generation) return;
      if (change) feedback("");
      render(data);
    } catch (err) {
      if (g===generation) feedback(err.message+" 将自动刷新申请状态。");
    } finally {
      if (g===generation) { busy(false); timer=setTimeout(()=>load(),pending ? 1500 : 5000); }
    }
  }

  async function setup() {
    clearTimeout(timer);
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
      if (options.workspace && accounts.some(a=>a.id===options.workspace.platform_id)) {
        select.value=options.workspace.platform_id;
        $("worker-project").value=options.workspace.project;
      }
      $("worker-add").hidden=true; $("worker-setup").hidden=false;
      feedback("");
    } catch (err) { if (g===generation) { feedback(err.message); timer=setTimeout(()=>load(),5000); } }
  }

  $("worker-add").addEventListener("click", setup);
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
