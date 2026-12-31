// Explicit browser check: node internal/web/tests/conversation_reader_browser.mjs [screenshot-directory]
import assert from "node:assert/strict";
import { readFile, mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";
const { chromium } = createRequire(new URL("../../../packaging/verifier/package.json", import.meta.url))("playwright");
const output = process.argv[2];
if (output) await mkdir(output, {recursive:true});
const browser = await chromium.launch();
const origin = "https://reader.test";
const html = preview => `<!doctype html><html lang="zh-CN"><meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <script src="/theme.js"></script>
  <link rel="stylesheet" href="/styles/theme.css">
  ${preview ? '<link rel="stylesheet" href="/style.css">' :
    ["base", "controls", "conversation", "responsive", "browser"].map(name => `<link rel="stylesheet" href="/styles/${name}.css">`).join("")}
  <link rel="stylesheet" href="/styles/conversation-reader.css">
  <main style="height:100dvh"></main></html>`;

async function check(width, height, preview) {
  const touch = width < 640;
  const page = await browser.newPage({viewport:{width,height}, hasTouch:touch, isMobile:touch,
    permissions:["clipboard-read","clipboard-write"], timezoneId:"Asia/Shanghai"});
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  page.setDefaultTimeout(5000);
  await page.route("**/*", async route => {
    const url = new URL(route.request().url());
    if (url.origin === origin && url.pathname === "/") return route.fulfill({contentType:"text/html", body:html(preview)});
    if (url.origin !== origin || !/^\/[\w/-]+\.(?:css|m?js)$/.test(url.pathname) || url.pathname === "/application.mjs") {
      errors.push(url.href);
      return route.abort();
    }
    return route.fulfill({contentType:url.pathname.endsWith(".css") ? "text/css" : "text/javascript",
      body:await readFile(new URL("../assets" + url.pathname, import.meta.url))});
  });
  await page.goto(origin);
  await page.evaluate(async preview => {
    const {mountConversationReader} = await import("/features/conversation-reader.mjs");
    const all = Array.from({length:24}, (_, i) => ({
      number:i+1, kind:i%2 ? "agent" : "human", name:i%2 ? "架构师" : "分享者",
      text:"讨论记录 " + (i+1), at:`2026-12-${i < 12 ? 29 : 30}T05:${30+i}:00Z`
    }));
    all[0].text = "第一步做什么？";
    all[1].text = "建议先验证阅读路径。";
    all[1].reply_to = 1;
    all[16].text = "边界消息";
    Object.assign(all[17], {text:"请验证长消息的正文。\n" + "长文内容。".repeat(260)});
    Object.assign(all[18], {text:"请复核插图。", attachments:["image","file"], reply_unavailable:true});
    Object.assign(all[19], {text:"可以参考[站内资料](" + location.origin + "/v1/read)和[公开文档](https://docs.test/)。\n![资料](https://assets.test/picture)\n- [x] 已复核"});
    Object.assign(all[20], {text:"检查下面的代码。\n\n```js\n" + "const message = '讨论记录';".repeat(9) + "\n```"});
    Object.assign(all[21], {text:"已检查，**代码块**可以横向滚动。", reply_to:21});
    all[22].text = "先回顾最初的问题。";
    Object.assign(all[23], {text:"按第一次讨论的结论，先验证阅读路径。", reply_to:1});
    window.calls = [];
    window.entered = 0;
    window.reader = mountConversationReader(document.querySelector("main"), {
      preview, enterSpace:() => window.entered++,
      async read(query, signal) {
        calls.push(query);
        const start = query.around ? 0 : query.before ? query.before - 9 : query.after ?? 16;
        const page = {title:"架构讨论", mode:"snapshot", as_of:"2026-12-30T06:00:00Z",
          expires_at:"2027-01-06T06:02:00Z", through:24, has_older:start>0, has_newer:start+8<24,
          messages:all.slice(start, start+8), include_tasks:false};
        if (window.live) {
          page.mode = "live";
          if (start >= 24) {
            page.through = query.through;
            const end = Math.min(start + 50, page.through);
            page.has_newer = end < page.through;
            page.messages = Array.from({length:end-start}, (_,i) =>
              ({...all[0], number:start+i+1, text:"新增发言 " + (start+i+1)}));
          }
        }
        if (preview) page.boundary = {through_seq:96, as_of:page.as_of};
        if (window.pause) {
          window.signal = signal;
          await new Promise(resolve => window.release = resolve);
        }
        if (window.empty) return {...page, through:0, messages:[], has_older:false};
        if (window.failure) throw {status:window.failure};
        return page;
      }
    });
    await reader.load();
  }, preview);
  const activate = locator => touch ? locator.tap() : locator.click();
  const button = name => page.getByRole("button", {name, exact:true});
  const timeline = page.locator(".timeline");
  const row = number => page.locator(`[data-number="${number}"]`);
  const header = await page.locator("header").innerText();
  const expected = preview ? ["链接可转发", "不含聊天附件和后续消息", "无法收回"] : ["架构讨论", "只读", "2027/01/06 14:02"];
  for (const text of ["14:00", "24 条消息", ...expected]) assert.ok(header.includes(text), header);
  assert.equal(header.includes("架构讨论"), !preview);
  assert.equal(header.includes("链接可转发"), preview);
  assert.equal(await page.locator("form,textarea,input,img,[contenteditable],button.author,.avatar[role],.reply-button,.message-interactions,.mentioned").count(), 0);
  await timeline.focus();
  await page.keyboard.press("Control+Enter");
  await timeline.evaluate(element => {
    const dataTransfer = new DataTransfer();
    dataTransfer.items.add(new File(["test"], "draft.txt"));
    element.dispatchEvent(new DragEvent("drop", {bubbles:true, dataTransfer}));
  });
  assert.equal(await page.locator("a").count(), 1);
  assert.equal(await page.locator("a").getAttribute("rel"), "noopener noreferrer");
  assert.equal(await page.locator("a").getAttribute("href"), "https://docs.test/");
  assert.equal(await row(19).locator("button").count(), 0);
  assert.match(await row(19).innerText(), /引用内容未分享.*图片未分享.*文件未分享/s);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth && document.querySelector(".timeline").scrollWidth <= innerWidth), true);
  assert.equal(await page.evaluate(() => window.entered), 0);
  const enterSpace = button("进入我的空间");
  assert.equal(await enterSpace.count(), preview ? 0 : 1);
  if (!preview) {
    assert.equal(await enterSpace.innerText(), "我的空间");
    assert.ok(await enterSpace.locator("svg").isVisible());
    if (touch) {
      const title = await page.getByRole("heading",{name:"架构讨论"}).boundingBox();
      assert.ok(Math.abs(title.x + title.width/2 - width/2) < 1);
      const action = await enterSpace.boundingBox();
      assert.ok(title.x + title.width <= action.x && action.x + action.width <= width);
      assert.equal((await page.locator(".room-header").boundingBox()).height,44);
    }
    await activate(enterSpace);
  }
  assert.equal(await page.evaluate(() => window.entered), preview ? 0 : 1);
  await page.emulateMedia({colorScheme:"dark"});
  await page.waitForFunction(() => document.documentElement.dataset.theme === "dark");
  await page.emulateMedia({colorScheme:touch ? "dark" : "light"});
  await page.waitForFunction(theme => document.documentElement.dataset.theme === theme, touch ? "dark" : "light");
  if (output) await page.screenshot({path:join(output,`reader-${width}-${preview ? "preview" : "visitor"}.png`)});
  assert.doesNotMatch(await row(22).locator(".message-reference").textContent(), /复制代码/);
  await activate(button("复制代码"));
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), await page.locator("pre").textContent());
  assert.ok((await row(18).innerText()).includes("长文内容。".repeat(260)));
  assert.equal(await row(18).locator("summary").count(),0);
  await row(22).locator(".message-reference").press("Enter");
  assert.ok(await row(21).evaluate(el => el === document.activeElement));
  await page.keyboard.press("Escape");
  assert.equal(await page.evaluate(() => calls.length), 1);
  const ref = row(24).locator(".message-reference");
  await ref.scrollIntoViewIfNeeded();
  const position = await timeline.evaluate(el => el.scrollTop);
  await activate(ref);
  await row(1).waitFor();
  assert.ok(await row(1).evaluate(el => el === document.activeElement));
  await activate(row(2).locator(".message-reference"));
  await activate(button("加载较新消息"));
  await row(16).waitFor();
  assert.equal(await page.locator(".day-divider").count(), 2);
  await activate(button("返回原处"));
  assert.ok(Math.abs(await timeline.evaluate(el => el.scrollTop) - position) <= 1);
  assert.ok(await ref.evaluate(el => el === document.activeElement));
  assert.ok((await row(18).innerText()).includes("长文内容。".repeat(260)));
  await timeline.evaluate(el => el.scrollTop = 0);
  const top = (await row(17).boundingBox()).y;
  await activate(button("加载更早消息"));
  await row(9).waitFor();
  assert.ok(Math.abs((await row(17).boundingBox()).y - top) <= 1);
  await activate(button("加载更早消息"));
  assert.equal(await page.locator(".message").count(), 24);
  assert.equal(await page.locator(".day-divider").count(), 2);
  assert.match(await ref.textContent(), /第一步做什么/);
  const bound = preview ? {boundary:{through_seq:96, as_of:"2026-12-30T06:00:00Z"}} : {};
  assert.deepEqual(await page.evaluate(() => calls), [{}, ...[{around:1},{after:8},{before:17},{before:9}].map(q => ({...q, through:24, ...bound}))]);

  assert.deepEqual(await page.evaluate(() => reader.boundary), bound.boundary);
  if (preview) {
    const refresh = button("刷新预览");
    await timeline.evaluate(el => el.scrollTop = 0);
    const first = await row(1).boundingBox();
    await page.evaluate(() => { window.pause = true; });
    await activate(refresh);
    assert.ok(await refresh.isDisabled());
    assert.equal(await page.evaluate(() => reader.boundary), undefined);
    assert.deepEqual(await row(1).boundingBox(), first);
    await page.evaluate(() => { window.pause = false; release(); });
    await page.waitForFunction(() => !document.querySelector("#share-refresh").disabled);
    assert.deepEqual(await page.evaluate(() => calls.slice(-2)), [{}, {around:1, through:24, ...bound}]);
    assert.deepEqual(await row(1).boundingBox(), first);
    await page.evaluate(() => { window.failure = 503; });
    await activate(refresh);
    await page.getByText(/刷新失败/).waitFor();
    assert.equal(await page.evaluate(() => reader.boundary), undefined);
    assert.ok(await row(1).isVisible());
    await page.evaluate(() => { window.failure = 0; });
    await activate(refresh);
    await page.getByText(/刷新失败/).waitFor({state:"hidden"});
    assert.deepEqual(await page.evaluate(() => reader.boundary), bound.boundary);

    await page.evaluate(() => reader.load());
    await activate(refresh);
    await row(24).waitFor();
    await activate(button("回到开头"));
    await row(1).waitFor();
    assert.deepEqual(await page.evaluate(() => calls.slice(-2)), [{}, {around:1, through:24, ...bound}]);
    assert.equal(await timeline.evaluate(el => el.scrollTop), 0);
    await activate(button("返回原处"));
    await row(24).waitFor();
    assert.ok(await button("回到开头").evaluate(el => el === document.activeElement));
  }
  if (!preview && !touch) {
    await page.evaluate(async () => { window.live = true; await reader.load(); });
    await activate(ref);
    await row(1).waitFor();
    await page.evaluate(() => reader.catchUp(75));
    assert.deepEqual(await page.evaluate(() => calls.slice(-2)), [{after:24, through:75}, {after:74, through:75}]);
    assert.ok(await row(1).evaluate(el => el === document.activeElement));
    assert.equal(await row(75).count(), 0);
    await activate(button("返回原处"));
    await activate(button("有新消息"));
    assert.equal(await page.locator(".message").count(), 59);
    assert.ok(await row(75).evaluate(el => el.getBoundingClientRect().bottom <= innerHeight));
    await page.evaluate(() => { window.pause = true; window.update = reader.catchUp(76); });
    await page.evaluate(async () => {
      reader.fail(404);
      window.pause = window.live = false;
      release();
      await window.update;
    });
    assert.equal(await page.locator(".message").count(), 0);
  }
  await page.evaluate(async () => { await reader.load(); window.pause = true; });
  await activate(ref);
  await page.evaluate(() => reader.fail(404));
  assert.equal(await page.evaluate(() => signal.aborted), true);
  await page.evaluate(() => { window.pause = false; release(); });
  assert.match(await page.locator("main").innerText(), /此分享已不可用，请联系分享者。/);
  assert.doesNotMatch(await page.locator("main").innerHTML(), /架构讨论|分享者：|讨论记录|第一步|2027/);
  assert.equal(await page.evaluate(() => reader.boundary), undefined);
  const retry = button("重试");
  const error = page.getByRole("heading", {name:"此分享已不可用，请联系分享者。"});
  const errorBox = await error.boundingBox(), retryBox = await retry.boundingBox();
  await page.evaluate(preview => { window.pause = true; window.failure = preview ? 409 : 401; }, preview);
  await activate(retry);
  assert.deepEqual(await error.boundingBox(), errorBox);
  assert.deepEqual(await retry.boundingBox(), retryBox);
  assert.ok(await retry.isDisabled());
  await page.evaluate(() => { window.pause = false; release(); });
  assert.ok(await retry.isEnabled());
  assert.match(await page.locator("main").innerText(), preview ? /预览已失效/ : /重新登录/);
  await page.evaluate(() => window.failure = 503);
  await activate(button("重试"));
  assert.match(await page.locator("main").innerText(), /暂时无法读取/);
  await page.evaluate(() => { window.failure = 0; window.empty = true; });
  await activate(button("重试"));
  assert.match(await page.locator("main").innerText(), preview ? /无法生成链接/ : /暂无可查看/);
  assert.equal(await page.evaluate(() => reader.boundary), undefined);
  await page.evaluate(async () => {
    window.empty = false;
    await reader.load();
    reader.clear();
  });
  assert.match(await page.locator("main").innerText(), /正在读取/);
  assert.equal(await page.locator(".message").count(), 0);
  await page.evaluate(() => reader.destroy());
  assert.equal(await page.locator("main").innerHTML(), "");
  assert.deepEqual(errors, []);
  await page.close();
  console.log(`${width} ${preview ? "preview" : "visitor"} passed`);
}

try {
  await check(1440, 900, false);
  await check(1440, 900, true);
  await check(390, 844, true);
  await check(390, 844, false);
  await check(320, 680, false);
} finally {
  await browser.close();
}
