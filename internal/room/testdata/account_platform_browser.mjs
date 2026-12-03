import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {mkdir,writeFile} from "node:fs/promises";
import {resolve} from "node:path";
const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const endpoint=process.argv[2],input=JSON.parse(process.argv[3]),errors=[],writes=[];
const browser=await chromium.launch({headless:true});
try {
 const page=await browser.newPage({viewport:{width:input.width,height:900}});page.setDefaultTimeout(12000);
 page.on("pageerror",e=>errors.push(e.message));
 page.on("response",async r=>{if(r.request().method()==="POST" && /\/v1\/(platforms\/(save|verify)|tools\/bind|platform\/notifications\/(configure|sync))$/.test(new URL(r.url()).pathname))writes.push({path:new URL(r.url()).pathname,status:r.status()});});
 await page.goto(endpoint);await page.waitForFunction(()=>document.querySelector("#connection").textContent==="服务已连接");
 const roomButton=page.locator('#room-list .room-entry[data-default-assistant="false"] .room-choice').first();
 await roomButton.click();
 await page.locator(`.member-summary[data-activity-member="${input.members[0].membership_id}"]`).waitFor({state:"attached"});
 if(input.width<640){
  await page.locator("#mobile-back-to-rooms").click();await page.locator("#mobile-tab-profile").click();await page.locator("#profile-platforms").click();
 }else{
  if(!await page.locator("#user-menu-toggle").isVisible())await page.locator("#toggle-rooms").click();
  await page.locator("#user-menu-toggle").click();await page.locator("#open-settings").click();await page.locator("#settings-tab-platforms").click();
 }
 for(const account of ["alice","bob"]){
  await page.locator("#connection-new").click();
  assert.deepEqual(await page.locator("#connection-provider option").evaluateAll(nodes=>nodes.map(n=>n.value)),["controlled"]);
  await page.locator("#connection-name").fill(account);await page.locator("#connection-url").fill("https://accounts.invalid");await page.locator("#connection-profile-reference").fill(account);
  assert.equal(await page.locator("#onboarding-options").isVisible(),false);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  if(input.output && account==="alice"){await mkdir(input.output,{recursive:true});await page.screenshot({path:resolve(input.output,`connection-${input.width}.png`),animations:"disabled"});}
  const saved=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith("/v1/platforms/verify") && r.request().method()==="POST");
  await page.locator("#connection-save").click();assert.equal((await saved).status(),200);
  await page.locator("#connection-form").waitFor({state:"hidden"});
 }
 const connections=await page.locator("#platforms-list .connection-row").count();assert.equal(connections,2);
 await page.locator("#close-settings").click();
 if(input.width<640){await page.locator("#mobile-tab-messages").click();await roomButton.click();}
 for(const [i,account] of ["alice","bob"].entries()){
  if(await page.locator("#activity-dialog").isVisible()){await page.locator("#close-activity").click();await page.locator("#activity-dialog").waitFor({state:"hidden"});}
  const member=page.locator(`.member-summary[data-activity-member="${input.members[i].membership_id}"]`);
  if(await page.locator("#member-rail").getAttribute("aria-hidden")==="true"){await page.locator("#room-menu-label").click();await page.locator("#conversation-open-details").click();}
  await member.waitFor({state:"visible"});
  await member.click();
  await page.locator("#agent-tab-platforms").click();
  if(!await page.locator("#member-notification-add-picker").isVisible())await page.locator("#member-notification-add-toggle").click();
  const option=page.locator("#member-notification-add-options .member-platform-add-option").filter({has:page.locator("strong",{hasText:account})});
  if(input.width>640)await option.hover();
  const bound=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith("/v1/tools/bind") && r.request().method()==="POST");
  await option.locator('[data-action="add"]').click();assert.equal((await bound).status(),200);
  await page.locator("#member-notification-add-picker").waitFor({state:"hidden"});
  await page.waitForFunction(()=>document.querySelectorAll("#member-notification-platforms input[role=switch]:checked").length===1);
  assert.equal(await page.locator("#member-notification-platforms input[role=switch]:checked").count(),1);
  if(input.notifications){
   await page.locator("#member-notification-platforms .notification-source").click();
   await page.locator("#notification-polling").waitFor({state:"visible"});
   for(const enabled of [true,false,true]){
    await page.locator("#notification-polling-enabled").setChecked(enabled);
    await page.locator("#notification-polling-interval").fill("7");
    const configured=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith("/v1/platform/notifications/configure") && r.request().method()==="POST");
    await page.locator("#notification-polling-save").click();assert.equal((await configured).status(),200);
    await page.locator("#notification-polling-save").waitFor({state:"visible"});
    await page.waitForFunction(()=>!document.querySelector("#notification-polling-save").disabled);
   }
   const synced=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith("/v1/platform/notifications/sync") && r.request().method()==="POST");
   await page.locator("#notification-polling-sync").click();assert.equal((await synced).status(),200);
   await page.waitForFunction(()=>!document.querySelector("#notification-polling-save").disabled);
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
   if(input.output)await page.screenshot({path:resolve(input.output,`notification-${input.width}-${account}.png`),animations:"disabled"});
   await page.locator("#close-notification").click();await page.locator("#notification-polling").waitFor({state:"detached"});
  }

 }
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 assert.equal(await page.locator("#connection-profile-reference").count(),0);
 assert.deepEqual(errors,[]);assert.equal(writes.length,input.notifications ? 14 : 6);assert.ok(writes.every(w=>w.status===200));
 if(input.output){await mkdir(input.output,{recursive:true});await page.screenshot({path:resolve(input.output,`account-${input.width}.png`),animations:"disabled"});await writeFile(resolve(input.output,`browser-${input.width}.json`),JSON.stringify({width:input.width,connections,writes,errors,passed:true},null,2)+"\n");}
 console.log(JSON.stringify({width:input.width,connections,writes,errors,passed:true}));
}finally{await browser.close();}
