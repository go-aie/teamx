import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle,openMemberInbox} from "./web_app_harness.mjs";
import {fixture,target} from "./web_member_platform_fixture.mjs";

function setup(provider="controlled",group=false) {
 const api=fixture({empty:true,group}),records=[];
 api.platforms=[{id:"account",provider,name:"Alice",version:2,supports_notifications:true,url:"https://accounts.invalid",validation:{status:"valid",username:"alice"}}];
 api.platformGuidance=[{provider,allowed:true,notification_settings:[{label:"账号更新",channel:"updates",min_interval:1,max_interval:3600,config:{schema:1,platform_id:"",target:{},enabled:false,interval_seconds:3}}]}];
 api.tools.catalog=[{name:provider+"-reader",provider}];
 api.hook=(path,body)=>{
  if(path.startsWith("/v1/platform/notifications?"))return {subscriptions:structuredClone(records),retired_subscriptions:[],gitlab_platforms:[]};
  if(path==="/v1/platform/notifications/configure") {
   assert.equal(body.provider,provider);assert.equal(body.channel,"updates");assert.deepEqual(body.config.target,target("a"));
   const previous=records[0];assert.equal(body.subscription_version,previous?.subscription_version || 0);
   const view={provider,channel:"updates",platform_id:"account",target:body.config.target,config:structuredClone(body.config),subscription_id:"subscription",subscription_version:body.subscription_version+1,status:"running"};records.splice(0,records.length,view);return structuredClone(view);
  }
  if(path==="/v1/platform/notifications/sync")return structuredClone(records[0]);
  if(path==="/v1/platforms/onboarding/apply") {
   const op=api.operations.get(body.operation_id),spec=op.input;
   if(!records.length)records.push({provider,channel:"updates",platform_id:"account",target:target("a"),config:{...structuredClone(api.platformGuidance[0].notification_settings[0].config),platform_id:"account",target:target("a"),enabled:spec.notifications},subscription_id:"subscription",subscription_version:1,status:"running"});
   if(![...api.tools.bindings,...api.tools.disabled].some(b=>b.platform_id==="account"))api.tools.bindings.push({agent_id:spec.agent_id,membership_id:spec.membership_id,tool:provider+"-reader",platform_id:"account"});
   op.connection.status="connected";op.notifications={status:"applied",version:records[0].subscription_version};op.tool={status:"applied",version:1};return structuredClone(op);
  }
 };
 return {api,records};
}
async function open(ui){await openMemberInbox(ui,"member-a");await ui.openNotificationSource(ui.el("room-menu-label"),"polling","account",target("a"));}
for(const provider of ["controlled","another-platform","gmail"])test(`Add enables declared notifications and tools through durable onboarding: ${provider}`,async()=>{
 const {api,records}=setup(provider),ui=await launch(api);
 await openMemberInbox(ui,"member-a");await ui.el("member-notification-add-toggle").emit("click");
 const row=ui.el("member-notification-add-options").children.find(row=>row.dataset.platformId==="account");
 await row.children[1].children.find(button=>button.dataset.action==="add").emit("click");await settle();
 const prepare=api.calls.find(c=>c.path==="/v1/platforms/onboarding/prepare");
 assert.equal(prepare.body.provider,provider);assert.equal(prepare.body.notifications,true);assert.equal(prepare.body.tool,true);assert.equal(prepare.body.preserve_existing,true);
 assert.equal(api.calls.filter(c=>c.path==="/v1/platforms/onboarding/apply").length,1);
 assert.equal(records[0].config.enabled,true);assert.deepEqual(records[0].config.target,target("a"));
 assert.equal(api.tools.bindings[0].tool,provider+"-reader");
 assert.equal(ui.el("member-notification-add-picker").hidden,true);
 assert.equal(api.calls.some(c=>c.path==="/v1/tools/bind" || c.path==="/v1/platform/notifications/configure"),false);
});
for(const provider of ["controlled","another-platform"])test(`selected source config, stop and sync use observed source: ${provider}`,async()=>{
 const {api,records}=setup(provider),ui=await launch(api);await open(ui);
 assert.equal(ui.el("notification-polling-interval").value,"3");
 ui.el("notification-polling-enabled").checked=true;ui.el("notification-polling-interval").value="7";
 await ui.el("notification-polling").emit("submit");await settle();
 assert.equal(records.length,1);assert.equal(records[0].config.interval_seconds,7);assert.equal(records[0].subscription_version,1);
 await ui.el("notification-polling-sync").emit("click");await settle();
 assert.equal(api.calls.filter(c=>c.path.endsWith("notifications/sync")).length,1);
 ui.el("notification-polling-enabled").checked=false;await ui.el("notification-polling-enabled").emit("change");await ui.el("notification-polling").emit("submit");await settle();
 assert.equal(records[0].config.enabled,false);assert.equal(records[0].subscription_version,2);
 assert.equal(api.calls.some(c=>c.path.startsWith("/v1/platform/gitlab/notifications")),false);
 await ui.el("close-notification").emit("click");assert.equal(ui.el("notification-polling"),undefined);
});

test("source editor ignores late write after member navigation and never replays",async()=>{
 const {api}=setup(),original=api.hook;let finish;
 api.hook=(path,body)=>path.endsWith("notifications/configure") ? new Promise(resolve=>{finish=()=>resolve(original(path,body));}) : original(path,body);
 const ui=await launch(api);await open(ui);ui.el("notification-polling-enabled").checked=true;
 await ui.el("notification-polling").emit("submit");await settle();
 const old=ui.el("notification-polling");await ui.el("close-notification").emit("click");await openMemberInbox(ui,"member-b");finish();await settle();
 assert.equal(old.parentElement,null);assert.equal(ui.el("notification-polling"),undefined);
 assert.equal(api.calls.filter(c=>c.path.endsWith("notifications/configure")).length,1);
});

test("missing selected contribution disposes controls without writing",async()=>{
 const {api}=setup(),ui=await launch(api);await open(ui);api.platformGuidance=[];await ui.refresh();
 assert.equal(ui.el("notification-polling"),undefined);assert.equal(api.calls.filter(c=>c.path.endsWith("notifications/configure")).length,0);
});

test("a dirty source edit retains its observed version when another writer changes it",async()=>{
 const {api,records}=setup(),ui=await launch(api);await open(ui);
 ui.el("notification-polling-enabled").checked=true;await ui.el("notification-polling").emit("submit");await settle();
 const interval=ui.el("notification-polling-interval");interval.value="12";await interval.emit("input");
 records[0].subscription_version++;records[0].config.interval_seconds=21;
 await ui.refresh();
 assert.equal(ui.el("notification-polling-interval").value,"12");assert.equal(ui.el("notification-polling-save").disabled,true);
 assert.equal(api.calls.filter(c=>c.path.endsWith("notifications/configure")).length,1);
});

test("Gmail separates settings and diagnostics while preserving the saved baseline",async()=>{
 const {api,records}=setup("gmail"),ui=await launch(api);await open(ui);
 assert.equal(ui.el("notification-polling-advanced").open,false);assert.equal(ui.el("notification-polling-diagnostics").open,false);
 assert.equal(ui.el("notification-polling-save").textContent,"保存设置");
 assert.equal(ui.el("notification-polling-title").textContent,"收件箱新邮件");
 assert.equal(ui.el("notification-polling-channel").contains(ui.el("notification-polling-enabled")),true);
 assert.equal(ui.el("notification-attention").parentElement,ui.el("notification-polling-attention-slot"));
 assert.equal(ui.el("notification-polling-advanced").contains(ui.el("gmail-notification-start")),true);
 assert.equal(ui.el("notification-polling-diagnostics").contains(ui.el("notification-polling-sync")),true);
 ui.el("gmail-notification-start").value="2026-12-03 19:00:00";await ui.el("gmail-notification-start").emit("input");
 ui.el("notification-polling-enabled").checked=true;await ui.el("notification-polling").emit("submit");await settle();
 const baseline=records[0].config.backfill_start;assert.ok(baseline);records[0].baseline=baseline;records[0].error_code="reauthorization_required";await ui.refresh();
 assert.equal(ui.el("notification-polling-save").disabled,true);assert.equal(ui.el("notification-polling-sync").disabled,false);
 assert.equal(ui.el("notification-polling-state").hidden,true,"normal reception has no duplicate visible status");
 ui.el("notification-polling-channel").open=false;await ui.refresh();assert.equal(ui.el("notification-polling-channel").open,false,"observation preserves the user's disclosure choice");
 assert.equal(ui.el("gmail-notification-start").parentElement.hidden,true);assert.equal(ui.el("gmail-notification-start-locked").hidden,false);
 assert.equal(ui.el("gmail-notification-attention").hidden,false);assert.equal(ui.el("notification-polling-diagnostics").contains(ui.el("gmail-notification-attention")),false);
 ui.el("notification-polling-enabled").checked=false;await ui.el("notification-polling-enabled").emit("change");assert.equal(ui.el("notification-polling-save").disabled,false);await ui.el("notification-polling").emit("submit");await settle();
 assert.equal(records[0].config.backfill_start,baseline);assert.equal(records[0].config.enabled,false);
 assert.equal(api.calls.filter(c=>c.path.endsWith("notifications/configure")).length,2);
 await ui.el("close-notification").emit("click");assert.equal(ui.el("notification-attention").parentElement,ui.el("notification-body-attention"));
 await open(ui);assert.equal(ui.el("notification-attention").parentElement,ui.el("notification-polling-attention-slot"));
});

test("Gmail interval and pause edits preserve filters saved through the member CLI",async()=>{
 const {api,records}=setup("gmail"),filter={include_any:["work","IMPORTANT"],exclude_any:["CATEGORY_SOCIAL"]};
 const config={version:2,platform_id:"account",target:target("a"),enabled:true,label:"INBOX",interval_seconds:60,backfill_seconds:0,backfill_start:"2026-12-03T11:00:00Z",label_filter:structuredClone(filter)};
 records.push({provider:"gmail",channel:"updates",platform_id:"account",target:target("a"),config,subscription_id:"subscription",subscription_version:4,status:"running",baseline:config.backfill_start});
 const ui=await launch(api);await open(ui);
 ui.el("notification-polling-interval").value="75";await ui.el("notification-polling-interval").emit("input");
 await ui.el("notification-polling").emit("submit");await settle();
 ui.el("notification-polling-enabled").checked=false;await ui.el("notification-polling-enabled").emit("change");
 await ui.el("notification-polling").emit("submit");await settle();
 assert.equal(records[0].config.interval_seconds,75);assert.equal(records[0].config.enabled,false);
 assert.deepEqual(records[0].config.label_filter,filter);assert.equal(records[0].config.backfill_start,config.backfill_start);
 const writes=api.calls.filter(c=>c.path.endsWith("notifications/configure"));assert.equal(writes.length,2);
 for(const write of writes){assert.equal(write.body.config.version,2);assert.deepEqual(write.body.config.label_filter,filter);}
});

test("assistant Room polling requires opt-in even when the provider defaults to enabled",async()=>{
 const {api,records}=setup("controlled",true);
 api.platformGuidance[0].notification_settings[0].config.enabled=true;
 const ui=await launch(api);await open(ui);
 const enabled=ui.el("notification-polling-enabled");
 assert.equal(enabled.checked,false);assert.equal(ui.el("notification-polling-save").disabled,true);
 await ui.el("notification-polling").emit("submit");await settle();
 assert.equal(records.length,0);
 enabled.checked=true;await enabled.emit("change");await ui.el("notification-polling").emit("submit");await settle();
 assert.equal(records.length,1);assert.equal(records[0].config.enabled,true);
 assert.deepEqual(records[0].config.target,target("a"));assert.equal(api.tools.bindings.length,0);
});
