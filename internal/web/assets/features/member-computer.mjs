import { placeMemberPopover } from "../member-model-picker.mjs";
import { randomUUID } from "../random-id.mjs";
import { macStatus, changeMac, authorizeMac } from "./local-computer.mjs";

export function createMemberComputer({env, runtime, current}) {
  const {request, window} = env;
  const {$, state} = runtime;
  let view, value, saving, reading, error = "", draft, timer;
  const target = data => data.target || (data.computer_enabled ? "aio" : "off");
  const trigger = $("member-target"), menu = $("member-target-menu");
  const names = {off:"关闭", aio:"Agent 的电脑", local:"我的 Mac"};
  const option = key => $("member-"+key+"-option");
  let opened = false, recovering;
  function position() {
    if (!opened) return;
    if (!trigger.getClientRects().length) return close();
    placeMemberPopover(window, menu, trigger, 306);
  }
  function close(focus = false) {
    if (!opened) return;
    opened = false;
    menu.hidePopover?.();
    menu.hidden = true;
    trigger.setAttribute("aria-expanded", "false");
    if (focus) trigger.focus();
  }
  function render() {
    $("member-computer").hidden = !view || !value;
    if (!view || !value) return;
    const {local} = value;
    const busy = saving === view || recovering === view || !!value.operation_id && value.status !== "completed";
    const selected = target(value);
    const choice = draft || (saving === view ? view.computerRequested : selected);
    const switching = !!draft && choice !== selected;
    trigger.disabled = busy;
    if (busy) close();
    $("member-target-summary").textContent = names[choice];
    trigger.setAttribute("aria-label", "选择电脑，"+(switching ? "待切换为" : "当前为")+names[choice]);
    for (const key of Object.keys(names)) option(key).setAttribute("aria-checked", String(key === choice));
    trigger.dataset.target = choice;
    if (choice !== "off") $("member-target-icon").setAttribute("href", "#computer-"+choice+"-icon");
    option("local").hidden = !local && selected !== "local";
    option("local").disabled = !local;
    $("member-local-description").textContent = local ? local.name+" · 每回合需确认" : "这台 Mac 暂不可用";
    $("member-local-enable").hidden = !local || local.enabled;
    $("member-local-check").hidden = !local?.enabled;
    $("member-target-actions").hidden = !switching;
    $("member-target-save").disabled = busy || !switching || choice === "local" && !local?.enabled;
    const onMac = selected === "local" && local?.enabled;
    const stopped = local?.reason === "stopped";
    const unknown = local?.outcome_unknown || local?.reason === "recovery_required";
    $("member-local-stop").hidden = !onMac || stopped;
    const recover = onMac && (stopped || unknown);
    $("member-computer-alert").hidden = !recover;
    $("member-local-recover").disabled = recovering === view;
    $("member-local-recover").hidden = !recover;
    $("member-local-warning").textContent = unknown ? "上次操作结果未知，请勿重复操作。" : "本机访问已停止。";
    let label = "";
    if (choice === "local") {
      if (!recover && (!local?.available || local.reason)) label = macStatus(local);
      if (view.computerModel && view.computerModel !== "deepseek-v4.1-flash-1017") label += " 仅支持已启用图片的 deepseek-v4.1-flash-1017，请核对成员模型。";
    } else if (choice === "aio" && !value.global_enabled) label = "等待全局电脑连接启用";
    if (saving === view || value.status !== "completed") label = value.message || "正在应用电脑设置…";
    if (recovering === view) label = "请在 Mac 上核对旧程序已退出、键鼠已释放及实际结果，再确认恢复。";
    $("member-computer-status").textContent = error || label;
    $("member-computer-status").hidden = !error && !label;
    position();
  }
  function open(v) {
    close();
    view=v; value=draft=undefined; error=""; render(); void refresh();
  }
  async function refresh(force = false) {
    const v=view;
    if (!v || !current(v)) return;
    if (reading === v) {
      if (force) v.refreshComputer = true;
      return;
    }
    reading=v;
    window.clearTimeout?.(timer);
    try {
      const q = new URLSearchParams({room_id:v.room_id,room_instance:v.room_instance,agent_id:v.agent_id,membership_id:v.membership_id});
      const data=await request(`/v1/members/computer?${q}`);
      if (view===v && current(v)) {
        if (draft && value && saving !== v && (data.computer_settings_version !== value.computer_settings_version || draft === "local" && !data.local?.enabled)) {
          draft=undefined; error="设置已变化，已刷新当前状态。";
        }
        value=data;
        if (v.computerOperation && (data.operation_id === v.computerOperation || data.computer_settings_version > v.computerExpected && target(data) === v.computerRequested)) {
          error=""; draft=undefined; v.computerOperation=undefined;
        }
        render();
      }
    } catch { /* Optional capability on older servers. */ }
    finally {
      if (reading===v) reading=undefined;
      if (view===v && v.refreshComputer) {v.refreshComputer=false; void refresh();}
      else if (view===v && current(v) && value && (value.status !== "completed" || target(value)==="local")) timer=window.setTimeout?.(refresh,2000);
    }
  }
  async function save(choice) {
    const v=view;
    if (!v || !value || saving === v || !current(v)) return;
    const operation_id=randomUUID(window.crypto || globalThis.crypto).replaceAll("-","");
    const input={room_id:v.room_id,room_instance:v.room_instance,agent_id:v.agent_id,membership_id:v.membership_id,
      service_epoch:v.epoch || state.info?.service_epoch,caller:{kind:"human",id:state.operator},
      expected_version:value.computer_settings_version,operation_id,enabled:choice==="aio"};
    if (value.target || value.local) input.target=choice;
    if (choice==="local") input.device_id="mac";
    v.computerOperation=operation_id; v.computerExpected=input.expected_version; v.computerRequested=choice;
    saving=v; error=""; draft=undefined; render();
    try {await request("/v1/members/computer",input);}
    catch(e) {if (view===v && current(v)) error=e.code==="conflict" ? "设置已变化，已刷新当前状态。" : `保存未确认：${e.message}。正在核对原操作。`;}
    finally {if (saving===v) saving=undefined; await refresh(true); render();}
  }
  function choose(key) {
    close(true);
    if (trigger.disabled || !view || !current(view) || !value) return;
    if (key === "local" && !value.local?.enabled) {
      const v = view;
      if (!value.local) return;
      const data = {installation_id:value.installation_id, local:value.local, service_epoch:v.epoch};
      const version = value.computer_settings_version;
      authorizeMac({request, runtime, data, active:() => view === v && current(v),
        done(local) {
          error = local ? "" : "请核对最新的本机访问状态。";
          if (local && value.computer_settings_version === version) {
            value.local = local;
            draft = "local";
          }
          render();
          void refresh(true);
        }
      });
      return;
    }
    draft = key === target(value) ? undefined : key;
    error = "";
    render();
  }
  async function macAction(action) {
    const v = view;
    if (!v || !current(v) || !value?.local?.enabled) return;
    const recover = action === "recover";
    if (recover) recovering = v;
    error = "";
    render();
    try {
      const data = {installation_id:value.installation_id, local:value.local, service_epoch:v.epoch};
      await changeMac(request, state.operator, data, action);
    } catch {
      if (v === view) error = recover ? "恢复未确认，请核对 Mac 上的程序、键鼠和操作结果。" : "停止未确认，请立即使用 Mac 常驻窗口停止。";
    } finally {
      if (recover && recovering === v) recovering = undefined;
      if (view === v && current(v)) { await refresh(true); render(); }
    }
  }
  function mount() {
    const document = env.document || window.document;
    trigger.addEventListener("click", () => {
      if (opened) return close();
      if (!value || trigger.disabled) return;
      opened = true;
      menu.hidden = false;
      trigger.setAttribute("aria-expanded","true");
      menu.showPopover?.();
      position();
      const selected = option(draft || target(value));
      (selected.disabled ? option("off") : selected).focus({preventScroll:true});
    });
    for (const key of Object.keys(names)) option(key).addEventListener("click", () => choose(key));
    menu.addEventListener("keydown", event => {
      if (!["ArrowDown","ArrowUp","Home","End"].includes(event.key)) return;
      event.preventDefault();
      const items = Object.keys(names).map(option).filter(item => !item.hidden && !item.disabled);
      const next = items.indexOf(document.activeElement) + (event.key === "ArrowDown" ? 1 : -1);
      items[event.key === "Home" ? 0 : event.key === "End" ? items.length-1 : (next+items.length)%items.length].focus();
    });
    const dismiss = event => {
      if (opened && !menu.contains(event.target) && !trigger.contains(event.target)) close();
    };
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("focusin", dismiss);
    window.addEventListener("keydown", event => {
      if (opened && event.key === "Escape") { event.preventDefault(); event.stopPropagation(); close(true); }
    },true);
    window.addEventListener("resize",position);
    document.addEventListener("scroll",position,true);
    $("activity-dialog").addEventListener("close", () => close());
    $("member-target-cancel").addEventListener("click", () => { draft = undefined; render(); trigger.focus(); });
    $("member-target-save").addEventListener("click", () => { if (draft) return save(draft); });
    $("member-local-stop").addEventListener("click", () => macAction("stop"));
    $("member-local-recover").addEventListener("click", () => macAction("recover"));
  }
  return {mount,open,refresh};
}
