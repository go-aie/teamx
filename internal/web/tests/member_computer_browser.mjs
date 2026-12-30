// Explicit member-settings browser acceptance; HTTP backend is controlled.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve,extname} from "node:path";
import {fileURLToPath} from "node:url";
const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const assets=fileURLToPath(new URL("../assets/",import.meta.url));
const output=resolve(process.argv[2] || ".local/member-computer-browser");await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
let data={computer_enabled:false,computer_settings_version:0,global_enabled:false,status:"completed"};
const writes=[],errors=[];
const server=createServer(async(req,res)=>{
 try{
  if(req.url==="/v1/computer/local"){
    let raw="";for await(const c of req)raw+=c;
    const body=JSON.parse(raw);
    assert.equal(body.installation_id,"isolated");assert.equal(body.service_epoch,"member-browser");
    if(body.action==="permissions"){res.end(JSON.stringify({accessibility:true,screen_recording:true}));return;}
    if(body.action==="stop"){
      assert.equal(body.expected_version,1);
      data.local={...data.local,available:false,reason:"stopped"};
      res.end(JSON.stringify(data.local));return;
    }
    if(body.action==="recover"){
      assert.equal(body.expected_version,1);
      data.local={...data.local,available:true,reason:"",outcome_unknown:false};
      res.end(JSON.stringify(data.local));return;
    }
    if(body.action==="install_browser"||body.action==="enable_browser"){
      assert.equal(body.expected_version,2);
      data.local={...data.local,browser_installed:true,...(body.action==="enable_browser"?{version:3,enabled:true,browser_only:true}:{})};
      res.end(JSON.stringify(data.local));return;
    }
    assert.equal(body.action,"enable");
    data.local={...data.local,enabled:true,available:true,browser_only:false,version:data.local.version===3?4:1};
    res.end(JSON.stringify(data.local));return;
  }
  if(req.url.startsWith("/v1/members/computer")){
   res.setHeader("Content-Type","application/json");
   if(req.method==="GET"){res.end(JSON.stringify(data));return;}
   let raw="";for await(const c of req)raw+=c;const body=JSON.parse(raw);
   assert.equal(body.membership_id,"member-A");assert.equal(body.service_epoch,"member-browser");if(body.target==="local"){
     if(body.access==="full") {
       assert.equal(body.expected_version,4);assert.equal(body.expected_grant_version,4);
       assert.equal(data.local.browser_only,false);writes.push(body);
       data={...data,target:"local",access:"full",computer_settings_version:5,local:{...data.local,reason:"",pending:false}};
       res.end("{}");return;
     }
     if(body.access==="browser"){
       assert.equal(body.expected_version,3);
       assert.equal(body.expected_grant_version,3);
       assert.equal(body.device_id,"mac");
       writes.push(body);
       data={...data,target:"local",access:"browser",computer_settings_version:4,local:{...data.local,reason:"browser_confirming"}};
       res.end("{}");return;
     }
     assert.equal(body.expected_version,1);assert.equal(body.device_id,"mac");assert.equal(body.enabled,false);
     writes.push(body);
     data={...data,target:"local",computer_enabled:false,computer_settings_version:2,local:{...data.local,reason:"confirming",pending:true}};
     res.end("{}");return;
   }
   if(body.target==="off"){
     assert.equal(body.expected_version,2);res.statusCode=409;res.end("{}");return;
   }
   assert.equal(body.expected_version,0);assert.match(body.operation_id,/^[a-f0-9]{32}$/);writes.push(body);
   data={...data,computer_enabled:true,computer_settings_version:1,status:"applying",operation_id:body.operation_id};
   res.end("{");return;
  }
  if(req.url==="/"){res.setHeader("Content-Type","text/html; charset=utf-8");res.end(html);return;}
  const path=resolve(assets,decodeURIComponent(req.url.split("?")[0]).replace(/^\/ui\//,""));if(!path.startsWith(assets))throw Error("outside assets");
  res.setHeader("Content-Type",extname(path)===".css"?"text/css":extname(path)===".svg"?"image/svg+xml":"text/javascript");res.end(await readFile(path));
 }catch{res.statusCode=404;res.end();}
});
await new Promise(done=>server.listen(0,"127.0.0.1",done));
const browser=await chromium.launch({headless:true});
try{
 const page=await browser.newPage({viewport:{width:1100,height:900}});page.setDefaultTimeout(6000);page.on("pageerror",e=>errors.push(e.message));
 await page.goto(`http://127.0.0.1:${server.address().port}/`);
 await page.evaluate(()=>{
  document.querySelector("#app-loading").hidden=true;
  document.querySelector("#member-rail").hidden=true;
  document.querySelector("#workspace").inert=false;
  document.querySelector("#workspace").removeAttribute("aria-busy");
  document.querySelector("#browser-confirmation").hidden=false;
 });
 await page.evaluate(async()=>{
  const {createBrowserRetry}=await import("/ui/features/local-computer.mjs");
  const {roomEventDisplayText}=await import("/ui/room-events.mjs");
  const element=document.createElement("div");
  element.className="room-event";
  element.textContent=roomEventDisplayText({type:"event",event:{event_type:"browser_authorization_closed"}});
  document.querySelector("#messages").append(element);
  createBrowserRetry(document,()=>({element,seq:2,available:true}),async()=>{})();
 });
 const retry=page.locator("#messages .room-event");
 const notice=page.locator("#browser-confirmation");
 await notice.locator("img").evaluate(img=>img.decode());
 for(const width of [1100,390]){
  await page.setViewportSize({width,height:844});
  await retry.screenshot({path:resolve(output,"retry-"+width+".png")});
  assert.ok(await retry.evaluate(el=>el.scrollWidth<=el.clientWidth && el.getBoundingClientRect().right<=innerWidth));
  const help=notice.locator("summary");
  await notice.screenshot({path:resolve(output,"notice-"+width+".png")});
  await help.click();
  assert.match(await notice.innerText(),/拼图图标/);
  assert.ok(await notice.evaluate(el=>el.scrollWidth<=el.clientWidth && el.getBoundingClientRect().right<=innerWidth));
  await help.press("Enter");
  assert.doesNotMatch(await notice.innerText(),/拼图图标/);
 }
 await retry.getByRole("button",{name:"重新申请授权"}).click();
 await retry.locator("button").waitFor({state:"hidden"});
 assert.equal(await retry.getByRole("button").count(),0);
 await page.setViewportSize({width:1100,height:900});
 await page.reload();
 await page.evaluate(async()=>{
  const {createMemberComputer}=await import("/ui/features/member-computer.mjs");
  const request=async(path,body)=>{const res=await fetch(path,body?{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(body)}:{});if(!res.ok)throw Object.assign(Error("HTTP "+res.status),{code:"conflict"});return res.json();};
  const $=id=>document.getElementById(id);
  // Reload restores the loading overlay and the collapsed rail. Open the member
  // inspector in its normal layout so the phone breakpoint keeps it visible.
  $("app-loading").hidden=true;$("workspace").inert=false;$("workspace").removeAttribute("aria-busy");
  $("workspace").classList.remove("members-collapsed");$("member-list-view").hidden=true;
  $("activity-dialog").show();$("agent-controls").hidden=false;
  $("activity-footer").hidden=true;$("member-model-progress").hidden=true;
  $("member-model").hidden=false;$("member-model-summary").textContent="deepseek-v4.1-flash-1017";$("member-reasoning-summary").textContent="推理关闭";
  $("member-directory").hidden=false;$("member-directory-summary").textContent="默认目录";
  $("agent-profile-name").textContent="测试助理";
  const identity={room_id:"room-A",room_instance:"instance-A",agent_id:"A",membership_id:"member-A",epoch:"member-browser"};
  window.memberComputerUI=createMemberComputer({env:{request,window},runtime:{$,state:{operator:"owner"}},current:()=>true});
  window.memberComputerUI.mount();window.memberComputerUI.open(identity);
 });
 await page.locator("#member-computer").waitFor({state:"visible"});
 const trigger=page.locator("#member-target"),summary=page.locator("#member-target-summary");
 assert.equal(await summary.textContent(),"未启用");
 assert.equal(await page.locator("#member-target-save").isVisible(),false);
 await trigger.locator(".member-model-label").click();
 assert.equal(await page.locator("#member-local-option").isVisible(),false);
 await page.keyboard.press("ArrowDown");await page.keyboard.press("Enter");
 assert.equal(await summary.textContent(),"Agent 的电脑");
 await page.locator("#member-target-cancel").click();
 assert.equal(await summary.textContent(),"未启用");
 assert.equal(writes.length,0);
 await trigger.click();await page.locator("#member-aio-option").click();
 await page.locator("#member-target-save").click();
 await page.getByText("正在应用电脑设置…").waitFor();assert.equal(writes.length,1);
 assert.equal(await trigger.isDisabled(),true);
 data={...data,status:"completed",operation_id:undefined};await page.evaluate(()=>window.memberComputerUI.refresh());
 await page.getByText("等待全局电脑连接启用").waitFor();
 assert.equal(await summary.textContent(),"Agent 的电脑");assert.equal(await trigger.isDisabled(),false);
 data={...data,target:"aio",installation_id:"isolated",local:{enabled:false,version:0,name:"测试 Mac"}};
 await page.evaluate(()=>window.memberComputerUI.refresh());
 await trigger.click();
 await page.screenshot({path:resolve(output,"picker.png"),animations:"disabled"});
 await page.locator("#member-local-enable").click();
 await page.getByText("启用本机访问",{exact:true}).click();
 await page.locator("#mac-authorization").waitFor({state:"hidden"});
 assert.equal(await summary.textContent(),"我的 Mac");
 assert.equal(writes.length,1);
 await page.locator("#member-target-save").click();
 await page.locator("#member-computer-status").getByText(/等待在 Mac 上确认/).waitFor();
 assert.equal(writes.length,2);
 assert.equal(await page.locator("#member-local-stop").isVisible(),true);
 assert.equal(await page.locator("#member-target .target-icon").isVisible(),true);
 data.local={...data.local,reason:"recovery_required",available:false,pending:false,outcome_unknown:true};
 await page.evaluate(()=>window.memberComputerUI.refresh());
 await page.getByText(/上次操作结果未知/).waitFor();
 await page.screenshot({path:resolve(output,"desktop.png"),animations:"disabled"});
 await page.setViewportSize({width:390,height:844});
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await page.screenshot({path:resolve(output,"mobile.png"),animations:"disabled"});assert.deepEqual(errors,[]);
 await trigger.click();
 const menu=await page.locator("#member-target-menu").boundingBox();
 assert.ok(menu.x>=0 && menu.x+menu.width<=390 && menu.y>=0 && menu.y+menu.height<=844);
 await page.keyboard.press("Escape");
 await page.locator("#member-local-recover").click();
 await page.locator("#member-computer-alert").waitFor({state:"hidden"});
 assert.equal(writes.length,2);
 assert.equal(await page.locator("#member-computer-status").isVisible(),false);
 assert.equal(await page.locator("#member-target-save").isVisible(),false);
 await page.screenshot({path:resolve(output,"ready.png"),animations:"disabled"});
 await page.locator("#member-local-stop").click();
 await page.getByText("本机访问已停止。").waitFor();
 assert.equal(await page.locator("#member-local-stop").isVisible(),false);
 await page.locator("#member-local-recover").click();
 await page.locator("#member-computer-alert").waitFor({state:"hidden"});
 await trigger.click();await page.locator("#member-off-option").click();
 assert.equal(await page.locator("#member-local-stop").isVisible(),true);
 await page.screenshot({path:resolve(output,"switch.png"),animations:"disabled"});
 await page.locator("#member-target-save").click();
 await page.locator("#member-computer-status").getByText(/设置已变化/).waitFor();
 assert.equal(await summary.textContent(),"我的 Mac");
 data={...data,target:"off",computer_settings_version:3,local:{version:2,browser:true,browser_store:true,combined:false,enabled:false,name:"测试 Mac"}};
 await page.evaluate(()=>window.memberComputerUI.refresh(true));
 await trigger.click();
 assert.equal(await page.locator("#member-full-option").isVisible(),false);
 assert.equal(await page.locator("#member-local-option").isVisible(),true);
 await page.locator("#member-browser-option").click();
 assert.equal(await page.locator("#member-target-save").isDisabled(),true);
 await page.locator("#member-browser-install").click();
 await page.locator("#member-browser-state").getByText(/退出并重新打开 Chrome/).waitFor();
 assert.equal(await page.locator("#member-target-save").isDisabled(),true);
 data.local.browser_connected=true;
 await page.getByText("启用仅浏览器并切换",{exact:true}).click();
 await page.getByText(/等待浏览器授权/).waitFor();
 assert.equal(await summary.textContent(),"我的 Mac · 仅浏览器");
 assert.equal(await page.locator("#member-local-stop").isVisible(),true);
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 assert.equal(writes.length,3);
 assert.deepEqual(errors,[]);
 await page.screenshot({path:resolve(output,"browser.png"),animations:"disabled"});
 data.local={...data.local,combined:true};await page.evaluate(()=>window.memberComputerUI.refresh(true));
 await trigger.click();
 assert.equal(await page.locator("#member-local-option").isVisible(),false);
 await page.locator("#member-full-option").click();
 await page.getByText("启用本机访问",{exact:true}).click();
 await page.locator("#mac-authorization").waitFor({state:"hidden"});
 assert.equal(await summary.textContent(),"我的 Mac · 完整电脑");
 await page.locator("#member-target-save").click();
 await page.locator("#member-target-actions").waitFor({state:"hidden"});
 assert.equal(writes.length,4);
 assert.equal(writes[3].access,"full");
 assert.equal(await page.locator("#member-local-stop").isVisible(),true);
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 assert.deepEqual(errors,[]);
 await page.screenshot({path:resolve(output,"combined.png"),animations:"disabled"});
 await writeFile(resolve(output,"report.json"),JSON.stringify({passed:true,stop_and_recovery:true,keyboard_and_cancel:true,local_target_and_conflict:true,production_markup:true,real_chromium:true,backend:"controlled HTTP",viewport:["1100x900","390x844"],lost_receipt_reconciled:true,preference_preserved_when_global_disabled:true,writes:writes.length},null,2));
}finally{await browser.close();await new Promise(done=>server.close(done));}
