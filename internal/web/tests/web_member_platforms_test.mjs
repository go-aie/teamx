import {test} from "node:test";
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {launch,settle,openMemberInbox} from "./web_app_harness.mjs";
import {fixture,target,key} from "./web_member_platform_fixture.mjs";
const choice=(ui,id,action="settings")=>ui.el("member-notification-add-options").children.find(b=>b.dataset.platformId===id).children[1].children.find(b=>b.dataset.action===action);
const choose=async(ui,id)=>{await choice(ui,id).emit("click");};
const calls=(api,path)=>api.calls.filter(c=>c.path===path);
const row=(ui,id)=>ui.el("member-notification-platforms").children.find(r=>r.dataset.platformId===id);
const toolToggle=(ui,id)=>row(ui,id).children[1].children[2].children[0];

const directRoom=()=>({service_epoch:"manager",operator:"tester",teams:[],rooms:[{room_id:"R",room_instance:"instance-R",name:"助理",is_direct:true,status:"ready",service:{room_id:"R",room_instance:"instance-R",service_epoch:"runtime"}}]});

test("remote read access shows the saved account after a conflict and sends the selected device only on enable",async()=>{
 const api=fixture({empty:true}),room=directRoom(),device="d".repeat(64);
 room.rooms[0].remote_codex=true;
 api.members.splice(1);
 Object.assign(api.members[0],{remote:{name:"测试电脑"},runner:{kind:"codex",device,member_reads:true}});
 api.platforms.push({id:"mail",name:"Gmail",provider:"gmail",version:7,validation:{status:"valid",username:"reader@example.test"}});
 api.tools.catalog.push({name:"gmail",provider:"gmail",member_read:true});
 api.hook=(path,body)=>{
   if(path==="/v1/rooms")return room;
   if(path!=="/v1/tools/bind")return;
   if(calls(api,path).length===1)throw Object.assign(new Error("changed"),{code:"conflict"});
   api.tools.bindings=body.enabled?[body.binding]:[];
   return structuredClone(api.tools);
 };
 const ui=await launch(api);await ui.el("conversation-details").emit("click");await settle();
 const accounts=ui.el("agent-read-accounts"),toggle=()=>accounts.children[0].children[0];
 assert.equal(accounts.children.length,1);
 assert.match(ui.el("agent-read-notice").textContent,/测试电脑.*无法收回/);
 assert.equal(ui.el("agent-tab-platforms").hidden,true);
 for(const [enabled,saved] of [[true,false],[true,true],[false,false]]){
   const input=toggle();input.checked=enabled;await input.emit("change");await settle();
   const {body}=calls(api,"/v1/tools/bind").at(-1);
   assert.equal(body.binding.platform_id,"mail");
   assert.equal(body.binding.action_authorization,undefined);
   assert.equal(body.read_device,enabled?device:undefined);
   assert.equal(body.platform_version,enabled?7:0);
   assert.equal(toggle().checked,saved);
 }
 assert.equal(calls(api,"/v1/tools/bind").length,3);
});

for (const kind of ["codex","claude"]) test(`remote ${kind} group send binds only the selected account and group text grant`,async()=>{
 const api=fixture({empty:true}),room=directRoom(),device="d".repeat(64);
 room.rooms[0].remote_codex=true;
 api.members.splice(1);
 Object.assign(api.members[0],{remote:{name:"测试电脑"},runner:{kind,device,member_reads:true,member_sends:true}});
 Object.assign(api.tools.catalog.find(d=>d.provider==="lark"),{member_read:true,member_send:true});
 api.hook=(path,body)=>{
   if(path==="/v1/rooms")return room;
   if(path!=="/v1/tools/bind")return;
   api.tools.bindings=body.enabled?[body.binding]:[];
   return structuredClone(api.tools);
 };
 const ui=await launch(api);await ui.el("conversation-details").emit("click");await settle();
 const accounts=ui.el("agent-read-accounts");
 assert.equal(accounts.children.length,1);
 assert.match(accounts.children[0].children[1].textContent,/公司飞书.*逐次确认发送/);
 assert.match(ui.el("agent-read-notice").textContent,kind==="claude"?/发送回执.*Claude Code 和 OpenCSG/:/发送回执.*Codex/);
 for(const enabled of [true,false]){
   const input=accounts.children[0].children[0];
   input.checked=enabled;await input.emit("change");await settle();
   const {body}=calls(api,"/v1/tools/bind").at(-1);
   assert.equal(body.binding.platform_id,"lark");
   assert.equal(body.read_device,enabled?device:undefined);
   assert.deepEqual(body.binding.action_authorization,enabled?{version:1,revision:1,grants:[{operation:"message.send",target_kind:"object",object_type:"chat"}]}:undefined);
   assert.equal(accounts.children[0].children[0].checked,enabled);
 }
});

test("switching member tabs preserves an automatic pending tool read and completes the platform count",async()=>{
 const api=fixture();let release;
 api.members.splice(1);
 api.tools.bindings.push({agent_id:"a",membership_id:"member-a",tool:"gitlab",platform_id:"gl"});
 api.hook=path=>path==="/v1/rooms" ? directRoom() : undefined;
 const ui=await launch(api);
 api.hook=path=>path==="/v1/rooms" ? directRoom() : path.startsWith("/v1/tools/bindings?") ? new Promise(resolve=>{release=resolve;}) : undefined;
 await ui.el("close-activity").emit("click");await ui.el("conversation-details").emit("click");await settle();
 assert.equal(ui.el("activity-dialog").open,true);
 assert.equal(typeof release,"function");assert.ok(row(ui,"gl"));
 assert.equal(ui.el("member-platform-count").hidden,true);
 await ui.el("agent-tab-platforms").emit("click");await settle();
 release(structuredClone(api.tools));await settle();
 assert.equal(ui.el("member-platform-count").hidden,false);
 assert.equal(ui.el("member-notification-source-count").textContent,"2");
 assert.equal(toolToggle(ui,"gl").checked,true);assert.equal(toolToggle(ui,"gl").disabled,false);
 assert.equal(calls(api,"/v1/tools/bind").length,0);
});

test("reopening the same member while a tool read is pending reads into the new view",async()=>{
 const api=fixture(),releases=[];
 api.members.splice(1);
 api.hook=path=>path==="/v1/rooms" ? directRoom() : undefined;
 const ui=await launch(api),open=()=>ui.el("conversation-details").emit("click");
 api.hook=path=>path==="/v1/rooms" ? directRoom() : path.startsWith("/v1/tools/bindings?") ? new Promise(resolve=>releases.push(resolve)) : undefined;
 await ui.el("close-activity").emit("click");await open();await settle();
 assert.equal(releases.length,1);
 await ui.el("close-activity").emit("click");await open();await settle();
 releases[0](structuredClone(api.tools));await settle();
 assert.equal(releases.length,2);
 releases[1](structuredClone(api.tools));await settle();
 assert.equal(ui.el("member-platform-count").hidden,false);
 assert.equal(ui.el("member-notification-source-count").textContent,"2");
 assert.equal(calls(api,"/v1/tools/bind").length,0);
});

for(const id of ["gl","lark"])test(`platform ${id} shows account recovery only when its account needs attention`,async()=>{
 const api=fixture(),ui=await launch(api);await openMemberInbox(ui,"member-a");
 assert.equal(row(ui,id).children[3].hidden,true);
 api.platforms.find(p=>p.id===id).validation.status="failed";
 await ui.el("close-activity").emit("click");await ui.refresh();await openMemberInbox(ui,"member-a");
 const recovery=row(ui,id).children[3];assert.equal(recovery.children[0].textContent,"账号核验未通过");
 const action=recovery.children.find(b=>b.textContent==="核验账号");assert.ok(action);
 await action.emit("click");await settle();
 assert.equal(ui.el("settings-dialog").open,true);
 assert.equal(ui.el("connection-name").value,api.platforms.find(p=>p.id===id).name);
 assert.equal(calls(api,"/v1/tools/bind").length,0);
});

for(const id of ["gl","lark"])test(`platform ${id} reports a notification authentication failure without declaring current authorization expired`,async()=>{
 const api=fixture(),record=api.records.get(key(id,target("a")));
 if(id==="gl")record.todos.error_code="credential_rejected";else record.error_code="credential_rejected";
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 assert.equal(row(ui,id).children[3].children[0].textContent,"通知因认证失败暂停");
 assert.ok(row(ui,id).children[3].children.some(b=>b.textContent==="检查账号"));
 assert.equal(row(ui,id).children[2].hidden,true);
 assert.equal(ui.el("member-platform-issues").children.length,0);
});

test("confirmed expired OAuth authorization still requires reauthorization",async()=>{
 const api=fixture(),account=api.platforms.find(p=>p.id==="gl");
 account.credential_kind="oauth";account.authorization_status="expired";
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 const recovery=row(ui,"gl").children[3];
 assert.equal(recovery.children[0].textContent,"授权已失效");assert.equal(recovery.children[0].dataset.kind,"error");
 assert.equal(recovery.children[1].textContent,"重新授权");
});

for(const [code,reason] of [["credential_unavailable","通知因凭据问题暂停"],["credential_rejected","通知因认证失败暂停"]])test(`GitLab ${code} preserves the active account and clears after notification recovery`,async()=>{
 const api=fixture(),account=api.platforms.find(p=>p.id==="gl"),source=api.records.get(key("gl",target("a")));
 account.credential_kind="oauth";account.authorization_status="active";
 source.todos.status="credentials_invalid";source.todos.error_code=code;
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 const recovery=row(ui,"gl").children[3];
 assert.equal(recovery.children[0].textContent,reason);assert.equal(recovery.children[1].textContent,"检查账号");
 await recovery.children[1].emit("click");await settle();
 assert.equal(ui.el("settings-dialog").open,true);assert.equal(ui.el("connection-name").value,account.name);
 assert.equal(calls(api,"/v1/platforms/gitlab/login").length,0);
 delete source.todos.error_code;source.todos.status="running";await ui.refresh();
 assert.equal(row(ui,"gl").children[3].hidden,true);
});

for(const [code,reason,action] of [["permission_denied","缺少所需权限","查看权限"],["identity_mismatch","账号与连接不一致","核验账号"],["credential_unavailable","登录凭据不可用","重新授权"]])test(`account recovery explains ${code} without a generic account button`,async()=>{
 const api=fixture();api.records.get(key("lark",target("a"))).error_code=code;
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 const recovery=row(ui,"lark").children[3];
 assert.equal(recovery.children[0].textContent,reason);assert.equal(recovery.children[1].textContent,action);
 assert.equal(recovery.children[0].dataset.kind,"error");
 assert.equal(row(ui,"lark").children[2].hidden,true);
 await recovery.children[1].emit("click");await settle();
 assert.equal(ui.el("connection-name").value,"公司飞书");assert.equal(calls(api,"/v1/tools/bind").length,0);
});

function pendingLarkPermissions(reason="check_expired") {
 const api=fixture(),auth={version:1,revision:1,grants:[{operation:"message.reply",target_kind:"message",object_type:"message"}]};
 api.platforms.find(p=>p.id==="lark").cli_profile={version:1,executable:"/fixture/lark-cli",profile:"explicit",brand:"feishu",cli_version:"1.0.99"};
 api.tools.bindings.push({agent_id:"a",membership_id:"member-a",tool:"lark",platform_id:"lark",action_authorization:auth});
 api.tools.selections=[{agent_id:"a",membership_id:"member-a",platform_id:"lark",action_authorization:auth,availability:{capabilities:[{name:"message.read",state:"unchecked",reason_code:reason,next_action:"retry_check"}]}}];
 return api;
}

async function inspectLarkAccount(ui) {
 await ui.el("open-settings").emit("click");
 await ui.el("settings-tab-platforms").emit("click");
 await ui.el("platforms-list").children.find(b=>b.dataset.platformId==="lark").emit("click");await settle();
}

for(const reason of ["check_expired","check_missing"])test(`Lark ${reason} does not ask a healthy member to check permissions`,async()=>{
 const api=pendingLarkPermissions(reason),ui=await launch(api);await openMemberInbox(ui,"member-a");
 for(let i=0;i<2;i++){
  assert.equal(row(ui,"lark").children[3].hidden,true);assert.equal(row(ui,"lark").children[2].hidden,true);
  assert.equal(toolToggle(ui,"lark").checked,true);assert.equal(toolToggle(ui,"lark").disabled,false);
  assert.equal(ui.el("member-platform-issues").children.length,0);
  await ui.refresh();
 }
 assert.equal(calls(api,"/v1/platforms/lark/permissions").length,0);
 assert.equal(calls(api,"/v1/platforms/lark/login").length,0);
 assert.equal(calls(api,"/v1/tools/bind").length,0);
});

for(const reason of ["query_failed","invalid_response"])test(`Lark ${reason} still offers permission-check recovery`,async()=>{
 const api=pendingLarkPermissions(reason),ui=await launch(api);await openMemberInbox(ui,"member-a");
 const recovery=row(ui,"lark").children[3];
 assert.equal(recovery.hidden,false);assert.equal(recovery.children[0].textContent,"权限状态待刷新");
 assert.equal(recovery.children[1].textContent,"检查权限");
});

for(const [next,reason,action] of [["authorize_user","用户授权未完成","完成授权"],["configure_application","应用配置待完成","配置应用"]])test(`expired Lark snapshots do not hide ${next} gaps`,async()=>{
 const api=pendingLarkPermissions();
 api.tools.selections[0].availability.capabilities.push({name:"message.reply",state:"blocked",next_action:next});
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 const recovery=row(ui,"lark").children[3];assert.equal(recovery.hidden,false);
 assert.equal(recovery.children[0].textContent,reason);assert.equal(recovery.children[1].textContent,action);
});

for(const paused of [false,true])for(const blocked of [false,true])test(`Lark checks synchronize account and notification state (${paused ? "paused" : "unchecked"}/${blocked ? "blocked" : "ready"})`,async()=>{
 const api=pendingLarkPermissions();let finish;
 const source=api.records.get(key("lark",target("a")));
 if(paused){source.status="credentials_invalid";source.error_code="credential_rejected";}
 api.hook=path=>{
  if(path==="/v1/platforms/lark/discover")return {executable:"/fixture/lark-cli",profiles:[{name:"explicit",brand:"feishu",user:"Alice",tokenStatus:"valid"}]};
  if(path==="/v1/platforms/lark/permissions")return new Promise(resolve=>{finish=()=>{
   const capabilities=[blocked ? {name:"message.read",state:"blocked",reason_code:"user_scopes_missing",next_action:"authorize_user"} : {name:"message.read",state:"ready"}];
   source.status="running";delete source.error_code;
   api.tools.selections[0].availability.capabilities=capabilities;resolve({capabilities});
  };});
 };
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 if(paused){await row(ui,"lark").children[3].children[1].emit("click");await settle();}
 else await inspectLarkAccount(ui);
 assert.ok(finish);const reads=api.calls.filter(c=>c.path.startsWith("/v1/tools/bindings?")).length;
 if(paused)assert.equal(row(ui,"lark").children[3].children[0].dataset.kind,"error");
 else assert.equal(row(ui,"lark").children[3].hidden,true);
 finish();await settle();
 assert.equal(ui.el("settings-dialog").open,true);
 assert.equal(api.calls.filter(c=>c.path.startsWith("/v1/tools/bindings?")).length,reads+1);
 const recovery=row(ui,"lark").children[3];
 if(blocked){
  assert.equal(ui.el("connection-capability-status").textContent,"1 项权限待处理");
  assert.equal(recovery.hidden,false);assert.equal(recovery.children[0].textContent,"用户授权未完成");
  assert.equal(recovery.children[0].dataset.kind,"error");assert.equal(recovery.children[1].textContent,"完成授权");
 }else{
  assert.equal(ui.el("connection-capability-status").textContent,"账号权限已就绪");assert.equal(recovery.hidden,true);
 }
 assert.equal(calls(api,"/v1/tools/bind").length,0);
 assert.equal(calls(api,"/v1/platforms/lark/login").length,0);
});

test("Lark account success does not conceal a subscription that is still paused",async()=>{
 const api=pendingLarkPermissions(),source=api.records.get(key("lark",target("a")));
 source.status="credentials_invalid";source.error_code="credential_rejected";
 api.hook=path=>{
  if(path==="/v1/platforms/lark/discover")return {executable:"/fixture/lark-cli",profiles:[{name:"explicit",brand:"feishu",user:"Alice",tokenStatus:"valid"}]};
  if(path==="/v1/platforms/lark/permissions"){
   api.tools.selections[0].availability.capabilities=[{name:"message.read",state:"ready"}];
   return {capabilities:[{name:"message.read",state:"ready"}]};
  }
 };
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 await row(ui,"lark").children[3].children[1].emit("click");await settle();
 assert.equal(ui.el("connection-capability-status").textContent,"账号权限已就绪");
 const recovery=row(ui,"lark").children[3];
 assert.equal(recovery.hidden,false);assert.equal(recovery.children[0].textContent,"通知因认证失败暂停");
 assert.equal(calls(api,"/v1/tools/bind").length,0);
});

test("Lark verification refreshes subscriptions even while permission checks are pending",async()=>{
 const api=pendingLarkPermissions(),source=api.records.get(key("lark",target("a")));let finish;
 source.status="credentials_invalid";source.error_code="credential_rejected";
 api.hook=path=>{
  if(path==="/v1/platforms/lark/discover")return {executable:"/fixture/lark-cli",profiles:[{name:"explicit",brand:"feishu",user:"Alice",tokenStatus:"valid"}]};
  if(path==="/v1/platforms/lark/permissions")return new Promise(resolve=>{finish=()=>resolve({capabilities:[]});});
  if(path==="/v1/platforms/verify"){
   const account=api.platforms.find(p=>p.id==="lark");account.version++;
   source.status="running";delete source.error_code;
   return structuredClone(account);
  }
 };
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 await row(ui,"lark").children[3].children[1].emit("click");await settle();
 await ui.el("connection-account-reverify").emit("click");await settle();
 assert.equal(source.status,"running");
 assert.equal(row(ui,"lark").children[3].hidden,true);
 assert.equal(calls(api,"/v1/platforms/verify").length,1);assert.equal(calls(api,"/v1/tools/bind").length,0);
 finish();await settle();
});

test("a rejected Lark account check keeps the paused warning and offers explicit reauthorization",async()=>{
 const api=pendingLarkPermissions(),source=api.records.get(key("lark",target("a")));
 source.status="credentials_invalid";source.error_code="credential_rejected";
 api.hook=path=>{
  if(path==="/v1/platforms/lark/discover")return {executable:"/fixture/lark-cli",profiles:[{name:"explicit",brand:"feishu",user:"Alice",tokenStatus:"valid"}]};
  if(path==="/v1/platforms/lark/permissions")throw Object.assign(Error("rejected"),{code:"credential_rejected"});
 };
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 await row(ui,"lark").children[3].children[1].emit("click");await settle();
 assert.match(ui.el("connection-capability-status").textContent,/认证失败/);
 assert.equal(ui.el("connection-capability-status").dataset.kind,"error");assert.equal(ui.el("connection-authorize").hidden,false);
 assert.equal(ui.el("connection-account-state").textContent,"检查未通过");assert.equal(ui.el("connection-account-state").dataset.kind,"error");
 assert.equal(row(ui,"lark").children[3].children[0].textContent,"通知因认证失败暂停");
 assert.equal(calls(api,"/v1/platforms/lark/login").length,0);assert.equal(calls(api,"/v1/tools/bind").length,0);
});

test("member tabs start with profile, then platforms, notifications, rules and activity",async()=>{
 const html=await readFile(new URL("../assets/index.html",import.meta.url),"utf8");
 const tabs=html.slice(html.indexOf('id="agent-tabs"'),html.indexOf('id="platforms-member-view"'));
 assert.deepEqual([...tabs.matchAll(/id="agent-tab-([^"]+)"/g)].map(m=>m[1]),["profile","platforms","inbox","policy","activity"]);
 assert.ok(html.indexOf('id="platforms-member-view"')<html.indexOf('id="member-notification-sources"'));
 assert.doesNotMatch(html,/id="agent-tab-tools"|id="tools-member-view"/);
 const inbox=html.slice(html.indexOf('id="inbox-member-view"'),html.indexOf('id="policy-member-view"'));
 assert.doesNotMatch(inbox,/id="member-notification-|role="switch"/);
 const api=fixture(),ui=await launch(api);await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();
 assert.equal(ui.el("agent-tab-profile").attributes["aria-selected"],"true");assert.equal(ui.el("agent-controls").hidden,false);assert.equal(ui.el("activity-body").hidden,true);assert.equal(calls(api,"/v1/member/activity").length,0);
 assert.equal(ui.el("member-notification-source-count").textContent,"2");assert.equal(api.tools.bindings.length,0);assert.equal(ui.el("platforms-member-view").hidden,true);
 await ui.el("agent-tab-platforms").emit("click");
 await ui.el("member-notification-add-toggle").emit("click");assert.equal(ui.el("member-notification-add-picker").hidden,false);assert.equal(ui.el("member-notification-add-toggle").attributes["aria-expanded"],"true");
 await ui.el("agent-tab-platforms").emit("keydown",{key:"ArrowRight"});await settle();assert.equal(ui.el("agent-tab-inbox").attributes["aria-selected"],"true");assert.equal(ui.el("platforms-member-view").hidden,true);
 await ui.el("agent-tab-inbox").emit("keydown",{key:"End"});await settle();assert.equal(ui.el("agent-tab-activity").attributes["aria-selected"],"true");
 await ui.el("agent-tab-activity").emit("keydown",{key:"ArrowRight"});await settle();assert.equal(ui.el("agent-tab-profile").attributes["aria-selected"],"true");
});
for(const notifications of [false,true])for(const tool of [false,true])test(`M4.5 add existing platform uses defaults with independent choices (${notifications}/${tool})`,async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");
 await choose(ui,"gl");assert.equal(ui.el("member-platform-add-notifications").checked,true);assert.equal(ui.el("member-platform-add-tool").checked,true);
 assert.equal(ui.el("gitlab-todos-enabled").checked,true);assert.equal(ui.el("notification-detail").open,true);
 for(const [id,value] of [["notifications",notifications],["tool",tool]]){ui.el(`member-platform-add-${id}`).checked=value;await ui.el(`member-platform-add-${id}`).emit("change");}
 await ui.el("member-platform-add-submit").emit("click");
 const sent=calls(api,"/v1/platforms/onboarding/prepare")[0].body;
 assert.equal(sent.preserve_existing,true);assert.equal(sent.notifications,notifications);assert.equal(sent.tool,tool);assert.equal(sent.gitlab?.todos.enabled,notifications ? true : undefined);assert.equal(sent.lark,undefined);
 assert.equal(sent.agent_id,"a");assert.equal(sent.membership_id,"member-a");assert.equal(sent.room_instance,"instance-R");assert.equal(sent.platform_id,"gl");
 assert.equal(api.records.get(key("gl",target())).config.enabled,notifications);assert.equal(toolToggle(ui,"gl").checked,tool);assert.equal(row(ui,"gl").children[1].children[1].checked,notifications);
 assert.equal(calls(api,"/v1/tools/bind").length,0);assert.equal(calls(api,"/v1/platform/gitlab/notifications/configure").length,0);
 assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,1);assert.match(ui.el("member-platform-add-result").textContent,/通知：已保存.*工具：已保存/);
});
test("M4.5 first custom notification draft waits for Add and keeps the Inbox position",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-b");await ui.el("inbox-next").emit("click");
 ui.el("inbox-member-view").scrollTop=220;const entries=ui.el("inbox-entries").children,reads=calls(api,"/v1/member/inbox").length;
 await choose(ui,"gl2");assert.equal(ui.el("notification-title").textContent,"添加 个人 GitLab");
 ui.el("gitlab-interval").value="80";await ui.el("gitlab-interval").emit("input");
 ui.el("gitlab-backfill").value="3600";await ui.el("gitlab-backfill").emit("change");
 assert.equal(api.records.size,0);assert.equal(calls(api,"/v1/platforms/onboarding/prepare").length,0);
 assert.equal(ui.el("inbox-page").textContent,"第 2 页");assert.equal(ui.el("inbox-member-view").scrollTop,220);assert.equal(ui.el("inbox-entries").children,entries);
 await ui.el("member-platform-add-submit").emit("click");const config=calls(api,"/v1/platforms/onboarding/prepare")[0].body.gitlab;
 assert.equal(ui.el("notification-detail").open,false);
 assert.equal(config.interval_seconds,80);assert.equal(config.backfill_seconds,3600);assert.deepEqual(config.target,target("b"));assert.equal(calls(api,"/v1/member/inbox").length,reads);
});
test("M4.5 a tool-only platform initializes notifications without changing its saved tool choice",async()=>{
 const api=fixture();api.tools.disabled.push({agent_id:"b",membership_id:"member-b",tool:"gitlab",platform_id:"gl2"});
 const ui=await launch(api);await openMemberInbox(ui,"member-b");const input=row(ui,"gl2").children[1].children[1];assert.equal(input.checked,false);input.checked=true;await input.emit("change");
 const spec=calls(api,"/v1/platforms/onboarding/prepare")[0].body;
 assert.equal(spec.skip_tool,true);assert.equal(spec.notifications,true);assert.equal(spec.gitlab,undefined);assert.equal(toolToggle(ui,"gl2").checked,false);assert.equal(api.tools.revision,0);
 assert.equal(api.records.get(key("gl2",target("b"))).config.todos.enabled,true);
});
test("M4.5 partial add results resume only unfinished steps",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"lark");
 api.hook=(path,body)=>{if(path==="/v1/platforms/onboarding/apply"){
  const op=api.operations.get(body.operation_id);op.connection.status="connected";op.notifications={status:"failed",error_code:"busy"};op.tool={status:"applied",version:1};api.tools.bindings.push({agent_id:"a",membership_id:"member-a",tool:"lark",platform_id:"lark"});api.tools.revision=1;return structuredClone(op);
 }};
 await ui.el("member-platform-add-submit").emit("click");assert.match(ui.el("member-platform-add-result").textContent,/通知：未完成.*工具：已保存/);
 assert.equal(toolToggle(ui,"lark").checked,true);assert.equal(ui.el("member-platform-add-retry").hidden,false);
 api.hook=null;await ui.el("member-platform-add-resume").emit("click");assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,1);
 await ui.el("member-platform-add-retry").emit("click");assert.equal(api.tools.revision,1);assert.equal(api.tools.bindings.length,1);assert.equal(calls(api,"/v1/platforms/onboarding/prepare").length,1);assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,2);
 assert.equal(api.records.get(key("lark",target())).config.private.scope,"all");assert.match(ui.el("member-platform-add-result").textContent,/通知：已保存/);
});
test("M4.5 unknown add keeps its durable operation and status reads do not replay",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"gl");
 api.hook=(path,body)=>{if(path==="/v1/platforms/onboarding/apply"){const op=api.operations.get(body.operation_id);op.connection.status="connected";op.notifications={status:"failed"};return Promise.reject(Error("lost"));}};
 await ui.el("member-platform-add-submit").emit("click");assert.match(ui.el("member-platform-add-result").textContent,/未确认.*不会自动重发/);
 assert.ok(ui.saved.get("teamx.platform-onboarding:tester"));await ui.el("member-platform-add-resume").emit("click");assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,1);
});
test("M4.5 a late add receipt cannot populate another member's platform controls",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"gl");let release;
 api.hook=(path,body)=>path==="/v1/platforms/onboarding/apply" ? new Promise(r=>release=()=>r({...api.operations.get(body.operation_id),connection:{status:"connected"},notifications:{status:"applied"},tool:{status:"applied"}})) : undefined;
 const adding=ui.el("member-platform-add-submit").emit("click");await settle();
 await openMemberInbox(ui,"member-b");release();await adding;assert.equal(ui.selectedAgent()?.membership_id,"member-b");assert.equal(ui.el("member-notification-platforms").children.length,0);assert.equal(ui.el("member-platform-add-selection").hidden,true);
});
test("M4.5 connecting a new platform fixes the member and exposes independent choices",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-b");
 await ui.el("notification-add-platform").emit("click");assert.equal(ui.el("settings-dialog").open,true);assert.equal(ui.el("onboarding-member").value,"member-b");assert.equal(ui.el("onboarding-member-field").hidden,true);
 assert.equal(ui.el("onboarding-notifications").checked,true);assert.equal(ui.el("onboarding-tool").checked,true);assert.equal(ui.el("onboarding-enable-options").hidden,false);
 await ui.el("close-settings").emit("click");assert.equal(ui.selectedAgent()?.membership_id,"member-b");assert.equal(ui.el("agent-tab-inbox").attributes["aria-selected"],"true");
});

test("M4.5 an unknown prepare is explicitly retried with the same durable ID",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"gl");
 api.hook=path=>path==="/v1/platforms/onboarding/prepare"?Promise.reject(Error("lost")):undefined;
 await ui.el("member-platform-add-submit").emit("click");assert.equal(calls(api,"/v1/platforms/onboarding/prepare").length,1);assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,0);
 const original=calls(api,"/v1/platforms/onboarding/prepare")[0].body;api.hook=null;
 await ui.el("member-platform-add-retry").emit("click");assert.deepEqual(calls(api,"/v1/platforms/onboarding/prepare")[1].body,original);assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,0);
 await ui.el("member-platform-add-retry").emit("click");
 assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,1);
 // The explicit continuation verifies the saved account and applies its steps.
 assert.equal(calls(api,"/v1/platforms/onboarding/prepare").length,2);
});

test("M4.5 restarting the page restores partial add receipts before permitting another add",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"gl");
 api.hook=(path,body)=>{if(path==="/v1/platforms/onboarding/apply"){
  const op=api.operations.get(body.operation_id);op.connection.status="connected";op.notifications={status:"failed"};op.tool={status:"applied",version:1};api.tools.bindings.push({agent_id:"a",membership_id:"member-a",platform_id:"gl",tool:"gitlab"});api.tools.revision=1;return structuredClone(op);
 }};
 await ui.el("member-platform-add-submit").emit("click");api.hook=null;
 const next=await launch(api,new Map(ui.saved));await openMemberInbox(next,"member-b");assert.match(next.el("member-platform-add-result").textContent,/有未完成的接入/);
 await openMemberInbox(next,"member-a");assert.match(next.el("member-platform-add-result").textContent,/通知：未完成.*工具：已保存/);assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,1);
 await next.el("member-platform-add-retry").emit("click");assert.equal(api.tools.revision,1);assert.equal(api.tools.bindings.length,1);assert.equal(calls(api,"/v1/platforms/onboarding/prepare").length,1);
});

test("M4.5 a rejected prepare retains the first draft and allows correction",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"gl");
 ui.el("gitlab-interval").value="80";await ui.el("gitlab-interval").emit("input");
 ui.el("gitlab-backfill").value="3600";await ui.el("gitlab-backfill").emit("change");
 api.hook=path=>path==="/v1/platforms/onboarding/prepare"?Promise.reject(Object.assign(Error("invalid"),{code:"request"})):undefined;
 await ui.el("member-platform-add-submit").emit("click");assert.match(ui.el("member-platform-add-result").textContent,/核对成员、平台与通知范围/);assert.equal(ui.el("member-platform-add-submit").disabled,false);
 assert.equal(ui.saved.has("teamx.platform-onboarding:tester"),false);assert.equal(ui.el("notification-detail").open,true);
 assert.equal(ui.el("gitlab-interval").value,80);assert.equal(ui.el("gitlab-backfill").value,"3600");assert.match(ui.el("notification-notice").textContent,/核对成员、平台与通知范围/);
 api.hook=null;await ui.el("member-platform-add-submit").emit("click");assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,1);
 assert.equal(calls(api,"/v1/platforms/onboarding/prepare").at(-1).body.gitlab.backfill_seconds,3600);
});

test("M4.5 returning to Activity preserves its tab and scroll and resumes read-only updates",async()=>{
 const api=fixture(),ui=await launch(api);await openMemberInbox(ui,"member-a");await ui.el("agent-tab-activity").emit("click");
 ui.el("activity-body").scrollTop=80;ui.el("platforms-member-view").scrollTop=40;
 await row(ui,"gl").children[0].emit("click");const reads=calls(api,"/v1/member/activity").length;
 await ui.refresh();assert.equal(calls(api,"/v1/member/activity").length,reads);
 await ui.el("close-notification").emit("click");await settle();assert.equal(ui.el("agent-tab-activity").attributes["aria-selected"],"true");assert.equal(ui.el("activity-body").scrollTop,80);assert.equal(ui.el("platforms-member-view").scrollTop,40);
 await ui.refresh();assert.ok(calls(api,"/v1/member/activity").length>reads);assert.equal(api.calls.some(c=>/member\/(run|enable)|inbox\/(read|confirm)/.test(c.path)),false);
});

test("platform Tab switches and manual refresh preserve Inbox snapshot, page, DOM and scroll",async()=>{
 const api=fixture(),ui=await launch(api);await openMemberInbox(ui,"member-a");await ui.el("inbox-next").emit("click");
 ui.el("inbox-member-view").scrollTop=180;const entries=ui.el("inbox-entries").children,reads=calls(api,"/v1/member/inbox").length;
 await ui.el("agent-tab-platforms").emit("click");assert.equal(ui.el("inbox-member-view").hidden,true);assert.equal(ui.el("platforms-member-view").hidden,false);
 await row(ui,"gl").children[0].emit("click");await ui.el("close-notification").emit("click");assert.equal(ui.el("agent-tab-platforms").attributes["aria-selected"],"true");
 await ui.el("agent-tab-inbox").emit("click");assert.equal(ui.el("inbox-page").textContent,"第 2 页");assert.equal(ui.el("inbox-entries").children,entries);assert.equal(ui.el("inbox-member-view").scrollTop,180);assert.equal(calls(api,"/v1/member/inbox").length,reads);
 await ui.el("inbox-reload").emit("click");assert.equal(ui.el("inbox-page").textContent,"第 2 页");assert.equal(calls(api,"/v1/member/inbox").length,reads+1);
});

test("Inbox empty-state Add opens the platforms Tab without consuming or refreshing messages",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-b");const reads=calls(api,"/v1/member/inbox").length;
 await ui.el("inbox-add-platform").emit("click");assert.equal(ui.el("agent-tab-platforms").attributes["aria-selected"],"true");assert.equal(ui.el("member-notification-add-picker").hidden,false);
 await ui.el("agent-tab-inbox").emit("click");assert.equal(calls(api,"/v1/member/inbox").length,reads);assert.equal(api.calls.some(c=>/member\/(run|enable)|inbox\/(read|confirm)/.test(c.path)),false);
});


test("platform quick add applies defaults in one click without opening settings",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");
 const option=ui.el("member-notification-add-options").children.find(r=>r.dataset.platformId==="gl");
 await option.emit("click");assert.equal(api.operations.size,0);
 const reads=api.calls.filter(c=>c.path.startsWith("/v1/platform/gitlab/notifications?")).length;
 await choice(ui,"gl","add").emit("click");
 const sent=calls(api,"/v1/platforms/onboarding/prepare")[0].body;
 assert.equal(sent.notifications,true);assert.equal(sent.tool,true);assert.equal(sent.gitlab,undefined);
 assert.equal(ui.el("notification-detail").open,false);assert.equal(ui.el("member-notification-add-picker").hidden,true);
 assert.equal(api.calls.filter(c=>c.path.startsWith("/v1/platform/gitlab/notifications?")).length,reads);
 assert.equal(api.records.get(key("gl",target())).config.todos.enabled,true);assert.equal(toolToggle(ui,"gl").checked,true);
});

test("cancelling first settings writes nothing and quick add ignores the cancelled history draft",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");
 await choose(ui,"gl");assert.equal(api.operations.size,0);
 ui.el("gitlab-backfill").value="3600";await ui.el("gitlab-backfill").emit("change");
 await ui.el("member-platform-add-cancel").emit("click");assert.equal(api.records.size,0);assert.equal(api.operations.size,0);
 await choose(ui,"gl");assert.equal(ui.el("gitlab-backfill").value,"0");await ui.el("member-platform-add-cancel").emit("click");
 await choice(ui,"gl","add").emit("click");const sent=calls(api,"/v1/platforms/onboarding/prepare")[0].body;
 assert.equal(sent.gitlab,undefined);assert.equal(api.records.get(key("gl",target())).config.backfill_seconds,0);
});

test("custom add validates history before writing, while tool-only add needs no notification form",async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"gl");
 ui.el("gitlab-backfill").value="custom";await ui.el("gitlab-backfill").emit("change");
 assert.equal(ui.el("member-platform-add-submit").disabled,true);await ui.el("member-platform-add-submit").emit("click");assert.equal(api.operations.size,0);
 ui.el("member-platform-add-notifications").checked=false;await ui.el("member-platform-add-notifications").emit("change");
 assert.equal(ui.el("notification-panel-gitlab").hidden,true);assert.equal(ui.el("member-platform-add-submit").disabled,false);
 await ui.el("member-platform-add-submit").emit("click");const sent=calls(api,"/v1/platforms/onboarding/prepare")[0].body;
 assert.equal(sent.notifications,false);assert.equal(sent.tool,true);assert.equal(sent.gitlab,undefined);
});

for(const provider of ["lark","scion"])test(`first ${provider} settings enable only supported capabilities`,async()=>{
 const api=fixture({empty:true});if(provider==="scion")api.platforms.push({id:"scion",provider:"scion",name:"Scion",url:"https://scion.invalid",validation:{status:"valid",username:"alice"}});
 const ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,provider);
 assert.equal(ui.el("member-platform-add-notifications").checked,provider==="lark");assert.equal(ui.el("member-platform-add-notifications").disabled,provider==="scion");
 assert.equal(ui.el("member-platform-add-tool").checked,true);assert.equal(ui.el("member-platform-add-submit").disabled,false);
 await ui.el("member-platform-add-submit").emit("click");const sent=calls(api,"/v1/platforms/onboarding/prepare")[0].body;
 assert.equal(sent.notifications,provider==="lark");assert.equal(sent.tool,true);
 if(provider==="lark"){assert.equal(sent.lark.enabled,true);assert.equal(sent.lark.private.scope,"all");assert.equal(sent.lark.groups.enabled,false);}
});
for(const status of ["not_applied","unknown"])test(`member onboarding renders schema 3 tool ${status} without replaying an unknown save`,async()=>{
 const api=fixture({empty:true});
 api.hook=(path,body)=>{
  if(path==="/v1/platforms/onboarding/apply"){
   const op=api.operations.get(body.operation_id);op.schema=3;op.connection.status="connected";op.notifications={status:"applied",version:1};op.tool={status,error_code:status==="not_applied"?"user_authorization_required":"submission_unconfirmed"};return structuredClone(op);
  }
 };
 const ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"lark");await ui.el("member-platform-add-submit").emit("click");
 assert.doesNotMatch(ui.el("member-platform-add-result").textContent,/undefined/);
 assert.match(ui.el("member-platform-add-result").textContent,status==="not_applied"?/尚未保存.*用户授权/:/保存结果待核对.*不会重放/);
 assert.equal(ui.el("member-platform-add-retry").hidden,status==="unknown");assert.equal(calls(api,"/v1/platforms/onboarding/apply").length,1);
});

test("member capability repair keeps existing action intent and exact member",async()=>{
 const api=fixture(),auth={version:1,revision:4,grants:[{operation:"message.send_self",target_kind:"object",object_type:"user"}]};
 api.tools.bindings.push({agent_id:"a",membership_id:"member-a",tool:"lark",platform_id:"lark",action_authorization:auth});
 api.tools.selections=[{agent_id:"a",membership_id:"member-a",platform_id:"lark",action_authorization:auth,availability:{capabilities:[{name:"message.send_self",configured:true,state:"blocked",reason_code:"self_evidence_stale",next_action:"verify_self"}]}}];
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 const repair=row(ui,"lark").children[3].children.find(c=>c.textContent==="修复能力");assert.ok(repair);
 await repair.emit("click");
 const sent=calls(api,"/v1/tools/bind").at(-1).body;
 assert.equal(sent.enabled,true);assert.equal(sent.binding.membership_id,"member-a");assert.equal(sent.binding.platform_id,"lark");assert.deepEqual(sent.binding.action_authorization,auth);assert.equal(sent.binding.capability_evidence,undefined);
});

for(const state of ["unchecked","unsupported"])test(`member platform links to account settings without duplicating ${state} capability details`,async()=>{
 const api=fixture(),auth={version:1,revision:1,grants:[{operation:"message.reply",target_kind:"message",object_type:"message"}]};
 api.tools.bindings.push({agent_id:"a",membership_id:"member-a",tool:"lark",platform_id:"lark",action_authorization:auth});
 api.tools.selections=[{agent_id:"a",membership_id:"member-a",platform_id:"lark",action_authorization:auth,availability:{capabilities:[{name:"message.reply",configured:true,state,reason_code:"account_pinning_unavailable",next_action:state==="unchecked"?"revalidate_account":undefined}]}}];
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 if(state==="unsupported") {
   assert.equal(row(ui,"lark").children[3].hidden,true);
   assert.equal(row(ui,"lark").children[3].children.length,0);
   return;
 }
 const settings=row(ui,"lark").children[3].children[1];
 assert.equal(row(ui,"lark").children[3].children[0].textContent,"账号需重新核验");
 assert.equal(settings.textContent,"核验账号");assert.equal(settings.attributes["aria-label"],"核验账号：公司飞书");
 assert.equal(row(ui,"lark").children[3].children.length,2);
 assert.equal(row(ui,"lark").children[2].hidden,true);
 await settings.emit("click");await settle();
 assert.equal(ui.el("settings-dialog").open,true);assert.equal(ui.el("connection-name").value,"公司飞书");
 assert.equal(calls(api,"/v1/tools/bind").length,0);
});

for(const [state,reason,next] of [
 ["ready","",null],["blocked","application_scopes_missing","configure_application"],
 ["blocked","user_scopes_missing","authorize_user"],["unchecked","check_expired","retry_check"],
 ["unchecked","query_failed","retry_check"],["unchecked","account_pinning_unavailable","revalidate_account"]
])test(`optional image upload ${state}/${reason} keeps text tools enabled and offers scoped inspection`,async()=>{
 const api=pendingLarkPermissions();
 api.tools.selections[0].availability.capabilities=[{name:"message.reply",configured:true,state:"ready"},{name:"image.upload",state,reason_code:reason,next_action:next}];
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 const actions=row(ui,"lark").children[3],hint=actions.children.find(c=>c.textContent.includes("图文发送尚未开放"));
 assert.ok(hint);assert.equal(hint.dataset.kind,"status");
 assert.equal(toolToggle(ui,"lark").checked,true);assert.equal(toolToggle(ui,"lark").disabled,false);
 assert.equal(actions.children.some(c=>c.textContent==="完成授权" || c.textContent==="配置应用" || c.textContent==="修复能力"),false);
 const inspect=actions.children.find(c=>c.textContent==="查看图片权限");assert.equal(!!inspect,state!=="ready");
 if(inspect){await inspect.emit("click");await settle();assert.equal(ui.el("connection-name").value,"公司飞书");}
 assert.equal(calls(api,"/v1/tools/bind").length,0);assert.equal(calls(api,"/v1/platforms/lark/login").length,0);
});

test("image schema support is distinct from upload permission and target grant",async()=>{
 const api=pendingLarkPermissions();
 api.tools.selections[0].availability={image_actions:["message.send"],capabilities:[{name:"image.upload",state:"ready"}]};
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 assert.ok(row(ui,"lark").children[3].children.some(c=>c.textContent.includes("图文范围：指定群")));
 assert.equal(calls(api,"/v1/tools/bind").length,0);
});

for(const [state,reason,next] of [
 ["ready","",null],["blocked","application_scopes_missing","configure_application"],
 ["blocked","user_scopes_missing","authorize_user"],["unchecked","check_expired","retry_check"]
])test(`image permission settings show the exact ${reason || state} repair without opening sends`,async()=>{
 const api=pendingLarkPermissions();
 api.hook=path=>{
  if(path==="/v1/platforms/lark/discover")return {executable:"/fixture/lark-cli",profiles:[{name:"explicit",brand:"feishu",user:"Alice",tokenStatus:"valid"}]};
  if(path==="/v1/platforms/lark/permissions")return {account:{id:{namespace:"lark:open_id:cli_fixture"}},capabilities:[{name:"image.upload",state,reason_code:reason,next_action:next}]};
 };
 const ui=await launch(api);await inspectLarkAccount(ui);
 const upload=ui.el("connection-capability-list").children[0].children[1];
 assert.match(upload.textContent,/发送图文还需成员工具许可和目标权限/);
 if(state==="ready")assert.match(upload.textContent,/权限已就绪/);
 if(reason.includes("scopes_missing"))assert.match(upload.textContent,/im:resource/);
 assert.equal(ui.el("connection-authorize").hidden,next!=="authorize_user");
 const app=ui.el("connection-application-permissions");assert.equal(app.hidden,next!=="configure_application");
 if(!app.hidden)assert.equal(app.href,"https://open.feishu.cn/app/cli_fixture/auth");
 assert.equal(calls(api,"/v1/platforms/lark/login").length,0);assert.equal(calls(api,"/v1/tools/bind").length,0);
});

for(const [code,message] of [["cli_unavailable",/管理员检查服务程序/],["invalid_cli_storage",/私有凭据目录异常/]])test(`member onboarding reports ${code} with saved notifications`,async()=>{
 const api=fixture({empty:true}),ui=await launch(api);await openMemberInbox(ui,"member-a");await choose(ui,"lark");
 api.hook=(path,body)=>{if(path==="/v1/platforms/onboarding/apply"){
  const op=api.operations.get(body.operation_id);op.connection.status="connected";op.notifications={status:"applied",version:1};op.tool={status:"failed",error_code:code};return structuredClone(op);
 }};
 await ui.el("member-platform-add-submit").emit("click");
 assert.match(ui.el("member-platform-add-result").textContent,/通知：已保存.*工具：未完成/);
 assert.match(ui.el("member-platform-add-result").textContent,message);
});

for(const id of ["gl","lark"])test(`assistant room enables ${id} without a subscription, including after reopening`,async()=>{
 const api=fixture({empty:true,group:true}),ui=await launch(api);
 await openMemberInbox(ui,"member-b");
 await ui.el("member-notification-add-toggle").emit("click");
 const stale=choice(ui,id,"add");
 assert.equal(stale.textContent,"启用工具");
 await openMemberInbox(ui,"member-a");
 assert.equal(ui.el("member-notification-add-picker").hidden,true);
 await stale.emit("click");
 assert.equal(calls(api,"/v1/tools/bind").length,0);
 await choose(ui,id);
 assert.equal(ui.el("member-platform-add-notifications").checked,false);
 assert.equal(ui.el("member-platform-add-tool").checked,true);
 assert.equal(ui.el("member-platform-add-submit").textContent,"启用工具");
 await ui.el("member-platform-add-cancel").emit("click");
 assert.equal(api.operations.size,0);
 if(id==="gl")await choice(ui,id,"add").emit("click");
 else {await choose(ui,id);await ui.el("member-platform-add-submit").emit("click");}
 assert.equal(ui.el("notification-detail").open,false);
 assert.equal(toolToggle(ui,id).checked,true);
 assert.equal(row(ui,id).children[1].children[1].checked,false);
 assert.match(row(ui,id).children[2].textContent,/已启用.*通知未变/);
 for(const enabled of [false,true]){
  const toggle=toolToggle(ui,id);toggle.checked=enabled;await toggle.emit("change");
  assert.equal(toolToggle(ui,id).checked,enabled);
 }
 const requests=calls(api,"/v1/tools/bind").map(c=>c.body);
 assert.deepEqual(requests.map(r=>r.expected_binding_revision),[0,1,2]);
 assert.ok(requests.every(r=>r.room_instance==="instance-R" && r.binding.membership_id==="member-a" && r.binding.platform_id===id));
 assert.equal(api.records.size,0);assert.equal(api.operations.size,0);
 assert.equal(api.calls.some(c=>c.path.endsWith("notifications/configure")),false);
});

test("assistant room tool failures read back the same member without retrying a lost receipt",async()=>{
 const api=fixture({empty:true,group:true}),ui=await launch(api);
 await openMemberInbox(ui,"member-a");
 api.hook=(path,body)=>{
  if(path!=="/v1/tools/bind")return;
  if(calls(api,path).length===1)throw Object.assign(Error(),{code:"user_authorization_required"});
  api.tools.bindings.push(body.binding);throw Error("lost");
 };
 await choice(ui,"lark","add").emit("click");
 assert.match(ui.el("member-notification-list-error").textContent,/补全.*授权/);
 await choice(ui,"lark","add").emit("click");
 assert.equal(calls(api,"/v1/tools/bind").length,2);
 assert.equal(toolToggle(ui,"lark").checked,true);
 assert.match(row(ui,"lark").children[2].textContent,/未确认.*当前已启用.*通知未变/);
 assert.equal(api.records.size,0);assert.equal(api.operations.size,0);
});

test("assistant room only offers supported actions and requires explicit notification choices",async()=>{
 const api=fixture({empty:true,group:true});
 api.tools.catalog=api.tools.catalog.filter(d=>d.provider!=="lark");
 api.tools.catalog.push({name:"hidden",provider:"unselected"});
 api.platforms.push({id:"none",provider:"unselected",name:"Unknown",supports_notifications:false,validation:{status:"valid"}},
  {id:"tools",provider:"scion",name:"Scion",version:2,supports_notifications:false,validation:{status:"valid"}});
 const ui=await launch(api);await openMemberInbox(ui,"member-a");
 assert.equal(ui.el("member-notification-add-options").children.some(c=>c.dataset.platformId==="none"),false);
 assert.equal(choice(ui,"tools","add").textContent,"启用工具");
 assert.equal(choice(ui,"lark","add"),undefined);
 assert.equal(choice(ui,"lark").textContent,"设置通知");
 await choose(ui,"lark");
 assert.equal(ui.el("member-platform-add-tool").disabled,true);
 assert.equal(ui.el("member-platform-add-notifications").checked,false);
 assert.equal(ui.el("member-platform-add-submit").disabled,true);
 const toggle=ui.el("member-platform-add-notifications");
 toggle.checked=true;await toggle.emit("change");
 await ui.el("member-platform-add-submit").emit("click");
 const spec=calls(api,"/v1/platforms/onboarding/prepare")[0].body;
 assert.equal(spec.notifications,true);assert.equal(spec.skip_tool,true);assert.equal(spec.tool,undefined);
 assert.equal(api.records.get(key("lark",target())).config.enabled,true);
 assert.equal(api.tools.disabled.length,0);assert.equal(api.tools.bindings.length,0);
});

test("explicit combined setup reports an already disabled tool as preserved",async()=>{
 const api=fixture({empty:true,group:true}),ui=await launch(api);
 await openMemberInbox(ui,"member-a");await choose(ui,"gl");
 const toggle=ui.el("member-platform-add-notifications");
 toggle.checked=true;await toggle.emit("change");
 api.tools.disabled.push({agent_id:"a",membership_id:"member-a",platform_id:"gl",tool:"gitlab"});
 await ui.el("member-platform-add-submit").emit("click");
 assert.equal(toolToggle(ui,"gl").checked,false);
 assert.equal(api.records.get(key("gl",target())).config.enabled,true);
 assert.match(ui.el("member-platform-add-result").textContent,/通知：已保存.*保留原设置（未启用）/);
});
