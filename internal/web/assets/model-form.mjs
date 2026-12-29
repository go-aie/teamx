// Shared by first use and online editing.
export function setModelKeyVisible($, visible) {
  const toggle = $("toggle-key");
  $("api-key").type = visible ? "text" : "password";
  toggle.title = visible ? "隐藏 API Key" : "显示 API Key";
  toggle.setAttribute("aria-label", toggle.title);
  toggle.setAttribute("aria-pressed", String(visible));
}
// The login method is deployment-wide. Look it up only when the link could be useful.
export function bindModelKeyField($, request) {
  $("toggle-key").addEventListener("click", () => setModelKeyVisible($, $("api-key").type !== "text"));
  let openCSG;
  function updateLink() {
    const gateway = $("base-url").value.trim().replace(/\/$/, "") === "https://ai.space.opencsg.com/v1";
    const eligible = gateway && $("protocol").value === "openai-completions" && !$("key-input").hidden;
    $("key-link").hidden = !(eligible && openCSG);
    if (eligible && openCSG === undefined) {
      openCSG = false;
      request("/v1/access/method").then(method => {
        openCSG = method.method === "external" && method.provider === "opencsg";
        updateLink();
      }).catch(() => { /* Optional guidance must not block manual setup. */ });
    }
  }
  $("base-url").addEventListener("input", updateLink);
  $("base-url").addEventListener("change", updateLink);
  $("protocol").addEventListener("change", updateLink);
  return function setKeyReuse(reuse) {
    $("api-key").hidden = reuse; $("api-key").required = !reuse;
    $("key-input").hidden = reuse; setModelKeyVisible($, false);
    if (reuse) $("api-key").value = "";
    $("key-state").textContent = reuse ? "密钥已配置，本次验证将复用。" : "密钥保存在运行 TeamX 的设备上。";
    updateLink();
  };
}

// Preserve omission versus explicit false in optional model parameters.
export function fillModelParameters($, model = {}) {
  $("protocol").value = model.protocol || "openai-completions";
  for (const [id, key] of [["base-url","base_url"],["model-id","model_id"],["context-window","context_window"],["max-tokens","max_tokens"],["reasoning-effort","reasoning_effort"]]) $(id).value = model[key] || "";
  $("input-modalities").value = (model.input_modalities || []).join(",");
  $("developer-role").value = model.compat?.supports_developer_role === undefined ? "" : String(model.compat.supports_developer_role);
  syncModelProtocol($);
}
export function syncModelProtocol($) {
  const completions = $("protocol").value === "openai-completions";
  $("protocol-help").textContent = completions ? "使用 OpenAI 兼容接口时，保留默认选项。" : "请确认接口支持 DeepSeek Messages。";
  $("base-url").placeholder = completions ? "例如 https://api.example.com/v1" : "留空使用默认地址";
  $("developer-compat").hidden = !completions;
  $("protocol-note").hidden = completions;
  if (!completions) $("developer-role").value = "";
  const deepseek = $("protocol").value === "deepseek-messages" || $("model-id").value.trim().toLowerCase().startsWith("deepseek-");
  for (const option of $("reasoning-effort").options || []) option.disabled = deepseek && ["minimal", "medium", "xhigh"].includes(option.value);
  $("reasoning-help").hidden = !deepseek;
  $("reasoning-help").textContent = deepseek ? "DeepSeek 模型支持默认、off、low、high 和 max；不支持 minimal、medium 或 xhigh。" : "";
}
export function readModelParameters($) {
  const model = {protocol:$("protocol").value, base_url:$("base-url").value.trim(), model_id:$("model-id").value.trim()};
  if ($("input-modalities").value) model.input_modalities = $("input-modalities").value.split(",");
  if ($("context-window").value) model.context_window = Number($("context-window").value);
  if ($("max-tokens").value) model.max_tokens = Number($("max-tokens").value);
  if ($("reasoning-effort").value) model.reasoning_effort = $("reasoning-effort").value;
  if (model.protocol === "openai-completions" && $("developer-role").value) model.compat = {supports_developer_role:$("developer-role").value === "true"};
  return model;
}

// Explicit allowlist: API keys and arbitrary form fields never enter a draft.
export const modelDraftFields = ["protocol", "base-url", "model-id", "input-modalities", "context-window", "max-tokens", "reasoning-effort", "developer-role"];
export function snapshotModelFields($) {
  const fields = Object.fromEntries(modelDraftFields.map(id => [id, $(id).value]));
  try {
    const url = new URL(fields["base-url"]);
    if (url.username || url.password || url.search || url.hash) fields["base-url"] = "";
  } catch { if (/[?#@]/.test(fields["base-url"])) fields["base-url"] = ""; }
  return fields;
}
export function restoreModelFields($, fields) {
  for (const id of modelDraftFields) if (typeof fields?.[id] === "string") $(id).value = fields[id];
  syncModelProtocol($);
}
