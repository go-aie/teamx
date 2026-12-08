import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle} from "./web_app_harness.mjs";
import {gmailSelectionFixture} from "./gmail_label_selection_fixture.mjs";
const card=ui=>ui.el("messages").children.find(el=>el.id?.startsWith("platform-interaction-"))?.querySelector(".message-interactions").children[0];
const text=node=>[node.textContent,...node.children.map(text)].join(" ");
const button=(ui,name)=>card(ui).querySelectorAll("button").find(b=>b.textContent===name);
const input=(ui,key,id)=>card(ui).querySelectorAll("input").find(c=>c.dataset.labelId===id && c.dataset.filterGroup===key);
async function choose(ui,key,id){const c=input(ui,key,id);assert.ok(c);c.checked=true;await c.emit("change");await settle();}

test("Gmail card shares label controls, persists drafts, reopens and confirms without writing notifications",async()=>{
 const api=gmailSelectionFixture(),ui=await launch(api);await settle();assert.match(text(card(ui)),/Gmail 通知 · 邮件筛选/);assert.match(text(card(ui)),/保持暂停/);
 assert.equal(input(ui,"include_any","work").checked,true);assert.equal(input(ui,"include_any","INBOX"),undefined);
 await choose(ui,"include_any","other");await ui.refresh();assert.equal(input(ui,"include_any","other").checked,true);
 assert.deepEqual(api.selection.draft.native.label_filter.include_any,["work"]);
 await button(ui,"保存草稿").emit("click");await settle();assert.deepEqual(api.selection.draft.native.label_filter.include_any,["work","other"]);
 const restored=await launch(api);await settle();assert.equal(input(restored,"include_any","other").checked,true);
 await button(restored,"确认并保存").emit("click");await settle();assert.equal(api.selection.status,"completed");assert.match(text(card(restored)),/选择已提交，正在保存通知设置/);assert.doesNotMatch(text(card(restored)),/通知设置已保存/);
 assert.equal(api.calls.some(call=>call.path==="/v1/platform/notifications/configure" || call.path==="/v1/platforms/member/notifications"),false);
});

for(const [state,result,expected] of [["pending",{},"选择已提交，正在保存通知设置"],["unknown",{status:"unknown"},"通知设置保存结果未知"],["failed",{status:"failed",error_code:"conflict"},"通知设置已变化，请载入最新设置后重新确认"],["completed",{status:"applied"},"通知设置已保存"]])test(`Gmail completed selection renders actual member receipt ${state}`,async()=>{
 const api=gmailSelectionFixture();api.selection.status="completed";api.selection.result_version=1;api.selection.application={operation_id:"c".repeat(32),state,result};api.selection.continuation={state:"handled",mode:"inbox"};const ui=await launch(api);await settle();
 assert.match(text(card(ui)),new RegExp(expected));if(state!=="completed")assert.doesNotMatch(text(card(ui)),/通知设置已保存/);assert.equal(button(ui,"确认并保存").hidden,true);
});

test("Gmail card refuses stale local drafts and cancellation leaves settings alone",async()=>{
 const api=gmailSelectionFixture(),ui=await launch(api);await settle();await choose(ui,"include_any","other");api.selection.version++;await ui.refresh();
 assert.equal(input(ui,"include_any","other").checked,true);assert.equal(button(ui,"确认并保存").disabled,true);assert.equal(button(ui,"保存草稿").disabled,true);
 await button(ui,"载入最新草稿").emit("click");await settle();assert.equal(input(ui,"include_any","other").checked,false);
 await button(ui,"取消选择").emit("click");await settle();assert.equal(api.selection.status,"cancelled");assert.match(text(card(ui)),/本次选择没有更改通知设置/);
});

test("Gmail card opens exact member notification settings and returns without cancelling",async()=>{
 const api=gmailSelectionFixture(),ui=await launch(api);await settle();await choose(ui,"include_any","other");await button(ui,"打开通知设置").emit("click");await settle();
 assert.equal(ui.el("notification-detail").open,true);assert.match(ui.el("notification-title").textContent,/Gmail/);await ui.el("close-notification").emit("click");await settle();assert.equal(input(ui,"include_any","other").checked,true);assert.equal(api.selection.status,"waiting");
});

test("late Gmail card candidate read cannot update a different service scope",async()=>{
 const api=gmailSelectionFixture();let finish;api.selectionHook=path=>path.endsWith("/selection-interactions/candidates") ? new Promise(resolve=>{finish=resolve;}) : undefined;
 const ui=await launch(api);await settle();const old=card(ui);api.epoch="next";await ui.refresh();finish?.({platform_id:"gmail",platform_version:2,complete:true,labels:[{id:"late",name:"晚返回",type:"user"}]});await settle();assert.doesNotMatch(text(old),/晚返回/);assert.equal(api.selection.status,"waiting");
});
