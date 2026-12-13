import {workPage} from "./page.mjs";

const worktab = "2";
const host = "com.teamx.worktab";
// Presence carries a boolean hint only. The user still selects the window.
let incoming = false;
function badge() {
  const pending = current ? !!current.pending : incoming;
  chrome.action.setBadgeText({text: pending ? "!" : ""});
  chrome.action.setTitle({title: pending ? "TeamX · 等待授权，请点击查看请求" : "TeamX"});
}
let presence;
function reportPresence() {
  if (presence) return;
  presence = chrome.runtime.connectNative(host + ".status");
  presence.postMessage({worktab});
  presence.onMessage.addListener(message => {
    incoming = message.pending === true;
    refresh();
  });
  presence.onDisconnect.addListener(() => {
    void chrome.runtime.lastError;
    presence = undefined;
    incoming = false;
    refresh();
    if (current?.until) stop(current);
  });
}
chrome.runtime.onInstalled.addListener(reportPresence);
chrome.runtime.onStartup.addListener(reportPresence);
reportPresence();

const permission = site => {
  const url = new URL(site);
  if (url.hostname.includes("*") || site !== url.origin || (url.protocol !== "https:" && !(url.protocol === "http:" && url.hostname === "127.0.0.1" && url.port))) throw Error();
  return {origins: [url.protocol + "//" + url.hostname + "/*"]};
};
let current;
let reason;
chrome.action.setBadgeBackgroundColor({color:"#A86400"});
badge();

function stop(turn, message = "已停止，请重新授权。") {
  if (!turn || current !== turn) return;
  clearTimeout(turn.timer);
  current = undefined;
  incoming = false;
  badge();
  reason = message;
  turn.abort?.abort();
 if (turn.downloadId !== undefined) chrome.downloads.cancel(turn.downloadId).catch(() => {});
 turn.port.disconnect();
  chrome.runtime.sendMessage({action: "refresh"}).catch(() => {});
}

function status() {
  if (!current) return {reason, incoming};
  const {site, write, download, paused, request, pending, grant, minutes, until, idle, access, allowDownloads} = current;
  return {site, write, download, paused, request, pending, grant, minutes, until, idle, access, allowDownloads,
    waiting: !site, reason: pending ? "请核对成员和站点。" : "等待本机请求…"};
}

function refresh() {
  badge();
  chrome.runtime.sendMessage({action:"refresh"}).catch(() => {});
}

function newTurn(port, windowId) {
  return {port, windowId, paused:false, grant:crypto.randomUUID(), seq:0, refs:new Set()};
}

function ready(turn) {
  turn.port.postMessage({event:"ready", worktab, grant:turn.grant, site:turn.site, write:turn.write, download:turn.download,
    ...(turn.until ? {minutes:turn.minutes} : {})});
  refresh();
}

async function receive(port, message) {
  const turn = current;
  if (!turn || turn.port !== port) return;
  try {
    if (turn.idle) {
      if (!message.reuse || !message.request || turn.identity !== message.identity || turn.site !== message.site ||
          !["", "read", "write"].includes(message.access) || (message.access === "write" && !turn.write)) throw Error();
      const win = await chrome.windows.get(turn.windowId);
      if (win.incognito || win.type !== "normal" || !await chrome.permissions.contains(permission(turn.site)) ||
          current !== turn || Date.now() >= turn.until) throw Error();
      current = {...newTurn(port,turn.windowId), request:message.request, site:turn.site, identity:turn.identity,
        write:turn.write, download:false, minutes:turn.minutes, until:turn.until, timer:turn.timer};
      ready(current);
      return;
    }
    if (turn.site) {
      if (message.event !== "finish") return dispatch(turn, message);
      if (!turn.until || turn.grant !== message.grant || turn.busy || turn.paused || !turn.documentId ||
          turn.download || Date.now() >= turn.until) throw Error();
      // Drop the complete tab/action state before acknowledging settlement.
      current = {idle:true, port, windowId:turn.windowId, identity:turn.identity, site:turn.site,
        write:turn.write, minutes:turn.minutes, until:turn.until, timer:turn.timer, request:turn.request,
        grant:crypto.randomUUID()};
      port.postMessage({event:"idle",grant:turn.grant});
      refresh();
      return;
    }
    if (turn.pending || !message.request || message.reuse) throw Error();
    permission(message.site);
    Object.assign(turn,{pending:message.site, request:message.request, identity:message.identity,
      minutes:message.identity && [30,120].includes(message.minutes) ? message.minutes : 0, access:message.access, allowDownloads:message.allowDownloads !== false});
    refresh();
  } catch { if (current?.port === port) stop(current); }
}

async function control({action, site, write, download, windowId, grant, minutes, focusedPopup}, sender) {
  if (action === "connect" && !current) {
    const port = chrome.runtime.connectNative(host);
    current = newTurn(port,windowId);
    port.onDisconnect.addListener(() => {
      void chrome.runtime.lastError;
      if (current?.port === port) stop(current, "当前没有可确认的请求。请在 TeamX 对话中重新发起任务，看到授权提示后再查看。");
    });
    port.onMessage.addListener(message => receive(port, message));
  } else if (action !== "status" && grant !== current?.grant) {
    return status();
  } else if (action === "permissionDenied" && current?.pending) {
    stop(current, "Chrome 未授予所需权限，网页未打开。");
  } else if (action === "start" && current?.pending && current.pending === site) {
    const turn = current;
    const win = await chrome.windows.get(windowId);
    let failure;
    if (win.incognito || win.type !== "normal" || turn.windowId !== windowId) {
      failure = "授权窗口不匹配，请在原来的普通窗口重新申请。";
    } else if (!win.focused && (sender.tab || focusedPopup !== true)) {
      failure = "授权窗口已失去焦点，请回到原窗口重新申请。";
    } else if (!await chrome.permissions.contains(permission(site))) {
      failure = "Chrome 未授予该站点的访问权限，网页未打开。";
    }
    if (turn !== current || turn.site) return status();
    if (failure) {
      stop(turn, failure);
      return status();
    }
    Object.assign(turn, {site, pending:undefined, write:write === true, download:turn.allowDownloads && download === true});
    if (turn.identity && presence && !turn.download && [30,120].includes(minutes)) {
      turn.minutes = minutes;
      turn.until = Date.now() + minutes * 60000;
      const port = turn.port;
      turn.timer = setTimeout(() => {
        if (current?.port === port) stop(current, "授权已到期。");
      }, minutes * 60000);
    }
    ready(turn);
  } else if (action === "stop") {
    stop(current);
  } else if (current?.site && !current.idle && (action === "pause" || action === "resume")) {
    if (current.busy) {
      stop(current, "已断开，操作结果需核对。");
    } else if (current.paused !== (action === "pause")) {
      current.paused = action === "pause";
      current.refs.clear();
      current.port.postMessage({event: action});
    }
  }
  return status();
}

chrome.runtime.onMessage.addListener((message, sender, reply) => {
  if (sender.id !== chrome.runtime.id || sender.url !== chrome.runtime.getURL("control.html")) return;
  reportPresence();
  control(message, sender).then(reply, () => reply({reason: "请重新连接并核对窗口和站点权限。"}));
  return true;
});

chrome.permissions.onRemoved.addListener(() => stop(current));
chrome.windows.onRemoved.addListener(id => {
  if (current?.windowId === id) stop(current);
});
function lost(id) {
  if (current?.tabId === id) stop(current);
}
chrome.tabs.onRemoved.addListener(lost);
chrome.tabs.onDetached.addListener(lost);
chrome.tabs.onReplaced.addListener((added, removed) => lost(removed));
chrome.tabs.onCreated.addListener(tab => {
  // A background window.open can report the active tab as its opener.
  // With no browsing-history permission, any additional tab is ambiguous.
  if (current?.tabId !== undefined && current.tabId !== tab.id) stop(current);
});
chrome.tabs.onUpdated.addListener((id, change) => {
  if (current?.tabId !== id) return;
  if (change.url && change.url !== current.url) return stop(current, "工作页跳转到了预期之外的地址，已停止。请核对页面。");
  if (change.discarded ||
      (current.documentId && change.status === "loading")) stop(current);
});

function check(turn) {
  if (turn !== current || turn.paused || turn.until && Date.now() >= turn.until) throw Error();
}

async function verify(turn) {
  const tab = await chrome.tabs.get(turn.tabId);
  if (tab.windowId !== turn.windowId || tab.discarded || tab.pendingUrl ||
      tab.status !== "complete" || tab.url !== turn.url) throw Error();
  check(turn);
}

async function open(turn, url) {
  check(turn);
  if (turn.tabId === undefined) {
    const tab = await chrome.tabs.create({windowId: turn.windowId, index: 2147483647, active: false, url});
    if (tab.active || tab.windowId !== turn.windowId || !Number.isInteger(tab.id)) throw Error();
    turn.tabId = tab.id;
    turn.url = url;
  } else {
    await verify(turn);
    // Only a requested exact navigation may replace the pinned document.
    // The update listener continues to reject redirects and unsolicited loads.
    turn.refs.clear();
    turn.documentId = undefined;
    turn.url = url;
    await chrome.tabs.update(turn.tabId, {url});
  }
  for (let i = 0; i < 150; i++) {
    check(turn);
    const page = await chrome.tabs.get(turn.tabId);
    if (page.status === "complete" && !page.pendingUrl && page.url === url) return;
    await new Promise(resolve => setTimeout(resolve, 50));
  }
  throw Error();
}

async function execute(turn, {op, url, ref, text}) {
  if (!await chrome.permissions.contains(permission(turn.site))) throw Error();
  if (op === "open") {
    const target = URL.parse(url);
    if (!target || target.origin !== turn.site || target.protocol !== new URL(turn.site).protocol ||
        target.username || target.password) return {error: "denied"};
    if (turn.tabId !== undefined && (!turn.documentId || target.href === turn.url)) return {error:"denied"};
    await open(turn, target.href);
  } else if (!turn.documentId) {
    return {error: "not_open"};
  } else if (op !== "read") {
    if (op === "download" ? !turn.download : !turn.write) return {error: "read_only"};
    if (!turn.refs.has(ref)) return {error: "observe_again"};
  }
  await verify(turn);
  turn.refs.clear();
  const target = {tabId: turn.tabId};
  if (turn.documentId) target.documentIds = [turn.documentId];
  check(turn);
  const [frame] = await chrome.scripting.executeScript({
    target, world: "ISOLATED", func: workPage, args: [turn.url, op, ref ?? null, text ?? null],
  });
  if (frame?.frameId !== 0 || !frame.documentId || !frame.result ||
      (turn.documentId && turn.documentId !== frame.documentId)) throw Error();
  turn.documentId = frame.documentId;
  await verify(turn);
  if (op === "click" && frame.result.navigate) {
    return execute(turn, {op:"open", url:frame.result.navigate});
  }
  for (const element of frame.result.controls || []) turn.refs.add(element.ref);
  if (op === "download" && frame.result.ok) return downloadFile(turn, frame.result.download);
 return frame.result;
}

// Only this turn's newly issued download ID can be queried or cancelled.
async function downloadFile(turn, link) {
  if (!turn.download || !link || !/^[a-zA-Z0-9_.-]{1,80}\.(txt|csv|pdf|xlsx)$/i.test(link.name) || !await chrome.permissions.contains({permissions:["downloads"]})) throw Error();
  const url = new URL(link.url);
  if (url.origin !== turn.site || url.username || url.password) throw Error();
  turn.abort = new AbortController();
  const response = await fetch(url.href, {credentials:"include", redirect:"error", signal:turn.abort.signal});
  if (!response.ok || !response.body) throw Error();
  const reader = response.body.getReader(), chunks = [];
  let bytes = 0;
  for (;;) {
    check(turn);
    const {value, done} = await reader.read();
    if (done) break;
    bytes += value.length;
    if (bytes > 5 * 1024 * 1024) { await reader.cancel(); throw Error(); }
    for (let i=0; i<value.length; i+=8192) chunks.push(String.fromCharCode(...value.subarray(i,i+8192)));
  }
  if (!bytes) throw Error();
  await verify(turn);
  const id = await chrome.downloads.download({url:"data:application/octet-stream;base64,"+btoa(chunks.join("")), filename:"TeamX/"+crypto.randomUUID()+"-"+link.name, saveAs:false, conflictAction:"uniquify"});
  turn.downloadId = id;
  if (turn !== current) { await chrome.downloads.cancel(id).catch(() => {}); throw Error(); }
  for (let i=0; i<160; i++) {
    check(turn);
    const [item] = await chrome.downloads.search({id});
    if (!item || item.state === "interrupted") throw Error();
    if (item.state === "complete") {
      await verify(turn);
      turn.downloadId = undefined;
      return {ok:true, download:{path:item.filename, bytes}};
    }
    await new Promise(resolve => setTimeout(resolve,50));
  }
  throw Error();
}

// Commands name an operation, never a tab, window, selector or script.
// One outstanding call per port. A lost reply is never replayed.
const fields = new Map([["open", ["url"]], ["read", []], ["input", ["ref", "text"]], ["click", ["ref"]], ["download", ["ref"]]]);
function valid(message) {
  const args = fields.get(message.op);
  return args && Object.keys(message).length === args.length + 3 &&
    args.every(key => typeof message[key] === "string" && message[key].length <= 2048);
}

async function dispatch(turn, message) {
  if (turn !== current) return;
  if (turn.until && Date.now() >= turn.until) return stop(turn, "授权已到期。");
  if (turn.busy || message?.grant !== turn.grant || message.seq !== ++turn.seq) return stop(turn);
  turn.busy = true;
  const timer = setTimeout(() => stop(turn, "操作超时，请核对结果。"), 10000);
  try {
    const result = turn.paused ? {error: "paused"} :
      valid(message) ? await execute(turn, message) : {error: "denied"};
    if (turn === current) turn.port.postMessage({seq: turn.seq, ...result});
  } catch {
    stop(turn, "目标已失效，请核对操作结果。");
  } finally {
    clearTimeout(timer);
    turn.busy = false;
  }
}
