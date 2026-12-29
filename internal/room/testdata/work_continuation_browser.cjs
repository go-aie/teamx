const {chromium}=require('playwright'),assert=require('node:assert/strict'),fs=require('node:fs/promises'),path=require('node:path');
(async()=>{
 const [endpoint,out,membership,agent]=process.argv.slice(2),browser=await chromium.launch({headless:true}),checks=[],errors=[],controls=[];
 const page=await browser.newPage({viewport:{width:1440,height:1000}});page.setDefaultTimeout(15000);
 page.on('pageerror',e=>errors.push(e.message));
 page.on('request',r=>{if(r.method()==='POST'&&/\/v1\/member\/(run|pause|cancel)$/.test(r.url()))controls.push({path:new URL(r.url()).pathname,body:r.postDataJSON()});});
 const state=async()=>await(await page.request.get(endpoint+'/__work_state')).json();
 const wait=async predicate=>{let v;for(let i=0;i<150;i++){v=await state();if(predicate(v))return v;await page.waitForTimeout(100);}throw Error('state timeout '+JSON.stringify(v));};
 const advance=async seconds=>{const r=await page.request.post(endpoint+'/__work_clock',{data:{seconds},headers:{Origin:endpoint}});assert.equal(r.status(),200);};
 const open=async()=>{
  await page.locator('#room-list .room-choice').first().click();
  if(await page.locator('#conversation-details').getAttribute('aria-expanded')==='false')await require('./conversation_details.cjs').toggleConversationDetails(page);
  await page.locator(`#members .member-summary[data-activity-member="${membership}"]`).click();
 };
 const button=name=>page.locator('#agent-actions').getByRole('button',{name:name+' '+agent,exact:true});
 const stopWork=page.locator('#agent-actions').getByRole('menuitem',{name:'停止本次处理 '+agent,exact:true});
 const showStop=async()=>{await button('更多操作').click();await stopWork.waitFor();};
 try {
  await page.goto(endpoint);await open();
  await page.locator('#agent-error').filter({hasText:'本次处理'}).waitFor();await showStop();
  await page.locator('#activity-dialog').screenshot({path:path.join(out,'desktop-pending.png')});checks.push('pending_stop_visible');
  await page.keyboard.press('Escape');await button('暂停').click();await wait(s=>s.paused);
  const paused=await state();await advance(16);await page.waitForTimeout(500);assert.equal((await state()).agent.turn_number,paused.agent.turn_number);
  checks.push('pause_wins_over_elapsed_backoff');
  await button('启用').click();await wait(s=>!s.active&&s.agent.turn_number===2);
  for(const [seconds,turn] of [[60,3],[300,4]]){await advance(seconds);await wait(s=>!s.active&&s.agent.turn_number===turn);}
  await page.locator('#close-activity').click();await open();
  await page.locator('#agent-error').filter({hasText:'自动续办次数已用完'}).waitFor();await button('启用').waitFor();
  await page.locator('#activity-dialog').screenshot({path:path.join(out,'desktop-exhausted.png')});checks.push('bounded_exhaustion_and_finite_retry_visible');
  const exhausted=await state();
  await button('启用').click();await wait(s=>!s.active&&s.agent.turn_number>=5&&s.work_continuation?.retry_grants>exhausted.work_continuation.retry_grants);
  checks.push('explicit_retry_uses_same_root');assert.equal((await state()).work_continuation.work_id,exhausted.work_continuation.work_id);
  await wait(s=>!s.active&&s.work_continuation?.auto_resume_attempts===3);
  await page.setViewportSize({width:390,height:844});await showStop();
  await page.locator('#activity-dialog').screenshot({path:path.join(out,'mobile-exhausted.png')});
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),true);checks.push('mobile_exhausted_stop_visible_without_overflow');
  const before=await state();await stopWork.click();await wait(s=>!s.active&&!s.work_continuation);
  const stop=controls.filter(c=>c.path.endsWith('/cancel')).at(-1);
  assert.equal(stop.body.work_id,before.work_continuation.work_id);assert.equal(stop.body.expected_revision,before.work_continuation.revision);assert.equal(stop.body.execution_id,undefined);
  await advance(86400);await page.waitForTimeout(500);assert.equal((await state()).agent.turn_number,before.agent.turn_number);
  checks.push('exact_idle_stop_no_resurrection');assert.deepEqual(errors,[]);
  await fs.writeFile(path.join(out,'browser-report.json'),JSON.stringify({status:'passed',driver:'playwright-chromium',checks,errors,controls,real_model:false,external_business_writes:0},null,2));
  console.log(JSON.stringify({status:'passed',checks}));
 } catch(e) {await page.screenshot({path:path.join(out,'failed.png'),fullPage:true});throw e;} finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
