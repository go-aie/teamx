import { randomUUID } from "../random-id.mjs";
import { macStatus, changeMac } from "./local-computer.mjs";

export function createMemberComputer({env, runtime, current}) {
  const {request, window} = env;
  const {$, state} = runtime;
  let view, value, saving, reading, error = "", draft, timer;
  const target = data => data.target || (data.computer_enabled ? "aio" : "off");
  function render() {
    if (!$("member-computer")) return;
    $("member-computer").hidden = !view || !value;
    if (!view || !value) return;
    const busy = saving === view || !!value.operation_id && value.status !== "completed";
    const selected = target(value);
    const picker = !!value.local || selected === "local";
    $("member-computer-legacy").hidden = picker;
    $("member-target-row").hidden = !picker;
    $("member-computer-enabled").checked = saving === view ? view.computerRequested === "aio" : selected === "aio";
    $("member-computer-enabled").disabled = busy;
    const choice = draft || selected;
    $("member-target").value = choice;
    $("member-target").disabled = busy;
    $("member-local-option").disabled = !value.local?.enabled;
    $("member-target-save").disabled = busy || choice === selected || choice === "local" && !value.local?.enabled;
    $("member-local-stop").hidden = selected !== "local" || !value.local?.enabled || value.local.reason === "stopped";
    let label = "关闭后保留登录状态和文件";
    if (choice === "local") {
      label = macStatus(value.local);
      if (view.computerModel !== "deepseek-v4.1-flash-1017") label += " 仅支持已启用图片的 deepseek-v4.1-flash-1017，请核对成员模型。";
    } else if (choice === "aio") {
      label = value.global_enabled ? "已启用，在右侧“电脑”中观看或接管独立屏幕" : "等待全局电脑连接启用";
    } else if (picker && !value.local?.enabled) {
      label = "在「设置 → 电脑」启用本机访问后可选择我的 Mac。";
    }
    if (choice !== selected) label = "保存后从新会话生效，任务和登录状态不会迁移。" + (choice === "local" ? label : "");
    $("member-computer-status").textContent = error || (value.status !== "completed" ? value.message || "正在应用电脑设置…" : label);
  }
  function open(v) {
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
        if (draft && value && data.computer_settings_version !== value.computer_settings_version && saving !== v) {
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
  function mount() {
    $("member-computer-enabled")?.addEventListener("change",()=>save($("member-computer-enabled").checked?"aio":"off"));
    $("member-target")?.addEventListener("change",()=>{draft=$("member-target").value; error=""; render();});
    $("member-target-save")?.addEventListener("click",()=>save($("member-target").value));
    $("member-local-stop")?.addEventListener("click",async()=>{
      const v=view;
      try {
        if (!v || !current(v)) return;
        const data={installation_id:value.installation_id,local:value.local,service_epoch:v.epoch};
        await changeMac(request,state.operator,data,"stop");
      } catch {if (v===view) error="停止未确认，请立即使用 Mac 常驻窗口停止。";}
      await refresh();
    });
  }
  return {mount,open,refresh};
}
