import {platformGuidance} from "./platform_guidance_fixture.mjs";
const eventView = value => ({ platform_id:value.config?.platform_id, instance:"https://gitlab.invalid", provider: "gitlab", channel: "events", subscription_id: value.subscription_version ? "a".repeat(32) : "", ...structuredClone(value) });
const todoView = value => ({ platform_id:value?.config?.platform_id, provider: "gitlab", channel: "todos", subscription_id: "", subscription_version: 0, available: true, status: "disabled", pending: 0, metrics: {},
  config: { enabled: false, platform_id: "", interval_seconds: 30, filter: {} }, ...structuredClone(value) });
const notificationList = value => { const subscriptions = [eventView(value), todoView()]; return { subscriptions, gitlab: fixtureGitLabView(subscriptions),gitlab_platforms:[fixtureGitLabView(subscriptions)] }; };
function fixtureSourceConfig(config, channel) {
  if (channel === "events") return { enabled: !!config.enabled, project: config.project || "", etag_verified: !!config.etag_verified,
    filter: { types: [...(config.filter?.types || [])] } };
  return { enabled: !!config.enabled,
    filter: { reasons: [...(config.filter?.reasons ?? ["mentioned","assigned","review_requested","other"])], types: [...(config.filter?.types ?? ["merge_request","work_item"])] } };
}
function fixtureGitLabView(sources, record) {
  const events = sources.find(s => s.channel === "events") || eventView({ available:true, config:{}, metrics:{} });
  const todos = sources.find(s => s.channel === "todos") || todoView();
  let common = events.config.enabled ? events.config : todos.config;
  let connection = common.platform_id || events.config.platform_id || todos.config.platform_id || "";
  if (events.config.enabled && todos.config.enabled && events.config.platform_id !== todos.config.platform_id) connection = "";
  const config = record?.config || { platform_id:connection, target:common.target || {}, interval_seconds:common.interval_seconds || 30, events:fixtureSourceConfig(events.config,"events"), todos:fixtureSourceConfig(todos.config,"todos") };
  return { platform_id:config.platform_id, version:record?.version || 0, config:structuredClone(config), events, todos, pending:structuredClone(record?.pending || {}), errors:structuredClone(record?.errors || {}), applying:!!record?.applying, backfill_locked:!!record?.backfill_locked || !!events.subscription_id || !!todos.subscription_id };
}
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import * as client from "../assets/client.mjs";
import { launch, settle, withOnboarding, openNotification, openWorkspaceSettings } from "./web_app_harness.mjs";

test("Delayed member inspection shows neutral feedback and retries through the existing resource scheduler", async () => {
  const api = server([makeRoom("A")]);
  let delayed = true, reads = 0;
  api.hook = path => path === "/v1/member/list" ? {members:[{agent_id:"reviewer",membership_id:"generation-reviewer",status:delayed ? "status_delayed" : "idle",runner:{profile:"runtime"},execution:delayed ? {status:"status_delayed",notice:{code:"status_delayed",message:"状态读取延迟，正在重试。"}} : {active:false,paused:false}}], revision:++reads} : undefined;
  const ui = await launch(api);
  const summary=ui.el("members").children[0].querySelector(".member-summary");
  await summary.emit("click");
  assert.equal(ui.el("agent-status").textContent,"状态读取延迟");
  assert.equal(ui.el("agent-status").classList.contains("failed"),false);
  assert.equal(ui.el("agent-error").textContent,"状态读取延迟，正在重试。");
  assert.equal(ui.el("agent-error").classList.contains("form-error"),false);
  assert.equal(ui.el("agent-enable-hint").hidden,true);
  const before=reads;
  await ui.clock.advance(999);
  assert.equal(reads,before);
  delayed=false;
  await ui.clock.advance(1);
  assert.equal(reads,before+1);
  assert.equal(ui.el("agent-status").textContent,"空闲");
  assert.equal(ui.el("agent-error").hidden,true);
});

test("Owned execution cleanup stays distinct from running work and recovery backoff", async () => {
  const api=server([makeRoom("A")]);
  const member={agent_id:"reviewer",membership_id:"generation-reviewer",status:"closing",runner:{profile:"runtime"},execution:{active:true,paused:false,error:"waiting for backend cleanup",notice:{code:"session_cleanup",message:"正在清理原执行，完成后再检查恢复。"}}};
  api.hook=path=>path==="/v1/member/list"?{members:[member]}:undefined;
  const ui=await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");
  assert.equal(ui.el("agent-status").textContent,"清理中");
  assert.equal(ui.el("agent-error").classList.contains("form-error"),false);
  assert.match(ui.el("agent-error").textContent,/正在清理原执行/);
  member.status="waiting";
  member.execution={active:false,paused:false,notice:{code:"session_capacity",message:"当前 Space 的 Session 额度已满（4/4），释放后将自动继续。"},work_continuation:{state:"pending"}};
  await ui.refresh();await settle();
  assert.equal(ui.el("agent-error").textContent,member.execution.notice.message);
  assert.equal(ui.el("agent-error").classList.contains("form-error"),false);
  member.status="paused";
  member.remote={issue:"原设备操作未结清",pending:true};
  member.execution={active:false,paused:true,error:"exit unconfirmed"};
  await ui.refresh();await settle();
  assert.match(ui.el("agent-status").textContent,/未结清/);
  assert.match(ui.el("agent-error").textContent,/保留会话数据/);
  assert.equal(ui.el("agent-actions").children[0].disabled,true);
  member.remote={};
  await ui.refresh();await settle();
  assert.equal(ui.el("agent-actions").children[0].disabled,false);
});

test("Session recovery shows progress with pause and keeps internal failures in diagnostic details", async () => {
  const api = server([makeRoom("A")]);
  const raw = "DSH member paused; inspect backend failure before continuing\nDSH original session recovery unavailable: backend configuration changed";
  const member = {agent_id:"reviewer",membership_id:"generation-reviewer",status:"recovering",read_through:0,unread_count:1,
    runner:{profile:"runtime"},execution:{active:false,paused:true,error:raw,session_reset_required:true,
      notice:{code:"session_recovering",message:"正在恢复助理，恢复后将自动继续。"},agent:{turn_number:1,turn:{status:"failed"}}}};
  api.hook = path => path === "/v1/member/list" ? {members:[structuredClone(member)]}
     : path === "/v1/member/activity" ? {member:structuredClone(member),last_output:{error:raw,result:{events:[]}}}
    : path === "/v1/member/inbox/status" ? {latest_seq:0,retained_entries:0,bytes:0,limits:{entries:100,bytes:10000}}
    : path === "/v1/member/inbox" ? {entries:[],snapshot_seq:0,status:{latest_seq:0,retained_entries:0,bytes:0,limits:{entries:100,bytes:10000}}} : undefined;
  const ui = await launch(api);
  const summary = ui.el("members").children[0].querySelector(".member-summary");
  assert.equal(summary.dataset.state,"running");
  assert.doesNotMatch(summary.getAttribute("aria-label"),/运行异常/);
  await summary.emit("click");
  assert.equal(ui.el("agent-model-alert").hidden,true);
  assert.equal(ui.el("agent-status").textContent,"正在恢复");
  assert.equal(ui.el("agent-status").classList.contains("running"),true);
  assert.equal(ui.el("agent-error").classList.contains("form-error"),false);
  assert.equal(ui.el("agent-diagnostics").hidden,false);
  assert.equal(ui.el("agent-diagnostic-error").textContent,raw);
  assert.equal(ui.el("agent-enable-hint").hidden,true);
  assert.equal(ui.el("agent-actions").children[0].textContent,"暂停");
  assert.equal(ui.el("execution-hint").dataset.phase,"recovering");
  assert.match(ui.el("execution-phase").textContent,/自动重试/);
  await ui.el("execution-text").children[0].children[0].emit("click");await settle();
  assert.equal(ui.el("agent-tab-activity").getAttribute("aria-selected"),"true");
  await ui.el("agent-tab-inbox").emit("click");await settle();
  assert.match(ui.el("inbox-runtime").textContent,/正在恢复/);
  assert.doesNotMatch(ui.el("inbox-runtime").textContent,/DSH|暂停/);
  await ui.el("agent-tab-activity").emit("click");await settle();
  assert.equal(ui.el("activity-status").textContent,"正在恢复");
  assert.equal(ui.el("activity-execution-error").classList.contains("form-error"),false);
  assert.equal(ui.el("activity-output-error").hidden,true);
  assert.equal(ui.el("activity-diagnostics").hidden,false);

  member.execution.session_recovery={stage:"backend",attempts:3,next_at:"2026-11-25T09:30:00Z"};
  member.execution.notice.message="助理正在等待自动恢复，下次重试 2026-11-25T09:30:00Z。";
  member.execution.work_continuation={state:"pending",next_at:"2099-01-01T00:00:00Z"};
  await ui.refresh();await settle();
  assert.match(ui.el("agent-error").textContent,/等待自动恢复/);
  assert.equal(ui.el("agent-enable-hint").hidden,true);
  assert.equal(ui.el("agent-actions").children[0].textContent,"暂停");
  assert.equal(ui.el("agent-diagnostics").hidden,false);
  delete member.execution.work_continuation;

  member.status="backend_blocked";
  member.execution.notice={code:"session_unavailable",message:"助理暂时无法恢复。对话和任务记录已保留，可查看诊断详情。"};
  await ui.refresh();await settle();
  assert.equal(ui.el("agent-model-alert").textContent,"运行异常");
  assert.equal(ui.el("agent-error").textContent,member.execution.notice.message);
  assert.equal(ui.el("activity-status").textContent,"暂时无法恢复");
  assert.match(ui.el("execution-phase").textContent,/无法自动恢复/);
  assert.doesNotMatch(ui.el("execution-phase").textContent,/DSH/);
  assert.equal(ui.el("activity-diagnostic-error").textContent,raw);
  assert.equal(ui.el("agent-diagnostic-error").textContent,raw);
  assert.equal(ui.el("agent-diagnostics").hidden,false);
  assert.equal(ui.el("activity-diagnostics").hidden,false);
  assert.equal(ui.el("agent-error").classList.contains("form-error"),true);

  member.execution.work_continuation={state:"blocked",reason:raw};
  member.execution.notice={code:"model_context_window_exceeded",message:"本轮已发送消息 #9，后续处理因超出模型上下文窗口而中断。请检查模型的上下文窗口设置。"};
  await ui.refresh();await settle();
  assert.equal(ui.el("agent-error").textContent,member.execution.notice.message);
  assert.match(ui.el("execution-phase").textContent,/上下文限制/);
  assert.equal(ui.el("activity-execution-error").textContent,member.execution.notice.message);
  assert.equal(ui.el("activity-diagnostic-error").textContent,raw);
  delete member.execution.work_continuation;

  member.status="idle";member.execution.error="";member.execution.notice=null;
  member.execution.paused=false;member.execution.session_reset_required=false;
  await ui.refresh();await settle();
  assert.equal(ui.el("execution-hint").hidden,true,"a previous failed turn is not a current alert");
  assert.equal(ui.el("agent-error").hidden,true);
  assert.equal(ui.el("agent-diagnostics").hidden,true);
  assert.equal(ui.el("agent-model-alert").hidden,true);
});

test("Scion connection discovers a managed account and saves its profile without manual IDs", async () => {
  const api = server(); let item;
  api.hook = (path, data) => {
    if (path === "/v1/platforms/scion/discover") return {executable:"/service/teamx-scion", profiles:[{profile:"c".repeat(32),username:"alice"},{profile:"d".repeat(32),username:"bob"}]};
    if (path.startsWith("/v1/platforms?")) return {platforms:item ? [structuredClone(item)] : []};
    if (path === "/v1/platforms/save") {
      item = {...structuredClone(data), version:(item?.version || 0)+1, credential_kind:"cli_profile", validation:{status:"unverified"}};
      return structuredClone(item);
    }
    if (path === "/v1/platforms/verify") {
      assert.equal(data.id, item.id); assert.equal(data.version, item.version);
      item.version++; item.validation={status:"valid",username:"alice",account:{provider:"scion",instance:item.url,id:{namespace:"scion:subject",value:"alice"}}};
      return structuredClone(item);
    }
  };
  const ui = await launch(api);
  await ui.el("open-settings").emit("click"); await ui.el("connection-new").emit("click");
  ui.el("connection-provider").value="scion"; await ui.el("connection-provider").emit("change");
  assert.equal(ui.el("connection-scion-row").hidden,false);
  assert.equal(ui.el("connection-profile-row").hidden,true);
  assert.equal(ui.el("gitlab-account-row").hidden,true);
  ui.el("connection-name").value="Scion demo";ui.el("connection-url").value="https://scion.invalid";
  ui.el("connection-scion-executable").value="/service/teamx-scion";
  await ui.el("connection-scion-executable").emit("change");
  ui.el("connection-scion-profile").value="c".repeat(32);
  await ui.el("connection-form").emit("submit");
  assert.equal(item.provider,"scion");assert.equal(item.cli_profile.brand,"scion");assert.equal(item.cli_profile.cli_version,"0.1.33");
  assert.equal(item.cli_profile.profile,"c".repeat(32));assert.equal(item.validation.username,"alice");
  assert.equal(ui.el("connection-validation").hidden,false);
  assert.equal(ui.el("connection-scion-profile").value,"c".repeat(32));
  assert.match(ui.el("platforms-feedback").textContent,/账号验证成功/);
  assert.equal(api.calls.some(c => /platforms\/(lark|gitlab)\//.test(c.path)),false);
  await ui.el("platforms-list").children[0].emit("click");
  ui.el("connection-scion-profile").value="d".repeat(32);
  await ui.el("connection-verify").emit("click");
  assert.match(ui.el("platforms-feedback").textContent,/先保存/);
});

async function expandDisclosure(element) {
  element.open=true;await element.emit("toggle");await settle();
}
const directRows = ui => ui.el("room-list").children.filter(row => row.dataset.direct === "true");
const elementText = element => [element.textContent,...element.children.map(elementText)].join("\n");

const identity = (room, epoch = `epoch-${room.room_id}`) => ({ room_id: room.room_id, room_instance: room.room_instance, service_epoch: epoch });
const makeRoom = (name, id = name) => ({ room_id: id, room_instance: `instance-${id}`, name,
  status: "ready", assistant_group:false, team_id: "sample", create_id: `create-${id}`, created_at: "2026-11-01T01:00:00Z", updated_at: "2026-11-01T01:00:00Z" });
const message = (seq, text) => ({ seq, text, author: { kind: "agent", id: "reviewer" }, created_at: "2026-11-01T01:00:00Z" });

test("busy display reads preserve messages, draft and send availability until contention persists", async () => {
  const api=server([makeRoom("A")]),ui=await launch(api);
  await ui.draft("保留这条草稿");
  const node=ui.el("messages").children.find(el=>el.id==="message-1");
  ui.el("timeline").scrollTop=37;
  let busy=true;
  api.hook=path=>{if(busy && path==="/v1/rooms")throw Object.assign(Error("room commit or unread page already pending"),{code:"busy"});};
  await ui.refresh();
  assert.equal(ui.el("sync-error").hidden,true);assert.equal(ui.el("send").disabled,false);
  assert.equal(ui.el("messages").children.find(el=>el.id==="message-1"),node);
  assert.equal(ui.el("timeline").scrollTop,37);assert.equal(ui.el("message-input").value,"保留这条草稿");
  await ui.clock.advance(4500);await ui.refresh();
  assert.equal(ui.el("sync-error").hidden,false);assert.match(ui.el("sync-error").textContent,/服务繁忙/);
  assert.doesNotMatch(ui.el("sync-error").textContent,/room commit|unread page/);
  assert.equal(ui.el("send").disabled,true);
  busy=false;await ui.refresh();
  assert.equal(ui.el("sync-error").hidden,true);assert.equal(ui.el("send").disabled,false);
  assert.equal(ui.el("timeline").scrollTop,37);assert.equal(ui.el("message-input").value,"保留这条草稿");
  assert.equal(api.calls.filter(c=>c.path==="/v1/send").length,0);
});

test("operator display names restore mention reminders and remain marked after viewing",async()=>{
  const api=server([makeRoom("A")]),owner="owner_"+"a".repeat(32);
  api.catalog.operator=owner;api.history.set("A",[message(1,"@russellluo 请确认")]);
  api.hook=path=>path==="/v1/ui" ? {managed:true,operator_display_name:"russellluo"} : undefined;
  const ui=await launch(api);
  assert.equal(mentionHighlighted(ui,1),true);
  assert.deepEqual(mentionElement(ui,1).querySelector(".message-text").markdownOptions.operatorNames,[owner,"russellluo"]);
  await visibleMessages(ui,[1]);await ui.clock.advance(1000);
  assert.equal(mentionHighlighted(ui,1),false);assert.equal(ui.el("mention-notice").hidden,true);
  assert.deepEqual(mentionElement(ui,1).querySelector(".message-text").markdownOptions.operatorNames,[owner,"russellluo"]);
  assert.equal(ui.el("operator"),undefined);
});

test("message authors and references use the operator display name without changing identity", async () => {
  const api = server([makeRoom("A")]), owner = "owner_" + "a".repeat(32);
  let displayName = "russellluo";
  api.catalog.operator = owner;
  const ownMessage = {...message(1, "已处理"), author:{kind:"human",id:owner}};
  api.history.set("A", [ownMessage, {...message(2, "收到"), reply_to:1},
    {...message(3, "其他人的消息"), author:{kind:"human",id:"bob"}}]);
  api.hook = path => path === "/v1/ui" ? {managed:true,operator_display_name:displayName} : undefined;
  const ui = await launch(api);
  const own = ui.el("messages").children.find(el => el.id === "message-1");
  const reply = ui.el("messages").children.find(el => el.id === "message-2");
  assert.equal(own.querySelector(".author").textContent, "russellluo");
  assert.equal(own.classList.contains("own"), true);
  assert.equal(reply.classList.contains("own"), false);
  assert.equal(reply.querySelector(".message-reference").textContent, "↳ #1 russellluo：已处理");
  assert.equal(reply.querySelector(".author").textContent, "reviewer");
  assert.equal(ui.el("messages").children.find(el => el.id === "message-3").querySelector(".author").textContent, "bob");
  assert.equal(ui.el("messages").children.find(el => el.id === "message-3").classList.contains("own"), false);
  displayName = ""; await ui.refresh();
  assert.equal(ui.el("messages").children.find(el => el.id === "message-1"), own);
  assert.equal(own.querySelector(".author").textContent, "用户");
  assert.equal(reply.querySelector(".message-reference").textContent, "↳ #1 用户：已处理");
  await ui.draft("继续处理"); await ui.el("compose").emit("submit");
  assert.deepEqual(api.calls.find(c => c.path === "/v1/send").data.caller, {kind:"human",id:owner});
  assert.equal(ownMessage.author.id, owner);
});

test("account usernames appear in desktop and mobile profiles while requests keep the owner ID", async () => {
  for (const [id, username] of [["a", "opencsg-alice"], ["b", "opencsg-bob"]]) {
    const api = server([makeRoom("A")]), owner = "owner_" + id.repeat(32);
    api.catalog.operator = owner;
    api.hook = path => path === "/v1/ui" ? {managed:true,operator_display_name:username} : undefined;
    const ui = await launch(api);
    assert.equal(ui.el("user-name").textContent, username);
    assert.equal(ui.el("mobile-profile-name").textContent, username);
    assert.equal(ui.el("user-display-name").placeholder, username);
    await ui.draft("测试当前账号"); await ui.el("compose").emit("submit");
    assert.deepEqual(api.calls.find(call=>call.path==="/v1/send").data.caller, {kind:"human",id:owner});
  }
});

test("browser display name edits update cached message authors and references and survive reload", async () => {
  const api = server([makeRoom("A")]), owner = "owner_" + "b".repeat(32), names = new Map();
  const localStorage = {getItem:key=>names.get(key),setItem:(key,value)=>names.set(key,value),removeItem:key=>names.delete(key)};
  const profileKey = JSON.stringify(["teamx.user-name", "installation-a", owner]);
  names.set(profileKey, "本地昵称");
  let installation = "installation-a";
  api.catalog.operator = owner;
  api.history.set("A", [{...message(1, "已处理"),author:{kind:"human",id:owner}}, {...message(2, "收到"),reply_to:1}]);
  api.hook = path => path === "/v1/ui" ? {managed:true,installation_id:installation,operator_display_name:"russellluo"} : undefined;
  const ui = await launch(api, new Map(), {localStorage});
  const own = ui.el("messages").children.find(el => el.id === "message-1");
  const reply = ui.el("messages").children.find(el => el.id === "message-2");
  assert.equal(own.querySelector(".author").textContent, "本地昵称");
  ui.el("user-display-name").value = "阿罗"; await ui.el("user-name-form").emit("submit");
  assert.equal(own.querySelector(".author").textContent, "阿罗");
  assert.equal(reply.querySelector(".message-reference").textContent, "↳ #1 阿罗：已处理");
  assert.equal(ui.el("user-name").textContent, "阿罗");
  const reopened = await launch(api, new Map(), {localStorage});
  assert.equal(reopened.el("messages").children.find(el => el.id === "message-1").querySelector(".author").textContent, "阿罗");
  names.set(profileKey, "另一个标签页的昵称"); await ui.window.emit("storage", {key:profileKey});
  assert.equal(own.querySelector(".author").textContent, "另一个标签页的昵称");
  ui.el("user-display-name").value = ""; await ui.el("user-name-form").emit("submit");
  assert.equal(own.querySelector(".author").textContent, "russellluo");
  ui.el("user-display-name").value = "当前服务的昵称"; await ui.el("user-name-form").emit("submit");
  installation = "installation-b"; await ui.refresh();
  assert.equal(ui.el("messages").children.find(el => el.id === "message-1").querySelector(".author").textContent, "russellluo");
  assert.equal(api.history.get("A")[0].author.id, owner);
});

test("apps sharing the native module graph retain independent selection, drafts and settings", async () => {
  const [first, second] = await Promise.all([
    launch(server([makeRoom("A"), makeRoom("B")])),
    launch(server([makeRoom("A"), makeRoom("B")])),
  ]);
  await first.draft("first tab");
  await second.draft("second tab");
  await first.select("B");
  await first.el("open-settings").emit("click");
  first.el("system-timezone").value = "UTC";
  await first.el("system-timezone").emit("input");
  await second.refresh();
  assert.equal(first.el("room-name").textContent, "B");
  assert.equal(second.el("room-name").textContent, "A");
  assert.equal(second.el("message-input").value, "second tab");
  await second.el("open-settings").emit("click");
  assert.equal(second.el("system-timezone").value, "Asia/Shanghai");
  assert.equal(first.el("system-timezone").value, "UTC");
  await first.select("A");
  assert.equal(first.el("message-input").value, "first tab");
});

test("unavailable browser storage preserves in-memory drafts across Room switches", async () => {
  const ui = await launch(server([makeRoom("A"), makeRoom("B")]), new Map(), {
    get sessionStorage() { throw new Error("Storage is unavailable"); },
  });
  await ui.draft("memory-only draft");
  await ui.select("B");
  await ui.draft("other draft");
  await ui.select("A");
  assert.equal(ui.el("message-input").value, "memory-only draft");
  assert.equal(ui.el("sync-error").textContent, "");
});

function server(rooms = []) {
  for (const room of rooms) { room.runtime_status = "ready"; room.service = identity(room); }
  const catalog = { service_epoch: "manager", operator: "tester", busy: false, rooms,
    teams: [{ id: "sample", name: "Sample", description: "Example", opening_message: "Opening", members: [] }] };
  const history = new Map(rooms.map(room => [room.room_id, [message(1, `history-${room.name}`)]]));
  const calls = [];
  const humanReads = new Map();
  let next = 0;
  const api = {
    catalog, calls, history, humanReads, opens: new Map(), hook: null,
    async request(path, data) {
      calls.push({ path, data: structuredClone(data) });
      if (api.hook) { const intercepted = api.hook(path, data); if (intercepted !== undefined) return intercepted; }
      if (path.startsWith("/v1/platforms?")) return { platforms: [{ id: "a".repeat(32), name: "GitLab", provider: "gitlab", url: "https://gitlab.invalid", validation: { status: "valid", user_id: 101, username: "alice" } }] };
      if (path === "/v1/ui") return { managed: true, platform_guidance:api.platformGuidance ?? platformGuidance };
      if (path === "/v1/rooms/assistants") return [];
      if (path === "/v1/rooms") {
        return structuredClone(catalog);
      }
      if (path.startsWith("/v1/rooms/open?")) {
        const receipt = api.opens.get(new URLSearchParams(path.split("?")[1]).get("open_id"));
        if (!receipt) throw Object.assign(new Error("open not found"), { code: "request" });
        return structuredClone(receipt);
      }
      if (path.startsWith("/v1/workspace?")) {
        const q = new URL(path, "http://fixture").searchParams;
        return { room_id: q.get("room_id"), room_instance: q.get("room_instance"), workspace: { root: "workspaces" }, workspace_version: 1, members: [], credential_status: "missing" };
      }
      if(path.startsWith("/v1/platform/gitlab/notifications?")) {
      const q=new URL(path,"http://fixture").searchParams,view=notificationList(structuredClone(events.get(q.get("room_id")))).gitlab;
      view.config.platform_id=q.get("platform_id");view.platform_id=q.get("platform_id");return view;
    }
    if (path.startsWith("/v1/platform/notifications?")) return notificationList({ available: true, subscription_version: 0, config: { enabled: false, interval_seconds: 5, filter: {} }, status: "disabled", pending: 0, metrics: { calls: 0, response_bytes: 0 } });
      if (path === "/v1/rooms/create") {
        assert.equal(data.caller.id, "tester");
        let room = catalog.rooms.find(room => room.create_id === data.create_id);
        if (!room) {
          room = { ...makeRoom(data.name || "Sample", `new-${++next}`), create_id: data.create_id, team_id: data.team_id,
            is_direct:!!data.is_direct, agent_role_id:data.agent_role_id };
          catalog.rooms.push(room); history.set(room.room_id, []);
        }
        return structuredClone(room);
      }
      if (path === "/v1/rooms/rename") {
        assert.equal(data.service_epoch, catalog.service_epoch);
        assert.equal(data.caller.kind, "human");
        const room = catalog.rooms.find(room => room.room_id === data.room_id && room.room_instance === data.room_instance);
        assert.ok(room);
        if (room.name !== data.expected_name) throw Object.assign(new Error("name changed"), { code: "conflict" });
        room.name = data.name;
        return structuredClone(room);
      }
      if (path === "/v1/rooms/open") {
        const room = catalog.rooms.find(room => room.room_id === data.room_id);
        room.service ||= identity(room); room.runtime_status = "ready";
        const receipt = { ...data, status: "completed", service: room.service };
        api.opens.set(data.open_id, receipt);
        return structuredClone(receipt);
      }
      if (path === "/v1/rooms/delete") {
        assert.equal(data.service_epoch, catalog.service_epoch);
        assert.equal(data.caller.kind, "human");
        const room = catalog.rooms.find(room => room.room_id === data.room_id && room.room_instance === data.room_instance);
        assert.ok(room);
        catalog.rooms = catalog.rooms.filter(r => r !== room);
        history.delete(room.room_id);
        return { ...room, status: "deleting", deletion_phase: "closing" };
      }
      if (!catalog.rooms.some(room => client.sameService(data, room.service)) && !(path === "/v1/read" && client.sameService(data, api.workspaces?.get(data.room_id)?.observation))) throw Object.assign(new Error("stale identity"), { code: "identity" });
      if (path === "/v1/platforms/interactions/list") return {interactions:[]};
      if (path === "/v1/human-read/state" || path === "/v1/human-read/confirm") {
        const key = JSON.stringify([data.room_instance, data.caller.id]);
        const saved = humanReads.get(key) || {revision:0, opened:0, seen:new Set()};
        const messages = history.get(data.room_id), latest = messages.at(-1)?.seq || 0;
        const cleared = api.clearedThrough || 0;
        const other = messages.filter(m=>m.seq>cleared && !(m.author.kind==="human" && m.author.id===data.caller.id));
        const mentioned = m=>client.mentionRanges(m.text,data.caller.id).length>0;
        if (path.endsWith("/confirm")) {
          assert.ok(data.snapshot_seq <= latest);
          assert.ok(data.opened_through !== undefined || data.mention_seen_seqs !== undefined);
          assert.ok((data.mention_seen_seqs || []).length <= 100);
          const before = saved.seen.size, openedBefore=saved.opened;
          if(data.opened_through!==undefined) {
            assert.ok(data.opened_through<=data.snapshot_seq);
            saved.opened=Math.max(saved.opened,data.opened_through);
          }
          for (const seq of data.mention_seen_seqs || []) {
            assert.ok(seq > 0 && seq <= data.snapshot_seq);
            if (other.some(m=>m.seq===seq && mentioned(m))) saved.seen.add(seq);
          }
          if (saved.seen.size !== before || saved.opened!==openedBefore) saved.revision++;
          humanReads.set(key, saved);
        }
        const unseen=other.filter(m=>mentioned(m) && !saved.seen.has(m.seq)), opened=Math.max(saved.opened,cleared);
        const result={version:2,room_id:data.room_id, room_instance:data.room_instance, operator_id:data.caller.id,
          revision:saved.revision, snapshot_seq:latest, cleared_through:cleared,opened_through:opened,
          mention_seen_seqs:[...saved.seen].filter(seq=>seq>cleared).sort((a,b)=>a-b), unseen_mention_seqs:unseen.map(m=>m.seq),
          unread_count:other.filter(m=>m.seq>opened || unseen.includes(m)).length,mention_count:unseen.length};
        if(data.include_new_messages)result.new_message_seqs=other.filter(m=>m.seq>opened).map(m=>m.seq);
        return result;
      }
      if (path === "/v1/member/list") return { members: [], latest_seq: history.get(data.room_id).length };
      if (path === "/v1/read") {
        const all = history.get(data.room_id);
        return { messages: all.filter(m => m.seq > (data.after || 0)), snapshot_seq: all.at(-1)?.seq || 0, has_more: false };
      }
      if (path === "/v1/send") {
        const all = history.get(data.room_id); all.push(message(all.length+1, data.text)); return { seq: all.length };
      }
      throw new Error(`Unexpected request ${path}`);
    },
  };
  return withOnboarding(api);
}

for (const direct of [false, true]) test(`empty ${direct ? "direct conversation" : "room"} stays stable during pending and completed polls`, async () => {
  const api = server([{...makeRoom("A"), is_direct:direct}]);
  api.history.set("A", []);
  const ui = await launch(api);
  const heading = ui.el("empty").querySelector("h2"), description = ui.el("empty").querySelector("p");
  const expectedHeading = direct ? "想先处理什么？" : "从一条消息开始";
  assert.equal(heading.textContent, expectedHeading);
  // Observe every assignment, including temporary copy shown across an await.
  const writes = [];
  for (const node of [heading, description]) {
    let text = node.textContent;
    Object.defineProperty(node, "textContent", {get:()=>text, set:value=>{writes.push(value);text=value;}});
  }
  const icon = ui.el("empty-conversation-icon");
  assert.equal(icon.hidden,direct);
  for (const path of ["/v1/member/list", "/v1/read"]) {
    let release;
    api.hook = requestPath => requestPath === path ? new Promise(resolve=>{release=resolve;}) : undefined;
    const pending = ui.refresh();
    await settle();
    assert.equal(typeof release, "function");
    const duringRequest = heading.textContent;
    release(path === "/v1/read" ? {messages:[],snapshot_seq:0,has_more:false} : {members:[],latest_seq:0});
    await pending;
    assert.equal(duringRequest, expectedHeading);
  }
  api.hook = null;
  await ui.refresh(); await ui.refresh(); await ui.draft("尚未发送");
  assert.deepEqual(writes, [], "unchanged welcome copy must retain its text nodes");
  assert.equal(icon.hidden,direct,"polling and typing must preserve the welcome icon visibility");
  assert.equal(ui.el("empty").hidden, false);
  assert.equal(ui.el("direct-suggestions").hidden, !direct);
  assert.equal(ui.el("platform-suggestions").hidden, false);
  assert.equal(api.calls.some(call=>call.path === "/v1/send"), false);
});

for (const direct of [true, false]) test(`platform onboarding sends one real request in the current ${direct ? "private conversation" : "room"}`, async () => {
  const room = {...makeRoom("A"),is_direct:direct};
  const api = server([room]);api.history.set("A", []);
  const ui = await launch(api);
  let release;
  api.hook = (path, data) => path === "/v1/send" ? new Promise(resolve => {release = () => {
    api.history.get("A").push(message(1,data.text));resolve({seq:1});
  };}) : undefined;
  await ui.el("onboard-gitlab").emit("click");await settle();
  assert.equal(typeof release,"function");
  await ui.el("onboard-gitlab").emit("click");await settle();
  const sends = api.calls.filter(c=>c.path === "/v1/send");
  assert.equal(sends.length,1,"repeated clicks must use the pending message lifecycle");
  assert.equal(sends[0].data.text,"帮我接入GitLab");
  assert.equal(sends[0].data.room_id,room.room_id);
  assert.equal(sends[0].data.room_instance,room.room_instance);
  assert.equal(sends[0].data.caller.kind,"human");
  assert.ok(sends[0].data.client_message_id);
  assert.equal(ui.el("settings-dialog").open,false);
  assert.equal(api.calls.some(c=>c.path.startsWith("/v1/platforms/onboarding/")),false);
  release();await settle();
  assert.equal(ui.el("platform-suggestions").hidden,true);
});

test("platform onboarding keeps an unsent draft and remains available with a shared account", async () => {
  const api = server([{...makeRoom("A"),is_direct:true}]);api.history.set("A", []);
  const originalHook = api.hook;
  api.hook = (path,...args) => path.startsWith("/v1/platforms?")
    ? {platforms:[{id:"shared-lark",provider:"lark",validation:{status:"valid"}}]}
    : originalHook?.(path,...args);
  const ui = await launch(api);
  await ui.draft("尚未发送的任务");
  await ui.el("onboard-lark").emit("click");await settle();
  assert.equal(ui.el("message-input").value,"尚未发送的任务");
  assert.equal(api.calls.some(c=>c.path === "/v1/send"),false);
  assert.equal(ui.el("direct-suggestions").hidden,false);
  assert.equal(ui.el("platform-suggestions").hidden,false);
  await ui.draft("");
  await ui.el("onboard-lark").emit("click");await settle();
  assert.equal(api.calls.find(c=>c.path === "/v1/send").data.text,"帮我接入飞书");
});

test("empty welcome copy follows conversation switches and renames", async () => {
  const api = server([{...makeRoom("Assistant"),is_direct:true},makeRoom("Room")]);
  for (const room of api.catalog.rooms) api.history.set(room.room_id, []);
  const ui = await launch(api), heading = ui.el("empty").querySelector("h2");
  await ui.select("Assistant");
  assert.equal(heading.textContent,"想先处理什么？");
  assert.equal(ui.el("empty-conversation-icon").hidden,true);
  await ui.select("Room");
  assert.equal(heading.textContent,"从一条消息开始");
  assert.equal(ui.el("empty-conversation-icon").textContent,"#");
  assert.equal(ui.el("empty-conversation-icon").hidden,false);
  assert.equal(ui.el("direct-suggestions").hidden,true);
  api.catalog.rooms[0].name="New assistant";
  await ui.refresh(); await ui.select("New assistant");
  assert.equal(heading.textContent,"想先处理什么？");
  assert.equal(ui.el("room-name").textContent,"New assistant");
  assert.equal(ui.el("empty-conversation-icon").hidden,true);
  assert.equal(ui.el("direct-suggestions").hidden,false);
});

test("rename updates title, navigation and reload while preserving identity, history and draft", async () => {
  const api = server([makeRoom("A")]), ui = await launch(api);
  const info = structuredClone(api.catalog.rooms[0]?.service);
  await ui.draft("Keep this draft");
  await ui.el("rename-room").emit("click");
  assert.equal(ui.el("rename-form").hidden, false);
  assert.equal(ui.el("room-name-row").hidden, true);
  assert.equal(ui.el("room-heading").hidden, false);
  assert.equal(ui.el("rename-room-name").value, "A");
  ui.el("rename-room-name").value = "  新名称  ";
  await ui.el("rename-form").emit("submit");
  assert.equal(ui.el("rename-form").hidden, true);
  assert.equal(ui.el("room-name").textContent, "新名称");
  assert.equal(ui.el("room-detail-name").textContent, "新名称");
  assert.equal(ui.el("message-input").placeholder, "发送给 新名称");
  assert.equal(ui.el("message-input-label").textContent, "发送给 新名称");
  assert.equal(ui.el("rename-room").attributes["aria-label"], "新名称，修改房间名称");
  assert.equal(ui.el("room-list").children[0].children[0].children[0].textContent, "新名称");
  assert.equal(ui.document.title, "新名称 · TeamX");
  assert.deepEqual(api.catalog.rooms[0]?.service, info);
  assert.equal(ui.el("message-input").value, "Keep this draft");
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("room-name").textContent, "新名称");
  assert.equal(reload.el("message-input").value, "Keep this draft");
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/rename").length, 1);
});

test("room detail rename cancels with Escape or the cancel button without saving", async () => {
  const api = server([makeRoom("A")]), ui = await launch(api);
  await ui.el("rename-room").emit("click");
  ui.el("rename-room-name").value = "Unsaved";
  await ui.el("rename-form").emit("keydown", { key: "Escape", isComposing: true });
  assert.equal(ui.el("rename-form").hidden, false);
  await ui.el("rename-form").emit("keydown", { key: "Escape" });
  assert.equal(ui.el("rename-form").hidden, true);
  assert.equal(ui.el("room-name-row").hidden, false);
  assert.equal(ui.el("room-name").textContent, "A");
  await ui.el("rename-room").emit("click");
  assert.equal(ui.el("rename-room-name").value, "A");
  await ui.el("cancel-rename").emit("click");
  assert.equal(ui.el("rename-form").hidden, true);
  assert.equal(api.calls.some(c => c.path === "/v1/rooms/rename"), false);
});

test("rename validates UTF-8 length, preserves edits on polling, and rejects a concurrent edit", async () => {
  const api = server([makeRoom("A")]), ui = await launch(api);
  await ui.el("rename-room").emit("click");
  for (const invalid of ["   ", "中".repeat(86)]) {
    ui.el("rename-room-name").value = invalid;
    await ui.el("rename-form").emit("submit");
    assert.equal(api.calls.some(c => c.path === "/v1/rooms/rename"), false);
    assert.equal(ui.el("rename-error").hidden, false);
  }
  ui.el("rename-room-name").value = "My edit";
  api.catalog.rooms[0].name = "Other tab";
  await ui.refresh();
  assert.equal(ui.el("rename-room-name").value, "My edit");
  await ui.el("rename-form").emit("submit");
  assert.equal(api.catalog.rooms[0].name, "Other tab");
  assert.match(ui.el("rename-error").textContent, /其他页面/);
  await ui.el("cancel-rename").emit("click");
  await ui.el("rename-room").emit("click");
  assert.equal(ui.el("rename-room-name").value, "Other tab");
});

test("lost rename response is read back without replay and late completion cannot affect another room", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]), ui = await launch(api);
  api.hook = (path, data) => {
    if (path !== "/v1/rooms/rename") return;
    api.catalog.rooms[0].name = data.name;
    throw new Error("lost after commit");
  };
  await ui.el("rename-room").emit("click");
  ui.el("rename-room-name").value = "Renamed A";
  await ui.el("rename-form").emit("submit");
  assert.equal(ui.el("room-name").textContent, "Renamed A");
  assert.match(ui.el("rename-error").textContent, /保存未确认/);
  await ui.refresh();
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/rename").length, 1);
  await ui.el("cancel-rename").emit("click");
  let rejectRename;
  api.hook = path => path === "/v1/rooms/rename" ? new Promise((_, reject) => { rejectRename = reject; }) : undefined;
  await ui.el("rename-room").emit("click");
  ui.el("rename-room-name").value = "Late A";
  const pending = ui.el("rename-form").emit("submit");
  await settle();
  await ui.select("B");
  await ui.refresh();
  assert.equal(ui.el("rename-form").hidden, true);
  rejectRename(new Error("late failure")); await pending;
  assert.equal(ui.el("room-name").textContent, "B");
  assert.equal(ui.el("rename-form").hidden, true);
});

test("conversation details toggle collapses the whole panel and retains the choice across reloads", async () => {
  const api = server([makeRoom("A")]), ui = await launch(api);
  const toggle = ui.el("conversation-open-details"), rail = ui.el("member-rail");
  assert.equal(toggle.attributes["aria-expanded"], "false"); assert.equal(rail.inert, true);
  await toggle.emit("click"); await settle();
  assert.equal(toggle.attributes["aria-expanded"], "true"); assert.equal(rail.inert, false);
  const calls = api.calls.length;
  await toggle.emit("click");
  assert.equal(toggle.attributes["aria-expanded"], "false");
  assert.equal(toggle.attributes["aria-label"], "设置"); assert.equal(rail.inert, true);
  assert.equal(rail.attributes["aria-hidden"], "true");
  assert.equal(api.calls.length, calls);
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("conversation-open-details").attributes["aria-expanded"], "false");
  assert.equal(reload.el("member-rail").inert, true);
  await reload.el("conversation-open-details").emit("click");
  assert.equal(reload.el("conversation-open-details").attributes["aria-expanded"], "true");
  assert.equal(reload.el("member-rail").inert, false);
  assert.equal(reload.el("toggle-rooms").attributes["aria-expanded"], "true");
});

test("conversation filters keep the current chat and draft while preserving mixed recency order", async () => {
  const fixed={...makeRoom("个人助理","fixed"),is_direct:true,last_message_at:"2026-11-01T01:00:00Z"};
  const direct={...makeRoom("临时助理","direct"),is_direct:true,last_message_at:"2026-11-01T03:00:00Z"};
  const room={...makeRoom("开发房间","room"),last_message_at:"2026-11-01T04:00:00Z"};
  const older={...makeRoom("旧房间","older"),last_message_at:"2026-11-01T02:00:00Z"};
  const api=server([room,direct,older,fixed]);
  api.catalog.default_assistant={status:"completed",room_id:fixed.room_id,room_instance:fixed.room_instance};
  const ui=await launch(api), names=()=>ui.el("room-list").children.map(row=>row.children[0].children[0].textContent);
  assert.deepEqual(names(),["个人助理","开发房间","临时助理","旧房间"]);
  assert.equal(ui.el("direct-group-title"),undefined);
  assert.equal(ui.el("room-group-title"),undefined);
  assert.equal(ui.el("conversation-filter-label").textContent,"消息");
  for (const filter of ["all", "direct", "room"]) {
    assert.equal(ui.el("conversation-count-"+filter),undefined,"filter options have no counts");
  }
  await ui.select("开发房间");await ui.draft("保留这个房间的草稿");
  const calls=api.calls.length;
  await ui.el("conversation-filter").emit("click");
  assert.equal(ui.el("conversation-filter-menu").hidden,false);
  await ui.el("conversation-filter-direct").emit("click");
  assert.deepEqual(names(),["个人助理","临时助理"]);
  assert.equal(ui.document.activeElement,ui.el("conversation-filter"));
  const search=ui.el("room-search");
  assert.equal(ui.el("room-search-panel").hidden,true);
  await ui.el("open-room-search").emit("click");
  assert.equal(ui.document.activeElement,search);
  assert.equal(ui.el("room-nav-heading").hidden,true);
  assert.equal(search.placeholder,"搜索私信");
  search.value=" 临时 ";await search.emit("input");
  assert.deepEqual(names(),["临时助理"]);
  search.value="开发";await search.emit("input");
  assert.deepEqual(names(),[]);
  assert.equal(ui.el("rooms-empty").textContent,"没有找到匹配的私信");
  await ui.el("room-search-panel").emit("keydown",{key:"Escape"});
  assert.equal(search.value,"");
  assert.deepEqual(names(),["个人助理","临时助理"]);
  assert.equal(api.calls.length,calls,"filtering never opens or writes to a conversation");
  assert.equal(ui.el("room-name").textContent,"开发房间");
  assert.equal(ui.el("message-input").value,"保留这个房间的草稿");
  assert.equal(ui.el("conversation-filter-label").textContent,"私信");
  assert.equal(ui.el("conversation-filter-direct").getAttribute("aria-checked"),"true");
  assert.equal(ui.el("conversation-filter-menu").hidden,true);
  assert.equal(ui.document.activeElement,ui.el("open-room-search"));
  assert.equal(ui.el("room-nav-heading").hidden,false);
  await ui.refresh();assert.deepEqual(names(),["个人助理","临时助理"]);
  await ui.el("conversation-filter-room").emit("click");
  assert.deepEqual(names(),["开发房间","旧房间"]);
  await ui.el("conversation-filter-all").emit("click");
  assert.deepEqual(names(),["个人助理","开发房间","临时助理","旧房间"]);
  assert.equal(ui.el("room-list").children[1].children[0].getAttribute("aria-current"),"true");
});

test("conversation filtering handles empty types and keyboard dismissal without hiding other conversations", async () => {
  const api=server([makeRoom("Team")]),ui=await launch(api);
  const search=ui.el("room-search");
  await ui.el("open-room-search").emit("click");
  search.value="teAM";await search.emit("input");
  assert.equal(ui.el("room-list").children.length,1);
  await ui.el("close-room-search").emit("click");
  assert.equal(search.value,"");
  assert.equal(ui.el("room-search-panel").hidden,true);
  await ui.el("conversation-filter").emit("keydown",{key:"ArrowDown"});
  assert.equal(ui.document.activeElement,ui.el("conversation-filter-all"));
  await ui.el("conversation-filter-menu").emit("keydown",{key:"End"});
  assert.equal(ui.document.activeElement,ui.el("conversation-filter-room"));
  await ui.el("conversation-filter-menu").emit("keydown",{key:"ArrowDown"});
  assert.equal(ui.document.activeElement,ui.el("conversation-filter-all"));
  await ui.el("conversation-filter-menu").emit("keydown",{key:"Escape"});
  assert.equal(ui.el("conversation-filter-menu").hidden,true);
  assert.equal(ui.document.activeElement,ui.el("conversation-filter"));
  await ui.el("conversation-filter-direct").emit("click");
  assert.equal(ui.el("room-list").children.length,0);
  assert.equal(ui.el("rooms-empty").hidden,false);assert.match(ui.el("rooms-empty").textContent,/暂无私信/);
  assert.equal(ui.el("room-name").textContent,"Team");
  await ui.el("conversation-filter").emit("click");
  await ui.el("new-room").emit("click");
  assert.equal(ui.el("conversation-filter-menu").hidden,true);
  assert.equal(ui.el("create-menu").hidden,false);
  await ui.el("conversation-filter-all").emit("click");
  assert.equal(ui.el("room-list").children.length,1);assert.equal(ui.el("rooms-empty").hidden,true);
});

test("room list displays and sorts by last message time, with creation time for empty rooms", async t => {
  t.mock.method(Date, "now", () => Date.parse("2026-11-01T12:00:00Z"));
  const a = { ...makeRoom("A"), last_message_at: "2026-11-01T09:02:46Z", updated_at: "2026-11-01T09:05:00Z" };
  const b = { ...makeRoom("B"), last_message_at: "2026-11-01T09:03:00Z", updated_at: "2026-11-01T09:04:00Z" };
  const empty = { ...makeRoom("Empty"), created_at: "2026-11-01T09:01:00Z", updated_at: "2026-11-01T09:06:00Z" };
  const api = server([a, b, empty]);
  api.history.set("A", [{ ...message(1, "MR closed"), created_at: a.last_message_at }]);
  api.history.set("Empty", []);
  const ui = await launch(api);
  const format = value => new Date(value).toLocaleTimeString("en-GB", { timeZone: "Asia/Shanghai", hour: "2-digit", minute: "2-digit", hour12: false });
  const list = () => ui.el("room-list").children.map(row => row.children[0]);
  assert.deepEqual(list().map(button => button.children[0].textContent), ["B", "A", "Empty"]);
  assert.equal(list()[1].children[1].textContent, format(a.last_message_at));
  assert.equal(list()[2].children[1].textContent, format(empty.created_at));
  assert.match(list()[1].children[1].title, /^最后消息：2026年11月1日.*17:02:46/);
  assert.match(list()[2].children[1].title, /^创建于：2026年11月1日.*17:01:00/);
  // Session/cursor writes do not change either the displayed date or ordering.
  a.updated_at = "2026-11-01T09:10:00Z";
  await ui.refresh();
  assert.deepEqual(list().map(button => button.children[0].textContent), ["B", "A", "Empty"]);
  assert.equal(list()[1].children[1].textContent, format(a.last_message_at));
  a.last_message_at = "2026-11-01T09:11:00Z";
  api.history.get("A").push({ ...message(2, "follow up"), created_at: a.last_message_at });
  await ui.refresh();
  assert.deepEqual(list().map(button => button.children[0].textContent), ["A", "B", "Empty"]);
  assert.equal(list()[0].children[1].textContent, format(a.last_message_at));
});

test("conversation list refreshes yesterday and year labels at system midnight without catalog changes", async t => {
  let now=Date.parse("2026-12-31T15:59:00Z");
  t.mock.method(Date,"now",()=>now);
  const recent={...makeRoom("Recent"),last_message_at:"2026-12-31T14:30:00Z"};
  const empty={...makeRoom("Empty"),created_at:"2026-12-30T10:00:00Z"};
  const older={...makeRoom("Older"),last_message_at:"2026-12-29T10:00:00Z"};
  const api=server([older,empty,recent]),ui=await launch(api);
  const labels=()=>ui.el("room-list").children.map(row=>row.children[0].children[1].textContent);
  assert.deepEqual(labels(),["22:30","昨天","12月29日"]);
  now=Date.parse("2026-12-31T16:01:00Z");await ui.refresh();
  assert.deepEqual(labels(),["昨天","2026年12月30日","2026年12月29日"]);
});

test("conversation timestamps remain separate from exceptional runtime and management states", async () => {
  const room=makeRoom("A"),api=server([room]),ui=await launch(api);
  const choice=()=>ui.el("room-list").children[0].children[0];
  assert.equal(choice().children[2].children[0].textContent,"房间已创建");
  room.runtime_status="closed";await ui.refresh();
  assert.equal(choice().children[2].children[0].textContent,"房间已创建");
  for(const [state,label] of [
    [{runtime_status:"opening"},"正在打开…"],
    [{runtime_status:"failed",runtime_error:"backend unavailable"},"暂时不可用"],
    [{runtime_status:"ready",runtime_error:"",busy:true},"会话操作进行中…"],
    [{busy:false,summary_status:"unavailable"},"会话摘要暂不可用"],
    [{busy:false,status:"creating"},"创建待完成 · 可重试原创建请求"],
    [{status:"deleting",busy:true},"正在删除…"],
  ]) {
    Object.assign(room,state);await ui.refresh();
    assert.match(choice().children[1].title,/^创建于：/);
    assert.equal(choice().children[2].children[0].textContent,label);
  }
});

test("conversation previews show latest text and author, creation hints and priority operation states", async () => {
  const team={...makeRoom("Team"),members:[{id:"reviewer",name:"审阅者",agent_name:"审阅者"}],last_message_at:"2026-11-01T09:00:00Z",
    last_message_preview:{author:{kind:"agent",id:"reviewer"},text:"完成审阅\n\t请确认下一步"}};
  const direct={...makeRoom("Direct"),is_direct:true,last_message_at:team.last_message_at,
    last_message_preview:{author:{kind:"human",id:"tester"},text:"检查一下"}};
  const empty=makeRoom("Empty"),emptyDirect={...makeRoom("Empty direct"),is_direct:true};
  const api=server([team,direct,empty,emptyDirect]),ui=await launch(api);
  const choice=name=>ui.el("room-list").children.find(row=>row.children[0].children[0].textContent===name).children[0];
  assert.equal(choice("Team").children[2].children[0].textContent,"审阅者：完成审阅 请确认下一步");
  const button=choice("Team");
  assert.ok(!button.title && !button.children[0].title && !button.children[2].title,"conversation content has no native hover hints");
  assert.equal(choice("Direct").children[2].children[0].textContent,"你：检查一下");
  assert.equal(choice("Empty").children[2].children[0].textContent,"房间已创建");
  assert.equal(choice("Empty direct").children[2].children[0].textContent,"私信已创建");
  direct.last_message_preview={author:{kind:"agent",id:"chief-of-staff"},text:"<img src=x> 已完成"};
  await ui.refresh();assert.equal(choice("Direct").children[2].children[0].textContent,"<img src=x> 已完成");
  direct.last_message_preview.text="## ✅ **简报已生成** [下载简报](https://example.org/report) #1160";
  await ui.refresh();
  assert.equal(choice("Direct").children[2].children[0].textContent,"✅ 简报已生成 下载简报 #1160");
  team.runtime_status="opening";await ui.refresh();
  assert.equal(choice("Team").children[2].children[0].textContent,"正在打开…");
  team.runtime_status="ready";team.last_message_preview.text="等待反馈";await ui.refresh();
  assert.equal(choice("Team").children[2].children[0].textContent,"审阅者：等待反馈");
  delete team.last_message_at;delete team.last_message_preview;await ui.refresh();
  assert.equal(choice("Team").children[2].children[0].textContent,"房间已创建");
  assert.match(choice("Team").children[1].title,/^创建于：/);
});

test("conversation previews resolve operator mentions consistently through name changes and reload", async () => {
  const owner = "owner_" + "a".repeat(32);
  const source = `@${owner} 好，@russellluo 请确认 @reviewer @${owner}2 user@${owner}`;
  const direct = {...makeRoom("Direct"),is_direct:true,
    last_message_preview:{author:{kind:"agent",id:"assistant"},text:source}};
  const group = {...makeRoom("Team"),last_message_preview:{author:{kind:"agent",id:"reviewer"},text:`@${owner} 收到`}};
  const api = server([direct,group]); api.catalog.operator = owner;
  let displayName = "russellluo";
  api.hook = path => path === "/v1/ui" ? {managed:true,installation_id:"installation-a",operator_display_name:displayName} : undefined;
  const names = new Map(), localStorage = {getItem:key=>names.get(key),setItem:(key,value)=>names.set(key,value),removeItem:key=>names.delete(key)};
  const ui = await launch(api,new Map(),{localStorage});
  const choice = (ui,name) => ui.el("room-list").children.find(row=>row.children[0].children[0].textContent===name).children[0];
  const check = (ui,name) => {
    const text = `@${name} 好，@${name} 请确认 @reviewer @${owner}2 user@${owner}`;
    assert.equal(choice(ui,"Direct").children[2].children[0].textContent,text);
    assert.ok(choice(ui,"Direct").getAttribute("aria-label").includes(text));
    assert.equal(choice(ui,"Team").children[2].children[0].textContent,`reviewer：@${name} 收到`);
  };
  check(ui,"russellluo");
  ui.el("user-display-name").value = "自定义 <img src=x>";
  await ui.el("user-name-form").emit("submit"); check(ui,"自定义 <img src=x>");
  check(await launch(api,new Map(),{localStorage}),"自定义 <img src=x>");
  const key = JSON.stringify(["teamx.user-name","installation-a",owner]);
  names.set(key,"另一个标签页");await ui.window.emit("storage",{key});check(ui,"另一个标签页");
  ui.el("user-display-name").value = "";await ui.el("user-name-form").emit("submit");check(ui,"russellluo");
  displayName = "";
  direct.last_message_preview.text = `@${owner} 收到`;
  await ui.refresh();
  assert.equal(choice(ui,"Direct").children[2].children[0].textContent,"@用户 收到");
  assert.equal(group.last_message_preview.text,`@${owner} 收到`);
  assert.equal(api.catalog.operator,owner);
});

test("settings and room creation dismiss only when the pointer starts and clicks outside the dialog", async () => {
  const api = server(), ui = await launch(api);
  for (const [opener, id] of [["open-settings", "settings-dialog"], ["new-team-room", "create-dialog"]]) {
    await ui.el(opener).emit("click");
    const dialog = ui.el(id);
    dialog.rect = { left: 100, top: 100, right: 500, bottom: 500 };
    const inside = { clientX: 200, clientY: 200 }, outside = { clientX: 20, clientY: 20 };
    const gesture = async (down, click, button = 0) => {
      await dialog.emit("pointerdown", { ...down, button });
      await dialog.emit("click", click);
    };
    await gesture(inside, inside); assert.equal(dialog.open, true);
    await gesture(inside, outside); assert.equal(dialog.open, true);
    await gesture(outside, inside); assert.equal(dialog.open, true);
    await gesture(outside, outside, 2); assert.equal(dialog.open, true);
    await dialog.emit("pointerdown", { ...outside, button: 0 });
    await dialog.emit("pointercancel"); await dialog.emit("click", outside);
    assert.equal(dialog.open, true);
    await gesture(outside, outside); assert.equal(dialog.open, false);
  }
  assert.equal(api.calls.some(call => /\/v1\/rooms\/(create|delete)|platforms\/(save|delete)/.test(call.path)), false);
});

test("empty catalog -> create -> A/B/A retains history, draft and quote; opening is never sent", async () => {
  const api = server(), ui = await launch(api);
  assert.equal(ui.el("rooms-empty").hidden, false);
  assert.equal(ui.el("runtime-field"), undefined);
  await ui.create("A");
  assert.equal(ui.el("room-name").textContent, "A");
  assert.equal(ui.el("message-input").value, "Opening");
  assert.equal(api.calls.filter(c => c.path === "/v1/send").length, 0);
  await ui.draft("draft-A");
  // Quoting uses the actual rendered message handler in a later read.
  api.history.get(api.catalog.rooms[0]?.service.room_id).push(message(1, "quote-A"));
  await ui.refresh();
  const article = ui.el("messages").children.find(el => el.id === "message-1");
  await article.querySelector(".reply-button").emit("click");
  await ui.create("B");
  assert.equal(ui.el("message-input").value, "Opening");
  assert.equal(ui.el("reply-context").hidden, true);
  await ui.draft("draft-B"); await ui.select("A");
  assert.equal(ui.el("message-input").value, "draft-A");
  assert.equal(ui.el("reply-context").hidden, false);
  assert.match(ui.el("reply-label").textContent, /quote-A/);
  await ui.select("B"); assert.equal(ui.el("message-input").value, "draft-B");
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("message-input").value, "draft-B");
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/create").length, 2);
});

test("a late A send response cannot clear B's draft or post with B's identity", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]), ui = await launch(api);
  let resolveSend;
  api.hook = path => path === "/v1/send" ? new Promise(resolve => { resolveSend = resolve; }) : undefined;
  await ui.draft("send-A"); const sending = ui.el("compose").emit("submit");
  await settle(); await ui.select("B"); await ui.draft("draft-B");
  resolveSend({ seq: 2 }); await sending;
  assert.equal(ui.el("message-input").value, "draft-B");
  assert.equal(ui.el("send").getAttribute("aria-label"), "发送");
  const sent = api.calls.filter(call => call.path === "/v1/send");
  assert.equal(sent.length, 1); assert.equal(sent[0].data.room_instance, "instance-A");
  await ui.select("A"); assert.equal(ui.el("message-input").value, "");
});

test("quote preview separates author and text, locates its source and cancels without losing the draft", async () => {
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"原消息\n\t第二行")]);
  const ui=await launch(api);await ui.draft("保留正文");
  const source=ui.el("messages").children.find(el=>el.id==="message-1");
  await source.querySelector(".reply-button").emit("click");
  assert.equal(ui.el("reply-author").textContent,"引用 reviewer 的消息");
  assert.equal(ui.el("reply-sequence").textContent,"#1");
  assert.equal(ui.el("reply-label").textContent,"原消息 第二行");
  assert.equal(ui.document.activeElement,ui.el("message-input"));
  await ui.el("reply-preview").emit("click");
  assert.equal(source.scrollIntoViewCount,1);assert.equal(source.classList.contains("flash"),true);
  const restored=await launch(api,ui.saved);
  assert.equal(restored.el("reply-author").textContent,"引用 reviewer 的消息");
  assert.equal(restored.el("reply-label").textContent,"原消息 第二行");
  await restored.el("cancel-reply").emit("click");
  assert.equal(restored.el("reply-context").hidden,true);
  assert.equal(restored.el("message-input").value,"保留正文");
  assert.equal(restored.document.activeElement,restored.el("message-input"));
  const cancelled=await launch(api,restored.saved);
  assert.equal(cancelled.el("reply-context").hidden,true);assert.equal(cancelled.el("message-input").value,"保留正文");
});

test("lost send is isolated and explicit retry retains the original epoch after A/B/A", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]), ui = await launch(api);
  await ui.el("messages").children.find(el=>el.id==="message-1").querySelector(".reply-button").emit("click");
  api.hook = path => path === "/v1/send" ? Promise.reject(new Error("response lost")) : undefined;
  await ui.el("compose-more").emit("click");
  await ui.el("plan-tasks").emit("click");
  await ui.draft("uncertain-A"); await ui.el("compose").emit("submit");
  const original = api.calls.find(call => call.path === "/v1/send").data;
  assert.equal(original.reply_to,1);assert.equal(ui.el("cancel-reply").disabled,true);
  assert.equal(original.plan_tasks,true);
  assert.equal(ui.el("cancel-plan-tasks").disabled,true);
  await ui.el("cancel-reply").emit("click");assert.equal(ui.el("reply-context").hidden,false);
  await ui.select("B"); await ui.draft("B stays editable");
  assert.equal(ui.el("cancel-plan-tasks").hidden,true);
  assert.equal(ui.el("message-input").readOnly, false);
  await ui.select("A");
  assert.equal(ui.el("message-input").value, "uncertain-A");
  assert.equal(ui.el("cancel-plan-tasks").hidden,false);
  assert.equal(ui.el("message-input").readOnly, true);
  api.hook = null; await ui.el("compose").emit("submit");
  assert.deepEqual(api.calls.filter(c => c.path === "/v1/send").at(-1).data, original);
  assert.equal(ui.el("send-error").textContent, "");
  assert.equal(ui.el("message-input").value, "");
  assert.equal(api.history.get("A").at(-1).text, "uncertain-A");
});

test("lost create response is found by create_id, survives reload and needs explicit activation", async () => {
  const api = server(), request = api.request;
  let lost = false;
  api.request = async (path, data) => {
    const result = await request(path, data);
    if (path === "/v1/rooms/create" && !lost) { lost = true; throw new Error("lost after commit"); }
    return result;
  };
  const ui = await launch(api);
  await ui.create("A");
  assert.equal(api.catalog.rooms.length, 1); assert.equal(api.catalog.rooms[0]?.service, undefined);
  assert.equal(ui.el("retry-management").textContent, "进入已创建房间");
  const reload = await launch(api, ui.saved);
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/open").length, 0);
  await reload.el("retry-management").emit("click"); await settle();
  assert.equal(reload.el("room-name").textContent, "A");
  assert.equal(reload.el("message-input").value, "Opening");
  assert.equal(api.catalog.rooms.length, 1);
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/create").length, 1);
});

test("duplicate clicks and failed opening preserve the current running room", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  delete api.catalog.rooms[1].service; api.catalog.rooms[1].runtime_status = "closed";
  const ui = await launch(api);
  let activate;
  api.hook = (path, data) => {
    if (path !== "/v1/rooms/open") return;
    activate = data;
    const receipt = { ...data, status: "running" };
    api.opens.set(data.open_id, receipt);
    return receipt;
  };
  await ui.select("B"); await ui.select("B");
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/open").length, 1);
  assert.equal(ui.el("message-input").readOnly, false);
  assert.match(ui.el("management-notice").textContent, /尚未确认/);
  api.catalog.busy = false;
  api.catalog.rooms[1].runtime_status = "opening";
  await ui.refresh();
  assert.equal(ui.el("management-notice").textContent, "正在打开会话…");
  assert.ok(ui.el("retry-management").hidden);
  api.opens.set(activate.open_id, { ...activate, status: "failed", error: "assembly failed" });
  await ui.refresh();
  assert.equal(ui.el("room-name").textContent, "A");
  assert.equal(ui.el("management-notice").textContent, "暂时无法打开该会话，历史消息已保留。");
  assert.equal(ui.el("open-details").hidden, false);
  assert.equal(ui.el("open-error").textContent, "assembly failed");
  assert.equal(api.catalog.rooms.length, 2);
});

test("a delayed history page cannot overwrite a locally selected room", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  api.history.set("A", [message(60, "last A")]);
  const ui = await launch(api);
  await ui.draft("A draft");
  let resolveHistory;
  api.hook = (path, data) => path === "/v1/read" && data.snapshot_seq !== undefined
    ? new Promise(resolve => { resolveHistory = resolve; }) : undefined;
  const history = ui.el("load-history").emit("click"); await settle();
  // A different tab performs the management action; this tab only polls it.
  await ui.select("B");
  await ui.refresh(); await ui.draft("B draft");
  resolveHistory({ messages: [message(2, "late A")], snapshot_seq: 59, has_more: false }); await history;
  assert.equal(ui.el("room-name").textContent, "B");
  assert.equal(ui.el("message-input").value, "B draft");
  assert.equal(ui.el("messages").children.some(el => el.id === "message-2"), false);
});

test("a partial create retries the same request and never allocates a second ID", async () => {
  const api = server(), actual = api.request;
  let first = true;
  api.request = async (path, payload) => {
    if (path === "/v1/rooms/create" && first) {
      first = false;
      const room = await actual(path, payload);
      api.catalog.rooms[0].status = "creating";
      throw new Error("disk unavailable after index commit");
    }
    if (path === "/v1/rooms/create") api.catalog.rooms[0].status = "ready";
    return actual(path, payload);
  };
  const ui = await launch(api); await ui.create("A");
  const id = api.calls.find(c => c.path === "/v1/rooms/create").data.create_id;
  await ui.el("retry-management").emit("click"); await settle();
  const creates = api.calls.filter(c => c.path === "/v1/rooms/create");
  assert.equal(creates.length, 2); assert.equal(creates[1].data.create_id, id);
  assert.equal(api.catalog.rooms.length, 1);
  assert.equal(ui.el("room-name").textContent, "A");
});

test("opening response loss and reload keep the original open_id without replay", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  delete api.catalog.rooms[1].service; api.catalog.rooms[1].runtime_status = "closed";
  let first = true;
  api.hook = (path, data) => {
    if (path !== "/v1/rooms/open") return;
    if (first) { first = false; return Promise.reject(new Error("connection lost before receipt")); }
    return { ...data, status: "failed", error: "interrupted operation" };
  };
  const ui = await launch(api); await ui.select("B");
  const original = api.calls.find(c => c.path === "/v1/rooms/open").data;
  api.catalog.service_epoch = "restarted-manager";
  const reload = await launch(api, ui.saved);
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/open").length, 1);
  await reload.el("retry-management").emit("click"); await settle();
  const retried = api.calls.filter(c => c.path === "/v1/rooms/open").at(-1).data;
  assert.equal(retried.open_id, original.open_id);
  assert.equal(retried.service_epoch, "restarted-manager");
  assert.equal(reload.el("room-name").textContent, "A");
  assert.equal(reload.el("management-notice").textContent, "暂时无法打开该会话，历史消息已保留。");
  assert.equal(reload.el("open-details").hidden, false);
  assert.equal(reload.el("open-error").textContent, "interrupted operation");
});

test("room creation starts with people and requires a fresh choice after a preset changes or disappears", async () => {
  const api = server();
  const team = api.catalog.teams[0];
  team.members = [{id:"reviewer",name:"Reviewer"}];
  const ui = await launch(api);
  await ui.el("new-room").emit("click"); await ui.el("new-team-room").emit("click"); await settle();
  assert.match(ui.el("assistant-count").textContent,/暂无助理/);
  assert.match(ui.el("choose-team").textContent,/体验多人协作/);
  assert.ok(ui.el("create-room").disabled && !ui.el("create-first-assistant").hidden);
  await ui.el("choose-team").emit("click");
  const select = ui.el("team");
  assert.equal(select.value,"");
  assert.ok(select.required && ui.el("create-room").disabled);
  select.value = team.id; await select.emit("change");
  assert.equal(ui.el("team-description").textContent,"Example");
  assert.equal(ui.el("team-members").children[0].textContent,"Reviewer");
  assert.equal(ui.el("create-room").disabled,false);
  team.description = "Custom team"; await ui.el("team-refresh").emit("click");
  assert.equal(select.value,"");
  assert.match(ui.el("team-description").textContent,/重新选择/);
  assert.ok(ui.el("create-room").disabled && ui.el("create-assistant-fields").inert);
  select.value = team.id; await select.emit("change");
  api.catalog.teams = []; await ui.refresh();
  assert.ok(ui.el("create-room").disabled && ui.el("create-assistant-fields").inert);
  assert.doesNotMatch(ui.el("team-description").textContent,/team.json/);
  await ui.el("choose-assistants").emit("click"); await settle();
  assert.ok(ui.el("choose-team").hidden && !select.required && select.disabled);
  assert.equal(api.calls.some(c=>c.path==="/v1/rooms/create"),false);
  await ui.el("create-first-assistant").emit("click");
  assert.equal(ui.el("create-title").textContent,"新建助理");
});

test("a failed assistant read leaves presets usable and submits only the chosen team", async () => {
  const api=server();
  api.hook=path=>{ if (path==="/v1/rooms/assistants") throw Error("暂不可用"); };
  const ui=await launch(api);
  await ui.el("new-room").emit("click");await ui.el("new-team-room").emit("click");await settle();
  assert.match(ui.el("assistant-count").textContent,/无法读取/);
  await ui.el("choose-team").emit("click");
  ui.el("team").value="sample"; await ui.el("team").emit("change");
  await ui.el("create-form").emit("submit"); await settle();
  const create=api.calls.find(call=>call.path==="/v1/rooms/create").data;
  assert.equal(create.team_id,"sample");
  assert.deepEqual(Object.keys(create).sort(),["caller","create_id","name","service_epoch","team_id"]);
  assert.equal(ui.el("message-input").value,"Opening");
});

test("unconfirmed discussion restart blocks new rooms but permits explicit retry with its original ID", async () => {
  const api = server([makeRoom("A")]);
  const ui = await launch(api);
  let first = true;
  api.hook = (path, data) => {
    if (path !== "/v1/discussion/restart") return;
    if (first) { first = false; return Promise.reject(new Error("lost response")); }
    return { id: data.restart_id, status: "completed" };
  };
  await ui.el("restart-discussion").emit("click");
  assert.equal(ui.el("new-room").disabled, true);
  assert.equal(ui.el("restart-discussion").disabled, false);
  await ui.el("restart-discussion").emit("click");
  const calls = api.calls.filter(call => call.path === "/v1/discussion/restart");
  assert.equal(calls.length, 2); assert.deepEqual(calls[1].data, calls[0].data);
  assert.equal(ui.el("new-room").disabled, false);
});

const mentionElement = (ui, seq) => ui.el("messages").children.find(el => el.id === `message-${seq}`);
const mentionHighlighted = (ui, seq) => mentionElement(ui, seq).classList.contains("mentioned");
async function visibleMessages(ui, seqs) {
  for (const el of ui.el("messages").children) {
    el.rect = { top: 200, bottom: 280, left: 0, right: 300, width: 300, height: 80 };
    if (seqs.some(seq => el.id === `message-${seq}`)) el.rect = { ...el.rect, top: 0, bottom: 80 };
  }
  await ui.el("timeline").emit("scroll");
}

test("opening clears ordinary persistent unread; the current review count and fixed divider survive rendering", async () => {
  const api=server([makeRoom("A"),makeRoom("B")]);
  api.history.set("A",[message(1,"ordinary"),message(2,"@tester question"),message(3,"ordinary"),message(4,"@tester another"),
    {...message(5,"@tester own"),author:{kind:"human",id:"tester"}},message(6,"ordinary")]);
  const ui=await launch(api);await settle();
  assert.match(ui.el("view-mention").textContent,/有人 @我 · 2 条/);
  const divider=()=>ui.el("messages").children.find(el=>el.className==="new-message-divider");
  const original=divider();assert.ok(original);
  assert.equal(ui.el("messages").children[ui.el("messages").children.indexOf(original)+1].id,"message-1");
  await visibleMessages(ui,[3,4]);assert.equal(mentionHighlighted(ui,4),false);
  assert.match(ui.el("view-mention").textContent,/有人 @我 · 1 条/);
  await visibleMessages(ui,[2]);assert.equal(mentionHighlighted(ui,2),false);
  assert.match(ui.el("view-mention").textContent,/2 条新消息/);
  await ui.clock.advance(300);await ui.refresh();
  // Force the ordinary renderer to run again with different display metadata.
  api.hook=path=>path==="/v1/ui"?{managed:true,operator_display_name:"新的显示名"}:undefined;
  await ui.refresh();
  assert.match(ui.el("view-mention").textContent,/2 条新消息/);assert.equal(divider(),original);
  const saved=[...api.humanReads.values()][0];assert.equal(saved.opened,6);assert.deepEqual(saved.seen,new Set([2,4]));
  await ui.el("view-mention").emit("click");assert.equal(mentionElement(ui,1).scrollIntoViewCount,1);
  await visibleMessages(ui,[1]);assert.match(ui.el("view-mention").textContent,/1 条新消息/);
  await ui.refresh();assert.match(ui.el("view-mention").textContent,/1 条新消息/);
  await ui.select("B");await ui.select("A");
  assert.equal(ui.el("mention-notice").hidden,true);assert.equal(divider(),undefined);
});

test("natural viewing confirms mentions without dwell, and unviewed mentions persist across exit and reload", async () => {
  const api=server([makeRoom("A"),makeRoom("B")]);
  api.history.set("A",[1,2,3,4,5].map(seq=>message(seq,"@tester question")));
  const ui=await launch(api);await visibleMessages(ui,[4,5]);
  assert.equal(mentionHighlighted(ui,4),false);assert.equal(mentionHighlighted(ui,5),false);
  assert.match(ui.el("view-mention").textContent,/3 条/);
  await ui.clock.advance(300);
  const batch=api.calls.find(c=>c.path==="/v1/human-read/confirm").data;
  assert.deepEqual(batch.mention_seen_seqs,[4,5]);assert.equal(batch.opened_through,5);
  await ui.select("B");await ui.select("A");
  assert.match(ui.el("view-mention").textContent,/有人 @我 · 3 条/);
  const reload=await launch(api,ui.saved);
  assert.match(reload.el("view-mention").textContent,/3 条/);
  assert.equal(mentionHighlighted(reload,4),false);
  await reload.el("view-mention").emit("click");assert.equal(mentionElement(reload,1).scrollIntoViewCount,1);
  assert.equal(mentionHighlighted(reload,1),true,"clicking without successful display never confirms");
  await visibleMessages(reload,[1,2,3]);assert.equal(reload.el("mention-notice").hidden,true);
  assert.equal(api.calls.some(c=>c.path==="/v1/read/confirm"),false);
});

test("a displayed click target confirms immediately and the direction follows its position",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"@tester question")]);
  const ui=await launch(api),node=mentionElement(ui,1);
  await ui.el("timeline").emit("scroll");assert.match(ui.el("view-mention").textContent,/^↓/);
  node.scrollIntoView=options=>{assert.equal(options.behavior,"instant");node.rect={top:0,bottom:80,left:0,right:300,width:300,height:80};};
  await ui.el("view-mention").emit("click");
  assert.equal(mentionHighlighted(ui,1),false);assert.equal(ui.el("mention-notice").hidden,true);
});

test("reading receipts synchronize across independent pages without replacing nodes, scrolling or clearing local ordinary review", async () => {
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"ordinary"),message(2,"ordinary"),message(3,"@tester question")]);
  const phone=await launch(api),desktop=await launch(api),node=mentionElement(desktop,3);
  desktop.el("timeline").scrollTop=31;desktop.el("jump-latest").hidden=true;
  await visibleMessages(phone,[2,3]);await phone.clock.advance(300);await desktop.refresh();await settle();
  assert.match(desktop.el("view-mention").textContent,/2 条新消息/);
  assert.equal(mentionElement(desktop,3),node);assert.equal(mentionHighlighted(desktop,3),false);
  assert.equal(desktop.el("timeline").scrollTop,31);assert.equal(desktop.el("jump-latest").hidden,true);
  const receipt=api.calls.find(c=>c.path==="/v1/human-read/confirm").data;
  assert.deepEqual(receipt.mention_seen_seqs,[3]);assert.equal(receipt.opened_through,3);
});

test("failed confirmations preserve optimistic review through old polls and retry the original increment", async () => {
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"@tester question")]);
  const ui=await launch(api);let attempts=0;
  api.hook=path=>{if(path==="/v1/human-read/confirm" && ++attempts===1)throw Object.assign(Error("busy"),{code:"busy"});};
  await visibleMessages(ui,[1]);await ui.clock.advance(300);
  assert.equal(ui.el("mention-notice").hidden,true);assert.equal(ui.el("human-read-notice").hidden,true);
  await ui.refresh();assert.equal(ui.el("mention-notice").hidden,true);
  await ui.draft("still sendable");assert.equal(ui.el("send").disabled,false);
  await ui.clock.advance(1000);
  const batches=api.calls.filter(c=>c.path==="/v1/human-read/confirm");
  assert.equal(batches.length,2);assert.deepEqual(batches[1].data,batches[0].data);
  assert.equal(ui.el("human-read-notice").hidden,true);
});

test("switching rooms cancels pending sync hints from the previous room", async () => {
  const api=server([makeRoom("A"),makeRoom("B")]);
  const ui=await launch(api);
  const paths=["/v1/human-read/state","/v1/platforms/interactions/list"];
  const start=api.calls.length;
  api.hook=path=>{if(paths.includes(path))throw Error("offline");};
  await ui.refresh();await settle();
  for(const path of paths)assert.ok(api.calls.slice(start).some(call=>call.path===path));
  api.hook=null;await ui.select("B");await ui.clock.advance(60000);
  for(const id of ["human-read-notice","platform-interaction-error"])assert.equal(ui.el(id).hidden,true);
});

test("reading retries stay quiet for a minute and a pause replaces the muted hint", async () => {
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"@tester question")]);
  const ui=await launch(api),hint=ui.el("human-read-notice");
  let code="busy";
  api.hook=path=>{if(path==="/v1/human-read/confirm")throw Object.assign(Error(code),{code});};
  await visibleMessages(ui,[1]);await ui.clock.advance(300);
  await ui.clock.advance(59999);assert.equal(hint.hidden,true);
  await ui.clock.advance(1);assert.match(hint.textContent,/阅读状态暂未同步/);
  assert.ok(hint.classList.contains("notice-retrying"));
  code="human_read_unavailable";await ui.clock.advance(30000);
  assert.match(hint.textContent,/确认已暂停/);
  assert.equal(hint.classList.contains("notice-retrying"),false);
});

test("unavailable reading storage pauses writes while messages, members and sending continue", async () => {
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"@tester question")]);
  const ui=await launch(api);
  api.hook=path=>{if(path==="/v1/human-read/confirm")throw Object.assign(Error("storage"),{code:"human_read_unavailable"});};
  await visibleMessages(ui,[1]);await ui.clock.advance(300);
  for(let i=0;i<4;i++){api.history.get("A").push(message(i+2,"new reply"));await ui.refresh();await ui.clock.advance(1500);}
  assert.equal(api.calls.filter(c=>c.path==="/v1/human-read/confirm").length,1);
  assert.match(ui.el("human-read-notice").textContent,/确认已暂停/);
  assert.ok(mentionElement(ui,5));assert.equal(ui.el("sync-error").hidden,true);
  await ui.draft("send during reading failure");await ui.el("compose").emit("submit");
  assert.equal(api.calls.filter(c=>c.path==="/v1/send").length,1);
});

test("entry metadata timeout is independent of chat, retries once available, and ignores late responses",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"@tester question")]);
  let release,blocked=true;
  api.hook=(path,data)=>path==="/v1/human-read/state" && blocked ? new Promise(resolve=>{release=resolve;}) : undefined;
  const ui=await launch(api);await visibleMessages(ui,[]);
  for(let i=0;i<3;i++)await ui.refresh();
  assert.equal(api.calls.filter(c=>c.path==="/v1/human-read/state").length,1);
  api.history.get("A").push(message(2,"ordinary"));await ui.refresh();
  assert.ok(mentionElement(ui,2));await ui.draft("ready");assert.equal(ui.el("send").disabled,false);
  assert.equal(api.calls.some(c=>c.data?.opened_through),false);
  await ui.clock.advance(5000);assert.equal(ui.el("human-read-notice").hidden,true);
  blocked=false;await ui.clock.advance(1000);await ui.refresh();await settle();
  release({});await settle();assert.equal(mentionHighlighted(ui,1),true);
  assert.match(ui.el("view-mention").textContent,/有人 @我/);
});

test("entry K is fixed while initial observations and K+1 messages survive a delayed metadata response",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"ordinary"),message(2,"@tester question")]);
  let release;
  api.hook=(path,data)=>path==="/v1/human-read/state" && data.include_new_messages ? new Promise(resolve=>{release=resolve;}) : undefined;
  const ui=await launch(api);await visibleMessages(ui,[1]);
  api.history.get("A").push(message(3,"ordinary later"));await ui.refresh();
  release({version:2,...identity(makeRoom("A")),operator_id:"tester",revision:0,snapshot_seq:2,cleared_through:0,opened_through:0,
    mention_seen_seqs:[],unseen_mention_seqs:[2],new_message_seqs:[1,2],unread_count:2,mention_count:1});await settle();
  await ui.clock.advance(300);
  assert.equal(api.calls.find(c=>c.path==="/v1/human-read/confirm").data.opened_through,2);
  await visibleMessages(ui,[2]);assert.match(ui.el("view-mention").textContent,/1 条新消息/);
  await ui.refresh();assert.match(ui.el("view-mention").textContent,/1 条新消息/);
});

test("mobile list ends a visit, while details and background retain its bookmark and pause observation",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"ordinary"),message(2,"@tester question"),message(3,"ordinary")]);
  const ui=await launch(api);await ui.clock.advance(300);
  ui.window.innerWidth=390;await ui.window.emit("resize");
  await ui.el("conversation-open-details").emit("click");await visibleMessages(ui,[2]);
  assert.equal(mentionHighlighted(ui,2),true);
  await ui.el("close-mobile-members").emit("click");assert.equal(mentionHighlighted(ui,2),false);
  assert.match(ui.el("view-mention").textContent,/2 条新消息/);
  ui.document.hidden=true;await ui.document.emit("visibilitychange");
  await visibleMessages(ui,[1]);assert.match(ui.el("view-mention").textContent,/2 条新消息/);
  ui.document.hidden=false;await ui.document.emit("visibilitychange");await settle();
  assert.match(ui.el("view-mention").textContent,/1 条新消息/);
  await ui.clock.advance(300);await ui.el("mobile-back-to-rooms").emit("click");await ui.select("A");await settle();
  assert.equal(ui.el("mention-notice").hidden,true);
});

test("foreground, focus, half-viewport clipping, keyboard and modal gates apply without a dwell timer",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"@tester question")]);
  const ui=await launch(api),node=mentionElement(ui,1);
  ui.document.focused=false;await visibleMessages(ui,[1]);assert.equal(mentionHighlighted(ui,1),true);
  ui.document.focused=true;node.rect={top:99,bottom:179,left:0,right:300,width:300,height:80};
  await ui.window.emit("focus");assert.equal(mentionHighlighted(ui,1),true,"one pixel is insufficient");
  ui.window.visualViewport={offsetTop:0,offsetLeft:0,width:390,height:60};
  node.rect={top:50,bottom:130,left:0,right:300,width:300,height:80};
  await ui.window.emit("resize");assert.equal(mentionHighlighted(ui,1),true);
  ui.el("create-dialog").showModal();ui.window.visualViewport.height=500;
  await ui.window.emit("resize");assert.equal(mentionHighlighted(ui,1),true);
  ui.el("create-dialog").close();await ui.document.emit("close");
  assert.equal(mentionHighlighted(ui,1),false);
});

test("tall messages need half the available viewport and legacy browser read progress is ignored",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"@tester question")]);
  const saved=new Map([[JSON.stringify(["teamx.mentions","instance-A","tester"]),"2"]]);
  const ui=await launch(api,saved);assert.equal(mentionHighlighted(ui,1),true);
  mentionElement(ui,1).rect={top:-450,bottom:550,left:0,right:300,width:300,height:1000};
  await ui.el("timeline").emit("scroll");assert.equal(mentionHighlighted(ui,1),false);
});

test("leaving discards unsent increments and late entry metadata cannot initialize another room",async()=>{
  const api=server([makeRoom("A"),makeRoom("B")]);
  api.history.set("A",[message(1,"@tester question")]);api.history.set("B",[message(1,"ordinary")]);
  let release;api.hook=(path,data)=>path==="/v1/human-read/state" && data.room_id==="A" ? new Promise(resolve=>{release=resolve;}) : undefined;
  const ui=await launch(api);await visibleMessages(ui,[1]);await ui.select("B");
  release({version:2,...identity(makeRoom("A")),operator_id:"tester",revision:0,snapshot_seq:1,cleared_through:0,opened_through:0,
    mention_seen_seqs:[],unseen_mention_seqs:[1],new_message_seqs:[1],unread_count:1,mention_count:1});
  await settle();await ui.clock.advance(300);
  assert.equal(api.calls.filter(c=>c.path==="/v1/human-read/confirm" && c.data.room_id==="A").length,0);
  api.hook=null;await ui.select("A");assert.equal(mentionHighlighted(ui,1),true);
});

test("new arrivals preserve history position and advance ordinary position only after returning to latest",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"ordinary")]);
  const ui=await launch(api);await ui.clock.advance(300);
  ui.el("timeline").scrollHeight=2000;ui.el("timeline").scrollTop=20;
  const divider=ui.el("messages").children.find(el=>el.className==="new-message-divider");
  api.history.get("A").push(message(2,"ordinary new"),message(3,"@tester new"));await ui.refresh();
  assert.equal(ui.el("timeline").scrollTop,20);assert.equal(ui.el("jump-latest").hidden,false);
  await visibleMessages(ui,[3]);assert.match(ui.el("view-mention").textContent,/2 条新消息/);
  await ui.clock.advance(300);assert.equal([...api.humanReads.values()][0].opened,1);
  assert.equal(ui.el("messages").children.find(el=>el.className==="new-message-divider"),divider);
  await ui.el("jump-latest").emit("click");await ui.clock.advance(300);
  assert.equal([...api.humanReads.values()][0].opened,3);
  await ui.refresh();assert.match(ui.el("view-mention").textContent,/2 条新消息/);
});

test("a cleared entry divider disappears permanently and new arrivals never recreate it",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"ordinary"),message(2,"@tester question"),message(3,"ordinary")]);
  const ui=await launch(api);await ui.clock.advance(300);
  assert.ok(ui.el("messages").children.some(el=>el.className==="new-message-divider"));
  api.clearedThrough=2;
  api.hook=(path,data)=>path==="/v1/read" ? {messages:api.history.get("A").filter(m=>m.seq>Math.max(2,data.after||0)),
    snapshot_seq:api.history.get("A").at(-1).seq,cleared_through:2,has_more:false} : undefined;
  await ui.refresh();assert.equal(ui.el("messages").children.some(el=>el.className==="new-message-divider"),false);
  assert.match(ui.el("view-mention").textContent,/1 条新消息/);
  api.history.get("A").push(message(4,"ordinary later"));await ui.refresh();
  assert.equal(ui.el("messages").children.some(el=>el.className==="new-message-divider"),false);
  assert.match(ui.el("view-mention").textContent,/2 条新消息/);
});

test("an initially empty visit establishes its divider once on arrival and follows visible latest messages",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[]);
  const ui=await launch(api);assert.equal(ui.el("mention-notice").hidden,true);
  api.history.get("A").push(message(1,"ordinary"));await ui.refresh();
  const divider=ui.el("messages").children.find(el=>el.className==="new-message-divider");assert.ok(divider);
  await visibleMessages(ui,[1]);assert.equal(ui.el("mention-notice").hidden,true);
  await ui.clock.advance(300);assert.equal([...api.humanReads.values()][0].opened,1);
  api.history.get("A").push(message(2,"ordinary"));await ui.refresh();await visibleMessages(ui,[2]);await ui.clock.advance(300);
  assert.equal([...api.humanReads.values()][0].opened,2);
  assert.equal(ui.el("messages").children.find(el=>el.className==="new-message-divider"),divider);
});

test("returning from the mobile list captures anew but waits for foreground focus before opening",async()=>{
  const api=server([makeRoom("A")]);api.history.set("A",[message(1,"ordinary"),message(2,"@tester question")]);
  const ui=await launch(api);await ui.clock.advance(300);
  ui.window.innerWidth=390;await ui.window.emit("resize");await ui.el("mobile-back-to-rooms").emit("click");
  api.history.get("A").push(message(3,"ordinary later"));ui.document.focused=false;
  await ui.select("A");await ui.clock.advance(300);
  assert.equal([...api.humanReads.values()][0].opened,2);
  assert.match(ui.el("view-mention").textContent,/有人 @我 · 1 条/);
  ui.document.focused=true;await ui.window.emit("focus");await ui.clock.advance(300);
  assert.equal([...api.humanReads.values()][0].opened,3);
  await visibleMessages(ui,[2]);assert.match(ui.el("view-mention").textContent,/1 条新消息/);
});

test("explicit single-room bootstrap retains composer and member addition without management navigation", async () => {
  const room = makeRoom("single"), api = server([room]);
  api.history.set(room.room_id, []);
  api.hook = path => path === "/v1/ui" ? { ...api.catalog.rooms[0]?.service, operator: "tester", profiles: ["runtime"] } : undefined;
  const ui = await launch(api);
  assert.equal(ui.el("room-nav").hidden, true);
  assert.equal(ui.el("toggle-add").hidden, false);
  assert.equal(ui.el("room-name").textContent, "single");
  assert.equal(ui.el("platform-suggestions").hidden, true);
  assert.equal(ui.el("onboard-lark"),undefined);
  assert.equal(api.calls.some(call=>call.path === "/v1/send"),false);
  await ui.draft("single draft"); assert.equal(ui.el("send").disabled, false);
});

test("member list and activity details share the right sidebar, with back, collapse and room changes stopping reads", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]), members = [];
  api.hook = (path, request) => {
    if (path === "/v1/member/list") return { members: structuredClone(members) };
    if (path === "/v1/member/activity") {
      const member = members.find(item => item.membership_id === request.membership_id);
      assert.ok(member);
      return structuredClone({ member, current_output: { result: { events: [{ seq: 1, kind: "text", text: member.agent_id }] } } });
    }
  };
  const ui = await launch(api), toggle = ui.el("conversation-open-details"), panel = ui.el("activity-dialog");
  await toggle.emit("click"); await settle();
  const list = ui.el("member-list-view");
  const reads = () => api.calls.filter(call => call.path === "/v1/member/activity");
  const open = async () => {
    await ui.el("members").children[1].querySelector(".member-summary").emit("click"); await ui.el("agent-tab-activity").emit("click"); await settle();
  };
  assert.equal(ui.el("toggle-activity"), undefined); assert.equal(list.hidden, false);
  members.push(...["observer", "reviewer"].map((id, index) => ({ agent_id: id, membership_id: `generation-${id}`,
    status: index ? "running" : "idle", runner: { profile: "runtime" }, execution: { active: !!index, agent: { turn_number: 1 } } })));
  await ui.refresh(); await settle();
  await open();
  assert.equal(panel.open, true); assert.equal(panel.modal, false);
  assert.equal(toggle.attributes["aria-expanded"], "true"); assert.equal(list.hidden, true); assert.equal(list.inert, true);
  assert.equal(ui.selectedAgent().membership_id, "generation-reviewer"); assert.equal(ui.el("activity-title").textContent, "reviewer · 设置");
  assert.equal(ui.el("activity-member"), undefined);
  await ui.el("close-activity").emit("click");await ui.el("members").children[0].querySelector(".member-summary").emit("click");await ui.el("agent-tab-activity").emit("click");await settle();
  assert.equal(ui.selectedAgent().membership_id, "generation-observer"); assert.equal(reads().at(-1).data.agent_id, "observer");
  assert.equal(ui.el("activity-title").textContent,"observer · 设置");
  await ui.el("close-activity").emit("click"); await settle();
  assert.equal(panel.open, false); assert.equal(list.hidden, false); assert.equal(list.inert, false);
  const closedReads = reads().length; await ui.refresh(); await settle(); assert.equal(reads().length, closedReads);
  await open();
  await panel.emit("keydown", { key: "Escape" }); await settle();
  assert.equal(panel.open, false); assert.equal(list.hidden, false);
  await open();
  await toggle.emit("click"); await settle();
  assert.equal(panel.open, false); assert.equal(ui.el("member-rail").inert, true);
  const collapsedReads = reads().length; await ui.refresh(); await settle(); assert.equal(reads().length, collapsedReads);
  await ui.el("execution-text").children[0].children[0].emit("click"); await settle();
  assert.equal(panel.open, true); assert.equal(ui.el("member-rail").inert, false);
  assert.equal(toggle.attributes["aria-expanded"], "true"); assert.equal(list.hidden, true);
  await ui.select("B");
  assert.equal(panel.open, false); assert.equal(list.hidden, false);
  await open();
  members.length = 0; await ui.refresh(); await settle();
  assert.equal(panel.open, false); assert.equal(list.hidden, false);
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("activity-dialog").open, false);
});

test("desktop defaults scale with the workspace and keep the conversation list stable when opening details", async () => {
  const ui = await launch(server([makeRoom("A")]));
  const workspace = ui.el("workspace");
  const width = side => Number.parseFloat(workspace.style.getPropertyValue(`--${side}-open-width`));
  assert.ok(workspace.classList.contains("members-collapsed"));
  const initial = width("rooms");
  await ui.el("conversation-details").emit("click"); await settle();
  assert.equal(width("rooms"), initial);
  for (const [total,left,right] of [[1024,232,288],[1600,288,352],[2560,336,400],[1440,initial,317]]) {
    workspace.clientWidth = total; await ui.window.emit("resize");
    assert.deepEqual([width("rooms"),width("members")], [left,right]);
  }
});

test("shared sidebar drag resizing clamps width, persists it and supports keyboard resizing", async () => {
  const api = server([makeRoom("A")]), ui = await launch(api);
  await ui.el("conversation-details").emit("click"); await settle();
  const handle = ui.el("member-resizer"), workspace = ui.el("workspace"), rail = ui.el("member-rail");
  rail.clientWidth = 320;
  workspace.style.setProperty("--members-open-width", "320px");
  rail.getBoundingClientRect = () => ({ width: Number.parseFloat(workspace.style.getPropertyValue("--members-open-width")) || rail.clientWidth });
  const calls = api.calls.length;
  await handle.emit("pointerdown", { button: 0, pointerId: 1, clientX: 1000 });
  assert.equal(handle.hasPointerCapture(1), true); assert.equal(workspace.classList.contains("resizing-members"), true);
  await handle.emit("pointermove", { pointerId: 2, clientX: 0 });
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "320px");
  await handle.emit("pointermove", { pointerId: 1, clientX: 820 });
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "500px");
  assert.equal(handle.attributes["aria-valuenow"], "500");
  await handle.emit("pointerup", { pointerId: 1 });
  assert.equal(handle.hasPointerCapture(1), false); assert.equal(workspace.classList.contains("resizing-members"), false);
  assert.equal(api.calls.length, calls);
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("workspace").style.getPropertyValue("--members-open-width"), "500px");
  const afterReloadCalls = api.calls.length;
  workspace.clientWidth = 1200; await ui.window.emit("resize");
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "500px","shrink the automatic list before a manually sized panel");
  assert.equal(workspace.style.getPropertyValue("--rooms-open-width"), "220px");
  workspace.clientWidth = 800; await ui.window.emit("resize");
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "220px");
  workspace.clientWidth = 1600; await ui.window.emit("resize");
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "500px");
  await handle.emit("pointerdown", { button: 0, pointerId: 3, clientX: 1000 });
  await handle.emit("pointermove", { pointerId: 3, clientX: -5000 });
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "720px");
  await handle.emit("pointermove", { pointerId: 3, clientX: 5000 });
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "220px");
  await handle.emit("pointercancel", { pointerId: 3 });
  assert.equal(workspace.classList.contains("resizing-members"), false);
  await handle.emit("keydown", { key: "ArrowLeft" });
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "240px");
  await handle.emit("keydown", { key: "End" });
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "720px");
  await handle.emit("keydown", { key: "Home" });
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "220px");
  await handle.emit("keydown", { key: "ArrowRight" });
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "220px");
  ui.window.innerWidth = 390;
  await handle.emit("pointerdown", { button: 0, pointerId: 4, clientX: 300 });
  assert.equal(handle.hasPointerCapture(4), false);
  assert.equal(api.calls.length, afterReloadCalls);
});

test("left sidebar resizing persists, shares the message-space budget, and preserves preferences on narrow windows", async () => {
  const api = server([makeRoom("A")]), ui = await launch(api);
  await ui.el("conversation-details").emit("click"); await settle();
  const workspace = ui.el("workspace"), handle = ui.el("room-resizer");
  const start = ui.el("room-rail").getBoundingClientRect().width;
  await handle.emit("pointerdown", { button: 0, pointerId: 10, clientX: start });
  await handle.emit("pointermove", { pointerId: 11, clientX: 1000 });
  assert.equal(workspace.style.getPropertyValue("--rooms-open-width"), `${start}px`);
  await handle.emit("pointermove", { pointerId: 10, clientX: 320 });
  await handle.emit("lostpointercapture", { pointerId: 10 });
  assert.equal(workspace.style.getPropertyValue("--rooms-open-width"), "320px");
  assert.equal(workspace.classList.contains("resizing-rooms"), false);
  assert.equal(JSON.parse(ui.saved.get("teamx.room-panels")).roomWidth, 320);
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("workspace").style.getPropertyValue("--rooms-open-width"), "320px");
  const afterReloadCalls = api.calls.length;
  workspace.clientWidth = 800; await ui.window.emit("resize");
  assert.equal(workspace.style.getPropertyValue("--rooms-open-width"), "200px");
  assert.equal(workspace.style.getPropertyValue("--members-open-width"), "220px");
  assert.equal(JSON.parse(ui.saved.get("teamx.room-panels")).roomWidth, 320);
  workspace.clientWidth = 1440; await ui.window.emit("resize");
  assert.equal(workspace.style.getPropertyValue("--rooms-open-width"), "320px");
  await handle.emit("keydown", { key: "Home" });
  assert.equal(workspace.style.getPropertyValue("--rooms-open-width"), "200px");
  await handle.emit("keydown", { key: "ArrowRight" });
  assert.equal(workspace.style.getPropertyValue("--rooms-open-width"), "220px");
  await handle.emit("keydown", { key: "End" });
  assert.equal(workspace.style.getPropertyValue("--rooms-open-width"), "360px");
  await ui.el("toggle-rooms").emit("click");
  await handle.emit("pointerdown", { button: 0, pointerId: 12, clientX: 52 });
  assert.equal(handle.hasPointerCapture(12), false);
  assert.equal(api.calls.length, afterReloadCalls);
});

test("execution hints open the matching member activity without sending or changing execution", async () => {
  const api = server([{...makeRoom("A"),members:[{id:"reviewer",name:"审查员"},{id:"developer",name:"开发者"}]}]);
  const members = ["reviewer", "developer"].map((id, index) => ({ agent_id: id, membership_id: `generation-${id}`,
    status: index ? "waiting" : "running", read_through: 0, unread_count: 1, runner: { profile: "runtime" },
    execution: { active: !index, agent: { turn_number: 1 } } }));
  api.hook = (path, request) => {
    if (path === "/v1/member/list") return { members: structuredClone(members) };
    if (path === "/v1/member/activity") {
      const member = members.find(item => item.membership_id === request.membership_id);
      assert.ok(member);
      return structuredClone({ member, [member.execution.active ? "current_output" : "last_output"]:
        { result: { events: [{ seq: 1, kind: "text", text: `activity-${member.agent_id}` }] } } });
    }
  };
  const ui = await launch(api);
  assert.equal(ui.el("members").children[0].querySelector(".member-name").textContent, "reviewer");
  assert.equal(ui.el("members").children[0].querySelector(".member-profile").textContent, "审查员");
  assert.equal(ui.el("execution-avatars").children.length,2);
  const buttons = () => ui.el("execution-text").children.map(row => row.children[0]);
  const reads = () => api.calls.filter(call => call.path === "/v1/member/activity");
  const open = async button => {
    await button.emit("click"); await settle();
    assert.equal(ui.el("activity-dialog").open, true);
  };
  const close = async () => { await ui.el("close-activity").emit("click"); await settle(); };
  assert.equal(buttons()[0].children[1].textContent, "reviewer");
  assert.match(ui.el("execution-phase").textContent, /处理中/);
  assert.equal(ui.el("browser-confirmation").hidden,true);
  members[0].browser_confirming = true;
  await ui.refresh(); await settle();
  assert.equal(ui.el("browser-confirmation").hidden,false);
  ui.el("browser-extension-help").open = true;
  delete members[0].browser_confirming;
  await ui.refresh(); await settle();
  assert.equal(ui.el("browser-confirmation").hidden,true);
  assert.equal(ui.el("browser-extension-help").open,false);
  await open(buttons()[0]);
  assert.equal(ui.el("activity-title").textContent, "reviewer · 设置");
  assert.equal(ui.selectedAgent()?.membership_id, "generation-reviewer");
  assert.equal(reads().at(-1).data.membership_id, members[0].membership_id);
  assert.equal(ui.el("activity-timeline").children[0].children[1].children[0].textContent, "activity-reviewer");
  await close();
  members[1].status = "running"; members[1].execution.active = true;
  await ui.refresh(); await settle();
  assert.deepEqual(buttons().map(button => button.children[1].textContent), ["reviewer", "developer"]);
  await open(buttons()[1]); assert.equal(ui.selectedAgent()?.membership_id, members[1].membership_id); await close();
  const oldButton = buttons()[1];
  members[1].membership_id = "replacement-developer";
  await ui.refresh(); await settle();
  assert.notEqual(buttons()[1], oldButton);
  const before = reads().length; await oldButton.emit("click"); await settle();
  assert.equal(reads().length, before); assert.equal(ui.el("activity-dialog").open, false);
  await open(buttons()[1]); assert.equal(reads().at(-1).data.membership_id, "replacement-developer"); await close();
  members[0].status = "idle"; members[0].execution.active = false;
  members[1].status = "waiting"; members[1].execution.active = false;
  await ui.refresh(); await settle();
  assert.equal(buttons()[0].children[1].textContent, "developer");
  assert.equal(ui.el("execution-phase").textContent, "等待执行");
  await open(buttons()[0]); assert.equal(ui.selectedAgent()?.membership_id, members[1].membership_id); await close();
  assert.equal(api.calls.some(call => /^\/v1\/(send|member\/(run|pause|cancel))$/.test(call.path)), false);
});


test("stop icon cancels only the current execution and hides the hint after settlement", async () => {
  const api = server([makeRoom("A")]);
  const member = { agent_id:"reviewer", membership_id:"generation-reviewer", status:"running", runner:{profile:"runtime"},
    execution:{active:true, paused:false, execution_id:7, agent:{turn_number:6}} };
  let accept;
  api.hook = (path, data) => {
    if (path === "/v1/member/list") return {members:[structuredClone(member)]};
    if (path === "/v1/member/activity") return {member:structuredClone(member)};
    if (path === "/v1/member/cancel") {
      assert.equal(data.agent_id, member.agent_id); assert.equal(data.membership_id, member.membership_id);
      assert.equal(data.execution_id, 7); assert.equal(data.room_instance,"instance-A");
      return new Promise(resolve => accept = () => {member.execution.stopping=true;resolve(structuredClone(member.execution));});
    }
  };
  const ui = await launch(api);
  const stop = () => ui.el("execution-text").children.map(row => row.children[1]).find(child => child.dataset.stopMember);
  const detail = () => ui.el("execution-text").children.map(row => row.children[0]).find(child => child.dataset.activityMember);
  const original = stop();
  assert.equal(original.getAttribute("aria-label"), "停止 reviewer");
  await detail().emit("click"); await settle();
  assert.deepEqual(ui.el("agent-actions").children.map(button => button.textContent), ["暂停"]);
  const pending = original.emit("click"); await settle();
  assert.equal(stop().disabled,true); assert.match(elementText(detail()),/正在停止/);
  await original.emit("click"); await settle();
  assert.equal(api.calls.filter(call => call.path === "/v1/member/cancel").length,1);
  accept(); await pending;
  assert.match(elementText(detail()),/正在停止/);
  assert.doesNotMatch(elementText(ui.el("execution-text")),/已停止/);
  member.status="idle";member.execution.active=false;member.execution.stopping=false;delete member.execution.execution_id;
  await ui.refresh();
  assert.equal(elementText(ui.el("execution-text")),"");
  assert.equal(ui.el("execution-hint").hidden,true);
  assert.equal(ui.el("timeline-wrap").classList.contains("has-activity"),false);
  await ui.refresh();
  assert.equal(ui.el("execution-hint").hidden,true);
  assert.equal(member.execution.paused,false);
  await ui.draft("纠正：只检查，不要修改"); await ui.el("compose").emit("submit");
  member.status="waiting";await ui.refresh();
  assert.match(ui.el("execution-phase").textContent,/等待执行/);
  assert.doesNotMatch(elementText(ui.el("execution-text")),/已停止/);
  member.status="running";member.execution.active=true;member.execution.execution_id=8;
  await ui.refresh();
  assert.match(ui.el("execution-phase").textContent,/处理中/);assert.equal(stop().disabled,false);
  await original.emit("click");
  assert.equal(api.calls.filter(call => call.path === "/v1/member/cancel").length,1);
  assert.equal(api.calls.some(call => /^\/v1\/member\/(pause|run)$/.test(call.path)),false);
});

test("stop icons isolate members and unconfirmed requests never replay on refresh", async () => {
  const api = server([makeRoom("A")]);
  const members = ["reviewer","developer"].map((id,index) => ({agent_id:id, membership_id:`member-${id}`, status:"running",
    runner:{profile:"runtime"},execution:{active:true,paused:false,execution_id:index+1,agent:{turn_number:0}}}));
  let fail = true;
  api.hook = (path,data) => {
    if (path === "/v1/member/list") return {members:structuredClone(members)};
    if (path === "/v1/member/cancel") {
      assert.equal(data.membership_id,"member-developer"); assert.equal(data.execution_id,2);
      if (fail) throw new Error("response lost");
      members[1].execution.stopping=true;
      return structuredClone(members[1].execution);
    }
  };
  const ui = await launch(api);
  await ui.el("execution-toggle").emit("click");
  const stop = id => ui.el("execution-list").children.flatMap(group => group.children[1]?.children || [])
    .map(row => row.children[1]).find(child => child.dataset.stopMember===`member-${id}`);
  await stop("developer").emit("click");
  assert.match(elementText(ui.el("execution-text")),/停止未确认/);
  assert.equal(stop("reviewer").disabled,false);assert.equal(stop("developer").disabled,false);
  await ui.refresh();await ui.refresh();
  assert.equal(api.calls.filter(call => call.path === "/v1/member/cancel").length,1);
  members[1].status="idle";members[1].execution.active=false;
  await ui.refresh();
  assert.match(ui.el("execution-phase").textContent,/停止未确认/);
  assert.match(elementText(ui.el("execution-list")),/developer[\s\S]*停止未确认/);
  assert.equal(stop("reviewer").disabled,false);
  members[1].status="running";members[1].execution.active=true;
  await ui.refresh();
  fail=false;await stop("developer").emit("click");
  assert.equal(stop("developer").disabled,true);assert.equal(stop("reviewer").disabled,false);
  members[1].status="idle";members[1].execution.active=false;members[1].execution.stopping=false;
  await ui.refresh();
  assert.doesNotMatch(elementText(ui.el("execution-text")),/developer|已停止/);
  assert.equal(stop("reviewer").disabled,false);
});

test("late stop responses cannot change another Room or a replacement member", async () => {
  const api = server([makeRoom("A"),makeRoom("B")]);
  const member = {agent_id:"reviewer",membership_id:"member-reviewer",status:"running",runner:{profile:"runtime"},
    execution:{active:true,paused:false,execution_id:1,agent:{turn_number:0}}};
  let accept;
  api.hook = (path,data) => {
    if (path === "/v1/member/list") return {members:[structuredClone(member)]};
    if (path === "/v1/member/cancel") return new Promise(resolve => accept=()=>resolve({active:false,paused:false}));
  };
  const ui = await launch(api);
  const stop = () => ui.el("execution-text").children.map(row => row.children[1]).find(child => child.dataset.stopMember);
  const original = stop(), pending = original.emit("click");await settle();
  await ui.select("B");accept();await pending;
  await original.emit("click");
  assert.doesNotMatch(elementText(ui.el("execution-text")),/已停止|正在停止/);
  const old = stop();member.membership_id="replacement";await ui.refresh();await old.emit("click");
  assert.equal(api.calls.filter(call => call.path === "/v1/member/cancel").length,1);
});

test("activity updates each tool call in place across interleaved events, completion and retention", async () => {
  const api = server([makeRoom("A")]);
  const member = { agent_id: "reviewer", membership_id: "generation-1", status: "running", read_through: 0,
    unread_count: 1, runner: { profile: "runtime" }, execution: { active: true, agent: { turn_number: 1 } } };
  const result = { events: [
    { seq: 1, kind: "thought", text: "检查文件" },
    { seq: 2, kind: "tool", tool: { id: "shell", title: "运行测试", status: "in_progress", input: "go test" } },
    { seq: 3, kind: "thought", text: "等待结果" },
    { seq: 4, kind: "text", text: "处理中" },
  ] };
  let output = { member, current_output: { result } };
  api.hook = path => path === "/v1/member/list" ? { members: [member] }
    : path === "/v1/member/activity" ? structuredClone(output) : undefined;
  const ui = await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click"); await ui.el("agent-tab-activity").emit("click");
  await settle();
  assert.equal(ui.el("activity-timeline").hidden, false);
  const rows = () => ui.el("activity-timeline").children;
  const titles = () => rows().map(row => row.children[0].children[0].textContent);
  assert.deepEqual(titles(), ["思考", "工具 · 运行测试", "思考", "内部回复"]);
  const [thought, tool, laterThought, reply] = rows();
  const tail = ui.el("activity-running");
  assert.equal(tool.querySelectorAll("svg").length, 1);
  assert.equal(tail.hidden, true);
  assert.deepEqual(rows().map(row => row.open), [false, false, false, true]);
  thought.open = true; tool.open = true; reply.open = false;
  result.events[0].text += "，准备测试";
  result.events.push({ seq: 5, kind: "tool", tool: { id: "shell", title: "运行测试", status: "completed", output: "tests passed" } });
  result.events.push({ seq: 6, kind: "text", text: "<script>literal reply</script>" });
  await ui.refresh(); await settle();
  assert.equal(rows()[0], thought); assert.equal(rows()[1], tool); assert.equal(rows()[3], reply);
  assert.deepEqual(rows().slice(0, 4).map(row => row.open), [true, true, false, false]);
  assert.equal(thought.children[1].children[0].textContent, "检查文件，准备测试");
  assert.deepEqual(titles(), ["思考", "工具 · 运行测试", "思考", "内部回复", "内部回复"]);
  assert.equal(tool.children[0].children[1].textContent, "已完成");
  assert.equal(tool.querySelectorAll("svg").length, 0);
  assert.equal(tail.hidden, false);
  assert.equal(tool.children[1].children[2].textContent, "go test");
  assert.equal(tool.children[1].children[4].textContent, "tests passed");
  assert.equal(rows()[4].children[1].children[0].textContent, "<script>literal reply</script>");
  result.events.push({ seq: 7, kind: "tool", tool: { id: "other", title: "运行测试", status: "failed" } });
  member.execution.active = false;
  result.stopReason = "end_turn";
  result.text = "处理中<script>literal reply</script>";
  output = { member, last_output: { result } };
  await ui.refresh(); await settle();
  assert.equal(rows().length, 6);
  assert.equal(rows()[5].children[0].children[1].textContent, "失败");
  assert.equal(tool.children[0].children[1].textContent, "已完成");
  assert.equal(rows()[0], thought); assert.equal(rows()[3].open, false);
  assert.equal(ui.el("activity-output-title").textContent, "最近回合 · 已完成");
  assert.equal(tail.hidden, true);
  result.events = result.events.slice(2); result.eventsTruncated = true;
  await ui.refresh(); await settle();
  assert.equal(rows().length, 5); assert.equal(rows()[0], laterThought); assert.equal(rows()[1], reply);
  assert.equal(ui.el("activity-timeline-truncated").hidden, false);
  member.execution.agent.turn_number = 2; member.execution.active = true;
  output = { member, current_output: { result: { events: [] } } };
  await ui.refresh(); await settle();
  assert.equal(rows().length, 0); assert.equal(ui.el("activity-timeline").hidden, false);
  assert.equal(ui.el("activity-timeline-empty").textContent, "等待模型或工具活动…");
  output.current_output.result.events.push({ seq: 1, kind: "text", text: "新回合" });
  await ui.refresh(); await settle();
  assert.equal(rows().length, 1); assert.notEqual(rows()[0], thought); assert.equal(rows()[0].open, true);
  await ui.el("close-activity").emit("click"); await settle();
  assert.equal(rows().length, 0);
});

test("activity keeps the previous reply separate and advances live timers without polling", async () => {
  const api = server([makeRoom("A")]);
  const member = { agent_id: "worker", membership_id: "generation-1", status: "running", read_through: 1,
    unread_count: 0, runner: { profile: "runtime" }, execution: { active: true, execution_id: 2, turn_budget: { used: 2, limit: 10 },
      agent: { turn_number: 1, turn: { status: "completed" } } } };
  const output = { member, current_output: { elapsed_ms: 59000, result: { events: null } },
    last_output: { result: { text: "第一回合回复", textTruncated: true } } };
  api.hook = path => path === "/v1/member/list" ? { members: [member] }
    : path === "/v1/member/activity" ? structuredClone(output) : undefined;
  const ui = await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");
  await ui.el("agent-tab-activity").emit("click"); await settle();
  assert.equal(ui.el("activity-turn").textContent, "2 · 运行中");
  assert.equal(ui.el("activity-timeline-empty").textContent, "等待模型或工具活动…");
  const previous = ui.el("activity-previous");
  assert.equal(previous.hidden, false);
  assert.equal(previous.open, false);
  previous.open = true;
  assert.equal(ui.el("activity-previous-text").textContent, "第一回合回复");
  assert.equal(ui.el("activity-previous-truncated").hidden, false);
  const rows = () => ui.el("activity-timeline").children;
  assert.equal(rows().length, 0);
  delete output.last_output;
  const tool = { seq: 2, kind: "tool", tool: { title: "go test", status: "in_progress", elapsedMs: 3000 } };
  output.current_output.result = { activitySummary: true, events: [tool] };
  await ui.refresh(); await settle();
  assert.equal(ui.el("activity-summary").hidden, false);
  assert.equal(ui.el("activity-output-title").textContent, "当前回合 · 运行中");
  assert.equal(rows()[0].tag, "div");
  assert.match(elementText(rows()[0]), /go test\s+执行中/);
  assert.equal(previous.open, true);
  assert.equal(ui.el("activity-previous-text").textContent, "第一回合回复");
  const requests = () => api.calls.filter(c => c.path === "/v1/member/activity");
  assert.equal(requests().at(-1).data.execution_id, 2);
  const count = requests().length;
  const running = rows()[0];
  assert.equal(ui.el("activity-elapsed").textContent, "59秒");
  await ui.clock.advance(1000);
  assert.equal(ui.el("activity-elapsed").textContent, "1分0秒");
  assert.equal(running.children[0].children[2].textContent, "4秒");
  assert.equal(requests().length, count);
  tool.tool.status = "completed"; tool.tool.elapsedMs = 4600;
  const missed = { seq: 1, kind: "tool", tool: { title: "git diff", status: "completed" } };
  output.last_output = { elapsed_ms: 61000, result: { activitySummary: true, events: [missed, tool], text: "第二回合回复", stopReason: "end_turn" } };
  delete output.current_output;
  member.execution.active = false;
  await ui.refresh(); await settle();
  assert.match(elementText(rows()[0]), /git diff/);
  assert.equal(rows()[1], running);
  assert.equal(previous.hidden, true);
  assert.equal(ui.el("activity-previous-text").textContent, "");
  await ui.clock.advance(1000);
  assert.equal(ui.el("activity-elapsed").textContent, "1分1秒");
  assert.equal(running.children[0].children[2].textContent, "4秒");
  assert.match(elementText(rows()[1]), /已完成/);
  assert.equal(rows().length, 3);
  assert.match(elementText(rows()[2]), /第二回合回复/);
  assert.equal(ui.el("activity-turn").textContent, "2 · 已完成");
  output.last_output.result = { events: null, text: "第二回合回复", stopReason: "end_turn" };
  await ui.refresh(); await settle();
  assert.equal(ui.el("activity-summary").hidden, true);
  assert.match(elementText(rows()[0]), /第二回合回复/);
  output.last_output.result.events = "invalid";
  await ui.refresh(); await settle();
  assert.equal(ui.el("activity-notice").textContent, "活动记录格式无效，无法显示。");
});

test("activity distinguishes running, stopping and stopped while preserving real failures", async () => {
  const api = server([makeRoom("A")]);
  const member = {agent_id:"reviewer",membership_id:"generation-reviewer",status:"running",read_through:0,unread_count:1,
    runner:{profile:"runtime"},execution:{active:true,stopping:false,error:"",agent:{turn_number:1,turn:{status:"running"}}}};
  const result = {events:[{seq:1,kind:"thought",text:"检查配置"}]};
  let output = {member,current_output:{result}};
  api.hook = path => path === "/v1/member/list" ? {members:[structuredClone(member)]}
    : path === "/v1/member/activity" ? structuredClone(output) : undefined;
  const ui = await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");
  await ui.el("agent-tab-activity").emit("click");await settle();
  assert.equal(ui.el("activity-output-title").textContent,"当前回合 · 运行中");
  const thought = ui.el("activity-timeline").children[0];thought.open=true;
  member.execution.stopping=true;await ui.refresh();await settle();
  assert.equal(ui.el("activity-output-title").textContent,"当前回合 · 正在停止");
  assert.equal(ui.el("activity-running").hidden,true);
  assert.equal(ui.el("activity-status").textContent,"正在停止");
  result.events=[];await ui.refresh();await settle();
  assert.equal(ui.el("activity-timeline-empty").textContent,"等待当前执行结束…");
  output={member};await ui.refresh();await settle();
  assert.equal(ui.el("activity-notice").textContent,"等待当前执行结束…");

  result.events=[{seq:1,kind:"thought",text:"检查配置"}];result.stopReason="cancelled";
  const raw = "context canceled\nDSH turn cancelled";
  member.status="idle";member.execution.active=false;member.execution.stopping=false;
  member.execution.agent.turn.status="interrupted";
  output={member,last_output:{result,error:raw}};
  await ui.refresh();await settle();
  assert.equal(ui.el("activity-output-title").textContent,"最近回合 · 已停止");
  assert.equal(ui.el("activity-turn").textContent,"1 · 已停止");
  assert.equal(ui.el("activity-stop").hidden,true);
  assert.equal(ui.el("activity-output-error").hidden,true);
  assert.equal(ui.el("activity-execution-error").hidden,true);
  assert.equal(ui.el("activity-timeline").children[0].children[1].children[0].textContent,"检查配置");
  assert.equal(output.last_output.error,raw); // Presentation does not rewrite diagnostics.

  for (const failure of ["context deadline exceeded",`${raw}\nbackend cleanup failed`]) {
    member.execution.error=failure;output.last_output.error=failure;
    member.execution.session_reset_required=failure.includes("cleanup");
    await ui.refresh();await settle();
    assert.equal(ui.el("activity-output-title").textContent,"最近回合 · 执行失败");
    assert.equal(ui.el("activity-output-error").hidden,false);
    assert.equal(ui.el("activity-output-error").textContent,"该回合未能完成，可查看诊断详情。");
    assert.match(ui.el("activity-execution-error").textContent,/对话和任务记录已保留/);
    assert.equal(ui.el("activity-diagnostic-error").textContent,failure);
    assert.equal(ui.el("activity-diagnostics").hidden,false);
  }
  member.execution.error="";member.execution.session_reset_required=false;
  member.execution.agent.turn.status="failed";
  await ui.refresh();await settle();
  assert.equal(ui.el("activity-output-error").hidden,false);
  assert.equal(ui.el("activity-output-title").textContent,"最近回合 · 执行失败");
  output.last_output.error="";await ui.refresh();await settle();
  assert.equal(ui.el("activity-output-title").textContent,"最近回合 · 执行失败");

  member.execution.agent.turn.status="completed";
  output.last_output.error="";result.stopReason="end_turn";
  await ui.refresh();await settle();
  assert.equal(ui.el("activity-output-title").textContent,"最近回合 · 已完成");
  assert.equal(ui.el("activity-output-error").hidden,true);
});

test("activity follows appended spans and growing replies, pauses while reading earlier activity and resumes at the bottom", async () => {
  const api = server([makeRoom("A")]);
  const member = { agent_id: "reviewer", membership_id: "generation-1", status: "running", read_through: 0,
    unread_count: 1, runner: { profile: "runtime" }, execution: { active: true, agent: { turn_number: 1 } } };
  const result = { events: [{ seq: 1, kind: "text", text: "正在检查文件。" }] };
  let output = { member, current_output: { result } };
  let failedRead = false;
  api.hook = path => path === "/v1/member/list" ? { members: [member] }
    : path === "/v1/member/activity" ? failedRead ? Promise.reject(new Error("offline")) : structuredClone(output) : undefined;
  const ui = await launch(api), body = ui.el("activity-body"), jump = ui.el("activity-jump-latest");
  // Simulate browser layout growth and scrollTop clamping. Heights change only
  // after the real renderer updates its rows, including an existing text span.
  body.clientHeight = 200;
  let top = 0;
  Object.defineProperty(body, "scrollHeight", { get: () => ui.el("activity-output").hidden ? 200 :
    300 + ui.el("activity-timeline").children.reduce((height, row) => height + 90 + row.children[1].children[0].textContent.length, 0) });
  Object.defineProperty(body, "scrollTop", { get: () => top, set: value => { top = Math.max(0, Math.min(value, body.scrollHeight - body.clientHeight)); } });
  const atBottom = () => assert.equal(body.scrollTop, body.scrollHeight - body.clientHeight);
  const open = async () => {
    await ui.el("members").children[0].querySelector(".member-summary").emit("click"); await ui.el("agent-tab-activity").emit("click"); await settle();
  };
  await open(); atBottom(); assert.equal(jump.hidden, true);
  result.events.push({ seq: 2, kind: "tool", tool: { id: "test", title: "运行测试", status: "in_progress" } });
  await ui.refresh(); await settle(); atBottom();
  result.events.push({ seq: 3, kind: "text", text: "测试中。" });
  await ui.refresh(); await settle(); atBottom();
  result.events[2].text += "持续输出。".repeat(40);
  await ui.refresh(); await settle(); atBottom();
  body.scrollTop = 40; await body.emit("scroll"); assert.equal(jump.hidden, false);
  result.events[2].text += "更多内容。".repeat(40);
  await ui.refresh(); await settle(); assert.equal(body.scrollTop, 40); assert.equal(jump.hidden, false);
  failedRead = true; await ui.refresh(); await settle();
  assert.equal(ui.el("activity-output").hidden, true);
  body.scrollTop = 0; await body.emit("scroll");
  failedRead = false; await ui.refresh(); await settle();
  assert.equal(body.scrollTop, 40); assert.equal(jump.hidden, false);
  await jump.emit("click"); atBottom(); assert.equal(jump.hidden, true);
  result.events[2].text += "继续输出。".repeat(20);
  await ui.refresh(); await settle(); atBottom();
  body.scrollTop = body.scrollHeight - body.clientHeight - 30;
  await body.emit("scroll"); assert.equal(jump.hidden, true);
  result.events[2].text += "接近结束。".repeat(20);
  await ui.refresh(); await settle(); atBottom();
  body.scrollTop = 60; await body.emit("scroll");
  member.execution.active = false; result.stopReason = "end_turn";
  output = { member, last_output: { result } };
  await ui.refresh(); await settle(); assert.equal(body.scrollTop, 60); assert.equal(jump.hidden, false);
  await ui.el("close-activity").emit("click"); await settle(); assert.equal(jump.hidden, true);
  await open(); atBottom(); assert.equal(jump.hidden, true);
});

test("holding a conversation reveals its menu across polling without opening or deleting it", async () => {
  const a=makeRoom("A"),b=makeRoom("B"),api=server([a,b]);
  api.catalog.default_assistant={status:"completed",room_id:a.room_id,room_instance:a.room_instance};
  const ui=await launch(api),row=name=>ui.el("room-list").children.find(row=>row.children[0].children[0].textContent===name);
  const pointer={pointerType:"touch",pointerId:1,button:0,isPrimary:true,clientX:100,clientY:100};
  const down=async name=>{
    const current=row(name),target={closest:()=>current};
    await ui.document.emit("pointerdown",{...pointer,target});await current.children[0].emit("pointerdown",pointer);
    await ui.document.emit("focusin",{target});
  };
  await down("B");await ui.clock.advance(250);
  b.last_message_preview={author:{kind:"agent",id:"reviewer"},text:"更新摘要"};await ui.refresh();
  await ui.clock.advance(249);assert.equal(!ui.el("room-action-menu").hidden,false);
  await ui.clock.advance(1);assert.equal(!ui.el("room-action-menu").hidden,true);
  await ui.document.emit("pointerup",pointer);await row("B").children[0].emit("click");await settle();
  assert.equal(ui.el("room-name").textContent,"A");
  assert.equal(api.calls.some(call=>call.path==="/v1/rooms/delete"),false);
  b.last_message_preview.text="再次更新";await ui.refresh();assert.equal(!ui.el("room-action-menu").hidden,true);
  let confirmations=0;api.confirm=()=>{confirmations++;return false;};await ui.delete("B");
  assert.equal(confirmations,1);assert.equal(!ui.el("room-action-menu").hidden,false);
  assert.equal(api.calls.some(call=>call.path==="/v1/rooms/delete"),false);
  await down("A");await ui.clock.advance(600);assert.equal(!ui.el("room-action-menu").hidden,false);
  assert.equal(row("A").children.length,1,"default assistant has no delete action");
  // A subsequent ordinary tap retains normal navigation.
  await down("B");await ui.document.emit("pointerup",pointer);await row("B").children[0].emit("click");await settle();
  assert.equal(ui.el("room-name").textContent,"B");
});

test("conversation presses cancel on scrolling and pointer cancellation, dismiss outside, and support keyboard actions", async () => {
  const ui=await launch(server([makeRoom("A"),makeRoom("B")]));
  const row=()=>ui.el("room-list").children[1],button=()=>row().children[0];
  const pointer={pointerType:"touch",pointerId:7,button:0,isPrimary:true,clientX:100,clientY:100};
  const down=async()=>{
    await ui.document.emit("pointerdown",{...pointer,target:{closest:()=>row()}});await button().emit("pointerdown",pointer);
  };
  const visible=()=>!ui.el("room-action-menu").hidden;
  for(const cancel of [()=>ui.document.emit("pointermove",{...pointer,clientY:115}),
    ()=>ui.document.emit("pointercancel",pointer),()=>ui.el("room-nav").emit("scroll"),
    ()=>ui.document.emit("pointerdown"),()=>ui.window.emit("blur")]){
    await down();await ui.clock.advance(200);await cancel();await ui.clock.advance(400);assert.equal(visible(),false);
  }
  await down();await ui.clock.advance(500);assert.equal(visible(),true);
  await ui.document.emit("pointerup",pointer);await ui.el("room-nav").emit("scroll");assert.equal(visible(),false);
  await button().emit("keydown",{key:"F10",shiftKey:true});assert.equal(visible(),true);
  assert.equal(ui.document.activeElement,ui.el("room-action-delete"));
  await ui.document.emit("keydown",{key:"Escape"});assert.equal(visible(),false);assert.equal(ui.document.activeElement,button());
  await button().emit("contextmenu",{pointerType:"touch"});assert.equal(visible(),true);
  await ui.document.emit("pointerdown");assert.equal(visible(),false);
});

test("deletion requires confirmation and removes the active view and draft while preserving another Room", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]), ui = await launch(api);
  const remove = ui.el("room-list").children[0].children[1];
  assert.equal(remove.textContent, "");
  assert.equal(remove.attributes["aria-haspopup"], "menu");
  assert.equal(remove.attributes["aria-label"], "会话操作「A」");
  await ui.draft("private A draft");
  let confirmation;
  api.confirm = text => { confirmation = text; return false; };
  await ui.delete("A");
  assert.match(confirmation, /全部聊天记录.*各成员的当前及历史上下文/);
  assert.match(confirmation, /专属工作区文件.*无法撤销/s);
  assert.match(confirmation, /其他房间.*已有目录不受影响/);
  assert.equal(api.calls.some(call => call.path === "/v1/rooms/delete"), false);
  assert.equal(ui.el("room-name").textContent, "A");
  api.confirm = () => true;
  await ui.delete("A");
  assert.deepEqual(api.catalog.rooms.map(room => room.name), ["B"]);
  assert.equal(ui.el("room-name").textContent, "选择或新建会话");
  assert.equal(ui.el("message-input").value, "");
  assert.equal(ui.el("send").disabled, true);
  assert.equal(ui.saved.has(JSON.stringify(["teamx.draft", "instance-A", "tester"])), false);
  assert.equal(ui.el("delete-dialog").open, false);
  assert.equal(ui.el("management-feedback").hidden, true);
  await ui.select("B");
  assert.equal(api.calls.filter(call => call.path === "/v1/rooms/delete").length, 1);
});

test("lost deletion response is resolved by the catalog without resubmitting", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]), actual = api.request;
  api.request = async (path, payload) => {
    const result = await actual(path, payload);
    if (path === "/v1/rooms/delete") throw new Error("lost after removal");
    return result;
  };
  const ui = await launch(api);
  await ui.delete("B");
  assert.equal(ui.el("room-name").textContent, "A");
  assert.equal(ui.el("delete-dialog").open, false);
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("room-list").children.length, 1);
  assert.equal(api.calls.filter(call => call.path === "/v1/rooms/delete").length, 1);
});

test("running or failed deletion remains visible and reload waits for an explicit retry", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  api.hook = (path, payload) => {
    if (path !== "/v1/rooms/delete") return;
    const room = api.catalog.rooms.find(room => room.room_id === payload.room_id);
    room.status = "deleting"; room.deletion_phase = "closing"; room.busy = true;
    return structuredClone(room);
  };
  const ui = await launch(api);
  await ui.delete("A");
  assert.equal(ui.el("send").disabled, true);
  assert.equal(ui.el("new-room").disabled, true);
  assert.equal(ui.el("delete-dialog").open, true);
  assert.equal(ui.el("delete-dialog").dataset.phase, "running");
  assert.match(ui.el("delete-message").textContent, /等待会话结束并删除/);
  assert.equal(ui.el("delete-warning").hidden, true);
  assert.match(ui.el("delete-hint").textContent, /转到后台后仍会继续删除/);
  assert.equal(ui.el("delete-submit").hidden, true);
  assert.equal(ui.el("delete-dismiss").textContent, "转到后台");
  assert.equal(ui.el("management-feedback").hidden, true);
  await ui.delete("B");
  assert.equal(api.calls.filter(call => call.path === "/v1/rooms/delete").length, 1);
  api.catalog.rooms[0].busy = false;
  api.catalog.rooms[0].error = "Session cleanup incomplete";
  delete api.catalog.rooms[0]?.service;
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("delete-dialog").open, true);
  assert.match(reload.el("delete-message").textContent, /删除未完成/);
  assert.equal(reload.el("delete-hint").hidden, true);
  assert.equal(reload.el("delete-error-detail").textContent, "Session cleanup incomplete");
  assert.equal(reload.el("delete-details").hidden, false);
  assert.equal(reload.el("delete-details").open, false);
  assert.equal(reload.el("delete-submit").textContent, "重试删除");
  assert.equal(reload.el("delete-submit").hidden, false);
  assert.equal(api.calls.filter(call => call.path === "/v1/rooms/delete").length, 1);
  api.hook = null;
  await reload.el("delete-submit").emit("click"); await settle();
  assert.equal(api.calls.filter(call => call.path === "/v1/rooms/delete").length, 2);
  assert.deepEqual(api.catalog.rooms.map(room => room.name), ["B"]);
  assert.equal(reload.el("delete-dialog").open, false);
});

test("closing a failed private deletion dialog preserves its state and reopens from the list", async () => {
  const api = server([makeRoom("A"), {...makeRoom("ok"), is_direct:true}]);
  const room = api.catalog.rooms[1];
  room.status = "deleting"; room.deletion_phase = "closing";
  room.error = "invalid snapshot: invalid backend directory";
  const saved = new Map([["teamx.room-management", JSON.stringify({ kind:"delete", operator:api.catalog.operator,
    payload:{room_id:room.room_id, room_instance:room.room_instance} })]]);
  const ui = await launch(api, saved);
  assert.equal(ui.el("delete-dialog").open, true);
  assert.match(ui.el("delete-title").textContent, /私信「ok」/);
  assert.equal(ui.el("delete-error-detail").textContent, room.error);
  await ui.el("delete-dismiss").emit("click"); await settle();
  await ui.refresh();
  assert.equal(ui.el("delete-dialog").open, false);
  assert.equal(ui.el("management-feedback").hidden, true);
  assert.equal(room.status, "deleting");
  assert.equal(api.catalog.rooms.length, 2);
  assert.equal(api.calls.some(call => call.path === "/v1/rooms/delete"), false);
  const reload = await launch(api, saved);
  assert.equal(reload.el("delete-dialog").open, false);
  await reload.select("ok");
  assert.equal(reload.el("delete-dialog").open, true);
  assert.equal(reload.el("delete-submit").textContent, "重试删除");
  assert.equal(api.calls.some(call => call.path === "/v1/rooms/delete"), false);
});

test("deletion can continue in the background and reopen without duplicate submission", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  let complete;
  api.hook = path => path === "/v1/rooms/delete" ? new Promise(resolve => { complete = resolve; }) : undefined;
  const ui = await launch(api);
  await ui.delete("A");
  assert.equal(ui.el("delete-dialog").dataset.phase, "running");
  await ui.el("delete-submit").emit("click");
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/delete").length, 1);
  await ui.el("delete-dismiss").emit("click"); await ui.refresh();
  assert.equal(ui.el("delete-dialog").open, false);
  const room = api.catalog.rooms.find(r => r.room_id === "A");
  room.status = "deleting"; room.busy = true;
  complete(structuredClone(room)); await settle();
  assert.equal(ui.el("delete-dialog").open, false);
  await ui.select("B");
  assert.equal(ui.el("room-name").textContent, "B");
  await ui.select("A");
  assert.equal(ui.el("delete-dialog").dataset.phase, "running");
  assert.equal(ui.el("delete-dialog").open, true);
  assert.equal(ui.el("delete-submit").hidden, true);
  room.busy = false; room.error = "Session cleanup incomplete";
  await ui.refresh();
  assert.equal(ui.el("delete-dialog").dataset.phase, "failed");
  assert.equal(ui.el("delete-submit").textContent, "重试删除");
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/delete").length, 1);
});

test("uncertain deletion remains reachable from its list entry after closing and reloading", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  api.hook = path => { if (path === "/v1/rooms/delete") throw new Error("network response lost"); };
  const ui = await launch(api);
  await ui.delete("A");
  assert.equal(ui.el("delete-dialog").dataset.phase, "unknown");
  assert.match(ui.el("delete-message").textContent, /结果尚未确认/);
  assert.equal(ui.el("delete-error-detail").textContent, "network response lost");
  await ui.el("delete-dismiss").emit("click"); await ui.refresh();
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("delete-dialog").open, false);
  await reload.select("A");
  assert.equal(reload.el("delete-dialog").open, true);
  assert.equal(reload.el("delete-dialog").dataset.phase, "unknown");
  assert.equal(reload.el("delete-submit").textContent, "核对并重试");
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/delete").length, 1);
  api.hook = null;
  await reload.el("delete-submit").emit("click"); await settle();
  assert.equal(reload.el("delete-dialog").open, false);
  assert.equal(api.calls.filter(c => c.path === "/v1/rooms/delete").length, 2);
  assert.deepEqual(api.catalog.rooms.map(r => r.room_id), ["B"]);
});

test("another tab's deletion clears the view and late sends cannot restore a deleted draft", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]), ui = await launch(api);
  let complete;
  api.hook = path => path === "/v1/send" ? new Promise(resolve => { complete = resolve; }) : undefined;
  await ui.draft("late send A");
  const sending = ui.el("compose").emit("submit"); await settle();
  api.catalog.rooms.shift();
  await ui.refresh();
  const key = JSON.stringify(["teamx.draft", "instance-A", "tester"]);
  assert.equal(ui.saved.has(key), false);
  complete({ seq: 2 }); await sending;
  assert.equal(ui.saved.has(key), false);
  assert.equal(ui.el("message-input").value, "");
  await ui.select("B");
  assert.equal(ui.el("room-name").textContent, "B");
});

function workspaceServer(rooms = [makeRoom("A"), makeRoom("B")]) {
  const api = server(rooms), base = api.request;
  const workspaces = new Map(rooms.map(room => [room.room_id, { ...identity(room), workspace: { root: "workspaces" }, workspace_version: 1,
    credential_status: "missing", members: [{ agent_id: "developer", membership_id: `member-${room.room_id}`, workspace: `workspaces/member-${room.room_id}` }] }]));
  api.workspaces = workspaces;
  api.platforms = [{ id: "a".repeat(32), name: "Company GitLab", provider: "gitlab", url: "https://gitlab.invalid", version: 1, credential_configured: true, validation: { status: "unverified" } }];
  api.workspaceHook = null;
  api.request = async (path, data) => {
    if (path.startsWith("/v1/platforms?")) return { platforms: structuredClone(api.platforms) };
    if (!path.startsWith("/v1/workspace")) return base(path, data);
    api.calls.push({ path, data: structuredClone(data) });
    if (api.workspaceHook) {
      const intercepted = api.workspaceHook(path, data);
      if (intercepted !== undefined) return intercepted;
    }
    if (path.startsWith("/v1/workspace?")) {
      const q = new URL(path, "http://fixture").searchParams;
      assert.equal(q.get("service_epoch"), "manager"); assert.equal(q.get("caller_id"), "tester");
      const ws = workspaces.get(q.get("room_id"));
      assert.equal(ws.room_instance, q.get("room_instance"));
      if (q.get("operation_id") && ws.operation?.operation_id !== q.get("operation_id")) throw Object.assign(new Error("no receipt"), { code: "operation_not_found" });
      return structuredClone(ws);
    }
    assert.equal(data.service_epoch, "manager");
    const ws = workspaces.get(data.room_id);
    assert.equal(data.room_instance, ws.room_instance);
    if (path === "/v1/workspace/retry") {
      assert.equal(data.operation_id, ws.operation.operation_id);
      assert.equal(data.pat, undefined); assert.equal(data.target, undefined); assert.equal(data.expected_version, undefined);
      ws.operation.status = "completed"; ws.operation.phase = "completed";
    } else {
      assert.equal(data.expected_version, ws.workspace_version);
      const target = structuredClone(data.target);
      if (target.repository && !ws.workspace.repository) target.root = `workspaces/repos/${data.operation_id}`;
      assert.equal(data.pat, undefined);
      if (target.binding?.platform_id) { target.binding.project_id = 7; target.binding.platform_generation = "f".repeat(32); }
      ws.workspace = target; ws.workspace_version++;
      ws.credential_status = target.binding ? "configured" : "missing";
      ws.members[0].workspace = `${target.root}/${ws.members[0].membership_id}`;
      ws.operation = { operation_id: data.operation_id, status: "completed", phase: "completed", target };
    }
    const room = api.catalog.rooms.find(r => r.room_id === data.room_id);
    room.service = identity(room, `workspace-${ws.workspace_version}`);
    return structuredClone(ws.operation);
  };
  return api;
}
async function editWorkspace(ui, gitlab = false) {
  await openWorkspaceSettings(ui);
  ui.el("workspace-repository").checked = true; await ui.el("workspace-repository").emit("change");
  ui.el("workspace-repo-url").value = "https://gitlab.invalid/group/project.git";
  if (gitlab) {
    ui.el("workspace-platform").checked = true; await ui.el("workspace-platform").emit("change");
    ui.el("workspace-connection").value = "a".repeat(32); await ui.el("workspace-connection").emit("change");
  }
}

test("composer menu closes on Escape, independent directory settings and Room switch without applying changes", async () => {
  const api = workspaceServer(), ui = await launch(api);
  const menu = ui.el("compose-menu"), trigger = ui.el("compose-more");
  const open = () => trigger.emit("click");
  assert.equal(ui.el("workspace-label").textContent, "各自默认");
  assert.equal(ui.el("workspace-shortcut").hidden, true);
  assert.equal(ui.el("workspace-trigger").hidden, false);
  await open(); assert.equal(trigger.getAttribute("aria-expanded"), "true");
  await menu.emit("keydown", { key: "Escape" });
  assert.equal(menu.open, false); assert.equal(trigger.getAttribute("aria-expanded"), "false");
  await open(); await openWorkspaceSettings(ui);
  assert.equal(menu.open, false); assert.equal(ui.el("workspace-dialog").open, true);
  await ui.el("close-workspace").emit("click");
  assert.equal(ui.document.activeElement, ui.el("compose-more"));
  await open(); await ui.select("B");
  assert.equal(menu.open, false);
  assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply" || c.path === "/v1/send").length, 0);
});

test("Workspace allows discussion before explicit Git-only binding; keeps draft/history and locks saved repository", async () => {
  const api = workspaceServer(), ui = await launch(api);
  await ui.draft("Discuss before binding"); await ui.el("compose").emit("submit");
  await ui.draft("Unsent draft stays");
  await editWorkspace(ui);
  assert.equal(ui.el("workspace-branch").value, "main");
  assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 0);
  assert.equal(ui.el("workspace-root").readOnly, true);
  await ui.el("workspace-form").emit("submit");
  const sent = api.calls.find(c => c.path === "/v1/workspace/apply").data;
  assert.equal(sent.target.repository.branch, "main");
  assert.equal(sent.target.repository.kind, "git");
  assert.match(sent.operation_id, /^[0-9a-f]{32}$/); assert.equal(sent.pat, undefined); assert.equal(sent.target.binding, undefined);
  assert.equal(ui.el("message-input").value, "Unsent draft stays");
  assert.equal(ui.el("workspace-repository").disabled, true); assert.equal(ui.el("workspace-repo-url").readOnly, true);
  assert.equal(ui.el("workspace-dialog").open, false);
  assert.match(ui.el("workspace-current").textContent, /workspaces\/repos/);
  assert.equal(ui.el("workspace-label").textContent, "各自默认");
  assert.equal(ui.el("workspace-shortcut").hidden, true);
  assert.equal(ui.el("workspace-trigger").hidden, false);
  await openWorkspaceSettings(ui); await ui.refresh();
  assert.equal(ui.el("workspace-dialog").open, true); // Completed settings remain available for inspection.
  assert.equal(api.calls.filter(c => c.path === "/v1/send").length, 1);
});

test("Workspace waits for asynchronous completion before closing and can be reopened afterward", async () => {
  const api = workspaceServer(), ui = await launch(api), ws = api.workspaces.get("A");
  api.workspaceHook = (path, data) => {
    if (path !== "/v1/workspace/apply") return;
    ws.operation = { operation_id: data.operation_id, status: "running", phase: "preparing", target: data.target };
    ws.observation = identity(api.catalog.rooms[0]); api.catalog.rooms[0].busy = true; delete api.catalog.rooms[0]?.service;
    return structuredClone(ws.operation);
  };
  await editWorkspace(ui);
  await ui.el("workspace-form").emit("submit");
  assert.equal(ui.el("workspace-dialog").open, true);
  assert.equal(ui.el("workspace-refresh").hidden, false);
  await ui.refresh(); assert.equal(ui.el("workspace-dialog").open, true);
  ws.operation.status = "completed"; ws.operation.phase = "completed";
  ws.workspace = ws.operation.target; ws.workspace_version++;
  api.catalog.rooms[0].busy = false; api.catalog.rooms[0].service = identity(api.catalog.rooms[0], "workspace-completed");
  await ui.refresh();
  assert.equal(ui.el("workspace-dialog").open, false);
  assert.equal(ui.el("workspace-summary").hidden, true);
  assert.equal(ui.el("workspace-summary").textContent, "");
  await openWorkspaceSettings(ui); await ui.refresh();
  assert.equal(ui.el("workspace-dialog").open, true);
  assert.equal(ui.el("workspace-status").textContent, "设置已生效");
  assert.equal(ui.el("workspace-refresh").hidden, true);
  assert.equal(ui.el("workspace-summary").hidden, true);
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("workspace-summary").hidden, true);
  assert.equal(reload.el("workspace-summary").textContent, "");
});

test("applying unchanged repository settings closes without another operation and remains inspectable", async () => {
  for (const kind of ["git", "scion"]) {
    const api = workspaceServer(), ui = await launch(api);
    if (kind === "scion") api.platforms.push({ id:"c".repeat(32), provider:"scion", name:"Scion", url:"https://scion.invalid", version:1, validation:{status:"valid"} });
    await editWorkspace(ui, kind === "git");
    if (kind === "scion") {
      ui.el("workspace-kind").value = kind; await ui.el("workspace-kind").emit("change");
      ui.el("workspace-repo-url").value = "https://scion.invalid/OpenCSG/scion";
      ui.el("workspace-connection").value = "c".repeat(32); await ui.el("workspace-connection").emit("change");
    }
    await ui.el("workspace-form").emit("submit");
    await openWorkspaceSettings(ui);
    assert.equal(ui.el("workspace-refresh").hidden, true);
    const before = structuredClone(api.workspaces.get("A"));
    api.workspaceHook = (path, data) => path === "/v1/workspace/apply" ? {operation_id:data.operation_id, target:data.target, unchanged:true} : undefined;
    await ui.el("workspace-form").emit("submit");
    assert.equal(ui.el("workspace-dialog").open, false);
    assert.deepEqual(api.workspaces.get("A"), before);
    assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 2);
    assert.equal(ui.saved.has(JSON.stringify(["teamx.workspace", "instance-A", "tester"])), false);
    await openWorkspaceSettings(ui); await ui.refresh();
    assert.equal(ui.el("workspace-dialog").open, true);
    assert.equal(ui.el("workspace-status").textContent, "设置已生效");
    assert.equal(ui.el("workspace-refresh").hidden, true);
  }
});

test("a late unchanged response cannot close another Room's workspace dialog", async () => {
  const api = workspaceServer(), ui = await launch(api);
  await editWorkspace(ui);
  let release;
  api.workspaceHook = (path, data) => path === "/v1/workspace/apply" ? new Promise(resolve => { release = () => resolve({operation_id:data.operation_id,unchanged:true}); }) : undefined;
  const task = ui.el("workspace-form").emit("submit"); await settle();
  await ui.select("B"); await openWorkspaceSettings(ui);
  assert.equal(ui.el("workspace-dialog").open, true);
  release(); await task;
  assert.equal(ui.el("workspace-dialog").open, true);
  assert.equal(ui.el("workspace-repository").checked, false);
});

test("GitLab binding derives its origin and nested project only from the final repository URL", async () => {
  for (const [url, origin, project] of [
    ["https://gitlab.invalid/group/subgroup/project.git", "https://gitlab.invalid", "group/subgroup/project"],
    ["https://gitlab.invalid:8443/group/project/", "https://gitlab.invalid:8443", "group/project"],
    ["https://GITLAB.invalid:443/group/project.git/", "https://gitlab.invalid:443", "group/project"],
  ]) {
    const api = workspaceServer(); api.platforms[0].url = origin; const ui = await launch(api);
    assert.equal(ui.el("workspace-platform-url"), undefined); assert.equal(ui.el("workspace-project"), undefined);
    await editWorkspace(ui, true);
    ui.el("workspace-repo-url").value = url;

    await ui.el("workspace-form").emit("submit");
    const sent = api.calls.find(c => c.path === "/v1/workspace/apply").data;
    assert.equal(sent.target.repository.url, `${origin}/${project}.git`);
    assert.equal(ui.el("workspace-repo-url").value, `${origin}/${project}.git`);
    assert.deepEqual(sent.target.binding, { provider: "gitlab", url: origin, project, platform_id: "a".repeat(32) });
    assert.equal(sent.pat, undefined);
  }
});

test("GitLab binding rejects invalid or ambiguous repository paths before retaining a request", async () => {
  for (const url of ["http://gitlab.invalid/group/project", "https://gitlab.invalid/project", "https://gitlab.invalid/group/../project", "https://gitlab.invalid/group%2fproject", "https://gitlab.invalid/group/project?token=fake-secret"]) {
    const api = workspaceServer(), ui = await launch(api);
    await editWorkspace(ui, true); ui.el("workspace-repo-url").value = url;

    await ui.el("workspace-form").emit("submit");
    assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 0);
    assert.match(ui.el("workspace-error").textContent, /仓库 HTTPS URL/);
    assert.equal(ui.el("workspace-error").textContent.includes("fake-secret"), false);
  }
});

test("Workspace selects an existing connection for initial and supplemental binding without receiving a PAT", async () => {
  for (const supplement of [false, true]) {
    const api = workspaceServer(), ui = await launch(api);
    await editWorkspace(ui);
    if (supplement) { await ui.el("workspace-form").emit("submit"); await openWorkspaceSettings(ui); }
    ui.el("workspace-platform").checked = true; await ui.el("workspace-platform").emit("change");
    ui.el("workspace-connection").value = "a".repeat(32); await ui.el("workspace-connection").emit("change");
    await ui.refresh(); assert.equal(ui.el("workspace-connection").value, "a".repeat(32));
    await ui.el("workspace-form").emit("submit");
    const first = api.calls.filter(c => c.path === "/v1/workspace/apply").at(-1).data;
    assert.equal(first.pat, undefined); assert.equal(first.target.binding.credential_id, undefined);
    assert.equal(first.target.binding.platform_id, "a".repeat(32)); assert.equal(first.platform_version, 1);
    assert.equal(ui.el("workspace-platform").disabled, true);
    const reload = await launch(api, ui.saved); await openWorkspaceSettings(reload);
    assert.equal(reload.el("workspace-connection").value, "a".repeat(32));
    assert.equal(reload.el("workspace-pat"), undefined);
  }
});


test("Workspace preserves the managed root and requires explicit repository and connection selection", async () => {
  const api = workspaceServer();
  api.workspaces.get("A").suggestions = { repository: { url: "https://gitlab.invalid/group/project.git", branch: "main" },
    binding: { provider: "gitlab", url: "https://gitlab.invalid", project: "group/project" } };
  const ui = await launch(api); await openWorkspaceSettings(ui);
  assert.equal(ui.el("workspace-repository").checked, false); assert.equal(ui.el("workspace-platform").checked, false);
  assert.equal(ui.el("workspace-repo-url").value, "https://gitlab.invalid/group/project.git");
  assert.equal(ui.el("workspace-root").readOnly,true);
  ui.el("workspace-root").value = "outputs"; await ui.el("workspace-form").emit("submit");
  assert.deepEqual(api.calls.find(c => c.path === "/v1/workspace/apply").data.target, { root: "workspaces" });
  await editWorkspace(ui, true);
  await ui.el("workspace-form").emit("submit");
  const sent = api.calls.filter(c => c.path === "/v1/workspace/apply").at(-1).data;
  assert.equal(sent.pat, undefined); assert.equal(sent.target.binding.platform_id, "a".repeat(32));
});

test("server repository capability hides initialization while keeping the directory selector", async () => {
  const api = workspaceServer();
  api.workspaces.get("A").managed_repositories = false;
  const ui = await launch(api);
  assert.equal(ui.el("workspace-trigger").disabled, false);
  await ui.el("workspace-trigger").emit("click");
  assert.equal(ui.el("workspace-selector").open, true);
  assert.equal(ui.el("workspace-select-settings").hidden, true);
  // A stale settings entry still renders its effective server capability.
  await openWorkspaceSettings(ui);
  assert.equal(ui.el("workspace-repository-option").hidden, true);
  assert.equal(ui.el("workspace-repository").disabled, true);
  assert.equal(ui.el("workspace-git-fields").hidden, true);
  assert.equal(api.calls.some(call => call.path === "/v1/workspace/apply"), false);
});

test("Workspace lost response observes original ID across reload, blocks duplicates, and explicitly retries only the receipt", async () => {
  const api = workspaceServer(), ui = await launch(api);
  await editWorkspace(ui, true);
  let reject, submitted;
  api.workspaceHook = (path, data) => {
    if (path === "/v1/workspace/apply") {
      submitted = data;
      return new Promise((_, fail) => { reject = fail; });
    }
  };
  const task = ui.el("workspace-form").emit("submit"); await settle();

  await ui.el("workspace-form").emit("submit");
  assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 1);
  const ws = api.workspaces.get("A");
  ws.operation = { operation_id: submitted.operation_id, target: submitted.target, status: "running", phase: "preparing" };
  ws.observation = identity(api.catalog.rooms[0]); api.catalog.rooms[0].busy = true; delete api.catalog.rooms[0]?.service;
  reject(new Error("response lost")); await task;
  assert.equal(ui.el("workspace-dialog").open, true);
  assert.equal(ui.el("workspace-refresh").hidden, false);
  assert.equal(ui.el("message-input").readOnly, true); assert.match(ui.el("workspace-summary").textContent, /正在初始化/);
  assert.match(ui.el("management-notice").textContent, /工作目录/);
  const reload = await launch(api, ui.saved); await openWorkspaceSettings(reload);

  assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 1);
  ws.operation.status = "failed"; ws.operation.error_code = "preparation_failed"; api.catalog.rooms[0].busy = false;
  await reload.refresh(); assert.equal(reload.el("workspace-retry").hidden, false);
  assert.equal(reload.el("workspace-refresh").hidden, false);
  assert.equal(reload.el("workspace-dialog").open, true);
  assert.equal(reload.el("workspace-apply").disabled, true);
  await reload.el("workspace-retry").emit("click");
  assert.equal(reload.el("workspace-dialog").open, false);
  const retry = api.calls.find(c => c.path === "/v1/workspace/retry").data;
  assert.equal(retry.operation_id, submitted.operation_id); assert.equal(retry.target, undefined); assert.equal(retry.pat, undefined);
});

test("failed initialization restores an editable target, keeps message nodes stable, and replaces only on explicit apply", async () => {
  const api = workspaceServer(), ws = api.workspaces.get("A"), room = api.catalog.rooms[0];
  const failedID = "a".repeat(32);
  ws.operation = { operation_id: failedID, status: "failed", phase: "preparing", error_code: "preparation_failed",
    target: { root: `workspaces/repos/${failedID}`, repository: { url: "https://gitlab.invalid/group/old", branch: "main" },
      binding: { provider: "gitlab", url: "https://gitlab.invalid", project: "group/old" } } };
  ws.can_revise = true; ws.observation = identity(room); delete api.catalog.rooms[0]?.service;
  const ui = await launch(api);
  await openWorkspaceSettings(ui);
  assert.equal(ui.el("workspace-fields").disabled, false);
  assert.equal(ui.el("workspace-repository").disabled, false);
  assert.equal(ui.el("workspace-repository").checked, true);
  assert.equal(ui.el("workspace-repo-url").value, "https://gitlab.invalid/group/old");
  assert.equal(ui.el("workspace-root").value, "workspaces");
  assert.equal(ui.el("workspace-apply").disabled, false);
  assert.equal(ui.el("message-input").readOnly, true);
  const nodes = [...ui.el("messages").children];
  ui.el("timeline").scrollTop = 17;
  ui.el("workspace-repo-url").value = "https://gitlab.invalid/group/corrected/";
  await ui.refresh(); await ui.refresh();
  assert.deepEqual(ui.el("messages").children, nodes);
  assert.equal(ui.el("timeline").scrollTop, 17);
  assert.equal(ui.el("workspace-repo-url").value, "https://gitlab.invalid/group/corrected/");
  const reads = api.calls.filter(call => call.path === "/v1/read");
  assert.equal(reads.at(-1).data.after, 1);
  assert.equal(api.calls.some(call => call.path === "/v1/workspace/apply" || call.path === "/v1/workspace/retry"), false);
  ui.el("workspace-connection").value = "a".repeat(32); await ui.el("workspace-connection").emit("change");

  await ui.el("workspace-form").emit("submit");
  const sent = api.calls.find(call => call.path === "/v1/workspace/apply").data;
  assert.equal(sent.replaces_operation_id, failedID); assert.notEqual(sent.operation_id, failedID);
  assert.equal(sent.target.repository.url, "https://gitlab.invalid/group/corrected.git");
  assert.equal(sent.expected_version, 1); assert.equal(sent.pat, undefined);
});

test("Workspace unrecorded timeout never resends; new application needs explicit action and a newly selected connection", async () => {
  const api = workspaceServer(), ui = await launch(api);
  await editWorkspace(ui, true);
  api.workspaceHook = path => path === "/v1/workspace/apply" ? Promise.reject(new Error("not received")) : undefined;
  await ui.el("workspace-form").emit("submit");
  assert.equal(ui.el("workspace-new").hidden, false); assert.equal(ui.el("workspace-apply").disabled, true);
  await ui.refresh(); assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 1);
  const reload = await launch(api, ui.saved); await openWorkspaceSettings(reload);
  assert.equal(reload.el("workspace-new").hidden, false);
  await reload.el("workspace-new").emit("click");
  await editWorkspace(reload, true); reload.el("workspace-connection").value = ""; await reload.el("workspace-connection").emit("change"); await reload.el("workspace-form").emit("submit");
  assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 1); // Empty connection selection fails locally.
  api.workspaceHook = null; reload.el("workspace-connection").value = "a".repeat(32); await reload.el("workspace-connection").emit("change");
  await reload.el("workspace-form").emit("submit");
  const calls = api.calls.filter(c => c.path === "/v1/workspace/apply");
  assert.notEqual(calls[0].data.operation_id, calls[1].data.operation_id);
});

test("Workspace switch clears form fields; delayed old-room queries never populate a new room", async () => {
  const api = workspaceServer(), ui = await launch(api);
  await editWorkspace(ui, true);
  await ui.select("B"); assert.equal(ui.el("workspace-dialog").open, false);
  await openWorkspaceSettings(ui); assert.equal(ui.el("workspace-repo-url").value, "");
  assert.equal(ui.el("workspace-repository").checked, false);
  const reload = await launch(api, ui.saved); await openWorkspaceSettings(reload);

  let release;
  api.workspaceHook = path => path.startsWith("/v1/workspace?") ? new Promise(resolve => { release = resolve; }) : undefined;
  const refresh = ui.refresh(); await settle();
  const switchTask = ui.select("A"); await settle();
  api.workspaceHook = null;
  release({ ...api.workspaces.get("B"), workspace: { root: "stale-B" } });
  await refresh; await switchTask; api.workspaceHook = null; await ui.refresh();
  await openWorkspaceSettings(ui);
  assert.equal(ui.el("workspace-root").value, "workspaces"); assert.equal(ui.el("workspace-repo-url").value, "");
});

test("Workspace rejects credential-bearing URLs before retention and preserves no credentials", async () => {
  const api = workspaceServer(), ui = await launch(api);
  await editWorkspace(ui, true); ui.el("workspace-repo-url").value = "https://name:fake-url-token@gitlab.invalid/group/project.git";
   await ui.el("workspace-form").emit("submit");
  assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 0);
  assert.equal([...ui.saved.values()].join("").includes("fake-url-token"), false);
  assert.equal(ui.el("workspace-error").textContent.includes("fake-url-token"), false);
  await ui.el("close-workspace").emit("click");
});

test("Workspace version conflict refreshes saved configuration, loads saved configuration and never retries automatically", async () => {
  const api = workspaceServer(), ui = await launch(api);
  await editWorkspace(ui, true);
  api.workspaceHook = path => {
    if (path === "/v1/workspace/apply") {
      const ws = api.workspaces.get("A"); ws.workspace_version++; ws.workspace.root = "other-tab-outputs";
      return Promise.reject(Object.assign(new Error("conflict"), { code: "conflict" }));
    }
  };
  await ui.el("workspace-form").emit("submit");
   assert.equal(ui.el("workspace-root").value, "other-tab-outputs");
  assert.match(ui.el("workspace-error").textContent, /配置已变化/);
  await ui.refresh(); assert.equal(api.calls.filter(c => c.path === "/v1/workspace/apply").length, 1);
});

test("Workspace query reconnect keeps edits within one version and clears only the connection error", async () => {
  const api = workspaceServer(), ui = await launch(api); await editWorkspace(ui, true);

  api.workspaceHook = path => path.startsWith("/v1/workspace?") ? Promise.reject(new Error("offline")) : undefined;
  await ui.refresh(); assert.equal(ui.el("workspace-apply").disabled, true);
  assert.match(ui.el("workspace-error").textContent, /暂时无法查询/);
  api.workspaceHook = null; await ui.refresh();
  assert.equal(ui.el("workspace-error").hidden, true); assert.equal(ui.el("workspace-connection").value, "a".repeat(32));
  assert.equal(ui.el("workspace-apply").disabled, false);
});



test("integration messages display GitLab author without becoming members", async () => {
  const api = server([makeRoom("A")]);
  api.history.set("A", [{ ...message(1, "GitLab · MR !42 已开启"), author: { kind: "integration", id: "gitlab" }, source: { provider: "gitlab", channel: "events", instance: "https://gitlab.invalid", subscription_id: "a".repeat(32), item_key: "https://gitlab.invalid|7|9", project_id: 7 } }]);
  const ui = await launch(api);
  const el = ui.document.getElementById("message-1");
  assert.equal(el.querySelector(".author").textContent, "GitLab · 项目活动");
  assert.equal(el.classList.contains("own"), false);
  assert.equal(el.classList.contains("integration"), true);
  assert.equal(String(ui.el("member-count").textContent), "1");
});





test("connection save returns only after confirmation and a late list read cannot hide the saved item", async () => {
  const api = server([]);
 const item={id:"a".repeat(32),name:"Original GitLab",provider:"gitlab",url:"https://gitlab.invalid",version:1,credential_kind:"oauth",credential_configured:true,authorization_status:"active",validation:{status:"valid",username:"tester"}};
  let finishRead, finishSave;
  api.hook = path => {
    if (path.startsWith("/v1/platforms?")) return new Promise(resolve => { finishRead = resolve; });
    if (path === "/v1/platforms/save") return new Promise(resolve => { finishSave = resolve; });
  };
  const ui = await launch(api);
  const opening = ui.el("open-settings").emit("click");
 finishRead({platforms:[item]});await opening;
 await ui.el("platforms-list").children[0].emit("click");
  ui.el("connection-name").value = "Confirmed GitLab";
  ui.el("connection-url").value = "https://gitlab.invalid";
  const saving = ui.el("connection-form").emit("submit");
  assert.equal(ui.el("connection-form").hidden, false);
  assert.equal(ui.el("platforms-list-view").hidden, true);
  assert.equal(ui.el("connection-fields").disabled, true);
  const dialog = ui.el("settings-dialog"), outside = { button: 0, clientX: -10, clientY: -10 };
  await dialog.emit("pointerdown", outside); await dialog.emit("click", outside);
  assert.equal(dialog.open, true);
  finishSave({ id: "a".repeat(32), name: "Confirmed GitLab", provider: "gitlab", url: "https://gitlab.invalid", version: 1, credential_kind: "oauth", credential_configured: true, validation: { status: "unverified" } });
  await saving;
  assert.equal(ui.el("connection-form").hidden, true);
  assert.equal(ui.el("platforms-list-view").hidden, false);
  assert.equal(ui.el("platforms-list").children.length, 1);

  assert.equal(ui.el("platforms-list").children.length, 1);
  assert.equal(ui.el("platforms-empty").hidden, true);
  assert.equal(ui.el("platforms-list-view").attributes["aria-busy"], "false");
  assert.equal(ui.el("platforms-feedback").textContent, "名称已保存。");
});

test("platform platforms load on open and return, with retry only after a failed read", async () => {
  const api = server([]);
  let finish, reads = 0;
  const item = { id: "a".repeat(32), name: "Company GitLab", provider: "gitlab", url: "https://gitlab.invalid", validation: { status: "valid" } };
  api.hook = path => {
    if (path.startsWith("/v1/platforms?")) {
      reads++;
      return new Promise((resolve, reject) => { finish = { resolve, reject }; });
    }
  };
  const ui = await launch(api);
  assert.equal(ui.el("platforms-reload"), undefined);
  const opening = ui.el("open-settings").emit("click");
  assert.equal(reads, 1);
  assert.equal(ui.el("platforms-list-view").attributes["aria-busy"], "true");
  assert.equal(ui.el("platforms-load-error").hidden, true);
  assert.equal(ui.el("platforms-feedback").textContent, "");
  finish.resolve({ platforms: [structuredClone(item)] });
  await opening;
  const row = ui.el("platforms-list").children[0];
  assert.equal(ui.el("platforms-list-view").attributes["aria-busy"], "false");
  assert.equal(ui.el("platforms-empty").hidden, true);
  assert.equal(ui.el("platforms-load-error").hidden, true);

  await ui.el("close-settings").emit("click");
  const reopening = ui.el("open-settings").emit("click");
  assert.equal(reads, 2);
  assert.equal(ui.el("platforms-list").children[0], row);
  finish.reject(new Error("fixture failure"));
  await reopening;
  assert.equal(ui.el("platforms-load-error").hidden, false);
  assert.equal(ui.el("platforms-empty").hidden, true);
  assert.equal(ui.el("platforms-retry").disabled, false);
  const failedRetry = ui.el("platforms-retry").emit("click");
  assert.equal(ui.el("platforms-load-error").hidden, false);
  assert.equal(ui.el("platforms-retry").disabled, true);
  assert.equal(ui.el("platforms-retry").textContent, "重试中…");
  await ui.el("platforms-retry").emit("click");
  assert.equal(reads, 3);
  finish.reject(new Error("still offline"));
  await failedRetry;
  assert.equal(ui.el("platforms-list").children[0], row);
  assert.equal(ui.el("platforms-load-error").hidden, false);
  assert.equal(ui.el("platforms-retry").disabled, false);
  assert.equal(ui.el("platforms-retry").textContent, "重试");

  const recovered = ui.el("platforms-retry").emit("click");
  finish.resolve({ platforms: [] });
  await recovered;
  assert.equal(reads, 4);
  assert.equal(ui.el("platforms-load-error").hidden, true);
  assert.equal(ui.el("platforms-empty").hidden, false);
  assert.equal(ui.el("platforms-list-view").attributes["aria-busy"], "false");
  await ui.el("connection-new").emit("click");
  const returning = ui.el("connection-back").emit("click");
  assert.equal(reads, 5);
  finish.resolve({ platforms: [structuredClone(item)] });
  await returning;
  assert.equal(ui.el("platforms-list").children.length, 1);
  assert.equal(ui.el("platforms-load-error").hidden, true);
});




test("Workspace connection manager preserves selection, draft and project without applying", async () => {
  const api = workspaceServer(), ui = await launch(api);
  await ui.draft("draft while setting up project");
  await editWorkspace(ui, true);
  ui.el("workspace-branch").value = "feature/setup";
  await ui.el("workspace-manage-platforms").emit("click");
  assert.equal(ui.el("workspace-dialog").open, true);
  assert.equal(ui.el("settings-dialog").open, true);
  await ui.el("close-settings").emit("click");
  assert.equal(ui.el("workspace-dialog").open, true);
  assert.equal(ui.el("workspace-repo-url").value, "https://gitlab.invalid/group/project.git");
  assert.equal(ui.el("workspace-connection").value, "a".repeat(32));
  assert.equal(ui.el("workspace-branch").value, "feature/setup");
  assert.equal(ui.el("message-input").value, "draft while setting up project");
  assert.equal(api.calls.some(call => call.path === "/v1/workspace/apply"), false);
});


const notificationFixtureTarget = {mode:"inbox", agent_id:"reviewer", membership_id:"reviewer-generation"};

function notificationServer() {
  const api = workspaceServer();
  const events = new Map(["A", "B"].map(id => [id, { available: true, subscription_version: 1,
    config: { target:notificationFixtureTarget, platform_id: "a".repeat(32), project: `group/project-${id}`, enabled: true, interval_seconds: id === "A" ? 5 : 17, filter: {} }, status: "running", pending: 0, metrics: { calls: 1, response_bytes: 100 } }]));
  for (const [id, ws] of api.workspaces) {
    ws.workspace.repository = { url: `https://gitlab.invalid/group/project-${id}.git` };
    ws.workspace.binding = { provider: "gitlab", url: "https://gitlab.invalid", project: `group/project-${id}`, project_id: id === "A" ? 7 : 8, platform_id: "a".repeat(32) };
  }
  api.platforms[0].validation = { status: "valid", user_id: 101, username: "alice" };
  for (const [id, value] of events) value.project = structuredClone(api.workspaces.get(id).workspace.binding);
  api.hook = (path, data) => {
    if (path === "/v1/member/list") return {members:[{...notificationFixtureTarget,runner:{profile:"runtime"}}]};
    if(path.startsWith("/v1/platform/gitlab/notifications?")) {
      const q=new URL(path,"http://fixture").searchParams,view=notificationList(structuredClone(events.get(q.get("room_id")))).gitlab;
      view.config.platform_id=q.get("platform_id");view.platform_id=q.get("platform_id");return view;
    }
    if (path.startsWith("/v1/platform/notifications?")) return notificationList(structuredClone(events.get(new URL(path, "http://fixture").searchParams.get("room_id"))));
    if (path === "/v1/platform/notifications/configure") {
      const saved = events.get(data.room_id);
      Object.assign(saved, { config: data.config, subscription_version: saved.subscription_version + 1 });
      return eventView(saved);
    }
  };
  return { api, events };
}





function todosServer({ bound = true, enabled = false } = {}) {
  const { api, events } = notificationServer();
  api.platforms[0].validation = { status: "valid", user_id: 101, username: "alice" };
  api.platforms.push({ ...structuredClone(api.platforms[0]), id: "b".repeat(32), name: "Personal", validation: { status: "valid", user_id: 202, username: "bob" } });
  const todos = new Map(["A", "B"].map(id => [id, todoView({ subscription_id: enabled ? (id === "A" ? "c" : "d").repeat(32) : "", subscription_version: enabled ? 3 : 0,
    recipient_id: enabled ? 101 : undefined, username: enabled ? "alice" : undefined, instance: enabled ? "https://gitlab.invalid" : undefined,
    config: { enabled, target:notificationFixtureTarget, platform_id: enabled ? api.platforms[0].id : "", interval_seconds: id === "A" ? 30 : 45, filter: {} }, status: enabled ? "running" : "disabled" })]));
  if (!bound) for (const ws of api.workspaces.values()) { delete ws.workspace.binding; delete ws.workspace.repository; }
  const sourceHook = api.hook, records = new Map();
  api.gitlabApplyFailure = new Set();
  const viewFor = id => {
    const sources = [eventView(events.get(id)), structuredClone(todos.get(id))];
    return fixtureGitLabView(sources, records.get(id));
  };
  api.hook = (path, data) => {
    if (path === "/v1/member/list") return {members:[{...notificationFixtureTarget,runner:{profile:"runtime"}}]};
    if (path === "/v1/platform/gitlab/projects") return api.projectPage ? api.projectPage(data) : {projects:["group/project-A","group/changed","other/project"].map((path,index)=>({id:index+1,name:path.split("/").at(-1),path_with_namespace:path})),next_page:0};
    if (path.startsWith("/v1/platform/notifications?")) {
      const id = new URL(path, "http://fixture").searchParams.get("room_id");
      return { subscriptions: [eventView(events.get(id)), structuredClone(todos.get(id))], gitlab: viewFor(id),gitlab_platforms:[viewFor(id)] };
    }
    if(path.startsWith("/v1/platform/gitlab/notifications?")) {
      const q=new URL(path,"http://fixture").searchParams,v=viewFor(q.get("room_id"));
      v.config.platform_id=q.get("platform_id");v.platform_id=q.get("platform_id");
      if(q.get("target_mode")==="inbox")v.config.target={mode:"inbox",agent_id:q.get("agent_id"),membership_id:q.get("membership_id")};
      return v;
    }
    if (path === "/v1/platform/gitlab/notifications/configure") {
      const previous = viewFor(data.room_id);
      if (data.version !== previous.version) throw Object.assign(new Error("conflict"), { code: "conflict" });
      const config = structuredClone(data.config);
      const backfillLocked = previous.backfill_locked || config.events.enabled || config.todos.enabled;
      if (!previous.backfill_locked && (config.events.enabled || config.todos.enabled)) {
        config.backfill_start ||= new Date(Math.floor((Date.now()-(config.backfill_seconds || 0)*1000)/1000)*1000).toISOString();
        config.backfill_seconds = 0;
      }
      const saved = {backfill_locked:backfillLocked,  version: previous.version + (JSON.stringify(config) !== JSON.stringify(previous.config) || !previous.version ? 1 : 0), config, pending: {}, errors: {} };
      records.set(data.room_id, saved);
      for (const channel of ["events", "todos"]) {
        const runtime = channel === "events" ? events.get(data.room_id) : todos.get(data.room_id);
        const desired = { ...config[channel], platform_id: config.platform_id, target: config.target, interval_seconds: config.interval_seconds, backfill_seconds:config.backfill_seconds || 0, ...(config.backfill_start ? {backfill_start:config.backfill_start} : {}) };
        const account = api.platforms.find(c => c.id === config.platform_id);
        const changed = JSON.stringify(fixtureSourceConfig(runtime.config, channel)) !== JSON.stringify(fixtureSourceConfig(desired, channel)) || runtime.config.interval_seconds !== desired.interval_seconds || runtime.config.platform_id !== desired.platform_id || JSON.stringify(runtime.config.target || {}) !== JSON.stringify(desired.target) || runtime.recipient_id !== account?.validation.user_id;
        if (!desired.enabled && !runtime.config.enabled || !changed) continue;
        if (api.gitlabApplyFailure.has(channel)) { saved.pending[channel] = true; saved.errors[channel] = "apply_failed"; continue; }
        runtime.config = desired; runtime.subscription_version++; runtime.status = desired.enabled ? "running" : "disabled";
        runtime.recipient_id = account?.validation.user_id; runtime.username = account?.validation.username; runtime.instance = account?.url;
        runtime.subscription_id ||= (channel === "events" ? "a" : "c").repeat(32);
      }
      return viewFor(data.room_id);
    }
    if (path === "/v1/platform/gitlab/notifications/sync") {
      const view = viewFor(data.room_id);
      assert.equal(data.version, view.version); assert.equal(data.config, undefined);
      return view;
    }
    return sourceHook(path, data);
  };
  api.gitlabRecords = records;
  return { api, events, todos };
}






test("notifications with missing or unknown channels never open the Events source", async () => {
  const { api } = todosServer();
  api.history.set("A", [undefined, "unknown"].map((channel, index) => ({ ...message(index+1, "unsupported source"), author: { kind:"integration", id:"gitlab" }, source: { provider:"gitlab", channel } })));
  const ui = await launch(api);
  for (const seq of [1, 2]) {
    const row = ui.document.getElementById(`message-${seq}`);
    assert.equal(row.querySelector(".author").textContent, seq === 1 ? "gitlab · 通知" : "GitLab · unknown");
    await row.querySelector(".author").emit("click");
    await row.querySelector(".avatar").emit("click");
    assert.equal(ui.el("notification-detail").open, false);
  }
});

test("private activity rejects unordered diagnostics instead of displaying legacy summaries", async () => {
  const api = server([makeRoom("A")]);
  const member = { agent_id:"developer", membership_id:"generation-1", status:"idle", read_through:0, unread_count:0, runner:{profile:"runtime"}, execution:{active:false, agent:{turn_number:1}} };
  let result = { text:"old private summary", thought:"old thought", tools:[] };
  api.hook = path => path === "/v1/member/list" ? {members:[member]}
    : path === "/v1/member/activity" ? structuredClone({member,last_output:{result}}) : undefined;
  const ui = await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click"); await ui.el("agent-tab-activity").emit("click"); await settle();
  assert.equal(ui.el("activity-output").hidden, true);
  assert.match(ui.el("activity-notice").textContent, /格式无效/);
  result = {events:[],stopReason:"cancelled"};
  await ui.refresh(); await settle();
  assert.equal(ui.el("activity-output").hidden, false);
  assert.match(ui.el("activity-timeline-empty").textContent, /没有活动记录/);
});






test("Room mentions filter members and select by keyboard without sending or changing delivery", async () => {
  const api = server([makeRoom("A")]);
  const members = ["reviewer", "developer", "开发助理"].map(agent_id => ({agent_id, membership_id:`member-${agent_id}`, status:"idle", runner:{profile:"runtime"}}));
  api.hook = path => path === "/v1/member/list" ? {members} : undefined;
  const ui = await launch(api), input = ui.el("message-input"), list = ui.el("mention-options");
  const type = async text => { input.value=text; input.selectionStart=input.selectionEnd=text.length; await input.emit("input"); };
  await type("请 @");
  assert.deepEqual(list.children.map(el => el.textContent), ["@reviewer", "@developer", "@开发助理"]);
  await input.emit("keydown", {key:"ArrowDown"});
  assert.equal(list.children[1].getAttribute("aria-selected"), "true");
  await input.emit("keydown", {key:"Enter",repeat:true});
  assert.equal(input.value,"请 @");
  await input.emit("keydown", {key:"Enter"});
  assert.equal(input.value,"请 @developer ");assert.equal(list.hidden,true);
  assert.equal(api.calls.filter(c => c.path === "/v1/send").length,0);
  const reload = await launch(api,ui.saved);assert.equal(reload.el("message-input").value,"请 @developer ");
  await type("请 @ReV");assert.deepEqual(list.children.map(el => el.textContent),["@reviewer"]);
  await input.emit("keydown",{key:"Tab"});assert.equal(input.value,"请 @reviewer ");
  await type("请 @开");await list.children[0].emit("click");assert.equal(input.value,"请 @开发助理 ");
  await input.emit("keydown",{key:"Enter"});await settle();
  const send=api.calls.find(c=>c.path==="/v1/send");
  assert.equal(send.data.text,"请 @开发助理 ");assert.equal(send.data.room_id,"A");
  assert.equal(Object.hasOwn(send.data,"recipient"),false);
});

test("mention editing preserves suffixes, ignores emails and IME confirmation, and allows dismissal", async () => {
  const api=server([makeRoom("A")]);
  api.hook=path=>path==="/v1/member/list" ? {members:[{agent_id:"开发助理",membership_id:"member-dev",status:"idle",runner:{profile:"runtime"}}]} : undefined;
  const ui=await launch(api),input=ui.el("message-input"),list=ui.el("mention-options");
  const type=async(text,caret=text.length)=>{input.value=text;input.selectionStart=input.selectionEnd=caret;await input.emit("input");};
  for(const text of ["mail@example.com","@不存在","@@","plain text"]){await type(text);assert.equal(list.hidden,true);}
  await type("@开 关闭你的通知",2);await input.emit("keydown",{key:"Enter"});
  assert.equal(input.value,"@开发助理 关闭你的通知");
  await type("@");await input.emit("compositionstart");await type("@开");
  assert.equal(list.hidden,true);await input.emit("keydown",{key:"Enter",isComposing:true});
  assert.equal(api.calls.filter(c=>c.path==="/v1/send").length,0);
  await input.emit("compositionend");assert.equal(list.hidden,false);
  await input.emit("keydown",{key:"Enter",keyCode:229});assert.equal(input.value,"@开");
  await input.emit("keydown",{key:"Escape"});assert.equal(list.hidden,true);
  await ui.refresh();assert.equal(list.hidden,true);
  await input.emit("click");assert.equal(list.hidden,false);
  await input.emit("blur");assert.equal(list.hidden,true);
});

test("complete member mentions delete as a unit at their boundaries while ordinary editing stays native", async () => {
  const api=server([makeRoom("A")]);
  api.hook=path=>path==="/v1/member/list" ? {members:["reviewer","开发助理"].map(agent_id=>({agent_id,membership_id:`member-${agent_id}`,status:"idle",runner:{profile:"runtime"}}))} : undefined;
  const ui=await launch(api),input=ui.el("message-input");
  const erase=async(text,caret,key,keys={})=>{
    input.value=text;input.selectionStart=input.selectionEnd=caret;await input.emit("input");
    let prevented=false;await input.emit("keydown",{key,...keys,preventDefault(){prevented=true;}});return prevented;
  };
  for(const [text,caret,key,expected] of [
    ["@reviewer ",10,"Backspace",""],
    ["请 @reviewer 关闭通知",12,"Backspace","请 关闭通知"],
    ["@开发助理",5,"Backspace",""],
    ["@reviewer，好的",9,"Backspace","，好的"],
    ["请 @reviewer 关闭通知",2,"Delete","请 关闭通知"],
    ["@reviewer @开发助理 ",16,"Backspace","@reviewer "],
  ]){
    assert.equal(await erase(text,caret,key),true,`${text}: ${key}`);assert.equal(input.value,expected);
    assert.equal(ui.el("mention-options").hidden,true);
  }
  for(const [text,caret,key,keys] of [
    ["@reviewer",4,"Backspace",{}],
    ["@reviewer2",10,"Backspace",{}],
    ["@开发助理甲",5,"Backspace",{}],
    ["x@reviewer",10,"Backspace",{}],
    ["@reviewer  ",11,"Backspace",{}],
    ["普通文本",4,"Backspace",{}],
    ["@reviewer ",10,"Backspace",{isComposing:true}],
    ["@reviewer ",10,"Backspace",{ctrlKey:true}],
  ]){
    assert.equal(await erase(text,caret,key,keys),false,`${text}: native edit`);assert.equal(input.value,text);
  }
  input.value="@reviewer";input.selectionStart=2;input.selectionEnd=5;
  let prevented=false;await input.emit("keydown",{key:"Backspace",preventDefault(){prevented=true;}});assert.equal(prevented,false);
  await erase("@reviewer ",10,"Backspace");
  const reload=await launch(api,ui.saved);assert.equal(reload.el("message-input").value,"");
  assert.equal(api.calls.filter(c=>c.path==="/v1/send").length,0);
});

test("composer and message highlights follow member names while preserving text, scrolling and Room drafts", async () => {
  const api=server([makeRoom("A"),makeRoom("B")]);
  let members=[{agent_id:"reviewer",membership_id:"member-reviewer",status:"idle",runner:{profile:"runtime"}}];
  api.history.set("A",[message(1,"@reviewer 请确认；@tester 请看")]);
  api.hook=path=>path==="/v1/member/list" ? {members} : undefined;
  const ui=await launch(api),input=ui.el("message-input"),mirror=ui.el("message-mirror");
  const text="@reviewer 请看 <script>text</script>\n普通文字 @unknown mail@reviewer.com";
  await ui.draft(text);
  assert.equal(mirror.hidden,false);
  assert.equal(input.classList.contains("has-mentions"),true);
  assert.equal(mirror.children.map(el=>el.textContent).join(""),text);
  assert.deepEqual(mirror.children.filter(el=>el.className==="mention-member").map(el=>el.textContent),["@reviewer"]);
  input.scrollTop=44;await input.emit("scroll");assert.equal(mirror.scrollTop,44);
  assert.deepEqual(ui.document.getElementById("message-1").querySelector(".message-text").markdownOptions.memberNames,["reviewer"]);
  members=[];await ui.refresh();assert.equal(mirror.hidden,true);assert.equal(input.classList.contains("has-mentions"),false);
  assert.deepEqual(ui.document.getElementById("message-1").querySelector(".message-text").markdownOptions.memberNames,[]);
  await ui.select("B");assert.equal(mirror.hidden,true);assert.equal(input.value,"");
  members=[{agent_id:"reviewer",membership_id:"member-reviewer",status:"idle",runner:{profile:"runtime"}}];
  await ui.select("A");assert.equal(input.value,text);assert.equal(mirror.hidden,false);
});

test("mention candidates follow current members and close when switching Rooms", async () => {
  const api=server([makeRoom("A"),makeRoom("B")]);
  let members=[{agent_id:"reviewer",membership_id:"member-reviewer",status:"idle",runner:{profile:"runtime"}}];
  api.hook=path=>path==="/v1/member/list" ? {members} : undefined;
  const ui=await launch(api),input=ui.el("message-input"),list=ui.el("mention-options");
  input.value="@";input.selectionStart=input.selectionEnd=1;await input.emit("input");
  const old=list.children[0];members=[];await ui.refresh();await old.emit("click");
  assert.equal(input.value,"@");assert.equal(list.hidden,true);
  await ui.refresh();await input.emit("click");assert.equal(list.hidden,true);
  members=[{agent_id:"developer",membership_id:"member-developer",status:"paused",runner:{profile:"runtime"}}];
  await ui.refresh();await input.emit("click");assert.equal(list.children[0].textContent,"@developer");
  await ui.select("B");assert.equal(list.hidden,true);assert.equal(input.getAttribute("aria-expanded"),"false");
  await ui.select("A");assert.equal(input.value,"@");assert.equal(list.hidden,true);
});

test("Enter sends once while composing, modified Enter and held keys never submit messages", async () => {
  const api = server([makeRoom("A")]), ui = await launch(api), input = ui.el("message-input");
  const sends = () => api.calls.filter(call => call.path === "/v1/send");
  await ui.draft("中文输入");
  for (const keys of [{ isComposing: true }, { keyCode: 229 }, { shiftKey: true }, { altKey: true }, { repeat: true }]) {
    await input.emit("keydown", { key: "Enter", ...keys }); await settle();
    assert.equal(sends().length, 0);
  }
  await input.emit("keydown", { key: "Enter" }); await settle();
  assert.equal(sends().length, 1); assert.equal(sends()[0].data.text, "中文输入");
  assert.equal(input.value, "");
  await ui.draft("下一条草稿");
  await input.emit("keydown", { key: "Enter", repeat: true }); await settle();
  assert.equal(sends().length, 1); assert.equal(input.value, "下一条草稿");
  await ui.draft("   ");
  await input.emit("keydown", { key: "Enter" }); await settle();assert.equal(sends().length, 1);
});

test("Ctrl/Command Enter inserts a newline at the selection, retains drafts and leaves pending messages untouched", async () => {
  const api = server([makeRoom("A")]), ui = await launch(api), input = ui.el("message-input");
  for (const keys of [{ctrlKey:true}, {metaKey:true}]) {
    await ui.draft("前文选中后文"); input.selectionStart = 2; input.selectionEnd = 4;
    let prevented = false;
    await input.emit("keydown", {key:"Enter", ...keys, preventDefault(){prevented=true;}});
    assert.equal(prevented, true); assert.equal(input.value, "前文\n后文"); assert.equal(input.selectionStart, 3);
    assert.equal(api.calls.filter(call => call.path === "/v1/send").length, 0);
    const reload = await launch(api, ui.saved);assert.equal(reload.el("message-input").value,"前文\n后文");
  }
  let shiftPrevented = false;
  await input.emit("keydown", {key:"Enter",shiftKey:true,preventDefault(){shiftPrevented=true;}});
  assert.equal(shiftPrevented, false); // Keep the textarea's native Shift+Enter editing behavior.
  let finishSend;
  api.hook = path => path === "/v1/send" ? new Promise(resolve => {finishSend=resolve;}) : undefined;
  await input.emit("keydown", {key:"Enter"});await settle();assert.equal(input.readOnly,true);
  const text = input.value;
  await input.emit("keydown", {key:"Enter",ctrlKey:true});assert.equal(input.value,text);
  await input.emit("keydown", {key:"Enter"});await settle();
  assert.equal(api.calls.filter(call => call.path === "/v1/send").length, 1);
  finishSend({seq:2});await settle();
});

test("two tabs keep separate selections, drafts, pending sends and member activity across polling and reload", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  const a = await launch(api), b = await launch(api);
  await a.draft("draft-A");
  await b.select("B"); await b.draft("draft-B");
  await Promise.all([a.refresh(), b.refresh()]);
  assert.equal(a.el("room-name").textContent, "A");
  assert.equal(b.el("room-name").textContent, "B");
  api.hook = (path, data) => path === "/v1/send" && data.room_id === "A" ? Promise.reject(new Error("lost A receipt")) : undefined;
  await a.el("compose").emit("submit");
  assert.equal(a.el("message-input").readOnly, true);
  assert.equal(b.el("message-input").readOnly, false);
  await b.refresh(); assert.equal(b.el("message-input").value, "draft-B");
  const reloadA = await launch(api, a.saved), reloadB = await launch(api, b.saved);
  assert.equal(reloadA.el("room-name").textContent, "A");
  assert.equal(reloadA.el("message-input").value, "draft-A");
  assert.equal(reloadB.el("room-name").textContent, "B");
  assert.equal(reloadB.el("message-input").value, "draft-B");
  assert.equal(api.calls.filter(call => call.path === "/v1/rooms/open").length, 0);
  assert.ok(api.calls.filter(call => call.path === "/v1/member/list").some(call => call.data.room_id === "A"));
  assert.ok(api.calls.filter(call => call.path === "/v1/member/list").some(call => call.data.room_id === "B"));
});

test("a slow open receipt cannot replace a newer tab selection; reload reconciles without another POST", async () => {
  const api = server([makeRoom("A"), makeRoom("B"), makeRoom("C")]);
  const roomB = api.catalog.rooms[1]; delete roomB.service; roomB.runtime_status = "closed";
  api.hook = (path, data) => {
    if (path !== "/v1/rooms/open") return;
    const receipt = { ...data, status: "running" };
    api.opens.set(data.open_id, receipt); roomB.busy = true; roomB.runtime_status = "opening";
    return structuredClone(receipt);
  };
  const ui = await launch(api); await ui.select("B");
  await ui.select("C"); await ui.draft("C retained");
  const [receipt] = api.opens.values(); receipt.status = "completed"; receipt.service = identity(roomB);
  roomB.service = receipt.service; roomB.busy = false; roomB.runtime_status = "ready";
  await ui.refresh();
  assert.equal(ui.el("room-name").textContent, "C");
  assert.equal(ui.el("message-input").value, "C retained");
  const reload = await launch(api, ui.saved);
  assert.equal(reload.el("room-name").textContent, "C");
  assert.equal(api.calls.filter(call => call.path === "/v1/rooms/open").length, 1);
});

test("another room's lifecycle operation and runtime failure leave this tab usable", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  const a = await launch(api), b = await launch(api); await b.select("B");
  api.catalog.rooms[0].busy = true; api.catalog.rooms[0].runtime_status = "opening";
  await Promise.all([a.refresh(), b.refresh()]); await b.draft("B can send");
  assert.equal(a.el("send").disabled, true);
  assert.equal(b.el("send").disabled, false);
  await a.select("B"); assert.equal(a.el("room-name").textContent, "B");
  api.catalog.rooms[0].busy = false; api.catalog.rooms[0].runtime_status = "failed";
  api.catalog.rooms[0].runtime_error = "A cleanup incomplete"; delete api.catalog.rooms[0].service;
  await b.refresh();
  assert.equal(b.el("send").disabled, false);
  const detail = elementText(b.el("room-list").children.find(row => row.children[0].children[0].textContent === "A").children[0].children[2]);
  assert.match(detail, /暂时不可用/);
  assert.doesNotMatch(detail, /A cleanup incomplete/);
});

test("duplicate open clicks still enter the completed room, and a reload preserves a newer selection", async () => {
  const api = server([makeRoom("A"), makeRoom("B")]);
  const room = api.catalog.rooms[1]; delete room.service; room.runtime_status = "closed";
  api.hook = (path,data) => {
    if (path !== "/v1/rooms/open") return;
    const receipt = { ...data, status: "running" }; api.opens.set(data.open_id, receipt);
    return structuredClone(receipt);
  };
  const ui = await launch(api); await ui.select("B"); await ui.select("B");
  const [receipt] = api.opens.values(); receipt.status = "completed"; receipt.service = identity(room);
  room.service = receipt.service; room.runtime_status = "ready";
  await ui.refresh(); assert.equal(ui.el("room-name").textContent,"B");
  assert.equal(api.calls.filter(call => call.path === "/v1/rooms/open").length,1);

  const pendingApi = server([makeRoom("A"),makeRoom("B"),makeRoom("C")]);
  const pendingRoom = pendingApi.catalog.rooms[1]; delete pendingRoom.service; pendingRoom.runtime_status = "closed";
  pendingApi.hook = (path,data) => {
    if (path !== "/v1/rooms/open") return;
    const receipt = { ...data, status:"running" }; pendingApi.opens.set(data.open_id,receipt); return receipt;
  };
  const pendingUI = await launch(pendingApi); await pendingUI.select("B"); await pendingUI.select("C");
  const reload = await launch(pendingApi,pendingUI.saved);
  const [pending] = pendingApi.opens.values(); pending.status="completed"; pending.service=identity(pendingRoom);
  pendingRoom.service=pending.service; pendingRoom.runtime_status="ready";
  await reload.refresh(); assert.equal(reload.el("room-name").textContent,"C");
});

test("duplicate create submissions retain one ID while an unrelated ready room stays selectable", async () => {
  const api=server([makeRoom("A"),makeRoom("C")]), ui=await launch(api);
  let finish;
  api.hook=(path,data)=>path==="/v1/rooms/create" ? new Promise(resolve=>{ finish=()=>{
    const room={...makeRoom("B"),create_id:data.create_id};api.catalog.rooms.push(room);api.history.set("B",[]);resolve(room);
  }; }) : undefined;
  await ui.create("B"); await ui.el("create-form").emit("submit");
  assert.equal(api.calls.filter(call=>call.path==="/v1/rooms/create").length,1);
  await ui.select("C"); await ui.draft("C retained through create");
  finish(); await settle();
  assert.equal(ui.el("room-name").textContent,"C");
  assert.equal(ui.el("message-input").value,"C retained through create");
  assert.equal(api.catalog.rooms.filter(room=>room.name==="B").length,1);
});


function inboxFixture(latest = 60) {
  const api = server([makeRoom("A"),makeRoom("B")]);
  api.member = {agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"},execution:{paused:true,agent:{turn_number:0}}};
  api.latest = latest; api.expired = 0; api.chunk = 25; api.inboxHook = null;
  api.inboxStatus = () => ({latest_seq:api.latest,expired_through:api.expired,retained_entries:api.latest-api.expired,consumed_through:0,skipped_through:api.expired,skipped_entries:0,bytes:100,limits:{bytes:1000,entries:10000}});
  api.inboxPage = data => {
    if(data.after<api.expired)throw Object.assign(new Error("expired"),{code:"inbox_expired"});
    const end=Math.min(data.snapshot_seq,data.after+data.limit,data.after+api.chunk);
    return {snapshot_seq:data.snapshot_seq,expired_through:api.expired,next_after:end,has_more:end<data.snapshot_seq,status:api.inboxStatus(),entries:Array.from({length:end-data.after},(_,i)=>({seq:data.after+i+1,item:{provider:"gitlab",channel:"todos",text:`notice-${data.after+i+1}`},source:{status:"not_checked"}}))};
  };
  api.hook=(path,data)=>{
    const result=api.inboxHook?.(path,data);if(result!==undefined)return result;
    if(path==="/v1/member/list")return {members:[api.member]};
    if(path==="/v1/member/activity")return {member:api.member};
    if(path==="/v1/member/inbox/status")return api.inboxStatus();
    if(path==="/v1/member/inbox")return api.inboxPage(data);
  };
  return api;
}
async function openInboxFixture(api) {
  const ui=await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");
  await ui.el("agent-tab-inbox").emit("click");await settle();return ui;
}
const inboxSequences = ui => ui.el("inbox-entries").children.map(row=>Number(row.dataset.inboxSeq));

test("Inbox renders mixed internal events without platform controls and retains rows on refresh", async () => {
  const api = inboxFixture(3), original = api.inboxPage;
  api.inboxPage = data => {
    const page = original(data);
    page.entries = page.entries.map(entry => entry.seq === 2 ? {
      type:"task_event", seq:2, task_event:{event_id:"event-safe", operation_id:"connect-original", result_version:2, source_seq:1,
        event_type:"operation_completed", result_ref:"connect/original/2", created_at:"2026-11-11T01:00:00Z"},
    } : entry.seq === 3 ? {type:"unknown",seq:3} : {...entry,type:"platform_notification"});
    return page;
  };
  const ui = await openInboxFixture(api), rows = ui.el("inbox-entries").children;
  assert.deepEqual(inboxSequences(ui), [1,2,3]);
  assert.match(elementText(rows[0]), /GitLab/);
  assert.match(elementText(rows[1]), /内部事件/);
  assert.match(elementText(rows[1]), /操作结果已保存/);
  assert.match(elementText(rows[1]), /不代表原需求已完成/);
  assert.match(elementText(rows[1]), /connect-original/);
  assert.doesNotMatch(elementText(rows[1]), /通知来源设置|尚未解析|undefined/);
  assert.match(elementText(rows[2]), /无法识别的 Inbox 条目类型/);
  const row = rows[1]; row.children.at(-1).open = true;
  await ui.el("inbox-reload").emit("click");
  assert.equal(ui.el("inbox-entries").children[1], row);
  assert.equal(row.children.at(-1).open, true);
  assert.equal(api.calls.some(call => /confirm|resolve/.test(call.path)), false);
});

test("Inbox opens the latest page, fills short byte-limited reads, and browses a fixed snapshot",async()=>{
  const api=inboxFixture();api.chunk=7;const ui=await openInboxFixture(api);
  assert.deepEqual(inboxSequences(ui),Array.from({length:25},(_,i)=>i+36));
  assert.equal(ui.el("inbox-page").textContent,"第 1 页");
  assert.equal(ui.el("inbox-status").textContent,"60 条");
  assert.equal(ui.el("inbox-prev").disabled,true);
  const reads=()=>api.calls.filter(c=>c.path==="/v1/member/inbox");
  assert.deepEqual(reads().map(c=>c.data.after),[35,42,49,56]);
  ui.el("inbox-member-view").scrollTop=500;
  await ui.el("inbox-next-bottom").emit("click");
  assert.deepEqual(inboxSequences(ui),Array.from({length:25},(_,i)=>i+11));
  assert.equal(ui.el("inbox-member-view").scrollTop,0);
  assert.equal(ui.el("inbox-page-bottom").textContent,ui.el("inbox-page").textContent);
  assert.equal(ui.el("inbox-page").textContent,"第 2 页");
  api.latest=65;
  await ui.el("inbox-next").emit("click");assert.deepEqual(inboxSequences(ui),Array.from({length:10},(_,i)=>i+1));
  assert.equal(ui.el("inbox-page").textContent,"第 3 页");
  assert.equal(ui.el("inbox-next").disabled,true);
  await ui.el("inbox-prev-bottom").emit("click");
  // Return using sequence windows; the last partial old page must not skip #11.
  assert.deepEqual(inboxSequences(ui),Array.from({length:25},(_,i)=>i+11));
  assert.equal(ui.el("inbox-page").textContent,"第 2 页");
  assert.ok(reads().every(c=>c.data.snapshot_seq===60));
  assert.equal(api.calls.some(c=>/confirm|member\/run/.test(c.path)),false);
});

test("Inbox polling and manual refresh preserve history, expanded evidence, focus and position; latest is explicit",async()=>{
  const api=inboxFixture(),ui=await openInboxFixture(api);
  await ui.el("inbox-next").emit("click");
  const row=ui.el("inbox-entries").children[0],details=row.children.at(-1);details.open=true;
  ui.el("inbox-member-view").scrollTop=450;details.children[0].focus();
  const before=api.calls.filter(c=>c.path==="/v1/member/inbox").length;
  api.latest=63;await ui.refresh();await settle();
  assert.equal(api.calls.filter(c=>c.path==="/v1/member/inbox").length,before,"polling only inspects status");
  assert.match(ui.el("inbox-latest").textContent,/有更新/);
  assert.equal(ui.el("inbox-status").textContent,"63 条");
  await ui.el("inbox-reload").emit("click");
  assert.equal(ui.el("inbox-entries").children[0],row);assert.equal(details.open,true);
  assert.equal(ui.el("inbox-member-view").scrollTop,450);
  assert.equal(ui.document.activeElement,details.children[0]);
  assert.equal(ui.el("inbox-page").textContent,"第 2 页");
  assert.equal(inboxSequences(ui)[0],11);
  await ui.el("inbox-latest").emit("click");
  assert.equal(inboxSequences(ui).at(-1),63);assert.equal(ui.el("inbox-member-view").scrollTop,0);
  assert.equal(ui.el("inbox-latest").textContent,"最新");
  assert.equal(ui.el("inbox-page").textContent,"第 1 页");
});

test("Inbox cleanup invalidates visible history and races in short reads relocate once",async()=>{
  const api=inboxFixture(),ui=await openInboxFixture(api);
  await ui.el("inbox-next").emit("click");
  api.expired=20;await ui.refresh();await settle();
  assert.equal(inboxSequences(ui)[0],36);assert.equal(ui.el("inbox-page").textContent,"第 1 页");assert.match(ui.el("inbox-notice").textContent,/已过期.*重新定位/);
  assert.equal(ui.el("inbox-status").textContent,"40 条");
  api.chunk=5;let race=true;
  api.inboxHook=(path,data)=>{if(path==="/v1/member/inbox" && data.after===40 && race){race=false;api.expired=45;return api.inboxPage(data);}};
  await ui.el("inbox-reload").emit("click");
  assert.equal(inboxSequences(ui)[0],46);assert.equal(inboxSequences(ui).at(-1),60);
  assert.equal(ui.el("inbox-page").textContent,"第 1 页");
  api.expired=api.latest;await ui.refresh();await settle();
  assert.deepEqual(inboxSequences(ui),[]);assert.equal(ui.el("inbox-next").disabled,true);
});

test("Inbox read failures retain the page and retry, and loading blocks duplicate navigation",async()=>{
  const api=inboxFixture(),ui=await openInboxFixture(api);let reject;
  api.inboxHook=path=>{if(path==="/v1/member/inbox")return new Promise((_,r)=>reject=r);};
  const row=ui.el("inbox-entries").children[0];
  const pending=ui.el("inbox-next").emit("click");await settle();
  for(const id of ["inbox-reload","inbox-latest","inbox-prev","inbox-next","inbox-next-bottom"])assert.equal(ui.el(id).disabled,true);
  const count=api.calls.length;await ui.el("inbox-next-bottom").emit("click");assert.equal(api.calls.length,count);
  reject(new Error("offline"));await pending;
  assert.equal(ui.el("inbox-entries").children[0],row);assert.match(ui.el("inbox-notice").textContent,/当前页已保留/);
  assert.equal(ui.el("inbox-page").textContent,"第 1 页");
  await ui.refresh();await settle();assert.match(ui.el("inbox-notice").textContent,/读取失败/);
  api.inboxHook=null;await ui.el("inbox-next").emit("click");assert.equal(inboxSequences(ui)[0],11);
  assert.equal(ui.el("inbox-page").textContent,"第 2 页");
});

test("Inbox late reads and status checks cannot cross Room or Membership contexts",async()=>{
  for(const operation of ["page","status"]) {
    const api=inboxFixture(),ui=await openInboxFixture(api);let finish;
    api.inboxHook=(path,data)=>{
      if(path===(operation==="page"?"/v1/member/inbox":"/v1/member/inbox/status"))return new Promise(resolve=>finish=()=>resolve(operation==="page"?api.inboxPage(data):api.inboxStatus()));
    };
    const pending=operation==="page"?ui.el("inbox-next").emit("click"):ui.refresh();await settle();
    api.inboxHook=null;await ui.select("B");finish();await pending;await settle();
    assert.equal(ui.el("inbox-entries").children.length,0);
    await ui.el("members").children[0].querySelector(".member-summary").emit("click");await ui.el("agent-tab-inbox").emit("click");await settle();
    api.inboxHook=(path,data)=>path==="/v1/member/inbox"?new Promise(resolve=>finish=()=>resolve(api.inboxPage(data))):undefined;
    const late=ui.el("inbox-next").emit("click");await settle();
    api.member={...api.member,membership_id:"2".repeat(32)};api.inboxHook=null;
    await ui.refresh();await settle();finish();await late;
    assert.equal(ui.el("activity-dialog").open,false);
  }
});

test("Inbox initial failures and empty snapshots retain a working refresh entry",async()=>{
  const api=inboxFixture(0);api.inboxHook=path=>{if(path==="/v1/member/inbox/status")throw new Error("offline");};
  const ui=await openInboxFixture(api);assert.match(ui.el("inbox-notice").textContent,/请点击刷新重试/);
  api.inboxHook=null;await ui.el("inbox-reload").emit("click");
  assert.equal(ui.el("inbox-page").textContent,"暂无通知");assert.equal(ui.el("inbox-next").disabled,true);
  assert.equal(ui.el("inbox-status").textContent,"暂无通知");
  assert.equal(ui.el("inbox-reload").disabled,false);
  assert.match(ui.el("inbox-runtime").textContent,/暂停/);
  for (const count of [1, 26]) {
    api.latest=count;await ui.refresh();await settle();
    assert.equal(ui.el("inbox-latest").textContent,"有更新");
    await ui.el("inbox-latest").emit("click");
    assert.equal(ui.el("inbox-entries").children.length,Math.min(count,25));
    for (const id of ["inbox-pagination","inbox-pagination-bottom"]) assert.equal(ui.el(id).hidden,count===1);
  }
});

test("Lark Inbox separates channel, sender and conversation while retaining source evidence and attachment identity", async () => {
  const api=server([makeRoom("A")]);
  const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"},execution:{paused:true,agent:{turn_number:0}}};
  const common={provider:"lark",channel:"messages",instance:"https://open.feishu.cn",message_id:{namespace:"lark:message_id:cli_fixture",value:"om_saved"},receiver:{id:{namespace:"lark:open_id:cli_fixture",value:"ou_self"}},structured:true};
  const actor=(name,id,is_receiver=false)=>({name,id:{namespace:"lark:open_id:cli_fixture",value:id},is_receiver});
  const chat=(name,type="p2p")=>({name,type,id:{namespace:"lark:chat_id:cli_fixture",value:"oc_saved"}});
  const items=[
    {...common,sender:actor("","ou_self",true),conversation:chat(""),text:"好的"},
    {...common,sender:actor("张三","ou_peer"),conversation:chat(""),text:"![图片](lark-image:img_fixture)\n发送者：这是正文，必须保留"},
    {...common,sender:actor("","ou_123456789"),conversation:chat("研发群","group"),text:"收到"},
    {...common,structured:false,text:"飞书 · 旧消息\n原始正文，没有发送者元信息"},
    {...common,sender:actor("本人姓名","ou_self",true),text:"新消息"},
    {...common,sender:actor("张三","ou_peer"),changed:true,text:"更正后的正文"},
    {...common,sender:actor("同事甲","ou_peer"),conversation:chat("迭代v0.10.0","topic"),mentions:[actor("测试用户","ou_self",true)],text:"@测试用户（open_id: ou_self；当前接收账号） 请确认"},
    {...common,sender:actor("本人姓名","ou_self",true),context_only:true,text:"已代发"},
  ];
  api.hook=(path)=>{
    if(path==="/v1/member/list")return {members:[member]};
    if(path==="/v1/member/activity")return {member};
    if(path==="/v1/member/inbox/status")return {latest_seq:items.length,expired_through:0,retained_entries:items.length,bytes:100,limits:{bytes:1000}};
    if(path==="/v1/member/inbox")return {snapshot_seq:items.length,next_after:items.length,has_more:false,status:{latest_seq:items.length,expired_through:0,retained_entries:items.length,bytes:100,limits:{bytes:1000}},entries:items.map((item,i)=>({seq:i+1,origin:i===7?{kind:"agent",agent_id:"assistant",status:"succeeded"}:undefined,source:{source_ref:`src_${i}`,status:"not_checked"},received_at:"2026-11-06T08:06:57Z",item:{...item,created_at:"2026-11-06T07:00:00Z"}}))};
  };
  const ui=await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
  await ui.el("agent-tab-inbox").emit("click");await settle();
  const rows=ui.el("inbox-entries").children;
  const part=(row,name)=>row.className===name ? row : row.children.map(child=>part(child,name)).find(Boolean);
  const senderLabel = row => part(row,"inbox-entry-toggle").children[1].textContent;
  const heading=part(rows[0],"inbox-entry-header");
  assert.equal(heading.children[0].textContent,"#1");
  assert.equal(heading.children[1].textContent,"飞书消息");
  assert.equal(heading.children[2].dateTime,"2026-11-06T07:00:00.000Z");
  assert.equal(senderLabel(rows[0]),"我");
  assert.equal(part(rows[0],"inbox-chat"),undefined);
  assert.equal(part(rows[0],"message-text").textContent,"好的");
  const details=part(rows[0],"inbox-source-details");
  assert.equal(details.tag,"details");assert.equal(details.open,false);
  assert.equal(details.children[0].textContent,"来源详情");
  assert.match(elementText(details.children[1]),/ou_self/);assert.match(elementText(details.children[1]),/oc_saved/);
  assert.equal(senderLabel(rows[1]),"张三");
  assert.equal(part(rows[1],"inbox-chat"),undefined);
  assert.equal(part(rows[1],"message-text").textContent,items[1].text);
  const attachment=part(rows[1],"message-text").markdownOptions.attachmentURL("lark-image:img_fixture");
  const query=new URL(attachment,"http://fixture").searchParams;
  assert.equal(query.get("seq"),"2");assert.equal(query.get("membership_id"),member.membership_id);
  assert.equal(senderLabel(rows[2]),"飞书用户 · …456789");
  assert.equal(part(rows[2],"inbox-chat").textContent,"研发群");
  assert.deepEqual(part(rows[2],"inbox-message-heading").children.map(child=>child.className),["inbox-sender","inbox-chat"]);
  assert.match(elementText(part(rows[2],"inbox-source-details")),/oc_saved/);
  assert.equal(part(rows[3],"message-text").textContent,items[3].text);
  assert.equal(senderLabel(rows[3]),"通知内容");
  assert.equal(senderLabel(rows[4]),"本人姓名（我）");
  assert.equal(senderLabel(rows[5]),"张三");
  assert.match(part(rows[5],"inbox-change quiet").textContent,/不自动重做已完成动作/);
  assert.equal(part(rows[5],"message-text").textContent,"更正后的正文");
  assert.equal(part(rows[6],"inbox-chat").textContent,"迭代v0.10.0");
  assert.equal(part(rows[6],"message-text").markdownOptions.nativeTokens.length > 0,true);
  assert.equal(part(rows[6],"message-text").textContent,items[6].text);
  assert.match(elementText(part(rows[6],"inbox-source-details")),/测试用户（我）/);
  assert.equal(senderLabel(rows[7]),"本人姓名（我） · Agent 代发");
  assert.match(elementText(part(rows[7],"inbox-source-details")),/进展上下文，不触发新的自动回复或待办/);
  assert.equal(api.calls.some(call=>/confirm|member\/run/.test(call.path)),false);
});

test("Room attachment rendering binds the saved integration message and excludes ordinary messages", async () => {
  const api = server([makeRoom("A")]);
  const source = { provider:"gitlab", channel:"events", instance:"https://gitlab.invalid", project_id:312 };
  api.history.set("A", [
    {...message(1, "图片评论"), author:{kind:"integration",id:"gitlab"}, source},
    {...message(2, "普通消息"), source},
  ]);
  const ui = await launch(api);
  const options = ui.el("messages").children.find(el => el.id === "message-1").querySelector(".message-text").markdownOptions;
  const query = new URL(options.attachmentURL("/uploads/524bb5cf042cd0bb3ef9a7a117a744b7/image.png"), "http://fixture").searchParams;
  assert.equal(query.get("seq"), "1");
  assert.equal(query.get("room_id"), "A");
  assert.equal(query.get("room_instance"), "instance-A");
  assert.equal(query.get("service_epoch"), "epoch-A");
  assert.equal(query.has("membership_id"), false);
  const ordinary = ui.el("messages").children.find(el => el.id === "message-2").querySelector(".message-text").markdownOptions;
  assert.equal(ordinary.attachmentURL, undefined);
  assert.equal(ordinary.prepareText, undefined);
  assert.deepEqual(ordinary.memberNames, []);
});

for (const provider of ["lark", "gitlab"]) test(`${provider} Inbox preview binds image requests to the saved membership and sequence`, async () => {
  const api = server([makeRoom("A")]);
  const member = {agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"},execution:{paused:true,agent:{turn_number:0}}};
  const source = provider === "lark" ? {provider,channel:"messages",message_id:{value:"om_fixture"}}
    : {provider,channel:"todos",instance:"https://gitlab.invalid",project_id:312};
  const href = provider === "lark" ? "lark-image:img_fixture" : "/uploads/524bb5cf042cd0bb3ef9a7a117a744b7/image.png";
  const text = provider === "lark" ? "image_key: img_fixture\n请分析图片" : `> ![截图](${href})`;
  api.hook = (path) => {
    if (path === "/v1/member/list") return {members:[member]};
    if (path === "/v1/member/activity") return {member};
    if (path === "/v1/member/inbox/status") return {latest_seq:9,expired_through:8,retained_entries:1,bytes:100,limits:{bytes:1000}};
    if (path === "/v1/member/inbox") return {snapshot_seq:9,next_after:9,has_more:false,status:{latest_seq:9,expired_through:8,retained_entries:1,bytes:100,limits:{bytes:1000}},entries:[{seq:9,item:{...source,text}}]};
  };
  const ui = await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
  await ui.el("agent-tab-inbox").emit("click");await settle();
  const options = ui.el("inbox-entries").children[0].querySelectorAll("div.message-text")[0].markdownOptions;
  const query = new URL(options.attachmentURL(href),"http://fixture").searchParams;
  assert.equal(query.get("seq"),"9");
  assert.equal(query.get("agent_id"),member.agent_id);
  assert.equal(query.get("membership_id"),member.membership_id);
  assert.equal(query.get("service_epoch"),"epoch-A");
  assert.equal(api.calls.some(call => /confirm|member\/run/.test(call.path)),false);
});

test("natural-language policy settings distinguish suggestions and never run members", async()=> {
 const api=server([makeRoom("A")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 let history=[],revision=0;
 api.hook=(path,data)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read") {const current=[...new Map(history.map(r=>[r.id,r])).values()];return {revision,history:structuredClone(history),current:structuredClone(current),effective:current.filter(r=>r.status==="active")};}
  if(path==="/v1/matters/list")return {items:[],total:0,complete:true};
  if(path==="/v1/policy/update"){
   assert.equal(data.caller.kind,"human");assert.equal(data.membership_id,member.membership_id);assert.equal(Object.hasOwn(data.policy,"revision"),false);assert.equal(data.policy.conversation,undefined);
   history.push({...structuredClone(data.policy),conversation:{mode:"explicit_long_term",basis:"真实对话来源"},version:data.policy.version+1,source:{user:"tester",text:data.policy.source_text},changed_by:{kind:"human",id:"tester"},updated_at:"2026-11-04T01:00:00Z"});revision++;return {};
  }
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
 await ui.el("agent-tab-policy").emit("click");await settle();
 assert.equal(ui.el("policy-member-view").hidden,false);
 assert.equal(ui.el("policy-empty").hidden,false);
 await ui.el("policy-new").emit("click");assert.equal(ui.el("policy-empty").hidden,true);
 await ui.el("policy-cancel").emit("click");assert.equal(ui.el("policy-empty").hidden,false);
 await ui.el("policy-new").emit("click");ui.el("policy-text").value="简短中文回复";
 await ui.el("policy-suggest").emit("click");await settle();
 assert.equal(ui.el("policy-empty").hidden,true);
 assert.match(elementText(ui.el("policy-entries").children[0].children[0]),/建议.*未生效/);
 await ui.el("policy-entries").children[0].children[0].children[1].children[0].emit("click");await ui.el("policy-form").emit("submit");await settle();
 assert.match(elementText(ui.el("policy-entries").children[0].children[0]),/有效/);
 const change=api.calls.filter(c=>c.path==="/v1/policy/update").at(-1).data.policy;
 assert.equal(change.version,1);for(const key of ["kind","scope","scope_from","actions","conditions","exceptions"])assert.equal(Object.hasOwn(change,key),false);
 await ui.el("policy-entries").children[0].children[0].children[1].children[1].emit("click");await settle();
 assert.match(elementText(ui.el("policy-entries").children[0].children[0]),/已撤销/);
 assert.equal(history.length,3);assert.equal(api.calls.some(c=>/member\/run|inbox\/confirm/.test(c.path)),false);
});

test("long-term rule editing preserves expiry and separates source from interpretation",async()=>{
 const api=server([makeRoom("A")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 const record={id:"contacts",version:1,status:"active",text:"AgenticHub 的这类报错，优先建议找 hongwei 和 luojun",expires_at:"2099-01-01T00:00:00Z",source:{user:"tester",seq:18,text:"记住这类报错优先找 hongwei 和 luojun"},conversation:{basis:"上下文明确指向 AgenticHub 报错处理约定"},changed_by:{kind:"agent",id:"assistant"},updated_at:"2026-11-06T01:00:00Z"};
 api.hook=(path,data)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read")return {revision:1,history:[record],current:[record],effective:[record]};
  if(path==="/v1/policy/update")return {};
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 const card=ui.el("policy-entries").children[0];
 assert.match(elementText(card),/有效期至/);
 assert.match(elementText(card.children[3]),/会话消息 #18.*来源用户 tester/s);
 assert.match(elementText(card.children[3]),/原始来源.*记住这类报错.*Agent 理解：上下文明确/s);
 await card.children[0].children[1].children[0].emit("click");
 assert.equal(ui.el("policy-editor-title").textContent,"修改规则");
 assert.equal(ui.el("policy-text").value,record.text);
 ui.el("policy-text").value="AgenticHub 这类报错先建议找 hongwei；联系前询问我";await ui.el("policy-form").emit("submit");await settle();
 let change=api.calls.filter(c=>c.path==="/v1/policy/update").at(-1).data.policy;
 assert.equal(new Date(change.expires_at).getTime(),new Date(record.expires_at).getTime());assert.equal(change.version,1);
 for(const key of ["kind","scope","scope_from","actions","conditions","exceptions","conversation"])assert.equal(Object.hasOwn(change,key),false);
 await ui.el("policy-entries").children[0].children[0].children[1].children[0].emit("click");
 ui.el("policy-expires").value="";await ui.el("policy-form").emit("submit");await settle();
 change=api.calls.filter(c=>c.path==="/v1/policy/update").at(-1).data.policy;assert.equal(Object.hasOwn(change,"expires_at"),false);
 assert.equal(api.calls.some(c=>/member\/run|actions\/execute|inbox\/confirm|matters\/list/.test(c.path)),false);
});

test("long-term rules save without type, platform connection or project fields",async()=>{
 const api=server([makeRoom("A")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 api.hook=(path,data)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read")return {revision:0,history:[],current:[],effective:[]};
  if(path==="/v1/policy/update")return {};
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
 await ui.el("agent-tab-policy").emit("click");
 const before=api.calls.filter(c=>c.path.startsWith("/v1/platforms")).length;
 await ui.el("policy-new").emit("click");await settle();
 for(const id of ["policy-kind","policy-rule-fields","policy-connection","policy-project","policy-object-type"])assert.equal(ui.el(id),undefined);
 ui.el("policy-text").value="项目 A 的使用问题核实现行文档后直接回复；涉及交付时间先问我。";
 await ui.el("policy-form").emit("submit");await settle();
 const change=api.calls.find(c=>c.path==="/v1/policy/update").data.policy;
 assert.equal(change.text,"项目 A 的使用问题核实现行文档后直接回复；涉及交付时间先问我。");
 for(const key of ["kind","scope","scope_from","actions","conditions","exceptions"])assert.equal(Object.hasOwn(change,key),false);
 assert.equal(api.calls.filter(c=>c.path.startsWith("/v1/platforms")).length,before);
 assert.equal(api.calls.some(c=>/actions\/execute|member\/run/.test(c.path)),false);
});

test("AN-02.2 lost saves require a fresh version and late reads cannot cross rooms",async()=>{
 const api=server([makeRoom("A"),makeRoom("B")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 let finish,delay=false;
 api.hook=(path,data)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read")return delay ? new Promise(resolve=>finish=()=>resolve({revision:99,history:[],current:[],effective:[]})) : {revision:0,history:[],current:[],effective:[]};
  if(path==="/v1/matters/list")return {items:[],total:0,complete:true};
  if(path==="/v1/policy/update")throw Error("response lost");
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 await ui.el("policy-new").emit("click");ui.el("policy-text").value="简短回复";
 await ui.el("policy-form").emit("submit");await settle();await ui.el("policy-form").emit("submit");await settle();
 assert.equal(api.calls.filter(c=>c.path==="/v1/policy/update").length,1);assert.match(ui.el("policy-form-status").textContent,/重新读取.*核对/);
 assert.equal(ui.el("policy-form-feedback").hidden,false);assert.equal(ui.el("policy-form-feedback").dataset.error,"true");
 assert.equal(ui.el("policy-form-retry").hidden,false);assert.equal(ui.document.activeElement,ui.el("policy-form-status"));
 assert.equal(ui.el("policy-form-feedback").scrollIntoViewCount,1);
 const readsBeforeRetry=api.calls.filter(c=>c.path==="/v1/policy/read").length;await ui.refresh();await settle();assert.equal(api.calls.filter(c=>c.path==="/v1/policy/read").length,readsBeforeRetry);
 delay=true;const pending=ui.el("policy-form-retry").emit("click");await settle();await ui.select("B");finish();await pending;await settle();
 assert.doesNotMatch(ui.el("policy-status").textContent,/99/);
});

test("policy conflict reload keeps the draft and expiry and saves only after explicit review",async()=>{
 const api=server([makeRoom("A")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 let record={id:"style",version:1,status:"active",text:"原来的规则",source:{user:"tester",text:"原始要求"},changed_by:{kind:"human",id:"tester"},updated_at:"2026-11-06T01:00:00Z"};
 let updates=0,failRead=false;
 api.hook=(path,data)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read") {
   if(failRead)throw Error("temporarily unavailable");
   return {revision:record.version,history:[record],current:[record],effective:[record]};
  }
  if(path==="/v1/policy/update"){
   updates++;
   if(updates===1){record={...record,version:2,text:"另一入口保存的规则"};throw Object.assign(Error("version conflict"),{code:"conflict",outcome:"not_applied"});}
   assert.equal(data.policy.version,2);
   record={...record,...data.policy,version:3};return {};
  }
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 await ui.el("policy-entries").children[0].children[0].children[1].children[0].emit("click");
 ui.el("policy-text").value="保留排版的草稿\n\n第二段";ui.el("policy-expires").value="2099-01-01T12:30";
 await ui.el("policy-form").emit("submit");await settle();
 assert.match(ui.el("policy-form-status").textContent,/本次修改未保存/);
 assert.equal(ui.el("policy-save").disabled,true);assert.equal(ui.el("policy-new").disabled,true);
 failRead=true;await ui.el("policy-form-retry").emit("click");await settle();
 assert.match(ui.el("policy-form-status").textContent,/读取失败/);assert.equal(ui.el("policy-save").disabled,true);
 failRead=false;await ui.el("policy-form-retry").emit("click");await settle();
 assert.equal(ui.el("policy-form").hidden,false);assert.equal(ui.el("policy-form-feedback").dataset.error,"false");
 assert.equal(ui.el("policy-text").value,"保留排版的草稿\n\n第二段");assert.equal(ui.el("policy-expires").value,"2099-01-01T12:30");
 assert.equal(ui.el("policy-save").disabled,false);assert.equal(updates,1);
 assert.match(elementText(ui.el("policy-entries")),/另一入口保存的规则/);
 await ui.el("policy-form").emit("submit");await settle();
 assert.equal(updates,2);assert.equal(record.version,3);assert.equal(ui.el("policy-form").hidden,true);
});

test("R5 management navigates native followups, human evidence, receipts and source pages",async()=>{
 const api=server([makeRoom("A")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 const summary={ref:"unit-object",kind:"object",object_ref:"ref-object",target_ref:"ref-object",revision:4,status:"waiting_followup",summary:"已回复，等待确认",next:"等待客户确认",all_completed:false};
 let sourceRequests=0;
 api.hook=(path,data)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read")return {revision:1,current:[],history:[],effective:[]};
  if(path==="/v1/matters/list")return {items:[summary],total:1,complete:true};
  if(path==="/v1/matters/read"){
   assert.equal(data.followup.unit_ref,"unit-object");assert.equal(data.caller.kind,"human");
   return {target:{target:{provider:"gitlab",instance:"https://gitlab.test",object:{type:"MergeRequest",id:{value:"9001"}}}},unit:{revision:4,status:"waiting_followup",summary:"已回复",next:"等待确认",questions:[{text:"选 A 吗？",room_seq:5,answers:[{message:{author:{id:"tester"},seq:6,text:"这次选 A"}}]}],instructions:[{status:"fulfilled",intent:{body:"准确回复正文"},source:{seq:6,text:"这次选 A"}}],actions:[{request:{id:"reply-1",operation:"object.comment",input:{body:"准确回复正文"}},status:"succeeded",attempts:1,inspection:{account_label:"bot"},access:{account:{id:{value:"101"}}},result:{message:"已回复",url:"https://gitlab.test/p/-/merge_requests/42#note_99"}}]}};
  }
  if(path==="/v1/matters/sources"){sourceRequests++;return {items:[{seq:data.after ? 2 : 1,source_ref:data.after ? "src-two":"src-one",status:"resolved"}],total:2,next_after:1,complete:!!data.after};}
  if(path==="/v1/matters/source" && data.followup.seq===2)return {source:{url:"https://gitlab.test/p/-/merge_requests/42"},delivery_id:"expired-delivery",resolution:{status:"resolved"},entry_status:"expired"};
  if(path==="/v1/matters/source")return {source:{url:"https://gitlab.test/p/-/merge_requests/42"},delivery_id:"immutable-delivery",resolution:{status:"resolved"},entry:{item:{text:"<script>原始通知正文</script>"}}};
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 assert.equal(api.calls.some(call=>call.path==="/v1/matters/list"),false);
 assert.equal(ui.el("policy-followups").open,false);assert.equal(ui.el("policy-matters").children.length,0);
 await expandDisclosure(ui.el("policy-followups"));
 const row=ui.el("policy-matters").children[0];assert.match(elementText(row.children[0]),/等待后续/);
 await expandDisclosure(row);
 const detail=row.followupPanel;
 await ui.el("followups-reload").emit("click");await settle();
 assert.equal(ui.el("policy-matters").children[0].open,true);
 assert.equal(ui.el("policy-matters").children[0].followupPanel,detail);
 const progress=detail.children[0];
 assert.match(elementText(progress),/处理进展/);assert.match(elementText(progress),/用户 tester #6：这次选 A/);assert.match(elementText(progress),/已落实/);assert.match(elementText(progress),/发表评论 · 已成功 · 1 次尝试/);
 assert.doesNotMatch(elementText(progress),/reply-1/);
 assert.equal(sourceRequests,0);
 const sources=detail.children[1];assert.equal(sources.children[0].textContent,"相关通知");
 await expandDisclosure(sources);assert.equal(sourceRequests,1);
 const sourceList=sources.children[1],source=sourceList.children[0];
 assert.match(source.children[0].textContent,/已关联到此对象/);
 assert.equal(api.calls.some(call=>call.path==="/v1/matters/source"),false);
 await expandDisclosure(source);assert.match(elementText(source.children[1]),/<script>原始通知正文<\/script>/);
 source.open=false;await source.emit("toggle");await expandDisclosure(source);
 assert.equal(api.calls.filter(call=>call.path==="/v1/matters/source").length,1);
 await sourceList.children[1].emit("click");await settle();assert.equal(sourceRequests,2);
 await expandDisclosure(sourceList.children.at(-1));assert.match(elementText(sourceList.children.at(-1)),/原通知正文已过期.*跟进与动作记录继续保留/);
 ui.el("followups-history").checked=true;await ui.el("followups-history").emit("change");await settle();
 assert.equal(api.calls.filter(call=>call.path==="/v1/matters/list").at(-1).data.followup.include_completed,true);
 assert.equal(api.calls.some(call=>/decisions\/|member\/run|inbox\/confirm|actions\/execute/.test(call.path)),false);
});

test("R5 late followup details cannot enter another Room",async()=>{
 const api=server([makeRoom("A"),makeRoom("B")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 let finish;
 api.hook=(path,data)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read")return {revision:0,current:[],history:[],effective:[]};
  if(path==="/v1/matters/list")return {items:[{ref:"unit-one",object_ref:"ref-one",kind:"object",status:"pending"}],total:1,complete:true};
  if(path==="/v1/matters/read")return new Promise(resolve=>finish=()=>resolve({target:{target:{provider:"gitlab",instance:"https://gitlab.test",object:{type:"MergeRequest",id:{value:"private-9001"}}}},unit:{revision:1,status:"pending"}}));
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 await expandDisclosure(ui.el("policy-followups"));
 const row=ui.el("policy-matters").children[0];await expandDisclosure(row);await ui.select("B");finish();await settle();
 assert.equal(row.followupPanel.children.length,0);
});

test("followup inspection ignores a closed panel's response and resets on tab reentry",async()=>{
 const api=server([makeRoom("A")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 let finish,listCalls=0;
 api.hook=(path)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read")return {revision:1,current:[],history:[],effective:[]};
  if(path==="/v1/matters/list"){
   listCalls++;
   if(listCalls===1)return new Promise(resolve=>finish=()=>resolve({items:[{ref:"old",kind:"unresolved_source",seq:1,status:"partial"}],total:1,complete:true}));
   return {items:[],total:0,complete:true};
  }
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 assert.equal(ui.el("policy-entries").children.length,0);assert.equal(ui.el("policy-empty").hidden,false);assert.equal(listCalls,0);
 await expandDisclosure(ui.el("policy-followups"));
 ui.el("policy-followups").open=false;await ui.el("policy-followups").emit("toggle");finish();await settle();
 assert.equal(ui.el("policy-matters").children.length,0);assert.equal(ui.el("followups-status").textContent,"");
 await expandDisclosure(ui.el("policy-followups"));assert.equal(listCalls,2);assert.match(elementText(ui.el("policy-matters")),/暂无跟进记录/);
 await ui.el("agent-tab-inbox").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 assert.equal(ui.el("policy-followups").open,false);assert.equal(listCalls,2);
 assert.equal(api.calls.some(call=>/member\/run|inbox\/confirm|actions\/execute|matters\/resolve/.test(call.path)),false);
});

test("followup inspection errors do not hide rules and refresh only the records",async()=>{
 const api=server([makeRoom("A")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 let fail=true;
 api.hook=(path)=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read")return {revision:1,current:[],history:[],effective:[]};
  if(path==="/v1/matters/list"){
   if(fail)throw Error("records unavailable");
   return {items:[{ref:"question",kind:"discussion",status:"waiting_user",questions:[{text:"需要你的决定"}]}],total:1,complete:true};
  }
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 const rules=ui.el("policy-entries").children[0];
 await expandDisclosure(ui.el("policy-followups"));assert.match(ui.el("followups-status").textContent,/records unavailable/);
 assert.equal(ui.el("policy-entries").children[0],rules);assert.doesNotMatch(ui.el("policy-status").textContent,/失败/);
 fail=false;await ui.el("followups-reload").emit("click");await settle();
 assert.equal(api.calls.filter(call=>call.path==="/v1/policy/read").length,1);
 const row=ui.el("policy-matters").children[0];assert.equal(row.children[0].children[1].dataset.attention,"true");assert.match(elementText(row),/待你答复：需要你的决定/);
});

test("rules failing to load still allow explicit read-only followup inspection",async()=>{
 const api=server([makeRoom("A")]);
 const member={agent_id:"assistant",membership_id:"1".repeat(32),status:"idle",runner:{profile:"runtime"}};
 api.hook=path=>{
  if(path==="/v1/member/list")return {members:[member]};
  if(path==="/v1/member/activity")return {member};
  if(path==="/v1/policy/read")throw Error("rules unavailable");
  if(path==="/v1/matters/list")return {items:[],total:0,complete:true};
 };
 const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();await ui.el("agent-tab-policy").emit("click");await settle();
 assert.match(ui.el("policy-status").textContent,/rules unavailable/);
 assert.equal(api.calls.some(call=>call.path==="/v1/matters/list"),false);
 await expandDisclosure(ui.el("policy-followups"));
 assert.match(elementText(ui.el("policy-matters")),/暂无跟进记录/);
 assert.match(ui.el("policy-status").textContent,/rules unavailable/);
});

for (const [name, reset, exhausted] of [["paused", false, false], ["budget", false, true], ["session", true, false], ["session and budget", true, true]]) {
  test(`enable collaboration handles ${name} through the existing action`, async () => {
    const api = server([makeRoom("A")]);
    const member = { agent_id: "reviewer", membership_id: "generation-reviewer", status: exhausted ? "budget_exhausted" : reset ? "backend_blocked" : "paused",
      runner: { profile: "runtime" }, unread_count: 1,
      execution: { paused: true, active: false, session_reset_required: reset, turn_budget: { used: exhausted ? 7 : 1, limit: 7, grant: 7 }, agent: { turn_number: 1, turn: { status: "failed" } } } };
    api.hook = (path) => {
      if (path === "/v1/member/list") return { members: [structuredClone(member)] };
      if (path === "/v1/member/activity") return { member: structuredClone(member) };
      if (path === "/v1/member/run") {
        member.execution.paused = false; member.execution.session_reset_required = false; member.status = "idle";
        if (exhausted) member.execution.turn_budget.limit += 7;
        return structuredClone(member.execution);
      }
    };
    const ui = await launch(api);
    await ui.el("members").children[0].querySelector(".member-summary").emit("click"); await settle();
    const hint = ui.el("agent-enable-hint");
    assert.equal(hint.hidden, !reset && !exhausted);
    assert.equal(hint.textContent.includes("重置会话，清除私有上下文"), reset);
    assert.equal(hint.textContent.includes("聊天记录和工作文件会保留"), reset);
    assert.equal(hint.textContent.includes("追加 7 回合"), exhausted);
    const button = ui.el("agent-actions").children[0];
    assert.equal(button.textContent, "启用"); assert.equal(button.disabled, false);
    await button.emit("click"); await settle();
    assert.equal(api.calls.filter(call => call.path === "/v1/member/run").length, 1);
    assert.equal(api.calls.some(call => call.path === "/v1/member/session/rotate"), false);
    assert.equal(ui.el("agent-actions").children[0].textContent, "暂停");
    assert.equal(hint.hidden, true);
    assert.equal(member.execution.turn_budget.used, exhausted ? 7 : 1);
  });
}

test("an unconfirmed enable is observed without automatically replaying the mutation", async () => {
  const api = server([makeRoom("A")]);
  const member = { agent_id: "reviewer", membership_id: "generation-reviewer", status: "budget_exhausted", runner: { profile: "runtime" },
    execution: { paused: true, active: false, turn_budget: { used: 16, limit: 16, grant: 16 }, agent: { turn_number: 16 } } };
  api.hook = path => {
    if (path === "/v1/member/list") return { members: [structuredClone(member)] };
    if (path === "/v1/member/activity") return { member: structuredClone(member) };
    if (path === "/v1/member/run") throw new Error("response lost");
  };
  const ui = await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click"); await settle();
  await ui.el("agent-actions").children[0].emit("click"); await settle();
  assert.match(ui.el("sync-error").textContent, /操作未确认/);
  await ui.refresh(); await settle();
  assert.equal(api.calls.filter(call => call.path === "/v1/member/run").length, 1);
});

const gitlabPath = action => `/v1/platform/gitlab/notifications/${action}`;
const gitlabWrites = api => api.calls.filter(c => c.path === gitlabPath("configure"));
async function openGitLab(ui) { await openNotification(ui,"gitlab"); await settle(); }
async function editGitLab(ui, id, value, event = "change") { ui.el(id).value = value; await ui.el(id).emit(event); }
async function selectGitLabProject(ui, path) {
  await expandDisclosure(ui.el("gitlab-project-picker"));
  const input=ui.el("gitlab-project-options").children.map(row=>row.children[0]).find(input=>input.value===path);
  assert.ok(input,`project ${path} is listed`);input.checked=true;await input.emit("change");
}
async function toggleGitLab(ui, id, checked) { ui.el(id).checked = checked; await ui.el(id).emit("change"); }

test("notification account status stays separate from connection management",async()=>{
  const html=await readFile(new URL("../assets/index.html",import.meta.url),"utf8"),ids=[...html.matchAll(/\bid="([^"]+)"/g)].map(match=>match[1]);
  assert.equal(new Set(ids).size,ids.length,"HTML IDs must be unique across notification and connection dialogs");
  const {api}=todosServer(),ui=await launch(api);await openGitLab(ui);
  await editGitLab(ui,"gitlab-connection","a".repeat(32));
  const account=ui.el("gitlab-notification-account").textContent;assert.match(account,/@alice/);
  await ui.el("open-settings").emit("click");await ui.el("connection-new").emit("click");
  assert.equal(ui.el("gitlab-notification-account").textContent,account);
  assert.notEqual(ui.el("gitlab-account").textContent,account);
});
test("Escape dismisses an open native select before the notification panel",async()=>{
  const {api}=todosServer(),ui=await launch(api);await openGitLab(ui);
  const select=ui.el("gitlab-connection");let pickerOpen=true;
  select.closest=selector=>selector==="select:open" && pickerOpen ? select : null;
  await ui.el("notification-detail").emit("keydown",{key:"Escape",target:select});
  assert.equal(ui.el("notification-detail").open,true);
  pickerOpen=false;
  await ui.el("notification-detail").emit("keydown",{key:"Escape",target:select,defaultPrevented:true});
  assert.equal(ui.el("notification-detail").open,true);
  await ui.el("notification-detail").emit("keydown",{key:"Escape",target:select});
  assert.equal(ui.el("notification-detail").open,false);
});
test("GitLab channel switches preserve disclosure state and retain independent drafts",async()=>{
  const {api,events}=todosServer();events.get("A").config.enabled=false;
  const ui=await launch(api);await openGitLab(ui);
  assert.equal(ui.el("gitlab-sync").hidden,false);assert.equal(ui.el("gitlab-sync").disabled,true);
  await toggleGitLab(ui,"gitlab-todos-enabled",true);
  assert.equal(ui.el("gitlab-todos-settings").open,false);assert.equal(ui.el("gitlab-events-enabled").checked,false);
  await toggleGitLab(ui,"gitlab-events-enabled",true);
  assert.equal(ui.el("gitlab-events-settings").open,false);
  await expandDisclosure(ui.el("gitlab-events-settings"));
  await toggleGitLab(ui,"gitlab-events-enabled",false);assert.equal(ui.el("gitlab-events-settings").open,true);
  await toggleGitLab(ui,"gitlab-events-enabled",true);assert.equal(ui.el("gitlab-events-settings").open,true);
  await ui.el("close-notification").emit("click");await openGitLab(ui);
  assert.equal(ui.el("gitlab-todos-enabled").checked,true);assert.equal(ui.el("gitlab-events-enabled").checked,true);
  assert.equal(gitlabWrites(api).length,0);
});
test("GitLab shared sync status preserves independent failures and rejects stale success",async()=>{
  const {api,events,todos}=todosServer({enabled:true}),original=api.hook;let offline=false;
  Object.assign(events.get("A"),{status:"backoff",error_code:"query_failed",pending:2,last_check:"2026-11-07T01:00:00Z",retry_at:"2026-11-07T01:01:00Z"});
  Object.assign(todos.get("A"),{last_check:"2026-11-07T01:00:30Z"});
  api.hook=(path,body)=>offline && path.startsWith("/v1/platform/notifications?") ? Promise.reject(Error("offline")) : original(path,body);
  const ui=await launch(api);await openGitLab(ui);
  ui.el("gitlab-events-settings").open=false;ui.el("gitlab-todos-settings").open=false;
  assert.match(ui.el("gitlab-events-status").textContent,/最近检查.*待投递 2.*下次重试.*查询失败/);
  assert.equal(ui.el("gitlab-events-status").attributes["data-error"],"true");
  assert.match(ui.el("gitlab-todos-status").textContent,/最近检查/);
  assert.doesNotMatch(ui.el("gitlab-todos-status").textContent,/查询失败|下次重试|待投递/);
  assert.equal(ui.el("gitlab-todos-status").attributes["data-error"],"false");
  offline=true;await ui.refresh();await settle();
  for(const channel of ["events","todos"]){
    assert.match(ui.el(`gitlab-${channel}-status`).textContent,/状态暂不可读/);
    assert.doesNotMatch(ui.el(`gitlab-${channel}-status`).textContent,/最近检查/);
  }
  assert.equal(gitlabWrites(api).length,0);
});

test("GitLab saves one provider model with one version and no repeated shared fields", async () => {
  const { api, events, todos } = todosServer({ enabled:true }), ui = await launch(api); await openGitLab(ui);
  for (const id of ["gitlab-events-interval", "gitlab-todos-interval", "gitlab-todos-inactive-interval", "gitlab-events-branches", "gitlab-events-ignore", "gitlab-todos-scope"]) assert.equal(ui.el(id), undefined);
  await openNotification(ui,"gitlab","b".repeat(32));
  await editGitLab(ui,"gitlab-interval","60","input");
  assert.equal(ui.el("gitlab-events-save"), undefined); assert.equal(ui.el("gitlab-todos-save"), undefined); await ui.el("gitlab-save").emit("click");
  assert.equal(gitlabWrites(api).length,1);
  const body=gitlabWrites(api)[0].data;
  assert.equal(body.version,0); assert.equal(body.channel,undefined); assert.equal(body.subscription_id,undefined);
  assert.equal(body.config.platform_id,"b".repeat(32));
  assert.equal(body.config.interval_seconds,60);
  for(const source of [body.config.events,body.config.todos]) { assert.equal(source.platform_id,undefined); assert.equal(source.target,undefined); assert.equal(source.interval_seconds,undefined); }
  assert.equal(body.config.todos.project_scope,undefined);assert.equal(body.config.todos.inactive_interval_seconds,undefined);
  for (const source of [events,todos]) assert.equal(source.get("A").config.interval_seconds,60);
  assert.equal(events.get("A").config.platform_id,"b".repeat(32)); assert.equal(todos.get("A").config.platform_id,"b".repeat(32));
  assert.equal(ui.el("gitlab-save").disabled,true);
  await ui.el("gitlab-sync").emit("click");
  const sync=api.calls.find(c=>c.path===gitlabPath("sync")); assert.equal(sync.data.version,1); assert.equal(sync.data.config,undefined);
});

test("GitLab can save common settings while both message types are disabled", async()=>{
  const {api,events}=todosServer(); Object.assign(events.get("A"),{subscription_version:0,status:"disabled"});events.get("A").config.enabled=false;
  const ui=await launch(api);await openGitLab(ui);await editGitLab(ui,"gitlab-connection","b".repeat(32));
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api).length,1);
  assert.equal(api.gitlabRecords.get("A").config.platform_id,"b".repeat(32));
  await ui.refresh();assert.equal(ui.el("gitlab-connection").value,"b".repeat(32));assert.equal(ui.el("gitlab-events-enabled").checked,false);
});

test("GitLab member target is fixed and ignores a forged recipient selector",async()=>{
  const {api}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  await editGitLab(ui,"gitlab-target",JSON.stringify({mode:"inbox",agent_id:"other",membership_id:"other"}));
  await editGitLab(ui,"gitlab-interval","60","input");await ui.el("gitlab-save").emit("click");
  assert.deepEqual(gitlabWrites(api)[0].data.config.target,notificationFixtureTarget);
  assert.equal(ui.el("gitlab-target").disabled,true);
});

test("GitLab enables one selected type while retaining one common config",async()=>{
  const {api,events,todos}=todosServer({bound:false});events.get("A").config.enabled=false;events.get("A").subscription_version=0;
  const ui=await launch(api);await openGitLab(ui);await editGitLab(ui,"gitlab-connection","a".repeat(32));
  await toggleGitLab(ui,"gitlab-todos-enabled",true);await ui.el("gitlab-save").emit("click");
  assert.equal(gitlabWrites(api).length,1);assert.equal(events.get("A").config.enabled,false);assert.equal(todos.get("A").config.enabled,true);
});

test("GitLab public draft survives polling, detail reopening, rail closing and connection management",async()=>{
  const {api}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  await selectGitLabProject(ui,"group/changed");await editGitLab(ui,"gitlab-interval","60","input");
  await ui.refresh();await ui.el("close-notification").emit("click");await openGitLab(ui);
  await ui.el("gitlab-manage-platforms").emit("click");await ui.el("close-settings").emit("click");await settle();
  await ui.el("close-notification").emit("click");await openGitLab(ui);
  assert.equal(ui.el("gitlab-project-summary").textContent,"group/changed");assert.equal(String(ui.el("gitlab-interval").value),"60");assert.equal(gitlabWrites(api).length,0);
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api)[0].data.config.events.project,"group/changed");
  assert.equal(gitlabWrites(api)[0].data.config.interval_seconds,60);
});

test("GitLab rejects an empty activity selection and preserves explicit empty todo filters",async()=>{
  const {api}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  await toggleGitLab(ui,"gitlab-events-all-types",false);assert.equal(ui.el("gitlab-save").disabled,true);
  await ui.refresh();assert.equal(ui.el("gitlab-events-type-opened").checked,false);
  await toggleGitLab(ui,"gitlab-events-all-types",true);
  await toggleGitLab(ui,"gitlab-todos-all-reasons",false);
  await ui.el("gitlab-save").emit("click");assert.deepEqual(gitlabWrites(api)[0].data.config.todos.filter.reasons,[]);
  await ui.refresh();assert.equal(ui.el("gitlab-todos-reason-mentioned").checked,false);
});

test("GitLab todo select-all controls track partial selections and keep groups independent",async()=>{
  const {api}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  const groups = [
    ["reasons","reason",["mentioned","assigned","review_requested","other"]],
    ["types","type",["merge_request","work_item"]],
  ];
  for (const [group,prefix,values] of groups) {
    const all=ui.el(`gitlab-todos-all-${group}`),first=`gitlab-todos-${prefix}-${values[0]}`;
    const other=ui.el(`gitlab-todos-all-${group === "reasons" ? "types" : "reasons"}`);
    assert.equal(all.checked,true);assert.equal(all.indeterminate,false);
    await toggleGitLab(ui,first,false);
    assert.equal(all.checked,false);assert.equal(all.indeterminate,true);
    await toggleGitLab(ui,`gitlab-todos-all-${group}`,true);
    assert.equal(all.checked,true);assert.equal(all.indeterminate,false);
    for(const value of values)assert.equal(ui.el(`gitlab-todos-${prefix}-${value}`).checked,true);
    await toggleGitLab(ui,`gitlab-todos-all-${group}`,false);
    assert.equal(all.checked,false);assert.equal(all.indeterminate,false);
    for(const value of values)assert.equal(ui.el(`gitlab-todos-${prefix}-${value}`).checked,false);
    assert.equal(other.checked,true);assert.equal(ui.el("gitlab-events-all-types").checked,true);
    await toggleGitLab(ui,first,true);
    assert.equal(all.checked,false);assert.equal(all.indeterminate,true);
    await toggleGitLab(ui,`gitlab-todos-all-${group}`,true);
  }
  await toggleGitLab(ui,"gitlab-todos-all-reasons",false);
  await toggleGitLab(ui,"gitlab-todos-type-work_item",false);
  assert.equal(gitlabWrites(api).length,0);
  await ui.el("gitlab-save").emit("click");
  assert.deepEqual(gitlabWrites(api)[0].data.config.todos.filter,{reasons:[],types:["merge_request"]});
  await ui.refresh();
  assert.equal(ui.el("gitlab-todos-all-reasons").checked,false);
  assert.equal(ui.el("gitlab-todos-all-reasons").indeterminate,false);
  assert.equal(ui.el("gitlab-todos-all-types").checked,false);
  assert.equal(ui.el("gitlab-todos-all-types").indeterminate,true);
});

test("GitLab validates the common interval before the one save",async()=>{
  const {api}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  await editGitLab(ui,"gitlab-interval","121","input");assert.equal(ui.el("gitlab-save").disabled,true);
  await editGitLab(ui,"gitlab-interval","2","input");assert.equal(ui.el("gitlab-save").disabled,true);
  await editGitLab(ui,"gitlab-interval","10","input");assert.equal(ui.el("gitlab-save").disabled,false);
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api).length,1);
});

test("GitLab saved settings with a failed source expose an explicit apply retry",async()=>{
  const {api,events,todos}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  api.gitlabApplyFailure.add("todos");await editGitLab(ui,"gitlab-connection","b".repeat(32));await ui.el("gitlab-save").emit("click");
  const eventVersion=events.get("A").subscription_version;
  assert.equal(api.gitlabRecords.get("A").config.platform_id,"b".repeat(32));assert.equal(todos.get("A").config.platform_id,"a".repeat(32));
  assert.equal(ui.el("gitlab-save").textContent,"重试应用");assert.equal(ui.el("gitlab-sync").disabled,true);assert.equal(ui.el("gitlab-todos-settings").open,true);
  await ui.refresh();assert.equal(ui.el("gitlab-save").textContent,"重试应用");assert.equal(gitlabWrites(api).length,1);
  api.gitlabApplyFailure.clear();await ui.el("gitlab-save").emit("click");
  assert.equal(gitlabWrites(api).length,2);assert.equal(gitlabWrites(api)[1].data.version,1);assert.equal(events.get("A").subscription_version,eventVersion);
  assert.equal(todos.get("A").config.platform_id,"b".repeat(32));assert.equal(ui.el("gitlab-save").disabled,true);
});

test("GitLab lost committed response is read back without a second save",async()=>{
  const {api}=todosServer({enabled:true}),hook=api.hook;let lose=true;
  api.hook=(path,data)=>{const result=hook(path,data);if(path===gitlabPath("configure")&&lose){lose=false;throw new Error("response lost");}return result;};
  const ui=await launch(api);await openGitLab(ui);await editGitLab(ui,"gitlab-interval","61","input");await ui.el("gitlab-save").emit("click");
  await ui.refresh();assert.equal(gitlabWrites(api).length,1);assert.equal(String(ui.el("gitlab-interval").value),"61");assert.equal(ui.el("gitlab-save").disabled,true);
});

test("GitLab uncommitted timeout retains its draft and needs an explicit retry",async()=>{
  const {api}=todosServer({enabled:true}),hook=api.hook;let fail=true;
  api.hook=(path,data)=>{if(path===gitlabPath("configure")&&fail)throw new Error("timeout");return hook(path,data);};
  const ui=await launch(api);await openGitLab(ui);await editGitLab(ui,"gitlab-interval","62","input");await ui.el("gitlab-save").emit("click");
  await ui.refresh();assert.equal(gitlabWrites(api).length,1);assert.equal(String(ui.el("gitlab-interval").value),"62");assert.equal(ui.el("gitlab-save").disabled,false);
  fail=false;await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api).length,2);
});

test("GitLab provider version conflicts read current state without replay",async()=>{
  const {api}=todosServer({enabled:true}),hook=api.hook;let conflict=true;
  api.hook=(path,data)=>{if(path===gitlabPath("configure")&&conflict)throw Object.assign(new Error("conflict"),{code:"conflict"});return hook(path,data);};
  const ui=await launch(api);await openGitLab(ui);await editGitLab(ui,"gitlab-interval","63","input");await ui.el("gitlab-save").emit("click");
  assert.equal(gitlabWrites(api).length,1);assert.match(ui.el("gitlab-feedback").textContent,/版本已变化/);
  conflict=false;await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api).length,2);
});

test("GitLab locks every setting during one save, blocks duplicate clicks and isolates late room replies",async()=>{
  const {api}=todosServer({enabled:true}),hook=api.hook;let release;
  api.hook=(path,data)=>path===gitlabPath("configure")?new Promise(resolve=>{release=()=>resolve(hook(path,data));}):hook(path,data);
  const ui=await launch(api);await openGitLab(ui);await editGitLab(ui,"gitlab-connection","b".repeat(32));
  const saving=ui.el("gitlab-save").emit("click");await settle();assert.equal(ui.el("gitlab-shared-fields").disabled,true);assert.equal(ui.el("gitlab-events-fields").disabled,true);assert.equal(ui.el("gitlab-todos-fields").disabled,true);
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api).length,1);
  await ui.select("B");release();await saving;await openGitLab(ui);
  assert.equal(ui.el("gitlab-connection").value,"a".repeat(32));assert.equal(String(ui.el("gitlab-interval").value),"17");assert.equal(ui.el("gitlab-feedback").textContent,"");
});

test("GitLab stale polling cannot roll back a completed provider save",async()=>{
  const {api}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);const hook=api.hook;let release;
  api.hook=(path,data)=>{if(path.startsWith("/v1/platform/notifications?")){const old=hook(path,data);return new Promise(resolve=>{release=()=>resolve(old);});}return hook(path,data);};
  const reading=ui.refresh();await settle();await editGitLab(ui,"gitlab-connection","b".repeat(32));await editGitLab(ui,"gitlab-interval","64","input");await ui.el("gitlab-save").emit("click");
  release();await reading;assert.equal(String(ui.el("gitlab-interval").value),"64");assert.equal(ui.el("gitlab-save").disabled,true);
});

test("GitLab project selection works without Workspace and only edits the public draft",async()=>{
  const {api}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  assert.equal(ui.el("notification-manage-binding"),undefined);assert.equal(ui.el("gitlab-events-project"),undefined);
  await selectGitLabProject(ui,"other/project");
  assert.equal(ui.el("gitlab-project-summary").textContent,"other/project");assert.equal(gitlabWrites(api).length,0);
  const hook=api.hook;api.hook=(path,data)=>path.startsWith("/v1/workspace?")?Promise.reject(new Error("offline")):hook(path,data);
  await ui.refresh();await editGitLab(ui,"gitlab-interval","65","input");assert.equal(ui.el("gitlab-save").disabled,false);
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api).length,1);assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
});

test("GitLab same connection reverified as a new account requires explicit apply",async()=>{
  const {api}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  // Runtime identity is evidence of the previously accepted account.
  api.gitlabRecords.set("A",{version:1,config:structuredClone(fixtureGitLabView([eventView({config:{enabled:true,platform_id:"a".repeat(32),project:"group/project-A",interval_seconds:5,filter:{}},metrics:{}}),todoView({config:{enabled:true,platform_id:"a".repeat(32),interval_seconds:30,filter:{}}})]).config)});
  api.platforms[0].validation={status:"valid",user_id:303,username:"carol"};
  await ui.el("gitlab-manage-platforms").emit("click");await ui.el("close-settings").emit("click");await settle();
  assert.match(ui.el("gitlab-notification-account").textContent,/@carol/);assert.equal(ui.el("gitlab-save").disabled,false);assert.equal(gitlabWrites(api).length,0);
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api).length,1);
});

test("GitLab reflects another tab applying and keeps the draft with its original observation",async()=>{
  const {api,events,todos}=todosServer({enabled:true}),ui=await launch(api);await openGitLab(ui);
  await editGitLab(ui,"gitlab-interval","66","input");
  api.gitlabRecords.set("A",{version:1,config:fixtureGitLabView([eventView(events.get("A")),todoView(todos.get("A"))]).config,applying:true});
  await ui.refresh();assert.equal(ui.el("gitlab-shared-fields").disabled,true);assert.equal(ui.el("gitlab-save").disabled,true);
  assert.match(ui.el("gitlab-feedback").textContent,/正在应用/);assert.equal(String(ui.el("gitlab-interval").value),"66");
  api.gitlabRecords.get("A").applying=false;await ui.refresh();assert.equal(ui.el("gitlab-save").disabled,false);
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api)[0].data.version,0);assert.equal(gitlabWrites(api)[0].data.config.interval_seconds,66);
  assert.match(ui.el("gitlab-feedback").textContent,/版本已变化/);
  assert.equal(gitlabWrites(api).length,1);
  await ui.el("notification-reload").emit("click");await editGitLab(ui,"gitlab-interval","66","input");
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api)[1].data.version,1);
});

test("Scion Workspace chooses its type and verified connection without Git suffixes or numeric project identity", async () => {
  const api=workspaceServer();
  api.platforms.push({id:"c".repeat(32),provider:"scion",name:"Scion demo",url:"https://scion.invalid",version:3,validation:{status:"valid",username:"alice"}});
  api.platforms.push({id:"d".repeat(32),provider:"scion",name:"Unverified",url:"https://scion.invalid",version:1,validation:{status:"unverified"}});
  const ui=await launch(api);await editWorkspace(ui);
  ui.el("workspace-kind").value="scion";await ui.el("workspace-kind").emit("change");
  assert.equal(ui.el("workspace-platform").checked,true);assert.equal(ui.el("workspace-platform").disabled,true);
  const choices=ui.el("workspace-connection").children.map(x=>x.value);
  assert.deepEqual(choices,["","c".repeat(32)]);
  assert.match(ui.el("workspace-connection").children[1].textContent,/alice/);
  ui.el("workspace-repo-url").value="https://scion.invalid/demo/teamx-demo";
  ui.el("workspace-connection").value="c".repeat(32);await ui.el("workspace-connection").emit("change");
  await ui.el("workspace-form").emit("submit");
  const sent=api.calls.find(c=>c.path==="/v1/workspace/apply").data;
  assert.deepEqual(sent.target.repository,{kind:"scion",url:"https://scion.invalid/demo/teamx-demo",branch:"main"});
  assert.deepEqual(sent.target.binding,{provider:"scion",url:"https://scion.invalid",project:"demo/teamx-demo",platform_id:"c".repeat(32)});
  assert.equal(sent.platform_version,3);
  await openWorkspaceSettings(ui);
  assert.equal(ui.el("workspace-kind").value,"scion");assert.equal(ui.el("workspace-kind").disabled,true);
  assert.match(ui.el("workspace-credential-status").textContent,/Scion.*demo\/teamx-demo/);
  const reload=await launch(api,ui.saved);await openWorkspaceSettings(reload);
  assert.equal(reload.el("workspace-kind").value,"scion");assert.equal(reload.el("workspace-connection").value,"c".repeat(32));
});

test("Scion Workspace rejects unverified and mismatched platforms before retaining an operation", async () => {
  for(const valid of [false,true]){
    const api=workspaceServer();api.platforms.push({id:"c".repeat(32),provider:"scion",name:"Scion",url:"https://other.invalid",version:1,validation:{status:valid ? "valid" : "unverified"}});
    const ui=await launch(api);await editWorkspace(ui);
    ui.el("workspace-kind").value="scion";await ui.el("workspace-kind").emit("change");
    ui.el("workspace-repo-url").value="https://scion.invalid/demo/teamx-demo";
    ui.el("workspace-connection").value="c".repeat(32);
    await ui.el("workspace-form").emit("submit");
    assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
    assert.match(ui.el("workspace-error").textContent,valid ? /实例不一致/ : /已验证/);
  }
});

test("isolated Workspace candidate offers Scion only and rejects a stale Git form", async () => {
  const api=workspaceServer();
  Object.assign(api.workspaces.get("A"),{managed_repositories:true,repository_kinds:["scion"]});
  api.platforms.push({id:"c".repeat(32),provider:"scion",name:"Scion",url:"https://scion.invalid",version:3,validation:{status:"valid",username:"alice"}});
  const ui=await launch(api,new Map(),{beforeStart:({el,document})=>{
    for(const kind of ["git","scion"]){const option=document.createElement("option");option.value=kind;el("workspace-kind").append(option);}
  }});await editWorkspace(ui);
  assert.equal(ui.el("workspace-select-settings").hidden,false);
  assert.equal(ui.el("workspace-kind").value,"scion");
  assert.equal(ui.el("workspace-kind").options.find(o=>o.value==="git").disabled,true);
  assert.equal(ui.el("workspace-platform").checked,true);
  ui.el("workspace-repo-url").value="https://scion.invalid/demo/teamx-demo";
  ui.el("workspace-connection").value="c".repeat(32);
  ui.el("workspace-kind").value="git";
  await ui.el("workspace-form").emit("submit");
  assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
  assert.match(ui.el("workspace-error").textContent,/仓库类型/);
  ui.el("workspace-kind").value="scion";await ui.el("workspace-kind").emit("change");
  ui.el("workspace-connection").value="c".repeat(32);
  await ui.el("workspace-form").emit("submit");
  assert.equal(api.calls.find(c=>c.path==="/v1/workspace/apply").data.target.repository.kind,"scion");
});

test("GitLab project picker searches remotely, pages the current query and saves a single project",async()=>{
  const {api}=todosServer({enabled:true});
  const project=(id,path)=>({id,name:"同名项目",path_with_namespace:path});
  api.projectPage=data=>data.search==="other" ? {projects:[project(data.page+10,`other/project-${data.page}`)],next_page:data.page===1 ? 2 : 0} : {projects:[project(1,"team/project")],next_page:2};
  const ui=await launch(api);await openGitLab(ui);
  assert.equal(api.calls.some(c=>c.path==="/v1/platform/gitlab/projects"),false);
  await expandDisclosure(ui.el("gitlab-project-picker"));
  assert.equal(ui.el("gitlab-project-options").children.length,1);
  ui.el("gitlab-project-search").value="other";await ui.el("gitlab-project-search").emit("input");
  assert.equal(ui.el("gitlab-project-options").children.length,0);
  await ui.clock.advance(299);
  assert.equal(api.calls.filter(c=>c.path==="/v1/platform/gitlab/projects").length,1);
  await ui.clock.advance(1);
  const first=api.calls.filter(c=>c.path==="/v1/platform/gitlab/projects").at(-1).data;
  assert.equal(first.search,"other");assert.equal(first.page,1);assert.equal(first.platform_id,"a".repeat(32));
  assert.equal(ui.el("gitlab-project-more").hidden,false);
  await ui.el("gitlab-project-more").emit("click");
  assert.equal(api.calls.filter(c=>c.path==="/v1/platform/gitlab/projects").at(-1).data.page,2);
  assert.equal(ui.el("gitlab-project-options").children.length,2);assert.equal(ui.el("gitlab-project-more").hidden,true);
  const input=ui.el("gitlab-project-options").children[1].children[0];input.checked=true;await input.emit("change");
  assert.equal(ui.el("gitlab-project-summary").textContent,"other/project-2");assert.equal(ui.el("gitlab-project-picker").open,false);
  assert.equal(gitlabWrites(api).length,0);
  await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api)[0].data.config.events.project,"other/project-2");
});

test("GitLab project picker discards late search, connection and room responses",async()=>{
  const {api}=todosServer({enabled:true});let finish;
  const project=path=>({id:7,name:"Project",path_with_namespace:path});
  api.projectPage=data=>data.search==="new" ? {projects:[project("new/project")],next_page:0} : new Promise(resolve=>{finish=resolve;});
  const ui=await launch(api);await openGitLab(ui);await expandDisclosure(ui.el("gitlab-project-picker"));
  const old=finish;
  ui.el("gitlab-project-search").value="new";await ui.el("gitlab-project-search").emit("input");await ui.clock.advance(300);
  old({projects:[project("old/project")],next_page:2});await settle();
  assert.equal(ui.el("gitlab-project-options").children[0].children[0].value,"new/project");
  api.projectPage=()=>new Promise(resolve=>{finish=resolve;});
  const pending=ui.el("gitlab-project-refresh").emit("click");await settle();const previous=finish;
  const retained=ui.el("gitlab-project-options").children[0].children[0];
  assert.equal(retained.value,"new/project");assert.equal(retained.disabled,true);
  api.projectPage=()=>({projects:[project("other/project")],next_page:0});
  await openNotification(ui,"gitlab","b".repeat(32));await expandDisclosure(ui.el("gitlab-project-picker"));await settle();
  previous({projects:[project("stale/project")],next_page:2});await pending;
  assert.equal(ui.el("gitlab-project-search").value,"");assert.equal(ui.el("gitlab-project-options").children[0].children[0].value,"other/project");
  api.projectPage=()=>new Promise(resolve=>{finish=resolve;});
  const late=ui.el("gitlab-project-refresh").emit("click");await settle();const roomResponse=finish;
  await ui.select("B");await openGitLab(ui);
  roomResponse({projects:[project("room-a/project")],next_page:0});await late;
  assert.equal(ui.el("gitlab-project-options").children.length,0);
});

test("GitLab project picker retains selection on failure and exposes refresh and empty results",async()=>{
  const {api}=todosServer({enabled:true});api.projectPage=()=>Promise.reject(Error("offline"));
  const ui=await launch(api);await openGitLab(ui);await expandDisclosure(ui.el("gitlab-project-picker"));
  assert.match(ui.el("gitlab-project-status").textContent,/读取失败/);assert.equal(ui.el("gitlab-project-summary").textContent,"group/project-A");
  assert.equal(ui.el("gitlab-project-refresh").disabled,false);
  api.projectPage=()=>({projects:[],next_page:0});await ui.el("gitlab-project-refresh").emit("click");
  assert.match(ui.el("gitlab-project-status").textContent,/没有匹配/);assert.equal(gitlabWrites(api).length,0);
  await editGitLab(ui,"gitlab-connection","");
  assert.equal(ui.el("gitlab-project-summary").textContent,"请先选择平台");
  assert.equal(ui.el("gitlab-project-summary").attributes["aria-disabled"],"true");
  assert.equal(ui.el("gitlab-project-hint").hidden,false);assert.match(ui.el("gitlab-project-hint").textContent,/在上方选择平台/);
  api.platforms[0].validation.status="unverified";
  await openGitLab(ui);
  await editGitLab(ui,"gitlab-connection","a".repeat(32));
  assert.equal(ui.el("gitlab-project-summary").textContent,"请先验证平台");
  assert.match(ui.el("gitlab-project-hint").textContent,/管理平台/);
  api.platforms[0].validation.status="valid";
  await openGitLab(ui);
  await editGitLab(ui,"gitlab-connection","a".repeat(32));await settle();
  assert.equal(ui.el("gitlab-project-hint").hidden,true);assert.equal(ui.el("gitlab-project-summary").textContent,"group/project-A");
});

function freshGitLabServer() {
 const result=todosServer();
 Object.assign(result.events.get("A"),{subscription_id:"",subscription_version:0,status:"disabled"});
 result.events.get("A").config.enabled=false;
 return result;
}
function gitlabLocalTime(date) {
 const parts=Object.fromEntries(new Intl.DateTimeFormat("en-CA",{timeZone:"Asia/Shanghai",year:"numeric",month:"2-digit",day:"2-digit",hour:"2-digit",minute:"2-digit",second:"2-digit",hourCycle:"h23"}).formatToParts(date).map(p=>[p.type,p.value]));
 return `${parts.year}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}:${parts.second}`;
}
test("GitLab custom reception start survives drafts and reload and is shared by both channels",async()=>{
 const {api,events,todos}=freshGitLabServer(),ui=await launch(api);await openGitLab(ui);
 assert.equal(ui.el("gitlab-backfill").disabled,false);assert.equal(ui.el("gitlab-backfill").value,"0");
 await toggleGitLab(ui,"gitlab-events-enabled",true);await toggleGitLab(ui,"gitlab-todos-enabled",true);
 await editGitLab(ui,"gitlab-backfill","custom");
 assert.equal(ui.el("gitlab-backfill-custom").hidden,false);assert.equal(ui.el("gitlab-save").disabled,true);
 assert.match(ui.el("gitlab-backfill-error").textContent,/请选择/);
 await ui.refresh();assert.equal(ui.el("gitlab-backfill").value,"custom");assert.equal(ui.el("gitlab-save").disabled,true);
 const start=new Date(Math.floor((Date.now()-7*86400000)/1000)*1000),local=gitlabLocalTime(start);
 await editGitLab(ui,"gitlab-backfill-start",local,"input");
 await ui.refresh();assert.equal(ui.el("gitlab-backfill-start").value,local);
 await ui.el("close-notification").emit("click");await openGitLab(ui);
 assert.equal(ui.el("gitlab-backfill-start").value,local);assert.equal(ui.el("gitlab-save").disabled,false);
 await ui.el("gitlab-save").emit("click");
 assert.equal(gitlabWrites(api)[0].data.config.backfill_start,start.toISOString());
 for(const source of [events,todos])assert.equal(source.get("A").config.backfill_start,start.toISOString());
 assert.equal(ui.el("gitlab-backfill").disabled,true);assert.equal(ui.el("gitlab-backfill").hidden,true);
 assert.equal(ui.el("gitlab-backfill-locked").hidden,false);assert.equal(ui.el("gitlab-save").disabled,true);
 const reloaded=await launch(api);await openGitLab(reloaded);
 assert.equal(reloaded.el("gitlab-backfill-start").value,local.replace("T"," "));assert.equal(reloaded.el("gitlab-backfill").disabled,true);
 await editGitLab(reloaded,"gitlab-interval","10","input");await reloaded.el("gitlab-save").emit("click");
 assert.equal(gitlabWrites(api)[1].data.config.backfill_start,start.toISOString());
});
for(const seconds of [0,3600,86400])test(`GitLab reception preset ${seconds} freezes and is retained on later channel enable`,async()=>{
 const {api,todos}=freshGitLabServer(),ui=await launch(api);await openGitLab(ui);
 await toggleGitLab(ui,"gitlab-events-enabled",true);
 await editGitLab(ui,"gitlab-backfill",String(seconds));await ui.el("gitlab-save").emit("click");
 const submitted=gitlabWrites(api)[0].data.config;
 assert.equal(submitted.backfill_seconds,seconds);assert.equal(submitted.backfill_start,undefined);
 const saved=api.gitlabRecords.get("A").config,start=saved.backfill_start;
 assert.ok(Math.abs(Date.now()-Date.parse(start)-seconds*1000)<2000);
 assert.equal(ui.el("gitlab-backfill").disabled,true);
 await toggleGitLab(ui,"gitlab-todos-enabled",true);await ui.el("gitlab-save").emit("click");
 assert.equal(gitlabWrites(api)[1].data.config.backfill_start,start);assert.equal(todos.get("A").config.backfill_start,start);
});
test("GitLab invalid custom times block saves and returning to the default clears the timestamp",async()=>{
 const {api}=freshGitLabServer(),ui=await launch(api);await openGitLab(ui);
 await toggleGitLab(ui,"gitlab-todos-enabled",true);
 await editGitLab(ui,"gitlab-backfill","custom");
 await editGitLab(ui,"gitlab-backfill-start",gitlabLocalTime(new Date(Date.now()+86400000)),"input");
 assert.equal(ui.el("gitlab-save").disabled,true);assert.match(ui.el("gitlab-backfill-error").textContent,/不能晚于/);
 await ui.el("gitlab-save").emit("click");assert.equal(gitlabWrites(api).length,0);
 await editGitLab(ui,"gitlab-backfill","0");
 assert.equal(ui.el("gitlab-backfill-custom").hidden,true);assert.equal(ui.el("gitlab-backfill-error").hidden,true);
 await ui.el("gitlab-save").emit("click");
 assert.equal(gitlabWrites(api)[0].data.config.backfill_start,undefined);
});

test("DSH threshold shows Session counts and keeps pause available during automatic rotation", async () => {
  const api = server([makeRoom("A")]);
  const member = {agent_id:"reviewer",membership_id:"generation-reviewer",status:"rotating",runner:{profile:"runtime"},unread_count:1,read_through:6,
    execution:{paused:false,active:false,session_turns:{used:2,limit:2,total:6,baseline_known:true},agent:{turn_number:5},rotation:{reason:"session_max_turns",phase:"old_closed",status:"closing"}}};
  api.hook = path => {
    if(path==="/v1/member/list")return {members:[structuredClone(member)]};
    if(path==="/v1/member/activity")return {member:structuredClone(member)};
    if(path==="/v1/member/pause"){member.execution.paused=true;return structuredClone(member.execution)};
  };
  const ui=await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click"); await ui.el("agent-tab-activity").emit("click");await settle();
  assert.equal(ui.el("activity-budget").textContent,"2 / 2");
  assert.equal(ui.el("activity-turn").textContent,"6");
  assert.match(ui.el("activity-rotation").textContent,/达到会话回合阈值 · 正在准备新会话/);
  assert.equal(ui.el("agent-enable-hint").hidden,true);
  const pause=ui.el("agent-actions").children[0];
  assert.equal(pause.textContent,"暂停");assert.equal(pause.disabled,false);
  await pause.emit("click");await settle();
  assert.equal(api.calls.filter(c=>c.path==="/v1/member/pause").length,1);
  assert.equal(api.calls.some(c=>c.path==="/v1/member/run"||c.path==="/v1/member/session/rotate"),false);
});

test("GitLab platform selection reads saved preferences without copying another platform's draft", async () => {
  const {api} = todosServer({enabled:true}), hook = api.hook;
  let first;
  const second = structuredClone(fixtureGitLabView([todoView({config:{enabled:false,platform_id:"b".repeat(32),interval_seconds:60,filter:{reasons:["assigned"],types:["work_item"]}}})]));
  second.platform_id = "b".repeat(32); second.version = 9; second.config.enabled = false;
  api.hook = (path, body) => {
    if (path.startsWith("/v1/platform/notifications?")) {
      const data = hook(path, body);
      first = structuredClone(data.gitlab); first.platform_id = "a".repeat(32); first.config.enabled = true;
      return {...data, gitlab:first, gitlab_platforms:[first,second]};
    }
    if (path.startsWith("/v1/platform/gitlab/notifications?")) return structuredClone(new URL(path,"http://fixture").searchParams.get("platform_id") === second.platform_id ? second : first);
    return hook(path, body);
  };
  const ui = await launch(api); await openGitLab(ui);
  await editGitLab(ui,"gitlab-interval","73","input");
  await editGitLab(ui,"gitlab-connection",second.platform_id);
  assert.equal(String(ui.el("gitlab-interval").value),"60");
  assert.equal(ui.el("gitlab-todos-enabled").checked,false);
  assert.equal(ui.el("gitlab-todos-reason-assigned").checked,true);
  assert.equal(ui.el("gitlab-todos-reason-mentioned").checked,false);
  assert.equal(ui.el("gitlab-save").disabled,true);
  assert.equal(gitlabWrites(api).length,0);
});


function ruleRefreshFixture() {
  const api=server([makeRoom("A"),makeRoom("B")]);
  const member={agent_id:"assistant",membership_id:"rule-member",status:"idle",runner:{profile:"runtime"}};
  const rule={id:"reply",version:1,status:"active",text:"先核实再回复",source:{user:"tester",text:"先核实再回复"},changed_by:{kind:"human",id:"tester"},updated_at:"2026-11-10T00:00:00Z"};
  api.rules={revision:1,current:[rule],history:[rule],effective:[rule]};
  api.readRules=()=>structuredClone(api.rules);
  api.hook=(path)=>{
    if(path==="/v1/member/list")return {members:[member]};
    if(path==="/v1/policy/read")return api.readRules();
    if(path==="/v1/policy/update")return {};
    if(path==="/v1/member/inbox/status")return {latest_seq:0,expired_through:0,retained_entries:0,limits:{bytes:1000},bytes:0};
    if(path==="/v1/member/inbox")return {snapshot_seq:0,entries:[],has_more:false,status:{latest_seq:0,expired_through:0,retained_entries:0,limits:{bytes:1000},bytes:0}};
    if(path==="/v1/matters/list")return {items:[],total:0,complete:true};
  };
  return api;
}
async function openRuleView(api) {
  const ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
  await ui.el("agent-tab-policy").emit("click");await settle();return ui;
}
const ruleReads=api=>api.calls.filter(c=>c.path==="/v1/policy/read").length;

test("rules update automatically without rebuilding unchanged cards or moving reading position",async()=>{
  const api=ruleRefreshFixture(),ui=await openRuleView(api);
  assert.equal(ui.el("policy-reload"),undefined);assert.equal(ui.el("policy-retry").hidden,true);
  const original=ui.el("policy-entries").children[0];original.children[3].open=true;ui.el("policy-member-view").scrollTop=123;
  await ui.refresh();await settle();assert.equal(ui.el("policy-entries").children[0],original);
  api.rules.current[0].text="先查最新文档再回复";api.rules.revision=2;
  await ui.refresh();await settle();
  const updated=ui.el("policy-entries").children[0];assert.match(elementText(updated),/先查最新文档再回复/);
  assert.equal(updated.children[3].open,true);assert.equal(ui.el("policy-member-view").scrollTop,123);
  assert.equal(api.calls.some(c=>/policy\/update|inbox\/(read|confirm)|member\/run/.test(c.path)),false);
});

test("rule polling protects draft fields and rejects a response started before editing",async()=>{
  const api=ruleRefreshFixture(),ui=await openRuleView(api);let finish;
  api.readRules=()=>new Promise(resolve=>finish=resolve);
  await ui.refresh();await settle();
  await ui.el("policy-new").emit("click");ui.el("policy-text").value="未保存的草稿";ui.el("policy-expires").value="2099-01-01T12:30";
  const reads=ruleReads(api);await ui.refresh();await settle();assert.equal(ruleReads(api),reads);
  finish({revision:9,current:[],history:[],effective:[]});await settle();
  assert.equal(ui.el("policy-form").hidden,false);assert.equal(ui.el("policy-text").value,"未保存的草稿");assert.equal(ui.el("policy-expires").value,"2099-01-01T12:30");
  assert.equal(ui.el("policy-entries").children.length,1);
  api.readRules=()=>({revision:2,current:[],history:[],effective:[]});
  await ui.el("policy-cancel").emit("click");await settle();assert.equal(ui.el("policy-entries").children.length,0);
});

test("rule read errors retain the list and show Retry only until a successful read",async()=>{
  const api=ruleRefreshFixture(),ui=await openRuleView(api),card=ui.el("policy-entries").children[0];
  api.readRules=()=>{throw Error("offline");};await ui.refresh();await settle();
  assert.equal(ui.el("policy-entries").children[0],card);assert.equal(ui.el("policy-retry").hidden,false);assert.match(ui.el("policy-status").textContent,/读取失败/);
  api.readRules=()=>structuredClone(api.rules);await ui.el("policy-retry").emit("click");await settle();
  assert.equal(ui.el("policy-retry").hidden,true);assert.equal(ui.el("policy-new").disabled,false);
  await ui.el("agent-tab-inbox").emit("click");const reads=ruleReads(api);await ui.refresh();await settle();assert.equal(ruleReads(api),reads);
});

test("an initial rule read failure recovers automatically and enables editing",async()=>{
  const api=ruleRefreshFixture();api.readRules=()=>{throw Error("offline");};const ui=await openRuleView(api);
  assert.equal(ui.el("policy-retry").hidden,false);assert.equal(ui.el("policy-new").disabled,true);
  api.readRules=()=>structuredClone(api.rules);await ui.refresh();await settle();
  assert.equal(ui.el("policy-retry").hidden,true);assert.equal(ui.el("policy-new").disabled,false);assert.equal(ui.el("policy-entries").children.length,1);
});

test("a late automatic rule response cannot replace a new tab context",async()=>{
  const api=ruleRefreshFixture(),ui=await openRuleView(api);let finish;
  api.readRules=()=>new Promise(resolve=>finish=resolve);await ui.refresh();await settle();
  api.readRules=()=>structuredClone(api.rules);await ui.el("agent-tab-inbox").emit("click");await ui.el("agent-tab-policy").emit("click");await settle();
  const card=ui.el("policy-entries").children[0];finish({revision:99,current:[],history:[],effective:[]});await settle();assert.equal(ui.el("policy-entries").children[0],card);
});

test("direct settings open the profile in one step, close to chat and isolate Room drafts", async () => {
 const room=makeRoom("Team"),dm={...makeRoom("个人助理","dm"),is_direct:true,members:[{id:"assistant",name:"个人助理"}]};
 const api=server([room,dm]);api.catalog.default_assistant={status:"completed",room_id:dm.room_id,room_instance:dm.room_instance};
 const member={agent_id:"assistant",membership_id:"dm-member",agent_name:"个人助理",status:"paused",runner:{profile:"runtime"},execution:{paused:true}};
 api.hook=(path,data)=>path==="/v1/member/list" ? {members:[{...member,membership_id:data.room_id==="dm" ? "dm-member" : "team-member"}]} : path.startsWith("/v1/tools/bindings?") ? {catalog:[],bindings:[]} : undefined;
 const ui=await launch(api);await settle();
 assert.equal(ui.el("room-name").textContent,"个人助理");
 assert.equal(ui.el("message-input").placeholder,"发送给 个人助理");
 assert.equal(directRows(ui).length,1);assert.equal(directRows(ui)[0].children.length,1);
 assert.equal(ui.el("activity-dialog").open,false);
 await ui.el("conversation-details").emit("click");await settle();
 assert.equal(ui.el("activity-dialog").open,true);assert.equal(ui.el("member-list-view").hidden,true);
 assert.equal(ui.el("room-members-heading").hidden,true);assert.equal(ui.el("members").classList.contains("members-compact"),false);
 assert.equal(ui.el("members").children[0].querySelector(".member-profile").hidden,true);
 assert.equal(ui.el("conversation-settings").parentElement,ui.el("agent-controls"));
 assert.equal(ui.el("activity-title").textContent,"设置");
 assert.equal(ui.el("agent-name-summary").textContent,"个人助理");
 assert.equal(ui.el("agent-tab-profile").getAttribute("aria-selected"),"true");
 await ui.el("agent-tab-platforms").emit("click");ui.el("platforms-member-view").scrollTop=123;
 await ui.refresh();await settle();assert.equal(ui.el("platforms-member-view").scrollTop,123);
 assert.equal(ui.el("agent-tab-platforms").getAttribute("aria-selected"),"true");
 await ui.el("close-activity").emit("click");await settle();
 assert.equal(ui.el("activity-dialog").open,false);assert.equal(ui.el("conversation-open-details").getAttribute("aria-expanded"),"false");
 await ui.el("conversation-open-details").emit("click");
 assert.equal(ui.el("activity-dialog").open,true);
 await ui.draft("DM draft");await ui.select("Team");await ui.draft("Room draft");
 assert.equal(ui.el("activity-dialog").open,false);assert.equal(ui.el("room-title-count").hidden,false);
 await ui.select("个人助理");assert.equal(ui.el("message-input").value,"DM draft");assert.equal(ui.el("activity-dialog").open,true);
 ui.window.innerWidth=390;await ui.window.emit("resize");assert.equal(ui.el("member-rail").inert,true);
 await ui.el("conversation-open-details").emit("click");assert.equal(ui.el("activity-dialog").open,true);
 ui.window.innerWidth=1440;await ui.window.emit("resize");
 ui.window.innerWidth=390;await ui.window.emit("resize");
 assert.equal(ui.el("activity-dialog").open,true);assert.equal(ui.el("member-rail").inert,false);
 await ui.el("close-activity").emit("click");await settle();await ui.refresh();assert.equal(ui.el("member-rail").inert,true);
 const saved=new Map([["teamx.selected-room",JSON.stringify(room)]]),reloaded=await launch(api,saved);
 assert.equal(reloaded.el("room-name").textContent,"Team");assert.equal(reloaded.el("activity-dialog").open,false);
});

test("default delete protection follows identity after rename and clears old unaccepted deletion requests", async()=>{
  const fixed={...makeRoom("已改名的助理","fixed"),is_direct:true},manual={...makeRoom("个人助理","manual"),is_direct:true};
  const api=server([fixed,manual]);api.catalog.default_assistant={status:"completed",room_id:fixed.room_id,room_instance:fixed.room_instance};
  const saved=new Map([["teamx.room-management",JSON.stringify({kind:"delete",operator:"tester",payload:{room_id:fixed.room_id,room_instance:fixed.room_instance}})]]);
  const ui=await launch(api,saved);await settle();
  assert.equal(directRows(ui)[0].children.length,1);assert.equal(directRows(ui)[1].children.length,2);
  assert.equal(saved.has("teamx.room-management"),false);assert.equal(api.calls.some(call=>call.path==="/v1/rooms/delete"),false);
  assert.match(ui.el("management-notice").textContent,/不可删除/);
  await ui.delete("个人助理");await settle();assert.equal(api.catalog.rooms.length,1);assert.equal(api.catalog.rooms[0].room_id,fixed.room_id);
});

test("default initialization retry and explicit restoration preserve the current selection", async()=>{
  const api=server([makeRoom("Existing")]);api.catalog.default_assistant={status:"pending",error_code:"configuration_required",error:"模型未配置",next_step:"teamx start init"};
  api.hook=(path,data)=>{
    if(path==="/v1/rooms/default-assistant/retry"){
      assert.deepEqual(data,{service_epoch:"manager",caller:{kind:"human",id:"tester"}});
      api.catalog.default_assistant={status:"deleted",room_id:"old-assistant",room_instance:"old-instance"};return {};
    }
    if(path==="/v1/rooms/default-assistant/restore"){
      assert.deepEqual(data,{service_epoch:"manager",caller:{kind:"human",id:"tester"},room_id:"old-assistant",room_instance:"old-instance"});
      const room={...makeRoom("恢复的助理","restored"),is_direct:true};room.service=identity(room);room.runtime_status="ready";
      api.catalog.rooms.push(room);api.history.set(room.room_id,[]);
      api.catalog.default_assistant={status:"completed",room_id:room.room_id,room_instance:room.room_instance};return {};
    }
  };
  const ui=await launch(api);
  assert.match(ui.el("default-assistant-notice").textContent,/teamx start init.*重启/);
  assert.equal(ui.el("room-name").textContent,"Existing");
  await ui.el("retry-default-assistant").emit("click");await settle();
  assert.equal(ui.el("retry-default-assistant").hidden,false);assert.match(ui.el("retry-default-assistant").textContent,/恢复默认助理/);
  assert.match(ui.el("default-assistant-notice").textContent,/原消息、规则和订阅不会恢复/);
  assert.equal(directRows(ui).length,0);
  await ui.refresh();assert.equal(api.calls.some(call=>call.path.endsWith("/restore")),false);
  await ui.el("retry-default-assistant").emit("click");await settle();
  assert.equal(ui.el("retry-default-assistant").hidden,true);assert.equal(ui.el("default-assistant-notice").hidden,true);
  assert.equal(directRows(ui).length,1);assert.equal(ui.el("room-name").textContent,"Existing");
  assert.equal(api.calls.some(call=>call.path==="/v1/rooms/create"),false);
});

test("deleted default restoration stays explicit, reports uncertainty and selects only without valid history", async()=>{
  const api=server();api.catalog.default_assistant={status:"deleted",room_id:"old-assistant",room_instance:"old-instance"};
  let fail=true;
  api.hook=(path)=>{
    if(path==="/v1/rooms/default-assistant/restore"){
      if(fail)throw Error("offline");
      const room={...makeRoom("新个人助理","restored"),is_direct:true};room.service=identity(room);room.runtime_status="ready";
      api.catalog.rooms.push(room);api.history.set(room.room_id,[]);
      api.catalog.default_assistant={status:"completed",room_id:room.room_id,room_instance:room.room_instance};return {};
    }
  };
  const ui=await launch(api);assert.equal(api.calls.some(call=>call.path.endsWith("/restore")),false);
  await ui.el("retry-default-assistant").emit("click");await settle();assert.match(ui.el("default-assistant-notice").textContent,/恢复未确认/);
  await ui.refresh();assert.equal(api.calls.filter(call=>call.path.endsWith("/restore")).length,1);
  fail=false;await ui.el("retry-default-assistant").emit("click");await settle();assert.equal(ui.el("room-name").textContent,"新个人助理");
  assert.equal(directRows(ui)[0].children.length,1);
});

test("new direct creation uses a role without a team or seeded human task",async()=>{
  const api=server();api.catalog.teams=[];api.catalog.agent_roles=[{id:"assistant",name:"个人助理"}];
  const ui=await launch(api,new Map(),{beforeStart:({window})=>{window.innerWidth=390;}});
  await ui.el("conversation-filter-room").emit("click");
  assert.equal(ui.el("room-search-panel").hidden,false);
  ui.el("room-search").value="开发";await ui.el("room-search").emit("input");
  await ui.el("new-room").emit("click");await ui.el("new-direct").emit("click");
  assert.equal(ui.el("create-team-fields").hidden,true);assert.equal(ui.el("team").required,false);
  assert.equal(ui.el("create-name-label").textContent,"助理名称");
  const name=ui.el("new-room-name"),create=ui.el("create-room");
  assert.ok(name.required && ui.el("create-name-optional").hidden);
  assert.ok(ui.el("create-name-heading").classList.contains("sr-only"));
  assert.equal(name.placeholder,"给助理起个名字");
  assert.ok(create.disabled);
  assert.equal(ui.el("avatar-picker").hidden,true);
  assert.equal(ui.el("edit-avatar").hidden,false);
  await ui.el("edit-avatar").emit("click");
  assert.equal(ui.el("avatar-picker").hidden,false);
  const choose = (group, value) => ui.el(group).querySelectorAll("input").find(input=>input.value===value).emit("change");
  await choose("avatar-icons", "cloud");
  await choose("avatar-colors", "rose");
  await ui.refresh();
  await ui.el("collapse-avatar-picker").emit("click");
  assert.equal(ui.el("avatar-picker").hidden,true);
  assert.equal(ui.el("avatar-preview").dataset.avatarTone,"rose");
  assert.equal(ui.el("create-room-description").hidden,true);
  assert.equal(ui.el("create-room").textContent,"创建并进入");
  assert.equal(ui.el("create-execution").hidden,true);
  name.value="　 ";await name.emit("input");
  assert.ok(create.disabled);
  await ui.el("create-form").emit("submit");
  assert.equal(api.calls.some(call=>call.path==="/v1/rooms/create"),false);
  name.value="  独立助理  ";await name.emit("input");
  assert.equal(create.disabled,false);
  await ui.el("create-form").emit("submit");await settle();
  const request=api.calls.find(call=>call.path==="/v1/rooms/create").data;
  assert.equal(request.name,"独立助理");
  assert.deepEqual(request.avatar,{icon:"cloud",color:"rose"});
  assert.equal(request.is_direct,true);assert.equal(request.agent_role_id,"assistant");assert.equal(request.team_id,undefined);
  assert.equal(ui.el("message-input").value,"");assert.equal(api.calls.some(call=>call.path==="/v1/send"),false);
  assert.equal(ui.el("conversation-filter-label").textContent,"全部");
  assert.equal(ui.el("room-search").value,"");
  assert.equal(directRows(ui).length,1);
});

test("room assistant search and refresh preserve unchanged selections and submit remaining sources in list order",async()=>{
  const rooms=Array.from({length:7},(_,i)=>({...makeRoom("Helper-"+i),is_direct:true}));
  rooms[0].avatar={icon:"hexagon",color:"slate"};
  const choices=rooms.map(({name,room_id,room_instance})=>({name,source:{room_id,room_instance},destination:"内置助理"}));
  const api=server(rooms);
  let count=6;
  api.hook=path=>path==="/v1/rooms/assistants" ? choices.slice(0,count) : undefined;
  const ui=await launch(api);
  await ui.el("new-room").emit("click");await ui.el("new-team-room").emit("click");await settle();
  const panel=ui.el("assistant-search-panel"),search=ui.el("assistant-search"),selected=ui.el("selected-assistants");
  assert.equal(ui.el("new-room-name").required,false);
  assert.equal(ui.el("create-name-heading").classList.contains("sr-only"),false);
  assert.equal(ui.el("create-name-optional").hidden,false);
  assert.ok(panel.hidden && selected.hidden);
  assert.equal(ui.el("avatar-picker").hidden,true);
  assert.equal(ui.el("assistant-list").children[0].children[1].dataset.avatarTone,"slate");
  count=7;await ui.el("assistant-refresh").emit("click");
  assert.equal(panel.hidden,false);
  const rows=ui.el("assistant-list").children;
  const filter=async text=>{search.value=text;await search.emit("input");};
  for (const i of [6,0,3]) {
    await filter(" helper-"+i+" ");
    assert.deepEqual(rows.filter(row=>!row.hidden).map(row=>row.children[0]),[rows[i].children[0]]);
    const input=rows[i].children[0];input.checked=true;await input.emit("change");
  }
  assert.equal(selected.children.length,3);
  await filter("unknown");
  assert.ok(!ui.el("assistant-no-results").hidden && !selected.hidden);
  await selected.children.find(button=>button.getAttribute("aria-label")==="取消选择Helper-3").emit("click");
  assert.equal(rows[3].children[0].checked,false);
  assert.equal(selected.children.length,2);
  await filter("helper-6");
  assert.ok(ui.el("assistant-no-results").hidden);
  const visibleRow=rows[6];
  let failRefresh;
  api.hook=path=>path==="/v1/rooms/assistants" ? new Promise((_,reject)=>{failRefresh=reject;}) : undefined;
  const refresh=ui.el("assistant-refresh").emit("click");
  await settle();
  assert.ok(!ui.el("assistant-picker").hidden && ui.el("create-room").disabled);
  assert.equal(ui.el("assistant-list").children[6],visibleRow);
  assert.equal(selected.children.length,2);
  failRefresh(Error("列表暂不可用"));await refresh;
  assert.match(ui.el("assistant-count").textContent,/列表暂不可用/);
  assert.ok(ui.el("create-room").disabled);
  api.hook=path=>path==="/v1/rooms/assistants" ? choices : undefined;
  await ui.el("assistant-refresh").emit("click");
  assert.equal(search.value,"helper-6");
  assert.equal(ui.el("assistant-list").children[6],visibleRow);
  assert.equal(selected.children.length,2);
  ui.el("new-room-name").value="计划";
  await ui.el("choose-team").emit("click");
  ui.el("team").value="sample";await ui.el("team").emit("change");
  choices[2].name="Other";
  await ui.el("choose-assistants").emit("click");await settle();
  assert.equal(selected.children.length,2);
  assert.equal(search.value,"helper-6");
  assert.equal(ui.el("new-room-name").value,"计划");
  assert.ok(ui.el("team").disabled && !ui.el("team").required);
  await ui.el("create-form").emit("submit");await settle();
  const created=api.calls.find(c=>c.path==="/v1/rooms/create").data;
  assert.deepEqual(created.assistants,[choices[0].source,choices[6].source]);
  assert.equal(created.team_id,undefined);
});

test("room creation confirms the selected destination and refresh never silently retargets a stale source",async()=>{
  const dm={...makeRoom("Bob"),is_direct:true},api=server([dm]);
  const source={room_id:dm.room_id,room_instance:dm.room_instance,agent_id:"assistant",membership_id:"first",revision:"original"};
  const choice={name:"Bob",remote:true,destination:"Mac · Codex · OpenAI",source};
  const local=(name,model_label,destination)=>({name,model_label,destination,source:{...source,room_id:name,room_instance:name}});
  const choices=[choice,{name:"Carol",remote:true,destination:"办公电脑",issue:"离线"},
    local("甲","日常","内置 DSH · A · one.test"),local("乙","日常","内置 DSH · B · two.test"),
    local("丙","深度推理","内置 DSH · C · three.test")];
  api.hook=path=>{
    if(path==="/v1/rooms/assistants")return choices;
    if(path==="/v1/rooms/create")throw Object.assign(Error("接收方已变化，未创建房间。"),{code:"conflict",field:"assistants"});
  };
  const ui=await launch(api);
  await ui.el("new-room").emit("click");await ui.el("new-team-room").emit("click");await settle();
  const list=ui.el("assistant-list"),create=ui.el("create-room");
  assert.equal(ui.el("create-room-description").hidden,false);
  assert.match(ui.el("assistant-count").textContent,/一位或多位/);
  assert.deepEqual(list.querySelectorAll("small").map(el=>el.textContent),["办公电脑 · 离线"]);
  for (const index of [2,3]) {
    const input=list.children[index].children[0];
    input.checked=true;await input.emit("change");
  }
  assert.match(ui.el("assistant-delivery").textContent,/one.test.*two.test/);
  for (const index of [2,3]) {
    const input=list.children[index].children[0];
    input.checked=false;await input.emit("change");
  }
  assert.ok(list.children[1].children[0].disabled && create.disabled);
  const bob=list.children[0].children[0];
  bob.checked=true;await bob.emit("change");
  assert.match(ui.el("assistant-delivery").textContent,/仅支持文本.*可见历史.*Mac.*OpenAI/);
  assert.equal(create.textContent,"确认并创建");
  await ui.el("create-form").emit("submit");await settle();
  const data=api.calls.find(c=>c.path==="/v1/rooms/create").data;
  assert.deepEqual(data.assistants,[source]);
  assert.equal(data.team_id,undefined);assert.equal(data.member_device,undefined);
  assert.match(ui.el("create-error").textContent,/未创建房间.*刷新助理列表/);
  choice.source={...source,revision:"changed"};
  await ui.el("assistant-refresh").emit("click");
  assert.match(ui.el("create-error").textContent,/Bob.*取消勾选/);
  assert.ok(create.disabled && !list.children[0].children[0].checked);
  assert.ok(ui.el("selected-assistants").hidden);
  assert.ok(ui.el("assistant-delivery").hidden);
  assert.equal(api.calls.filter(c=>c.path==="/v1/rooms/create").length,1);
});

test("external only first use offers pairing before the first device is online",async()=>{
  const api=server();
  api.catalog.agent_roles=[{id:"assistant",name:"个人助理"}];
  api.hook=path=>{
    if(path==="/v1/ui")return {managed:true,worker_management:true,remote_direct:true,external_only:true};
    if(path==="/v1/collaboration/workers")return {devices:[]};
  };
  const ui=await launch(api);
  await ui.el("new-room").emit("click");await ui.el("new-team-room").emit("click");await settle();
  assert.ok(ui.el("choose-team").hidden && ui.el("create-room").disabled);
  assert.match(ui.el("assistant-count").textContent,/配对设备/);
  await ui.el("create-first-assistant").emit("click");await settle();
  assert.equal(ui.el("direct-backend").value,"codex");
  assert.equal(ui.el("create-execution").hidden,false);
  assert.equal(ui.el("create-execution").open,true);
  assert.ok(ui.el("direct-options").hidden && ui.el("direct-source").hidden);
  ui.el("new-room-name").value="设备助理";await ui.el("new-room-name").emit("input");
  assert.ok(ui.el("direct-backend").disabled && ui.el("create-room").disabled);
  assert.equal(ui.el("direct-remote").hidden,false);
  assert.equal(ui.el("direct-manage").disabled,false);
  assert.ok(api.calls.some(c=>c.path==="/v1/collaboration/workers"));
});

test("external-only rooms retain just the valid same-name choice on return from a refresh",async()=>{
  const rooms=["left","right"].map(id=>({...makeRoom("Bob",id),is_direct:true}));
  const api=server(rooms);
  const choices=rooms.map(({name,room_id,room_instance})=>({name,source:{room_id,room_instance,revision:"old"},remote:true,destination:"Mac · Codex"}));
  api.hook=path=>{
    if(path==="/v1/ui")return {managed:true,remote_direct:true,external_only:true};
    if(path==="/v1/rooms/assistants")return structuredClone(choices);
  };
  const ui=await launch(api);
  await ui.el("new-room").emit("click");await ui.el("new-team-room").emit("click");await settle();
  assert.ok(ui.el("choose-team").hidden);
  const list=ui.el("assistant-list");
  const labels=list.querySelectorAll("strong").map(el=>el.textContent);
  assert.notEqual(labels[0],labels[1]);
  assert.doesNotMatch(labels.join(" "),/left|right/);
  for(const input of list.querySelectorAll("input")) {
    input.checked=true;await input.emit("change");
  }
  choices[0].source.revision="new";
  choices.reverse();
  await ui.el("assistant-refresh").emit("click");
  assert.deepEqual(list.querySelectorAll("input").map(el=>el.checked),[true,false]);
  assert.match(ui.el("create-error").textContent,/已取消勾选/);
  await ui.el("create-form").emit("submit");await settle();
  const created=api.calls.find(c=>c.path==="/v1/rooms/create").data;
  assert.deepEqual(created.assistants,[choices[0].source]);
  assert.equal(created.team_id,undefined);
});

test("remote direct creation keeps only usable selections and refreshes model and capacity separately",async()=>{
  const api=server();
  api.catalog.agent_roles=[{id:"assistant",name:"个人助理"}];
  const device={ID:"a".repeat(64),Host:"mac",Scope:{PerCollaboration:true},TextDM:true,Authorized:true,Online:true,Ready:true,Used:1,Limit:1};
  const legacy={...device,ID:"b".repeat(64),TextDM:false};
  let list={devices:[legacy,{...legacy,ID:"c".repeat(64),Authorized:false,Online:false}]};
  api.hook=path=>{
    if(path==="/v1/ui")return {managed:true,worker_management:true,remote_direct:true};
    if(path==="/v1/collaboration/workers")return list;
  };
  const ui=await launch(api);
  await ui.el("new-room").emit("click");await ui.el("new-direct").emit("click");
  const backend=ui.el("direct-backend"),select=ui.el("direct-device"),create=ui.el("create-room");
  assert.equal(backend.value,"dsh");
  assert.equal(ui.el("create-execution").hidden,false);
  assert.equal(ui.el("create-execution").open,false);
  ui.el("create-execution").open=true;
  assert.equal(create.textContent,"创建并进入");
  backend.value="codex";await backend.emit("change");await settle();
  assert.equal(create.textContent,"确认并创建");
  const refresh=ui.el("direct-refresh"),hint=ui.el("direct-device-hint");
  const before=hint.textContent;
  assert.match(before,/升级 TeamX Worker.*无需重新配对/);
  assert.deepEqual(select.children.slice(1).map(o=>o.disabled),[true,true]);
  let finish;
  list=new Promise(resolve=>{finish=resolve;});
  const pending=refresh.emit("click");
  assert.equal(refresh.getAttribute("aria-busy"),"true");
  assert.ok(refresh.disabled && select.disabled && create.disabled);
  assert.equal(hint.textContent,before);
  assert.equal(select.children.length,3);
  device.ReadDM=true;device.SendDM=true;
  device.Model="gpt-6.1-sol";
  list={devices:[legacy,{...device,ID:"c".repeat(64),Name:"办公电脑",Online:false},device,
    {...device,ID:"d".repeat(64),Name:"办公电脑",Revoked:true,Authorized:false}]};
  finish(list);await pending;
  assert.equal(ui.el("create-execution").open,true);
  assert.equal(refresh.getAttribute("aria-busy"),"false");
  assert.equal(hint.hidden,true);
  assert.deepEqual(select.children.slice(1).map(o=>o.disabled),[false,true,true]);
  assert.deepEqual(select.children.slice(1).map(o=>o.textContent),["mac · aaaaaaaa","mac · bbbbbbbb · 需升级 Worker","办公电脑 · 离线"]);
  assert.ok(create.disabled);
  select.value=device.ID;await select.emit("change");
  assert.equal(hint.textContent,"gpt-6.1-sol · 在线 · 等待名额");
  assert.equal(ui.el("direct-reads-option").hidden,false);
  assert.equal(ui.el("direct-reads").checked,false);
  assert.equal(ui.el("direct-sends-option").hidden,true);
  ui.el("direct-reads").checked=true;await ui.el("direct-reads").emit("change");
  assert.equal(ui.el("direct-sends-option").hidden,false);
  assert.equal(ui.el("direct-sends").checked,false);
  ui.el("direct-sends").checked=true;
  assert.ok(create.disabled);
  ui.el("new-room-name").value="设备助理";await ui.el("new-room-name").emit("input");
  assert.equal(create.disabled,false);
  device.Used=0;
  const reload=refresh.emit("click");
  assert.ok(create.disabled);
  await ui.el("create-form").emit("submit");
  assert.equal(api.calls.some(call=>call.path==="/v1/rooms/create"),false);
  await reload;
  assert.equal(select.value,device.ID);
  assert.equal(hint.textContent,"gpt-6.1-sol · 在线 · 预检通过");
  assert.equal(create.disabled,false);
  ui.el("create-execution").open=false;
  assert.equal(ui.el("direct-summary").textContent,"私有设备 · mac · aaaaaaaa");
  device.Online=false;await refresh.emit("click");
  assert.equal(ui.el("direct-summary").textContent,"私有设备 · 暂无可用设备");
  ui.el("create-execution").open=true;
  assert.equal(ui.el("direct-reads-option").hidden,true);
  assert.equal(ui.el("direct-sends").checked,false);
  assert.equal(ui.el("direct-reads").checked,false);
  assert.equal(select.value,"");
  assert.ok(create.disabled);
  device.Online=true;
  list={devices:[device,{...device,ID:"e".repeat(64),Revoked:true}]};
  await refresh.emit("click");
  select.value=device.ID;await select.emit("change");
  device.Choice={model:device.Model,effort:"high"};
  device.Effort="high";
  await refresh.emit("click");
  assert.equal(select.children[1].textContent,"mac");
  assert.ok(create.disabled && select.value==="");
  select.value=device.ID;await select.emit("change");
  assert.match(hint.textContent,/推理强度配置 high/);
  const choice={...device.Choice,runtime:"work"};
  const writer={backend:"claude",runtime:"writer",model:"text",effort:""};
  device.Runtimes=[{Runtime:"personal",Failure:"login"},{Runtime:"work",Ready:true,Model:device.Model,Effort:"high",Choice:choice,SendDM:true},
    {Runtime:writer.runtime,Backend:writer.backend,Ready:true,Model:writer.model,Choice:writer}];
  device.Used=1;
  await refresh.emit("click");
  assert.ok(create.disabled && select.value==="");
  assert.deepEqual(select.children.slice(1).map(o=>o.textContent),["mac · Codex · work","mac · Claude Code · writer","mac · Codex · personal · 登录失效"]);
  select.value=device.ID+"/work";await select.emit("change");
  assert.match(hint.textContent,/work.*OpenAI.*等待名额/);
  ui.el("direct-reads").checked=true;await ui.el("direct-reads").emit("change");
  ui.el("direct-sends").checked=true;
  // A shared device offer does not carry a send selection across runtimes.
  select.value=device.ID+"/writer";await select.emit("change");
  assert.match(hint.textContent,/writer.*OpenCSG/);
  assert.equal(ui.el("direct-reads-option").hidden,false);
  assert.equal(ui.el("direct-reads").checked,false);
  assert.equal(ui.el("direct-sends").checked,false);
  ui.el("direct-reads").checked=true;await ui.el("direct-reads").emit("change");
  assert.equal(ui.el("direct-sends-option").hidden,true);
  device.Runtimes[2].SendDM=true;
  await refresh.emit("click");
  assert.equal(ui.el("direct-sends-option").hidden,false);
  assert.equal(ui.el("direct-sends").checked,false);
  ui.el("direct-sends").checked=true;
  device.Runtimes[2].SendDM=false;
  await refresh.emit("click");
  assert.equal(ui.el("direct-sends-option").hidden,true);
  assert.equal(ui.el("direct-sends").checked,false);
  select.value=device.ID+"/work";await select.emit("change");
  assert.equal(ui.el("direct-reads").checked,false);
  ui.el("direct-reads").checked=true;await ui.el("direct-reads").emit("change");
  assert.equal(ui.el("direct-sends-option").hidden,false);
  ui.el("direct-sends").checked=true;
  await ui.el("create-form").emit("submit");await settle();
  const request=api.calls.find(call=>call.path==="/v1/rooms/create").data;
  assert.deepEqual(request.member_choice,choice);
  assert.deepEqual(request.avatar,{icon:"circle",color:ui.el("avatar-preview").dataset.avatarTone});
  assert.equal(request.is_direct,true);assert.equal(request.member_device,device.ID);assert.equal(request.member_reads,true);assert.equal(request.member_sends,true);assert.equal(request.team_id,undefined);
});

test("a pending default selects once when ready, while late DM Inbox reads cannot populate a Room",async()=>{
  const dm={...makeRoom("助理","pending-dm"),is_direct:true},room=makeRoom("团队");
  const api=server();api.catalog.default_assistant={status:"pending"};const ui=await launch(api);
  api.catalog.rooms.push(dm);dm.service=identity(dm);dm.runtime_status="ready";api.history.set(dm.room_id,[]);
  api.catalog.default_assistant={status:"completed",room_id:dm.room_id,room_instance:dm.room_instance};
  const member={agent_id:"assistant",membership_id:"unique-dm-member",status:"paused",runner:{profile:"runtime"}};
  let resolveInbox;
  api.hook=(path)=>{
    if(path==="/v1/member/list")return {members:[member]};
    if(path.startsWith("/v1/tools/bindings?"))return {catalog:[],bindings:[]};
    if(path==="/v1/member/inbox/status")return new Promise(resolve=>{resolveInbox=resolve;});
  };
  await ui.refresh();await settle();assert.equal(ui.el("room-name").textContent,"助理");
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");
  const opening=ui.el("agent-tab-inbox").emit("click");await settle();assert.ok(resolveInbox);
  room.service=identity(room);room.runtime_status="ready";api.catalog.rooms.push(room);api.history.set(room.room_id,[]);
  await ui.refresh();await ui.select("团队");
  resolveInbox({latest_seq:900,expired_through:0,limits:{entries:1000,bytes:100000}});await opening;await settle();
  assert.equal(ui.el("room-name").textContent,"团队");assert.equal(ui.el("activity-dialog").open,false);
  assert.equal(ui.el("inbox-entries").children.length,0);
  await ui.refresh();assert.equal(ui.el("room-name").textContent,"团队");
});

test("catalog distinguishes rooms from private chats and keeps the room color across member changes and renames", async () => {
  const direct={...makeRoom("助理"),is_direct:true};
  const room={...makeRoom("协作房间"),members:[{id:"agent"}]};
  const ui=await launch(server([direct,room]));
  const choice=target=>ui.el("room-list").children.find(row=>row.dataset.roomKey===JSON.stringify([target.room_id,target.room_instance])).children[0];
  const image=target=>choice(target).children.find(el=>el.className==="room-avatar").children[0];
  assert.equal(image(direct).children[0].getAttribute("class"),"assistant-icon");
  const lines=()=>image(room).children.map(label=>label.textContent);
  assert.deepEqual(lines(),["协作","房间"]);
  const tone=image(room).dataset.avatarTone;
  room.members=[];await ui.refresh();
  assert.deepEqual(lines(),["协作","房间"]);
  assert.equal(image(room).dataset.avatarTone,tone);
  for (const [name,expected] of [
    ["讨论",["讨论"]], ["Scion-Dev",["Scion","Dev"]], ["AgenticOps-DEV",["Agen","ticO"]],
    ["diamond-20261221-29 Epic",["diam","ond"]], ["Agent身份接入",["Agent","身份接入"]],
    ["测试群20261225",["测试群","20261225"]]
  ]) {
    room.name=name;await ui.refresh();
    assert.deepEqual(lines(),expected);
    assert.equal(choice(room).children[0].textContent,name);
    assert.equal(image(room).dataset.avatarTone,tone);
  }
});

test("private avatars use stable conversation colors across the list, messages and member details", async () => {
  const rooms=Array.from({length:5},(_,i)=>({...makeRoom(`助理 ${i}`,`dm-${i}`),is_direct:true,members:[{id:"assistant"}]}));
  const defaultRoom={...makeRoom("个人助理","default-dm"),is_direct:true,members:[{id:"assistant"}]};
  const custom={...makeRoom("小花","custom-dm"),is_direct:true,avatar:{icon:"flower",color:"coral"},members:[{id:"assistant"}]};
  const api=server([defaultRoom,custom,...rooms]);
  api.catalog.default_assistant={status:"completed",room_id:defaultRoom.room_id,room_instance:defaultRoom.room_instance};
  api.hook=path=>path==="/v1/member/list" ? {members:[{agent_id:"assistant",membership_id:"member-assistant",status:"paused",runner:{profile:"runtime"}}]} : undefined;
  for (const room of [defaultRoom,custom,...rooms]) api.history.set(room.room_id,[{...message(1,"你好"),author:{kind:"agent",id:"assistant"}}]);
  const ui=await launch(api);
  const image=room=>ui.el("room-list").children.find(row=>row.dataset.roomKey===JSON.stringify([room.room_id,room.room_instance])).children[0].children.find(el=>el.className==="room-avatar").children[0];
  const tones=rooms.map(room=>image(room).dataset.avatarTone);
  assert.equal(new Set(tones).size,5,"repeated assistant IDs must not collapse to one color");
  assert.equal(image(defaultRoom).dataset.avatarTone,"assistant");
  assert.equal(image(custom).dataset.avatarTone,"coral");
  for (const room of [defaultRoom,custom,...rooms]) {
    await ui.select(room.name);
    const tone=image(room).dataset.avatarTone;
    const messageAvatar=ui.el("messages").children.find(el=>el.id==="message-1").querySelector(".avatar");
    await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
    for (const avatar of [image(room),messageAvatar,ui.el("activity-avatar"),ui.el("members").children[0].querySelector(".avatar")]) {
      assert.equal(avatar.dataset.avatarTone,tone);
      assert.equal(avatar.querySelectorAll("rect").length,2);
      assert.equal(avatar.querySelectorAll("path")[0].getAttribute("d"),image(room).querySelectorAll("path")[0].getAttribute("d"));
      assert.equal(avatar.classList.contains("direct-avatar"),true);
    }
  }
  api.catalog.rooms.reverse();rooms[0].name="重新命名";await ui.refresh();
  assert.deepEqual(rooms.map(room=>image(room).dataset.avatarTone),tones,"sorting and renaming retain colors");
});

test("catalog unread badges include unopened direct replies and room mentions without changing order or drafts", async () => {
  const reading = (unread, mentions = 0) => ({status:"ready",revision:0,snapshot_seq:200,cleared_through:0,unread_count:unread,mention_count:mentions});
  const direct = {...makeRoom("Direct"),is_direct:true,human_read:reading(120,3)};
  const room = {...makeRoom("Room"),human_read:reading(9,2)};
  const api=server([direct,room]);
  api.catalog.default_assistant={status:"completed",room_id:direct.room_id,room_instance:direct.room_instance};
  const ui=await launch(api),rows=()=>ui.el("room-list").children;
  const badge=(i,cls)=>rows()[i].children[0].children.flatMap(el=>el.children).find(el=>el.className===cls);
  assert.equal(ui.el("conversation-filter-all").getAttribute("aria-label"),"全部");
  for (const width of [1440,390]) {
    ui.window.innerWidth=width;await ui.window.emit("resize");
    for (const filter of ["direct", "room", "all"]) {
      const count={direct:120,room:9,all:129}[filter];
      await ui.el("conversation-filter-"+filter).emit("click");
      assert.equal(ui.el("conversation-unread-total").textContent,count>99 ? "99+" : String(count));
      assert.equal(ui.el("conversation-unread-total").hidden,width===390,"only desktop shows the current filter's unread count at the top");
      assert.equal(ui.el("conversation-filter-label").textContent,filter==="all" ? width===390 ? "全部" : "消息" : filter==="direct" ? "私信" : "房间");
      assert.equal(ui.el("mobile-messages-unread").textContent,"99+");
      assert.equal(ui.el("mobile-tab-messages").getAttribute("aria-label"),"消息，129 条未读消息");
      if (width===390) assert.doesNotMatch(ui.el("conversation-filter").getAttribute("aria-label"),/未读/);
      else assert.ok(ui.el("conversation-filter").getAttribute("aria-label").endsWith(`，${count} 条未读消息`));
    }
  }
  await ui.draft("保留草稿");
  assert.equal(badge(0,"room-unread").textContent,"99+");
  assert.equal(badge(0,"room-mention"),undefined);
  assert.equal(badge(1,"room-unread").textContent,"9");
  assert.equal(badge(1,"room-mention").textContent,"[有人@我]");
  assert.match(rows()[0].children[0].getAttribute("aria-label"),/默认助理.*120 条未读/);
  assert.equal(rows()[0].children.length,1,"default assistant retains deletion protection");
  assert.match(rows()[1].children[0].getAttribute("aria-label"),/2 条未读消息提及你/);
  assert.equal(api.calls.some(c=>c.data?.room_id==="Room" && c.path==="/v1/read"),false);
  room.human_read={...room.human_read,revision:1,unread_count:5,mention_count:0};await ui.refresh();
  assert.equal(rows()[0].children[0].children[0].textContent,"Direct");
  assert.equal(badge(1,"room-unread").textContent,"5");assert.equal(badge(1,"room-mention"),undefined);
  assert.equal(ui.el("message-input").value,"保留草稿");
  await ui.select("Room");assert.equal(badge(1,"room-unread").textContent,"5","clicking does not clear unread");
  direct.human_read={...direct.human_read,revision:1,unread_count:0,mention_count:0};await ui.refresh();
  assert.equal(ui.el("conversation-unread-total").textContent,"5");
  assert.equal(ui.el("mobile-messages-unread").textContent,"5");
  ui.window.innerWidth=1440;await ui.window.emit("resize");
  await ui.el("conversation-filter-direct").emit("click");
  assert.equal(ui.el("conversation-unread-total").hidden,true,"a read category hides its count while other categories remain unread");
  assert.equal(ui.el("mobile-messages-unread").textContent,"5");
  const toggle=ui.el("toggle-rooms");
  await toggle.emit("click");
  assert.equal(toggle.dataset.unread,"true");
  assert.match(toggle.getAttribute("aria-label"),/5 条未读消息/,"the collapsed sidebar includes unread conversations outside the filter");
  await toggle.emit("click");
  await ui.el("conversation-filter-room").emit("click");
  assert.equal(ui.el("conversation-unread-total").hidden,false);
  assert.equal(ui.el("conversation-unread-total").textContent,"5");
  await toggle.emit("click");
  room.human_read={...room.human_read,revision:2,unread_count:0,mention_count:0};await ui.refresh();
  assert.equal(toggle.dataset.unread,"false");
  assert.doesNotMatch(toggle.getAttribute("aria-label"),/未读/);
  for (const id of ["conversation-unread-total", "mobile-messages-unread"]) {
    assert.equal(ui.el(id).hidden,true,"zero unread counts hide their badges");
    assert.equal(ui.el(id).textContent,"");
  }
});

test("catalog reading faults and old boundaries preserve last counts, isolate rooms and reset on new identities",async()=>{
  const ready={status:"ready",revision:3,snapshot_seq:100,cleared_through:0,unread_count:12,mention_count:4};
  const a={...makeRoom("A"),human_read:{...ready}},b={...makeRoom("B"),human_read:{...ready}};
  const api=server([a,b]),ui=await launch(api),row=i=>ui.el("room-list").children[i].children[0];
  const text=i=>elementText(row(i));
  a.human_read={status:"unavailable"};b.human_read={...ready,revision:4,unread_count:3,mention_count:0};await ui.refresh();
  assert.match(text(0),/12/);assert.match(text(0),/暂未同步/);assert.match(text(1),/3/);assert.doesNotMatch(text(1),/暂未同步/);
  assert.equal(ui.el("conversation-unread-total").textContent,"15","unavailable summaries retain the last accepted count");
  await ui.draft("故障期间仍可发送");assert.equal(ui.el("send").disabled,false);assert.equal(ui.el("sync-error").hidden,true);
  for(const old of [{revision:2},{snapshot_seq:99},{cleared_through:0,revision:2}]){
    a.human_read={...ready,unread_count:99,...old};await ui.refresh();assert.match(text(0),/12/);assert.doesNotMatch(text(0),/99/);
  }
  a.human_read={...ready,revision:4,cleared_through:50,unread_count:2,mention_count:1};await ui.refresh();assert.doesNotMatch(text(0),/暂未同步/);
  a.human_read={...ready,revision:5,unread_count:11};await ui.refresh();assert.match(text(0),/暂未同步/);assert.match(text(0),/2/);
  a.room_instance="replacement-instance";a.service=identity(a);a.human_read={status:"unavailable"};await ui.refresh();
  assert.doesNotMatch(text(0),/\[有人@我\]/);assert.match(text(0),/暂未同步/);
  assert.equal(ui.el("conversation-unread-total").textContent,"3","a replacement room cannot retain the old identity's unread count");
});

test("the review entry discovers unloaded mentions, retries without progress and inserts continuous history once",async()=>{
  const room={...makeRoom("A"),human_read:{status:"ready",revision:0,snapshot_seq:100,cleared_through:0,unread_count:100,mention_count:3}};
  const api=server([room]);api.history.set("A",Array.from({length:100},(_,i)=>message(i+1,[1,21,100].includes(i+1)?"@tester 提醒":"普通回复")));
  let oldest=51;
  api.hook=(path,data)=>{
    if(path==="/v1/read")return {messages:api.history.get("A").filter(m=>m.seq>=oldest && m.seq>(data.after||0) && m.seq<=(data.snapshot_seq||100)),snapshot_seq:data.snapshot_seq||100,has_more:false};
  };
  const ui=await launch(api);await settle();
  assert.match(ui.el("view-mention").textContent,/3 条/);
  await ui.el("view-mention").emit("click");
  assert.match(ui.el("review-notice").textContent,/历史加载失败/);
  assert.equal(api.calls.some(c=>c.data?.mention_seen_seqs),false);
  oldest=1;await ui.el("view-mention").emit("click");
  assert.match(ui.el("view-mention").textContent,/3 条/);
  assert.equal(mentionElement(ui,1).scrollIntoViewCount,1);
  assert.equal(ui.el("messages").children.filter(el=>el.id?.startsWith("message-")).length,100);
  assert.equal(ui.el("messages").children.filter(el=>el.className==="day-divider").length,1);
  assert.equal(api.calls.some(c=>c.data?.mention_seen_seqs),false,"loading is not a viewing receipt");
  await visibleMessages(ui,[1]);await ui.clock.advance(300);
  assert.equal(api.calls.some(c=>c.data?.mention_seen_seqs?.includes(1)),true);
});

test("catalog responses overtaken by a shared receipt keep the last list value until a current summary arrives",async()=>{
  const reading={status:"ready",revision:3,snapshot_seq:100,cleared_through:0,unread_count:12,mention_count:4};
  const room={...makeRoom("A"),human_read:{...reading}},api=server([room]);
  api.hook=(path,data)=>path==="/v1/human-read/state"?{...identity(room),operator_id:data.caller.id,revision:7,snapshot_seq:100,cleared_through:0,version:2,opened_through:0,mention_seen_seqs:[],unseen_mention_seqs:[1,2],...(data.include_new_messages?{new_message_seqs:[1,2]}:{}),unread_count:8,mention_count:2}:undefined;
  const ui=await launch(api);await settle();await ui.refresh();
  const text=()=>elementText(ui.el("room-list").children[0]);
  assert.match(text(),/12/);assert.match(text(),/暂未同步/);
  room.human_read={...reading,revision:7,unread_count:8,mention_count:2};await ui.refresh();
  assert.doesNotMatch(text(),/暂未同步/);assert.match(text(),/8/);
  api.catalog.operator="new-owner";room.human_read={status:"unavailable"};await ui.refresh();
  assert.doesNotMatch(text(),/\[有人@我\]/);assert.match(text(),/暂未同步/);
});

test("optimistic viewing does not invent earlier mentions while the catalog awaits confirmation",async()=>{
  const room={...makeRoom("A"),human_read:{status:"ready",revision:0,snapshot_seq:100,cleared_through:0,unread_count:3,mention_count:3}};
  const api=server([room]);api.history.set("A",Array.from({length:100},(_,i)=>message(i+1,[1,21,100].includes(i+1)?"@tester 提醒":"普通回复")));
  let release;
  api.hook=(path,data)=>{
    if(path==="/v1/human-read/confirm") return new Promise(resolve=>{release=resolve;});
    if(path==="/v1/read") return {messages:api.history.get("A").filter(m=>m.seq>Math.max(50,data.after||0)),snapshot_seq:100,has_more:false};
  };
  const ui=await launch(api);await visibleMessages(ui,[100]);await ui.clock.advance(1000);
  assert.match(ui.el("view-mention").textContent,/有人 @我 · 2 条/);
  await ui.clock.advance(300);assert.equal(typeof release,"function");
  assert.match(ui.el("view-mention").textContent,/有人 @我 · 2 条/);
  release({...identity(room),version:2,opened_through:100,operator_id:"tester",revision:1,snapshot_seq:100,cleared_through:0,mention_seen_seqs:[100],unseen_mention_seqs:[1,21],unread_count:2,mention_count:2});await settle();
  room.human_read={...room.human_read,revision:1,unread_count:2,mention_count:2};await ui.refresh();await settle();
  assert.match(ui.el("view-mention").textContent,/有人 @我 · 2 条/);
});

function historyServer(count=240,mentions=[1,70,195]) {
  const api=server([makeRoom("A"),makeRoom("B")]);
  api.history.set("A",Array.from({length:count},(_,i)=>message(i+1,mentions.includes(i+1)?"@tester 请看":"普通回复")));
  api.historyResponse=data=>{
    const all=api.history.get(data.room_id || "A"),snapshot=data.snapshot_seq??all.at(-1)?.seq??0,cleared=api.clearedThrough||0;
    const after=data.mode==="latest"?Math.max(cleared,snapshot-50):Math.max(cleared,data.after||0);
    const messages=all.filter(m=>m.seq>after && m.seq<=snapshot);
    return {messages,snapshot_seq:snapshot,cleared_through:Math.min(cleared,snapshot),has_more:false};
  };
  api.historyHook=null;
  api.hook=(path,data)=>path==="/v1/read"?(api.historyHook?.(data)??api.historyResponse(data)):undefined;
  return api;
}
const loadedSequences=ui=>ui.el("messages").children.filter(el=>el.id?.startsWith("message-")).map(el=>Number(el.id.slice(8)));

test("collaboration history crosses hidden ranges, retains public cursors and restores its cached view",async()=>{
  const api=historyServer(0,[]),seqs=Array.from({length:61},(_,i)=>101+i*101);
  api.history.set("A",seqs.map(seq=>message(seq,"公共结论")));
  let latest=seqs.at(-1)+200;
  api.historyResponse=data=>{
    if(data.room_id==="B")return {messages:[],snapshot_seq:0,has_more:false};
    const snapshot=data.snapshot_seq??latest;
    let messages=api.history.get("A").filter(m=>m.seq<=snapshot && m.seq>(data.after||0));
    if(data.mode==="latest")messages=messages.slice(-data.latest);
    return {messages,snapshot_seq:snapshot,cleared_through:0,timeline_start:seqs[0],has_more:false};
  };
  const ui=await launch(api);await settle();
  assert.deepEqual(loadedSequences(ui),seqs.slice(-50));
  assert.equal(ui.el("load-history").hidden,false);
  const newest=mentionElement(ui,seqs.at(-1));
  await ui.el("load-history").emit("click");
  assert.deepEqual(loadedSequences(ui),seqs);
  assert.equal(ui.el("load-history").hidden,true,"the hidden prefix does not create an empty history page");
  assert.equal(mentionElement(ui,seqs.at(-1)),newest);
  assert.equal(ui.el("review-notice").textContent,"");
  const older=api.calls.filter(c=>c.path==="/v1/read" && c.data.snapshot_seq!==undefined).at(-1).data;
  assert.equal(older.mode,"latest");assert.equal(older.latest,50);assert.equal(older.snapshot_seq,seqs[11]-1);
  const previous=latest;latest+=100;
  api.history.get("A").push(message(latest,"新的公共结论"));
  await ui.refresh();
  assert.ok(loadedSequences(ui).includes(latest));
  assert.ok(api.calls.some(c=>c.path==="/v1/read" && c.data.mode==="range" && c.data.after===previous));
  await ui.select("B");await ui.select("A");await settle();
  assert.deepEqual(loadedSequences(ui),[...seqs,latest].slice(-50));
  await ui.el("load-history").emit("click");
  assert.deepEqual(loadedSequences(ui),[...seqs,latest]);
  assert.equal(ui.el("load-history").hidden,true);
});

test("automatic locating loads bounded continuous prefixes, shares the manual gate and preserves retained nodes during live append",async()=>{
  const api=historyServer();let builds=0;
  api.history.get("A").at(-1).reply_to=1;
  const ui=await launch(api,new Map(),{renderMessageBody:(el,text)=>{builds++;el.textContent=text;}});
  assert.deepEqual(loadedSequences(ui),Array.from({length:50},(_,i)=>191+i));
  const retained=mentionElement(ui,240);let release,first=true;
  api.historyHook=data=>data.snapshot_seq!==undefined && first?(first=false,new Promise(resolve=>{release=resolve;})):undefined;
  const job=ui.el("view-mention").emit("click");await settle();
  assert.equal(ui.el("history-progress").hidden,false);assert.equal(ui.el("load-history").disabled,true);
  const before=api.calls.length;await ui.el("load-history").emit("click");assert.equal(api.calls.length,before);
  api.history.get("A").push(message(241,"普通新消息"));await ui.refresh();
  assert.equal(mentionElement(ui,240),retained);assert.ok(mentionElement(ui,241));
  release(api.historyResponse({after:140,snapshot_seq:190}));await job;
  assert.deepEqual(loadedSequences(ui),Array.from({length:241},(_,i)=>i+1));
  assert.equal(builds,241,"each body is rendered only once, including during the main refresh");
  assert.equal(mentionElement(ui,240),retained);
  assert.match(retained.querySelector(".message-reference").textContent,/#1 reviewer/);
  assert.equal(ui.el("messages").children.filter(el=>el.className==="day-divider").length,1);
  assert.equal(mentionElement(ui,1).scrollIntoViewCount,1);
  assert.equal(api.calls.some(c=>c.data?.mention_seen_seqs),false);
  api.clearedThrough=1;await ui.refresh();
  assert.equal(mentionElement(ui,240),retained);
  assert.match(retained.querySelector(".message-reference").textContent,/已清空/);
  assert.equal(builds,241);
});

test("cancelling an in-flight prefix discards late results and a new task can continue immediately",async()=>{
  const api=historyServer();const ui=await launch(api);let release;
  api.historyHook=data=>data.snapshot_seq!==undefined?new Promise(resolve=>{release=resolve;}):undefined;
  const job=ui.el("view-mention").emit("click");await settle();
  await ui.el("cancel-history").emit("click");assert.equal(ui.el("load-history").disabled,false);
  api.historyHook=null;await ui.el("load-history").emit("click");
  const saved=loadedSequences(ui);assert.equal(saved[0],141);
  release(api.historyResponse({after:140,snapshot_seq:190}));await job;
  assert.deepEqual(loadedSequences(ui),saved);assert.equal(mentionElement(ui,1),undefined);
  await ui.el("view-mention").emit("click");assert.equal(loadedSequences(ui)[0],1);
  assert.equal(new Set(loadedSequences(ui)).size,240);
});

test("a failed continuation retains the last committed prefix and retries from its cursor with fixed page snapshots",async()=>{
  const api=historyServer();const ui=await launch(api);let calls=0;
  api.historyHook=data=>{
    if(data.snapshot_seq===190){
      const result=api.historyResponse(data),messages=result.messages.slice(0,25);
      if(data.after===140)return {...result,messages,has_more:true,next_after:165};
      assert.equal(data.after,165);return {...result,messages:result.messages};
    }
    if(data.snapshot_seq!==undefined && ++calls===1)throw Error("lost batch");
  };
  await ui.el("view-mention").emit("click");
  assert.match(ui.el("review-notice").textContent,/历史加载失败/);
  assert.equal(loadedSequences(ui)[0],141);assert.equal(loadedSequences(ui).length,100);
  assert.equal(mentionElement(ui,1),undefined);
  api.historyHook=null;const callIndex=api.calls.length;await ui.el("view-mention").emit("click");
  assert.equal(api.calls.slice(callIndex).find(c=>c.path==="/v1/read").data.snapshot_seq,140);
  assert.deepEqual(loadedSequences(ui),Array.from({length:240},(_,i)=>i+1));
});

for(const change of ["clear","room","operator","installation"])test(`history locating rejects delayed results after a ${change} change`,async()=>{
  const api=historyServer();const ui=await launch(api);let release;
  api.historyHook=data=>data.snapshot_seq!==undefined?new Promise(resolve=>{release=resolve;}):undefined;
  const job=ui.el("view-mention").emit("click");await settle();
  const old=api.historyResponse({after:140,snapshot_seq:190});
  if(change==="clear"){api.clearedThrough=200;await ui.refresh();}
  if(change==="room")await ui.select("B");
  if(change==="operator"){api.catalog.operator="new-owner";await ui.refresh();}
  if(change==="installation"){const original=api.hook;api.hook=(path,data)=>path==="/v1/ui"?{managed:true,installation_id:"new-install"}:original(path,data);await ui.refresh();}
  release(old);await job;
  assert.equal(mentionElement(ui,141),undefined);assert.equal(ui.el("history-progress").hidden,true);
  assert.equal(api.calls.some(c=>c.data?.mention_seen_seqs?.includes(1)),false);
});

test("history prepends merge their boundary date separator and keep different dates ordered",async()=>{
  const api=historyServer(150,[1]);
  for(const m of api.history.get("A"))m.created_at=m.seq<=50?"2026-11-01T02:00:00Z":m.seq<=120?"2026-11-02T02:00:00Z":"2026-11-03T02:00:00Z";
  const ui=await launch(api);await ui.el("view-mention").emit("click");
  const dividers=ui.el("messages").children.filter(el=>el.className==="day-divider");
  assert.equal(dividers.length,3);assert.match(dividers[0].textContent,/11月1日/);assert.match(dividers[1].textContent,/11月2日/);assert.match(dividers[2].textContent,/11月3日/);
  assert.deepEqual(loadedSequences(ui),Array.from({length:150},(_,i)=>i+1));
});


test("ordinary review loads its earliest remaining target and never moves the entry divider",async()=>{
  const api=historyServer(130,[]),ui=await launch(api);await settle();
  assert.match(ui.el("view-mention").textContent,/130 条新消息/);
  await ui.el("view-mention").emit("click");
  assert.equal(mentionElement(ui,1).scrollIntoViewCount,1);
  const divider=ui.el("messages").children.find(el=>el.className==="new-message-divider");
  assert.equal(ui.el("messages").children[ui.el("messages").children.indexOf(divider)+1].id,"message-1");
  await visibleMessages(ui,[1]);assert.match(ui.el("view-mention").textContent,/129 条新消息/);
  const count=api.calls.filter(c=>c.path==="/v1/read").length;
  await ui.el("view-mention").emit("click");assert.equal(mentionElement(ui,2).scrollIntoViewCount,1);
  assert.equal(api.calls.filter(c=>c.path==="/v1/read").length,count);
  assert.equal(ui.el("messages").children[ui.el("messages").children.indexOf(divider)+1].id,"message-1");
});

test("an automatic target on the batch boundary also loads a small preceding context",async()=>{
  const api=historyServer(200,[101]),ui=await launch(api);await ui.el("view-mention").emit("click");
  assert.equal(loadedSequences(ui)[0],96);
  assert.equal(loadedSequences(ui).length,105);
  assert.equal(mentionElement(ui,101).scrollIntoViewCount,1);
  const batches=api.calls.filter(c=>c.path==="/v1/read" && c.data.snapshot_seq!==undefined);
  assert.deepEqual(batches.map(c=>[c.data.after,c.data.snapshot_seq]),[[100,150],[95,100]]);
});

test("Inbox stalled range shows its reason and continues through the existing controls", async () => {
  const api=server([makeRoom("A")]);
  const member={agent_id:"reviewer",membership_id:"generation-reviewer",status:"inbox_stalled",unread_count:0,runner:{profile:"runtime"},
    execution:{active:false,paused:false,inbox_recovery:{start:0,snapshot_seq:25,attempts:3,next_at:null},
      inbox:{latest_seq:61,consumed_through:0},agent:{turn_number:4,turn:{status:"completed"}},
      notice:{code:"inbox_recovery_exhausted",message:"收件箱 #1–#25 尚未读取，积压 61 条。已停止自动恢复（3/3）；可继续读取收件箱。"}}};
  api.hook=(path)=>path==="/v1/member/list" ? {members:[structuredClone(member)]}
    : path==="/v1/member/activity" ? {member:structuredClone(member),last_output:{result:{events:[]}}}
    : path==="/v1/member/inbox/continue" ? (member.status="inbox_waiting",member.execution.inbox_recovery.attempts=0,
        member.execution.notice={code:"inbox_recovery_waiting",message:"收件箱 #1–#25 尚未读取，积压 61 条。等待恢复 1/3。"},{}) : undefined;
  const ui=await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");
  assert.equal(ui.el("agent-status").textContent,"收件箱读取已停止");
  assert.match(ui.el("agent-error").textContent,/#1–#25.*61.*3\/3/);
  const resume=ui.el("agent-recovery-actions").children.find(el=>el.textContent==="继续读取收件箱");
  assert.ok(resume);await resume.emit("click");await settle();
  assert.equal(ui.el("agent-status").textContent,"等待读取恢复");
  assert.equal(api.calls.filter(c=>c.path==="/v1/member/inbox/continue").length,1);
  assert.equal(api.calls.some(c=>c.path==="/v1/send" || c.path==="/v1/member/run"),false);
  member.execution.paused=true;member.status="paused";await ui.refresh();await settle();
  assert.equal(ui.el("agent-recovery-actions").children.some(el=>el.textContent==="继续读取收件箱"),false);
});

test("Unified input recovery reuses continuation controls and honors a blocked recovery", async () => {
  const api=server([makeRoom("A")]);
  const member={agent_id:"reviewer",membership_id:"generation-reviewer",status:"inbox_stalled",unread_count:0,runner:{profile:"runtime"},
    execution:{active:false,paused:false,input_recovery:{pending:2,attempts:3},agent:{turn:{status:"completed"}},
      notice:{code:"inbox_recovery_exhausted",message:"收件箱还有 2 条待交付输入。已停止自动恢复（3/3）；可继续读取收件箱。"}}};
  api.hook=(path)=>path==="/v1/member/list" ? {members:[structuredClone(member)]}
    : path==="/v1/member/activity" ? {member:structuredClone(member),last_output:{result:{events:[]}}}
    : path==="/v1/member/inbox/continue" ? {} : undefined;
  const ui=await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");
  const resume=ui.el("agent-recovery-actions").children.find(el=>el.textContent==="继续读取收件箱");
  assert.ok(resume);await resume.emit("click");await settle();
  assert.equal(api.calls.filter(c=>c.path==="/v1/member/inbox/continue").length,1);
  member.execution.input_recovery.blocked="unknown action outcome";await ui.refresh();await settle();
  assert.equal(ui.el("agent-recovery-actions").children.some(el=>el.textContent==="继续读取收件箱"),false);
});

test("Unified Inbox uses fixed history cursors and distinguishes matching positions in different partitions", async () => {
  const api = inboxFixture(27);
  const base = api.inboxStatus;
  let latest = "latest-1", retention = "retention-1";
  api.inboxStatus = () => ({...base(), latest_seq:0, history:{latest,retention,pending:2}});
  const entry = (partition, seq, text) => ({partition,seq,item:{provider:"gitlab",channel:"events",text}});
  const first = [entry("first",1,"GitLab evidence"),entry("second",1,"Another partition's evidence")];
  api.inboxPage = data => ({
    status:api.inboxStatus(),
    history:data.history_cursor === "older"
      ? {latest:"latest-1",self:"older",newer:"first"}
      : {latest:data.history_cursor ? "latest-1" : latest,self:"first",older:"older"},
    entries:data.history_cursor === "older" ? [entry("first",4,"older evidence")] : first,
  });
  const ui = await openInboxFixture(api);
  const rows = [...ui.el("inbox-entries").children];
  assert.deepEqual(inboxSequences(ui),[1,1]);
  assert.match(ui.el("inbox-runtime").textContent,/有输入等待处理/);
  await ui.el("inbox-reload").emit("click");
  assert.equal(ui.el("inbox-entries").children[0],rows[0]);
  assert.equal(ui.el("inbox-entries").children[1],rows[1]);
  await ui.el("inbox-next").emit("click");
  assert.deepEqual(inboxSequences(ui),[4]);
  latest = "latest-2";
  await ui.refresh();await settle();
  assert.match(ui.el("inbox-latest").textContent,/有更新/);
  await ui.el("inbox-prev").emit("click");
  assert.deepEqual(inboxSequences(ui),[1,1]);
  assert.equal(ui.el("inbox-page").textContent,"第 1 页");
  assert.deepEqual(api.calls.filter(call=>call.path==="/v1/member/inbox").map(call=>call.data.history_cursor),[undefined,"first","older","first"]);
  retention = "retention-2";
  await ui.refresh();await settle();
  assert.match(ui.el("inbox-notice").textContent,/已过期.*重新定位/);
  assert.equal(api.calls.filter(call=>call.path==="/v1/member/inbox").at(-1).data.history_cursor,undefined);
});

function directoryServer({direct=false,scheduling="serial"} = {}) {
  const api = workspaceServer();
  const roster = [
    {agent_id:"developer",membership_id:"member-A",name:"Developer",status:"idle",runner:{profile:"runtime"}},
    {agent_id:"reviewer",membership_id:"review-A",name:"Reviewer",status:"idle",runner:{profile:"runtime"}},
  ];
  const ws = api.workspaces.get("A");
  ws.scheduling = scheduling;
  if(direct) { roster.splice(1); api.catalog.rooms[0].is_direct=true; }
  ws.members = roster.map(m => ({...m,workspace:`workspaces/${m.membership_id}`,default_directory:`/service/rooms/A/workspaces/${m.membership_id}`,effective_directory:`/service/rooms/A/workspaces/${m.membership_id}`,directory_source:"managed"}));
  api.hook = path => path === "/v1/member/list" ? {members:structuredClone(roster)} : undefined;
  api.workspaceHook = (path, payload) => {
    if (path.startsWith("/v1/workspace/directories?")) {
      const q = new URL(path,"http://fixture").searchParams;
      assert.equal(q.get("service_epoch"),"manager");assert.equal(q.get("caller_id"),"tester");
      assert.ok(q.get("agent_id"));assert.ok(q.get("membership_id"));assert.equal(q.get("room_instance"),"instance-A");
      if (api.directoryHook) { const value=api.directoryHook(q); if(value!==undefined)return value; }
      const dir=q.get("path") || "/srv/projects";
      return {roots:[{path:"/srv/projects",label:"projects"}],path:dir,parent:dir==="/srv/projects" ? null : "/srv/projects",entries:dir==="/srv/projects" ? [{name:"中文 <img onerror=alert(1)>",path:"/srv/projects/中文 项目"}] : [],can_select:true,truncated:false};
    }
    if (path.startsWith("/v1/workspace?")) {
      const q=new URL(path,"http://fixture").searchParams, saved=api.workspaces.get(q.get("room_id"));
      for(const m of saved.members) {m.effective_directory=saved.workspace.member_directories?.[m.membership_id] || m.default_directory;m.directory_source=saved.workspace.member_directories?.[m.membership_id] ? "external" : "managed";}
    }
    return api.directoryApplyHook?.(path,payload);
  };
  return api;
}
async function inspectDirectoryMember(ui, index=0) {
  await ui.el("members").children[index].querySelector(".member-summary").emit("click");
  await ui.el("agent-tab-profile").emit("click"); await settle();
}

async function openComposerDirectory(ui) {
  if (!ui.el("workspace-selector").open) await ui.el("workspace-trigger").emit("click");
  await ui.el("workspace-select-browse").emit("click");
}

test("composer directory selector browses directly and applies one shared directory only on explicit apply", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A");
  ws.workspace={root:"workspaces",repository:{url:"https://gitlab.invalid/group/project.git",kind:"git"},binding:{provider:"gitlab",platform_id:"a".repeat(32)}};
  const original=structuredClone(ws.workspace),ui=await launch(api);
  await ui.draft("保留未发送的内容");
  await ui.el("compose-more").emit("click");
  await ui.el("workspace-trigger").emit("click");
  assert.equal(ui.el("compose-menu").open,false);
  assert.equal(ui.el("workspace-selector").open,true);assert.equal(ui.el("workspace-dialog").open,false);
  await ui.el("workspace-select-browse").emit("click");
  await ui.el("directory-entries").children[0].emit("click");await ui.el("directory-select").emit("click");
  assert.equal(ui.el("workspace-selector").open,true);assert.equal(ui.el("workspace-select-apply").disabled,false);
  assert.match(ui.el("workspace-select-feedback").textContent,/重置.*私有上下文/);
  assert.match(ui.el("workspace-select-feedback").textContent,/共用同一目录/);
  assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
  assert.equal(ui.el("workspace-label").textContent,"各自默认");
  await ui.el("workspace-select-apply").emit("click");
  const sent=api.calls.find(c=>c.path==="/v1/workspace/apply").data;
  assert.equal(sent.expected_version,1);assert.deepEqual(sent.target,{...original,member_directories:{"member-A":"/srv/projects/中文 项目","review-A":"/srv/projects/中文 项目"}});
  assert.equal(ui.el("workspace-selector").open,false);assert.equal(ui.el("workspace-label").textContent,"共用：中文 项目");
  assert.equal(ui.el("workspace-shortcut").hidden,false);
  assert.match(ui.el("workspace-shortcut").title,/\/srv\/projects\/中文 项目/);
  assert.equal(ui.el("message-input").value,"保留未发送的内容");
});

test("composer directory search and default selection preserve settings until apply", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A");
  ws.workspace={root:"workspaces",member_directories:{"member-A":"/srv/project","review-A":"/srv/project"}};
  const ui=await launch(api);assert.equal(ui.el("workspace-label").textContent,"共用：project");
  await ui.el("workspace-trigger").emit("click");
  assert.equal(ui.el("workspace-select-options").children.length,2);
  ui.el("workspace-select-search").value="PROJECT";await ui.el("workspace-select-search").emit("input");
  assert.equal(ui.el("workspace-select-options").children.length,1);
  ui.el("workspace-select-search").value="/srv/new";await ui.el("workspace-select-search").emit("input");
  assert.equal(ui.el("workspace-select-empty").hidden,false);assert.match(ui.el("workspace-select-browse-label").textContent,/定位/);
  await ui.el("workspace-select-browse").emit("click");assert.equal(ui.el("directory-current").title,"/srv/new");
  await ui.el("directory-cancel").emit("click");assert.equal(ui.el("workspace-selector").open,true);
  ui.el("workspace-select-search").value="";await ui.el("workspace-select-search").emit("input");
  await ui.el("workspace-select-options").children[0].emit("click");
  assert.equal(ui.el("workspace-label").textContent,"共用：project");assert.equal(ws.workspace.member_directories["member-A"],"/srv/project");
  await ui.el("workspace-select-apply").emit("click");
  assert.deepEqual(ws.workspace,{root:"workspaces"});assert.equal(ui.el("workspace-label").textContent,"各自默认");
});

test("composer directory conflicts keep the draft visible and require refresh before another selection", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A"),ui=await launch(api);
  await ui.el("workspace-trigger").emit("click");await ui.el("workspace-select-browse").emit("click");await ui.el("directory-select").emit("click");
  ws.workspace_version++;await ui.refresh();
  assert.equal(ui.el("workspace-select-apply").disabled,true);assert.equal(ui.el("workspace-select-refresh").hidden,false);
  assert.match(ui.el("workspace-select-feedback").textContent,/版本已变化/);
  await ui.el("workspace-select-apply").emit("click");assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
  await ui.el("workspace-select-refresh").emit("click");assert.equal(ui.el("workspace-select-apply").hidden,true);
});

test("composer directory picker late results cannot cross Rooms or publish a directory", async () => {
  const api=directoryServer(),ui=await launch(api);let finish;
  api.directoryHook=()=>new Promise(resolve=>finish=resolve);
  await ui.el("workspace-trigger").emit("click");const browsing=ui.el("workspace-select-browse").emit("click");await settle();
  await ui.select("B");finish({roots:[],path:"/old-room",entries:[],can_select:true});await browsing;
  assert.equal(ui.el("workspace-selector").open,false);assert.equal(ui.el("directory-dialog").open,false);
  assert.equal(ui.el("workspace-label").textContent,"各自默认");assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
});

test("uncertain composer directory apply stays locked and never automatically replays", async () => {
  const api=directoryServer(),ui=await launch(api);
  api.directoryApplyHook=path=>{if(path==="/v1/workspace/apply")throw Error("lost receipt");};
  await ui.el("workspace-trigger").emit("click");await ui.el("workspace-select-browse").emit("click");await ui.el("directory-select").emit("click");
  await ui.el("workspace-select-apply").emit("click");
  assert.equal(ui.el("workspace-select-apply").disabled,true);assert.match(ui.el("workspace-select-feedback").textContent,/未查到原操作收据|尚未确认/);
  await ui.el("workspace-select-apply").emit("click");await ui.refresh();
  assert.equal(api.calls.filter(c=>c.path==="/v1/workspace/apply").length,1);
  await ui.el("workspace-select-close").emit("click");await ui.el("workspace-trigger").emit("click");
  assert.equal(ui.el("workspace-select-apply").disabled,true);
  await launch(api,ui.saved);assert.equal(api.calls.filter(c=>c.path==="/v1/workspace/apply").length,1);
  assert.equal(ui.el("workspace-select-new").hidden,false);
  await ui.el("workspace-select-new").emit("click");
  assert.equal(api.calls.filter(c=>c.path==="/v1/workspace/apply").length,1);
  api.directoryApplyHook=null;
  await ui.el("workspace-select-apply").emit("click");
  const writes=api.calls.filter(c=>c.path==="/v1/workspace/apply");
  assert.equal(writes.length,2);
  assert.notEqual(writes[0].data.operation_id,writes[1].data.operation_id);
});

test("directory browsing has a directly editable path, filters hidden folders locally and jumps to its root", async () => {
  const api=directoryServer();
  api.directoryHook=q=>({roots:[{path:"/srv/projects"}],path:q.get("path") || "/srv/projects",parent:q.get("path")==="/srv/projects/visible" ? "/srv/projects" : null,entries:[{name:".private",path:"/srv/projects/.private"},{name:"visible",path:"/srv/projects/visible"}],can_select:true});
  const ui=await launch(api);await openComposerDirectory(ui);
  assert.equal(ui.el("directory-roots-field").hidden,true);
  assert.equal(ui.el("directory-locate").hidden,false);
  assert.match(ui.el("directory-configured").textContent,/当前使用：默认目录/);
  assert.equal(ui.el("directory-entries").children.length,1);
  assert.equal(ui.el("directory-entries").children[0].children[1].textContent,"visible");
  const reads=api.calls.filter(c=>c.path.startsWith("/v1/workspace/directories?")).length;
  ui.el("directory-show-hidden").checked=true;await ui.el("directory-show-hidden").emit("change");
  assert.equal(ui.el("directory-entries").children.length,2);
  assert.equal(api.calls.filter(c=>c.path.startsWith("/v1/workspace/directories?")).length,reads);
  await ui.el("directory-entries").children[1].emit("click");
  assert.equal(ui.el("directory-current").textContent,"visible");
  assert.equal(ui.el("directory-current").title,"/srv/projects/visible");
  await ui.el("directory-root").emit("click");
  assert.equal(ui.el("directory-current").title,"/srv/projects");
  ui.el("directory-path").value="/srv/projects/typed";await ui.el("directory-path").emit("input");
  assert.equal(ui.el("directory-select").disabled,true);
  await ui.el("directory-locate").emit("submit");
  assert.equal(ui.el("directory-current").title,"/srv/projects/typed");
  assert.equal(ui.el("directory-select").disabled,false);
  await ui.el("directory-root").emit("click");
  assert.equal(ui.el("directory-path").value,"/srv/projects");
  await ui.el("directory-cancel").emit("click");
  api.directoryHook=()=>({roots:[{path:"/srv/projects"},{path:"/mnt/shared",unavailable_reason:"directory_permission_denied"}],path:"/srv/projects",entries:[],can_select:true});
  await openComposerDirectory(ui);
  assert.equal(ui.el("directory-roots-field").hidden,false);
  assert.equal(ui.el("directory-roots").children[1].disabled,true);
  assert.equal(ui.el("directory-show-hidden").checked,false);
  assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
});

test("an unavailable assigned directory explains its fallback without replacing the saved setting", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A");
  ws.workspace.member_directories={"member-A":"/missing/project"};
  api.directoryHook=()=>({roots:[{path:"/srv/projects"}],path:"/srv/projects",entries:[],can_select:true,current_directory_error:"directory_not_found"});
  const ui=await launch(api);await openComposerDirectory(ui);
  assert.equal(ui.el("directory-configured").title,"/missing/project");
  assert.match(ui.el("directory-configured").textContent,/指定目录.*project/);
  assert.match(ui.el("directory-initial-warning").textContent,/目录不存在.*原设置保留/);
  assert.equal(ui.el("directory-path").value,"/srv/projects");
  await ui.el("directory-cancel").emit("click");
  assert.equal(ws.workspace.member_directories["member-A"],"/missing/project");
  assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
});

test("selecting the managed default restores its setting and managed children remain browse only", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A"),dir=ws.members[0].default_directory;
  ws.workspace.member_directories={"member-A":"/srv/current","review-A":"/srv/reviewer"};
  api.directoryHook=q=>({roots:[{path:"/srv/projects"}],path:q.get("path") || dir+"/docs",parent:dir,entries:[],directory_source:"managed",can_select:q.get("path")===dir});
  const ui=await launch(api);await openComposerDirectory(ui);
  assert.equal(ui.el("directory-select").disabled,true);
  assert.match(ui.el("directory-status").textContent,/仅供浏览/);
  await ui.el("directory-select").emit("click");assert.equal(ui.el("directory-dialog").open,true);
  ui.el("directory-path").value=dir;await ui.el("directory-locate").emit("submit");
  assert.equal(ui.el("directory-select").textContent,"使用默认目录");
  assert.equal(ui.el("directory-select").disabled,false);
  await ui.el("directory-select").emit("click");
  assert.equal(ui.el("workspace-select-options").children[0].getAttribute("aria-pressed"),"true");
  assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
  await ui.el("workspace-select-apply").emit("click");
  const sent=api.calls.find(c=>c.path==="/v1/workspace/apply").data;
  assert.equal(sent.target.member_directories,undefined);
});

test("member directories show a compact summary with an expandable exact path and visible sharing notice", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A");
  const path="/srv/projects/"+"long-folder-".repeat(5);
  ws.workspace.member_directories={"member-A":path,"review-A":path};
  const ui=await launch(api);await inspectDirectoryMember(ui);
  assert.equal(ui.el("member-directory-details").open,false);
  assert.equal(ui.el("member-directory-summary").textContent,"指定 · "+path.split("/").at(-1));
  assert.equal(ui.el("member-directory-summary").title,path);
  assert.ok(ui.el("member-directory-path").textContent.endsWith(path));
  assert.equal(ui.el("member-directory-sharing").hidden,false);
  assert.match(ui.el("member-directory-sharing").textContent,/reviewer.*共用/i);
  let copied="";
  ui.window.navigator={clipboard:{writeText:async value=>{copied=value;}}};
  await ui.el("member-directory-copy").emit("click");
  assert.equal(copied,path);
  assert.equal(ui.el("member-directory-feedback").textContent,"路径已复制。");
  ui.el("member-directory-details").open=true;await ui.refresh();
  assert.equal(ui.el("member-directory-details").open,true);
  await inspectDirectoryMember(ui,1);
  assert.equal(ui.el("member-directory-details").open,false);
});

test("member directories remain read only and show saved paths until the composer draft is applied", async () => {
  const api=directoryServer(),ui=await launch(api);
  await inspectDirectoryMember(ui);
  assert.equal(ui.el("member-directory-summary").textContent,"默认目录");
  assert.equal(ui.el("member-directory-summary").title,api.workspaces.get("A").members[0].effective_directory);
  const path=ui.el("member-directory-path").textContent;
  await openComposerDirectory(ui);await ui.el("directory-select").emit("click");
  await ui.refresh();
  assert.equal(ui.el("member-directory-path").textContent,path);
  assert.equal(ui.el("workspace-select-apply").disabled,false);
  await ui.el("workspace-select-apply").emit("click");
  assert.deepEqual(api.workspaces.get("A").workspace.member_directories,{"member-A":"/srv/projects","review-A":"/srv/projects"});
  await ui.refresh();await settle();
  await inspectDirectoryMember(ui);
  assert.match(ui.el("member-directory-path").textContent,/指定目录.*\/srv\/projects/);
  const html=await readFile(new URL("../assets/index.html",import.meta.url),"utf8");
  for(const id of ["member-directory-choose","member-directory-default","member-directory-apply","workspace-directories-default","workspace-directories-apply"])
    assert.equal(html.includes(`id="${id}"`),false,id);
  assert.match(html,/id="workspace-select-settings"[^>]*>仓库设置/);
});

test("directory drafts survive polling and replace all member paths only after explicit conflict refresh", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A"),ui=await launch(api);
  await openComposerDirectory(ui);await ui.el("directory-select").emit("click");
  await ui.refresh();assert.equal(ui.el("workspace-select-apply").disabled,false);
  ws.workspace_version++;ws.workspace.member_directories={"review-A":"/srv/other-tab"};await ui.refresh();
  assert.match(ui.el("workspace-select-feedback").textContent,/配置版本已变化.*草稿已保留/);
  assert.equal(ui.el("workspace-select-apply").disabled,true);
  await ui.el("workspace-select-refresh").emit("click");
  assert.equal(ui.el("workspace-select-apply").hidden,true);
  assert.equal(ui.el("workspace-label").textContent,"成员目录不同");
  await openComposerDirectory(ui);await ui.el("directory-select").emit("click");
  await ui.el("workspace-select-apply").emit("click");
  const sent=api.calls.find(c=>c.path==="/v1/workspace/apply").data;
  assert.equal(sent.expected_version,2);
  assert.deepEqual(sent.target.member_directories,{"member-A":"/srv/projects","review-A":"/srv/projects"});
});

test("directory browser ignores superseded navigation, closed dialogs, changed members and Room responses", async () => {
  const api=directoryServer(),ui=await launch(api);await inspectDirectoryMember(ui);
  let release;api.directoryHook=()=>new Promise(resolve=>{release=resolve;});
  const first=openComposerDirectory(ui);await settle();
  const late=()=>release({roots:[],path:"/late",entries:[],can_select:true});
  await ui.el("directory-cancel").emit("click");api.directoryHook=null;
  await openComposerDirectory(ui);late();await first;
  assert.equal(ui.el("directory-path").value,"/srv/projects");
  api.directoryHook=()=>new Promise(resolve=>{release=resolve;});
  ui.el("directory-path").value="/slow";const slow=ui.el("directory-locate").emit("submit");await settle();
  api.directoryHook=null;ui.el("directory-path").value="/srv/projects/fast";await ui.el("directory-locate").emit("submit");late();await slow;
  assert.equal(ui.el("directory-path").value,"/srv/projects/fast");
  await ui.el("directory-cancel").emit("click");
  api.directoryHook=()=>new Promise(resolve=>{release=resolve;});
  const member=openComposerDirectory(ui);await settle();api.workspaces.get("A").members.shift();await ui.refresh();late();await member;
  assert.equal(ui.el("directory-dialog").open,false);
  const room=openComposerDirectory(ui);await settle();await ui.select("B");late();await room;
  assert.equal(ui.el("directory-dialog").open,false);
  assert.equal(api.calls.filter(c=>c.path==="/v1/workspace/apply").length,0);
});

test("composer restores multiple unavailable directories without applying repository form drafts", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A");ws.workspace.member_directories={"member-A":"/lost/a","review-A":"/lost/b"};ws.directory_error="directory_not_found";
  const ui=await launch(api);await openWorkspaceSettings(ui);
  ui.el("workspace-repository").checked=true;await ui.el("workspace-repository").emit("change");ui.el("workspace-repo-url").value="https://gitlab.invalid/group/project.git";
  await ui.el("close-workspace").emit("click");await ui.el("workspace-trigger").emit("click");
  assert.match(ui.el("workspace-select-feedback").textContent,/不存在/);
  await ui.el("workspace-select-options").children[0].emit("click");
  await ui.el("workspace-select-apply").emit("click");
  const sent=api.calls.find(c=>c.path==="/v1/workspace/apply").data;
  assert.deepEqual(sent.target,{root:"workspaces"});assert.equal(sent.expected_version,1);
});

test("unavailable roots and directory admission errors preserve repair controls without an unconfirmed operation", async () => {
  const api=directoryServer(),ui=await launch(api);
  api.directoryHook=()=>({roots:[],entries:[],path:"",can_select:false,unavailable_reason:"directory_selection_disabled"});
  await openComposerDirectory(ui);
  assert.equal(ui.el("directory-select").disabled,true);assert.match(ui.el("directory-status").textContent,/关闭.*恢复默认/);
  await ui.el("directory-cancel").emit("click");api.directoryHook=null;
  await openComposerDirectory(ui);await ui.el("directory-select").emit("click");
  api.directoryApplyHook=path=>{if(path==="/v1/workspace/apply")throw Object.assign(Error("rejected"),{code:"directory_not_found"});};
  await ui.el("workspace-select-apply").emit("click");
  assert.match(ui.el("workspace-select-feedback").textContent,/目录不存在/);
  assert.equal(ui.el("workspace-select-apply").disabled,false);
  assert.equal(ui.el("workspace-select-options").children[0].disabled,false);
});

test("an unavailable external directory can be repaired in the selected Room without a live service", async () => {
  const api=workspaceServer(),failed=api.catalog.rooms[1],ws=api.workspaces.get("B");
  delete failed.service;failed.runtime_status="failed";failed.runtime_error="directory_not_found";
  ws.workspace.member_directories={"member-B":"/missing/project"};ws.directory_error="directory_not_found";
  api.hook=(path,data)=>{
    if(path==="/v1/read" && data.room_id==="B") {
      assert.equal(data.service_epoch,"manager");
      return {messages:[message(1,"保留的房间历史")],snapshot_seq:1,has_more:false};
    }
  };
  const ui=await launch(api);await ui.select("B");
  assert.equal(ui.el("room-name").textContent,"B");
  assert.equal(ui.el("send").disabled,true);
  assert.match(ui.el("connection").textContent,/可查看历史并修复/);
  assert.ok(ui.el("messages").children.some(el=>el.id==="message-1"));
  assert.equal(api.calls.filter(c=>c.path==="/v1/rooms/open").length,0);
  assert.equal(ui.el("workspace-shortcut").hidden,false);
  assert.equal(ui.el("compose-more").disabled,false);
  await ui.el("compose-more").emit("click");
  assert.equal(ui.el("compose-menu").open,true);
  assert.equal(ui.el("plan-tasks").disabled,true);
  await ui.el("workspace-trigger").emit("click");
  assert.equal(ui.el("compose-menu").open,false);
  assert.equal(ui.el("workspace-select-options").children[0].disabled,false);
  await ui.el("workspace-select-options").children[0].emit("click");
  await ui.el("workspace-select-apply").emit("click");
  const sent=api.calls.find(c=>c.path==="/v1/workspace/apply").data;
  assert.equal(sent.room_id,"B");assert.equal(sent.room_instance,"instance-B");
  assert.deepEqual(sent.target,{root:"workspaces"});
  assert.equal(api.calls.some(c=>c.path==="/v1/send" || c.path==="/v1/member/run"),false);
});

test("a directory failure discovered while opening keeps the failed Room repairable", async () => {
  const api=workspaceServer(),failed=api.catalog.rooms[1];delete failed.service;failed.runtime_status="closed";
  api.hook=(path,data)=>path==="/v1/rooms/open" ? {...data,status:"failed",error:"directory_permission_denied"} : undefined;
  const ui=await launch(api);await ui.select("B");
  assert.equal(ui.el("room-name").textContent,"B");
  await openWorkspaceSettings(ui);
  assert.equal(ui.el("workspace-dialog").open,true);
  assert.ok(api.calls.some(c=>c.path.startsWith("/v1/workspace?") && new URL(c.path,"http://fixture").searchParams.get("room_id")==="B"));
});

test("initial directory loading preserves path input and an old close event cannot dismiss a reopened picker", async () => {
  const api=directoryServer(),ui=await launch(api);await inspectDirectoryMember(ui);
  let release;api.directoryHook=()=>new Promise(resolve=>{release=resolve;});
  const opening=openComposerDirectory(ui);await settle();
  ui.el("directory-path").focus();ui.el("directory-path").value="/srv/projects/manual";await ui.el("directory-path").emit("input");
  release({roots:[{path:"/srv/projects"}],path:"/srv/projects",entries:[],can_select:true});await opening;
  assert.equal(ui.el("directory-path").value,"/srv/projects/manual");
  await ui.el("directory-cancel").emit("click");api.directoryHook=null;
  await openComposerDirectory(ui);await ui.el("directory-dialog").emit("close");
  assert.equal(ui.el("directory-dialog").open,true);
  await ui.el("directory-select").emit("click");
  assert.equal(ui.el("workspace-select-apply").hidden,false);
});

test("legacy mixed directories remain unchanged until an explicit group selection", async () => {
  for(const overrides of [{"member-A":"/srv/one"},{"member-A":"/srv/one","review-A":"/srv/two"}]) {
    const api=directoryServer(),ws=api.workspaces.get("A");ws.workspace.member_directories=structuredClone(overrides);
    const ui=await launch(api);
    assert.equal(ui.el("workspace-label").textContent,"成员目录不同");
    await ui.el("workspace-trigger").emit("click");
    assert.match(ui.el("workspace-select-scope").textContent,/成员目录不同/);
    assert.equal(ui.el("workspace-select-apply").hidden,true);
    assert.ok(ui.el("workspace-select-options").children.every(el=>el.getAttribute("aria-pressed")==="false"));
    await ui.el("workspace-select-close").emit("click");await ui.refresh();
    assert.deepEqual(ws.workspace.member_directories,overrides);
    assert.equal(api.calls.some(c=>c.path==="/v1/workspace/apply"),false);
    await ui.el("workspace-trigger").emit("click");
    await ui.el("workspace-select-options").children.find(el=>el.dataset.path==="/srv/one").emit("click");
    await ui.el("workspace-select-apply").emit("click");
    assert.deepEqual(ws.workspace.member_directories,{"member-A":"/srv/one","review-A":"/srv/one"});
    assert.equal(ui.el("workspace-label").textContent,"共用：one");
  }
});

test("direct directory selection applies only to the sole agent in the current conversation", async () => {
  const api=directoryServer({direct:true}),other=structuredClone(api.workspaces.get("B")),ui=await launch(api);
  assert.equal(ui.el("workspace-label").textContent,"默认目录");
  await openComposerDirectory(ui);await ui.el("directory-select").emit("click");
  assert.match(ui.el("workspace-select-scope").textContent,/仅用于当前私信/);
  assert.doesNotMatch(ui.el("workspace-select-feedback").textContent,/所有成员共用/);
  await ui.el("workspace-select-apply").emit("click");
  assert.deepEqual(api.workspaces.get("A").workspace.member_directories,{"member-A":"/srv/projects"});
  assert.deepEqual(api.workspaces.get("B"),other);
  assert.equal(ui.el("workspace-label").textContent,"projects");
});

test("parallel group directories explain the constraint and allow only restoring member defaults", async () => {
  const api=directoryServer({scheduling:"parallel"}),ws=api.workspaces.get("A");
  ws.workspace.member_directories={"member-A":"/srv/one","review-A":"/srv/two"};
  const ui=await launch(api);await ui.el("workspace-trigger").emit("click");
  assert.equal(ui.el("workspace-select-parallel").hidden,false);
  assert.match(await readFile(new URL("../assets/index.html",import.meta.url),"utf8"),/共用目录需要串行/);
  assert.equal(ui.el("workspace-select-browse").disabled,true);
  assert.ok(ui.el("workspace-select-options").children.slice(1).every(el=>el.disabled));
  await ui.el("workspace-select-browse").emit("click");
  assert.equal(ui.el("directory-dialog").open,false);
  await ui.el("workspace-select-options").children[0].emit("click");
  await ui.el("workspace-select-apply").emit("click");
  assert.equal(ws.workspace.member_directories,undefined);
  assert.equal(ws.scheduling,"parallel");
});

test("failed directory operations can be retried from the composer using the original receipt", async () => {
  const api=directoryServer(),ws=api.workspaces.get("A");
  ws.operation={operation_id:"f".repeat(32),status:"failed",phase:"sessions",target:{root:"workspaces",member_directories:{"member-A":"/srv/one","review-A":"/srv/one"}}};
  const ui=await launch(api);await ui.el("workspace-trigger").emit("click");
  assert.equal(ui.el("workspace-select-retry").hidden,false);
  await ui.el("workspace-select-retry").emit("click");
  assert.equal(api.calls.filter(c=>c.path==="/v1/workspace/apply").length,0);
  const retry=api.calls.find(c=>c.path==="/v1/workspace/retry");
  assert.equal(retry.data.operation_id,"f".repeat(32));
  assert.equal(retry.data.target,undefined);
});

test("capability snapshots select onboarding independently of existing accounts and preserve the declared request", async()=>{
 const api=server([{...makeRoom("A"),is_direct:true}]);api.history.set("A",[]);
 api.platformGuidance=[{provider:"sample",label:"Sample",summary:"Selected external capability",allowed:true,onboarding:{label:"Connect Sample",request:"Please connect Sample for this member"}},
  {provider:"gitlab",label:"GitLab",summary:"Compiled but unavailable",allowed:false,reason:"Deployment restriction"},
  {provider:"read-only",label:"Read only",summary:"No onboarding path",allowed:true}];
 const ui=await launch(api);
 assert.equal(ui.el("onboard-lark"),undefined);assert.equal(ui.el("onboard-gitlab"),undefined);assert.equal(ui.el("onboard-read-only"),undefined);
 assert.equal(ui.el("platform-suggestion-actions").children.length,1);
 const oldButton=ui.el("onboard-sample");
 assert.equal(oldButton.textContent,"Connect Sample");
 assert.match(ui.el("platform-suggestions-hint").textContent,/Selected external capability/);
 await oldButton.emit("click");await settle();
 assert.equal(api.calls.find(c=>c.path==="/v1/send").data.text,"Please connect Sample for this member");
 api.platformGuidance=[];await ui.refresh();
 assert.equal(ui.el("platform-suggestions").hidden,true);
 const sends=api.calls.filter(c=>c.path==="/v1/send").length;
 await oldButton.emit("click");await settle();
 assert.equal(api.calls.filter(c=>c.path==="/v1/send").length,sends,"removed capability cannot send via a detached handler");
});

for(const snapshot of [undefined,[]])test(`unknown or empty capability snapshot provides no onboarding (${snapshot===undefined ? "unknown" : "empty"})`,async()=>{
 const api=server([{...makeRoom("A"),is_direct:true}]);api.history.set("A",[]);
 api.hook=path=>path==="/v1/ui" ? {managed:true,...(snapshot===undefined ? {} : {platform_guidance:snapshot})} : undefined;
 const ui=await launch(api);
 assert.equal(ui.el("platform-suggestion-actions").children.length,0);
 assert.equal(ui.el("platform-suggestions").hidden,true);
 assert.equal(api.calls.some(c=>c.path==="/v1/send"),false);
});

test("idle retained work exposes an exact stop target while paused and keeps active stop separate", async () => {
  const api = server([makeRoom("A")]);
  const member = {agent_id:"reviewer",membership_id:"generation-reviewer",status:"paused",runner:{profile:"runtime"},
    execution:{active:false,paused:true,work_continuation:{work_id:"saved-work",revision:9,state:"blocked",reason:"paused"},agent:{turn_number:3,turn:{status:"failed"}}}};
  api.hook = (path,data) => {
    if(path === "/v1/member/list") return {members:[structuredClone(member)]};
    if(path === "/v1/member/activity") return {member:structuredClone(member)};
    if(path === "/v1/member/cancel") {
      assert.equal(data.work_id,"saved-work");assert.equal(data.expected_revision,9);
      assert.equal(data.execution_id,undefined);assert.equal(data.membership_id,member.membership_id);
      delete member.execution.work_continuation;
      return structuredClone(member.execution);
    }
  };
  const ui=await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
  const actions=ui.el("agent-actions"), more=actions.children.find(button=>button.className === "icon-button member-work-more");
  const menu=actions.children.find(el=>el.id === "agent-work-menu"), stop=menu.children[0];
  assert.equal(actions.children.some(button=>button.textContent === "停止本次处理"),false);
  assert.equal(menu.hidden,true);assert.equal(more.getAttribute("aria-label"),"更多操作 reviewer");
  await more.emit("click");assert.equal(menu.hidden,false);assert.equal(more.getAttribute("aria-expanded"),"true");
  await menu.emit("keydown",{key:"Escape"});assert.equal(menu.hidden,true);
  await more.emit("keydown",{key:"ArrowDown"});assert.equal(menu.hidden,false);
  assert.ok(stop);assert.equal(stop.disabled,false);assert.equal(stop.getAttribute("aria-label"),"停止本次处理 reviewer");
  assert.equal(ui.el("agent-recovery-actions").children.some(button=>button.textContent === "停止本次处理"),false);
  await stop.emit("click");await settle();
  assert.equal(api.calls.filter(call=>call.path === "/v1/member/cancel").length,1);
  assert.equal(menu.hidden,true);
  assert.equal(ui.el("agent-actions").children.some(button=>button.className === "icon-button member-work-more"),false);
  assert.equal(member.execution.paused,true);
  assert.equal(api.calls.some(call=>/^\/v1\/member\/(pause|run)$/.test(call.path)),false);
});

test("exhausted input work exposes finite retry without unread messages", async () => {
  const api=server([makeRoom("A")]);
  const member={agent_id:"reviewer",membership_id:"generation-reviewer",status:"idle",unread_count:0,runner:{profile:"runtime"},
    execution:{active:false,paused:false,work_continuation:{work_id:"saved-work",revision:19,state:"blocked",reason:"work_resume_exhausted",auto_resume_attempts:3},agent:{turn_number:4,turn:{status:"failed"}}}};
  api.hook=(path,data)=>{
    if(path==="/v1/member/list")return {members:[structuredClone(member)]};
    if(path==="/v1/member/activity")return {member:structuredClone(member)};
    if(path==="/v1/member/run"){
      assert.equal(data.agent_id,member.agent_id);
      member.execution.work_continuation={...member.execution.work_continuation,revision:20,state:"pending",reason:"",auto_resume_attempts:0};
      return structuredClone(member.execution);
    }
  };
  const ui=await launch(api);
  await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
  const enable=ui.el("agent-actions").children.find(button=>button.textContent==="启用");
  assert.ok(enable);assert.equal(enable.disabled,false);
  assert.match(ui.el("agent-error").textContent,/自动续办次数已用完/);
  assert.equal(ui.el("agent-actions").children.some(button=>button.textContent==="停止本次处理"),false);
  const menu=ui.el("agent-actions").children.find(el=>el.id==="agent-work-menu");
  assert.ok(menu);assert.equal(menu.hidden,true);assert.equal(menu.children[0].textContent,"停止本次处理");
  await enable.emit("click");await settle();
  assert.equal(api.calls.filter(call=>call.path==="/v1/member/run").length,1);
  assert.equal(api.calls.some(call=>call.path==="/v1/send"),false);
});

for (const status of ["idle", "work_blocked"]) test(`blocked input work shows failure and original diagnostic (${status})`, async () => {
  const api=server([makeRoom("A")]);
  const reason="DSH member paused; inspect backend failure before continuing\nexecution exit status 1";
  const member={agent_id:"reviewer",membership_id:"generation-reviewer",status,unread_count:3,runner:{profile:"runtime"},
    execution:{active:false,paused:false,work_continuation:{work_id:"saved-work",revision:3,state:"blocked",reason},agent:{turn_number:2,turn:{status:"failed",error:reason}}}};
  api.hook=(path,data)=>{
    if(path==="/v1/member/list")return {members:[structuredClone(member)]};
    if(path==="/v1/member/activity")return {member:structuredClone(member)};
    if(path==="/v1/member/run"){
      assert.equal(data.membership_id,member.membership_id);
      assert.equal(data.retry,true);
      return structuredClone(member.execution);
    }
  };
  const ui=await launch(api);
  const row=ui.el("members").children[0];
  assert.equal(row.querySelector(".member-status").textContent,"处理受阻");
  assert.equal(row.querySelector(".member-summary").dataset.state,"error");
  await row.querySelector(".member-summary").emit("click");await settle();
  assert.equal(ui.el("agent-status").textContent,"处理受阻");
  assert.match(ui.el("agent-error").textContent,/处理受阻/);
  assert.equal(ui.el("agent-diagnostics").hidden,false);
  assert.equal(ui.el("agent-diagnostic-error").textContent,reason);
  const retry=ui.el("agent-actions").children.find(button=>button.textContent==="启用");
  assert.ok(retry);await retry.emit("click");await settle();
  assert.equal(api.calls.filter(c=>c.path==="/v1/member/run").length,1);
  assert.equal(api.calls.some(c=>c.path==="/v1/send"),false);
});

test("collaboration deletion shows end settlement before original closing/removing progress", async () => {
  const room = makeRoom("A"), api = server([room, makeRoom("B")]);
  room.collaboration = {source:{room_id:"B",room_instance:"instance-B"}};
  let complete;
  api.hook = path => path === "/v1/rooms/delete" ? new Promise(resolve => { complete = resolve; }) : undefined;
  const ui = await launch(api);
  let confirmation;
  api.confirm = text => { confirmation=text; return true; };
  await ui.delete("A");
  assert.match(confirmation,/删除协作房间「A」/);
  assert.match(confirmation,/先结束协作、结清责任/);
  assert.match(confirmation,/远端任务和外部目录不会被删除/);
  assert.match(confirmation,/仅保留必要的删除记录/);
  assert.match(ui.el("delete-title").textContent,/正在结束协作/);
  assert.match(ui.el("delete-message").textContent,/释放责任/);
  room.deletion={operation_id:"delete-a",end_pending:true,end_done:false};
  room.busy=true;
  await ui.refresh();
  assert.equal(room.status,"ready");
  assert.match(ui.el("delete-message").textContent,/结清执行/);
  room.status="deleting";room.deletion_phase="closing";
  complete(structuredClone(room));await settle();await ui.refresh();
  assert.match(ui.el("delete-message").textContent,/等待会话结束并删除/);
  room.deletion_phase="removing";await ui.refresh();
  assert.equal(ui.el("delete-message").textContent,"正在删除房间数据…");
  assert.equal(api.calls.filter(call=>call.path==="/v1/rooms/delete").length,1);
});

test("ended collaboration keeps deletion retry reachable after catalog capacity rejection and reload", async () => {
  const room=makeRoom("A"),api=server([room,makeRoom("B")]);
  room.collaboration={source:{room_id:"B",room_instance:"instance-B"}};
  room.deletion={operation_id:"delete-a",end_pending:false,end_done:true,blocker:"deletion_not_submitted"};
  const ui=await launch(api);
  // Saved control intent alone makes the existing entry open the delete dialog.
  assert.equal(api.calls.some(call=>call.path==="/v1/rooms/delete"),false);
  await ui.select("A");
  assert.equal(ui.el("delete-dialog").dataset.phase,"failed");
  assert.match(ui.el("delete-message").textContent,/协作已结束，删除尚未受理/);
  assert.equal(ui.el("delete-submit").textContent,"重试删除");
  await ui.el("delete-submit").emit("click");await settle();
  assert.equal(api.calls.filter(call=>call.path==="/v1/rooms/delete").length,1);
  assert.deepEqual(api.catalog.rooms.map(room=>room.name),["B"]);
});


test("Room receipt click selects the exact existing Room and preserves the source draft",async()=>{
  const source=makeRoom("Source"),target={...makeRoom("Collaboration"),room_instance:"b".repeat(32)},api=server([source,target]);
  const ui=await launch(api);await ui.draft("尚未发送");
  const messageNode=ui.el("messages").children.find(el=>el.id==="message-1");
  const options=messageNode.querySelector(".message-text").markdownOptions;
  options.openRoom({room_id:target.room_id,room_instance:target.room_instance});await settle();
  assert.equal(ui.el("room-name").textContent,"Collaboration");
  await ui.select("Source");assert.equal(ui.el("message-input").value,"尚未发送");
  const before=api.calls.filter(c=>c.data && c.path!=="/v1/human/read").length;
  options.openRoom({room_id:target.room_id,room_instance:"c".repeat(32)});await settle();
  assert.equal(ui.el("room-name").textContent,"Source");assert.equal(ui.el("room-link-error").hidden,false);
  assert.equal(api.calls.filter(c=>c.data && c.path!=="/v1/human/read").length,before);
});

test("Room entry link overrides saved selection, consumes the fragment and uses normal lazy open",async()=>{
  const source=makeRoom("Source"),target={...makeRoom("Collaboration"),room_instance:"b".repeat(32)},api=server([source,target]);
  delete target.service;target.runtime_status="closed";
  const path="/s/"+"a".repeat(32)+"/",route=`#room/${target.room_id}/${target.room_instance}`;
  const ui=await launch(api,new Map([["teamx.selected-room",JSON.stringify(source)]]),{beforeStart({window}){
    window.location={pathname:path,search:"",hash:route};window.history={replaceState(_s,_t,url){assert.equal(url,path);window.location.hash="";}};
  }});
  assert.equal(ui.el("room-name").textContent,"Collaboration");assert.equal(ui.window.location.hash,"");
  assert.equal(api.opens.size,1,JSON.stringify([...api.opens.values()]));
  const writes=api.calls.filter(c=>c.path==="/v1/rooms/open" && c.data);
  assert.equal(writes.length,1);assert.equal(writes[0].data.room_instance,target.room_instance);
  await ui.select("Source");await ui.refresh();assert.equal(ui.el("room-name").textContent,"Source");
  ui.window.location.hash=route;await ui.window.emit("hashchange");await settle();
  assert.equal(ui.el("room-name").textContent,"Collaboration");assert.equal(api.opens.size,1);
});

test("browser retry is a single task-bound request, preserves the draft and expires on newer messages", async () => {
  const api = server([{...makeRoom("A"),is_direct:true}]);
  const member = {agent_id:"reviewer",membership_id:"generation-reviewer",status:"idle",runner:{profile:"runtime"}};
  const closed = seq => ({...message(seq,"浏览器授权未完成"),type:"event",author:{kind:"system",id:"computer"},
    event:{event_type:"browser_authorization_closed",event_id:"card-"+seq,source_seq:1,browser_membership_id:member.membership_id}});
  const human = {kind:"human",id:"tester"};
  const history = [{...message(1,"查天气"),author:human},closed(2)];
  api.history.set("A",history);
  let release;
  api.hook = (path,data) => {
    if (path === "/v1/member/list") return {members:[member],latest_seq:history.length};
    if (path === "/v1/send") return new Promise(resolve => {
      release = () => {
        history.push({...message(3,"请重新申请浏览器授权。"),author:human,reply_to:1,client_message_id:"retry-card-2"});
        resolve({seq:3});
      };
    });
  };
  const ui = await launch(api);
  const event = ui.el("messages").children.find(c => c.id === "message-2");
  assert.equal(event.className,"room-event");
  assert.equal(event.textContent,"浏览器授权未完成");
  const button = () => event.querySelectorAll("button")[0];
  assert.equal(button().textContent,"重新申请授权");
  await ui.draft("保留草稿");
  assert.equal(button().hidden,false);
  assert.equal(button().disabled,false);
  const pending = button().emit("click");
  await button().emit("click");
  assert.equal(button().textContent,"正在申请…");
  const sends = api.calls.filter(c=>c.path==="/v1/send");
  assert.equal(sends.length,1);
  assert.equal(sends[0].data.browser_retry_seq,2);
  assert.equal(sends[0].data.text,undefined);
  release(); await pending; await settle();
  assert.equal(ui.el("message-input").value,"保留草稿");
  assert.equal(button(),undefined);
  history.push(closed(4)); await ui.refresh();
  const latest = ui.el("messages").children.find(c => c.id === "message-4");
  assert.equal(latest.querySelectorAll("button")[0].hidden,false);
  assert.equal(button(),undefined);
  history.push({...message(5,"其他任务"),author:human}); await ui.refresh();
  assert.equal(latest.querySelectorAll("button").length,0);
});

test("browser retry reconciles lost receipts and stays in its original conversation", async () => {
  const api = server([{...makeRoom("A"),is_direct:true},makeRoom("B")]);
  const human = {kind:"human",id:"tester"};
  const member = {agent_id:"reviewer",membership_id:"generation-reviewer",status:"idle",runner:{profile:"runtime"}};
  const card = {...message(2,"浏览器授权未完成"),type:"event",author:{kind:"system",id:"computer"},
    event:{event_type:"browser_authorization_closed",event_id:"first",source_seq:1,browser_membership_id:member.membership_id}};
  const history = [{...message(1,"查天气"),author:human},card];
  api.history.set("A",history);
  let release;
  api.hook = (path,data) => {
    if (data?.room_id !== "A") return;
    if (path === "/v1/member/list") return {members:[member],latest_seq:history.length};
    if (path === "/v1/send") return new Promise((_,reject) => {
      release = () => {
        history.push({...message(3,"请重新申请浏览器授权。"),author:human,reply_to:1,client_message_id:"retry-first"});
        reject(new Error("lost receipt"));
      };
    });
  };
  const ui = await launch(api);
  await ui.select("A");
  const retry = () => ui.el("messages").children.find(c => c.id === "message-2")?.querySelectorAll("button")[0];
  const button = retry();
  const pending = button.emit("click");
  await ui.select("B");
  release(); await pending; await settle();
  assert.equal(retry(),undefined);
  await ui.select("A"); await ui.refresh();
  assert.equal(retry(),undefined);
  assert.deepEqual(api.calls.filter(c=>c.path==="/v1/send").map(c=>c.data.room_id),["A"]);
});

test("assistant rooms confirm destination, bind removal to the live member and discard stale invitations", async () => {
  const group = {...makeRoom("Room"),team_id:"",roster_version:1}, other = makeRoom("Team");
  const dm={...makeRoom("Bob","dm"),is_direct:true,avatar:{color:"rose",icon:"cloud"}};
  const api = server([group,other,dm]);
  const source = {room_id:"dm",room_instance:dm.room_instance,agent_id:"assistant",membership_id:"private",revision:"saved"};
  const members = [{agent_id:"first",membership_id:"original",runner:{profile:"runtime"},status:"idle"}];
  api.hook = (path,data) => {
    if (path === "/v1/member/list") return {members:structuredClone(members)};
    if (path === "/v1/rooms/assistants") return [{name:"Bob",destination:"Mac · Codex · OpenAI",source:{...source},remote:true}];
    if (path === "/v1/rooms/members") {
      assert.equal(data.service_epoch,group.service.service_epoch);
      assert.equal(data.roster_version,group.roster_version++);
      if (data.invite) {
        assert.deepEqual(data.invite,source);
        members.push({agent_id:"bob",membership_id:"fresh",runner:{profile:"runtime"},status:"idle"});
      } else {
        assert.deepEqual(data.remove,{agent_id:"bob",membership_id:"fresh"});
        members.pop();
      }
      return {};
    }
  };
  const ui = await launch(api);
  assert.equal(ui.el("toggle-add").hidden,false);
  await ui.el("toggle-add").emit("click");
  assert.ok(ui.el("invite-submit").disabled);
  const candidate=()=>ui.el("invite-assistant").children[0].children[0];
  assert.equal(candidate().type,"radio");
  assert.equal(ui.el("invite-assistant").children[0].children[1].dataset.avatarTone,"rose");
  candidate().checked=true;await candidate().emit("change");
  const destination=ui.el("invite-destination").textContent;
  assert.match(destination,/加入后.*Mac.*OpenAI.*文本/);
  const original=api.hook;
  let release;
  api.hook=(path,data)=>path==="/v1/rooms/assistants" ? new Promise(resolve=>release=()=>resolve(original(path,data))) : original(path,data);
  const refresh=ui.el("invite-refresh").emit("click");await settle();
  assert.equal(ui.el("invite-destination").textContent,destination);
  assert.ok(ui.el("invite-submit").disabled);
  release();await refresh;api.hook=original;
  assert.equal(candidate().checked,true);
  assert.equal(ui.el("invite-submit").disabled,false);
  source.revision="changed";
  await ui.el("invite-refresh").emit("click");
  assert.equal(candidate().checked,false);
  assert.match(ui.el("roster-feedback").textContent,/重新选择/);
  assert.equal(ui.el("invite-destination").textContent,"");
  assert.ok(ui.el("invite-submit").disabled);
  candidate().checked=true;await candidate().emit("change");
  api.hook=(path,data)=>{
    if(path==="/v1/rooms/members")throw Object.assign(Error("设备已解除绑定，未邀请。"),{code:"conflict",field:"invite"});
    return original(path,data);
  };
  await ui.el("invite-form").emit("submit");await settle();
  assert.match(ui.el("roster-feedback").textContent,/解除绑定.*刷新/);
  assert.ok(!ui.el("invite-form").hidden && ui.el("invite-submit").disabled);
  api.hook=original;
  await ui.el("invite-refresh").emit("click");
  assert.equal(candidate().checked,false);
  candidate().checked=true;await candidate().emit("change");
  await ui.el("invite-form").emit("submit");await settle();
  assert.equal(members.length,2);
  await ui.el("members").children[1].querySelector(".member-summary").emit("click");
  assert.equal(ui.el("remove-assistant").hidden,false);
  api.confirm = () => false;await ui.el("remove-assistant").emit("click");
  assert.equal(members.length,2);
  api.confirm = () => true;await ui.el("remove-assistant").emit("click");await settle();
  assert.equal(members.length,1);
  await ui.el("toggle-add").emit("click");
  await ui.select("Team");
  assert.ok(ui.el("toggle-add").hidden && ui.el("invite-form").hidden);
  assert.equal(api.calls.filter(c=>c.path==="/v1/rooms/members").length,3);
});
