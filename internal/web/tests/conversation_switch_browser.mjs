// Real Chromium, production markup and CSS, controlled HTTP/SSE APIs.
// Samples every animation frame during cold entry and cached revalidation.
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { readFile, mkdir, writeFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
import { resolve, extname } from "node:path";
import { fixture } from "./web_member_platform_fixture.mjs";

const { chromium } = createRequire(new URL("../../../packaging/verifier/package.json", import.meta.url))("playwright");
const assets = fileURLToPath(new URL("../assets/", import.meta.url));
const output = resolve(process.argv[2] || ".local/conversation-switch-browser");
await mkdir(output, { recursive: true });
const html = (await readFile(resolve(assets, "index.html"), "utf8")).replace('<script type="module" src="/ui/app.js"></script>', "");
const api = fixture(), globalVersions = { settings:"1", catalog:"1", platforms:"1" };
const rooms = ["R", "S", "DM"].map(id => ({ room_id:id, room_instance:`instance-${id}`, name:id, status:"ready", runtime_status:"ready",
  is_direct:id === "DM", service:{room_id:id, room_instance:`instance-${id}`, service_epoch:`runtime-${id}`} }));
let delayedRoom, delayedReadingRoom, seenMentions = true, connections = 0;
const releases = [], readingReleases = [], errors = [], reports = [];
const messages = room => Array.from({length:16}, (_, i) => ({seq:i+1, text:`${room} message ${i+1}\n\n${i < 2 ? "@tester " : ""}A stable conversation body with enough content to preserve a reading position.`,
  author:{kind:"agent",id:"a"}, created_at:"2026-11-25T00:00:00Z"}));
api.hook = (path, body) => {
  if (path === "/v1/ui") return {managed:true, installation_id:"switch-browser", service_epoch:api.epoch, time_zone:"Asia/Shanghai", settings_version:1};
  if (path === "/v1/rooms") return {service_epoch:api.epoch, operator:"tester", rooms, teams:[], time_zone:"Asia/Shanghai", settings_version:1};
  if (path === "/v1/platforms/interactions/list") return {interactions:[]};
  if (path === "/v1/read") return {messages:messages(body.room_id).filter(m => m.seq > (body.after || 0)),snapshot_seq:16,cleared_through:0,has_more:false};
  if (path === "/v1/member/list" && body.room_id === "DM") return {members:[api.members[0]]};
  if (path === "/v1/human-read/state") return {version:2,room_id:body.room_id,room_instance:body.room_instance,operator_id:"tester",revision:0,
    snapshot_seq:16,cleared_through:0,opened_through:16,mention_seen_seqs:seenMentions ? [1,2] : [],unseen_mention_seqs:seenMentions ? [] : [1,2],unread_count:seenMentions ? 0 : 2,mention_count:seenMentions ? 0 : 2,
    ...(body.include_new_messages ? {new_message_seqs:[]} : {})};
};
const server = createServer(async (req, res) => {
  try {
    const url = new URL(req.url, "http://fixture");
    if (url.pathname === "/v1/updates") {
      res.writeHead(200, {"Content-Type":"text/event-stream", "Cache-Control":"no-store"});
      res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:"switch-browser",service_epoch:api.epoch,connection_id:`connection-${++connections}`,global_versions:globalVersions})}\n\n`);
      return;
    }
    if (url.pathname.startsWith("/v1/")) {
      let raw = ""; for await (const chunk of req) raw += chunk;
      const body = raw ? JSON.parse(raw) : undefined;
      if (body?.room_id === delayedRoom && ["/v1/read", "/v1/member/list"].includes(url.pathname)) await new Promise(done => releases.push(done));
      if (body?.room_id === delayedReadingRoom && url.pathname === "/v1/human-read/state") await new Promise(done => readingReleases.push(done));
      let data;
      if (url.pathname === "/v1/access/session") data = {login_enabled:false};
      else try { data = await api.request(url.pathname + url.search, body); }
      catch (error) { if (!error.message.startsWith("Unexpected ")) throw error; res.writeHead(404); res.end("{}"); return; }
      res.writeHead(200, {"Content-Type":"application/json", "Cache-Control":"no-store"}); res.end(JSON.stringify(data)); return;
    }
    if (url.pathname === "/") { res.writeHead(200, {"Content-Type":"text/html; charset=utf-8"}); res.end(html); return; }
    const path = resolve(assets, url.pathname.replace(/^\/ui\//, ""));
    assert.ok(path.startsWith(assets));
    res.writeHead(200, {"Content-Type":extname(path) === ".css" ? "text/css" : extname(path) === ".svg" ? "image/svg+xml" : "text/javascript"});
    res.end(await readFile(path));
  } catch (error) { errors.push(error.message); res.writeHead(500); res.end("{}"); }
});
await new Promise(done => server.listen(0, "127.0.0.1", done));
const browser = await chromium.launch({headless:true});
const release = () => { delayedRoom = undefined; for (const done of releases.splice(0)) done(); };
const releaseReading = () => { delayedReadingRoom = undefined; for (const done of readingReleases.splice(0)) done(); };
try {
  for (const [name, width, height] of [["desktop",1440,900], ["phone",390,844]]) {
    seenMentions = true;
    const context = await browser.newContext({viewport:{width,height},hasTouch:name === "phone",isMobile:name === "phone"}), page = await context.newPage();
    page.on("pageerror", error => errors.push(error.message));
    await page.goto(`http://127.0.0.1:${server.address().port}/`);
    await page.evaluate(async () => { const {createApp} = await import("/ui/application.mjs"); window.switchApp = await createApp(); });
    const ready = () => page.waitForFunction(() => document.querySelector("#connection").textContent === "服务已连接");
    const select = async room => {
      if (name === "phone" && !await page.locator("#room-nav").isVisible()) await page.locator("#mobile-back-to-rooms").click();
      await page.locator(".room-choice").filter({has:page.locator("strong", {hasText:new RegExp(`^${room}$`)})}).click();
    };
    await ready();
    await select("R"); await ready();
    // Headless Chromium doesn't paint OS rubber-banding. Check the effective
    // boundary behavior after desktop and mobile styles have both cascaded.
    const bouncing = await page.evaluate(() => {
      const surfaces = [":root", "#room-nav", "#timeline", "#member-sidebar", "#activity-body",
        "#message-input", "#settings-panels", "#create-dialog", "#conversation-menu", "#files-body"];
      return surfaces.filter(selector => getComputedStyle(document.querySelector(selector)).overscrollBehaviorY !== "none");
    });
    assert.deepEqual(bouncing, []);
    // Cold entry: no welcome/empty-members frame while HTTP is pending.
    delayedRoom = "S";
    await select("S");
    await page.waitForFunction(() => !document.querySelector("#conversation-loading").hidden);
    await page.evaluate(() => {
      window.framesSeen = {empty:0, membersEmpty:0, blank:0, replacement:0, samples:0};
      window.sampling = true;
      function sample() {
        if (!window.sampling) return;
        const $ = id => document.getElementById(id), frames = window.framesSeen;
        frames.samples++;
        if (!$("empty").hidden) frames.empty++;
        if (!$("member-empty").hidden) frames.membersEmpty++;
        if ($("conversation-loading").hidden && !$("messages").children.length) frames.blank++;
        requestAnimationFrame(sample);
      }
      requestAnimationFrame(sample);
    });
    await page.screenshot({path:resolve(output, `${name}-loading.png`)});
    await page.waitForTimeout(200); release(); await ready();
    const cold = await page.evaluate(() => { window.sampling = false; return window.framesSeen; });
    assert.ok(cold.samples > 2); assert.equal(cold.empty,0); assert.equal(cold.membersEmpty,0); assert.equal(cold.blank,0);
    // Return to cached R with fresh data held back, retaining a non-bottom anchor.
    await select("R"); await ready();
    await page.locator("#timeline").evaluate(el => el.scrollTop = Math.min(300, el.scrollHeight-el.clientHeight-150));
    const savedTop = await page.locator("#timeline").evaluate(el => el.scrollTop);
    await select("S"); await ready(); delayedRoom = "R";
    await select("R");
    await page.waitForFunction(() => document.querySelector("#message-1 .message-text")?.textContent.includes("R message"));
    await page.evaluate(() => {
      window.retainedMessage = document.getElementById("message-1");
      window.retainedBody = window.retainedMessage.querySelector(".message-text");
      window.framesSeen = {empty:0, replacement:0, animation:0, samples:0}; window.sampling = true;
      function sample() {
        if (!window.sampling) return;
        const frames = window.framesSeen; frames.samples++;
        if (!document.getElementById("empty").hidden) frames.empty++;
        if (document.getElementById("message-1") !== window.retainedMessage) frames.replacement++;
        if ([...document.querySelectorAll(".message")].some(node => node.getAnimations().length)) frames.animation++;
        requestAnimationFrame(sample);
      }
      requestAnimationFrame(sample);
    });
    assert.ok(Math.abs(await page.locator("#timeline").evaluate(el => el.scrollTop)-savedTop) < 2);
    await page.waitForTimeout(200); release(); await ready(); await page.waitForTimeout(100);
    const warm = await page.evaluate(() => { window.sampling = false; return {...window.framesSeen,bodyPreserved:document.querySelector("#message-1 .message-text") === window.retainedBody}; });
    assert.ok(warm.samples > 2); assert.equal(warm.empty,0); assert.equal(warm.replacement,0); assert.equal(warm.animation,0); assert.equal(warm.bodyPreserved,true);
    assert.ok(Math.abs(await page.locator("#timeline").evaluate(el => el.scrollTop)-savedTop) < 2);
    await page.screenshot({path:resolve(output, `${name}-cached.png`)});
    // The same cache/revalidation path also applies to private conversations.
    await select("DM"); await ready(); await select("R"); await ready(); delayedRoom = "DM";
    await select("DM");
    assert.equal(await page.locator("#conversation-loading").isVisible(),false);
    const direct = await page.locator("#message-1").elementHandle();
    release(); await ready();
    assert.equal(await direct.evaluate(node => node === document.getElementById("message-1")),true);
    if (name === "desktop") {
      // A width change must keep the latest message in view, or the reader's
      // current row if they have scrolled up. Exercise real text wrapping.
      const timeline = page.locator("#timeline");
      const height = await timeline.evaluate(el => {
        el.scrollTop = el.scrollHeight;
        return el.scrollHeight;
      });
      await page.locator("#conversation-details").click();
      await page.locator("#member-resizer").press("End");
      const resized = await timeline.evaluate(el => ({
        height:el.scrollHeight, gap:el.scrollHeight-el.clientHeight-el.scrollTop
      }));
      assert.ok(resized.height > height);
      assert.ok(Math.abs(resized.gap) <= 1);
      const row = page.locator("#message-6");
      const top = await row.evaluate(el => {
        const timeline = document.getElementById("timeline");
        timeline.scrollTop += el.getBoundingClientRect().top - timeline.getBoundingClientRect().top + 8;
        return el.getBoundingClientRect().top;
      });
      await page.locator("#close-activity").click();
      await page.locator("#member-rail").waitFor({state:"hidden"});
      assert.ok(Math.abs(await row.evaluate(el => el.getBoundingClientRect().top) - top) <= 1);
    }
    const reading = [];
    for (const seen of [true,false]) {
      seenMentions = true;
      await select("R"); await ready();
      await page.locator("#timeline").evaluate(el => el.scrollTop = el.scrollHeight);
      await select("S"); await ready(); delayedReadingRoom = "R"; seenMentions = seen;
      await page.evaluate(() => {
        window.mentionFrames = {samples:0,highlighted:0}; window.sampling = true;
        function sample() {
          if (!window.sampling) return;
          if (document.getElementById("room-name").textContent === "R") {
            window.mentionFrames.samples++;
            if (document.querySelector(".message.mentioned")) window.mentionFrames.highlighted++;
          }
          requestAnimationFrame(sample);
        }
        requestAnimationFrame(sample);
      });
      await select("R"); await ready(); await page.waitForTimeout(200);
      const frames = await page.evaluate(() => { window.sampling = false; return window.mentionFrames; });
      assert.ok(frames.samples > 2); assert.equal(frames.highlighted,0);
      releaseReading();
      await page.waitForFunction(expected => document.querySelectorAll(".message.mentioned").length === expected, seen ? 0 : 2);
      reading.push({seen,unknownStateFrames:frames.samples,incorrectHighlightFrames:frames.highlighted,verifiedHighlights:seen ? 0 : 2});
    }
    if (name === "phone") await checkPhoneHome(page);
    reports.push({viewport:name,cold,warm,directMessagePreserved:true,reading});
    await context.close();
  }
  assert.deepEqual(errors, []);
  await writeFile(resolve(output,"report.json"), JSON.stringify({passed:true,backend:"controlled HTTP/SSE",reports},null,2));
  console.log(JSON.stringify({passed:true,reports}));
} finally {
  release(); releaseReading(); await browser.close(); server.closeAllConnections(); await new Promise(done => server.close(done));
}

async function checkPhoneHome(page) {
  const nav = page.locator("#room-nav"), messages = page.locator("#mobile-tab-messages");
  for (let i = 1; i <= 28; i++) {
    const id = (i === 4 ? "助理" : "会话") + i, unread = [4,12,26,28].includes(i);
    rooms.push({room_id:id,room_instance:id,name:id,is_direct:unread,status:"ready",runtime_status:"ready",
      service:{room_id:id,room_instance:id,service_epoch:id},
      created_at:new Date(Date.UTC(2026,11,31-i)).toISOString(),
      human_read:{status:"ready",revision:1,snapshot_seq:5,cleared_through:0,unread_count:unread ? 2 : 0,mention_count:0}});
  }
  await page.evaluate(() => window.switchApp.refresh());
  await page.locator("#mobile-back-to-rooms").tap();
  await page.locator(".room-unread").first().waitFor();
  const doubleTap = async () => { await messages.tap(); await messages.tap(); };
  const aligned = name => page.waitForFunction(name => {
    const row = [...document.querySelectorAll(".room-entry")].find(el => el.querySelector("strong").textContent === name);
    return Math.abs(row.getBoundingClientRect().top - document.querySelector(".room-nav-tools").getBoundingClientRect().bottom) < 1;
  }, name, {timeout:3000});
  await messages.tap();
  assert.equal(await nav.evaluate(el => el.scrollTop),0);
  await messages.tap(); await aligned("助理4");
  await doubleTap(); await aligned("会话12");
  await doubleTap();
  await page.waitForFunction(() => {
    const el = document.querySelector("#room-nav");
    return el.scrollTop === el.scrollHeight - el.clientHeight;
  }, null, {timeout:3000});
  const last = await page.locator(".room-entry").last().boundingBox(), bar = await messages.boundingBox();
  assert.ok(last.y + last.height <= bar.y && bar.y - last.y - last.height < last.height);
  await page.screenshot({path:resolve(output,"home-bottom.png")});
  await doubleTap(); await aligned("助理4");
  assert.equal(await page.locator(".room-choice[aria-current=true] strong").innerText(),"R");
  assert.equal(await page.locator("#mobile-messages-unread").innerText(),"8");

  const session = await page.context().newCDPSession(page);
  const touch = (type,x,y) => session.send("Input.dispatchTouchEvent",{type,touchPoints:x == null ? [] : [{x,y}]});
  const drag = async (x,dx,dy=0,check) => {
    await touch("touchStart",x,240);
    for (let step=1;step<=5;step++) await touch("touchMove",x+dx*step/5,240+dy*step/5);
    if (check) await check();
    await touch("touchEnd");
    await page.waitForFunction(()=>!document.querySelector(".home-swiping"),null,{timeout:2000});
  };
  await drag(270,-160,0,async () => {
    // Measure both moving pages in the same frame, before lifting the finger.
    await page.waitForFunction(() => {
      const bounds = selector => document.querySelector(selector).getBoundingClientRect();
      const left = bounds("#room-nav"), right = bounds("#mobile-profile");
      return left.x < 0 && right.x > 0 && left.right === right.left && bounds("#mobile-primary-navigation").x === 0;
    }, null, {timeout:2000});
    await page.screenshot({path:resolve(output,"home-swipe.png")});
  });
  assert.equal(await page.locator("#mobile-tab-profile").getAttribute("aria-current"),"page");
  await drag(5,160);
  assert.equal(await page.locator("#mobile-tab-profile").getAttribute("aria-current"),"page");
  await drag(100,160);
  assert.equal(await messages.getAttribute("aria-current"),"page");
  await aligned("助理4");
  await drag(220,-32);
  assert.equal(await messages.getAttribute("aria-current"),"page");
  const before = await nav.evaluate(el => el.scrollTop);
  await drag(220,-25,-130);
  await page.waitForFunction(top => document.querySelector("#room-nav").scrollTop > top,before);
  assert.equal(await messages.getAttribute("aria-current"),"page");

  await page.emulateMedia({reducedMotion:"reduce"});
  await page.locator("#room-search").fill("会话");
  await page.locator("#room-search").blur();
  await doubleTap();
  await aligned("会话12");
  await drag(270,-160);
  await drag(100,160);
  await aligned("会话12");
  assert.equal(await page.locator("#room-search").inputValue(),"会话");
  await page.locator("#conversation-filter").tap();
  await page.locator("#conversation-filter-room").tap();
  await nav.evaluate(el => el.scrollTop = 120);
  assert.equal(await nav.evaluate(el => el.scrollTop),120);
  await doubleTap();
  assert.equal(await nav.evaluate(el => el.scrollTop),0);
  await page.locator("#conversation-filter").tap();
  await page.locator("#conversation-filter-all").tap();
  await page.locator("#room-search").fill("会话26");
  await page.locator("#room-search").blur();
  await doubleTap();
  assert.equal(await nav.evaluate(el=>el.scrollTop),0);
  assert.equal(await page.locator(".room-entry").count(),1);
  assert.equal(await page.locator("#mobile-messages-unread").innerText(),"8");
  const row = await page.locator(".room-choice").boundingBox();
  await touch("touchStart",120,row.y + row.height/2);
  await page.locator("#room-action-menu").waitFor({timeout:2000});
  await touch("touchEnd");
  assert.equal(await page.locator("#room-action-menu").isVisible(),true);
  assert.equal(await messages.getAttribute("aria-current"),"page");
  await session.detach();
}
