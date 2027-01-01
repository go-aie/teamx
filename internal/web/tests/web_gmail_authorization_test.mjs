import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle,openMemberInbox} from "./web_app_harness.mjs";
import {fixture} from "./web_member_platform_fixture.mjs";
import {createGmailCards} from "../assets/features/interaction-cards/gmail.mjs";

async function setup() {
 const ui=await launch(fixture()),calls=[],errors=new Map(),busy=new Set(),saved=[],navigations=[];
 let generation=1;
 const op={operation_id:"a".repeat(32),source_seq:1,room_id:"R",room_instance:"instance-R",agent_id:"a",membership_id:"member-a",version:1,status:"waiting",stage:"application",target_available:true,application:{status:"pending"},authorization:{status:"pending"},connection:{status:"pending"},interaction:{id:"a".repeat(32),kind:"gmail_authorization"},native_view:{application_ready:false,tool_status:"pending",notifications:"unavailable"}};
 let hook=async(path,body)=>({...op,version:2,native_view:{...op.native_view,application_ready:true},interaction:{...op.interaction,authorization_url:"https://accounts.google.com/o/oauth2/v2/auth?state=transient"}});
 let card;
 const render=()=>card?.update({data:op});
 const context={env:{document:ui.document,window:{location:{assign:url=>navigations.push(url)}},request:async(path,body)=>{calls.push({path,body});return hook(path,body);}},runtime:{confirmAction:async()=>true},actions:{openSettings(){},cancelConnection(){},identity:()=>({caller:{kind:"human",id:"tester"},operation_id:op.operation_id}),accept:receipt=>Object.assign(op,receipt),rememberAuthorization:receipt=>saved.push(receipt.operation_id),async reconcile(){render();}},scope:{generation:()=>generation,current:g=>g===generation,observationFailed:()=>false,busy:id=>busy.has(id),error:id=>errors.get(id),clearError:id=>errors.delete(id),setError:(id,error)=>errors.set(id,error),begin(id){busy.add(id);render();},end(id){busy.delete(id);render();}},conversationUI:{capturePosition(){},restorePosition(){}}};
 card=createGmailCards(context)[0][3](op);render();
 return {ui,card,op,calls,errors,busy,saved,navigations,render,hook:f=>hook=f,invalidate:()=>generation++};
}
test("Gmail application config is one-time and authorization follows the original member",async()=>{
 const x=await setup();assert.equal(x.card.link.hidden,true);assert.equal(x.card.applicationFields.hidden,false);
 assert.match(x.card.status.textContent,/第 1 步，共 2 步/);assert.equal(x.card.steps.hidden,true);assert.equal(x.card.hint.hidden,true);
 assert.equal(x.card.importButton.textContent,"导入 Google 应用配置");assert.equal(x.card.applicationInput.hidden,true);
 let picked=0;x.card.applicationInput.click=()=>picked++;await x.card.importButton.emit("click");assert.equal(picked,1);
 await x.card.helpToggle.emit("click");assert.equal(x.card.applicationHelp.hidden,false);assert.equal(x.card.helpToggle.getAttribute("aria-expanded"),"true");
 const help=x.card.applicationHelp,steps=help.children[0],personal=new URL(steps.children[0].children[0].href);
 assert.equal(steps.children.length,3);assert.equal(personal.origin,"https://console.cloud.google.com");assert.equal(personal.pathname,"/auth/overview/personal");
 assert.equal(personal.searchParams.get("apis"),"ws,wsmcp,tasksmcp");assert.equal(personal.searchParams.get("clientType"),"desktop");assert.equal(personal.searchParams.get("isAgent"),"true");
 assert.match(help.children[1].textContent,/同一账号完成授权/);assert.equal(help.children[3].open,false);assert.equal(help.children[3].children[0].textContent,"手动配置（备用）");
 assert.equal(x.calls.length,0,"opening setup help must not start authorization");
 assert.equal(x.card.settings.textContent,"平台设置");assert.equal(x.card.cancel.textContent,"取消本次连接");
 x.card.applicationInput.files=[{size:20,text:async()=>JSON.stringify({installed:{client_id:"test-only",client_secret:"test-secret"}})}];await x.card.applicationInput.emit("change");await settle();
 assert.equal(x.calls[0].path,"/v1/platforms/interactions/native-application");assert.equal(x.card.applicationInput.value,"");assert.equal(x.card.applicationFields.hidden,true);
 assert.match(x.card.status.textContent,/第 2 步，共 2 步/);assert.equal(x.card.link.textContent,"前往 Google 授权");
 await x.card.link.emit("click");await settle();
 assert.equal(x.calls[1].path,"/v1/platforms/interactions/native-authorize");assert.equal(x.calls[1].body.operation_id,x.op.operation_id);
 assert.equal(x.navigations.length,1);assert.match(x.navigations[0],/^https:\/\/accounts.google.com\//);
 assert.equal(x.saved.every(id=>id===x.op.operation_id),true);
 assert.equal(x.card.permissions.open,false);assert.match(x.card.permissions.children[1].textContent,/通知.*与邮件工具可独立开关/);
});
test("Gmail ignores a late authorization response after scope replacement",async()=>{
 const x=await setup();x.op.native_view.application_ready=true;x.render();let release;
 x.hook(()=>new Promise(resolve=>{release=resolve}));const clicked=x.card.link.emit("click");await settle();x.invalidate();release({...x.op,interaction:{...x.op.interaction,authorization_url:"https://accounts.google.com/o/oauth2/v2/auth?private"}});await clicked;await settle();assert.equal(x.navigations.length,0);
});
for(const [code,field,message] of [["identity","origin",/当前页面地址未通过授权校验/],["identity","",/当前会话或成员身份已变化/],["busy","",/已有授权操作进行中/]])test(`Gmail authorization explains ${field || code} without retrying`,async()=>{
 const x=await setup();x.op.native_view.application_ready=true;x.render();
 x.hook(()=>{throw Object.assign(Error("rejected"),{code,field});});
 await x.card.link.emit("click");await settle();
 assert.match(x.errors.get(x.op.operation_id),message);assert.equal(x.navigations.length,0);assert.equal(x.calls.length,1);
});
test("Gmail completion collapses management and technical details behind the email summary",async()=>{
 const x=await setup();Object.assign(x.op,{name:"Gmail",origin:"https://gmail.googleapis.com",status:"completed",result_version:1,account_id:"private-opaque-sub",connection:{status:"connected"},native_view:{application_ready:true,email:"person@example.com",tool_status:"enabled",notifications:"unavailable"}});x.render();
 assert.equal(x.card.result.element.open,false);assert.equal(x.card.result.element.contains(x.card.link),true);assert.equal(x.card.result.element.contains(x.card.permissions),true);
 assert.equal(x.card.result.text.textContent,"Gmail 账号已连接 · person@example.com");assert.equal(x.card.result.text.textContent.includes("private-opaque-sub"),false);assert.match(x.card.result.details.textContent,/https:\/\/gmail.googleapis.com/);
 assert.equal(x.card.result.continuation.hidden,true);assert.match(x.card.link.className,/text-button/);
 assert.equal(x.card.stop.hidden,false);
 assert.equal(x.card.link.textContent,"重新授权 Gmail");
 x.card.result.element.open=true;x.render();assert.equal(x.card.result.element.open,true);
 x.card.settingsHosted=true;x.render();assert.equal(x.card.management.contains(x.card.link),true);assert.equal(x.card.permissions.parentElement,x.card.el);
 x.card.settingsHosted=false;x.render();assert.equal(x.card.result.element.contains(x.card.link),true);assert.equal(x.card.result.element.contains(x.card.permissions),true);
 x.op.continuation={mode:"inbox",state:"pending",blocked_reason:"member_paused"};x.render();assert.equal(x.card.result.continuation.hidden,false);assert.match(x.card.result.continuation.textContent,/助理已暂停/);
});

test("Gmail authorization failures retain recovery inside details",async()=>{
 const x=await setup();Object.assign(x.op,{status:"failed",result_version:1,error_code:"reauthorization_required",native_view:{application_ready:true}});x.render();
 assert.equal(x.card.result.element.contains(x.card.link),true);assert.match(x.card.link.className,/primary/);assert.match(x.card.result.details.textContent,/账号授权已失效/);
 assert.equal(x.card.result.continuation.hidden,false);
});

test("Gmail settings retain authorization recovery for an unavailable saved account",async()=>{
 const x=await setup();Object.assign(x.op,{status:"completed",result_version:1,connection:{status:"connected"},native_view:{application_ready:true,email:"person@example.com",tool_status:"unavailable",notifications:"disabled"}});
 x.card.settingsHosted=true;x.render();assert.equal(x.card.link.hidden,false);assert.equal(x.card.link.parentElement.parentElement,x.card.el);
 assert.equal(x.card.link.parentElement.classList.contains("interaction-workspace-action"),true);assert.match(x.card.link.className,/primary/);
 x.card.settingsHosted=false;x.render();assert.equal(x.card.result.element.contains(x.card.link),true);assert.equal(x.card.link.parentElement.classList.contains("interaction-workspace-action"),false);
});

test("Gmail feature configuration failures do not misreport a saved account as disconnected",async()=>{
 const x=await setup();Object.assign(x.op,{status:"failed",result_version:1,error_code:"member_notifications_incomplete",connection:{status:"connected"},native_view:{application_ready:true,email:"person@example.com",tool_status:"enabled",notifications:"disabled"}});x.render();
 assert.equal(x.card.result.text.textContent,"Gmail 账号已连接 · person@example.com · 通知配置未完成");
 assert.match(x.card.result.details.textContent,/邮件工具：已开启.*新邮件通知：未开启/);assert.match(x.card.link.className,/text-button/);
});

test("Gmail settings use the shared picker, mount the original card and show saved accounts",async()=>{
 const api=fixture();api.platformGuidance=[{provider:"gmail",label:"Gmail",allowed:true,authorization:true,onboarding:{label:"接入 Gmail",request:"帮我接入Gmail"}}];
 let op=null,failReads=false;
 api.hook=(path,body)=>{
  if(path==="/v1/platforms/interactions/list"){if(failReads)throw Error("offline");return {interactions:op ? [structuredClone(op)] : []};}
  if(path==="/v1/platforms/interactions/native-start"){
   op={...body,input:undefined,operation_id:body.operation_id,platform_id:"gmail-account",provider:"gmail",name:body.input.name,source_seq:1,source_author:{kind:"human",id:"tester"},created_at:"2026-12-05T01:00:00Z",status:"waiting",stage:"application",target_available:true,version:1,application:{status:"pending"},authorization:{status:"pending"},connection:{status:"pending"},interaction:{id:body.operation_id,kind:"gmail_authorization"},native_view:{application_ready:false,tool_status:"pending",notifications:"disabled"}};delete op.input;return structuredClone(op);
  }
 };
 const ui=await launch(api);await ui.el("open-settings").emit("click");
 assert.equal(ui.el("platforms-list-view").children.some(el=>el.className?.includes("gmail-settings")),false,"no separate Gmail banner");
 await ui.el("connection-new").emit("click");await settle();
 assert.equal(ui.el("connection-provider").options.some(o=>o.value==="gmail"),true);
 const form=ui.el("connection-fields").children.find(el=>el.className?.includes("gmail-settings"));
 assert.equal(form.hidden,false);assert.equal(ui.el("connection-url-row").hidden,true);assert.equal(ui.el("connection-url").required,false);
 const start=form.children[1].children[2];assert.equal(start.disabled,false);assert.equal(form.children[1].children[1].children[0].checked,true);
 assert.equal(api.calls.some(c=>c.path.endsWith("/native-start")),false,"opening settings must only read progress");
 failReads=true;await ui.reads.interactions();await start.emit("click");await settle();assert.equal(api.calls.some(c=>c.path.endsWith("/native-start")),false,"a failed observation must not create another operation");
 failReads=false;await start.emit("click");await settle();await start.emit("click");await settle();
 const host=form.children[3],card=host.children[0];assert.ok(card?.classList.contains("gmail-connect"));
 assert.equal(api.calls.filter(c=>c.path.endsWith("/native-start")).length,1);
 assert.equal(api.calls.some(c=>c.path==="/v1/platforms/save"),false);
 op={...op,status:"completed",result_version:1,version:2,connection:{status:"connected"},native_view:{application_ready:true,email:"person@example.com",tool_status:"disabled",notifications:"disabled"}};
 api.platforms.push({id:"gmail-account",provider:"gmail",name:"Gmail",url:"https://gmail.googleapis.com",version:1,credential_kind:"oauth",authorization_status:"active",validation:{status:"valid",username:"person@example.com"}});
 await ui.reads.interactions();await settle();assert.equal(host.children[0],card,"settings keeps the exact card instance");
 const row=ui.el("platforms-list").children.find(el=>el.dataset.platformId==="gmail-account");assert.ok(row);assert.match(row.children[0].children[1].textContent,/person@example.com/);
 await ui.el("connection-back").emit("click");await settle();assert.equal(form.hidden,true);
 await row.emit("click");await settle();assert.equal(form.hidden,false);assert.equal(host.children[0],card);
});

test("Gmail setup from an assistant Room keeps the chosen member across a lost response",async()=>{
 const api=fixture({group:true});
 api.platformGuidance=[{provider:"gmail",label:"Gmail",allowed:true,authorization:true}];
 api.hook=path=>{
  if(path.endsWith("/interactions/list"))return {interactions:[]};
  if(path.endsWith("/native-start"))throw Error("offline");
 };
 const ui=await launch(api);await openMemberInbox(ui,"member-b");
 await ui.el("notification-add-platform").emit("click");await settle();
 const form=ui.el("connection-fields").children.find(el=>el.className?.includes("gmail-settings"));
 const [member,only,start]=form.children[1].children;
 assert.equal(member.children[0].value,"member-b");assert.equal(member.children[0].disabled,true);
 assert.equal(only.children[0].checked,false);
 await start.emit("click");await settle();await start.emit("click");await settle();
 const calls=api.calls.filter(c=>c.path.endsWith("/native-start"));
 assert.equal(calls.length,2);assert.deepEqual(calls[1].body,calls[0].body);
 assert.equal(calls[0].body.membership_id,"member-b");
 assert.equal(calls[0].body.input.only_platform,false);
 assert.notEqual(calls[0].body.input.notifications,true);
});
