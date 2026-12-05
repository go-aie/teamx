import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,openMemberInbox} from "./web_app_harness.mjs";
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

test("Gmail Inbox displays literal sender facts and a human-only original-mail link",async()=>{
 const api=fixture({empty:true}),url="https://mail.google.com/mail/?authuser=reader%40example.test#search/rfc822msgid%3Areview%40example.test";
 api.platformGuidance=[{provider:"gmail",label:"Gmail",allowed:true}];
 api.hook=path=>path==="/v1/member/inbox" ? {snapshot_seq:1,entries:[{type:"platform_notification",seq:1,received_at:"2026-12-05T03:51:00Z",item:{provider:"gmail",channel:"messages",text:"Gmail · Review\n> Saved external text",sender:{name:"Reddit <noreply@redditmail.com>"},conversation:{name:"Review *draft* [42]",url},created_at:"2026-12-05T03:51:00Z"}}],has_more:false,status:{latest_seq:1,limits:{bytes:1000},bytes:100}} : undefined;
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 const row=ui.el("inbox-entries").children[0];
 const part=(node,name)=>node.className===name ? node : node.children.map(child=>part(child,name)).find(Boolean);
 assert.equal(part(row,"inbox-sender").textContent,"Reddit <noreply@redditmail.com>");
 const link=part(row,"inbox-chat").children[0];
 assert.equal(link.textContent,"在 Gmail 中查看");assert.equal(link.href,url);
 assert.equal(link.target,"_blank");assert.equal(link.rel,"noopener noreferrer");
 assert.equal(part(row,"message-text").textContent,"Gmail · Review\n> Saved external text");
 assert.equal(api.calls.some(c=>/inbox\/(read|confirm)|gmail.*(message|thread)/.test(c.path)),false);
 assert.equal(gmailMessages.present({},{conversation:{name:"Old saved title"}},{}).context,null,"missing Message-ID does not invent a browser link");
});
