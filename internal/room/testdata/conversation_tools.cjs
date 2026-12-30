const assert = require('node:assert/strict');

async function openCalendar(page) {
  if (await page.locator('#conversation-calendar').isVisible()) return page.locator('#conversation-calendar').click();
  await page.locator('#room-menu-label').click();
  await page.locator('#conversation-open-calendar').click();
}

async function verifyConversationTools(page, shot) {
  // This standalone calendar fixture has no managed Room catalog.
  const kinds = ['files','calendar','environment','settings'];
  const ids = ['conversation-files','conversation-calendar','conversation-environment','conversation-details'];
  assert.equal(await page.locator('#conversation-tasks').isVisible(),false);
  assert.deepEqual(await page.locator('[data-conversation-shortcut]').evaluateAll(nodes=>nodes.map(node=>node.id)),ids);
  assert.deepEqual(await page.locator('[data-conversation-shortcut]:visible').evaluateAll(nodes=>nodes.map(node=>node.id)),['conversation-files','conversation-details']);
  assert.equal(await page.locator('#conversation-details').getAttribute('aria-expanded'),'false');
  await page.locator('#room-menu-label').click();
  for (const kind of ['calendar','environment']) await page.locator('#conversation-pin-'+kind).click();
  await page.keyboard.press('Escape');
  for (const id of ids) assert.equal(await page.locator('#'+id).isVisible(),true);
  await page.locator('#conversation-details').click();
  await page.locator('#agent-controls').waitFor();
  const geometry = await page.locator('[data-conversation-shortcut]').evaluateAll(nodes=>nodes.map(node=>node.getBoundingClientRect().toJSON()));
  for (let i=1;i<geometry.length;i++) assert.ok(geometry[i-1].right<=geometry[i].left);
  for (const [id,label] of [['conversation-details','设置'],['conversation-files','文件']]) {
    const shortcut = page.locator('#'+id);
    assert.equal(await shortcut.getAttribute('aria-label'),label);
    await shortcut.hover();
    await page.locator('.action-tooltip').filter({hasText:label}).waitFor();
    assert.equal(await page.locator('.action-tooltip').innerText(),label);
  }
  await page.mouse.move(0,0);
  assert.equal(await page.locator('#conversation-details path').getAttribute('d'),await page.locator('#open-settings path').getAttribute('d'));
  assert.equal(await page.locator('#activity-title').innerText(),'设置');
  assert.equal(await page.locator('#agent-controls').isVisible(),true);
  await shot('desktop-settings');
  await page.locator('#conversation-files').click();await page.locator('#files-page').waitFor();
  await page.locator('#files-header #files-breadcrumb-row').waitFor();await page.locator('#files-close').click();
  await page.locator('#room-menu-label').click();
  assert.deepEqual(await page.locator('.conversation-menu-action:visible > span').allTextContents(),['文件','日历','电脑','设置']);
  await shot('desktop-conversation-tools-menu');
  for (const kind of kinds) {
    await page.locator('#conversation-pin-'+kind).click();
    assert.equal(await page.locator('#conversation-menu').isVisible(),true);
    assert.equal(await page.locator('#conversation-pin-'+kind).getAttribute('aria-checked'),'false');
    assert.equal(await page.locator('#conversation-tool-'+kind).isVisible(),true);
  }
  for (const id of ids) assert.equal(await page.locator('#'+id).isVisible(),false);
  assert.equal(await page.locator('#calendar-page').isVisible(),false);
  assert.equal(await page.locator('#files-page').isVisible(),false);
  await page.keyboard.press('Escape');await page.reload();await page.locator('#room-menu-label:not(:disabled)').waitFor();
  for (const id of ids) assert.equal(await page.locator('#'+id).isVisible(),false);
  await openCalendar(page);await page.locator('.calendar-time-grid').waitFor();
  await page.locator('#calendar-close').click();
  assert.equal(await page.locator('#room-menu-label').evaluate(node=>node===document.activeElement),true);
  await page.locator('#room-menu-label').click();
  for (const kind of kinds) await page.locator('#conversation-pin-'+kind).click();
  await page.keyboard.press('Escape');
  await page.locator('#room-menu-label').focus();await page.keyboard.press('ArrowDown');
  assert.equal(await page.locator('#conversation-open-files').evaluate(node=>node===document.activeElement),true);
  await page.keyboard.press('ArrowDown');await page.keyboard.press('ArrowRight');await page.keyboard.press('Enter');
  assert.equal(await page.locator('#conversation-pin-calendar').getAttribute('aria-checked'),'false');
  assert.equal(await page.locator('#conversation-menu').isVisible(),true);
  await page.keyboard.press('Space');assert.equal(await page.locator('#conversation-pin-calendar').getAttribute('aria-checked'),'true');
  await page.keyboard.press('Escape');
  for (const width of [390,320]) {
    await page.setViewportSize({width,height:844});
    for (const id of ids) assert.equal(await page.locator('#'+id).isVisible(),false);
    await page.locator('#room-menu-label').click();
    for (const kind of kinds) {
      assert.equal(await page.locator('#conversation-tool-'+kind).isVisible(),true);
      assert.equal(await page.locator('#conversation-pin-'+kind).isVisible(),false);
    }
    await shot('mobile-conversation-tools-'+width);
    await page.locator('#conversation-open-calendar').click();await page.locator('#calendar-page').waitFor();
    await page.locator('#calendar-close').click();
    const bounds = await page.locator('#room-header').evaluate(header=>{
      const title=header.querySelector('.room-title').getBoundingClientRect(),frame=header.getBoundingClientRect();
      return {offset:(title.left+title.right-frame.left-frame.right)/2,overflow:document.documentElement.scrollWidth>innerWidth};
    });
    assert.ok(Math.abs(bounds.offset)<2);assert.equal(bounds.overflow,false);
    await page.locator('#room-menu-label').click();await page.locator('#conversation-open-details').click();
    await page.locator('#agent-controls').waitFor();
    assert.equal(await page.locator('#activity-title').innerText(),'设置');
    assert.equal(await page.locator('#agent-controls').isVisible(),true);
    await shot('mobile-settings-'+width);await page.locator('#close-activity').click();
    await page.waitForFunction(()=>!document.querySelector('#conversation').inert);
  }
  await page.setViewportSize({width:1440,height:1000});
  for (const id of ids) await page.locator('#'+id).waitFor({state:'visible'});
}

module.exports = {openCalendar, verifyConversationTools};
