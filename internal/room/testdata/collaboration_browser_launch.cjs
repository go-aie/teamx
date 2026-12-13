const assert=require('node:assert/strict');

async function sourceEntry(page,endpoint,fixture){
 await page.goto(endpoint);
 await page.locator(`[data-room-key*='${fixture.source.room_instance}'] .room-choice`).click();
 await page.locator('#collaboration-open').waitFor({state:'visible'});
 assert.match(await page.locator('#collaboration-open').getAttribute('aria-label'),/^协作(?:（[1-9]\d*）)?$/);
 await page.locator('#room-menu-label').click();
 assert.equal(await page.locator('#conversation-tool-collaboration').isVisible(),true);
 await page.keyboard.press('Escape');
 assert.equal(await page.locator('#collaboration-create-dialog').evaluate(n=>n.open),false);
 const viewport=page.viewportSize();await page.setViewportSize({width:390,height:844});
 assert.equal(await page.locator('#collaboration-open').isVisible(),false);
 await page.locator('#room-menu-label').click();assert.equal(await page.locator('#conversation-tool-collaboration').isVisible(),true);await page.keyboard.press('Escape');
 await page.setViewportSize(viewport);
}
async function enter(page,launched){
 const multiple=await page.locator('#collaboration-open').getAttribute('aria-controls')==='collaboration-links';
 await page.locator('#collaboration-open').click();
 if(multiple)await page.locator('#collaboration-links button').filter({hasText:launched.room.name}).click();
 await page.waitForFunction(()=>{const n=document.querySelector('#collaboration-open');return n&&!n.hidden&&!n.disabled&&n.getAttribute('aria-controls')==='collaboration-page';}).catch(async error=>{
  console.log('SOURCE_ENTRY',await page.locator('#collaboration-open').evaluate(n=>n.outerHTML),await page.locator('body').innerText());
  if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR)await page.screenshot({path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+'/source-entry-failure.png'});
  throw error;
 });
 await page.locator('#collaboration-open').click();
 await page.locator('#collaboration-list button.collaboration-task').first().waitFor();
}
module.exports={sourceEntry,enter};
