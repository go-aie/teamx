import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle,openMemberInbox} from "./web_app_harness.mjs";
import {fixture} from "./web_member_platform_fixture.mjs";

function accountFixture(provider="controlled") {
 const api=fixture({empty:true});
 const template={version:1,executable:`/controlled/${provider}`,profile:"",brand:"controlled",cli_version:"1"};
 api.platformGuidance=[{provider,label:"Controlled account",allowed:true,tasks:["connect","tools"],profile_settings:{label:"Account profile",template}}];
 api.platforms.length=0;api.tools.catalog=[{name:provider+"-reader",provider}];
 api.hook=(path,body)=>{
  if(path==="/v1/platforms/save"){
   const old=api.platforms.find(p=>p.id===body.id),saved={...old,...structuredClone(body),version:body.version+1,credential_kind:"cli_profile",supports_notifications:false,validation:{status:"unverified"}};
   api.platforms=api.platforms.filter(p=>p.id!==saved.id);api.platforms.push(saved);return structuredClone(saved);
  }
  if(path==="/v1/platforms/verify"){
   const c=api.platforms.find(p=>p.id===body.id);c.version++;c.validation={status:"valid",username:c.cli_profile.profile};return structuredClone(c);
  }
  if(path==="/v1/tools/bind"){
   api.tools.bindings=api.tools.bindings.filter(b=>b.platform_id!==body.binding.platform_id || b.membership_id!==body.binding.membership_id);
   if(body.enabled)api.tools.bindings.push(structuredClone(body.binding));api.tools.revision++;return structuredClone(api.tools);
  }
 };
 return api;
}
async function newConnection(ui,account="alice"){
 await ui.el("open-settings").emit("click");await ui.el("connection-new").emit("click");
 ui.el("connection-name").value=account;ui.el("connection-url").value="https://accounts.invalid";ui.el("connection-profile-reference").value=account;
}

for(const provider of ["controlled","other-account"]){
 test(`profile contribution saves and verifies through normal UI: ${provider}`,async()=>{
  const api=accountFixture(provider),ui=await launch(api);await newConnection(ui);
  assert.equal(ui.el("connection-provider").value,provider);
  assert.equal(ui.el("onboarding-options").hidden,true);
  await ui.el("connection-form").emit("submit");await settle();
  const save=api.calls.find(c=>c.path==="/v1/platforms/save");assert.equal(save.body.provider,provider);assert.equal(save.body.cli_profile.profile,"alice");
  assert.equal(api.calls.filter(c=>c.path==="/v1/platforms/verify").length,1);
  assert.equal(api.calls.some(c=>/\/(gitlab|lark|scion)\//.test(c.path)),false);
  assert.match(ui.el("platforms-feedback").textContent,/账号验证成功/);
  assert.equal(ui.el("connection-profile-reference"),undefined);
  await ui.el("platforms-list").children[0].emit("click");
  assert.equal(ui.el("connection-profile-reference").value,"alice");
  ui.el("connection-profile-reference").value="bob";
  await ui.el("connection-verify").emit("click");assert.match(ui.el("platforms-feedback").textContent,/先保存/);
 });
}

test("profile editor is disposed when its contribution disappears",async()=>{
 const api=accountFixture(),ui=await launch(api);await newConnection(ui);
 const input=ui.el("connection-profile-reference");api.platformGuidance=[];await ui.refresh();
 assert.equal(ui.el("connection-profile-reference"),undefined);assert.equal(ui.el("connection-form").hidden,true);
 assert.equal(api.calls.some(c=>c.path==="/v1/platforms/save"),false);
 assert.equal(input.parentElement?.parentElement,null);
});

test("profile save ignores a late response after a service change",async()=>{
 const api=accountFixture(),hook=api.hook;let finish;
 api.hook=(path,body)=>path==="/v1/platforms/save" ? new Promise(resolve=>{finish=()=>resolve({id:body.id,...body,version:1,credential_kind:"cli_profile",supports_notifications:false,validation:{status:"unverified"}});}) : hook(path,body);
 const ui=await launch(api);await newConnection(ui);const pending=ui.el("connection-form").emit("submit");await settle();
 api.epoch="replacement";await ui.refresh();finish();await pending;await settle();
 assert.equal(api.calls.filter(c=>c.path==="/v1/platforms/verify").length,0);
 assert.equal(ui.el("platforms-list").children.length,0);
});

test("tool-only platform addition uses the existing human binding owner",async()=>{
 const api=accountFixture(),template=api.platformGuidance[0].profile_settings.template;
 api.platforms.push({id:"account-a",name:"Alice",provider:"controlled",url:"https://accounts.invalid",version:2,credential_kind:"cli_profile",supports_notifications:false,cli_profile:{...template,profile:"alice"},validation:{status:"valid",username:"alice"}});
 const ui=await launch(api);await openMemberInbox(ui,"member-a");await ui.el("agent-tab-platforms").emit("click");await settle();
 await ui.el("member-notification-add-toggle").emit("click");
 const row=ui.el("member-notification-add-options").children.find(r=>r.dataset.platformId==="account-a");assert.ok(row);
 await row.children[1].children[1].emit("click");await settle();
 const bind=api.calls.find(c=>c.path==="/v1/tools/bind");assert.equal(bind.body.binding.tool,"controlled-reader");assert.equal(bind.body.binding.membership_id,"member-a");
 assert.equal(api.calls.some(c=>c.path==="/v1/platforms/onboarding/prepare"),false);
 assert.equal(api.tools.bindings.length,1);
});
