import {test} from "node:test";
import assert from "node:assert/strict";
import {fixture} from "./web_member_platform_fixture.mjs";
import {platformGuidance} from "./platform_guidance_fixture.mjs";
import {launch, openMemberInbox} from "./web_app_harness.mjs";

const part = (row, name) => row.className === name ? row : row.children.map(child => part(child, name)).find(Boolean);
const toggle = row => part(row, "inbox-entry-toggle");
const content = row => part(row, "inbox-entry-content");
const providers = ["gmail", "gitlab", "lark", "scion", "another-platform"];

function setup() {
  const api = fixture();
  api.latest = 50; api.revision = 0;
  api.platformGuidance = [...platformGuidance, {provider:"gmail", label:"Gmail", allowed:true}];
  const entry = seq => ({seq, type:"platform_notification", partition:"private", item:{
    provider:providers[seq % providers.length], channel:"messages", sender:{name:`发送者 ${seq}`},
    text:`通知 ${seq} · 版本 ${api.revision}\n\n${"长正文 ".repeat(100)}`, created_at:"2026-12-05T03:51:00Z"
  }});
  const status = () => ({latest_seq:api.latest, expired_through:0, retained_entries:api.latest, bytes:100, limits:{bytes:10000}});
  api.hook = (path, body) => {
    if (path === "/v1/member/inbox/status") return status();
    if (path === "/v1/member/inbox") {
      const end = Math.min(body.snapshot_seq, body.after + body.limit);
      return {snapshot_seq:body.snapshot_seq, next_after:end, has_more:end < body.snapshot_seq, status:status(),
        entries:Array.from({length:end - body.after}, (_, i) => entry(body.after + i + 1))};
    }
  };
  return api;
}

test("all platforms share independent disclosure and bulk controls without writes", async () => {
  const api = setup(), ui = await launch(api);
  await openMemberInbox(ui, "member-a");
  const rows = ui.el("inbox-entries").children, reads = api.calls.length;
  assert.equal(rows.length, 25);
  assert.equal(ui.el("inbox-toggle-all").textContent, "全部收起");
  assert.equal(ui.el("inbox-toggle-all").disabled, false);
  for (const row of rows) {
    assert.equal(toggle(row).getAttribute("aria-expanded"), "true");
    assert.equal(toggle(row).getAttribute("aria-controls"), content(row).id);
    assert.equal(content(row).hidden, false);
  }
  for (const row of rows.slice(0, providers.length)) {
    await toggle(row).emit("click");
    assert.equal(content(row).hidden, true);
    assert.equal(toggle(row).title, "展开内容");
    assert.equal(part(row, "inbox-entry-header").hidden, false);
    assert.equal(part(row, "inbox-sender").hidden, false);
  }
  assert.equal(content(rows[5]).hidden, false);
  await ui.el("inbox-toggle-all").emit("click");
  assert.ok(rows.every(row => content(row).hidden));
  assert.equal(ui.el("inbox-toggle-all").textContent, "全部展开");
  await toggle(rows[0]).emit("click");
  assert.equal(content(rows[0]).hidden, false);
  assert.ok(rows.slice(1).every(row => content(row).hidden));
  assert.equal(ui.el("inbox-toggle-all").textContent, "全部收起", "mixed pages prioritize collapse");
  await ui.el("inbox-toggle-all").emit("click");
  assert.ok(rows.every(row => content(row).hidden));
  await ui.el("inbox-toggle-all").emit("click");
  assert.ok(rows.every(row => !content(row).hidden));
  assert.equal(api.calls.length, reads, "disclosure is local presentation only");
});

test("refresh and pagination retain individual choices, while unseen notifications and another member start expanded", async () => {
  const api = setup(), ui = await launch(api);
  await openMemberInbox(ui, "member-a");
  const row = () => ui.el("inbox-entries").children.find(row => row.dataset.inboxSeq === "30");
  await toggle(row()).emit("click");
  const old = row(); api.revision++;
  await ui.el("inbox-reload").emit("click");
  assert.notEqual(row(), old, "changed saved content rebuilds the row");
  assert.equal(content(row()).hidden, true);
  await ui.el("inbox-next").emit("click");
  assert.ok(ui.el("inbox-entries").children.every(row => !content(row).hidden));
  await ui.el("inbox-prev").emit("click");
  assert.equal(content(row()).hidden, true);
  assert.equal(ui.el("inbox-entries").children.filter(row => content(row).hidden).length, 1);
  api.latest++;
  await ui.el("inbox-latest").emit("click");
  assert.equal(content(row()).hidden, true);
  assert.equal(content(ui.el("inbox-entries").children.at(-1)).hidden, false);
  await openMemberInbox(ui, "member-b");
  assert.ok(ui.el("inbox-entries").children.every(row => !content(row).hidden));
});

for (const expanded of [false,true]) test(`bulk ${expanded ? "expand" : "collapse"} carries across older, newer and latest pages, with local exceptions`, async () => {
  const api = setup(), ui = await launch(api);
  await openMemberInbox(ui,"member-a");
  const rows = () => ui.el("inbox-entries").children;
  const row = seq => rows().find(row=>row.dataset.inboxSeq===String(seq));
  const bulk = async expanded => {
    const button=ui.el("inbox-toggle-all"), action=expanded ? "expand" : "collapse";
    if(button.dataset.action!==action)await button.emit("click");
    await button.emit("click");
  };
  await bulk(!expanded);
  await toggle(row(30)).emit("click");
  await ui.el("inbox-next").emit("click");
  assert.ok(rows().every(row=>content(row).hidden===expanded));
  await toggle(row(5)).emit("click");
  await bulk(expanded);
  assert.ok(rows().every(row=>content(row).hidden===!expanded));
  assert.match(ui.el("inbox-toggle-all").title,/后续翻页沿用/);
  await ui.el("inbox-prev").emit("click");
  assert.ok(rows().every(row=>content(row).hidden===!expanded),"bulk clears choices made on another page");
  await toggle(row(30)).emit("click");
  await ui.el("inbox-next").emit("click");
  assert.ok(rows().every(row=>content(row).hidden===!expanded),"one entry does not change the default");
  await ui.el("inbox-prev").emit("click");
  assert.equal(content(row(30)).hidden,expanded);
  api.latest++;
  await ui.el("inbox-latest").emit("click");
  assert.equal(content(row(30)).hidden,expanded,"latest retains the individual exception");
  assert.equal(content(row(51)).hidden,!expanded,"new arrivals use the bulk default");
  await ui.el("inbox-next").emit("click");await bulk(!expanded);
  await ui.el("inbox-prev").emit("click");
  assert.ok(rows().every(row=>content(row).hidden===expanded));
  await bulk(false);await openMemberInbox(ui,"member-b");
  assert.ok(rows().every(row=>!content(row).hidden),"another member starts with an independent view");
});

test("equal sequence numbers in different partitions and internal events fold independently", async () => {
  const api = setup(), original = api.hook;
  api.hook = (path, body) => {
    const result = original(path, body);
    if (path !== "/v1/member/inbox") return result;
    const entry = result.entries[0];
    return {...result, entries:[entry, {...structuredClone(entry), partition:"shared", shared:true},
      {seq:2, partition:"events", type:"task_event", task_event:{event_type:"operation_completed"}}]};
  };
  const ui = await launch(api); await openMemberInbox(ui, "member-a");
  const rows = ui.el("inbox-entries").children;
  await toggle(rows[0]).emit("click");
  assert.equal(content(rows[1]).hidden, false);
  await ui.el("inbox-reload").emit("click");
  assert.equal(content(ui.el("inbox-entries").children[0]).hidden, true);
  assert.equal(content(ui.el("inbox-entries").children[1]).hidden, false);
  await ui.el("inbox-toggle-all").emit("click");
  assert.ok(ui.el("inbox-entries").children.every(row => content(row).hidden));
});

test("collapsed notifications prioritize body previews and compact sources while Gmail keeps its subject", async () => {
  const api = setup(), original = api.hook;
  const items = [
    {provider:"gitlab",channel:"events",sender:{name:"Alice"},action:"发表了评论",project:"product/team/requirements",context:{name:"product/team/requirements · 工作项 #4438 · 图片工具"},text:"> **这里需要修改** [说明](https://example.test/long-tracking-url)"},
    {provider:"gitlab",channel:"events",sender:{name:"Alice"},text:"> ![截图](/uploads/private.png){width=24 height=24}"},
    {provider:"lark",channel:"messages",sender:{name:"张三"},conversation:{type:"group",name:"很长的产品研发协作群名"},truncated:true,text:"@李四（open_id: ou_saved） 请确认\nimage_key: img_saved\n\n正文已截断，内容可能不完整"},
    {provider:"lark",channel:"messages",sender:{name:"张三"},text:"![飞书图片](lark-image:img_saved)\n[图片内容需通过附件读取]"},
    {provider:"lark",channel:"messages",sender:{name:"张三"},text:"file_name: review.pdf\nfile_key: file_saved\n[file 消息；附件未读取／类型不支持理解]"},
    {provider:"gmail",channel:"messages",sender:{name:"Weekly <weekly@example.test>"},conversation:{name:"本周进展"},text:"邮件正文"},
    {provider:"gitlab",channel:"events",sender:{name:"Alice"},action:"开启了合并请求",text:""},
  ];
  const saved = structuredClone(items);
  api.hook = (path,body) => {
    const data = original(path,body);
    return path === "/v1/member/inbox" ? {...data, entries:items.map((item,i)=>({seq:i+1,item}))} : data;
  };
  const ui = await launch(api); await openMemberInbox(ui,"member-a");
  const rows = ui.el("inbox-entries").children;
  const previews = rows.map(row=>part(row,"inbox-entry-preview")?.textContent);
  assert.deepEqual(previews,["：这里需要修改 说明","：[图片]","：@李四 请确认 [图片]","：[图片]","：[文件：review.pdf]",undefined,undefined]);
  assert.equal(part(rows[0],"inbox-context-compact").textContent,"requirements · 工作项 #4438 · 图片工具");
  assert.equal(part(rows[0],"inbox-context-full").textContent,items[0].context.name);
  assert.equal(part(rows[0],"inbox-chat").title,items[0].context.name);
  assert.equal(part(rows[2],"inbox-chat").textContent,items[2].conversation.name);
  assert.equal(part(rows[5],"inbox-entry-label").textContent,"Weekly · 本周进展");
  await ui.el("inbox-toggle-all").emit("click");
  assert.match(toggle(rows[0]).getAttribute("aria-label"),/这里需要修改 说明/);
  assert.ok(rows.every(row=>content(row).hidden));
  await toggle(rows[0]).emit("click");
  assert.doesNotMatch(toggle(rows[0]).getAttribute("aria-label"),/这里需要修改/);
  assert.equal(part(rows[0],"message-text").textContent,items[0].text);
  assert.deepEqual(items,saved,"previews must not change saved facts or Agent input");
});
