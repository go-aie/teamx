// Explicit browser/component acceptance with production markup, CSS and module.
// The HTTP settings backend below is a fixture, independent of real AIO proof.
import assert from "node:assert/strict";
import {createServer} from "node:http";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve,extname} from "node:path";
import {fileURLToPath} from "node:url";
const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const assets=fileURLToPath(new URL("../assets/",import.meta.url));
const output=resolve(process.argv[2] || ".local/computer-settings-browser");await mkdir(output,{recursive:true});
const html=(await readFile(resolve(assets,"index.html"),"utf8")).replace('<script type="module" src="/ui/app.js"></script>',"");
let data={local:{name:"测试 Mac",browser:true,enabled:false,version:0,reason:"disabled"},service_epoch:"browser-test",installation_id:"isolated",enabled:false,provider:"aio",endpoint:"",max_screens:2,version:1,has_credential:false,status:"disabled",operations:[],enabled_members:0,running_screens:0};
const writes=[],errors=[],requests=[];
let holdPrompt, releaseRecovery;
let permissions={accessibility:false,screen_recording:false};
const server=createServer(async(req,res)=>{
 try {
  if(req.url.startsWith("/v1/computer")){
   res.setHeader("Content-Type","application/json");
   if(req.url==="/v1/computer"){res.end(JSON.stringify(data));return;}
   if(req.url==="/v1/computer/local"){
     let raw=""; for await(const chunk of req) raw+=chunk;
     const body=JSON.parse(raw);
     assert.equal(body.expected_version,data.local.version);
     assert.equal(body.installation_id,"isolated");
     assert.equal(body.caller.id,"owner");
     assert.equal(body.service_epoch,"browser-test");
     if(body.action==="permissions"){res.end(JSON.stringify(permissions));return;}
     if(body.action.startsWith("request_")){
       requests.push(body.action);
       if(holdPrompt) await holdPrompt;
       permissions[body.action.slice(8)]=true;
       res.end(JSON.stringify(permissions));return;
     }
     if(body.action.startsWith("browser_duration_")){
       data.local.browser_duration=body.action.slice("browser_duration_".length);
       res.end(JSON.stringify(data.local));return;
     }
     if(body.action==="install_browser"){
       data.local.browser_installed=true;
       res.end(JSON.stringify(data.local));return;
     }
     if(body.action==="recover")await new Promise(resolve=>{releaseRecovery=resolve;});
     const enabled=body.action!=="disable";
     data.local={...data.local,enabled,version:data.local.version+1,available:enabled,reason:!enabled?"disabled":body.action==="stop"?"stopped":""};
     res.end(JSON.stringify(data.local));return;
   }
   if(req.url==="/v1/computer/validate"){res.end(JSON.stringify({running_screens:0}));return;}
   if(req.url==="/v1/computer/check"){
    let raw="";for await(const chunk of req)raw+=chunk;const body=JSON.parse(raw);
    assert.equal(body.runtime_mode,"docker");assert.equal(body.endpoint,"");assert.equal(body.credential,"");assert.equal(body.credential_action,"keep");
    res.end(JSON.stringify({emulated:true,architecture:"aarch64"}));return;
   }
   let raw="";for await(const chunk of req)raw+=chunk;
   const body=JSON.parse(raw);writes.push({id:body.request_id,enabled:body.enabled});
   assert.equal(body.provider,"aio");assert.equal(body.credential_action,"replace");assert.equal(body.expected_version,data.version);
   data={...data,enabled:body.enabled,endpoint:body.endpoint,version:data.version+1,has_credential:true,status:"ready",operations:[{id:body.request_id,status:"completed",stage:"done",message:"已保存并应用。"}]};
   // Simulate lost save receipt. The browser must query local operation state.
   res.end("{");return;
  }
  if(req.url==="/"){res.setHeader("Content-Type","text/html; charset=utf-8");res.end(html);return;}
  const path=resolve(assets,decodeURIComponent(req.url.split("?")[0]).replace(/^\/ui\//,""));
  if(!path.startsWith(assets))throw Error("outside assets");
  res.setHeader("Content-Type",extname(path)===".css"?"text/css":"text/javascript");res.end(await readFile(path));
 }catch{res.statusCode=404;res.end();}
});
await new Promise(done=>server.listen(0,"127.0.0.1",done));
const browser=await chromium.launch({headless:true});
try{
 const page=await browser.newPage({viewport:{width:1100,height:900}});
 page.on("pageerror",error=>errors.push(error.message));
 await page.goto(`http://127.0.0.1:${server.address().port}/`);
 await page.evaluate(async()=>{
  document.querySelector("main").hidden=true;
  for(const panel of document.querySelectorAll('#settings-panels > [role="tabpanel"]'))panel.hidden=panel.id!=="computer-settings";
  for(const tab of document.querySelectorAll('#settings-navigation [role="tab"]'))tab.setAttribute("aria-selected",String(tab.id==="settings-tab-computer"));
  const {createComputerSettings}=await import("/ui/features/computer-settings.mjs");
  const request=async(path,body)=>{
   const response=await fetch(path,body?{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(body)}:{});
   if(!response.ok)throw Error("HTTP "+response.status);return response.json();
  };
  const ui=createComputerSettings({env:{request,setTimeout,clearTimeout,crypto},runtime:{$:id=>document.getElementById(id),state:{managed:true,catalog:{service_epoch:"browser-test"},operator:"owner"},storage:localStorage}});
  window.settingsUI=ui;
  document.getElementById("settings-dialog").showModal();ui.mount();await ui.load();
 });
 assert.equal(await page.locator("#computer-form").isVisible(),false);
 assert.equal(await page.locator("#mac-options").isVisible(),false);
 await page.screenshot({path:resolve(output,"overview.png")});
 await page.setViewportSize({width:390,height:844});
 await page.screenshot({path:resolve(output,"overview-mobile.png")});
 await page.locator("#mac-manage").click();
 assert.equal(await page.locator("#computer-manage").isVisible(),false);
 await page.locator("#mac-enable").click();
 await page.locator("#mac-authorization").getByText(/发送给模型/).waitFor();
 assert.equal(data.local.version,0);
 await page.getByText("授权并启用",{exact:true}).waitFor();
 await page.locator("#mac-authorization").evaluate(el=>Promise.all(el.getAnimations().map(a=>a.finished)));
 await page.screenshot({path:resolve(output,"authorize-mobile.png")});
 await page.locator("#mac-auth-cancel").click();
 assert.deepEqual(requests,[]);
 assert.equal(await page.locator("#mac-permissions").isVisible(),false);
 await page.locator("#mac-back").click();
 await page.setViewportSize({width:1100,height:900});
 await page.locator("#computer-manage").click();
 await page.locator("#computer-credential").fill("discard-me");
 await page.locator("#computer-enabled").check();
 await page.locator("#computer-cancel").click();
 await page.locator("#computer-manage").click();
 assert.equal(await page.locator("#computer-credential").inputValue(),"");
 assert.equal(await page.locator("#computer-enabled").isChecked(),false);
 await page.locator("#computer-enabled").check();await page.locator("#computer-endpoint").fill("http://127.0.0.1:18090");
 await page.locator("#computer-credential").fill("temporary-browser-acceptance-credential");
 await page.locator("#computer-test").click();await page.getByText("连接核验通过，当前运行 0 个屏幕。").waitFor();
 assert.equal(writes.length,0);
 await page.locator("#computer-save").click();await page.getByText("已完成：已保存并应用。").waitFor();
 assert.equal(writes.length,1);assert.equal(await page.locator("#computer-credential").inputValue(),"");
 await page.locator("#settings-panels").evaluate(el=>el.scrollTop=0);
 await page.screenshot({path:resolve(output,"desktop.png"),animations:"disabled"});
 await page.setViewportSize({width:390,height:844});
 await page.locator("#computer-refresh").click();await page.locator("#settings-panels").evaluate(el=>el.scrollTop=0);
 const box=await page.locator("#settings-dialog").boundingBox();assert.ok(box.x>=0 && box.x+box.width<=390);
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await page.screenshot({path:resolve(output,"mobile.png"),animations:"disabled"});
 await page.locator("#computer-runtime-mode").selectOption("docker");
 assert.equal(await page.locator("#computer-manual-fields").isVisible(),false);
 await page.locator("#computer-test").click();await page.getByText("Docker 环境可用，amd64 镜像将使用架构模拟，启动后继续核验。").waitFor();
 assert.equal(writes.length,1);assert.equal(await page.locator("#computer-credential").inputValue(),"");
 await page.locator("#settings-panels").evaluate(el=>el.scrollTop=0);await page.screenshot({path:resolve(output,"managed-mobile.png"),animations:"disabled"});
 await page.setViewportSize({width:1100,height:900});await page.screenshot({path:resolve(output,"managed-desktop.png"),animations:"disabled"});
 await page.locator("#computer-back").click();
 assert.equal(await page.evaluate(()=>document.activeElement.id),"computer-manage");
 await page.locator("#mac-manage").click();
 await page.locator("#mac-enable").click();
 await page.locator("#mac-auth-confirm").click();
 await page.locator("#mac-stop").waitFor({state:"visible"});
 assert.equal(await page.locator("#mac-options").isVisible(),true);
 assert.deepEqual(requests,["request_accessibility","request_screen_recording"]);
 assert.equal(await page.locator("#mac-access").getByText("在访达中显示").count(),0);

 await page.getByRole("button",{name:"安装 Chrome 扩展"}).click();
 await page.getByRole("button",{name:"打开扩展页"}).waitFor();
 await page.locator("#mac-browser-state").getByText(/访达选中的 extension 文件夹拖入扩展页/).waitFor();
 await page.setViewportSize({width:390,height:844});
 await page.locator("#mac-browser").scrollIntoViewIfNeeded();
 await page.locator("#mac-browser").screenshot({path:resolve(output,"browser-setup.png")});
 await page.setViewportSize({width:1100,height:900});
 const fallback = page.locator("#mac-browser-state details");
 assert.equal(await fallback.evaluate(el=>el.open),false);
 await fallback.locator("summary").click();
 await fallback.getByText(/启用或重新加载/).waitFor();
 data.local.browser_update=true;
 await page.getByRole("button",{name:"更新 Chrome 扩展"}).waitFor();
 data.local.browser_update=false;
 data.local.browser_reload=true;
 await page.getByRole("button",{name:"打开扩展页"}).waitFor();
 await page.locator("#mac-browser-state").getByText(/请在扩展页重新加载/).waitFor();
 data.local.browser_reload=false;
 data.local.browser_connected=true;
 await page.locator("#mac-browser-connection").getByText(/已连接/).waitFor();
 assert.equal(await page.locator("#mac-browser-state").isVisible(),false);
 const duration=page.locator("#mac-browser-duration");
 assert.equal(await duration.inputValue(),"30");
 assert.equal(await duration.evaluate(el=>el.matches("select.field-control")),true);
 if(await page.evaluate(()=>CSS.supports("appearance","base-select"))){
   await page.setViewportSize({width:390,height:844});
   await duration.click();
   await page.locator("#mac-browser-duration:open").waitFor();
   assert.equal(await duration.evaluate(el=>getComputedStyle(el).appearance),"base-select");
   await page.screenshot({path:resolve(output,"browser-duration-mobile.png"),animations:"disabled"});
   await page.keyboard.press("Escape");
   await page.setViewportSize({width:1100,height:900});
 }
 for(const option of ["turn","120","30"]){
   await duration.selectOption(option);
   await page.waitForFunction(()=>!document.querySelector("#mac-browser-duration").disabled);
   assert.equal(data.local.browser_duration,option);
 }
 assert.equal(await page.locator("#mac-install_browser").isVisible(),false);
 await page.locator("#mac-back").click();
 permissions.screen_recording=false;
 await page.locator("#mac-manage").click();
 await page.locator("#mac-status").getByText(/桌面权限不足/).waitFor();
 await page.locator("#mac-reauthorize").click();
 await page.locator("#mac-auth-confirm").click();
 await page.locator("#mac-check-screen_recording").getByText("已授权",{exact:true}).waitFor();
 assert.equal(data.local.version,1);
 assert.equal(await page.locator("#mac-reauthorize").isVisible(),false);
 assert.deepEqual(requests,["request_accessibility","request_screen_recording","request_screen_recording"]);
 requests.length=0;
 assert.equal(await page.locator("#mac-install_browser").isVisible(),false);
 await page.screenshot({path:resolve(output,"mac-detail.png"),animations:"disabled"});
 await page.locator("#mac-back").click();
 assert.equal(await page.locator("#mac-stop").isVisible(),false);
 await page.screenshot({path:resolve(output,"mac-ready.png"),animations:"disabled"});
 await page.setViewportSize({width:390,height:844});
 await page.locator("#settings-panels").evaluate(el=>el.scrollTop=0);
 await page.screenshot({path:resolve(output,"mac-ready-mobile.png"),animations:"disabled"});
 const rowHeight=async()=> (await page.locator("#mac-access").boundingBox()).height;
 const idleHeight=await rowHeight();
 data.local={...data.local,available:false,reason:"busy"};
 await page.locator("#mac-stop").waitFor({timeout:6000});
 assert.equal(await rowHeight(),idleHeight);
 await page.screenshot({path:resolve(output,"mac-running-mobile.png"),animations:"disabled"});
 await page.setViewportSize({width:1100,height:900});
 await page.screenshot({path:resolve(output,"mac-running.png"),animations:"disabled"});
 await page.locator("#mac-manage .navigation-icon").click();
 await page.locator("#mac-back").click();
 await page.setViewportSize({width:390,height:844});
 await page.locator("#mac-stop").click();
 await page.locator("#mac-recover").waitFor();
 assert.equal(await rowHeight(),idleHeight);
 assert.equal(await page.locator("#mac-detail").isVisible(),false);
 await page.screenshot({path:resolve(output,"mac-stopped-mobile.png"),animations:"disabled"});
 await page.locator("#mac-manage .navigation-icon").click();
 await page.getByRole("button",{name:"在 Mac 上核对并恢复"}).waitFor();
 assert.equal(await page.locator("#mac-access").evaluate(el=>el.scrollWidth<=el.clientWidth),true);
 await page.screenshot({path:resolve(output,"mac-recovery-detail-mobile.png"),animations:"disabled"});
 await page.locator("#mac-back").click();
 await page.locator("#mac-recover").click();
 await page.locator("#mac-state").getByText("恢复中").waitFor();
 await page.evaluate(()=>window.settingsUI.load({fillForm:false}));
 releaseRecovery();
 await page.locator("#mac-state").getByText("已启用").waitFor();
 await page.locator("#mac-manage").click();
 assert.equal(await page.locator("#mac-feedback").textContent(),"");
 await page.setViewportSize({width:390,height:844});
 await page.locator("#mac-check-screen_recording").getByText("已授权",{exact:true}).waitFor();
 await page.screenshot({path:resolve(output,"mac-detail-mobile.png"),animations:"disabled"});
 await page.locator("#mac-toggle").click();
 await page.locator("#mac-status").getByText(/访问已关闭/).waitFor();
 assert.equal(data.local.version,4);
 // A late response after cancellation cannot continue or close a new dialog.
 permissions={accessibility:true,screen_recording:false};
 let release;
 holdPrompt=new Promise(resolve=>{release=resolve;});
 await page.locator("#mac-enable").click();
 await page.locator("#mac-auth-confirm").click();

 await page.locator("#mac-auth-status").getByText(/请在目标 Mac 上开启/).waitFor();
 assert.equal(await page.locator("#mac-auth-help").isVisible(),false);
 await page.locator("#mac-auth-cancel").click();
 await page.locator("#mac-enable").click();
 await page.getByText("授权并启用",{exact:true}).waitFor();
 const late=page.waitForResponse(r=>r.request().postDataJSON()?.action==="request_screen_recording");
 release();await late;
 assert.deepEqual(requests,["request_screen_recording"]);
 assert.equal(data.local.version,4);
 await page.locator("#mac-auth-cancel").click();
 assert.equal(writes.length,1);
 await page.locator("#mac-back").click();
 data.local={...data.local,enabled:true,browser_only:true,reason:"browser_waiting"};
 await page.evaluate(()=>window.settingsUI.load());
 await page.locator("#mac-manage").click();
 assert.equal(await page.locator("#mac-permissions").isVisible(),false);
 await page.locator("#mac-back").click();
 delete data.local;
 data.message="无法连接本机 Docker，请启动 Docker 并检查 TeamX 服务账号权限。";
 data.status="recovering";
 await page.locator("#computer-manage").click();
 await page.locator("#computer-refresh").click();
 await page.locator("#computer-status").getByText(/无法连接/).waitFor();
 await page.locator("#computer-cancel").click();
 assert.equal(await page.locator("#mac-access").isVisible(),false);
 assert.equal(await page.locator("#computer-manage").isVisible(),true);
 assert.deepEqual(errors,[]);
 await writeFile(resolve(output,"report.json"),JSON.stringify({passed:true,backend:"HTTP fixture; no Docker",checks:["local enable, stop, recover, revoke","production settings component and styles","default disabled","explicit test does not save","lost save receipt recovered without replay","management key cleared","managed mode hides connection fields","read-only environment check sends no address or key","emulation condition displayed","desktop and 390px viewport fit"],writes:writes.length},null,2));
}finally{await browser.close();await new Promise(done=>server.close(done));}
