import "./tooltips.mjs";
import { createConfirmation } from "./confirmation.mjs";
import { addDialogClose } from "./dialogs.mjs";
import { createCopyIcon, createRefreshIcon } from "./icons.mjs";

const byId = id => document.getElementById(id);
const login = byId("login-form"), directory = byId("directory"), users = byId("users");
const logout = byId("logout"), refresh = byId("refresh"), receipt = byId("receipt");
const feedback = byId("feedback"), secret = byId("secret");
const copy = byId("copy"), copyFeedback = byId("copy-feedback");
const main = document.querySelector("main");
if (history.state?.adminLayout) main.dataset.layout = history.state.adminLayout;
const confirmAction = createConfirmation(document);
const deleteDismissal = addDialogClose({document, dialog:byId("delete-dialog"), header:byId("delete-header")});
byId("delete-cancel").addEventListener("click", deleteDismissal.close);
refresh.append(createRefreshIcon(document));
copy.append(createCopyIcon(document));

function showCopyState(copied, message = "") {
  copy.dataset.copied = String(copied);
  copy.dataset.tooltip = copied ? "已复制" : "复制初始密码";
  copy.setAttribute("aria-label", copied ? "初始密码已复制" : "复制初始密码");
  copyFeedback.textContent = message;
}

function showLogin() {
  receipt.close();
  byId("confirmation-dialog").close();
  byId("delete-dialog").close();
  secret.textContent = "";
  users.replaceChildren();
  byId("create").reset();
  directory.hidden = logout.hidden = true;
  login.hidden = false;
}

async function request(path, input) {
  const response = await fetch("/admin/" + path, {
    method: input ? "POST" : "GET", credentials: "same-origin", cache: "no-store", redirect: "error",
    headers: input ? {"Content-Type": "application/json"} : {}, body: JSON.stringify(input)
  });
  if (response.status === 204) return;
  if (!response.ok) {
    const failure = await response.json().catch(() => ({}));
    throw {status: response.status, code: failure.code};
  }
  return response.json();
}

function userRow(user, locked) {
  const row = document.createElement("li"), account = document.createElement("div");
  const active = user.status === "active";
  account.className = "account";
  const name = document.createElement("strong"), status = document.createElement("span"), detail = document.createElement("small");
  name.textContent = user.name;
  status.className = active ? "status" : "status disabled";
  status.textContent = active ? "已启用" : user.status === "deleting" ? "待完成删除" : "已停用";
  detail.textContent = user.id + " · 认证版本\u00a0" + user.auth_version;
  account.append(name, status, detail);
  const actions = document.createElement("div");
  actions.className = "actions";
  function action(label, warning, input, style) {
    const button = document.createElement("button");
    button.textContent = label;
    button.className = style;
    button.disabled = locked;
    button.onclick = async () => {
      if (input.action === "delete") {
        confirmDeletion(user);
        return;
      }
      if (await confirmAction({
        title: input.action === "reset" ? `重置「${user.name}」的密码？` : `${label}「${user.name}」？`,
        message: warning, confirmLabel: label, danger: input.status !== "active"
      })) {
        run("users", {user_id: user.id, ...input});
      }
    };
    actions.append(button);
  }
  if (user.status !== "deleting") {
    action("重置密码", "旧密码和现有会话将失效，运行中的空间将重启。该用户生成的会话分享链接将失效。\n账号的启用或停用状态不变。", {action: "reset"}, "secondary-button");
    if (active) action("停用", "将撤销登录并归档该用户的空间。该用户生成的会话分享链接将失效。", {status: "disabled"}, "text-button danger-button");
    else action("恢复", "允许该用户重新登录。已归档空间需由用户自行恢复。", {status: "active"}, "text-button");
  }
  if (!active) action(user.status === "deleting" ? "继续删除" : "删除", "", {action:"delete"}, "text-button danger-button");
  row.append(account, actions);
  return row;
}

function confirmDeletion(user) {
  const dialog = byId("delete-dialog"), name = byId("delete-name"), submit = byId("delete-submit");
  byId("delete-target").textContent = user.name;
  name.value = "";
  submit.disabled = true;
  name.oninput = () => { submit.disabled = name.value !== user.name; };
  byId("delete-form").onsubmit = event => {
    event.preventDefault();
    if (name.value !== user.name) return;
    dialog.close();
    run("users", {action:"delete", user_id:user.id, name:user.name});
  };
  dialog.showModal();
}

function render({users: entries, requires_restart: locked}) {
  users.replaceChildren(...entries.map(user => userRow(user, locked)));
  byId("empty").hidden = entries.length !== 0;
  byId("restart").hidden = !locked;
  byId("create").inert = locked;
  login.hidden = true;
  directory.hidden = logout.hidden = false;
}

function message(error, path, input) {
  if (error.status === 401) return path === "login" ? "管理员令牌无效。" : "管理会话已失效，请重新登录。";
  if (error.status === 429) return "登录尝试过多，请在一分钟后重试。";
  if (error.status === 403) return "请求被拒绝，请从部署的 HTTPS 地址访问。";
  if (path === "logout") return "未能确认退出结果，请刷新页面核对。";
  if (path === "login") return "暂时无法登录，请检查服务状态。";
  if (!input) return "无法读取用户列表，请刷新重试。";
  if (input.action === "delete") {
    if (error.code === "busy") return "空间仍在使用或任务尚未结束。请核对服务状态，结清后再删除。";
    if (error.status === 409) return "账号或停用状态已变化，请刷新列表核对。";
    return "未确认删除完成。请刷新列表核对状态，若显示待完成删除，请检查服务后继续删除。";
  }
  if (error.code === "credential_changed_settlement_pending") return "密码已更换，旧任务尚未结清。请先核对服务状态，结清后再重置密码。";
  if (error.status === 409 && input.action === "create") return "账号名已存在，请刷新列表核对。若初始密码遗失，请重置密码。";
  if (error.code === "busy") return "停用尚未结清，请检查服务状态并在部署机上重试停用。";
  if (error.status === 400) return "请求未通过校验，请核对账号信息。";
  return "操作结果未确认，请先刷新核对账号状态和认证版本。" + (input.action ? "若初始密码遗失，请明确重置。" : "");
}

// Never replay a mutation if its response or the following list refresh is lost.
async function run(path, input) {
  if (main.inert) return;
  main.inert = true;
  feedback.textContent = "";
  refresh.setAttribute("aria-busy", "true");
  const initial = login.hidden && directory.hidden;
  try {
    if (input) {
      const result = await request(path, input);
      if (path === "logout") return showLogin();
      if (input.action === "delete") {
        if (result?.deleted !== input.user_id) throw new Error();
        feedback.dataset.state = "success";
        feedback.textContent = "已永久删除账号 " + input.name + "。";
      } else if (input.action) {
        if (!result?.token || (input.user_id ? result.id !== input.user_id : result.name !== input.name)) throw new Error();
        byId("create").reset();
        byId("issued").textContent = result.name + " 的初始密码";
        secret.textContent = result.token;
        showCopyState(false);
        receipt.showModal();
      }
      path = "users";
      input = undefined;
    }
    render(await request("users"));
  } catch (error) {
    if (error.status === 401 || initial) showLogin();
    if (error.status === 401 && initial) return;
    feedback.dataset.state = "error";
    feedback.textContent = message(error, path, input);
  } finally {
    main.dataset.layout = login.hidden ? "directory" : "login";
    if (history.state?.adminLayout !== main.dataset.layout) {
      try { history.replaceState({...history.state, adminLayout:main.dataset.layout}, ""); } catch { /* Optional layout hint. */ }
    }
    main.inert = false;
    if (!login.hidden) byId("token").focus();
    refresh.setAttribute("aria-busy", "false");
  }
}

login.onsubmit = event => {
  event.preventDefault();
  const token = byId("token").value.trim();
  login.reset();
  run("login", {token});
};
byId("create").onsubmit = event => {
  event.preventDefault();
  run("users", {action: "create", name: byId("name").value});
};
refresh.onclick = () => run("users");
logout.onclick = () => run("logout", {});
byId("done").onclick = () => receipt.close();
receipt.onclose = () => { secret.textContent = ""; };
copy.onclick = async () => {
  const token = secret.textContent;
  try {
    await navigator.clipboard.writeText(token);
    if (receipt.open && secret.textContent === token) showCopyState(true);
  } catch {
    if (!receipt.open || secret.textContent !== token) return;
    window.getSelection()?.selectAllChildren(secret);
    showCopyState(false, "请手动复制选中的初始密码。");
  }
};
window.addEventListener("pagehide", () => {
  login.reset();
  showLogin();
});
window.addEventListener("pageshow", event => { if (event.persisted) location.reload(); });
run("users");
