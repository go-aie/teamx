const {chromium}=require('../../../packaging/verifier/node_modules/playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),f=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const errors=[],writes=[];
 try {
 const page=await browser.newPage({viewport:{width:f.width,height:1000}});page.setDefaultTimeout(15000);
 page.on('pageerror',e=>errors.push(e.message));
 page.on('request',r=>{if(new URL(r.url()).pathname.endsWith('/v1/collaboration/operation'))writes.push(r.postDataJSON());});
 await page.goto(endpoint);await page.locator(`[data-room-key*='${f.room_instance}'] .room-choice`).click();
 const card=page.locator(`#message-${f.notice_seq} .collaboration-operation-card`);
 await card.waitFor().catch(async e=>{console.log(await page.locator('body').innerText());throw e;});
 assert.match(await page.locator(`#message-${f.notice_seq}`).innerText(),/@.*需要你授权/);
 await card.getByRole('button',{name:'暂不授权',exact:true}).click();
 await card.getByText('已选择暂不授权；本次协作继续等待授权。',{exact:true}).waitFor();
 assert.match(await card.innerText(),/待处理/);
 await page.reload();await page.locator(`[data-room-key*='${f.room_instance}'] .room-choice`).click();
 await card.getByText('已选择暂不授权；本次协作继续等待授权。',{exact:true}).waitFor();
 const authorize=card.getByRole('button',{name:/授权本次协作合入/});
 await authorize.focus();await page.keyboard.press('Enter');
 await card.getByText(/#2 · 已授权/).waitFor().catch(async e=>{console.log('AUTHORIZE DEBUG',await card.innerText(),JSON.stringify(writes));throw e;});
 assert.equal(await card.getByRole('button',{name:/授权本次协作合入/}).isDisabled(),true);
 assert.equal(writes.length,2);assert.equal(writes[0].action,'defer');assert.equal(writes[1].action,'authorize_final');assert.equal(writes[1].notice_seq,f.notice_seq);
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+`/authorization-${f.width}.png`});}
 await page.reload();await page.locator(`[data-room-key*='${f.room_instance}'] .room-choice`).click();await card.getByText(/#2 · 已授权/).waitFor();
 assert.deepEqual(errors,[]);console.log(`M3b ${f.width}px: durable mentioned collaboration Room notification, defer, reload, keyboard authorization and resolved read-only card passed.`);
 } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
