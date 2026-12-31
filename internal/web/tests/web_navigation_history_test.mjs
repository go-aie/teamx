import {test} from "node:test";
import assert from "node:assert/strict";
import {launch, settle, openNotification} from "./web_app_harness.mjs";
import {fixture} from "./web_member_platform_fixture.mjs";
import {installHistory} from "./navigation_history.mjs";

async function phone(configure = () => {}) {
  const api = fixture(), request = api.request.bind(api), observers = [];
  configure(api);
  let rooms, history;
  api.request = async (path, ...args) => {
    const data = await request(path, ...args);
    if (path === "/v1/rooms") {
      rooms ||= [data.rooms[0], {...data.rooms[0],room_id:"S",room_instance:"instance-S",name:"Other",service:{room_id:"S",room_instance:"instance-S",service_epoch:"runtime-S"}}];
      return {...data,rooms:structuredClone(rooms.map(room => ({...room,runtime_status:"ready"})))};
    }
    return data;
  };
  const ui = await launch(api, new Map(), {
    MutationObserver:class {constructor(callback) {observers.push(callback);} observe() {}},
    beforeStart({window, el}) {
      window.innerWidth = 390; history = installHistory(window);
      for (const id of ["activity-dialog","notification-detail","settings-dialog","connection-form","model-edit-form"]) {
        const element = el(id);
        for (const property of ["hidden","open"]) {
          let value = element[property];
          Object.defineProperty(element, property, {get:() => value, set(next) {
            if (next === value) return;
            value = next; queueMicrotask(() => observers.forEach(callback => callback()));
          }});
        }
      }
    },
  });
  // Browser button.click dispatches synchronously; the lightweight DOM uses emit.
  for (const id of ["close-activity","close-notification"]) ui.el(id).click = () => void ui.el(id).emit("click");
  return {...ui,api,history,rooms,async back() {history.back(); await settle();}};
}

test("phone browser history restores nested sources, drafts and reading positions in order", async () => {
  const ui = await phone(); await ui.select("Review"); await ui.draft("未发送的草稿"); ui.el("timeline").scrollTop = 37;
  await ui.el("conversation-open-details").emit("click");
  await ui.el("members").children[0].querySelector(".member-summary").emit("click"); await settle();
  await ui.el("agent-tab-inbox").emit("click"); ui.el("inbox-member-view").scrollTop = 63;
  await openNotification(ui,"gitlab","gl",true);
  await ui.el("gitlab-manage-platforms").emit("click"); await settle();
  await ui.el("connection-new").emit("click"); await settle();
  ui.el("connection-name").value = "不提交的平台";
  const writes = ui.api.calls.filter(call => /\/open$|\/save$|\/configure$|\/send$/.test(call.path)).length;
  await ui.back(); assert.equal(ui.el("connection-form").hidden,true); assert.equal(ui.el("settings-dialog").open,true);
  await ui.back(); assert.equal(ui.el("settings-dialog").open,false); assert.equal(ui.el("notification-detail").open,true);
  await ui.back(); assert.equal(ui.el("notification-detail").open,false); assert.equal(ui.el("activity-dialog").open,true);
  assert.equal(ui.el("inbox-member-view").scrollTop,63);
  await ui.back(); assert.equal(ui.el("activity-dialog").open,false); assert.equal(ui.el("member-list-view").hidden,false);
  await ui.back(); assert.equal(ui.el("conversation").inert,false); assert.equal(ui.el("message-input").value,"未发送的草稿"); assert.equal(ui.el("timeline").scrollTop,37);
  await ui.back(); assert.equal(ui.el("room-nav").inert,false); assert.equal(ui.history.index,0);
  assert.equal(ui.api.calls.filter(call => /\/open$|\/save$|\/configure$|\/send$/.test(call.path)).length,writes);
});

test("phone conversation identity survives direct changes and skips deleted previous rooms", async () => {
  const ui = await phone(); await ui.select("Review"); await ui.draft("A 的草稿");
  await ui.select("Other"); await ui.draft("B 的草稿");
  const opens = ui.api.calls.filter(call => call.path === "/v1/rooms/open").length;
  await ui.back(); assert.equal(ui.el("message-input").value,"A 的草稿");
  assert.equal(ui.api.calls.filter(call => call.path === "/v1/rooms/open").length,opens,"Back selects a known room without opening/retrying it");
  await ui.select("Other"); ui.rooms.splice(0,1); await ui.refresh(); await settle();
  await ui.back(); assert.equal(ui.el("room-nav").inert,false); assert.equal(ui.history.index,0);
});

test("phone profile settings leave no repeated returns or forward form replay", async () => {
  const ui = await phone(); await ui.select("Review");
  await ui.el("mobile-back-to-rooms").emit("click"); await settle();
  await ui.el("mobile-tab-profile").emit("click"); await ui.el("profile-general").emit("click"); await settle();
  await ui.back();
  assert.equal(ui.el("mobile-profile").hidden,false);
  await ui.el("profile-platforms").emit("click"); await settle();
  await ui.el("close-settings").emit("click"); await settle();
  assert.equal(ui.el("mobile-profile").hidden,false);
  await ui.back(); assert.equal(ui.el("room-nav").inert,false); assert.equal(ui.history.index,0);
  ui.history.forward(); await settle(); assert.equal(ui.el("settings-dialog").open,false); assert.equal(ui.history.index,0);
});

test("phone history restores the previous member and skips a removed source member", async () => {
  const ui = await phone(api => {
    api.hook = path => path === "/v1/read" ? {messages:[{seq:1,author:{kind:"agent",id:"a"},text:"查看详情",created_at:new Date().toISOString()}],snapshot_seq:1,has_more:false} : undefined;
  });
  await ui.select("Review"); await ui.el("conversation-open-details").emit("click");
  await ui.el("members").children[1].querySelector(".member-summary").emit("click");
  await ui.el("agent-tab-inbox").emit("click"); await settle(); ui.el("inbox-member-view").scrollTop = 58;
  const avatar = ui.el("messages").children.find(row => row.id === "message-1").querySelector(".avatar");
  await avatar.emit("click"); await settle(); assert.equal(ui.selectedAgent().agent_id,"a");
  await ui.back(); assert.equal(ui.selectedAgent().agent_id,"b");
  assert.equal(ui.el("agent-tab-inbox").getAttribute("aria-selected"),"true"); assert.equal(ui.el("inbox-member-view").scrollTop,58);
  await avatar.emit("click"); await settle();
  ui.api.members.splice(1,1); await ui.refresh(); await settle();
  await ui.back(); assert.equal(ui.el("activity-dialog").open,false); assert.equal(ui.el("member-list-view").hidden,false);
  await ui.back(); assert.equal(ui.el("conversation").inert,false);
});
