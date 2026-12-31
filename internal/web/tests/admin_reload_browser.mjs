// Explicit browser check: node internal/web/tests/admin_reload_browser.mjs
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
const { chromium } = createRequire(new URL("../../../packaging/verifier/package.json", import.meta.url))("playwright");
const browser = await chromium.launch();
const directory = {json:{users:[{id:"owner_test", name:"alex", status:"active", auth_version:1}]}};

async function check(width) {
  const page = await browser.newPage({viewport:{width, height:800}, isMobile:width < 640});
  page.setDefaultTimeout(4000);
  let response = directory, session, setup;
  await page.route("https://admin.test/**", async route => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/admin/users") return route.fulfill(await response);
    if (path === "/v1/access/session") return route.fulfill(await session);
    if (path === "/v1/access/method") return route.fulfill({json:{provider:"local"}});
    if (path === "/v1/spaces") return route.fulfill({json:{spaces:[]}});
    if (path === "/v1/setup") return route.fulfill(await setup);
    const asset = path === "/admin" || path === "/access" ? path.slice(1) + ".html" : path.slice("/ui/".length);
    return route.fulfill({path:fileURLToPath(new URL("../assets/" + asset, import.meta.url))});
  });
  const header = () => Promise.all([".brand", "#title"].map(selector => page.locator(selector).boundingBox()));
  const user = page.getByText("alex", {exact:true});
  await page.goto("https://admin.test/admin");
  await user.waitFor();
  const ready = await header();

  // Hold the session check across a real document reload.
  let release;
  response = new Promise(resolve => { release = resolve; });
  await page.reload();
  await page.locator("#loading").waitFor();
  assert.deepEqual(await header(), ready);
  assert.equal(await page.locator("main :is(button,form,li):visible").count(), 0);
  release(directory);
  await user.waitFor();
  assert.deepEqual(await header(), ready);
  assert.ok(await page.getByRole("button", {name:"刷新用户列表"}).isVisible());
  assert.ok(await page.locator("#loading").isHidden());

  response = {status:401, json:{}};
  await page.reload();
  await page.locator("#login-form").waitFor();
  assert.equal(await page.locator("#title:visible, #loading:visible, #refresh:visible, #users li").count(), 0);
  const login = await header();
  response = new Promise(resolve => { release = resolve; });
  await page.reload();
  assert.deepEqual(await header(), login);
  assert.equal(await page.locator("main :is(button,form,li):visible").count(), 0);
  release({status:401, json:{}});
  await page.locator("#login-form").waitFor();
  assert.deepEqual(await header(), login);
  const configuration = {json:{writable:true, setup_required:true, version:1}};
  for (const selector of ["#login-form", "#personal-space", "#model"]) {
    session = selector === "#login-form" ? {status:401,json:{}} :
      {json:{deployment_managed:selector === "#personal-space", operator:"test", login_enabled:true}};
    setup = configuration;
    await page.goto("https://admin.test/access");
    await page.locator(selector).waitFor();
    const brand = page.locator(".brand"), position = await brand.boundingBox();
    const checked = session;
    session = new Promise(resolve => { release = resolve; });
    await page.reload();
    await page.locator("#access-loading").waitFor();
    assert.deepEqual(await brand.boundingBox(), position);
    assert.equal(await page.locator("main :is(button,form):visible").count(), 0);
    if (selector === "#model") {
      let finish;
      setup = new Promise(resolve => { finish = resolve; });
      release(checked);
      await page.locator("#logout").waitFor();
      assert.deepEqual(await brand.boundingBox(), position);
      finish(configuration);
    } else release(checked);
    await page.locator(selector).waitFor();
    assert.deepEqual(await brand.boundingBox(), position);
    assert.ok(await page.locator("#access-loading").isHidden());
  }
  await page.close();
  console.log(`${width} admin and access reload passed`);
}

try {
  await check(1440);
  await check(390);
} finally {
  await browser.close();
}
