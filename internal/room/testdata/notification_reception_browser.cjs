// Local manager and saved fixture account only; no remote platform requests.
const {chromium}=require('playwright');
const assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch({headless:true});
 try {
  const input=JSON.parse(process.argv[3]),context=await browser.newContext({viewport:{width:1440,height:1100}});
  await context.addInitScript(room=>sessionStorage.setItem('teamx.selected-room',JSON.stringify(room)),input);
  const page=await context.newPage(),errors=[];
  const open=async()=>{

   await page.locator('#room-menu-label:not(:disabled)').waitFor();
   if(!await page.locator('#agent-tab-platforms').isVisible()){
    if(await page.locator('#conversation-details').getAttribute('aria-expanded')!=='true'){if(await page.locator('#conversation-details').isVisible())await page.locator('#conversation-details').click();else{await page.locator('#room-menu-label').click();await page.locator('#conversation-open-details').click();}}
    try{await page.locator('#agent-tab-platforms').waitFor({state:'visible',timeout:1500});}catch{
     if(!await page.locator('#agent-tab-platforms').isVisible())try{await page.locator('.member-summary').first().click({timeout:2000});}catch(error){if(!await page.locator('#agent-tab-platforms').isVisible())throw error;}
    }
   }
   await page.locator('#agent-tab-platforms').click();

   const row=page.locator(`#member-notification-platforms [data-platform-id="${input.platform_id}"] .notification-source`);
   if(await row.isVisible())await row.click();else{await page.locator('#member-notification-add-toggle').click();const option=page.locator(`#member-notification-add-options [data-platform-id="${input.platform_id}"]`);await option.hover();await option.locator('[data-action="settings"]').click();}
   await page.locator('#notification-panel-gitlab').waitFor({state:'visible'});
   if(!await page.locator('#gitlab-advanced-settings').evaluate(e=>e.open))await page.locator('#gitlab-advanced-settings > summary').click();
  };
  page.on('pageerror',e=>errors.push(e.message));
  await page.goto(process.argv[2]);
  await open();
  await page.locator('#gitlab-todos-enabled').check();
  if(!await page.locator('#gitlab-backfill').isVisible())await page.locator('#notification-panel-gitlab .notification-advanced > summary').click();
  await page.locator('#gitlab-backfill').selectOption('custom');
  assert.equal(await page.locator('#gitlab-save').isDisabled(),true);
  await page.locator('#gitlab-backfill-start').fill('2099-01-01T00:00');
  await page.locator('#gitlab-backfill-error').filter({hasText:'不能晚于'}).waitFor();
  assert.equal(await page.locator('#gitlab-save').isDisabled(),true);
  await page.locator('#gitlab-backfill-start').fill('2026-10-01T12:34:56');
  await page.locator('#notification-panel-gitlab').screenshot({path:'/tmp/teamx-reception-wide.png'});
  const observation=page.waitForResponse(async r=>{
   if(!new URL(r.url()).pathname.endsWith('/v1/platform/notifications') || r.request().method()!=='GET')return false;
   const data=await r.json();return data.gitlab_platforms?.some(v=>v.platform_id===input.platform_id && v.backfill_locked);
  });
  const [response,,observed]=await Promise.all([page.waitForResponse(r=>r.url().endsWith('/v1/platforms/onboarding/apply')),page.locator('#member-platform-add-submit').click(),observation]);
  const applied=await response.json();assert.equal(applied.notifications.status,'applied');
  await page.locator('#notification-detail').waitFor({state:'hidden'});
  const data=await observed.json(),saved=data.gitlab_platforms.find(v=>v.platform_id===input.platform_id);
  await open();
  assert.equal(saved.backfill_locked,true);
  assert.equal(Date.parse(saved.config.backfill_start),new Date('2026-10-01T12:34:56').getTime());
  assert.equal(saved.todos.baseline,saved.config.backfill_start);
  await page.locator('#gitlab-backfill-locked').waitFor({state:'visible'});
  assert.equal(await page.locator('#gitlab-backfill').isDisabled(),true);
  assert.equal(await page.locator('#gitlab-save').isDisabled(),true);
  await page.reload();await open();
  await page.locator('#gitlab-backfill-locked').waitFor({state:'visible'});
  await page.setViewportSize({width:860,height:1000});if(!await page.locator('#notification-detail').isVisible())await open();
  await page.locator('#notification-panel-gitlab').screenshot({path:'/tmp/teamx-reception-narrow.png'});
  assert.deepEqual(await page.locator('#gitlab-backfill option').allTextContents(),await page.locator('#lark-backfill option').allTextContents());
  assert.deepEqual(errors,[]);
  process.stdout.write('Reception presets, custom validation, shared start, lock, reload and responsive layout passed.\n');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
