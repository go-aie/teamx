// Production page/modules/styles and normal HTTP paths with bounded API fixtures.
// No Google, model, installed service or mailbox writes.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {fileURLToPath} from "node:url";
import {resolve,extname,sep} from "node:path";
import {gmailFixture} from "./gmail_label_filter_fixture.mjs";
import {gmailSelectionFixture} from "./gmail_label_selection_fixture.mjs";
const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const assets=resolve(fileURLToPath(new URL("../assets/",import.meta.url))),output=resolve(process.argv[2] || ".local/acceptance/gmail-label-settings-browser");
await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
let api;const errors=[],reports=[];
const server=createServer(async(req,res)=>{
 try{
  const url=new URL(req.url,"http://fixture");
  if(url.pathname==="/v1/updates"){
   res.writeHead(200,{"Content-Type":"text/event-stream","Cache-Control":"no-store"});res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,installation_id:"gmail-label-browser",service_epoch:api.epoch,connection_id:"one",global_versions:{settings:"1",catalog:"1",platforms:"1"}})}\n\n`);return;
  }
  if(url.pathname.startsWith("/v1/")){
   let raw="";for await(const chunk of req)raw+=chunk;
   let data;
   if(url.pathname==="/v1/access/session")data={login_enabled:false};
   else try{data=await api.request(url.pathname+url.search,raw ? JSON.parse(raw) : undefined);}
   catch(error){if(error.message.startsWith("Unexpected ")){res.writeHead(404);res.end("{}");return;}if(error.status){res.writeHead(error.status,{"Content-Type":"application/json"});res.end(JSON.stringify({code:error.code,message:error.message}));return;}throw error;}
   if(url.pathname==="/v1/rooms")data={...data,rooms:data.rooms.map(room=>({...room,runtime_status:"ready"})),time_zone:"Asia/Shanghai",settings_version:1};
   res.writeHead(200,{"Content-Type":"application/json"});res.end(JSON.stringify(data));return;
  }
  if(url.pathname==="/"){res.writeHead(200,{"Content-Type":"text/html; charset=utf-8"});res.end(html);return;}
  if(url.pathname==="/favicon.ico"){res.writeHead(204);res.end();return;}
  const path=resolve(assets,url.pathname.replace(/^\/ui\//,""));assert.ok(path.startsWith(assets+sep));
  res.writeHead(200,{"Content-Type":extname(path)===".css" ? "text/css" : extname(path)===".svg" ? "image/svg+xml" : "text/javascript"});res.end(await readFile(path));
 }catch(error){errors.push(error.stack);res.writeHead(500);res.end("{}");}
});
await new Promise(done=>server.listen(0,"127.0.0.1",done));const browser=await chromium.launch({headless:true});
try{
 for(const [viewport,width,height] of [["desktop",1440,1000],["phone",390,844],["small-phone",320,740]]){
  api=gmailFixture();api.labels.push({id:"long",type:"user",name:"项目组/"+"跨团队协作与产品进展".repeat(15)});
  const context=await browser.newContext({viewport:{width,height},hasTouch:width<=640,isMobile:width<=640}),page=await context.newPage();page.setDefaultTimeout(10000);page.on("pageerror",error=>errors.push(error.stack));
  await page.goto(`http://127.0.0.1:${server.address().port}/`);await page.evaluate(async()=>{await import("/ui/tooltips.mjs");const {createApp}=await import("/ui/application.mjs");window.gmailApp=await createApp();});
  await page.waitForFunction(()=>document.getElementById("connection").textContent==="服务已连接");
  await page.evaluate(()=>document.querySelector(".member-summary").click());await page.locator("#agent-tab-inbox").click();
  const save=async()=>{
   // The button is disabled both in flight and after a successful save.
   const configured=page.waitForResponse("**/v1/platform/notifications/configure");
   await page.locator("#notification-polling-save").click();
   assert.ok((await configured).ok());
   await page.waitForFunction(()=>document.getElementById("notification-polling-save").disabled);
  };
  const open=async()=>{
   await page.evaluate(async()=>window.gmailApp.openNotificationSource(document.getElementById("room-menu-label"),"polling","gmail",{mode:"inbox",agent_id:"a",membership_id:"member-a"}));
   await page.locator("#notification-polling-channel > summary").evaluate(el=>{el.parentElement.open=true;});
   assert.equal(await page.locator("#gmail-label-filter-summary").isVisible(),true);
   await page.getByRole("button",{name:"刷新标签",exact:true}).click();await page.waitForFunction(()=>!document.getElementById("gmail-label-refresh").disabled);
   assert.equal(await page.locator("#gmail-notification-filter").getAttribute("open"),null,"refresh must not open the disclosure");
   for(const action of await page.locator("#gmail-notification-filter > summary button").all()){
    assert.equal(await action.locator("svg").isVisible(),true);
    const bounds=await action.locator("svg").boundingBox(),size=await action.getAttribute("aria-label")==="刷新标签" ? 16 : 18;assert.equal(bounds.width,size);assert.equal(bounds.height,size);
   }
   await page.mouse.move(0,0);
   await page.locator("#notification-detail").screenshot({animations:"disabled",path:resolve(output,`${viewport}-folded.png`)});
   await page.locator("#gmail-notification-filter > summary").click();await page.getByRole("button",{name:"刷新标签",exact:true}).waitFor({state:"visible"});
   await page.waitForFunction(()=>document.querySelector('.gmail-label-options input[data-label-id="other"]'));
  };
  const picker=group=>page.locator(`.gmail-label-section[data-filter-group="${group}"] .gmail-label-picker`);
  const include=()=>picker("include_any"),exclude=()=>picker("exclude_any");
  const search=()=>include().getByRole("searchbox");
  const checkbox=(group,id)=>page.locator(`input[data-filter-group="${group}"][data-label-id="${id}"]`);
  await open();
  const hoverRows=await page.locator(".gmail-notification-help > summary, #gmail-notification-filter > summary").evaluateAll(rows=>rows.map(el=>{
   const rect=el.getBoundingClientRect(),style=getComputedStyle(el),text=el.querySelector("span")?.firstChild || [...el.childNodes].find(node=>node.nodeType===Node.TEXT_NODE && node.textContent.trim()),range=document.createRange();range.selectNodeContents(text);const label=range.getBoundingClientRect();
   return {height:rect.height,width:rect.width,textCenter:(label.top+label.bottom)/2,rowCenter:(rect.top+rect.bottom)/2,paddingLeft:parseFloat(style.paddingLeft)};
  }));
  assert.equal(hoverRows.length,2);assert.equal(hoverRows[0].height,hoverRows[1].height);assert.equal(hoverRows[0].width,hoverRows[1].width);
  for(const row of hoverRows){assert.equal(row.height,width<=640 ? 44 : 36);assert.ok(Math.abs(row.textCenter-row.rowCenter)<=2,JSON.stringify(row));assert.ok(row.paddingLeft>=6);}
  if(viewport==="desktop"){
   const helpHeading=page.locator(".gmail-notification-help > summary"),filterHeading=page.locator("#gmail-notification-filter > summary");
   await helpHeading.hover({position:{x:24,y:18}});const helpColor=await helpHeading.evaluate(el=>getComputedStyle(el).backgroundColor);assert.notEqual(helpColor,"rgba(0, 0, 0, 0)");
   await page.locator("#notification-detail").screenshot({animations:"disabled",path:resolve(output,"desktop-help-hover.png")});
   await filterHeading.hover({position:{x:24,y:18}});assert.equal(await filterHeading.evaluate(el=>getComputedStyle(el).backgroundColor),helpColor);
   await page.locator("#notification-detail").screenshot({animations:"disabled",path:resolve(output,"desktop-filter-hover.png")});
   await page.locator("#gmail-label-refresh").hover();
   await page.locator(".action-tooltip").filter({hasText:"刷新标签"}).waitFor();
   assert.equal(await filterHeading.evaluate(el=>getComputedStyle(el).backgroundColor),"rgba(0, 0, 0, 0)");
   await page.locator("#notification-detail").screenshot({animations:"disabled",path:resolve(output,"desktop-refresh-hover.png")});await page.mouse.move(0,0);
  }
  assert.equal(await page.locator("#gmail-label-filter-summary").isVisible(),false,"expanded filter omits redundant summary");
  const heading=await page.locator("#gmail-notification-filter > summary").evaluate(el=>{const rect=el.getBoundingClientRect();return {top:rect.top,bottom:rect.bottom,right:rect.right,actions:[...el.querySelectorAll("button")].map(button=>{const b=button.getBoundingClientRect();return {top:b.top,bottom:b.bottom,right:b.right,width:b.width,height:b.height,title:button.title,label:button.getAttribute("aria-label"),icons:button.querySelectorAll("svg").length};})};});
  assert.deepEqual(heading.actions.map(action=>action.label),["清空过滤","刷新标签"]);for(const action of heading.actions){assert.ok(action.top>=heading.top && action.bottom<=heading.bottom+1 && action.right<=heading.right+1);assert.ok(action.width>=(width<=640 ? 44 : 36));assert.equal(action.title,"");assert.equal(action.icons,1);}
  assert.equal(await include().getAttribute("open"),null);assert.equal(await exclude().getAttribute("open"),null);
  assert.equal(await include().locator(".gmail-label-selected").isVisible(),false);assert.equal(await exclude().locator(".gmail-label-selected").isVisible(),false);
  const compact=await page.locator(".gmail-label-filter").evaluate(el=>el.getBoundingClientRect().height);
  assert.ok(compact<360,`Collapsed filters occupy ${compact}px`);
  await page.locator("#notification-detail").screenshot({animations:"disabled",path:resolve(output,`${viewport}-compact.png`)});
  await include().locator("summary").click();assert.equal(await checkbox("include_any","INBOX").count(),0);
  assert.equal(await include().locator(".gmail-label-selected").isVisible(),true);
  const selectedOrder=await include().evaluate(el=>{const selected=el.querySelector(".gmail-label-selected"),search=el.querySelector('input[type="search"]');return {inside:selected.parentElement===el,above:selected.getBoundingClientRect().bottom<=search.getBoundingClientRect().top};});assert.deepEqual(selectedOrder,{inside:true,above:true});
  await search().fill("另一个");await page.keyboard.press("Enter");assert.equal(api.calls.filter(call=>call.path.endsWith("notifications/configure")).length,0);assert.equal(await checkbox("include_any","work").isChecked(),true);
  await checkbox("include_any","other").focus();await page.keyboard.press("Space");assert.equal(await checkbox("include_any","other").isChecked(),true);
  assert.equal(await page.evaluate(()=>document.activeElement?.dataset.labelId),"other");
  await search().fill("");assert.equal(await page.locator(".gmail-label-filter img").count(),0);
  assert.ok((await page.locator(".gmail-label-filter").textContent()).includes("<img src=x onerror=alert(1)>"));
  await page.keyboard.press("Escape");assert.equal(await include().getAttribute("open"),null);
  assert.equal(await include().locator("summary").evaluate(el=>el===document.activeElement),true);
  await exclude().locator("summary").click();await checkbox("exclude_any","CATEGORY_PROMOTIONS").check();await include().locator("summary").click();
  await page.waitForFunction(()=>!document.querySelector('.gmail-label-section[data-filter-group="exclude_any"] details').open);
  // Removing a selected chip changes only that rule, then restore it via keyboard.
  await page.getByRole("button",{name:"移除只接收标签：另一个标签",exact:true}).click();assert.equal(await checkbox("include_any","other").isChecked(),false);
  await checkbox("include_any","other").focus();await page.keyboard.press("Space");
  const list=await include().locator(".gmail-label-options").evaluate(el=>({height:el.clientHeight,scroll:el.scrollHeight}));assert.ok(list.height<=224);assert.ok(list.scroll>list.height);

  const layout=await page.locator("#notification-detail").evaluate(panel=>({width:panel.clientWidth,scroll:panel.scrollWidth,filter:[...panel.querySelectorAll(".gmail-label-choice")].map(row=>({width:row.clientWidth,scroll:row.scrollWidth})),body:document.documentElement.scrollWidth,viewport:innerWidth}));
  assert.ok(layout.scroll<=layout.width+1,JSON.stringify(layout));assert.ok(layout.body<=layout.viewport+1,JSON.stringify(layout));for(const row of layout.filter)assert.ok(row.scroll<=row.width+1,JSON.stringify(row));
  await page.locator("#notification-detail").screenshot({animations:"disabled",path:resolve(output,`${viewport}-selection.png`)});
  await include().locator("summary").click();
  await save();
  assert.deepEqual(api.recordsList[0].config.label_filter,{include_any:["work","other"],exclude_any:["CATEGORY_SOCIAL","CATEGORY_PROMOTIONS"]});
  await page.locator("#close-notification").click();await open();assert.equal(await checkbox("include_any","other").isChecked(),true);
  api.labels=api.labels.filter(label=>label.id!=="CATEGORY_SOCIAL");
  await page.getByRole("button",{name:"刷新标签",exact:true}).click();await page.getByText("排除标签已失效，相关邮件可能被接收，请检查规则。",{exact:true}).waitFor();
  assert.equal(await page.locator("#gmail-notification-filter").getAttribute("open"),"","refresh must not close the disclosure");
  await page.locator("#notification-detail").screenshot({animations:"disabled",path:resolve(output,`${viewport}-unavailable.png`)});
  await page.locator("#gmail-notification-filter > summary").click();
  await page.getByRole("button",{name:"清空过滤",exact:true}).click();assert.equal(await page.locator("#gmail-notification-filter").getAttribute("open"),null,"clear must not open the disclosure");assert.equal(await page.locator("#gmail-label-filter-summary").textContent(),"全部收件箱新邮件");await save();
  assert.deepEqual(api.recordsList[0].config.label_filter,{include_any:[],exclude_any:[]});
  reports.push({viewport,width,height,compact,heading,hoverRows,layout,status:"passed",writes:api.calls.filter(call=>call.path.endsWith("notifications/configure")).map(call=>call.body)});await context.close();
 }
 for(const [viewport,width,height] of [["desktop",1440,1000],["phone",390,844]]){
  api=gmailSelectionFixture();const context=await browser.newContext({viewport:{width,height},hasTouch:width<=640,isMobile:width<=640}),page=await context.newPage();page.setDefaultTimeout(10000);page.on("pageerror",error=>errors.push(error.stack));
  await page.goto(`http://127.0.0.1:${server.address().port}/`);await page.evaluate(async()=>{const {createApp}=await import("/ui/application.mjs");window.gmailApp=await createApp();});
  if(width<=640)await page.locator(".room-choice").first().click();
  const card=page.locator(`[data-interaction-id="${api.selection.operation_id}"]`);await card.waitFor();
  const section=card.locator('.gmail-label-section[data-filter-group="exclude_any"]');await section.locator("summary").waitFor();assert.equal(await section.getByRole("button",{name:"移除排除标签：社交",exact:true}).isVisible(),false);
  await card.screenshot({animations:"disabled",path:resolve(output,`${viewport}-card-compact.png`)});
  await section.locator("summary").click();await section.getByRole("button",{name:"移除排除标签：社交",exact:true}).waitFor();const checkbox=section.locator('input[data-label-id="other"]');await checkbox.check();
  assert.equal(await checkbox.isChecked(),true);const geometry=await card.evaluate(el=>({width:el.clientWidth,scroll:el.scrollWidth}));assert.ok(geometry.scroll<=geometry.width+1,JSON.stringify(geometry));
  await card.screenshot({animations:"disabled",path:resolve(output,`${viewport}-card-selection.png`)});
  const updated=page.waitForResponse("**/v1/platforms/selection-interactions/update");
  await card.getByRole("button",{name:"保存草稿",exact:true}).click();
  assert.ok((await updated).ok());
  await page.waitForFunction(()=>document.querySelector('[data-interaction-id] button') && [...document.querySelectorAll('[data-interaction-id] button')].some(el=>el.textContent==="保存草稿" && el.disabled));
  assert.deepEqual(api.selection.draft.native.label_filter.exclude_any,["CATEGORY_SOCIAL","other"]);
  reports.push({viewport,card:true,geometry,status:"passed"});await context.close();
 }
 assert.deepEqual(errors,[]);await writeFile(resolve(output,"report.json"),JSON.stringify({status:"passed",reports,errors},null,2));console.log(JSON.stringify({status:"passed",viewports:reports.map(r=>r.viewport),output}));
}finally{await browser.close();server.closeAllConnections();await new Promise(done=>server.close(done));}
