const byID = id => document.getElementById(id);

let grant;
async function control(action, options = {}) {
  const expected = grant;
  const {id: windowId} = await chrome.windows.getCurrent();
  // On macOS the toolbar popup can have focus while its owning window
  // reports focused=false. Only attest focus for this window's own popup.
  if (action === "start") {
    options.focusedPopup = document.hasFocus() && chrome.extension.getViews({type:"popup", windowId}).includes(window);
  }
  const state = await chrome.runtime.sendMessage({action, windowId, grant:expected, ...options});
  if (state.pending && (grant !== state.grant || byID("site").value !== state.pending)) {
    byID("write").checked = byID("download").checked = false;
    byID("download").parentElement.hidden = !state.allowDownloads;
    byID("requested").textContent = ({write:"申请读取、输入和点击", download:"申请读取和下载", write_download:"申请读取、输入、点击和下载"})[state.access] || "申请只读访问";
    byID("duration").disabled = false;
    byID("duration").value = String(state.minutes || 0);
    showDuration();
  }
  grant = state.grant;
  byID("connect").hidden = !!state.site || state.waiting;
  byID("member").hidden = !state.request;
  const [label, identity] = (state.request || "").split("\n");
  const details = byID("request-details");
  if (byID("identity").textContent !== (identity || "")) details.open = false;
  details.hidden = !identity;
  details.querySelector("summary").textContent = label;
  byID("identity").textContent = identity || "";
  byID("request-label").textContent = identity ? "" : label;
  byID("site").value = state.pending || "";
  if (!state.pending) { byID("write").checked = false; byID("download").checked = false; }
  byID("grant").hidden = !state.pending;
  byID("actions").hidden = !state.site;
  byID("pause").hidden = state.idle || state.paused;
  byID("resume").hidden = state.idle || !state.paused;
  const pending = state.incoming || state.pending;
  const status = byID("status");
  status.dataset.state = state.site ? "active" : pending ? "pending" : "idle";
  status.textContent = state.site ? (state.idle ? "等待下回合" : state.paused ? "已接手" : "已授权")
    : state.pending ? "待确认" : state.waiting ? "连接中" : state.incoming ? "有新请求" : "未授权";
  byID("intro").hidden = !!(state.site || state.pending);
  byID("intro").textContent = state.incoming ? "有任务申请使用浏览器。请先查看站点和权限。"
    : state.reason || "授权后，TeamX 会在本窗口新建后台标签页。";
  byID("active-site").textContent = state.site || "";
  byID("scope").textContent = [state.write ? "可读取、输入和点击" : "只读", state.download ? "可下载" : "",
    state.until ? "有效至 " + new Date(state.until).toLocaleTimeString() : "仅本回合"].filter(Boolean).join(" · ");
}

function showDuration() {
  const duration = byID("duration");
  if (byID("download").checked && !duration.disabled) {
    duration.dataset.previous = duration.value;
    duration.value = "0";
  } else if (!byID("download").checked && duration.disabled) {
    duration.value = duration.dataset.previous || "0";
  }
  duration.disabled = byID("download").checked;
  const limited = duration.disabled || duration.value === "0";
  byID("duration-hint").textContent = duration.disabled ? "勾选下载后，全部权限仅限本回合。" :
    limited ? "回合结束后需重新确认。" : "同一会话、成员、窗口和站点可复用。可随时撤销。";
  byID("approve").textContent = limited ? "授权本回合" : "授权 " + duration.selectedOptions[0].textContent;
}
byID("duration").onchange = byID("download").onchange = showDuration;
byID("connect").onclick = () => control("connect");
byID("deny").onclick = () => control("stop");
byID("grant").onsubmit = async event => {
  event.preventDefault();
  const expected = grant;
  const site = byID("site").value;
  const write = byID("write").checked;
  const download = byID("download").checked;
  const minutes = download ? 0 : Number(byID("duration").value);
  const permissions = {};
  if (download) permissions.permissions = ["downloads"];
  if (site.startsWith("https:")) permissions.origins = ["https://" + new URL(site).hostname + "/*"];
  if (Object.keys(permissions).length && !await chrome.permissions.request(permissions)) return control("permissionDenied", {grant:expected});
  // Chrome's site permission dialog may briefly retain focus after approval.
  for (let i = 0; i < 10 && !document.hasFocus() && grant === expected; i++) {
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  control("start", {site, write, download, minutes, grant:expected});
};
for (const action of ["pause", "resume", "stop"]) {
  byID(action).onclick = () => control(action);
}
chrome.runtime.onMessage.addListener(message => {
  if (message.action === "refresh") control("status");
});
await control("status");
