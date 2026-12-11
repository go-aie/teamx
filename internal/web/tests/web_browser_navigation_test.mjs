import {test} from "node:test";
import assert from "node:assert/strict";
import {createBrowserNavigation} from "../assets/features/browser-navigation.mjs";
import {installHistory} from "./navigation_history.mjs";
import {settle} from "./web_app_harness.mjs";

function fixture() {
  const handlers = {}, window = {addEventListener(name, fn) {handlers[name] = fn;}, emit(name, event) {return handlers[name]?.(event);}};
  const history = installHistory(window), layers = [];
  let route = "list", scope = "one", blocked = false;
  const removed = new Set(), visits = [];
  const root = id => ({id, conversation:id.startsWith("chat"), valid:() => !removed.has(id), restore() {route = id; visits.push(id);}});
  const navigation = createBrowserNavigation({env:{window}, layers:() => layers, root:() => root(route), home:() => root("list"), scope:() => scope});
  const sync = async () => {navigation.sync(); await settle();};
  const back = async () => {history.back(); await settle();};
  const open = async id => {layers.push({id, close:async () => {await Promise.resolve(); if (!blocked) layers.pop();}}); await sync();};
  return {navigation, history, layers, removed, visits, sync, back, open,
    get route() {return route;}, set route(id) {route = id;}, set scope(id) {scope = id;}, set blocked(value) {blocked = value;}};
}

test("nested Back consumes real history, awaits dismissal, and retains an exit guard", async () => {
  const ui = fixture(); ui.navigation.mount();
  await ui.open("settings"); await ui.open("editor");
  assert.equal(ui.history.pushes, 2);
  ui.blocked = true; await ui.back();
  assert.equal(ui.layers.at(-1).id, "editor"); assert.equal(ui.history.index, 2);
  ui.blocked = false; await ui.back();
  assert.equal(ui.layers.at(-1).id, "settings"); assert.equal(ui.history.index, 1);
  await ui.back(); assert.equal(ui.layers.length, 0); assert.equal(ui.history.index, 0);
  assert.equal(ui.history.pushes, 2, "returning does not install a new sentinel");
  ui.history.forward(); await settle();
  assert.equal(ui.layers.length, 0); assert.equal(ui.history.index, 0, "Forward cannot replay the editor");
});

test("page buttons consume parents and allow the next navigation during history settlement", async () => {
  const ui = fixture(); ui.navigation.mount();
  await ui.open("settings"); await ui.open("editor");
  ui.layers.pop(); ui.navigation.sync();
  await settle(); assert.equal(ui.history.index, 1);
  ui.layers.pop(); ui.navigation.sync();
  ui.layers.push({id:"files",close:() => ui.layers.pop()}); ui.navigation.sync(); await settle();
  await ui.back();
  assert.equal(ui.layers.length, 0); assert.equal(ui.history.index, 0);
});

test("direct conversation navigation returns to the prior conversation, then the list", async () => {
  const ui = fixture(); ui.navigation.mount();
  ui.route = "chat-A"; await ui.sync(); ui.route = "chat-B"; await ui.sync();
  await ui.open("detail"); await ui.back(); assert.equal(ui.route, "chat-B");
  await ui.back(); assert.equal(ui.route, "chat-A");
  await ui.back(); assert.equal(ui.route, "list");
  assert.deepEqual(ui.visits, ["chat-A", "list"]);
  await ui.back(); assert.equal(ui.route, "list", "the list is the app root");
});

test("explicit list entry takes precedence over the most recent conversation", async () => {
  const ui = fixture(); ui.navigation.mount();
  ui.route = "chat-A"; await ui.sync(); ui.route = "list"; await ui.sync();
  ui.route = "chat-B"; await ui.sync(); await ui.back();
  assert.equal(ui.route, "list"); assert.deepEqual(ui.visits, ["list"]);
});

test("revisiting a conversation is a new visit, not an implicit Back", async () => {
  const ui = fixture(); ui.navigation.mount();
  for (const id of ["chat-A", "chat-B", "chat-A"]) {ui.route = id; await ui.sync();}
  await ui.back(); assert.equal(ui.route, "chat-B");
  await ui.back(); assert.equal(ui.route, "chat-A");
  await ui.back(); assert.equal(ui.route, "list");
});

test("invalid previous pages are skipped in favor of a retained conversation and finally the list", async () => {
  const ui = fixture(); ui.navigation.mount();
  for (const id of ["chat-A", "chat-B", "chat-C"]) {ui.route = id; await ui.sync();}
  ui.removed.add("chat-B"); await ui.back(); assert.equal(ui.route, "chat-A");
  ui.removed.add("chat-A"); await ui.back(); assert.equal(ui.route, "list");
});

test("a closed source page is skipped instead of replaying a form", async () => {
  const ui = fixture(); ui.navigation.mount(); ui.route = "chat-A"; await ui.sync();
  await ui.open("source");
  ui.layers.length = 0; await ui.open("settings");
  await ui.back(); assert.equal(ui.route, "chat-A"); assert.equal(ui.layers.length, 0);
  assert.equal(ui.history.index, 1); await ui.back(); assert.equal(ui.route, "list");
});

test("an owner can restore a local parent when startup had no tracked source", async () => {
  const ui = fixture(); ui.route = "chat-A";
  ui.layers.push({id:"settings",close:() => {ui.layers.pop();ui.layers.push({id:"member",close:() => ui.layers.pop()});}});
  ui.navigation.mount(); await ui.back(); assert.equal(ui.layers.at(-1).id, "member");
  await ui.back(); assert.equal(ui.layers.length, 0); assert.equal(ui.route, "chat-A");
  await ui.back(); assert.equal(ui.route, "list");
});

test("multi-step and consecutive browser traversals restore the requested ancestors", async () => {
  const ui = fixture(); ui.navigation.mount(); ui.route = "chat-A"; await ui.sync();
  await ui.open("settings"); await ui.open("editor");
  ui.history.go(-2); await settle(); assert.equal(ui.layers.length, 0); assert.equal(ui.route, "chat-A");
  await ui.open("settings"); await ui.open("editor");
  ui.history.back(); ui.history.back(); await settle();
  assert.equal(ui.layers.length, 0); assert.equal(ui.history.index, 1);
});

test("consecutive blocked gestures and a rejected exit leave navigation usable", async () => {
  const ui = fixture(); ui.navigation.mount(); await ui.open("settings"); await ui.open("editor");
  ui.blocked = true; ui.history.back(); ui.history.back(); await settle();
  assert.equal(ui.layers.at(-1).id,"editor"); assert.equal(ui.history.index,2);
  ui.blocked = false; ui.layers.at(-1).close = async () => {throw Error("connection lost");}; await ui.sync();
  await ui.back(); assert.equal(ui.history.index,2);
  ui.layers.at(-1).close = () => ui.layers.pop(); await ui.sync(); await ui.back(); await ui.back();
  assert.equal(ui.layers.length,0); assert.equal(ui.history.index,0);
});

test("startup does not record intermediate phone layouts and scope changes discard old routes", async () => {
  const ui = fixture(); ui.route = "chat-A"; await ui.sync();
  ui.route = "list"; await ui.sync(); assert.equal(ui.history.pushes, 0);
  ui.navigation.mount(); assert.equal(ui.history.pushes, 0);
  ui.route = "chat-A"; await ui.sync();
  ui.scope = "other-operator"; ui.route = "chat-B"; await ui.sync();
  await ui.back(); assert.equal(ui.route, "list"); assert.deepEqual(ui.visits, ["list"]);
});

test('a feature URL follows the asynchronous parent landing and rejects an obsolete view',async()=>{
 const ui=fixture();ui.navigation.mount();
 await ui.open('task');await ui.open('review');
 const writes=[],replace=ui.history.replaceState;
 ui.history.replaceState=(state,title,url)=>{replace(state,title,url);if(url!==undefined)writes.push({url,index:ui.history.index});};
 ui.layers.pop();ui.navigation.sync();ui.navigation.replaceURL('/#assignment');await settle();
 assert.deepEqual(writes,[{url:'/#assignment',index:1}]);
 ui.layers.pop();ui.navigation.sync();ui.navigation.replaceURL('/',()=>false);await settle();
 assert.equal(ui.history.index,0);assert.equal(writes.length,1);
});
