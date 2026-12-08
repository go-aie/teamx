// Actual TeamX server, production page and shared Gmail editor in Chromium.
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {mkdir,writeFile} from "node:fs/promises";
import {resolve} from "node:path";
const {chromium}=createRequire(new URL("../../../packaging/verifier/package.json",import.meta.url))("playwright");
const [endpoint,raw,out]=process.argv.slice(2),input=JSON.parse(raw),output=resolve(out);await mkdir(output,{recursive:true});
const errors=[],reports=[],browser=await chromium.launch({headless:true});
try{
 const context=await browser.newContext({viewport:{width:1440,height:1000}}),page=await context.newPage();page.setDefaultTimeout(15000);page.on("pageerror",e=>errors.push(e.message));
 await context.addInitScript(({room_id,room_instance})=>sessionStorage.setItem("teamx.selected-room",JSON.stringify({room_id,room_instance})),input);
 await page.goto(endpoint);const card=page.locator(`[data-interaction-id="${input.operation_id}"]`);await card.waitFor();
 if(!input.verify){
  const choose=()=>card.locator(`input[data-label-id="${input.choose_id}"][data-filter-group="exclude_any"]`);
  await card.locator('.gmail-label-section[data-filter-group="exclude_any"] summary').click();await choose().waitFor();if(await card.getByRole("button",{name:"清空过滤",exact:true}).isEnabled())await card.getByRole("button",{name:"清空过滤",exact:true}).click();await choose().focus();await page.keyboard.press("Space");assert.equal(await choose().isChecked(),true);
  const saved=page.waitForResponse(r=>r.url().endsWith("/selection-interactions/update"));await card.getByRole("button",{name:"保存草稿",exact:true}).click();assert.equal((await saved).status(),200);await page.reload();await card.locator('.gmail-label-section[data-filter-group="exclude_any"] summary').click();await choose().waitFor();assert.equal(await choose().isChecked(),true);
  await card.getByRole("button",{name:"打开通知设置",exact:true}).click();await page.locator("#notification-detail").waitFor({state:"visible"});await page.locator("#close-notification").click();assert.equal(await choose().isChecked(),true);
  for(const [name,width,height] of [["desktop",1440,1000],["phone",390,844]]){
   await page.setViewportSize({width,height});await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);
   const geometry=await card.evaluate(el=>({width:el.clientWidth,scroll:el.scrollWidth}));assert.ok(geometry.scroll<=geometry.width+1,JSON.stringify(geometry));
   await card.screenshot({path:resolve(output,`${name}-card.png`)});reports.push({name,geometry});
  }
  const response=page.waitForResponse(r=>r.url().endsWith("/selection-interactions/submit"));await card.getByRole("button",{name:"确认并保存",exact:true}).click();const receipt=await(await response).json();assert.equal(receipt.status,"completed");assert.equal(receipt.application.state,"pending");
  await card.locator(".platform-interaction-result summary").filter({hasText:"选择已提交，正在保存通知设置"}).waitFor();assert.doesNotMatch(await card.textContent(),/通知设置已保存/);
 }else{
  await card.locator(".platform-interaction-result summary").filter({hasText:"通知设置已保存"}).waitFor();await page.reload();await card.locator(".platform-interaction-result summary").filter({hasText:"通知设置已保存"}).waitFor();
  for(const [name,width,height] of [["desktop",1440,1000],["phone",390,844]]){await page.setViewportSize({width,height});await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth);await card.screenshot({path:resolve(output,`${name}-receipt.png`)});reports.push({name,saved:true});}
 }
 assert.deepEqual(errors,[]);await writeFile(resolve(output,input.verify ? "receipt-report.json" : "card-report.json"),JSON.stringify({status:"passed",reports,errors},null,2));console.log(JSON.stringify({status:"passed",verify:!!input.verify,output}));await context.close();
}finally{await browser.close();}
