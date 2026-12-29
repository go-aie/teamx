const assert=require('node:assert/strict');

async function sourceEntry(page,endpoint,fixture){
 await page.goto(endpoint);
 await page.locator(`[data-room-key*='${fixture.source.room_instance}'] .room-choice`).click();
 await page.locator('#room-menu-label:not(:disabled)').click();
 await page.locator('#conversation-pin-tasks[aria-checked="false"]').click();
 await page.keyboard.press('Escape');
 await page.locator('#conversation-tasks').waitFor({state:'visible'});
 assert.equal(await page.locator('#conversation-tasks').getAttribute('aria-label'),'任务');
 await page.locator('#room-menu-label').click();
 assert.equal(await page.locator('#conversation-tool-tasks').isVisible(),true);
 await page.keyboard.press('Escape');
 assert.equal(await page.locator('#collaboration-create-dialog').evaluate(n=>n.open),false);
 const viewport=page.viewportSize();await page.setViewportSize({width:390,height:844});
 assert.equal(await page.locator('#conversation-tasks').isVisible(),false);
 await page.locator('#room-menu-label').click();assert.equal(await page.locator('#conversation-tool-tasks').isVisible(),true);await page.keyboard.press('Escape');
 await page.setViewportSize(viewport);
}
async function enter(page,launched){
 await page.locator('#conversation-tasks[aria-controls="task-sets"]').click();
 const row=page.locator('.task-directory-row').filter({hasText:launched.room.name});
 await row.getByRole('button',{name:'进入协作',exact:true}).click();
 await page.waitForFunction(()=>{const n=document.querySelector('#conversation-tasks');return n&&!n.hidden&&!n.disabled&&n.getAttribute('aria-controls')==='collaboration-page';}).catch(async error=>{
  console.log('SOURCE_ENTRY',await page.locator('#conversation-tasks').evaluate(n=>n.outerHTML),await page.locator('body').innerText());
  if(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR)await page.screenshot({path:process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR+'/source-entry-failure.png'});
  throw error;
 });
 await page.locator('#conversation-tasks').click();
 await page.locator('#collaboration-list button.collaboration-task').first().waitFor();
}
module.exports={sourceEntry,enter};
