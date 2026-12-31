// Explicit e2e: node internal/web/tests/conversation_share_tasks_browser.mjs [screenshot-directory]
import assert from "node:assert/strict";
import { mkdir, readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";
const {chromium} = createRequire(new URL("../../../packaging/verifier/package.json", import.meta.url))("playwright");
const sample = JSON.parse(await readFile(new URL("../../room/testdata/conversation_share_tasks.json", import.meta.url)));
const output = process.argv[2];
if (output) await mkdir(output, {recursive:true});
const browser = await chromium.launch();
const origin = "https://tasks.test";
const styles = ["theme","base","controls","conversation","responsive","browser","conversation-reader","collaboration","conversation-share-tasks"];
const html = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<script src="/theme.js"></script>
${styles.map(s => '<link rel="stylesheet" href="/styles/'+s+'.css">').join("")}
<main style="height:100dvh"></main></html>`;

async function check(width, height) {
  const touch = width < 640;
  const page = await browser.newPage({viewport:{width,height}, isMobile:touch, hasTouch:touch,
    colorScheme:touch ? "dark" : "light", timezoneId:"Asia/Shanghai"});
  page.setDefaultTimeout(4500);
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  await page.route("**/*", async route => {
    const url = new URL(route.request().url());
    if (url.origin === origin && url.pathname === "/") return route.fulfill({body:html, contentType:"text/html"});
    if (url.origin !== origin || !/^\/[\w/-]+\.(?:css|m?js)$/.test(url.pathname) ||
        /\/(?:application|collaboration|collaboration-workers|task-sets)\.mjs$/.test(url.pathname)) {
      errors.push(url.href);
      return route.abort();
    }
    return route.fulfill({contentType:url.pathname.endsWith(".css") ? "text/css" : "text/javascript",
      body:await readFile(new URL("../assets"+url.pathname, import.meta.url))});
  });
  await page.goto(origin);
  await page.evaluate(async sample => {
    const {mountConversationReader} = await import("/features/conversation-reader.mjs");
    const {mountSharedTasks} = await import("/features/conversation-share-tasks.mjs");
    const host = document.querySelector("main");
    const messages = Array.from({length:24}, (_, i) => ({
      number:i+1, name:"分享者", kind:"human", text:"讨论记录 ".repeat(25), at:sample.observed_at
    }));
    const reader = mountConversationReader(host, {read:async () => ({
      title:"导出方案", mode:"snapshot", as_of:sample.observed_at, through:messages.length, messages
    })});
    await reader.load();
    window.timeline = host.querySelector(".timeline");
    timeline.scrollTop = 800;
    window.opened = [];
    window.preferences = [];
    for (const method of ["getItem","setItem"]) Storage.prototype[method] = key => preferences.push(key);
    window.tasks = mountSharedTasks(host, {timeline, toolbar:host.querySelector(".reader-range"), onOpenChange:open => opened.push(open)});
    window.data = sample;
    tasks.update(data);
  }, sample);
  const activate = locator => touch ? locator.tap() : locator.click();
  const button = name => page.getByRole("button", {name, exact:true});
  const shot = async name => {
    if (output) await page.screenshot({path:join(output, "tasks-"+width+"-"+name+".png")});
  };
  const drawer = page.locator(".shared-tasks"), list = page.locator(".shared-list"), detail = page.locator(".shared-detail");
  const filter = page.getByLabel("筛选任务"), graph = page.locator(".collaboration-graph-viewport");
  const row = n => page.locator("#shared-task-"+n), node = n => page.locator("#graph-shared-task-"+n+"-open");
  const focused = element => element.evaluate(el => document.activeElement === el);
  const scroll = element => element.evaluate(el => [el.scrollLeft, el.scrollTop]);
  const trigger = button("任务与进展");
  const anchor = () => page.evaluate(() => {
    const top = timeline.getBoundingClientRect().top;
    const row = [...timeline.querySelectorAll(".message")].find(el => el.getBoundingClientRect().bottom > top);
    return [row.dataset.number, Math.round(row.getBoundingClientRect().top - top)];
  });
  const original = await anchor();
  async function checkAnchor() {
    const [number, top] = await anchor();
    assert.equal(number, original[0]);
    assert.ok(Math.abs(top-original[1]) <= 1);
  }
  await activate(trigger);
  await drawer.evaluate(el => Promise.all(el.getAnimations().map(a => a.finished)));
  assert.equal(await drawer.evaluate(el => el.matches(":modal")), touch);
  await checkAnchor();
  assert.match(await drawer.innerText(), /最近观察 2026\/12\/30 14:00(?!:).*已完成 0\/2.*已取消 1.*开发者.*等待答复/s);
  assert.equal(await list.locator("button").count(), 5);
  assert.equal(await drawer.locator("input,textarea,a,form,button.collaboration-task-worker,[contenteditable]").count(), 0);
  assert.doesNotMatch(await drawer.textContent(), /我的任务|待你答复|需要我处理|刷新来源|执行活动|开始执行|重新派发/);
  await shot("list");
  await activate(row(1));
  assert.match(await detail.innerText(), /改进导出体验/);
  if (touch) await drawer.evaluate(el => el.requestClose());
  else await page.keyboard.press("Escape");
  assert.ok(await focused(row(1)));
  await filter.selectOption("hasBlockers");
  assert.equal(await list.locator("button").count(), 3);
  await activate(row(3));
  await activate(page.locator("#shared-before-2"));
  assert.match(await detail.innerText(), /生成报表.*等待答复.*已提交.*待验收.*支持按月导出.*包含表头/s);
  await activate(button("返回任务 #3"));
  assert.ok(await focused(page.locator("#shared-before-2")));
  await activate(button("返回任务列表"));
  assert.ok(await focused(row(3)));
  if (!touch) {
    await activate(button("展开侧栏"));
    assert.ok((await drawer.boundingBox()).width > 600);
    await checkAnchor();
    await activate(button("收起侧栏"));
    await page.getByRole("radio", {name:"任务列表"}).press("ArrowRight");
  } else await activate(page.getByRole("radio", {name:"依赖图"}));
  await graph.waitFor();
  assert.equal(await graph.locator(".collaboration-graph-node").count(), 4);
  assert.equal(await graph.locator("svg > path[data-from]").count(), 2);
  assert.equal(await graph.locator('[data-dimmed="true"]').count(), 1);
  await activate(button("放大"));
  assert.equal(await drawer.locator(".collaboration-graph-scale").textContent(), "120%");
  await graph.evaluate(el => el.scrollLeft = 270);
  const box = await graph.boundingBox();
  const x = box.x + box.width * .65, y = box.y + 12;
  if (touch) {
    const cdp = await page.context().newCDPSession(page);
    for (const [type,dx] of [["touchStart",0],["touchMove",76],["touchEnd",76]]) {
      await cdp.send("Input.dispatchTouchEvent", {type, touchPoints:type === "touchEnd" ? [] : [{x:x-dx,y}]});
    }
  } else {
    await page.mouse.move(x,y);
    await page.mouse.down();
    await page.mouse.move(x-76,y,{steps:4});
    await page.mouse.up();
  }
  assert.ok((await scroll(graph))[0] > 310);
  await shot("graph");
  await node(3).scrollIntoViewIfNeeded();
  const graphPosition = await scroll(graph);
  await activate(node(3));
  await page.evaluate(() => {
    Object.assign(data.tasks[2], {stage:"merged_awaiting_verification", review:"merged", merge:"merged",
      blocked_by:[], blockers:["verification"], assignee:"核验者"});
    data.counts = {awaiting_acceptance:1, merged_awaiting_verification:1};
    tasks.update(data);
  });
  assert.match(await detail.innerText(), /已合入，待结果核验.*核验者.*已合并/s);
  assert.ok((await drawer.locator(".shared-back svg").boundingBox()).x >= (await drawer.boundingBox()).x);
  if (!touch) {
    const [chat,tasks] = await page.locator(".reader-header,.shared-tasks > header").evaluateAll(headers =>
      headers.map(el => el.getBoundingClientRect().bottom));
    assert.ok(Math.abs(chat - tasks) < 1, "task details and messages start at the same height");
  }
  await shot("detail");
  await activate(button("返回任务依赖图"));
  assert.ok(await focused(node(3)));
  assert.deepEqual(await scroll(graph), graphPosition);
  assert.equal(await node(3).getAttribute("aria-pressed"), "true");
  assert.match(await node(3).getAttribute("aria-label"), /核验者/);
  await page.evaluate(() => {
    Object.assign(data.tasks[2], {stage:"completed", result_verification:"verified", blockers:[]});
    data.counts = {awaiting_acceptance:1, completed:1};
    tasks.update(data);
  });
  assert.ok(await focused(node(3)));
  assert.deepEqual(await scroll(graph), graphPosition);
  assert.equal(await node(3).getAttribute("aria-pressed"), "true");
  assert.equal(await page.locator("#graph-shared-task-3").getAttribute("data-dimmed"), "true");
  await activate(button("关闭任务面板"));
  assert.ok(await focused(trigger));
  await activate(trigger);
  assert.deepEqual(await scroll(graph), graphPosition);
  assert.equal(await drawer.locator(".collaboration-graph-scale").textContent(), "120%");
  assert.equal(await filter.inputValue(), "hasBlockers");
  await activate(page.getByRole("radio", {name:"任务列表"}));
  assert.equal(await row(3).count(), 0);
  await filter.selectOption("all");
  await page.evaluate(() => {
    for (let number=6; number<=30; number++) data.tasks.push({number, title:"补充检查 "+number, stage:"executing"});
    data.total += 25; data.counts.executing = 25;
    data.tasks[19].body = "**说明** [站内](/v1/read) [外链](https://docs.test/) ![原图](https://image.test/a)\n\n" + "详细任务要求。".repeat(350);
    tasks.update(data);
  });
  await row(20).scrollIntoViewIfNeeded();
  const position = await scroll(list);
  assert.ok(position[1] > 0);
  await activate(row(20));
  assert.equal(await detail.locator("img,form,input").count(), 0);
  assert.equal(await detail.locator("a").count(), 1);
  assert.equal(await detail.locator("a").getAttribute("rel"), "noopener noreferrer");
  assert.match(await detail.innerText(), /站内.*图片未分享/);
  await detail.evaluate(el => el.scrollTop = 390);
  await page.evaluate(() => {
    data.stale = true;
    data.tasks[19].stage = "completed";
    data.counts.completed++; data.counts.executing--;
    tasks.update(data);
  });
  assert.equal((await scroll(detail))[1], 390);
  assert.match(await detail.innerText(), /已完成/);
  await page.keyboard.press("Escape");
  assert.ok(await focused(row(20)));
  assert.deepEqual(await scroll(list), position);
  assert.match(await drawer.innerText(), /进展可能已过期/);
  await checkAnchor();
  assert.equal(await drawer.evaluate(el => el.scrollWidth <= el.clientWidth && el.getBoundingClientRect().right <= innerWidth+1), true);
  await page.evaluate(() => { tasks.destroy(); tasks.update(data); });
  assert.equal(await drawer.count(), 0);
  assert.equal(await trigger.count(), 0);
  assert.deepEqual(await page.evaluate(() => opened), [true,false,true]);
  assert.deepEqual(await page.evaluate(() => preferences), []);
  assert.deepEqual(errors, []);
  await page.close();
  console.log(width + " shared tasks passed");
}
try {
  await check(1440,900);
  await check(390,844);
  await check(320,680);
} finally { await browser.close(); }
