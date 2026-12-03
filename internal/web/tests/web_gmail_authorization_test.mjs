import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle} from "./web_app_harness.mjs";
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
 x.card.applicationInput.files=[{size:20,text:async()=>JSON.stringify({installed:{client_id:"test-only",client_secret:"test-secret"}})}];await x.card.applicationInput.emit("change");await settle();
 assert.equal(x.calls[0].path,"/v1/platforms/interactions/native-application");assert.equal(x.card.applicationInput.value,"");assert.equal(x.card.applicationFields.hidden,true);
 await x.card.link.emit("click");await settle();
 assert.equal(x.calls[1].path,"/v1/platforms/interactions/native-authorize");assert.equal(x.calls[1].body.operation_id,x.op.operation_id);
 assert.equal(x.navigations.length,1);assert.match(x.navigations[0],/^https:\/\/accounts.google.com\//);
 assert.equal(x.saved.every(id=>id===x.op.operation_id),true);
 assert.match(x.card.hint.textContent,/通知与工具可独立开关/);
});
test("Gmail ignores a late authorization response after scope replacement",async()=>{
 const x=await setup();x.op.native_view.application_ready=true;x.render();let release;
 x.hook(()=>new Promise(resolve=>{release=resolve}));const clicked=x.card.link.emit("click");await settle();x.invalidate();release({...x.op,interaction:{...x.op.interaction,authorization_url:"https://accounts.google.com/o/oauth2/v2/auth?private"}});await clicked;await settle();assert.equal(x.navigations.length,0);
});
test("Gmail completion shows email and preserves explicit recovery controls",async()=>{
 const x=await setup();Object.assign(x.op,{status:"completed",result_version:1,account_id:"private-opaque-sub",connection:{status:"connected"},native_view:{application_ready:true,email:"person@example.com",tool_status:"enabled",notifications:"unavailable"}});x.render();
 assert.equal(x.card.link.hidden,false);assert.equal(x.card.link.parentElement.classList.contains("interaction-workspace-action"),true);
 assert.match(x.card.result.text.textContent,/person@example.com/);assert.equal(x.card.result.text.textContent.includes("private-opaque-sub"),false);
 assert.equal(x.card.stop.hidden,false);
});

test("Gmail settings own account details and restore the original coordinator",async()=>{
 const {createGmailSettings}=await import("../assets/features/gmail-settings.mjs");
 const ui=await launch(fixture());let details,shown=0,closed=0,revealed=0;
 const component=createGmailSettings({env:{document:ui.document},runtime:{$:id=>ui.el(id)},connectionsUI:{registerConnectionDetails(provider,open){assert.equal(provider,"gmail");details=open;return ()=>details=null;},showPlatformList(){shown++;}},interactionsUI:{async revealProvider(provider){assert.equal(provider,"gmail");revealed++;return true;}},settingsUI:{async closeSettings(){closed++;}}});
 component.reconcile(true,"scope-1");details({name:"Gmail",authorization_status:"active",validation:{username:"person@example.com"}});
 assert.equal(shown,1);const section=ui.el("platforms-list-view").children.find(el=>el.className==="gmail-settings");assert.match(section.children[1].textContent,/person@example.com.*已连接/);
 await section.children[2].emit("click");assert.equal(revealed,1);assert.equal(closed,1);
 component.reconcile(false,"scope-1");assert.equal(details,null);assert.equal(section.parentElement,null);
});
