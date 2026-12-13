import { test } from "node:test";
import assert from "node:assert/strict";
import { launch, settle } from "./web_app_harness.mjs";
import { fixture } from "./web_member_platform_fixture.mjs";

const kinds = ["files", "calendar", "environment", "settings"];
const shortcuts = ["conversation-files", "conversation-calendar", "conversation-environment", "conversation-details"];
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

test("all available conversation tools start pinned and share the existing settings icon", async () => {
  const api = toolFixture(), ui = await launch(api);
  assert.deepEqual(shown(ui), shortcuts);
  const geometry = id => ui.el(id).children[0].children[0].getAttribute("d");
  assert.equal(geometry("conversation-details"), geometry("open-settings"));
  assert.equal(geometry("conversation-open-details"), geometry("open-settings"));
  await menu(ui);
  const calls = api.calls.length;
  for (const kind of kinds) {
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
  await menu(ui); await pin(ui, "files"); await pin(ui, "settings");
  const reloaded = await launch(api, new Map(), {localStorage:storage});
  assert.deepEqual(shown(reloaded), ["conversation-calendar", "conversation-environment"]);
  api.operator = "another-user"; await reloaded.refresh();
  assert.deepEqual(shown(reloaded), shortcuts);
  api.operator = "tester"; await reloaded.refresh();
  assert.deepEqual(shown(reloaded), ["conversation-calendar", "conversation-environment"]);
  const key = [...storage.values.keys()][0];
  storage.values.set(key, '{"files":"false","calendar":false,"settings":null}');
  await reloaded.window.emit("storage", {key});
  assert.deepEqual(shown(reloaded), ["conversation-files", "conversation-environment", "conversation-details"]);
  storage.values.set(key, "malformed"); await reloaded.window.emit("storage", {key});
  assert.deepEqual(shown(reloaded), shortcuts);
});

test("phone menus open unpinned tools and restore desktop preferences after resizing", async () => {
  const ui = await launch(toolFixture());
  await menu(ui); await pin(ui, "calendar");
  ui.window.innerWidth = 320; await ui.window.emit("resize");
  assert.deepEqual(shown(ui), []);
  for (const kind of kinds) assert.equal(ui.el(`conversation-pin-${kind}`).hidden, true);
  await menu(ui); await ui.el("conversation-open-calendar").emit("click"); await settle();
  assert.equal(ui.el("calendar-page").hidden, false);
  assert.equal(ui.el("conversation-menu").hidden, true);
  await ui.el("calendar-close").emit("click");
  assert.equal(ui.document.activeElement, ui.el("room-menu-label"));
  ui.window.innerWidth = 1440; await ui.window.emit("resize");
  assert.deepEqual(shown(ui), ["conversation-files", "conversation-environment", "conversation-details"]);
});

test("calendar availability never overwrites its pin preference and menus support keyboard navigation", async () => {
  const api = toolFixture(), ui = await launch(api);
  api.direct = false; await ui.refresh();
  assert.equal(ui.el("conversation-tool-calendar").hidden, true);
  assert.deepEqual(shown(ui), ["conversation-files", "conversation-environment", "conversation-details"]);
  api.direct = true; await ui.refresh();
  assert.deepEqual(shown(ui), shortcuts);
  await ui.el("room-menu-label").emit("keydown", {key:"ArrowDown"});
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

test("only collaboration Rooms expose task controls; ordinary/private conversations retain natural-language entry and saved pin preferences", async () => {
  const api=toolFixture(), storage=localStorage(), ui=await launch(api,new Map(),{localStorage:storage});
  const hidden=()=>{
    assert.equal(ui.el('collaboration-open').hidden,true);
    assert.equal(ui.el('conversation-tool-collaboration').hidden,true);
    assert.equal(ui.el('collaboration-open').children.length,1,'sync keeps the icon');
  };
  hidden();
  await menu(ui);await ui.el('conversation-menu').emit('keydown',{key:'End'});
  assert.equal(ui.document.activeElement,ui.el('conversation-open-details'));
  api.direct=false;await ui.refresh();
  hidden();
  // A historical pinned preference cannot expose the old launch form.
  const before=api.calls.length;
  await ui.el('collaboration-open').emit('click');await ui.el('conversation-open-collaboration').emit('click');await settle();
  assert.equal(api.calls.slice(before).some(c=>c.path.startsWith('/v1/collaboration/')),false);
  assert.equal(ui.el('collaboration-create-dialog').open,false);
  api.collaboration={source:{room_instance:'source-room'}};await ui.refresh();
  assert.equal(ui.el('collaboration-open').hidden,false);
  assert.equal(ui.el('collaboration-open').getAttribute('aria-label'),'协作');
  assert.equal(ui.el('conversation-open-collaboration').getAttribute('aria-label'),'协作');
  await pin(ui,'collaboration');assert.equal(ui.el('collaboration-open').hidden,true);
  api.direct=true;await ui.refresh();hidden();
  api.direct=false;await ui.refresh();assert.equal(ui.el('collaboration-open').hidden,true);
  await pin(ui,'collaboration');assert.equal(ui.el('collaboration-open').hidden,false);
  api.collaboration=undefined;await ui.refresh();hidden();
  api.collaboration={source:{room_instance:'source-room'}};await ui.refresh();
  assert.equal(ui.el('collaboration-open').hidden,false);
  ui.window.innerWidth=390;await ui.window.emit('resize');await menu(ui);
  assert.equal(ui.el('collaboration-open').hidden,true);
  assert.equal(ui.el('conversation-tool-collaboration').hidden,false);
  assert.equal(ui.el('conversation-pin-collaboration').hidden,true);
  api.direct=true;await ui.refresh();hidden();
  ui.window.innerWidth=390;await ui.window.emit('resize');await menu(ui);hidden();
  const reloaded=await launch(api,new Map(),{localStorage:storage});
  assert.equal(reloaded.el('collaboration-open').hidden,true);
  assert.equal(reloaded.el('conversation-tool-collaboration').hidden,true);
  const calls=api.calls.length;await reloaded.el('collaboration-open').emit('click');await settle();
  assert.equal(api.calls.slice(calls).some(c=>c.path.startsWith('/v1/collaboration/')),false,'stale activation cannot open the private launch form');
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
 await ui.el('collaboration-open').emit('click');await settle();
 await ui.el('collaboration-topology-tab').emit('click');graph();
 await ui.el('collaboration-open').emit('click');assert.equal(ui.el('collaboration-page').hidden,true);
 assert.equal(ui.el('collaboration-open').getAttribute('aria-expanded'),'false');
 assert.equal(ui.document.activeElement,ui.el('collaboration-open'));
 await menu(ui);await ui.el('conversation-open-collaboration').emit('click');await settle();graph();
 await menu(ui);await ui.el('conversation-open-collaboration').emit('click');
 assert.equal(ui.el('collaboration-page').hidden,true);assert.equal(ui.document.activeElement,ui.el('room-menu-label'));
 api.collaboration=undefined;await ui.refresh();
 api.collaboration={source:{room_instance:'source-room'}};await ui.refresh();
 await ui.el('collaboration-open').emit('click');await settle();graph();
 await ui.el('collaboration-members-tab').emit('click');await ui.el('collaboration-tasks-tab').emit('click');graph();
 const reloaded=await launch(api,session,{localStorage:storage});
 await reloaded.el('collaboration-open').emit('click');await settle();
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
 const icon=ui.el('collaboration-open');
 assert.equal(icon.dataset.pending,'1');assert.equal(icon.title,'协作 · 1 项待处理');
 await pin(ui,'collaboration');await menu(ui);
 assert.equal(ui.el('conversation-open-collaboration').getAttribute('aria-label'),icon.title);
 await ui.el('conversation-open-collaboration').emit('click');await settle();
 assert.equal(icon.dataset.pending,'1');
 ui.el('collaboration-filter').value='mine';
 await ui.el('collaboration-filter').emit('change');
 assert.equal(ui.el('collaboration-filter').value,'mine');
 pending=false;await ui.refresh();await settle();
 assert.equal(icon.dataset.pending,'');assert.equal(icon.title,'协作');
 assert.equal(ui.el('conversation-open-collaboration').getAttribute('aria-label'),'协作');
});
