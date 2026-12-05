import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle} from "./web_app_harness.mjs";
import {gitlabSettingsFixture} from "./gitlab_settings_fixture.mjs";
import {larkSettingsFixture} from "./lark_settings_fixture.mjs";
import {scionSettingsFixture} from "./scion_settings_fixture.mjs";

const cases=[
  ["GitLab",gitlabSettingsFixture,"gl"],
  ["飞书",()=>{const api=larkSettingsFixture();api.platforms[0].cli_profile={version:1,executable:"/fixture/lark-cli",profile:"explicit",brand:"feishu",cli_version:"1.0.99"};return api;},"lark-connection"],
  ["Scion",()=>{const api=scionSettingsFixture(),item=api.platforms.find(p=>p.id==="scion"),p=item.cli_profile;item.cli_profile={version:p.version,executable:p.executable,profile:p.profile,brand:p.brand,cli_version:p.cli_version};return api;},"scion"],
];
async function edit(api,id){const ui=await launch(api);await ui.el("open-settings").emit("click");await ui.el("platforms-list").children.find(row=>row.dataset.platformId===id).emit("click");await settle();return ui;}
for(const [label,make,id] of cases)test(`${label} details save only changed nonempty settings and explain referenced deletion`,async()=>{
  const api=make(),item=api.platforms.find(p=>p.id===id);item.references=[{room_id:"R",room_instance:"instance-R",name:"工作会话"}];
  const ui=await edit(api,id);
  assert.equal(ui.el("connection-title").textContent,`${label}设置`);
  assert.equal(ui.el("connection-provider-field").hidden,true);
  assert.equal(ui.el("connection-save").textContent,"保存更改");
  assert.equal(ui.el("connection-save").hidden,false);assert.equal(ui.el("connection-save").disabled,true);
  assert.equal(ui.el("connection-delete").hidden,false);assert.equal(ui.el("connection-delete").disabled,true);assert.equal(ui.el("connection-delete-hint").hidden,false);
  for(const [name,disabled] of [["新名称",false],[" ",true],[` ${item.name} `,true]]){ui.el("connection-name").value=name;await ui.el("connection-name").emit("input");assert.equal(ui.el("connection-save").disabled,disabled);}
  await ui.el("connection-form").emit("submit");
  assert.equal(api.calls.some(c=>/\/(save|login|logout|initialize|native-start)$/.test(c.path)),false,"opening and submitting unchanged details must not mutate the connection");
});

function gmailFixture(){
  const api=gitlabSettingsFixture(),previous=api.hook;
  api.guidance.push({provider:"gmail",label:"Gmail",allowed:true,authorization:true,onboarding:{label:"接入 Gmail",request:"帮我接入Gmail"}});
  const item={id:"gmail-account",provider:"gmail",name:"Gmail",url:"https://gmail.googleapis.com",version:1,credential_kind:"oauth",authorization_status:"active",validation:{status:"valid",username:"person@example.com"},references:[]};api.platforms.push(item);
  api.operation={operation_id:"a".repeat(32),platform_id:item.id,provider:"gmail",name:item.name,room_id:"R",room_instance:"instance-R",agent_id:"a",membership_id:"member-a",source_seq:1,source_author:{kind:"human",id:"tester"},created_at:"2026-12-05T01:00:00Z",version:1,status:"completed",result_version:1,stage:"complete",target_available:true,application:{status:"applied"},authorization:{status:"applied"},connection:{status:"connected"},interaction:{id:"a".repeat(32),kind:"gmail_authorization"},native_view:{application_ready:true,email:"person@example.com",tool_status:"enabled",notifications:"enabled"}};
  api.hook=(path,body)=>{
    if(path==="/v1/platforms/interactions/list")return {interactions:[structuredClone(api.operation)]};
    if(path==="/v1/platforms/save"){assert.equal(body.version,item.version);Object.assign(item,{name:body.name,version:item.version+1});return structuredClone(item);}
    return previous(path,body);
  };
  return api;
}
test("Gmail existing details save the name without onboarding or authorization and preserve the draft across reads",async()=>{
  const api=gmailFixture(),ui=await edit(api,"gmail-account"),form=ui.el("connection-fields").children.find(el=>el.className?.includes("gmail-settings")),card=form.children[3].children[0];
  assert.equal(ui.el("connection-title").textContent,"Gmail设置");assert.equal(ui.el("connection-name").readOnly,false);
  assert.equal(ui.el("connection-save").disabled,true);assert.equal(ui.el("connection-actions").hidden,false);
  assert.equal(form.children[1].children[0].hidden,true);assert.equal(form.children[1].children[1].hidden,true);
  ui.el("connection-name").value="私人邮箱";await ui.el("connection-name").emit("input");assert.equal(ui.el("connection-save").disabled,false);
  await ui.reads.interactions();assert.equal(ui.el("connection-name").value,"私人邮箱");assert.equal(form.children[3].children[0],card);
  await ui.el("connection-form").emit("submit");
  assert.equal(api.platforms.find(p=>p.id==="gmail-account").name,"私人邮箱");
  assert.equal(api.calls.filter(c=>c.path==="/v1/platforms/save").length,1);
  assert.equal(api.calls.some(c=>/\/(native-start|native-authorize|native-stop|bind|configure)$/.test(c.path)),false);
});
test("Gmail active or unconfirmed operations block detail writes",async()=>{
  const api=gmailFixture();api.operation.status="waiting";api.operation.stage="authorization";
  const ui=await edit(api,"gmail-account");
  assert.equal(ui.el("connection-name").readOnly,true);assert.equal(ui.el("connection-save").disabled,true);assert.equal(ui.el("connection-delete").disabled,true);
  await ui.el("connection-form").emit("submit");assert.equal(api.calls.some(c=>c.path==="/v1/platforms/save"),false);
});
test("Gmail observation failure blocks edits until the original operation is read back",async()=>{
  const api=gmailFixture(),ui=await edit(api,"gmail-account"),previous=api.hook;
  ui.el("connection-name").value="名称草稿";await ui.el("connection-name").emit("input");
  api.hook=(path,body)=>{if(path==="/v1/platforms/interactions/list")throw Error("offline");return previous(path,body);};
  await ui.reads.interactions();
  assert.equal(ui.el("connection-save").disabled,true);assert.equal(ui.el("connection-delete").disabled,true);
  await ui.el("connection-form").emit("submit");assert.equal(api.calls.some(c=>c.path==="/v1/platforms/save"),false);
  api.hook=previous;await ui.reads.interactions();
  assert.equal(ui.el("connection-name").value,"名称草稿");assert.equal(ui.el("connection-save").disabled,false);
  assert.equal(api.calls.some(c=>/\/(native-start|native-authorize)$/.test(c.path)),false);
});
