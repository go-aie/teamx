import {test} from "node:test";
import assert from "node:assert/strict";
import {launch} from "./web_app_harness.mjs";
import {fixture} from "./web_member_platform_fixture.mjs";
import {createGmailNotificationPresentation} from "../assets/features/gmail-notifications.mjs";
import {gmailMessages} from "../assets/features/notification-gmail.mjs";

test("Gmail notification start uses the shared time owner and freezes after save",async()=>{
 const ui=await launch(fixture()),calls=[];let dirty=0;
 const settingsUI={systemTime:{local:v=>new Date(v).toISOString().slice(0,-1)},formatDate:v=>v,registerTimeInput:id=>{calls.push(["register",id]);return ()=>calls.push(["release",id]);},fillTimeInput:(id,value)=>{ui.el(id).value=value || "";},readTimeInput:id=>ui.el(id).value};
 const p=createGmailNotificationPresentation({document:ui.document,settingsUI,config:{},view:null,edited:()=>dirty++});ui.el("platforms-list-view").append(p.element,p.advanced,p.help,p.attention,p.diagnostics);p.mount();
 const start=ui.el("gmail-notification-start");start.value="2026-12-03T11:00:00Z";await start.emit("input");assert.equal(dirty,1);assert.deepEqual(p.config(),{backfill_start:"2026-12-03T11:00:00Z",backfill_seconds:0});
 p.update({subscription_id:"saved",baseline:start.value,progress:{},gap:{recovering:true,uncovered_before:true},skipped:{message_unavailable:1},error_code:"reauthorization_required"});
 assert.equal(start.disabled,true);assert.equal(start.dataset.fixed,"true");assert.equal(start.parentElement.hidden,true);assert.equal(ui.el("gmail-notification-start-locked").hidden,false);
 assert.match(ui.el("gmail-notification-start-locked").children[0].textContent,/2026-12-03/);assert.match(p.help.textContent,/已固定/);assert.equal(p.help.textContent.includes("留空"),false);
 assert.match(p.attention.textContent,/恢复扫描.*重新授权.*未覆盖/);assert.match(p.diagnostics.children.map(row=>row.children[1].textContent).join(" "),/恢复扫描.*未覆盖.*不可用/);
 assert.deepEqual(p.config(),{},"a saved baseline cannot be resubmitted as an editable start");
 p.dispose();assert.deepEqual(calls.map(c=>c[0]),["register","release"]);
});
test("Gmail message contribution presents facts without execution controls",()=>{
 assert.equal(gmailMessages.present({channel:"messages"},{},{label:"Gmail"}).title,"Gmail · 新邮件");assert.equal(gmailMessages.participant({name:"outside@example.test"}),"outside@example.test");
});
