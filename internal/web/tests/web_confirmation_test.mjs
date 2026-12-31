import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle} from "./web_app_harness.mjs";
import {fixture} from "./web_member_platform_fixture.mjs";

test("confirmation cancels without a write, defaults focus to cancel and preserves the delete target", async () => {
  const api=fixture(); let deleted=false;
  api.hook=(path)=>{
    if(path==="/v1/rooms/delete"){deleted=true;return {};}
    if(path==="/v1/rooms" && deleted)return {service_epoch:api.epoch,operator:"tester",rooms:[],teams:[]};
  };
  const ui=await launch(api,new Map(),{confirmAction:null});
  const remove=()=>ui.el("room-list").children[0].children[1];
  let click=remove().emit("click");await settle();
  assert.equal(ui.el("delete-dialog").open,true);
  assert.equal(ui.document.activeElement,ui.el("delete-dismiss"));
  assert.match(ui.el("delete-message").textContent,/专属工作区文件/);
  assert.match(ui.el("delete-warning").textContent,/无法撤销/);
  assert.equal(deleted,false);
  await ui.el("delete-dismiss").emit("click");await click;
  assert.equal(deleted,false);
  click=remove().emit("click");await settle();
  await ui.el("delete-submit").emit("click");await click;await settle();
  const writes=api.calls.filter(c=>c.path==="/v1/rooms/delete");
  assert.equal(writes.length,1);assert.equal(writes[0].body.room_instance,"instance-R");
  assert.equal(ui.el("delete-dialog").open,false);
});

test("Escape and closing confirmation dismiss it; duplicate requests cannot replace its target", async () => {
  const api=fixture(),ui=await launch(api,new Map(),{confirmAction:null});
  const remove=ui.el("room-list").children[0].children[1];
  let click=remove.emit("click");await settle();
  const title=ui.el("delete-title").textContent;
  await remove.emit("click");assert.equal(ui.el("delete-title").textContent,title);
  let prevented=false;
  await ui.el("delete-dialog").emit("cancel",{preventDefault(){prevented=true;}});await click;
  assert.equal(prevented,true);assert.equal(ui.el("delete-dialog").open,false);
  click=remove.emit("click");await settle();
  ui.el("delete-dialog").close();await click;
  assert.equal(api.calls.some(c=>c.path==="/v1/rooms/delete"),false);
});

test("confirming after service replacement cannot delete or restart a stale conversation", async () => {
  const api=fixture(),ui=await launch(api,new Map(),{confirmAction:null});
  let click=ui.el("room-list").children[0].children[1].emit("click");await settle();
  api.epoch="replacement";await ui.refresh();
  assert.equal(ui.el("delete-warning").hidden,true);
  assert.equal(ui.el("delete-hint").hidden,true);
  assert.equal(ui.el("delete-submit").disabled,true);
  await ui.el("delete-submit").emit("click");await click;
  assert.equal(api.calls.some(c=>c.path==="/v1/rooms/delete"),false);
  await ui.el("delete-dismiss").emit("click");
  click=ui.el("restart-discussion").emit("click");await settle();
  api.runtimeEpoch="replacement-runtime";await ui.refresh();
  await ui.el("confirmation-accept").emit("click");await click;
  assert.equal(api.calls.some(c=>c.path==="/v1/discussion/restart"),false);
});
