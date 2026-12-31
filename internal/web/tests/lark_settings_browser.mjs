// Real production DOM/CSS/module graph with bounded HTTP/SSE Lark fixtures.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {fileURLToPath} from "node:url";
import {resolve,extname} from "node:path";
import {larkSettingsFixture} from "./lark_settings_fixture.mjs";
const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const assets=fileURLToPath(new URL("../assets/",import.meta.url)),output=resolve(process.argv[2] || ".local/lark-settings-browser");
await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
const errors=[],reports=[];let api,activePage;
const server=createServer(async(req,res)=>{
  try{
    const url=new URL(req.url,"http://fixture");
    if(url.pathname==="/v1/updates"){
      res.writeHead(200,{"Content-Type":"text/event-stream","Cache-Control":"no-store"});
      res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:"lark-settings",service_epoch:api.epoch,connection_id:"one",global_versions:{settings:"1",catalog:"1",platforms:"1"}})}\n\n`);return;
    }
    if(url.pathname.startsWith("/v1/")){
      let raw="";for await(const chunk of req)raw+=chunk;
      let data;
      if(url.pathname==="/v1/access/session")data={login_enabled:false};
      else try{data=await api.request(url.pathname+url.search,raw ? JSON.parse(raw) : undefined);}
      catch(error){if(!error.message.startsWith("Unexpected "))throw error;res.writeHead(404);res.end("{}");return;}
      if(url.pathname==="/v1/ui" || url.pathname==="/v1/rooms")data={...data,time_zone:"Asia/Shanghai",settings_version:1};
      res.writeHead(200,{"Content-Type":"application/json"});res.end(JSON.stringify(data));return;
    }
    if(url.pathname==="/"){res.writeHead(200,{"Content-Type":"text/html; charset=utf-8"});res.end(html);return;}
    const path=resolve(assets,url.pathname.replace(/^\/ui\//,""));assert.ok(path.startsWith(assets));
    res.writeHead(200,{"Content-Type":extname(path)===".css" ? "text/css" : extname(path)===".svg" ? "image/svg+xml" : "text/javascript"});res.end(await readFile(path));
  }catch(error){errors.push(error.message);res.writeHead(500);res.end("{}");}
});
await new Promise(done=>server.listen(0,"127.0.0.1",done));const browser=await chromium.launch({headless:true});
try{
  for(const [viewport,width,height] of [["desktop",1440,900],["phone",390,844]])for(const mode of ["default","lark","excluded"]){
    api=larkSettingsFixture();api.installationID="lark-settings";const all=api.guidance;
    if(mode!=="default")api.guidance=all.filter(p=>mode==="lark" ? p.provider==="lark" : p.provider!=="lark");
    api.data.subscription_id="saved-subscription";api.data.subscription_version=1;api.data.config.enabled=true;api.data.status="running";
    api.platforms[0].cli_profile={version:1,brand:"feishu",profile:"explicit",executable:"/fixture/lark-cli",cli_version:"1.0.99"};
    api.data.config.groups={enabled:true,scope:"specified",chat_ids:["oc_fixture"],message_mode:"mentions",at_me:true,at_all:false};
    const selected=mode!=="excluded",context=await browser.newContext({viewport:{width,height}}),page=await context.newPage();activePage=page;
    page.setDefaultTimeout(10000);page.on("pageerror",error=>errors.push(error.message));
    await page.goto(`http://127.0.0.1:${server.address().port}/`);
    await page.evaluate(async()=>{const {createApp}=await import("/ui/application.mjs");window.larkApp=await createApp();});
    await page.waitForFunction(()=>document.getElementById("connection").textContent==="服务已连接");
    if(!await page.locator(".member-summary").count())await page.locator(".room-choice").first().click();
    assert.equal(await page.locator("#connection-profile-row").count(),Number(selected));assert.equal(await page.locator("#notification-panel-messages").count(),Number(selected));
    await page.evaluate(()=>document.getElementById(innerWidth<=640 ? "profile-platforms" : "open-settings").click());
    if(width>640)await page.locator("#settings-tab-platforms").click();
    if(selected){
      await page.locator('#platforms-list [data-platform-id="lark-connection"]').click();
      await page.waitForFunction(()=>document.getElementById("connection-account").textContent==="测试用户");
      await page.locator("#connection-application-change").click();assert.equal(await page.locator("#connection-application-picker").isVisible(),true);
      await page.locator("#connection-application-dismiss").click();
      const style=await page.locator("#connection-application").evaluate(node=>({display:getComputedStyle(node).display,overflow:node.getBoundingClientRect().right>innerWidth}));
      assert.equal(style.display,"flex");assert.equal(style.overflow,false);
      await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}-${mode}-connection.png`)});await page.locator(width<=640 ? "#close-settings" : "#connection-back").click();
    }else{
      await page.locator("#connection-new").click();assert.equal(await page.locator('#connection-provider option[value="feishu"]').count(),0);await page.locator(width<=640 ? "#close-settings" : "#connection-back").click();
    }
    await page.locator("#close-settings").click();
    if(selected){
      await page.waitForFunction(()=>!document.querySelector('.member-summary[data-activity-member="member-a"]').disabled);
      await page.evaluate(()=>document.querySelector('.member-summary[data-activity-member="member-a"]').click());await page.locator("#agent-tab-platforms").click();
      await page.locator('#member-notification-platforms [data-platform-id="lark-connection"] > button').click();
      await page.waitForSelector("#notification-panel-messages",{state:"visible"});
      await page.locator("#lark-groups-settings").evaluate(node=>{node.open=true;});
      await page.locator("#lark-groups-chat-picker-summary").click();
      await page.waitForSelector('#lark-groups-chat-options input[value="oc_fixture"]');
      assert.equal(await page.locator('#lark-groups-chat-options input[value="oc_fixture"]').isChecked(),true);
      assert.equal(await page.locator("#lark-groups-chat-selected").textContent(),"产品讨论群 ×");
      await page.locator("#lark-groups-chat-search").fill("不存在");
      await page.waitForFunction(()=>document.getElementById("lark-groups-chat-picker-status").textContent.includes("无匹配"));
      assert.equal(await page.locator("#lark-groups-chat-selected").textContent(),"产品讨论群 ×");
      await page.locator("#lark-groups-chat-search").fill("");
      await page.waitForSelector('#lark-groups-chat-options input[value="oc_fixture"]');
      await page.locator("#lark-all").check();
      assert.equal(await page.locator("#notification-attention").evaluate(node=>node.parentElement.id),"lark-attention-slot");
      const overflow=await page.locator("#lark-fields").evaluate(node=>node.getBoundingClientRect().right>innerWidth);assert.equal(overflow,false);
      await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}-${mode}-notification.png`)});
      await page.locator("#close-notification").click();
      await page.locator('#member-notification-platforms [data-platform-id="lark-connection"] > button').click();await page.waitForSelector("#notification-panel-messages",{state:"visible"});
      assert.equal(await page.locator("#lark-all").isChecked(),true);
      api.guidance=all.filter(p=>p.provider!=="lark");await page.evaluate(()=>window.larkApp.refresh());
      assert.equal(await page.locator("#lark-fields").count(),0);assert.equal(await page.locator("#notification-detail").evaluate(node=>node.open),false);
      assert.equal(await page.locator("#notification-attention").count(),1);
      api.guidance=mode==="lark" ? all.filter(p=>p.provider==="lark") : all;await page.evaluate(()=>window.larkApp.refresh());
      assert.equal(await page.locator("#lark-fields").count(),1);
    }else assert.equal(api.calls.some(c=>/\/lark\//.test(c.path)),false);
    assert.equal(api.calls.filter(c=>/\/(login|logout|setup|cancel|configure|initialize)$/.test(c.path)).length,0);
    reports.push({viewport,mode,selected,calls:api.calls.length,errors:[...errors]});await context.close();
  }
  assert.deepEqual(errors,[]);await writeFile(resolve(output,"report.json"),JSON.stringify(reports,null,2));console.log(JSON.stringify({cases:reports.length,errors},null,2));
}catch(error){if(activePage && !activePage.isClosed())await activePage.screenshot({path:resolve(output,"failure.png"),fullPage:true}).catch(()=>{});console.error(errors);throw error;}
finally{await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
