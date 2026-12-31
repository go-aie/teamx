import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle,openMemberInbox} from "./web_app_harness.mjs";
import {gmailFixture} from "./gmail_label_filter_fixture.mjs";
import {gmailLabelFilterSummary} from "../assets/features/gmail-label-filter.mjs";
import {target} from "./web_member_platform_fixture.mjs";
const text=node=>[node.textContent,...node.children.map(text)].join(" ");
const inputs=ui=>ui.el("gmail-notification-filter").querySelectorAll("input");
const choice=(ui,key,id)=>inputs(ui).find(input=>input.dataset.filterGroup===key && input.dataset.labelId===id);
const calls=(api,suffix)=>api.calls.filter(call=>call.path.endsWith(suffix));
async function open(ui,expand=true){await openMemberInbox(ui,"member-a");await ui.openNotificationSource(ui.el("room-menu-label"),"polling","gmail",target());if(expand){ui.el("gmail-notification-filter").open=true;await ui.el("gmail-notification-filter").emit("toggle");await settle();}}
async function check(ui,key,id,value=true){const input=choice(ui,key,id);assert.ok(input);assert.equal(input.disabled,false);input.checked=value;await input.emit("change");await settle();}
async function save(ui){await ui.el("notification-polling").emit("submit");await settle();}

test("Gmail settings lazy-load, search, select, refresh, save and reopen through the normal form",async()=>{
 const api=gmailFixture(),ui=await launch(api);await open(ui,false);
 assert.equal(calls(api,"gmail-labels").length,0);assert.match(text(ui.el("gmail-notification-diagnostics")),/累计因标签过滤跳过 17 封/);
 ui.el("gmail-notification-filter").open=true;await ui.el("gmail-notification-filter").emit("toggle");await settle();
 assert.equal(calls(api,"gmail-labels").length,1);assert.equal(choice(ui,"include_any","INBOX"),undefined);assert.equal(choice(ui,"exclude_any","SENT"),undefined);
 assert.equal(choice(ui,"include_any","work").checked,true);assert.equal(choice(ui,"include_any","CATEGORY_SOCIAL").disabled,true);
 const search=inputs(ui).find(input=>input.type==="search");search.value="另一个";await search.emit("input");
 assert.equal(choice(ui,"include_any","work").checked,true,"selected labels survive name search");
 await check(ui,"include_any","other");await ui.refresh();assert.equal(choice(ui,"include_any","other").checked,true);assert.equal(calls(api,"gmail-labels").length,1);
 api.labels.find(label=>label.id==="work").name="重命名的工作";await ui.el("gmail-label-refresh").emit("click");await settle();assert.match(text(ui.el("gmail-notification-filter")),/重命名的工作/);assert.equal(choice(ui,"include_any","other").checked,true);assert.equal(calls(api,"configure").length,0);
 await save(ui);assert.deepEqual(api.recordsList[0].config.label_filter,{include_any:["work","other"],exclude_any:["CATEGORY_SOCIAL"]});
 await ui.el("close-notification").emit("click");await open(ui);assert.equal(choice(ui,"include_any","other").checked,true);
 await check(ui,"exclude_any","CATEGORY_PROMOTIONS");await save(ui);
 assert.deepEqual(api.recordsList[0].config.label_filter.exclude_any,["CATEGORY_SOCIAL","CATEGORY_PROMOTIONS"]);
 await ui.el("close-notification").emit("click");await open(ui);await ui.el("gmail-notification-filter").querySelectorAll("button").find(button=>button.getAttribute("aria-label")==="清空过滤").emit("click");await save(ui);
 assert.deepEqual(api.recordsList[0].config.label_filter,{include_any:[],exclude_any:[]});assert.equal(api.recordsList[0].config.backfill_start,"2026-12-03T11:00:00Z");
});

test("Gmail first configuration and paused edits retain enabled intent",async()=>{
 for(const saved of [false,true]){
  const api=gmailFixture({saved,enabled:false}),ui=await launch(api);await open(ui);
  if(!saved){ui.el("notification-polling-channel").open=true;ui.el("notification-polling-enabled").checked=true;await ui.el("notification-polling-enabled").emit("change");}
  await check(ui,"include_any","other");await save(ui);
  assert.equal(api.recordsList[0].config.enabled,!saved);assert.equal(api.recordsList[0].config.version,2);assert.ok(api.recordsList[0].config.backfill_start);
 }
});

test("Gmail missing IDs stay selected, failure never asserts deletion, and pause works while loading",async()=>{
 const filter={include_any:["gone-include"],exclude_any:["gone-exclude"]},api=gmailFixture({filter}),ui=await launch(api);await open(ui);
 assert.match(text(ui.el("gmail-notification-filter")),/标签不可用：gone-include/);assert.match(text(ui.el("gmail-notification-filter")),/排除标签已失效，相关邮件可能被接收/);
 const original=api.hook;let finish;api.hook=(path,body)=>path.endsWith("gmail-labels") ? new Promise(resolve=>{finish=resolve;}) : original(path,body);
 await ui.el("gmail-label-refresh").emit("click");await ui.refresh();
 assert.equal(choice(ui,"include_any","work").disabled,true);
 assert.equal(ui.el("gmail-label-refresh").disabled,true,"observation cannot reenable native loading controls");assert.equal(inputs(ui).find(input=>input.type==="search").disabled,true);
 assert.doesNotMatch(text(ui.el("gmail-notification-filter")),/标签不可用：|排除标签已失效/);
 assert.equal(ui.el("notification-polling-enabled").disabled,false);ui.el("notification-polling-enabled").checked=false;await ui.el("notification-polling-enabled").emit("change");await save(ui);
 assert.equal(api.recordsList[0].config.enabled,false);assert.deepEqual(api.recordsList[0].config.label_filter,filter);finish({complete:true,labels:[]});await settle();
 api.hook=(path,body)=>{if(path.endsWith("gmail-labels"))throw Object.assign(Error("denied"),{code:"permission_denied"});return original(path,body);};
 await ui.el("close-notification").emit("click");await open(ui);assert.match(text(ui.el("gmail-notification-filter")),/拒绝读取.*本次无法核验标签/);assert.doesNotMatch(text(ui.el("gmail-notification-filter")),/标签不可用：|排除标签已失效/);
});

test("Gmail label drafts survive save failure and concurrent versions disable the old form",async()=>{
 const api=gmailFixture(),original=api.hook,ui=await launch(api);await open(ui);await check(ui,"include_any","other");
 api.hook=(path,body)=>{if(path.endsWith("notifications/configure"))throw Error("offline");return original(path,body);};await save(ui);
 assert.equal(choice(ui,"include_any","other").checked,true);assert.equal(ui.el("notification-polling-save").disabled,false);assert.equal(calls(api,"configure").length,1);
 api.recordsList[0].subscription_version++;api.recordsList[0].config.label_filter.include_any=[];await ui.refresh();
 assert.equal(choice(ui,"include_any","other").checked,true);assert.equal(ui.el("notification-polling-save").disabled,true);assert.match(text(ui.el("notification-polling")),/设置已变化/);await save(ui);assert.equal(calls(api,"configure").length,1);
});

for(const change of ["close","member","account","service","room"])test(`Gmail discards late labels after ${change} changes`,async()=>{
 const api=gmailFixture(),original=api.hook;let finish;
 api.hook=(path,body)=>path.endsWith("gmail-labels") ? new Promise(resolve=>{const result=original(path,body);finish=()=>resolve(result);}) : original(path,body);
 const ui=await launch(api);await open(ui);const old=ui.el("gmail-notification-filter");
 if(change==="close")await ui.el("close-notification").emit("click");
 if(change==="member"){await ui.el("close-notification").emit("click");await openMemberInbox(ui,"member-b");}
 if(change==="account"){api.platforms[0].version++;await ui.refresh();}
 if(change==="service"){api.epoch="new-manager";await ui.refresh();}
 if(change==="room"){api.runtimeEpoch="new-runtime";await ui.refresh();}
 finish();await settle();assert.doesNotMatch(text(old),/工作 \/ Work/);assert.equal(calls(api,"configure").length,0);
});

test("Gmail name search handles no matches and no custom labels without losing unavailable choices",async()=>{
 const api=gmailFixture({filter:{include_any:["unavailable"],exclude_any:[]}});api.labels=api.labels.filter(label=>label.type==="system");
 const ui=await launch(api);await open(ui);assert.match(text(ui.el("gmail-notification-filter")),/没有自定义标签/);
 const search=inputs(ui).find(input=>input.type==="search");search.value="nothing-matches";await search.emit("input");assert.match(text(ui.el("gmail-notification-filter")),/没有匹配的标签/);
 await check(ui,"include_any","unavailable",false);await save(ui);assert.deepEqual(api.recordsList[0].config.label_filter.include_any,[]);
});

test("Gmail incomplete directory and quota errors preserve the draft and allow explicit retry",async()=>{
 for(const failure of ["incomplete","rate_limited","quota_exceeded"]){
  const api=gmailFixture(),original=api.hook;
  api.hook=(path,body)=>{if(path.endsWith("gmail-labels")){if(failure==="incomplete")return {...original(path,body),complete:false};throw Object.assign(Error(failure),{code:failure});}return original(path,body);};
  const ui=await launch(api);await open(ui);assert.match(text(ui.el("gmail-notification-filter")),/本次无法核验标签；已选规则保留/);assert.equal(choice(ui,"include_any","work").checked,true);
  api.hook=original;await ui.el("gmail-label-refresh").emit("click");await settle();assert.equal(choice(ui,"include_any","work").checked,true);assert.match(text(ui.el("gmail-notification-filter")),/工作 \/ Work/);assert.equal(calls(api,"configure").length,0);
 }
});

test("Gmail selection limit and overlapping groups stay enforced through observation",async()=>{
 const ids=Array.from({length:100},(_,i)=>`id-${i}`),api=gmailFixture({filter:{include_any:ids,exclude_any:[]}});
 api.labels.push(...ids.map(id=>({id,name:id,type:"user"})));
 const ui=await launch(api);await open(ui);await ui.refresh();assert.equal(choice(ui,"include_any","other").disabled,true);assert.equal(choice(ui,"exclude_any","id-1").disabled,true);
 await check(ui,"include_any","id-1",false);assert.equal(choice(ui,"include_any","other").disabled,false);await check(ui,"exclude_any","id-1");
 assert.equal(choice(ui,"include_any","id-1").disabled,true);await save(ui);assert.equal(api.recordsList[0].config.label_filter.include_any.length,99);assert.deepEqual(api.recordsList[0].config.label_filter.exclude_any,["id-1"]);
});

test("Gmail summary stays compact for long display names",()=>{
 assert.equal(gmailLabelFilterSummary({include_any:["long"],exclude_any:[]},[{id:"long",name:"长名称".repeat(100),type:"user"}]),"包含 1 个标签");
});
