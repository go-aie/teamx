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
const gitlabContext="product/agentichub/requirements · 工作项 #4438 · 【csgclaw】视频生成、图片生成等作为工具化 · "+"完整工作项标题与项目上下文 ".repeat(8);
const larkGroup="产品研发与发布协作群 · "+"产品与研发跨团队协作 ".repeat(10);
const mailSubject="Weekly update · "+"本周产品进展与后续安排 ".repeat(10);
const sources=[
  {provider:"lark",channel:"messages",message_id:{value:"om_saved"},sender:{name:"张三",id:{value:"ou_saved"}},conversation:{type:"group",name:larkGroup,id:{value:"oc_saved"}},reply_to:{value:"om_parent"},attachments:[{type:"image",reference:"img_saved",status:"not_read"}],text:"@张三（open_id: ou_saved） 请确认\n\nimage_key: img_saved"},
  {provider:"gitlab",channel:"events",instance:"https://gitlab.invalid",project_id:312,project:"product/agentichub/requirements",sender:{name:"Alice"},action:"发表了评论",context:{name:gitlabContext,url:"https://gitlab.invalid/group/project/-/issues/2"},text:"> **图片评论**\n> ![截图](/uploads/524bb5cf042cd0bb3ef9a7a117a744b7/image.png){width=24 height=24}"},
  {provider:"unknown",channel:"custom",type:"native_unknown",sender:{name:"保存的发送者"},text:"保存正文 <script>window.untrusted=true</script>\n\nimage_key: img_unknown"},
].map(s=>({...s,...(s.provider!=="unknown" && {truncated:true,text:s.text+"\n\n"+notice}),created_at:"2026-12-01T00:00:00Z"}));
const mail={provider:"gmail",channel:"messages",structured:true,truncated:true,sender:{name:"Weekly <weekly@example.test>"},conversation:{name:mailSubject,url:"https://mail.google.com/mail/?authuser=reader%40example.test#search/rfc822msgid%3Aweekly%40example.test"},text:"Gmail · "+mailSubject+"\n发件人：Weekly <weekly@example.test>\n> Saved newsletter excerpt\n>\n> "+notice,created_at:"2026-12-01T00:00:00Z"};
const inboxSources=[...sources,mail,{provider:"scion",channel:"issues",sender:{name:"Alice"},text:"Scion issue\n\n"+"Saved issue details. ".repeat(100),created_at:"2026-12-01T00:00:00Z"}];
let paging = null;
api.hook=(path,body)=>{
  if(path==="/v1/ui")return {managed:true,installation_id:"messages-browser",service_epoch:api.epoch,time_zone:"Asia/Shanghai",settings_version:1,platform_guidance:api.platformGuidance ?? messageGuidance};
  if(path==="/v1/platforms/interactions/list")return {interactions:[]};
  if(path==="/v1/human-read/state")return {version:2,room_id:body.room_id,room_instance:body.room_instance,operator_id:"tester",revision:0,snapshot_seq:43,cleared_through:0,opened_through:43,mention_seen_seqs:[],unseen_mention_seqs:[],unread_count:0,mention_count:0,...(body.include_new_messages ? {new_message_seqs:[]} : {})};
  if(path==="/v1/read")return {messages:sources.map((source,i)=>({seq:41+i,author:{kind:"integration",id:source.provider},source,text:source.text,created_at:source.created_at})),snapshot_seq:43,has_more:false};
  if(paging && ["/v1/member/inbox/status","/v1/member/inbox"].includes(path)){
    const status={latest_seq:paging.latest,expired_through:0,retained_entries:paging.latest,limits:{bytes:100000},bytes:100};
    if(path.endsWith("/status"))return status;
    const end=Math.min(body.snapshot_seq,body.after+body.limit);
    return {snapshot_seq:body.snapshot_seq,next_after:end,has_more:end<body.snapshot_seq,status,
      entries:Array.from({length:end-body.after},(_,i)=>{const seq=body.after+i+1;return {seq,partition:"paging",type:"platform_notification",item:inboxSources[seq%inboxSources.length]};})};
  }
  if(path==="/v1/member/inbox/status")return {latest_seq:11,expired_through:0,retained_entries:5,limits:{bytes:10000},bytes:100};
  if(path==="/v1/member/inbox")return {snapshot_seq:11,next_after:11,has_more:false,entries:inboxSources.map((item,i)=>({seq:7+i,partition:"saved",type:"platform_notification",item,received_at:item.created_at})),status:{latest_seq:11,expired_through:0,retained_entries:5,limits:{bytes:10000},bytes:100}};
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
      await page.waitForFunction(()=>document.querySelectorAll("#inbox-entries .activity-section").length===5);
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
      // Narrow panels move actions from the toolbar into the overflow menu.
      const toolbarAction=async id=>{
        const inline=page.locator(id==="inbox-toggle-all" ? "#inbox-toggle-all-inline" : "#"+id);
        if(await inline.isVisible())return inline.click();
        await page.locator("#inbox-more").click();
        await page.locator("#"+(id==="inbox-toggle-all" ? id : id.replace("inbox-","inbox-menu-"))).click();
      };
      const checkCollapsedWidths=async()=>{
        const geometry=await page.locator("#inbox-member-view").evaluate(panel=>({
          width:panel.clientWidth,scroll:panel.scrollWidth,
          rows:[...panel.querySelectorAll('.activity-section[data-expanded="false"]')].map(row=>{
            const button=row.querySelector(".inbox-entry-toggle"),a=row.getBoundingClientRect(),b=button.getBoundingClientRect(),preview=row.querySelector(".inbox-entry-preview");
            return {left:b.left-a.left,right:b.right-a.right,button:button.clientWidth,scroll:button.scrollWidth,
              preview:preview && {width:preview.clientWidth,scroll:preview.scrollWidth,overflow:getComputedStyle(preview).textOverflow}};
          })}));
        assert.ok(geometry.scroll<=geometry.width,JSON.stringify(geometry));
        for(const row of geometry.rows){assert.ok(row.left>=-1 && row.right<=1,JSON.stringify(row));assert.ok(row.scroll<=row.button,JSON.stringify(row));if(row.preview){assert.ok(row.preview.width>0);assert.equal(row.preview.overflow,"ellipsis");}}
        assert.equal(await page.locator("#inbox-member-view").evaluate(panel=>{panel.scrollLeft=100;return panel.scrollLeft;}),0);
      };
      const resizeCollapsedWidths=async()=>{
        if(viewport!=="desktop"){await checkCollapsedWidths();return;}
        for(const target of [220,340,520,720,340]){
          await page.locator("#member-resizer").evaluate((handle,target)=>{
            handle.dispatchEvent(new KeyboardEvent("keydown",{key:"Home",bubbles:true}));
            for(let width=220;width<target;width+=20)handle.dispatchEvent(new KeyboardEvent("keydown",{key:"ArrowLeft",bubbles:true}));
          },target);
          await page.waitForFunction(()=>Math.abs(document.getElementById("member-rail").getBoundingClientRect().width-Number(document.getElementById("member-resizer").getAttribute("aria-valuenow")))<1);
          await checkCollapsedWidths();
        }
      };
      const checkSummaryLayout=async (index,expanded)=>{
        if(mode==="unselected")return;
        const layout=await rows.nth(index).evaluate(row=>{
          const sender=row.querySelector(".inbox-sender"),context=row.querySelector(".inbox-chat"),label=row.querySelector(".inbox-entry-toggle > span");
          const expanded=row.dataset.expanded==="true",visible=context.querySelector(expanded ? ".inbox-context-full" : ".inbox-context-compact") || context;
          const preview=row.querySelector(".inbox-entry-preview");
          const a=sender.getBoundingClientRect(),b=context.getBoundingClientRect(),style=getComputedStyle(context);
          return {title:context.title,text:visible.textContent,below:b.top>=a.bottom,leftOffset:b.left+parseFloat(style.paddingInlineStart)-label.getBoundingClientRect().left,
            preview:getComputedStyle(preview).display,previewText:preview.textContent,whiteSpace:style.whiteSpace,overflow:style.textOverflow,
            parentWidth:context.parentElement.clientWidth,parentStyle:getComputedStyle(context.parentElement).alignItems,parentDirection:getComputedStyle(context.parentElement).flexDirection,
            width:context.clientWidth,scroll:context.scrollWidth,height:b.height,lineHeight:parseFloat(style.lineHeight)};
        });
        assert.equal(layout.below,true);assert.ok(Math.abs(layout.leftOffset)<1);
        assert.match(layout.previewText,/\[图片\]/);assert.doesNotMatch(layout.previewText,/image_key|open_id|uploads\/|正文已截断/);
        if(expanded){assert.equal(layout.title,layout.text);assert.equal(layout.whiteSpace,"normal");assert.equal(layout.preview,"none");}
        else{assert.equal(layout.whiteSpace,"nowrap");assert.equal(layout.overflow,"ellipsis");assert.ok(layout.scroll>layout.width,JSON.stringify({viewport,index,...layout}));assert.ok(layout.height<=layout.lineHeight+1);assert.notEqual(layout.preview,"none");}
      };
      await checkSummaryLayout(0,true);await checkSummaryLayout(1,true);
      for(const index of [0,1,3]){
        const row=rows.nth(index);
        assert.equal((await row.locator(".message-text").textContent()).split(notice).length-1,1);
        assert.equal((await row.textContent()).split(notice).length-1,1);
        assert.equal(await row.locator(":scope > .inbox-change").count(),0);
      }
      assert.equal(await page.locator("#inbox-entries .inbox-original a").count(),mode==="unselected" ? 0 : 2);
      if(mode!=="unselected"){
        assert.equal(await rows.nth(3).locator(".inbox-sender").textContent(),"Weekly · "+mailSubject);
        assert.equal(await rows.nth(3).locator(".inbox-original a").textContent(),"在 Gmail 打开原邮件 ↗");
        assert.equal(await rows.nth(1).locator(".inbox-original a").textContent(),"在 GitLab 打开原内容 ↗");
        assert.equal(await rows.nth(3).locator(".inbox-original a").evaluate(link=>getComputedStyle(link).textDecorationLine.includes("underline")),true);
      }

      const toggles=page.locator("#inbox-entries .inbox-entry-toggle");
      assert.equal(await toggles.count(),5);
      assert.equal(await page.locator('#inbox-entries .inbox-entry-toggle[aria-expanded="true"]').count(),5);
      assert.equal(await page.locator("#inbox-toggle-all").textContent(),"全部收起");
      await toggles.nth(3).focus();await page.keyboard.press("Enter");
      assert.equal(await rows.nth(3).locator(".inbox-entry-content").isVisible(),false);
      assert.equal(await rows.nth(3).locator(".inbox-entry-header").isVisible(),true);
      assert.equal(await toggles.nth(3).getAttribute("aria-expanded"),"false");
      assert.equal(await rows.nth(0).locator(".inbox-entry-content").isVisible(),true);
      await page.keyboard.press("Space");
      assert.equal(await toggles.nth(3).getAttribute("aria-expanded"),"true");
      await toolbarAction("inbox-toggle-all");
      assert.equal(await page.locator('#inbox-entries .inbox-entry-toggle[aria-expanded="false"]').count(),5);
      assert.equal(await page.locator("#inbox-toggle-all").textContent(),"全部展开");
      if(mode==="selected")await resizeCollapsedWidths();
      await page.screenshot({path:resolve(output,`${viewport}-${mode}-collapsed.png`)});
      await checkSummaryLayout(0,false);await checkSummaryLayout(1,false);
      if(mode!=="unselected"){
        const gmail=await rows.nth(3).locator(".inbox-entry-label").evaluate(label=>({overflow:getComputedStyle(label).textOverflow,width:label.clientWidth,scroll:label.scrollWidth,title:label.title}));
        assert.equal(gmail.overflow,"ellipsis");assert.ok(gmail.scroll>gmail.width);assert.equal(gmail.title,"Weekly · "+mailSubject);
        assert.equal(await rows.nth(3).locator(".inbox-entry-preview").count(),0);
      }
      assert.equal(await page.locator("#inbox-member-view").evaluate(el=>el.scrollWidth>el.clientWidth),false);
      await toggles.first().click();
      assert.equal(await page.locator("#inbox-toggle-all").textContent(),"全部收起");
      const refreshed=page.waitForResponse(r=>new URL(r.url()).pathname==="/v1/member/inbox");
      await toolbarAction("inbox-reload");await refreshed;
      await page.waitForFunction(()=>document.getElementById("inbox-entries").getAttribute("aria-busy")==="false");
      assert.equal(await page.locator('#inbox-entries .inbox-entry-toggle[aria-expanded="false"]').count(),4);
      await toolbarAction("inbox-toggle-all");
      assert.equal(await page.locator("#inbox-toggle-all").textContent(),"全部展开");
      await toolbarAction("inbox-toggle-all");
      assert.equal(await page.locator('#inbox-entries .inbox-entry-toggle[aria-expanded="true"]').count(),5);
      await checkSummaryLayout(0,true);await checkSummaryLayout(1,true);
      await page.screenshot({path:resolve(output,`${viewport}-${mode}-inbox.png`)});
      if(mode!=="unselected"){
        const reload=async()=>{const response=page.waitForResponse(r=>new URL(r.url()).pathname==="/v1/member/inbox");await toolbarAction("inbox-reload");await response;await page.waitForFunction(()=>document.getElementById("inbox-entries").getAttribute("aria-busy")==="false");};
        sources[1].context.name="Issue #2";await reload();await checkSummaryLayout(1,true);
        sources[1].context.name=gitlabContext;await reload();
        const savedText=sources[0].text;
        sources[0].conversation.type="p2p";sources[0].text="使用juicefs社区版本的客户端同步机制，需要个人电脑直连元数据的redis，而且没有租户体系。".repeat(40);await reload();
        await rows.nth(0).locator(".inbox-entry-toggle").click();
        const direct=await rows.nth(0).evaluate(row=>{const preview=row.querySelector(".inbox-entry-preview");return {row:row.clientWidth,heading:row.querySelector(".inbox-sender").getBoundingClientRect().width,width:preview.clientWidth,scroll:preview.scrollWidth};});
        assert.ok(direct.heading<=direct.row,JSON.stringify(direct));assert.ok(direct.width>0 && direct.scroll>direct.width);
        assert.equal(await rows.nth(0).locator(".inbox-chat").count(),0);
        if(mode==="selected")await resizeCollapsedWidths();
        assert.equal(await page.locator("#inbox-member-view").evaluate(el=>el.scrollWidth>el.clientWidth),false);
        sources[0].conversation.type="group";sources[0].text=savedText;await reload();
      }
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
        paging={latest:60};
        const navigate=async id=>{
          const response=page.waitForResponse(r=>new URL(r.url()).pathname==="/v1/member/inbox");await toolbarAction(id);await response;
          await page.waitForFunction(()=>document.getElementById("inbox-entries").getAttribute("aria-busy")==="false");
        };
        const assertRows=async expanded=>assert.equal(await page.locator(`#inbox-entries .inbox-entry-toggle[aria-expanded="${expanded}"]`).count(),await rows.count());
        await navigate("inbox-latest");
        await toolbarAction("inbox-toggle-all");await assertRows(false);
        await navigate("inbox-next");await assertRows(false);
        await rows.first().locator(".inbox-entry-toggle").click();
        const exception=await rows.first().getAttribute("data-inbox-seq");
        await navigate("inbox-prev");await assertRows(false);
        await navigate("inbox-next");
        assert.equal(await page.locator(`#inbox-entries section[data-inbox-seq="${exception}"] .inbox-entry-toggle`).getAttribute("aria-expanded"),"true");
        paging.latest++;
        await navigate("inbox-latest");await assertRows(false);
        assert.equal(await rows.last().getAttribute("data-inbox-seq"),"61");
        await toolbarAction("inbox-toggle-all");await assertRows(true);
        await navigate("inbox-next");await assertRows(true);
        await rows.first().locator(".inbox-entry-toggle").click();
        await navigate("inbox-prev");await assertRows(true);
        await toolbarAction("inbox-toggle-all");await assertRows(false);
        await navigate("inbox-next");await assertRows(false);
        await toolbarAction("inbox-toggle-all");await assertRows(true);
        paging.latest++;await navigate("inbox-latest");await assertRows(true);
        paging=null;
      }
      reports.push({viewport,mode,chatImages:expected,inboxImages:expected,disclosure:"individual, keyboard, page bulk and refresh passed"});
      await context.close();
    }
  }
  assert.deepEqual(errors,[]);
  assert.equal(api.calls.some(c=>/^\/v1\/(?:send|member\/run|platforms\/.*\/(?:login|apply|authorize))$/.test(c.path)),false);
  await writeFile(resolve(output,"report.json"),JSON.stringify({passed:true,backend:"controlled HTTP/SSE",reports},null,2));
  console.log(JSON.stringify({passed:true,reports}));
}finally{await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
