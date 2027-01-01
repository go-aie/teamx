// Production DOM/CSS in Chromium; controlled accounts, no provider access.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {fileURLToPath} from "node:url";
import {resolve,extname} from "node:path";
import {fixture} from "./web_member_platform_fixture.mjs";
import {platformGuidance} from "./platform_guidance_fixture.mjs";

const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const assets=fileURLToPath(new URL("../assets/",import.meta.url));
const output=resolve(process.argv[2] || ".local/member-platform-picker-browser");
await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
const errors=[],reports=[];
let api;
function accountsFixture(direct) {
 const api=fixture({empty:true});api.members.splice(1);
 api.tools.catalog.push({name:"gmail",provider:"gmail"});
 api.platforms=[api.platforms[0],api.platforms[2],
  {id:"scion",provider:"scion",name:"Scion",version:1,url:"https://scion.invalid",validation:{status:"valid",username:"scion-user"}},
  {id:"gmail",provider:"gmail",name:"Gmail",version:1,url:"https://gmail.googleapis.com",validation:{status:"valid",username:"reader@example.test"}},
 ];
 api.platformGuidance=[...platformGuidance,{provider:"gmail",label:"Gmail",allowed:true}];
 api.hook=(path,body)=>{
  if(path==="/v1/ui")return {managed:true,installation_id:"picker-browser",service_epoch:api.epoch,time_zone:"Asia/Shanghai",settings_version:1,platform_guidance:api.platformGuidance};
  if(path==="/v1/rooms")return {service_epoch:api.epoch,operator:"tester",time_zone:"Asia/Shanghai",settings_version:1,teams:[],rooms:[{room_id:"R",room_instance:"instance-R",name:"助理",assistant_group:!direct,is_direct:direct,status:"ready",service:{room_id:"R",room_instance:"instance-R",service_epoch:api.runtimeEpoch}}]};
  if(path==="/v1/platforms/interactions/list")return {interactions:[]};
  if(path==="/v1/human-read/state")return {version:2,room_id:body.room_id,room_instance:body.room_instance,operator_id:"tester",revision:0,snapshot_seq:0,cleared_through:0,opened_through:0,mention_seen_seqs:[],unseen_mention_seqs:[],unread_count:0,mention_count:0,new_message_seqs:[]};
 };
 return api;
}
const server=createServer(async(req,res)=>{
 try{
  const url=new URL(req.url,"http://fixture");
  if(url.pathname==="/v1/updates"){
   res.writeHead(200,{"Content-Type":"text/event-stream","Cache-Control":"no-store"});
   res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:"picker-browser",service_epoch:api.epoch,connection_id:"one"})}\n\n`);return;
  }
  if(url.pathname.startsWith("/v1/")){
   let raw="";for await(const chunk of req)raw+=chunk;
   let data;
   if(url.pathname==="/v1/access/session")data={login_enabled:false};
   else try{data=await api.request(url.pathname+url.search,raw ? JSON.parse(raw) : undefined);}
   catch(error){if(!error.message.startsWith("Unexpected "))throw error;res.writeHead(404);res.end("{}");return;}
   res.writeHead(200,{"Content-Type":"application/json"});res.end(JSON.stringify(data));return;
  }
  if(url.pathname==="/"){res.writeHead(200,{"Content-Type":"text/html; charset=utf-8"});res.end(html);return;}
  const path=resolve(assets,url.pathname.replace(/^\/ui\//,""));assert.ok(path.startsWith(assets));
  res.writeHead(200,{"Content-Type":extname(path)===".css" ? "text/css" : extname(path)===".svg" ? "image/svg+xml" : "text/javascript"});res.end(await readFile(path));
 }catch(error){errors.push(error.message);res.writeHead(500);res.end("{}");}
});
await new Promise(done=>server.listen(0,"127.0.0.1",done));
const browser=await chromium.launch({headless:true});
try{
 for(const [viewport,width,height] of [["desktop",1440,900],["short",1024,500],["phone",390,844]]){
  for(const direct of [true,false]){
   api=accountsFixture(direct);
   const context=await browser.newContext({viewport:{width,height}}),page=await context.newPage();
   page.setDefaultTimeout(10000);page.on("pageerror",error=>errors.push(error.message));
   await page.goto(`http://127.0.0.1:${server.address().port}/`);
   await page.evaluate(async()=>{const {createApp}=await import("/ui/application.mjs");await createApp();});
   await page.waitForFunction(()=>document.getElementById("connection").textContent==="服务已连接");
   await page.evaluate(()=>document.querySelector(".member-summary").click());
   await page.locator("#agent-tab-platforms").click();
   await page.locator("#member-notification-add-toggle").click();
   await page.waitForFunction(()=>document.querySelectorAll("#member-notification-add-options > div").length===4);
   const name=`${viewport}-${direct ? "direct" : "group"}`;
   await page.screenshot({path:resolve(output,`${name}.png`),animations:"disabled"});
   const metrics=await page.locator("#member-notification-add-options").evaluate(list=>({height:list.clientHeight,contentHeight:list.scrollHeight}));
   assert.ok(metrics.contentHeight<=metrics.height+1,`${name}: saved accounts are clipped inside a second scroll area: ${JSON.stringify(metrics)}`);
   const gmail=page.locator('#member-notification-add-options [data-provider="gmail"]');
   await gmail.scrollIntoViewIfNeeded();
   assert.equal(await gmail.isVisible(),true);
   // Browser visibility alone ignores ancestor clipping; verify actual hit testing.
   const reachable=await gmail.evaluate(row=>{const r=row.getBoundingClientRect(),hit=document.elementFromPoint(r.left+r.width/2,r.top+r.height/2);return row.contains(hit);});
   assert.equal(reachable,true,`${name}: fourth account must be reachable in the platform panel`);
   const settings=gmail.getByRole("button",{name:/设置/});
   await gmail.hover();await settings.click({trial:true});
   const connect=page.locator("#notification-add-platform");await connect.scrollIntoViewIfNeeded();await connect.click({trial:true});
   await page.screenshot({path:resolve(output,`${name}.png`),animations:"disabled"});
   await page.locator("#member-notification-add-search").fill("reader@example.test");
   assert.equal(await page.locator("#member-notification-add-options > div").count(),1);
   assert.equal(await gmail.count(),1);
   assert.equal(api.calls.some(c=>c.body && !["/v1/read","/v1/member/list","/v1/member/activity","/v1/member/inbox/status","/v1/human-read/state","/v1/platforms/interactions/list","/v1/member/input-attention"].includes(c.path)),false,"opening/searching the picker must not write business settings");
   await page.locator("#member-notification-add-search").fill("");
   const lark=page.locator('#member-notification-add-options [data-provider="lark"]');
   const enable=lark.getByRole("button",{name:direct ? /添加并启用/ : /启用工具/});
   await lark.hover();await lark.getByRole("button",{name:/设置/}).click();
   assert.equal(await page.locator("#member-platform-add-notifications").isChecked(),direct);
   await page.locator("#member-platform-add-cancel").click();
   assert.equal(api.records.size,0);assert.equal(api.operations.size,0);
   await lark.hover();await enable.click();
   await page.waitForFunction(()=>document.querySelector("#member-notification-platforms [data-platform-id=lark] .member-platform-tool input")?.checked);
   assert.equal(api.records.size,direct ? 1 : 0);
   assert.equal(api.calls.filter(c=>c.path==="/v1/tools/bind").length,direct ? 0 : 1);
   assert.equal(api.operations.size,direct ? 1 : 0);
   reports.push({viewport,direct,accounts:4,...metrics,fourthAccountReachable:reachable,subscriptions:api.records.size});
   await context.close();
  }
 }
 assert.deepEqual(errors,[]);
 await writeFile(resolve(output,"report.json"),JSON.stringify({passed:true,backend:"controlled HTTP/SSE",reports},null,2));
 console.log(JSON.stringify({passed:true,reports}));
}finally{await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
