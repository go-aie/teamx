// Shared by first use and online editing.
export function setModelKeyVisible($, visible) {
  const toggle = $("toggle-key");
  $("api-key").type = visible ? "text" : "password";
  toggle.setAttribute("aria-label", visible ? "隐藏 API Key" : "显示 API Key");
  toggle.setAttribute("aria-pressed", String(visible));
}
export function modelAddress(value = "") {
  return value.trim().replace(/\/$/, "");
}
export function bindModelKeyField($) {
  $("toggle-key").addEventListener("click", () => setModelKeyVisible($, $("api-key").type !== "text"));
  return function setKeyReuse(reuse, defaults, keyHint = "密钥保存在运行 TeamX 的设备上。") {
    $("api-key").hidden = reuse; $("api-key").required = !reuse;
    $("key-input").hidden = reuse; setModelKeyVisible($, false);
    if (reuse) $("api-key").value = "";
    $("key-state").textContent = reuse ? "密钥已配置，本次验证将复用。" : keyHint;
    const link = $("key-link");
    link.hidden = reuse || !defaults?.api_key_url || !defaults.base_url || modelAddress($("base-url").value) !== modelAddress(defaults.base_url);
    if (link.hidden) link.removeAttribute("href");
    else link.href = defaults.api_key_url;
  };
}

export function matchesModelRouting(model, routing) {
  return !!routing && model.protocol === routing.protocol && model.model_id === routing.model_id &&
    modelAddress(model.base_url) === routing.base_url;
}

export function bindModelRouting($, Option, capability, {onPreset, original, canChoose = () => true}) {
  const select = $("auto-profile"), shortcut = $("model-route");
  function originalModel(routing) {
    const model = original?.();
    if (!model?.model_id || model.model_id === routing.model_id) return;
    if (model.protocol === routing.protocol && modelAddress(model.base_url) === routing.base_url) return model;
  }
  shortcut.addEventListener("click", () => {
    const routing = capability();
    if (!routing || shortcut.hidden) return;
    const current = modelTarget($);
    const restore = matchesModelRouting(current, routing) && originalModel(routing);
    const target = restore || routing;
    if (current.protocol !== target.protocol || modelAddress(current.base_url) !== modelAddress(target.base_url)) {
      $("api-key").value = "";
    }
    $("protocol").value = target.protocol;
    $("base-url").value = target.base_url;
    $("model-id").value = target.model_id;
    sync(restore ? "" : routing.initial_profile);
    syncModelProtocol($);
    onPreset();
    (restore ? $("model-id") : select).focus();
  });
  // A saved or restored unsupported value needs an explicit decision. Only
  // discard a valid choice when the user edits its matching connection.
  function sync(value = select.value, targetChanged = false) {
    const routing = capability();
    const matches = matchesModelRouting(modelTarget($), routing);
    const profiles = matches ? routing.profiles : [];
    if (targetChanged && !matches && routing?.profiles.some(p => p.value === value)) value = "";
    const unavailable = !!value && !profiles.some(p => p.value === value);
    const offered = canChoose() && !unavailable && routing?.display_name &&
      routing.initial_profile && routing.profiles.some(p => p.value === routing.initial_profile);
    shortcut.hidden = !offered || (matches && !originalModel(routing));
    shortcut.textContent = shortcut.hidden ? "" : matches ? "恢复默认模型" : "使用 " + routing.display_name;
    $("auto-profile-field").hidden = !matches && !value;
    if (!matches && !value) {
      select.replaceChildren();
      select.value = "";
      return true;
    }
    const choices = [new Option("不指定", ""), ...profiles.map(p => new Option(p.description ? p.label + " · " + p.description : p.label, p.value))];
    if (unavailable) choices.push(new Option(value + "（不可用）", value));
    select.replaceChildren(...choices);
    select.value = value;
    const help = $("auto-profile-help");
    if (unavailable) {
      help.textContent = profiles.length
        ? "当前版本不支持原档位。请改选可用档位，或选择「不指定」清除。"
        : "当前版本或连接不支持原档位。选择「不指定」清除档位后才能保存。";
    } else if (routing.display_name) {
      help.textContent = [routing.display_name, value ? routing.description : "未指定档位，沿用原请求。"].filter(Boolean).join(" · ");
    } else {
      help.textContent = "不指定时沿用原请求。选档后，网关可在每轮重新选择模型。账号是否支持所选档位，以验证结果为准。";
    }
    return !unavailable;
  }
  for (const id of ["base-url", "model-id", "protocol"]) {
    for (const event of ["input", "change"]) $(id).addEventListener(event, () => sync(select.value, true));
  }
  select.addEventListener("change", () => sync());
  return sync;
}

function modelTarget($) {
  return {protocol:$("protocol").value, base_url:$("base-url").value.trim(), model_id:$("model-id").value.trim()};
}

// Preserve omission versus explicit false in optional model parameters.
export function fillModelParameters($, model = {}, syncRouting) {
  $("protocol").value = model.protocol || "openai-completions";
  for (const [id, key] of [["base-url","base_url"],["model-id","model_id"],["context-window","context_window"],["max-tokens","max_tokens"],["reasoning-effort","reasoning_effort"]]) $(id).value = model[key] || "";
  $("input-modalities").value = (model.input_modalities || []).join(",");
  $("developer-role").value = model.compat?.supports_developer_role === undefined ? "" : String(model.compat.supports_developer_role);
  syncRouting?.(model.auto_profile || "");
  syncModelProtocol($);
}
export function syncModelProtocol($) {
  const completions = $("protocol").value === "openai-completions";
  $("protocol-help").textContent = completions ? "仅在服务商要求时修改。" : "请确认接口支持 DeepSeek Messages。";
  $("base-url").placeholder = completions ? "例如 https://api.example.com/v1" : "留空使用默认地址";
  $("developer-compat").hidden = !completions;
  $("protocol-note").hidden = completions;
  if (!completions) $("developer-role").value = "";
  const deepseek = $("protocol").value === "deepseek-messages" || $("model-id").value.trim().toLowerCase().startsWith("deepseek-");
  for (const option of $("reasoning-effort").options || []) option.disabled = deepseek && ["minimal", "medium", "xhigh"].includes(option.value);
}
export function readModelParameters($) {
  const model = modelTarget($);
  if ($("auto-profile").value) model.auto_profile = $("auto-profile").value;
  if ($("input-modalities").value) model.input_modalities = $("input-modalities").value.split(",");
  if ($("context-window").value) model.context_window = Number($("context-window").value);
  if ($("max-tokens").value) model.max_tokens = Number($("max-tokens").value);
  if ($("reasoning-effort").value) model.reasoning_effort = $("reasoning-effort").value;
  if (model.protocol === "openai-completions" && $("developer-role").value) model.compat = {supports_developer_role:$("developer-role").value === "true"};
  return model;
}

// Explicit allowlist: API keys and arbitrary form fields never enter a draft.
export const modelDraftFields = ["protocol", "base-url", "model-id", "auto-profile", "input-modalities", "context-window", "max-tokens", "reasoning-effort", "developer-role"];
export function snapshotModelFields($) {
  const fields = Object.fromEntries(modelDraftFields.map(id => [id, $(id).value]));
  try {
    const url = new URL(fields["base-url"]);
    if (url.username || url.password || url.search || url.hash) fields["base-url"] = "";
  } catch { if (/[?#@]/.test(fields["base-url"])) fields["base-url"] = ""; }
  return fields;
}
export function restoreModelFields($, fields, syncRouting) {
  for (const id of modelDraftFields) if (id !== "auto-profile" && typeof fields?.[id] === "string") $(id).value = fields[id];
  syncRouting(typeof fields?.["auto-profile"] === "string" ? fields["auto-profile"] : $("auto-profile").value);
  syncModelProtocol($);
}
