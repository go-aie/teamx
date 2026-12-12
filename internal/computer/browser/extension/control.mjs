const byID = id => document.getElementById(id);

let grant;
async function control(action, options = {}) {
  const expected = grant;
  const {id: windowId} = await chrome.windows.getCurrent();
  const state = await chrome.runtime.sendMessage({action, windowId, grant:expected, ...options});
  grant = state.grant;
  byID("connect").hidden = !!state.site || state.waiting;
  byID("member").textContent = state.request || "";
  byID("site").value = state.pending || "";
  if (!state.pending) { byID("write").checked = false; byID("download").checked = false; }
  byID("grant").hidden = !state.pending;
  byID("actions").hidden = !state.site;
  byID("pause").hidden = state.paused;
  byID("resume").hidden = !state.paused;
  byID("status").textContent = state.site
    ? [state.site, state.write ? "可读写" : "只读", state.download ? "下载工具已授权" : "下载工具未授权", state.paused ? "已接手" : "已授权"].join(" · ")
    : state.reason || "未授权";
}

byID("connect").onclick = () => control("connect");
byID("deny").onclick = () => control("stop");
byID("grant").onsubmit = async event => {
  event.preventDefault();
  const expected = grant;
  const site = byID("site").value;
  const write = byID("write").checked;
 const download = byID("download").checked;
  const permissions = {};
  if (download) permissions.permissions = ["downloads"];
  if (site.startsWith("https:")) permissions.origins = ["https://" + new URL(site).hostname + "/*"];
  if (Object.keys(permissions).length && !await chrome.permissions.request(permissions)) return control("stop", {grant:expected});
  control("start", {site, write, download, grant:expected});
};
for (const action of ["pause", "resume", "stop"]) {
  byID(action).onclick = () => control(action);
}
chrome.runtime.onMessage.addListener(message => {
  if (message.action === "refresh") control("status");
});
await control("status");
