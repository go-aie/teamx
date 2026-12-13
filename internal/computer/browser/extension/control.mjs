const byID = id => document.getElementById(id);

let grant;
async function control(action, options = {}) {
  const expected = grant;
  const {id: windowId} = await chrome.windows.getCurrent();
  const state = await chrome.runtime.sendMessage({action, windowId, grant:expected, ...options});
  if (state.pending && (grant !== state.grant || byID("site").value !== state.pending)) {
    byID("write").checked = byID("download").checked = false;
    byID("download").parentElement.hidden = !state.allowDownloads;
    byID("requested").textContent = ({write:"本回合申请输入和点击。", download:"本回合申请下载。", write_download:"本回合申请输入、点击和下载。"})[state.access] || "";
    byID("duration").disabled = false;
    byID("duration").value = String(state.minutes || 0);
    showDuration();
  }
  grant = state.grant;
  byID("connect").hidden = !!state.site || state.waiting;
  byID("member").textContent = state.request || "";
  byID("site").value = state.pending || "";
  if (!state.pending) { byID("write").checked = false; byID("download").checked = false; }
  byID("grant").hidden = !state.pending;
  byID("actions").hidden = !state.site;
  byID("pause").hidden = state.idle || state.paused;
  byID("resume").hidden = state.idle || !state.paused;
  byID("status").textContent = state.site
    ? [state.site, state.write ? "可读写" : "只读", state.download ? "下载工具已授权" : "下载工具未授权", state.idle ? "等待下回合" : state.paused ? "已接手" : "已授权",
      state.until ? "有效至 " + new Date(state.until).toLocaleTimeString() : "仅本回合"].join(" · ")
    : state.reason || "未授权";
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
    limited ? "回合结束后需重新确认。" : "同一会话的该成员可在此窗口按所选权限继续访问本站，无需逐回合确认。可随时撤销。";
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
  if (Object.keys(permissions).length && !await chrome.permissions.request(permissions)) return control("stop", {grant:expected});
  control("start", {site, write, download, minutes, grant:expected});
};
for (const action of ["pause", "resume", "stop"]) {
  byID(action).onclick = () => control(action);
}
chrome.runtime.onMessage.addListener(message => {
  if (message.action === "refresh") control("status");
});
await control("status");
