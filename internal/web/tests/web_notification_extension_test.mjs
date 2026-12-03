import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle,openMemberInbox} from "./web_app_harness.mjs";
import {fixture,target} from "./web_member_platform_fixture.mjs";

function setup(provider="controlled") {
 const api=fixture({empty:true}),records=[];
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
 };
 return {api,records};
}
async function open(ui){await openMemberInbox(ui,"member-a");await ui.openNotificationSource(ui.el("room-menu-label"),"polling","account",target("a"));}
for(const provider of ["controlled","another-platform"])test(`selected source config, stop and sync use observed source: ${provider}`,async()=>{
 const {api,records}=setup(provider),ui=await launch(api);await open(ui);
 assert.equal(ui.el("notification-polling-interval").value,"3");
 ui.el("notification-polling-enabled").checked=true;ui.el("notification-polling-interval").value="7";
 await ui.el("notification-polling").emit("submit");await settle();
 assert.equal(records.length,1);assert.equal(records[0].config.interval_seconds,7);assert.equal(records[0].subscription_version,1);
 await ui.el("notification-polling-sync").emit("click");await settle();
 assert.equal(api.calls.filter(c=>c.path.endsWith("notifications/sync")).length,1);
 ui.el("notification-polling-enabled").checked=false;await ui.el("notification-polling").emit("submit");await settle();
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
