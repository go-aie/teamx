import {test} from "node:test";
import assert from "node:assert/strict";
import {createSelectedPlatformMessages} from "../assets/platform-contributions.mjs";
import {markdownHTML} from "../assets/markdown.mjs";
import {platformGuidance} from "./platform_guidance_fixture.mjs";
import {fixture} from "./web_member_platform_fixture.mjs";
import {launch, settle, openMemberInbox} from "./web_app_harness.mjs";

const info = {room_id:"R",room_instance:"instance-R",service_epoch:"runtime"};
const source = {provider:"lark",channel:"messages",message_id:{value:"om_saved"},
  sender:{id:{value:"ou_saved"},name:"张三"},conversation:{id:{value:"oc_saved"},type:"group",name:"研发群"},
  reply_to:{value:"om_parent"},root_id:{value:"om_root"},thread_id:{value:"omt_saved"},
  attachments:[{type:"image",reference:"img_saved",status:"not_read"}],truncated:true,
  text:"@张三（open_id: ou_saved） 请确认\n\nimage_key: img_saved\n\n正文已截断，内容可能不完整",created_at:"2026-12-01T00:00:00Z"};
// Chat carries a SourceRef, not the Inbox's notification.View.
const chatSource={provider:"lark",channel:"messages",instance:"https://open.feishu.cn",
  reference:{version:2,target:{type:"message",id:{namespace:"lark:message_id:cli_fixture",value:"om_saved"}}}};
const sectionPart=(row,name)=>row.className===name ? row : row.children.map(child=>sectionPart(child,name)).find(Boolean);
const elementText=row=>[row.textContent,...row.children.map(elementText)].join(" ");

for(const provider of ["gitlab","lark","gmail"])test(`${provider} keeps one in-body truncation notice and native original navigation`,async()=>{
  const notice="正文已截断，内容可能不完整",body="> Saved excerpt\n> "+notice;
  const api=fixture({empty:true});
  api.platformGuidance=[{provider,allowed:true,label:{gitlab:"GitLab",lark:"飞书",gmail:"Gmail"}[provider]}];
  const item={provider,channel:provider==="gitlab" ? "events" : "messages",structured:true,truncated:true,
    instance:provider==="gitlab" ? "https://gitlab.example.test" : "https://example.test",project:"group/project",
    sender:{name:provider==="gmail" ? "Weekly <weekly@example.test>" : "Alice"},text:body,created_at:"2026-12-05T03:51:00Z"};
  if(provider==="gitlab")item.context={name:"group/project · MR !42 · Review",url:"https://gitlab.example.test/group/project/-/merge_requests/42#note_9"};
  if(provider==="lark"){item.conversation={name:"研发群",type:"group"};item.metadata_truncated=true;}
  if(provider==="gmail"){item.conversation={name:"Weekly",url:"https://mail.google.com/mail/?authuser=reader%40example.test#search/rfc822msgid%3Aweekly%40example.test"};item.text="Gmail · Weekly\n发件人：Weekly \\<weekly＠example.test\\>\n"+body;}
  const before=structuredClone(item);
  api.hook=path=>path==="/v1/member/inbox" ? {snapshot_seq:1,entries:[{seq:1,type:"platform_notification",item,received_at:item.created_at}],has_more:false,status:{latest_seq:1,limits:{bytes:1000},bytes:100}} : undefined;
  const ui=await launch(api);await openMemberInbox(ui,"member-a");
  const row=ui.el("inbox-entries").children[0],rendered=sectionPart(row,"message-text"),details=sectionPart(row,"inbox-source-details");
  assert.equal(elementText(row).split(notice).length-1,1);
  assert.equal(rendered.textContent,body);
  assert.doesNotMatch(elementText(details),/正文已截断|信息已截断/);
  assert.equal(row.children.some(child=>child.className==="inbox-change quiet"),false);
  const original=sectionPart(row,"inbox-original");
  if(provider==="lark"){
    assert.equal(original,undefined,"a group ID does not invent a message URL");
    assert.equal(sectionPart(row,"inbox-chat").textContent,"研发群");
    assert.match(elementText(rendered),/信息已截断/);
  }else{
    const link=original.children[0];
    assert.equal(link.textContent,provider==="gmail" ? "在 Gmail 打开原邮件 ↗" : "在 GitLab 打开原内容 ↗");
    assert.equal(link.href,(item.context || item.conversation).url);
    assert.equal(link.target,"_blank");assert.equal(link.rel,"noopener noreferrer");
  }
  assert.deepEqual(item,before);
  assert.equal(api.calls.some(c=>/confirm|\/member\/run|\/send/.test(c.path)),false);
});

test("GitLab project fallback is labeled accurately and unsafe original links remain absent",async()=>{
  const messages=createSelectedPlatformMessages(()=>platformGuidance);
  const item={provider:"gitlab",channel:"events",instance:"https://gitlab.example.test",project:"group/project",context:{name:"group/project",url:"https://gitlab.example.test/group/project"}};
  assert.equal(messages.present(item).openOriginal.label,"在 GitLab 打开项目 ↗");
  const api=fixture({empty:true});api.platformGuidance=[{provider:"gmail",allowed:true,label:"Gmail"}];
  api.hook=path=>path==="/v1/member/inbox" ? {snapshot_seq:1,entries:[{seq:1,type:"platform_notification",item:{provider:"gmail",channel:"messages",text:"saved",conversation:{name:"Saved",url:"javascript:run()"}}}],has_more:false,status:{latest_seq:1,limits:{bytes:1000},bytes:100}} : undefined;
  const ui=await launch(api);await openMemberInbox(ui,"member-a");
  assert.equal(sectionPart(ui.el("inbox-entries").children[0],"inbox-original"),undefined);
});

function savedFixture() {
  const api=fixture();
  api.hook=(path)=>{
    if(path==="/v1/read")return {messages:[{seq:41,author:{kind:"integration",id:source.provider},source:structuredClone(chatSource),text:source.text,created_at:source.created_at}],snapshot_seq:41,has_more:false};
    if(path==="/v1/member/inbox/status")return {latest_seq:7,expired_through:0,retained_entries:1,limits:{bytes:1000},bytes:100};
    if(path==="/v1/member/inbox")return {snapshot_seq:7,entries:[{seq:7,partition:"saved-partition",type:"platform_notification",received_at:source.created_at,item:structuredClone(source),source:{source_ref:"src_saved",status:"partial",reason:"saved evidence"}}],has_more:false,next_after:7,status:{latest_seq:7,expired_through:0,retained_entries:1,limits:{bytes:1000},bytes:100}};
  };
  return api;
}

test("selected and deployment-disabled message contributions interpret identical saved facts without changing inputs",()=>{
  const saved=structuredClone(source);
  let providers=platformGuidance.map(p=>({...p,allowed:false}));
  const messages=createSelectedPlatformMessages(()=>providers);
  assert.equal(messages.present(source).title,"飞书消息");
  assert.equal(messages.present(source).sender,"张三");
  assert.equal(messages.present(source).context.label,"研发群");
  assert.equal(messages.present(source).avatarLabel,"飞");
  const html=markdownHTML(source.text,messages.markdownOptions(info,"tester",source,{seq:7}));
  assert.match(html,/message-annotation/);assert.match(html,/message-image/);
  providers=[];
  assert.equal(messages.present(source).title,"lark / messages");
  assert.equal(messages.present(source).avatarLabel,undefined);
  assert.equal(messages.markdownOptions(info,"tester",source,{seq:7}),undefined);
  assert.doesNotMatch(markdownHTML(source.text),/message-image|message-annotation/);
  assert.deepEqual(source,saved);
  assert.throws(()=>createSelectedPlatformMessages(()=>[],[{provider:"new"},{provider:"new"}]),/duplicate message provider/);
});

for(const mode of ["selected","disabled","unselected"]) test(`${mode} component previews select the same contribution with distinct chat and Inbox schemas`,async()=>{
  const api=savedFixture();
  api.platformGuidance=mode==="unselected" ? [] : platformGuidance.map(p=>({...p,allowed:mode!=="disabled"}));
  const ui=await launch(api);
  const row=ui.document.getElementById("message-41");
  await openMemberInbox(ui,0);
  const inbox=ui.el("inbox-entries").children[0];
  assert.equal(row.querySelector(".author").textContent,sectionPart(inbox,"inbox-channel").textContent);
  const chatOptions=row.querySelector(".message-text").markdownOptions,inboxOptions=sectionPart(inbox,"message-text").markdownOptions;
  assert.equal(markdownHTML(source.text,chatOptions).includes("message-image"),mode!=="unselected");
  assert.equal(markdownHTML(source.text,inboxOptions).includes("message-image"),mode!=="unselected");
  if(mode!=="unselected"){
    const chat=new URL(chatOptions.attachmentURL("lark-image:img_saved"),"http://fixture").searchParams;
    const entry=new URL(inboxOptions.attachmentURL("lark-image:img_saved"),"http://fixture").searchParams;
    assert.equal(chat.get("seq"),"41");assert.equal(chat.has("membership_id"),false);
    assert.equal(entry.get("seq"),"7");assert.equal(entry.get("membership_id"),"member-a");assert.equal(entry.get("partition"),"saved-partition");
  } else {
    assert.equal(chatOptions.attachmentURL,undefined);assert.equal(inboxOptions.attachmentURL,undefined);
    assert.match(elementText(inbox),/平台展示适配未提供/);
  }
  const details=elementText(sectionPart(inbox,"inbox-source-details"));
  for(const value of ["ou_saved","oc_saved","om_parent","om_root","omt_saved","未读取","saved evidence"])assert.ok(details.includes(value),value);
  assert.doesNotMatch(details,/正文已截断/);
  assert.match(sectionPart(inbox,"message-text").textContent,/正文已截断/);
  assert.equal(api.calls.some(c=>/confirm|\/member\/run|\/send/.test(c.path)),false);
});

test("an additional local provider renders in production chat and Inbox without edits to either consumer",async()=>{
  const api=savedFixture();
  api.platformGuidance=[{provider:"new",label:"新平台",summary:"通知",allowed:true}];
  const original=api.hook;
  api.hook=(path,body)=>{
    const data=original(path,body);
    if(path==="/v1/read")data.messages[0].source.provider="new";
    if(path==="/v1/member/inbox")data.entries[0].item.provider="new";
    return data;
  };
  const contribution={provider:"new",avatarLabel:"N",present:()=>({title:"新平台 · 保存消息"}),
    markdownOptions:()=>({nativeTokens:[{level:"inline",start:src=>src.indexOf("@张三"),tokenize:src=>src.startsWith("@张三") ? {raw:"@张三",kind:"annotation",text:"@成员",title:'<unsafe>"'} : undefined}]})};
  const ui=await launch(api,new Map(),{platformMessageContributions:[contribution]});
  const chat=ui.document.getElementById("message-41");
  await openMemberInbox(ui,0);
  const inbox=ui.el("inbox-entries").children[0];
  assert.equal(chat.querySelector(".author").textContent,"新平台 · 保存消息");
  assert.equal(chat.querySelector(".avatar").textContent,"N");
  assert.equal(sectionPart(inbox,"inbox-channel").textContent,"新平台 · 保存消息");
  for(const options of [chat.querySelector(".message-text").markdownOptions,sectionPart(inbox,"message-text").markdownOptions]){
    const html=markdownHTML(source.text,options);assert.match(html,/@成员<\/span>/);assert.doesNotMatch(html,/<unsafe>/);
  }
});

test("native image keys and mentions remain literal in code, escaped text and link contexts",()=>{
  const messages=createSelectedPlatformMessages(()=>platformGuidance),options=messages.markdownOptions(info,"tester",source,{seq:7});
  for(const text of ["`image_key: img_saved`","```\nimage_key: img_saved\n```","    image_key: img_saved",String.raw`\@张三（open_id: ou_saved）`,"`@张三（open_id: ou_saved）`","[@张三（open_id: ou_saved）](https://example.com)"]){
    const html=markdownHTML(text,options);assert.doesNotMatch(html,/message-image|message-annotation/,text);
  }
  const html=markdownHTML(source.text,options);assert.match(html,/message-image/);assert.match(html,/message-annotation/);
  assert.doesNotMatch(markdownHTML("![bad](data:image/svg+xml,bad)",options),/<img/);
});

test("selection updates redraw retained chat and Inbox without fetching entries, moving position or changing source text",async()=>{
  const api=savedFixture(),ui=await launch(api);
  await openMemberInbox(ui,"member-a");
  const row=ui.document.getElementById("message-41"),originalText=row.querySelector(".message-text").textContent;
  ui.el("inbox-member-view").scrollTop=37;
  ui.el("inbox-entries").children[0].querySelector("details").open=true;
  const before=api.calls.filter(c=>c.path==="/v1/member/inbox").length;
  api.platformGuidance=[];
  await ui.reads.settings();await settle();
  assert.equal(ui.document.getElementById("message-41"),row,"timeline node stays attached");
  assert.equal(row.querySelector(".author").textContent,"lark / messages");
  assert.equal(row.querySelector(".avatar").textContent,"LA");
  assert.equal(row.querySelector(".message-text").markdownOptions.attachmentURL,undefined);
  assert.equal(row.querySelector(".message-text").textContent,originalText);
  assert.equal(sectionPart(ui.el("inbox-entries").children[0],"inbox-channel").textContent,"lark / messages");
  assert.equal(ui.el("inbox-member-view").scrollTop,37);
  assert.equal(ui.el("inbox-entries").children[0].querySelector("details").open,true);
  assert.equal(api.calls.filter(c=>c.path==="/v1/member/inbox").length,before);
  api.platformGuidance=platformGuidance.map(p=>({...p,allowed:false}));
  await ui.reads.settings();await settle();
  assert.equal(row.querySelector(".author").textContent,"飞书消息");
  assert.equal(row.querySelector(".avatar").textContent,"飞");
  assert.equal(sectionPart(ui.el("inbox-entries").children[0],"inbox-channel").textContent,"飞书消息");
  assert.equal(api.calls.some(c=>/confirm|\/send|\/member\/run/.test(c.path)),false);
});
