import { test } from "node:test";
import assert from "node:assert/strict";
import { launch, settle } from "./web_app_harness.mjs";
import { fixture } from "./web_member_platform_fixture.mjs";

const kinds = ["tasks", "files", "calendar", "environment", "settings"];
const shortcuts = ["conversation-tasks", "conversation-files", "conversation-calendar", "conversation-environment", "conversation-details"];
const defaults = ["conversation-files", "conversation-details"];
function toolFixture() {
  const api = fixture(), request = api.request.bind(api);
  api.members.splice(1); api.direct = true; api.operator = "tester";
  api.request = async (path, ...args) => {
    const result = await request(path, ...args);
    if (path === "/v1/rooms") { result.rooms[0].is_direct = api.direct; result.rooms[0].collaboration = api.collaboration; result.operator = api.operator; }
    return result;
  };
  api.hook = path => path === "/v1/calendar/list" ? {revision:1,time_zone:"Asia/Shanghai",tasks:[],occurrences:[],days:[]} : undefined;
  return api;
}
function localStorage() {
  const values = new Map();
  return { values, getItem:key=>values.get(key)||null, setItem:(key,value)=>values.set(key,value) };
}
const pin = (ui, kind) => ui.el(`conversation-pin-${kind}`).emit("click");
const menu = ui => ui.el("room-menu-label").emit("click");
const shown = ui => shortcuts.filter(id => !ui.el(id).hidden);

test("files and settings start pinned and share the existing settings icon", async () => {
  const api = toolFixture(), ui = await launch(api);
  assert.deepEqual(shown(ui), defaults);
  const geometry = id => ui.el(id).children[0].children[0].getAttribute("d");
  assert.equal(geometry("conversation-details"), geometry("open-settings"));
  assert.equal(geometry("conversation-open-details"), geometry("open-settings"));
  await menu(ui);
  const calls = api.calls.length;
  for (const kind of kinds) {
    if (!["files","settings"].includes(kind)) {
      await pin(ui, kind);
      assert.equal(ui.el(`conversation-pin-${kind}`).getAttribute("aria-checked"), "true");
    }
    await pin(ui, kind);
    assert.equal(ui.el("conversation-menu").hidden, false);
    assert.equal(ui.el(`conversation-pin-${kind}`).getAttribute("aria-checked"), "false");
    assert.equal(ui.el(`conversation-tool-${kind}`).hidden, false);
  }
  assert.deepEqual(shown(ui), []);
  assert.equal(api.calls.length, calls, "pinning does not open panels or mutate the service");
  assert.equal(ui.el("calendar-page").hidden, true);
  assert.equal(ui.el("files-page").hidden, true);
});

test("pin preferences survive reload, remain scoped to the account and tolerate malformed values", async () => {
  const api = toolFixture(), storage = localStorage();
  const ui = await launch(api, new Map(), {localStorage:storage});
  await menu(ui); await pin(ui, "files"); await pin(ui, "settings"); await pin(ui, "environment");
  const reloaded = await launch(api, new Map(), {localStorage:storage});
  assert.deepEqual(shown(reloaded), ["conversation-environment"]);
  api.operator = "another-user"; await reloaded.refresh();
  assert.deepEqual(shown(reloaded), defaults);
  api.operator = "tester"; await reloaded.refresh();
  assert.deepEqual(shown(reloaded), ["conversation-environment"]);
  const key = [...storage.values.keys()][0];
  storage.values.set(key, '{"files":"false","calendar":false,"settings":null}');
  await reloaded.window.emit("storage", {key});
  assert.deepEqual(shown(reloaded), defaults);
  storage.values.set(key, "malformed"); await reloaded.window.emit("storage", {key});
  assert.deepEqual(shown(reloaded), defaults);
});

test("phone menus open unpinned tools and restore desktop preferences after resizing", async () => {
  const ui = await launch(toolFixture());
  await menu(ui); await pin(ui, "environment");
  ui.window.innerWidth = 320; await ui.window.emit("resize");
  assert.deepEqual(shown(ui), []);
  for (const kind of kinds) assert.equal(ui.el(`conversation-pin-${kind}`).hidden, true);
  await menu(ui); await ui.el("conversation-open-calendar").emit("click"); await settle();
  assert.equal(ui.el("calendar-page").hidden, false);
  assert.equal(ui.el("conversation-menu").hidden, true);
  await ui.el("calendar-close").emit("click");
  assert.equal(ui.document.activeElement, ui.el("room-menu-label"));
  ui.window.innerWidth = 1440; await ui.window.emit("resize");
  assert.deepEqual(shown(ui), ["conversation-files","conversation-environment","conversation-details"]);
});

test("calendar availability never overwrites its pin preference and menus support keyboard navigation", async () => {
  const api = toolFixture(), ui = await launch(api);
  await pin(ui, "calendar");
  api.direct = false; await ui.refresh();
  assert.equal(ui.el("conversation-tool-calendar").hidden, true);
  assert.deepEqual(shown(ui), defaults);
  api.direct = true; await ui.refresh();
  assert.deepEqual(shown(ui), ["conversation-files","conversation-calendar","conversation-details"]);
  await ui.el("room-menu-label").emit("keydown", {key:"ArrowDown"});
  assert.equal(ui.document.activeElement, ui.el("conversation-open-tasks"));
  await ui.el("conversation-menu").emit("keydown", {key:"ArrowDown"});
  assert.equal(ui.document.activeElement, ui.el("conversation-open-files"));
  await ui.el("conversation-menu").emit("keydown", {key:"ArrowDown"});
  assert.equal(ui.document.activeElement, ui.el("conversation-open-calendar"));
  await ui.el("conversation-menu").emit("keydown", {key:"ArrowRight"});
  assert.equal(ui.document.activeElement, ui.el("conversation-pin-calendar"));
  await pin(ui, "calendar");
  assert.equal(ui.el("conversation-menu").hidden, false);
  await ui.el("conversation-menu").emit("keydown", {key:"Escape"});
  assert.equal(ui.document.activeElement, ui.el("room-menu-label"));
  assert.equal(ui.el("conversation-menu").hidden, true);
});

test("blocked browser storage retains pin choices for the current page", async () => {
  const storage = {getItem(){throw Error("blocked");},setItem(){throw Error("blocked");}};
  const ui = await launch(toolFixture(), new Map(), {localStorage:storage});
  await menu(ui); await pin(ui, "files"); await ui.refresh();
  assert.equal(ui.el("conversation-files").hidden, true);
  await pin(ui, "files"); assert.equal(ui.el("conversation-files").hidden, false);
});

test("legacy task pins merge once and unpinning survives a reload", async () => {
  const api = toolFixture(), storage = localStorage();
  const ui = await launch(api, new Map(), {localStorage:storage});
  await pin(ui, "files");
  const [key] = storage.values.keys();
  for (const collaboration of [true, false]) for (const tasks of [true, false]) {
    storage.values.set(key, JSON.stringify({collaboration, tasks, files:false}));
    await ui.window.emit("storage", {key});
    const migrated = JSON.parse(storage.getItem(key));
    assert.equal(Object.hasOwn(migrated, "collaboration"), false);
    assert.equal(migrated.tasks, collaboration || tasks);
    assert.equal(migrated.files, false);
    if (migrated.tasks) await pin(ui, "tasks");
    const fresh = await launch(api, new Map(), {localStorage:storage});
    assert.equal(fresh.el("conversation-tasks").hidden, true);
  }
});

test("tasks follow the selected conversation and keep the same pin across Rooms", async () => {
  const api = toolFixture(), ui = await launch(api);
  await pin(ui, "files"); // Unrelated preferences must not freeze the task default.
  const shortcut = ui.el("conversation-tasks"), action = ui.el("conversation-open-tasks");
  for (const [direct, collaboration, controls] of [
    [true, undefined, "task-sets"], [false, undefined, "task-sets"],
    [false, {}, "collaboration-page"], [true, {}, null],
  ]) {
    Object.assign(api, {direct, collaboration});
    await ui.refresh();
    assert.equal(shortcut.hidden, controls !== "collaboration-page");
    assert.equal(ui.el("conversation-tool-tasks").hidden, !controls);
    if (controls) for (const node of [shortcut, action]) {
      assert.equal(node.getAttribute("aria-controls"), controls);
      assert.equal(node.getAttribute("aria-label"), "任务");
    }
  }
  await action.emit("click");
  assert.equal(ui.el("collaboration-create-dialog").open, false);
  assert.equal(action.getAttribute("aria-expanded"), "false");
  api.direct = false; await ui.refresh();
  await pin(ui, "tasks");
  api.collaboration = undefined; await ui.refresh();
  assert.equal(shortcut.hidden, true);
  assert.equal(ui.el("conversation-tool-tasks").hidden, false);
  assert.equal(action.getAttribute("aria-controls"), "task-sets");
  await pin(ui, "tasks");
  assert.equal(shortcut.hidden, false);
  api.collaboration = {}; await ui.refresh();
  assert.equal(shortcut.hidden, false);
});

test("collaboration shortcut and menu toggle the panel, and the remembered task view always matches its content", async () => {
 const api=toolFixture(),storage=localStorage(),session=new Map();api.direct=false;api.collaboration={source:{room_instance:'source-room'}};
 const previous=api.hook,ref={provider:'scion',instance:'https://example.invalid',scope:'repo',native_id:'2'};
 api.hook=path=>path==='/v1/collaboration/view'?{
  room_id:'R',room_instance:'instance-R',revision:1,status:'prepared',max_parallel_workers:3,
  scope:{root:ref,integration:ref,lead:{membership_id:'member-a'},operation_scope:['publish-task-branch']},
  control:{revision:1,dispatch_enabled:true},presets:[],assignments:[],executions:[],questions:[],messages:[],
  tasks:[{ref,title:'A task',kind:'task',relations:[]}],
  progress:{tasks:[{task_ref:ref,stage:'waiting_dispatch',reasons:[]}],counts:{waiting_dispatch:1},total:1,freshness:{complete:true}},
 }:previous(path);
 const ui=await launch(api,session,{localStorage:storage});
 const graph=()=>{
  assert.equal(ui.el('collaboration-topology-tab').getAttribute('aria-checked'),'true');
  assert.equal(ui.el('collaboration-list').classList.contains('collaboration-topology'),true);
  assert.ok(ui.el('collaboration-list').querySelectorAll('button').some(n=>n.className==='collaboration-graph-open'));
 };
 await ui.el('conversation-tasks').emit('click');await settle();
 await ui.el('collaboration-topology-tab').emit('click');graph();
 await ui.el('conversation-tasks').emit('click');assert.equal(ui.el('collaboration-page').hidden,true);
 assert.equal(ui.el('conversation-tasks').getAttribute('aria-expanded'),'false');
 assert.equal(ui.document.activeElement,ui.el('conversation-tasks'));
 await menu(ui);await ui.el('conversation-open-tasks').emit('click');await settle();graph();
 await menu(ui);await ui.el('conversation-open-tasks').emit('click');
 assert.equal(ui.el('collaboration-page').hidden,true);assert.equal(ui.document.activeElement,ui.el('room-menu-label'));
 api.collaboration=undefined;await ui.refresh();
 api.collaboration={source:{room_instance:'source-room'}};await ui.refresh();
 await ui.el('conversation-tasks').emit('click');await settle();graph();
 await ui.el('collaboration-members-tab').emit('click');await ui.el('collaboration-tasks-tab').emit('click');graph();
 const reloaded=await launch(api,session,{localStorage:storage});
 await reloaded.el('conversation-tasks').emit('click');await settle();
 assert.equal(reloaded.el('collaboration-topology-tab').getAttribute('aria-checked'),'true');
 assert.ok(reloaded.el('collaboration-list').querySelectorAll('button').some(n=>n.className==='collaboration-graph-open'));
});

test('collaboration badge follows pending work, stays in the menu when unpinned and clears on resolution', async()=>{
 const api=toolFixture();api.direct=false;api.collaboration={source:{room_instance:'source-room'}};
 const previous=api.hook,ref={provider:'scion',instance:'https://example.invalid',scope:'repo',native_id:'2'};
 let pending=true;
 api.hook=path=>path==='/v1/collaboration/view'?{
  room_id:'R',room_instance:'instance-R',revision:1,status:'prepared',max_parallel_workers:3,
  scope:{root:ref,integration:ref,lead:{membership_id:'member-a'},operation_scope:[]},
  control:{revision:1,dispatch_enabled:true},presets:[],assignments:[],executions:[],questions:[],messages:[],
  tasks:[{ref,title:'A task',kind:'task',relations:[]}],
  operations:[{assignment_id:'t4',human_id:'tester',needs_human:pending,kind:'final_authorization'},{assignment_id:'t5',human_id:'someone',needs_human:true}],
  progress:{tasks:[{task_ref:ref,assignment_id:'t4',stage:'waiting_dispatch',reasons:[]}],counts:{waiting_dispatch:1},total:1,freshness:{complete:true}},
 }:previous(path);
 const ui=await launch(api);await settle();
 const icon=ui.el('conversation-tasks');
 assert.equal(icon.dataset.pending,'1');assert.equal(icon.getAttribute('aria-label'),'任务 · 1 项待处理');
 await pin(ui,'tasks');await menu(ui);
 assert.equal(ui.el('conversation-open-tasks').getAttribute('aria-label'),icon.getAttribute('aria-label'));
 await ui.el('conversation-open-tasks').emit('click');await settle();
 assert.equal(icon.dataset.pending,'1');
 ui.el('collaboration-filter').value='mine';
 await ui.el('collaboration-filter').emit('change');
 assert.equal(ui.el('collaboration-filter').value,'mine');
 pending=false;await ui.refresh();await settle();
 assert.equal(icon.dataset.pending,'');assert.equal(icon.getAttribute('aria-label'),'任务');
 assert.equal(ui.el('conversation-open-tasks').getAttribute('aria-label'),'任务');
});

test("existing shares can be stopped from a closed Room without selecting it when creation is disabled", async () => {
  const api = toolFixture(), original = api.request.bind(api);
  const room = {room_id:"other", room_instance:"closed", created_at:"2026-01-01T00:00:00Z", status:"ready", name:"报告", runtime_status:"closed",
    share:{revision:4, active:false}};
  api.request = async (path, ...args) => {
    const data = await original(path, ...args);
    if (path === "/v1/rooms") data.rooms.push(room);
    return data;
  };
  const grant = {share_id:"old", title:room.name};
  api.hook = path => {
    if (path === "/v1/rooms/share/state") return {revision:4, grant};
    if (path === "/v1/rooms/share/apply") return {revision:5, action:"stop"};
  };
  const ui = await launch(api);
  await menu(ui);
  assert.equal(ui.el("conversation-tool-share").hidden, true);
  const row = ui.el("room-list").children.find(item => item.children[0].children[0].textContent === room.name);
  await row.children[1].emit("click");
  const manage = ui.el("room-action-share");
  assert.equal(manage.hidden, false);
  await manage.emit("click");
  await settle();
  assert.equal(ui.el("share-dialog").open, true);
  assert.equal(ui.el("share-replace").hidden, true);
  assert.equal(ui.el("share-stop").disabled, false);
  await ui.el("share-stop").emit("click");
  await settle();
  const calls = api.calls.filter(c => c.path.startsWith("/v1/rooms/"));
  assert.deepEqual(calls.map(c => c.path), ["/v1/rooms/share/state","/v1/rooms/share/apply"]);
  const {request_id,...stop} = calls[1].body;
  assert.ok(request_id);
  assert.deepEqual(stop,{service_epoch:"manager", caller:{kind:"human",id:"tester"}, room_id:"other", room_instance:"closed",
    action:"stop", expected_revision:4, share_id:"old"});
});
