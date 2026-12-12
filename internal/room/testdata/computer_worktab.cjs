// Simulate explicit read-only approval in a disposable Chrome profile.
// Never approve a URL supplied by a model outside the fixture origin.
const {chromium} = require("../../../packaging/verifier/node_modules/playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const [dir, origin, marker, mode] = process.argv.slice(2);
(async () => {
  const ctx = await chromium.launchPersistentContext(path.join(dir, "profile"), {
    channel:"chrome", headless:!["lock","mixed"].includes(mode), ignoreDefaultArgs:["--disable-extensions"],
    args:["--enable-unsafe-extension-debugging"],
  });
  ctx.setDefaultTimeout(90000);
  try {
    const cdp = await ctx.browser().newBrowserCDPSession();
    const {id} = await cdp.send("Extensions.loadUnpacked", {path:path.join(dir,"extension")});
    const page = ctx.pages()[0];
 page.on("pageerror", error=>console.error("extension page error:",error.message));
    await page.goto("chrome-extension://"+id+"/control.html");
    await page.bringToFront();
    for(let i=0; !fs.existsSync(path.join(dir,"service.sock")); i++){
      if(i>1200) throw Error("no request");
      await new Promise(resolve=>setTimeout(resolve,100));
    }
    await page.bringToFront();
 await page.locator("#connect").click();
    await page.locator("#site").waitFor();
    assert.equal(await page.locator("#site").inputValue(),origin);
    assert.match(await page.locator("#member").innerText(),/成员 "A"/);
    if(mode === "lock") await page.locator("#write").setChecked(true);
 if(mode === "mixed") await page.locator("#download").setChecked(true);
    if(mode === "deny") {
      await page.locator("#deny").click();
      await page.locator("#connect").waitFor();
      assert.equal(ctx.pages().length,1);
      return;
    }
    let lost;
    if(mode === "unknown") {
      const worker=ctx.serviceWorkers().find(worker=>worker.url().endsWith("/worker.mjs"));
      assert.ok(worker);
      lost=new Promise(resolve=>worker.once("close",resolve));
      await worker.evaluate(()=>{
        const original=chrome.scripting.executeScript;
        chrome.scripting.executeScript=async options=>{
          const result=await original(options);
          if(options.args?.[1]==="read") {
            chrome.runtime.reload();
            return new Promise(()=>{});
          }
          return result;
        };
      });
    }
    const tab = ctx.waitForEvent("page",{timeout:120000});
 await page.bringToFront();
 console.error("Chrome fixture awaiting turn approval",mode);
    await page.locator("#grant button").first().click();
    const work = await tab;
 console.error("Chrome fixture work tab opened");
    if(mode === "mixed") await work.getByText("Download fixture",{exact:true}).waitFor();
 else await work.getByText("TeamX search result "+marker,{exact:true}).waitFor();
    if(mode === "unknown") {await lost;assert.equal(work.isClosed(),false);return;}
    await page.locator("#connect").waitFor({timeout:180000});
    if(mode === "lock") {
      for(let i=0; !fs.existsSync(path.join(dir,"unlocked")); i++) {
        if(i>1800) throw Error("unlock timeout");
        await new Promise(resolve=>setTimeout(resolve,100));
      }
      assert.equal(await work.locator("input").inputValue(),"unchanged");
    }
    assert.equal(work.isClosed(),false);
    assert.equal(await work.locator("p").first().innerText(),mode === "mixed" ? "Download report.txt and open it in the test application." : "TeamX search result "+marker);
  } finally {await ctx.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
