const {chromium} = require("playwright");
const assert = require("node:assert/strict");

async function visit(browser, site, external) {
  const {url:base,space,name,value} = site;
  const options = {ignoreHTTPSErrors:true, viewport:external ? {width:390,height:844} : {width:1280,height:800},
    hasTouch:external, isMobile:external, colorScheme:external ? "dark" : "light"};
  const owner = await browser.newPage({...options,permissions:["clipboard-read","clipboard-write"]});
  const visitor = await browser.newContext(options);
  const page = await visitor.newPage();
  const errors = [], unexpected = [], writes = [];
  for (const p of [owner,page]) {
    p.setDefaultTimeout(8000);
    p.on("pageerror", e => errors.push(e.message));
    p.on("response", r => {
      const url = new URL(r.url());
      if (url.pathname.startsWith("/ui/") && !r.ok()) errors.push(url.pathname);
    });
  }
  await owner.context().addCookies([{url:base,name,value,secure:true,httpOnly:true,sameSite:"Lax"}]);
  owner.on("request",r => {
    if (r.url().endsWith("/rooms/share/apply")) writes.push(r.postDataJSON());
  });
  const click = id => owner.locator("#" + id).click();
  await owner.goto(base + "/s/" + space + "/");
  await owner.locator(".room-choice").filter({hasText:"复核讨论"}).click();
  await owner.locator("#room-name").filter({hasText:"复核讨论"}).waitFor();
  await click("room-menu-label");
  await click("conversation-open-share");
  await owner.locator("#share-preview .message").first().waitFor();
  assert.equal(await owner.locator("#share-days").inputValue(),"7");
  assert.equal(await owner.locator("#share-mode").isVisible(),false);
  if (!external) {
    await owner.locator("#share-preview .history-load").click();
    await owner.locator('#share-preview [data-number="1"]').waitFor();
  }
  const expiry = await owner.locator("#share-expiry").textContent();
  await owner.locator("#share-days").selectOption("1");
  assert.match(expiry, /预计 .* 到期/);
  assert.notEqual(await owner.locator("#share-expiry").textContent(),expiry);
  await click("share-apply");
  await owner.locator("#share-copy").waitFor();
  const link = await owner.locator("#share-link").inputValue();
  let fragment = new URL(link).hash.slice(1);
  assert.ok(link.startsWith(base + "/share#v1." + space + "."));
  assert.equal(writes[0].valid_days,1);
  if (external) await owner.evaluate(() => Object.defineProperty(navigator,"clipboard",{value:undefined}));
  await click("share-copy");
  await owner.getByText(external ? /手动复制选中/ : /链接已复制/).waitFor();
  if (!external) assert.ok(await owner.evaluate(url => navigator.clipboard.readText().then(text=>text===url),link));
  await owner.locator("#share-header button").click();
  await owner.locator("#share-status").waitFor();
  assert.equal(await owner.locator("#share-link").inputValue(),"");

  let reading = true;
  // Leave a second tab at the login prompt while the reader signs in. Its
  // pending link will be replaced before this tab resumes the same session.
  const waiting = await visitor.newPage();
  waiting.setDefaultTimeout(8000);
  visitor.on("request", r => {
    const url = new URL(r.url());
    const share = url.pathname.startsWith("/v1/share/");
    if (r.url().includes(fragment) || r.postData()?.includes(fragment) ||
        r.headers()["x-teamx-share"] !== (share ? fragment : undefined)) errors.push("unexpected credential transport");
    if (reading && url.origin === base && !/^\/(?:share$|access$|v1\/(?:access\/(?:session|method|login|sso\/(?:login|callback))|share\/(?:messages|check))$|ui\/)/.test(url.pathname)) unexpected.push(url.pathname);
  });
  if (external) await page.route("https://opencsg.example/**", route => {
    const params = new URL(route.request().url()).searchParams;
    const url = new URL(params.get("redirect_uri"));
    assert.equal(url.search, "");
    assert.equal(params.has("return_to"), false);
    url.searchParams.set("state",params.get("state"));
    url.searchParams.set("code","reader");
    return route.fulfill({status:303,headers:{location:url.href}});
  });
  await waiting.goto(link);
  await waiting.getByRole("button",{name:"登录后查看"}).click();
  await waiting.locator(external ? "#sso-login-submit" : "#token").waitFor();
  if (!external) await page.clock.install();
  const landing = await page.goto(link);
  assert.equal(landing.status(),200);
  assert.deepEqual(errors,[]);
  await page.getByRole("button",{name:"登录后查看"}).click();
  if (external) {
    // A personal SSO attempt in another tab must keep its own target.
    const ordinary = await visitor.newPage();
    ordinary.setDefaultTimeout(8000);
    await ordinary.route("https://opencsg.example/**",route => route.fulfill({contentType:"text/html",body:"Login"}));
    await ordinary.goto(base + "/access");
    await ordinary.locator("#sso-login-submit").click();
    await ordinary.waitForURL("https://opencsg.example/**");
    await page.locator("#sso-login-submit").click();
    await ordinary.close();
  } else {
    await page.locator("#token").fill(process.env.TEAMX_TEST_ACCOUNT);
    await page.locator("#login-submit").click();
  }
  const last = page.getByText(external ? "讨论记录 1" : "讨论记录 51",{exact:true});
  await last.waitFor();
  assert.ok(page.url() === link);
  assert.equal(await page.evaluate(() => Object.values(sessionStorage).some(v => v.includes(location.hash.slice(1)))),false);
  assert.equal(await page.locator("textarea,input,form").count(),0);
  if (!external) {
    await page.locator(".history-load").click();
    await page.getByText("讨论记录 1",{exact:true}).waitFor();
  }
  await page.goto(base + "/access?return_to=share");
  await page.getByText(/请重新打开原分享链接/).waitFor();
  await page.goto(link);
  await last.waitFor();
  await click("share-status");
  await click("share-replace");
  await owner.getByText(/原链接立即失效/).waitFor();
  await owner.locator("#share-preview .message").first().waitFor();
  // Lose just the receipt after the browser makes the real, authenticated
  // write. State reconciliation must not repeat the write or recover a secret.
  await owner.evaluate(() => {
    const json = Response.prototype.json;
    Response.prototype.json = async function() {
      if (!this.url.endsWith("/rooms/share/apply")) return json.call(this);
      Response.prototype.json = json;
      await this.body.cancel();
      throw new TypeError("receipt lost");
    };
  });
  const receipt = owner.waitForResponse(r => r.url().endsWith("/rooms/share/apply"));
  await click("share-apply");
  assert.equal((await receipt).status(),200);
  await owner.getByText(/未收到链接/).waitFor();
  assert.equal(await owner.locator("#share-link").inputValue(),"");
  if (external) await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  else await page.clock.fastForward(30000);
  await page.getByText(/此分享已不可用/).waitFor();
  assert.equal(await page.locator(".message").count(),0);
  await waiting.reload();
  await waiting.getByText(/此分享已不可用/).waitFor();
  assert.ok(waiting.url() === link);
  await waiting.close();
  await click("share-replace");
  await click("share-apply");
  await owner.locator("#share-copy").waitFor();
  const latest = await owner.locator("#share-link").inputValue();
  assert.ok(latest !== link);
  fragment = new URL(latest).hash.slice(1);
  await page.goto(latest);
  await last.waitFor();
  assert.deepEqual(unexpected,[]);
  reading = false;
  assert.deepEqual(await page.evaluate(() => fetch("/v1/spaces").then(r => r.json()).then(d => d.spaces)),[]);
  await page.getByRole("button",{name:"进入我的空间"}).click();
  await page.locator(external ? '#room-list [data-default-assistant="true"]' : "#api-key").waitFor();
  await click("share-stop");
  await click("confirmation-accept");
  await owner.getByText("已停止分享。").waitFor();
  await page.goto(latest);
  await page.getByText(/此分享已不可用/).waitFor();
  assert.deepEqual(writes.map(w => w.action),["create","replace","replace","stop"]);
  assert.equal(writes.at(-1).boundary,undefined);
  await owner.locator("#share-header button").click();
  if (external) await click("mobile-back-to-rooms");
  await owner.locator(".room-choice").filter({hasText:"项目进展"}).click();
  await owner.locator("#room-name").filter({hasText:"项目进展"}).waitFor();
  await click("room-menu-label");
  await click("conversation-open-share");
  await owner.locator("#share-preview .message").first().waitFor();
  const mode = owner.locator("#share-mode");
  assert.equal(await mode.inputValue(),"snapshot");
  await mode.selectOption("live");
  await owner.getByText(/之后你和成员发送的消息也会分享/).waitFor();
  await owner.locator("#share-days").selectOption("30");
  await click("share-apply");
  await owner.locator("#share-copy").waitFor();
  const live = await owner.locator("#share-link").inputValue();
  fragment = new URL(live).hash.slice(1);
  await owner.locator("#share-header button").click();
  await owner.locator("#share-status").filter({hasText:"正在持续分享"}).waitFor();
  reading = true;
  const requests = [];
  page.on("request", r => {
    const u = new URL(r.url());
    if (u.pathname.startsWith("/v1/share/")) requests.push(u.pathname.split("/").pop()+u.search);
  });
  await page.goto(live);
  const row = number => page.locator('[data-number="' + number + '"]');
  await row(24).waitFor();
  await page.getByText(/持续更新 · 共 24 条消息/).waitFor();
  const timeline = page.locator(".timeline");
  const bottom = () => timeline.evaluate(el => Math.abs(el.scrollHeight-el.clientHeight-el.scrollTop) < 2);
  const send = async text => {
    await owner.locator("#message-input").fill(text);
    const result = owner.waitForResponse(r => r.url().endsWith("/v1/send"));
    await click("send");
    assert.equal((await result).status(),200);
  };
  await send("新增进展");
  const started = Date.now();
  if (!external) await page.clock.fastForward(10000);
  await row(25).waitFor({timeout:15000});
  if (external) console.log("Foreground delivery after send response (ms)", Date.now()-started);
  assert.match(await row(25).innerText(), /新增进展/);
  assert.ok(await bottom());
  assert.deepEqual(requests.slice(0,3), ["messages","check?through=24","messages?after=24&through=25"]);
  if (!external) {
    await timeline.evaluate(el => el.scrollTop = 0);
    const position = (await row(1).boundingBox()).y;
    const visibility = hidden => page.evaluate(hidden => {
      Object.defineProperty(document,"hidden",{value:hidden, configurable:true});
      document.dispatchEvent(new Event("visibilitychange"));
    },hidden);
    await visibility(true);
    await send("积压一");
    await send("积压二");
    await page.clock.fastForward(30000);
    assert.equal(await row(25).isVisible(),false);
    assert.equal(requests.length,3);
    // Force two HTTP pages with the same batch limit. Keep the old rows
    // masked while rechecking and simulate a transient second-page failure.
    await page.route("**/share/check?*", async route => {
      assert.equal(await row(25).isVisible(),false);
      await route.continue();
    },{times:1});
    await page.route("**/share/messages?*", route => route.continue({url:route.request().url()+"&limit=1"}),{times:1});
    await page.route("**/share/messages?after=26&*", route => route.fulfill({status:503}),{times:1});
    await visibility(false);
    await page.getByText(/正在重试/).waitFor();
    await page.clock.fastForward(2000);
    await row(27).waitFor();
    assert.ok(requests.includes("check?through=26"));
    assert.deepEqual(await page.locator("[data-number]").evaluateAll(rows => rows.map(row => +row.dataset.number)),Array.from({length:27},(_,i)=>i+1));
    assert.ok(Math.abs((await row(1).boundingBox()).y-position) <= 1);
    await page.getByRole("button",{name:"有新消息"}).click();
    assert.ok(await bottom());
    await visitor.setOffline(true);
    await page.getByText(/网络已断开/).waitFor();
    assert.equal(await row(27).isVisible(),false);
    const before = requests.length;
    await visitor.setOffline(false);
    await row(27).waitFor();
    assert.deepEqual(requests.slice(before),["check?through=27"]);
  }
  await click("share-status");
  await click("share-replace");
  await owner.locator("#share-preview .message").first().waitFor();
  assert.equal(await mode.inputValue(),"live");
  await mode.selectOption("snapshot");
  await click("share-apply");
  await owner.locator("#share-copy").waitFor();
  if (external) await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  else await page.clock.fastForward(10000);
  await page.getByText(/此分享已不可用/).waitFor();
  assert.equal(await page.locator(".message").count(),0);
  assert.deepEqual(writes.slice(-2).map(w=>w.mode),["live","snapshot"]);
  if (!external) {
    const stopped = requests.length;
    await page.clock.fastForward(30000);
    assert.equal(requests.length,stopped);
    const replacement = await owner.locator("#share-link").inputValue();
    fragment = new URL(replacement).hash.slice(1);
    await page.goto(replacement);
    await row(27).waitFor();
    // The browser must enforce the 30-day local deadline even offline.
    await visitor.setOffline(true);
    await page.getByText(/网络已断开/).waitFor();
    await page.clock.fastForward(24*86400000);
    assert.equal(await page.locator(".message").count(),27);
    await page.clock.fastForward(6*86400000);
    await page.getByText(/此分享已不可用/).waitFor();
    assert.equal(await page.locator(".message").count(),0);
  }
  assert.deepEqual(unexpected,[]);
  assert.deepEqual(errors,[]);
  await visitor.close();
  await owner.close();
}

(async () => {
  const browser = await chromium.launch();
  try {
    const sites = JSON.parse(process.env.TEAMX_TEST_SITES);
    await visit(browser,sites[0],false);
    await visit(browser,sites[1],true);
  } finally { await browser.close(); }
})().catch(e => {
  console.error(String(e.stack).replace(/v1\.[a-f0-9]{32}\.[A-Za-z0-9_-]+/g,"[share]"));
  process.exit(1);
});
