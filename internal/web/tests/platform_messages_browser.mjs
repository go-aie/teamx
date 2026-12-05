// Production DOM, Markdown and styles in Chromium; controlled HTTP/SSE only.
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
const output=resolve(process.argv[2] || ".local/platform-messages-browser");
await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
const api=fixture(),errors=[],reports=[];
const image="iVBORw0KGgoAAAANSUhEUgAAAEAAAAAgCAYAAACinX6EAAAAXElEQVR4nO3QMREAIBDAsHeIFGzhEmRkoEP2Xmftc382OkBrgA7QGqADtAboAK0BOkBrgA7QGqADtAboAK0BOkBrgA7QGqADtAboAK0BOkBrgA7QGqADtAboAO0BhBUpHlyVX/YAAAAASUVORK5CYII=";
const notice="正文已截断，内容可能不完整";
const messageGuidance=[...platformGuidance,{provider:"gmail",label:"Gmail",allowed:true}];
const sources=[
  {provider:"lark",channel:"messages",message_id:{value:"om_saved"},sender:{name:"张三",id:{value:"ou_saved"}},conversation:{type:"group",name:"研发群",id:{value:"oc_saved"}},reply_to:{value:"om_parent"},attachments:[{type:"image",reference:"img_saved",status:"not_read"}],text:"@张三（open_id: ou_saved） 请确认\n\nimage_key: img_saved"},
  {provider:"gitlab",channel:"events",instance:"https://gitlab.invalid",project_id:312,project:"group/project",sender:{name:"Alice"},context:{name:"Issue #2",url:"https://gitlab.invalid/group/project/-/issues/2"},text:"> **图片评论**\n> ![截图](/uploads/524bb5cf042cd0bb3ef9a7a117a744b7/image.png){width=24 height=24}"},
  {provider:"unknown",channel:"custom",type:"native_unknown",sender:{name:"保存的发送者"},text:"保存正文 <script>window.untrusted=true</script>\n\nimage_key: img_unknown"},
].map(s=>({...s,...(s.provider!=="unknown" && {truncated:true,text:s.text+"\n\n"+notice}),created_at:"2026-12-01T00:00:00Z"}));
const mail={provider:"gmail",channel:"messages",structured:true,truncated:true,sender:{name:"Weekly <weekly@example.test>"},conversation:{name:"Weekly update",url:"https://mail.google.com/mail/?authuser=reader%40example.test#search/rfc822msgid%3Aweekly%40example.test"},text:"Gmail · Weekly update\n发件人：Weekly <weekly@example.test>\n> Saved newsletter excerpt\n>\n> "+notice,created_at:"2026-12-01T00:00:00Z"};
const inboxSources=[...sources,mail];
api.hook=(path,body)=>{
  if(path==="/v1/ui")return {managed:true,installation_id:"messages-browser",service_epoch:api.epoch,time_zone:"Asia/Shanghai",settings_version:1,platform_guidance:api.platformGuidance ?? messageGuidance};
  if(path==="/v1/platforms/interactions/list")return {interactions:[]};
  if(path==="/v1/human-read/state")return {version:2,room_id:body.room_id,room_instance:body.room_instance,operator_id:"tester",revision:0,snapshot_seq:43,cleared_through:0,opened_through:43,mention_seen_seqs:[],unseen_mention_seqs:[],unread_count:0,mention_count:0,...(body.include_new_messages ? {new_message_seqs:[]} : {})};
  if(path==="/v1/read")return {messages:sources.map((source,i)=>({seq:41+i,author:{kind:"integration",id:source.provider},source,text:source.text,created_at:source.created_at})),snapshot_seq:43,has_more:false};
  if(path==="/v1/member/inbox/status")return {latest_seq:10,expired_through:0,retained_entries:4,limits:{bytes:10000},bytes:100};
  if(path==="/v1/member/inbox")return {snapshot_seq:10,next_after:10,has_more:false,entries:inboxSources.map((item,i)=>({seq:7+i,partition:"saved",type:"platform_notification",item,received_at:item.created_at})),status:{latest_seq:10,expired_through:0,retained_entries:4,limits:{bytes:10000},bytes:100}};
};
const server=createServer(async(req,res)=>{
  try{
    const url=new URL(req.url,"http://fixture");
    if(url.pathname==="/v1/updates"){
      res.writeHead(200,{"Content-Type":"text/event-stream","Cache-Control":"no-store"});
      res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:"messages-browser",service_epoch:api.epoch,connection_id:"one",global_versions:{settings:"1",catalog:"1",platforms:"1"}})}\n\n`);return;
    }
    if(url.pathname==="/v1/platform/attachments"){
      res.writeHead(200,{"Content-Type":"image/png"});res.end(Buffer.from(image,"base64"));return;
    }
    if(url.pathname.startsWith("/v1/")){
      let raw="";for await(const chunk of req)raw+=chunk;
      let data;
      if(url.pathname==="/v1/access/session")data={login_enabled:false};
      else try{data=await api.request(url.pathname+url.search,raw ? JSON.parse(raw) : undefined);}
      catch(error){if(!error.message.startsWith("Unexpected "))throw error;res.writeHead(404);res.end("{}");return;}
      if(url.pathname==="/v1/rooms")data={...data,time_zone:"Asia/Shanghai",settings_version:1};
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
  for(const [viewport,width,height] of [["desktop",1440,900],["phone",390,844]]){
    for(const mode of ["selected","disabled","unselected"]){
      api.platformGuidance=mode==="unselected" ? [] : messageGuidance.map(p=>({...p,allowed:mode!=="disabled"}));
      const context=await browser.newContext({viewport:{width,height}}),page=await context.newPage();
      page.setDefaultTimeout(15000);
      page.on("pageerror",error=>errors.push(error.message));
      await page.goto(`http://127.0.0.1:${server.address().port}/`);
      await page.evaluate(async()=>{const {createApp}=await import("/ui/application.mjs");window.messageApp=await createApp();});
      await page.waitForFunction(()=>document.getElementById("connection").textContent==="服务已连接");
      if(!await page.locator("#message-41").count())await page.locator(".room-choice").first().click();
      await page.waitForSelector("#message-41");
      const expected=mode==="unselected" ? 0 : 2;
      assert.equal(await page.locator("#messages img.message-image").count(),expected);
      assert.equal(await page.locator("#message-41 .author").textContent(),mode==="unselected" ? "lark / messages" : "飞书消息");
      assert.equal(await page.locator("#message-43 script").count(),0);
      assert.equal(await page.evaluate(()=>!!window.untrusted),false);
      if(expected) await page.waitForFunction(()=>[...document.querySelectorAll("#messages img.message-image")].every(img=>img.complete && img.naturalWidth>0));
      await page.screenshot({path:resolve(output,`${viewport}-${mode}-chat.png`)});
      await page.evaluate(()=>document.querySelector(".member-summary").click());
      await page.waitForFunction(()=>document.getElementById("activity-dialog").open);
      await page.locator("#agent-tab-inbox").click();
      await page.waitForFunction(()=>document.querySelectorAll("#inbox-entries .activity-section").length===4);
      assert.equal(await page.locator("#inbox-entries img.message-image").count(),expected);
      assert.equal(await page.locator("#inbox-entries .inbox-channel").first().textContent(),mode==="unselected" ? "lark / messages" : "飞书消息");
      const inboxText=await page.locator("#inbox-entries").textContent();assert.match(inboxText,/om_parent/);assert.match(inboxText,/未读取/);assert.match(inboxText,/native_unknown/);
      if(expected){
        await page.locator("#inbox-entries img.message-image").first().evaluate(img=>img.closest("button").click());
        await page.waitForFunction(()=>document.querySelector(".message-image-dialog")?.open);
        await page.locator('.message-image-dialog button[aria-label="关闭图片预览"]').click();
      }
      if(expected) await page.waitForFunction(()=>[...document.querySelectorAll("#inbox-entries img.message-image")].every(img=>img.complete && img.naturalWidth>0));
      const rows=page.locator("#inbox-entries .activity-section");
      for(const index of [0,1,3]){
        const row=rows.nth(index);
        assert.equal((await row.locator(".message-text").textContent()).split(notice).length-1,1);
        assert.equal((await row.textContent()).split(notice).length-1,1);
        assert.equal(await row.locator(":scope > .inbox-change").count(),0);
      }
      assert.equal(await page.locator("#inbox-entries .inbox-original a").count(),mode==="unselected" ? 0 : 2);
      if(mode!=="unselected"){
        assert.equal(await rows.nth(3).locator(".inbox-sender").textContent(),"Weekly · Weekly update");
        assert.equal(await rows.nth(3).locator(".inbox-original a").textContent(),"在 Gmail 打开原邮件 ↗");
        assert.equal(await rows.nth(1).locator(".inbox-original a").textContent(),"在 GitLab 打开原内容 ↗");
        assert.equal(await rows.nth(3).locator(".inbox-original a").evaluate(link=>getComputedStyle(link).textDecorationLine.includes("underline")),true);
      }

      await page.screenshot({path:resolve(output,`${viewport}-${mode}-inbox.png`)});
      if(mode==="selected"){
        await rows.nth(3).screenshot({path:resolve(output,`${viewport}-gmail.png`)});
        await page.evaluate(()=>{window.retainedMessage=document.getElementById("message-41");document.querySelector("#inbox-entries details").open=true;});
        const reads=api.calls.filter(c=>c.path==="/v1/member/inbox").length;
        api.platformGuidance=[];
        await page.evaluate(()=>window.messageApp.reads.settings());
        assert.equal(await page.locator("#message-41 .author").textContent(),"lark / messages");
        assert.equal(await page.locator("#inbox-entries .inbox-channel").first().textContent(),"lark / messages");
        assert.equal(await page.locator("#inbox-entries img.message-image").count(),0);
        assert.equal(await page.evaluate(()=>window.retainedMessage===document.getElementById("message-41") && document.querySelector("#inbox-entries details").open),true);
        assert.equal(api.calls.filter(c=>c.path==="/v1/member/inbox").length,reads);
      }
      reports.push({viewport,mode,chatImages:expected,inboxImages:expected});
      await context.close();
    }
  }
  assert.deepEqual(errors,[]);
  assert.equal(api.calls.some(c=>/^\/v1\/(?:send|member\/run|platforms\/.*\/(?:login|apply|authorize))$/.test(c.path)),false);
  await writeFile(resolve(output,"report.json"),JSON.stringify({passed:true,backend:"controlled HTTP/SSE",reports},null,2));
  console.log(JSON.stringify({passed:true,reports}));
}finally{await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
