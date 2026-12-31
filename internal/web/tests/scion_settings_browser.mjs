// Real production DOM/CSS/module graph with bounded HTTP/SSE platform fixtures.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {fileURLToPath} from "node:url";
import {resolve,extname} from "node:path";
import {scionSettingsFixture} from "./scion_settings_fixture.mjs";
const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const assets=fileURLToPath(new URL("../assets/",import.meta.url));
const output=resolve(process.argv[2] || ".local/scion-settings-browser");
await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
const errors=[],reports=[];
let api;
const server=createServer(async(req,res)=>{
  try {
    const url=new URL(req.url,"http://fixture");
    if(url.pathname==="/v1/updates") {
      res.writeHead(200,{"Content-Type":"text/event-stream","Cache-Control":"no-store"});
      res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:"scion-settings",service_epoch:api.epoch,connection_id:"one",global_versions:{settings:"1",catalog:"1",platforms:"1"}})}\n\n`);return;
    }
    if(url.pathname.startsWith("/v1/")) {
      let raw="";for await(const chunk of req)raw+=chunk;
      let data;
      if(url.pathname==="/v1/access/session")data={login_enabled:false};
      else try {data=await api.request(url.pathname+url.search,raw ? JSON.parse(raw) : undefined);}
      catch(error){if(!error.message.startsWith("Unexpected "))throw error;res.writeHead(404);res.end("{}");return;}
      if(url.pathname==="/v1/rooms")data={...data,time_zone:"Asia/Shanghai",settings_version:1};
      res.writeHead(200,{"Content-Type":"application/json"});res.end(JSON.stringify(data));return;
    }
    if(url.pathname==="/"){res.writeHead(200,{"Content-Type":"text/html; charset=utf-8"});res.end(html);return;}
    const path=resolve(assets,url.pathname.replace(/^\/ui\//,""));assert.ok(path.startsWith(assets));
    res.writeHead(200,{"Content-Type":extname(path)===".css" ? "text/css" : extname(path)===".svg" ? "image/svg+xml" : "text/javascript"});res.end(await readFile(path));
  } catch(error){errors.push(error.message);res.writeHead(500);res.end("{}");}
});
await new Promise(done=>server.listen(0,"127.0.0.1",done));
const browser=await chromium.launch({headless:true});
try {
  for(const [viewport,width,height] of [["desktop",1440,900],["phone",390,844]]) {
    for(const mode of ["default","scion","excluded"]) {
      api=scionSettingsFixture();const all=api.guidance;
      if(mode!=="default")api.guidance=all.filter(p=>mode==="scion" ? p.provider==="scion" : p.provider!=="scion");
      const selected=mode!=="excluded";
      const context=await browser.newContext({viewport:{width,height}}),page=await context.newPage();
      page.setDefaultTimeout(10000);page.on("pageerror",error=>errors.push(error.message));
      await page.goto(`http://127.0.0.1:${server.address().port}/`);
      await page.evaluate(async()=>{const {createApp}=await import("/ui/application.mjs");window.scionApp=await createApp();});
      await page.waitForFunction(()=>document.getElementById("connection").textContent==="服务已连接");
      if(!await page.locator(".member-summary").count())await page.locator(".room-choice").first().click();
      assert.equal(await page.locator("#connection-scion-row").count(),Number(selected));
      assert.equal(await page.locator("#notification-panel-workitems").count(),Number(selected));
      // Open navigation through production events, including the small viewport menu.
      await page.evaluate(()=>document.getElementById(innerWidth<=640 ? "profile-platforms" : "open-settings").click());
      if(width>640)await page.locator("#settings-tab-platforms").click();
      await page.locator("#connection-new").click();
      const options=await page.locator("#connection-provider option").evaluateAll(nodes=>nodes.map(n=>n.value));
      assert.equal(options.includes("scion"),selected);
      if(selected) {
        await page.locator("#connection-provider").selectOption("scion");
        await page.waitForFunction(()=>document.getElementById("connection-scion-account").textContent.includes("alice"));
        await page.locator("#connection-scion-manage > summary").click();
        await page.locator("#connection-scion-login-open").click();
        await page.locator("#connection-scion-pat").fill("unsubmitted-draft");
        const style=await page.locator("#connection-scion-login-panel").evaluate(node=>({margin:getComputedStyle(node).marginTop,overflow:node.getBoundingClientRect().right>innerWidth}));
        assert.equal(style.margin,"14px");assert.equal(style.overflow,false);
        await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}-${mode}-connection.png`)});
        await page.locator("#connection-scion-login-dismiss").click();
      }
      await page.locator(width<=640 ? "#close-settings" : "#connection-back").click();await page.locator("#close-settings").click();
      if(selected) {
        await page.evaluate(()=>document.querySelector(".member-summary").click());
        await page.locator("#agent-tab-platforms").click();
        await page.locator('#member-notification-platforms [data-platform-id="scion"] > button').click();
        await page.waitForSelector("#notification-panel-workitems",{state:"visible"});
        await page.locator("#scion-repository-summary").click();
        await page.waitForSelector("#scion-repository-options input");
        await page.locator("#scion-repository-options input").check();
        assert.equal(await page.locator("#scion-repository-summary").textContent(),"Owner/repo");
        await page.locator("#scion-advanced-settings > summary").click();
        await page.locator("#scion-backfill").selectOption("custom");
        await page.locator("#scion-backfill-start-toggle").click();
        assert.equal(await page.locator("#date-time-picker").isVisible(),true);
        await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}-${mode}-notification.png`)});
        // Remove selected capability while its shared date picker is open.
        api.guidance=all.filter(p=>p.provider!=="scion");
        await page.evaluate(()=>window.scionApp.reads.settings());
        assert.equal(await page.locator("#notification-panel-workitems").count(),0);
        assert.equal(await page.locator("#connection-scion-origins").count(),0);
        assert.equal(await page.locator("#date-time-picker").isVisible(),false);
        api.guidance=mode==="scion" ? all.filter(p=>p.provider==="scion") : all;
        await page.evaluate(()=>window.scionApp.reads.settings());
        assert.equal(await page.locator("#connection-scion-row").count(),1);
        assert.equal(await page.locator("#connection-scion-pat").inputValue(),"");
      } else {
        assert.equal(api.calls.some(c=>/\/scion\//.test(c.path)),false);
        await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}-${mode}.png`)});
      }
      assert.equal(api.calls.some(c=>/\/(login|logout|cancel|configure)$/.test(c.path)),false);
      reports.push({viewport,mode,passed:true,requests:api.calls.length});await context.close();
    }
  }
  assert.deepEqual(errors,[]);
  await writeFile(resolve(output,"report.json"),JSON.stringify({passed:true,backend:"controlled HTTP/SSE",reports},null,2)+"\n");
  console.log(JSON.stringify({passed:true,reports}));
} finally {await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
