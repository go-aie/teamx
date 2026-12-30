import { placeMemberPopover } from "../member-model-picker.mjs";
import { randomUUID } from "../random-id.mjs";
import { renderBrowserSetup, macStatus, changeMac, authorizeMac } from "./local-computer.mjs";

export function createMemberComputer({env, runtime, current}) {
  const {request, window} = env;
  const {$, state} = runtime;
  let view, value, saving, reading, error = "", draft, timer;
  const target = data => data.target === "local" && ["browser","full"].includes(data.access) ? data.access : data.target || (data.computer_enabled ? "aio" : "off");
  const trigger = $("member-target"), menu = $("member-target-menu");
  const names = {off:"未启用", aio:"Agent 的电脑", browser:"我的 Mac · 仅浏览器", local:"我的 Mac", full:"我的 Mac · 完整电脑"};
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
    if (choice !== "off") $("member-target-icon").setAttribute("href", "#computer-"+(["browser","full"].includes(choice)?"local":choice)+"-icon");
    option("browser").hidden = !local?.browser && selected !== "browser";
    option("browser").disabled = !local?.browser;
    option("local").hidden = (!local || local.browser && local.combined) && selected !== "local";
 option("full").hidden = !local?.combined && selected !== "full";
 option("full").disabled = !local?.combined;
    $("member-browser-help").hidden = !["browser","full"].includes(choice) || !local || selected === choice && !!local.browser_connected && !local.browser_update;
    if (local) renderBrowserSetup(local, $("member-browser-install"), $("member-browser-state"));
    $("member-browser-install").disabled = busy;
    option("local").disabled = !local;
    $("member-local-description").textContent = local ? local.name+(local.browser ? " · 仅桌面，未连接浏览器" : " · 每回合需确认") : "这台 Mac 暂不可用";
    $("member-local-enable").hidden = !local || local.enabled;
    $("member-local-check").hidden = !local?.enabled;
    $("member-target-actions").hidden = !switching;
    $("member-target-save").disabled = busy || !switching || ["browser","full"].includes(choice) && (!local?.browser_connected || local.browser_update) || choice === "local" && !local?.enabled;
    $("member-target-save").textContent = choice === "browser" && !local?.enabled ? "启用仅浏览器并切换" : "确认切换";
    const onMac = ["local","browser","full"].includes(selected) && local?.enabled;
    const stopped = local?.reason === "stopped";
    const unknown = local?.outcome_unknown || local?.reason === "recovery_required";
    $("member-local-stop").hidden = !onMac || stopped;
    const recover = onMac && (stopped || unknown);
    $("member-computer-alert").hidden = !recover;
    $("member-local-recover").disabled = recovering === view;
    $("member-local-recover").hidden = !recover;
    $("member-local-warning").textContent = unknown ? "上次操作结果未知，请勿重复操作。" : "本机访问已停止。";
    let label = "";
    if (choice === "browser") {
      if (!recover) label = selected === "browser" ? macStatus(local) : "无需辅助功能或屏幕录制。仅在授权窗口中新建工作页。";
    } else if (choice === "local" || choice === "full") {
 if (choice === "full") label = !local?.combined ? "完整电脑组合尚未开放，请选择仅浏览器或仅桌面。" : "网页使用专属工作页；桌面应用另行在 Mac 确认，可操作浏览器窗口。";
      if (!recover && (!local?.available || local.reason)) label += macStatus(local);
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
        if (draft && value && saving !== v && (data.computer_settings_version !== value.computer_settings_version || data.local?.version !== value.local?.version || draft === "local" && !data.local?.enabled)) {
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
      else if (view===v && current(v) && value && (value.status !== "completed" || ["local","browser","full"].includes(draft || target(value)))) timer=window.setTimeout?.(refresh,2000);
    }
  }
  async function save(choice) {
    const v=view;
    if (!v || !value || saving === v || !current(v)) return;
    const operation_id=randomUUID(window.crypto || globalThis.crypto).replaceAll("-","");
    const input={room_id:v.room_id,room_instance:v.room_instance,agent_id:v.agent_id,membership_id:v.membership_id,
      service_epoch:v.epoch || state.info?.service_epoch,caller:{kind:"human",id:state.operator},
      expected_version:value.computer_settings_version,operation_id,enabled:choice==="aio"};
    if (value.target || value.local) input.target=["browser","full"].includes(choice)?"local":choice;
    if (input.target==="local") input.device_id="mac";
    if (["browser","full"].includes(choice)) input.access=choice;
    if (value.local?.browser) input.expected_grant_version=value.local.version;
    const snapshot = {installation_id:value.installation_id,local:value.local,service_epoch:input.service_epoch};
    v.computerOperation=operation_id; v.computerExpected=input.expected_version; v.computerRequested=choice;
    saving=v; error=""; draft=undefined; render();
    try {
      if (choice==="browser" && !snapshot.local.enabled) {
        const local=await changeMac(request,state.operator,snapshot,"enable_browser");
        if (!local.enabled || !local.browser_only || view!==v || !current(v)) return;
        input.expected_grant_version=local.version;
      }
      await request("/v1/members/computer",input);
    }
    catch(e) {if (view===v && current(v)) error=e.code==="conflict" ? "设置已变化，已刷新当前状态。" : `保存未确认：${e.message}。正在核对原操作。`;}
    finally {if (saving===v) saving=undefined; await refresh(true); render();}
  }
  function choose(key) {
    close(true);
    if (trigger.disabled || !view || !current(view) || !value) return;
    if (["local","full"].includes(key) && (!value.local?.enabled || value.local.browser_only)) {
      const v = view;
      if (!value.local) return;
      const data = {installation_id:value.installation_id, local:value.local, service_epoch:v.epoch};
      const version = value.computer_settings_version;
      authorizeMac({request, runtime, data, active:() => view === v && current(v),
        done(local) {
          error = local ? "" : "请核对最新的本机访问状态。";
          if (local && value.computer_settings_version === version) {
            value.local = local;
            draft = key;
          }
          render();
          void refresh(true);
        }
      });
      return;
    }
    draft = key === target(value) ? undefined : key;
    if (["browser","full"].includes(draft)) void refresh(true);
    error = "";
    render();
  }
  async function macAction(action) {
    const v = view;
    if (!v || !current(v) || !value?.local || !value.local.enabled && action!=="install_browser") return;
    const recover = action === "recover";
    if (recover) recovering = v;
    error = "";
    render();
    try {
      const data = {installation_id:value.installation_id, local:value.local, service_epoch:v.epoch};
      await changeMac(request, state.operator, data, action);
    } catch {
      if (v === view) error = action==="install_browser" ? "安装未确认，请检查本机安装包和 Chrome 注册文件。" : recover ? "恢复未确认，请核对 Mac 上的程序、键鼠和操作结果。" : "停止未确认，请立即使用 Mac 常驻窗口停止。";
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
    $("member-browser-install").addEventListener("click", () => macAction("install_browser"));
    $("member-local-stop").addEventListener("click", () => macAction("stop"));
    $("member-local-recover").addEventListener("click", () => macAction("recover"));
  }
  return {mount,open,refresh};
}
