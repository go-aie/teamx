import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle,openNotification} from "./web_app_harness.mjs";
import {larkSettingsFixture} from "./lark_settings_fixture.mjs";

const writes=api=>api.calls.filter(c=>/\/(login|logout|setup|cancel|configure|initialize)$/.test(c.path));
async function edit(ui){await ui.el("open-settings").emit("click");await ui.el("platforms-list").children[0].emit("click");await settle();}
async function picker(ui){
  await openNotification(ui,"lark");ui.el("lark-groups-enabled").checked=true;await ui.el("lark-groups-enabled").emit("change");
  ui.el("lark-groups-settings").open=true;await ui.el("lark-groups-settings").emit("toggle");
  ui.el("lark-groups-chat-picker").open=true;
}
for(let mask=0;mask<8;mask++){
  const providers=["gitlab","lark","scion"].filter((_,i)=>mask & 1<<i);
  test(`platform settings assemble from one capability snapshot: ${providers.join(",") || "empty"}`,async()=>{
    const api=larkSettingsFixture();api.guidance=api.guidance.filter(p=>providers.includes(p.provider));
    const ui=await launch(api);
    for(const [provider,id] of [["lark","connection-profile-row"],["gitlab","gitlab-account-row"],["scion","connection-scion-profile"]])assert.equal(!!ui.el(id),providers.includes(provider),id);
    assert.equal(!!ui.el("notification-panel-messages"),providers.includes("lark"));
    await ui.el("open-settings").emit("click");await ui.el("connection-new").emit("click");
    assert.equal(ui.el("connection-provider").options.some(o=>o.value==="feishu"),providers.includes("lark"));
    if(providers.includes("lark")){
      assert.equal(ui.el("connection-login").listeners.click.length,1);const count=ui.document.listeners.pointerdown.length;
      await ui.refresh();assert.equal(ui.el("connection-login").listeners.click.length,1);assert.equal(ui.document.listeners.pointerdown.length,count);
    }else assert.equal(api.calls.some(c=>/\/lark\//.test(c.path)),false);
  });
}

test("disallowed Lark contribution has no dedicated form, picker or native request",async()=>{
  const api=larkSettingsFixture();api.guidance=api.guidance.map(p=>p.provider==="lark" ? {...p,allowed:false} : p);
  const ui=await launch(api);assert.equal(ui.el("connection-profile-row"),undefined);assert.equal(ui.el("lark-fields"),undefined);
  assert.equal(api.calls.some(c=>/\/lark\//.test(c.path)),false);
});

test("Lark removal clears authorization links, timer and document handler without cancelling the operation",async()=>{
  const api=larkSettingsFixture(),ui=await launch(api),all=api.guidance;await edit(ui);
  await ui.el("connection-login").emit("click");await settle();
  const link=ui.el("connection-login-link"),qr=ui.el("connection-login-qr"),profile=ui.el("connection-profile");
  assert.match(link.href,/https:/);const count=ui.document.listeners.pointerdown.length,before=writes(api).length;
  api.guidance=all.filter(p=>p.provider!=="lark");await ui.refresh();
  assert.equal(link.href,"");assert.equal(qr.src,"");assert.equal(ui.el("connection-profile-row"),undefined);assert.equal(ui.el("connection-form").hidden,true);
  assert.equal(ui.document.listeners.pointerdown.length,count-1);assert.ok(ui.saved.get("teamx.lark-authorization"));
  await ui.clock.advance(65000);assert.equal(writes(api).length,before);
  api.guidance=all;await ui.refresh();assert.notEqual(ui.el("connection-profile"),profile);assert.equal(ui.el("connection-login-link").href,undefined);
  assert.equal(ui.document.listeners.pointerdown.length,count);assert.equal(writes(api).length,before);
});

for(const endpoint of ["discover","permissions","status"]){
  test(`Lark unmount aborts ${endpoint} and its late result cannot fill a remounted form`,async()=>{
    const api=larkSettingsFixture(),ui=await launch(api),all=api.guidance;
    if(endpoint!=="discover")await edit(ui);
    const request=api.request;let finish,signal;
    api.request=(path,body,...args)=>path===`/v1/platforms/lark/${endpoint}` ? (signal=args[2],new Promise(resolve=>{finish=resolve;})) : request(path,body,...args);
    const pending=endpoint==="discover" ? edit(ui) : endpoint==="permissions" ? ui.el("connection-capability-check").emit("click") : ui.el("connection-login").emit("click");
    await settle();assert.ok(finish);
    api.guidance=all.filter(p=>p.provider!=="lark");await ui.refresh();assert.equal(signal.aborted,true);
    api.guidance=all;await ui.refresh();
    finish(endpoint==="discover" ? {executable:"/late/lark-cli",profiles:api.profiles} : endpoint==="permissions" ? {capabilities:[{name:"late",state:"ready"}]} : api.authView);
    await pending;await settle();assert.equal(ui.el("connection-executable").value,"");assert.equal(ui.el("connection-login-panel").hidden,true);
    assert.equal(writes(api).filter(c=>c.path.endsWith("/cancel")).length,0);
  });
}

test("Lark chat search and selected-label reads abort on removal and ignore late results",async()=>{
  const api=larkSettingsFixture();api.data.config.groups={enabled:true,scope:"specified",chat_ids:["oc_saved"],message_mode:"mentions",at_me:true};
  const request=api.request,reads=[];
  api.request=(path,body,...args)=>path==="/v1/platform/lark/chats" ? new Promise(resolve=>reads.push({resolve,signal:args[2]})) : request(path,body,...args);
  const ui=await launch(api),all=api.guidance;await picker(ui);
  const pending=ui.el("lark-groups-chat-refresh").emit("click");await settle();assert.ok(reads.length>=2);
  const options=ui.el("lark-groups-chat-options");api.guidance=[];await ui.refresh();assert.ok(reads.every(r=>r.signal.aborted));
  api.guidance=all;await ui.refresh();for(const r of reads)r.resolve({chats:api.chats,has_more:false,page_token:""});await pending;await settle();
  assert.equal(options.children.length,0);assert.equal(ui.el("lark-groups-chat-options").children.length,0);assert.equal(writes(api).length,0);
});

test("Lark removal releases the active date picker and remount registers fresh controls",async()=>{
  const api=larkSettingsFixture(),ui=await launch(api),all=api.guidance;await openNotification(ui,"lark");
  ui.el("lark-backfill").value="custom";await ui.el("lark-backfill").emit("change");await ui.el("lark-backfill-start-toggle").emit("click");
  assert.equal(ui.el("date-time-picker").hidden,false);api.guidance=[];await ui.refresh();assert.equal(ui.el("date-time-picker").hidden,true);
  api.guidance=all;await ui.refresh();await openNotification(ui,"lark");ui.el("lark-backfill").value="custom";await ui.el("lark-backfill").emit("change");
  await ui.el("lark-backfill-start-toggle").emit("click");assert.equal(ui.el("date-time-picker").hidden,false);assert.equal(writes(api).length,0);
});

test("Lark service identity changes recreate the form and never replay authorization",async()=>{
  const api=larkSettingsFixture(),ui=await launch(api);await edit(ui);const profile=ui.el("connection-profile");
  api.epoch="new-manager";await ui.refresh();assert.notEqual(ui.el("connection-profile"),profile);assert.equal(ui.el("connection-form").hidden,true);assert.equal(writes(api).length,0);
});

test("Lark unmount preserves an outstanding configuration write gate and does not reapply its late result",async()=>{
  const api=larkSettingsFixture(),ui=await launch(api),all=api.guidance;await openNotification(ui,"lark");
  ui.el("lark-interval").value="99";await ui.el("lark-interval").emit("change");
  const request=api.request;let finish;
  api.request=(path,body,...args)=>path==="/v1/platform/notifications/configure" ? (api.calls.push({path,body}),new Promise(resolve=>{finish=resolve;})) : request(path,body,...args);
  const pending=ui.el("lark-save").emit("click");await settle();assert.ok(finish);
  api.guidance=[];await ui.refresh();api.guidance=all;await ui.refresh();await openNotification(ui,"lark");
  assert.equal(ui.el("lark-save").disabled,true);assert.equal(writes(api).length,1);
  finish({...api.data,subscription_id:"late",subscription_version:3,config:{...api.data.config,interval_seconds:99}});await pending;await settle();
  assert.equal(Number(ui.el("lark-interval").value),60);assert.equal(writes(api).length,1);
});

test("Lark pending login is neither cancelled nor replayed when its form is removed",async()=>{
  const api=larkSettingsFixture(),ui=await launch(api),all=api.guidance;await edit(ui);
  const request=api.request;let finish;
  api.request=(path,body,...args)=>path==="/v1/platforms/lark/login" ? (api.calls.push({path,body}),new Promise(resolve=>{finish=resolve;})) : request(path,body,...args);
  const pending=ui.el("connection-login").emit("click");await settle();assert.ok(finish);
  api.guidance=[];await ui.refresh();api.guidance=all;await ui.refresh();
  assert.equal(ui.el("connection-fields").disabled,true);
  finish({session_id:"late-auth",status:"starting",platforms:[]});await pending;await settle();
  assert.equal(writes(api).length,1);assert.equal(ui.el("connection-fields").disabled,false);assert.equal(ui.el("connection-login-panel").hidden,true);
});
