import "./tooltips.mjs";
import { createBrowserNavigation } from "./features/browser-navigation.mjs";
import { mountConversationReader } from "./features/conversation-reader.mjs";
import { enterPersonalSpace, personalSpaceError } from "./space-context.mjs";
import { rememberShare, resumeShare, validShareFragment } from "./share-links.mjs";

const root = document.querySelector("main");
const notice = document.querySelector("#share-notice");
const navigation = createBrowserNavigation({env:{window}, scope:() => location.hash,
  layers:() => reader?.taskLayer ? [reader.taskLayer] : []});
let reader, check, taskRead, timer, deadline, fragment, snapshot, denied;
let retryDelay = 2000, resumed, entry;

function login(automatic = false) {
  if (!rememberShare(fragment)) {
    if (automatic) return false;
    window.alert("登录后请重新打开原分享链接。");
  }
  reader.clear();
  denied = true;
  location.replace("/access?return_to=share");
  return true;
}

async function fetchResponse(path, signal, options) {
  const response = await fetch(path, {
    ...options, mode:"same-origin", credentials:"same-origin", redirect:"error",
    referrerPolicy:"no-referrer", cache:"no-store",
    signal:AbortSignal.any([signal, AbortSignal.timeout(15000)])
  });
  if (!response.ok) {
    const body = await response.json().catch(() => ({}));
    throw Object.assign(new Error(), {status:response.status, code:body.code});
  }
  return response;
}

function get(path, signal) {
  return fetchResponse("/v1/share/" + path, signal, {headers:{"X-TeamX-Share":fragment}});
}

async function enterSpace(preparing) {
  const controller = entry = new AbortController();
  const {signal} = controller;
  // Personal requests never carry the share credential.
  const request = async (path, data) => {
    const options = data && {method:"POST", headers:{"Content-Type":"application/json"}, body:JSON.stringify(data)};
    return (await fetchResponse(path, signal, options)).json();
  };
  try {
    const space = await enterPersonalSpace(request, preparing);
    // Stay on the conversation during normal startup. Leave prolonged starts
    // and lifecycle problems to the Space page with its recovery controls.
    if (space.runtime_state === "starting") {
      preparing();
      const until = Date.now() + 15000;
      while (!signal.aborted && Date.now() < until) {
        await new Promise(resolve => setTimeout(resolve, 500));
        const view = await request("/v1/spaces");
        const current = view.spaces.find(item => item.id === space.id);
        if (view.default_space_id !== space.id || !current) throw Error();
        if (current.runtime_state !== "starting") break;
      }
    }
    if (!signal.aborted) location.assign(`/s/${space.id}/`);
  } catch (error) {
    if (signal.aborted) return;
    if (error.status === 401) { location.assign("/access"); return; }
    return personalSpaceError(error);
  } finally {
    if (entry === controller) entry = null;
  }
}

function stopCheck() {
  clearTimeout(timer);
  taskRead?.abort();
  check?.abort();
  check = null;
}

// Keep layout while masked so a returning reader retains the scroll anchor.
function mask(message = "") {
  root.inert = true;
  notice.hidden = !message;
  notice.textContent = message;
}

function reveal() {
  root.inert = false;
  notice.hidden = true;
}

function schedule(delay = snapshot?.live ? 10000 : 30000) {
  clearTimeout(timer);
  if (!document.hidden && !denied) timer = setTimeout(verify, delay);
}

function failed(status) {
  if (status >= 400 && status < 500 && status !== 429) {
    // Never bounce straight back to login if the resumed session was rejected.
    if (status === 401 && !resumed && login(true)) return;
    reader.fail(status);
    denied = true;
    reveal();
    return;
  }
  stopCheck();
  reader.cancel();
  mask("暂时无法读取会话，正在重试…");
  schedule(retryDelay);
  retryDelay = Math.min(60000, retryDelay * 2);
}

function changed(next) {
  if (next && snapshot === next) return;
  snapshot = next;
  stopCheck();
  clearTimeout(deadline);
  denied = false;
  if (!next) { entry?.abort(); return; }
  resumed = false;
  retryDelay = 2000;
  // Expiry must not wait for a stalled check or a long multi-page catch-up.
  function expire() {
    const left = next.expires - Date.now();
    if (left <= 0) return failed(404);
    // A 30-day grant exceeds the browser's signed 32-bit timer limit.
    deadline = setTimeout(expire, Math.min(left, 2_147_483_647));
  }
  expire();
  reveal();
  schedule();
}

function onTaskOpen(open) {
  if (!open) taskRead?.abort();
  else if (snapshot?.live || !snapshot?.taskVersion) {
    snapshot.refreshTasks = true;
    void verify();
  }
}

async function refreshTasks(current) {
  const {tasks, live, taskVersion} = current;
  if (!tasks?.open || !live && taskVersion) return;
  current.refreshTasks = false;
  const pending = taskRead = new AbortController();
  try {
    const path = taskVersion ? "tasks?known_version=" + taskVersion : "tasks";
    const response = await get(path, pending.signal);
    if (response.status === 204) return;
    const panel = await response.json();
    if (pending.signal.aborted) return;
    tasks.update(panel);
    current.taskVersion = panel.version;
  } catch (error) {
    if (pending.signal.aborted) return;
    if (error.code !== "share_tasks_unavailable" && error.status !== 429) throw error;
    current.taskVersion = null;
    tasks.unavailable();
  } finally {
    if (taskRead === pending) taskRead = null;
  }
}

async function verify() {
  if (document.hidden || check || denied || !reader) return;
  clearTimeout(timer);
  if (!snapshot) return reader.load();
  if (snapshot.expires <= Date.now()) return failed(404);
  const pending = check = new AbortController();
  try {
    const path = snapshot.live ? "check?through=" + snapshot.through : "check";
    const response = await get(path, pending.signal);
    const change = response.status === 204 ? null : await response.json();
    if (check !== pending) return;
    // A review or merge can advance without a single new message.
    await refreshTasks(snapshot);
    if (check !== pending) return;
    if (change?.changed) await reader.catchUp(change.through);
    if (check !== pending) return;
    check = null;
    retryDelay = 2000;
    reveal();
    // A manual history read may have occupied the reader during this check.
    schedule(snapshot.tasks?.open && snapshot.refreshTasks ? 0 : change?.through > snapshot.through ? 1000 : undefined);
  } catch (error) {
    if (check === pending) failed(error.status);
  }
}

async function read(query, signal) {
  const params = new URLSearchParams(query);
  const response = await get("messages" + (params.size ? "?" + params : ""), signal);
  const page = await response.json();
  if (signal.aborted) return;
  const end = Date.parse(page.expires_at);
  if (!Number.isFinite(end) || end <= Date.now()) throw {status:404};
  return page;
}

function open() {
  reader?.destroy();
  reader = null;
  stopCheck();
  denied = false;
  retryDelay = 2000;
  reveal();
  fragment = location.hash.slice(1);
  resumed = fragment === "resume";
  if (resumed) {
    fragment = resumeShare();
    history.replaceState(null, "", "/share" + (fragment ? "#" + fragment : ""));
  }
  if (!validShareFragment(fragment)) {
    const message = document.createElement("p");
    message.className = "empty";
    message.textContent = "无法恢复分享，请重新打开原分享链接。";
    root.replaceChildren(message);
    return;
  }
  const readFile = async (file, signal) => (await get("files?id=" + encodeURIComponent(file.file_id), signal)).arrayBuffer();
  reader = mountConversationReader(root, {read, readFile, login:() => login(), enterSpace, changed, onError:failed, onTaskOpen, navigationChanged:navigation.sync});
  void verify();
}

function hide() {
  if (!reader || denied) return;
  mask();
  stopCheck();
  reader.cancel();
}

function resume() {
  if (!reader || document.hidden || denied || check) return;
  mask("正在核对分享权限…");
  void verify();
}

navigation.mount();
addEventListener("hashchange", open);
addEventListener("pagehide", () => { entry?.abort(); hide(); });
addEventListener("pageshow", event => { if (event.persisted) resume(); });
addEventListener("offline", () => {
  hide();
  if (reader && !denied) mask("网络已断开，恢复连接后将继续更新。");
});
addEventListener("online", resume);
document.addEventListener("visibilitychange", () => document.hidden ? hide() : resume());
open();
