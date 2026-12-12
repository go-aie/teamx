// Chromium against synthetic APIs: mention rendering, retry geometry and the
// compact inspector. This does not verify a real provider or running backend.
import fs from "node:fs/promises";
import path from "node:path";
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {conversationFixture} from "./conversation-ui-fixture.mjs";

const {chromium}=createRequire(path.resolve("packaging/verifier/package.json"))("playwright");
const out=path.resolve(process.argv[2] || ".local/conversation-ui-check");
const memberModelOnly=process.argv.includes("--member-model-only");
await fs.mkdir(out,{recursive:true});
const checks=[];
const {server,member,errors,state}=conversationFixture({memberModelOnly});
const check=(label,value)=>{assert.ok(value,label);checks.push(label);console.log(label);};
async function showMemberControls(page) {
  if(!await page.locator("#toggle-agent-controls").isVisible()) {
    if(await page.locator("#conversation-details").isVisible())await page.locator("#conversation-details").click();
    else {await page.locator("#room-menu-label").click();await page.locator("#conversation-open-details").click();}
  }
  if(!await page.locator("#agent-controls").isVisible())await page.locator("#toggle-agent-controls").click();
}
let browser;
try {
  await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
  browser=await chromium.launch({headless:true});
  const origin=`http://127.0.0.1:${server.address().port}`;
  for(const [name,width,height,mobile] of [["desktop",1440,900,false],["phone",390,844,true],["small-phone",320,640,true]]) {
    const context=await browser.newContext({viewport:{width,height},isMobile:mobile,hasTouch:mobile});
    const page=await context.newPage();page.setDefaultTimeout(10000);page.on("pageerror",e=>errors.push(e.message));
    member.actual={model_id:"model-a",pending:false};
    await page.goto(origin);await page.locator("#messages .mention").waitFor();
    if(memberModelOnly) {
      if(mobile) await page.locator("#room-list .room-choice").first().click();
      await showMemberControls(page);
      await page.locator("#member-model-trigger").waitFor();
      await page.locator("#member-directory").waitFor();
      check(`${name}: no repeated conversation name`,await page.locator("#agent-context-name").count()===0);
      check(`${name}: settings use consistent typography`,await page.evaluate(()=>{
        const reference=getComputedStyle(document.getElementById("agent-tab-platforms"));
        return ["#agent-name-label","#agent-name-summary",".member-model-label","#member-model-summary",".member-directory h3","#member-directory-choose",".agent-overview > .quiet","#agent-actions button"].every(selector=>{
          const node=document.querySelector(selector);if(!node)return false;
          const style=getComputedStyle(node);return style.fontSize===reference.fontSize && style.fontFamily===reference.fontFamily;
        });
      }));
      check(`${name}: aligned setting rows`,await page.evaluate(()=>Math.abs(document.getElementById("agent-name-row").getBoundingClientRect().height-document.getElementById("member-model").getBoundingClientRect().height)<=4));
      check(`${name}: model details start collapsed`,!await page.locator("#member-model-details").isVisible());
      await page.screenshot({path:path.join(out,`${name}-settings.png`),animations:"disabled"});
      check(`${name}: combined default model`,await page.locator("#member-model-summary").textContent()==="日常");
      check(`${name}: matching text size`,await page.locator("#member-model-trigger").evaluate(el=>getComputedStyle(el).fontSize===getComputedStyle(document.querySelector(".member-model-label")).fontSize));
      await page.locator("#member-model-trigger").click();
      check(`${name}: compact picker`,await page.locator("#member-model-popover").evaluate(el=>el.getBoundingClientRect().width===248 && el.getBoundingClientRect().height<175));
      await page.screenshot({path:path.join(out,`${name}-picker.png`),animations:"disabled"});
      await page.locator("#member-model-open-list").click();
      check(`${name}: checked default`,await page.locator('#member-model-options [data-value="default"]').getAttribute("aria-checked")==="true");
      await page.screenshot({path:path.join(out,`${name}-models.png`),animations:"disabled"});
      await page.keyboard.press("Escape");
      check(`${name}: submenu Escape preserves picker`,await page.locator("#member-model-popover").isVisible() && !await page.locator("#member-model-menu").isVisible());
      await page.keyboard.press("Escape");
      check(`${name}: picker Escape preserves details`,await page.locator("#activity-dialog").evaluate(el=>el.open));
      await page.locator("#member-model-trigger").click();await page.locator("#member-model-open-list").click();
      await page.locator("#member-model-info").click();
      check(`${name}: Session details remain reachable`,await page.locator("#member-model-actual").isVisible());
      check(`${name}: no horizontal overflow`,await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
      await context.close();continue;
    }
    await page.bringToFront();
    check(`${name}: only ordinary mention text is yellow`,await page.locator("#messages .mention").count()===1);
    await page.waitForFunction(()=>!document.querySelector("#message-1").classList.contains("mentioned"));
    check(`${name}: viewed mention text stays yellow`,await page.locator("#messages .mention").count()===1);
    await page.locator("#message-input").fill("保留草稿");
    check(`${name}: internal owner is absent from composer`,!(await page.locator("#compose").textContent()).includes("owner_"));
    check(`${name}: no separate connection footer`,await page.locator(".room-footer").count()===0);
    if(await page.locator("#room-menu-label").getAttribute("aria-expanded")==="false")await page.locator("#room-menu-label").click();
    await page.locator("#toggle-agent-controls").click();
    await page.screenshot({path:path.join(out,`${name}-conversation.png`)});
    check(`${name}: healthy connection status stays out of details`,!await page.locator("#connection").isVisible());
    await page.locator("#close-activity").click();await page.waitForFunction(()=>document.querySelector("#member-rail").inert);
    const geometry=()=>page.locator("#timeline").evaluate(el=>({top:el.getBoundingClientRect().top,height:el.clientHeight,scroll:el.scrollTop}));
    const before=await geometry(), beforeBusy=state.busyReads;
    state.busy=true;
    await page.waitForFunction(()=>fetch("/v1/ui").then(()=>true));
    for(let attempt=0;state.busyReads===beforeBusy && attempt<60;attempt++)await page.waitForTimeout(100);
    assert.ok(state.busyReads>beforeBusy,"poll reaches busy endpoint");
    check(`${name}: brief busy does not open an error`,!await page.locator("#sync-error").isVisible());
    check(`${name}: brief busy preserves send`,await page.locator("#send").isEnabled());
    assert.deepEqual(await geometry(),before);
    await page.locator("#sync-error").waitFor();
    check(`${name}: persistent busy has readable feedback`,(await page.locator("#sync-error").textContent()).includes("服务繁忙"));
    await page.screenshot({path:path.join(out,`${name}-sync.png`)});
    assert.deepEqual(await geometry(),before);
    check(`${name}: sync warning does not move timeline`,true);
    state.busy=false;const readsBefore=state.roomReads;
    for(let attempt=0;state.roomReads===readsBefore && attempt<60;attempt++)await page.waitForTimeout(100);
    assert.ok(state.roomReads>readsBefore,"poll recovers after busy");
    await page.locator("#send:not([disabled])").waitFor();
    check(`${name}: recovery keeps draft`,await page.locator("#message-input").inputValue()==="保留草稿");
    await context.setOffline(true);await page.locator("#sync-error").waitFor();
    check(`${name}: real browser offline event shows a visible warning`,(await page.locator("#sync-error").textContent()).includes("网络已断开"));
    assert.deepEqual(await geometry(),before);
    await context.setOffline(false);await page.locator("#send:not([disabled])").waitFor();
    check(`${name}: online recovery clears the warning`,!await page.locator("#sync-error").isVisible());
    check(`${name}: no horizontal overflow`,await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    check(`${name}: direct header uses one details entry without repeated member status`,await page.locator(".room-actions button:visible").count()===1 && await page.locator("#direct-status").count()===0);
    await page.locator("#room-menu-label").click();await page.locator("#toggle-agent-controls").click();
    await page.locator("#member-model-trigger").waitFor();
    check(`${name}: default model has a readable label`,(await page.locator("#member-model-summary").textContent())==="日常");
    check(`${name}: model picker matches adjacent text`,await page.locator("#member-model-trigger").evaluate(el=>getComputedStyle(el).fontSize===getComputedStyle(document.querySelector(".member-model-label")).fontSize));
    await page.locator("#member-model-trigger").click();await page.locator("#member-model-open-list").click();
    check(`${name}: model list preserves default selection`,(await page.locator('#member-model-options [data-value="default"]').getAttribute("aria-checked"))==="true");
    await page.keyboard.press("Escape");await page.keyboard.press("Escape");
    check(`${name}: model is applied`,await page.locator("#member-model-status").textContent()==="已生效");
    check(`${name}: healthy platform rows have no account action`,await page.locator(".member-platform-account-actions:not([hidden])").count()===0);
    member.actual.pending=true;await page.waitForFunction(()=>document.getElementById("member-model-status").textContent==="待启动");
    check(`${name}: pending model has no success tick`,!await page.locator("#member-model-ok").isVisible());
    check(`${name}: model toolbar fits inspector`,await page.locator("#member-model").evaluate(el=>{const r=el.getBoundingClientRect();return r.left>=0 && r.right<=innerWidth && el.scrollWidth<=el.clientWidth;}));
    await page.screenshot({path:path.join(out,`${name}.png`)});
    await context.close();
  }
  assert.deepEqual(errors,[]);
  await fs.writeFile(path.join(out,"report.json"),JSON.stringify({browser:browser.version(),synthetic_apis:true,scope:memberModelOnly?"member-model-picker":"conversation",checks,errors},null,2));
  console.log(`${checks.length} browser checks passed; artifacts: ${out}`);
}finally{await browser?.close();await new Promise(resolve=>server.close(resolve));}
