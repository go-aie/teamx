import {test} from "node:test";
import assert from "node:assert/strict";
import {launch, settle, openMemberInbox} from "./web_app_harness.mjs";
import {scionSettingsFixture} from "./scion_settings_fixture.mjs";

for (const providers of [["gitlab","lark","scion"],["scion"],["gitlab","lark"],[]]) {
  test(`Scion settings mount only for the selected contribution: ${providers.join(",") || "empty"}`, async () => {
    const api=scionSettingsFixture(); api.guidance=api.guidance.filter(p=>providers.includes(p.provider));
    const ui=await launch(api), selected=providers.includes("scion");
    assert.equal(!!ui.el("connection-scion-row"),selected);
    assert.equal(!!ui.el("notification-panel-workitems"),selected);
    await ui.el("open-settings").emit("click"); await ui.el("connection-new").emit("click");
    assert.equal(ui.el("connection-provider").options.some(o=>o.value==="scion"),selected);
    if (selected) {
      assert.equal(ui.el("platform-connection-settings").hidden,ui.el("connection-provider").value!=="scion");
      ui.el("connection-provider").value="scion"; await ui.el("connection-provider").emit("change");
      assert.equal(ui.el("connection-scion-row").hidden,false);
      assert.match(ui.el("connection-scion-account").textContent,/alice/);
    } else assert.equal(api.calls.some(c=>/\/scion\//.test(c.path)),false);
  });
}

test("removing and restoring Scion disposes secrets, searches and date bindings without replaying writes", async () => {
  const api=scionSettingsFixture(),ui=await launch(api),guidance=api.guidance;
  await ui.el("open-settings").emit("click"); await ui.el("connection-new").emit("click");
  ui.el("connection-provider").value="scion";await ui.el("connection-provider").emit("change");
  const secret=ui.el("connection-scion-pat");secret.value="draft-secret";
  api.guidance=guidance.filter(p=>p.provider!=="scion");await ui.refresh();
  assert.equal(secret.value,"");assert.equal(ui.el("connection-scion-row"),undefined);
  assert.equal(ui.el("connection-form").hidden,true);
  api.guidance=guidance;await ui.refresh();
  await ui.el("close-settings").emit("click");
  await openMemberInbox(ui,"member-a");await ui.el("agent-tab-platforms").emit("click");await settle();
  const row=ui.el("member-notification-platforms").children.find(r=>r.dataset.platformId==="scion");
  await row.children[0].emit("click");await settle();
  ui.el("scion-repository-picker").open=true;
  let finish;const original=api.hook;
  api.hook=(path,body,...rest)=>path==="/v1/platform/scion/repositories" ? new Promise(resolve=>{finish=resolve;}) : original(path,body,...rest);
  let signal; const request=api.request;
  api.request=(path,body,...args)=>{if(path==="/v1/platform/scion/repositories")signal=args[2];return request(path,body,...args);};
  const pending=ui.el("scion-repository-refresh").emit("click");await settle();
  assert.ok(finish);
  const oldOptions=ui.el("scion-repository-options");
  api.guidance=[];await ui.refresh();
  assert.equal(ui.el("notification-panel-workitems"),undefined);
  assert.equal(signal.aborted,true);
  assert.equal(ui.el("notification-detail").open,false);
  finish({repositories:[{name:"late/repo",description:"late"}],truncated:false});await pending;await settle();
  assert.equal(oldOptions.children.length,0);
  api.guidance=guidance;await ui.refresh();
  assert.notEqual(ui.el("scion-repository-options"),oldOptions);
  assert.equal(api.calls.some(c=>/\/(login|cancel|configure|logout)$/.test(c.path)),false);
});

test("Scion forms reset across service identities even when the platform set stays the same", async () => {
  const api=scionSettingsFixture(),ui=await launch(api);
  await ui.el("open-settings").emit("click");await ui.el("connection-new").emit("click");
  ui.el("connection-provider").value="scion";await ui.el("connection-provider").emit("change");
  const input=ui.el("connection-scion-pat");input.value="old-service-secret";
  api.epoch="manager-restarted";await ui.refresh();
  assert.equal(input.value,"");assert.notEqual(ui.el("connection-scion-pat"),input);
  assert.equal(ui.el("connection-scion-pat").value,"");
  assert.equal(api.calls.some(c=>/\/(login|cancel|configure|logout)$/.test(c.path)),false);
});
