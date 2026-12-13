const {chromium} = require("../../../../packaging/verifier/node_modules/playwright");
const assert = require("node:assert/strict");
const {existsSync} = require("node:fs");
const [dir,origin] = process.argv.slice(2);
(async()=>{
 const ctx = await chromium.launchPersistentContext(dir+"/profile",{
  channel:"chrome",headless:true,ignoreDefaultArgs:["--disable-extensions"],args:["--enable-unsafe-extension-debugging"]
 });
 try {
  ctx.setDefaultTimeout(10000);
  const cdp=await ctx.browser().newBrowserCDPSession();
  const {id}=await cdp.send("Extensions.loadUnpacked",{path:dir+"/extension"});
  const control=ctx.pages()[0];
  await control.goto("chrome-extension://"+id+"/control.html");
  for(let i=0;i<100&&!existsSync(dir+"/service.sock");i++)await control.waitForTimeout(50);
  await control.locator("#connect").click();
  await control.locator("#site").waitFor();
  assert.equal(await control.locator("#site").inputValue(),origin);
  await control.getByRole("button",{name:"授权 30 分钟"}).click();
  await control.locator("#member").getByText(/回合 2/).waitFor();
  await control.locator("#status").getByText(/等待下回合/).waitFor();
  assert.deepEqual(ctx.pages().filter(p=>p.url().startsWith(origin)).map(p=>p.url()).sort(),[origin+"/1",origin+"/2"]);
  await control.locator("#stop").click();
 } finally {await ctx.close()}
})();
