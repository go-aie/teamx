// Exercise the bytes fetched from the actual candidate's embed HTTP routes.
// Backend fixtures remain bounded; no provider or model is contacted.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve,extname,sep} from "node:path";
import {fixture} from "./web_member_platform_fixture.mjs";
import {platformGuidance} from "./platform_guidance_fixture.mjs";

const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const assets=resolve(process.argv[2]),selected=JSON.parse(process.argv[3]),output=resolve(process.argv[4]);
await mkdir(output,{recursive:true});
const extra=JSON.parse(process.argv[5] || "[]");
const api=fixture(),errors=[],requests=[];
api.platformGuidance=[...platformGuidance,{provider:"gmail",label:"Gmail",summary:"个人只读邮件",allowed:true,authorization:true,onboarding:{label:"接入 Gmail",request:"帮我接入Gmail"}},...extra].filter(p=>selected.includes(p.provider));
api.platforms=api.platforms.filter(p=>selected.includes(p.provider));
api.tools.catalog=api.tools.catalog.filter(p=>!p.provider || selected.includes(p.provider));
api.records.clear();
const repositoryExtra=extra.find(p=>p.repository_settings);
if(repositoryExtra){
 const rows=[];
 for(const [provider,id,channel] of [["scion","scion-account","workitems"],[repositoryExtra.provider,"controlled-repo-account","updates"]]){
  if(!selected.includes(provider))continue;
  api.platforms.push({id,name:provider,provider,supports_notifications:true,url:"https://accounts.invalid",version:1,validation:{status:"valid",username:"alice"},cli_profile:{version:1,brand:provider,profile:"alice",executable:"/controlled/fixture",cli_version:"1"}});
  api.tools.bindings.push({agent_id:"a",membership_id:"member-a",tool:provider,platform_id:id});
  rows.push({provider,channel,platform_id:id,subscription_id:`subscription-${provider}`,subscription_version:1,status:"running",config:{platform_id:id,enabled:true,target:{mode:"inbox",agent_id:"a",membership_id:"member-a"},repository:"alice/repo",object_types:["issue"],interval_seconds:3,backfill_seconds:0}});
 }
 api.hook=(path,body)=>{
  if(path.startsWith("/v1/platform/notifications?"))return {subscriptions:rows};
  if(path==="/v1/platform/notifications/configure" && body.provider===repositoryExtra.provider){
   const row=rows.find(row=>row.provider===body.provider);row.config=structuredClone(body.config);row.subscription_version++;return structuredClone(row);
  }
 };
}
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
const server=createServer(async(req,res)=>{
  try{
    const url=new URL(req.url,"http://fixture");requests.push(url.pathname);
    if(url.pathname==="/v1/updates"){
      res.writeHead(200,{"Content-Type":"text/event-stream","Cache-Control":"no-store"});
      res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:"selected-resources",service_epoch:api.epoch,connection_id:"one",global_versions:{settings:"1",catalog:"1",platforms:"1"}})}\n\n`);return;
    }
    if(url.pathname.startsWith("/v1/")){
      let raw="";for await(const chunk of req)raw+=chunk;
      let data;
      if(url.pathname==="/v1/access/session")data={login_enabled:false};
      else try{data=await api.request(url.pathname+url.search,raw?JSON.parse(raw):undefined);}
      catch(error){if(!error.message.startsWith("Unexpected "))throw error;res.writeHead(404);res.end("{}");return;}
      if(url.pathname==="/v1/ui" || url.pathname==="/v1/rooms")data={...data,time_zone:"Asia/Shanghai",settings_version:1};
      res.writeHead(200,{"Content-Type":"application/json"});res.end(JSON.stringify(data));return;
    }
    if(url.pathname==="/"){res.writeHead(200,{"Content-Type":"text/html; charset=utf-8"});res.end(html);return;}
    if(url.pathname==="/favicon.ico"){res.writeHead(204);res.end();return;}
    const path=resolve(assets,url.pathname.replace(/^\/ui\//,""));assert.ok(path.startsWith(assets+sep));
    const content=await readFile(path);
    res.writeHead(200,{"Content-Type":extname(path)===".css"?"text/css":extname(path)===".svg"?"image/svg+xml":"text/javascript"});res.end(content);
  }catch(error){errors.push(error.message);res.writeHead(500);res.end("{}");}
});
await new Promise(done=>server.listen(0,"127.0.0.1",done));
const browser=await chromium.launch({headless:true});
const reports=[];
try{
  for(const [viewport,width,height] of [["desktop",1440,900],["phone",390,844]]){
    const context=await browser.newContext({viewport:{width,height}}),page=await context.newPage();
    page.on("pageerror",error=>errors.push(error.message));page.setDefaultTimeout(10000);
    await page.goto(`http://127.0.0.1:${server.address().port}/`);
    await page.evaluate(async()=>{const {createApp}=await import("/ui/application.mjs");window.resourceApp=await createApp();});
    await page.waitForFunction(()=>document.getElementById("connection").textContent==="服务已连接");
    for(const [provider,node] of [["lark","connection-profile-row"],["gitlab","connection-app-config-row"],["scion","connection-scion-row"]]){
      // Platform DOM is not created at all when its module is absent.
      if(!selected.includes(provider))assert.equal(await page.locator(`#${node}`).count(),0);
    }
    await page.evaluate(()=>document.getElementById(innerWidth<=640 ? "profile-platforms" : "open-settings").click());
    if(width>640)await page.locator("#settings-tab-platforms").click();
    assert.equal(await page.locator(".gmail-settings").count(),Number(selected.includes("gmail")));
    // Use the same declared metadata as the real startup snapshot; the message
    // contribution must still be absent when the Gmail module is excluded.
    const gmailPresentation=await page.evaluate(async providers=>{
      const {createSelectedPlatformMessages}=await import("/ui/platform-contributions.mjs");
      return createSelectedPlatformMessages(()=>providers.map(provider=>({provider,allowed:true,label:provider==="gmail"?"Gmail":provider}))).present({provider:"gmail",channel:"messages"});
    },selected);
    assert.equal(gmailPresentation.unavailable,!selected.includes("gmail"));
    if(selected.includes("gmail"))assert.equal(gmailPresentation.title,"Gmail · 新邮件");
    await page.locator("#connection-new").click();
    for(const provider of ["gitlab","lark","scion",...extra.map(p=>p.provider)]){
      const available=await page.locator(`#connection-provider option[value="${provider}"]`).count();
      assert.equal(available,Number(selected.includes(provider)));
    }
    for(const contribution of extra){
      if(!selected.includes(contribution.provider)){
        const historical=await page.evaluate(async provider=>{
          const {createSelectedPlatformMessages}=await import("/ui/platform-contributions.mjs");
          return createSelectedPlatformMessages(()=>[]).present({provider,channel:"updates"});
        },contribution.provider);
        assert.equal(historical.unavailable,true);assert.equal(historical.title,`${contribution.provider} / updates`);
        if(contribution.repository_settings)assert.equal(await page.locator("#controlled-repo-connection").count(),0);
        continue;
      }
      await page.locator("#connection-provider").selectOption(contribution.provider);
      if(contribution.repository_settings){
        await page.locator("#controlled-repo-profile").waitFor({state:"visible"});
        assert.equal(await page.locator("#connection-scion-row").isVisible(),false);
        await page.locator("#controlled-repo-profile").fill("bob");
        if(selected.includes("scion")){
          await page.locator("#connection-provider").selectOption("scion");
          await page.locator("#connection-scion-row").waitFor({state:"visible"});
          assert.equal(await page.locator("#controlled-repo-connection").isVisible(),false);
          await page.locator("#connection-provider").selectOption(contribution.provider);
          await page.locator("#controlled-repo-profile").waitFor({state:"visible"});
        }
        continue;
      }
      await page.locator("#connection-profile-reference").waitFor({state:"visible"});
      const present=await page.evaluate(async provider=>{
        const {createSelectedPlatformMessages}=await import("/ui/platform-contributions.mjs");
        return createSelectedPlatformMessages(()=>[{provider,allowed:true}]).present({provider,channel:"updates"});
      },contribution.provider);
      assert.equal(present.unavailable,false);assert.match(present.title,/P6C_RESOURCE_MARKER/);
    }
    if(repositoryExtra && selected.includes(repositoryExtra.provider)){
      await page.locator("#close-settings").click();
      if(await page.locator("#settings-dialog").isVisible())await page.locator("#close-settings").click();
      await page.locator("#settings-dialog").waitFor({state:"hidden"});
      const open=(channel,id)=>page.evaluate(async({channel,id})=>window.resourceApp.openNotificationSource(document.getElementById("room-menu-label"),channel,id,{mode:"inbox",agent_id:"a",membership_id:"member-a"}),{channel,id});
      await open("updates","controlled-repo-account");
      await page.locator("#controlled-repo-notifications").waitFor({state:"visible"});
      assert.equal(await page.locator("#notification-panel-workitems").isVisible(),false);
      const saved=page.waitForResponse(r=>new URL(r.url()).pathname==="/v1/platform/notifications/configure" && r.request().method()==="POST").catch(error=>({error:`${error.message}; page errors: ${JSON.stringify(errors)}`}));
      await page.locator("#controlled-repo-save").click();const response=await saved;assert.equal(response.error,undefined);assert.equal(response.status(),200);
      assert.equal(api.calls.filter(c=>c.path==="/v1/platform/notifications/configure").at(-1).body.provider,repositoryExtra.provider);
      if(selected.includes("scion")){
        await open("workitems","scion-account");
        await page.locator("#notification-panel-workitems").waitFor({state:"visible"});
        assert.equal(await page.locator("#controlled-repo-notifications").isVisible(),false);
        await open("updates","controlled-repo-account");
        await page.locator("#controlled-repo-notifications").waitFor({state:"visible"});
      }
    }
    await page.screenshot({animations:"disabled",path:resolve(output,`${viewport}.png`)});
    reports.push({viewport,selected});await context.close();
  }
  for(const provider of ["gitlab","lark","scion","gmail"])if(!selected.includes(provider)){
    assert.equal(requests.some(path=>new RegExp(`/ui/(?:features/(?:interaction-cards/)?(?:notification-)?${provider}(?:-|\\.)|styles/${provider}\\.)`).test(path)),false);
    assert.equal(api.calls.some(c=>new RegExp(`/v1/platforms?/${provider}/`).test(c.path)),false);
  }
  assert.deepEqual(errors,[]);
  await writeFile(resolve(output,"report.json"),JSON.stringify({passed:true,reports,requests},null,2));
  console.log(JSON.stringify({passed:true,reports}));
}finally{await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
