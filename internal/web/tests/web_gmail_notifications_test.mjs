import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,openMemberInbox} from "./web_app_harness.mjs";
import {fixture} from "./web_member_platform_fixture.mjs";
import {createGmailNotificationPresentation} from "../assets/features/gmail-notifications.mjs";
import {gmailMessages} from "../assets/features/notification-gmail.mjs";
import {readFileSync} from "node:fs";
import {markdownHTML} from "../assets/markdown.mjs";

test("converted Gmail newsletter renders named links and formatting without tracking clutter",()=>{
 const {markdown}=JSON.parse(readFileSync(new URL("../../platform/gmail/testdata/newsletter.json",import.meta.url),"utf8"));
 const text="Gmail · Reddit digest\n发件人：Reddit\n> "+markdown.replaceAll("\n","\n> ");
 const html=markdownHTML(text);
 for(const part of ["<blockquote>","<h2>Reddit digest</h2>","<h3>","<strong>major updates</strong>","<em>details</em>","<ul>",">Read more</a>","Literal **text** [fake](javascript:bad)","&lt;img src=x onerror=bad&gt;"])assert.ok(html.includes(part),part);
 assert.equal((html.match(/<a /g)||[]).length,2);
 assert.ok(html.includes('href="https://click.example.test/CL0/post?target=rust&amp;campaign=digest"'));
 assert.doesNotMatch(html.replace(/<[^>]*>/g,""),/click\.example|tracker\.test|Subreddit Icon|Reddit logo|Hidden preheader/);
 assert.doesNotMatch(html,/<img\b|<script\b|href="javascript:/);
});

test("shortened Gmail code closes before the incompleteness notice",()=>{
 const {truncated_code_markdown,nested_codes}=JSON.parse(readFileSync(new URL("../../platform/gmail/testdata/newsletter.json",import.meta.url),"utf8"));
 for(const markdown of [truncated_code_markdown,...nested_codes.map(code=>code.markdown)]){
  const html=markdownHTML("> "+(markdown+"\n\n正文已截断，内容可能不完整").replaceAll("\n","\n> "));
  assert.ok(html.includes("<pre><code>"));
  assert.match(html,/<\/code><\/pre>[\s\S]*<p>…<\/p>\s*<p>正文已截断，内容可能不完整<\/p>/);
 }
});

test("Gmail notification start uses the shared time owner and freezes after save",async()=>{
 const ui=await launch(fixture()),calls=[];let dirty=0;
 const settingsUI={systemTime:{local:v=>new Date(v).toISOString().slice(0,-1)},formatDate:v=>v,registerTimeInput:id=>{calls.push(["register",id]);return ()=>calls.push(["release",id]);},fillTimeInput:(id,value)=>{ui.el(id).value=value || "";},readTimeInput:id=>ui.el(id).value};
 const p=createGmailNotificationPresentation({document:ui.document,settingsUI,config:{},view:null,edited:()=>dirty++});ui.el("platforms-list-view").append(p.element,p.advanced,p.help,p.attention,p.diagnostics);p.mount();
 const start=ui.el("gmail-notification-start");start.value="2026-12-03T11:00:00Z";await start.emit("input");assert.equal(dirty,1);assert.deepEqual(p.config(),{version:2,label_filter:{include_any:[],exclude_any:[]},backfill_start:"2026-12-03T11:00:00Z",backfill_seconds:0});
 p.update({subscription_id:"saved",baseline:start.value,progress:{},gap:{recovering:true,uncovered_before:true},skipped:{message_unavailable:1},error_code:"reauthorization_required"});
 assert.equal(start.disabled,true);assert.equal(start.dataset.fixed,"true");assert.equal(start.parentElement.hidden,true);assert.equal(ui.el("gmail-notification-start-locked").hidden,false);
 assert.match(ui.el("gmail-notification-start-locked").children[0].textContent,/2026-12-03/);assert.match(p.help.textContent,/已固定/);assert.equal(p.help.textContent.includes("留空"),false);
 assert.match(p.attention.textContent,/恢复扫描.*重新授权.*未覆盖/);assert.match(p.diagnostics.children.map(row=>row.children[1].textContent).join(" "),/恢复扫描.*未覆盖.*不可用/);
 assert.deepEqual(p.config(),{version:2,label_filter:{include_any:[],exclude_any:[]}},"a saved baseline cannot be resubmitted as an editable start");
 p.dispose();assert.deepEqual(calls.map(c=>c[0]),["register","release"]);
});
test("Gmail message contribution presents facts without execution controls",()=>{
 assert.equal(gmailMessages.present({channel:"messages"},{},{label:"Gmail"}).title,"Gmail · 新邮件");assert.equal(gmailMessages.participant({name:"outside@example.test"}),"outside@example.test");
 for(const [from,name] of [["Quora Digest <english-quora-digest@quora.com>","Quora Digest"],['"Doe, Jane" <jane@example.test>',"Doe, Jane"],["outside@example.test","outside@example.test"],["", "未知发件人"]]){
  const item={sender:{name:from},conversation:{name:"Will coders be replaced by AI?"},text:"Gmail · Will coders be replaced by AI?\n发件人：saved sender\n> Top stories"};
  const before=structuredClone(item),presentation=gmailMessages.present({},item,{});
  assert.equal(presentation.heading,`${name} · Will coders be replaced by AI?`);
  assert.equal(presentation.bodyText,"> Top stories");assert.deepEqual(item,before);
 }
 for(const item of [{text:"Gmail · Historical text\n> retained"},{sender:{name:"sender"},conversation:{name:"subject"},structured:false,text:"Gmail · subject\n发件人：sender\n> retained"},{sender:{name:"sender"},conversation:{name:"subject"},text:"Unfamiliar saved body"}])assert.equal(gmailMessages.present({},item,{}).bodyText,item.text);
 assert.equal(gmailMessages.present({},{},{}).heading,"未知发件人 · 无主题");
});

test("Gmail Inbox shows sender and subject once while retaining full source facts",async()=>{
 const api=fixture({empty:true}),url="https://mail.google.com/mail/?authuser=reader%40example.test#search/rfc822msgid%3Areview%40example.test";
 api.platformGuidance=[{provider:"gmail",label:"Gmail",allowed:true}];
 const item={provider:"gmail",channel:"messages",structured:true,action:"messageAdded",text:"Gmail · Review \\*draft\\* \\[42\\]\n发件人：Reddit \\<noreply＠redditmail.com\\>\n> Saved external text",sender:{name:"Reddit <noreply@redditmail.com>"},conversation:{name:"Review *draft* [42]",url},created_at:"2026-12-05T03:51:00Z"};
 const before=structuredClone(item);
 api.hook=path=>path==="/v1/member/inbox" ? {snapshot_seq:1,entries:[{type:"platform_notification",seq:1,received_at:"2026-12-05T03:51:00Z",item}],has_more:false,status:{latest_seq:1,limits:{bytes:1000},bytes:100}} : undefined;
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 const row=ui.el("inbox-entries").children[0];
 const part=(node,name)=>node.className===name ? node : node.children.map(child=>part(child,name)).find(Boolean);
 assert.equal(part(row,"inbox-entry-toggle").children[1].textContent,"Reddit · Review *draft* [42]");
 const link=part(row,"inbox-original").children[0];
 assert.equal(link.textContent,"在 Gmail 打开原邮件 ↗");assert.equal(link.href,url);
 assert.equal(link.target,"_blank");assert.equal(link.rel,"noopener noreferrer");
 assert.equal(part(row,"message-text").textContent,"> Saved external text");
 const allText=node=>[node.textContent,...node.children.map(allText)].join(" ");
 assert.ok(allText(part(row,"inbox-source-details")).includes("Reddit <noreply@redditmail.com>"));
 assert.deepEqual(item,before,"human preview must not rewrite Agent input or saved evidence");
 assert.equal(api.calls.some(c=>/inbox\/(read|confirm)|gmail.*(message|thread)/.test(c.path)),false);
 assert.equal(gmailMessages.present({},{conversation:{name:"Old saved title"}},{}).openOriginal,null,"missing Message-ID does not invent a browser link");
});
