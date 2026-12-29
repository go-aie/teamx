import {test} from "node:test";
import assert from "node:assert/strict";
import {launch, settle} from "./web_app_harness.mjs";
import {fixture} from "./web_member_platform_fixture.mjs";
import {agentName,compactAgentName} from "../assets/agent-names.mjs";

const worker = n => `worker-${n.toString(16).padStart(32,"0")}`;
const text = el => [el.textContent,...el.children.map(text)].join(" ");
const people = ui => ui.el("execution-list").children.flatMap(group => group.children[1]?.children || []);
function activityFixture() {
  const api = fixture();
  api.members.splice(0,2,...Array.from({length:6},(_,i) => ({
    agent_id:i ? worker(i) : "collaboration-lead", membership_id:`member-${i}`,
    status:i < 3 ? "running" : i < 5 ? "waiting" : "recovering", runner:{profile:"p"},
    execution:{active:i < 3, execution_id:i < 3 ? i + 1 : undefined, paused:false}
  })));
  api.hook = (path,body) => {
    if (path === "/v1/member/cancel") {
      const member = api.members.find(m => m.membership_id === body.membership_id);
      assert.equal(body.agent_id,member.agent_id); assert.equal(body.execution_id,member.execution.execution_id);
      member.execution.stopping = true;
      return structuredClone(member.execution);
    }
  };
  return api;
}

test("lead is a display alias only, respects custom names and checks idle Room members", () => {
  const lead = {agent_id:"collaboration-lead"};
  assert.equal(compactAgentName(lead,[lead]),"lead");
  assert.equal(agentName(lead),"lead");
  assert.equal(compactAgentName({agent_id:"lead"}),"lead");
  assert.equal(compactAgentName({...lead,agent_name:"项目负责人"},[lead]),"项目负责人");
  assert.equal(compactAgentName({agent_id:"another",agent_name:"collaboration-lead"}),"collaboration-lead");
  assert.equal(compactAgentName(lead,[lead,{agent_id:"other",agent_name:"Lead",status:"idle"}]),"collaboration-lead");
});

test("short authors and mentions retain exact routing identities", async () => {
  const api = activityFixture(), original = api.hook;
  api.hook = (path,body) => path === "/v1/read" ? {messages:body.after ? [] : [{seq:1,text:"收到",author:{kind:"agent",id:"collaboration-lead"},author_membership_id:"member-0",created_at:"2026-12-11T01:00:00Z"}],snapshot_seq:1,has_more:false} : path === "/v1/send" ? {seq:2} : original(path,body);
  const ui = await launch(api);
  assert.equal(ui.document.getElementById("message-1").querySelector(".author").textContent,"lead");
  await ui.draft("@lea"); const input = ui.el("message-input"); input.selectionStart = input.selectionEnd = 4; await input.emit("input");
  const choice = ui.el("mention-options").children[0]; assert.equal(choice.textContent,"@lead");
  await choice.emit("click"); assert.equal(input.value,"@lead ");
  await ui.el("compose").emit("submit");
  assert.deepEqual(api.calls.find(c => c.path === "/v1/send").body.mentions,[{start:0,end:5,kind:"agent",id:"collaboration-lead",membership_id:"member-0"}]);
  assert.equal(api.members[0].agent_id,"collaboration-lead");
});

test("activity summary groups all phases and returns from exact member activity with scroll and focus intact", async () => {
  const api = activityFixture(), ui = await launch(api);
  assert.equal(ui.el("execution-text").hidden,true);
  assert.match(ui.el("execution-phase").textContent,/3.*处理中/);
  assert.equal(ui.el("execution-phase").parentElement,ui.el("execution-toggle"));
  assert.equal(ui.el("execution-avatars").children.length,4);
  assert.equal(ui.el("execution-avatars").children[3].textContent,"+3");
  assert.equal(ui.el("execution-avatars").children[0].title,"lead");
  assert.equal(ui.el("execution-avatars").children[0].dataset.avatarTone,people(ui)[0].children[0].children[0].dataset.avatarTone);
  assert.match(ui.el("execution-toggle").getAttribute("aria-label"),/3 处理中，2 等待执行，1 恢复中/);
  await ui.el("execution-toggle").emit("click");
  assert.equal(ui.el("execution-popover").hidden,false);
  assert.deepEqual(ui.el("execution-list").children.slice(1).filter(g=>!g.hidden).map(g => g.children[0].textContent),["处理中 · 3","等待执行 · 2","恢复中 · 1"]);
  assert.equal(people(ui).length,6);
  const row = people(ui)[1], button = row.children[0];
  button.focus(); ui.el("execution-list").scrollTop = 64;
  await ui.refresh(); assert.equal(people(ui)[1],row); assert.equal(ui.document.activeElement,button);
  await button.emit("click"); await settle();
  assert.equal(ui.el("execution-popover").hidden,true);
  assert.equal(ui.selectedAgent().membership_id,"member-1");
  assert.equal(ui.el("close-activity").getAttribute("aria-label"),"返回 Agent 活动");
  await ui.el("close-activity").emit("click"); await settle();
  assert.equal(ui.el("execution-popover").hidden,false);
  assert.equal(ui.el("execution-list").scrollTop,64);
  assert.equal(ui.document.activeElement,button);
  assert.equal(api.calls.some(c => /^\/v1\/(send|member\/(cancel|pause|run))$/.test(c.path)),false);
});

test("popover stop isolates the selected execution and preserves pending and unconfirmed feedback", async () => {
  const api = activityFixture(), original = api.hook;
  let fail = true;
  api.hook = (path,body) => { if (path === "/v1/member/cancel" && fail) throw Error("response lost"); return original(path,body); };
  const ui = await launch(api); await ui.el("execution-toggle").emit("click");
  const row = people(ui)[1], stop = row.children[1];
  await stop.emit("click");
  assert.equal(api.calls.filter(c => c.path === "/v1/member/cancel").length,1);
  assert.equal(api.calls.find(c => c.path === "/v1/member/cancel").body.membership_id,"member-1");
  assert.match(ui.el("execution-phase").textContent,/停止未确认/);
  assert.match(text(row),/停止未确认/);
  await ui.refresh(); assert.equal(api.calls.filter(c => c.path === "/v1/member/cancel").length,1);
  fail = false; await stop.emit("click"); assert.equal(stop.disabled,true);
  assert.match(text(row),/正在停止/); assert.equal(people(ui)[0].children[1].disabled,false);
  api.members[1].status="idle"; api.members[1].execution.active=false; api.members[1].execution.stopping=false;
  await ui.refresh(); assert.equal(people(ui).length,5); assert.equal(people(ui).includes(row),false);
});

test("returning after every execution settles keeps an empty overview until explicitly dismissed", async () => {
  const api = activityFixture(), ui = await launch(api);
  await ui.el("execution-toggle").emit("click");
  await people(ui)[0].children[0].emit("click"); await settle();
  for (const member of api.members) { member.status="idle"; member.execution.active=false; }
  await ui.refresh();
  await ui.el("close-activity").emit("click"); await settle();
  assert.equal(ui.el("execution-popover").hidden,false);
  assert.equal(ui.el("execution-hint").hidden,false);
  assert.equal(ui.el("execution-list").children[0].hidden,false);
  await ui.el("execution-toggle").emit("click");
  assert.equal(ui.el("execution-popover").hidden,true);
  assert.equal(ui.el("execution-hint").hidden,true);
});

test("a single avatar and short name aggregate on narrow screens and popover dismisses safely", async () => {
  const api = activityFixture(); api.members.splice(1);
  const ui = await launch(api, new Map(), {beforeStart({el}) { el("execution-hint").clientWidth = 900; }});
  assert.equal(ui.el("execution-text").hidden,false); assert.equal(ui.el("execution-toggle").hidden,true);
  assert.equal(ui.el("execution-text").children[0].children[0].children[1].textContent,"lead");
  assert.equal(ui.el("execution-phase").parentElement,ui.el("execution-text").children[0].children[0]);
  assert.equal(ui.el("execution-text").children[0].children[0].children[0].dataset.avatarTone,people(ui)[0].children[0].children[0].dataset.avatarTone);
  ui.el("execution-hint").clientWidth = 220; await ui.window.emit("resize");
  assert.equal(ui.el("execution-text").hidden,true);
  await ui.el("execution-toggle").emit("click");
  await ui.el("execution-toggle").emit("click");
  assert.match(ui.el("execution-toggle").getAttribute("aria-label"),/^查看 Agent 活动/);
  assert.equal(ui.el("execution-popover").hidden,true);
  await ui.el("execution-toggle").emit("click");
  await ui.el("execution-popover").emit("keydown",{key:"Escape"});
  assert.equal(ui.el("execution-popover").hidden,true); assert.equal(ui.document.activeElement,ui.el("execution-toggle"));
  await ui.el("execution-toggle").emit("click");
  await ui.document.emit("pointerdown",{target:ui.el("message-input")});
  assert.equal(ui.el("execution-popover").hidden,true);
  await ui.el("execution-toggle").emit("click"); api.runtimeEpoch="replacement"; await ui.refresh();
  assert.equal(ui.el("execution-popover").hidden,true);
});

test("wide activity bars show up to six avatars, with overflow counting every activity group", async () => {
  for (const count of [2,3,4,6,8]) {
    const api = activityFixture(); api.members.splice(count);
    while (api.members.length<count) api.members.push({...api.members.at(-1),agent_id:worker(api.members.length),membership_id:`member-${api.members.length}`});
    const ui = await launch(api,new Map(),{beforeStart({el}) { el("execution-hint").clientWidth=900; }});
    const stack = ui.el("execution-avatars"), avatars = stack.children.filter(a => a.dataset.avatarMember);
    assert.equal(ui.el("execution-text").hidden,true);
    assert.equal(ui.el("execution-toggle").hidden,false);
    assert.equal(avatars.length,Math.min(count,6));
    assert.deepEqual(avatars.map(a=>a.dataset.avatarMember),api.members.slice(0,6).map(m=>m.membership_id));
    assert.equal(stack.children.length,Math.min(count,6)+(count>6?1:0));
    if (count>6) assert.equal(stack.children[6].textContent,`+${count-6}`);
    assert.match(ui.el("execution-toggle").getAttribute("aria-label"),new RegExp(`共 ${count} 个`));
    api.members[0].agent_name="新的负责人";await ui.refresh();
    assert.equal(stack.children[0].title,"新的负责人");
  }
});

test("avatar capacity follows container resize without changing activity or losing the open list", async () => {
  const ui = await launch(activityFixture(),new Map(),{beforeStart({el}) { el("execution-hint").clientWidth=900; }});
  const stack = ui.el("execution-avatars");
  await ui.el("execution-toggle").emit("click");
  for (const [width,visible] of [[300,3],[440,4],[500,5],[900,6]]) {
    ui.el("execution-hint").clientWidth=width;await ui.window.emit("resize");
    assert.equal(stack.children.filter(a=>a.dataset.avatarMember).length,visible);
    assert.equal(stack.children.length,visible+(visible<6?1:0));
    if (visible<6) assert.equal(stack.children.at(-1).textContent,`+${6-visible}`);
    assert.equal(ui.el("execution-popover").hidden,false);
    assert.equal(people(ui).length,6);
    assert.match(ui.el("execution-phase").textContent,/3.*处理中/);
  }
});

test("a paused member is visible when addressed by identity, when everyone is paused or when blocked", async () => {
  const api = fixture(), [a,b] = api.members;
  Object.assign(a,{read_through:0,unread_count:1,execution:{paused:true}});
  Object.assign(b,{status:"idle",execution:{paused:false}});
  const mention = {kind:"agent",id:"a",membership_id:"member-a",start:0,end:2};
  const message = {seq:1,text:"@a 帮忙看看",mentions:[mention],author:{kind:"human",id:"tester"},created_at:"2026-12-11T01:00:00Z"};
  api.hook = path => path === "/v1/read" ? {messages:[message],snapshot_seq:1,has_more:false} : undefined;
  const ui = await launch(api);
  const phase = () => ui.el("execution-hint").dataset.phase;
  assert.equal(phase(),"paused");
  a.read_through=1; a.unread_count=0; await ui.refresh();
  assert.equal(ui.el("execution-hint").hidden,true);
  await ui.draft("@a 帮忙看看");
  assert.equal(phase(),"paused");
  assert.equal(ui.el("send").disabled,false);
  a.membership_id = "new-a"; await ui.refresh();
  assert.equal(ui.el("execution-hint").hidden,true);
  await ui.draft("");
  a.unread_count=1; a.read_through=0; await ui.refresh();
  assert.equal(ui.el("execution-hint").hidden,true);
  b.status="paused"; b.execution.paused=true; await ui.refresh();
  assert.match(ui.el("execution-phase").textContent,/2 个已暂停/);
  b.status="running"; b.execution={active:true,execution_id:2};
  a.status="budget_exhausted"; await ui.refresh();
  assert.equal(phase(),"attention");
  assert.deepEqual(people(ui).map(row=>row.children[0].dataset.activityMember),["new-a","member-b"]);
  await ui.el("execution-toggle").emit("click");
  const button = people(ui)[0].children[0];
  assert.match(button.getAttribute("aria-label"),/档案.*回合预算用尽/);
  await button.emit("click"); await settle();
  assert.equal(ui.selectedAgent().membership_id,"new-a");
  assert.equal(ui.el("agent-tab-profile").getAttribute("aria-selected"),"true");
  assert.equal(api.calls.some(c=>/^\/v1\/(send|member\/(pause|run|cancel))$/.test(c.path)),false);
});
