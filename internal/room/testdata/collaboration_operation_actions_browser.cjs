const {chromium}=require('../../../packaging/verifier/node_modules/playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),f=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const errors=[],writes=[];
 try {
 const page=await browser.newPage({viewport:{width:f.width,height:1000}});page.setDefaultTimeout(15000);
 const capture=async(stage='result')=>{if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR){fs.mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});await page.screenshot({path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+`/authorization-${f.presentation}-${f.width}-${stage}.png`});}};
 page.on('pageerror',e=>errors.push(e.message));
 page.on('request',r=>{if(new URL(r.url()).pathname.endsWith('/v1/collaboration/operation'))writes.push(r.postDataJSON());});
 await page.goto(endpoint);
 const loaded=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/v1/platforms/interactions/list') && r.request().postDataJSON()?.room_instance===f.room_instance);
 await page.locator(`[data-room-key*='${f.room_instance}'] .room-choice`).click();await loaded;
 if(f.presentation==='pending') {
  assert.equal(await page.locator('.collaboration-operation-card,.collaboration-operation-links').count(),0);
  assert.equal(await page.locator(`#message-${f.notice_seq}`).count(),0);
  assert.deepEqual(errors,[]);await capture();console.log(`${f.width}px: internal pending input creates no human message/card.`);return;
 }
 if(f.presentation==='approval') {
  const links=page.locator(`#message-${f.host_seq} .collaboration-operation-links`);
  await links.waitFor();assert.equal(await links.locator('h3,details,button').count(),0);
  assert.equal(await links.getByRole('link',{name:'#2 查看并处理',exact:true}).count(),1);
  assert.equal(await page.locator(`#message-${f.host_seq} .collaboration-operation-card`).count(),0);
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  assert.deepEqual(errors,[]);await capture();console.log(`${f.width}px: approval remains a concise Lead message plus task link.`);return;
 }
 const card=page.locator(`#message-${f.host_seq} .collaboration-operation-card`);
 await card.waitFor().catch(async e=>{console.log(await page.locator('body').innerText());throw e;});
 const notice=page.locator(`#message-${f.host_seq}`);
 if(f.presentation==='lead') {
  assert.equal(await notice.locator('.avatar').count(),1);
  assert.equal(await notice.locator('.message-reference').isVisible(),false);
  assert.doesNotMatch(await notice.locator('.author').innerText(),/协作通知/);
 } else assert.equal(await notice.locator('.avatar,.author,.reply-button').count(),0);
 if(f.host_seq!==f.notice_seq)await page.locator(`#message-${f.notice_seq}`).waitFor({state:'hidden'});
 assert.equal(await card.evaluate(n=>n.classList.contains('platform-connect-interaction')&&!!n.closest('.message-content')),true);
 assert.equal(await card.locator('button.primary').count(),1);
 assert.equal(await card.evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
 await page.waitForFunction(()=>Number(document.querySelector('#collaboration-open').dataset.pending)>0);
 const count=Number(await page.locator('#collaboration-open').getAttribute('data-pending'));
 assert.match(await page.locator('#conversation-open-collaboration').getAttribute('aria-label'),new RegExp(count+" 项待处理"));
 await capture('before');
 if(f.width<=640){
  await page.locator('#room-menu-label').click();
  await page.locator('#conversation-open-collaboration').click();
 }else await page.locator('#collaboration-open').click();
 await page.locator('#collaboration-filter').selectOption('mine');
 assert.equal(await page.locator('#collaboration-attention').count(),0);
 if(count===1){
  await page.locator('#collaboration-list button.collaboration-task').click();
  await page.locator('#collaboration-detail').waitFor();
  await page.locator('#collaboration-back').click();
 }
 await page.locator('#collaboration-close').click();
 assert.equal(await card.locator('details').getAttribute('open'),null);
 assert.match(await card.innerText(),/授权本次协作合入 main/);
 assert.doesNotMatch(await card.innerText(),/授权范围|其他已授权任务/);
 await card.locator('summary').click();
 assert.match(await card.innerText(),/最终合入方式：手动确认/);
 assert.doesNotMatch(await card.innerText(),/评审后合入/);
 assert.match(await card.innerText(),/独立核验：通过/);
 assert.doesNotMatch(await card.innerText(),/下一步：|处理人：|等待原用户/);
 assert.equal(await card.evaluate(n=>n.scrollWidth<=n.clientWidth+1),true);
 await capture('details');
 await card.locator('summary').click();
 await card.getByRole('button',{name:'暂不授权',exact:true}).click();
 await card.getByText('已选择暂不授权；本次协作继续等待授权。',{exact:true}).waitFor();
 assert.match(await card.innerText(),/待处理/);
 await page.reload();await page.locator(`[data-room-key*='${f.room_instance}'] .room-choice`).click();
 await card.getByText('已选择暂不授权；本次协作继续等待授权。',{exact:true}).waitFor();
 const authorize=card.getByRole('button',{name:/授权本次协作合入/});
 await authorize.focus();await page.keyboard.press('Enter');
 await card.getByText(/#2 · 已授权/).waitFor().catch(async e=>{console.log('AUTHORIZE DEBUG',await card.innerText(),JSON.stringify(writes));throw e;});
 assert.doesNotMatch(await card.innerText(),/通知尚未发布|当前事项正在同步/);
 assert.equal(await card.getByRole('button',{name:/授权本次协作合入/}).isDisabled(),true);
 await page.waitForFunction(count=>Number(document.querySelector('#collaboration-open').dataset.pending)<count,count);
 assert.equal(writes.length,2);assert.equal(writes[0].action,'defer');assert.equal(writes[1].action,'authorize_final');assert.equal(writes[1].notice_seq,f.notice_seq);
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await capture();
 await page.reload();await page.locator(`[data-room-key*='${f.room_instance}'] .room-choice`).click();await card.getByText(/#2 · 已授权/).waitFor();
 assert.deepEqual(errors,[]);console.log(`${f.width}px ${f.presentation}: role-free/Lead-hosted card, original notice fence, defer, reload, keyboard authorization, no overflow or page errors passed.`);
 } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exit(1)});
