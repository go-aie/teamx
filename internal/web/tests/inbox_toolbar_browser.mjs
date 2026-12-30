// Production DOM/CSS with isolated Inbox HTTP fixtures; no live platform writes.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile, mkdir, writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {fileURLToPath} from "node:url";
import {resolve, extname} from "node:path";
import {fixture} from "./web_member_platform_fixture.mjs";

const {chromium} = createRequire(new URL("../../../packaging/verifier/package.json", import.meta.url))("playwright");
const assets = fileURLToPath(new URL("../assets/", import.meta.url));
const output = resolve(process.argv[2] || ".local/inbox-toolbar-browser");
await mkdir(output, {recursive:true});
const html = (await readFile(resolve(assets, "index.html"), "utf8")).replace('<script type="module" src="/ui/app.js"></script>', "");
const api = fixture(), errors = [], reports = [];
let latest = 75, shared = false, writeError = "";
const status = () => ({latest_seq:latest, expired_through:0, retained_entries:latest, bytes:100, limits:{bytes:10000},
  ...(shared && {shared:{records:10000, pending:9999}}), write_error:writeError});
api.hook = (path, body) => {
  if (path === "/v1/member/inbox/status") return status();
  if (path === "/v1/member/inbox") {
    const end = Math.min(body.snapshot_seq, body.after + body.limit);
    return {snapshot_seq:body.snapshot_seq, next_after:end, has_more:end < body.snapshot_seq, status:status(),
      entries:Array.from({length:end - body.after}, (_, i) => ({seq:body.after + i + 1,
        item:{provider:"gitlab", channel:"todos", sender:{name:"Alice"}, text:`通知 ${body.after + i + 1}\n\n通知正文`}}))};
  }
};
const server = createServer(async (req, res) => {
  try {
    const url = new URL(req.url, "http://fixture");
    if (url.pathname === "/v1/updates") {
      res.writeHead(200, {"Content-Type":"text/event-stream"});
      res.write(`event: hello\ndata: ${JSON.stringify({protocol:1, installation_id:"inbox-toolbar", service_epoch:api.epoch, connection_id:"one", global_versions:{settings:"1", catalog:"1", platforms:"1"}})}\n\n`); return;
    }
    if (url.pathname.startsWith("/v1/")) {
      let raw = ""; for await (const chunk of req) raw += chunk;
      let data;
      try { data = url.pathname === "/v1/access/session" ? {login_enabled:false} : await api.request(url.pathname + url.search, raw ? JSON.parse(raw) : undefined); }
      catch (error) { if (!error.message.startsWith("Unexpected ")) throw error; res.writeHead(404); res.end("{}"); return; }
      res.writeHead(200, {"Content-Type":"application/json"}); res.end(JSON.stringify(data)); return;
    }
    if (url.pathname === "/") { res.writeHead(200, {"Content-Type":"text/html; charset=utf-8"}); res.end(html); return; }
    const path = resolve(assets, url.pathname.replace(/^\/ui\//, "")); assert.ok(path.startsWith(resolve(assets) + "/"));
    res.writeHead(200, {"Content-Type":extname(path) === ".css" ? "text/css" : extname(path) === ".svg" ? "image/svg+xml" : "text/javascript"});
    res.end(await readFile(path));
  } catch (error) { errors.push(error.message); res.writeHead(500); res.end("{}"); }
});
await new Promise(done => server.listen(0, "127.0.0.1", done));
const browser = await chromium.launch({headless:true});
let page;
try {
  for (const viewport of [{width:1440, height:900}, {width:390, height:844}, {width:360, height:800}, {width:320, height:740}]) {
    const context = await browser.newContext({viewport}); page = await context.newPage();
    page.on("pageerror", error => errors.push(error.message)); page.setDefaultTimeout(10000);
    await page.goto(`http://127.0.0.1:${server.address().port}/`);
    await page.evaluate(async () => { const {createApp} = await import("/ui/application.mjs"); window.inboxApp = await createApp(); });
    await page.waitForFunction(() => document.getElementById("connection").textContent === "服务已连接");
    if (!await page.locator(".member-summary").count()) await page.locator(".room-choice").first().click();
    await page.evaluate(() => document.querySelector('.member-summary[data-activity-member="member-a"]').click());
    latest = 0;
    await page.locator("#agent-tab-inbox").click();
    await page.getByText("暂无通知", {exact:true}).filter({visible:true}).waitFor();
    assert.equal(await page.locator("#inbox-reload").isVisible(), true);
    for (const id of ["inbox-more", "inbox-toggle-all-inline", "inbox-latest", "inbox-pagination", "inbox-pagination-bottom"]) {
      assert.equal(await page.locator("#" + id).isVisible(), false);
    }
    latest = 75;
    await page.evaluate(() => window.inboxApp.reads.inbox());
    await page.locator("#inbox-latest").click();
    await page.waitForFunction(() => document.querySelectorAll("#inbox-entries > section").length === 25);
    for (const id of ["inbox-prev", "inbox-prev-bottom", "inbox-next", "inbox-next-bottom"]) {
      assert.equal(await page.locator("#" + id).getAttribute("data-tooltip"), id.includes("prev") ? "较新" : "较早");
      assert.equal(await page.locator("#" + id).getAttribute("aria-label"), id.includes("prev") ? "查看较新记录" : "查看较早记录");
    }
    assert.equal(await page.locator("#inbox-menu-status").count(), 0);
    await page.locator("#inbox-next").click();
    await page.waitForFunction(() => document.getElementById("inbox-page").textContent === "第 2 页");
    for (const width of viewport.width > 640 ? [600, 480, 440, 420, 380, 360, 340, 320, 300, 280, 260, 240] : [viewport.width]) {
      if (viewport.width > 640) {
        await page.locator("#workspace").evaluate((el, width) => {
          el.style.setProperty("--members-open-width", `${width}px`); el.style.setProperty("--members-width", `${width}px`);
        }, width);
        await page.waitForFunction(width => Math.abs(document.querySelector(".inbox-toolbar").getBoundingClientRect().width - width) < 2, width);
        await page.locator("#workspace").evaluate(el => Promise.all(el.getAnimations().map(animation => animation.finished)));
      }
      for (const updated of [false, true]) {
        if (updated) latest++;
        await page.evaluate(() => window.inboxApp.reads.inbox());
        const layout = await page.locator(".inbox-toolbar").evaluate(toolbar => {
          const visible = id => getComputedStyle(document.getElementById(id)).display !== "none";
          const rect = toolbar.getBoundingClientRect(), pager = toolbar.querySelector(".inbox-pagination").getBoundingClientRect();
          const view = document.getElementById("inbox-member-view");
          const lastAction = document.getElementById(visible("inbox-more") ? "inbox-more" : "inbox-toggle-all-inline").getBoundingClientRect();
          return {width:rect.width, container:view.clientWidth - parseFloat(getComputedStyle(view).paddingLeft) - parseFloat(getComputedStyle(view).paddingRight),
            height:rect.height, overflow:toolbar.scrollWidth > toolbar.clientWidth,
            overlap:lastAction.right > pager.left,
            aligned:Math.abs(pager.y + pager.height / 2 - rect.y - rect.height / 2) < 2,
            latest:visible("inbox-latest"), refresh:visible("inbox-reload"), count:visible("inbox-status"), bulk:visible("inbox-toggle-all-inline"), more:visible("inbox-more")};
        });
        assert.equal(layout.overflow, false, JSON.stringify({viewport, width, layout})); assert.equal(layout.aligned, true);
        assert.equal(layout.overlap, false, JSON.stringify({viewport, width, layout}));
        const compact = layout.container <= 400;
        assert.equal(layout.refresh, layout.container > 300); assert.equal(layout.latest, updated || !compact);
        assert.equal(layout.count, layout.container > 340);
        assert.equal(layout.bulk, layout.container > 260); assert.equal(layout.more, compact);
        if (layout.bulk) {
          const bulk = page.locator("#inbox-toggle-all-inline");
          assert.equal(await bulk.getAttribute("data-tooltip"), "全部收起");
          await bulk.click(); assert.equal(await bulk.getAttribute("data-tooltip"), "全部展开");
          assert.equal(await page.locator('#inbox-entries > section[data-expanded="false"]').count(), 25);
          await bulk.click(); assert.equal(await bulk.getAttribute("data-tooltip"), "全部收起");
        }
        const scroll = await page.locator("#inbox-member-view").evaluate(el => el.scrollTop);
        if (compact) {
          await page.locator("#inbox-more").click();
          assert.equal(await page.locator("#inbox-menu").evaluate(el => el.matches(":popover-open")), true);
          assert.equal(await page.locator("#inbox-menu-reload").isVisible(), !layout.refresh);
          assert.equal(await page.locator("#inbox-menu-latest").isVisible(), true);
          assert.equal(await page.locator("#inbox-toggle-all").isVisible(), !layout.bulk);
        }
        assert.equal(await page.locator("#inbox-member-view").evaluate(el => el.scrollTop), scroll);
        await page.screenshot({animations:"disabled", path:resolve(output, `${viewport.width}-${width}-${updated ? "new" : "idle"}.png`)});
        if (compact) {
          await page.keyboard.press("Escape");
          assert.equal(await page.evaluate(() => document.activeElement.id), "inbox-more");
        }
        assert.equal(await page.locator("#inbox-menu").isVisible(), false);
        assert.equal(await page.locator("#activity-dialog").evaluate(el => el.open), true);
        reports.push({viewport:viewport.width, width, updated, ...layout});
        if (updated) {
          await page.locator("#inbox-latest").click();
          await page.waitForFunction(() => document.getElementById("inbox-page").textContent === "第 1 页");
          await page.locator("#inbox-next").click();
          await page.waitForFunction(() => document.getElementById("inbox-page").textContent === "第 2 页");
        }
      }
    }
    await page.locator("#inbox-more").focus(); await page.keyboard.press("ArrowDown");
    await page.keyboard.press("End");
    const inlineBulk = await page.locator("#inbox-toggle-all-inline").isVisible();
    assert.equal(await page.evaluate(() => document.activeElement.id), inlineBulk ? "inbox-menu-latest" : "inbox-toggle-all");
    if (inlineBulk) { await page.keyboard.press("Escape"); await page.locator("#inbox-toggle-all-inline").click(); }
    else await page.keyboard.press("Enter");
    assert.equal(await page.locator("#inbox-menu").isVisible(), false);
    assert.equal(await page.locator('#inbox-entries > section[data-expanded="false"]').count(), 25);
    await page.locator("#inbox-more").click(); await page.locator("#agent-tab-inbox").click();
    assert.equal(await page.locator("#inbox-menu").isVisible(), false);
    if (viewport.width <= 640) {
      const before = await page.locator("#inbox-entries > section").first().getAttribute("data-inbox-seq");
      if (await page.locator("#inbox-reload").isVisible()) await page.locator("#inbox-reload").click();
      else { await page.locator("#inbox-more").click(); await page.locator("#inbox-menu-reload").click(); }
      await page.waitForFunction(() => document.getElementById("inbox-entries").getAttribute("aria-busy") === "false");
      assert.equal(await page.locator("#inbox-entries > section").first().getAttribute("data-inbox-seq"), before);
      shared = true; writeError = "测试写入失败";
      await page.evaluate(() => window.inboxApp.reads.inbox());
      assert.match(await page.locator("#inbox-notice").textContent(), /写入受阻/);
      assert.match(await page.locator("#inbox-status").getAttribute("title"), /共享 10000 条/);
      await page.locator("#inbox-more").click();
      await page.locator("#inbox-menu-latest").click();
      await page.waitForFunction(() => document.getElementById("inbox-page").textContent === "第 1 页");
      shared = false; writeError = "";
    }
    await context.close();
  }
  assert.deepEqual(errors, []);
  assert.equal(api.calls.some(call => /inbox\/confirm|actions\/execute|member\/run/.test(call.path)), false);
  await writeFile(resolve(output, "report.json"), JSON.stringify(reports, null, 2));
  console.log(JSON.stringify({cases:reports.length, errors, output}));
} catch (error) {
  if (page && !page.isClosed()) await page.screenshot({path:resolve(output, "failure.png"), fullPage:true}).catch(() => {});
  throw error;
} finally { await browser.close(); server.closeAllConnections(); await new Promise(done => server.close(done)); }
