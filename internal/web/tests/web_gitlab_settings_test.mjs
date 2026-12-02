import {test} from "node:test";
import assert from "node:assert/strict";
import {launch,settle,openMemberInbox} from "./web_app_harness.mjs";
import {gitlabSettingsFixture} from "./gitlab_settings_fixture.mjs";

async function edit(ui) {
  await ui.el("open-settings").emit("click");
  await ui.el("platforms-list").children[0].emit("click");
}
async function notifications(ui,member="member-a") {
  await openMemberInbox(ui,member);await ui.el("agent-tab-platforms").emit("click");await settle();
  await ui.el("member-notification-platforms").children.find(row=>row.dataset.platformId==="gl").children[0].emit("click");await settle();
}
const writes=api=>api.calls.filter(c=>/\/(login|logout|cancel|configure|initialize)$/.test(c.path));

for(const providers of [["gitlab","lark","scion"],["gitlab"],["lark","scion"],[]]) {
  test(`GitLab forms follow the selected contribution: ${providers.join(",") || "empty"}`,async()=>{
    const api=gitlabSettingsFixture();api.guidance=api.guidance.filter(p=>providers.includes(p.provider));
    const ui=await launch(api),selected=providers.includes("gitlab");
    assert.equal(!!ui.el("gitlab-account-row"),selected);assert.equal(!!ui.el("notification-panel-gitlab"),selected);
    await ui.el("open-settings").emit("click");await ui.el("connection-new").emit("click");
    assert.equal(ui.el("connection-provider").options.some(o=>o.value==="gitlab"),selected);
    if(selected){assert.equal(ui.el("gitlab-login").listeners.click.length,1);await ui.refresh();assert.equal(ui.el("gitlab-login").listeners.click.length,1);}
    else assert.equal(api.calls.some(c=>/\/gitlab\//.test(c.path)),false);
  });
}

test("GitLab unmount clears Secret and remount does not replay authorization",async()=>{
  const api=gitlabSettingsFixture(),ui=await launch(api),all=api.guidance;
  await edit(ui);ui.el("gitlab-client-secret").value="unsubmitted-secret";
  const secret=ui.el("gitlab-client-secret");
  api.guidance=all.filter(p=>p.provider!=="gitlab");await ui.refresh();
  assert.equal(secret.value,"");assert.equal(ui.el("gitlab-account-row"),undefined);assert.equal(ui.el("connection-form").hidden,true);
  api.guidance=all;await ui.refresh();
  assert.notEqual(ui.el("gitlab-client-secret"),secret);assert.equal(ui.el("gitlab-client-secret").value,"");
  assert.equal(ui.el("gitlab-login").listeners.click.length,1);assert.equal(writes(api).length,0);
});

test("GitLab pending discovery cannot fill a newly mounted form",async()=>{
  const api=gitlabSettingsFixture(),ui=await launch(api),all=api.guidance,original=api.hook;
  let finish;api.hook=(path,...args)=>path==="/v1/platforms/gitlab/prepare" ? new Promise(resolve=>{finish=resolve;}) : original(path,...args);
  await ui.el("open-settings").emit("click");const pending=ui.el("platforms-list").children[0].emit("click");await settle();assert.ok(finish);
  api.guidance=[];await ui.refresh();api.guidance=all;await ui.refresh();
  finish({status:"ready",redirect_uri:"old-service-callback",scopes:["api"]});await pending;await settle();
  assert.equal(ui.el("gitlab-redirect-uri").value,"");assert.equal(ui.el("connection-form").hidden,true);assert.equal(writes(api).length,0);
});

test("GitLab unmount aborts a project read and ignores its late response after remount",async()=>{
  const api=gitlabSettingsFixture(),ui=await launch(api),all=api.guidance;
  await notifications(ui);ui.el("gitlab-project-picker").open=true;
  let finish,signal;const hook=api.hook,request=api.request;
  api.hook=(path,...args)=>path==="/v1/platform/gitlab/projects" ? new Promise(resolve=>{finish=resolve;}) : hook(path,...args);
  api.request=(path,body,...args)=>{if(path==="/v1/platform/gitlab/projects")signal=args[2];return request(path,body,...args);};
  const options=ui.el("gitlab-project-options"),pending=ui.el("gitlab-project-refresh").emit("click");await settle();assert.ok(finish);
  api.guidance=all.filter(p=>p.provider!=="gitlab");await ui.refresh();
  assert.equal(signal.aborted,true);assert.equal(ui.el("notification-detail").open,false);assert.equal(ui.el("notification-panel-gitlab"),undefined);
  api.guidance=all;await ui.refresh();
  finish({projects:[{id:99,name:"Late",path_with_namespace:"old/project"}],next_page:0});await pending;await settle();
  assert.equal(options.children.length,0);assert.equal(ui.el("gitlab-project-options").children.length,0);assert.equal(writes(api).length,0);
});

test("GitLab project reads stop on close without changing saved configuration",async()=>{
  const api=gitlabSettingsFixture(),ui=await launch(api);await notifications(ui);
  const before=structuredClone([...api.records]);
  ui.el("gitlab-project-picker").open=true;
  let finish,signal;const hook=api.hook,request=api.request;
  api.hook=(path,...args)=>path==="/v1/platform/gitlab/projects" ? new Promise(resolve=>{finish=resolve;}) : hook(path,...args);
  api.request=(path,body,...args)=>{if(path==="/v1/platform/gitlab/projects")signal=args[2];return request(path,body,...args);};
  const pending=ui.el("gitlab-project-refresh").emit("click");await settle();
  await ui.el("close-notification").emit("click");assert.equal(signal.aborted,true);
  finish({projects:[{id:99,name:"Late",path_with_namespace:"old/project"}],next_page:0});await pending;
  assert.deepEqual([...api.records],before);assert.equal(writes(api).length,0);
});

test("GitLab service identity change remounts forms without replaying a session",async()=>{
  const api=gitlabSettingsFixture(),ui=await launch(api);await edit(ui);
  const secret=ui.el("gitlab-client-secret");secret.value="old-service-secret";
  api.epoch="manager-restarted";await ui.refresh();
  assert.equal(secret.value,"");assert.notEqual(ui.el("gitlab-client-secret"),secret);assert.equal(writes(api).length,0);
});

test("GitLab removal preserves the pending write gate and never resubmits configuration",async()=>{
  const api=gitlabSettingsFixture(),ui=await launch(api),all=api.guidance;await notifications(ui);
  ui.el("gitlab-interval").value="40";await ui.el("gitlab-interval").emit("input");
  let finish;const hook=api.hook;
  api.hook=(path,...args)=>path==="/v1/platform/gitlab/notifications/configure" ? new Promise(resolve=>{finish=resolve;}) : hook(path,...args);
  const pending=ui.el("gitlab-save").emit("click");await settle();assert.ok(finish);
  api.guidance=all.filter(p=>p.provider!=="gitlab");await ui.refresh();api.guidance=all;await ui.refresh();
  assert.equal(writes(api).length,1);
  const old=structuredClone([...api.records.values()].find(v=>v.platform_id==="gl"));
  finish({...old,version:3,config:{...old.config,interval_seconds:40}});await pending;await settle();
  assert.equal(writes(api).length,1);assert.equal(Number(ui.el("gitlab-interval").value),30);
  assert.equal(ui.el("notification-detail").open,false);
});

test("GitLab disallowed contribution does not mount settings or request its platform",async()=>{
  const api=gitlabSettingsFixture();api.guidance=api.guidance.map(p=>p.provider==="gitlab" ? {...p,allowed:false} : p);
  const ui=await launch(api);
  assert.equal(ui.el("gitlab-account-row"),undefined);assert.equal(ui.el("notification-panel-gitlab"),undefined);
  assert.equal(api.calls.some(c=>/\/gitlab\//.test(c.path)),false);
});

test("GitLab unmount releases the shared date picker and a fresh mount can register it again",async()=>{
  const api=gitlabSettingsFixture();
  for(const view of api.records.values())if(view.platform_id==="gl")delete view.todos.subscription_id;
  const ui=await launch(api),all=api.guidance;await notifications(ui);
  ui.el("gitlab-backfill").value="custom";await ui.el("gitlab-backfill").emit("change");
  await ui.el("gitlab-backfill-start-toggle").emit("click");
  assert.equal(ui.el("date-time-picker").hidden,false);
  api.guidance=all.filter(p=>p.provider!=="gitlab");await ui.refresh();
  assert.equal(ui.el("date-time-picker").hidden,true);
  api.guidance=all;await ui.refresh();await notifications(ui);
  ui.el("gitlab-backfill").value="custom";await ui.el("gitlab-backfill").emit("change");
  await ui.el("gitlab-backfill-start-toggle").emit("click");
  assert.equal(ui.el("date-time-picker").hidden,false);assert.equal(writes(api).length,0);
});

test("removing GitLab leaves the shared Attention control in the open Scion panel",async()=>{
  const api=gitlabSettingsFixture(),ui=await launch(api);await openMemberInbox(ui,"member-a");
  await ui.el("agent-tab-platforms").emit("click");await settle();
  await ui.el("member-notification-platforms").children.find(row=>row.dataset.platformId==="scion").children[0].emit("click");await settle();
  assert.equal(ui.el("notification-attention").parentElement,ui.el("scion-attention-slot"));
  api.guidance=api.guidance.filter(p=>p.provider!=="gitlab");await ui.refresh();
  assert.equal(ui.el("notification-attention").parentElement,ui.el("scion-attention-slot"));
  assert.equal(ui.el("notification-detail").open,true);
});

test("removing Scion leaves the shared Attention control in the open GitLab panel",async()=>{
  const api=gitlabSettingsFixture(),ui=await launch(api);await notifications(ui);
  assert.equal(ui.el("notification-attention").parentElement,ui.el("gitlab-attention-slot"));
  api.guidance=api.guidance.filter(p=>p.provider!=="scion");await ui.refresh();
  assert.equal(ui.el("notification-attention").parentElement,ui.el("gitlab-attention-slot"));
  assert.equal(ui.el("notification-detail").open,true);
});
