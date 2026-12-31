// Real production DOM/CSS/module graph with bounded HTTP/SSE platform fixtures.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {fileURLToPath} from "node:url";
import {resolve,extname} from "node:path";
import {gitlabSettingsFixture} from "./gitlab_settings_fixture.mjs";
const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const assets=fileURLToPath(new URL("../assets/",import.meta.url));
const output=resolve(process.argv[2] || ".local/gitlab-settings-browser");
await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
const errors=[],reports=[];
let api, activePage;
const server=createServer(async(req,res)=>{
  try {
    const url=new URL(req.url,"http://fixture");
    if(url.pathname==="/v1/updates") {
      res.writeHead(200,{"Content-Type":"text/event-stream","Cache-Control":"no-store"});
      res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:"gitlab-settings",service_epoch:api.epoch,connection_id:"one",global_versions:{settings:"1",catalog:"1",platforms:"1"}})}\n\n`);return;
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
    for(const mode of ["default","gitlab","excluded"]) {
      api=gitlabSettingsFixture();const all=api.guidance;
      if(mode!=="default")api.guidance=all.filter(p=>mode==="gitlab" ? p.provider==="gitlab" : p.provider!=="gitlab");
      const selected=mode!=="excluded";
      const context=await browser.newContext({viewport:{width,height}}),page=await context.newPage();
      activePage=page;page.setDefaultTimeout(10000);page.on("pageerror",error=>errors.push(error.message));
      await page.goto(`http://127.0.0.1:${server.address().port}/`);
      await page.evaluate(async()=>{const {createApp}=await import("/ui/application.mjs");window.gitlabApp=await createApp();});
      await page.waitForFunction(()=>document.getElementById("connection").textContent==="服务已连接");
      if(!await page.locator(".member-summary").count())await page.locator(".room-choice").first().click();
      assert.equal(await page.locator("#gitlab-account-row").count(),Number(selected));
      assert.equal(await page.locator("#notification-panel-gitlab").count(),Number(selected));
      await page.evaluate(()=>document.getElementById(innerWidth<=640 ? "profile-platforms" : "open-settings").click());
      if(width>640)await page.locator("#settings-tab-platforms").click();
      if(selected) {
        await page.locator('#platforms-list [data-platform-id="gl"]').click();
        assert.equal(await page.locator("#gitlab-account").textContent(),"已连接 · @alice");
        await page.locator("#gitlab-account-manage > summary").click();
        await page.locator("#gitlab-edit-application").click();
        await page.locator("#connection-auth-confirm").click();
        await page.locator("#gitlab-client-secret").fill("unsubmitted-secret");
        assert.equal(await page.locator("#gitlab-scope-api").isChecked(),true);
        const style=await page.locator("#gitlab-setup").evaluate(node=>({margin:getComputedStyle(node).marginTop,overflow:node.getBoundingClientRect().right>innerWidth}));
        assert.equal(style.margin,"12px");assert.equal(style.overflow,false);
        await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}-${mode}-connection.png`)});
        await page.locator(width<=640 ? "#close-settings" : "#connection-back").click();
      } else {
        await page.locator("#connection-new").click();
        assert.equal(await page.locator('#connection-provider option[value="gitlab"]').count(),0);
        await page.locator(width<=640 ? "#close-settings" : "#connection-back").click();
      }
      await page.locator("#close-settings").click();
      if(selected) {
        await page.waitForFunction(()=>!document.querySelector('.member-summary[data-activity-member="member-a"]').disabled);
        await page.evaluate(()=>document.querySelector('.member-summary[data-activity-member="member-a"]').click());
        await page.locator("#agent-tab-platforms").click();
        await page.locator('#member-notification-platforms [data-platform-id="gl"] > button').click();
        await page.waitForSelector("#notification-panel-gitlab",{state:"visible"});
        assert.equal(await page.locator("#gitlab-todos-enabled").isChecked(),true);
        assert.equal(await page.locator("#gitlab-events-enabled").isChecked(),false);
        await page.locator("#gitlab-events-summary").click();
        await page.locator("#gitlab-events-enabled").check();
        await page.locator("#gitlab-project-summary").click();
        await page.locator("#gitlab-project-options input").check();
        assert.equal(await page.locator("#gitlab-project-summary").textContent(),"Owner/project");
        assert.equal(await page.locator("#gitlab-todos-enabled").isChecked(),true);
        assert.equal(await page.locator("#notification-attention").evaluate(node=>node.parentElement.id),"gitlab-attention-slot");
        await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}-${mode}-notification.png`)});
        // Switch to another member and return: the original draft and filter remain.
        await page.locator("#close-notification").click();await page.locator("#close-activity").click();
        await page.evaluate(()=>document.querySelectorAll(".member-summary")[1].click());
        await page.locator("#agent-tab-platforms").click();
        await page.locator('#member-notification-platforms [data-platform-id="gl"] > button').click();
        await page.waitForSelector("#notification-panel-gitlab",{state:"visible"});
        assert.equal(await page.locator("#gitlab-interval").inputValue(),"45");
        await page.locator("#close-notification").click();await page.locator("#close-activity").click();
        await page.evaluate(()=>document.querySelector(".member-summary").click());await page.locator("#agent-tab-platforms").click();
        await page.locator('#member-notification-platforms [data-platform-id="gl"] > button').click();
        await page.waitForSelector("#notification-panel-gitlab",{state:"visible"});
        assert.equal(await page.locator("#gitlab-project-summary").textContent(),"Owner/project");
        // Remove and re-add the contribution while its notification form is open.
        api.guidance=all.filter(p=>p.provider!=="gitlab");
        await page.evaluate(()=>window.gitlabApp.reads.settings());
        assert.equal(await page.locator("#notification-panel-gitlab").count(),0);
        assert.equal(await page.locator("#gitlab-client-secret").count(),0);
        api.guidance=mode==="gitlab" ? all.filter(p=>p.provider==="gitlab") : all;
        await page.evaluate(()=>window.gitlabApp.reads.settings());
        assert.equal(await page.locator("#gitlab-client-secret").inputValue(),"");
      } else {
        assert.equal(api.calls.some(c=>/\/gitlab\//.test(c.path)),false);
        await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}-${mode}.png`)});
      }
      assert.equal(api.calls.some(c=>/\/(login|logout|cancel|configure|initialize)$/.test(c.path)),false);
      reports.push({viewport,mode,passed:true,requests:api.calls.length});await context.close();
    }
  }
  assert.deepEqual(errors,[]);
  await writeFile(resolve(output,"report.json"),JSON.stringify({passed:true,backend:"controlled HTTP/SSE",reports},null,2)+"\n");
  console.log(JSON.stringify({passed:true,reports}));
} catch(error) {
  console.error(JSON.stringify({errors,requests:api.calls.slice(-25),nodes:await activePage.evaluate(()=>["settings-dialog","connection-form","gitlab-account-row","gitlab-app-config-row","gitlab-advanced","gitlab-setup","gitlab-client-fields","connection-auth-confirmation"].map(id=>{const n=document.getElementById(id);return {id,hidden:n?.hidden,open:n?.open,display:n && getComputedStyle(n).display};}))}));
  await activePage.screenshot({path:resolve(output,"failure.png")});throw error;
} finally {await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
